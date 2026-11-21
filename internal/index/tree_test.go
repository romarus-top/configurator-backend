package index

import (
	"errors"
	"reflect"
	"sort"
	"testing"

	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

const (
	treeDomainUID = "10000001-0000-4000-8000-000000000000"
	treeServerUID = "20000001-0000-4000-8000-000000000000"
	treeCameraUID = "30000013-0000-4000-8000-000000000000"
	treeFolderUID = "40000001-0000-4000-8000-000000000000"
)

func TestTreeLikeConsolemRow15(t *testing.T) {
	idx := buildTestIndex(t, oneDomainTreeSnapshot(t, false))

	top, err := idx.Children("servers", "", "", 1000)
	if err != nil {
		t.Fatalf("Children(top) error = %v", err)
	}
	if got := entryUIDs(top.Items); !reflect.DeepEqual(got, []string{treeDomainUID}) {
		t.Fatalf("top = %v, want domain %s", got, treeDomainUID)
	}
	if top.ParentCount != nil || top.NextCursor != "" {
		t.Errorf("top page has ParentCount=%v, NextCursor=%q", top.ParentCount, top.NextCursor)
	}

	first, err := idx.Children("servers", treeDomainUID, "", 2)
	if err != nil {
		t.Fatalf("Children(domain, limit=2) error = %v", err)
	}
	if first.ParentCount == nil || *first.ParentCount <= 2 || first.NextCursor == "" {
		t.Fatalf("domain page = %#v, want pages and ParentCount > 2", first)
	}
	servers := collectTreePage(t, idx, "servers", treeDomainUID, 1000)
	if len(servers) != 12 {
		t.Fatalf("allocated servers = %d, want 12", len(servers))
	}
	for _, entry := range servers {
		if entry.Kind != "server" {
			t.Errorf("domain servers contains %q, want only servers", entry.Kind)
		}
	}

	serverKids := collectTreePage(t, idx, "servers", treeServerUID, 1000)
	if len(serverKids) == 0 {
		t.Fatal("server has no cameras")
	}
	assertEntriesByName(t, serverKids)
	for _, entry := range serverKids {
		if entry.Kind != "camera" {
			t.Errorf("server child kind = %q, want camera", entry.Kind)
		}
	}

	folderKids := collectTreePage(t, idx, "folders", treeFolderUID, 1000)
	if len(folderKids) == 0 {
		t.Fatal("folder has no children")
	}
	seenMembers := 0
	for n, entry := range folderKids {
		if n < len(idx.childrenOf(treeFolderUID)) {
			if entry.Kind != "folder" {
				t.Errorf("folder child %d kind = %q, want subfolder first", n, entry.Kind)
			}
		} else if entry.Kind == "camera" {
			seenMembers++
		}
	}
	if seenMembers != len(folderMembersOf(idx, treeFolderUID)) {
		t.Errorf("folder members = %d, want %d", seenMembers, len(folderMembersOf(idx, treeFolderUID)))
	}

	for _, layout := range []string{"archives", "detectors"} {
		page := collectTreePage(t, idx, layout, treeDomainUID, 1000)
		if len(page) != 12 {
			t.Errorf("domain %s children = %d, want 12 servers", layout, len(page))
		}
		for _, entry := range page {
			if entry.Kind != "server" {
				t.Errorf("domain %s child kind = %q, want server", layout, entry.Kind)
			}
		}
	}
	rootFolders := collectTreePage(t, idx, "folders", treeDomainUID, 1000)
	for _, entry := range rootFolders {
		if entry.Kind != "folder" || entry.ParentID != "" {
			t.Errorf("domain folders contains non-root entry %#v", entry)
		}
	}

	archives := collectTreePage(t, idx, "archives", treeServerUID, 1000)
	if len(archives) == 0 {
		t.Fatal("server has no archives")
	}
	for _, archive := range archives {
		if archive.Kind != "archive.local" {
			t.Errorf("server archive kind = %q", archive.Kind)
		}
		volumes := collectTreePage(t, idx, "archives", archive.UID, 1000)
		if len(volumes) == 0 {
			t.Errorf("archive %s has no volumes", archive.UID)
		}
		for _, volume := range volumes {
			if volume.Kind != "volume" {
				t.Errorf("archive child kind = %q, want volume", volume.Kind)
			}
		}
	}

	detectors := collectTreePage(t, idx, "detectors", treeServerUID, 1000)
	if len(detectors) == 0 || len(detectors) >= len(serverKids) {
		t.Fatalf("detector cameras = %d, want non-empty proper subset of %d", len(detectors), len(serverKids))
	}
	for _, camera := range detectors {
		if len(idx.detectorsOf(camera.UID)) == 0 {
			t.Errorf("detectors layout contains camera %s without detectors", camera.UID)
		}
		kids := collectTreePage(t, idx, "detectors", camera.UID, 1000)
		if len(kids) != len(idx.detectorsOf(camera.UID)) {
			t.Errorf("camera %s detectors = %d, want %d", camera.UID, len(kids), len(idx.detectorsOf(camera.UID)))
		}
		for _, detector := range kids {
			if detector.Kind != "det" {
				t.Errorf("camera child kind = %q, want det", detector.Kind)
			}
		}
	}
}

func TestChildrenUnallocOnlyWithFreeNodes(t *testing.T) {
	snapshot := testSnapshot()
	const freeNodeUID = "21000000-0000-4000-8000-000000000000"
	snapshot.Nodes = append(snapshot.Nodes, Node{UID: freeNodeUID, Name: "Свободный", Allocated: false})
	idx := buildTestIndex(t, snapshot)

	page, err := idx.Children("servers", testDomainUID, "", 1000)
	if err != nil {
		t.Fatalf("Children(domain) error = %v", err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("domain children = %d, want server and unalloc", len(page.Items))
	}
	unalloc := page.Items[1]
	if unalloc.UID != "unalloc:"+testDomainUID || unalloc.Kind != "unalloc" || unalloc.ParentID != testDomainUID {
		t.Fatalf("unalloc = %#v", unalloc)
	}

	free, err := idx.Children("servers", unalloc.UID, "", 1000)
	if err != nil {
		t.Fatalf("Children(unalloc) error = %v", err)
	}
	if got := entryUIDs(free.Items); !reflect.DeepEqual(got, []string{freeNodeUID}) {
		t.Errorf("unalloc children = %v, want free node %s", got, freeNodeUID)
	}

	withoutFree := buildTestIndex(t, testSnapshot())
	page, err = withoutFree.Children("servers", testDomainUID, "", 1000)
	if err != nil {
		t.Fatalf("Children(domain without free nodes) error = %v", err)
	}
	for _, entry := range page.Items {
		if entry.Kind == "unalloc" {
			t.Error("unalloc returned without free nodes")
		}
	}
}

func TestPathsCameraInManyFolders(t *testing.T) {
	idx := buildTestIndex(t, oneDomainTreeSnapshot(t, false))
	camera := getTestEntry(t, idx, treeCameraUID)

	paths := idx.Paths("folders", []string{"missing", treeCameraUID})
	if len(paths) != 1 || paths[0].ID != treeCameraUID {
		t.Fatalf("Paths(folders) = %#v, want one camera path", paths)
	}
	if len(paths[0].Chains) != len(camera.Folders) {
		t.Fatalf("folder chains = %d, want %d", len(paths[0].Chains), len(camera.Folders))
	}
	folderIDs := map[string]bool{}
	for _, chain := range paths[0].Chains {
		if len(chain) < 3 || chain[0].UID != treeDomainUID || chain[len(chain)-1].UID != treeCameraUID {
			t.Errorf("bad folder chain: %#v", chain)
			continue
		}
		folder := chain[len(chain)-2]
		if folder.Kind != "folder" {
			t.Errorf("camera parent in chain = %q, want folder", folder.Kind)
		}
		folderIDs[folder.UID] = true
	}
	for _, folderID := range camera.Folders {
		if !folderIDs[folderID] {
			t.Errorf("no chain through folder %s", folderID)
		}
	}

	serverPaths := idx.Paths("servers", []string{treeCameraUID})
	if len(serverPaths) != 1 || len(serverPaths[0].Chains) != 1 {
		t.Fatalf("Paths(servers) = %#v, want one chain", serverPaths)
	}
	serverChain := serverPaths[0].Chains[0]
	cameraServer, _ := idx.cameraServer.get(treeCameraUID)
	if len(serverChain) != 3 || serverChain[1].UID != cameraServer {
		t.Errorf("server chain = %#v, want domain-server-camera", serverChain)
	}

	archivePaths := idx.Paths("archives", []string{treeCameraUID})
	if len(archivePaths) != 1 || len(archivePaths[0].Chains) != len(camera.Archives) {
		t.Fatalf("archive paths = %#v, want %d chains", archivePaths, len(camera.Archives))
	}
	for _, chain := range archivePaths[0].Chains {
		if len(chain) < 3 || chain[len(chain)-2].Kind != "archive.local" {
			t.Errorf("bad archive chain: %#v", chain)
		}
	}
}

func TestPathsFollowDomainBranches(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	for _, test := range []struct {
		name   string
		layout string
		id     string
		want   []string
	}{
		{name: "domain", layout: "folders", id: testDomainUID, want: []string{testDomainUID}},
		{name: "server", layout: "folders", id: testNodeUID, want: []string{testDomainUID, testNodeUID}},
		{name: "folder", layout: "servers", id: testFolderUID, want: []string{testDomainUID, testFolderUID}},
		{name: "volume", layout: "folders", id: testVolumeUID, want: []string{testDomainUID, testNodeUID, testStorageUID, testVolumeUID}},
		{name: "detector", layout: "servers", id: testDetectorUID, want: []string{testDomainUID, testNodeUID, testCameraUID, testDetectorUID}},
	} {
		t.Run(test.name, func(t *testing.T) {
			paths := idx.Paths(test.layout, []string{test.id})
			if len(paths) != 1 || len(paths[0].Chains) != 1 {
				t.Fatalf("Paths() = %#v, want one chain", paths)
			}
			if got := entryUIDs(paths[0].Chains[0]); !reflect.DeepEqual(got, test.want) {
				t.Errorf("chain = %v, want %v", got, test.want)
			}
		})
	}
}

func TestChildrenPagesStable(t *testing.T) {
	idx := buildTestIndex(t, oneDomainTreeSnapshot(t, false))
	parents := []string{"", treeDomainUID, treeFolderUID, treeServerUID}
	for _, layout := range []string{"folders", "servers", "archives", "detectors"} {
		for _, parentID := range parents {
			t.Run(layout+"/"+parentID, func(t *testing.T) {
				whole := collectTreePage(t, idx, layout, parentID, 1000)
				paged := collectTreePage(t, idx, layout, parentID, 2)
				if got, want := entryUIDs(paged), entryUIDs(whole); !reflect.DeepEqual(got, want) {
					t.Fatalf("pages by 2 = %v, whole = %v", got, want)
				}
			})
		}
	}
}

func TestChildrenErrors(t *testing.T) {
	idx := buildTestIndex(t, oneDomainTreeSnapshot(t, false))
	if _, err := idx.Children("servers", "missing", "", 10); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown parent error = %v, want ErrNotFound", err)
	}
	if _, err := idx.Children("unknown", "", "", 10); !errors.Is(err, ErrBadLayout) {
		t.Errorf("unknown layout error = %v, want ErrBadLayout", err)
	}
	page, err := idx.Children("servers", treeDomainUID, "", 2)
	if err != nil {
		t.Fatalf("Children() error = %v", err)
	}
	for _, test := range []struct {
		name     string
		layout   string
		parentID string
	}{
		{name: "layout", layout: "folders", parentID: treeDomainUID},
		{name: "parent", layout: "servers", parentID: treeServerUID},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := idx.Children(test.layout, test.parentID, page.NextCursor, 2); !errors.Is(err, ErrBadCursor) {
				t.Errorf("foreign cursor error = %v, want ErrBadCursor", err)
			}
		})
	}
}

func collectTreePage(t *testing.T, idx *Index, layout, parentID string, limit int) []Entry {
	t.Helper()
	var result []Entry
	cursor := ""
	seen := map[string]bool{}
	for {
		page, err := idx.Children(layout, parentID, cursor, limit)
		if err != nil {
			t.Fatalf("Children(%q, %q, cursor=%q) error = %v", layout, parentID, cursor, err)
		}
		result = append(result, page.Items...)
		if page.NextCursor == "" {
			return result
		}
		if seen[page.NextCursor] || page.NextCursor == cursor {
			t.Fatalf("cursor did not advance: %q", page.NextCursor)
		}
		seen[page.NextCursor] = true
		cursor = page.NextCursor
	}
}

func entryUIDs(entries []Entry) []string {
	result := make([]string, len(entries))
	for n, entry := range entries {
		result[n] = entry.UID
	}
	return result
}

func assertEntriesByName(t *testing.T, entries []Entry) {
	t.Helper()
	if !sort.SliceIsSorted(entries, func(a, b int) bool {
		if entries[a].Name != entries[b].Name {
			return entries[a].Name < entries[b].Name
		}
		return entries[a].UID < entries[b].UID
	}) {
		t.Errorf("entries are not sorted by name and uid: %v", entryUIDs(entries))
	}
}

func oneDomainTreeSnapshot(t *testing.T, includeFree bool) Snapshot {
	t.Helper()
	store, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatalf("LoadFixture() error = %v", err)
	}
	snapshot := Snapshot{}
	for _, unit := range store.Units {
		switch unit.Kind {
		case "domain":
			snapshot.Domain = Domain{UID: unit.UID, Name: unit.Name}
		case "server":
			allocated, _ := unit.Props["allocated"].(bool)
			if allocated || includeFree {
				snapshot.Nodes = append(snapshot.Nodes, Node{UID: unit.UID, Name: unit.Name, Allocated: allocated})
			}
		}
	}
	snapshot.Groups = append(snapshot.Groups, Group{UID: testDefaultGroupID, Name: "Default"})
	for _, folder := range store.Folders {
		snapshot.Groups = append(snapshot.Groups, Group{UID: folder.UID, Name: folder.Name, ParentID: folder.Parent})
	}
	for _, camera := range store.Cameras {
		snapshot.Devices = append(snapshot.Devices, Device{UID: camera.DeviceUID, NodeUID: camera.NodeUID})
		snapshot.Cameras = append(snapshot.Cameras, Camera{
			AccessPoint: camera.VideoAP,
			DeviceID:    camera.DeviceUID,
			Name:        camera.Name,
			DisplayID:   treeString(camera.Props["identifier"]),
			IPAddress:   treeString(camera.Props["ip"]),
			Port:        int32(treeNumber(camera.Props["port"])),
			Vendor:      treeString(camera.Props["vendor"]),
			Model:       treeString(camera.Props["model"]),
			GroupIDs:    append([]string(nil), camera.GroupIDs...),
			Enabled:     treeEnabled(camera.Props),
		})
	}
	for _, storage := range store.Storages {
		snapshot.Storages = append(snapshot.Storages, Storage{
			UID:           storage.UID,
			NodeUID:       storage.NodeUID,
			Name:          storage.Name,
			RetentionDays: int(treeNumber(storage.Props["day_depth"])),
			Storage:       treeString(storage.Props["storage_type"]),
		})
	}
	for _, volume := range store.Volumes {
		snapshot.Volumes = append(snapshot.Volumes, Volume{UID: volume.UID, StorageUID: volume.StorageUID, Name: volume.Name})
	}
	for _, binding := range store.Bindings {
		snapshot.Bindings = append(snapshot.Bindings, Binding{StorageUID: binding.StorageUID, CameraRef: binding.CameraRef})
	}
	for _, detector := range store.Detectors {
		snapshot.Detectors = append(snapshot.Detectors, Detector{UID: detector.UID, Name: detector.Name, CameraAP: detector.CameraRef, Enabled: treeEnabled(detector.Props)})
	}
	return snapshot
}

func treeString(value any) string {
	result, _ := value.(string)
	return result
}

func treeNumber(value any) float64 {
	result, _ := value.(float64)
	return result
}

func treeEnabled(properties map[string]any) bool {
	enabled, exists := properties["enabled"]
	if !exists {
		return true
	}
	result, _ := enabled.(bool)
	return result
}

func folderMembersOf(idx *Index, folderID string) []*Entry {
	entries, _ := idx.folderMembers.get(folderID)
	return entries
}
