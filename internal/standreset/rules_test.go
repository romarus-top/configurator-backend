package standreset

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/rulecomp"
	"configurator-backend/internal/rules"
	"configurator-backend/internal/sse"
	"configurator-backend/tests/fakengp/data"
)

const (
	fxRuleNight   = "70000001-0000-4000-8000-000000000000" // 4 строки ruleVersions
	fxRuleAsk     = "70000003-0000-4000-8000-000000000000" // включено, шаг ask вне справочника
	foreignMacro  = "10000000-0000-4000-8000-0000000000f1"
	fxRulesCount  = 7
	fxDomainUID   = "10000001-0000-4000-8000-000000000000"
	fxServerUID   = "20000001-0000-4000-8000-000000000000"
	fxFolderUID   = "40000000-0000-4000-8000-000000000000"
	fxCameraIndex = "30000013-0000-4000-8000-000000000000"
)

// rulesIndex — индекс целей правил набора: камеры, папка, домен, сервер (как internal/rulecomp/rulecomp_test.go:51-77).
type rulesIndex struct{}

func (rulesIndex) Object(uid string) (rulecomp.Object, bool) {
	switch uid {
	case fxFolderUID:
		return rulecomp.Object{UID: uid, Kind: "folder", GroupGUID: "group-folder", DomainUID: fxDomainUID}, true
	case fxDomainUID:
		return rulecomp.Object{UID: uid, Kind: "domain", DomainUID: fxDomainUID}, true
	case fxServerUID:
		return rulecomp.Object{UID: uid, Kind: "server", NodeName: "Node1", DomainUID: fxDomainUID}, true
	}
	if len(uid) > 0 && uid[0] == '3' {
		return rulecomp.Object{UID: uid, Kind: "camera", AccessPoint: "ap/" + uid, DeviceAccessPoint: "device/" + uid,
			TelemetryAccessPoint: "telemetry/" + uid, DomainUID: fxDomainUID}, true
	}
	return rulecomp.Object{}, false
}

func (rulesIndex) Detectors(cameraUID string) []rulecomp.Detector {
	return []rulecomp.Detector{{UID: "detector-" + cameraUID, AccessPoint: "det/" + cameraUID, Type: "motion"}}
}

func (rulesIndex) FolderMembers(string) []string { return []string{fxCameraIndex} }

func (rulesIndex) DomainNodes(string) []rulecomp.Node {
	return []rulecomp.Node{{UID: fxServerUID, Name: "Node1", AccessPoint: "hosts/Node1"}}
}

// countingRules — RulesStore с подсчётом записей в NGP и SharedKV.
type countingRules struct {
	*ngp.Conn
	changes  int
	kvWrites int
	kvKeys   []string
	// conflicts — сколько следующих KVCommitBatch ответить EConflict без записи (ПП-2 приёмки 3.4).
	conflicts int
}

func (c *countingRules) ChangeMacros(ctx context.Context, added, modified []ngp.Macro, removed []string) error {
	if len(added)+len(modified)+len(removed) > 0 {
		c.changes++
	}
	return c.Conn.ChangeMacros(ctx, added, modified, removed)
}

func (c *countingRules) KVCommitBatch(ctx context.Context, set []ngp.KVRecord, remove []string) (ngp.KVCommitResult, error) {
	c.kvWrites++
	c.kvKeys = nil
	for _, r := range set {
		c.kvKeys = append(c.kvKeys, r.Key)
	}
	c.kvKeys = append(c.kvKeys, remove...)
	if c.conflicts > 0 {
		c.conflicts--
		return ngp.KVCommitResult{Conflict: true}, nil
	}
	return c.Conn.KVCommitBatch(ctx, set, remove)
}

func newRulesReset(t *testing.T) (*Rules, *countingRules, context.Context) {
	t.Helper()
	conn, _, ctx := newAccessFakeServer(t)
	store := &countingRules{Conn: conn}
	epoch := 0
	return &Rules{
		Store: store, Fixture: data.OneDomain,
		Index: func(context.Context) (rulecomp.Index, error) { return rulesIndex{}, nil },
		Epoch: func() string { epoch++; return "e" + string(rune('0'+epoch)) },
	}, store, ctx
}

func readRuleKV(t *testing.T, ctx context.Context, conn *ngp.Conn) (map[string]rules.Record, map[string][]int) {
	t.Helper()
	all, err := conn.KVGet(ctx, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	records := map[string]rules.Record{}
	history := map[string][]int{}
	for _, kv := range all {
		id, number, ok := rules.ParseKey(kv.Key)
		if !ok {
			continue
		}
		if number > 0 {
			history[id] = append(history[id], number)
			continue
		}
		var rec rules.Record
		if err := json.Unmarshal(kv.Value, &rec); err != nil {
			t.Fatal(err)
		}
		records[id] = rec
	}
	return records, history
}

func TestResetLoadsFixtureRules(t *testing.T) {
	reset, store, ctx := newRulesReset(t)
	if err := reset.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	records, history := readRuleKV(t, ctx, store.Conn)
	if len(records) != fxRulesCount {
		t.Fatalf("записей правил = %d, ожидали %d", len(records), fxRulesCount)
	}
	found, notFound, err := store.Conn.BatchGetMacros(ctx, slices.Sorted(func(yield func(string) bool) {
		for id := range records {
			if !yield(id) {
				return
			}
		}
	}))
	if err != nil || len(notFound) > 0 {
		t.Fatalf("макросы правил: %v, нет %v", err, notFound)
	}
	for _, m := range found {
		rec := records[m.GetGuid()]
		if rec.MacroHash != rulecomp.Hash(m.MacroConfig) {
			t.Errorf("%s: macroHash %s не равен хэшу прочитанного макроса", m.GetGuid(), rec.MacroHash)
		}
		if rec.Version() == "" || rec.Content["name"] != m.GetName() {
			t.Errorf("%s: версия %q, имя записи %v, макроса %q", m.GetGuid(), rec.Version(), rec.Content["name"], m.GetName())
		}
		if _, leaked := rec.Content["version"]; leaked {
			t.Errorf("%s: поле сервера version в content", m.GetGuid())
		}
	}
	night := records[fxRuleNight]
	if night.History != 4 || !slices.Equal(history[fxRuleNight], []int{1, 2, 3, 4}) || night.Order != 1 || !night.Enabled {
		t.Errorf("правило набора с историей: history=%d строки=%v order=%d enabled=%v", night.History, history[fxRuleNight], night.Order, night.Enabled)
	}
	// Включённое правило вне справочника: запись включена, макрос выключен (план 3.3, раздел 3.7).
	ask := records[fxRuleAsk]
	for _, m := range found {
		if m.GetGuid() == fxRuleAsk && (m.GetMode().GetEnabled() || !ask.Enabled) {
			t.Errorf("ask: запись enabled=%v, макрос enabled=%v", ask.Enabled, m.GetMode().GetEnabled())
		}
	}
}

func TestStandResetRulesWritesOnlyDifference(t *testing.T) {
	reset, store, ctx := newRulesReset(t)
	if err := reset.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	before, _ := readRuleKV(t, ctx, store.Conn)
	store.changes, store.kvWrites = 0, 0
	if err := reset.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	if store.changes != 0 || store.kvWrites != 0 {
		t.Fatalf("повторный сброс без расхождений записал: ChangeMacros %d, SharedKV %d", store.changes, store.kvWrites)
	}
	// Правка одного макроса мимо бакенда: сброс приводит только его и его запись.
	found, _, err := store.Conn.BatchGetMacros(ctx, []string{fxRuleNight})
	if err != nil {
		t.Fatal(err)
	}
	edited := found[0]
	edited.Name = "правка мимо бакенда"
	if err := store.Conn.ChangeMacros(ctx, nil, []ngp.Macro{edited}, nil); err != nil {
		t.Fatal(err)
	}
	store.changes, store.kvWrites = 0, 0
	if err := reset.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	// Макрос вернулся к набору — хэш снова равен записи, SharedKV не пишется.
	if store.changes != 1 || store.kvWrites != 0 {
		t.Fatalf("сброс правки макроса: ChangeMacros %d, SharedKV %d (%v)", store.changes, store.kvWrites, store.kvKeys)
	}
	// Запись с отметкой refused (наблюдатель заметил правку) — сброс переписывает только её.
	all, err := store.Conn.KVGet(ctx, []ngp.KVRecord{{Key: rules.RecordKey(fxRuleNight)}}, false)
	if err != nil || len(all) != 1 {
		t.Fatalf("чтение записи: %v, %d", err, len(all))
	}
	rec := before[fxRuleNight]
	rec.N++
	rec.Refused = &rules.Refusal{Code: "external"}
	value, _ := json.Marshal(rec)
	if res, err := store.Conn.KVCommit(ctx, []ngp.KVRecord{{Key: all[0].Key, Revision: all[0].Revision, Value: value}}); err != nil || res.Conflict {
		t.Fatalf("отметка refused: %v %+v", err, res)
	}
	store.changes, store.kvWrites = 0, 0
	if err := reset.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	// Вместе с разницей сброс пишет метку ResetMarkKey тем же пакетом (П0-1).
	if store.changes != 0 || store.kvWrites != 1 || !slices.Equal(store.kvKeys, []string{rules.RecordKey(fxRuleNight), rules.ResetMarkKey}) {
		t.Fatalf("сброс записи: ChangeMacros %d, SharedKV %d, ключи %v", store.changes, store.kvWrites, store.kvKeys)
	}
	after, _ := readRuleKV(t, ctx, store.Conn)
	for id, got := range after {
		// Переписанная запись получает новую эпоху и снова версию набора (Seed).
		changed := got.Epoch != before[id].Epoch
		if changed != (id == fxRuleNight) || got.Version() != "1" {
			t.Errorf("%s: эпоха %s → %s, версия %s", id, before[id].Epoch, got.Epoch, got.Version())
		}
	}
	if after[fxRuleNight].Refused != nil {
		t.Error("сброс не снял refused")
	}
}

func TestResetKeepsForeignMacros(t *testing.T) {
	reset, store, ctx := newRulesReset(t)
	foreign := &logicpb.MacroConfig{Guid: foreignMacro, Name: "чужой",
		Mode: &logicpb.MacroMode{Enabled: true, Type: &logicpb.MacroMode_Common{Common: &logicpb.MacroModeCommon{}}}}
	if err := store.Conn.ChangeMacros(ctx, []ngp.Macro{{MacroConfig: foreign}}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := reset.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	// Правило бакенда вне набора (создано тестом): сброс удаляет его макрос, запись и историю.
	extra := "70000099-0000-4000-8000-000000000000"
	macro := &logicpb.MacroConfig{Guid: extra, Name: "лишнее",
		Mode: &logicpb.MacroMode{Type: &logicpb.MacroMode_Common{Common: &logicpb.MacroModeCommon{}}}}
	if err := store.Conn.ChangeMacros(ctx, []ngp.Macro{{MacroConfig: macro}}, nil, nil); err != nil {
		t.Fatal(err)
	}
	value, _ := json.Marshal(rules.Record{V: rules.RecordVersion, Epoch: "x", N: 1, Content: rulecomp.Content{"name": "лишнее"}, History: 1})
	line, _ := json.Marshal(rules.HistoryEntry{V: rules.RecordVersion, Number: 1})
	if res, err := store.Conn.KVCommit(ctx, []ngp.KVRecord{{Key: rules.RecordKey(extra), Value: value}, {Key: rules.HistoryKey(extra, 1), Value: line}}); err != nil || res.Conflict {
		t.Fatalf("засев лишнего правила: %v %+v", err, res)
	}
	if err := reset.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	found, notFound, err := store.Conn.BatchGetMacros(ctx, []string{foreignMacro, extra})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].GetGuid() != foreignMacro || !slices.Equal(notFound, []string{extra}) {
		t.Fatalf("после сброса: найдены %d, нет %v — чужой макрос должен остаться, лишнее правило — уйти", len(found), notFound)
	}
	records, history := readRuleKV(t, ctx, store.Conn)
	if _, ok := records[extra]; ok || len(history[extra]) > 0 {
		t.Fatal("запись или история лишнего правила остались")
	}
	if _, ok := records[foreignMacro]; ok || len(records) != fxRulesCount {
		t.Fatalf("записей %d; у чужого макроса записи быть не должно", len(records))
	}
}

// Засев читается сервисом правил X19: версия, история и id строк из набора (формат internal/rules/record.go).
func TestResetRulesReadableByService(t *testing.T) {
	reset, store, ctx := newRulesReset(t)
	if err := reset.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	service := rules.New(store.Conn, store.Conn, nil)
	rule, err := service.Get(ctx, ngp.Session{}, fxRuleNight, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rule["name"] != "Охрана входа ночью" || rule["order"] != 1 || rule["version"] == "" || rule["status"] != nil && rule["status"].(*rules.RuleStatus).State == "refused" {
		t.Fatalf("правило набора: %v", rule)
	}
	versions, err := service.Versions(ctx, ngp.Session{}, fxRuleNight, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 4 || versions[0].ID != "f0000001-0005-4000-8000-000000000000" || versions[3].Number != 4 {
		t.Fatalf("история набора: %+v", versions)
	}
	list, err := service.List(ctx, ngp.Session{}, nil)
	if err != nil || len(list) != fxRulesCount {
		t.Fatalf("listRules: %d правил, %v", len(list), err)
	}
}

type pollEvents struct{ messages []sse.Message }

func (p *pollEvents) PublishAll(message sse.Message) { p.messages = append(p.messages, message) }

// clearRuleKV — сброс подделки: SharedKV очищен, правила набора бакенд ещё не записал
// (tests/fakengp/control.go:180; internal/httpapi/testsupport.go:294-309).
func clearRuleKV(t *testing.T, ctx context.Context, conn *ngp.Conn) {
	t.Helper()
	all, err := conn.KVGet(ctx, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	remove := []string{}
	for _, kv := range all {
		remove = append(remove, kv.Key)
	}
	if _, err := conn.KVCommitBatch(ctx, nil, remove); err != nil {
		t.Fatal(err)
	}
}

// П0-1 (приёмка 3.3, T10): опрос правил другого экземпляра, попавший между очисткой SharedKV
// и записью правил набора, не шлёт в потоки разницу сброса — ни entity.deleted, ни entity.created.
func TestStandResetBetweenPollsPublishesNothing(t *testing.T) {
	reset, store, ctx := newRulesReset(t)
	if err := reset.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	observer := rules.New(store.Conn, store.Conn, nil)
	events := &pollEvents{}
	observer.Publisher = events
	poll := func() {
		t.Helper()
		if err := observer.Poll(ctx, nil); err != nil {
			t.Fatal(err)
		}
	}
	poll()
	clearRuleKV(t, ctx, store.Conn)
	poll()
	if err := reset.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	poll()
	if len(events.messages) != 0 {
		t.Fatalf("сброс между опросами дал события: %v", events.messages)
	}
}

// Правило набора, удалённое прошлым тестом, сброс возвращает молча: entity.deleted был правкой
// до сброса, а entity.created — разница сброса.
func TestStandResetRestoresDeletedRuleSilently(t *testing.T) {
	reset, store, ctx := newRulesReset(t)
	if err := reset.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	observer := rules.New(store.Conn, store.Conn, nil)
	events := &pollEvents{}
	observer.Publisher = events
	if err := observer.Poll(ctx, nil); err != nil {
		t.Fatal(err)
	}
	service := rules.New(store.Conn, store.Conn, nil)
	rule, err := service.Get(ctx, ngp.Session{}, fxRuleNight, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Delete(ctx, ngp.Session{}, fxRuleNight, rule["version"].(string)); err != nil {
		t.Fatal(err)
	}
	if err := observer.Poll(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if len(events.messages) != 1 || events.messages[0]["type"] != "entity.deleted" {
		t.Fatalf("удаление до сброса: %v", events.messages)
	}
	if err := reset.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	if err := observer.Poll(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if len(events.messages) != 1 {
		t.Fatalf("сброс вернул правило с событием: %v", events.messages[1:])
	}
}

// ПП-1 (приёмка 3.3): mute — поле Rule, а не RuleContent (C/api/openapi.json, схема RuleContent).
// Сброс не кладёт его в Record.Content, иначе updateRules отклоняет правило набора как
// «неизвестное поле правила» (internal/rules/read.go:295-298) — VALIDATION_FAILED вместо записи.
func TestResetRuleContentHasNoServerFields(t *testing.T) {
	reset, store, ctx := newRulesReset(t)
	if err := reset.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	records, _ := readRuleKV(t, ctx, store.Conn)
	if len(records) == 0 {
		t.Fatal("сброс не записал правил")
	}
	for id, rec := range records {
		for _, k := range []string{"mute", "id", "version", "order", "status", "createdAt", "createdBy", "changedAt", "changedBy"} {
			if _, ok := rec.Content[k]; ok {
				t.Errorf("%s: в Record.Content есть серверное поле %q", id, k)
			}
		}
	}
}

func TestRulesResetAppliesFixturePatchRules(t *testing.T) {
	reset, store, ctx := newRulesReset(t)
	patch := json.RawMessage(`{"rules":[{"id":"70000003-0000-4000-8000-000000000000","name":"Патч","enabled":true,"start":"manual","runMode":"manual","triggers":[],"conditions":[],"windowSec":0,"repeat":"skip","steps":[{"type":"unitAction","action":"arm","target":{"include":[{"area":"device","uid":"30000001-0000-4000-8000-000000000000"}],"exclude":[],"gone":[],"fromEvent":false},"params":{}}],"owner":"admin","purpose":"","serverId":"20000001-0000-4000-8000-000000000000","runAsRoleId":null,"allowChain":true,"createdAt":"2026-09-12T07:30:00Z","createdBy":"admin","changedAt":"2026-10-09T14:12:00Z","changedBy":"admin","mute":null,"order":1,"version":"1"}]}`)
	if err := reset.ResetPatch(ctx, patch); err != nil {
		t.Fatal(err)
	}
	records, _ := readRuleKV(t, ctx, store.Conn)
	rec, ok := records["70000003-0000-4000-8000-000000000000"]
	if !ok {
		t.Fatalf("правило из fixturePatch.rules не записано: %v", records)
	}
	if rec.Content["start"] != "manual" || rec.Content["name"] != "Патч" {
		t.Fatalf("ожидали патченое правило, получили: name=%v start=%v", rec.Content["name"], rec.Content["start"])
	}
}

// ПП-2 приёмки 3.4: EConflict записи правил (отставший снимок узла или чужая запись) — сброс
// перечитывает SharedKV и повторяет, как сброс расписаний, а не отвечает 503 с первой попытки.
func TestRulesResetRetriesConflict(t *testing.T) {
	reset, store, ctx := newRulesReset(t)
	store.conflicts = 2
	if err := reset.Reset(ctx); err != nil {
		t.Fatalf("сброс после двух EConflict: %v", err)
	}
	if store.kvWrites != 3 {
		t.Fatalf("записей SharedKV %d, ожидали 3 (две с конфликтом и успешная)", store.kvWrites)
	}
	got, _ := readRuleKV(t, ctx, store.Conn)
	if len(got) == 0 {
		t.Fatal("после повтора записей правил нет")
	}
	store.conflicts = 10
	if err := reset.Reset(ctx); err != nil {
		t.Fatalf("сброс без расхождений не пишет SharedKV и конфликта не видит: %v", err)
	}
	// Расхождение и постоянный конфликт — ошибка после конечного числа попыток.
	if _, err := store.Conn.KVRemove(ctx, []string{rules.RecordKey(fxRuleNight)}); err != nil {
		t.Fatal(err)
	}
	store.conflicts, store.kvWrites = 10, 0
	if err := reset.Reset(ctx); err == nil {
		t.Fatal("сброс при постоянном EConflict прошёл")
	}
	if store.kvWrites < 2 || store.kvWrites > 5 {
		t.Fatalf("попыток записи %d, ожидали несколько, но конечное число", store.kvWrites)
	}
}
