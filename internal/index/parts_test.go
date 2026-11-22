package index

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// indexShape — содержимое записей, служебных связей и всех корзин в порядке корзины.
func indexShape(idx *Index) map[string][]string {
	shape := map[string][]string{}
	row := func(entry *Entry) string { return fmt.Sprintf("%#v", *entry) }
	for uid, entry := range idx.byUID.all() {
		shape["byUID"] = append(shape["byUID"], uid+"→"+row(entry))
	}
	sort.Strings(shape["byUID"])
	for uid, target := range idx.byNGP.all() {
		shape["byNGP"] = append(shape["byNGP"], uid+"→"+target)
	}
	sort.Strings(shape["byNGP"])
	idx.ordered.Ascend(func(entry *Entry) bool {
		shape["ordered"] = append(shape["ordered"], row(entry))
		return true
	})
	for kind := range idx.byKind {
		for _, entry := range idx.kindEntries(kind) {
			shape["byKind:"+kind] = append(shape["byKind:"+kind], row(entry))
		}
	}
	for name, buckets := range map[string]partMap[[]*Entry]{
		"children": idx.children, "folderMembers": idx.folderMembers, "serverCameras": idx.serverCameras,
		"archiveCameras": idx.archiveCameras, "cameraDetectors": idx.cameraDetectors, "byRef": idx.byRef,
	} {
		for key, entries := range buckets.all() {
			for _, entry := range entries {
				shape[name+":"+key] = append(shape[name+":"+key], row(entry))
			}
		}
	}
	for device, cameras := range idx.deviceCameras.all() {
		shape["deviceCameras"] = append(shape["deviceCameras"], device+"→"+strings.Join(cameras, ","))
	}
	sort.Strings(shape["deviceCameras"])
	for uid, serverID := range idx.cameraServer.all() {
		shape["cameraServer"] = append(shape["cameraServer"], uid+"→"+serverID)
	}
	sort.Strings(shape["cameraServer"])
	for uid, meta := range idx.cameraMeta.all() {
		shape["cameraMeta"] = append(shape["cameraMeta"], fmt.Sprintf("%s→%#v", uid, meta))
	}
	sort.Strings(shape["cameraMeta"])
	for uid, revision := range idx.kvRev.all() {
		shape["kvRev"] = append(shape["kvRev"], uid+"→"+revision)
	}
	sort.Strings(shape["kvRev"])
	shape["dangling"] = append(shape["dangling"], fmt.Sprintf("%#v", idx.dangling))
	return shape
}

func TestWithStatusMatchesFreshIndexAndKeepsSource(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	before := indexShape(idx)
	for uid := range idx.byUID.all() {
		t.Run(uid, func(t *testing.T) {
			updated := idx.WithStatus(uid, Status{Link: "offline-test"})
			values := idx.entryValues()
			changed := values[uid]
			changed.Status = Status{Link: "offline-test"}
			values[uid] = changed
			servers := make(map[string]string, idx.cameraServer.len())
			for cameraID, serverID := range idx.cameraServer.all() {
				servers[cameraID] = serverID
			}
			fresh := newIndex(values, servers, idx.dangling)
			fresh.cameraMeta, fresh.deviceCameras = idx.cameraMeta, idx.deviceCameras
			sortCameraChildren(fresh)
			if got, want := indexShape(updated), indexShape(fresh); !reflect.DeepEqual(got, want) {
				t.Errorf("WithStatus расходится с индексом, построенным заново:\n%s", shapeDiff(got, want))
			}
			if got := indexShape(idx); !reflect.DeepEqual(got, before) {
				t.Errorf("исходный индекс изменился:\n%s", shapeDiff(got, before))
			}
		})
	}
}

func TestWithStatusChainKeepsEveryVersion(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	uids := make([]string, 0, idx.byUID.len())
	for uid := range idx.byUID.all() {
		uids = append(uids, uid)
	}
	sort.Strings(uids)
	versions := []*Index{idx}
	shapes := []map[string][]string{indexShape(idx)}
	for n, uid := range uids {
		next := versions[len(versions)-1].WithStatus(uid, Status{Link: fmt.Sprintf("s%d", n)})
		versions = append(versions, next)
		shapes = append(shapes, indexShape(next))
	}
	for n, version := range versions {
		if got := indexShape(version); !reflect.DeepEqual(got, shapes[n]) {
			t.Fatalf("версия %d изменилась после следующих правок:\n%s", n, shapeDiff(got, shapes[n]))
		}
	}
}

func TestPartMapEditCopiesOnlyTouchedPart(t *testing.T) {
	m := newPartMap[int]()
	for n := 0; n < 10000; n++ {
		m.put(fmt.Sprintf("k%d", n), n)
	}
	edit := m.edit()
	edit.put("k1", -1)
	edit.put("new", 7)
	updated := edit.done()
	if value, _ := m.get("k1"); value != 1 {
		t.Errorf("источник изменился: k1 = %d", value)
	}
	if _, ok := m.get("new"); ok || m.len() != 10000 {
		t.Errorf("источник изменился: len = %d", m.len())
	}
	if value, _ := updated.get("k1"); value != -1 || updated.len() != 10001 {
		t.Errorf("правка: k1 = %d, len = %d", value, updated.len())
	}
	shared := 0
	for n := range m.parts {
		if reflect.ValueOf(m.parts[n]).UnsafePointer() == reflect.ValueOf(updated.parts[n]).UnsafePointer() {
			shared++
		}
	}
	touched := map[int]bool{partOf("k1"): true, partOf("new"): true}
	if shared != partCount-len(touched) {
		t.Errorf("общих частей %d, ожидали %d", shared, partCount-len(touched))
	}
}

func shapeDiff(got, want map[string][]string) string {
	keys := map[string]bool{}
	for key := range got {
		keys[key] = true
	}
	for key := range want {
		keys[key] = true
	}
	var out string
	for key := range keys {
		if !reflect.DeepEqual(got[key], want[key]) {
			out += fmt.Sprintf("  %s:\n    got  %v\n    want %v\n", key, got[key], want[key])
		}
	}
	return out
}
