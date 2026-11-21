package index

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"testing"
)

func TestBuildEntryStatus(t *testing.T) {
	for _, test := range []struct {
		name  string
		state string
		want  string
	}{
		{name: "started", state: "STARTED", want: "online"},
		{name: "stopped", state: "STOPPED", want: "offline"},
		{name: "crashed", state: "CRASHED", want: "offline"},
		{name: "alien", state: "ALIEN", want: "unknown"},
		{name: "empty", want: "unknown"},
	} {
		t.Run("node "+test.name, func(t *testing.T) {
			snapshot := testSnapshot()
			snapshot.Nodes[0].State = test.state
			server := getTestEntry(t, buildTestIndex(t, snapshot), testNodeUID)
			if server.Status.Link != test.want || server.Status.Fault != "" {
				t.Errorf("Status = %+v, ожидали link=%q и пустой fault", server.Status, test.want)
			}
		})
	}

	for _, test := range []struct {
		name      string
		activated bool
		want      string
	}{
		{name: "activated", activated: true, want: "online"},
		{name: "not activated", activated: false, want: "unknown"},
	} {
		t.Run("camera "+test.name, func(t *testing.T) {
			snapshot := testSnapshot()
			snapshot.Cameras[0].Activated = test.activated
			camera := getTestEntry(t, buildTestIndex(t, snapshot), testCameraUID)
			if camera.Status.Link != test.want || camera.Status.Fault != "" {
				t.Errorf("Status = %+v, ожидали link=%q и пустой fault", camera.Status, test.want)
			}
		})
	}

	idx := buildTestIndex(t, testSnapshot())
	for _, uid := range []string{testDomainUID, testFolderUID, testStorageUID, testVolumeUID, testDetectorUID} {
		entry := getTestEntry(t, idx, uid)
		if entry.Status.Link != "unknown" || entry.Status.Fault != "" {
			t.Errorf("%s: Status = %+v, ожидали unknown и пустой fault", uid, entry.Status)
		}
	}
}

func TestVersionDoesNotIncludeStatus(t *testing.T) {
	firstSnapshot := testSnapshot()
	firstSnapshot.Nodes[0].State = "STARTED"
	firstSnapshot.Cameras[0].Activated = false
	secondSnapshot := testSnapshot()
	secondSnapshot.Nodes[0].State = "STOPPED"
	secondSnapshot.Cameras[0].Activated = true
	first := buildTestIndex(t, firstSnapshot)
	second := buildTestIndex(t, secondSnapshot)

	for _, uid := range []string{testNodeUID, testCameraUID} {
		before := getTestEntry(t, first, uid)
		after := getTestEntry(t, second, uid)
		if before.Status == after.Status {
			t.Fatalf("%s: тест не меняет состояние: %+v", uid, before.Status)
		}
		if before.Version != after.Version {
			t.Errorf("%s: Version изменилась от Status: %q != %q", uid, before.Version, after.Version)
		}
	}
}

func TestWithStatusUpdatesCheapCopies(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	before := getTestEntry(t, idx, testCameraUID)
	updated := idx.WithStatus(testCameraUID, Status{Link: "offline"})

	after := getTestEntry(t, updated, testCameraUID)
	if after.Status.Link != "offline" || after.Version != before.Version {
		t.Fatalf("WithStatus: Status=%+v Version=%q, ожидали offline и %q", after.Status, after.Version, before.Version)
	}
	if got := getTestEntry(t, idx, testCameraUID); got.Status != before.Status {
		t.Errorf("исходный индекс изменился: %+v вместо %+v", got.Status, before.Status)
	}
	if same := updated.WithStatus("missing", Status{Link: "online"}); same != updated {
		t.Error("WithStatus неизвестного uid должен вернуть исходный индекс")
	}

	checks := []struct {
		name string
		list Filter
	}{
		{name: "ordered", list: Filter{Statuses: []string{"offline"}}},
		{name: "byKind", list: Filter{Kinds: []string{"camera"}, DomainID: testDomainUID, Statuses: []string{"offline"}}},
		{name: "folderMembers", list: Filter{FolderID: testFolderUID, Statuses: []string{"offline"}}},
		{name: "serverCameras", list: Filter{ServerID: testNodeUID, Statuses: []string{"offline"}}},
		{name: "archiveCameras", list: Filter{ArchiveID: testStorageUID, Statuses: []string{"offline"}}},
		{name: "byRef", list: Filter{Ref: testNodeUID, Statuses: []string{"offline"}}},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			page, err := updated.List(check.list, "", 100)
			if err != nil {
				t.Fatal(err)
			}
			if got := listUIDs(page.Items); !reflect.DeepEqual(got, []string{testCameraUID}) {
				t.Errorf("UID = %v, ожидали только камеру с новым Status", got)
			}
		})
	}
}

func TestStatusFilterFormula(t *testing.T) {
	entries := map[string]Entry{
		"enabled-online":   statusFilterEntry("enabled-online", true, "online"),
		"enabled-offline":  statusFilterEntry("enabled-offline", true, "offline"),
		"enabled-unknown":  statusFilterEntry("enabled-unknown", true, "unknown"),
		"disabled-online":  statusFilterEntry("disabled-online", false, "online"),
		"disabled-offline": statusFilterEntry("disabled-offline", false, "offline"),
		"disabled-unknown": statusFilterEntry("disabled-unknown", false, "unknown"),
		"default-on-empty": {UID: "default-on-empty", Kind: "camera", Properties: map[string]any{}},
	}
	idx := newIndex(entries, map[string]string{}, nil)
	for _, test := range []struct {
		statuses []string
		want     []string
	}{
		{statuses: []string{"online"}, want: []string{"enabled-online", "disabled-online"}},
		{statuses: []string{"offline"}, want: []string{"enabled-offline", "disabled-offline"}},
		{statuses: []string{"unknown"}, want: []string{"enabled-unknown", "disabled-unknown", "default-on-empty"}},
		{statuses: []string{"off"}, want: []string{"disabled-online", "disabled-offline", "disabled-unknown"}},
		{statuses: []string{"license"}},
		{statuses: []string{"nosignal"}, want: []string{"enabled-offline"}},
		{statuses: []string{"run"}, want: []string{"enabled-online", "enabled-unknown", "default-on-empty"}},
		{statuses: []string{"off", "run"}, want: []string{"enabled-online", "enabled-unknown", "default-on-empty", "disabled-online", "disabled-offline", "disabled-unknown"}},
		{statuses: []string{"online", "offline"}, want: []string{"enabled-online", "enabled-offline", "disabled-online", "disabled-offline"}},
	} {
		t.Run(joinStatusWords(test.statuses), func(t *testing.T) {
			page, err := idx.List(Filter{Statuses: test.statuses}, "", 100)
			if err != nil {
				t.Fatal(err)
			}
			got := listUIDs(page.Items)
			sort.Strings(got)
			want := append([]string{}, test.want...)
			sort.Strings(want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("status=%v: got %v, want %v", test.statuses, got, want)
			}
		})
	}
}

func statusFilterEntry(uid string, enabled bool, link string) Entry {
	return Entry{UID: uid, Kind: "camera", Status: Status{Link: link}, Properties: map[string]any{"enabled": enabled}}
}

func joinStatusWords(words []string) string {
	if len(words) == 0 {
		return "empty"
	}
	result := words[0]
	for _, word := range words[1:] {
		result += "," + word
	}
	return result
}

func TestNoRecordUsesBindingModes(t *testing.T) {
	const secondStorageUID = "51000000-0000-4000-8000-000000000000"
	for _, test := range []struct {
		name     string
		bindings []Binding
		want     bool
	}{
		{name: "no binding", want: true},
		{name: "empty mode", bindings: []Binding{{StorageUID: testStorageUID, CameraRef: testCameraUID, Properties: map[string]any{}}}, want: true},
		{name: "main none", bindings: []Binding{{StorageUID: testStorageUID, CameraRef: testCameraUID, Properties: map[string]any{"constant_recording": false}}}, want: true},
		{name: "main recording", bindings: []Binding{{StorageUID: testStorageUID, CameraRef: testCameraUID, Properties: map[string]any{"constant_recording": true}}}},
		{name: "extra none", bindings: []Binding{
			{StorageUID: testStorageUID, CameraRef: testCameraUID, Properties: map[string]any{"constant_recording": false}},
			{StorageUID: secondStorageUID, CameraRef: testCameraUID, Properties: map[string]any{"constant_recording": false}},
		}, want: true},
		{name: "extra recording", bindings: []Binding{
			{StorageUID: testStorageUID, CameraRef: testCameraUID, Properties: map[string]any{"constant_recording": false}},
			{StorageUID: secondStorageUID, CameraRef: testCameraUID, Properties: map[string]any{"constant_recording": true}},
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			snapshot := testSnapshot()
			snapshot.Storages = append(snapshot.Storages, Storage{UID: secondStorageUID, NodeUID: testNodeUID, Name: "Архив 2"})
			snapshot.Bindings = test.bindings
			idx := buildTestIndex(t, snapshot)
			page, err := idx.List(Filter{NoRecord: true}, "", 100)
			if err != nil {
				t.Fatal(err)
			}
			got := contains(listUIDs(page.Items), testCameraUID)
			if got != test.want {
				t.Errorf("камера в noRecord = %v, ожидали %v; UID=%v", got, test.want, listUIDs(page.Items))
			}
		})
	}
}

func TestNoFolderUsesCatalogCapability(t *testing.T) {
	idx := newIndex(map[string]Entry{
		"camera-free":   {UID: "camera-free", Kind: "camera", Properties: map[string]any{}},
		"camera-parent": {UID: "camera-parent", Kind: "camera", ParentID: "server", Properties: map[string]any{}},
		"camera-folder": {UID: "camera-folder", Kind: "camera", Folders: []string{"folder"}, Properties: map[string]any{}},
		"det-free":      {UID: "det-free", Kind: "det", Properties: map[string]any{}},
		"server-free":   {UID: "server-free", Kind: "server", Properties: map[string]any{}},
		"folder-free":   {UID: "folder-free", Kind: "folder", Properties: map[string]any{}},
	}, map[string]string{}, nil)
	page, err := idx.List(Filter{NoFolder: true}, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	got := listUIDs(page.Items)
	sort.Strings(got)
	want := []string{"camera-free", "det-free"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("noFolder: got %v, want %v", got, want)
	}
}

func TestNoDetectorByKind(t *testing.T) {
	snapshot := testSnapshot()
	snapshot.Detectors[0].Kind = "motion"
	snapshot.Cameras = append(snapshot.Cameras, Camera{AccessPoint: "31000000-0000-4000-8000-000000000000", DeviceID: testDeviceUID, Name: "Без детектора"})
	idx := buildTestIndex(t, snapshot)

	page, err := idx.List(Filter{NoDetector: "motion"}, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if got := listUIDs(page.Items); !reflect.DeepEqual(got, []string{"31000000-0000-4000-8000-000000000000"}) {
		t.Errorf("noDetector=motion: got %v, ожидали только камеру без motion", got)
	}
}

func TestApplyStatus(t *testing.T) {
	hostSnapshot := func() Snapshot {
		snapshot := testSnapshot()
		snapshot.Nodes[0].UID = "hosts/server"
		snapshot.Devices[0].NodeUID = "hosts/server"
		snapshot.Storages[0].NodeUID = "hosts/server"
		return snapshot
	}
	tests := []struct {
		name     string
		snapshot func() Snapshot
		target   string
		updates  func(uid string, current Status) []StatusUpdate
	}{
		{
			name:   "камера",
			target: testCameraUID,
			updates: func(uid string, _ Status) []StatusUpdate {
				return []StatusUpdate{{UID: uid, Status: Status{Link: "offline"}}}
			},
		},
		{
			name:     "узел hosts",
			snapshot: hostSnapshot,
			target:   "hosts/server",
			updates: func(uid string, _ Status) []StatusUpdate {
				return []StatusUpdate{{UID: uid, Status: Status{Link: "offline"}}}
			},
		},
		{
			name:   "детектор",
			target: testDetectorUID,
			updates: func(uid string, _ Status) []StatusUpdate {
				return []StatusUpdate{{UID: uid, Status: Status{Link: "offline", Fault: "driver"}}}
			},
		},
		{
			name:   "камера в папке",
			target: testCameraUID,
			updates: func(uid string, _ Status) []StatusUpdate {
				return []StatusUpdate{{UID: uid, Status: Status{Link: "offline"}}}
			},
		},
		{
			name:   "камера с архивом",
			target: testCameraUID,
			updates: func(uid string, _ Status) []StatusUpdate {
				return []StatusUpdate{{UID: uid, Status: Status{Link: "offline", Fault: "signal"}}}
			},
		},
		{
			name:   "повтор uid побеждает последний",
			target: testCameraUID,
			updates: func(uid string, _ Status) []StatusUpdate {
				return []StatusUpdate{
					{UID: uid, Status: Status{Link: "offline"}},
					{UID: uid, Status: Status{Link: "online", Fault: "last"}},
				}
			},
		},
		{
			name:   "тот же статус",
			target: testCameraUID,
			updates: func(uid string, current Status) []StatusUpdate {
				return []StatusUpdate{{UID: uid, Status: current}}
			},
		},
		{
			name: "неизвестный uid",
			updates: func(string, Status) []StatusUpdate {
				return []StatusUpdate{{UID: "unknown", Status: Status{Link: "offline"}}}
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			snapshot := testSnapshot()
			if test.snapshot != nil {
				snapshot = test.snapshot()
			}
			idx := buildTestIndex(t, snapshot)
			before := indexShape(idx)
			uid := "unknown"
			current := Status{}
			if test.target != "" {
				entry, ok := idx.ByNGP(test.target)
				if !ok {
					t.Fatalf("нет записи %q", test.target)
				}
				uid, current = entry.UID, entry.Status
			}
			updates := test.updates(uid, current)

			want := idx
			for _, update := range updates {
				want = want.WithStatus(update.UID, update.Status)
			}
			wantChanges := Diff(idx, want)
			got, gotChanges := idx.ApplyStatus(updates)

			if gotShape, wantShape := indexShape(got), indexShape(want); !reflect.DeepEqual(gotShape, wantShape) {
				t.Errorf("индекс расходится с WithStatus:\n%s", shapeDiff(gotShape, wantShape))
			}
			if !reflect.DeepEqual(gotChanges, wantChanges) {
				t.Errorf("изменения:\n got  %#v\n want %#v", gotChanges, wantChanges)
			}
			if gotShape := indexShape(idx); !reflect.DeepEqual(gotShape, before) {
				t.Errorf("исходный индекс изменился:\n%s", shapeDiff(gotShape, before))
			}
			if len(wantChanges) == 0 && got != idx {
				t.Error("пустая пачка вернула другой индекс")
			}
		})
	}
}

func TestApplyStatusRandomBatches(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	before := indexShape(idx)
	uids := make([]string, 0, idx.byUID.len())
	for uid := range idx.byUID.all() {
		uids = append(uids, uid)
	}
	sort.Strings(uids)
	rng := rand.New(rand.NewSource(39))

	for batch := 0; batch < 1000; batch++ {
		updates := make([]StatusUpdate, 1+rng.Intn(50))
		for n := range updates {
			updates[n] = StatusUpdate{
				UID:    uids[rng.Intn(len(uids))],
				Status: Status{Link: fmt.Sprintf("link-%d", rng.Intn(4)), Fault: fmt.Sprintf("fault-%d", rng.Intn(3))},
			}
		}
		want := idx
		for _, update := range updates {
			want = want.WithStatus(update.UID, update.Status)
		}
		wantChanges := Diff(idx, want)
		got, gotChanges := idx.ApplyStatus(updates)
		if gotShape, wantShape := indexShape(got), indexShape(want); !reflect.DeepEqual(gotShape, wantShape) {
			t.Fatalf("пачка %d: индекс расходится с WithStatus:\n%s", batch, shapeDiff(gotShape, wantShape))
		}
		if !reflect.DeepEqual(gotChanges, wantChanges) {
			t.Fatalf("пачка %d: изменения:\n got  %#v\n want %#v", batch, gotChanges, wantChanges)
		}
	}
	if got := indexShape(idx); !reflect.DeepEqual(got, before) {
		t.Errorf("исходный индекс изменился:\n%s", shapeDiff(got, before))
	}
}
