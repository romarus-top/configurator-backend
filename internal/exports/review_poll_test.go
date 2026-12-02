package exports

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

func TestExportPollContinuesAfterAuthorError(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	var logs bytes.Buffer
	service := fixture.service("A", nil)
	service.Log = slog.New(slog.NewTextHandler(&logs, nil))
	service.Do = func(ctx context.Context, login string, fn func(context.Context, ngp.Session) error) error {
		if login == "bad" {
			return errors.New("author unavailable")
		}
		return fn(ctx, ngp.Session{UserID: "id-" + login, Login: login})
	}
	if _, err := service.Create(t.Context(), ngp.Session{UserID: "id-bad", Login: "bad"}, cameras, fixture.request(), PolicyOverride{}); err != nil {
		t.Fatal(err)
	}
	job, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	fixture.client.completeAll()
	if err := service.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	finished, err := service.Get(t.Context(), exportTestSession(), job.ID)
	if err != nil || finished.State != "done" {
		t.Fatalf("finished = %+v err=%v", finished, err)
	}
	if !bytes.Contains(logs.Bytes(), []byte("author unavailable")) {
		t.Fatalf("logs = %s", logs.String())
	}
}

func TestExportStateTimeoutDoesNotStopOthers(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	service.CallTimeout = 10 * time.Millisecond
	slow, err := service.Create(t.Context(), ngp.Session{UserID: "id-slow", Login: "slow"}, cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	job, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Порядок записей в SharedKV случаен: номер сессии медленного задания берём из его записи.
	record, _, err := service.readJob(t.Context(), slow.ID)
	if err != nil || record.Parts[0].Session == "" {
		t.Fatalf("сессия медленного задания: %+v err=%v", record.Parts, err)
	}
	fixture.client.stateDelays[record.Parts[0].Session] = time.Second
	fixture.client.completeAll()
	started := time.Now()
	if err := service.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed > 200*time.Millisecond {
		t.Fatalf("poll завис на %v", elapsed)
	}
	finished, err := service.Get(t.Context(), exportTestSession(), job.ID)
	if err != nil || finished.State != "done" {
		t.Fatalf("finished = %+v err=%v", finished, err)
	}
}

func TestExportTouchNotFoundExpires(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	job, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	finished := finishExportForTest(t, service, fixture.client, job)
	for id := range fixture.client.sessions {
		delete(fixture.client.sessions, id)
	}
	record, found, err := service.readJob(t.Context(), job.ID)
	if err != nil || !found {
		t.Fatal(err)
	}
	if err := service.touchJob(t.Context(), record); err != nil {
		t.Fatal(err)
	}
	record, _, err = service.readJob(t.Context(), job.ID)
	if err != nil || record.State != "expired" {
		t.Fatalf("record = %+v err=%v", record, err)
	}
	if _, err := service.Link(t.Context(), exportTestSession(), job.ID, finished.Files[0].ID, LinkOptions{}); err == nil {
		t.Fatal("ссылка на утраченный файл выдана")
	} else {
		var p *problem.Problem
		if !errors.As(err, &p) || p.Status != 410 {
			t.Fatalf("link = %v", err)
		}
	}
}

func TestExportStartConflictDestroysSession(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	job, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	fixture.kv.conflicts = 1
	if err := service.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(fixture.client.destroyed) != 1 {
		t.Fatalf("destroyed = %v", fixture.client.destroyed)
	}
	if len(fixture.client.sessions) != 0 {
		t.Fatalf("sessions = %v", fixture.client.sessions)
	}
	_ = job
}

func TestExportWriteThrottleAndCancelRetry(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	job, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	before := fixture.kv.seq
	if err := service.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if fixture.kv.seq != before {
		t.Fatalf("writes = %d → %d", before, fixture.kv.seq)
	}
	fixture.kv.conflicts = 2
	if _, err := service.Cancel(t.Context(), exportTestSession(), job.ID); err != nil {
		t.Fatal(err)
	}
}

func TestExportInitialFinishedNotRepublishedAndSeenCleanup(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	job, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	if finished := finishExportForTest(t, service, fixture.client, job); finished.State != "done" {
		t.Fatalf("state = %s", finished.State)
	}
	publisher := &exportPublisherFake{}
	observer := fixture.service("B", publisher)
	if err := observer.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if publisher.count("export.finished") != 0 {
		t.Fatalf("finished = %d", publisher.count("export.finished"))
	}
	if _, err := fixture.kv.KVRemove(t.Context(), []string{jobKey(job.ID)}); err != nil {
		t.Fatal(err)
	}
	if err := observer.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	observer.eventsMu.Lock()
	_, progress := observer.seenProgress[job.ID]
	_, finished := observer.seenFinished[job.ID]
	observer.eventsMu.Unlock()
	if progress || finished {
		t.Fatal("запись удалённого задания осталась в seen")
	}
}

func TestExportPollInterval(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	if got := service.PollInterval(); got != 2*time.Second {
		t.Fatalf("idle interval = %v", got)
	}
	job, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	if got := service.PollInterval(); got != time.Second {
		t.Fatalf("active interval = %v", got)
	}
	if finished := finishExportForTest(t, service, fixture.client, job); finished.State != "done" {
		t.Fatalf("state = %s", finished.State)
	}
	if got := service.PollInterval(); got != 2*time.Second {
		t.Fatalf("done interval = %v", got)
	}
}
