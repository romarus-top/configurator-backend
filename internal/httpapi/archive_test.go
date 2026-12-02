package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"configurator-backend/internal/archfetch"
	"configurator-backend/internal/archview"
	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
)

type archiveNGPFake struct {
	mu           sync.Mutex
	bookmarks    []ngp.Bookmark
	visibleAfter int
	listCalls    int
	backupCalls  int
}

func (f *archiveNGPFake) ArchiveContexts(context.Context, string) ([]ngp.ArchiveContext, error) {
	return []ngp.ArchiveContext{{StorageUID: "primary", IsDefault: true, ConstantRecording: true, Sources: []ngp.ArchiveSource{{AccessPoint: "primary-source"}}}}, nil
}

func (f *archiveNGPFake) History(_ context.Context, source string, from, to time.Time) (ngp.History, error) {
	if source == "offline-source" {
		return ngp.History{Result: "TRY_LATER"}, nil
	}
	return ngp.History{Result: "FULL", Intervals: []ngp.HistoryInterval{{Begin: from.Add(-time.Minute), End: to.Add(time.Minute)}}}, nil
}

func (f *archiveNGPFake) Calendar(_ context.Context, _ string, _, to time.Time) ([]time.Time, error) {
	return []time.Time{to.AddDate(0, 0, -1)}, nil
}

func (f *archiveNGPFake) ListBookmarks(context.Context, time.Time, time.Time, string) ([]ngp.Bookmark, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls++
	if f.listCalls <= f.visibleAfter {
		return nil, nil
	}
	return append([]ngp.Bookmark(nil), f.bookmarks...), nil
}

func (f *archiveNGPFake) CreateBookmark(_ context.Context, input ngp.Bookmark) (ngp.Bookmark, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	input.ID = "bookmark-http"
	input.CreationTime = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	input.UserID = "user-1"
	f.bookmarks = append(f.bookmarks, input)
	return input, nil
}

func (f *archiveNGPFake) UserLogins(context.Context) (map[string]string, error) {
	return map[string]string{"user-1": "root"}, nil
}

func (f *archiveNGPFake) Replications(context.Context, string) ([]ngp.Replication, error) {
	return []ngp.Replication{{StorageUID: "primary", BackupSource: "backup-source"}}, nil
}

func (f *archiveNGPFake) MakeBackup(context.Context, string, []ngp.BackupInterval) (ngp.BackupTask, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.backupCalls++
	return ngp.BackupTask{TaskID: "task"}, nil
}

type archiveKVFake struct {
	mu      sync.Mutex
	record  ngp.KVRecord
	version int
}

func (f *archiveKVFake) KVGet(context.Context, []ngp.KVRecord, bool) ([]ngp.KVRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.record.Key == "" {
		return nil, nil
	}
	f.record.Value = append([]byte(nil), f.record.Value...)
	return []ngp.KVRecord{f.record}, nil
}

func (f *archiveKVFake) KVCommit(_ context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, record := range set {
		if f.record.Key != "" && f.record.Revision != record.Revision {
			return ngp.KVCommitResult{Conflict: true}, nil
		}
	}
	result := ngp.KVCommitResult{}
	for _, record := range set {
		f.version++
		record.Revision = time.Duration(f.version).String()
		f.record = record
		result.Updated = append(result.Updated, ngp.KVRecord{Key: record.Key, Revision: record.Revision})
	}
	return result, nil
}

func archiveTestIndex(t *testing.T) *index.Index {
	t.Helper()
	idx, err := index.Build(index.Snapshot{
		Domain:   index.Domain{UID: "domain", Name: "Домен"},
		Storages: []index.Storage{{UID: "primary", Name: "Основной", AccessPoint: "primary/MultimediaStorage"}},
		Devices: []index.Device{{UID: "device", Embedded: []index.EmbeddedStorage{{
			UID: "device/EmbeddedStorage.0", AccessPoint: "device/MultimediaStorage.0",
		}}}},
		Cameras:   []index.Camera{{AccessPoint: "camera-ap", DeviceID: "device", Name: "Камера", DefaultArchive: "primary", Enabled: true}},
		Detectors: []index.Detector{{UID: "detector", Name: "Детектор", CameraAP: "camera-ap"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func archiveTestHandler(t *testing.T) (http.Handler, *archiveNGPFake) {
	t.Helper()
	client := &archiveNGPFake{visibleAfter: 1}
	view := archview.New(client)
	view.Now = func() time.Time { return time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC) }
	view.PollDelay = time.Millisecond
	fetch := archfetch.New(client, &archiveKVFake{})
	fetch.Now = view.Now
	h, _ := newTestServerWith(t, Deps{
		Sessions:    fixedSessions{session: ngp.Session{UserID: "user-1", Login: "root"}},
		IndexSource: staticIndexSource{idx: archiveTestIndex(t)},
		ArchiveView: view, ArchiveFetch: fetch,
	})
	return h, client
}

func archiveUID() string { return extid.FromNGP("camera-ap") }

func TestArchiveViewCameraUsesEmbeddedAccessPoint(t *testing.T) {
	camera, err := archiveViewCamera(t.Context(), staticIndexSource{idx: archiveTestIndex(t)}, nil,
		ngp.Session{UserID: "user-1"}, archiveUID())
	if err != nil {
		t.Fatal(err)
	}
	if !camera.DeviceArchives["device/MultimediaStorage.0"] {
		t.Fatalf("DeviceArchives = %+v", camera.DeviceArchives)
	}
	if camera.DeviceArchives["device/EmbeddedStorage.0"] {
		t.Fatalf("в карте uid вместо точки доступа: %+v", camera.DeviceArchives)
	}
}

func TestHTTPRecordingDays(t *testing.T) {
	h, _ := archiveTestHandler(t)
	rec := doReq(h, http.MethodGet, "/units/"+archiveUID()+"/recording-days", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("days: %d %s", rec.Code, rec.Body)
	}
	var body struct {
		Days []struct {
			Date     string `json:"date"`
			Recorded bool   `json:"recorded"`
		} `json:"days"`
		Unavailable []any `json:"unavailable"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Days) != 31 || !body.Days[30].Recorded || body.Days[30].Date != "2026-12-02" || len(body.Unavailable) != 0 {
		t.Fatalf("body = %+v", body)
	}
	rec = doReq(h, http.MethodGet, "/units/"+archiveUID()+"/recording-days?from=2026-10-03&to=2026-10-01", "")
	wantProblem(t, rec, 422, "VALIDATION_FAILED")
	assertField(t, rec, "/to")
	rec = doReq(h, http.MethodGet, "/units/"+extid.FromNGP("detector")+"/recording-days", "")
	wantProblem(t, rec, 422, "NOT_SUPPORTED")
	assertField(t, rec, "/kind")
}

func TestHTTPTimelineValidationAndUnavailable(t *testing.T) {
	h, _ := archiveTestHandler(t)
	rec := doReq(h, http.MethodGet, "/units/"+archiveUID()+"/timeline?from=2026-10-02T00:00:00Z&to=2026-10-01T00:00:00Z", "")
	wantProblem(t, rec, 422, "VALIDATION_FAILED")
	assertField(t, rec, "/to")
	rec = doReq(h, http.MethodGet, "/units/00000000-0000-4000-8000-000000000000/timeline", "")
	wantProblem(t, rec, 404, "NOT_FOUND")
	rec = doReq(h, http.MethodGet, "/units/"+archiveUID()+"/timeline?from=2026-10-01T00:00:00Z&to=2026-10-02T00:00:00Z&limit=1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("timeline: %d %s", rec.Code, rec.Body)
	}
	var body struct {
		Items []struct {
			SpanID string `json:"spanId"`
			Fenced bool   `json:"fenced"`
			Epoch  *int   `json:"epoch"`
		} `json:"items"`
		Unavailable []any `json:"unavailable"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Items) != 1 || body.Items[0].SpanID == "" || body.Items[0].Fenced || body.Items[0].Epoch != nil || body.Unavailable == nil {
		t.Fatalf("body = %+v", body)
	}
}

func TestHTTPBookmarksCreateThenList(t *testing.T) {
	h, client := archiveTestHandler(t)
	rec := doReq(h, http.MethodPost, "/units/"+archiveUID()+"/bookmarks", `{"note":"тут","occurred":"2026-10-01T10:00:00Z"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var created struct {
		ID, Type, Occurred, By string
		To                     *time.Time
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.Type != "moment" || created.Occurred != "2026-10-01T10:00:00Z" || created.By != "root" || created.To != nil {
		t.Fatalf("created = %+v", created)
	}
	client.mu.Lock()
	calls := client.listCalls
	client.mu.Unlock()
	if calls < 2 {
		t.Fatalf("visible poll calls = %d", calls)
	}
	rec = doReq(h, http.MethodGet, "/units/"+archiveUID()+"/bookmarks?from=2026-10-01T09:00:00Z&to=2026-10-01T11:00:00Z", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var page struct{ Items []struct{ Note string } }
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || len(page.Items) != 1 || page.Items[0].Note != "тут" {
		t.Fatalf("page = %+v, err = %v", page, err)
	}
	for _, body := range []string{`{"note":" "}`, `{"note":"x","type":"span","occurred":"2026-10-01T10:00:00Z"}`, `{"note":"x","occurred":"2026-10-01T10:00:00Z","to":"2026-10-01T11:00:00Z"}`} {
		rec = doReq(h, http.MethodPost, "/units/"+archiveUID()+"/bookmarks", body)
		wantProblem(t, rec, 422, "VALIDATION_FAILED")
	}
}

func TestHTTPArchiveFetch(t *testing.T) {
	h, client := archiveTestHandler(t)
	body := `{"archiveId":"` + extid.FromNGP("primary") + `","from":"2026-10-01T00:00:00Z","to":"2026-10-10T00:00:00Z"}`
	rec := doReq(h, http.MethodPost, "/units/"+archiveUID()+"/archive-fetch", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("fetch: %d %s", rec.Code, rec.Body)
	}
	var result archfetch.Result
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Accepted != 7 || len(result.Refused) != 2 || result.Refused[0].Reason != "per_person" {
		t.Fatalf("result = %+v", result)
	}
	client.mu.Lock()
	calls := client.backupCalls
	client.mu.Unlock()
	if calls != 7 {
		t.Fatalf("MakeBackup calls = %d", calls)
	}
	rec = doReq(h, http.MethodPost, "/units/"+archiveUID()+"/archive-fetch", `{"archiveId":"other","from":"2026-10-01T00:00:00Z","to":"2026-10-02T00:00:00Z"}`)
	wantProblem(t, rec, http.StatusConflict, "NO_PRIMARY")
	rec = doReq(h, http.MethodPost, "/units/"+archiveUID()+"/archive-fetch", `{"archiveId":"`+extid.FromNGP("primary")+`","from":"2026-10-02T00:00:00Z","to":"2026-10-01T00:00:00Z"}`)
	wantProblem(t, rec, 422, "VALIDATION_FAILED")
	assertField(t, rec, "/to")
}
