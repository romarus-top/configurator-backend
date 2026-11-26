package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
	"github.com/romarus-top/configurator-backend/internal/problem"
	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

type stubVolumeStates struct {
	states map[string]ngp.VolumeState
	err    error
}

func (s stubVolumeStates) VolumesState(context.Context, string, []string) (map[string]ngp.VolumeState, error) {
	return s.states, s.err
}

func volumeStateIndex(t *testing.T, inactive bool) (*index.Index, index.Entry) {
	t.Helper()
	properties := map[string]any{"state": "ready", "usedPercent": float64(0)}
	if inactive {
		properties["state"] = "off"
	}
	snapshot := index.Snapshot{
		Domain:   index.Domain{UID: "D"},
		Nodes:    []index.Node{{UID: "hosts/N", Name: "N", Allocated: true}},
		Storages: []index.Storage{{UID: "hosts/N/MultimediaStorage.A", NodeUID: "hosts/N", Name: "A", Storage: "block"}},
		Volumes:  []index.Volume{{UID: "hosts/N/MultimediaStorage.A/ArchiveVolume.v", StorageUID: "hosts/N/MultimediaStorage.A", Name: "v", Properties: properties}},
	}
	idx, err := index.Build(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	page, err := idx.List(index.Filter{Kinds: []string{"volume"}}, "", 10)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("том в индексе: %v %+v", err, page)
	}
	return idx, page.Items[0].Entry
}

// Л-2, В-В2: состояния тома NGP переводятся только в значения перечня контракта.
func TestVolumeStateMapping(t *testing.T) {
	cases := []struct {
		ngp      string
		inactive bool
		want     string
	}{
		{"OPENING", false, "open"},
		{"FORMATTING", false, "format"},
		{"UNMOUNTED", false, "open"},
		{"MOUNTED", false, "ready"},
		{"ERROR_STATE", false, "broken"},
		{"FILE_ERROR_STATE", false, "error"},
		{"IN_MAINTENANCE", false, "maint"},
		{"STATE_UNSPECIFIED", false, "error"},
		{"SOMETHING_NEW", false, "error"},
		// off — том с autoMount=false (UNIT_STATUS_INACTIVE) при любом состоянии, кроме ошибок.
		{"UNMOUNTED", true, "off"},
		{"MOUNTED", true, "off"},
		{"OPENING", true, "off"},
		{"ERROR_STATE", true, "broken"},
		{"FILE_ERROR_STATE", true, "error"},
	}
	for _, tc := range cases {
		idx, entry := volumeStateIndex(t, tc.inactive)
		source := stubVolumeStates{states: map[string]ngp.VolumeState{entry.NGPUID: {State: tc.ngp, CapacityBytes: 4, UsedBytes: 1}}}
		got, err := readVolumeState(t.Context(), source, idx, entry)
		if err != nil {
			t.Fatalf("%s: %v", tc.ngp, err)
		}
		if got.Properties["state"] != tc.want || got.Properties["usedPercent"] != float64(25) {
			t.Errorf("%s inactive=%v: state=%v usedPercent=%v, ожидали %s", tc.ngp, tc.inactive, got.Properties["state"], got.Properties["usedPercent"], tc.want)
		}
	}
}

// Л-2, В-В2: ошибка GetVolumesState — тело тома без state и usedPercent, а не ошибка ответа.
func TestVolumeStateErrorDropsState(t *testing.T) {
	idx, entry := volumeStateIndex(t, false)
	got, err := readVolumeState(t.Context(), stubVolumeStates{err: errors.New("Can't resolve reference")}, idx, entry)
	if err != nil {
		t.Fatalf("ошибка чтения состояния ушла в ответ: %v", err)
	}
	if _, ok := got.Properties["state"]; ok {
		t.Errorf("state при ошибке: %v", got.Properties["state"])
	}
	if _, ok := got.Properties["usedPercent"]; ok {
		t.Errorf("usedPercent при ошибке: %v", got.Properties["usedPercent"])
	}
	if entry.Properties["state"] != "ready" {
		t.Errorf("чтение изменило свойства индекса: %v", entry.Properties)
	}
}

// Л-2: стенд ~0,9 с после создания хранилища отвечает в GetVolumesState INVALID_ARGUMENT.
// GET тома в этом окне — 200 без state.
func TestGetVolumeInStorageResolveWindow(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{StorageResolveDelay: time.Minute}, unitver.Options{})
	body := `{"items":[{"kind":"archive.local","parentId":"` + writeServer + `","name":"Окно","properties":{"storage":"object","encrypted":false,"retentionDays":14,"provider":null},"children":[{"kind":"volume","name":"O:\\A","properties":{"disk":"O:","dir":"O:\\A","sizeBytes":1024,"mode":"dir"}}]}]}`
	rec := doReq(e.h, http.MethodPost, "/units", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("хранилище: %d %s", rec.Code, rec.Body)
	}
	var response struct {
		Done []struct {
			Units []map[string]any `json:"units"`
		} `json:"done"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || len(response.Done) != 1 || len(response.Done[0].Units) != 2 {
		t.Fatalf("ответ хранилища: %s", rec.Body)
	}
	volumeID := response.Done[0].Units[1]["uid"].(string)
	got := doReq(e.h, http.MethodGet, "/units/"+volumeID, "")
	if got.Code != http.StatusOK {
		t.Fatalf("GET тома в окне: %d %s", got.Code, got.Body)
	}
	var current map[string]any
	if err := json.Unmarshal(got.Body.Bytes(), &current); err != nil {
		t.Fatal(err)
	}
	if state, ok := current["properties"].(map[string]any)["state"]; ok {
		t.Fatalf("state в окне ошибки: %v", state)
	}
}

// В-В3: отказ шага PERMISSION_DENIED — 403, VALIDATION_FAILED с полем — 422 с field.
func TestItemProblemMoveRefusals(t *testing.T) {
	denied, invalid := "PERMISSION_DENIED", "VALIDATION_FAILED"
	p, _ := itemProblem(oprec.Item{Code: &denied}).(*problem.Problem)
	if p == nil || p.Status != http.StatusForbidden || p.Code != denied {
		t.Fatalf("PERMISSION_DENIED: %+v", p)
	}
	p, _ = itemProblem(oprec.Item{Code: &invalid, Params: map[string]any{"field": "/endpoints"}}).(*problem.Problem)
	if p == nil || p.Status != http.StatusUnprocessableEntity || p.Field != "/endpoints" {
		t.Fatalf("VALIDATION_FAILED: %+v", p)
	}
}
