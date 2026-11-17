package unitid_test

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"strconv"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/unitid"
)

type memoryKV struct {
	records       map[string]ngp.KVRecord
	revision      int
	strippedCalls []bool
}

func newMemoryKV() *memoryKV { return &memoryKV{records: make(map[string]ngp.KVRecord)} }

func (m *memoryKV) KVGet(ctx context.Context, items []ngp.KVRecord, stripped bool) ([]ngp.KVRecord, error) {
	m.strippedCalls = append(m.strippedCalls, stripped)
	if items == nil {
		keys := make([]string, 0, len(m.records))
		for key := range m.records {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		result := make([]ngp.KVRecord, 0, len(keys))
		for _, key := range keys {
			result = append(result, m.records[key])
		}
		return result, nil
	}
	result := make([]ngp.KVRecord, 0, len(items))
	for _, item := range items {
		record, ok := m.records[item.Key]
		if !ok {
			record = ngp.KVRecord{Key: item.Key}
		}
		result = append(result, record)
	}
	return result, nil
}

func (m *memoryKV) KVCommit(ctx context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	for _, record := range set {
		current, exists := m.records[record.Key]
		if record.Revision == "" && exists && current.Revision != "" || record.Revision != "" && (!exists || current.Revision != record.Revision) {
			return ngp.KVCommitResult{Conflict: true}, nil
		}
	}
	result := ngp.KVCommitResult{Updated: make([]ngp.KVRecord, 0, len(set))}
	for _, record := range set {
		m.revision++
		record.Revision = strconv.Itoa(m.revision)
		m.records[record.Key] = record
		result.Updated = append(result.Updated, ngp.KVRecord{Key: record.Key, Revision: record.Revision})
	}
	return result, nil
}

func (m *memoryKV) KVRemove(ctx context.Context, keys []string) (ngp.KVCommitResult, error) {
	for _, key := range keys {
		delete(m.records, key)
	}
	return ngp.KVCommitResult{}, nil
}

type cameraIndex struct{ entries []index.Entry }

func (i cameraIndex) List(filter index.Filter, cursor string, limit int) (index.ListPage, error) {
	page := index.ListPage{Items: make([]index.ListItem, 0, len(i.entries))}
	for _, entry := range i.entries {
		page.Items = append(page.Items, index.ListItem{Entry: entry})
	}
	return page, nil
}

func TestReserveConflict(t *testing.T) {
	kv := newMemoryKV()
	if err := unitid.Reserve(t.Context(), kv, 8, "op/first"); err != nil {
		t.Fatal(err)
	}
	before := kv.records["ids/camera/8"]
	err := unitid.Reserve(t.Context(), kv, 8, "op/second")
	if !errors.Is(err, unitid.ErrConflict) {
		t.Fatalf("повторный Reserve: %v, ожидали ErrConflict", err)
	}
	if after := kv.records["ids/camera/8"]; !reflect.DeepEqual(after, before) {
		t.Fatalf("конфликт перезаписал резерв: %#v → %#v", before, after)
	}
}

func TestNextFreeSkipsReserved(t *testing.T) {
	kv := newMemoryKV()
	idx := cameraIndex{entries: []index.Entry{
		{UID: "a", Kind: "camera", Properties: map[string]any{"identifier": "3"}},
		{UID: "b", Kind: "camera", Properties: map[string]any{"identifier": "8"}},
		{UID: "c", Kind: "camera", Properties: map[string]any{"identifier": "канал"}},
	}}
	for _, n := range []int{9, 11} {
		if err := unitid.Reserve(t.Context(), kv, n, "op/first"); err != nil {
			t.Fatal(err)
		}
	}
	got, err := unitid.NextFree(t.Context(), idx, kv)
	if err != nil || got != 10 {
		t.Fatalf("NextFree = %d, %v; ожидали 10", got, err)
	}
	if err := unitid.Reserve(t.Context(), kv, 10, "op/first"); err != nil {
		t.Fatal(err)
	}
	got, err = unitid.NextFree(t.Context(), idx, kv)
	if err != nil || got != 12 {
		t.Fatalf("NextFree после резерва 10 = %d, %v; ожидали 12", got, err)
	}
}

func TestReleaseByOwnerOnly(t *testing.T) {
	kv := newMemoryKV()
	if err := unitid.Reserve(t.Context(), kv, 4, "op/owner"); err != nil {
		t.Fatal(err)
	}
	if err := unitid.Release(t.Context(), kv, 4, "op/other"); !errors.Is(err, unitid.ErrNotOwner) {
		t.Fatalf("Release чужим владельцем: %v, ожидали ErrNotOwner", err)
	}
	if _, exists := kv.records["ids/camera/4"]; !exists {
		t.Fatal("чужой Release удалил резерв")
	}
	if err := unitid.Release(t.Context(), kv, 4, "op/owner"); err != nil {
		t.Fatal(err)
	}
	if _, exists := kv.records["ids/camera/4"]; exists {
		t.Fatal("свой Release не удалил резерв")
	}
	if err := unitid.Release(t.Context(), kv, 4, "op/owner"); err != nil {
		t.Fatalf("повторный Release: %v", err)
	}
}

func TestNextFreeUsesOnlyNumericShort(t *testing.T) {
	kv := newMemoryKV()
	idx := cameraIndex{entries: []index.Entry{
		{UID: "a", Kind: "camera", Properties: map[string]any{"identifier": "3"}},
		{UID: "b", Kind: "camera", Properties: map[string]any{"identifier": "", "short": "12"}},
		{UID: "c", Kind: "camera", Properties: map[string]any{"identifier": "", "short": "19x"}},
	}}
	got, err := unitid.NextFree(t.Context(), idx, kv)
	if err != nil || got != 13 {
		t.Fatalf("NextFree = %d, %v; ожидали 13 по числовому short", got, err)
	}
}

func TestNextFreeUsesStrippedKeys(t *testing.T) {
	kv := newMemoryKV()
	got, err := unitid.NextFree(t.Context(), cameraIndex{}, kv)
	if err != nil || got != 1 {
		t.Fatalf("NextFree = %d, %v; ожидали 1", got, err)
	}
	if len(kv.strippedCalls) == 0 || !kv.strippedCalls[len(kv.strippedCalls)-1] {
		t.Fatalf("KVGet stripped = %v, ожидали true для списка ключей", kv.strippedCalls)
	}
}
