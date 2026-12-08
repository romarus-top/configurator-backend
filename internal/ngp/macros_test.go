package ngp_test

import (
	"context"
	"errors"
	"testing"

	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/tests/fakengp"
	"google.golang.org/grpc"
)

const (
	adapterMacroID1 = "20000000-0000-4000-8000-000000000001"
	adapterMacroID2 = "20000000-0000-4000-8000-000000000002"
	adapterMacroID3 = "20000000-0000-4000-8000-000000000003"
)

func adapterMacro(id, name string) *logicpb.MacroConfig {
	return &logicpb.MacroConfig{
		Guid: id,
		Name: name,
		Mode: &logicpb.MacroMode{Type: &logicpb.MacroMode_Common{Common: &logicpb.MacroModeCommon{}}},
		Rules: map[int32]*logicpb.MacroRule{
			1: {Type: &logicpb.MacroRule_Abort{Abort: &logicpb.MacroAbortRule{}}},
		},
	}
}

func TestAdapterListMacrosPages(t *testing.T) {
	pageSizeOne := grpc.WithChainUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		if request, ok := req.(*logicpb.ListMacrosRequest); ok {
			request.PageSize = 1
		}
		return invoker(ctx, method, req, reply, cc, opts...)
	})
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{Macros: []*logicpb.MacroConfig{
		adapterMacro(adapterMacroID1, "one"), adapterMacro(adapterMacroID2, "two"), adapterMacro(adapterMacroID3, "three"),
	}}, pageSizeOne)
	macros, err := conn.ListMacros(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(macros) != 3 || macros[0].GetGuid() != adapterMacroID1 || macros[2].GetGuid() != adapterMacroID3 || len(macros[0].GetRules()) != 1 {
		t.Fatalf("ListMacros со страницами: %v", macros)
	}
}

func TestAdapterBatchGetMacrosNotFound(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{Macros: []*logicpb.MacroConfig{adapterMacro(adapterMacroID1, "found")}})
	found, notFound, err := conn.BatchGetMacros(ctx, []string{adapterMacroID1, adapterMacroID2})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].GetGuid() != adapterMacroID1 || len(notFound) != 1 || notFound[0] != adapterMacroID2 {
		t.Fatalf("BatchGetMacros: found=%v notFound=%v", found, notFound)
	}
}

func TestAdapterChangeMacros(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	added := ngp.Macro{MacroConfig: adapterMacro(adapterMacroID1, "added")}
	if err := conn.ChangeMacros(ctx, []ngp.Macro{added}, nil, nil); err != nil {
		t.Fatalf("%+v", err)
	}
	found, notFound, err := conn.BatchGetMacros(ctx, []string{adapterMacroID1})
	if err != nil || len(found) != 1 || found[0].GetName() != "added" || len(notFound) != 0 {
		t.Fatalf("после added: found=%v notFound=%v err=%v", found, notFound, err)
	}
	modified := ngp.Macro{MacroConfig: adapterMacro(adapterMacroID1, "modified")}
	if err := conn.ChangeMacros(ctx, nil, []ngp.Macro{modified}, nil); err != nil {
		t.Fatal(err)
	}
	if err := conn.ChangeMacros(ctx, nil, nil, []string{adapterMacroID1}); err != nil {
		t.Fatal(err)
	}
	found, notFound, err = conn.BatchGetMacros(ctx, []string{adapterMacroID1})
	if err != nil || len(found) != 0 || len(notFound) != 1 {
		t.Fatalf("после removed: found=%v notFound=%v err=%v", found, notFound, err)
	}
}

func TestAdapterLaunchMacro(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{Macros: []*logicpb.MacroConfig{adapterMacro(adapterMacroID1, "launch")}})
	if err := conn.LaunchMacro(ctx, adapterMacroID1); err != nil {
		t.Fatalf("%+v", err)
	}
	if got := server.Calls()[logicpb.LogicService_LaunchMacro_FullMethodName]; got != 1 {
		t.Fatalf("вызовов LaunchMacro = %d", got)
	}
	err := conn.LaunchMacro(ctx, adapterMacroID2)
	var p *problem.Problem
	if !errors.As(err, &p) || p.Status != 502 || p.Code != problem.CodeUpstreamUnavailable {
		t.Fatalf("отказ LaunchMacro через ToProblem: %v", err)
	}
}
