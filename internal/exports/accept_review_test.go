package exports

import (
	"errors"
	"testing"
	"time"

	"configurator-backend/internal/problem"
)

// Задание, которое началось и кончилось между проходами наблюдателя, всё равно даёт событие его потокам.
func TestExportObserverPublishesFastFinish(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	publisher := &exportPublisherFake{}
	observer := fixture.service("B", publisher)
	if err := observer.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	owner := fixture.service("A", nil)
	job, err := owner.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	if finished := finishExportForTest(t, owner, fixture.client, job); finished.State != "done" {
		t.Fatalf("state = %s", finished.State)
	}
	for range 2 {
		if err := observer.Poll(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if got := publisher.count("export.finished"); got != 1 {
		t.Fatalf("export.finished = %d, ждали 1", got)
	}
}

// Пропавшая сессия неудачной части не уносит готовые файлы остальных камер.
func TestExportTouchIgnoresFailedParts(t *testing.T) {
	fixture := newExportServiceFixture()
	service := fixture.service("A", nil)
	record, client := reviewZIPRecord(t, "file.mkv", "file.mkv")
	fixture.client.sessions = client.sessions
	delete(fixture.client.sessions, record.Parts[1].Session)
	record.Parts[1].State, record.Parts[1].Code, record.Parts[1].Files = "fail", "unreachable", nil
	record.ZIP, record.State, record.By, record.ByID = nil, "done", "user", "id-user"
	record.Files = buildFiles(&record)
	if _, conflict, err := service.writeJob(t.Context(), record); err != nil || conflict {
		t.Fatalf("conflict=%v err=%v", conflict, err)
	}
	record, _, err := service.readJob(t.Context(), record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.touchJob(t.Context(), record); err != nil {
		t.Fatal(err)
	}
	record, _, err = service.readJob(t.Context(), record.ID)
	if err != nil || record.State != "done" || len(record.Files) != 1 {
		t.Fatalf("state=%s files=%d err=%v", record.State, len(record.Files), err)
	}
}

// Номер добавляется только второму файлу одной части; камеры зовутся так, как обещала проверка заказа.
func TestExportPlainFileNamesPerCamera(t *testing.T) {
	record, _ := reviewZIPRecord(t, "file.mkv", "file.mkv")
	record.ZIP = nil
	files := buildFiles(&record)
	if len(files) != 2 || files[0].Name != "camera-1.mkv" || files[1].Name != "camera-2.mkv" || files[0].ID == files[1].ID {
		t.Fatalf("files = %+v", files)
	}
	record, _ = reviewZIPRecord(t, "file.srt")
	record.ZIP = nil
	record.Parts[0].Files = append(record.Parts[0].Files, rawFileRecord{Path: "file.avi", Size: 5}, rawFileRecord{Path: "part.avi", Size: 5})
	files = buildFiles(&record)
	if len(files) != 3 || files[0].Name != "camera-1.srt" || files[1].Name != "camera-1.avi" || files[2].Name != "camera-1-2.avi" {
		t.Fatalf("files = %+v", files)
	}
}

func TestExportZipKeyLimitDropsFile(t *testing.T) {
	record, _ := reviewZIPRecord(t, "file.mkv")
	record.ZIP.Entries = nil
	if files := buildFiles(&record); len(files) != 0 {
		t.Fatalf("files = %+v", files)
	}
}

// Истёкшее задание без неудачных частей повторить нельзя: 409 NOT_RUNNABLE (openapi, retryExport).
func TestExportRetryExpiredWithoutFailures(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	job, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	finished := finishExportForTest(t, service, fixture.client, job)
	fixture.now = finished.ExpiresAt.Add(time.Second)
	if _, err := service.Get(t.Context(), exportTestSession(), job.ID); err != nil {
		t.Fatal(err)
	}
	_, err = service.Retry(t.Context(), exportTestSession(), job.ID, RetryRequest{}, PolicyOverride{})
	var p *problem.Problem
	if !errors.As(err, &p) || p.Code != "NOT_RUNNABLE" {
		t.Fatalf("retry = %v", err)
	}
}
