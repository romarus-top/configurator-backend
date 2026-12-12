package ngp_test

import (
	"bytes"
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/tests/fakengp"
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
		if strings.HasPrefix(record.Key, "access/") {
			continue // записи прав набора (засев подделки, X17)
		}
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

// Consul на стенде: Commit отдаёт в Updated ревизию из запроса, снимок NGP держит её до прихода
// watch, а запись с ней тогда конфликтует (волна С2, часть 4). Адаптер дочитывает настоящую ревизию.
func TestKVCommitSettlesEchoedRevision(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{KVEchoLag: 150 * time.Millisecond})
	created, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "ver/camera", Value: []byte("one")}})
	if err != nil || created.Conflict || len(created.Updated) != 1 {
		t.Fatalf("создание = %+v, %v", created, err)
	}
	rev := created.Updated[0].Revision
	for i, value := range []string{"two", "three", "three"} {
		updated, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "ver/camera", Revision: rev, Value: []byte(value)}})
		if err != nil || updated.Conflict || len(updated.Updated) != 1 {
			t.Fatalf("запись %d = %+v, %v", i, updated, err)
		}
		if updated.Updated[0].Revision == rev {
			t.Fatalf("запись %d: Updated вернул ревизию запроса %q", i, rev)
		}
		rev = updated.Updated[0].Revision
	}
	records, err := conn.KVGet(ctx, []ngp.KVRecord{{Key: "ver/camera"}}, false)
	if err != nil || len(records) != 1 || records[0].Revision != rev || string(records[0].Value) != "three" {
		t.Fatalf("прочитано = %+v, %v; ждали ревизию %q", records, err, rev)
	}
}

// Hg: запись без изменений сохраняет ревизию — адаптер ждёт недолго и оставляет её.
func TestKVCommitNoopKeepsRevisionWithoutLongWait(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	created, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "ver/camera", Value: []byte("same")}})
	if err != nil || len(created.Updated) != 1 {
		t.Fatalf("создание = %+v, %v", created, err)
	}
	rev := created.Updated[0].Revision
	start := time.Now()
	same, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "ver/camera", Revision: rev, Value: []byte("same")}})
	if err != nil || same.Conflict {
		t.Fatalf("no-op = %+v, %v", same, err)
	}
	if got := revisionOf(same, "ver/camera", rev); got != rev {
		t.Fatalf("ревизия no-op = %q, была %q", got, rev)
	}
	if wait := time.Since(start); wait > 3*time.Second {
		t.Fatalf("no-op ждал %v", wait)
	}
}

// Н-185: ключ, записанный теми же байтами (Unchanged), адаптер не ждёт. На Hg и на подделке его
// ревизия не сменится, и ожидание до ~2 с пропало бы впустую (ПП-1 приёмки 3.4).
func TestKVCommitUnchangedSkipsSettle(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	created, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "modes", Value: []byte("same")}})
	if err != nil || len(created.Updated) != 1 {
		t.Fatalf("создание = %+v, %v", created, err)
	}
	rev := created.Updated[0].Revision
	start := time.Now()
	same, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "modes", Revision: rev, Value: []byte("same"), Unchanged: true}})
	if err != nil || same.Conflict {
		t.Fatalf("запись тех же байтов = %+v, %v", same, err)
	}
	if wait := time.Since(start); wait > 300*time.Millisecond {
		t.Fatalf("запись тех же байтов ждала %v", wait)
	}
	if got := revisionOf(same, "modes", rev); got != rev {
		t.Fatalf("ревизия = %q, была %q", got, rev)
	}
}

// Consul (эхо): у ключа Unchanged адаптер делает одно чтение без пауз и берёт новую ревизию,
// если снимок её уже знает; иначе оставляет ревизию из ответа и не ждёт.
func TestKVCommitUnchangedReadsOnceOnEcho(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{KVEchoLag: time.Hour})
	created, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "modes", Value: []byte("same")}})
	if err != nil || len(created.Updated) != 1 {
		t.Fatalf("создание = %+v, %v", created, err)
	}
	rev := created.Updated[0].Revision
	start := time.Now()
	same, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "modes", Revision: rev, Value: []byte("same"), Unchanged: true}})
	if err != nil || same.Conflict {
		t.Fatalf("запись тех же байтов = %+v, %v", same, err)
	}
	if wait := time.Since(start); wait > 300*time.Millisecond {
		t.Fatalf("запись тех же байтов при эхе ждала %v", wait)
	}
}

func revisionOf(result ngp.KVCommitResult, key, fallback string) string {
	for _, record := range result.Updated {
		if record.Key == key {
			return record.Revision
		}
	}
	return fallback
}

// Гонка снимка NGP: эхо держится до следующей записи любого ключа. Адаптер не ждёт его вечно,
// а толкает watch служебной записью и не оставляет её после себя.
func TestKVCommitPokesWhenEchoStuck(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{KVEchoLag: time.Hour, KVEchoUntilNextWrite: true})
	created, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "ver/camera", Value: []byte("one")}})
	if err != nil || len(created.Updated) != 1 {
		t.Fatalf("создание = %+v, %v", created, err)
	}
	rev := created.Updated[0].Revision
	start := time.Now()
	updated, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "ver/camera", Revision: rev, Value: []byte("two")}})
	if err != nil || updated.Conflict || revisionOf(updated, "ver/camera", rev) == rev {
		t.Fatalf("перезапись = %+v, %v", updated, err)
	}
	if wait := time.Since(start); wait > 3*time.Second {
		t.Fatalf("досчёт ждал %v", wait)
	}
	next, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "ver/camera", Revision: revisionOf(updated, "ver/camera", rev), Value: []byte("three")}})
	if err != nil || next.Conflict {
		t.Fatalf("следующая запись = %+v, %v", next, err)
	}
	all, err := conn.KVGet(ctx, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range all {
		if strings.HasPrefix(record.Key, "access/") {
			continue // записи прав набора (засев подделки, X17)
		}
		if record.Key != "ver/camera" {
			t.Fatalf("после досчёта остался ключ %q", record.Key)
		}
	}
}

// Гонка создания на Consul (Г-7): watch приносит новый ключ раньше ApplyLocalCommit, и тот
// склеивает версию из пустой ревизии запроса — Updated и снимок держат 0.0.0.0.0, а Commit с ней
// конфликтует. Адаптер дочитывает настоящую ревизию и для созданного ключа.
func TestKVCommitSettlesZeroRevisionOfCreatedKey(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{KVEchoLag: 150 * time.Millisecond, KVCreateEchoesZero: true})
	created, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "ops/a", Value: []byte("one")}})
	if err != nil || created.Conflict || len(created.Updated) != 1 {
		t.Fatalf("создание = %+v, %v", created, err)
	}
	rev := created.Updated[0].Revision
	if rev == "" || rev == "0.0.0.0.0" {
		t.Fatalf("Updated создания вернул нулевую ревизию %q", rev)
	}
	next, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "ops/a", Revision: rev, Value: []byte("two")}})
	if err != nil || next.Conflict {
		t.Fatalf("запись с ревизией создания = %+v, %v", next, err)
	}
}

// Г-7 и гонка снимка вместе: нулевое эхо созданного ключа держится до следующей записи. Адаптер
// толкает watch один раз, служебный ключ сам досчёта не ждёт и не остаётся.
func TestKVCommitPokesWhenCreateEchoStuck(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{KVEchoLag: time.Hour, KVEchoUntilNextWrite: true, KVCreateEchoesZero: true})
	start := time.Now()
	created, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "ops/a", Value: []byte("one")}})
	if err != nil || created.Conflict {
		t.Fatalf("создание = %+v, %v", created, err)
	}
	rev := revisionOf(created, "ops/a", "")
	if rev == "" || rev == "0.0.0.0.0" {
		t.Fatalf("ревизия создания = %q", rev)
	}
	if wait := time.Since(start); wait > 3*time.Second {
		t.Fatalf("досчёт ждал %v", wait)
	}
	next, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: "ops/a", Revision: rev, Value: []byte("two")}})
	if err != nil || next.Conflict {
		t.Fatalf("следующая запись = %+v, %v", next, err)
	}
	all, err := conn.KVGet(ctx, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range all {
		if strings.HasPrefix(record.Key, "access/") {
			continue // записи прав набора (засев подделки, X17)
		}
		if record.Key != "ops/a" {
			t.Fatalf("после досчёта остался ключ %q", record.Key)
		}
	}
}
