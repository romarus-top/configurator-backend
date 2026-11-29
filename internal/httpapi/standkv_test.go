package httpapi

import (
	"context"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/standreset"
)

// standKV — режим стенда CONFIGURATOR_TEST_STAND=ngp поверх своего соединения с NGP,
// как у отдельного экземпляра бакенда.
func standKV(t *testing.T, f *restartableFake) (*standreset.KV, *ngp.Conn) {
	t.Helper()
	conn := f.conn(t)
	system := NewSystemLogin(conn, "root", devPassword, time.Now)
	return &standreset.KV{Store: conn, Do: SystemDo(system)}, conn
}

// С-СОСТ (план С-стенд, 6.5): сброс через экземпляр А меняет поколение, которое видит Б,
// и стирает записи бакенда в SharedKV; actAs из записи меняет учётку запросов Б.
func TestStandKVResetSeenByOtherInstance(t *testing.T) {
	f := restartableFake{passwords: map[string]string{"admin": "actas-pass-not-a-secret"}}
	f.start(t)
	a, connA := standKV(t, &f)
	b, connB := standKV(t, &f)

	ctx := t.Context()
	system := NewSystemLogin(connA, "root", devPassword, time.Now)
	if err := SystemDo(system)(ctx, func(ctx context.Context) error {
		_, err := connA.KVCommitBatch(ctx, []ngp.KVRecord{{Key: "ops/old", Value: []byte("{}")}}, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	before, err := b.State(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Reset(ctx, "one-domain", nil, "admin"); err != nil {
		t.Fatal(err)
	}
	after, err := b.State(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Generation != before.Generation+1 || after.Actor != "admin" {
		t.Fatalf("Б видит %+v после %+v", after, before)
	}

	var left []ngp.KVRecord
	if err := SystemDo(system)(ctx, func(ctx context.Context) error {
		left, err = connA.KVGet(ctx, nil, true)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || left[0].Key != standreset.StateKey {
		t.Fatalf("после сброса в SharedKV: %+v", left)
	}

	d := NewStandDevLogin(connB, "root", devPassword, ActAsPasswords{Default: "actas-pass-not-a-secret"}, time.Now, b)
	if err := d.Do(ctx, func(_ context.Context, s ngp.Session) error {
		if s.Login != "admin" {
			t.Errorf("Login = %q, ожидали admin", s.Login)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
