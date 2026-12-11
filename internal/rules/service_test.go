package rules_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/rulecomp"
	"configurator-backend/internal/rules"
	"configurator-backend/internal/sse"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

const testCameraID = "30000001-0000-4000-8000-000000000001"

func TestRulePutStale412(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(false))
	_, err := e.service.Put(context.Background(), testSession(), r["id"].(string), "stale", ruleContent(false), nil, e.idx)
	wantProblemCode(t, err, http.StatusPreconditionFailed, problem.CodeVersionMismatch)
}

func TestRulePutConcurrent412(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(false))
	id, version := r["id"].(string), r["version"].(string)
	e.fake.changeBlock = make(chan struct{})
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, name := range []string{"A", "B"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			content := ruleContent(false)
			content["name"] = name
			_, err := e.service.Put(context.Background(), testSession(), id, version, content, nil, e.idx)
			results <- err
		}()
	}
	close(start)
	time.Sleep(30 * time.Millisecond)
	close(e.fake.changeBlock)
	wg.Wait()
	close(results)
	var success int
	var conflicts []string
	for err := range results {
		if err == nil {
			success++
			continue
		}
		conflicts = append(conflicts, problemCode(err))
	}
	if success != 1 || len(conflicts) != 1 || (conflicts[0] != problem.CodeVersionMismatch && conflicts[0] != problem.CodeBusy) {
		t.Fatalf("success=%d conflicts=%v, ожидали один 200 и один 412/409", success, conflicts)
	}
}

func TestRuleExternalEditBumpsVersion(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(true))
	id, version := r["id"].(string), r["version"].(string)
	e.fake.edit(id, func(m *logic.MacroConfig) { m.Name = "Правка мимо бакенда" })
	got, err := e.service.Get(context.Background(), testSession(), id, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	if got["version"] == version {
		t.Fatalf("version осталась %v", version)
	}
	status, _ := got["status"].(*rules.RuleStatus)
	if status == nil || status.State != "refused" {
		t.Fatalf("status=%v, ожидали refused", got["status"])
	}
	if got["name"] != "Правило" {
		t.Fatalf("содержимое потеряно: %v", got["name"])
	}
	_, err = e.service.Put(context.Background(), testSession(), id, version, ruleContent(true), nil, e.idx)
	wantProblemCode(t, err, http.StatusPreconditionFailed, problem.CodeVersionMismatch)
}

func TestRulePutMissingMacroReadDoesNotDelete(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(false))
	id := r["id"].(string)
	e.fake.hideBatchOnce = true
	content := ruleContent(false)
	content["name"] = "Не должно записаться"
	_, err := e.service.Put(context.Background(), testSession(), id, r["version"].(string), content, nil, e.idx)
	wantProblemCode(t, err, http.StatusNotFound, problem.CodeNotFound)
	if e.fake.kv[rules.RecordKey(id)].Revision == "" || e.fake.macros[id] == nil {
		t.Fatal("нечитаемый BatchGetMacros принят за удаление: запись стёрта")
	}
}

func TestRuleStatusOfflineDoesNotBumpVersion(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(true))
	offline := e.idx.WithStatus(testCameraID, index.Status{Link: "offline"})
	got, err := e.service.Get(context.Background(), testSession(), r["id"].(string), offline)
	if err != nil {
		t.Fatal(err)
	}
	status, _ := got["status"].(*rules.RuleStatus)
	if status == nil || status.State != "unchecked" || !strings.Contains(status.Reason, "Камера") {
		t.Fatalf("status=%+v", status)
	}
	if got["version"] != r["version"] {
		t.Fatal("наблюдаемый статус поднял версию")
	}
}

func TestRuleExpiredPendingObserved(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(true))
	id := r["id"].(string)
	var record rules.Record
	e.fake.record(t, rules.RecordKey(id), &record)
	record.Pending = &rules.Pending{Owner: "stopped/request", Expected: record.N, Deadline: time.Now().Add(-time.Second)}
	raw, _ := json.Marshal(record)
	stored := e.fake.kv[rules.RecordKey(id)]
	stored.Value = raw
	e.fake.kv[rules.RecordKey(id)] = stored
	e.fake.edit(id, func(m *logic.MacroConfig) { m.Name = "Запись без финального Commit" })
	got, err := e.service.Get(context.Background(), testSession(), id, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	if got["version"] == r["version"] {
		t.Fatal("после истечения захвата версия не выросла")
	}
	record = rules.Record{}
	e.fake.record(t, rules.RecordKey(id), &record)
	if record.Pending != nil || record.Refused == nil {
		t.Fatalf("pending=%+v refused=%+v", record.Pending, record.Refused)
	}
	status, ok := got["status"].(*rules.RuleStatus)
	if !ok || status == nil || status.State != "refused" || status.Reason != "изменено вне конфигуратора" || status.Code != "rule.changedOutside" {
		t.Fatalf("status=%+v, ожидали refused + rule.changedOutside", got["status"])
	}
}

func TestRuleHiddenForeignMacro(t *testing.T) {
	e := newRuleEnv(t)
	for _, id := range []string{"70009001-0000-4000-8000-000000000001", "70009002-0000-4000-8000-000000000002"} {
		e.fake.macros[id] = &logic.MacroConfig{Guid: id, Name: "Чужой", Mode: &logic.MacroMode{Enabled: true}}
	}
	e.fake.macros["70009002-0000-4000-8000-000000000002"].Mode.Type = &logic.MacroMode_Autorule{Autorule: &logic.MacroModeAutorule{}}
	items, err := e.service.List(context.Background(), testSession(), e.idx)
	if err != nil || len(items) != 0 {
		t.Fatalf("чужие макросы видны: %v, %v", items, err)
	}
	for id := range e.fake.macros {
		_, err = e.service.Get(context.Background(), testSession(), id, e.idx)
		wantProblemCode(t, err, http.StatusNotFound, problem.CodeNotFound)
		wantProblemCode(t, e.service.Delete(context.Background(), testSession(), id, "1"), http.StatusNotFound, problem.CodeNotFound)
	}
}

func TestRuleNoopPutKeepsVersion(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(false))
	id := r["id"].(string)
	got, err := e.service.Put(context.Background(), testSession(), id, r["version"].(string), ruleContent(false), nil, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	if got["version"] != r["version"] {
		t.Fatalf("no-op: version %v → %v", r["version"], got["version"])
	}
	versions, err := e.service.Versions(context.Background(), testSession(), id, e.idx)
	if err != nil || len(versions) != 1 {
		t.Fatalf("история no-op: %v, %v", versions, err)
	}
}

func TestRuleHistoryInSameCommit(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(false))
	id := r["id"].(string)
	found := false
	for _, batch := range e.fake.batches {
		var hasRecord, hasHistory bool
		for _, record := range batch.set {
			hasRecord = hasRecord || record.Key == rules.RecordKey(id)
			hasHistory = hasHistory || record.Key == rules.HistoryKey(id, 1)
		}
		if hasRecord && hasHistory {
			found = true
			if len(batch.remove) != 0 {
				t.Fatalf("создание удаляет ключи: %v", batch.remove)
			}
		}
	}
	if !found {
		t.Fatal("запись правила и первая история не попали в один Commit")
	}
}

func TestReorderAllOrNothing(t *testing.T) {
	e := newRuleEnv(t)
	a := e.create(t, ruleContent(false))
	b := e.create(t, ruleContent(false))
	items := []rules.ReorderItem{
		{RuleID: a["id"].(string), Version: a["version"].(string), Order: 5},
		{RuleID: b["id"].(string), Version: "stale", Order: 1},
	}
	_, err := e.service.Reorder(context.Background(), testSession(), items, e.idx)
	wantProblemCode(t, err, http.StatusPreconditionFailed, problem.CodeVersionMismatch)
	got, _ := e.service.Get(context.Background(), testSession(), a["id"].(string), e.idx)
	if got["order"] != a["order"] || got["version"] != a["version"] {
		t.Fatalf("при 412 первая запись изменилась: %v", got)
	}
	items[1].Version = b["version"].(string)
	changed, err := e.service.Reorder(context.Background(), testSession(), items, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	if changed[0]["order"] != float64(5) && changed[0]["order"] != 5 {
		t.Fatalf("order=%v", changed[0]["order"])
	}
	if changed[0]["version"] == a["version"] {
		t.Fatal("reorder не поднял версию")
	}
}

func TestUpdatePartialVersionMismatch(t *testing.T) {
	e := newRuleEnv(t)
	a := e.create(t, ruleContent(false))
	b := e.create(t, ruleContent(false))
	result, err := e.service.Update(context.Background(), testSession(), rules.UpdateRequest{
		IdempotencyKey: "update-partial-1",
		Items: []rules.UpdateItem{
			{RuleID: a["id"].(string), Version: a["version"].(string), Set: map[string]any{"enabled": true}},
			{RuleID: b["id"].(string), Version: "stale", Set: map[string]any{"enabled": true}},
		},
	}, e.idx)
	if err != nil || len(result.Done) != 1 || len(result.Failed) != 1 || result.Failed[0].Code != problem.CodeVersionMismatch {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestUpdateLogOnlyNotSupported(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(false))
	result, err := e.service.Update(context.Background(), testSession(), rules.UpdateRequest{
		IdempotencyKey: "update-logonly-1",
		Items:          []rules.UpdateItem{{RuleID: r["id"].(string), Version: r["version"].(string), Set: map[string]any{"logOnly": true}}},
	}, e.idx)
	if err != nil || len(result.Done) != 0 || len(result.Failed) != 1 || result.Failed[0].Code != problem.CodeNotSupported {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	got, _ := e.service.Get(context.Background(), testSession(), r["id"].(string), e.idx)
	if got["version"] != r["version"] {
		t.Fatal("отказ NOT_SUPPORTED поднял версию")
	}
}

func TestDeleteRuleWithHistory(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(false))
	id := r["id"].(string)
	content := ruleContent(false)
	content["name"] = "Изменено"
	r, err := e.service.Put(context.Background(), testSession(), id, r["version"].(string), content, nil, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.service.Delete(context.Background(), testSession(), id, r["version"].(string)); err != nil {
		t.Fatal(err)
	}
	_, err = e.service.Get(context.Background(), testSession(), id, e.idx)
	wantProblemCode(t, err, http.StatusNotFound, problem.CodeNotFound)
	_, err = e.service.Versions(context.Background(), testSession(), id, e.idx)
	wantProblemCode(t, err, http.StatusNotFound, problem.CodeNotFound)
	for key := range e.fake.kv {
		if key == rules.RecordKey(id) || strings.HasPrefix(key, rules.HistoryPrefix(id)) {
			t.Fatalf("после удаления остался %s", key)
		}
	}
}

func TestRulePutRemovesOldStepKeys(t *testing.T) {
	e := newRuleEnv(t)
	content := ruleContent(true)
	content["steps"] = []any{recordStep(), armStep()}
	r := e.create(t, content)
	id := r["id"].(string)
	if len(e.fake.macros[id].GetRules()) < 2 {
		t.Fatalf("в исходном макросе мало шагов: %v", e.fake.macros[id].GetRules())
	}
	content = ruleContent(true)
	content["steps"] = []any{recordStep()}
	if _, err := e.service.Put(context.Background(), testSession(), id, r["version"].(string), content, nil, e.idx); err != nil {
		t.Fatal(err)
	}
	if got := len(e.fake.macros[id].GetRules()); got != 1 {
		t.Fatalf("после PUT осталось %d шагов, ожидали 1", got)
	}
}

func TestRuleUnknownOutcomeBumps(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(true))
	e.fake.changeErr = status.Error(codes.DeadlineExceeded, "потерян ответ")
	e.fake.changeApply = true
	content := ruleContent(true)
	content["name"] = "После обрыва"
	got, err := e.service.Put(context.Background(), testSession(), r["id"].(string), r["version"].(string), content, nil, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	if got["version"] == r["version"] || got["name"] != "После обрыва" {
		t.Fatalf("неизвестный исход: %v", got)
	}
	var record rules.Record
	e.fake.record(t, rules.RecordKey(r["id"].(string)), &record)
	if record.MacroHash != rulecomp.Hash(e.fake.macros[r["id"].(string)]) {
		t.Fatal("хэш записан не по перечитанному макросу")
	}
}

func TestRuleBypassBetweenChecks412(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(false))
	id := r["id"].(string)
	baseCalls := e.fake.batchCalls
	e.fake.onBatch = func(call int) {
		if call == baseCalls+1 {
			e.fake.edit(id, func(m *logic.MacroConfig) { m.Name = "Гонка" })
		}
	}
	content := ruleContent(false)
	content["name"] = "Наша правка"
	changeCalls := e.fake.changeCalls
	_, err := e.service.Put(context.Background(), testSession(), id, r["version"].(string), content, nil, e.idx)
	wantProblemCode(t, err, http.StatusPreconditionFailed, problem.CodeVersionMismatch)
	if e.fake.changeCalls != changeCalls {
		t.Fatal("после расхождения на шаге 6 ChangeMacros вызван")
	}
	var record rules.Record
	e.fake.record(t, rules.RecordKey(id), &record)
	if record.Pending != nil {
		t.Fatal("захват не снят")
	}
}

func TestRuleDisabledOutsideCatalogStored(t *testing.T) {
	e := newRuleEnv(t)
	content := ruleContent(false)
	content["steps"] = []any{map[string]any{"type": "unitAction", "action": "outside.catalog", "target": target(testCameraID), "params": map[string]any{}}}
	r := e.create(t, content)
	if r["steps"].([]any)[0].(map[string]any)["action"] != "outside.catalog" {
		t.Fatalf("шаг потерян: %v", r["steps"])
	}
	if e.fake.macros[r["id"].(string)].GetMode().GetEnabled() {
		t.Fatal("макрос выключенного правила включён")
	}
}

func TestRuleEnabledOutsideCatalog422(t *testing.T) {
	e := newRuleEnv(t)
	content := ruleContent(true)
	content["steps"] = []any{map[string]any{"type": "unitAction", "action": "outside.catalog", "target": target(testCameraID), "params": map[string]any{}}}
	_, err := e.service.Create(context.Background(), testSession(), content, e.idx)
	wantProblemCode(t, err, http.StatusUnprocessableEntity, problem.CodeNotSupported)
	if len(e.fake.macros) != 0 || len(e.fake.kv) != 0 {
		t.Fatal("отказ до захвата что-то записал")
	}
}

func TestRuleUpdateIdempotent(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(false))
	req := rules.UpdateRequest{IdempotencyKey: "update-idempotent-1", Items: []rules.UpdateItem{{
		RuleID: r["id"].(string), Version: r["version"].(string), Set: map[string]any{"enabled": true},
	}}}
	first, err := e.service.Update(context.Background(), testSession(), req, e.idx)
	if err != nil || len(first.Done) != 1 {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	calls := e.fake.changeCalls
	second, err := e.service.Update(context.Background(), testSession(), req, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	if second.Done[0]["version"] != first.Done[0]["version"] || e.fake.changeCalls != calls {
		t.Fatalf("повтор выполнил запись: first=%v second=%v calls=%d→%d", first.Done[0]["version"], second.Done[0]["version"], calls, e.fake.changeCalls)
	}
}

func TestRuleUpdateIdempotentCASConflict(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(false))
	req := rules.UpdateRequest{IdempotencyKey: "update-idem-conflict-1", Items: []rules.UpdateItem{{
		RuleID: r["id"].(string), Version: r["version"].(string), Set: map[string]any{"enabled": true},
	}}}
	e.fake.conflictIdemOnce = true
	first, err := e.service.Update(context.Background(), testSession(), req, e.idx)
	if err != nil || len(first.Done) != 1 {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	calls := e.fake.changeCalls
	second, err := e.service.Update(context.Background(), testSession(), req, e.idx)
	if err != nil || len(second.Done) != 1 || second.Done[0]["version"] != first.Done[0]["version"] || e.fake.changeCalls != calls {
		t.Fatalf("second=%+v err=%v calls=%d→%d", second, err, calls, e.fake.changeCalls)
	}
}

func TestRulePollPublishesOtherInstance(t *testing.T) {
	e := newRuleEnv(t)
	observer := rules.New(e.fake, e.fake, func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) })
	events := &ruleEventRecorder{}
	observer.Publisher = events
	if err := observer.Poll(context.Background(), e.idx); err != nil {
		t.Fatal(err)
	}
	r := e.create(t, ruleContent(false))
	id := r["id"].(string)
	if err := observer.Poll(context.Background(), e.idx); err != nil {
		t.Fatal(err)
	}
	e.fake.edit(id, func(m *logic.MacroConfig) { m.Name = "Чужая правка" })
	if err := observer.Poll(context.Background(), e.idx); err != nil {
		t.Fatal(err)
	}
	if err := e.service.Delete(context.Background(), testSession(), id, e.currentVersion(t, id)); err != nil {
		t.Fatal(err)
	}
	if err := observer.Poll(context.Background(), e.idx); err != nil {
		t.Fatal(err)
	}
	var types []string
	for _, event := range events.messages {
		if event["entityId"] == id {
			types = append(types, event["type"].(string))
		}
	}
	if !reflect.DeepEqual(types, []string{"entity.created", "entity.changed", "entity.deleted"}) {
		t.Fatalf("события=%v", types)
	}
}

func (e *ruleEnv) currentVersion(t *testing.T, id string) string {
	t.Helper()
	r, err := e.service.Get(context.Background(), testSession(), id, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	return r["version"].(string)
}

type ruleEventRecorder struct{ messages []sse.Message }

func (r *ruleEventRecorder) PublishAll(message sse.Message) { r.messages = append(r.messages, message) }

func TestRuleRestoreAndUndo(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(false))
	id := r["id"].(string)
	changed := ruleContent(false)
	changed["name"] = "Новое имя"
	r, err := e.service.Put(context.Background(), testSession(), id, r["version"].(string), changed, nil, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	versions, _ := e.service.Versions(context.Background(), testSession(), id, e.idx)
	undone, err := e.service.Put(context.Background(), testSession(), id, r["version"].(string), ruleContent(false), &rules.HistoryNote{Code: "undo", Params: map[string]any{"number": versions[len(versions)-1].Number}}, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	if undone["changedAt"] != r["createdAt"] {
		t.Fatalf("undo changedAt=%v, ожидали %v", undone["changedAt"], r["createdAt"])
	}
	versions, _ = e.service.Versions(context.Background(), testSession(), id, e.idx)
	if len(versions) != 1 {
		t.Fatalf("undo оставило %d строк", len(versions))
	}
	restored, err := e.service.Put(context.Background(), testSession(), id, undone["version"].(string), ruleContent(false), &rules.HistoryNote{Code: "restore", Params: map[string]any{"number": 1}}, e.idx)
	if err != nil || restored["version"] == undone["version"] {
		t.Fatalf("restore=%v err=%v", restored, err)
	}
	versions, _ = e.service.Versions(context.Background(), testSession(), id, e.idx)
	if len(versions) != 2 || versions[1].Note["code"] != "restore" {
		t.Fatalf("история restore: %+v", versions)
	}
}

// --- Испытательный стенд протокола ---

type ruleEnv struct {
	service *rules.Service
	fake    *fakeRulesStore
	idx     *index.Index
}

func newRuleEnv(t *testing.T) *ruleEnv {
	t.Helper()
	fake := newFakeRulesStore()
	service := rules.New(fake, fake, func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) })
	service.Instance = "test"
	service.BusyWait = 200 * time.Millisecond
	idx, err := index.Build(index.Snapshot{
		Domain:  index.Domain{UID: "10000001-0000-4000-8000-000000000001", Name: "Домен"},
		Nodes:   []index.Node{{UID: "hosts/Node1", ID: "Node1", Name: "Node1", Allocated: true, State: "STARTED"}},
		Devices: []index.Device{{UID: "hosts/Node1/DeviceIpint.1", NodeUID: "hosts/Node1", Full: true}},
		Cameras: []index.Camera{{AccessPoint: testCameraID, DeviceID: "hosts/Node1/DeviceIpint.1", Name: "Камера", DisplayID: "1", Enabled: true, Activated: true, ChannelLoaded: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &ruleEnv{service: service, fake: fake, idx: idx}
}

func (e *ruleEnv) create(t *testing.T, content rulecomp.Content) rules.Rule {
	t.Helper()
	r, err := e.service.Create(context.Background(), testSession(), content, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func testSession() ngp.Session { return ngp.Session{Login: "root", UserID: "root-id", Token: "user"} }

func target(uid string) map[string]any {
	return map[string]any{"include": []any{map[string]any{"uid": uid}}, "exclude": []any{}, "gone": []any{}, "fromEvent": false}
}

func recordStep() map[string]any {
	return map[string]any{"type": "unitAction", "action": "record", "target": target(testCameraID), "params": map[string]any{"duration": "min", "minutes": 5}}
}

func armStep() map[string]any {
	return map[string]any{"type": "unitAction", "action": "arm", "target": target(testCameraID), "params": map[string]any{}}
}

func ruleContent(enabled bool) rulecomp.Content {
	return rulecomp.Content{
		"name": "Правило", "enabled": enabled, "logOnly": false, "logOnlySince": nil,
		"start": "manual", "runMode": "manual", "operatorMenu": false, "ratePerMinute": 6,
		"windowSec": 0, "runAt": nil, "repeat": "skip", "triggers": []any{}, "conditions": []any{},
		"steps": []any{recordStep()}, "owner": "root", "purpose": "", "serverId": nil,
		"runAsRoleId": nil, "allowChain": true,
	}
}

func wantProblemCode(t *testing.T, err error, status int, code string) {
	t.Helper()
	var p *problem.Problem
	if !errors.As(err, &p) || p.Status != status || p.Code != code {
		t.Fatalf("err=%v, ожидали %d %s", err, status, code)
	}
}

func problemCode(err error) string {
	var p *problem.Problem
	if errors.As(err, &p) {
		return p.Code
	}
	return ""
}

type fakeBatch struct {
	set    []ngp.KVRecord
	remove []string
}

type fakeRulesStore struct {
	mu               sync.Mutex
	kv               map[string]ngp.KVRecord
	macros           map[string]*logic.MacroConfig
	revision         int
	batches          []fakeBatch
	changeCalls      int
	changeErr        error
	changeApply      bool
	conflictIdemOnce bool
	changeBlock      chan struct{}
	batchCalls       int
	hideBatchOnce    bool
	onBatch          func(int)
	launches         []string
	launchErrs       []error
}

func newFakeRulesStore() *fakeRulesStore {
	return &fakeRulesStore{kv: map[string]ngp.KVRecord{}, macros: map[string]*logic.MacroConfig{}}
}

func (f *fakeRulesStore) ListMacros(context.Context) ([]ngp.Macro, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := make([]string, 0, len(f.macros))
	for id := range f.macros {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]ngp.Macro, 0, len(ids))
	for _, id := range ids {
		out = append(out, ngp.Macro{MacroConfig: proto.Clone(f.macros[id]).(*logic.MacroConfig)})
	}
	return out, nil
}

func (f *fakeRulesStore) BatchGetMacros(_ context.Context, ids []string) ([]ngp.Macro, []string, error) {
	f.mu.Lock()
	f.batchCalls++
	call := f.batchCalls
	hook := f.onBatch
	hide := f.hideBatchOnce
	f.hideBatchOnce = false
	found := []ngp.Macro{}
	notFound := []string{}
	for _, id := range ids {
		if macro := f.macros[id]; macro != nil && !hide {
			found = append(found, ngp.Macro{MacroConfig: proto.Clone(macro).(*logic.MacroConfig)})
		} else {
			notFound = append(notFound, id)
		}
	}
	f.mu.Unlock()
	if hook != nil {
		hook(call)
	}
	return found, notFound, nil
}

func (f *fakeRulesStore) ChangeMacros(_ context.Context, added, modified []ngp.Macro, removed []string) error {
	f.mu.Lock()
	block := f.changeBlock
	err, apply := f.changeErr, f.changeApply
	f.changeCalls++
	f.changeErr, f.changeApply = nil, false
	f.mu.Unlock()
	if block != nil {
		<-block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err != nil && !apply {
		return err
	}
	for _, macro := range added {
		f.macros[macro.GetGuid()] = proto.Clone(macro.MacroConfig).(*logic.MacroConfig)
	}
	for _, macro := range modified {
		f.mergeMacro(macro.MacroConfig)
	}
	for _, id := range removed {
		delete(f.macros, id)
	}
	return err
}

func (f *fakeRulesStore) mergeMacro(change *logic.MacroConfig) {
	current := f.macros[change.GetGuid()]
	if current == nil {
		current = &logic.MacroConfig{Guid: change.GetGuid()}
		f.macros[change.GetGuid()] = current
	}
	current.Name = change.GetName()
	if change.Mode != nil {
		current.Mode = proto.Clone(change.Mode).(*logic.MacroMode)
	}
	if current.Conditions == nil {
		current.Conditions = map[int32]*logic.MacroCondition{}
	}
	for key, value := range change.GetConditions() {
		if value == nil || value.Condition == nil {
			delete(current.Conditions, key)
		} else {
			current.Conditions[key] = proto.Clone(value).(*logic.MacroCondition)
		}
	}
	if current.Rules == nil {
		current.Rules = map[int32]*logic.MacroRule{}
	}
	for key, value := range change.GetRules() {
		if value == nil || value.Type == nil {
			delete(current.Rules, key)
		} else {
			current.Rules[key] = proto.Clone(value).(*logic.MacroRule)
		}
	}
	current.CameraBindings = append([]string(nil), change.GetCameraBindings()...)
}

func (f *fakeRulesStore) KVGet(_ context.Context, items []ngp.KVRecord, _ bool) ([]ngp.KVRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(items) == 0 {
		keys := make([]string, 0, len(f.kv))
		for key := range f.kv {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		out := make([]ngp.KVRecord, 0, len(keys))
		for _, key := range keys {
			out = append(out, cloneKV(f.kv[key]))
		}
		return out, nil
	}
	out := []ngp.KVRecord{}
	for _, item := range items {
		if record, ok := f.kv[item.Key]; ok {
			out = append(out, cloneKV(record))
		} else {
			// NGP: SharedKVStorageService.cpp:217-232 — отсутствующий запрошенный ключ тоже возвращается без ревизии.
			out = append(out, ngp.KVRecord{Key: item.Key})
		}
	}
	return out, nil
}

func (f *fakeRulesStore) KVCommit(ctx context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	return f.KVCommitBatch(ctx, set, nil)
}

func (f *fakeRulesStore) KVCommitBatch(_ context.Context, set []ngp.KVRecord, remove []string) (ngp.KVCommitResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.conflictIdemOnce {
		for _, record := range set {
			if strings.HasPrefix(record.Key, "ruleUpdateIdem/") {
				f.conflictIdemOnce = false
				return ngp.KVCommitResult{Conflict: true}, nil
			}
		}
	}
	for _, record := range set {
		current, exists := f.kv[record.Key]
		if exists && current.Revision != record.Revision || !exists && record.Revision != "" {
			return ngp.KVCommitResult{Conflict: true}, nil
		}
	}
	result := ngp.KVCommitResult{}
	for _, record := range set {
		f.revision++
		record.Revision = strconv.Itoa(f.revision)
		record.Value = append([]byte(nil), record.Value...)
		f.kv[record.Key] = record
		result.Updated = append(result.Updated, ngp.KVRecord{Key: record.Key, Revision: record.Revision})
	}
	for _, key := range remove {
		delete(f.kv, key)
	}
	f.batches = append(f.batches, fakeBatch{set: cloneKVs(set), remove: append([]string(nil), remove...)})
	return result, nil
}

func (f *fakeRulesStore) edit(id string, change func(*logic.MacroConfig)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f.macros[id])
}

func (f *fakeRulesStore) record(t *testing.T, key string, out any) {
	t.Helper()
	f.mu.Lock()
	raw := append([]byte(nil), f.kv[key].Value...)
	f.mu.Unlock()
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatal(err)
	}
}

func cloneKV(r ngp.KVRecord) ngp.KVRecord {
	r.Value = append([]byte(nil), r.Value...)
	return r
}

func cloneKVs(rows []ngp.KVRecord) []ngp.KVRecord {
	out := make([]ngp.KVRecord, len(rows))
	for i, row := range rows {
		out[i] = cloneKV(row)
	}
	return out
}

func (f *fakeRulesStore) LaunchMacro(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.launches = append(f.launches, id)
	if len(f.launchErrs) > 0 {
		err := f.launchErrs[0]
		f.launchErrs = f.launchErrs[1:]
		return err
	}
	if f.macros[id] == nil {
		return ngp.ErrLaunchInternal
	}
	return nil
}

// setRecordContent меняет содержимое записи правила мимо протокола записи — правило «вне справочника»,
// которое могло включиться до сужения справочника.
func (f *fakeRulesStore) setRecordContent(t *testing.T, id string, change func(rulecomp.Content)) {
	t.Helper()
	var record rules.Record
	f.record(t, rules.RecordKey(id), &record)
	change(record.Content)
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	stored := f.kv[rules.RecordKey(id)]
	stored.Value = raw
	f.kv[rules.RecordKey(id)] = stored
	f.mu.Unlock()
}
