package standreset

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"configurator-backend/internal/access"
	"configurator-backend/internal/caps"
	"configurator-backend/internal/ngp"
)

// memKV — SharedKV в памяти с ревизиями и EConflict, как у NGP: пустая ревизия создаёт
// отсутствующую запись, иначе ревизия должна совпасть.
type memKV struct {
	records map[string]ngp.KVRecord
	rev     int
	// beforeCommit, если задан, вызывается перед каждым коммитом (гонка с другим экземпляром).
	beforeCommit func(m *memKV)
	commits      int
	// staleReads — сколько следующих чтений StateKey отдают ревизию на единицу старше настоящей:
	// снимок ConfigRepo отстаёт от Consul (Н-87, docs/dev-notes/ngp-ответы-стенд-с2.md).
	staleReads int
}

func newMemKV() *memKV { return &memKV{records: map[string]ngp.KVRecord{}} }

func (m *memKV) put(key, value string) {
	m.rev++
	m.records[key] = ngp.KVRecord{Key: key, Revision: strconv.Itoa(m.rev), Value: []byte(value)}
}

func (m *memKV) KVGet(_ context.Context, items []ngp.KVRecord, stripped bool) ([]ngp.KVRecord, error) {
	var out []ngp.KVRecord
	if len(items) == 0 {
		for _, r := range m.records {
			if stripped {
				r = ngp.KVRecord{Key: r.Key}
			}
			out = append(out, r)
		}
		return out, nil
	}
	for _, item := range items {
		if r, ok := m.records[item.Key]; ok {
			if item.Key == StateKey && m.staleReads > 0 {
				m.staleReads--
				old, _ := strconv.Atoi(r.Revision)
				r.Revision = strconv.Itoa(old - 1)
			}
			out = append(out, r)
		} else {
			out = append(out, ngp.KVRecord{Key: item.Key})
		}
	}
	return out, nil
}

func (m *memKV) KVCommitBatch(_ context.Context, set []ngp.KVRecord, remove []string) (ngp.KVCommitResult, error) {
	m.commits++
	if m.beforeCommit != nil {
		m.beforeCommit(m)
	}
	for _, r := range set {
		if cur, ok := m.records[r.Key]; ok != (r.Revision != "") || (ok && cur.Revision != r.Revision) {
			return ngp.KVCommitResult{Conflict: true}, nil
		}
	}
	for _, key := range remove {
		delete(m.records, key)
	}
	for _, r := range set {
		m.put(r.Key, string(r.Value))
	}
	return ngp.KVCommitResult{}, nil
}

func newKV(store KVStore) *KV {
	return &KV{Store: store, Do: func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) },
		Sleep: func(ctx context.Context, _ time.Duration) error { return ctx.Err() }}
}

// recordPauses подменяет паузы сброса записью их длительностей.
func recordPauses(k *KV) *[]time.Duration {
	var pauses []time.Duration
	k.Sleep = func(ctx context.Context, d time.Duration) error {
		pauses = append(pauses, d)
		return ctx.Err()
	}
	return &pauses
}

// Г-5: снимок NGP отдаёт отставшую ревизию, коммит с ней — EConflict. Сброс ждёт паузу и
// читает запись заново, а не повторяет немедленно (Н-89).
func TestKVResetWaitsAndRereadsWhenSnapshotLags(t *testing.T) {
	m := newMemKV()
	m.put(StateKey, `{"v":1,"generation":4,"at":"x"}`)
	m.staleReads = 2
	k := newKV(m)
	pauses := recordPauses(k)
	if err := k.Reset(t.Context(), "one-domain", nil, ""); err != nil {
		t.Fatal(err)
	}
	state, _ := k.State(t.Context())
	if state.Generation != 5 || m.commits != 3 {
		t.Fatalf("поколение %d, коммитов %d", state.Generation, m.commits)
	}
	if want := []time.Duration{time.Second, 2 * time.Second}; !slices.Equal(*pauses, want) {
		t.Fatalf("паузы %v, ждали %v", *pauses, want)
	}
}

func TestKVResetGivesUpAfterBackoff(t *testing.T) {
	m := newMemKV()
	m.put(StateKey, `{"v":1,"generation":4,"at":"x"}`)
	m.staleReads = 1000
	k := newKV(m)
	pauses := recordPauses(k)
	err := k.Reset(t.Context(), "one-domain", nil, "")
	if err == nil || !strings.Contains(err.Error(), "EConflict") {
		t.Fatalf("ошибка: %v", err)
	}
	if m.commits != len(kvResetBackoff)+1 || !slices.Equal(*pauses, kvResetBackoff) {
		t.Fatalf("коммитов %d, паузы %v", m.commits, *pauses)
	}
}

func TestKVResetPauseStopsOnCancel(t *testing.T) {
	m := newMemKV()
	m.put(StateKey, `{"v":1,"generation":4,"at":"x"}`)
	m.staleReads = 1000
	k := newKV(m)
	ctx, cancel := context.WithCancel(t.Context())
	k.Sleep = func(context.Context, time.Duration) error { cancel(); return context.Canceled }
	if err := k.Reset(ctx, "one-domain", nil, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("ошибка: %v", err)
	}
	if m.commits != 1 {
		t.Fatalf("коммитов после отмены: %d", m.commits)
	}
}

func TestKVStateWithoutRecordIsGenerationZero(t *testing.T) {
	state, err := newKV(newMemKV()).State(t.Context())
	if err != nil || !reflect.DeepEqual(state, State{}) {
		t.Fatalf("%+v %v", state, err)
	}
}

func TestKVResetBumpsGenerationClearsKeysAndKeepsActor(t *testing.T) {
	m := newMemKV()
	m.put("ops/1", "{}")
	m.put("ids/camera/5", "{}")
	m.put("discovery/domains/10000001-0000-4000-8000-000000000000", "{}")
	k := newKV(m)
	for i, actor := range []string{"root2", ""} {
		if err := k.Reset(t.Context(), "one-domain", nil, actor); err != nil {
			t.Fatal(err)
		}
		state, err := k.State(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if state.Generation != uint64(i+1) || state.Actor != actor {
			t.Fatalf("сброс %d: %+v", i+1, state)
		}
	}
	if len(m.records) != 1 {
		t.Fatalf("после сброса остались ключи: %v", m.records)
	}
	var value map[string]any
	if err := json.Unmarshal(m.records[StateKey].Value, &value); err != nil || value["v"] != float64(1) || value["at"] == "" {
		t.Fatalf("запись состояния: %s %v", m.records[StateKey].Value, err)
	}
}

func TestKVResetRetriesOnConflict(t *testing.T) {
	m := newMemKV()
	k := newKV(m)
	raced := false
	m.beforeCommit = func(m *memKV) {
		if !raced {
			raced = true
			m.put(StateKey, `{"v":1,"generation":7,"at":"x"}`) // другой экземпляр успел сбросить
		}
	}
	if err := k.Reset(t.Context(), "one-domain", nil, ""); err != nil {
		t.Fatal(err)
	}
	state, _ := k.State(t.Context())
	if state.Generation != 8 || m.commits != 2 {
		t.Fatalf("поколение %d, коммитов %d", state.Generation, m.commits)
	}
}

func TestKVResetRefusesUnknownFixtureAndUnappliedPatch(t *testing.T) {
	m := newMemKV()
	k := newKV(m)
	if err := k.Reset(t.Context(), "large", nil, ""); !errors.Is(err, ErrUnknownFixture) {
		t.Fatalf("large: %v", err)
	}
	for _, patch := range []string{`{"units":[]}`, `{"stand":{"hiddenIds":"x"}}`, `{"stand":{"hiddenIds":[1]}}`, `[1]`} {
		if err := k.Reset(t.Context(), "one-domain", json.RawMessage(patch), ""); !errors.Is(err, ErrBadPatch) {
			t.Fatalf("%s: %v", patch, err)
		}
	}
	for _, patch := range []string{`null`, `{}`, `{"devices":[]}`, `{"stand":{"sparsePages":true}}`, `{"timezone":"UTC"}`, `{"stand":{"hiddenIds":["x"]}}`} {
		if err := k.Reset(t.Context(), "one-domain", json.RawMessage(patch), ""); err != nil {
			t.Fatalf("%s: %v", patch, err)
		}
	}
	if m.commits != 6 {
		t.Fatalf("коммитов %d: отклонённый сброс не должен писать", m.commits)
	}
}

func TestKVStateRejectsUnknownSchema(t *testing.T) {
	m := newMemKV()
	m.put(StateKey, `{"v":2,"generation":3}`)
	if _, err := newKV(m).State(t.Context()); err == nil {
		t.Fatal("ожидали ошибку версии схемы")
	}
}

// loginsFunc — LoginChecker из функции.
type loginsFunc func(login string) (bool, error)

func (f loginsFunc) LoginExists(_ context.Context, login string) (bool, error) { return f(login) }

// План С, 3.4: неизвестный actAs — 404 (ErrUnknownFixture), состояние стенда прежнее.
func TestKVResetUnknownActAsKeepsState(t *testing.T) {
	store := newMemKV()
	kv := newKV(store)
	kv.Logins = loginsFunc(func(login string) (bool, error) { return login == "root2", nil })
	if err := kv.Reset(t.Context(), "one-domain", nil, "root2"); err != nil {
		t.Fatal(err)
	}
	commits := store.commits
	err := kv.Reset(t.Context(), "one-domain", nil, "no-such-login")
	if !errors.Is(err, ErrUnknownLogin) || !errors.Is(err, ErrUnknownFixture) {
		t.Fatalf("err = %v, ожидали ErrUnknownLogin (он же ErrUnknownFixture для 404)", err)
	}
	if store.commits != commits {
		t.Fatalf("неизвестный actAs закоммитил SharedKV: %d → %d", commits, store.commits)
	}
	state, err := kv.State(t.Context())
	if err != nil || state.Actor != "root2" || state.Generation != 1 {
		t.Fatalf("состояние после отказа = %+v %v", state, err)
	}
}

// Сбой проверки логина — не «логина нет»: ошибка без ErrUnknownLogin (503, а не 404).
func TestKVResetLoginCheckFailureIsNot404(t *testing.T) {
	kv := newKV(newMemKV())
	kv.Logins = loginsFunc(func(string) (bool, error) { return false, errors.New("NGP недоступен") })
	err := kv.Reset(t.Context(), "one-domain", nil, "root2")
	if err == nil || errors.Is(err, ErrUnknownFixture) {
		t.Fatalf("err = %v", err)
	}
}

// В-85: fixturePatch.timezone пишется в состояние стенда только на этот сброс.
func TestKVResetTimezonePatch(t *testing.T) {
	kv := newKV(newMemKV())
	if err := kv.Reset(t.Context(), "one-domain", json.RawMessage(`{"timezone":"UTC"}`), ""); err != nil {
		t.Fatal(err)
	}
	if state, err := kv.State(t.Context()); err != nil || state.Timezone != "UTC" {
		t.Fatalf("после патча: %+v %v", state, err)
	}
	if err := kv.Reset(t.Context(), "one-domain", nil, ""); err != nil {
		t.Fatal(err)
	}
	if state, err := kv.State(t.Context()); err != nil || state.Timezone != "" {
		t.Fatalf("следующий сброс без патча: %+v %v", state, err)
	}
}

// В-81: stand.hiddenIds пишется в состояние стенда только на этот сброс.
func TestKVResetHiddenIDsPatch(t *testing.T) {
	kv := newKV(newMemKV())
	if err := kv.Reset(t.Context(), "one-domain", json.RawMessage(`{"stand":{"hiddenIds":["a","b"],"sparsePages":true}}`), ""); err != nil {
		t.Fatal(err)
	}
	if state, err := kv.State(t.Context()); err != nil || !slices.Equal(state.HiddenIDs, []string{"a", "b"}) {
		t.Fatalf("после патча: %+v %v", state, err)
	}
	if err := kv.Reset(t.Context(), "one-domain", nil, ""); err != nil {
		t.Fatal(err)
	}
	if state, err := kv.State(t.Context()); err != nil || len(state.HiddenIDs) != 0 {
		t.Fatalf("следующий сброс без патча: %+v %v", state, err)
	}
}

// В-114: stand.exportGrant пишется в состояние стенда только на этот сброс.
func TestKVResetExportGrantPatch(t *testing.T) {
	kv := newKV(newMemKV())
	patch := `{"stand":{"exportGrant":{"allowed":false,"passwordRequired":true,"privacyForced":true,"refusal":"нет"}}}`
	if err := kv.Reset(t.Context(), "one-domain", json.RawMessage(patch), ""); err != nil {
		t.Fatal(err)
	}
	state, err := kv.State(t.Context())
	if err != nil || state.ExportGrant == nil {
		t.Fatalf("после патча: %+v %v", state, err)
	}
	grant := state.ExportGrant
	if *grant.Allowed || !*grant.PasswordRequired || !*grant.PrivacyForced || *grant.Refusal != "нет" {
		t.Fatalf("exportGrant = %+v", grant)
	}
	if err := kv.Reset(t.Context(), "one-domain", nil, ""); err != nil {
		t.Fatal(err)
	}
	if state, err := kv.State(t.Context()); err != nil || state.ExportGrant != nil {
		t.Fatalf("следующий сброс без патча: %+v %v", state, err)
	}
}

// Поля exportGrant, которые стенд не исполняет (надзор), — отказ, а не молчаливый пропуск.
func TestKVResetExportPatchRefusals(t *testing.T) {
	kv := newKV(newMemKV())
	for _, patch := range []string{
		`{"stand":{"exportGrant":{"supervisorRequired":true}}}`, `{"stand":{"exportGrant":3}}`, `{"stand":{"exportGrant":null}}`,
		`{"stand":{"exportFail":{"a":"unreachable"}}}`, `{"exports":{}}`, `{"exports":null}`,
	} {
		if err := kv.Reset(t.Context(), "one-domain", json.RawMessage(patch), ""); !errors.Is(err, ErrBadPatch) {
			t.Fatalf("%s: %v", patch, err)
		}
	}
	if err := kv.Reset(t.Context(), "one-domain", json.RawMessage(`{"exports":[{"id":"x"}]}`), ""); err != nil {
		t.Fatalf("exports: %v", err)
	}
}

func TestKVResetBadTimezoneIsBadPatch(t *testing.T) {
	for _, patch := range []string{`{"timezone":"Mars/Base"}`, `{"timezone":3}`, `{"timezone":""}`} {
		if err := newKV(newMemKV()).Reset(t.Context(), "one-domain", json.RawMessage(patch), ""); !errors.Is(err, ErrBadPatch) {
			t.Errorf("%s: err = %v, ожидали ErrBadPatch", patch, err)
		}
	}
}

type aliasObjects map[string]string

func (a aliasObjects) Reset(context.Context) (map[string]string, error) { return a, nil }

// В-84 (Р-1): псевдонимы детекторов идут в запись состояния, и любой экземпляр получает их
// при чтении State через крючок Aliases. Сброс без псевдонимов снимает таблицу.
func TestKVResetStoresAliasesAndStateAppliesThem(t *testing.T) {
	m := newMemKV()
	k := newKV(m)
	var applied []map[string]string
	k.Aliases = func(a map[string]string) { applied = append(applied, a) }
	k.Objects = aliasObjects{"hosts/Node1/AVDetector.6": "5cc90fec-4e31-5d5f-819b-3be6f86277c8"}
	if err := k.Reset(t.Context(), "one-domain", nil, ""); err != nil {
		t.Fatal(err)
	}
	other := newKV(m)
	var seen map[string]string
	other.Aliases = func(a map[string]string) { seen = a }
	if _, err := other.State(t.Context()); err != nil {
		t.Fatal(err)
	}
	if seen["hosts/Node1/AVDetector.6"] != "5cc90fec-4e31-5d5f-819b-3be6f86277c8" || len(seen) != 1 {
		t.Fatalf("другой экземпляр получил %v", seen)
	}
	if len(applied) == 0 || len(applied[len(applied)-1]) != 1 {
		t.Fatalf("экземпляр сброса применил %v", applied)
	}
	k.Objects = aliasObjects{}
	if err := k.Reset(t.Context(), "one-domain", nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := other.State(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 0 {
		t.Fatalf("после сброса без псевдонимов: %v", seen)
	}
}

// ПС-5 (api-access.js:391): fixturePatch.reference.capabilities.features меняет признаки
// в записи access/reference на этот сброс; пустые access.catalogs/groups стенд
// принимает — сброс их и так не загружает (П-32-2, П-32-3); непустые — отклоняет.
func TestKVResetReferenceFeaturesAndEmptyAccessPatch(t *testing.T) {
	m := newMemKV()
	k := newKV(m)
	patch := `{"reference":{"capabilities":{"features":[]}},"access":{"catalogs":[],"groups":[]}}`
	if err := k.Reset(t.Context(), "one-domain", json.RawMessage(patch), ""); err != nil {
		t.Fatal(err)
	}
	record, ok := m.records[access.ReferenceKey]
	if !ok {
		t.Fatal("нет записи access/reference после патча признаков")
	}
	var value struct {
		V        int             `json:"v"`
		Access   json.RawMessage `json:"access"`
		Features []string        `json:"features"`
	}
	if err := json.Unmarshal(record.Value, &value); err != nil || value.V != 1 || len(value.Access) < 3 || value.Features == nil || len(value.Features) != 0 {
		t.Fatalf("запись access/reference = %s (%v)", record.Value, err)
	}
	if err := k.Reset(t.Context(), "one-domain", nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.records[access.ReferenceKey]; ok {
		t.Fatal("следующий сброс без патча оставил признаки патча")
	}
	for _, bad := range []string{
		`{"access":{"groups":[{"id":"g"}]}}`, `{"access":{"roles":[]}}`, `{"access":{"streamGrants":[]}}`, `{"reference":{"access":{"levels":{}}}}`,
		`{"reference":{"access":{"policyFields":["pwdHistory"]}}}`, `{"reference":{"access":{"policyFields":"x"}}}`,
		`{"reference":{"capabilities":{"features":"x"}}}`, `{"reference":{"capabilities":{"other":[]}}}`,
	} {
		if err := k.Reset(t.Context(), "one-domain", json.RawMessage(bad), ""); !errors.Is(err, ErrBadPatch) {
			t.Fatalf("%s: %v", bad, err)
		}
	}
}

// Т7 смены пина 0.90.0: fixturePatch.reference.access — копия набора с policyFields
// (../consolem/tests/api-access.js:769) — ставит policyFields в запись access/reference на этот сброс.
func TestKVResetPolicyFields(t *testing.T) {
	ref, err := caps.Reference()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Access map[string]json.RawMessage `json:"access"`
	}
	if err := json.Unmarshal(ref, &doc); err != nil {
		t.Fatal(err)
	}
	delete(doc.Access, "policyFields")
	doc.Access["policyFields"] = json.RawMessage(`["pwdMinLength"]`)
	section, _ := json.Marshal(doc.Access)
	m := newMemKV()
	k := newKV(m)
	if err := k.Reset(t.Context(), "one-domain", json.RawMessage(`{"reference":{"access":`+string(section)+`}}`), ""); err != nil {
		t.Fatal(err)
	}
	var value struct {
		Access struct {
			PolicyFields []string            `json:"policyFields"`
			Levels       map[string][]string `json:"levels"`
		} `json:"access"`
	}
	if err := json.Unmarshal(m.records[access.ReferenceKey].Value, &value); err != nil || !slices.Equal(value.Access.PolicyFields, []string{"pwdMinLength"}) || len(value.Access.Levels) == 0 {
		t.Fatalf("запись access/reference = %s (%v)", m.records[access.ReferenceKey].Value, err)
	}
}

// Ключи rules/ сброс стенда не стирает: их приводит к набору Rules.Reset вместе с макросами.
func TestKVResetKeepsRuleKeys(t *testing.T) {
	m := newMemKV()
	m.put("ops/1", "{}")
	m.put("rules/70000099-0000-4000-8000-000000000000", "{}")
	m.put("rules/70000099-0000-4000-8000-000000000000/v/1", "{}")
	if err := newKV(m).Reset(t.Context(), "one-domain", nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.records["ops/1"]; ok {
		t.Fatal("ops/1 не удалён")
	}
	for _, key := range []string{"rules/70000099-0000-4000-8000-000000000000", "rules/70000099-0000-4000-8000-000000000000/v/1"} {
		if _, ok := m.records[key]; !ok {
			t.Errorf("сброс стенда удалил %s", key)
		}
	}
}

// ПС-1 приёмки 3.3: справочник правил из fixturePatch применяет ResetCatalog (rulecomp.Restrict),
// поэтому сброс стенда принимает его ключи; виду можно менять только actions и events.
func TestKVResetAcceptsRuleCatalogPatch(t *testing.T) {
	fixture := `{"kinds":[{"kind":"camera","schema":{"type":"object"},"actions":[{"id":"record","params":{"properties":{"afterSec":{}}}},{"id":"preset"}],"events":[{"id":"motion"}]},{"kind":"server","actions":[]}]}`
	kv := newKV(newMemKV())
	kv.RulesFixture = []byte(fixture)
	for _, patch := range []string{
		`{"kinds":[{"kind":"camera","schema":{"type":"object"},"actions":[{"id":"record","params":{"properties":{"afterSec":{}}}}],"events":[{"id":"motion"}]},{"kind":"server","actions":[]}]}`,
		`{"kinds":[{"kind":"camera","schema":{"type":"object"},"actions":[{"id":"record","params":{"properties":{}}}],"events":[]}]}`,
		`{"reference":{"ruleActions":[],"ruleStarts":["manual"],"ruleConditions":[],"ruleControls":[],"ruleChecks":[{"what":"online"}],"ruleFeatures":[],"templateVars":[],"ruleTargets":{"areas":[],"fromEvent":false}}}`,
		`{"reference":{"capabilities":{"features":[]},"ruleActions":[]}}`,
	} {
		if err := kv.Reset(t.Context(), "one-domain", json.RawMessage(patch), ""); err != nil {
			t.Errorf("%s: %v", patch, err)
		}
	}
	for _, patch := range []string{
		`{"kinds":[{"kind":"camera","schema":{"type":"string"},"actions":[],"events":[]}]}`,
		`{"kinds":[{"kind":"camera","actions":[],"events":[]}]}`,
		`{"kinds":[{"kind":"relay","actions":[]}]}`,
		`{"kinds":{}}`, `{"kinds":[1]}`,
		`{"reference":{"limits":{}}}`, `{"reference":{"ruleCrossDomainActions":["preset"]}}`,
		`{"reference":{"ruleTargets":{"areaLayouts":{}}}}`, `{"reference":{"ruleActions":{}}}`,
	} {
		if err := kv.Reset(t.Context(), "one-domain", json.RawMessage(patch), ""); !errors.Is(err, ErrBadPatch) {
			t.Errorf("%s: err = %v, ожидали ErrBadPatch", patch, err)
		}
	}
	if err := newKV(newMemKV()).Reset(t.Context(), "one-domain", json.RawMessage(`{"kinds":[]}`), ""); !errors.Is(err, ErrBadPatch) {
		t.Errorf("kinds без набора правил: err = %v, ожидали ErrBadPatch", err)
	}
}

// Т10: прогрев и частичный ответ на стенде NGP — в записи состояния; поколение и actor не меняются,
// сброс их снимает.
func TestKVWarmupAndPartialKeepGenerationAndResetClears(t *testing.T) {
	m := newMemKV()
	k := newKV(m)
	if err := k.Reset(t.Context(), "one-domain", nil, "root2"); err != nil {
		t.Fatal(err)
	}
	until := time.Date(2026, 12, 9, 12, 0, 3, 0, time.UTC)
	if err := k.Warmup(t.Context(), until); err != nil {
		t.Fatal(err)
	}
	if err := k.Partial(t.Context(), json.RawMessage(`[{"what":"server","id":"s"}]`)); err != nil {
		t.Fatal(err)
	}
	state, err := k.State(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if state.Generation != 1 || state.Actor != "root2" || !state.WarmUntil.Equal(until) || string(state.Unavailable) != `[{"what":"server","id":"s"}]` {
		t.Fatalf("после флагов: %+v", state)
	}
	if err := k.Partial(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if state, _ := k.State(t.Context()); len(state.Unavailable) != 0 {
		t.Fatalf("пустой список: %+v", state)
	}
	if err := k.Reset(t.Context(), "one-domain", nil, ""); err != nil {
		t.Fatal(err)
	}
	if state, _ := k.State(t.Context()); !state.WarmUntil.IsZero() || len(state.Unavailable) != 0 || state.Generation != 2 {
		t.Fatalf("после сброса: %+v", state)
	}
}

func TestKVWarmupRetriesOnConflict(t *testing.T) {
	m := newMemKV()
	k := newKV(m)
	if err := k.Reset(t.Context(), "one-domain", nil, ""); err != nil {
		t.Fatal(err)
	}
	raced := false
	m.beforeCommit = func(m *memKV) {
		if !raced {
			raced = true
			m.put(StateKey, `{"v":1,"generation":5,"at":"x"}`)
		}
	}
	until := time.Date(2026, 12, 9, 12, 0, 3, 0, time.UTC)
	if err := k.Warmup(t.Context(), until); err != nil {
		t.Fatal(err)
	}
	if state, _ := k.State(t.Context()); state.Generation != 5 || !state.WarmUntil.Equal(until) {
		t.Fatalf("после гонки: %+v", state)
	}
}

// Т13: testActAs на стенде NGP — actor записи состояния; поколение и флаги не меняются; логин проверяется.
func TestKVActAsKeepsGeneration(t *testing.T) {
	k := newKV(newMemKV())
	k.Logins = loginsFunc(func(login string) (bool, error) { return login == "root2", nil })
	if err := k.Reset(t.Context(), "one-domain", nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := k.ActAs(t.Context(), "root2"); err != nil {
		t.Fatal(err)
	}
	if state, _ := k.State(t.Context()); state.Generation != 1 || state.Actor != "root2" {
		t.Fatalf("после act-as: %+v", state)
	}
	if err := k.ActAs(t.Context(), "nobody"); !errors.Is(err, ErrUnknownLogin) {
		t.Fatalf("неизвестный логин: %v", err)
	}
	if state, _ := k.State(t.Context()); state.Actor != "root2" {
		t.Fatalf("после отказа: %+v", state)
	}
}
