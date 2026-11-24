package standreset

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/ngp"
)

// memKV — SharedKV в памяти с ревизиями и EConflict, как у NGP: пустая ревизия создаёт
// отсутствующую запись, иначе ревизия должна совпасть.
type memKV struct {
	records map[string]ngp.KVRecord
	rev     int
	// beforeCommit, если задан, вызывается перед каждым коммитом (гонка с другим экземпляром).
	beforeCommit func(m *memKV)
	commits      int
}

func newMemKV() *memKV { return &memKV{records: map[string]ngp.KVRecord{}} }

func (m *memKV) put(key, value string) {
	m.rev++
	m.records[key] = ngp.KVRecord{Key: key, Revision: strconv.Itoa(m.rev), Value: []byte(value)}
}

func (m *memKV) KVGet(_ context.Context, items []ngp.KVRecord, stripped bool) ([]ngp.KVRecord, error) {
	var out []ngp.KVRecord
	if len(items) == 0 {
		for _, r := range m.records {
			if stripped {
				r = ngp.KVRecord{Key: r.Key}
			}
			out = append(out, r)
		}
		return out, nil
	}
	for _, item := range items {
		if r, ok := m.records[item.Key]; ok {
			out = append(out, r)
		} else {
			out = append(out, ngp.KVRecord{Key: item.Key})
		}
	}
	return out, nil
}

func (m *memKV) KVCommitBatch(_ context.Context, set []ngp.KVRecord, remove []string) (ngp.KVCommitResult, error) {
	m.commits++
	if m.beforeCommit != nil {
		m.beforeCommit(m)
	}
	for _, r := range set {
		if cur, ok := m.records[r.Key]; ok != (r.Revision != "") || (ok && cur.Revision != r.Revision) {
			return ngp.KVCommitResult{Conflict: true}, nil
		}
	}
	for _, key := range remove {
		delete(m.records, key)
	}
	for _, r := range set {
		m.put(r.Key, string(r.Value))
	}
	return ngp.KVCommitResult{}, nil
}

func newKV(store KVStore) *KV {
	return &KV{Store: store, Do: func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }}
}

func TestKVStateWithoutRecordIsGenerationZero(t *testing.T) {
	state, err := newKV(newMemKV()).State(t.Context())
	if err != nil || state != (State{}) {
		t.Fatalf("%+v %v", state, err)
	}
}

func TestKVResetBumpsGenerationClearsKeysAndKeepsActor(t *testing.T) {
	m := newMemKV()
	m.put("ops/1", "{}")
	m.put("ids/camera/5", "{}")
	k := newKV(m)
	for i, actor := range []string{"root2", ""} {
		if err := k.Reset(t.Context(), "one-domain", nil, actor); err != nil {
			t.Fatal(err)
		}
		state, err := k.State(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if state.Generation != uint64(i+1) || state.Actor != actor {
			t.Fatalf("сброс %d: %+v", i+1, state)
		}
	}
	if len(m.records) != 1 {
		t.Fatalf("после сброса остались ключи: %v", m.records)
	}
	var value map[string]any
	if err := json.Unmarshal(m.records[StateKey].Value, &value); err != nil || value["v"] != float64(1) || value["at"] == "" {
		t.Fatalf("запись состояния: %s %v", m.records[StateKey].Value, err)
	}
}

func TestKVResetRetriesOnConflict(t *testing.T) {
	m := newMemKV()
	k := newKV(m)
	raced := false
	m.beforeCommit = func(m *memKV) {
		if !raced {
			raced = true
			m.put(StateKey, `{"v":1,"generation":7,"at":"x"}`) // другой экземпляр успел сбросить
		}
	}
	if err := k.Reset(t.Context(), "one-domain", nil, ""); err != nil {
		t.Fatal(err)
	}
	state, _ := k.State(t.Context())
	if state.Generation != 8 || m.commits != 2 {
		t.Fatalf("поколение %d, коммитов %d", state.Generation, m.commits)
	}
}

func TestKVResetRefusesUnknownFixtureAndUnappliedPatch(t *testing.T) {
	m := newMemKV()
	k := newKV(m)
	if err := k.Reset(t.Context(), "large", nil, ""); !errors.Is(err, ErrUnknownFixture) {
		t.Fatalf("large: %v", err)
	}
	for _, patch := range []string{`{"timezone":"UTC"}`, `{"units":[]}`, `{"stand":{"hiddenIds":["x"]}}`, `[1]`} {
		if err := k.Reset(t.Context(), "one-domain", json.RawMessage(patch), ""); !errors.Is(err, ErrBadPatch) {
			t.Fatalf("%s: %v", patch, err)
		}
	}
	for _, patch := range []string{`null`, `{}`, `{"devices":[]}`, `{"stand":{"sparsePages":true}}`} {
		if err := k.Reset(t.Context(), "one-domain", json.RawMessage(patch), ""); err != nil {
			t.Fatalf("%s: %v", patch, err)
		}
	}
	if m.commits != 4 {
		t.Fatalf("коммитов %d: отклонённый сброс не должен писать", m.commits)
	}
}

func TestKVStateRejectsUnknownSchema(t *testing.T) {
	m := newMemKV()
	m.put(StateKey, `{"v":2,"generation":3}`)
	if _, err := newKV(m).State(t.Context()); err == nil {
		t.Fatal("ожидали ошибку версии схемы")
	}
}
