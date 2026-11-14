package fakengp

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"sync"

	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

// controlBody — тело POST /control/reset.
type controlBody struct {
	Fixture      string          `json:"fixture"`
	FixturePatch json.RawMessage `json:"fixturePatch"`
	ActAs        string          `json:"actAs"`
}

type controlState struct {
	mu         sync.Mutex
	generation uint64
	actor      string
}

// ControlHandler — HTTP-управление поддельным NGP (в 0.0 слушает 127.0.0.1:21110).
// POST /control/reset {"fixture","fixturePatch","actAs"}: one-domain → 200 {}, другое имя → 404,
// ошибка патча или тела → 400, неизвестный actAs → 404. Выданные токены сброс не затрагивает (Server.Load).
// GET /control/state возвращает поколение успешных сбросов и логин actAs.
// UNVERIFIED: интерфейс управления придуман для стенда, у настоящего NGP его нет.
func (s *Server) ControlHandler() http.Handler {
	state := &s.control
	mux := http.NewServeMux()
	mux.HandleFunc("GET /control/state", func(w http.ResponseWriter, _ *http.Request) {
		state.mu.Lock()
		defer state.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(struct {
			Generation uint64 `json:"generation"`
			Actor      string `json:"actor"`
		}{Generation: state.generation, Actor: state.actor}); err != nil {
			slog.Error("fakengp: не удалось записать состояние стенда", "error", err)
		}
	})
	mux.HandleFunc("GET /control/calls", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(s.Calls()); err != nil {
			slog.Error("fakengp: не удалось записать счётчики RPC", "error", err)
		}
	})
	mux.HandleFunc("POST /control/calls/reset", func(w http.ResponseWriter, _ *http.Request) {
		s.ResetCalls()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /control/reset", func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		var b controlBody
		if err == nil {
			err = json.Unmarshal(raw, &b)
		}
		if err != nil {
			http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
			return
		}
		if b.Fixture != "one-domain" {
			http.Error(w, "неизвестный набор", http.StatusNotFound)
			return
		}
		st, err := LoadFixture(data.OneDomain, b.FixturePatch)
		if err != nil {
			http.Error(w, "патч набора: "+err.Error(), http.StatusBadRequest)
			return
		}
		if b.ActAs != "" {
			// Намеренно: выключенная учётка принимается для теста отказа входа; consolem выбирает enabled (api-read.js:183-189).
			known := false
			for _, user := range st.Users {
				if user.Login == b.ActAs {
					known = true
					break
				}
			}
			if !known {
				http.Error(w, "неизвестный логин", http.StatusNotFound)
				return
			}
		}
		state.mu.Lock()
		defer state.mu.Unlock()
		if err := s.Load(st); err != nil {
			http.Error(w, "загрузка набора: "+err.Error(), http.StatusInternalServerError)
			return
		}
		state.actor = b.ActAs
		state.generation++
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte("{}")); err != nil {
			slog.Error("fakengp: не удалось записать ответ сброса", "error", err)
		}
	})
	return mux
}
