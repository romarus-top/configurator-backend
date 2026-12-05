package kinds

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"
)

func TestKindsETagStable(t *testing.T) {
	first, err := Load()
	if err != nil {
		t.Fatalf("первый Load: %v", err)
	}
	second, err := Load()
	if err != nil {
		t.Fatalf("второй Load: %v", err)
	}
	if first.ETag() == "" || first.ETag() != second.ETag() {
		t.Fatalf("ETag двух загрузок = %q и %q", first.ETag(), second.ETag())
	}

	data, err := os.ReadFile("data/kinds.json")
	if err != nil {
		t.Fatal(err)
	}
	if want := testETag(data); first.ETag() != want {
		t.Errorf("ETag = %q; по байтам файла ожидалось %q", first.ETag(), want)
	}

	changed, err := Load(append(slices.Clone(data), '\n'))
	if err != nil {
		t.Fatalf("Load изменённых байтов: %v", err)
	}
	if changed.ETag() == first.ETag() {
		t.Errorf("ETag не изменился после добавления байта в файл: %q", changed.ETag())
	}

	kindBytes, ok := first.Kind("domain")
	if !ok {
		t.Fatal("вид domain не найден")
	}
	kindETag, ok := first.KindETag("domain")
	if !ok {
		t.Fatal("ETag вида domain не найден")
	}
	if want := testETag(kindBytes); kindETag != want {
		t.Errorf("KindETag(domain) = %q; по сжатым байтам ожидалось %q", kindETag, want)
	}
}

func TestCatalogListCompact(t *testing.T) {
	catalog, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	list := catalog.List()
	// Предел 0.2 (100 КиБ) поднят до 128 КиБ на этапе 2.1: десять видов, из них storage (X6) и eventsrc (X9).
	// /kinds отдаётся с ETag и 304 (TestKindsETag304), повторно клиент перечень не тянет.
	if len(list) > 128*1024 {
		t.Errorf("сжатый перечень занимает %d байт, больше 131072", len(list))
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, list); err != nil {
		t.Fatalf("сжатый перечень не разбирается: %v", err)
	}
	if !bytes.Equal(list, compact.Bytes()) {
		t.Error("List вернул байты не в сжатой форме")
	}
	var form struct {
		Items    []json.RawMessage `json:"items"`
		Profiles []json.RawMessage `json:"profiles"`
		Layouts  []json.RawMessage `json:"layouts"`
	}
	if err := json.Unmarshal(list, &form); err != nil {
		t.Fatalf("разобрать List: %v", err)
	}
	if len(form.Items) != 10 || len(form.Profiles) != 19 {
		t.Errorf("List содержит %d видов и %d профилей; ожидалось 10 и 19", len(form.Items), len(form.Profiles))
	}
	if got, want := catalog.Layouts(), []string{"folders", "servers", "archives", "detectors"}; len(form.Layouts) != 4 || !slices.Equal(got, want) {
		t.Errorf("layouts: %d в List, Layouts() = %v; ожидалось 4 и %v", len(form.Layouts), got, want)
	}
}

func TestCatalogKindAndSchema(t *testing.T) {
	catalog, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := catalog.Kind("no.such"); ok {
		t.Error("Kind(no.such) нашёл несуществующий вид")
	}
	if _, ok := catalog.KindETag("no.such"); ok {
		t.Error("KindETag(no.such) нашёл несуществующий вид")
	}
	if _, ok := catalog.Schema("no.such"); ok {
		t.Error("Schema(no.such) нашла несуществующий вид")
	}

	kindBytes, ok := catalog.Kind("camera")
	if !ok {
		t.Fatal("вид camera не найден")
	}
	var kind struct {
		Schema json.RawMessage `json:"schema"`
	}
	if err := json.Unmarshal(kindBytes, &kind); err != nil {
		t.Fatal(err)
	}
	schemaBytes, ok := catalog.Schema("camera")
	if !ok {
		t.Fatal("схема camera не найдена")
	}
	var want, got any
	if err := json.Unmarshal(kind.Schema, &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(schemaBytes, &got); err != nil {
		t.Fatal(err)
	}
	wantJSON, _ := json.Marshal(want)
	gotJSON, _ := json.Marshal(got)
	if !bytes.Equal(gotJSON, wantJSON) {
		t.Error("Schema(camera) отличается от schema в описании вида")
	}
}

func TestLoadRejectsInvalidCatalog(t *testing.T) {
	for _, data := range [][]byte{
		[]byte("{"),
		[]byte(`{}`),
		[]byte(`{"items":[],"profiles":[]}`),
		[]byte(`{"items":[{}],"profiles":[]}`),
		[]byte(`{"items":[{"kind":"a","label":"A","parents":[],"schema":{}}],"profiles":[]}`),
		[]byte(`{"items":[{"kind":"a","label":"A","parents":[],"schema":{}}],"profiles":[],"layouts":[{}]}`),
	} {
		if _, err := Load(data); err == nil {
			t.Errorf("Load(%s) вернул nil вместо ошибки", data)
		}
	}
}

func TestCatalogBytesAreIndependent(t *testing.T) {
	catalog, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	list := catalog.List()
	list[0] = '['
	kind, _ := catalog.Kind("domain")
	kind[0] = '['
	schema, _ := catalog.Schema("domain")
	schema[0] = '['

	if !json.Valid(catalog.List()) {
		t.Error("изменение результата List испортило каталог")
	}
	otherKind, _ := catalog.Kind("domain")
	if !json.Valid(otherKind) {
		t.Error("изменение результата Kind испортило каталог")
	}
	otherSchema, _ := catalog.Schema("domain")
	if !json.Valid(otherSchema) {
		t.Error("изменение результата Schema испортило каталог")
	}
}

func TestImplementsFromJSONMatchADR016(t *testing.T) {
	want := map[string][]string{
		"domain":        {"core.domain/1", "vms.discovery/1"}, // план 3.1, раздел 2.3
		"server":        {"vms.server/1"},
		"folder":        {"core.folder/1"},
		"camera":        {"vms.camera/1", "vms.live/1", "vms.ptz/1", "vms.timeline/1"},
		"stream":        {"vms.stream/1"},
		"det":           {"vms.detector/1"},
		"storage":       {"vms.edge/1"},
		"archive.local": {"vms.archive/1"},
		"volume":        {"vms.volume/1"},
	}
	for kind, profiles := range want {
		t.Run(kind, func(t *testing.T) {
			if got := Implements(kind); !slices.Equal(got, profiles) {
				t.Errorf("Implements(%q) = %v; ожидалось %v", kind, got, profiles)
			}
		})
	}
}

func testETag(data []byte) string {
	sum := sha256.Sum256(data)
	return fmt.Sprintf(`"%x"`, sum[:8])
}
