package index

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

type fixtureUnit struct {
	UID        string         `json:"uid"`
	Kind       string         `json:"kind"`
	Name       string         `json:"name"`
	ParentID   string         `json:"parentId"`
	DomainID   string         `json:"domainId"`
	Folders    []string       `json:"folders"`
	Properties map[string]any `json:"properties"`
}

func oneDomainData(t testing.TB) (Snapshot, []fixtureUnit) {
	t.Helper()
	data, err := os.ReadFile("../../tests/fakengp/data/one-domain.json")
	if err != nil {
		t.Fatalf("прочитать one-domain: %v", err)
	}
	var fixture struct {
		Units []fixtureUnit `json:"units"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("разобрать one-domain: %v", err)
	}

	snapshot := Snapshot{Groups: []Group{{UID: testDefaultGroupID, Name: "Default"}}}
	for _, unit := range fixture.Units {
		switch unit.Kind {
		case "domain":
			snapshot.Domain = Domain{UID: unit.UID, Name: unit.Name}
		case "server":
			snapshot.Nodes = append(snapshot.Nodes, Node{
				UID: unit.UID, Name: unit.Name, Allocated: fixtureBool(unit.Properties, "allocated"),
			})
		case "folder":
			parentID := unit.ParentID
			if parentID == "" {
				parentID = testDefaultGroupID
			}
			snapshot.Groups = append(snapshot.Groups, Group{UID: unit.UID, Name: unit.Name, ParentID: parentID})
		case "camera":
			deviceID := "device-" + unit.UID
			nodeUID := fixtureString(unit.Properties, "serverId")
			snapshot.Devices = append(snapshot.Devices, Device{UID: deviceID, NodeUID: nodeUID})
			groups := append([]string(nil), unit.Folders...)
			groups = append(groups, testDefaultGroupID)
			snapshot.Cameras = append(snapshot.Cameras, Camera{
				AccessPoint: unit.UID,
				DeviceID:    deviceID,
				Name:        unit.Name,
				DisplayID:   fixtureString(unit.Properties, "identifier"),
				IPAddress:   fixtureString(unit.Properties, "ip"),
				Port:        int32(fixtureNumber(unit.Properties, "port")),
				Vendor:      fixtureString(unit.Properties, "vendor"),
				Model:       fixtureString(unit.Properties, "model"),
				GroupIDs:    groups,
				Enabled:     fixtureBool(unit.Properties, "enabled"),
			})
			if archiveID := fixtureString(unit.Properties, "archiveId"); archiveID != "" {
				snapshot.Bindings = append(snapshot.Bindings, Binding{
					StorageUID: archiveID, CameraRef: unit.UID, Properties: fixtureBindingProperties(unit.Properties),
				})
			}
			if extra, ok := unit.Properties["extraArchives"].([]any); ok {
				for _, value := range extra {
					binding, _ := value.(map[string]any)
					if archiveID := fixtureString(binding, "archiveId"); archiveID != "" {
						snapshot.Bindings = append(snapshot.Bindings, Binding{
							StorageUID: archiveID, CameraRef: unit.UID, Properties: fixtureBindingProperties(binding),
						})
					}
				}
			}
		case "det":
			snapshot.Detectors = append(snapshot.Detectors, Detector{
				UID: unit.UID, Name: unit.Name, CameraAP: unit.ParentID, Enabled: fixtureBool(unit.Properties, "enabled"),
			})
		default:
			if strings.HasPrefix(unit.Kind, "archive.") {
				snapshot.Storages = append(snapshot.Storages, Storage{
					UID: unit.UID, NodeUID: unit.ParentID, Name: unit.Name,
					RetentionDays: int(fixtureNumber(unit.Properties, "retentionDays")),
					Storage:       fixtureString(unit.Properties, "storage"),
				})
			}
		case "volume":
			snapshot.Volumes = append(snapshot.Volumes, Volume{UID: unit.UID, StorageUID: unit.ParentID, Name: unit.Name})
		}
	}
	return snapshot, fixture.Units
}

func fixtureString(properties map[string]any, name string) string {
	value, _ := properties[name].(string)
	return value
}

func fixtureBool(properties map[string]any, name string) bool {
	value, _ := properties[name].(bool)
	return value
}

func fixtureNumber(properties map[string]any, name string) float64 {
	value, _ := properties[name].(float64)
	return value
}

func fixtureBindingProperties(properties map[string]any) map[string]any {
	mode, ok := properties["recordMode"].(string)
	if !ok {
		return nil
	}
	return map[string]any{"constant_recording": mode != "" && mode != "none"}
}

func fixtureRecording(properties map[string]any) bool {
	mode := fixtureString(properties, "recordMode")
	return mode != "" && mode != "none"
}

func oneDomainIndex(t *testing.T) (*Index, []fixtureUnit) {
	t.Helper()
	snapshot, units := oneDomainData(t)
	return buildTestIndex(t, snapshot), units
}

func walkList(t *testing.T, idx *Index, filter Filter, limit int) ([]ListItem, []int) {
	t.Helper()
	var items []ListItem
	var sizes []int
	cursor := ""
	for range 1000 {
		page, err := idx.List(filter, cursor, limit)
		if err != nil {
			t.Fatalf("List(%+v, cursor, %d) error = %v", filter, limit, err)
		}
		items = append(items, page.Items...)
		sizes = append(sizes, len(page.Items))
		if page.NextCursor == "" {
			return items, sizes
		}
		cursor = page.NextCursor
	}
	t.Fatal("обход List не закончился за 1000 страниц")
	return nil, nil
}

func listUIDs(items []ListItem) []string {
	uids := make([]string, len(items))
	for i, item := range items {
		uids[i] = item.Entry.UID
	}
	return uids
}

func sortedUIDs(uids []string) []string {
	return append([]string(nil), uids...)
}

func TestImplementsPagesFull(t *testing.T) {
	idx, _ := oneDomainIndex(t)
	filters := []Filter{
		{Implements: []string{"vms.camera/1"}},
		{Implements: []string{"vms.camera/1", "core.folder/1"}},
		{Implements: []string{"vms.camera/1"}, DomainID: "10000001-0000-4000-8000-000000000000"},
	}
	for _, filter := range filters {
		whole, _ := walkList(t, idx, filter, 1000)
		walked, sizes := walkList(t, idx, filter, 4)
		if len(whole) <= 6 {
			t.Fatalf("List(%+v) вернул %d строк, ожидалось больше 6", filter, len(whole))
		}
		if !reflect.DeepEqual(listUIDs(walked), listUIDs(whole)) {
			t.Errorf("List(%+v): обход по 4 отличается от полного чтения", filter)
		}
		for _, size := range sizes[:len(sizes)-1] {
			if size != 4 {
				t.Errorf("List(%+v): неполная страница %d в %v", filter, size, sizes)
			}
		}
	}
}

func TestKindOrderEqualsImplementsOrder(t *testing.T) {
	idx, _ := oneDomainIndex(t)
	byKind, _ := walkList(t, idx, Filter{Kinds: []string{"camera"}}, 7)
	byProfile, _ := walkList(t, idx, Filter{Implements: []string{"vms.camera/1"}}, 5)
	if !reflect.DeepEqual(listUIDs(byKind), listUIDs(byProfile)) {
		t.Errorf("порядок kind=camera отличается от implements=vms.camera/1")
	}

	page, err := idx.List(Filter{Kinds: []string{"unknown.kind"}}, "", 10)
	if err != nil {
		t.Fatalf("List с неизвестным kind error = %v", err)
	}
	if len(page.Items) != 0 || page.NextCursor != "" {
		t.Errorf("неизвестный kind: page = %+v, ожидалась пустая страница", page)
	}
}

func TestStatusKindOr(t *testing.T) {
	idx, units := oneDomainIndex(t)
	page, err := idx.List(Filter{Statuses: []string{"off", "license"}, Kinds: []string{"camera", "ipsrv"}}, "", 1000)
	if err != nil {
		t.Fatalf("List(status, kind) error = %v", err)
	}
	var want []string
	for _, unit := range units {
		if unit.Kind == "camera" && !fixtureBool(unit.Properties, "enabled") {
			want = append(want, unit.UID)
		}
	}
	got := listUIDs(page.Items)
	sort.Strings(got)
	sort.Strings(want)
	if len(got) == 0 || !reflect.DeepEqual(got, want) {
		t.Errorf("status=off,license kind=camera,ipsrv: got %v, want %v", got, want)
	}

}

func TestTotalOnlyWithoutFilter(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	page, err := idx.List(Filter{}, "", 5)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if page.Total == nil || *page.Total != 7 {
		t.Errorf("List() total = %v, ожидалось 7", page.Total)
	}
	if len(page.Items) != 5 || page.NextCursor == "" {
		t.Errorf("List() items=%d nextCursor=%q, ожидались 5 и курсор", len(page.Items), page.NextCursor)
	}

	filters := []Filter{
		{Q: "камера"},
		{Kinds: []string{"camera"}},
		{Implements: []string{"vms.camera/1"}},
		{Statuses: []string{"unknown"}},
		{DomainID: testDomainUID},
		{NoFolder: true},
		{NoRecord: true},
		{NoDetector: "true"},
		{FolderID: testFolderUID},
		{IDs: []string{testCameraUID}},
	}
	for _, filter := range filters {
		page, err := idx.List(filter, "", 5)
		if err != nil {
			t.Fatalf("List(%+v) error = %v", filter, err)
		}
		if page.Total != nil {
			t.Errorf("List(%+v) total = %d, поля быть не должно", filter, *page.Total)
		}
	}
	page, err = idx.List(Filter{Fields: []string{"vendor"}}, "", 5)
	if err != nil || page.Total == nil {
		t.Errorf("fields без q: total = %v, error = %v; total должен остаться", page.Total, err)
	}
}

func TestNoFolderNoRecord(t *testing.T) {
	idx, units := oneDomainIndex(t)
	for _, test := range []struct {
		name    string
		filter  Filter
		without func(fixtureUnit) bool
	}{
		{name: "noFolder", filter: Filter{NoFolder: true}, without: func(unit fixtureUnit) bool {
			return unit.Kind == "camera" && unit.ParentID == "" && len(unit.Folders) == 0
		}},
		{name: "noRecord", filter: Filter{NoRecord: true}, without: func(unit fixtureUnit) bool {
			if unit.Kind != "camera" {
				return false
			}
			recording := fixtureString(unit.Properties, "archiveId") != "" && fixtureRecording(unit.Properties)
			extra, _ := unit.Properties["extraArchives"].([]any)
			for _, value := range extra {
				binding, _ := value.(map[string]any)
				recording = recording || fixtureRecording(binding)
			}
			return !recording
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			items, _ := walkList(t, idx, test.filter, 7)
			got := sortedUIDs(listUIDs(items))
			sort.Strings(got)
			var want []string
			for _, unit := range units {
				if test.without(unit) {
					want = append(want, unit.UID)
				}
			}
			sort.Strings(want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("List(%s): got %d uid, want %d\n got %v\nwant %v", test.name, len(got), len(want), got, want)
			}
		})
	}
}

func TestIdsKeepRequestOrder(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	page, err := idx.List(Filter{IDs: []string{testDetectorUID, "missing", testCameraUID, testDetectorUID}}, "", 1)
	if err != nil {
		t.Fatalf("List(ids) error = %v", err)
	}
	want := []string{testDetectorUID, testCameraUID, testDetectorUID}
	if got := listUIDs(page.Items); !reflect.DeepEqual(got, want) {
		t.Errorf("List(ids) uid = %v, want %v", got, want)
	}
	if page.NextCursor != "" || page.Total != nil {
		t.Errorf("List(ids): nextCursor=%q total=%v, ожидались пустые", page.NextCursor, page.Total)
	}
}

func TestMemberFiltersAndRef(t *testing.T) {
	idx, _ := oneDomainIndex(t)
	const (
		serverID  = "20000001-0000-4000-8000-000000000000"
		cameraID  = "30000013-0000-4000-8000-000000000000"
		folderID  = "40000003-0000-4000-8000-000000000000"
		archiveID = "50000001-0000-4000-8000-000000000000"
	)
	for _, test := range []struct {
		name   string
		filter Filter
	}{
		{name: "server", filter: Filter{ServerID: serverID}},
		{name: "ref server", filter: Filter{Ref: serverID}},
		{name: "archive", filter: Filter{ArchiveID: archiveID}},
		{name: "ref archive", filter: Filter{Ref: archiveID}},
		{name: "folder", filter: Filter{FolderID: folderID}},
	} {
		t.Run(test.name, func(t *testing.T) {
			items, _ := walkList(t, idx, test.filter, 3)
			if len(items) == 0 {
				t.Fatal("пустой результат")
			}
			for _, item := range items {
				entry := item.Entry
				switch {
				case test.filter.ServerID != "":
					if entry.Properties["serverId"] != serverID {
						t.Errorf("%s: serverId=%v", entry.UID, entry.Properties["serverId"])
					}
				case test.filter.ArchiveID != "":
					found := false
					for _, id := range entry.Archives {
						found = found || id == archiveID
					}
					if !found {
						t.Errorf("%s: нет привязки к %s", entry.UID, archiveID)
					}
				case test.filter.FolderID != "":
					found := false
					for _, id := range entry.Folders {
						found = found || id == folderID
					}
					if !found {
						t.Errorf("%s: нет папки %s", entry.UID, folderID)
					}
				case test.filter.Ref == serverID:
					if entry.Properties["serverId"] != serverID {
						t.Errorf("%s: нет ссылки на сервер", entry.UID)
					}
				case test.filter.Ref == archiveID:
					found := false
					for _, id := range entry.Archives {
						found = found || id == archiveID
					}
					if !found {
						t.Errorf("%s: нет ссылки на хранилище", entry.UID)
					}
				}
			}
		})
	}

	children, _ := walkList(t, idx, Filter{ParentID: cameraID}, 2)
	for _, item := range children {
		if item.Entry.ParentID != cameraID || item.Entry.Kind != "det" {
			t.Errorf("parentId камеры: %+v", item.Entry)
		}
	}
	if len(children) == 0 {
		t.Error("parentId камеры: детекторы не найдены")
	}
}

func TestNoDetector(t *testing.T) {
	idx, units := oneDomainIndex(t)
	withDetector := map[string]bool{}
	for _, unit := range units {
		if unit.Kind == "det" {
			withDetector[unit.ParentID] = true
		}
	}
	items, _ := walkList(t, idx, Filter{NoDetector: "true"}, 9)
	got := sortedUIDs(listUIDs(items))
	sort.Strings(got)
	var want []string
	for _, unit := range units {
		if unit.Kind == "camera" && !withDetector[unit.UID] {
			want = append(want, unit.UID)
		}
	}
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("noDetector=true: got %d, want %d", len(got), len(want))
	}
}

func TestListRejectsForeignCursor(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	page, err := idx.List(Filter{}, "", 1)
	if err != nil || page.NextCursor == "" {
		t.Fatalf("подготовка курсора: page=%+v error=%v", page, err)
	}
	if _, err := idx.List(Filter{Kinds: []string{"camera"}}, page.NextCursor, 1); !errors.Is(err, ErrBadCursor) {
		t.Errorf("List с курсором другого отбора error = %v, want ErrBadCursor", err)
	}
	foreign := EncodeCursor("другой запрос", testCameraUID)
	if _, err := idx.List(Filter{}, foreign, 1); !errors.Is(err, ErrBadCursor) {
		t.Errorf("List с чужим курсором error = %v, want ErrBadCursor", err)
	}
}

func TestListCursorWalkEqualsWholeList(t *testing.T) {
	idx, _ := oneDomainIndex(t)
	for _, f := range []Filter{{}, {Implements: []string{"vms.camera/1", "vms.server/1"}}, {ServerID: firstServerWithCameras(t, idx)}} {
		whole, err := idx.List(f, "", 100000)
		if err != nil {
			t.Fatal(err)
		}
		var walked []string
		cursor := ""
		for {
			page, err := idx.List(f, cursor, 1)
			if err != nil {
				t.Fatal(err)
			}
			for _, item := range page.Items {
				walked = append(walked, item.Entry.UID)
			}
			if page.NextCursor == "" {
				break
			}
			cursor = page.NextCursor
		}
		if len(walked) != len(whole.Items) {
			t.Fatalf("фильтр %+v: обход по одной дал %d строк, целиком %d", f, len(walked), len(whole.Items))
		}
		for n, item := range whole.Items {
			if walked[n] != item.Entry.UID {
				t.Fatalf("фильтр %+v: строка %d — %s, целиком %s", f, n, walked[n], item.Entry.UID)
			}
		}
	}
}

func firstServerWithCameras(t *testing.T, idx *Index) string {
	t.Helper()
	for serverID, cameras := range idx.serverCameras.all() {
		if len(cameras) > 1 {
			return serverID
		}
	}
	t.Fatal("в наборе нет сервера с камерами")
	return ""
}

// Uid NGP в настоящем домене не упорядочены по видам: сервер может иметь uid больше камеры.
// Набор one-domain случайно держит их по рангам, поэтому здесь снимок с обратным порядком.
func TestListCursorWalkAcrossKindRanks(t *testing.T) {
	snapshot := testSnapshot()
	snapshot.Domain.UID = "f0000000-0000-4000-8000-000000000000"
	snapshot.Nodes = append(snapshot.Nodes, Node{UID: "e0000000-0000-4000-8000-000000000000", Name: "Сервер 2", Allocated: true})
	snapshot.Cameras = append(snapshot.Cameras, Camera{AccessPoint: "00000000-0000-4000-8000-0000000000aa", DeviceID: testDeviceUID, Name: "Камера 0"})
	idx := buildTestIndex(t, snapshot)
	whole, err := idx.List(Filter{}, "", 100000)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	cursor := ""
	for {
		page, err := idx.List(Filter{}, cursor, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			if seen[item.Entry.UID] {
				t.Fatalf("строка %s повторилась при обходе курсором", item.Entry.UID)
			}
			seen[item.Entry.UID] = true
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	if len(seen) != len(whole.Items) {
		t.Fatalf("обход по одной дал %d строк, целиком %d", len(seen), len(whole.Items))
	}
}
