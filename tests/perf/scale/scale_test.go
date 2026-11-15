package main

import (
	"context"
	"net"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func TestGeneratedDatasetLoadsAndBuilds(t *testing.T) {
	const cameras, nodes = 100, 5
	fixture, snapshot := generateDataset(cameras, nodes)
	store, err := fakengp.LoadFixture(fixture, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := fakengp.New(fakengp.Options{Password: "secret"})
	if err := server.Load(store); err != nil {
		t.Fatal(err)
	}
	dialBuf, stop := fakengp.ServeBufconn(server)
	defer stop()
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return dialBuf(ctx, "bufnet")
		}))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	session, err := conn.Authenticate(t.Context(), "root", "secret")
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := index.Load(ngp.WithToken(t.Context(), session.Token), conn)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Cameras) != cameras || len(loaded.Nodes) != nodes {
		t.Fatalf("снимок NGP: камер %d, узлов %d; ожидали %d и %d", len(loaded.Cameras), len(loaded.Nodes), cameras, nodes)
	}
	idx, err := index.Build(loaded)
	if err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string]int{"camera": cameras, "server": nodes} {
		got, cursor := 0, ""
		for {
			page, err := idx.List(index.Filter{Kinds: []string{kind}}, cursor, 1000)
			if err != nil {
				t.Fatal(err)
			}
			got += len(page.Items)
			if page.NextCursor == "" {
				break
			}
			cursor = page.NextCursor
		}
		if got != want {
			t.Errorf("вид %s: всего %d, ожидали %d", kind, got, want)
		}
	}
	if len(snapshot.Cameras) != cameras || len(snapshot.Nodes) != nodes {
		t.Fatalf("прямой снимок: камер %d, узлов %d", len(snapshot.Cameras), len(snapshot.Nodes))
	}
}
