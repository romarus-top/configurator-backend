package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"configurator-backend/internal/exports"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

func exportHTTPBody(from, to time.Time) string {
	return fmt.Sprintf(`{"mode":"video","cameras":[{"uid":%q}],"periods":[{"from":%q,"to":%q}],"format":"mkv","idempotencyKey":"http-key"}`,
		patchCamera, from.Format(time.RFC3339), to.Format(time.RFC3339))
}

func finishHTTPExport(t *testing.T, e *patchEnv, id string) exports.Job {
	t.Helper()
	for i := 0; i < 2; i++ {
		if err := e.exports.Poll(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	rec := doReq(e.h, http.MethodGet, "/exports/"+id, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET export: %d %s", rec.Code, rec.Body)
	}
	var job exports.Job
	if err := json.Unmarshal(rec.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	return job
}

func TestCreateExportHTTP202AndRange(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	rec := httptest.NewRecorder()
	e.server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/export-delay", strings.NewReader(`{"ms":0}`)))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("export delay: %d", rec.Code)
	}
	to := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	from := to.Add(-time.Hour)
	body := exportHTTPBody(from, to)
	created := doReq(e.h, http.MethodPost, "/exports", body)
	if created.Code != http.StatusAccepted {
		t.Fatalf("POST /exports: %d %s", created.Code, created.Body)
	}
	var job exports.Job
	if err := json.Unmarshal(created.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	if job.State != "queued" || job.Parts[0].State != "wait" || created.Header().Get("Location") != "/exports/"+job.ID {
		t.Fatalf("created = %+v Location=%q", job, created.Header().Get("Location"))
	}
	repeated := doReq(e.h, http.MethodPost, "/exports", body)
	if repeated.Code != http.StatusAccepted {
		t.Fatalf("repeat: %d %s", repeated.Code, repeated.Body)
	}
	var same exports.Job
	if err := json.Unmarshal(repeated.Body.Bytes(), &same); err != nil || same.ID != job.ID {
		t.Fatalf("repeat id = %s, want %s", same.ID, job.ID)
	}
	finished := finishHTTPExport(t, e, job.ID)
	if finished.State != "done" || len(finished.Files) != 1 || finished.Files[0].SizeBytes != 256*1024+17 {
		t.Fatalf("finished = %+v", finished)
	}
	linkRec := doReq(e.h, http.MethodPost, fmt.Sprintf("/exports/%s/files/%s/link", job.ID, finished.Files[0].ID), "")
	if linkRec.Code != http.StatusOK {
		t.Fatalf("link: %d %s", linkRec.Code, linkRec.Body)
	}
	var link exports.Link
	if err := json.Unmarshal(linkRec.Body.Bytes(), &link); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(link.URL)
	if err != nil || !strings.HasPrefix(link.URL, "http://example.com/exports/") {
		t.Fatalf("url = %q", link.URL)
	}
	if _, err := strconv.ParseInt(parsed.Query().Get("expires"), 10, 64); err != nil || parsed.Query().Get("token") == "" {
		t.Fatalf("query = %q", parsed.RawQuery)
	}
	full := doReq(e.h, http.MethodGet, link.URL, "")
	if full.Code != http.StatusOK || full.Body.Len() != 256*1024+17 || full.Header().Get("Accept-Ranges") != "bytes" || !strings.Contains(full.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("full: %d len=%d headers=%v", full.Code, full.Body.Len(), full.Header())
	}
	req := httptest.NewRequest(http.MethodGet, link.URL, nil)
	req.Header.Set("Range", "bytes=13-31")
	ranged := httptest.NewRecorder()
	e.h.ServeHTTP(ranged, req)
	if ranged.Code != http.StatusPartialContent || ranged.Body.Len() != 19 || ranged.Header().Get("Content-Range") != "bytes 13-31/262161" {
		t.Fatalf("range: %d len=%d headers=%v", ranged.Code, ranged.Body.Len(), ranged.Header())
	}
	bad := httptest.NewRequest(http.MethodGet, link.URL, nil)
	bad.Header.Set("Range", "bytes=999999999-")
	badRec := httptest.NewRecorder()
	e.h.ServeHTTP(badRec, bad)
	if badRec.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("bad range: %d %s", badRec.Code, badRec.Body)
	}
}

func TestExportReferenceGrantAndCapabilities(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	reference := doReq(e.h, http.MethodGet, "/exports/reference", "")
	if reference.Code != http.StatusOK || !strings.Contains(reference.Body.String(), `"id":"mkv"`) || !strings.Contains(reference.Body.String(), `"maxActivePerUser":4`) {
		t.Fatalf("reference: %d %s", reference.Code, reference.Body)
	}
	ids := strings.Join([]string{patchCamera, "30000016-0000-4000-8000-000000000000", "30000038-0000-4000-8000-000000000000"}, ",")
	grantRec := doReq(e.h, http.MethodGet, "/me/export?ids="+ids, "")
	if grantRec.Code != http.StatusOK {
		t.Fatalf("grant: %d %s", grantRec.Code, grantRec.Body)
	}
	var grant exports.Grant
	if err := json.Unmarshal(grantRec.Body.Bytes(), &grant); err != nil {
		t.Fatal(err)
	}
	if !grant.Allowed || grant.PasswordRequired || grant.PrivacyForced || len(grant.Devices) != 3 {
		t.Fatalf("grant = %+v", grant)
	}
	want := [][2]bool{{true, true}, {false, false}, {true, false}}
	for i, device := range grant.Devices {
		if got := [2]bool{device.Archive, device.Live}; got != want[i] {
			t.Errorf("device %d = %v", i, got)
		}
	}
	tooMany := strings.Repeat(patchCamera+",", 200) + patchCamera
	if rec := doReq(e.h, http.MethodGet, "/me/export?ids="+tooMany, ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("idsMax: %d %s", rec.Code, rec.Body)
	}
	capsRec := doReq(e.h, http.MethodGet, "/reference", "")
	var body struct {
		Capabilities struct {
			Operations []string `json:"operations"`
			Features   []string `json:"features"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(capsRec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	operations := strings.Join(body.Capabilities.Operations, ",")
	for _, operation := range []string{"getExportGrant", "getExportReference", "checkExport", "listExports", "createExport", "getExport", "deleteExport", "cancelExport", "retryExport", "getExportFileLink"} {
		if !strings.Contains(operations, operation) {
			t.Errorf("нет операции %s", operation)
		}
	}
	features := strings.Join(body.Capabilities.Features, ",")
	for _, feature := range []string{"exportVideo", "exportFrame", "exportLiveFrame", "exportMultiCamera", "exportSingleFile", "exportPassword"} {
		if !strings.Contains(features, feature) {
			t.Errorf("нет feature %s", feature)
		}
	}
	for _, absent := range []string{"exportArea", "exportTranscode", "exportSupervisor"} {
		if strings.Contains(features, absent) {
			t.Errorf("объявлено %s", absent)
		}
	}
}
