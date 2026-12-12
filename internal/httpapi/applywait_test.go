package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"configurator-backend/internal/schedexec"
)

// ПП-1 приёмки 3.4: срок ожидания исполнителя считается от начала запроса.
func TestWithApplyWaitBudgetSetsDeadlineFromRequestStart(t *testing.T) {
	var got time.Time
	h := withApplyWaitBudget(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Обработчик узнаёт срок через WaitApplied: проверяем его прямым чтением.
		got = schedexec.WaitDeadlineOf(r.Context())
	}))
	before := time.Now()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/modes/current", nil))
	after := time.Now()
	if got.Before(before.Add(applyWaitBudget)) || got.After(after.Add(applyWaitBudget)) {
		t.Fatalf("срок ожидания %v, ожидали начало запроса + %v", got, applyWaitBudget)
	}
	if applyWaitBudget >= 5*time.Second {
		t.Fatalf("бюджет %v не оставляет запаса до 5 с чередователя и порога плана", applyWaitBudget)
	}
}
