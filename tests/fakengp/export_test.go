package fakengp_test

import (
	"bytes"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	mmexport "configurator-backend/gen/ngp/axxonsoft/bl/mmexport"
	"configurator-backend/tests/fakengp"
)

const exportCamera = "hosts/Node1/DeviceIpint.1/SourceEndpoint.video:0:0"

func exportOptions(format mmexport.StreamType_EFormat, sources ...string) *mmexport.Options {
	archive := &mmexport.ArchiveMode{
		StartTimestamp: "20261113T145900.000",
		EndTimestamp:   "20261113T150000.000",
	}
	for _, source := range sources {
		archive.Sources = append(archive.Sources, &mmexport.ArchiveMode_Source{Origin: source})
	}
	return &mmexport.Options{
		Mode:       &mmexport.Options_Archive{Archive: archive},
		OutputType: &mmexport.Options_Stream{Stream: &mmexport.StreamType{Format: format}},
	}
}

func startExport(t *testing.T, e *env, options *mmexport.Options) string {
	t.Helper()
	resp, err := mmexport.NewExportServiceClient(e.conn).StartSession(withToken(e.login(t).GetTokenValue()), &mmexport.StartSessionRequest{SessionOptions: options})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	if !strings.HasPrefix(resp.GetStartedSessionId(), "hosts/") {
		t.Fatalf("id сессии = %q", resp.GetStartedSessionId())
	}
	return resp.GetStartedSessionId()
}

func exportState(t *testing.T, e *env, id string) *mmexport.State {
	t.Helper()
	resp, err := mmexport.NewExportServiceClient(e.conn).GetSessionState(withToken(e.login(t).GetTokenValue()), &mmexport.GetSessionStateRequest{SessionId: id})
	if err != nil {
		t.Fatalf("GetSessionState: %v", err)
	}
	return resp.GetSessionState()
}

func finishExport(t *testing.T, e *env, id string) *mmexport.State {
	t.Helper()
	*e.now = e.now.Add(3 * time.Second)
	return exportState(t, e, id)
}

func downloadExport(t *testing.T, e *env, id, path string) []byte {
	t.Helper()
	stream, err := mmexport.NewExportServiceClient(e.conn).DownloadFile(withToken(e.login(t).GetTokenValue()), &mmexport.DownloadFileRequest{
		SessionId: id, FilePath: path, ChunkSizeKb: 32,
	})
	if err != nil {
		t.Fatalf("DownloadFile: %v", err)
	}
	var out bytes.Buffer
	for {
		chunk, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("DownloadFile Recv: %v", err)
		}
		out.Write(chunk.GetData())
	}
	return out.Bytes()
}

func listExportSessions(t *testing.T, e *env) []*mmexport.ListSessionsResponse_SessionInfo {
	t.Helper()
	stream, err := mmexport.NewExportServiceClient(e.conn).ListSessions(withToken(e.login(t).GetTokenValue()), &mmexport.ListSessionsRequest{PageSize: 100})
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	var out []*mmexport.ListSessionsResponse_SessionInfo
	for {
		page, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("ListSessions Recv: %v", err)
		}
		out = append(out, page.GetSessions()...)
	}
	return out
}

func TestExportSessionParts(t *testing.T) {
	e := newEnv(t)
	options := exportOptions(mmexport.StreamType_MKV, exportCamera, "hosts/Node1/DeviceIpint.2/SourceEndpoint.video:0:0")
	options.GetArchive().Discrete = true
	id := startExport(t, e, options)
	if got := exportState(t, e, id).GetState(); got != mmexport.EState_S_RUNNING {
		t.Fatalf("начальное состояние = %v", got)
	}
	state := finishExport(t, e, id)
	if state.GetState() != mmexport.EState_S_COMPLETED || !state.GetResult().GetSucceeded() || len(state.GetResult().GetFiles()) != 2 {
		t.Fatalf("состояние частей = %v", state)
	}
	for _, file := range state.GetResult().GetFiles() {
		if !strings.HasSuffix(file.GetPath(), ".mkv") || file.GetSize() == 0 || file.GetMimeType() != "video/x-matroska" {
			t.Fatalf("файл части = %v", file)
		}
	}
}

func TestExportTwoCamerasOneFile(t *testing.T) {
	e := newEnv(t)
	id := startExport(t, e, exportOptions(mmexport.StreamType_MP4, exportCamera, "hosts/Node1/DeviceIpint.2/SourceEndpoint.video:0:0"))
	state := finishExport(t, e, id)
	files := state.GetResult().GetFiles()
	if len(files) != 1 || files[0].GetPath() != "file.mp4" || files[0].GetMimeType() != "video/mp4" {
		t.Fatalf("файлы двух камер = %v", files)
	}
}

func TestExportEmptyIntervalNoFiles(t *testing.T) {
	e, server := newEnvServer(t)
	if rec := postControlPath(t, server.ControlHandler(), "/control/export-no-recording", `{"on":true}`); rec.Code != 204 {
		t.Fatalf("export-no-recording: %d %s", rec.Code, rec.Body)
	}
	id := startExport(t, e, exportOptions(mmexport.StreamType_MP4, exportCamera))
	state := finishExport(t, e, id)
	if state.GetState() != mmexport.EState_S_COMPLETED || state.GetResult().GetSucceeded() || len(state.GetResult().GetFiles()) != 0 {
		t.Fatalf("пустой интервал = %v", state)
	}
}

func TestExportStopNotImmediate(t *testing.T) {
	e := newEnv(t)
	client := mmexport.NewExportServiceClient(e.conn)
	id := startExport(t, e, exportOptions(mmexport.StreamType_MP4, exportCamera))
	resp, err := client.StopSession(withToken(e.login(t).GetTokenValue()), &mmexport.StopSessionRequest{SessionId: id})
	if err != nil {
		t.Fatal(err)
	}
	if resp.GetSessionState().GetState() != mmexport.EState_S_RUNNING || exportState(t, e, id).GetState() != mmexport.EState_S_RUNNING {
		t.Fatalf("StopSession немедленно изменил состояние: %v", resp.GetSessionState())
	}
}

func TestExportDestroyRemovesFiles(t *testing.T) {
	e := newEnv(t)
	client := mmexport.NewExportServiceClient(e.conn)
	id := startExport(t, e, exportOptions(mmexport.StreamType_MP4, exportCamera))
	finishExport(t, e, id)
	ctx := withToken(e.login(t).GetTokenValue())
	if _, err := client.DestroySession(ctx, &mmexport.DestroySessionRequest{SessionId: id}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetSessionState(ctx, &mmexport.GetSessionStateRequest{SessionId: id}); status.Code(err) != codes.NotFound {
		t.Fatalf("после DestroySession: %v", err)
	}
	stream, err := client.DownloadFile(ctx, &mmexport.DownloadFileRequest{SessionId: id, FilePath: "file.mp4"})
	if err == nil {
		_, err = stream.Recv()
	}
	if status.Code(err) != codes.NotFound {
		t.Fatalf("скачивание после DestroySession: %v", err)
	}
}

func TestExportListAndDownloadViaOtherNode(t *testing.T) {
	key := []byte("shared-export-domain-key")
	e1, s1 := newEnvWithOptions(t, fakengp.Options{Users: []fakengp.User{testUser}, Password: testPassword, TokenKey: key})
	e2, s2 := newEnvWithOptions(t, fakengp.Options{Users: []fakengp.User{testUser}, Password: testPassword, TokenKey: key})
	for _, server := range []*fakengp.Server{s1, s2} {
		if err := server.Load(loadOneDomain(t, nil)); err != nil {
			t.Fatal(err)
		}
	}
	const otherNode = "20000004-0000-4000-8000-000000000000"
	if rec := postControlPath(t, s2.ControlHandler(), "/control/current-node", `{"node":"`+otherNode+`"}`); rec.Code != 204 {
		t.Fatalf("current-node: %d %s", rec.Code, rec.Body)
	}
	control1 := httptest.NewServer(s1.ControlHandler())
	control2 := httptest.NewServer(s2.ControlHandler())
	t.Cleanup(control1.Close)
	t.Cleanup(control2.Close)
	for _, tc := range []struct {
		server *fakengp.Server
		peer   string
	}{{s1, control2.URL}, {s2, control1.URL}} {
		if rec := postControlPath(t, tc.server.ControlHandler(), "/control/replicas", fmt.Sprintf(`{"peer":%q}`, tc.peer)); rec.Code != 204 {
			t.Fatalf("replicas: %d %s", rec.Code, rec.Body)
		}
	}

	id := startExport(t, e1, exportOptions(mmexport.StreamType_MP4, exportCamera))
	finishExport(t, e1, id)
	sessions := listExportSessions(t, e2)
	if len(sessions) != 1 || sessions[0].GetSession().GetId() != id || len(sessions[0].GetSession().GetOptions().GetArchive().GetSources()) != 1 {
		t.Fatalf("сессии через соседа = %v", sessions)
	}
	if got := exportState(t, e2, id).GetState(); got != mmexport.EState_S_COMPLETED {
		t.Fatalf("состояние через соседа = %v", got)
	}
	if got := len(downloadExport(t, e2, id, "file.mp4")); got == 0 {
		t.Fatal("сосед отдал пустой файл")
	}
}

func TestExportFailHandle(t *testing.T) {
	e, server := newEnvServer(t)
	if rec := postControlPath(t, server.ControlHandler(), "/control/export-fail", `{}`); rec.Code != 204 {
		t.Fatalf("export-fail: %d %s", rec.Code, rec.Body)
	}
	first := startExport(t, e, exportOptions(mmexport.StreamType_MP4, exportCamera))
	state := finishExport(t, e, first)
	if state.GetState() != mmexport.EState_S_COMPLETED || state.GetResult().GetSucceeded() || len(state.GetResult().GetFiles()) != 0 {
		t.Fatalf("сбойная сессия = %v", state)
	}
	second := startExport(t, e, exportOptions(mmexport.StreamType_MP4, exportCamera))
	if !finishExport(t, e, second).GetResult().GetSucceeded() {
		t.Fatal("export-fail сработал больше одного раза")
	}
}

func TestExportFormatsAndDelayControl(t *testing.T) {
	for _, tc := range []struct {
		name      string
		stream    *mmexport.StreamType
		snapshot  *mmexport.SnapshotType
		extension string
		mime      string
		extra     string
	}{
		{name: "mkv", stream: &mmexport.StreamType{Format: mmexport.StreamType_MKV}, extension: ".mkv", mime: "video/x-matroska"},
		{name: "avi", stream: &mmexport.StreamType{Format: mmexport.StreamType_AVI}, extension: ".avi", mime: "video/x-msvideo", extra: ".srt"},
		{name: "exe", stream: &mmexport.StreamType{Format: mmexport.StreamType_EXE}, extension: ".exe", mime: "application/exe"},
		{name: "mp4", stream: &mmexport.StreamType{Format: mmexport.StreamType_MP4}, extension: ".mp4", mime: "video/mp4"},
		{name: "jpeg", snapshot: &mmexport.SnapshotType{Format: mmexport.SnapshotType_JPEG}, extension: ".jpg", mime: "image/jpeg"},
		{name: "pdf", snapshot: &mmexport.SnapshotType{Format: mmexport.SnapshotType_PDF}, extension: ".pdf", mime: "application/pdf"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, server := newEnvServer(t)
			if rec := postControlPath(t, server.ControlHandler(), "/control/export-delay", `{"ms":5000}`); rec.Code != 204 {
				t.Fatalf("export-delay: %d %s", rec.Code, rec.Body)
			}
			options := exportOptions(mmexport.StreamType_MP4, exportCamera)
			if tc.stream != nil {
				options.OutputType = &mmexport.Options_Stream{Stream: tc.stream}
			} else {
				options.OutputType = &mmexport.Options_Snapshot{Snapshot: tc.snapshot}
			}
			id := startExport(t, e, options)
			*e.now = e.now.Add(3 * time.Second)
			if got := exportState(t, e, id).GetState(); got != mmexport.EState_S_RUNNING {
				t.Fatalf("сессия завершилась раньше настроенного срока: %v", got)
			}
			*e.now = e.now.Add(2 * time.Second)
			files := exportState(t, e, id).GetResult().GetFiles()
			var main *mmexport.Result_File
			extra := false
			for _, file := range files {
				if strings.HasSuffix(file.GetPath(), tc.extension) {
					main = file
				}
				extra = extra || strings.HasSuffix(file.GetPath(), tc.extra)
			}
			if main == nil || main.GetMimeType() != tc.mime || (tc.extra != "" && !extra) {
				t.Fatalf("файлы формата = %v", files)
			}
			if got := downloadExport(t, e, id, main.GetPath()); len(got) != int(main.GetSize()) {
				t.Fatalf("скачано %d байт, размер %d", len(got), main.GetSize())
			}
		})
	}
}
