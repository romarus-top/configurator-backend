package exports

import (
	"io"
	"testing"
)

func TestZIPShortInputFails(t *testing.T) {
	keys, err := newZIPKeys("секрет", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := encryptZIPFile(io.Discard, &shortReader{data: []byte("short"), chunk: 2}, keys[0], 100); err == nil {
		t.Fatal("короткий вход принят без ошибки")
	}
}
