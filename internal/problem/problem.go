// Пакет problem описывает тело ошибки Problem контракта consolem.
package problem

import (
	"encoding/json"
	"net/http"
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
)

// Problem — ошибка в форме контракта. Status в тело не попадает.
type Problem struct {
	Status  int            `json:"-"`
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Field   string         `json:"field,omitempty"`
	Params  map[string]any `json:"params,omitempty"`
	Errors  []ProblemError `json:"errors,omitempty"`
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
	w.WriteHeader(p.Status)
	_, _ = w.Write(body)
}
