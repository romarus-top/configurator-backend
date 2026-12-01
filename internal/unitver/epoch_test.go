package unitver_test

import (
	"testing"

	"configurator-backend/internal/unitver"
)

// Запись без эпохи (только props) получает эпоху при Finish, лишь когда операция что-то записала:
// неудачная операция не меняет видимую версию объекта (api-storage.js:430), а записанные props
// становятся видны ApplyRecord (вид storage, X6).
func TestFinishAssignsEpochOnlyOnChange(t *testing.T) {
	s := unitver.New(unitver.Options{})
	const uid, owner = "u", "op/1"
	held := map[string]unitver.Record{uid: {V: unitver.FormatV, Props: map[string]any{"a": 1}, Pending: &unitver.Pending{Owner: owner}}}

	released, _, err := s.PrepareFinish(held, owner, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if v := unitver.Version(released[uid]); v != "" {
		t.Fatalf("освобождение без изменений выдало версию %q", v)
	}

	written, _, err := s.PrepareFinish(held, owner, map[string]unitver.Update{uid: {Props: map[string]any{"a": 2}, SetProps: true}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if v := unitver.Version(written[uid]); v == "" || written[uid].N != 1 {
		t.Fatalf("запись props без эпохи: версия %q, n=%d", v, written[uid].N)
	}
}
