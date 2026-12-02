package exports

import (
	"testing"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

func TestExportUnknownArchiveID(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	req := fixture.request()
	req.Cameras[0].ArchiveID = "00000000-0000-4000-8000-000000000000"
	result, err := service.Check(t.Context(), exportTestSession(), cameras, req, PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Errors) == 0 || result.Errors[0].Status != 404 || result.Errors[0].Code != problem.CodeNotFound || result.Errors[0].Field != "/cameras/0/archiveId" {
		t.Fatalf("errors = %+v", result.Errors)
	}
}

func TestExportListOnlyOwnWithoutMine(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	job, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	foreign := []byte(`{"exports":[{"id":"0b6d0c0e-1111-4222-8333-444455556666","state":"done","createdAt":"2026-12-01T10:00:00Z","by":"admin","progress":{"percent":100,"done":1,"total":1},"parts":[],"files":[],"request":{"mode":"video","cameras":[{"uid":"camera-1"}],"periods":[],"format":"mkv"}}]}`)
	if err := service.ImportFixture(t.Context(), foreign); err != nil {
		t.Fatal(err)
	}
	page, err := service.List(t.Context(), exportTestSession(), ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != job.ID {
		t.Fatalf("items = %+v", page.Items)
	}
}

func TestExportActiveLimitUsesUserID(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	service.Limits.MaxActivePerUser = 1
	if _, err := service.Create(t.Context(), ngp.Session{UserID: "id-one", Login: "same"}, cameras, fixture.request(), PolicyOverride{}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Create(t.Context(), ngp.Session{UserID: "id-two", Login: "same"}, cameras, fixture.request(), PolicyOverride{}); err != nil {
		t.Fatal(err)
	}
}

func TestExportReferenceMatchesDeclaredFeatures(t *testing.T) {
	for _, format := range Reference().Formats {
		if len(format.Codecs) != 1 || format.Codecs[0] != "source" {
			t.Errorf("%s codecs = %v", format.ID, format.Codecs)
		}
		if format.SoftTitles || format.Chapters {
			t.Errorf("%s titles/chapters = %v/%v", format.ID, format.SoftTitles, format.Chapters)
		}
	}
}

func TestExportCompletedUnsuccessfulIsPartial(t *testing.T) {
	fixture := newExportServiceFixture()
	fixture.client.succeededFalse = true
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	job, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	finished := finishExportForTest(t, service, fixture.client, job)
	if !finished.Parts[0].Partial {
		t.Fatalf("part = %+v", finished.Parts[0])
	}
}
