package index

import (
	"reflect"
	"sort"
	"testing"
)

const (
	diffCameraUID  = "31000000-0000-4000-8000-000000000000"
	diffFolderUID  = "41000000-0000-4000-8000-000000000000"
	diffStorageUID = "51000000-0000-4000-8000-000000000000"
)

func TestDiff(t *testing.T) {
	tests := []struct {
		name      string
		prepare   func(*Snapshot)
		mutate    func(*Snapshot)
		statusUID string
		status    Status
		want      func(*testing.T, *Index, *Index) []Change
	}{
		{name: "без изменений", want: func(*testing.T, *Index, *Index) []Change { return nil }},
		{
			name: "создание",
			mutate: func(snapshot *Snapshot) {
				snapshot.Cameras = append(snapshot.Cameras, Camera{AccessPoint: diffCameraUID, DeviceID: testDeviceUID, Name: "Новая камера"})
			},
			want: func(t *testing.T, _, newIdx *Index) []Change {
				entry := getTestEntry(t, newIdx, diffCameraUID)
				return []Change{
					wantEntity(ChangeCreated, entry, diffCameraUID, testNodeUID),
					wantTree("folders", testDomainUID),
					wantTree("servers", testNodeUID),
					wantTree("archives", testNodeUID),
					wantTree("detectors", testNodeUID),
				}
			},
		},
		{
			name:   "удаление",
			mutate: func(snapshot *Snapshot) { snapshot.Volumes = nil },
			want: func(t *testing.T, oldIdx, _ *Index) []Change {
				entry := getTestEntry(t, oldIdx, testVolumeUID)
				return []Change{
					wantEntity(ChangeDeleted, entry, testVolumeUID, testStorageUID),
					wantTree("folders", testStorageUID),
					wantTree("servers", testStorageUID),
					wantTree("archives", testStorageUID),
					wantTree("detectors", testStorageUID),
				}
			},
		},
		{
			name: "правка",
			mutate: func(snapshot *Snapshot) {
				snapshot.Cameras[0].Name = "Переименованная камера"
			},
			want: func(t *testing.T, _, newIdx *Index) []Change {
				entry := getTestEntry(t, newIdx, testCameraUID)
				// Имя — подпись узла дерева: ветки камеры получают tree.changed (план 1.1, W1).
				return []Change{
					wantEntity(ChangeChanged, entry, testCameraUID, testNodeUID, testFolderUID),
					wantTree("folders", testFolderUID),
					wantTree("servers", testNodeUID),
					wantTree("archives", testNodeUID, testStorageUID),
					wantTree("detectors", testNodeUID),
				}
			},
		},
		{
			name:      "только состояние",
			statusUID: testCameraUID,
			status:    Status{Link: "offline"},
			want: func(t *testing.T, _, newIdx *Index) []Change {
				entry := getTestEntry(t, newIdx, testCameraUID)
				change := wantEntity(ChangeChanged, entry, testCameraUID, testNodeUID, testFolderUID)
				change.StatusOnly = true
				return []Change{change}
			},
		},
		{
			name: "смена родителя",
			prepare: func(snapshot *Snapshot) {
				snapshot.Storages = append(snapshot.Storages, Storage{UID: diffStorageUID, NodeUID: testNodeUID, Name: "Архив 2"})
			},
			mutate: func(snapshot *Snapshot) {
				snapshot.Volumes[0].StorageUID = diffStorageUID
			},
			want: func(t *testing.T, _, newIdx *Index) []Change {
				entry := getTestEntry(t, newIdx, testVolumeUID)
				return []Change{
					wantEntity(ChangeChanged, entry, testVolumeUID, diffStorageUID),
					wantTree("folders", testStorageUID, diffStorageUID),
					wantTree("servers", testStorageUID, diffStorageUID),
					wantTree("archives", testStorageUID, diffStorageUID),
					wantTree("detectors", testStorageUID, diffStorageUID),
				}
			},
		},
		{
			name: "смена папок",
			prepare: func(snapshot *Snapshot) {
				snapshot.Groups = append(snapshot.Groups, Group{UID: diffFolderUID, Name: "Папка 2", ParentID: testDefaultGroupID})
			},
			mutate: func(snapshot *Snapshot) {
				snapshot.Cameras[0].GroupIDs = []string{testDefaultGroupID, diffFolderUID}
			},
			want: func(t *testing.T, _, newIdx *Index) []Change {
				entry := getTestEntry(t, newIdx, testCameraUID)
				return []Change{
					wantEntity(ChangeChanged, entry, testCameraUID, testNodeUID, diffFolderUID),
					wantTree("folders", testFolderUID, diffFolderUID),
				}
			},
		},
		{
			name: "удаление камеры с детьми",
			mutate: func(snapshot *Snapshot) {
				snapshot.Cameras = nil
			},
			want: func(t *testing.T, oldIdx, _ *Index) []Change {
				camera := getTestEntry(t, oldIdx, testCameraUID)
				detector := getTestEntry(t, oldIdx, testDetectorUID)
				return []Change{
					wantEntity(ChangeDeleted, camera, testCameraUID, testNodeUID, testFolderUID),
					wantEntity(ChangeDeleted, detector, testDetectorUID, testCameraUID, testNodeUID),
					wantTree("folders", testCameraUID, testFolderUID),
					wantTree("servers", testCameraUID, testNodeUID),
					wantTree("archives", testCameraUID, testNodeUID, testStorageUID),
					wantTree("detectors", testCameraUID, testNodeUID),
				}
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
			oldIdx := buildTestIndex(t, oldSnapshot)
			newIdx := buildTestIndex(t, newSnapshot)
			if test.statusUID != "" {
				newIdx = newIdx.WithStatus(test.statusUID, test.status)
			}
			want := test.want(t, oldIdx, newIdx)
			got := Diff(oldIdx, newIdx)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("Diff =\n%#v\nожидали\n%#v", got, want)
			}
			if again := Diff(oldIdx, newIdx); !reflect.DeepEqual(again, got) {
				t.Errorf("повторный Diff отличается:\n%#v\n%#v", again, got)
			}
		})
	}
}

func TestDiffFirstBuildIsEmpty(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	if got := Diff(nil, idx); len(got) != 0 {
		t.Errorf("Diff(nil, idx) = %#v, ожидали пусто", got)
	}
}

func wantEntity(changeType string, entry Entry, near ...string) Change {
	return Change{
		Type: changeType, Kind: entry.Kind, UID: entry.UID, Version: entry.Version,
		Near: append([]string(nil), near...),
	}
}

func wantTree(layout string, parentIDs ...string) Change {
	parentIDs = append([]string(nil), parentIDs...)
	sort.Strings(parentIDs)
	return Change{Type: ChangeTreeChanged, Layout: layout, ParentIDs: parentIDs}
}

func BenchmarkDiffOneDomain(b *testing.B) {
	snapshot, _ := oneDomainData(b)
	oldIdx, err := Build(snapshot)
	if err != nil {
		b.Fatal(err)
	}
	snapshot.Cameras = append([]Camera(nil), snapshot.Cameras...)
	snapshot.Cameras[0].Name += " (изменена)"
	newIdx, err := Build(snapshot)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if changes := Diff(oldIdx, newIdx); len(changes) == 0 {
			b.Fatal("Diff не нашёл правку")
		}
	}
}
