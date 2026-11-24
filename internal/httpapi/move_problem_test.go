package httpapi

import (
	"errors"
	"net/http"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/oprec"
	"github.com/romarus-top/configurator-backend/internal/problem"
)

// Г-10: отказ исключить свой узел NGP — 409 SELF_LOCKOUT, как защита от самоблокировки у учёток.
func TestItemProblemSelfLockoutIs409(t *testing.T) {
	code := "SELF_LOCKOUT"
	err := itemProblem(oprec.Item{Code: &code, Params: map[string]any{"node": "Node1"}})
	var p *problem.Problem
	if !errors.As(err, &p) || p.Status != http.StatusConflict || p.Code != code {
		t.Fatalf("itemProblem = %#v", err)
	}
}
