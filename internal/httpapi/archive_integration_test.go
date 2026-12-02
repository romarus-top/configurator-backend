package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"configurator-backend/internal/archfetch"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

func TestArchiveFetchOneDomain(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	body := `{"archiveId":"50000001-0000-4000-8000-000000000000","from":"2026-10-01T00:00:00Z","to":"2026-10-10T00:00:00Z"}`
	rec := doReq(e.h, http.MethodPost, "/units/"+patchCamera+"/archive-fetch", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("fetch: %d %s", rec.Code, rec.Body)
	}
	var result archfetch.Result
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Accepted != 0 || len(result.Refused) != 9 {
		t.Fatalf("result = %+v", result)
	}
	for _, refusal := range result.Refused {
		if refusal.Reason != "no_source" {
			t.Fatalf("refusal = %+v", refusal)
		}
	}
}

func TestRecordingDaysOneDomain(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	rec := doReq(e.h, http.MethodGet, "/units/"+patchCamera+"/recording-days", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("days: %d %s", rec.Code, rec.Body)
	}
	var body struct {
		Days []struct {
			Recorded bool `json:"recorded"`
		} `json:"days"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Days) != 31 || body.Days[0].Recorded || !body.Days[30].Recorded {
		t.Fatalf("days = %+v", body.Days)
	}
}

func TestBookmarkKeepDeniedOneDomain(t *testing.T) {
	e := newPatchEnvFixture(t, fakengp.Options{}, unitver.Options{}, []byte(`{"stand":{"keepDenied":true}}`))
	rec := doReq(e.h, http.MethodGet, "/units/"+patchCamera+"/bookmarks", "")
	wantProblem(t, rec, http.StatusForbidden, "PERMISSION_DENIED")
}

func TestBookmarkWithoutOccurredUsesCreationTimeOneDomain(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	rec := doReq(e.h, http.MethodPost, "/units/"+patchCamera+"/bookmarks", `{"note":"сейчас"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var body struct {
		Occurred time.Time `json:"occurred"`
		At       time.Time `json:"at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Occurred.Equal(body.At) {
		t.Fatalf("occurred = %s at = %s", body.Occurred, body.At)
	}
}
