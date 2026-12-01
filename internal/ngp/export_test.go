package ngp_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	mmexport "configurator-backend/gen/ngp/axxonsoft/bl/mmexport"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
)

func adapterExportOptions() ngp.ExportStartOptions {
	return ngp.ExportStartOptions{
		Sources: []ngp.ExportSource{{AccessPoint: exportCameraForAdapter, Storages: []string{"hosts/Node1/MultimediaStorage.AliceBlue/MultimediaStorage"}}},
		Intervals: []ngp.ExportInterval{{
			From: time.Date(2026, 11, 13, 14, 59, 0, 0, time.UTC),
			To:   time.Date(2026, 11, 13, 15, 0, 0, 0, time.UTC),
		}},
		Format: "mp4", Passcode: "not-a-real-password",
	}
}

const exportCameraForAdapter = "hosts/Node1/DeviceIpint.1/SourceEndpoint.video:0:0"

func TestExportStartBuildsArchiveRequest(t *testing.T) {
	var captured *mmexport.StartSessionRequest
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{}, grpc.WithChainUnaryInterceptor(
		func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			if request, ok := req.(*mmexport.StartSessionRequest); ok {
				captured = proto.Clone(request).(*mmexport.StartSessionRequest)
			}
			return invoker(ctx, method, req, reply, cc, opts...)
		}))
	id, err := conn.ExportStart(ctx, adapterExportOptions())
	if err != nil || !strings.HasPrefix(id, "hosts/") {
		t.Fatalf("ExportStart = %q, %v", id, err)
	}
	archive := captured.GetSessionOptions().GetArchive()
	if archive.GetStartTimestamp() != "20261113T145900.000" || archive.GetEndTimestamp() != "20261113T150000.000" || len(archive.GetTimelineMask()) != 1 {
		t.Fatalf("интервалы = %v", archive)
	}
	if len(archive.GetSources()) != 1 || archive.GetSources()[0].GetOrigin() != exportCameraForAdapter || len(archive.GetSources()[0].GetStorages()) != 1 {
		t.Fatalf("источники = %v", archive.GetSources())
	}
	stream := captured.GetSessionOptions().GetStream()
	if stream.GetFormat() != mmexport.StreamType_MP4 || len(stream.GetSettings()) != 1 || stream.GetSettings()[0].GetPassword() != "not-a-real-password" {
		t.Fatalf("формат или настройки = %v", stream)
	}
}

func TestExportStartLiveSnapshot(t *testing.T) {
	var captured *mmexport.StartSessionRequest
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{}, grpc.WithChainUnaryInterceptor(
		func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			if request, ok := req.(*mmexport.StartSessionRequest); ok {
				captured = proto.Clone(request).(*mmexport.StartSessionRequest)
			}
			return invoker(ctx, method, req, reply, cc, opts...)
		}))
	opts := adapterExportOptions()
	opts.Live = true
	opts.Intervals = nil
	opts.Format = "JPEG"
	if _, err := conn.ExportStart(ctx, opts); err != nil {
		t.Fatal(err)
	}
	options := captured.GetSessionOptions()
	if options.GetSnapshot().GetFormat() != mmexport.SnapshotType_JPEG || len(options.GetLive().GetSources()) != 1 || options.GetArchive() != nil {
		t.Fatalf("живой кадр = %v", options)
	}
}

func TestExportState(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	postAdapterControl(t, server, "/control/export-delay", `{"ms":0}`)
	id, err := conn.ExportStart(ctx, adapterExportOptions())
	if err != nil {
		t.Fatal(err)
	}
	state, err := conn.ExportState(ctx, id)
	if err != nil || state.State != "S_COMPLETED" || !state.Succeeded || len(state.Files) != 1 {
		t.Fatalf("ExportState = %+v, %v", state, err)
	}
	file := state.Files[0]
	if file.Path != "file.mp4" || file.Size == 0 || file.MIMEType != "video/mp4" || file.MinTimestamp.IsZero() || file.MaxTimestamp.IsZero() {
		t.Fatalf("файл = %+v", file)
	}
}

func TestExportStop(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	id, err := conn.ExportStart(ctx, adapterExportOptions())
	if err != nil {
		t.Fatal(err)
	}
	state, err := conn.ExportStop(ctx, id)
	if err != nil || state.State != "S_RUNNING" {
		t.Fatalf("ExportStop = %+v, %v", state, err)
	}
}

func TestExportList(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	id, err := conn.ExportStart(ctx, adapterExportOptions())
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := conn.ExportList(ctx)
	if err != nil || len(sessions) != 1 || sessions[0].ID != id {
		t.Fatalf("ExportList = %+v, %v", sessions, err)
	}
	if len(sessions[0].Options.Sources) != 1 || sessions[0].Options.Format != "MP4" || sessions[0].Options.Passcode != "" {
		t.Fatalf("настройки списка = %+v", sessions[0].Options)
	}
}

func TestExportDestroyAndRawError(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	id, err := conn.ExportStart(ctx, adapterExportOptions())
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.ExportDestroy(ctx, id); err != nil {
		t.Fatal(err)
	}
	_, err = conn.ExportState(ctx, id)
	if status.Code(err) != codes.NotFound || errors.Is(err, ngp.ErrNotSent) {
		t.Fatalf("ошибка после Destroy = %v", err)
	}
}

type countingClientStream struct {
	grpc.ClientStream
	method string
	count  *atomic.Int32
}

func (s *countingClientStream) RecvMsg(message any) error {
	if s.method == mmexport.ExportService_DownloadFile_FullMethodName {
		s.count.Add(1)
	}
	return s.ClientStream.RecvMsg(message)
}

func TestExportDownloadStreams(t *testing.T) {
	var chunks atomic.Int32
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{}, grpc.WithChainStreamInterceptor(
		func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
			stream, err := streamer(ctx, desc, cc, method, opts...)
			if err != nil {
				return nil, err
			}
			return &countingClientStream{ClientStream: stream, method: method, count: &chunks}, nil
		}))
	postAdapterControl(t, server, "/control/export-delay", `{"ms":0}`)
	id, err := conn.ExportStart(ctx, adapterExportOptions())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExportState(ctx, id); err != nil {
		t.Fatal(err)
	}
	reader, err := conn.ExportDownload(ctx, id, "file.mp4")
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var total int
	buffer := make([]byte, 1000)
	for {
		n, err := reader.Read(buffer)
		total += n
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if total != 256*1024+17 || chunks.Load() < 2 {
		t.Fatalf("прочитано %d байт, сообщений %d", total, chunks.Load())
	}
}
