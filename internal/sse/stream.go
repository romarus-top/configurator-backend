// Пакет sse отдаёт поток событий GET /stream (SSE) по контракту consolem.
package sse

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"time"
)

// Options — настройки потока.
type Options struct {
	// Keepalive — период строки-комментария «: keepalive»; 0 — не слать.
	Keepalive time.Duration
	// Now — часы; по умолчанию time.Now.
	Now func() time.Time
	// NewClientID — выдаёт clientId потока; по умолчанию 16 случайных байт в hex.
	NewClientID func() string
	// WatchMax — предел числа id в параметре watch (limits.watchMax); 0 — не проверять.
	WatchMax int
}

// RandomClientID — 16 случайных байт в hex.
func RandomClientID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// countWatch считает непустые части списка через запятую (как .filter(Boolean)).
func countWatch(q string) int {
	n := 0
	for _, part := range strings.Split(q, ",") {
		if part != "" {
			n++
		}
	}
	return n
}

// Handler сохраняет прежний вход 0.0; вся работа потока выполняется отдельным Hub.
func Handler(o Options) http.Handler {
	return NewHub(HubOptions{Options: o}).Handler()
}
