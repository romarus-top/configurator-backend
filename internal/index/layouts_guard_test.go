package index

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
)

// treeLayoutsRulesSHA256 — хеш правил раскладок из internal/kinds/data/kinds.json, под которые
// написан код дерева этого пакета (tree.go: validTreeLayout, treeHiddenKinds, treeRowsAll, узел
// «Нераспределённые серверы»). Снят на пине consolem 564ba43 (план 1.3а, Р-6, решение В-71).
const treeLayoutsRulesSHA256 = "f1cf5d6b6007c791ce17fb0ab3f7ee9f97fd5830c0025b6341184a1ddd091faa"

// layoutRules — то в разделе layouts, от чего зависит дерево: id и порядок раскладок, place, hide
// и groups (подпись группы зашита в tree.go). label, hint и icon раскладки WebUI берёт из
// GET /kinds сам, дерево от них не зависит — их смена сторож не будит.
type layoutRules struct {
	ID     string          `json:"id"`
	Place  json.RawMessage `json:"place"`
	Hide   json.RawMessage `json:"hide"`
	Groups json.RawMessage `json:"groups"`
}

// TestTreeLayoutsMatchKindsJSON — сторож: GET /kinds → layouts отдаёт правила из kinds.json, а
// дерево строит код с зашитыми раскладками. При смене пина kinds.json перегенерируется, и без
// сторожа WebUI получил бы одно описание раскладок, а дерево — другое.
func TestTreeLayoutsMatchKindsJSON(t *testing.T) {
	raw, err := os.ReadFile("../kinds/data/kinds.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Layouts []layoutRules `json:"layouts"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	// Канонический вид: json.Marshal сортирует ключи объектов, поэтому формат файла не влияет.
	canon := make([]any, 0, len(doc.Layouts))
	for _, l := range doc.Layouts {
		var place, hide, groups any
		for _, f := range []struct {
			src json.RawMessage
			dst *any
		}{{l.Place, &place}, {l.Hide, &hide}, {l.Groups, &groups}} {
			if len(f.src) > 0 {
				if err := json.Unmarshal(f.src, f.dst); err != nil {
					t.Fatalf("layout %s: %v", l.ID, err)
				}
			}
		}
		canon = append(canon, map[string]any{"id": l.ID, "place": place, "hide": hide, "groups": groups})
	}
	b, err := json.Marshal(canon)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != treeLayoutsRulesSHA256 {
		t.Fatalf("правила раскладок в internal/kinds/data/kinds.json изменились — сверь код дерева "+
			"internal/index/tree.go (validTreeLayout, treeHiddenKinds, treeRowsAll) и hasChildren "+
			"internal/httpapi/tree.go с новыми place, hide и groups, затем обнови treeLayoutsRulesSHA256.\n"+
			"sha256 = %s, ожидалось %s", got, treeLayoutsRulesSHA256)
	}
}
