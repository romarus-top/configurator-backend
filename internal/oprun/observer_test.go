package oprun

import (
	"context"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/oprec"
)

func TestObserverPublishesEveryStepOnceAndPayload(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-observer", 3)
	local := NewLocalOperations()
	e.runner.Publisher = NewLocalPublisher(e.publisher, local)
	if _, err := e.runner.Run(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	observer := &Observer{Sessions: e.runner.Sessions, KV: e.conn, Records: e.records, Publisher: e.publisher, Local: local}
	if err := observer.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := len(e.publisher.all()); got != 4 {
		t.Fatalf("события на своём экземпляре продублированы: %d", got)
	}

	foreignPublisher := &testPublisher{}
	foreign := &Observer{Sessions: e.runner.Sessions, KV: e.conn, Records: e.records, Publisher: foreignPublisher, Local: NewLocalOperations()}
	if err := foreign.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	messages := foreignPublisher.all()
	if len(messages) != 4 {
		t.Fatalf("на чужом экземпляре событий = %d, ожидали 3 progress и finished", len(messages))
	}
	for i := 0; i < 3; i++ {
		if messages[i]["type"] != "operation.progress" {
			t.Fatalf("событие %d: %+v", i, messages[i])
		}
		payload := messages[i]["payload"].(map[string]any)
		if payload["done"] != i+1 || payload["total"] != 3 || payload["item"].(oprec.Item).Index != i {
			t.Fatalf("payload %d: %+v", i, payload)
		}
	}
	if messages[3]["type"] != "operation.finished" {
		t.Fatalf("finished: %+v", messages[3])
	}
	if err := foreign.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := len(foreignPublisher.all()); got != 4 {
		t.Fatalf("повторный опрос дал дубли: %d", got)
	}
}

func TestObserverSkipsCancelFromWait(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-observer-cancel", 2)
	op.Items[0].State = "ok"
	op.Items[1].State = "cancel"
	op.State = "done"
	finished := e.clock.Now()
	op.FinishedAt = &finished
	op.Lease = &oprec.Lease{Owner: "instance-a", Gen: 1, Deadline: finished}
	op = e.writeOp(t, op)
	publisher := &testPublisher{}
	observer := &Observer{Sessions: e.runner.Sessions, KV: e.conn, Records: e.records, Publisher: publisher, Local: NewLocalOperations()}
	if err := observer.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	messages := publisher.all()
	if len(messages) != 2 || messages[0]["type"] != "operation.progress" || messages[1]["type"] != "operation.finished" {
		t.Fatalf("cancel из wait дал progress: %+v", messages)
	}
}
