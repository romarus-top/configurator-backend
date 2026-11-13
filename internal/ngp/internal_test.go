package ngp

import (
	"testing"
	"time"
)

func TestParseExpiresAt(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	want := time.Date(2026, 11, 13, 15, 30, 0, 0, time.UTC)
	if got := parseExpiresAt("20261113T153000", 300, now); !got.Equal(want) {
		t.Errorf("разбор: %v, ожидали %v", got, want)
	}
	if got := parseExpiresAt("мусор", 300, now); !got.Equal(now.Add(300 * time.Second)) {
		t.Errorf("откат на expires_in: %v", got)
	}
	// Нераспознанная дата и expires_in == 0: срок неизвестен — нулевое время,
	// а не «уже истёк»; вызывающий использует токен до первого UNAUTHENTICATED.
	if got := parseExpiresAt("", 0, now); !got.IsZero() {
		t.Errorf("при нуле expires_in: %v, ожидали нулевое время", got)
	}
	if got := parseExpiresAt("мусор", -5, now); !got.IsZero() {
		t.Errorf("при отрицательном expires_in: %v, ожидали нулевое время", got)
	}
}

func TestDefaultCallTimeoutIsThreeSeconds(t *testing.T) {
	c, err := Dial(Config{Addr: "127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.timeout != 3*time.Second {
		t.Errorf("timeout = %v, ожидали 3s", c.timeout)
	}
}
