package standreset

import (
	"os"
	"testing"

	"configurator-backend/internal/schedule"
	"configurator-backend/internal/schedules"
)

func TestResetSchedulesFromOneDomain(t *testing.T) {
	raw, err := os.ReadFile("../../tests/fakengp/data/one-domain.json")
	if err != nil {
		t.Fatal(err)
	}
	const oldKey = schedules.SchedulePrefix + "f1111111-0001-4000-8000-000000000000"
	const workMode = "f0000004-0003-4000-8000-000000000000"
	for _, real := range []bool{false, true} {
		t.Run(map[bool]string{false: "подделка", true: "стенд"}[real], func(t *testing.T) {
			kv := newMemKV()
			kv.put(oldKey, "{}")
			kv.put(schedules.CurrentKey, "{}")
			kv.put("other", "{}")
			ctx := t.Context()
			patch := []byte(`{"modes":{"otherwise":"` + workMode + `"}}`)
			if real {
				reset := newKV(kv)
				reset.SchedulesFixture = raw
				err = reset.Reset(ctx, "one-domain", patch, "")
			} else {
				reset := Schedules{Fixture: raw, Store: kv}
				err = reset.ResetPatch(ctx, patch)
			}
			if err != nil {
				t.Fatal(err)
			}
			if kv.records[oldKey].Revision != "" || kv.records[schedules.CurrentKey].Revision != "" {
				t.Fatal("записи прошлых расписаний и ручного режима остались")
			}
			if !real && kv.records["other"].Revision == "" {
				t.Fatal("сброс расписаний удалил чужую запись")
			}
			seen := map[string]schedule.Schedule{}
			svc := schedules.New(kv, nil)
			items, err := svc.ListSchedules(ctx)
			if err != nil || len(items) != 10 {
				t.Fatalf("расписания: %d %v", len(items), err)
			}
			for _, item := range items {
				seen[item.Name] = item
			}
			astro, work := seen["От заката до рассвета"], seen["Рабочие дни"]
			if astro.Kind != "astro" || astro.Astro == nil || len(work.Overrides) != 3 || work.Overrides[2].Intervals[0][0] != "08:00" || work.Version != "1" {
				t.Fatalf("исходные записи: %+v %+v", astro, work)
			}
			modes, err := svc.GetModes(ctx)
			if err != nil || modes.Otherwise == nil || *modes.Otherwise != workMode || len(modes.Items) != 4 || !modes.Items[0].Builtin {
				t.Fatalf("режимы: %+v %v", modes, err)
			}
			// Массив расписаний из fixturePatch заменяет массив набора целиком.
			reset := Schedules{Fixture: raw, Store: kv}
			err = reset.ResetPatch(ctx, []byte(`{"schedules":[],"modes":{"items":[{"id":"`+workMode+`","name":"Служебный","system":"service"}]}}`))
			if err != nil {
				t.Fatal(err)
			}
			items, err = svc.ListSchedules(ctx)
			modes, modeErr := svc.GetModes(ctx)
			if err != nil || modeErr != nil || len(items) != 0 || len(modes.Items) != 1 ||
				!modes.Items[0].Builtin || modes.Items[0].Off.RuleIDs == nil {
				t.Fatalf("подмена набора: %+v %+v %v %v", items, modes, err, modeErr)
			}
		})
	}
}
