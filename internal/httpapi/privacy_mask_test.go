package httpapi

import (
	"encoding/json"
	"math"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

var privacySquare = []any{
	[]any{0.1, 0.1}, []any{0.3, 0.1}, []any{0.3, 0.3}, []any{0.1, 0.3},
}

func privacyMasks(count int) []any {
	masks := make([]any, count)
	for i := range masks {
		masks[i] = map[string]any{"points": privacySquare}
	}
	return masks
}

func privacyPatchBody(t *testing.T, masks any) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{"properties": map[string]any{"privacyMasks": masks}})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func responseProperties(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var unit struct {
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(body, &unit); err != nil {
		t.Fatal(err)
	}
	return unit.Properties
}

func TestPatchPrivacyMasksValidationDoesNotChangeVersion(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	longPoints := make([]any, 65)
	for i := range longPoints {
		longPoints[i] = []any{float64(i) / 100, 0.5}
	}
	tests := []struct {
		masks any
		field string
	}{
		{[]any{map[string]any{"points": privacySquare[:2]}}, "/properties/privacyMasks/0/points"},
		{[]any{map[string]any{"points": longPoints}}, "/properties/privacyMasks/0/points"},
		{[]any{map[string]any{"points": privacySquare}, map[string]any{"points": []any{[]any{0.1, 0.1}, []any{1.2, 0.1}, []any{0.3, 0.3}}}}, "/properties/privacyMasks/1/points/1/0"},
		{privacyMasks(17), "/properties/privacyMasks"},
		{[]any{map[string]any{"points": privacySquare, "look": "black"}}, "/properties/privacyMasks/0/look"},
	}
	for _, test := range tests {
		rec := e.patch(patchCamera, version, privacyPatchBody(t, test.masks))
		wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
		var p struct {
			Field string `json:"field"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p.Field != test.field {
			t.Errorf("field = %q, ожидали %q; тело %s", p.Field, test.field, rec.Body)
		}
	}
	if _, got := e.get(t, patchCamera); got != version {
		t.Fatalf("версия после отказов = %q, ожидали %q", got, version)
	}
	if e.changeCalls() != 0 {
		t.Fatalf("отказы вызвали ChangeConfig %d раз", e.changeCalls())
	}
}

func cameraListItems(t *testing.T, e *patchEnv) []struct {
	UID        string         `json:"uid"`
	Properties map[string]any `json:"properties"`
} {
	t.Helper()
	rec := doReq(e.h, http.MethodGet, "/units?kind=camera&limit=1000", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /units: %d %s", rec.Code, rec.Body)
	}
	var page struct {
		Items []struct {
			UID        string         `json:"uid"`
			Properties map[string]any `json:"properties"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	return page.Items
}

func TestPatchPrivacyMasksAddAndReadWithoutSeparateUnits(t *testing.T) {
	for _, count := range []int{1, 16} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
			_, version := e.get(t, patchCamera)
			before := cameraListItems(t, e)
			masks := privacyMasks(count)
			rec := e.patch(patchCamera, version, privacyPatchBody(t, masks))
			if rec.Code != http.StatusOK {
				t.Fatalf("PATCH %d масок: %d %s", count, rec.Code, rec.Body)
			}
			if got := responseProperties(t, rec.Body.Bytes())["privacyMasks"]; !reflect.DeepEqual(got, masks) {
				t.Fatalf("privacyMasks ответа = %#v", got)
			}
			added, changed, removed := e.ngp.lastChange()
			if len(added) != count || len(changed) != 0 || len(removed) != 0 {
				t.Fatalf("ChangeConfig: added=%d changed=%d removed=%d", len(added), len(changed), len(removed))
			}
			for _, add := range added {
				polygon, ok := add.Props["privacy_mask"].(ngp.SimplePolygon)
				if add.Type != "PrivacyMask" || add.ParentUID == "" || add.Props["privacy_mask_type"] != int32(0) || !ok || len(polygon.Points) != 4 {
					t.Errorf("added = %+v", add)
				}
			}
			got, _ := e.get(t, patchCamera)
			if !reflect.DeepEqual(got["properties"].(map[string]any)["privacyMasks"], masks) {
				t.Fatalf("GET после записи = %#v", got["properties"])
			}
			after := cameraListItems(t, e)
			if len(after) != len(before) {
				t.Fatalf("маски стали объектами списка: было %d, стало %d", len(before), len(after))
			}
			found := false
			for _, item := range after {
				if item.UID == patchCamera {
					found = true
					if !reflect.DeepEqual(item.Properties["privacyMasks"], masks) {
						t.Errorf("privacyMasks в списке = %#v", item.Properties["privacyMasks"])
					}
				}
			}
			if !found {
				t.Fatal("камера не найдена в списке")
			}
		})
	}
}

func readPrivacyMaskUnits(t *testing.T, e *patchEnv) []ngp.Unit {
	t.Helper()
	cameras, _, _, err := e.conn.BatchGetCameras(e.ctx, []string{patchCamera})
	if err != nil || len(cameras) != 1 {
		t.Fatalf("BatchGetCameras = %v, %v", cameras, err)
	}
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{cameras[0].DeviceID + "/VideoChannel.0"}, 5)
	if err != nil || len(units) != 1 {
		t.Fatalf("ListUnits = %v, %v", units, err)
	}
	var masks []ngp.Unit
	for _, child := range units[0].Children {
		if child.Type == "PrivacyMask" {
			masks = append(masks, child)
		}
	}
	return masks
}

func addTwoPrivacyMasks(t *testing.T, e *patchEnv) string {
	t.Helper()
	_, version := e.get(t, patchCamera)
	rec := e.patch(patchCamera, version, privacyPatchBody(t, privacyMasks(2)))
	if rec.Code != http.StatusOK {
		t.Fatalf("добавление двух масок: %d %s", rec.Code, rec.Body)
	}
	return strings.Trim(rec.Header().Get("ETag"), `"`)
}

func TestPatchPrivacyMasksChangedKeepsMosaicAndSkipsUnchanged(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	addTwoPrivacyMasks(t, e)
	masks := readPrivacyMaskUnits(t, e)
	if len(masks) != 2 {
		t.Fatalf("маски NGP = %v", masks)
	}
	firstPolygon := masks[0].Properties["privacy_mask"].(ngp.SimplePolygon)
	if _, err := e.conn.ChangeConfig(e.ctx, nil, []ngp.UnitChange{{
		UID: masks[0].UID, Type: "PrivacyMask",
		Props: map[string]any{"privacy_mask": firstPolygon, "privacy_mask_type": int32(1)},
	}}, nil); err != nil {
		t.Fatal(err)
	}
	_, version := e.get(t, patchCamera)
	changedFirst := map[string]any{"points": []any{[]any{0.5, 0.5}, []any{0.6, 0.5}, []any{0.6, 0.6}}}
	rec := e.patch(patchCamera, version, privacyPatchBody(t, []any{changedFirst, privacyMasks(1)[0]}))
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	added, changed, removed := e.ngp.lastChange()
	if len(added) != 0 || len(changed) != 1 || len(removed) != 0 {
		t.Fatalf("ChangeConfig: added=%d changed=%d removed=%d", len(added), len(changed), len(removed))
	}
	if changed[0].UID != masks[0].UID || changed[0].Props["privacy_mask_type"] != int32(1) {
		t.Fatalf("changed = %+v, ожидали первую маску с Mosaic", changed[0])
	}
}

func TestPatchPrivacyMasksRemoveTailNullAndEmpty(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	version := addTwoPrivacyMasks(t, e)
	masks := readPrivacyMaskUnits(t, e)
	rec := e.patch(patchCamera, version, privacyPatchBody(t, privacyMasks(1)))
	if rec.Code != http.StatusOK {
		t.Fatalf("сокращение: %d %s", rec.Code, rec.Body)
	}
	added, changed, removed := e.ngp.lastChange()
	if len(added) != 0 || len(changed) != 0 || len(removed) != 1 || removed[0].UID != masks[1].UID {
		t.Fatalf("сокращение: added=%v changed=%v removed=%v", added, changed, removed)
	}
	version = strings.Trim(rec.Header().Get("ETag"), `"`)
	rec = e.patch(patchCamera, version, privacyPatchBody(t, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("null: %d %s", rec.Code, rec.Body)
	}
	if _, exists := responseProperties(t, rec.Body.Bytes())["privacyMasks"]; exists {
		t.Fatal("null оставил privacyMasks в ответе")
	}
	_, _, removed = e.ngp.lastChange()
	if len(removed) != 1 || removed[0].UID != masks[0].UID {
		t.Fatalf("null: removed = %v", removed)
	}

	version = addTwoPrivacyMasks(t, e)
	masks = readPrivacyMaskUnits(t, e)
	rec = e.patch(patchCamera, version, privacyPatchBody(t, []any{}))
	if rec.Code != http.StatusOK {
		t.Fatalf("пустой список: %d %s", rec.Code, rec.Body)
	}
	_, _, removed = e.ngp.lastChange()
	if len(removed) != 2 || removed[0].UID != masks[0].UID || removed[1].UID != masks[1].UID {
		t.Fatalf("пустой список: removed = %v", removed)
	}
	if _, exists := responseProperties(t, rec.Body.Bytes())["privacyMasks"]; exists {
		t.Fatal("пустой список оставил privacyMasks в ответе")
	}
}

// З4-3: NGP хранит маску с NaN и ±Inf, записанную другим клиентом (docs/dev-notes/стенд-проверки-находки.md, З4-3).
// encoding/json такое число не кодирует, поэтому бакенд отбрасывает нечисловые точки, а прочее отдаёт как есть.
func TestGetPrivacyMasksDropsNonFinitePoints(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	// Маски пишем до первого чтения: индекс строится уже с ними.
	cameras, _, _, err := e.conn.BatchGetCameras(e.ctx, []string{patchCamera})
	if err != nil || len(cameras) != 1 {
		t.Fatalf("BatchGetCameras = %v, %v", cameras, err)
	}
	channel := cameras[0].DeviceID + "/VideoChannel.0"
	bad := ngp.SimplePolygon{Points: []ngp.Point{
		{X: 0.1, Y: 0.1}, {X: math.NaN(), Y: 0.2}, {X: 0.3, Y: math.Inf(1)}, {X: math.Inf(-1), Y: 0.4},
		{X: 0.5, Y: 0.5}, {X: -10, Y: 10}, {X: 0.1, Y: 0.6},
	}}
	good := ngp.SimplePolygon{Points: []ngp.Point{{X: 0.1, Y: 0.1}, {X: 0.3, Y: 0.1}, {X: 0.3, Y: 0.3}}}
	var added []ngp.UnitAdd
	for _, polygon := range []ngp.SimplePolygon{bad, good} {
		added = append(added, ngp.UnitAdd{ParentUID: channel, ParentType: "VideoChannel", Type: "PrivacyMask",
			Props: map[string]any{"privacy_mask": polygon, "privacy_mask_type": int32(0)}})
	}
	if _, err := e.conn.ChangeConfig(e.ctx, added, nil, nil); err != nil {
		t.Fatal(err)
	}
	body, _ := e.get(t, patchCamera)
	got := body["properties"].(map[string]any)["privacyMasks"].([]any)
	if len(got) != 2 {
		t.Fatalf("privacyMasks = %v, ожидали две маски", got)
	}
	want := []any{[]any{0.1, 0.1}, []any{0.5, 0.5}, []any{-10.0, 10.0}, []any{0.1, 0.6}}
	if points := got[0].(map[string]any)["points"]; !reflect.DeepEqual(points, want) {
		t.Fatalf("points = %v, ожидали %v", points, want)
	}
}
