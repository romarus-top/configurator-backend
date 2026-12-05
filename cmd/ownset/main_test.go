package main

import (
	"bytes"
	"os"
	"testing"
)

// Файл в репозитории равен выводу генератора: id находок не расходятся с бакендом.
func TestOwnsetFileUpToDate(t *testing.T) {
	want, err := build()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../tests/acceptance/ownset/p31.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("tests/acceptance/ownset/p31.json отстал от генератора — go run ./cmd/ownset")
	}
}
