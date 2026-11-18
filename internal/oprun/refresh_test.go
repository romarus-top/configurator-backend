package oprun

import (
	"context"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
)

// Чистка удаления готовит CAS-записи по ревизиям, прочитанным в Exec. Если между Exec и Commit
// запись изменил другой писатель (наблюдатель индекса), Runner пересобирает Set через Refresh,
// а не повторяет старые ревизии до ErrConflict: удаление в NGP уже случилось (ADR-021, п. 5).
func TestCommitRefreshesStaleCleanup(t *testing.T) {
	e := newRunnerEnv(t)
	const key = "units/refresh-test"
	write := func(value string, revision string) string {
		t.Helper()
		result, err := e.conn.KVCommit(e.ctx, []ngp.KVRecord{{Key: key, Revision: revision, Value: []byte(value)}})
		if err != nil || result.Conflict || len(result.Updated) == 0 {
			t.Fatalf("KVCommit %q: %+v %v", value, result, err)
		}
		return result.Updated[0].Revision
	}
	readRevision := func(ctx context.Context) string {
		got, err := e.conn.KVGet(ctx, []ngp.KVRecord{{Key: key}}, false)
		if err != nil || len(got) != 1 {
			t.Fatalf("KVGet: %+v %v", got, err)
		}
		return got[0].Revision
	}
	first := write("before", "")
	op := e.create(t, "op-refresh-cleanup", 1)
	refreshed := 0
	e.stepper.execFn = func(ctx context.Context, _ oprec.Op, item oprec.Item, _ Prepared) StepResult {
		write("observer", first) // другой писатель меняет запись после чтения шага
		item.State = "ok"
		return StepResult{
			Item: item,
			Set:  []ngp.KVRecord{{Key: key, Revision: first, Value: []byte("cleaned")}},
			Refresh: func(ctx context.Context) ([]ngp.KVRecord, []string, error) {
				refreshed++
				return []ngp.KVRecord{{Key: key, Revision: readRevision(ctx), Value: []byte("cleaned")}}, nil, nil
			},
		}
	}
	finished, err := e.runner.Run(context.Background(), op)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if finished.Items[0].State != "ok" || refreshed != 1 {
		t.Fatalf("шаг %q, Refresh вызван %d раз", finished.Items[0].State, refreshed)
	}
	got, err := e.conn.KVGet(e.ctx, []ngp.KVRecord{{Key: key}}, false)
	if err != nil || len(got) != 1 || string(got[0].Value) != "cleaned" {
		t.Fatalf("запись после чистки: %+v %v", got, err)
	}
}
