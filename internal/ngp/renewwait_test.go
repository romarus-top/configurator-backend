package ngp

import (
	"testing"
	"time"
)

func TestRenewWait(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		left time.Duration
		want time.Duration
	}{
		{"обычный токен — за минуту до срока", 10 * time.Minute, 9 * time.Minute},
		{"граница 2·before", 2 * time.Minute, time.Minute},
		{"короткий токен — на половине остатка", 2 * time.Second, time.Second},
		{"истёкший — сразу", -time.Second, 0},
	} {
		if got := renewWait(now.Add(tc.left), now, time.Minute); got != tc.want {
			t.Errorf("%s: renewWait=%s, want %s", tc.name, got, tc.want)
		}
	}
}
