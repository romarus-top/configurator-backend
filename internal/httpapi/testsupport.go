package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/romarus-top/configurator-backend/internal/problem"
	"github.com/romarus-top/configurator-backend/internal/standreset"
)

// Resetter сбрасывает данные стенда на набор.
type Resetter interface {
	Reset(ctx context.Context, fixture string, patch json.RawMessage) error
}

// TestSupport — служебные операции /test/* (CONFIGURATOR_TEST_SUPPORT=1).
type TestSupport struct {
	Enabled  bool
	Resetter Resetter
	// Now — часы для ответа testReset; по умолчанию time.Now.
	Now func() time.Time
}

// Перечень fixture схемы TestResetRequest.
var resetFixtures = map[string]bool{"demo": true, "one-domain": true, "large": true, "xl": true}

// testHandlers — обработчики пяти служебных операций. Образец —
// ../consolem/api/server.js:6003 и ../consolem/api/BACKEND.md:729-737.
func testHandlers(t TestSupport) map[string]http.Handler {
	if !t.Enabled {
		return nil
	}
	notFound := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		problem.Write(w, problem.New(http.StatusNotFound, problem.CodeNotFound,
			"служебная операция в 0.0 не поддержана"))
	})
	return map[string]http.Handler{
		"testReset": http.HandlerFunc(t.reset),
		// В 0.0 у экземпляра нет watch, сделать нечего.
		"testStreamElsewhere": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}),
		"testClock":   notFound,
		"testEvent":   notFound,
		"testPutKind": notFound,
	}
}

func invalid(field, msg string) *problem.Problem {
	p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, msg)
	p.Field = field
	return p
}

func (t TestSupport) reset(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		problem.Write(w, invalid("", "тело запроса не прочитано"))
		return
	}
	var req struct {
		Fixture      *string         `json:"fixture"`
		FixturePatch json.RawMessage `json:"fixturePatch"`
		FreezeClock  *bool           `json:"freezeClock"`
		ActAs        *string         `json:"actAs"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		field := ""
		var ute *json.UnmarshalTypeError
		if errors.As(err, &ute) {
			field = ute.Field
		}
		problem.Write(w, invalid(field, "тело не подходит под TestResetRequest: "+err.Error()))
		return
	}
	// После объекта допустимы только пробельные символы.
	if _, err := dec.Token(); err != io.EOF {
		problem.Write(w, invalid("", "тело не подходит под TestResetRequest: после JSON-объекта лишние данные"))
		return
	}
	if req.Fixture == nil || !resetFixtures[*req.Fixture] {
		problem.Write(w, invalid("fixture", "fixture вне перечня: demo, one-domain, large, xl"))
		return
	}
	if *req.Fixture != "one-domain" || t.Resetter == nil {
		problem.Write(w, problem.New(http.StatusNotFound, problem.CodeNotFound, "стенд не умеет набор "+*req.Fixture))
		return
	}
	// Стенд на настоящих часах: ../consolem/api/BACKEND.md:731.
	if req.FreezeClock == nil || *req.FreezeClock {
		problem.Write(w, invalid("freezeClock", "стенд не умеет останавливать часы: нужен freezeClock: false"))
		return
	}
	if req.ActAs != nil {
		problem.Write(w, invalid("actAs", "actAs в 0.0 не поддержан"))
		return
	}
	if err := t.Resetter.Reset(r.Context(), *req.Fixture, req.FixturePatch); err != nil {
		switch {
		case errors.Is(err, standreset.ErrBadPatch):
			problem.Write(w, invalid("fixturePatch", "fixturePatch отклонён стендом"))
		case errors.Is(err, standreset.ErrUnknownFixture):
			problem.Write(w, problem.New(http.StatusNotFound, problem.CodeNotFound, "стенд не умеет набор "+*req.Fixture))
		default:
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "сброс стенда не удался"))
		}
		return
	}
	now := time.Now
	if t.Now != nil {
		now = t.Now
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"fixture": *req.Fixture,
		"now":     now().UTC().Format(time.RFC3339),
		"frozen":  false,
	})
}
