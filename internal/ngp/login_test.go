package ngp_test

import (
	"testing"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

// Н-85: CheckLogin без пароля — TAKEN для существующего логина (регистр не важен), FREE — нет такого.
func TestAdapterLoginExists(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	for login, want := range map[string]bool{"admin": true, "ADMIN": true, "no-such-login": false} {
		got, err := conn.LoginExists(ctx, login)
		if err != nil || got != want {
			t.Errorf("LoginExists(%q) = %v, %v; ожидали %v", login, got, err, want)
		}
	}
}

// INVALID — не «логина нет», а ошибка: иначе неверный логин выглядел бы отсутствующим.
func TestAdapterLoginExistsInvalidIsError(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	if got, err := conn.LoginExists(ctx, ""); err == nil {
		t.Fatalf("LoginExists(\"\") = %v без ошибки", got)
	}
}

func TestStorageColor(t *testing.T) {
	for uid, want := range map[string]string{
		"hosts/Node1/MultimediaStorage.AliceBlue":                 "AliceBlue",
		"hosts/Node1/MultimediaStorage.AliceBlue/ArchiveVolume.x": "",
		"hosts/Node1/DeviceIpint.1":                               "",
	} {
		if got := ngp.StorageColor(uid); got != want {
			t.Errorf("StorageColor(%q) = %q, ожидали %q", uid, got, want)
		}
	}
}
