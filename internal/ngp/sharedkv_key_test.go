package ngp_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
)

// Реальный NGP с хранилищем конфигурации на Consul принимает ключ SharedKV, только если
// имя пакета roles/<префикс>/<ключ> согласовано: ключ — один сегмент без «/» вида «Тип.Номер»
// (../ngp.axxon/Primitives/CorbaHelpers/include/CorbaHelpers/ObjectName.h:263-311).
// Проверено на стенде этапа С: docs/dev-notes/работа/stand_probe_kv.out.txt, stand_probe_kv_chars.out.txt.
func TestKVKeyEncodingRoundTrip(t *testing.T) {
	keys := []string{
		"ops/op-1", "idem/0123456789abcdef0123456789abcdef", "history", "units/9f1c0000-0000-4000-8000-000000000001",
		"ids/camera/12", "test/stand", "a.b/c", "100%/x", `back\slash`, "k.already", "..", "/",
	}
	seen := map[string]string{}
	for _, key := range keys {
		encoded := ngp.EncodeKVKey(key)
		if strings.Contains(encoded, "/") || strings.Contains(encoded, `\`) {
			t.Errorf("EncodeKVKey(%q) = %q: «/» и «\\» недопустимы в сегменте имени NGP", key, encoded)
		}
		typ, id, ok := strings.Cut(encoded, ".")
		if !ok || typ == "" || id == "" {
			t.Errorf("EncodeKVKey(%q) = %q: нужен вид «Тип.Номер» с непустыми частями", key, encoded)
		}
		if other, dup := seen[encoded]; dup {
			t.Errorf("EncodeKVKey(%q) = EncodeKVKey(%q) = %q", key, other, encoded)
		}
		seen[encoded] = key
		decoded, ok := ngp.DecodeKVKey(encoded)
		if !ok || decoded != key {
			t.Errorf("DecodeKVKey(%q) = %q, %v; ожидали %q", encoded, decoded, ok, key)
		}
	}
	for _, foreign := range []string{"probe.a", "AppData", "ops/op-1", "k.bad%zz"} {
		if decoded, ok := ngp.DecodeKVKey(foreign); ok {
			t.Errorf("DecodeKVKey(%q) = %q: чужой ключ должен пропускаться", foreign, decoded)
		}
	}
}

func TestKVKeysStoredInNGPForm(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	result, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "ops/op-1", Value: []byte("{}")}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Conflict || len(result.Updated) != 1 || result.Updated[0].Key != "ops/op-1" {
		t.Fatalf("KVCommit = %+v, ожидали ключ ops/op-1 в Updated", result)
	}
	request := httptest.NewRequest(http.MethodGet, "/control/kv?prefix=configurator", nil)
	recorder := httptest.NewRecorder()
	server.ControlHandler().ServeHTTP(recorder, request)
	var raw struct {
		Items []struct {
			Key string `json:"key"`
		} `json:"items"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	// Записи прав набора (засев подделки, X17) не считаем.
	raw.Items = slices.DeleteFunc(raw.Items, func(item struct {
		Key string `json:"key"`
	}) bool {
		return strings.HasPrefix(item.Key, ngp.EncodeKVKey("access/"))
	})
	if len(raw.Items) != 1 || raw.Items[0].Key != ngp.EncodeKVKey("ops/op-1") {
		t.Fatalf("ключи в NGP = %+v, ожидали %q", raw.Items, ngp.EncodeKVKey("ops/op-1"))
	}
	records, err := conn.KVGet(ctx, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	records = slices.DeleteFunc(records, func(record ngp.KVRecord) bool { return strings.HasPrefix(record.Key, "access/") })
	if len(records) != 1 || records[0].Key != "ops/op-1" {
		t.Fatalf("KVGet = %+v, ожидали раскодированный ops/op-1", records)
	}
}
