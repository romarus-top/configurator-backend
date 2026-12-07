package ngp_test

import (
	"context"
	"testing"

	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	"configurator-backend/internal/access"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
)

func TestAccessModelEnumeratesNodesOnce(t *testing.T) {
	conn, server, ctx, _ := startSecurityAdapterFake(t, fakengp.Options{})
	idx, err := index.Build(index.Snapshot{
		Domain:  index.Domain{UID: "10000000-0000-4000-8000-000000000000", Name: "Домен"},
		Nodes:   []index.Node{{UID: "hosts/Node1", ID: "Node1", Name: "Node1", Allocated: true}},
		Devices: []index.Device{{UID: "hosts/Node1/DeviceIpint.1", NodeUID: "hosts/Node1"}},
		Cameras: []index.Camera{{AccessPoint: "camera-1", DeviceID: "hosts/Node1/DeviceIpint.1", Name: "Камера", Enabled: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	service := access.New(conn, conn, func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) })
	before := server.Calls()[domainpb.DomainManager_EnumerateNodes_FullMethodName]
	if _, err := service.Snapshot(ctx, ngp.Session{}, idx); err != nil {
		t.Fatal(err)
	}
	got := server.Calls()[domainpb.DomainManager_EnumerateNodes_FullMethodName] - before
	if got != 1 {
		t.Fatalf("EnumerateNodes за одно чтение модели = %d, ожидали 1", got)
	}
}
