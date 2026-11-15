package unitpatch

import (
	"reflect"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/index"
)

func stringPointer(value string) *string { return &value }

func foldersPointer(value ...string) *[]string { return &value }

func baseEntry() index.Entry {
	return index.Entry{
		UID:      "camera-1",
		NGPUID:   "hosts/node/DeviceIpint.1/VideoChannel.1",
		Kind:     "camera",
		Name:     "Вход",
		ParentID: "server-1",
		DomainID: "domain-1",
		Folders:  []string{"old"},
		Archives: []string{"archive-1"},
		Properties: map[string]any{
			"identifier": "1",
			"nested": map[string]any{
				"keep": "yes",
				"drop": "old",
				"n":    float64(1),
			},
			"list": []any{"old", float64(2)},
		},
		Secrets: map[string]bool{"other": true},
		Version: "1.2",
		Order:   7,
	}
}

func TestMergePatchRules(t *testing.T) {
	tests := []struct {
		name       string
		patch      Patch
		check      func(*testing.T, index.Entry)
		wantChange bool
	}{
		{
			name:  "null удаляет свойство",
			patch: Patch{Properties: map[string]any{"identifier": nil}},
			check: func(t *testing.T, got index.Entry) {
				if _, ok := got.Properties["identifier"]; ok {
					t.Fatal("identifier не удалён")
				}
			},
			wantChange: true,
		},
		{
			name: "вложенные объекты сливаются",
			patch: Patch{Properties: map[string]any{"nested": map[string]any{
				"drop": nil,
				"n":    float64(2),
				"new":  "value",
			}}},
			check: func(t *testing.T, got index.Entry) {
				want := map[string]any{"keep": "yes", "n": float64(2), "new": "value"}
				if !reflect.DeepEqual(got.Properties["nested"], want) {
					t.Fatalf("nested = %#v; ожидалось %#v", got.Properties["nested"], want)
				}
			},
			wantChange: true,
		},
		{
			name:  "массивы заменяются",
			patch: Patch{Properties: map[string]any{"list": []any{"new"}}},
			check: func(t *testing.T, got index.Entry) {
				if !reflect.DeepEqual(got.Properties["list"], []any{"new"}) {
					t.Fatalf("list = %#v", got.Properties["list"])
				}
			},
			wantChange: true,
		},
		{
			name:  "null вложенного объекта удаляет его",
			patch: Patch{Properties: map[string]any{"nested": nil}},
			check: func(t *testing.T, got index.Entry) {
				if _, ok := got.Properties["nested"]; ok {
					t.Fatal("nested не удалён")
				}
			},
			wantChange: true,
		},
		{
			name:  "повторы папок удаляются с порядком первого вхождения",
			patch: Patch{Folders: foldersPointer("b", "a", "b", "c", "a")},
			check: func(t *testing.T, got index.Entry) {
				if !reflect.DeepEqual(got.Folders, []string{"b", "a", "c"}) {
					t.Fatalf("folders = %#v", got.Folders)
				}
			},
			wantChange: true,
		},
		{
			name:  "пустой список папок снимает членство",
			patch: Patch{Folders: foldersPointer()},
			check: func(t *testing.T, got index.Entry) {
				if len(got.Folders) != 0 {
					t.Fatalf("folders = %#v", got.Folders)
				}
			},
			wantChange: true,
		},
		{
			name:  "новое имя",
			patch: Patch{Name: stringPointer("Новый вход")},
			check: func(t *testing.T, got index.Entry) {
				if got.Name != "Новый вход" {
					t.Fatalf("name = %q", got.Name)
				}
			},
			wantChange: true,
		},
		{
			name:  "пароль ставится только в secrets",
			patch: Patch{PasswordSet: true, Password: stringPointer("s3cret")},
			check: func(t *testing.T, got index.Entry) {
				if !got.Secrets["password"] {
					t.Fatal("secrets.password не установлен")
				}
				if _, ok := got.Properties["password"]; ok {
					t.Fatal("пароль попал в properties")
				}
			},
			wantChange: true,
		},
		{
			name:  "null снимает пароль",
			patch: Patch{PasswordSet: true},
			check: func(t *testing.T, got index.Entry) {
				if got.Secrets["password"] {
					t.Fatal("secrets.password не снят")
				}
				if !got.Secrets["other"] {
					t.Fatal("чужой секрет потерян")
				}
			},
			wantChange: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, changed := Merge(baseEntry(), tt.patch)
			if changed != tt.wantChange {
				t.Fatalf("changed = %v; ожидалось %v", changed, tt.wantChange)
			}
			tt.check(t, got)
		})
	}
}

func TestMergeRecursesIntoNestedObjects(t *testing.T) {
	entry := baseEntry()
	entry.Properties["nested"].(map[string]any)["inner"] = map[string]any{"keep": true, "drop": 1}
	got, changed := Merge(entry, Patch{Properties: map[string]any{
		"nested": map[string]any{"inner": map[string]any{"drop": nil, "new": 2}},
	}})
	if !changed {
		t.Fatal("глубокая правка не отмечена изменением")
	}
	want := map[string]any{"keep": true, "new": 2}
	inner := got.Properties["nested"].(map[string]any)["inner"]
	if !reflect.DeepEqual(inner, want) {
		t.Fatalf("inner = %#v; ожидалось %#v", inner, want)
	}
}

func TestMergeNoOp(t *testing.T) {
	tests := []struct {
		name  string
		patch Patch
	}{
		{name: "пустая правка", patch: Patch{}},
		{name: "то же имя", patch: Patch{Name: stringPointer("Вход")}},
		{name: "null отсутствующего свойства", patch: Patch{Properties: map[string]any{"missing": nil}}},
		{name: "те же папки после dedupe", patch: Patch{Folders: foldersPointer("old", "old")}},
		{name: "тот же вложенный объект", patch: Patch{Properties: map[string]any{"nested": map[string]any{"n": float64(1)}}}},
		{name: "тот же массив", patch: Patch{Properties: map[string]any{"list": []any{"old", float64(2)}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := baseEntry()
			got, changed := Merge(before, tt.patch)
			if changed {
				t.Fatalf("changed = true; итог = %#v", got)
			}
			if !reflect.DeepEqual(got, before) {
				t.Fatalf("no-op изменил запись:\nдо %#v\nпосле %#v", before, got)
			}
		})
	}
}

func TestMergeEmptyPatchPreservesEmptyFolders(t *testing.T) {
	entry := baseEntry()
	entry.Folders = []string{}
	got, changed := Merge(entry, Patch{})
	if changed || !reflect.DeepEqual(got, entry) {
		t.Fatalf("пустая правка изменила пустой срез: got %#v, changed %v", got, changed)
	}
}

func TestMergePasswordAlwaysChanged(t *testing.T) {
	entry := baseEntry()
	entry.Secrets["password"] = true
	for _, patch := range []Patch{
		{PasswordSet: true, Password: stringPointer("same-cannot-be-compared")},
		{PasswordSet: true},
	} {
		if _, changed := Merge(entry, patch); !changed {
			t.Fatalf("password в патче обязан давать changed=true: %#v", patch)
		}
	}
}

func TestMergeDoesNotMutateSource(t *testing.T) {
	before := baseEntry()
	before.Secrets["password"] = true
	want := baseEntry()
	want.Secrets["password"] = true
	patch := Patch{
		Name:    stringPointer("Другое"),
		Folders: foldersPointer("new", "new"),
		Properties: map[string]any{
			"identifier": nil,
			"nested":     map[string]any{"keep": nil, "n": float64(9)},
			"list":       []any{"replacement"},
		},
		PasswordSet: true,
	}
	got, changed := Merge(before, patch)
	if !changed {
		t.Fatal("правка должна изменить запись")
	}
	if !reflect.DeepEqual(before, want) {
		t.Fatalf("исходная запись изменена:\nполучено %#v\nожидалось %#v", before, want)
	}

	got.Folders[0] = "mutated"
	got.Archives[0] = "mutated"
	got.Properties["nested"].(map[string]any)["n"] = float64(10)
	got.Properties["list"].([]any)[0] = "mutated"
	got.Secrets["other"] = false
	if !reflect.DeepEqual(before, want) {
		t.Fatal("результат разделяет изменяемые данные с исходной записью")
	}
	if !reflect.DeepEqual(patch.Folders, foldersPointer("new", "new")) {
		t.Fatal("Merge изменил срез папок в Patch")
	}
}

func TestMergeInitializesNilMaps(t *testing.T) {
	entry := index.Entry{UID: "u"}
	got, changed := Merge(entry, Patch{
		Properties:  map[string]any{"x": "y"},
		PasswordSet: true,
		Password:    stringPointer("p"),
	})
	if !changed || got.Properties["x"] != "y" || !got.Secrets["password"] {
		t.Fatalf("Merge на пустой записи = %#v, %v", got, changed)
	}
	if entry.Properties != nil || entry.Secrets != nil {
		t.Fatal("Merge инициализировал карты исходной записи")
	}
}
