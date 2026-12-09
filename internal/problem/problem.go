// Пакет problem описывает тело ошибки Problem контракта consolem.
package problem

import (
	"encoding/json"
	"net/http"
	"strconv"
)

// Коды Problem, которые использует прототип 0.0. Все они входят в перечень
// ProblemCode контракта.
const (
	CodeNoRoute             = "NO_ROUTE"
	CodeNotFound            = "NOT_FOUND"
	CodeTestSupportOff      = "TEST_SUPPORT_OFF"
	CodeUnauthorized        = "UNAUTHORIZED"
	CodePermissionDenied    = "PERMISSION_DENIED"
	CodeValidationFailed    = "VALIDATION_FAILED"
	CodeNameRequired        = "NAME_REQUIRED"
	CodeUpstreamUnavailable = "UPSTREAM_UNAVAILABLE"
	CodeNotSupported        = "NOT_SUPPORTED"
	// 1.1, PATCH /units/{uid} (план 1.1, раздел 3.4).
	CodePreconditionRequired = "PRECONDITION_REQUIRED"
	CodeVersionMismatch      = "VERSION_MISMATCH"
	CodeBusy                 = "BUSY"
	CodeNotRevertible        = "NOT_REVERTIBLE"
	CodeDeviceOffline        = "DEVICE_OFFLINE"
	CodeDeviceRefused        = "DEVICE_REFUSED"
	// 3.3, runRule (план 3.3, раздел 3.4).
	CodeNotRunnable = "NOT_RUNNABLE"
)

// Problem — ошибка в форме контракта. Status в тело не попадает.
type Problem struct {
	Status  int            `json:"-"`
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Field   string         `json:"field,omitempty"`
	Params  map[string]any `json:"params,omitempty"`
	Errors  []ProblemError `json:"errors,omitempty"`
	// Current — актуальная запись при 412 VERSION_MISMATCH (../consolem/api/openapi.json:8556).
	Current any `json:"current,omitempty"`
	// RetryAfter — секунды для заголовка Retry-After при 503 (../consolem/api/BACKEND.md:356); 0 — без заголовка.
	RetryAfter int `json:"-"`
}

// ProblemError — одна ошибка проверки внутри Problem.
type ProblemError struct {
	Code   string         `json:"code"`
	Field  string         `json:"field,omitempty"`
	Params map[string]any `json:"params,omitempty"`
}

// New создаёт Problem с обязательными полями.
func New(status int, code, message string) *Problem {
	return &Problem{Status: status, Code: code, Message: message}
}

// Error реализует error.
func (p *Problem) Error() string { return p.Code + ": " + p.Message }

// Write отправляет Problem как application/problem+json.
func Write(w http.ResponseWriter, p *Problem) {
	body, err := json.Marshal(p)
	if err != nil {
		body = []byte(`{"code":"UPSTREAM_UNAVAILABLE","message":"не удалось сериализовать ошибку"}`)
	}
	w.Header().Set("Content-Type", "application/problem+json")
	if p.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(p.RetryAfter))
	}
	w.WriteHeader(p.Status)
	_, _ = w.Write(body)
}

// IdempotencyKeyReused — отказ на тот же idempotencyKey с другим телом: 422 VALIDATION_FAILED, field
// /idempotencyKey (ответ владельца контракта 105437Z, п. 1; ../consolem/tests/api-hardware.js:317-331).
func IdempotencyKeyReused() *Problem {
	p := New(http.StatusUnprocessableEntity, CodeValidationFailed, "Ключ идемпотентности уже использован для другого тела")
	p.Field = "/idempotencyKey"
	return p
}
