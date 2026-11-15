package ngp_test

import (
	"bytes"
	"context"
	"errors"
	"net"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/problem"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func TestKVCommitConflictInBody(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	result, err := conn.KVCommit(ctx, []ngp.KVRecord{{
		Key: "ver/camera", Revision: "stale", Value: []byte("value"),
	}})
	if err != nil {
		t.Fatalf("KVCommit: %v", err)
	}
	if !result.Conflict || len(result.Updated) != 0 {
		t.Fatalf("результат = %+v, ожидали Conflict без Updated", result)
	}
}

func TestKVCommitRoundTrip(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	created, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "ver/camera", Value: []byte("one")}})
	if err != nil {
		t.Fatal(err)
	}
	if created.Conflict || len(created.Updated) != 1 || created.Updated[0].Key != "ver/camera" ||
		created.Updated[0].Revision == "" || len(created.Updated[0].Value) != 0 {
		t.Fatalf("создание = %+v", created)
	}
	updated, err := conn.KVCommit(ctx, []ngp.KVRecord{{
		Key: "ver/camera", Revision: created.Updated[0].Revision, Value: []byte("two"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Conflict || len(updated.Updated) != 1 || updated.Updated[0].Revision == created.Updated[0].Revision {
		t.Fatalf("обновление = %+v", updated)
	}
	records, err := conn.KVGet(ctx, []ngp.KVRecord{{Key: "ver/camera"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || string(records[0].Value) != "two" || records[0].Revision != updated.Updated[0].Revision {
		t.Fatalf("прочитанные записи = %+v", records)
	}
}

func TestKVGetReassemblesChunks(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	value := bytes.Repeat([]byte("0123456789abcdef"), 4375)
	if len(value) != 70000 {
		t.Fatal("неверный размер тестового значения")
	}
	if _, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "ver/large", Value: value}}); err != nil {
		t.Fatal(err)
	}
	records, err := conn.KVGet(ctx, []ngp.KVRecord{{Key: "ver/large"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("записей = %d, ожидали 1", len(records))
	}
	if !bytes.Equal(records[0].Value, value) {
		t.Fatalf("собрано байт %d, ожидали %d", len(records[0].Value), len(value))
	}
}

func TestKVGetStrippedView(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	created, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "ver/camera", Value: []byte("value")}})
	if err != nil {
		t.Fatal(err)
	}
	records, err := conn.KVGet(ctx, []ngp.KVRecord{{Key: "ver/camera"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Key != "ver/camera" ||
		records[0].Revision != created.Updated[0].Revision || len(records[0].Value) != 0 {
		t.Fatalf("stripped = %+v", records)
	}
}

func TestKVGetByPrefix(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	if _, err := conn.KVCommit(ctx, []ngp.KVRecord{
		{Key: "ver/a", Value: []byte("A")},
		{Key: "ver/b", Value: []byte("B")},
	}); err != nil {
		t.Fatal(err)
	}
	records, err := conn.KVGet(ctx, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, record := range records {
		values[record.Key] = string(record.Value)
	}
	if len(values) != 2 || values["ver/a"] != "A" || values["ver/b"] != "B" {
		t.Fatalf("records = %+v", records)
	}
}

type malformedKVServer struct {
	configpb.UnimplementedSharedKVStorageServiceServer
	responses []*configpb.GetRecordsStreamResponse
	err       error
}

func (s *malformedKVServer) GetRecordsStream(_ *configpb.GetRecordsStreamRequest, stream configpb.SharedKVStorageService_GetRecordsStreamServer) error {
	for _, response := range s.responses {
		if err := stream.Send(response); err != nil {
			return err
		}
	}
	return s.err
}

func startMalformedKVAdapter(t *testing.T, server *malformedKVServer) *ngp.Conn {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	grpcServer := grpc.NewServer()
	configpb.RegisterSharedKVStorageServiceServer(grpcServer, server)
	go grpcServer.Serve(listener)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}))
	if err != nil {
		grpcServer.Stop()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn.Close()
		grpcServer.Stop()
	})
	return conn
}

func TestKVGetRejectsIncompleteOrUnorderedValue(t *testing.T) {
	info := &configpb.SharedKVRecordInfo{Key: "key", Revision: "revision"}
	tests := []struct {
		name      string
		responses []*configpb.GetRecordsStreamResponse
	}{
		{
			name: "incomplete",
			responses: []*configpb.GetRecordsStreamResponse{
				{Info: info, TotalSizeBytes: 2, ChunkIndex: 0, ChunkData: []byte("a")},
			},
		},
		{
			name: "missing chunk",
			responses: []*configpb.GetRecordsStreamResponse{
				{Info: info, TotalSizeBytes: 2, ChunkIndex: 0, ChunkData: []byte("a")},
				{Info: info, TotalSizeBytes: 2, ChunkIndex: 2, ChunkData: []byte("c")},
			},
		},
		{
			name: "starts at one",
			responses: []*configpb.GetRecordsStreamResponse{
				{Info: info, TotalSizeBytes: 1, ChunkIndex: 1, ChunkData: []byte("a")},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn := startMalformedKVAdapter(t, &malformedKVServer{responses: tt.responses})
			records, err := conn.KVGet(t.Context(), []ngp.KVRecord{{Key: "key"}}, false)
			if err == nil {
				t.Fatalf("KVGet = %+v, ожидали ошибку неполного или неупорядоченного значения", records)
			}
		})
	}
}

func TestKVGetStreamGRPCErrorBecomesProblem(t *testing.T) {
	conn := startMalformedKVAdapter(t, &malformedKVServer{err: status.Error(codes.PermissionDenied, "denied")})
	_, err := conn.KVGet(t.Context(), nil, false)
	var p *problem.Problem
	if !errors.As(err, &p) || p.Status != 403 || p.Code != problem.CodePermissionDenied {
		t.Fatalf("ошибка = %#v, ожидали Problem 403 PERMISSION_DENIED", err)
	}
}

// ADR-008, «Опрос записей»: второй вызов передаёт ключи с прежними ревизиями и получает
// только изменённые (../ngp.axxon/BL/NativeBL/SharedKVStorageService.cpp:217-232).
func TestKVGetPassesRevisionsAndSkipsUnchanged(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	created, err := conn.KVCommit(ctx, []ngp.KVRecord{
		{Key: "units/a", Value: []byte("A")},
		{Key: "units/b", Value: []byte("B")},
	})
	if err != nil {
		t.Fatal(err)
	}
	revisions := map[string]string{}
	for _, record := range created.Updated {
		revisions[record.Key] = record.Revision
	}
	records, err := conn.KVGet(ctx, []ngp.KVRecord{
		{Key: "units/a", Revision: revisions["units/a"]},
		{Key: "units/b", Revision: "stale"},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Key != "units/b" || records[0].Revision != revisions["units/b"] || len(records[0].Value) != 0 {
		t.Fatalf("records = %+v, ожидали только units/b с новой ревизией без значения", records)
	}
}
