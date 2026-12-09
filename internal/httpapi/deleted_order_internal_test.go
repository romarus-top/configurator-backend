package httpapi

import (
	"slices"
	"testing"

	"configurator-backend/internal/oprec"
)

// done и failed идут в порядке строк запроса, а не «сначала каскад, потом шаги»: дочерний объект
// удалённого родителя (строка 1, каскад в Pre) — после родителя (строка 0, шаг операции)
// (../consolem/tests/api-bulk.js:28).
func TestDeletedObjectsInRowOrder(t *testing.T) {
	row := func(n int) *int { return &n }
	op := oprec.Op{
		Pre:   []oprec.Item{{Row: row(1), TargetID: "kid", Action: "cascade", State: "ok"}},
		Items: []oprec.Item{{Row: row(0), TargetID: "nvr", Action: "delete", State: "ok"}, {Row: row(2), TargetID: "vol", Action: "delete", State: "ok"}},
	}
	got := renderDeletedObjects(op)["done"].([]string)
	if !slices.Equal(got, []string{"nvr", "kid", "vol"}) {
		t.Fatalf("done = %v", got)
	}
}
