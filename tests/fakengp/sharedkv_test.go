package fakengp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

type sharedKVEnv struct {
	client configpb.SharedKVStorageServiceClient
	server *fakengp.Server
	ctx    context.Context
}

func newSharedKVEnv(t *testing.T) sharedKVEnv {
	t.Helper()
	e, s := newEnvServer(t)
	return sharedKVEnv{
		client: configpb.NewSharedKVStorageServiceClient(e.conn),
		server: s,
		ctx:    withToken(e.login(t).GetTokenValue()),
	}
}

func (e sharedKVEnv) commit(t *testing.T, req *configpb.SharedKVCommitRequest) *configpb.SharedKVCommitResponse {
	t.Helper()
	resp, err := e.client.Commit(e.ctx, req)
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	return resp
}

func (e sharedKVEnv) get(t *testing.T, req *configpb.GetRecordsStreamRequest) []*configpb.GetRecordsStreamResponse {
	t.Helper()
	stream, err := e.client.GetRecordsStream(e.ctx, req)
	if err != nil {
		t.Fatalf("GetRecordsStream: %v", err)
	}
	var result []*configpb.GetRecordsStreamResponse
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return result
		}
		if err != nil {
			t.Fatalf("GetRecordsStream.Recv: %v", err)
		}
		result = append(result, resp)
	}
}

func setRecord(key, revision, value string) *configpb.SharedKVRecord {
	return &configpb.SharedKVRecord{Key: key, Revision: revision, Value: []byte(value)}
}

func oneRecord(t *testing.T, e sharedKVEnv, prefix, key string) *configpb.GetRecordsStreamResponse {
	t.Helper()
	responses := e.get(t, &configpb.GetRecordsStreamRequest{
		Prefix: prefix,
		Items:  []*configpb.SharedKVRecordInfo{{Key: key}},
	})
	if len(responses) != 1 {
		t.Fatalf("записей %q = %d, ожидали 1: %v", key, len(responses), responses)
	}
	return responses[0]
}

func TestCommitCreatesWithEmptyAndZeroRevision(t *testing.T) {
	for _, revision := range []string{"", "0.0.0.0.0"} {
		t.Run(revision, func(t *testing.T) {
			e := newSharedKVEnv(t)
			resp := e.commit(t, &configpb.SharedKVCommitRequest{
				Prefix: "configurator",
				Set:    []*configpb.SharedKVRecord{setRecord("ver/camera", revision, "value")},
			})
			if resp.GetErrorCode() != configpb.SharedKVCommitResponse_EOK || len(resp.GetUpdated()) != 1 {
				t.Fatalf("ответ = %v, ожидали EOK и один updated", resp)
			}
			got := resp.GetUpdated()[0]
			if got.GetKey() != "ver/camera" || !regexp.MustCompile(`^[0-9a-fA-F]{40}$`).MatchString(got.GetRevision()) {
				t.Fatalf("updated = %v, ожидали ключ и Hg-ревизию из 40 hex", got)
			}
			record := oneRecord(t, e, "configurator", "ver/camera")
			if record.GetInfo().GetRevision() != got.GetRevision() || string(record.GetChunkData()) != "value" {
				t.Fatalf("запись = %v", record)
			}
		})
	}
}

func TestCommitExactRevision(t *testing.T) {
	e := newSharedKVEnv(t)
	created := e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("key", "", "old"),
	}})
	updated := e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("key", created.GetUpdated()[0].GetRevision(), "new"),
	}})
	if updated.GetErrorCode() != configpb.SharedKVCommitResponse_EOK || len(updated.GetUpdated()) != 1 {
		t.Fatalf("ответ = %v", updated)
	}
	if updated.GetUpdated()[0].GetRevision() == created.GetUpdated()[0].GetRevision() {
		t.Fatal("ревизия не изменилась после записи нового значения")
	}
	if got := string(oneRecord(t, e, "configurator", "key").GetChunkData()); got != "new" {
		t.Fatalf("значение = %q, ожидали new", got)
	}
}

func TestCommitNewKeyRejectsNonZeroRevision(t *testing.T) {
	e := newSharedKVEnv(t)
	resp := e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("new", "0123456789012345678901234567890123456789", "value"),
	}})
	if resp.GetErrorCode() != configpb.SharedKVCommitResponse_EConflict || len(resp.GetUpdated()) != 0 {
		t.Fatalf("ответ = %v, ожидали EConflict без updated", resp)
	}
	if got := e.get(t, &configpb.GetRecordsStreamRequest{Prefix: "configurator"}); len(got) != 0 {
		t.Fatalf("после конфликта появились записи: %v", got)
	}
}

func TestCommitStaleRevisionConflictInBody(t *testing.T) {
	e := newSharedKVEnv(t)
	created := e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("key", "", "old"),
	}})
	resp := e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("key", "0123456789012345678901234567890123456789", "new"),
	}})
	if resp.GetErrorCode() != configpb.SharedKVCommitResponse_EConflict || len(resp.GetUpdated()) != 0 {
		t.Fatalf("ответ = %v, ожидали EConflict без updated", resp)
	}
	record := oneRecord(t, e, "configurator", "key")
	if record.GetInfo().GetRevision() != created.GetUpdated()[0].GetRevision() || string(record.GetChunkData()) != "old" {
		t.Fatalf("конфликт изменил запись: %v", record)
	}
}

func TestCommitGroupAtomic(t *testing.T) {
	e := newSharedKVEnv(t)
	created := e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("first", "", "old"),
	}})
	resp := e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("first", "0123456789012345678901234567890123456789", "changed"),
		setRecord("second", "", "must-not-appear"),
	}})
	if resp.GetErrorCode() != configpb.SharedKVCommitResponse_EConflict {
		t.Fatalf("error_code = %v, ожидали EConflict", resp.GetErrorCode())
	}
	got := e.get(t, &configpb.GetRecordsStreamRequest{Prefix: "configurator"})
	if len(got) != 1 || got[0].GetInfo().GetKey() != "first" || string(got[0].GetChunkData()) != "old" ||
		got[0].GetInfo().GetRevision() != created.GetUpdated()[0].GetRevision() {
		t.Fatalf("группа применена частично: %v", got)
	}
}

func TestCommitDuplicateKeyConflict(t *testing.T) {
	e := newSharedKVEnv(t)
	resp := e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("same", "", "one"),
		setRecord("same", "", "two"),
	}})
	if resp.GetErrorCode() != configpb.SharedKVCommitResponse_EConflict || len(resp.GetUpdated()) != 0 {
		t.Fatalf("ответ = %v, ожидали EConflict", resp)
	}
	if got := e.get(t, &configpb.GetRecordsStreamRequest{Prefix: "configurator"}); len(got) != 0 {
		t.Fatalf("повтор ключа что-то записал: %v", got)
	}
}

func TestCommitEmptyConflict(t *testing.T) {
	e := newSharedKVEnv(t)
	resp := e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator"})
	if resp.GetErrorCode() != configpb.SharedKVCommitResponse_EConflict || len(resp.GetUpdated()) != 0 {
		t.Fatalf("ответ = %v, ожидали EConflict", resp)
	}
}

func TestRemovedIgnoresRevision(t *testing.T) {
	e := newSharedKVEnv(t)
	e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("key", "", "value"),
	}})
	resp := e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Removed: []*configpb.SharedKVRecordInfo{
		{Key: "key", Revision: "any-stale-revision"},
	}})
	if resp.GetErrorCode() != configpb.SharedKVCommitResponse_EOK {
		t.Fatalf("ответ = %v, ожидали EOK", resp)
	}
	if got := e.get(t, &configpb.GetRecordsStreamRequest{Prefix: "configurator"}); len(got) != 0 {
		t.Fatalf("ключ не удалён: %v", got)
	}
}

func TestCommitNoopKeepsRevision(t *testing.T) {
	e := newSharedKVEnv(t)
	created := e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("key", "", "same"),
	}})
	resp := e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("key", created.GetUpdated()[0].GetRevision(), "same"),
	}})
	if resp.GetErrorCode() != configpb.SharedKVCommitResponse_EOK || len(resp.GetUpdated()) != 0 {
		t.Fatalf("ответ = %v, ожидали EOK без updated при no-op", resp)
	}
	if got := oneRecord(t, e, "configurator", "key").GetInfo().GetRevision(); got != created.GetUpdated()[0].GetRevision() {
		t.Fatalf("ревизия no-op = %q, была %q", got, created.GetUpdated()[0].GetRevision())
	}
}

func TestGetRecordsStreamByPrefix(t *testing.T) {
	e := newSharedKVEnv(t)
	e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("ver/a", "", "A"),
		setRecord("ver/b", "", "B"),
		setRecord("pending/a", "", "P"),
	}})
	e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "other", Set: []*configpb.SharedKVRecord{
		setRecord("ver/c", "", "C"),
	}})
	got := e.get(t, &configpb.GetRecordsStreamRequest{Prefix: "configurator", ChunkSizeKb: 1})
	values := map[string]string{}
	for _, record := range got {
		values[record.GetInfo().GetKey()] = string(record.GetChunkData())
		if record.GetInfo().GetRevision() == "" {
			t.Fatalf("у полной записи нет ревизии: %v", record)
		}
	}
	want := map[string]string{"ver/a": "A", "ver/b": "B", "pending/a": "P"}
	if len(values) != len(want) {
		t.Fatalf("записи = %v, ожидали %v", values, want)
	}
	for key, value := range want {
		if values[key] != value {
			t.Errorf("%s = %q, ожидали %q", key, values[key], value)
		}
	}
	if e.server.Calls()[configpb.SharedKVStorageService_GetRecordsStream_FullMethodName] != 1 {
		t.Fatalf("счётчики RPC = %v", e.server.Calls())
	}
}

func TestGetRecordsStreamByItems(t *testing.T) {
	e := newSharedKVEnv(t)
	created := e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("a", "", "A"),
		setRecord("b", "", "B"),
		setRecord("c", "", "C"),
	}})
	got := e.get(t, &configpb.GetRecordsStreamRequest{Prefix: "configurator", Items: []*configpb.SharedKVRecordInfo{
		{Key: "b"},
		{Key: "a", Revision: created.GetUpdated()[0].GetRevision()},
	}})
	if len(got) != 1 || got[0].GetInfo().GetKey() != "b" || string(got[0].GetChunkData()) != "B" {
		t.Fatalf("items с учётом ревизий = %v, ожидали только b", got)
	}
}

func TestGetRecordsStreamMissingItem(t *testing.T) {
	e := newSharedKVEnv(t)
	got := e.get(t, &configpb.GetRecordsStreamRequest{
		Prefix: "configurator",
		Items:  []*configpb.SharedKVRecordInfo{{Key: "missing"}},
	})
	if len(got) != 1 || got[0].GetInfo().GetKey() != "missing" || got[0].GetInfo().GetRevision() != "" ||
		got[0].GetTotalSizeBytes() != 0 || len(got[0].GetChunkData()) != 0 {
		t.Fatalf("отсутствующий items-ключ = %v, ожидали пустую запись с ключом", got)
	}
}

func TestGetRecordsStreamChunks(t *testing.T) {
	e := newSharedKVEnv(t)
	value := strings.Repeat("x", 2500)
	e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("large", "", value),
	}})
	got := e.get(t, &configpb.GetRecordsStreamRequest{Prefix: "configurator", ChunkSizeKb: 1})
	if len(got) != 3 {
		t.Fatalf("порций = %d, ожидали 3", len(got))
	}
	var assembled []byte
	for i, record := range got {
		if record.GetInfo().GetKey() != "large" || record.GetChunkIndex() != uint64(i) || record.GetTotalSizeBytes() != 2500 {
			t.Errorf("порция %d: %v", i, record)
		}
		assembled = append(assembled, record.GetChunkData()...)
	}
	if !slices.Equal([]int{len(got[0].GetChunkData()), len(got[1].GetChunkData()), len(got[2].GetChunkData())}, []int{1024, 1024, 452}) {
		t.Errorf("размеры порций = %d, %d, %d", len(got[0].GetChunkData()), len(got[1].GetChunkData()), len(got[2].GetChunkData()))
	}
	if !bytes.Equal(assembled, []byte(value)) {
		t.Fatal("значение после сборки порций отличается")
	}
}

func TestGetRecordsStreamStripped(t *testing.T) {
	e := newSharedKVEnv(t)
	created := e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("key", "", "secret-value"),
	}})
	byPrefix := oneRecordStripped(t, e, nil)
	if byPrefix.GetInfo().GetKey() != "key" || byPrefix.GetInfo().GetRevision() != "" ||
		byPrefix.GetTotalSizeBytes() != 0 || len(byPrefix.GetChunkData()) != 0 {
		t.Fatalf("stripped по префиксу = %v, ожидали только ключ", byPrefix)
	}
	byItems := oneRecordStripped(t, e, []*configpb.SharedKVRecordInfo{{Key: "key"}})
	if byItems.GetInfo().GetRevision() != created.GetUpdated()[0].GetRevision() ||
		byItems.GetTotalSizeBytes() != 0 || len(byItems.GetChunkData()) != 0 {
		t.Fatalf("stripped по items = %v, ожидали ключ и ревизию без значения", byItems)
	}
}

func oneRecordStripped(t *testing.T, e sharedKVEnv, items []*configpb.SharedKVRecordInfo) *configpb.GetRecordsStreamResponse {
	t.Helper()
	got := e.get(t, &configpb.GetRecordsStreamRequest{
		Prefix: "configurator",
		View:   configpb.ESharedKVRecordView_ESHKV_STRIPPED,
		Items:  items,
	})
	if len(got) != 1 {
		t.Fatalf("stripped записей = %d, ожидали 1: %v", len(got), got)
	}
	return got[0]
}

func TestControlKVResetAndDelete(t *testing.T) {
	e := newSharedKVEnv(t)
	created := e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("ver/a", "", "value"),
	}})
	h := e.server.ControlHandler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/kv?prefix=configurator", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /control/kv: %d %s", rec.Code, rec.Body)
	}
	var listing struct {
		Items []struct {
			Key      string `json:"key"`
			Revision string `json:"revision"`
			Value    []byte `json:"value"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listing); err != nil {
		t.Fatal(err)
	}
	if len(listing.Items) != 1 || listing.Items[0].Key != "ver/a" ||
		listing.Items[0].Revision != created.GetUpdated()[0].GetRevision() || string(listing.Items[0].Value) != "value" {
		t.Fatalf("листинг = %+v", listing.Items)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/kv/delete", strings.NewReader(`{"key":"ver/a"}`)))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE: %d %s", rec.Code, rec.Body)
	}
	if got := e.get(t, &configpb.GetRecordsStreamRequest{Prefix: "configurator"}); len(got) != 0 {
		t.Fatalf("после удаления остались записи: %v", got)
	}

	e.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("ver/b", "", "value"),
	}})
	if rec := postControl(t, h, `{"fixture":"one-domain"}`); rec.Code != http.StatusOK {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	if got := e.get(t, &configpb.GetRecordsStreamRequest{Prefix: "configurator"}); len(got) != 0 {
		t.Fatalf("reset не очистил SharedKV: %v", got)
	}
}

func TestSharedKVOfflineControl(t *testing.T) {
	e := newSharedKVEnv(t)
	h := e.server.ControlHandler()
	if rec := postControlPath(t, h, "/control/kv/offline", `{"offline":true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("kv offline on: %d %s", rec.Code, rec.Body)
	}
	_, err := e.client.Commit(e.ctx, &configpb.SharedKVCommitRequest{Prefix: "configurator"})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("Commit при offline: %v, want Unavailable", err)
	}
	stream, err := e.client.GetRecordsStream(e.ctx, &configpb.GetRecordsStreamRequest{Prefix: "configurator"})
	if err == nil {
		_, err = stream.Recv()
	}
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("GetRecordsStream при offline: %v, want Unavailable", err)
	}
	if rec := postControlPath(t, h, "/control/kv/offline", `{"offline":false}`); rec.Code != http.StatusNoContent {
		t.Fatalf("kv offline off: %d %s", rec.Code, rec.Body)
	}
	if got := e.get(t, &configpb.GetRecordsStreamRequest{Prefix: "configurator"}); len(got) != 0 {
		t.Fatalf("после восстановления: %v", got)
	}
}
