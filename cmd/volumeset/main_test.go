package main

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

// Файл в репозитории равен выводу генератора: наложение не отстало от набора one-domain.
func TestVolumesetFileUpToDate(t *testing.T) {
	want, err := build()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../tests/acceptance/ownset/volume2.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("tests/acceptance/ownset/volume2.json отстал от генератора — go run ./cmd/volumeset")
	}
}

// Поддельный NGP с наложением даёт хранилищу 50000001 два тома, остальное — как в наборе.
func TestVolumesetGivesStorageSecondVolume(t *testing.T) {
	patch, err := build()
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(patch) {
		t.Fatal("наложение — не JSON")
	}
	st, err := fakengp.LoadFixtureLayers(data.OneDomain, patch, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Volumes) != 20 {
		t.Fatalf("томов %d, ожидали 20", len(st.Volumes))
	}
}
