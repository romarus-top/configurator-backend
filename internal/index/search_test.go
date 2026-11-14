package index

import (
	"reflect"
	"sort"
	"strings"
	"testing"
)

func searchText(value string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(value)), "ё", "е")
}

func searchHit(text string, values ...string) bool {
	needle := searchText(text)
	for _, value := range values {
		if strings.Contains(searchText(value), needle) {
			return true
		}
	}
	return false
}

func TestSearchLikeDevicesQ(t *testing.T) {
	idx, units := oneDomainIndex(t)
	for _, text := range []string{"1", "Склад", "192.168", "Hik"} {
		t.Run(text, func(t *testing.T) {
			items, _ := walkList(t, idx, Filter{Q: text}, 7)
			var got []string
			for _, item := range items {
				if item.Entry.Kind == "camera" || item.Entry.Kind == "det" {
					got = append(got, item.Entry.UID)
				}
				if item.Match == "" || item.Match == "uid" {
					t.Errorf("q=%q uid=%s: match=%q, совпадение по части uid недопустимо", text, item.Entry.UID, item.Match)
				}
			}
			sort.Strings(got)
			var want []string
			for _, unit := range units {
				var hit bool
				switch unit.Kind {
				case "camera":
					hit = searchHit(text,
						unit.Name,
						fixtureString(unit.Properties, "short"),
						fixtureString(unit.Properties, "identifier"),
						fixtureString(unit.Properties, "ip"),
						fixtureString(unit.Properties, "vendor"),
						fixtureString(unit.Properties, "model"),
					)
				case "det":
					hit = searchHit(text, unit.Name)
				}
				if hit {
					want = append(want, unit.UID)
				}
			}
			sort.Strings(want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("q=%q: got %d устройств, want %d\n got %v\nwant %v", text, len(got), len(want), got, want)
			}
		})
	}

	const cameraUID = "30000013-0000-4000-8000-000000000000"
	items, _ := walkList(t, idx, Filter{Q: cameraUID}, 200)
	if got := listUIDs(items); !reflect.DeepEqual(got, []string{cameraUID}) {
		t.Errorf("поиск полного uid: got %v, want [%s]", got, cameraUID)
	}
	if len(items) == 1 && items[0].Match != "uid" {
		t.Errorf("поиск полного uid: match=%q, want uid", items[0].Match)
	}
	items, _ = walkList(t, idx, Filter{Q: cameraUID[:len(cameraUID)-1]}, 200)
	if len(items) != 0 {
		t.Errorf("часть uid нашла %d объектов", len(items))
	}
}

func TestFieldsVendorOnly(t *testing.T) {
	idx, units := oneDomainIndex(t)
	var camera fixtureUnit
	for _, unit := range units {
		if unit.Kind == "camera" && fixtureString(unit.Properties, "vendor") != "" {
			camera = unit
			break
		}
	}
	vendor := fixtureString(camera.Properties, "vendor")
	items, _ := walkList(t, idx, Filter{Q: vendor, Fields: []string{"vendor"}}, 11)
	got := listUIDs(items)
	sort.Strings(got)
	var want []string
	for _, unit := range units {
		if searchHit(vendor, fixtureString(unit.Properties, "vendor")) {
			want = append(want, unit.UID)
		}
	}
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("fields=vendor: got %v, want %v", got, want)
	}
	for _, item := range items {
		if item.Match != "vendor" {
			t.Errorf("fields=vendor uid=%s: match=%q", item.Entry.UID, item.Match)
		}
	}

	items, _ = walkList(t, idx, Filter{Q: camera.Name, Fields: []string{"vendor"}}, 200)
	if len(items) != 0 {
		t.Errorf("имя нашлось без name в fields: %v", listUIDs(items))
	}
	items, _ = walkList(t, idx, Filter{Q: camera.Name, Fields: []string{"vendor", "name"}}, 200)
	found := false
	for _, item := range items {
		if item.Entry.UID == camera.UID {
			found = true
			if item.Match != "name" {
				t.Errorf("fields=vendor,name: match=%q, want name", item.Match)
			}
		}
	}
	if !found {
		t.Error("fields=vendor,name не нашёл камеру по имени")
	}
}

func TestSearchNormalizesCaseAndYo(t *testing.T) {
	snapshot := testSnapshot()
	snapshot.Cameras[0].Name = "Ёлка у склада"
	idx := buildTestIndex(t, snapshot)
	items, _ := walkList(t, idx, Filter{Q: "ёлка У СКЛАДА"}, 10)
	if got := listUIDs(items); !reflect.DeepEqual(got, []string{testCameraUID}) {
		t.Errorf("поиск с регистром и ё: got %v, want [%s]", got, testCameraUID)
	}
	if len(items) == 1 && items[0].Match != "name" {
		t.Errorf("match=%q, want name", items[0].Match)
	}
}

func TestSearchFieldsExcludeUID(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	items, _ := walkList(t, idx, Filter{Q: testCameraUID, Fields: []string{"name"}}, 10)
	if len(items) != 0 {
		t.Errorf("uid нашёлся при fields=name: %v", listUIDs(items))
	}
}
