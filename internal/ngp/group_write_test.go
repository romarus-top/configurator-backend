package ngp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	groupspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/groups"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

const (
	adapterCameraUID = "30000013-0000-4000-8000-000000000000"
	adapterChannelID = "hosts/20000001-0000-4000-8000-000000000000/DeviceIpint.1/VideoChannel.0"
)

func addLineCross(parentUID, clientUID string) ngp.UnitAdd {
	return ngp.UnitAdd{
		ParentUID: parentUID,
		UID:       clientUID,
		Type:      "AVDetector",
		Props: map[string]any{
			"detector":     "linecross",
			"display_name": "Детектор адаптера",
			"sensitivity":  int32(12),
		},
	}
}

func TestChangeConfigAddedReturnsUID(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	result, err := conn.ChangeConfig(ctx, []ngp.UnitAdd{addLineCross(adapterChannelID, "hosts/client/AVDetector.9")}, nil, nil)
	if err != nil {
		t.Fatalf("ChangeConfig: %v", err)
	}
	if len(result.Failed) != 0 || len(result.Added) != 1 || result.Added[0].UID == "" {
		t.Fatalf("результат = %+v, ожидали один серверный uid", result)
	}
	if result.Added[0].UID == "hosts/client/AVDetector.9" {
		t.Fatal("адаптер подставил клиентский uid вместо response.added")
	}
}

func TestChangeConfigAddedNested(t *testing.T) {
	var captured *configpb.ChangeConfigRequest
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{}, grpc.WithChainUnaryInterceptor(
		func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			if change, ok := req.(*configpb.ChangeConfigRequest); ok {
				captured = proto.Clone(change).(*configpb.ChangeConfigRequest)
			}
			return invoker(ctx, method, req, reply, cc, opts...)
		}))
	_, err := conn.ChangeConfig(ctx, []ngp.UnitAdd{addLineCross(adapterChannelID, "")}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if captured == nil || len(captured.GetAdded()) != 1 || len(captured.GetChanged()) != 0 || len(captured.GetRemoved()) != 0 {
		t.Fatalf("запрос = %v", captured)
	}
	parent := captured.GetAdded()[0]
	if !captured.GetForceAddUnits() || parent.GetUid() != adapterChannelID || parent.GetType() != "VideoChannel" || len(parent.GetUnits()) != 1 {
		t.Fatalf("внешний added = %v, force=%v", parent, captured.GetForceAddUnits())
	}
	child := parent.GetUnits()[0]
	if child.GetUid() != "" || child.GetType() != "AVDetector" {
		t.Fatalf("вложенный AVDetector = %v", child)
	}
	want := &configpb.Unit{
		Type: "AVDetector",
		Properties: []*configpb.Property{
			{Id: "detector", Value: &configpb.Property_ValueString{ValueString: "linecross"}},
			{Id: "display_name", Value: &configpb.Property_ValueString{ValueString: "Детектор адаптера"}},
			{Id: "sensitivity", Value: &configpb.Property_ValueInt32{ValueInt32: 12}},
		},
	}
	if !proto.Equal(child, want) {
		t.Fatalf("вложенный объект:\n got %v\nwant %v", child, want)
	}
}

func TestChangeConfigRemoved(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	created, err := conn.ChangeConfig(ctx, []ngp.UnitAdd{addLineCross(adapterChannelID, "")}, nil, nil)
	if err != nil || len(created.Added) != 1 {
		t.Fatalf("создание: result=%+v err=%v", created, err)
	}
	removed := []ngp.UnitRemove{{UID: created.Added[0].UID, Type: "AVDetector"}}
	result, err := conn.ChangeConfig(ctx, nil, nil, removed)
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("удаление: result=%+v err=%v", result, err)
	}
	result, err = conn.ChangeConfig(ctx, nil, nil, removed)
	if err != nil || len(result.Failed) != 1 || result.Failed[0].Reason != "CONFIG_ERROR_UNKNOWN" {
		t.Fatalf("повторное удаление: result=%+v err=%v", result, err)
	}
}

func TestGroupIDs(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	ids, err := conn.GroupIDs(ctx, adapterCameraUID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 13 || !slices.Contains(ids, "40000003-0000-4000-8000-000000000000") ||
		!slices.Contains(ids, "e2f20843-7ce5-d04c-8a4f-826e8b16d39c") {
		t.Fatalf("group_ids = %v", ids)
	}
}

func TestSetMembershipAddRemove(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	const add = "40000002-0000-4000-8000-000000000000"
	const remove = "40000003-0000-4000-8000-000000000000"
	failed, err := conn.SetMembership(ctx, adapterCameraUID, []string{add}, []string{remove})
	if err != nil || failed {
		t.Fatalf("SetMembership: failed=%v err=%v", failed, err)
	}
	ids, err := conn.GroupIDs(ctx, adapterCameraUID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(ids, add) || slices.Contains(ids, remove) || !slices.Contains(ids, "40000021-0000-4000-8000-000000000000") {
		t.Fatalf("group_ids после добавления и удаления пары = %v", ids)
	}
}

func TestSetMembershipEmptyNoSend(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	server.ResetCalls()
	failed, err := conn.SetMembership(ctx, adapterCameraUID, nil, nil)
	if err != nil || failed {
		t.Fatalf("пустая разница: failed=%v err=%v", failed, err)
	}
	if calls := server.Calls()[groupspb.GroupManager_SetObjectsMembership_FullMethodName]; calls != 0 {
		t.Fatalf("пустая разница вызвала RPC %d раз", calls)
	}
}

func TestFailedReasonKeptAsIs(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	add := addLineCross(adapterChannelID, "")
	add.Props["detector"] = "unknown-factory"
	result, err := conn.ChangeConfig(ctx, []ngp.UnitAdd{add}, nil, nil)
	if err != nil {
		t.Fatalf("CONFIG_ERROR_NOT_FOUND стал ошибкой Go: %v", err)
	}
	if len(result.Failed) != 1 || result.Failed[0].Reason != "CONFIG_ERROR_NOT_FOUND" ||
		result.Failed[0].Description != "No suitable configurator found" {
		t.Fatalf("failed = %+v", result.Failed)
	}
}

func TestExpiredContextNoSend(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	server.ResetCalls()
	expired, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancel()
	_, err := conn.ChangeConfig(expired, nil, []ngp.UnitChange{{UID: adapterChannelID, Type: "VideoChannel", Props: map[string]any{"display_name": "Не отправлено"}}}, nil)
	if err == nil {
		t.Fatal("истёкший контекст не вернул ошибку")
	}
	recorder := httptest.NewRecorder()
	server.ControlHandler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/control/calls", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /control/calls: %d %s", recorder.Code, recorder.Body)
	}
	var calls map[string]int
	if err := json.Unmarshal(recorder.Body.Bytes(), &calls); err != nil {
		t.Fatal(err)
	}
	if calls[configpb.ConfigurationService_ChangeConfig_FullMethodName] != 0 {
		t.Fatalf("вызов с истёкшим контекстом дошёл до NGP: %v", calls)
	}
	_, _, err = conn.AddDevice(expired, adapterNode, map[string]any{"display_name": "Не отправлено"})
	if err == nil {
		t.Fatal("AddDevice с истёкшим контекстом не вернул ошибку")
	}
	if calls[configpb.ConfigurationService_ListUnitsStream_FullMethodName] != 0 || calls[configpb.ConfigurationService_ChangeConfig_FullMethodName] != 0 {
		t.Fatalf("AddDevice с истёкшим контекстом дошёл до NGP: %v", calls)
	}
	if err := conn.ChangeGroup(expired, ngp.Group{UID: "folder", ParentID: "parent"}); err == nil {
		t.Fatal("ChangeGroup с истёкшим контекстом не вернул ошибку")
	}
	if _, err := conn.SetVolumeReadonly(expired, "volume", true); err == nil {
		t.Fatal("SetVolumeReadonly с истёкшим контекстом не вернул ошибку")
	}
	if _, _, err := conn.GetSpace(expired, "node", "/mnt"); err == nil {
		t.Fatal("GetSpace с истёкшим контекстом не вернул ошибку")
	}
	if calls[groupspb.GroupManager_ChangeGroups_FullMethodName] != 0 || calls[configpb.ConfigurationService_ChangeConfig_FullMethodName] != 0 ||
		calls[configpb.FileSystemBrowser_GetSpace_FullMethodName] != 0 {
		t.Fatalf("новые вызовы с истёкшим контекстом дошли до NGP: %v", calls)
	}
}
