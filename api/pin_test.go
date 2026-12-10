package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const wantOpenAPISHA = "1dbdbb47a8ecefaad1119f82a05f219245ad3ec5992476263bb1105edb8373a0"

func sum(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func readPin(t *testing.T, path string) map[string]string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(l, "="); ok {
			m[k] = v
		}
	}
	return m
}

func TestOpenAPISnapshotMatchesPin(t *testing.T) {
	pin := readPin(t, "PIN")
	got := sum(t, "openapi.json")
	if got != pin["openapi_sha256"] || got != wantOpenAPISHA {
		t.Fatalf("sha256 openapi.json = %s, PIN = %s", got, pin["openapi_sha256"])
	}
	var doc struct {
		Info struct{ Version string } `json:"info"`
		// Ключи пути вне методов (x-layer с 0.24.0) — строки, поэтому операции разбираются по методам ниже
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Info.Version != "0.75.0" {
		t.Fatalf("info.version = %q", doc.Info.Version)
	}
	methods := map[string]bool{"get": true, "put": true, "post": true, "delete": true, "patch": true, "head": true, "options": true}
	support, other := 0, 0
	for _, item := range doc.Paths {
		for m, raw := range item {
			if !methods[m] {
				continue
			}
			var op struct {
				Tags []string `json:"tags"`
			}
			if err := json.Unmarshal(raw, &op); err != nil {
				t.Fatal(err)
			}
			ts := false
			for _, tag := range op.Tags {
				if tag == "test-support" {
					ts = true
				}
			}
			if ts {
				support++
			} else {
				other++
			}
		}
	}
	if support != 8 || other != 139 {
		t.Fatalf("операций test-support=%d (нужно 8), прочих=%d (нужно 139)", support, other)
	}
}

func TestFixtureAndReferenceMatchPin(t *testing.T) {
	pin := readPin(t, "PIN")
	if g := sum(t, "../tests/fakengp/data/one-domain.json"); g != pin["fixture_sha256"] {
		t.Fatalf("fixture sha256 = %s, PIN = %s", g, pin["fixture_sha256"])
	}
	if g := sum(t, "../internal/caps/reference.json"); g != pin["reference_sha256"] {
		t.Fatalf("reference sha256 = %s, PIN = %s", g, pin["reference_sha256"])
	}
	var set struct {
		Reference map[string]any `json:"reference"`
	}
	b, err := os.ReadFile("../tests/fakengp/data/one-domain.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &set); err != nil {
		t.Fatal(err)
	}
	var ref map[string]any
	b, err = os.ReadFile("../internal/caps/reference.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &ref); err != nil {
		t.Fatal(err)
	}
	if len(ref) == 0 || !reflect.DeepEqual(set.Reference, ref) {
		t.Fatal("reference.json не совпадает с разделом reference набора")
	}
}

func TestProtoSnapshotMatchesPin(t *testing.T) {
	root := "../proto/ngp"
	b, err := os.ReadFile(filepath.Join(root, "PIN"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if lines[0] != "commit=034b26a545" {
		t.Fatalf("первая строка PIN = %q", lines[0])
	}
	listed := map[string]bool{}
	for _, l := range lines[1:] {
		h, p, ok := strings.Cut(l, "  ")
		if !ok {
			t.Fatalf("плохая строка PIN: %q", l)
		}
		if g := sum(t, filepath.Join(root, p)); g != h {
			t.Errorf("%s: sha256 %s, PIN %s", p, g, h)
		}
		listed[p] = true
	}
	files, bl, goog := 0, 0, 0
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".proto") {
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			files++
			if !listed[rel] {
				t.Errorf("лишний файл вне PIN: %s", rel)
			}
			if strings.HasPrefix(rel, "axxonsoft/") {
				bl++
			}
			if strings.HasPrefix(rel, "google/") {
				goog++
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files != len(listed) || bl != 115 || goog != 3 {
		t.Fatalf("файлов=%d, в PIN=%d, axxonsoft=%d, google=%d", files, len(listed), bl, goog)
	}
}
