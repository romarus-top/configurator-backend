package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFixtureExtraFlag(t *testing.T) {
	path := filepath.Join(t.TempDir(), "extra.json")
	patch := []byte(`{"network":[{"domainIds":["10000001-0000-4000-8000-000000000000"],"type":"camera","ip":"192.0.2.200","port":80,"vendor":"Extra","model":"Camera","support":"ok"}]}`)
	if err := os.WriteFile(path, patch, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := parseServerFlags([]string{"-fixture-extra", path})
	if err != nil {
		t.Fatal(err)
	}
	store, err := loadInitialFixture(cfg.fixtureExtra)
	if err != nil {
		t.Fatal(err)
	}
	if len(store.Network) != 1 || store.Network[0].Vendor != "Extra" {
		t.Fatalf("network после -fixture-extra = %+v", store.Network)
	}
}
