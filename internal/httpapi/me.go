package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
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

// timezoneTTL — сколько пояс NGP считается свежим (предложено). Пояс ОС узла меняют редко,
// а вызов на стенде идёт 1,8–3 с (находки Г-2, Р-ПП-1).
const timezoneTTL = time.Minute

// timezoneCache — пояс NGP на поколение стенда: сброс стенда может сменить пояс
// (fixturePatch.timezone поддельного NGP), поэтому новое поколение читает его заново.
// Истёкший пояс того же поколения отдаётся как устаревший, пока его обновляет один
// фоновый вызов (Р-ПП-1, решение владельца): /me не ждёт GetTimeZone и не отвечает 503
// из-за медленного пояса. Сбой обновления оставляет прежний пояс.
type timezoneCache struct {
	now func() time.Time

	mu         sync.Mutex
	generation uint64
	value      string
	until      time.Time
	refreshing bool
}

// get отдаёт пояс поколения; stale — срок истёк, пояс пора обновить.
func (c *timezoneCache) get(generation uint64) (value string, ok, stale bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.value == "" || c.generation != generation {
		return "", false, false
	}
	return c.value, true, !c.now().Before(c.until)
}

func (c *timezoneCache) put(generation uint64, value string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation, c.value, c.until = generation, value, c.now().Add(timezoneTTL)
}

// claim берёт обновление пояса поколения; false — обновление уже идёт или поколение сменилось.
func (c *timezoneCache) claim(generation uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refreshing || c.generation != generation {
		return false
	}
	c.refreshing = true
	return true
}

// finish завершает обновление: новый пояс ложится, только если поколение не сменилось.
func (c *timezoneCache) finish(generation uint64, value string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refreshing = false
	if err == nil && c.generation == generation {
		c.value, c.until = value, c.now().Add(timezoneTTL)
	}
}

// busy — идёт ли фоновое обновление (для тестов).
func (c *timezoneCache) busy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.refreshing
}

// refresh обновляет пояс поколения в фоне. ctx — контекст запроса /me без отмены: запрос
// к этому времени закончен, а значения (состояние стенда и учётка) нужны входу.
func (c *timezoneCache) refresh(ctx context.Context, conn *ngp.Conn, sessions Sessions, generation uint64) {
	var tz string
	err := sessions.Do(ctx, func(ctx context.Context, _ ngp.Session) error {
		var e error
		tz, e = conn.TimeZone(ctx)
		return e
	})
	if err != nil {
		slog.Warn("не удалось обновить пояс NGP, /me отдаёт прежний", "error", err)
	}
	c.finish(generation, tz, err)
}

// getMe отдаёт текущего администратора. Источники полей — Н-3 (см. ngp.Conn.Me).
// Внутри Do ошибка NGP возвращается сырой, чтобы сработал повторный вход;
// в Problem она превращается после Do.
func getMe(conn *ngp.Conn, sessions Sessions) http.Handler {
	return getMeWith(conn, sessions, &timezoneCache{now: time.Now})
}

func getMeWith(conn *ngp.Conn, sessions Sessions, zones *timezoneCache) http.Handler {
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
			if tz, ok, stale := zones.get(state.generation); ok {
				info.Timezone = tz
				if stale && zones.claim(state.generation) {
					go zones.refresh(context.WithoutCancel(r.Context()), conn, sessions, state.generation)
				}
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
