package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

// driverOperation — POST /operations с одним шагом patch и wait: true; возвращает шаг операции.
func driverOperation(t *testing.T, env *patchEnv, key, uid, version, patch string) map[string]any {
	t.Helper()
	body := `{"idempotencyKey":"request-` + key + `","items":[{"uid":"` + uid + `","patch":` + patch + `}],"expectedVersions":{"` +
		uid + `":"` + version + `"},"wait":true}`
	rec := doReq(env.h, http.MethodPost, "/operations", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("операция %s: %d %s", patch, rec.Code, rec.Body)
	}
	op := decodeOperation(t, rec.Body.String())
	return op["items"].([]any)[0].(map[string]any)
}

func driverValue(t *testing.T, env *patchEnv, uid, name string) any {
	t.Helper()
	unit, _ := env.get(t, uid)
	return unit["properties"].(map[string]any)[name]
}

// lastSingleOperation — id последней одиночной правки в списке операций.
func lastSingleOperation(t *testing.T, env *patchEnv) string {
	t.Helper()
	rec := doReq(env.h, http.MethodGet, "/operations", "")
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || len(page.Items) == 0 {
		t.Fatalf("список операций: %s", rec.Body)
	}
	return page.Items[0]["id"].(string)
}

func revertRedo(t *testing.T, env *patchEnv, id, action string) {
	t.Helper()
	rec := doReq(env.h, http.MethodPost, "/operations/"+id+"/"+action, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("%s: %d %s", action, rec.Code, rec.Body)
	}
	op := env.waitOperation(t, decodeOperation(t, rec.Body.String())["id"].(string))
	if op["ok"] != op["total"] {
		t.Fatalf("%s не выполнен: %+v", action, op)
	}
}

// Подзадача 1: шаг patch операции и массовая правка принимают drv.* и проверяют их, как PATCH.
func TestCameraDriverOperation(t *testing.T) {
	fixture, uid := testDeviceFixturePatch(t)
	env := newPatchEnvFixture(t, fakengp.Options{}, unitver.Options{}, fixture)

	_, version := env.get(t, uid)
	calls := env.changeCalls()
	item := driverOperation(t, env, "drv-61", uid, version, `{"properties":{"drv.s0.parseFolderTimeout":61}}`)
	if item["state"] != "ok" {
		t.Fatalf("шаг 61: %+v", item)
	}
	if env.changeCalls() != calls+1 {
		t.Fatalf("ChangeConfig: %d вызовов, ожидали 1", env.changeCalls()-calls)
	}
	if got := driverValue(t, env, uid, "drv.s0.parseFolderTimeout"); got != float64(61) {
		t.Fatalf("в NGP parseFolderTimeout = %v, ожидали 61", got)
	}

	_, version = env.get(t, uid)
	calls = env.changeCalls()
	item = driverOperation(t, env, "drv-5000", uid, version, `{"properties":{"drv.s0.parseFolderTimeout":5000}}`)
	params, _ := item["params"].(map[string]any)
	if item["state"] != "fail" || item["code"] != "VALIDATION_FAILED" || params["reason"] != "maximum" ||
		params["keyword"] != "maximum" || params["limit"] != float64(3600) || params["field"] != "/properties/drv.s0.parseFolderTimeout" {
		t.Fatalf("шаг 5000: %+v", item)
	}
	if env.changeCalls() != calls {
		t.Fatalf("отказ шага дошёл до NGP: %d вызовов ChangeConfig", env.changeCalls()-calls)
	}

	// План проверяет тело без drv.*: поле вида с ошибкой по-прежнему отклоняется до шага.
	body := `{"idempotencyKey":"drv-bad-kind","items":[{"uid":"` + uid + `","patch":{"properties":{"ip":"1.2.3.4","drv.s0.compression":0}}}],"expectedVersions":{"` +
		uid + `":"` + version + `"},"wait":true}`
	if rec := doReq(env.h, http.MethodPost, "/operations", body); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("поле вида с ошибкой рядом с drv.*: %d %s", rec.Code, rec.Body)
	}

	// Имя канала и параметр драйвера канала — один элемент changed.
	_, version = env.get(t, uid)
	item = driverOperation(t, env, "drv-name", uid, version, `{"name":"Камера шага","properties":{"drv.ch.timeOffset":"7"}}`)
	if item["state"] != "ok" {
		t.Fatalf("имя и drv.ch: %+v", item)
	}
	unit, _ := env.get(t, uid)
	if unit["name"] != "Камера шага" || unit["properties"].(map[string]any)["drv.ch.timeOffset"] != "7" {
		t.Fatalf("после шага: name=%v timeOffset=%v", unit["name"], unit["properties"].(map[string]any)["drv.ch.timeOffset"])
	}

	// POST /units/validate.
	rec := doReq(env.h, http.MethodPost, "/units/validate", `{"items":[`+
		`{"uid":"`+uid+`","patch":{"properties":{"drv.x.y":1}}},`+
		`{"uid":"`+uid+`","patch":{"properties":{"drv.s0.compression":0}}},`+
		`{"uid":"`+uid+`","patch":{"properties":{"drv.s0.parseFolderTimeout":5000}}}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("validate: %d %s", rec.Code, rec.Body)
	}
	var rows struct {
		Items []struct {
			OK     bool `json:"ok"`
			Errors []struct {
				Code   string         `json:"code"`
				Field  string         `json:"field"`
				Params map[string]any `json:"params"`
			} `json:"errors"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil || len(rows.Items) != 3 {
		t.Fatalf("validate: %s", rec.Body)
	}
	if rows.Items[0].OK || len(rows.Items[0].Errors) != 1 || rows.Items[0].Errors[0].Field != "/properties/drv.x.y" {
		t.Errorf("строка drv.x.y: %s", rec.Body)
	}
	if !rows.Items[1].OK {
		t.Errorf("строка drv.s0.compression: %s", rec.Body)
	}
	if rows.Items[2].OK || rows.Items[2].Errors[0].Params["reason"] != "maximum" {
		t.Errorf("строка 5000: %s", rec.Body)
	}
}

// Подзадача 1: PATCH с drv.* и полями записи или папками идёт шагом операции, а не отказом 422.
func TestCameraDriverPatchWithRecording(t *testing.T) {
	fixture, uid := testDeviceFixturePatch(t)
	env := newPatchEnvFixture(t, fakengp.Options{}, unitver.Options{}, fixture)

	start, version := env.get(t, uid)
	mode := "always"
	if start["properties"].(map[string]any)["recordMode"] == "always" {
		mode = "none"
	}
	beforeMode := start["properties"].(map[string]any)["recordMode"]
	rec := env.patch(uid, version, `{"properties":{"recordMode":"`+mode+`","drv.ptz.autoIris":false}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH запись и drv: %d %s", rec.Code, rec.Body)
	}
	recordOp := lastSingleOperation(t, env)
	unit, _ := env.get(t, uid)
	props := unit["properties"].(map[string]any)
	if props["recordMode"] != mode || props["drv.ptz.autoIris"] != false {
		t.Fatalf("после PATCH: recordMode=%v autoIris=%v", props["recordMode"], props["drv.ptz.autoIris"])
	}

	// Откат правки «запись + drv» возвращает оба.
	revertRedo(t, env, recordOp, "revert")
	props = func() map[string]any { u, _ := env.get(t, uid); return u["properties"].(map[string]any) }()
	if props["recordMode"] != beforeMode || props["drv.ptz.autoIris"] != true {
		t.Fatalf("после отката: recordMode=%v (было %v) autoIris=%v", props["recordMode"], beforeMode, props["drv.ptz.autoIris"])
	}

	// Отказ шага — тот же 422, что у прямого PATCH.
	// Версия — из записи SharedKV: GET после отката правки записи отдаёт прежнюю (см. «Открытое» отчёта).
	calls := env.changeCalls()
	version = unitver.Version(env.record(t, uid))
	rec = env.patch(uid, version, `{"properties":{"recordMode":"`+mode+`","drv.s0.parseFolderTimeout":5000}}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("PATCH 5000 с записью: %d %s", rec.Code, rec.Body)
	}
	pr := decodeBody(t, rec.Body.Bytes())
	params, _ := pr["params"].(map[string]any)
	if pr["code"] != "VALIDATION_FAILED" || pr["field"] != "/properties/drv.s0.parseFolderTimeout" || params["reason"] != "maximum" || params["limit"] != float64(3600) {
		t.Fatalf("отказ: %s", rec.Body)
	}
	if env.changeCalls() != calls {
		t.Errorf("отказ дошёл до NGP: %d вызовов ChangeConfig", env.changeCalls()-calls)
	}

	// Папки и drv.* — тоже одной правкой.
	unit, _ = env.get(t, uid)
	folders, _ := json.Marshal(unit["folders"].([]any)[1:])
	rec = env.patch(uid, unitver.Version(env.record(t, uid)), `{"folders":`+string(folders)+`,"properties":{"drv.s0.compression":0}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH папки и drv: %d %s", rec.Code, rec.Body)
	}
	unit, _ = env.get(t, uid)
	if got := unit["properties"].(map[string]any)["drv.s0.compression"]; got != float64(0) {
		t.Fatalf("после правки папок: compression=%v folders=%v", got, unit["folders"])
	}
	if !slices.Equal(unit["folders"].([]any), mustAnySlice(t, folders)) {
		t.Errorf("папки после правки: %v, ожидали %s", unit["folders"], folders)
	}
}

func mustAnySlice(t *testing.T, raw []byte) []any {
	t.Helper()
	var values []any
	if err := json.Unmarshal(raw, &values); err != nil {
		t.Fatal(err)
	}
	return values
}

// Подзадача 2: откат и повтор правки drv.*.
func TestCameraDriverRevertRedo(t *testing.T) {
	fixture, uid := testDeviceFixturePatch(t)
	env := newPatchEnvFixture(t, fakengp.Options{}, unitver.Options{}, fixture)

	_, version := env.get(t, uid)
	if rec := env.patch(uid, version, `{"properties":{"drv.s0.parseFolderTimeout":61}}`); rec.Code != http.StatusOK {
		t.Fatalf("PATCH 61: %d %s", rec.Code, rec.Body)
	}
	id := lastSingleOperation(t, env)
	revertRedo(t, env, id, "revert")
	if got := driverValue(t, env, uid, "drv.s0.parseFolderTimeout"); got != float64(60) {
		t.Fatalf("после отката: %v, ожидали 60", got)
	}
	revertRedo(t, env, id, "redo")
	if got := driverValue(t, env, uid, "drv.s0.parseFolderTimeout"); got != float64(61) {
		t.Fatalf("после повтора: %v, ожидали 61", got)
	}

	unit, version := env.get(t, uid)
	name := unit["name"]
	offset := unit["properties"].(map[string]any)["drv.ch.timeOffset"]
	if rec := env.patch(uid, version, `{"name":"Камера отката","properties":{"drv.ch.timeOffset":"9"}}`); rec.Code != http.StatusOK {
		t.Fatalf("PATCH name + timeOffset: %d %s", rec.Code, rec.Body)
	}
	revertRedo(t, env, lastSingleOperation(t, env), "revert")
	unit, _ = env.get(t, uid)
	if unit["name"] != name || unit["properties"].(map[string]any)["drv.ch.timeOffset"] != offset {
		t.Fatalf("после отката: name=%v timeOffset=%v, ожидали %v %v", unit["name"], unit["properties"].(map[string]any)["drv.ch.timeOffset"], name, offset)
	}

	// Шаг операции тоже кладёт drv.* в историю: откат операции возвращает значение.
	_, version = env.get(t, uid)
	op := doReq(env.h, http.MethodPost, "/operations", `{"idempotencyKey":"drv-op-revert","items":[{"uid":"`+uid+
		`","patch":{"properties":{"drv.s0.compression":0}}}],"expectedVersions":{"`+uid+`":"`+version+`"},"wait":true}`)
	if op.Code != http.StatusOK {
		t.Fatalf("операция: %d %s", op.Code, op.Body)
	}
	revertRedo(t, env, decodeOperation(t, op.Body.String())["id"].(string), "revert")
	if got := driverValue(t, env, uid, "drv.s0.compression"); got != float64(1) {
		t.Fatalf("после отката операции compression = %v, ожидали 1", got)
	}
}

// Подзадача 3: сверка исхода шага (resolvePatch) учитывает drv.*.
func TestCameraDriverResolve(t *testing.T) {
	fixture, uid := testDeviceFixturePatch(t)
	env := newPatchEnvFixture(t, fakengp.Options{}, unitver.Options{}, fixture)
	stepper := NewOperationStepper(120 * time.Second)
	stepper.Source = env.source
	stepper.Sessions = env.sessions

	item := oprec.Item{
		Index: 0, TargetID: uid, Action: "patch",
		Req: json.RawMessage(`{"properties":{"drv.s0.parseFolderTimeout":61}}`),
		Undo: oprec.Undo{
			Before: json.RawMessage(`{"drv.s0.parseFolderTimeout":60}`),
			After:  json.RawMessage(`{"drv.s0.parseFolderTimeout":61}`),
		},
	}
	op := oprec.Op{ID: "drv-resolve", Actor: "root", State: "running", Items: []oprec.Item{item}}
	intent := oprec.Intent{Index: 0, Gen: 1, At: time.Now().Add(-time.Hour)}
	resolve := func() (state string, code any, reexec, unknown bool) {
		result := stepper.Resolve(env.ctx, env.conn, op, item, intent, time.Now())
		var c any
		if result.Item.Code != nil {
			c = *result.Item.Code
		}
		return result.Item.State, c, result.Reexec, result.Unknown
	}

	// Значение старое — шаг выполняется заново.
	if state, code, reexec, _ := resolve(); !reexec {
		t.Fatalf("старое значение: state=%v code=%v, ожидали повтор выполнения", state, code)
	}

	setDriver := func(value int) {
		t.Helper()
		_, version := env.get(t, uid)
		body := `{"properties":{"drv.s0.parseFolderTimeout":` + map[int]string{61: "61", 62: "62"}[value] + `}}`
		if rec := env.patch(uid, version, body); rec.Code != http.StatusOK {
			t.Fatalf("PATCH %d: %d %s", value, rec.Code, rec.Body)
		}
	}
	// Значение новое — шаг закрыт как ok.
	setDriver(61)
	if state, code, reexec, unknown := resolve(); state != "ok" || reexec || unknown {
		t.Fatalf("новое значение: state=%v code=%v reexec=%v unknown=%v", state, code, reexec, unknown)
	}
	// Чужое третье значение — VERSION_MISMATCH.
	setDriver(62)
	if state, code, _, _ := resolve(); state != "fail" || code != "VERSION_MISMATCH" {
		t.Fatalf("чужое значение: state=%v code=%v", state, code)
	}
}

// Подзадача 3: ChangeConfig не подтвердился, а значение уже в NGP — шаг операции ok, прямой PATCH — 200;
// не записано — PATCH отвечает 502, а не 200.
func TestCameraDriverWriteFailure(t *testing.T) {
	fixture, uid := testDeviceFixturePatch(t)
	env := newPatchEnvFixture(t, fakengp.Options{}, unitver.Options{}, fixture)
	ctl := httptest.NewServer(env.server.ControlHandler())
	t.Cleanup(ctl.Close)
	failAfter := func() {
		t.Helper()
		resp, err := http.Post(ctl.URL+"/control/fail-next", "application/json",
			strings.NewReader(`{"method":"ChangeConfig","n":1,"after":true}`))
		if err != nil || resp.StatusCode != http.StatusNoContent {
			t.Fatalf("fail-next: %v %v", err, resp)
		}
		resp.Body.Close()
	}

	_, version := env.get(t, uid)
	failAfter()
	item := driverOperation(t, env, "drv-fail-after", uid, version, `{"properties":{"drv.s0.parseFolderTimeout":61}}`)
	if item["state"] != "ok" {
		t.Fatalf("шаг после сбоя ответа: %+v", item)
	}

	// Прямой PATCH: сбой после записи — 200; сбой без записи — 502.
	_, version = env.get(t, uid)
	failAfter()
	if rec := env.patch(uid, version, `{"properties":{"drv.s0.parseFolderTimeout":62}}`); rec.Code != http.StatusOK {
		t.Fatalf("PATCH со сбоем после записи: %d %s", rec.Code, rec.Body)
	}
	_, version = env.get(t, uid)
	env.ngp.mu.Lock()
	env.ngp.hook = func(_ context.Context, _ []ngp.UnitChange) (ngp.ChangeResult, error) {
		return ngp.ChangeResult{}, errors.New("сбой до записи")
	}
	env.ngp.mu.Unlock()
	if rec := env.patch(uid, version, `{"properties":{"drv.s0.parseFolderTimeout":63}}`); rec.Code != http.StatusBadGateway {
		t.Fatalf("PATCH без записи: %d %s", rec.Code, rec.Body)
	}
	env.ngp.mu.Lock()
	env.ngp.hook = nil
	env.ngp.mu.Unlock()
	if got := driverValue(t, env, uid, "drv.s0.parseFolderTimeout"); got != float64(62) {
		t.Fatalf("значение после сбоя без записи: %v, ожидали 62", got)
	}
}
