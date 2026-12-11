package rules_test

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/rulecomp"
	"configurator-backend/internal/rules"
)

func runKey() rules.RunRequest { return rules.RunRequest{IdempotencyKey: "run-key-0001"} }

func wantReason(t *testing.T, err error, code string) {
	t.Helper()
	wantProblemCode(t, err, http.StatusConflict, problem.CodeNotRunnable)
	var p *problem.Problem
	errors.As(err, &p)
	reason, _ := p.Params["reason"].(map[string]any)
	if reason["code"] != code {
		t.Fatalf("params.reason=%v, ожидали code=%s", p.Params["reason"], code)
	}
}

func TestRunDisabled409(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(false))
	_, err := e.service.Run(context.Background(), testSession(), r["id"].(string), runKey(), e.idx)
	wantReason(t, err, "off")
	if len(e.fake.launches) != 0 {
		t.Fatal("выключенное правило запущено: NGP запускает и выключенный макрос (П-С-115)")
	}
}

func TestRunNotDeclared409(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(true))
	id := r["id"].(string)
	e.fake.setRecordContent(t, id, func(c rulecomp.Content) {
		c["steps"] = []any{map[string]any{"type": "unitAction", "action": "outside.catalog", "target": target(testCameraID), "params": map[string]any{}}}
	})
	_, err := e.service.Run(context.Background(), testSession(), id, runKey(), e.idx)
	wantReason(t, err, "action.notDeclared")
}

func TestRunNotFound404(t *testing.T) {
	e := newRuleEnv(t)
	_, err := e.service.Run(context.Background(), testSession(), "70000000-0000-4000-8000-000000000099", runKey(), e.idx)
	wantProblemCode(t, err, http.StatusNotFound, problem.CodeNotFound)
}

func TestRunFire(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(true))
	id := r["id"].(string)
	fire, err := e.service.Run(context.Background(), testSession(), id, runKey(), e.idx)
	if err != nil {
		t.Fatal(err)
	}
	if fire.ID == "" || fire.RuleID != id || fire.By != "manual" || fire.Result != "waiting" || len(fire.Events) != 0 {
		t.Fatalf("fire=%+v", fire)
	}
	if len(fire.Steps) != 1 || fire.Steps[0].DeviceID == nil || *fire.Steps[0].DeviceID != testCameraID || fire.Steps[0].State != "waiting" || fire.Steps[0].Path != "0" {
		t.Fatalf("steps=%+v", fire.Steps)
	}
	if !reflect.DeepEqual(e.fake.launches, []string{id}) {
		t.Fatalf("launches=%v", e.fake.launches)
	}
}

func TestRunIdempotent(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(true))
	id := r["id"].(string)
	first, err := e.service.Run(context.Background(), testSession(), id, runKey(), e.idx)
	if err != nil {
		t.Fatal(err)
	}
	again, err := e.service.Run(context.Background(), testSession(), id, runKey(), e.idx)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != first.ID || len(e.fake.launches) != 1 {
		t.Fatalf("повтор ключа: id %s→%s, запусков %d", first.ID, again.ID, len(e.fake.launches))
	}
	other, err := e.service.Run(context.Background(), testSession(), id, rules.RunRequest{IdempotencyKey: "run-key-0002"}, e.idx)
	if err != nil || other.ID == first.ID || len(e.fake.launches) != 2 {
		t.Fatalf("новый ключ: err=%v id=%s запусков=%d", err, other.ID, len(e.fake.launches))
	}
}

func TestRunInternalAfterCreateRetried(t *testing.T) {
	defer func(d time.Duration) { rules.LaunchRetryDelay = d }(rules.LaunchRetryDelay)
	rules.LaunchRetryDelay = time.Millisecond
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(true))
	e.fake.launchErrs = []error{ngp.ErrLaunchInternal}
	if _, err := e.service.Run(context.Background(), testSession(), r["id"].(string), runKey(), e.idx); err != nil {
		t.Fatal(err)
	}
	if len(e.fake.launches) != 2 {
		t.Fatalf("запусков %d, ожидали повтор после INTERNAL", len(e.fake.launches))
	}
}

func TestRunInternalAfterCreate503(t *testing.T) {
	defer func(d time.Duration) { rules.LaunchRetryDelay = d }(rules.LaunchRetryDelay)
	rules.LaunchRetryDelay = time.Millisecond
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(true))
	e.fake.launchErrs = []error{ngp.ErrLaunchInternal, ngp.ErrLaunchInternal}
	_, err := e.service.Run(context.Background(), testSession(), r["id"].(string), runKey(), e.idx)
	wantProblemCode(t, err, http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable)
	// Ключ не занят отказом: повтор с тем же ключом запускает снова.
	if _, err := e.service.Run(context.Background(), testSession(), r["id"].(string), runKey(), e.idx); err != nil {
		t.Fatal(err)
	}
}

func TestRunPermissionDeniedHasMacroRight(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(true))
	e.fake.launchErrs = []error{problem.New(http.StatusForbidden, problem.CodePermissionDenied, "нет права")}
	_, err := e.service.Run(context.Background(), testSession(), r["id"].(string), runKey(), e.idx)
	var p *problem.Problem
	if !errors.As(err, &p) || p.Status != http.StatusForbidden || p.Code != problem.CodePermissionDenied {
		t.Fatalf("err = %v, ожидали 403 PERMISSION_DENIED", err)
	}
	right, _ := p.Params["right"].(map[string]any)
	if right["class"] != "macro" || right["level"] != "FULL" {
		t.Fatalf("params.right = %#v, ожидали {class: macro, level: FULL}", p.Params["right"])
	}
}

func TestRunFireStepsHaveNoTraceNote(t *testing.T) {
	e := newRuleEnv(t)
	c := ruleContent(true)
	c["steps"] = []any{
		map[string]any{"control": "wait", "sec": 5},
		map[string]any{"type": "unitAction", "action": "arm", "target": target(testCameraID), "params": map[string]any{}},
	}
	r := e.create(t, c)
	fire, err := e.service.Run(context.Background(), testSession(), r["id"].(string), runKey(), e.idx)
	if err != nil {
		t.Fatal(err)
	}
	if len(fire.Steps) != 2 {
		t.Fatalf("шагов = %d, ожидали 2", len(fire.Steps))
	}
	for i, step := range fire.Steps {
		if step.State != "waiting" {
			t.Fatalf("шаг %d: state=%q, ожидали waiting", i, step.State)
		}
		if step.Note == nil || step.Note["code"] != "fire.noTrace" {
			t.Fatalf("шаг %d: note=%#v, ожидали {code: fire.noTrace, params: {}}", i, step.Note)
		}
		if params, ok := step.Note["params"].(map[string]any); !ok || len(params) != 0 {
			t.Fatalf("шаг %d: note.params=%#v, ожидали пустой объект", i, step.Note["params"])
		}
	}
}
