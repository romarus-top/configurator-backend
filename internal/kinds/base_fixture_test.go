package kinds

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

// kindsBaseRevision — ревизия consolem, с которой scripts/kinds-extract.py берёт виды, профили и
// раскладки (BASE_REVISION там же). Решение П-599-3: при пине 599fce7 каталог — срез 5c3d80f плюс
// поля NEW_FIELDS из набора пина (docs/plans/пины-599fce7-034b26a545.md, раздел 3); при пине c7fa9de
// срез тот же — решение Р-1 (docs/plans/пин-c7fa9de-доводка.md, раздел 10).
const kindsBaseRevision = "5c3d80f"

// baseFixtureData читает набор one-domain базовой ревизии из ../consolem через git show.
func baseFixtureData(t *testing.T) []byte {
	t.Helper()
	const consolem = "../../../consolem"
	if _, err := os.Stat(consolem); errors.Is(err, os.ErrNotExist) {
		t.Skipf("consolem недоступен: %v", err)
	}
	data, err := exec.Command("git", "-C", consolem, "show", kindsBaseRevision+":api/fixtures/one-domain.json").Output()
	if err != nil {
		t.Fatalf("git show %s набора consolem: %v", kindsBaseRevision, err)
	}
	return data
}

// TestNewFieldsFromPinFixture: поля NEW_FIELDS генератора совпадают с набором пина
// (tests/fakengp/data/one-domain.json — снимок scripts/snapshot.sh).
func TestNewFieldsFromPinFixture(t *testing.T) {
	newFields := []struct{ kind, field string }{
		{"domain", "nameSchema"},   // ../consolem/tests/api-domains.js:69-75
		{"folder", "capabilities"}, // план 1.3б: move, ../consolem/tests/api-domains.js:348
	}
	pinData, err := os.ReadFile("../../tests/fakengp/data/one-domain.json")
	if err != nil {
		t.Fatalf("прочитать набор пина: %v", err)
	}
	var pin struct {
		Kinds []map[string]json.RawMessage `json:"kinds"`
	}
	if err := json.Unmarshal(pinData, &pin); err != nil {
		t.Fatalf("разобрать набор пина: %v", err)
	}
	catalogData, err := os.ReadFile("data/kinds.json")
	if err != nil {
		t.Fatalf("прочитать kinds.json: %v", err)
	}
	var catalog struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(catalogData, &catalog); err != nil {
		t.Fatalf("разобрать kinds.json: %v", err)
	}
	find := func(items []map[string]json.RawMessage, kind string) map[string]json.RawMessage {
		for _, item := range items {
			var code string
			_ = json.Unmarshal(item["kind"], &code)
			if code == kind {
				return item
			}
		}
		t.Fatalf("вида %q нет", kind)
		return nil
	}
	// NEW_PROPERTIES: свойство схемы — как в наборе пина (план 1.3б, раздел 2.3).
	newProperties := []struct{ kind, name string }{{"volume", "writeStopped"}}
	for _, np := range newProperties {
		var pinSchema, gotSchema struct {
			Properties map[string]any `json:"properties"`
		}
		_ = json.Unmarshal(find(pin.Kinds, np.kind)["schema"], &pinSchema)
		_ = json.Unmarshal(find(catalog.Items, np.kind)["schema"], &gotSchema)
		want, ok := pinSchema.Properties[np.name]
		if !ok {
			t.Fatalf("в наборе пина у %s нет свойства %s", np.kind, np.name)
		}
		if !reflect.DeepEqual(gotSchema.Properties[np.name], want) {
			t.Errorf("%s.schema.properties.%s = %v; ожидалось %v", np.kind, np.name, gotSchema.Properties[np.name], want)
		}
	}
	// NEW_EVENTS: событие вида — как в наборе пина (план 3.3, X23).
	for key := range newEvents {
		kind, id, _ := strings.Cut(key, "/")
		var pinKind, gotKind struct {
			Events []map[string]any `json:"events"`
		}
		_ = json.Unmarshal(find(pin.Kinds, kind)["events"], &pinKind.Events)
		_ = json.Unmarshal(find(catalog.Items, kind)["events"], &gotKind.Events)
		pick := func(events []map[string]any) map[string]any {
			for _, event := range events {
				if event["id"] == id {
					return event
				}
			}
			return nil
		}
		want := pick(pinKind.Events)
		if want == nil {
			t.Fatalf("в наборе пина у %s нет события %s", kind, id)
		}
		if got := pick(gotKind.Events); !reflect.DeepEqual(got, want) {
			t.Errorf("%s.events[%s] = %v; ожидалось %v", kind, id, got, want)
		}
	}
	for _, nf := range newFields {
		var want, got any
		raw, ok := find(pin.Kinds, nf.kind)[nf.field]
		if !ok {
			t.Fatalf("в наборе пина у %s нет %s", nf.kind, nf.field)
		}
		_ = json.Unmarshal(raw, &want)
		if err := json.Unmarshal(find(catalog.Items, nf.kind)[nf.field], &got); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s.%s = %v; ожидалось %v", nf.kind, nf.field, got, want)
		}
	}
}

// TestKindsJSONIsGeneratorOutput: data/kinds.json — только вывод scripts/kinds-extract.py (план 0.11.1, Т4).
// Ручная правка файла роняет тест; отступление от набора записывается правилом генератора.
func TestKindsJSONIsGeneratorOutput(t *testing.T) {
	if _, err := os.Stat("../../../consolem"); errors.Is(err, os.ErrNotExist) {
		t.Skipf("consolem недоступен: %v", err)
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skipf("python3 недоступен: %v", err)
	}
	output := t.TempDir() + "/kinds.json"
	cmd := exec.Command(python, "scripts/kinds-extract.py", "--output", output)
	cmd.Dir = "../.."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("kinds-extract.py: %v\n%s", err, out)
	}
	want, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("прочитать вывод генератора: %v", err)
	}
	got, err := os.ReadFile("data/kinds.json")
	if err != nil {
		t.Fatalf("прочитать kinds.json: %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("data/kinds.json не равен выводу scripts/kinds-extract.py (%d и %d байт): перегенерируй файл или поправь правила генератора",
			len(got), len(want))
	}
}
