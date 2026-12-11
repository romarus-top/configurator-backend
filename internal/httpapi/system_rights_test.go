package httpapi

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

// В-Б2, Б2-1: при старте бакенд читает права системной учётки и пишет в журнал предупреждение
// о каждом отсутствующем праве; старт не прерывается. Без права архивов снимок теряет хранилища
// молча (internal/index/load.go, not_found чтения хранилищ), без права устройств — неполные устройства.
func TestCheckSystemRights(t *testing.T) {
	for _, tc := range []struct {
		name    string
		opts    fakengp.Options
		missing []string
	}{
		{name: "full"},
		{name: "no-devices", opts: fakengp.Options{NoDeviceSetup: true}, missing: []string{"FEATURE_ACCESS_DEVICES_SETUP"}},
		{name: "no-archives", opts: fakengp.Options{NoArchiveSetup: true}, missing: []string{"FEATURE_ACCESS_ARCHIVES_SETUP"}},
		{name: "no-settings", opts: fakengp.Options{NoSettingsSetup: true}, missing: []string{"FEATURE_ACCESS_SETTINGS_SETUP"}},
		{name: "none", opts: fakengp.Options{NoDeviceSetup: true, NoArchiveSetup: true, NoSettingsSetup: true},
			missing: []string{"FEATURE_ACCESS_DEVICES_SETUP", "FEATURE_ACCESS_ARCHIVES_SETUP", "FEATURE_ACCESS_SETTINGS_SETUP"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newPatchEnv(t, tc.opts, unitver.Options{})
			var buf bytes.Buffer
			log := slog.New(slog.NewTextHandler(&buf, nil))
			missing, err := CheckSystemRights(t.Context(), log, e.sessions, e.conn)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(missing, ",") != strings.Join(tc.missing, ",") {
				t.Fatalf("missing = %v, ожидали %v", missing, tc.missing)
			}
			warnings := strings.Count(buf.String(), "level=WARN")
			if warnings != len(tc.missing) {
				t.Fatalf("предупреждений %d, ожидали %d:\n%s", warnings, len(tc.missing), buf.String())
			}
			for _, right := range tc.missing {
				if !strings.Contains(buf.String(), right) {
					t.Errorf("в журнале нет %s:\n%s", right, buf.String())
				}
			}
		})
	}
}

// ПС-1 приёмки 3.2 (П-32-9): при старте бакенд заводит служебную роль; повторный старт её не дублирует.
func TestEnsureServiceRoleAtStart(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	for i := 0; i < 2; i++ {
		if err := EnsureServiceRole(t.Context(), log, e.sessions, e.conn); err != nil {
			t.Fatalf("старт %d: %v", i+1, err)
		}
	}
}
