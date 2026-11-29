package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/standreset"
)

func newTreeIntegration(t *testing.T, f *restartableFake) (http.Handler, IndexSource, Sessions) {
	t.Helper()
	conn := f.conn(t)
	sessions := NewDevLogin(conn, "root", devPassword, time.Now)
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	source := NewIndexSource(cache, conn)
	h, _ := newTestServerWith(t, Deps{Conn: conn, Sessions: sessions, IndexSource: source})
	return h, source, sessions
}

func stopTreeFake(t *testing.T, f *restartableFake) {
	t.Helper()
	f.mu.Lock()
	stop := f.stop
	f.stop = nil
	f.mu.Unlock()
	if stop != nil {
		stop()
	}
	t.Cleanup(func() {
		f.mu.Lock()
		stop := f.stop
		f.mu.Unlock()
		if stop != nil {
			stop()
		}
	})
}

func TestIndexRebuiltAfterResetOnOtherInstance(t *testing.T) {
	var f restartableFake
	f.start(t)
	defer stopTreeFake(t, &f)
	ctl := httptest.NewServer(f.server.ControlHandler())
	defer ctl.Close()
	stand := standreset.HTTP{URL: ctl.URL}
	newHandler := func() http.Handler {
		conn := f.conn(t)
		sessions := NewStandDevLogin(conn, "root", devPassword, ActAsPasswords{}, time.Now, stand)
		cache := index.NewCache(time.Now)
		t.Cleanup(cache.Close)
		h, _ := newTestServerWith(t, Deps{
			Conn: conn, Sessions: sessions, IndexSource: NewIndexSource(cache, conn),
			Tests: TestSupport{Enabled: true, Resetter: stand},
		})
		return h
	}
	handlerA := newHandler()
	handlerB := newHandler()
	const cameraUID = "30000013-0000-4000-8000-000000000000"
	target := "/units?ids=" + cameraUID
	items := func(rec *httptest.ResponseRecorder) []json.RawMessage {
		t.Helper()
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		var page struct {
			Items []json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		return page.Items
	}
	if got := items(doReq(handlerB, http.MethodGet, target, "")); len(got) != 1 {
		t.Fatalf("до сброса видно %d камер, ожидали 1", len(got))
	}
	rec := doReq(handlerA, http.MethodPost, "/test/reset",
		`{"fixture":"one-domain","freezeClock":false,"fixturePatch":{"stand":{"hiddenIds":["`+cameraUID+`"]}}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("сброс: %d %s", rec.Code, rec.Body)
	}
	if got := items(doReq(handlerB, http.MethodGet, target, "")); len(got) != 0 {
		t.Fatalf("после сброса на другом экземпляре видно %d скрытых камер, ожидали 0", len(got))
	}
}

func TestWarmIndexMakesNoRPC(t *testing.T) {
	var f restartableFake
	f.start(t)
	defer stopTreeFake(t, &f)
	h, source, sessions := newTreeIntegration(t, &f)
	if err := WarmIndex(context.Background(), source, sessions); err != nil {
		t.Fatalf("прогрев: %v", err)
	}
	f.server.ResetCalls()

	rec := doReq(h, http.MethodGet, "/tree/children?layout=folders", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("верхний уровень: статус %d, тело %s", rec.Code, rec.Body)
	}
	var root struct {
		Items []struct {
			UID string `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &root); err != nil || len(root.Items) == 0 {
		t.Fatalf("верхний уровень: разбор %v, items %d", err, len(root.Items))
	}
	uid := root.Items[0].UID
	for _, target := range []string{
		"/tree/paths?layout=folders&ids=" + url.QueryEscape(uid),
		"/units?limit=1",
		"/units/" + url.PathEscape(uid),
	} {
		rec := doReq(h, http.MethodGet, target, "")
		if rec.Code != http.StatusOK {
			t.Errorf("%s: статус %d, тело %s", target, rec.Code, rec.Body)
		}
	}
	for method, count := range f.server.Calls() {
		t.Errorf("после прогрева %s: %d RPC, ожидали 0", method, count)
	}
}

func TestStreamsUnderCamera(t *testing.T) {
	var f restartableFake
	f.start(t)
	defer stopTreeFake(t, &f)
	h, source, sessions := newTreeIntegration(t, &f)
	if err := WarmIndex(context.Background(), source, sessions); err != nil {
		t.Fatalf("прогрев: %v", err)
	}
	f.server.ResetCalls()

	const cameraUID = "30000013-0000-4000-8000-000000000000"
	rec := doReq(h, http.MethodGet, "/units?parentId="+cameraUID+"&implements="+url.QueryEscape("vms.stream/1"), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("статус %d, тело %s", rec.Code, rec.Body)
	}
	body := decodeHandlerResponse(t, rec, "listUnits")
	items := body["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("потоков = %d, ожидали 2", len(items))
	}
	for i, want := range []string{"main", "sub"} {
		item := items[i].(map[string]any)
		properties := item["properties"].(map[string]any)
		if properties["streamId"] != want || item["parentId"] != cameraUID || item["kind"] != "stream" {
			t.Errorf("поток %d = %#v", i, item)
		}
		rec := doReq(h, http.MethodGet, "/units/"+url.PathEscape(item["uid"].(string)), "")
		if rec.Code != http.StatusOK {
			t.Errorf("карточка потока %s: статус %d, тело %s", want, rec.Code, rec.Body)
		}
	}
	for method, count := range f.server.Calls() {
		t.Errorf("после прогрева %s: %d RPC, ожидали 0", method, count)
	}
}

// Потоков нет ни в одной раскладке (hide vms.stream/1, контракт 0.26.0): у камеры с одними
// потоками в дереве нет детей и hasChildren: false.
func TestTreeHidesStreams(t *testing.T) {
	var f restartableFake
	f.start(t)
	defer stopTreeFake(t, &f)
	h, _, _ := newTreeIntegration(t, &f)
	const cameraUID = "30000013-0000-4000-8000-000000000000"
	for _, layout := range []string{"folders", "servers", "archives", "detectors"} {
		rec := doReq(h, http.MethodGet, "/tree/children?layout="+layout+"&parentId="+cameraUID, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: статус %d, тело %s", layout, rec.Code, rec.Body)
		}
		for _, item := range decodeHandlerResponse(t, rec, "getTreeChildren")["items"].([]any) {
			if item.(map[string]any)["kind"] == "stream" {
				t.Errorf("%s: поток %v под камерой", layout, item.(map[string]any)["id"])
			}
		}
	}
}

func TestTreeChildrenIncludesFreeServers(t *testing.T) {
	var f restartableFake
	f.start(t)
	defer stopTreeFake(t, &f)
	h, _, _ := newTreeIntegration(t, &f)
	const domainUID = "10000001-0000-4000-8000-000000000000"
	const unallocUID = "unalloc:" + domainUID

	rec := doReq(h, http.MethodGet, "/tree/children?layout=servers&parentId="+domainUID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("дети домена: статус %d, тело %s", rec.Code, rec.Body)
	}
	body := decodeHandlerResponse(t, rec, "getTreeChildren")
	if got := len(body["items"].([]any)); got != 13 {
		t.Fatalf("детей домена = %d, ожидали 12 серверов и unalloc", got)
	}
	if body["parentCount"] != float64(13) {
		t.Errorf("parentCount = %#v, ожидали 13", body["parentCount"])
	}
	unalloc := responseItemByID(t, body, "id", unallocUID)
	if unalloc["kind"] != "unalloc" || unalloc["hasChildren"] != true {
		t.Errorf("unalloc = %#v, ожидали kind=unalloc и hasChildren=true", unalloc)
	}

	rec = doReq(h, http.MethodGet, "/tree/children?layout=servers&parentId="+url.QueryEscape(unallocUID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("дети unalloc: статус %d, тело %s", rec.Code, rec.Body)
	}
	body = decodeHandlerResponse(t, rec, "getTreeChildren")
	items := body["items"].([]any)
	if len(items) != 12 || body["parentCount"] != float64(12) {
		t.Fatalf("детей unalloc = %d, parentCount = %#v, ожидали 12", len(items), body["parentCount"])
	}
	for _, raw := range items {
		node := raw.(map[string]any)
		if node["kind"] != "server" || node["parentId"] != unallocUID || node["hasChildren"] != false {
			t.Errorf("свободный узел = %#v, ожидали server без детей под unalloc", node)
		}
	}
}

func TestTreeWhenNGPDown(t *testing.T) {
	t.Run("без индекса", func(t *testing.T) {
		var f restartableFake
		f.start(t)
		h, _, _ := newTreeIntegration(t, &f)
		stopTreeFake(t, &f)
		start := time.Now()
		rec := doReq(h, http.MethodGet, "/tree/children?layout=folders", "")
		wantProblem(t, rec, http.StatusServiceUnavailable, "UPSTREAM_UNAVAILABLE")
		if elapsed := time.Since(start); elapsed > 3500*time.Millisecond {
			t.Fatalf("ответ занял %v, предел 3,5 с", elapsed)
		}
	})
	t.Run("с прогретым индексом", func(t *testing.T) {
		var f restartableFake
		f.start(t)
		defer stopTreeFake(t, &f)
		h, source, sessions := newTreeIntegration(t, &f)
		if err := WarmIndex(context.Background(), source, sessions); err != nil {
			t.Fatalf("прогрев: %v", err)
		}
		stopTreeFake(t, &f)
		rec := doReq(h, http.MethodGet, "/tree/children?layout=folders", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус %d, тело %s", rec.Code, rec.Body)
		}
	})
}

func TestNoSecretInResponses(t *testing.T) {
	var f restartableFake
	f.start(t)
	defer stopTreeFake(t, &f)
	h, source, sessions := newTreeIntegration(t, &f)
	if err := WarmIndex(context.Background(), source, sessions); err != nil {
		t.Fatalf("прогрев: %v", err)
	}
	check := func(rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != http.StatusOK {
			t.Fatalf("статус %d, тело %s", rec.Code, rec.Body)
		}
		// Логины камеры и тома NAS — не секрет (ADR-018, правки 1.1 и Т1и); пароли — секрет.
		for _, secret := range []string{"fake-volume-secret", "fake-camera-secret"} {
			if strings.Contains(rec.Body.String(), secret) {
				t.Fatalf("в ответе найден секрет: %s", rec.Body.String())
			}
		}
	}

	var units struct {
		Items []struct {
			UID string `json:"uid"`
		} `json:"items"`
	}
	rec := doReq(h, http.MethodGet, "/units?limit=1000", "")
	check(rec)
	if err := json.Unmarshal(rec.Body.Bytes(), &units); err != nil {
		t.Fatal(err)
	}
	for _, unit := range units.Items {
		check(doReq(h, http.MethodGet, "/units/"+url.PathEscape(unit.UID), ""))
	}
	// ADR-018, правка Т1и: логин тома NAS виден, пароль — только признаком в secrets.
	volume := doReq(h, http.MethodGet, "/units/60000022-0000-4000-8000-000000000000", "")
	if !strings.Contains(volume.Body.String(), `"login":"fake-user"`) || !strings.Contains(volume.Body.String(), `"secrets":{"password":true}`) {
		t.Fatalf("том NAS: %s", volume.Body.String())
	}

	for _, layout := range []string{"folders", "servers", "archives", "detectors"} {
		queue := []string{""}
		seen := map[string]bool{}
		for len(queue) > 0 {
			parent := queue[0]
			queue = queue[1:]
			if seen[parent] {
				continue
			}
			seen[parent] = true
			target := "/tree/children?layout=" + layout + "&limit=1000"
			if parent != "" {
				target += "&parentId=" + url.QueryEscape(parent)
			}
			rec := doReq(h, http.MethodGet, target, "")
			check(rec)
			var page struct {
				Items []struct {
					UID         string `json:"id"`
					HasChildren bool   `json:"hasChildren"`
				} `json:"items"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
				t.Fatal(err)
			}
			for _, item := range page.Items {
				if item.HasChildren {
					queue = append(queue, item.UID)
				}
			}
		}
	}
}

func TestWarnDanglingLogsOnlyFirstFiveUIDs(t *testing.T) {
	groups := []string{"group-1", "group-2", "group-3", "group-4", "group-5", "group-6"}
	idx, err := index.Build(index.Snapshot{
		Domain:  index.Domain{UID: "domain", Name: "Домен"},
		Cameras: []index.Camera{{AccessPoint: "camera", DeviceID: "device", GroupIDs: groups}},
	})
	if err != nil {
		t.Fatal(err)
	}
	logs := captureIndexLogs(t)
	warnDangling(idx)
	out := logs.String()
	if strings.Count(out, `"level":"WARN"`) != 1 || !strings.Contains(out, `"count":7`) {
		t.Fatalf("неожиданный WARN: %s", out)
	}
	if strings.Contains(out, "group-6") || strings.Contains(out, "domain.Camera") {
		t.Fatalf("в журнал попали лишние записи или типы: %s", out)
	}
	if got := strings.Count(out, " -> "); got != 5 {
		t.Fatalf("записей uid = %d, ожидали 5: %s", got, out)
	}
}

type failedSnapshotSource struct{}

func (failedSnapshotSource) ListUnitsStream(context.Context, []string, int32) ([]ngp.Unit, []string, []string, error) {
	return nil, nil, nil, errors.New("чтение не удалось")
}
func (failedSnapshotSource) EnumerateNodes(context.Context) ([]ngp.NodeInfo, error) {
	return nil, nil
}
func (failedSnapshotSource) ListGroups(context.Context) ([]ngp.Group, error) {
	return nil, nil
}
func (failedSnapshotSource) ListCameras(context.Context, int32) ([]ngp.Camera, error) {
	return nil, nil
}
func (failedSnapshotSource) ListUnitsByAccessPointsStream(context.Context, []string, int32) ([]ngp.Unit, []string, []string, error) {
	return nil, nil, nil, nil
}

func TestIndexSourceBuildFailureWarnsWithoutToken(t *testing.T) {
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	source := NewIndexSource(cache, failedSnapshotSource{})
	logs := captureIndexLogs(t)
	_, err := source.Index(context.Background(), ngp.Session{UserID: "user", Token: "secret-token"})
	if err == nil {
		t.Fatal("ожидали ошибку построения")
	}
	out := logs.String()
	if !strings.Contains(out, `"level":"WARN"`) || !strings.Contains(out, "не удалось построить индекс") {
		t.Fatalf("нет WARN о построении: %s", out)
	}
	if strings.Contains(out, "secret-token") {
		t.Fatalf("токен попал в журнал: %s", out)
	}
}

func captureIndexLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	previous := slog.Default()
	var logs bytes.Buffer
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}

// TestCameraCardFromFakeNGP — карточка камеры через индекс на поддельном NGP: свойства по таблице
// источников, привязка к хранилищу (day_depth → retentionDays), основной поток, признак пароля.
func TestCameraCardFromFakeNGP(t *testing.T) {
	var f restartableFake
	f.start(t)
	defer stopTreeFake(t, &f)
	h, source, sessions := newTreeIntegration(t, &f)
	if err := WarmIndex(context.Background(), source, sessions); err != nil {
		t.Fatalf("прогрев: %v", err)
	}

	const cameraUID = "30000013-0000-4000-8000-000000000000"
	rec := doReq(h, http.MethodGet, "/units/"+cameraUID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("статус %d, тело %s", rec.Code, rec.Body)
	}
	body := decodeHandlerResponse(t, rec, "getUnit")
	properties := body["properties"].(map[string]any)
	if properties["retentionDays"] != float64(45) {
		t.Errorf("retentionDays = %#v, ожидали 45 из ArchiveContext.day_depth", properties["retentionDays"])
	}
	for _, name := range []string{"fps", "res", "codec"} {
		if properties[name] == nil {
			t.Errorf("нет свойства основного потока %q: %v", name, properties)
		}
	}
	if _, ok := properties["password"]; ok {
		t.Error("пароль попал в properties")
	}
}
