package oprun

import (
	"context"
	"errors"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
)

type failingSessions struct{}

func (failingSessions) Do(context.Context, func(context.Context, ngp.Session) error) error {
	return errors.New("нет сессии")
}

// Ошибка исполнения не вызывает OnDone: иначе Forget стирает секреты шага, нужные повтору из Poll.
func TestRunErrorKeepsOperationData(t *testing.T) {
	called := false
	r := &Runner{Stepper: &testStepper{}, Sessions: failingSessions{}, OnDone: func(string) { called = true }}
	if _, err := r.Run(context.Background(), oprec.Op{ID: "op-1", Actor: "root", State: "running"}); err == nil {
		t.Fatal("ожидалась ошибка сессии")
	}
	if called {
		t.Fatal("OnDone вызван после ошибки")
	}
}
