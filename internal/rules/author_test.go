package rules_test

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/rules"
)

type fakeAuthorNGP struct {
	admin  bool
	access map[string]int32
	reads  int
}

func (f *fakeAuthorNGP) IsAdmin(context.Context) (bool, error) { return f.admin, nil }

func (f *fakeAuthorNGP) BatchGetCameras(_ context.Context, aps []string) ([]ngp.Camera, []string, []string, error) {
	f.reads++
	var cameras []ngp.Camera
	var missing []string
	for _, ap := range aps {
		level, ok := f.access[ap]
		if !ok {
			missing = append(missing, ap)
			continue
		}
		cameras = append(cameras, ngp.Camera{AccessPoint: ap, Access: level})
	}
	return cameras, missing, nil, nil
}

func authorEnv(t *testing.T, author *fakeAuthorNGP) *ruleEnv {
	e := newRuleEnv(t)
	e.service.Authorizer = rules.NGPAuthor{NGP: author}
	return e
}

func wantTarget(t *testing.T, err error, want map[string]any) {
	t.Helper()
	wantProblemCode(t, err, http.StatusForbidden, problem.CodePermissionDenied)
	var p *problem.Problem
	errors.As(err, &p)
	if !reflect.DeepEqual(p.Params["target"], want) {
		t.Fatalf("params.target=%v, ожидали %v", p.Params["target"], want)
	}
}

func TestAuthorNoRightOnTarget403(t *testing.T) {
	e := authorEnv(t, &fakeAuthorNGP{access: map[string]int32{testCameraID: ngp.CameraAccessMonitoring}})
	_, err := e.service.Create(context.Background(), testSession(), ruleContent(false), e.idx)
	wantTarget(t, err, map[string]any{"uid": testCameraID})
	if len(e.fake.macros) != 0 || len(e.fake.kv) != 0 {
		t.Fatalf("при отказе прав записано: macros=%d kv=%d", len(e.fake.macros), len(e.fake.kv))
	}
}

func TestAuthorHiddenCamera403(t *testing.T) {
	e := authorEnv(t, &fakeAuthorNGP{access: map[string]int32{}})
	_, err := e.service.Create(context.Background(), testSession(), ruleContent(false), e.idx)
	wantTarget(t, err, map[string]any{"uid": testCameraID})
}

func TestAuthorTriggerTargetChecked(t *testing.T) {
	e := authorEnv(t, &fakeAuthorNGP{access: map[string]int32{testCameraID: ngp.CameraAccessMonitoring}})
	content := ruleContent(false)
	content["start"], content["runMode"] = "event", "always"
	content["steps"] = []any{}
	content["triggers"] = []any{map[string]any{"source": "unit", "kinds": []any{"camera"}, "event": "motion", "target": target(testCameraID), "match": map[string]any{}}}
	_, err := e.service.Create(context.Background(), testSession(), content, e.idx)
	wantTarget(t, err, map[string]any{"uid": testCameraID})
}

func TestAuthorDomainAreaNeedsAllCameras(t *testing.T) {
	e := authorEnv(t, &fakeAuthorNGP{access: map[string]int32{testCameraID: ngp.CameraAccessMonitoring}})
	content := ruleContent(false)
	domain := "10000001-0000-4000-8000-000000000001"
	step := armStep()
	step["target"] = map[string]any{"include": []any{map[string]any{"area": "domain", "uid": domain}}, "exclude": []any{}, "gone": []any{}, "fromEvent": false}
	content["steps"] = []any{step}
	_, err := e.service.Create(context.Background(), testSession(), content, e.idx)
	wantTarget(t, err, map[string]any{"area": "domain", "uid": domain})
}

func TestAuthorFullAllowed(t *testing.T) {
	e := authorEnv(t, &fakeAuthorNGP{access: map[string]int32{testCameraID: ngp.CameraAccessFull}})
	if _, err := e.service.Create(context.Background(), testSession(), ruleContent(false), e.idx); err != nil {
		t.Fatal(err)
	}
}

func TestAuthorAdminSkipsCameraRead(t *testing.T) {
	author := &fakeAuthorNGP{admin: true}
	e := authorEnv(t, author)
	if _, err := e.service.Create(context.Background(), testSession(), ruleContent(false), e.idx); err != nil {
		t.Fatal(err)
	}
	if author.reads != 0 {
		t.Fatalf("Администратор: прочитано камер %d раз", author.reads)
	}
}

func TestAuthorPutChecked(t *testing.T) {
	author := &fakeAuthorNGP{admin: true}
	e := authorEnv(t, author)
	r := e.create(t, ruleContent(false))
	author.admin = false
	author.access = map[string]int32{testCameraID: ngp.CameraAccessMonitoring}
	content := ruleContent(false)
	content["name"] = "Чужое"
	_, err := e.service.Put(context.Background(), testSession(), r["id"].(string), r["version"].(string), content, nil, e.idx)
	wantTarget(t, err, map[string]any{"uid": testCameraID})
}
