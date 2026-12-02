package exports

import "testing"

// Сброс тестового стенда очищает SharedKV: экземпляр с ключом в памяти подписывал бы ссылки, которые
// другой экземпляр не примет (сценарий A8 «ZIP с паролем»).
func TestForgetLinkKeyRereadsSharedKV(t *testing.T) {
	fixture := newExportServiceFixture()
	first, second := fixture.service("A", nil), fixture.service("B", nil)
	first.LinkKey, second.LinkKey = nil, nil
	if _, err := first.linkKey(t.Context()); err != nil {
		t.Fatal(err)
	}
	clear(fixture.kv.records)
	fresh, err := second.linkKey(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	first.ForgetLinkKey()
	key, err := first.linkKey(t.Context())
	if err != nil || string(key) != string(fresh) {
		t.Fatalf("ключ после сброса не из SharedKV: %v", err)
	}
}
