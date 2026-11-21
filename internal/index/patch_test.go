package index

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"testing"
	"time"
)

const (
	patchSecondNodeUID    = "21000000-0000-4000-8000-000000000000"
	patchSecondDeviceUID  = "hosts/server-2/DeviceIpint.1"
	patchSecondFolderUID  = "41000000-0000-4000-8000-000000000000"
	patchSecondStorageUID = "51000000-0000-4000-8000-000000000000"
)

func TestPatchMatchesRebuild(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(*Snapshot)
		mutate  func(*Snapshot)
	}{
		{
			name: "переименование камеры",
			mutate: func(snapshot *Snapshot) {
				snapshot.Cameras[0].Name = "Переименованная камера"
			},
		},
		{
			name:    "смена сервера камеры",
			prepare: preparePatchSecondServer,
			mutate: func(snapshot *Snapshot) {
				snapshot.Cameras[0].DeviceID = patchSecondDeviceUID
			},
		},
		{
			name: "смена папок камеры",
			prepare: func(snapshot *Snapshot) {
				snapshot.Groups = append(snapshot.Groups, Group{UID: patchSecondFolderUID, Name: "Папка 2", ParentID: testDefaultGroupID})
			},
			mutate: func(snapshot *Snapshot) {
				snapshot.Cameras[0].GroupIDs = []string{testDefaultGroupID, patchSecondFolderUID}
			},
		},
		{
			name: "новая привязка камеры к хранилищу",
			prepare: func(snapshot *Snapshot) {
				snapshot.Storages = append(snapshot.Storages, Storage{UID: patchSecondStorageUID, NodeUID: testNodeUID, Name: "Архив 2"})
			},
			mutate: func(snapshot *Snapshot) {
				snapshot.Bindings = append(snapshot.Bindings, Binding{StorageUID: patchSecondStorageUID, CameraRef: testCameraUID})
			},
		},
		{
			name: "удаление камеры с потоками и детекторами",
			prepare: func(snapshot *Snapshot) {
				snapshot.Cameras[0].Streams = []Stream{
					{UID: "stream-0", AccessPoint: testCameraUID, DisplayName: "Основной", Number: 0},
					{UID: "stream-1", AccessPoint: testCameraUID + "/stream-1", DisplayName: "Дополнительный", Number: 1},
				}
			},
			mutate: func(snapshot *Snapshot) {
				snapshot.Cameras = nil
			},
		},
		{
			name: "новая камера",
			mutate: func(snapshot *Snapshot) {
				snapshot.Cameras = append(snapshot.Cameras, Camera{
					AccessPoint: diffCameraUID, DeviceID: testDeviceUID, Name: "Новая камера", DisplayID: "2",
					GroupIDs: []string{testFolderUID}, Enabled: true,
					Streams: []Stream{{UID: "new-stream", AccessPoint: diffCameraUID + "/stream-0", DisplayName: "Основной"}},
				})
			},
		},
		{
			name:    "переименование хранилища со 100 привязками",
			prepare: preparePatchHundredCameras,
			mutate: func(snapshot *Snapshot) {
				snapshot.Storages[0].Name = "Переименованный архив"
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			oldSnapshot := testSnapshot()
			newSnapshot := testSnapshot()
			if test.prepare != nil {
				test.prepare(&oldSnapshot)
				test.prepare(&newSnapshot)
			}
			if test.mutate != nil {
				test.mutate(&newSnapshot)
			}
			prev := buildTestIndex(t, oldSnapshot)
			want, err := Rebuild(newSnapshot, prev)
			if err != nil {
				t.Fatalf("Rebuild() error = %v", err)
			}
			checkPatchAgainstRebuild(t, prev, want)
		})
	}
}

func TestPatchStatusAndDanglingMatchDiff(t *testing.T) {
	t.Run("только состояние", func(t *testing.T) {
		prev := buildTestIndex(t, testSnapshot())
		want := prev.WithStatus(testCameraUID, Status{Link: "offline"})
		checkPatchAgainstRebuild(t, prev, want)
	})
	t.Run("оборванные ссылки", func(t *testing.T) {
		prev := buildTestIndex(t, testSnapshot())
		want := *prev
		want.dangling = []Dangling{{Kind: "camera", NGPUID: testCameraUID, Target: "missing"}}
		checkPatchAgainstRebuild(t, prev, &want)
	})
}

func TestPatchRandomChainMatchesRebuild(t *testing.T) {
	snapshot := testSnapshot()
	preparePatchSecondServer(&snapshot)
	snapshot.Groups = append(snapshot.Groups, Group{UID: patchSecondFolderUID, Name: "Папка 2", ParentID: testDefaultGroupID})
	snapshot.Storages = append(snapshot.Storages, Storage{UID: patchSecondStorageUID, NodeUID: testNodeUID, Name: "Архив 2"})
	for n := 1; n < 12; n++ {
		camera := snapshot.Cameras[0]
		camera.AccessPoint = fmt.Sprintf("random-camera-%02d", n)
		camera.Name = fmt.Sprintf("Камера %02d", n)
		camera.DisplayID = fmt.Sprintf("%d", n+1)
		snapshot.Cameras = append(snapshot.Cameras, camera)
	}
	prev := buildTestIndex(t, snapshot)
	rng := rand.New(rand.NewSource(3))
	for step := range 20 {
		next := clonePatchSnapshot(snapshot)
		camera := rng.Intn(len(next.Cameras))
		switch rng.Intn(4) {
		case 0:
			next.Cameras[camera].Name += " *"
		case 1:
			if reflect.DeepEqual(next.Cameras[camera].GroupIDs, []string{testFolderUID}) {
				next.Cameras[camera].GroupIDs = []string{patchSecondFolderUID}
			} else {
				next.Cameras[camera].GroupIDs = []string{testFolderUID}
			}
		case 2:
			if next.Cameras[camera].DeviceID == testDeviceUID {
				next.Cameras[camera].DeviceID = patchSecondDeviceUID
			} else {
				next.Cameras[camera].DeviceID = testDeviceUID
			}
		case 3:
			storageUID := patchSecondStorageUID
			if len(next.Bindings) > camera && next.Bindings[camera].StorageUID == patchSecondStorageUID {
				storageUID = testStorageUID
			}
			binding := Binding{StorageUID: storageUID, CameraRef: next.Cameras[camera].AccessPoint}
			if len(next.Bindings) > camera {
				next.Bindings[camera] = binding
			} else {
				next.Bindings = append(next.Bindings, binding)
			}
		}
		want, err := Rebuild(next, prev)
		if err != nil {
			t.Fatalf("шаг %d: Rebuild() error = %v", step, err)
		}
		checkPatchAgainstRebuild(t, prev, want)
		prev = want
		snapshot = next
	}
}

func TestPatchRejectsContradictoryDelta(t *testing.T) {
	camera := getTestEntry(t, buildTestIndex(t, testSnapshot()), testCameraUID)
	tests := []struct {
		name  string
		delta Delta
	}{
		{name: "запись без uid", delta: Delta{Entries: []Entry{{Name: "без uid"}}}},
		{name: "запись и удаление", delta: Delta{Entries: []Entry{camera}, Delete: []string{testCameraUID}}},
		{name: "сервер удалённой камеры", delta: Delta{Delete: []string{testCameraUID}, CameraServer: map[string]string{testCameraUID: testNodeUID}}},
		{name: "метаданные удалённой камеры", delta: Delta{Delete: []string{testCameraUID}, cameraMeta: map[string]cameraMeta{testCameraUID: {}}}},
		{name: "папка удалена", delta: Delta{Entries: []Entry{camera}, Delete: []string{testFolderUID}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			prev := buildTestIndex(t, testSnapshot())
			before := indexShape(prev)
			got, changes, err := Patch(prev, test.delta)
			if err == nil {
				t.Fatal("Patch() error = nil, ожидали ошибку")
			}
			if got != nil || changes != nil {
				t.Fatalf("при ошибке получены индекс или изменения: %v %#v", got != nil, changes)
			}
			if after := indexShape(prev); !reflect.DeepEqual(after, before) {
				t.Fatalf("исходный индекс изменился:\n%s", shapeDiff(after, before))
			}
		})
	}
}

func TestPatchInvalidatesSummaryAfterInsertAndDelete(t *testing.T) {
	prev := buildTestIndex(t, testSnapshot())
	now := time.Date(2026, 11, 22, 12, 5, 0, 0, time.UTC)
	before := prev.DomainSummary(testDomainUID, now)
	camera := getTestEntry(t, prev, testCameraUID)
	camera.UID = diffCameraUID
	camera.NGPUID = diffCameraUID
	camera.Version = "new-version"
	inserted, _, err := Patch(prev, Delta{Entries: []Entry{camera}})
	if err != nil {
		t.Fatal(err)
	}
	if got := inserted.DomainSummary(testDomainUID, now); got.Total != before.Total+1 {
		t.Fatalf("после вставки Total = %d, ожидали %d", got.Total, before.Total+1)
	}
	if got := prev.DomainSummary(testDomainUID, now); got != before {
		t.Fatalf("сводка исходного индекса изменилась: %+v != %+v", got, before)
	}
	deleted, _, err := Patch(inserted, Delta{Delete: []string{diffCameraUID}})
	if err != nil {
		t.Fatal(err)
	}
	if got := deleted.DomainSummary(testDomainUID, now); got.Total != before.Total {
		t.Fatalf("после удаления Total = %d, ожидали %d", got.Total, before.Total)
	}
}

func checkPatchAgainstRebuild(t *testing.T, prev, want *Index) {
	t.Helper()
	before := indexShape(prev)
	got, changes, err := Patch(prev, patchTestDelta(prev, want))
	if err != nil {
		t.Fatalf("Patch() error = %v", err)
	}
	if gotShape, wantShape := indexShape(got), indexShape(want); !reflect.DeepEqual(gotShape, wantShape) {
		t.Fatalf("Patch расходится с Rebuild:\n%s", shapeDiff(gotShape, wantShape))
	}
	if wantChanges := Diff(prev, want); !reflect.DeepEqual(changes, wantChanges) {
		t.Fatalf("изменения Patch =\n%#v\nDiff =\n%#v", changes, wantChanges)
	}
	if after := indexShape(prev); !reflect.DeepEqual(after, before) {
		t.Fatalf("исходный индекс изменился:\n%s", shapeDiff(after, before))
	}
}

func patchTestDelta(prev, want *Index) Delta {
	delta := Delta{}
	uids := make(map[string]bool)
	for uid := range prev.byUID.all() {
		uids[uid] = true
	}
	for uid := range want.byUID.all() {
		uids[uid] = true
	}
	for _, uid := range sortedPatchKeys(uids) {
		oldEntry, oldOK := prev.entry(uid)
		newEntry, newOK := want.entry(uid)
		switch {
		case !newOK:
			delta.Delete = append(delta.Delete, uid)
		case !oldOK || !reflect.DeepEqual(*oldEntry, *newEntry):
			delta.Entries = append(delta.Entries, cloneEntry(*newEntry))
		}
	}
	for _, uid := range sortedPatchKeys(partMapKeys(prev.cameraServer, want.cameraServer)) {
		oldServer, _ := prev.cameraServer.get(uid)
		newServer, _ := want.cameraServer.get(uid)
		if oldServer != newServer {
			if delta.CameraServer == nil {
				delta.CameraServer = make(map[string]string)
			}
			delta.CameraServer[uid] = newServer
		}
	}
	for uid, meta := range want.cameraMeta.all() {
		oldMeta, ok := prev.cameraMeta.get(uid)
		if !ok || !reflect.DeepEqual(oldMeta, meta) {
			if delta.cameraMeta == nil {
				delta.cameraMeta = make(map[string]cameraMeta)
			}
			delta.cameraMeta[uid] = meta
		}
	}
	if !reflect.DeepEqual(prev.dangling, want.dangling) {
		delta.Dangling = append([]Dangling{}, want.dangling...)
	}
	return delta
}

func partMapKeys[V any](maps ...partMap[V]) map[string]bool {
	keys := make(map[string]bool)
	for _, values := range maps {
		for key := range values.all() {
			keys[key] = true
		}
	}
	return keys
}

func sortedPatchKeys(keys map[string]bool) []string {
	out := make([]string, 0, len(keys))
	for key := range keys {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func preparePatchSecondServer(snapshot *Snapshot) {
	snapshot.Nodes = append(snapshot.Nodes, Node{UID: patchSecondNodeUID, Name: "Сервер 2", Allocated: true})
	snapshot.Devices = append(snapshot.Devices, Device{UID: patchSecondDeviceUID, NodeUID: patchSecondNodeUID})
}

func preparePatchHundredCameras(snapshot *Snapshot) {
	cameras := make([]Camera, 0, 100)
	bindings := make([]Binding, 0, 100)
	for n := range 100 {
		camera := snapshot.Cameras[0]
		camera.AccessPoint = fmt.Sprintf("storage-camera-%03d", n)
		camera.Name = fmt.Sprintf("Камера %03d", n)
		cameras = append(cameras, camera)
		bindings = append(bindings, Binding{StorageUID: testStorageUID, CameraRef: camera.AccessPoint})
	}
	snapshot.Cameras = cameras
	snapshot.Bindings = bindings
	snapshot.Detectors = nil
}

func clonePatchSnapshot(snapshot Snapshot) Snapshot {
	cloned := snapshot
	cloned.Nodes = append([]Node(nil), snapshot.Nodes...)
	cloned.Devices = append([]Device(nil), snapshot.Devices...)
	cloned.Cameras = append([]Camera(nil), snapshot.Cameras...)
	for n := range cloned.Cameras {
		cloned.Cameras[n].GroupIDs = append([]string(nil), snapshot.Cameras[n].GroupIDs...)
		cloned.Cameras[n].Streams = append([]Stream(nil), snapshot.Cameras[n].Streams...)
	}
	cloned.Groups = append([]Group(nil), snapshot.Groups...)
	cloned.Storages = append([]Storage(nil), snapshot.Storages...)
	cloned.Volumes = append([]Volume(nil), snapshot.Volumes...)
	cloned.Bindings = append([]Binding(nil), snapshot.Bindings...)
	cloned.Detectors = append([]Detector(nil), snapshot.Detectors...)
	cloned.MissingNodes = append([]string(nil), snapshot.MissingNodes...)
	return cloned
}
