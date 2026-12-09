package index

import (
	"errors"
	"reflect"
	"regexp"
	"sync"
	"testing"

	"configurator-backend/internal/extid"
)

const (
	testDomainUID      = "10000000-0000-4000-8000-000000000000"
	testNodeUID        = "20000000-0000-4000-8000-000000000000"
	testCameraUID      = "30000000-0000-4000-8000-000000000000"
	testFolderUID      = "40000000-0000-4000-8000-000000000000"
	testStorageUID     = "50000000-0000-4000-8000-000000000000"
	testVolumeUID      = "60000000-0000-4000-8000-000000000000"
	testDetectorUID    = "70000000-0000-4000-8000-000000000000"
	testDeviceUID      = "hosts/server/DeviceIpint.1"
	testDefaultGroupID = "e2f20843-7ce5-d04c-8a4f-826e8b16d39c"
)

func testSnapshot() Snapshot {
	return Snapshot{
		Domain: Domain{UID: testDomainUID, Name: "Домен"},
		Nodes:  []Node{{UID: testNodeUID, Name: "Сервер", Allocated: true}},
		Devices: []Device{{
			UID:     testDeviceUID,
			NodeUID: testNodeUID,
		}},
		Cameras: []Camera{{
			AccessPoint:    testCameraUID,
			DeviceID:       testDeviceUID,
			Name:           "Камера 1",
			DisplayID:      "1",
			IPAddress:      "192.168.1.10",
			Port:           554,
			Vendor:         "Hikvision",
			Model:          "DS-2CD",
			GroupIDs:       []string{testDefaultGroupID, testFolderUID},
			Enabled:        true,
			DefaultArchive: testStorageUID,
		}},
		Groups: []Group{
			{UID: testDefaultGroupID, Name: "Default"},
			{UID: testFolderUID, Name: "Папка", ParentID: testDefaultGroupID},
		},
		Storages: []Storage{{
			UID:           testStorageUID,
			NodeUID:       testNodeUID,
			Name:          "Архив",
			RetentionDays: 30,
			Storage:       "local",
		}},
		Volumes:  []Volume{{UID: testVolumeUID, StorageUID: testStorageUID, Name: "Том"}},
		Bindings: []Binding{{StorageUID: testStorageUID, CameraRef: testCameraUID, Properties: map[string]any{"is_default": true}}},
		Detectors: []Detector{{
			UID:      testDetectorUID,
			Name:     "Движение",
			CameraAP: testCameraUID,
			Enabled:  true,
		}},
	}
}

func buildTestIndex(t *testing.T, snapshot Snapshot) *Index {
	t.Helper()
	idx, err := Build(snapshot)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	return idx
}

func getTestEntry(t *testing.T, idx *Index, uid string) Entry {
	t.Helper()
	entry, err := idx.Get(uid)
	if err != nil {
		t.Fatalf("Get(%q) error = %v", uid, err)
	}
	return entry
}

func TestCameraUIDIsVideoAccessPoint(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	camera := getTestEntry(t, idx, testCameraUID)

	if camera.Kind != "camera" {
		t.Fatalf("Kind = %q, want camera", camera.Kind)
	}
	if camera.NGPUID != testCameraUID {
		t.Errorf("NGPUID = %q, want video access point %q", camera.NGPUID, testCameraUID)
	}
	if camera.ParentID != "" {
		t.Errorf("ParentID = %q, want empty", camera.ParentID)
	}
	if camera.DomainID != testDomainUID {
		t.Errorf("DomainID = %q, want %q", camera.DomainID, testDomainUID)
	}
	wantProperties := map[string]any{
		"identifier": "1",
		"ip":         "192.168.1.10",
		"port":       int32(554),
		"vendor":     "Hikvision",
		"model":      "DS-2CD",
		"enabled":    true,
		"serverId":   testNodeUID,
		"archiveId":  testStorageUID,
	}
	if !reflect.DeepEqual(camera.Properties, wantProperties) {
		t.Errorf("Properties = %#v, want %#v", camera.Properties, wantProperties)
	}
	if _, err := idx.Get(extid.FromNGP(testDeviceUID)); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get(device) error = %v, want ErrNotFound", err)
	}
}

func TestLinksJoinByAccessPoint(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	camera := getTestEntry(t, idx, testCameraUID)
	if !reflect.DeepEqual(camera.Folders, []string{testFolderUID}) {
		t.Errorf("camera.Folders = %v, want [%s]", camera.Folders, testFolderUID)
	}
	if got := camera.Properties["archiveId"]; got != testStorageUID {
		t.Errorf("archiveId = %v, want %s", got, testStorageUID)
	}

	detector := getTestEntry(t, idx, testDetectorUID)
	if detector.ParentID != testCameraUID {
		t.Errorf("detector.ParentID = %q, want camera %q", detector.ParentID, testCameraUID)
	}
	storage := getTestEntry(t, idx, testStorageUID)
	if storage.ParentID != testNodeUID {
		t.Errorf("storage.ParentID = %q, want server %q", storage.ParentID, testNodeUID)
	}
	volume := getTestEntry(t, idx, testVolumeUID)
	if volume.ParentID != testStorageUID {
		t.Errorf("volume.ParentID = %q, want storage %q", volume.ParentID, testStorageUID)
	}
}

func TestDefaultGroupIsDomain(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	folder := getTestEntry(t, idx, testFolderUID)
	if folder.ParentID != "" {
		t.Errorf("folder.ParentID = %q, want empty for child of Default", folder.ParentID)
	}
	if folder.DomainID != testDomainUID {
		t.Errorf("folder.DomainID = %q, want %q", folder.DomainID, testDomainUID)
	}
	if _, err := idx.Get(extid.FromNGP(testDefaultGroupID)); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get(Default) error = %v, want ErrNotFound", err)
	}
}

func TestBuildRejectsUIDCollision(t *testing.T) {
	snapshot := testSnapshot()
	snapshot.Groups = append(snapshot.Groups, Group{UID: testFolderUID, Name: "Дубликат"})
	if _, err := Build(snapshot); err == nil {
		t.Fatal("Build() error = nil, want external uid collision")
	}
}

func TestVersionStableAcrossBuilds(t *testing.T) {
	snapshot := testSnapshot()
	first := getTestEntry(t, buildTestIndex(t, snapshot), testCameraUID)
	second := getTestEntry(t, buildTestIndex(t, snapshot), testCameraUID)

	if first.Version != second.Version {
		t.Fatalf("Version changed across builds: %q != %q", first.Version, second.Version)
	}
	if matched := regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(first.Version); !matched {
		t.Errorf("Version = %q, want 16 lowercase hex characters", first.Version)
	}
}

func TestVersionChangesWithNameAndProperty(t *testing.T) {
	snapshot := testSnapshot()
	original := getTestEntry(t, buildTestIndex(t, snapshot), testCameraUID).Version

	t.Run("name", func(t *testing.T) {
		changed := snapshot
		changed.Cameras = append([]Camera(nil), snapshot.Cameras...)
		changed.Cameras[0].Name = "Переименованная камера"
		got := getTestEntry(t, buildTestIndex(t, changed), testCameraUID).Version
		if got == original {
			t.Errorf("Version = %q after rename, want different version", got)
		}
	})

	t.Run("property", func(t *testing.T) {
		changed := snapshot
		changed.Cameras = append([]Camera(nil), snapshot.Cameras...)
		changed.Cameras[0].Model = "Another model"
		got := getTestEntry(t, buildTestIndex(t, changed), testCameraUID).Version
		if got == original {
			t.Errorf("Version = %q after property change, want different version", got)
		}
	})
}

func snapshotWithDanglingReferences() Snapshot {
	snapshot := testSnapshot()
	snapshot.Devices[0].UID = "another-device"
	snapshot.Groups[1].ParentID = "missing-parent"
	snapshot.Storages[0].NodeUID = "missing-node"
	snapshot.Cameras[0].GroupIDs = append(snapshot.Cameras[0].GroupIDs, "missing-group")
	snapshot.Bindings = append(snapshot.Bindings,
		Binding{StorageUID: testStorageUID, CameraRef: "missing-camera"},
		Binding{StorageUID: "missing-storage", CameraRef: testCameraUID},
	)
	snapshot.Volumes[0].StorageUID = "missing-storage"
	return snapshot
}

func TestBuildKeepsObjectsWithMissingReferences(t *testing.T) {
	snapshot := snapshotWithDanglingReferences()

	idx, err := Build(snapshot)
	if err != nil {
		t.Fatalf("Build() with missing references error = %v", err)
	}

	camera := getTestEntry(t, idx, testCameraUID)
	if _, ok := camera.Properties["serverId"]; ok {
		t.Error("camera with missing device has serverId")
	}
	if !reflect.DeepEqual(camera.Folders, []string{testFolderUID}) {
		t.Errorf("camera.Folders = %v, unknown group must be omitted", camera.Folders)
	}
	if got := camera.Properties["archiveId"]; got != testStorageUID {
		t.Errorf("archiveId = %v, known binding must survive", got)
	}
	if folder := getTestEntry(t, idx, testFolderUID); folder.ParentID != "" {
		t.Errorf("folder with missing parent ParentID = %q, want empty", folder.ParentID)
	}
	if storage := getTestEntry(t, idx, testStorageUID); storage.ParentID != "" {
		t.Errorf("storage with missing node ParentID = %q, want empty", storage.ParentID)
	}
	if volume := getTestEntry(t, idx, testVolumeUID); volume.ParentID != "" {
		t.Errorf("volume with missing storage ParentID = %q, want empty", volume.ParentID)
	}
}

func TestBuildSkipsDetectorWithMissingCamera(t *testing.T) {
	snapshot := testSnapshot()
	snapshot.Detectors[0].CameraAP = "missing-camera"

	idx := buildTestIndex(t, snapshot)
	if _, err := idx.Get(extid.FromNGP(testDetectorUID)); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get(detector) error = %v, want ErrNotFound", err)
	}
}

func TestPrimaryArchiveByIsDefault(t *testing.T) {
	const lowerStorageUID = "45000000-0000-4000-8000-000000000000"
	snapshot := testSnapshot()
	snapshot.Storages = append(snapshot.Storages, Storage{UID: lowerStorageUID, NodeUID: testNodeUID, Name: "Архив 2"})
	snapshot.Bindings = []Binding{
		{StorageUID: testStorageUID, CameraRef: testCameraUID, Properties: map[string]any{"is_default": true}},
		{StorageUID: lowerStorageUID, CameraRef: testCameraUID},
	}

	camera := getTestEntry(t, buildTestIndex(t, snapshot), testCameraUID)
	if got := camera.Properties["archiveId"]; got != testStorageUID {
		t.Errorf("archiveId = %v, want is_default %s", got, testStorageUID)
	}
	wantExtra := []any{map[string]any{"archiveId": lowerStorageUID}}
	if got := ExtraArchivesProperty(ExtraArchivesOf(camera)); !reflect.DeepEqual(got, wantExtra) {
		t.Errorf("extraArchives = %#v, want %#v", got, wantExtra)
	}
}

func TestVersionIndependentOfLinkOrder(t *testing.T) {
	const secondFolderUID = "41000000-0000-4000-8000-000000000000"
	snapshot := testSnapshot()
	snapshot.Groups = append(snapshot.Groups, Group{UID: secondFolderUID, Name: "Папка 2", ParentID: testDefaultGroupID})
	snapshot.Cameras[0].GroupIDs = []string{testFolderUID, secondFolderUID, testDefaultGroupID, testFolderUID}
	first := getTestEntry(t, buildTestIndex(t, snapshot), testCameraUID)

	snapshot.Bindings = append(snapshot.Bindings, Binding{StorageUID: testStorageUID, CameraRef: testCameraUID})
	snapshot.Cameras[0].GroupIDs = []string{secondFolderUID, testDefaultGroupID, testFolderUID}
	second := getTestEntry(t, buildTestIndex(t, snapshot), testCameraUID)
	if first.Version != second.Version {
		t.Errorf("Version depends on link order: %q != %q", first.Version, second.Version)
	}
}

func TestBuildRejectsGroupCycle(t *testing.T) {
	t.Run("self", func(t *testing.T) {
		snapshot := testSnapshot()
		snapshot.Groups[1].ParentID = testFolderUID
		if _, err := Build(snapshot); err == nil {
			t.Fatal("Build() error = nil, want group cycle")
		}
	})

	t.Run("several groups", func(t *testing.T) {
		const secondFolderUID = "41000000-0000-4000-8000-000000000000"
		snapshot := testSnapshot()
		snapshot.Groups[1].ParentID = secondFolderUID
		snapshot.Groups = append(snapshot.Groups, Group{UID: secondFolderUID, ParentID: testFolderUID})
		if _, err := Build(snapshot); err == nil {
			t.Fatal("Build() error = nil, want group cycle")
		}
	})
}

func TestBuildRejectsEmptyNGPUID(t *testing.T) {
	tests := []struct {
		name  string
		clear func(*Snapshot)
	}{
		{name: "domain", clear: func(s *Snapshot) { s.Domain.UID = "" }},
		{name: "node", clear: func(s *Snapshot) { s.Nodes[0].UID = "" }},
		{name: "device", clear: func(s *Snapshot) { s.Devices[0].UID = "" }},
		{name: "camera", clear: func(s *Snapshot) { s.Cameras[0].AccessPoint = "" }},
		{name: "group", clear: func(s *Snapshot) { s.Groups[1].UID = "" }},
		{name: "storage", clear: func(s *Snapshot) { s.Storages[0].UID = "" }},
		{name: "volume", clear: func(s *Snapshot) { s.Volumes[0].UID = "" }},
		{name: "detector", clear: func(s *Snapshot) { s.Detectors[0].UID = "" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			snapshot := testSnapshot()
			test.clear(&snapshot)
			if _, err := Build(snapshot); err == nil {
				t.Fatal("Build() error = nil, want empty NGP uid error")
			}
		})
	}
}

func TestConsoleKindRejectsUnknownType(t *testing.T) {
	kind, err := consoleKind("Unknown")
	if err == nil {
		t.Fatal("consoleKind() error = nil, want unknown NGP type error")
	}
	if kind != "" {
		t.Errorf("consoleKind() kind = %q, want empty on error", kind)
	}
}

func TestMissingNodesRemainMarkedUnreachable(t *testing.T) {
	snapshot := testSnapshot()
	snapshot.MissingNodes = []string{testNodeUID}
	idx := buildTestIndex(t, snapshot)

	server := getTestEntry(t, idx, testNodeUID)
	if !server.Unreachable {
		t.Error("server.Unreachable = false, want true for missing node")
	}
	if server.Kind != "server" || server.DomainID != testDomainUID {
		t.Errorf("missing server changed identity: %#v", server)
	}
}

func TestGetReturnsIndependentEntry(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	entry := getTestEntry(t, idx, testCameraUID)
	entry.Name = "changed"
	entry.Folders[0] = "changed"
	entry.Properties["model"] = "changed"

	again := getTestEntry(t, idx, testCameraUID)
	if again.Name != "Камера 1" || again.Folders[0] != testFolderUID || again.Properties["model"] != "DS-2CD" {
		t.Fatalf("caller mutation changed index: %#v", again)
	}
}

func TestIndexConcurrentReads(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				entry, err := idx.Get(testCameraUID)
				if err != nil || entry.Version == "" {
					t.Errorf("concurrent Get() = %#v, %v", entry, err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

// План 1.1, K1: login камеры — свойство user её устройства (ADR-018, правка 1.1).
func TestCameraLoginFromDeviceUser(t *testing.T) {
	snapshot := testSnapshot()
	snapshot.Devices[0].Properties = map[string]any{"user": "admin"}
	camera := getTestEntry(t, buildTestIndex(t, snapshot), testCameraUID)
	if got := camera.Properties["login"]; got != "admin" {
		t.Errorf("login = %#v, ожидали \"admin\"", got)
	}
}

func TestArchiveBindingRecordFields(t *testing.T) {
	snapshot := testSnapshot()
	snapshot.Bindings[0].Properties = map[string]any{
		"is_default": true, "constant_recording": true, "day_depth": int32(10),
		"prerecord_sec": int32(5), "stream_index": "0", "specific_fps": float64(-1),
	}
	snapshot.Storages = append(snapshot.Storages, Storage{UID: "archive-second", NodeUID: testNodeUID, Name: "Второй"})
	snapshot.Bindings = append(snapshot.Bindings, Binding{
		StorageUID: "archive-second", CameraRef: testCameraUID,
		Properties: map[string]any{
			"constant_recording": false, "replicaSrc": true, "origin": testStorageUID + "/MultimediaStorage",
			"day_depth": int32(20), "prerecord_sec": int32(5), "stream_index": "0", "specific_fps": 0.016,
		},
	})

	camera := getTestEntry(t, buildTestIndex(t, snapshot), testCameraUID)
	if camera.Properties["decimation"] != "keyframes" || camera.Properties["retentionDays"] != int32(10) {
		t.Fatalf("основная запись: %#v", camera.Properties)
	}
	rows := ExtraArchivesProperty(ExtraArchivesOf(camera))
	if len(rows) != 1 {
		t.Fatalf("extraArchives = %#v", camera.Properties["extraArchives"])
	}
	row, _ := rows[0].(map[string]any)
	if row["recordMode"] != "replica" || row["replicaFrom"] != testStorageUID || row["decimation"] != "60s" || row["retentionDays"] != int32(20) {
		t.Fatalf("дополнительная запись: %#v", row)
	}
	if _, exists := row["preRecordSec"]; exists {
		t.Fatalf("наследуемая предзапись показана как собственная: %#v", row)
	}
}

// day_depth=0 — своего срока нет, действует срок хранилища: ../ngp.axxon/mmss/VideoFileSystem/VFS.cpp:28-33, :76.
func TestArchiveBindingZeroDayDepthIsInherited(t *testing.T) {
	snapshot := testSnapshot()
	snapshot.Bindings[0].Properties = map[string]any{"is_default": true, "constant_recording": true, "day_depth": int32(0)}
	snapshot.Storages = append(snapshot.Storages, Storage{UID: "archive-second", NodeUID: testNodeUID, Name: "Второй"})
	snapshot.Bindings = append(snapshot.Bindings, Binding{
		StorageUID: "archive-second", CameraRef: testCameraUID,
		Properties: map[string]any{"constant_recording": true, "day_depth": int32(0)},
	})

	camera := getTestEntry(t, buildTestIndex(t, snapshot), testCameraUID)
	if value, exists := camera.Properties["retentionDays"]; exists {
		t.Errorf("retentionDays камеры = %#v, ожидали отсутствие", value)
	}
	rows := ExtraArchivesOf(camera)
	if len(rows) != 1 || rows[0].RetentionDays != nil {
		t.Errorf("дополнительная запись: %#v", rows)
	}
}

func TestEmbeddedStorageEdgeProjection(t *testing.T) {
	snapshot := testSnapshot()
	snapshot.Devices[0].Embedded = []EmbeddedStorage{{
		UID: testDeviceUID + "/EmbeddedStorage.0", AccessPoint: testDeviceUID + "/MultimediaStorage.0",
		Properties: map[string]any{"enabled": true},
	}}
	snapshot.Cameras[0].ArchiveBindings = []ArchiveBindingState{{
		StorageUID: testStorageUID, Replica: true, Origin: testDeviceUID + "/MultimediaStorage.0",
	}}
	idx := buildTestIndex(t, snapshot)
	storage, err := idx.Get(extid.FromNGP(testDeviceUID + "/EmbeddedStorage.0"))
	if err != nil {
		t.Fatal(err)
	}
	if storage.Kind != "storage" || storage.ParentID != testCameraUID {
		t.Fatalf("storage: %+v", storage)
	}
	replication, _ := storage.Properties["replication"].(map[string]any)
	if replication["mode"] != "all" || replication["archiveId"] != testStorageUID {
		t.Fatalf("replication: %#v", replication)
	}
	if storage.Properties["enabled"] != true {
		t.Fatalf("enabled: %#v", storage.Properties["enabled"])
	}

	// Реплика из другого архива забирает не со встроенного хранилища.
	snapshot.Cameras[0].ArchiveBindings[0].Origin = "archive-second/MultimediaStorage"
	storage, err = buildTestIndex(t, snapshot).Get(storage.UID)
	if err != nil {
		t.Fatal(err)
	}
	replication, _ = storage.Properties["replication"].(map[string]any)
	if replication["mode"] != "off" || replication["archiveId"] != nil {
		t.Fatalf("реплика из архива: replication = %#v", replication)
	}
	if active, _ := storage.Properties["edgeActiveArchives"].(map[string]string); len(active) != 0 {
		t.Fatalf("реплика из архива: edgeActiveArchives = %v", active)
	}

	snapshot.Cameras[0].ArchiveBindings = nil
	storage, err = buildTestIndex(t, snapshot).Get(storage.UID)
	if err != nil {
		t.Fatal(err)
	}
	replication, _ = storage.Properties["replication"].(map[string]any)
	if replication["mode"] != "off" {
		t.Fatalf("без Replication mode = %#v", replication["mode"])
	}
}

// К4 (С2): камера без основного хранилища отдаёт archiveId: null — схема поля ["string","null"],
// набор пина так же (../consolem/tests/api-bulk.js:41).
func TestCameraWithoutPrimaryArchiveHasNullArchiveID(t *testing.T) {
	snapshot := testSnapshot()
	snapshot.Bindings = nil
	camera := getTestEntry(t, buildTestIndex(t, snapshot), testCameraUID)
	if value, exists := camera.Properties["archiveId"]; !exists || value != nil {
		t.Fatalf("archiveId = %#v (exists %v), want null", value, exists)
	}
}
