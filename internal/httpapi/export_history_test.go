package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"configurator-backend/internal/exports"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

func TestExportGapPartialAndFrames(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	delay := httptest.NewRecorder()
	e.server.ControlHandler().ServeHTTP(delay, httptest.NewRequest(http.MethodPost, "/control/export-delay", strings.NewReader(`{"ms":0}`)))
	if delay.Code != http.StatusNoContent {
		t.Fatalf("export delay: %d", delay.Code)
	}
	grid := time.Now().UTC().Truncate(4 * time.Hour)
	fullFrom, fullTo := grid.Add(-20*time.Hour+10*time.Minute), grid.Add(-20*time.Hour+40*time.Minute)
	gapFrom, gapTo := grid.Add(-21*time.Hour+5*time.Minute), grid.Add(-20*time.Hour-5*time.Minute)
	checkRec := doReq(e.h, http.MethodPost, "/exports/check", exportHTTPBody(fullFrom, fullTo))
	if checkRec.Code != http.StatusOK {
		t.Fatalf("check full: %d %s", checkRec.Code, checkRec.Body)
	}
	var check exports.CheckResult
	if err := json.Unmarshal(checkRec.Body.Bytes(), &check); err != nil || !check.Ok || len(check.NoRecording) != 0 {
		t.Fatalf("full check = %+v err=%v", check, err)
	}
	gapRec := doReq(e.h, http.MethodPost, "/exports/check", exportHTTPBody(gapFrom, gapTo))
	if err := json.Unmarshal(gapRec.Body.Bytes(), &check); err != nil {
		t.Fatal(err)
	}
	if check.Ok || len(check.Errors) != 1 || check.Errors[0].Code != "NO_RECORDING" || check.Errors[0].Field != "/periods/0" || len(check.NoRecording) != 1 {
		t.Fatalf("gap check = %+v", check)
	}
	halfFrom, halfTo := grid.Add(-20*time.Hour-30*time.Minute), grid.Add(-20*time.Hour+30*time.Minute)
	created := doReq(e.h, http.MethodPost, "/exports", exportHTTPBody(halfFrom, halfTo))
	if created.Code != http.StatusAccepted {
		t.Fatalf("half create: %d %s", created.Code, created.Body)
	}
	var job exports.Job
	if err := json.Unmarshal(created.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	finished := finishHTTPExport(t, e, job.ID)
	if finished.State != "done" || !finished.Parts[0].Partial {
		t.Fatalf("half = %+v", finished)
	}
	frameBody := fmt.Sprintf(`{"mode":"frame","cameras":[{"uid":%q}],"at":%q,"format":"jpg"}`, patchCamera, fullFrom.Format(time.RFC3339))
	frame := doReq(e.h, http.MethodPost, "/exports", frameBody)
	if frame.Code != http.StatusAccepted {
		t.Fatalf("frame: %d %s", frame.Code, frame.Body)
	}
	if err := json.Unmarshal(frame.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	finished = finishHTTPExport(t, e, job.ID)
	if finished.State != "done" || len(finished.Files) != 1 || finished.Files[0].MediaType != "image/jpeg" {
		t.Fatalf("frame = %+v", finished)
	}
	noFrame := doReq(e.h, http.MethodPost, "/exports", fmt.Sprintf(`{"mode":"frame","cameras":[{"uid":%q}],"at":%q,"format":"jpg"}`, patchCamera, gapFrom.Format(time.RFC3339)))
	if noFrame.Code != http.StatusUnprocessableEntity || !strings.Contains(noFrame.Body.String(), "NO_RECORDING") {
		t.Fatalf("no frame: %d %s", noFrame.Code, noFrame.Body)
	}
	liveOffline := doReq(e.h, http.MethodPost, "/exports", `{"mode":"frame","source":"live","cameras":[{"uid":"30000038-0000-4000-8000-000000000000"}],"format":"jpg"}`)
	if liveOffline.Code != http.StatusConflict || !strings.Contains(liveOffline.Body.String(), "DEVICE_OFFLINE") {
		t.Fatalf("live offline: %d %s", liveOffline.Code, liveOffline.Body)
	}
	two := doReq(e.h, http.MethodPost, "/exports", fmt.Sprintf(`{"mode":"frame","cameras":[{"uid":%q},{"uid":"30000041-0000-4000-8000-000000000000"}],"at":%q,"format":"jpg"}`, patchCamera, fullFrom.Format(time.RFC3339)))
	if two.Code != http.StatusUnprocessableEntity || !strings.Contains(two.Body.String(), "NOT_SUPPORTED") {
		t.Fatalf("two frames: %d %s", two.Code, two.Body)
	}
}
