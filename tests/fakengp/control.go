package fakengp

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

// controlBody — тело POST /control/reset.
type controlBody struct {
	Fixture      string          `json:"fixture"`
	FixturePatch json.RawMessage `json:"fixturePatch"`
}

// ControlHandler — HTTP-управление поддельным NGP (в 0.0 слушает 127.0.0.1:21110).
// POST /control/reset {"fixture","fixturePatch"}: one-domain → 200 {}, другое имя → 404,
// ошибка патча или тела → 400. Выданные токены сброс не затрагивает (Server.Load).
// UNVERIFIED: интерфейс управления придуман для стенда, у настоящего NGP его нет.
func (s *Server) ControlHandler() http.Handler {
	mux := http.NewServeMux()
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
		if err == nil {
			err = s.Load(st)
		}
		if err != nil {
			http.Error(w, "патч набора: "+err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	})
	return mux
}
