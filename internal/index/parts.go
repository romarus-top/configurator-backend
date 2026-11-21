package index

import (
	"iter"

	"github.com/google/btree"
)

// partCount — число частей больших карт индекса (план «Большой домен», раздел 3.1). Правка копирует
// только затронутые части, остальные новый индекс делит со старым.
const partCount = 256

// partMap — карта по строковому ключу из partCount частей с копированием при записи.
// Готовая карта неизменяема: правки идут через edit, который копирует часть при первой записи в неё.
type partMap[V any] struct {
	parts *[partCount]map[string]V
	n     int
}

func newPartMap[V any]() partMap[V] {
	return partMap[V]{parts: new([partCount]map[string]V)}
}

// newPartMapSized — пустая карта с местом под size ключей.
func newPartMapSized[V any](size int) partMap[V] {
	m := newPartMap[V]()
	perPart := size/partCount + size/(partCount*8) + 1
	for n := range m.parts {
		m.parts[n] = make(map[string]V, perPart)
	}
	return m
}

// partOf — FNV-1a ключа по модулю partCount.
func partOf(key string) int {
	hash := uint32(2166136261)
	for n := 0; n < len(key); n++ {
		hash ^= uint32(key[n])
		hash *= 16777619
	}
	return int(hash % partCount)
}

func (m partMap[V]) get(key string) (V, bool) {
	var zero V
	if m.parts == nil {
		return zero, false
	}
	part := m.parts[partOf(key)]
	if part == nil {
		return zero, false
	}
	value, ok := part[key]
	return value, ok
}

func (m partMap[V]) len() int {
	return m.n
}

// all обходит карту в произвольном порядке.
func (m partMap[V]) all() iter.Seq2[string, V] {
	return func(yield func(string, V) bool) {
		if m.parts == nil {
			return
		}
		for _, part := range m.parts {
			for key, value := range part {
				if !yield(key, value) {
					return
				}
			}
		}
	}
}

// put пишет на месте: только пока карта строится и никому не отдана.
func (m *partMap[V]) put(key string, value V) {
	if m.parts == nil {
		m.parts = new([partCount]map[string]V)
	}
	n := partOf(key)
	if m.parts[n] == nil {
		m.parts[n] = make(map[string]V)
	}
	if _, exists := m.parts[n][key]; !exists {
		m.n++
	}
	m.parts[n][key] = value
}

// partEdit — правка готовой карты: части копируются при первой записи, источник не меняется.
type partEdit[V any] struct {
	m      partMap[V]
	copied [partCount]bool
}

func (m partMap[V]) edit() *partEdit[V] {
	cloned := new([partCount]map[string]V)
	if m.parts != nil {
		*cloned = *m.parts
	}
	return &partEdit[V]{m: partMap[V]{parts: cloned, n: m.n}}
}

func (e *partEdit[V]) get(key string) (V, bool) {
	return e.m.get(key)
}

func (e *partEdit[V]) put(key string, value V) {
	n := partOf(key)
	if !e.copied[n] {
		source := e.m.parts[n]
		part := make(map[string]V, len(source)+1)
		for k, v := range source {
			part[k] = v
		}
		e.m.parts[n] = part
		e.copied[n] = true
	}
	if _, exists := e.m.parts[n][key]; !exists {
		e.m.n++
	}
	e.m.parts[n][key] = value
}

func (e *partEdit[V]) delete(key string) {
	n := partOf(key)
	source := e.m.parts[n]
	if _, exists := source[key]; !exists {
		return
	}
	if !e.copied[n] {
		part := make(map[string]V, len(source))
		for k, v := range source {
			part[k] = v
		}
		e.m.parts[n] = part
		e.copied[n] = true
	}
	delete(e.m.parts[n], key)
	e.m.n--
}

func (e *partEdit[V]) done() partMap[V] {
	return e.m
}

// entryTree — упорядоченный набор записей; Clone за O(1), запись копирует путь от корня до листа.
type entryTree = btree.BTreeG[*Entry]

const entryTreeDegree = 32

func newTraversalTree() *entryTree {
	return btree.NewG(entryTreeDegree, traversalLessPtr)
}

func newUIDTree() *entryTree {
	return btree.NewG(entryTreeDegree, func(a, b *Entry) bool { return a.UID < b.UID })
}

// treeEntries — записи дерева по порядку.
func treeEntries(tree *entryTree) []*Entry {
	if tree == nil {
		return nil
	}
	entries := make([]*Entry, 0, tree.Len())
	tree.Ascend(func(entry *Entry) bool {
		entries = append(entries, entry)
		return true
	})
	return entries
}
