package index

import (
	"reflect"
	"testing"
)

func TestBuildRecordsDanglingReferences(t *testing.T) {
	idx := buildTestIndex(t, snapshotWithDanglingReferences())

	want := []Dangling{
		{Kind: "archive.local", NGPUID: testStorageUID, Target: "missing-camera"},
		{Kind: "archive.local", NGPUID: testStorageUID, Target: "missing-node"},
		{Kind: "camera", NGPUID: testCameraUID, Target: testDeviceUID},
		{Kind: "camera", NGPUID: testCameraUID, Target: "missing-group"},
		{Kind: "camera", NGPUID: testCameraUID, Target: "missing-storage"},
		{Kind: "folder", NGPUID: testFolderUID, Target: "missing-parent"},
		{Kind: "volume", NGPUID: testVolumeUID, Target: "missing-storage"},
	}
	got := idx.Dangling()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Dangling() = %#v, want %#v", got, want)
	}

	got[0].Target = "changed"
	if idx.Dangling()[0].Target == "changed" {
		t.Error("caller mutation changed dangling references in index")
	}
}

func TestBuildPrecomputesReadStructures(t *testing.T) {
	const (
		secondCameraUID   = "31000000-0000-4000-8000-000000000000"
		secondDeviceUID   = "hosts/server/DeviceIpint.2"
		secondDetectorUID = "71000000-0000-4000-8000-000000000000"
		childFolderUID    = "41000000-0000-4000-8000-000000000000"
	)
	snapshot := testSnapshot()
	snapshot.Devices = append(snapshot.Devices, Device{UID: secondDeviceUID, NodeUID: testNodeUID})
	snapshot.Cameras = append(snapshot.Cameras, Camera{
		AccessPoint: secondCameraUID,
		DeviceID:    secondDeviceUID,
		Name:        "А камера",
		GroupIDs:    []string{testFolderUID},
		Enabled:     true,
	})
	snapshot.Groups = append(snapshot.Groups, Group{UID: childFolderUID, Name: "Подпапка", ParentID: testFolderUID})
	snapshot.Bindings = append(snapshot.Bindings, Binding{StorageUID: testStorageUID, CameraRef: secondCameraUID})
	snapshot.Detectors = append(snapshot.Detectors, Detector{UID: secondDetectorUID, Name: "Звук", CameraAP: secondCameraUID})

	idx := buildTestIndex(t, snapshot)
	part := func(m partMap[[]*Entry], key string) []*Entry {
		entries, _ := m.get(key)
		return entries
	}
	assertEntryUIDs(t, "byKind[camera]", idx.kindEntries("camera"), []string{testCameraUID, secondCameraUID})
	assertEntryUIDs(t, "children[folder]", idx.childrenOf(testFolderUID), []string{childFolderUID})
	assertEntryUIDs(t, "children[storage]", idx.childrenOf(testStorageUID), []string{testVolumeUID})
	assertEntryUIDs(t, "folderMembers", part(idx.folderMembers, testFolderUID), []string{testCameraUID, secondCameraUID})
	assertEntryUIDs(t, "serverCameras", part(idx.serverCameras, testNodeUID), []string{secondCameraUID, testCameraUID})
	assertEntryUIDs(t, "archiveCameras", part(idx.archiveCameras, testStorageUID), []string{secondCameraUID, testCameraUID})
	assertEntryUIDs(t, "cameraDetectors", idx.detectorsOf(secondCameraUID), []string{secondDetectorUID})
	if got, _ := idx.cameraServer.get(secondCameraUID); got != testNodeUID {
		t.Errorf("cameraServer[%s] = %q, want %q", secondCameraUID, got, testNodeUID)
	}
}

func assertEntryUIDs(t *testing.T, name string, entries []*Entry, want []string) {
	t.Helper()
	got := make([]string, len(entries))
	for i, entry := range entries {
		got[i] = entry.UID
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

func TestSortEntriesByNameMatchesConsolemKey(t *testing.T) {
	entries := []*Entry{
		{UID: "f0000000-0000-5000-8000-000000000001", Name: "A"},
		{UID: "00000000-0000-5000-8000-000000000002", Name: "A B"},
	}
	sortEntriesByName(entries)
	// Ключ «A f…» больше «A B…» (f > B), поэтому «A B» идёт раньше «A», хотя имя «A» короче.
	if entries[0].Name != "A B" {
		t.Errorf("порядок = %q, %q; ожидали «A B» первым, как ключ эталона", entries[0].Name, entries[1].Name)
	}
}
