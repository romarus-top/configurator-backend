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
