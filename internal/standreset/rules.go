package standreset

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/rulecomp"
	"configurator-backend/internal/rules"
	"google.golang.org/protobuf/proto"
)

// Сброс правил набора (план 3.3, раздел 3.7; X22). Один код для подделки и стенда: сброс
// компилирует семь правил набора по индексу бакенда, пишет в NGP только макросы, которые
// расходятся с набором, и приводит записи SharedKV rules/ к набору. Макросы без записи бакенда,
// кроме макросов с id правил набора, сброс не трогает: это чужие макросы и автоправила записи (П-33-1).

// RulesStore — вызовы NGP, которые нужны сбросу правил; *ngp.Conn подходит.
type RulesStore interface {
	ListMacros(ctx context.Context) ([]ngp.Macro, error)
	BatchGetMacros(ctx context.Context, ids []string) ([]ngp.Macro, []string, error)
	ChangeMacros(ctx context.Context, added, modified []ngp.Macro, removed []string) error
	KVGet(ctx context.Context, items []ngp.KVRecord, stripped bool) ([]ngp.KVRecord, error)
	KVCommitBatch(ctx context.Context, set []ngp.KVRecord, remove []string) (ngp.KVCommitResult, error)
}

// Rules сбрасывает правила к набору.
type Rules struct {
	Store RulesStore
	// Fixture — набор one-domain (JSON): rules и ruleVersions.
	Fixture []byte
	// Index — индекс бакенда для компиляции целей правил.
	Index func(ctx context.Context) (rulecomp.Index, error)
	// Do вызывает fn с токеном учётной записи бакенда: actAs сброса может не иметь прав на макросы.
	Do func(ctx context.Context, fn func(ctx context.Context) error) error
	// Epoch — новая эпоха версии; по умолчанию случайная.
	Epoch func() string
}

// ruleServerFields — поля Rule, которые ставит сервер; в Record.Content их нет (internal/rules/record.go).
// mute — тоже не RuleContent: с ним в содержимом updateRules отклоняет правило набора (ПП-1 приёмки 3.3).
// У правил набора mute — null, а не-null приглушение бакенд не поддерживает (В-150), поэтому в Record.Mute не переносим.
var ruleServerFields = []string{"id", "version", "order", "status", "createdAt", "createdBy", "changedAt", "changedBy", "mute"}

type fixtureRules struct {
	Rules        []map[string]any `json:"rules"`
	RuleVersions []map[string]any `json:"ruleVersions"`
}

// desiredRule — правило набора в форме записи бакенда и его макрос.
type desiredRule struct {
	id      string
	record  rules.Record
	history []rules.HistoryEntry
	macro   *logicpb.MacroConfig
}

// Reset приводит макросы правил набора и записи rules/ к набору.
func (r *Rules) Reset(ctx context.Context) error {
	return r.ResetPatch(ctx, nil)
}

// ResetPatch приводит правила к набору с учётом rules/ruleVersions из fixturePatch (JSON Merge Patch).
func (r *Rules) ResetPatch(ctx context.Context, patch json.RawMessage) error {
	if r.Store == nil || r.Index == nil {
		return errors.New("сброс правил: нет RulesStore или индекса")
	}
	do := r.Do
	if do == nil {
		do = func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
	}
	return do(ctx, func(ctx context.Context) error {
		// ПП-2 приёмки 3.4: EConflict — отставший снимок SharedKV узла или чужая запись; как сброс
		// расписаний (schedules.go), перечитываем всё и повторяем. Макросы на повторе уже приведены.
		var err error
		for attempt := 0; attempt < rulesResetAttempts; attempt++ {
			if err = r.reset(ctx, patch); !errors.Is(err, errRulesConflict) {
				return err
			}
		}
		return err
	})
}

// rulesResetAttempts — сколько раз сброс правил пробует запись SharedKV при EConflict.
const rulesResetAttempts = 4

var errRulesConflict = errors.New("сброс правил: SharedKV EConflict — записи правил меняет другой экземпляр")

func (r *Rules) reset(ctx context.Context, patch json.RawMessage) error {
	idx, err := r.Index(ctx)
	if err != nil {
		return fmt.Errorf("сброс правил: индекс: %w", err)
	}
	desired, err := parseFixtureRules(r.Fixture, patch, idx)
	if err != nil {
		return err
	}
	all, err := r.Store.KVGet(ctx, nil, false)
	if err != nil {
		return fmt.Errorf("сброс правил: чтение SharedKV: %w", err)
	}
	records := map[string]rules.Record{}
	stored := map[string]ngp.KVRecord{} // ключ → запись SharedKV под rules/
	markRevision := ""
	for _, kv := range all {
		if kv.Key == rules.ResetMarkKey {
			markRevision = kv.Revision
			continue
		}
		id, number, ok := rules.ParseKey(kv.Key)
		if !ok {
			continue
		}
		stored[kv.Key] = kv
		if number == 0 {
			var rec rules.Record
			if json.Unmarshal(kv.Value, &rec) == nil {
				rec.Revision = kv.Revision
				records[id] = rec
			}
		}
	}
	macros, err := r.Store.ListMacros(ctx)
	if err != nil {
		return fmt.Errorf("сброс правил: ListMacros: %w", err)
	}
	current := map[string]*logicpb.MacroConfig{}
	for _, m := range macros {
		current[m.GetGuid()] = m.MacroConfig
	}

	// Макросы: набор — добавить или привести; правила бакенда вне набора — удалить.
	var added, modified []ngp.Macro
	var removed []string
	wanted := map[string]bool{}
	for _, d := range desired {
		wanted[d.id] = true
		have, ok := current[d.id]
		switch {
		case !ok:
			added = append(added, ngp.Macro{MacroConfig: d.macro})
		case rulecomp.Hash(have) != rulecomp.Hash(d.macro):
			modified = append(modified, ngp.Macro{MacroConfig: rulecomp.Diff(have, d.macro)})
		}
	}
	for _, id := range slices.Sorted(maps.Keys(records)) {
		if _, ok := current[id]; ok && !wanted[id] {
			removed = append(removed, id)
		}
	}
	if err := r.Store.ChangeMacros(ctx, added, modified, removed); err != nil {
		return fmt.Errorf("сброс правил: ChangeMacros: %w", err)
	}
	// Хэш записи — только по прочитанному макросу (ADR-031, «Версия»).
	ids := make([]string, 0, len(desired))
	for _, d := range desired {
		ids = append(ids, d.id)
	}
	read, notFound, err := r.Store.BatchGetMacros(ctx, ids)
	if err != nil {
		return fmt.Errorf("сброс правил: BatchGetMacros: %w", err)
	}
	if len(notFound) > 0 {
		return fmt.Errorf("сброс правил: NGP не вернул макросы %v", notFound)
	}
	hashes := map[string]string{}
	for _, m := range read {
		hashes[m.GetGuid()] = rulecomp.Hash(m.MacroConfig)
	}

	// Записи: только расхождения; лишние ключи rules/ удаляются.
	set := []ngp.KVRecord{}
	keep := map[string]bool{}
	epoch := r.Epoch
	if epoch == nil {
		epoch = newEpoch
	}
	for _, d := range desired {
		want := d.record
		want.MacroHash = hashes[d.id]
		key := rules.RecordKey(d.id)
		keep[key] = true
		if have, ok := records[d.id]; !ok || !sameRecord(have, want) {
			want.Epoch, want.N = epoch(), 0
			value, err := json.Marshal(want)
			if err != nil {
				return err
			}
			set = append(set, ngp.KVRecord{Key: key, Revision: stored[key].Revision, Value: value})
		}
		for _, line := range d.history {
			key := rules.HistoryKey(d.id, line.Number)
			keep[key] = true
			value, err := json.Marshal(line)
			if err != nil {
				return err
			}
			if old, ok := stored[key]; ok && sameJSON(old.Value, value) {
				continue
			}
			set = append(set, ngp.KVRecord{Key: key, Revision: stored[key].Revision, Value: value})
		}
	}
	remove := []string{}
	for _, key := range slices.Sorted(maps.Keys(stored)) {
		if !keep[key] {
			remove = append(remove, key)
		}
	}
	if len(set) == 0 && len(remove) == 0 {
		return nil
	}
	// Метка сброса — новая и в том же пакете, что и разница: опрос правил другого экземпляра
	// видит разницу сброса вместе со сменой метки и не шлёт её в потоки (internal/rules/poll.go;
	// приёмка 3.3, П0-1). Без разницы опросу глушить нечего, и SharedKV не пишется.
	set = append(set, ngp.KVRecord{Key: rules.ResetMarkKey, Revision: markRevision, Value: []byte(epoch())})
	res, err := r.Store.KVCommitBatch(ctx, set, remove)
	if err != nil {
		return fmt.Errorf("сброс правил: запись SharedKV: %w", err)
	}
	if res.Conflict {
		return errRulesConflict
	}
	return nil
}

// parseFixtureRules переводит rules и ruleVersions набора (с учётом fixturePatch) в записи бакенда и макросы.
func parseFixtureRules(fixture []byte, patch json.RawMessage, idx rulecomp.Index) ([]desiredRule, error) {
	var fx fixtureRules
	if err := json.Unmarshal(fixture, &fx); err != nil {
		return nil, fmt.Errorf("сброс правил: набор: %w", err)
	}
	if len(bytes.TrimSpace(patch)) > 0 {
		var overlay struct {
			Rules        *[]map[string]any `json:"rules"`
			RuleVersions *[]map[string]any `json:"ruleVersions"`
		}
		if err := json.Unmarshal(patch, &overlay); err != nil {
			return nil, fmt.Errorf("сброс правил: fixturePatch: %w", err)
		}
		if overlay.Rules != nil {
			fx.Rules = *overlay.Rules
		}
		if overlay.RuleVersions != nil {
			fx.RuleVersions = *overlay.RuleVersions
		}
	}
	versions := map[string][]rules.HistoryEntry{}
	for i, v := range fx.RuleVersions {
		ruleID, _ := v["ruleId"].(string)
		number, ok := v["number"].(float64)
		if ruleID == "" || !ok || number < 1 {
			return nil, fmt.Errorf("сброс правил: ruleVersions[%d] без ruleId или number", i)
		}
		at, err := fixtureTime(v["at"])
		if err != nil {
			return nil, fmt.Errorf("сброс правил: ruleVersions[%d].at: %w", i, err)
		}
		line := rules.HistoryEntry{V: rules.RecordVersion, Number: int(number), At: at}
		line.ID, _ = v["id"].(string)
		line.By, _ = v["by"].(string)
		line.Note, _ = v["note"].(map[string]any)
		line.Rule, _ = v["rule"].(map[string]any)
		versions[ruleID] = append(versions[ruleID], line)
	}
	out := make([]desiredRule, 0, len(fx.Rules))
	for i, rule := range fx.Rules {
		id, _ := rule["id"].(string)
		if id == "" {
			return nil, fmt.Errorf("сброс правил: rules[%d] без id", i)
		}
		content := rulecomp.Content{}
		for k, v := range rule {
			if !slices.Contains(ruleServerFields, k) {
				content[k] = v
			}
		}
		enabled, _ := rule["enabled"].(bool)
		order, _ := rule["order"].(float64)
		rec := rules.Record{V: rules.RecordVersion, Content: content, Enabled: enabled, Order: int(order)}
		if rec.Seed, _ = rule["version"].(string); rec.Seed == "" {
			return nil, fmt.Errorf("сброс правил: %s без version", id)
		}
		var err error
		if rec.CreatedAt, err = fixtureTime(rule["createdAt"]); err != nil {
			return nil, fmt.Errorf("сброс правил: %s createdAt: %w", id, err)
		}
		if rec.ChangedAt, err = fixtureTime(rule["changedAt"]); err != nil {
			return nil, fmt.Errorf("сброс правил: %s changedAt: %w", id, err)
		}
		rec.CreatedBy, _ = rule["createdBy"].(string)
		rec.ChangedBy, _ = rule["changedBy"].(string)
		history := versions[id]
		slices.SortFunc(history, func(a, b rules.HistoryEntry) int { return a.Number - b.Number })
		if n := len(history); n > 0 {
			rec.History = history[n-1].Number
		}
		macro, err := compileFixtureRule(id, content, enabled, idx)
		if err != nil {
			return nil, err
		}
		out = append(out, desiredRule{id: id, record: rec, history: history, macro: macro})
	}
	return out, nil
}

// compileFixtureRule компилирует правило набора. Включённое правило вне справочника хранится
// в записи как есть, а макрос получает выключенным, без шагов вне справочника (план 3.3, раздел 3.7).
func compileFixtureRule(id string, content rulecomp.Content, enabled bool, idx rulecomp.Index) (*logicpb.MacroConfig, error) {
	if enabled && len(rulecomp.Check(content, true, idx)) > 0 {
		off := maps.Clone(content)
		off["enabled"] = false
		macro, err := rulecomp.Compile(id, off, idx)
		if err != nil {
			return nil, fmt.Errorf("сброс правил: %s вне справочника не компилируется выключенным: %w", id, err)
		}
		return macro, nil
	}
	macro, err := rulecomp.Compile(id, content, idx)
	if err != nil {
		return nil, fmt.Errorf("сброс правил: %s не компилируется: %w", id, err)
	}
	return proto.Clone(macro).(*logicpb.MacroConfig), nil
}

// sameRecord сравнивает запись стенда с набором без версии, захвата и служебной ревизии.
// Захват и отметка refused — расхождение: сброс их снимает.
func sameRecord(have, want rules.Record) bool {
	if have.Pending != nil || have.Refused != nil || have.Version() == "" {
		return false
	}
	have.Epoch, have.N, have.Revision = "", 0, ""
	want.Epoch, want.N, want.Revision = "", 0, ""
	a, errA := json.Marshal(have)
	b, errB := json.Marshal(want)
	return errA == nil && errB == nil && sameJSON(a, b)
}

// sameJSON сравнивает два JSON по значению: порядок ключей не важен.
func sameJSON(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	ca, _ := json.Marshal(x)
	cb, _ := json.Marshal(y)
	return bytes.Equal(ca, cb)
}

func fixtureTime(v any) (time.Time, error) {
	s, _ := v.(string)
	if strings.TrimSpace(s) == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339, s)
}

func newEpoch() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// ResetCatalog — справочник правил набора по fixturePatch (ADR-023): до сброса правил, чтобы правила
// набора вне суженного справочника легли выключенными. Пишется системной учёткой.
func (r *Rules) ResetCatalog(ctx context.Context, patch json.RawMessage) error {
	if r.Store == nil {
		return errors.New("сброс справочника правил: нет RulesStore")
	}
	do := r.Do
	if do == nil {
		do = func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
	}
	return do(ctx, func(ctx context.Context) error { return rules.ResetCatalog(ctx, r.Store, r.Fixture, patch) })
}
