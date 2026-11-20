package httpapi

import (
	"slices"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/kinds"
)

// GET /kinds → layouts объявляет те же раскладки, что принимают GET /tree/children и GET /tree/paths:
// код не из своих layouts — 422 (контракт 0.26.0), поэтому два списка не должны расходиться.
func TestKindsLayoutsMatchTreeLayouts(t *testing.T) {
	declared := kinds.Default().Layouts()
	accepted := make([]string, 0, len(treeLayouts))
	for id := range treeLayouts {
		accepted = append(accepted, id)
	}
	slices.Sort(accepted)
	sorted := slices.Sorted(slices.Values(declared))
	if !slices.Equal(sorted, accepted) {
		t.Fatalf("GET /kinds → layouts %v, дерево принимает %v", declared, accepted)
	}
}

// Узел «Нераспределённые серверы» — группа раскладки servers: group: true, без unit и implements.
func TestUnallocNodeIsGroup(t *testing.T) {
	node := renderNode(index.Entry{UID: "unalloc:d1", Kind: "unalloc", Name: "Нераспределённые серверы"}, "d1", true)
	if node["group"] != true || node["id"] != "unalloc:d1" || node["kind"] != "unalloc" {
		t.Fatalf("узел группы = %#v", node)
	}
	for _, key := range []string{"unit", "implements"} {
		if _, ok := node[key]; ok {
			t.Errorf("у узла группы есть %s", key)
		}
	}
}

// Код группы в groupKinds совпадает с группами раскладок каталога.
func TestGroupKindsMatchCatalog(t *testing.T) {
	for _, id := range kinds.Default().LayoutGroups() {
		if !groupKinds[id] {
			t.Errorf("группа %q раскладок каталога не отмечена в groupKinds", id)
		}
	}
	if len(groupKinds) != len(kinds.Default().LayoutGroups()) {
		t.Errorf("groupKinds %v, группы каталога %v", groupKinds, kinds.Default().LayoutGroups())
	}
}
