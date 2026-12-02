package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"configurator-backend/internal/exports"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

const supervisorSecret = "пароль-супервизора-7F3A"

func exportSupervisorRequest(supervisor string) string {
	to := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	body := exportHTTPBody(to.Add(-time.Hour), to)
	return strings.TrimSuffix(body, "}") + fmt.Sprintf(`,"supervisor":%s}`, supervisor)
}

// noSupervisorSecret проверяет общие записи, события и журнал.
func noSupervisorSecret(t *testing.T, e *patchEnv, log *bytes.Buffer) {
	t.Helper()
	records, err := e.conn.KVGet(e.ctx, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	jobs := 0
	for _, record := range records {
		if strings.HasPrefix(record.Key, exports.JobPrefix) {
			jobs++
		}
		if bytes.Contains(record.Value, []byte(supervisorSecret)) {
			t.Errorf("пароль супервизора в записи %s", record.Key)
		}
	}
	if jobs == 0 {
		t.Error("записи задания нет: проверять нечего")
	}
	e.pubs.mu.Lock()
	messages, err := json.Marshal(e.pubs.messages)
	count := len(e.pubs.messages)
	e.pubs.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Error("событий нет: проверять нечего")
	}
	if bytes.Contains(messages, []byte(supervisorSecret)) {
		t.Error("пароль супервизора в событии")
	}
	if strings.Contains(log.String(), supervisorSecret) {
		t.Error("пароль супервизора в журнале")
	}
}

func captureExportLog(t *testing.T, e *patchEnv) *bytes.Buffer {
	t.Helper()
	log := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	previous := slog.Default()
	slog.SetDefault(logger)
	t.Cleanup(func() { slog.SetDefault(previous) })
	e.exports.Log = logger
	return log
}

func exportJobBody(t *testing.T, body []byte) exports.Job {
	t.Helper()
	if bytes.Contains(body, []byte(supervisorSecret)) {
		t.Errorf("пароль супервизора в ответе: %s", body)
	}
	var job exports.Job
	if err := json.Unmarshal(body, &job); err != nil {
		t.Fatal(err)
	}
	if job.SupervisedBy != "" {
		t.Errorf("supervisedBy = %q: надзора нет, подтверждения не было", job.SupervisedBy)
	}
	return job
}

func TestExportSupervisorIgnoredWithoutSupervision(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	log := captureExportLog(t, e)
	body := exportSupervisorRequest(`{"login":"boss","password":"` + supervisorSecret + `"}`)

	check := doReq(e.h, http.MethodPost, "/exports/check", body)
	var result exports.CheckResult
	if err := json.Unmarshal(check.Body.Bytes(), &result); err != nil || check.Code != http.StatusOK || !result.Ok || len(result.Errors) != 0 {
		t.Fatalf("check: %d %s", check.Code, check.Body)
	}
	created := doReq(e.h, http.MethodPost, "/exports", body)
	if created.Code != http.StatusAccepted {
		t.Fatalf("POST /exports: %d %s", created.Code, created.Body)
	}
	job := exportJobBody(t, created.Body.Bytes())

	if cancelled := doReq(e.h, http.MethodPost, "/exports/"+job.ID+"/cancel", ""); cancelled.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", cancelled.Code, cancelled.Body)
	}
	retried := doReq(e.h, http.MethodPost, "/exports/"+job.ID+"/retry-failed", `{"supervisor":{"login":"boss","password":"`+supervisorSecret+`"}}`)
	if retried.Code != http.StatusAccepted {
		t.Fatalf("retry-failed: %d %s", retried.Code, retried.Body)
	}
	if again := exportJobBody(t, retried.Body.Bytes()); again.RetryOf != job.ID {
		t.Errorf("retryOf = %q, нужен %q", again.RetryOf, job.ID)
	}
	noSupervisorSecret(t, e, log)
}

func TestExportSupervisorRequiresLoginAndPassword(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	for _, supervisor := range []string{`{"login":"boss"}`, `{"password":"x"}`} {
		body := exportSupervisorRequest(supervisor)
		for _, request := range []struct{ path, body string }{
			{"/exports", body},
			{"/exports/check", body},
			{"/exports/missing/retry-failed", `{"supervisor":` + supervisor + `}`},
		} {
			rec := doReq(e.h, http.MethodPost, request.path, request.body)
			t.Run(request.path+supervisor, func(t *testing.T) {
				wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
				if !strings.Contains(rec.Body.String(), `"field":"/supervisor`) {
					t.Errorf("тело %s", rec.Body)
				}
			})
		}
	}
}

// Тело retryExport по контракту необязательно (requestBody.required: false).
func TestExportRetryWithoutBody(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	to := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	created := doReq(e.h, http.MethodPost, "/exports", exportHTTPBody(to.Add(-time.Hour), to))
	if created.Code != http.StatusAccepted {
		t.Fatalf("POST /exports: %d %s", created.Code, created.Body)
	}
	job := exportJobBody(t, created.Body.Bytes())
	if cancelled := doReq(e.h, http.MethodPost, "/exports/"+job.ID+"/cancel", ""); cancelled.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", cancelled.Code, cancelled.Body)
	}
	retried := doReq(e.h, http.MethodPost, "/exports/"+job.ID+"/retry-failed", "")
	if retried.Code != http.StatusAccepted {
		t.Fatalf("retry-failed: %d %s", retried.Code, retried.Body)
	}
	if again := exportJobBody(t, retried.Body.Bytes()); again.RetryOf != job.ID {
		t.Errorf("retryOf = %q, нужен %q", again.RetryOf, job.ID)
	}
}
