package exports

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/sse"
)

type exportKVFake struct {
	mu        sync.Mutex
	records   map[string]ngp.KVRecord
	seq       int
	conflicts int
}

func newExportKVFake() *exportKVFake { return &exportKVFake{records: map[string]ngp.KVRecord{}} }

func (f *exportKVFake) KVGet(_ context.Context, items []ngp.KVRecord, _ bool) ([]ngp.KVRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(items) == 0 {
		out := make([]ngp.KVRecord, 0, len(f.records))
		for _, record := range f.records {
			record.Value = bytes.Clone(record.Value)
			out = append(out, record)
		}
		return out, nil
	}
	out := make([]ngp.KVRecord, 0, len(items))
	for _, item := range items {
		record, ok := f.records[item.Key]
		if !ok || record.Revision == item.Revision {
			continue
		}
		record.Value = bytes.Clone(record.Value)
		out = append(out, record)
	}
	return out, nil
}

func (f *exportKVFake) KVCommit(_ context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.conflicts > 0 {
		f.conflicts--
		return ngp.KVCommitResult{Conflict: true}, nil
	}
	for _, record := range set {
		current, exists := f.records[record.Key]
		if exists && current.Revision != record.Revision || !exists && record.Revision != "" {
			return ngp.KVCommitResult{Conflict: true}, nil
		}
	}
	result := ngp.KVCommitResult{}
	for _, record := range set {
		f.seq++
		record.Revision = time.Duration(f.seq).String()
		record.Value = bytes.Clone(record.Value)
		f.records[record.Key] = record
		result.Updated = append(result.Updated, ngp.KVRecord{Key: record.Key, Revision: record.Revision})
	}
	return result, nil
}

func (f *exportKVFake) KVRemove(_ context.Context, keys []string) (ngp.KVCommitResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, key := range keys {
		delete(f.records, key)
	}
	return ngp.KVCommitResult{}, nil
}

type exportSessionFake struct {
	id      string
	opts    ngp.ExportStartOptions
	state   ngp.ExportState
	files   map[string][]byte
	stopped bool
}

type exportNGPFake struct {
	mu             sync.Mutex
	rights         ngp.ExportRights
	cameras        map[string]ngp.Camera
	contexts       map[string][]ngp.ArchiveContext
	histories      map[string]ngp.History
	startErrors    map[string]error
	sessions       map[string]*exportSessionFake
	complete       bool
	seq            int
	stateCalls     int
	stateDelays    map[string]time.Duration
	stateErr       error
	succeededFalse bool
	downloadCalls  int
	stopped        []string
	destroyed      []string
}

func newExportNGPFake() *exportNGPFake {
	return &exportNGPFake{
		rights:      ngp.ExportRights{Allowed: true},
		cameras:     map[string]ngp.Camera{},
		contexts:    map[string][]ngp.ArchiveContext{},
		histories:   map[string]ngp.History{},
		startErrors: map[string]error{},
		stateDelays: map[string]time.Duration{},
		sessions:    map[string]*exportSessionFake{},
	}
}

func (f *exportNGPFake) ExportRights(context.Context) (ngp.ExportRights, error) {
	return f.rights, nil
}

func (f *exportNGPFake) BatchGetCameras(_ context.Context, points []string) ([]ngp.Camera, []string, []string, error) {
	out := make([]ngp.Camera, 0, len(points))
	for _, point := range points {
		if camera, ok := f.cameras[point]; ok {
			out = append(out, camera)
		}
	}
	return out, nil, nil, nil
}

func (f *exportNGPFake) ArchiveContexts(_ context.Context, camera string) ([]ngp.ArchiveContext, error) {
	return f.contexts[camera], nil
}

func (f *exportNGPFake) History(_ context.Context, source string, _, _ time.Time) (ngp.History, error) {
	return f.histories[source], nil
}

func (f *exportNGPFake) ExportStart(_ context.Context, opts ngp.ExportStartOptions) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, source := range opts.Sources {
		if err := f.startErrors[source.AccessPoint]; err != nil {
			return "", err
		}
	}
	f.seq++
	id := "hosts/test/session-" + time.Duration(f.seq).String()
	f.sessions[id] = &exportSessionFake{id: id, opts: opts, state: ngp.ExportState{State: "S_RUNNING"}, files: map[string][]byte{}}
	return id, nil
}

func (f *exportNGPFake) ExportState(ctx context.Context, id string) (ngp.ExportState, error) {
	f.mu.Lock()
	f.stateCalls++
	session := f.sessions[id]
	delay := f.stateDelays[id]
	stateErr := f.stateErr
	f.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ngp.ExportState{}, ctx.Err()
		}
	}
	if stateErr != nil {
		return ngp.ExportState{}, stateErr
	}
	if session == nil {
		return ngp.ExportState{}, status.Error(codes.NotFound, "no session")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.complete {
		return session.state, nil
	}
	state := session.state
	state.State = "S_COMPLETED"
	state.Succeeded = !f.succeededFalse
	state.Files = nil
	for path, data := range session.files {
		state.Files = append(state.Files, ngp.ExportFile{Path: path, Size: uint64(len(data)), MIMEType: "video/x-matroska"})
	}
	return state, nil
}

func (f *exportNGPFake) ExportStop(_ context.Context, id string) (ngp.ExportState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, id)
	if session := f.sessions[id]; session != nil {
		session.stopped = true
		return session.state, nil
	}
	return ngp.ExportState{}, status.Error(codes.NotFound, "no session")
}

func (f *exportNGPFake) ExportDestroy(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.destroyed = append(f.destroyed, id)
	delete(f.sessions, id)
	return nil
}

func (f *exportNGPFake) ExportDownload(_ context.Context, id, path string) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	session := f.sessions[id]
	if session == nil {
		return nil, status.Error(codes.NotFound, "no session")
	}
	data, ok := session.files[path]
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "no file")
	}
	return io.NopCloser(bytes.NewReader(bytes.Clone(data))), nil
}

func (f *exportNGPFake) ExportDownloadRange(ctx context.Context, id, path string, offset int64) (io.ReadCloser, error) {
	f.mu.Lock()
	f.downloadCalls++
	f.mu.Unlock()
	reader, err := f.ExportDownload(ctx, id, path)
	if err != nil {
		return nil, err
	}
	if _, err := io.CopyN(io.Discard, reader, offset); err != nil {
		reader.Close()
		return nil, err
	}
	return reader, nil
}

func (f *exportNGPFake) completeAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.complete = true
	for _, session := range f.sessions {
		if len(session.files) == 0 {
			session.files["file.mkv"] = bytes.Repeat([]byte("0123456789abcdef"), 32)
		}
	}
}

type exportPublisherFake struct {
	mu       sync.Mutex
	messages []exportPublishedMessage
}

type exportPublishedMessage struct {
	user string
	msg  sse.Message
}

func (p *exportPublisherFake) PublishUser(user string, msg sse.Message) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.messages = append(p.messages, exportPublishedMessage{user: user, msg: msg})
}

func (p *exportPublisherFake) count(kind string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, message := range p.messages {
		if message.msg["type"] == kind {
			n++
		}
	}
	return n
}

type exportServiceFixture struct {
	client *exportNGPFake
	kv     *exportKVFake
	now    time.Time
}

func newExportServiceFixture() *exportServiceFixture {
	return &exportServiceFixture{
		client: newExportNGPFake(), kv: newExportKVFake(),
		now: time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC),
	}
}

func (f *exportServiceFixture) service(instance string, publisher *exportPublisherFake) *Service {
	service := New(f.client, f.kv)
	service.Instance = instance
	service.Now = func() time.Time { return f.now }
	if publisher != nil {
		service.Publisher = publisher
	}
	service.LinkKey = []byte("test-link-key")
	service.Do = func(ctx context.Context, login string, fn func(context.Context, ngp.Session) error) error {
		return fn(ctx, ngp.Session{UserID: "id-" + login, Login: login})
	}
	return service
}

func (f *exportServiceFixture) cameras() []Camera {
	from := f.now.Add(-2 * time.Hour)
	to := f.now.Add(-time.Hour)
	cameras := []Camera{
		{UID: "camera-1", Kind: "camera", Name: "Вход", ServerName: "Сервер", AccessPoint: "ap-1", Online: true, Access: 60},
		{UID: "camera-2", Kind: "camera", Name: "Склад", ServerName: "Сервер", AccessPoint: "ap-2", Online: true, Access: 60},
	}
	for _, camera := range cameras {
		f.client.cameras[camera.AccessPoint] = ngp.Camera{AccessPoint: camera.AccessPoint, Access: camera.Access}
		f.client.contexts[camera.AccessPoint] = []ngp.ArchiveContext{{StorageUID: "storage-1", IsDefault: true, Sources: []ngp.ArchiveSource{{AccessPoint: "source-" + camera.AccessPoint}}}}
		f.client.histories["source-"+camera.AccessPoint] = ngp.History{Result: "FULL", Intervals: []ngp.HistoryInterval{{Begin: from, End: to}}}
	}
	return cameras
}

func exportTestSession() ngp.Session { return ngp.Session{UserID: "id-root", Login: "root"} }

func (f *exportServiceFixture) request() CreateRequest {
	return CreateRequest{
		Mode: "video", Cameras: []ExportCamera{{UID: "camera-1"}},
		Periods: []ExportPeriod{{From: f.now.Add(-2 * time.Hour), To: f.now.Add(-time.Hour)}}, Format: "mkv",
	}
}

func finishExportForTest(t *testing.T, service *Service, client *exportNGPFake, job Job) Job {
	t.Helper()
	if err := service.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	client.completeAll()
	if err := service.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	finished, err := service.Get(t.Context(), exportTestSession(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	return finished
}

func TestCreateExport202Idempotent(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	publisher := &exportPublisherFake{}
	service := fixture.service("A", publisher)
	req := fixture.request()
	req.IdempotencyKey = "same-key"
	first, err := service.Create(t.Context(), exportTestSession(), cameras, req, PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	if first.State != "queued" || len(first.Parts) != 1 || first.Parts[0].State != "wait" {
		t.Fatalf("first = %+v", first)
	}
	second, err := service.Create(t.Context(), exportTestSession(), cameras, req, PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID {
		t.Fatalf("ids = %s, %s", first.ID, second.ID)
	}
	if publisher.count("entity.created") != 1 {
		t.Fatalf("entity.created = %d", publisher.count("entity.created"))
	}
	if err := service.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(fixture.client.sessions) != 1 {
		t.Fatalf("sessions = %d", len(fixture.client.sessions))
	}
}

func TestExportProgressFinishedOnce(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	pubA, pubB := &exportPublisherFake{}, &exportPublisherFake{}
	a, b := fixture.service("A", pubA), fixture.service("B", pubB)
	job, err := a.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	fixture.client.completeAll()
	fixture.now = fixture.now.Add(31 * time.Second)
	if err := b.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := a.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := b.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if pubA.count("export.finished") != 1 || pubB.count("export.finished") != 1 {
		t.Fatalf("finished A=%d B=%d", pubA.count("export.finished"), pubB.count("export.finished"))
	}
	finished, err := b.Get(t.Context(), exportTestSession(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if finished.State != "done" || finished.Progress.Percent != 100 {
		t.Fatalf("finished = %+v", finished)
	}
}

func TestExportGrantDevices(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	devices := []Camera{cameras[0], {UID: "detector-1", Kind: "det"}, {UID: "offline", Kind: "camera", AccessPoint: "ap-offline", Access: 60}}
	fixture.client.cameras["ap-offline"] = ngp.Camera{AccessPoint: "ap-offline", Access: 60}
	grant, err := service.Grant(t.Context(), exportTestSession(), devices, PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	if !grant.Allowed || grant.PasswordRequired || grant.PrivacyForced || grant.SupervisorRequired {
		t.Fatalf("grant = %+v", grant)
	}
	want := [][2]bool{{true, true}, {false, false}, {true, false}}
	for i, device := range grant.Devices {
		if got := [2]bool{device.Archive, device.Live}; got != want[i] {
			t.Errorf("device %d = %v", i, got)
		}
	}
	no, yes := false, true
	grant, err = service.Grant(t.Context(), exportTestSession(), devices[:1], PolicyOverride{Allowed: &no, PasswordRequired: &yes})
	if err != nil {
		t.Fatal(err)
	}
	if grant.Allowed || !grant.PasswordRequired || grant.Devices[0].Archive {
		t.Fatalf("override grant = %+v", grant)
	}
}

func TestForeignExportForbidden(t *testing.T) {
	fixture := newExportServiceFixture()
	fixture.cameras()
	service := fixture.service("A", nil)
	patch := []byte(`{"exports":[{"id":"0b6d0c0e-1111-4222-8333-444455556666","state":"done","createdAt":"2026-12-01T10:00:00Z","by":"admin","progress":{"percent":100,"done":1,"total":1},"parts":[{"uid":"camera-1","state":"fail","percent":0,"code":"unreachable"}],"files":[{"id":"f1","uid":"camera-1","name":"чужой.mkv","mediaType":"video/x-matroska","sizeBytes":10,"expiresAt":"2026-12-03T10:00:00Z"}],"request":{"mode":"video","cameras":[{"uid":"camera-1"}],"periods":[{"from":"2026-12-01T10:00:00Z","to":"2026-12-01T10:30:00Z"}],"format":"mkv"}}]}`)
	if err := service.ImportFixture(t.Context(), patch); err != nil {
		t.Fatal(err)
	}
	const id = "0b6d0c0e-1111-4222-8333-444455556666"
	if _, err := service.Get(t.Context(), exportTestSession(), id); err != nil {
		t.Fatalf("read foreign: %v", err)
	}
	for name, call := range map[string]func() error{
		"delete": func() error { return service.Delete(t.Context(), exportTestSession(), id) },
		"cancel": func() error { _, err := service.Cancel(t.Context(), exportTestSession(), id); return err },
		"retry": func() error {
			_, err := service.Retry(t.Context(), exportTestSession(), id, RetryRequest{}, PolicyOverride{})
			return err
		},
		"link": func() error {
			_, err := service.Link(t.Context(), exportTestSession(), id, "f1", LinkOptions{})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			var p *problem.Problem
			if err := call(); !errors.As(err, &p) || p.Status != 403 || p.Code != problem.CodePermissionDenied {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestCancelExportNotRunnable(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	job, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	finished := finishExportForTest(t, service, fixture.client, job)
	if finished.State != "done" {
		t.Fatalf("state = %s", finished.State)
	}
	var p *problem.Problem
	if _, err := service.Cancel(t.Context(), exportTestSession(), job.ID); !errors.As(err, &p) || p.Status != 409 || p.Code != "NOT_RUNNABLE" {
		t.Fatalf("cancel done = %v", err)
	}
	fixture.client.complete = false
	running, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	cancelled, err := service.Cancel(t.Context(), exportTestSession(), running.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.State != "cancelled" || len(cancelled.Files) != 0 || cancelled.Parts[0].State != "cancel" {
		t.Fatalf("cancelled = %+v", cancelled)
	}
	if len(fixture.client.stopped) == 0 || len(fixture.client.destroyed) == 0 {
		t.Fatalf("stop=%v destroy=%v", fixture.client.stopped, fixture.client.destroyed)
	}
	if _, err := service.Cancel(t.Context(), exportTestSession(), running.ID); !errors.As(err, &p) || p.Status != 409 {
		t.Fatalf("second cancel = %v", err)
	}
}

func TestRetryExportFailedPartsOnly(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	fixture.client.startErrors["ap-2"] = status.Error(codes.Unavailable, "node unavailable")
	service := fixture.service("A", nil)
	req := fixture.request()
	req.Cameras = []ExportCamera{{UID: "camera-1"}, {UID: "camera-2"}}
	job, err := service.Create(t.Context(), exportTestSession(), cameras, req, PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	finished := finishExportForTest(t, service, fixture.client, job)
	if finished.State != "done" || finished.Parts[0].State != "ok" || finished.Parts[1].State != "fail" || finished.Parts[1].Code != "unreachable" {
		t.Fatalf("finished = %+v", finished)
	}
	again, err := service.Retry(t.Context(), exportTestSession(), job.ID, RetryRequest{}, PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	if again.RetryOf != job.ID || len(again.Request.Cameras) != 1 || again.Request.Cameras[0].UID != "camera-2" {
		t.Fatalf("again = %+v", again)
	}
	var p *problem.Problem
	if _, err := service.Retry(t.Context(), exportTestSession(), again.ID, RetryRequest{}, PolicyOverride{}); !errors.As(err, &p) || p.Status != 409 || p.Code != "NOT_RUNNABLE" {
		t.Fatalf("retry running = %v", err)
	}
}

func TestDeleteExportRemovesFiles(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	job, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	finished := finishExportForTest(t, service, fixture.client, job)
	if len(finished.Files) != 1 {
		t.Fatalf("files = %+v", finished.Files)
	}
	if err := service.Delete(t.Context(), exportTestSession(), job.ID); err != nil {
		t.Fatal(err)
	}
	if len(fixture.client.destroyed) == 0 {
		t.Fatal("DestroySession не вызван")
	}
	var p *problem.Problem
	if _, err := service.Get(t.Context(), exportTestSession(), job.ID); !errors.As(err, &p) || p.Status != 404 {
		t.Fatalf("get deleted = %v", err)
	}
	if err := service.Delete(t.Context(), exportTestSession(), job.ID); !errors.As(err, &p) || p.Status != 404 {
		t.Fatalf("delete deleted = %v", err)
	}
}

func TestExportLinkTTL(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	job, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	finished := finishExportForTest(t, service, fixture.client, job)
	link, err := service.Link(t.Context(), exportTestSession(), job.ID, finished.Files[0].ID, LinkOptions{BaseURL: "http://backend"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(link.URL, "http://backend/exports/") || !link.ExpiresAt.After(fixture.now) {
		t.Fatalf("link = %+v", link)
	}
	parsed, err := url.Parse(link.URL)
	if err != nil {
		t.Fatal(err)
	}
	expires, token := parsed.Query().Get("expires"), parsed.Query().Get("token")
	expiresUnix, err := strconv.ParseInt(expires, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	download, err := service.Open(t.Context(), exportTestSession(), job.ID, finished.Files[0].ID, expiresUnix, token, 4)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(download.Reader)
	download.Reader.Close()
	want := bytes.Repeat([]byte("0123456789abcdef"), 32)
	if err != nil || !bytes.Equal(data, want[4:]) {
		t.Fatalf("range data = %q err=%v", data, err)
	}
	fixture.now = fixture.now.Add(121 * time.Second)
	var p *problem.Problem
	if _, err := service.Open(t.Context(), exportTestSession(), job.ID, finished.Files[0].ID, expiresUnix, token, 0); !errors.As(err, &p) || p.Status != 410 || p.Code != "EXPORT_EXPIRED" {
		t.Fatalf("expired open = %v", err)
	}
}

func TestPasswordNotPersisted(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	var logs bytes.Buffer
	publisher := &exportPublisherFake{}
	service := fixture.service("A", publisher)
	service.Log = slog.New(slog.NewTextHandler(&logs, nil))
	req := fixture.request()
	req.Cameras = []ExportCamera{{UID: "camera-1"}, {UID: "camera-2"}}
	req.Password = "секрет-1"
	fixture.client.startErrors["ap-2"] = status.Error(codes.Unavailable, "node unavailable")
	job, err := service.Create(t.Context(), exportTestSession(), cameras, req, PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	finished := finishExportForTest(t, service, fixture.client, job)
	if len(finished.Files) != 1 || !strings.HasSuffix(finished.Files[0].Name, ".zip") {
		t.Fatalf("files = %+v", finished.Files)
	}
	if _, err := service.Link(t.Context(), exportTestSession(), job.ID, finished.Files[0].ID, LinkOptions{}); err != nil {
		t.Fatal(err)
	}
	for key, record := range fixture.kv.records {
		if bytes.Contains(record.Value, []byte("секрет-1")) {
			t.Fatalf("пароль в SharedKV %s", key)
		}
	}
	messages, _ := json.Marshal(publisher.messages)
	if bytes.Contains(messages, []byte("секрет-1")) || bytes.Contains(logs.Bytes(), []byte("секрет-1")) {
		t.Fatal("пароль в событии или журнале")
	}
	yes := true
	_, err = service.Retry(t.Context(), exportTestSession(), job.ID, RetryRequest{}, PolicyOverride{PasswordRequired: &yes})
	var p *problem.Problem
	if !errors.As(err, &p) || p.Code != "PASSWORD_REQUIRED" || p.Field != "/password" {
		t.Fatalf("retry without password = %v", err)
	}
	if _, err := service.Retry(t.Context(), exportTestSession(), job.ID, RetryRequest{Password: "секрет-2"}, PolicyOverride{PasswordRequired: &yes}); err != nil {
		t.Fatal(err)
	}
	for key, record := range fixture.kv.records {
		if bytes.Contains(record.Value, []byte("секрет-2")) {
			t.Fatalf("новый пароль в SharedKV %s", key)
		}
	}
}

func TestExportCheckNoRecording(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	req := fixture.request()
	req.Periods[0].From = fixture.now.Add(-10 * time.Hour)
	req.Periods[0].To = fixture.now.Add(-9 * time.Hour)
	check, err := service.Check(t.Context(), exportTestSession(), cameras, req, PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	if check.Ok || len(check.NoRecording) != 1 || check.NoRecording[0].Camera != 0 || check.NoRecording[0].Period != 0 {
		t.Fatalf("check = %+v", check)
	}
	if _, err := service.Create(t.Context(), exportTestSession(), cameras, req, PolicyOverride{}); err == nil {
		t.Fatal("создание без записи принято")
	}
}
