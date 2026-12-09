package httpapi

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	"configurator-backend/internal/archfetch"
	"configurator-backend/internal/archview"
	"configurator-backend/internal/exports"
	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/ptz"
	"configurator-backend/internal/serverinfo"
	"configurator-backend/internal/sse"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// patchCamera — камера набора one-domain с двумя соседями на том же устройстве.
const patchCamera = "30000013-0000-4000-8000-000000000000"

// changeHook подменяет ответ ChangeConfig: неизвестный исход (ADR-008, таблица исходов).
type changeHook struct {
	WriteNGP
	mu sync.Mutex
	// historyConflict — Commit с ключом history отвечает конфликтом, ничего не записав (К1-3).
	historyConflict bool
	hook            func(ctx context.Context, changed []ngp.UnitChange) (ngp.ChangeResult, error)
	kvCommits       int
	added           []ngp.UnitAdd
	changed         []ngp.UnitChange
	removed         []ngp.UnitRemove
}

func (c *changeHook) KVCommit(ctx context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	c.mu.Lock()
	refuse := false
	for _, record := range set {
		if strings.HasPrefix(record.Key, "ops/") || record.Key == "history" {
			c.kvCommits++
			refuse = c.historyConflict
			break
		}
	}
	c.mu.Unlock()
	if refuse {
		return ngp.KVCommitResult{Conflict: true}, nil
	}
	return c.WriteNGP.KVCommit(ctx, set)
}

func (c *changeHook) resetKVCommits() {
	c.mu.Lock()
	c.kvCommits = 0
	c.mu.Unlock()
}

func (c *changeHook) kvCommitCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.kvCommits
}

func (c *changeHook) lastChange() (added []ngp.UnitAdd, changed []ngp.UnitChange, removed []ngp.UnitRemove) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.added), slices.Clone(c.changed), slices.Clone(c.removed)
}

func (c *changeHook) VolumesState(ctx context.Context, storageAccessPoint string, volumeIDs []string) (map[string]ngp.VolumeState, error) {
	return c.WriteNGP.(interface {
		VolumesState(context.Context, string, []string) (map[string]ngp.VolumeState, error)
	}).VolumesState(ctx, storageAccessPoint, volumeIDs)
}

func (c *changeHook) ChangeConfig(ctx context.Context, added []ngp.UnitAdd, changed []ngp.UnitChange, removed []ngp.UnitRemove) (ngp.ChangeResult, error) {
	c.mu.Lock()
	c.added, c.changed, c.removed = slices.Clone(added), slices.Clone(changed), slices.Clone(removed)
	hook := c.hook
	c.mu.Unlock()
	if hook != nil {
		return hook(ctx, changed)
	}
	return c.WriteNGP.ChangeConfig(ctx, added, changed, removed)
}

type fakeOpLookup struct{ info unitver.OpInfo }

func (f fakeOpLookup) LookupOp(context.Context, unitver.KV, string) (unitver.OpInfo, error) {
	return f.info, nil
}

type patchClock struct {
	mu  sync.Mutex
	now time.Time
}

func newPatchClock() *patchClock {
	return &patchClock{now: time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)}
}

func (c *patchClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *patchClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type patchEnv struct {
	h          http.Handler
	server     *fakengp.Server
	conn       *ngp.Conn
	ngp        *changeHook
	versions   *unitver.Store
	ctx        context.Context // с токеном root
	pubs       *recordingPublisher
	runner     *oprun.Runner
	records    *oprec.Store
	operations *OperationService
	writer     *UnitWriter
	source     IndexSource
	sessions   Sessions
	exports    *exports.Service
}

type recordingPublisher struct {
	mu       sync.Mutex
	changes  []index.Change
	messages []sse.Message
}

func (p *recordingPublisher) Publish(_ string, changes []index.Change) {
	p.mu.Lock()
	p.changes = append(p.changes, changes...)
	p.mu.Unlock()
}

func (p *recordingPublisher) PublishAll(message sse.Message) {
	p.mu.Lock()
	p.messages = append(p.messages, message)
	p.mu.Unlock()
}

func (p *recordingPublisher) PublishUser(_ string, message sse.Message) {
	p.PublishAll(message)
}

func (p *recordingPublisher) hasMessage(t *testing.T, kind, uid string) bool {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, message := range p.messages {
		if message["type"] == kind && message["entityId"] == uid {
			return true
		}
	}
	return false
}

func (p *recordingPublisher) changed(uid string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.changes {
		if c.Type == index.ChangeChanged && c.UID == uid {
			return true
		}
	}
	return false
}

func newPatchEnv(t *testing.T, fake fakengp.Options, vopts unitver.Options) *patchEnv {
	t.Helper()
	return newPatchEnvFixture(t, fake, vopts, nil)
}

// newPatchEnvFixture — newPatchEnv с fixturePatch поддельного NGP (например, stand.multiChannel).
func newPatchEnvFixture(t *testing.T, fake fakengp.Options, vopts unitver.Options, fixturePatch []byte) *patchEnv {
	t.Helper()
	return newPatchEnvStand(t, fake, vopts, fixturePatch, nil)
}

// newPatchEnvStand — newPatchEnvFixture с состоянием стенда (например, actAs): запросы и шаги
// операций идут от учётки stand.State().Actor.
func newPatchEnvStand(t *testing.T, fake fakengp.Options, vopts unitver.Options, fixturePatch []byte, stand StandStateReader) *patchEnv {
	t.Helper()
	st, err := fakengp.LoadFixture(data.OneDomain, fixturePatch)
	if err != nil {
		t.Fatal(err)
	}
	fake.Password = devPassword
	server := fakengp.New(fake)
	if err := server.Load(st); err != nil {
		t.Fatal(err)
	}
	dial, stop := fakengp.ServeBufconn(server)
	targetDialer := &httpTargetDialer{dial: dial}
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet", NodeDialer: targetDialer},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, a string) (net.Conn, error) { return dial(ctx, a) }))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); targetDialer.close(); stop() })
	session, err := conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	records := oprec.New()
	if vopts.OpLookup == nil {
		vopts.OpLookup = records
	}
	versions := unitver.New(vopts)
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	hooked := &changeHook{WriteNGP: conn}
	pubs := &recordingPublisher{}
	serverInfo := serverinfo.New(conn)
	source := NewLiveIndexSource(cache, serverInfo, versions, nil)
	sessions := NewDevLogin(conn, "root", devPassword, time.Now)
	if stand != nil {
		sessions = NewStandDevLogin(conn, "root", devPassword, ActAsPasswords{}, time.Now, stand)
	}
	exportService := exports.New(conn, conn)
	exportService.Do = ExportSessionDo(sessions)
	exportService.Publisher = pubs
	exportService.LinkKey = []byte("patch-export-link")
	stepper := NewOperationStepper(120 * time.Second)
	stepper.ServerInfo = serverInfo
	stepper.Source = source
	stepper.Sessions = sessions
	stepper.Records = records
	runner := &oprun.Runner{Instance: "test", Sessions: sessions, KV: conn, Conn: conn,
		Records: records, Stepper: stepper, Publisher: pubs, OnDone: stepper.Forget}
	operations := &OperationService{Records: records, Runner: runner, KV: conn, Source: source, Stepper: stepper, Catalog: kinds.Default(), ServerInfo: serverInfo}
	writer := &UnitWriter{NGP: hooked, Versions: versions, Instance: "test", Publisher: pubs, Operations: records}
	ptzService := ptz.New(conn, conn, nil)
	t.Cleanup(ptzService.Close)
	h, _ := newTestServerWith(t, Deps{
		Conn: conn, Sessions: sessions,
		IndexSource: source,
		Writer:      writer,
		Operations:  operations,
		PTZ:         ptzService,
		ArchiveView: archview.New(conn), ArchiveFetch: archfetch.New(conn, conn), Exports: exportService,
	})
	return &patchEnv{h: h, server: server, conn: conn, ngp: hooked, versions: versions,
		ctx: ngp.WithToken(t.Context(), session.Token), pubs: pubs, runner: runner, records: records,
		source: source, sessions: sessions, operations: operations, writer: writer, exports: exportService}
}

func (e *patchEnv) get(t *testing.T, uid string) (map[string]any, string) {
	t.Helper()
	rec := doReq(e.h, http.MethodGet, "/units/"+uid, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", uid, rec.Code, rec.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body, strings.Trim(rec.Header().Get("ETag"), `"`)
}

func (e *patchEnv) patch(uid, version, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPatch, "/units/"+uid, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/merge-patch+json")
	if version != "" {
		req.Header.Set("If-Match", `"`+version+`"`)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *patchEnv) changeCalls() int {
	return e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]
}

func (e *patchEnv) record(t *testing.T, uid string) unitver.Record {
	t.Helper()
	recs, err := e.versions.ReadKeys(e.ctx, e.conn, []string{uid})
	if err != nil {
		t.Fatal(err)
	}
	return recs[uid]
}

func versionN(t *testing.T, v string) (string, int) {
	t.Helper()
	epoch, n, ok := unitver.ParseVersion(v)
	if !ok {
		t.Fatalf("версия %q не <epoch>.<n>", v)
	}
	return epoch, n
}

func TestPatchPreconditionAndValidation(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)

	wantProblem(t, e.patch(patchCamera, "", `{"name":"x"}`), http.StatusPreconditionRequired, "PRECONDITION_REQUIRED")
	wantProblem(t, e.patch("нет-такой", version, `{"name":"x"}`), http.StatusNotFound, "NOT_FOUND")
	rec := e.patch(patchCamera, version, `{"name":"  "}`)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "NAME_REQUIRED")
	rec = e.patch(patchCamera, version, `{"properties":{"ip":"10.0.0.1"}}`)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "NOT_SUPPORTED")
	if e.changeCalls() != 0 {
		t.Fatalf("ChangeConfig вызван %d раз до проверки тела", e.changeCalls())
	}
}

func TestPatchRenameBumpsVersionAndStaleIfMatchGets412(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	epoch, n := versionN(t, version)

	rec := e.patch(patchCamera, version, `{"name":"Новое имя"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	newVersion := strings.Trim(rec.Header().Get("ETag"), `"`)
	if gotEpoch, gotN := versionN(t, newVersion); gotEpoch != epoch || gotN != n+1 {
		t.Fatalf("версия %q, ожидали %s.%d", newVersion, epoch, n+1)
	}
	var unit map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &unit)
	if unit["name"] != "Новое имя" || unit["version"] != newVersion {
		t.Fatalf("ответ: name %v version %v", unit["name"], unit["version"])
	}
	if e.changeCalls() != 1 {
		t.Fatalf("ChangeConfig вызван %d раз, ожидали 1", e.changeCalls())
	}
	if r := e.record(t, patchCamera); r.Pending != nil || unitver.Version(r) != newVersion {
		t.Fatalf("запись после правки: pending %v версия %q", r.Pending, unitver.Version(r))
	}
	// Свой индекс писатель обновил сам: GET сразу видит имя и версию, поток получил entity.changed.
	got, getVersion := e.get(t, patchCamera)
	if got["name"] != "Новое имя" || getVersion != newVersion {
		t.Fatalf("GET после правки: name %v версия %q, ожидали %q", got["name"], getVersion, newVersion)
	}
	if !e.pubs.changed(patchCamera) {
		t.Fatal("entity.changed камеры не опубликован")
	}

	rec = e.patch(patchCamera, version, `{"name":"Другое"}`)
	wantProblem(t, rec, http.StatusPreconditionFailed, "VERSION_MISMATCH")
	var p struct {
		Current map[string]any `json:"current"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if p.Current["name"] != "Новое имя" || p.Current["version"] != newVersion {
		t.Fatalf("current в 412: %v", p.Current)
	}
}

func TestPatchNoOpKeepsVersion(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	unit, version := e.get(t, patchCamera)
	rec := e.patch(patchCamera, version, `{"name":"`+unit["name"].(string)+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	if got := strings.Trim(rec.Header().Get("ETag"), `"`); got != version {
		t.Fatalf("версия %q → %q без изменения", version, got)
	}
	if e.changeCalls() != 0 {
		t.Fatal("no-op вызвал ChangeConfig")
	}
}

func TestPatchShortOnlyWithoutChangeConfig(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	_, n := versionN(t, version)
	rec := e.patch(patchCamera, version, `{"properties":{"short":"ВХ"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	if e.changeCalls() != 0 {
		t.Fatal("правка только short вызвала ChangeConfig")
	}
	r := e.record(t, patchCamera)
	if r.Props["short"] != "ВХ" || r.N != n+1 {
		t.Fatalf("запись: props %v n %d, ожидали short=ВХ n=%d", r.Props, r.N, n+1)
	}
	got, getVersion := e.get(t, patchCamera)
	props, _ := got["properties"].(map[string]any)
	if props["short"] != "ВХ" || getVersion != unitver.Version(r) {
		t.Fatalf("GET: short %v версия %q", props["short"], getVersion)
	}
}

func TestPatchForbiddenBeforeWrite(t *testing.T) {
	for name, opts := range map[string]fakengp.Options{
		"без настройки устройств": {NoDeviceSetup: true},
		"без полного доступа":     {NoCameraFullAccess: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newPatchEnv(t, opts, unitver.Options{})
			_, version := e.get(t, patchCamera)
			wantProblem(t, e.patch(patchCamera, version, `{"name":"Нельзя"}`), http.StatusForbidden, "PERMISSION_DENIED")
			if e.changeCalls() != 0 {
				t.Fatal("ChangeConfig вызван без права")
			}
		})
	}
}

func TestPatchUnknownOutcome(t *testing.T) {
	unknown := ngp.ChangeResult{Failed: []ngp.ChangeFailure{{Reason: "CONFIG_ERROR_UNKNOWN"}}}
	for name, tc := range map[string]struct {
		apply bool
		code  int
	}{
		"применено":    {apply: true, code: http.StatusOK},
		"не применено": {apply: false, code: http.StatusBadGateway},
	} {
		t.Run(name, func(t *testing.T) {
			e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
			e.ngp.hook = func(ctx context.Context, changed []ngp.UnitChange) (ngp.ChangeResult, error) {
				if tc.apply {
					if _, err := e.conn.ChangeConfig(ctx, nil, changed, nil); err != nil {
						return ngp.ChangeResult{}, err
					}
				}
				return unknown, nil
			}
			_, version := e.get(t, patchCamera)
			_, n := versionN(t, version)
			rec := e.patch(patchCamera, version, `{"name":"Неизвестно"}`)
			if rec.Code != tc.code {
				t.Fatalf("PATCH: %d %s, ожидали %d", rec.Code, rec.Body, tc.code)
			}
			// n растёт в обоих случаях: исход ChangeConfig неизвестен (ADR-008, шаг 8).
			if r := e.record(t, patchCamera); r.N != n+1 || r.Pending != nil {
				t.Fatalf("запись: n %d pending %v, ожидали n=%d без захвата", r.N, r.Pending, n+1)
			}
			wantProblem(t, e.patch(patchCamera, version, `{"name":"Снова"}`), http.StatusPreconditionFailed, "VERSION_MISMATCH")
		})
	}
}

// login пишется в DeviceIpint.user под захватом всех камер устройства. В поддельном NGP у устройства
// одна камера (tests/fakengp/fixture.go:315-317); состав захвата для нескольких камер проверяет
// index.TestDeviceCameras.
func TestPatchLoginWritesDevice(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	_, n := versionN(t, version)
	rec := e.patch(patchCamera, version, `{"properties":{"login":"operator"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	var unit map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &unit)
	if props, _ := unit["properties"].(map[string]any); props["login"] != "operator" {
		t.Fatalf("login в ответе: %v", unit["properties"])
	}
	if r := e.record(t, patchCamera); r.Pending != nil || r.N != n+1 {
		t.Fatalf("запись: n %d pending %v, ожидали n=%d без захвата", r.N, r.Pending, n+1)
	}
	// Пароль не читается: успех — пустой failed; n растёт, секрет виден как secrets.password.
	_, version = e.get(t, patchCamera)
	rec = e.patch(patchCamera, version, `{"properties":{"password":"s3cret-not-real"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH password: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "s3cret-not-real") {
		t.Fatal("значение пароля попало в ответ")
	}
}

func TestPatchBusyUnderForeignPending(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{BusyWait: 300 * time.Millisecond})
	_, version := e.get(t, patchCamera)
	recs, err := e.versions.ReadKeys(e.ctx, e.conn, []string{patchCamera})
	if err != nil {
		t.Fatal(err)
	}
	if _, conflict, err := e.versions.Acquire(e.ctx, e.conn, recs, []string{patchCamera}, "other/1"); err != nil || conflict {
		t.Fatalf("чужой захват: conflict %v err %v", conflict, err)
	}
	rec := e.patch(patchCamera, version, `{"name":"Занято"}`)
	wantProblem(t, rec, http.StatusConflict, "BUSY")
	if !strings.Contains(rec.Body.String(), patchCamera) {
		t.Fatalf("нет params.targetId: %s", rec.Body)
	}
	if e.changeCalls() != 0 {
		t.Fatal("ChangeConfig вызван под чужим захватом")
	}
}

func (e *patchEnv) acquireOp(t *testing.T, id string) unitver.Record {
	t.Helper()
	recs, err := e.versions.ReadKeys(e.ctx, e.conn, []string{patchCamera})
	if err != nil {
		t.Fatal(err)
	}
	held, conflict, err := e.versions.Acquire(e.ctx, e.conn, recs, []string{patchCamera}, "op/"+id)
	if err != nil || conflict {
		t.Fatalf("захват операции: conflict=%v err=%v", conflict, err)
	}
	return held[patchCamera]
}

func TestPatchSeesOpPendingBusy(t *testing.T) {
	clk := newPatchClock()
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{
		BusyWait: 20 * time.Millisecond,
		Now:      clk.Now,
		OpLookup: fakeOpLookup{info: unitver.OpInfo{Running: true}},
	})
	_, version := e.get(t, patchCamera)
	held := e.acquireOp(t, "busy")
	if !held.Pending.Deadline.IsZero() || e.versions.State(held, "") != unitver.PendingOp {
		t.Fatalf("захват операции имеет срок или другое состояние: %+v", held.Pending)
	}
	clk.Advance(24 * time.Hour)
	wantProblem(t, e.patch(patchCamera, version, `{"name":"Не снять"}`), http.StatusConflict, "BUSY")
	if e.changeCalls() != 0 {
		t.Fatal("ChangeConfig вызван под захватом работающей операции")
	}
}

// Захват операцией — 409 BUSY сразу, без ожидания BusyWait (../consolem/api/BACKEND.md:117; Р-5, 2 = А):
// иначе операция успевает кончиться, и PATCH получает 412 вместо 409 (С7, api-hardware.js:354).
func TestPatchUnderRunningOpIsBusyAtOnce(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{
		BusyWait: 5 * time.Second,
		OpLookup: fakeOpLookup{info: unitver.OpInfo{Running: true}},
	})
	_, version := e.get(t, patchCamera)
	e.acquireOp(t, "running")
	start := time.Now()
	rec := e.patch(patchCamera, version, `{"name":"Сразу"}`)
	wantProblem(t, rec, http.StatusConflict, "BUSY")
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("PATCH под захватом операции ждал %v, ожидали ответ сразу", elapsed)
	}
	if !strings.Contains(rec.Body.String(), patchCamera) {
		t.Fatalf("нет params.targetId: %s", rec.Body)
	}
}

func TestOpPendingOfDoneOpIsReleased(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{
		OpLookup: fakeOpLookup{info: unitver.OpInfo{Running: false}},
	})
	_, version := e.get(t, patchCamera)
	e.acquireOp(t, "done")
	rec := e.patch(patchCamera, version, `{"name":"После операции"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH после завершенной операции: %d %s", rec.Code, rec.Body)
	}
	if got := e.record(t, patchCamera); got.Pending != nil || unitver.Version(got) != strings.Trim(rec.Header().Get("ETag"), `"`) {
		t.Fatalf("запись после снятия захвата завершенной операции: %+v", got)
	}
}

func TestOpPendingHeldUntilQ(t *testing.T) {
	clk := newPatchClock()
	holdUntil := clk.Now().Add(120 * time.Second)
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{
		BusyWait: 20 * time.Millisecond,
		Now:      clk.Now,
		OpLookup: fakeOpLookup{info: unitver.OpInfo{
			Running: false,
			Holds:   map[string]time.Time{patchCamera: holdUntil},
		}},
	})
	_, version := e.get(t, patchCamera)
	e.acquireOp(t, "held")
	wantProblem(t, e.patch(patchCamera, version, `{"name":"Рано"}`), http.StatusConflict, "BUSY")
	clk.Advance(121 * time.Second)
	wantProblem(t, e.patch(patchCamera, version, `{"name":"После Q"}`), http.StatusPreconditionFailed, "VERSION_MISMATCH")
	_, current := e.get(t, patchCamera)
	rec := e.patch(patchCamera, current, `{"name":"После Q"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH после holds: %d %s", rec.Code, rec.Body)
	}
	if got := e.record(t, patchCamera); got.Pending != nil {
		t.Fatalf("захват после истечения holds не снят: %+v", got.Pending)
	}
}

func TestPatchLeaseExpiredBeforeCallGets503(t *testing.T) {
	// Срок захвата меньше запаса Skew: срок вызова ChangeConfig отрицателен (ADR-008, шаг 7).
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{Lease: time.Second, Skew: 5 * time.Second})
	_, version := e.get(t, patchCamera)
	rec := e.patch(patchCamera, version, `{"name":"Поздно"}`)
	wantProblem(t, rec, http.StatusServiceUnavailable, "UPSTREAM_UNAVAILABLE")
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("нет Retry-After")
	}
	if e.changeCalls() != 0 {
		t.Fatal("ChangeConfig вызван после истечения срока")
	}
	if r := e.record(t, patchCamera); r.Pending != nil || unitver.Version(r) != version {
		t.Fatalf("захват не снят или версия сменилась: pending %v версия %q", r.Pending, unitver.Version(r))
	}
}

// Второй экземпляр со своим кэшем на том же NGP (чередователь К-1).
func (e *patchEnv) secondInstance(t *testing.T) http.Handler {
	t.Helper()
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	h, _ := newTestServerWith(t, Deps{
		Conn: e.conn, Sessions: NewDevLogin(e.conn, "root", devPassword, time.Now),
		IndexSource: NewLiveIndexSource(cache, e.conn, e.versions, nil),
		Writer:      &UnitWriter{NGP: e.conn, Versions: e.versions, Instance: "test-b", Publisher: &recordingPublisher{}, Operations: e.records},
	})
	return h
}

// Правка через А сразу видна в GET через Б, хотя событие NGP до Б ещё не дошло
// (../consolem/tests/api-hardware.js:42 читает через другой экземпляр).
func TestGetOnOtherInstanceSeesWrite(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	b := e.secondInstance(t)
	read := func(h http.Handler) (string, string) {
		rec := doReq(h, http.MethodGet, "/units/"+patchCamera, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET: %d %s", rec.Code, rec.Body)
		}
		var unit map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &unit)
		name, _ := unit["name"].(string)
		return name, strings.Trim(rec.Header().Get("ETag"), `"`)
	}
	_, before := read(b) // индекс Б построен до правки
	_, version := e.get(t, patchCamera)
	if version != before {
		t.Fatalf("версии экземпляров разошлись до правки: %q и %q", version, before)
	}
	rec := e.patch(patchCamera, version, `{"name":"Через А"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	name, got := read(b)
	if want := strings.Trim(rec.Header().Get("ETag"), `"`); name != "Через А" || got != want {
		t.Fatalf("Б: name %q версия %q, ожидали «Через А» и %q", name, got, want)
	}
}

// Повтор ../consolem/tests/api-hardware.js:126-134 с версией из GET: тест consolem берёт версию
// из набора ("1") и до записи не доходит.
func TestPatchNullIdentifierLoginPassword(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	rec := e.patch(patchCamera, version, `{"properties":{"identifier":null,"login":"admin","password":"s3cret-not-real"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	var d struct {
		Version    string          `json:"version"`
		Properties map[string]any  `json:"properties"`
		Secrets    map[string]bool `json:"secrets"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &d)
	// Б1-2: identifier после null не пропадает — NGP читает номер объекта (TestPatchIdentifierWritesDevice).
	if _, ok := d.Properties["password"]; ok || d.Properties["login"] != "admin" || !d.Secrets["password"] || d.Secrets["login"] {
		t.Fatalf("login %v, secrets %v, password в properties: %v", d.Properties["login"], d.Secrets, ok)
	}
	rec = e.patch(patchCamera, d.Version, `{"properties":{"password":null}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH password null: %d %s", rec.Code, rec.Body)
	}
	d.Secrets = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &d)
	if d.Secrets["password"] {
		t.Fatal("пароль не снят")
	}
}

// История не записалась ни с одной попытки (К1-3): правка камеры уже в NGP, поэтому PATCH
// отвечает 200, захват снят, версия поднята; следующая правка не получает 409 BUSY.
func TestPatchHistoryConflictReleasesCapture(t *testing.T) {
	for name, body := range map[string]string{
		"только short":   `{"properties":{"short":"ИС"}}`,
		"с ChangeConfig": `{"name":"Без истории"}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
			e.ngp.historyConflict = true
			_, version := e.get(t, patchCamera)
			_, n := versionN(t, version)
			rec := e.patch(patchCamera, version, body)
			if rec.Code != http.StatusOK {
				t.Fatalf("PATCH: %d %s, ожидали 200", rec.Code, rec.Body)
			}
			r := e.record(t, patchCamera)
			if r.Pending != nil || r.N != n+1 {
				t.Fatalf("запись: n %d pending %v, ожидали n=%d без захвата", r.N, r.Pending, n+1)
			}
			if got := strings.Trim(rec.Header().Get("ETag"), `"`); got != unitver.Version(r) {
				t.Fatalf("ETag %q, запись %q", got, unitver.Version(r))
			}
			e.ngp.historyConflict = false
			if again := e.patch(patchCamera, unitver.Version(r), `{"properties":{"short":"СН"}}`); again.Code != http.StatusOK {
				t.Fatalf("следующий PATCH: %d %s", again.Code, again.Body)
			}
		})
	}
}

// Б1-2 (решение владельца 2026-11-30): номер одноканальной камеры — display_id устройства, номер
// канала очищается. Пустой номер NGP у устройства не хранит: после null читается номер объекта
// DeviceIpint.<N> (../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:2193-2196, :2232-2237).
func TestPatchIdentifierWritesDevice(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	rec := e.patch(patchCamera, version, `{"properties":{"identifier":"77"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH 77: %d %s", rec.Code, rec.Body)
	}
	var device string
	e.ngp.mu.Lock()
	for _, change := range e.ngp.changed {
		switch change.Type {
		case "DeviceIpint":
			if change.Props["display_id"] == "77" {
				device = change.UID
			}
		case "VideoChannel":
			if value, ok := change.Props["display_id"]; ok && value != "" {
				t.Errorf("номер канала %v, ожидали пустой", value)
			}
		}
	}
	e.ngp.mu.Unlock()
	if device == "" {
		t.Fatalf("display_id=77 устройству не записан: %+v", e.ngp.changed)
	}
	body, version := e.get(t, patchCamera)
	if got := body["properties"].(map[string]any)["identifier"]; got != "77" {
		t.Fatalf("identifier после записи %v, ожидали 77", got)
	}
	if rec := e.patch(patchCamera, version, `{"properties":{"identifier":null}}`); rec.Code != http.StatusOK {
		t.Fatalf("PATCH null: %d %s", rec.Code, rec.Body)
	}
	body, _ = e.get(t, patchCamera)
	want := device[strings.LastIndex(device, ".")+1:]
	if got := body["properties"].(map[string]any)["identifier"]; got != want {
		t.Fatalf("identifier после null %v, ожидали номер объекта %s", got, want)
	}
}
