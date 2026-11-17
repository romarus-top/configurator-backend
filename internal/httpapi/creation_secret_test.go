package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func TestCreateCameraPasswordNotStoredInOperation(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	properties := map[string]any{
		"vendor": "ACME", "model": "Camera1", "identifier": "",
		"ip": "192.0.2.201", "port": 80, "enabled": true,
		"login": "operator", "password": "camera-secret",
	}
	secretReq := rawJSONTest(t, map[string]any{"kind": "camera", "properties": properties})
	delete(properties, "password")
	item := oprec.Item{Index: 0, TargetID: "20000001-0000-4000-8000-000000000000", Action: "createUnit", State: "wait",
		Req: rawJSONTest(t, map[string]any{"kind": "camera", "properties": properties})}
	op := oprec.Op{V: 1, ID: "op-create-secret", Actor: "root", CreatedAt: time.Now(), Items: []oprec.Item{item}}
	_, created, err := e.records.Create(e.ctx, e.conn, op, oprec.Idem{Key: "idem-create-secret", BodyHash: "body"}, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	stepper := e.runner.Stepper.(*OperationStepper)
	stepper.Register(*created, idx, map[int]json.RawMessage{0: secretReq}, session)
	final, err := e.runner.Run(context.Background(), *created)
	if err != nil || final.Items[0].State != "ok" {
		t.Fatalf("create with request secret: op=%+v err=%v", final, err)
	}
	records, err := e.conn.KVGet(e.ctx, []ngp.KVRecord{{Key: oprec.OpKey(created.ID)}}, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if strings.Contains(string(record.Value), "camera-secret") {
			t.Fatalf("operation stores password: %s", record.Value)
		}
	}
}

func rawJSONTest(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
