package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mmexport "configurator-backend/gen/ngp/axxonsoft/bl/mmexport"
	"configurator-backend/internal/exports"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

func exportReviewJob(t *testing.T) (*patchEnv, exports.Job) {
	t.Helper()
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	rec := httptest.NewRecorder()
	e.server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/export-delay", strings.NewReader(`{"ms":0}`)))
	to := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	created := doReq(e.h, http.MethodPost, "/exports", exportHTTPBody(to.Add(-time.Hour), to))
	if created.Code != http.StatusAccepted {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	var job exports.Job
	if err := json.Unmarshal(created.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	job = finishHTTPExport(t, e, job.ID)
	linkRec := doReq(e.h, http.MethodPost, fmt.Sprintf("/exports/%s/files/%s/link", job.ID, job.Files[0].ID), "")
	if linkRec.Code != http.StatusOK {
		t.Fatalf("link: %d %s", linkRec.Code, linkRec.Body)
	}
	var link exports.Link
	if err := json.Unmarshal(linkRec.Body.Bytes(), &link); err != nil {
		t.Fatal(err)
	}
	job.Files[0].Name = link.URL
	return e, job
}

func TestExportLinkForwardedPrefix(t *testing.T) {
	e, job := exportReviewJob(t)
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/exports/%s/files/%s/link", job.ID, job.Files[0].ID), nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "ui.example")
	req.Header.Set("X-Forwarded-Prefix", "/backend")
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("link: %d %s", rec.Code, rec.Body)
	}
	var link exports.Link
	if err := json.Unmarshal(rec.Body.Bytes(), &link); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(link.URL, "https://ui.example/backend/exports/") {
		t.Fatalf("url = %q", link.URL)
	}
}

func TestExportHeadAndRangeAtSize(t *testing.T) {
	e, job := exportReviewJob(t)
	url := job.Files[0].Name
	before := e.server.Calls()[mmexport.ExportService_DownloadFile_FullMethodName]
	head := doReq(e.h, http.MethodHead, url, "")
	after := e.server.Calls()[mmexport.ExportService_DownloadFile_FullMethodName]
	if head.Code != http.StatusOK || head.Header().Get("Content-Length") != "262161" {
		t.Fatalf("HEAD: %d headers=%v", head.Code, head.Header())
	}
	if after != before {
		t.Fatalf("HEAD открыл DownloadFile: %d → %d", before, after)
	}
	req := httptest.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Range", "bytes=262161-262161")
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestedRangeNotSatisfiable || rec.Header().Get("Content-Range") != "bytes */262161" {
		t.Fatalf("range at size: %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body)
	}
}
