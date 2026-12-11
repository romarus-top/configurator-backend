package rules_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/rulecomp"
	"configurator-backend/internal/rules"
	"configurator-backend/internal/schedule"
)

func TestRuleStatusOffByActiveMode(t *testing.T) {
	e := newRuleEnv(t)
	r1 := e.create(t, ruleContent(true))
	r2 := e.create(t, ruleContent(true))
	rOff := e.create(t, ruleContent(false))
	id1, id2, idOff := r1["id"].(string), r2["id"].(string), rOff["id"].(string)

	var active *schedule.ObjectMode
	e.service.ActiveMode = func(context.Context, time.Time) (*schedule.ObjectMode, error) {
		return active, nil
	}

	// Без активного режима — watching.
	got1, err := e.service.Get(context.Background(), testSession(), id1, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	st1 := got1["status"].(*rules.RuleStatus)
	if st1.State != "watching" || st1.ModeID != "" {
		t.Fatalf("status без режима = %+v", st1)
	}

	// Режим выключает только id1 через off.ruleIds.
	active = &schedule.ObjectMode{
		ID:   "m-work",
		Name: "Рабочее время",
		Off:  schedule.ModeOff{RuleIDs: []string{id1}},
	}
	list, err := e.service.List(context.Background(), testSession(), e.idx)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]rules.Rule{}
	for _, item := range list {
		byID[item["id"].(string)] = item
	}
	st1 = byID[id1]["status"].(*rules.RuleStatus)
	if st1.State != "off" || st1.ModeID != "m-work" || st1.Reason != "выключено режимом «Рабочее время»" {
		t.Fatalf("status id1 = %+v", st1)
	}
	st2 := byID[id2]["status"].(*rules.RuleStatus)
	if st2.State != "watching" || st2.ModeID != "" {
		t.Fatalf("status id2 = %+v, want watching", st2)
	}
	if _, hasStatus := byID[idOff]["status"]; hasStatus {
		t.Fatalf("выключенное правило не должно иметь status")
	}

	// Режим с off.all выключает все включённые правила.
	active = &schedule.ObjectMode{
		ID:   "m-service",
		Name: "Обслуживание",
		Off:  schedule.ModeOff{All: true},
	}
	got2, err := e.service.Get(context.Background(), testSession(), id2, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	st2 = got2["status"].(*rules.RuleStatus)
	if st2.State != "off" || st2.ModeID != "m-service" || st2.Reason != "выключено режимом «Обслуживание»" {
		t.Fatalf("status id2 при off.all = %+v", st2)
	}
}

func TestReplaceScheduleAndRemoveModesCascades(t *testing.T) {
	e := newRuleEnv(t)
	const (
		schedOld   = "f0000010-0000-4000-8000-000000000000"
		schedNever = "f0000002-0000-4000-8000-000000000000"
		modeA      = "f0000021-0003-4000-8000-000000000000"
		modeB      = "f0000022-0003-4000-8000-000000000000"
	)
	content := ruleContent(true)
	content["conditions"] = []any{
		map[string]any{"kind": "time", "scheduleId": schedOld},
		map[string]any{"kind": "mode", "modeIds": []any{modeA, modeB}},
	}
	r := e.create(t, content)
	id, v1 := r["id"].(string), r["version"].(string)

	// Каскад удаления расписания: scheduleId → schedNever, версия растёт, статус не refused.
	if err := e.service.ReplaceSchedule(context.Background(), schedOld, schedNever); err != nil {
		t.Fatal(err)
	}
	afterSched, err := e.service.Get(context.Background(), testSession(), id, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	v2 := afterSched["version"].(string)
	if v2 == v1 {
		t.Fatalf("версия не выросла после ReplaceSchedule: %s", v2)
	}
	conds := afterSched["conditions"].([]any)
	if got := conds[0].(map[string]any)["scheduleId"]; got != schedNever {
		t.Fatalf("scheduleId = %v, want %s", got, schedNever)
	}
	if st := afterSched["status"].(*rules.RuleStatus); st.State != "watching" {
		t.Fatalf("status после ReplaceSchedule = %+v, want watching", st)
	}

	// Каскад удаления режима: modeA уходит из modeIds, modeB остаётся.
	if err := e.service.RemoveModes(context.Background(), []string{modeA}); err != nil {
		t.Fatal(err)
	}
	afterMode, err := e.service.Get(context.Background(), testSession(), id, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	if afterMode["version"].(string) == v2 {
		t.Fatalf("версия не выросла после RemoveModes")
	}
	conds = afterMode["conditions"].([]any)
	modeIDs := conds[1].(map[string]any)["modeIds"].([]any)
	if len(modeIDs) != 1 || modeIDs[0] != modeB {
		t.Fatalf("modeIds = %v, want [%s]", modeIDs, modeB)
	}
	if st := afterMode["status"].(*rules.RuleStatus); st.State != "watching" {
		t.Fatalf("status после RemoveModes = %+v, want watching", st)
	}
}

func TestRuleExistsAndOnRuleDeleted(t *testing.T) {
	e := newRuleEnv(t)
	var deletedID string
	e.service.OnRuleDeleted = func(_ context.Context, id string) error {
		deletedID = id
		return nil
	}
	r := e.create(t, ruleContent(true))
	id, version := r["id"].(string), r["version"].(string)

	ok, err := e.service.Exists(context.Background(), id)
	if err != nil || !ok {
		t.Fatalf("Exists(%s) = %v, %v; want true", id, ok, err)
	}
	ok, err = e.service.Exists(context.Background(), "70009999-0000-4000-8000-000000000000")
	if err != nil || ok {
		t.Fatalf("Exists(missing) = %v, %v; want false", ok, err)
	}

	if err := e.service.Delete(context.Background(), testSession(), id, version); err != nil {
		t.Fatal(err)
	}
	if deletedID != id {
		t.Fatalf("OnRuleDeleted = %q, want %q", deletedID, id)
	}
}

func TestLegacyCommonMacroMigratesToTimeZoneOnce(t *testing.T) {
	e := newRuleEnv(t)
	autoRule := func(name string) rulecomp.Content {
		c := ruleContent(true)
		c["name"] = name
		c["start"] = "schedule"
		c["runMode"] = "always"
		c["runAt"] = map[string]any{"days": []any{1, 3, 5}, "time": "09:00"}
		return c
	}
	r := e.create(t, autoRule("Автоправило"))
	id := r["id"].(string)

	// Имитируем существующий макрос 3.3 в режиме common и согласованный с ним MacroHash в SharedKV.
	e.fake.edit(id, func(m *logic.MacroConfig) {
		m.Mode.Type = &logic.MacroMode_Common{Common: &logic.MacroModeCommon{}}
	})
	macros, _, err := e.fake.BatchGetMacros(context.Background(), []string{id})
	if err != nil || len(macros) != 1 {
		t.Fatalf("BatchGetMacros: %v, len=%d", err, len(macros))
	}
	legacyHash := rulecomp.Hash(macros[0].MacroConfig)
	rows, err := e.fake.KVGet(context.Background(), []ngp.KVRecord{{Key: rules.RecordKey(id)}}, false)
	if err != nil || len(rows) != 1 {
		t.Fatalf("KVGet: %v", err)
	}
	var rec rules.Record
	if err := json.Unmarshal(rows[0].Value, &rec); err != nil {
		t.Fatal(err)
	}
	rec.MacroHash = legacyHash
	rec.Revision = rows[0].Revision
	rawRec, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := e.fake.KVCommit(context.Background(), []ngp.KVRecord{{Key: rules.RecordKey(id), Revision: rec.Revision, Value: rawRec}}); err != nil || res.Conflict {
		t.Fatalf("KVCommit legacy hash: %v conflict=%v", err, res.Conflict)
	}

	// Чтение до первой записи: версия не растёт, статус watching (не refused).
	before, err := e.service.Get(context.Background(), testSession(), id, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	vBefore := before["version"].(string)
	if st := before["status"].(*rules.RuleStatus); st.State != "watching" {
		t.Fatalf("status до миграции = %+v, want watching", st)
	}

	// Первая запись переводит макрос на time_zone{gate(id)}, версия растёт один раз.
	updatedContent := autoRule("Обновлённое правило")
	after, err := e.service.Put(context.Background(), testSession(), id, vBefore, updatedContent, nil, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	vAfter := after["version"].(string)
	if vAfter == vBefore {
		t.Fatalf("версия не выросла после первой записи: %s", vAfter)
	}
	if st := after["status"].(*rules.RuleStatus); st.State != "watching" {
		t.Fatalf("status после миграции = %+v, want watching", st)
	}
	macros, _, err = e.fake.BatchGetMacros(context.Background(), []string{id})
	if err != nil || len(macros) != 1 {
		t.Fatal(err)
	}
	if got := macros[0].MacroConfig.GetMode().GetTimeZone().GetTimezoneId(); got != schedule.GateZoneID(id) {
		t.Fatalf("macro mode timezone = %q, want %q", got, schedule.GateZoneID(id))
	}

	// Повторное чтение: наблюдатель не поднимает версию повторно, статус не refused.
	again, err := e.service.Get(context.Background(), testSession(), id, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	if again["version"].(string) != vAfter {
		t.Fatalf("повторное чтение подняло версию %s → %s", vAfter, again["version"])
	}
	if st := again["status"].(*rules.RuleStatus); st.State != "watching" {
		t.Fatalf("status на повторном чтении = %+v, want watching", st)
	}
}

func TestWaitAppliedBeforeChangeMacros(t *testing.T) {
	e := newRuleEnv(t)
	var waitCalls int
	var macroExistedAtWait []bool
	var createdID string
	e.service.WaitApplied = func(ctx context.Context, _ time.Time) error {
		waitCalls++
		macros, err := e.fake.ListMacros(ctx)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, m := range macros {
			if createdID == "" || m.GetGuid() == createdID {
				found = true
			}
		}
		macroExistedAtWait = append(macroExistedAtWait, found)
		return context.DeadlineExceeded // даже при таймауте макрос должен записаться (ADR-032, п. 14)
	}

	// 1. Создание автоматического правила: WaitApplied вызывается до ChangeMacros.
	auto := ruleContent(true)
	auto["start"] = "schedule"
	auto["runMode"] = "always"
	auto["runAt"] = map[string]any{"days": []any{1, 3, 5}, "time": "09:00"}
	created := e.create(t, auto)
	createdID = created["id"].(string)
	if waitCalls != 1 || len(macroExistedAtWait) != 1 || macroExistedAtWait[0] {
		t.Fatalf("Create: waitCalls=%d macroExistedAtWait=%v, ожидали 1 вызов до ChangeMacros", waitCalls, macroExistedAtWait)
	}

	// 2. Переход ручного правила на автоматическое через Put: WaitApplied вызывается до ChangeMacros (с NextContent в Pending) и после finishWrite.
	waitCalls = 0
	e.service.WaitApplied = nil
	manual := ruleContent(true)
	mRule := e.create(t, manual)
	mID := mRule["id"].(string)
	mVer := mRule["version"].(string)

	var sawPendingNextContent bool
	e.service.WaitApplied = func(ctx context.Context, _ time.Time) error {
		waitCalls++
		rows, err := e.fake.KVGet(ctx, []ngp.KVRecord{{Key: rules.RecordKey(mID)}}, false)
		if err == nil && len(rows) == 1 {
			var rec rules.Record
			if json.Unmarshal(rows[0].Value, &rec) == nil && rec.Pending != nil && rec.Pending.NextContent != nil {
				sawPendingNextContent = true
			}
		}
		return nil
	}
	switched := ruleContent(true)
	switched["start"] = "schedule"
	switched["runMode"] = "always"
	switched["runAt"] = map[string]any{"days": []any{2, 4}, "time": "10:00"}
	if _, err := e.service.Put(context.Background(), testSession(), mID, mVer, switched, nil, e.idx); err != nil {
		t.Fatal(err)
	}
	if waitCalls < 1 || !sawPendingNextContent {
		t.Fatalf("Put manual→auto: waitCalls=%d sawPendingNextContent=%v", waitCalls, sawPendingNextContent)
	}
}
