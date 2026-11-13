package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/problem"
)

// meBody — схема Me из api/openapi.json (getMe).
type meBody struct {
	UserID     string `json:"userId"`
	Login      string `json:"login"`
	Name       string `json:"name"`
	ServerTime string `json:"serverTime"`
	Timezone   string `json:"timezone"`
}

// getMe отдаёт текущего администратора. Источники полей — Н-3 (см. ngp.Conn.Me).
// Внутри Do ошибка NGP возвращается сырой, чтобы сработал повторный вход;
// в Problem она превращается после Do.
func getMe(conn *ngp.Conn, sessions Sessions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if conn == nil || sessions == nil {
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable,
				"соединение с NGP не настроено"))
			return
		}
		var info ngp.MeInfo
		err := sessions.Do(r.Context(), func(ctx context.Context, s ngp.Session) error {
			var e error
			info, e = conn.Me(ctx, s)
			return e
		})
		if err != nil {
			problem.Write(w, ngp.ToProblem(err))
			return
		}
		body, _ := json.Marshal(meBody{
			UserID:     info.UserID,
			Login:      info.Login,
			Name:       info.Name,
			ServerTime: time.Now().UTC().Format(time.RFC3339),
			Timezone:   info.Timezone,
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	})
}
