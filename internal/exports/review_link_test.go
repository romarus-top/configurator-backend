package exports

import (
	"errors"
	"io"
	"net/url"
	"strconv"
	"testing"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

func TestExportOpenUsesTokenNotAuthorSession(t *testing.T) {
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
	parsed, err := url.Parse(link.URL)
	if err != nil {
		t.Fatal(err)
	}
	expiresUnix, err := strconv.ParseInt(parsed.Query().Get("expires"), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	download, err := service.Open(t.Context(), ngp.Session{}, job.ID, finished.Files[0].ID, expiresUnix, parsed.Query().Get("token"), 0)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(download.Reader)
	download.Reader.Close()
	if err != nil || len(data) == 0 {
		t.Fatalf("download: len=%d err=%v", len(data), err)
	}
	if _, err := service.Open(t.Context(), ngp.Session{}, job.ID, finished.Files[0].ID, expiresUnix, "wrong", 0); err == nil {
		t.Fatal("неверный токен принят")
	} else {
		var p *problem.Problem
		if !errors.As(err, &p) || p.Status != 403 {
			t.Fatalf("wrong token = %v", err)
		}
	}
	fixture.now = fixture.now.Add(121 * time.Second)
	if _, err := service.Open(t.Context(), ngp.Session{}, job.ID, finished.Files[0].ID, expiresUnix, parsed.Query().Get("token"), 0); err == nil {
		t.Fatal("просроченный токен принят")
	} else {
		var p *problem.Problem
		if !errors.As(err, &p) || p.Status != 410 || p.Code != "EXPORT_EXPIRED" {
			t.Fatalf("expired = %v", err)
		}
	}
}
