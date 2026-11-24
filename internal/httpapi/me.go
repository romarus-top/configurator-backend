package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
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

// timezoneTTL — сколько экземпляр отдаёт пояс NGP без нового GetTimeZone (предложено).
// Пояс ОС узла меняют редко, а вызов на стенде идёт 1,8 с (находка Г-2).
const timezoneTTL = time.Minute

// timezoneCache — пояс NGP на поколение стенда: сброс стенда может сменить пояс
// (fixturePatch.timezone поддельного NGP), поэтому новое поколение читает его заново.
type timezoneCache struct {
	now func() time.Time

	mu         sync.Mutex
	generation uint64
	value      string
	until      time.Time
}

func (c *timezoneCache) get(generation uint64) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.value == "" || c.generation != generation || !c.now().Before(c.until) {
		return "", false
	}
	return c.value, true
}

func (c *timezoneCache) put(generation uint64, value string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation, c.value, c.until = generation, value, c.now().Add(timezoneTTL)
}

// getMe отдаёт текущего администратора. Источники полей — Н-3 (см. ngp.Conn.Me).
// Внутри Do ошибка NGP возвращается сырой, чтобы сработал повторный вход;
// в Problem она превращается после Do.
func getMe(conn *ngp.Conn, sessions Sessions) http.Handler {
	zones := &timezoneCache{now: time.Now}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if conn == nil || sessions == nil {
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable,
				"соединение с NGP не настроено"))
			return
		}
		var info ngp.MeInfo
		err := sessions.Do(r.Context(), func(ctx context.Context, s ngp.Session) error {
			var e error
			if info, e = conn.MeUser(ctx, s); e != nil {
				return e
			}
			// В-85: на стенде пояс берётся из состояния стенда (fixturePatch.timezone).
			state := standState(ctx)
			if state.timezone != "" {
				info.Timezone = state.timezone
				return nil
			}
			if tz, ok := zones.get(state.generation); ok {
				info.Timezone = tz
				return nil
			}
			if info.Timezone, e = conn.TimeZone(ctx); e != nil {
				return e
			}
			zones.put(state.generation, info.Timezone)
			return nil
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
