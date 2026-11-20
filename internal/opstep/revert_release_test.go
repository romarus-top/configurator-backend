package opstep_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
	"github.com/romarus-top/configurator-backend/internal/oprun"
	"github.com/romarus-top/configurator-backend/internal/unitver"
)

// Шаг отката, отказавший до вызова NGP (пароль — NOT_SUPPORTED), снимает захват своей операции
// без роста n. Иначе запись камеры остаётся с pending op/<откат>, и второй экземпляр не подставляет
// в чтение версию чужой правки (catchUp пропускает захваченную запись): DELETE с версией из GET — 412
// (нестабильная строка приёмки 1.3, ../consolem/tests/api-hardware.js:447-459).
func TestRevertRefusedStepReleasesUnit(t *testing.T) {
	for _, tc := range []struct {
		name string
		req  any
		code string
	}{
		{"password", map[string]any{"properties": map[string]any{"password": "новый"}}, "NOT_SUPPORTED"},
		{"folders", map[string]any{"folders": []string{"40000002-0000-4000-8000-000000000000"}}, "NOT_SUPPORTED"},
	} {
		for _, redo := range []bool{false, true} {
			name := tc.name + "/revert"
			if redo {
				name = tc.name + "/redo"
			}
			t.Run(name, func(t *testing.T) {
				e := newStepEnv(t)
				if _, err := e.conn.KVCommit(e.ctx, []ngp.KVRecord{{Key: unitver.Key(stepCamera), Value: rawStep(t, map[string]any{
					"v": 1, "epoch": "rel00001", "n": 2, "hashes": map[string]any{}, "writer": "other/patch",
				})}}); err != nil {
					t.Fatal(err)
				}
				recs, err := unitver.New(unitver.Options{}).ReadKeys(e.ctx, e.conn, []string{stepCamera})
				if err != nil {
					t.Fatal(err)
				}
				item := stepItem(t, "patch", tc.req)
				item.State = "wait"
				original := "op-original"
				op := oprec.Op{V: 1, ID: "op-refused-" + strings.ReplaceAll(name, "/", "-"), Actor: "root", CreatedAt: time.Now(), Items: []oprec.Item{item}}
				if redo {
					op.RedoOf = &original
				} else {
					op.RevertOf = &original
				}
				records := oprec.New()
				history, err := records.ReadHistory(e.ctx, e.conn)
				if err != nil {
					t.Fatal(err)
				}
				history.Running = op.ID
				value, err := json.Marshal(history)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := e.conn.KVCommit(e.ctx, []ngp.KVRecord{{Key: oprec.HistoryKey, Revision: history.Revision, Value: value}}); err != nil {
					t.Fatal(err)
				}
				_, created, err := records.Create(e.ctx, e.conn, op, oprec.Idem{Key: "idem-" + op.ID, BodyHash: "body"}, recs, "instance-refused")
				if err != nil {
					t.Fatal(err)
				}
				runner := &oprun.Runner{
					Instance: "instance-refused", Sessions: stepSessions{ctx: e.ctx}, KV: e.conn, Conn: e.conn,
					Records: records, Stepper: e.stepper(80 * time.Millisecond),
					Options: oprun.Options{Lease: 2 * time.Second, Renew: 20 * time.Millisecond, Skew: 50 * time.Millisecond, Call: 500 * time.Millisecond, Resolve: 80 * time.Millisecond},
				}
				final, err := runner.Run(context.Background(), *created)
				if err != nil {
					t.Fatalf("Runner.Run: %v", err)
				}
				if got := final.Items[0]; got.State != "fail" || got.Code == nil || *got.Code != tc.code {
					t.Fatalf("шаг = %+v, ждали fail %s", got, tc.code)
				}
				after, err := unitver.New(unitver.Options{}).ReadKeys(e.ctx, e.conn, []string{stepCamera})
				if err != nil {
					t.Fatal(err)
				}
				rec := after[stepCamera]
				if rec.Pending != nil {
					t.Fatalf("захват %q не снят после отказа шага", rec.Pending.Owner)
				}
				if got := unitver.Version(rec); got != "rel00001.2" {
					t.Fatalf("версия после отказа = %q, ждали rel00001.2", got)
				}
			})
		}
	}
}
