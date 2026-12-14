package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func firstEdgeStorage(t *testing.T, e *edgeEnv) edgeUnit {
	t.Helper()
	for _, unit := range e.units(t) {
		if unit.Kind == "storage" {
			return unit
		}
	}
	t.Fatal("в индексе нет встроенного хранилища")
	return edgeUnit{}
}

func edgeStorageAt(t *testing.T, e *edgeEnv, parentUID string) edgeUnit {
	t.Helper()
	for _, unit := range e.units(t) {
		if unit.Kind == "storage" && unit.ParentID == parentUID {
			return unit
		}
	}
	t.Fatalf("нет storage у %s", parentUID)
	return edgeUnit{}
}

func patchEdgeResponse(e *edgeEnv, unit edgeUnit, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPatch, "/units/"+unit.UID, strings.NewReader(body))
	req.Header.Set("If-Match", unit.Version)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func patchEdge(t *testing.T, e *edgeEnv, unit edgeUnit, body string) *edgeUnit {
	t.Helper()
	rec := patchEdgeResponse(e, unit, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH %s: %d %s", unit.UID, rec.Code, rec.Body)
	}
	updated := e.unit(t, unit.UID)
	return &updated
}

func replicationOf(unit edgeUnit) map[string]any {
	replication, _ := unit.Properties["replication"].(map[string]any)
	return replication
}

func replicationState(unit edgeUnit) any {
	observed, _ := unit.Status["observed"].(map[string]any)
	status, _ := observed["replicationStatus"].(map[string]any)
	return status["state"]
}

func TestEdgeModeAllSetsReplica(t *testing.T) {
	e := newEdgeEnv(t, edgeFixturePatch(t))
	storage := firstEdgeStorage(t, e)
	camera := e.unit(t, storage.ParentID)
	storage = *patchEdge(t, e, storage, `{"properties":{"replication":{"mode":"all"}}}`)
	if replicationOf(storage)["mode"] != "all" {
		t.Fatalf("mode = %#v", replicationOf(storage))
	}
	if replicationState(storage) != "ok" {
		t.Fatalf("replicationStatus.state = %#v", replicationState(storage))
	}
	camera = e.unit(t, camera.UID)
	if camera.Properties["recordMode"] != "replica" {
		t.Fatalf("recordMode = %#v", camera.Properties["recordMode"])
	}
	if source := camera.Properties["replicaFrom"]; source != nil {
		t.Fatalf("встроенный источник должен быть null: %#v", source)
	}
	replications, err := e.conn.Replications(e.ctx, camera.UID)
	if err != nil || len(replications) != 1 {
		t.Fatalf("Replication: %+v, %v", replications, err)
	}
}

func TestEdgeOffRestoresPrevious(t *testing.T) {
	e := newEdgeEnv(t, edgeFixturePatch(t))
	storage := firstEdgeStorage(t, e)
	cameraUID := storage.ParentID
	storage = *patchEdge(t, e, storage, `{"properties":{"replication":{"mode":"all"}}}`)
	storage = *patchEdge(t, e, storage, `{"properties":{"replication":{"mode":"off"}}}`)
	if replicationOf(storage)["mode"] != "off" {
		t.Fatalf("mode = %#v", replicationOf(storage))
	}
	if replicationState(storage) != "off" {
		t.Fatalf("после off state = %#v", replicationState(storage))
	}
	camera := e.unit(t, cameraUID)
	if camera.Properties["recordMode"] != "always" {
		t.Fatalf("после off recordMode = %#v", camera.Properties["recordMode"])
	}
	replications, err := e.conn.Replications(e.ctx, cameraUID)
	if err != nil || len(replications) != 0 {
		t.Fatalf("после off Replication: %+v, %v", replications, err)
	}
}

func newMultiEdgeEnv(t *testing.T) *edgeEnv {
	t.Helper()
	var patch map[string]any
	if err := json.Unmarshal(edgeFixturePatch(t), &patch); err != nil {
		t.Fatal(err)
	}
	patch["stand"] = map[string]any{"multiChannel": true}
	raw, err := json.Marshal(patch)
	if err != nil {
		t.Fatal(err)
	}
	return newEdgeEnv(t, raw)
}

func TestEdgeExcludedCamerasOwnOnly(t *testing.T) {
	e := newMultiEdgeEnv(t)
	storage := edgeStorageAt(t, e, patchCamera)
	body := `{"properties":{"replication":{"mode":"all","excludedCameras":["` + multiChannelSecond + `"]}}}`
	storage = *patchEdge(t, e, storage, body)
	if got := replicationOf(storage)["mode"]; got != "all" {
		t.Fatalf("mode с исключением = %#v", got)
	}
	first := e.unit(t, storage.ParentID)
	second := e.unit(t, multiChannelSecond)
	if first.Properties["recordMode"] != "replica" || second.Properties["recordMode"] != "always" {
		t.Fatalf("режимы камер: first=%v second=%v", first.Properties["recordMode"], second.Properties["recordMode"])
	}
	got, _ := replicationOf(storage)["excludedCameras"].([]any)
	if len(got) != 1 || got[0] != multiChannelSecond {
		t.Fatalf("excludedCameras = %#v", got)
	}

	bad := `{"properties":{"replication":{"excludedCameras":["30000000-0000-4000-8000-000000000000"]}}}`
	if rec := patchEdgeResponse(e, storage, bad); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("чужая камера: %d %s", rec.Code, rec.Body)
	}
}

func TestEdgeNullsKeepExclusions(t *testing.T) {
	e := newMultiEdgeEnv(t)
	storage := edgeStorageAt(t, e, patchCamera)
	storage = *patchEdge(t, e, storage, `{"properties":{"replication":{"mode":"all","excludedCameras":["`+multiChannelSecond+`"]}}}`)
	storage = *patchEdge(t, e, storage, `{"properties":{"replication":null}}`)
	replication := replicationOf(storage)
	if replication["mode"] != "off" || len(replication["excludedCameras"].([]any)) != 1 {
		t.Fatalf("replication после null: %#v", replication)
	}
	storage = *patchEdge(t, e, storage, `{"properties":{"replication":{"excludedCameras":null}}}`)
	if got := replicationOf(storage)["excludedCameras"].([]any); len(got) != 0 {
		t.Fatalf("excludedCameras после null: %#v", got)
	}
}

func TestFrameSkipValues(t *testing.T) {
	e := newEdgeEnv(t, edgeFixturePatch(t))
	storage := firstEdgeStorage(t, e)
	storage = *patchEdge(t, e, storage, `{"properties":{"replication":{"frameSkip":"60"}}}`)
	if got := replicationOf(storage)["frameSkip"]; got != "60" {
		t.Fatalf("frameSkip = %#v", got)
	}
	storage = *patchEdge(t, e, storage, `{"properties":{"replication":{"frameSkip":null}}}`)
	if got := replicationOf(storage)["frameSkip"]; got != "none" {
		t.Fatalf("frameSkip после null = %#v", got)
	}
	if rec := patchEdgeResponse(e, storage, `{"properties":{"replication":{"frameSkip":"15"}}}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("неизвестный frameSkip: %d %s", rec.Code, rec.Body)
	}
	if rec := patchEdgeResponse(e, storage, `{"properties":{"replication":{"speedLimitMbps":5}}}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("speedLimitMbps не должен приниматься без записи NGP: %d %s", rec.Code, rec.Body)
	}
	if !e.pubs.hasMessage(t, "replication.changed", storage.UID) {
		t.Fatal("frameSkip не опубликовал replication.changed")
	}
}

func TestReplicationChangedPublished(t *testing.T) {
	e := newEdgeEnv(t, edgeFixturePatch(t))
	storage := firstEdgeStorage(t, e)
	patchEdge(t, e, storage, `{"properties":{"replication":{"mode":"all"}}}`)
	if !e.pubs.hasMessage(t, "replication.changed", storage.UID) {
		t.Fatal("смена режима не опубликовала replication.changed")
	}
}

// Правка хранилища не трогает камеру, которая забирает запись из другого архива: возвращать прежний режим
// нужно только камере, забирающей со встроенного (../consolem/api/profiles.js:2850-2884).
func TestEdgePatchKeepsArchiveReplica(t *testing.T) {
	for _, body := range []string{
		`{"properties":{"replication":{"frameSkip":"60"}}}`,
		`{"properties":{"replication":{"mode":"off","frameSkip":"60"}}}`,
	} {
		e := newEdgeEnv(t, edgeFixturePatch(t))
		storage := firstEdgeStorage(t, e)
		camera := e.unit(t, storage.ParentID)
		main, _ := camera.Properties["archiveId"].(string)
		other := "50000009-0000-4000-8000-000000000000"
		if main == other {
			other = "50000012-0000-4000-8000-000000000000"
		}
		patchEdge(t, e, camera, `{"properties":{"archiveId":"`+other+`","recordMode":"replica","replicaFrom":"`+main+`","extraArchives":[{"archiveId":"`+main+`","recordMode":"always","stream":"main"}]}}`)
		patchEdge(t, e, e.unit(t, storage.UID), body)
		camera = e.unit(t, camera.UID)
		if camera.Properties["recordMode"] != "replica" || camera.Properties["replicaFrom"] != main {
			t.Fatalf("%s: recordMode=%v replicaFrom=%v", body, camera.Properties["recordMode"], camera.Properties["replicaFrom"])
		}
	}
}

// Смешанное состояние — off; правка без mode и исключений камеры не трогает.
func TestEdgeFrameSkipKeepsMixedCameras(t *testing.T) {
	e := newMultiEdgeEnv(t)
	storage := edgeStorageAt(t, e, patchCamera)
	patchEdge(t, e, e.unit(t, multiChannelSecond), `{"properties":{"recordMode":"replica","replicaFrom":null}}`)
	storage = e.unit(t, storage.UID)
	if got := replicationOf(storage)["mode"]; got != "off" {
		t.Fatalf("смешанное состояние: mode = %#v", got)
	}
	patchEdge(t, e, storage, `{"properties":{"replication":{"frameSkip":"60"}}}`)
	if got := e.unit(t, multiChannelSecond).Properties["recordMode"]; got != "replica" {
		t.Fatalf("после frameSkip recordMode = %#v", got)
	}
	if got := e.unit(t, patchCamera).Properties["recordMode"]; got != "always" {
		t.Fatalf("вторая камера: recordMode = %#v", got)
	}
}

// Пользователь сам поменял режим или архив камеры: хранилище забывает прежний режим
// (../consolem/tests/api-edge.js:444-462, ../consolem/api/profiles.js:1559).
func TestEdgeMemoryForgottenByCameraPatch(t *testing.T) {
	e := newEdgeEnv(t, edgeFixturePatch(t))
	storage := firstEdgeStorage(t, e)
	cameraUID := storage.ParentID
	mode := func() any { return e.unit(t, cameraUID).Properties["recordMode"] }
	patchCam := func(body string) { patchEdge(t, e, e.unit(t, cameraUID), body) }
	set := func(body string) { patchEdge(t, e, e.unit(t, storage.UID), body) }

	patchCam(`{"properties":{"recordMode":"none"}}`)
	set(`{"properties":{"replication":{"mode":"all"}}}`)
	patchCam(`{"properties":{"recordMode":"always"}}`)
	patchCam(`{"properties":{"recordMode":"replica"}}`)
	set(`{"properties":{"replication":{"mode":"off"}}}`)
	if got := mode(); got != "always" {
		t.Fatalf("устаревший режим вернулся: %v", got)
	}

	// Правка, не касающаяся режима и архива, память не трогает.
	patchCam(`{"properties":{"recordMode":"none"}}`)
	set(`{"properties":{"replication":{"mode":"all"}}}`)
	patchCam(`{"name":"Переименована"}`)
	patchCam(`{"properties":{"preRecordSec":7}}`)
	set(`{"properties":{"replication":{"mode":"off"}}}`)
	if got := mode(); got != "none" {
		t.Fatalf("память потеряна без правки режима: %v", got)
	}
}

// Пропуски необязательны с контракта 0.82.0, а пустой список означает «пропусков нет». Бакенд этого
// не знает, поэтому ключа gaps в ответе быть не должно.
func TestEdgeReplicationStatusOmitsGaps(t *testing.T) {
	e := newEdgeEnv(t, edgeFixturePatch(t))
	observed, _ := firstEdgeStorage(t, e).Status["observed"].(map[string]any)
	status, _ := observed["replicationStatus"].(map[string]any)
	if state, ok := status["state"].(string); !ok || state == "" {
		t.Fatalf("нет state: replicationStatus = %#v", status)
	}
	if gaps, ok := status["gaps"]; ok {
		t.Fatalf("gaps = %#v, ключа быть не должно", gaps)
	}
}
