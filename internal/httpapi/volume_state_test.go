package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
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
	properties := map[string]any{}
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
	if len(entry.Properties) != 0 {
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

type countingVolumeStates struct {
	calls  map[string][]string
	states map[string]map[string]ngp.VolumeState
	errs   map[string]error
}

func (s *countingVolumeStates) VolumesState(_ context.Context, ap string, ids []string) (map[string]ngp.VolumeState, error) {
	if s.calls == nil {
		s.calls = map[string][]string{}
	}
	s.calls[ap] = append(s.calls[ap], ids...)
	return s.states[ap], s.errs[ap]
}

// Т2-1: список томов читает состояние так же, как карточка, — один GetVolumesState на хранилище.
// Индекс state не придумывает: без чтения тома в ответе нет и state.
func TestReadVolumeStatesPerStorage(t *testing.T) {
	const a, b = "hosts/N/MultimediaStorage.A", "hosts/N/MultimediaStorage.B"
	snapshot := index.Snapshot{
		Domain: index.Domain{UID: "D"},
		Nodes:  []index.Node{{UID: "hosts/N", Name: "N", Allocated: true}},
		Storages: []index.Storage{
			{UID: a, NodeUID: "hosts/N", Name: "A", Storage: "block"},
			{UID: b, NodeUID: "hosts/N", Name: "B", Storage: "object"},
		},
		Volumes: []index.Volume{
			{UID: a + "/ArchiveVolume.v1", StorageUID: a, Name: "v1", Properties: map[string]any{"volume_id": "/d/v1.afs"}},
			{UID: a + "/ArchiveVolume.v2", StorageUID: a, Name: "v2", Properties: map[string]any{"volume_id": "/d/v2.afs"}},
			{UID: b + "/ArchiveVolume.o1", StorageUID: b, Name: "o1", Properties: map[string]any{"volume_id": "o1", "state": "off"}},
		},
	}
	idx, err := index.Build(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	page, err := idx.List(index.Filter{Kinds: []string{"volume"}}, "", 10)
	if err != nil || len(page.Items) != 3 {
		t.Fatalf("тома в индексе: %v %+v", err, page)
	}
	entries := make([]index.Entry, 0, len(page.Items))
	for _, item := range page.Items {
		entries = append(entries, item.Entry)
	}
	source := &countingVolumeStates{
		states: map[string]map[string]ngp.VolumeState{
			a + "/MultimediaStorage": {
				"/d/v1.afs": {State: "FILE_ERROR_STATE"},
				"/d/v2.afs": {State: "MOUNTED", CapacityBytes: 4, UsedBytes: 1},
			},
		},
		errs: map[string]error{b + "/MultimediaStorage": errors.New("Can't resolve reference")},
	}
	got := readVolumeStates(t.Context(), source, idx, entries)
	if len(source.calls) != 2 || len(source.calls[a+"/MultimediaStorage"]) != 2 || len(source.calls[b+"/MultimediaStorage"]) != 1 {
		t.Fatalf("вызовы GetVolumesState: %v", source.calls)
	}
	want := map[string]any{a + "/ArchiveVolume.v1": "error", a + "/ArchiveVolume.v2": "ready", b + "/ArchiveVolume.o1": nil}
	for _, entry := range got {
		state, ok := entry.Properties["state"]
		if w := want[entry.NGPUID]; (w == nil && ok) || (w != nil && state != w) {
			t.Errorf("%s: state=%v (есть=%v), ожидали %v", entry.NGPUID, state, ok, w)
		}
	}
	for _, entry := range got {
		if entry.NGPUID == a+"/ArchiveVolume.v2" && entry.Properties["usedPercent"] != float64(25) {
			t.Errorf("usedPercent v2: %v", entry.Properties["usedPercent"])
		}
	}
	for _, entry := range entries {
		if _, ok := entry.Properties["usedPercent"]; ok {
			t.Errorf("чтение изменило свойства индекса: %s %v", entry.NGPUID, entry.Properties)
		}
	}
}

// Т2-4, решение владельца 2026-11-27: ERROR_STATE у object-тома — любая ошибка открытия и монтирования
// (../ngp.axxon/mmss/VideoFileSystem/ObjectStorageVolumeAdaptor.cpp:1015-1023; стенд — пропавший каталог,
// stand_t2_volumes.out.txt:113), а форматировать object-том NGP не умеет. Поэтому object → error;
// у block-тома ERROR_STATE — повреждённая структура → broken.
func TestErrorStateByStorageKind(t *testing.T) {
	const block, object = "hosts/N/MultimediaStorage.A", "hosts/N/MultimediaStorage.B"
	snapshot := index.Snapshot{
		Domain: index.Domain{UID: "D"},
		Nodes:  []index.Node{{UID: "hosts/N", Name: "N", Allocated: true}},
		Storages: []index.Storage{
			{UID: block, NodeUID: "hosts/N", Name: "A", Storage: "block"},
			{UID: object, NodeUID: "hosts/N", Name: "B", Storage: "object"},
		},
		Volumes: []index.Volume{
			{UID: block + "/ArchiveVolume.v", StorageUID: block, Name: "v", Properties: map[string]any{"volume_id": "/d/v.afs"}},
			{UID: object + "/ArchiveVolume.o", StorageUID: object, Name: "o", Properties: map[string]any{"volume_id": "o"}},
			{UID: object + "/ArchiveVolume.off", StorageUID: object, Name: "off", Properties: map[string]any{"volume_id": "off", "state": "off"}},
		},
	}
	idx, err := index.Build(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	page, err := idx.List(index.Filter{Kinds: []string{"volume"}}, "", 10)
	if err != nil || len(page.Items) != 3 {
		t.Fatalf("тома в индексе: %v %+v", err, page)
	}
	entries := make([]index.Entry, 0, len(page.Items))
	for _, item := range page.Items {
		entries = append(entries, item.Entry)
	}
	source := &countingVolumeStates{states: map[string]map[string]ngp.VolumeState{
		block + "/MultimediaStorage":  {"/d/v.afs": {State: "ERROR_STATE"}},
		object + "/MultimediaStorage": {"o": {State: "ERROR_STATE"}, "off": {State: "ERROR_STATE"}},
	}}
	want := map[string]string{block + "/ArchiveVolume.v": "broken", object + "/ArchiveVolume.o": "error", object + "/ArchiveVolume.off": "error"}
	for _, entry := range readVolumeStates(t.Context(), source, idx, entries) {
		if got := entry.Properties["state"]; got != want[entry.NGPUID] {
			t.Errorf("%s: state=%v, ожидали %s", entry.NGPUID, got, want[entry.NGPUID])
		}
	}
}

// Т2-1: в окне ошибки GetVolumesState том в списке — без state, как в карточке, а не ready.
func TestListVolumeInStorageResolveWindow(t *testing.T) {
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
	storageID := response.Done[0].Units[0]["uid"].(string)
	got := doReq(e.h, http.MethodGet, "/units?parentId="+storageID+"&implements=vms.volume/1", "")
	if got.Code != http.StatusOK {
		t.Fatalf("список томов: %d %s", got.Code, got.Body)
	}
	var list struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &list); err != nil || len(list.Items) != 1 {
		t.Fatalf("список томов: %s", got.Body)
	}
	if state, ok := list.Items[0]["properties"].(map[string]any)["state"]; ok {
		t.Fatalf("state в списке в окне ошибки: %v", state)
	}
}

// Т2-1: стенд ~0,9 с после создания хранилища не отдаёт состояние томов; ответ POST /units ждёт
// его до createdVolumeStateWait, и новый object-том приходит ready, как раньше (строка 1.1).
func TestCreateStorageResponseWaitsResolveWindow(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{StorageResolveDelay: 900 * time.Millisecond}, unitver.Options{})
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
	if state := response.Done[0].Units[1]["properties"].(map[string]any)["state"]; state != "ready" {
		t.Fatalf("том в ответе создания: state=%v, ожидали ready", state)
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

// Т2и, открытое «событие тома без state». Сообщение потока объекта не несёт (sse.Hub.Publish):
// по entity.changed консоль перечитывает GET /units/{id} (../consolem/index.html:6950), а он
// дописывает state (readVolumeState). Остался бы ответ PATCH: консоль кладёт его в кэш
// (hwApplyUnit, :10975) и пропускает entity.changed той же версии (:6474), поэтому том без state
// она показала бы «Готов» (volStateText, :7863-7867). Сейчас том не правится (kinds.writable),
// и страж требует: успешный ответ правки тома — только с state.
func TestPatchVolumeResponseHasState(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	body := `{"items":[{"kind":"archive.local","parentId":"` + writeServer + `","name":"Правка","properties":{"storage":"object","encrypted":false,"retentionDays":14,"provider":null},"children":[{"kind":"volume","name":"O:\\A","properties":{"disk":"O:","dir":"O:\\A","sizeBytes":1024,"mode":"dir"}}]}]}`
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
	for _, patch := range []string{`{"name":"Новое имя"}`, `{"properties":{"enabled":false}}`, `{}`} {
		_, version := e.get(t, volumeID)
		got := e.patch(volumeID, version, patch)
		if got.Code != http.StatusOK {
			continue
		}
		var current map[string]any
		if err := json.Unmarshal(got.Body.Bytes(), &current); err != nil {
			t.Fatal(err)
		}
		if state := current["properties"].(map[string]any)["state"]; state != "ready" {
			t.Errorf("%s: том в ответе правки state=%v, ожидали ready", patch, state)
		}
	}
}

// А6-2: sizeBytes тома (обязательное поле вида volume) — capacity_bytes из GetVolumesState: NGP
// отдаёт объём тома только там (../ngp.axxon/BL/NativeBL/ArchiveVolumeService.cpp:164), в ListUnits его нет.
func TestVolumeSizeBytesFromCapacity(t *testing.T) {
	idx, entry := volumeStateIndex(t, false)
	source := stubVolumeStates{states: map[string]ngp.VolumeState{entry.NGPUID: {State: "MOUNTED", CapacityBytes: 100 << 30, UsedBytes: 1}}}
	got, err := readVolumeState(t.Context(), source, idx, entry)
	if err != nil {
		t.Fatal(err)
	}
	if got.Properties["sizeBytes"] != uint64(100<<30) {
		t.Fatalf("sizeBytes=%#v, ожидали %d", got.Properties["sizeBytes"], uint64(100<<30))
	}
	if _, ok := entry.Properties["sizeBytes"]; ok {
		t.Fatal("sizeBytes попал в запись индекса")
	}
}

// А6-3: список отдаёт тому то же состояние, что карточка (../consolem/tests/api-read.js:47-56).
// Волна 2 затирала state, sizeBytes и usedPercent тома в списке результатом readServerDisks.
func TestListVolumeMatchesGetUnit(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	body := `{"items":[{"kind":"archive.local","parentId":"` + writeServer + `","name":"Список","properties":{"storage":"object","encrypted":false,"retentionDays":14,"provider":null},"children":[{"kind":"volume","name":"O:\\L","properties":{"disk":"O:","dir":"O:\\L","sizeBytes":1024,"mode":"dir"}}]}]}`
	if rec := doReq(e.h, http.MethodPost, "/units", body); rec.Code != http.StatusOK {
		t.Fatalf("хранилище: %d %s", rec.Code, rec.Body)
	}
	rec := doReq(e.h, http.MethodGet, "/units?implements=vms.volume/1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("список: %d %s", rec.Code, rec.Body)
	}
	var list struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Items) == 0 {
		t.Fatalf("список томов: %v %s", err, rec.Body)
	}
	for _, item := range list.Items {
		uid := item["uid"].(string)
		one := doReq(e.h, http.MethodGet, "/units/"+uid, "")
		if one.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", uid, one.Code, one.Body)
		}
		var card map[string]any
		if err := json.Unmarshal(one.Body.Bytes(), &card); err != nil {
			t.Fatal(err)
		}
		want, _ := json.Marshal(card)
		got, _ := json.Marshal(item)
		if string(got) != string(want) {
			t.Errorf("%s: в списке\n%s\nв карточке\n%s", uid, got, want)
		}
		if _, ok := item["properties"].(map[string]any)["state"]; !ok {
			t.Errorf("%s: в списке нет state", uid)
		}
	}
}

// ПК-5 (стенд 2026-12-11): usedPercent в профиле vms.volume — integer
// (../consolem/api/profiles/vms.volume.json:282-285). Дробное отношение занятого к объёму
// округляется вниз, чтобы почти полный том не выглядел полным; ненулевое заполнение меньше 1 % — 1.
func TestVolumeUsedPercentIsInteger(t *testing.T) {
	cases := []struct {
		used, capacity uint64
		want           float64
	}{
		{90_949_547_663, 100_000_000_000, 90},
		{996, 1000, 99},
		{1000, 1000, 100},
		{1, 100 << 30, 1},
		{0, 1000, 0},
	}
	for _, tc := range cases {
		idx, entry := volumeStateIndex(t, false)
		source := stubVolumeStates{states: map[string]ngp.VolumeState{entry.NGPUID: {State: "MOUNTED", CapacityBytes: tc.capacity, UsedBytes: tc.used}}}
		got, err := readVolumeState(t.Context(), source, idx, entry)
		if err != nil {
			t.Fatal(err)
		}
		if got.Properties["usedPercent"] != tc.want {
			t.Errorf("used=%d capacity=%d: usedPercent=%v, ожидали %v", tc.used, tc.capacity, got.Properties["usedPercent"], tc.want)
		}
	}
}
