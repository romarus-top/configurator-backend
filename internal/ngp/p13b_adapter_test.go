package ngp_test

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	groupspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/groups"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/problem"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func TestChangeGroupReparentSendsParent(t *testing.T) {
	var captured *groupspb.ChangeGroupsRequest
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{}, grpc.WithChainUnaryInterceptor(
		func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			if request, ok := req.(*groupspb.ChangeGroupsRequest); ok && len(request.GetChangedGroupsInfo()) > 0 {
				captured = proto.Clone(request).(*groupspb.ChangeGroupsRequest)
			}
			return invoker(ctx, method, req, reply, cc, opts...)
		}))
	const (
		folder = "44000001-0000-4000-8000-000000000001"
		parent = "44000001-0000-4000-8000-000000000002"
	)
	if err := conn.ChangeGroups(ctx, []ngp.Group{{UID: folder, Name: "P"}, {UID: parent, Name: "T"}}, nil); err != nil {
		t.Fatal(err)
	}
	want := ngp.Group{UID: folder, Name: "Папка P", Description: "Описание P", ParentID: parent}
	if err := conn.ChangeGroup(ctx, want); err != nil {
		t.Fatalf("ChangeGroup: %v", err)
	}
	if captured == nil || len(captured.GetChangedGroupsInfo()) != 1 {
		t.Fatalf("запрос = %v", captured)
	}
	got := captured.GetChangedGroupsInfo()[0]
	if got.GetGroupId() != want.UID || got.GetParent() != parent || got.GetName() != want.Name || got.GetDescription() != want.Description {
		t.Fatalf("changed_groups_info = %v", got)
	}
}

func TestSetVolumeReadonlyFailedAsIs(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	result, err := conn.SetVolumeReadonly(ctx, adapterNode+"/MultimediaStorage.missing/ArchiveVolume.missing", true)
	if err != nil {
		t.Fatalf("failed стал ошибкой Go: %v", err)
	}
	if len(result.Failed) != 1 || result.Failed[0].Reason != "CONFIG_ERROR_UNKNOWN" || result.Failed[0].Description != "fanout request has failed" {
		t.Fatalf("failed = %+v", result.Failed)
	}
}

func TestGetSpaceNode(t *testing.T) {
	var captured *configpb.GetSpaceRequest
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{}, grpc.WithChainUnaryInterceptor(
		func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			if request, ok := req.(*configpb.GetSpaceRequest); ok {
				captured = proto.Clone(request).(*configpb.GetSpaceRequest)
			}
			return invoker(ctx, method, req, reply, cc, opts...)
		}))
	const node = "20000001-0000-4000-8000-000000000000"
	postAdapterControl(t, server, "/control/disks", `{"node":"`+node+`","path":"/mnt/adapter","capacity":9000,"free":6000}`)
	free, total, err := conn.GetSpace(ctx, node, "/mnt/adapter/nested")
	if err != nil || free != 6000 || total != 9000 {
		t.Fatalf("GetSpace = free %d total %d err %v", free, total, err)
	}
	if captured == nil || captured.GetNodeName() != node || captured.GetPath() != "/mnt/adapter/nested" {
		t.Fatalf("запрос = %v", captured)
	}

	_, _, err = conn.GetSpace(ctx, node, "/mnt/missing")
	if !errors.Is(err, ngp.ErrFSError) {
		t.Fatalf("NOT_FOUND не распознан как FSError: %v", err)
	}
	var p *problem.Problem
	if errors.As(err, &p) {
		t.Fatalf("FSError превращён в Problem: %v", err)
	}
	_, _, err = conn.GetSpace(ctx, "node-outside-domain", "/mnt/adapter")
	if errors.Is(err, ngp.ErrFSError) || !errors.As(err, &p) || p.Code != problem.CodeUpstreamUnavailable {
		t.Fatalf("ошибка gRPC не отличима от FSError: %v", err)
	}
}

func unsignedToken(t *testing.T, payload string) string {
	t.Helper()
	return base64.RawURLEncoding.EncodeToString([]byte(`{"typ":"JWT"}`)) + "." +
		base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".signature"
}

func TestTokenIssuerParsesIss(t *testing.T) {
	token := unsignedToken(t, `{"iss":"Node2","sub":"user"}`)
	node, err := ngp.TokenIssuer(token)
	if err != nil || node != "Node2" {
		t.Fatalf("TokenIssuer = %q, %v", node, err)
	}
	for _, invalid := range []string{
		"", "one.two", "one.%.two", unsignedToken(t, `{"sub":"user"}`), unsignedToken(t, `{"iss":""}`),
	} {
		if _, err := ngp.TokenIssuer(invalid); err == nil {
			t.Errorf("некорректный токен %q принят", invalid)
		}
	}
}

func TestSetVolumeReadonlyRoundTripAdapter(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	postAdapterControl(t, server, "/control/volume-remount", `{"ms":0}`)
	storageUID, _, err := conn.AddStorage(ctx, adapterNode, map[string]any{
		"color": "adapter-readonly", "display_name": "Readonly", "storage_type": "object", "day_depth": int32(30),
	})
	if err != nil {
		t.Fatal(err)
	}
	volumeUID, _, err := conn.AddVolume(ctx, storageUID, ngp.VolumeProps("object", "/mnt/adapter-readonly", 1<<30))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		result, err := conn.SetVolumeReadonly(ctx, volumeUID, want)
		if err != nil || len(result.Failed) != 0 {
			t.Fatalf("SetVolumeReadonly(%v): result=%+v err=%v", want, result, err)
		}
		states, err := conn.VolumesState(ctx, storageUID+"/MultimediaStorage", nil)
		if err != nil || len(states) != 1 {
			t.Fatalf("VolumesState = %+v, %v", states, err)
		}
		for _, state := range states {
			if state.Readonly != want || state.State != "MOUNTED" {
				t.Fatalf("state после readonly=%v: %+v", want, state)
			}
		}
	}
}
