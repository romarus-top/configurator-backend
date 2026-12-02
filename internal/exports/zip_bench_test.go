package exports

import (
	"bytes"
	"io"
	"testing"
)

// Нагрузка сборки ZIP с паролем на экземпляр (К-49, ADR-026 «Пересмотр»): байты открытого файла в секунду на одно скачивание.
func BenchmarkZIPPassword(b *testing.B) {
	keys, err := newZIPKeys("password", 1)
	if err != nil {
		b.Fatal(err)
	}
	content := bytes.Repeat([]byte("video"), 64<<20/5)
	files := []zipFile{{name: "a.mkv", size: uint64(len(content)), key: keys[0], reader: func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(content)), nil
	}}}
	b.SetBytes(int64(len(content)))
	b.ReportAllocs()
	for b.Loop() {
		if err := writeZIP(io.Discard, files); err != nil {
			b.Fatal(err)
		}
	}
}
