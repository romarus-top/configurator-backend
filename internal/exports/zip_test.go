package exports

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportZipPassword(t *testing.T) {
	keys, err := newZIPKeys("секрет-1", 2)
	if err != nil {
		t.Fatal(err)
	}
	first := bytes.Repeat([]byte("video-"), 1000)
	second := []byte("1\n00:00:00,000 --> 00:00:01,000\ntext\n")
	files := []zipFile{
		{name: "camera.mkv", size: uint64(len(first)), key: keys[0], reader: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(first)), nil }},
		{name: "camera.srt", size: uint64(len(second)), key: keys[1], reader: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(second)), nil }},
	}
	var archive bytes.Buffer
	if err := writeZIP(&archive, files); err != nil {
		t.Fatal(err)
	}
	if got, want := int64(archive.Len()), zipSize(files); got != want {
		t.Fatalf("size = %d, want %d", got, want)
	}
	if !bytes.Contains(archive.Bytes(), []byte{0x63, 0x00}) {
		t.Fatal("метод 99 (WinZip AES) не записан")
	}
	if bytes.Contains(archive.Bytes(), first) {
		t.Fatal("открытый текст видео попал в архив")
	}
	plain, err := decryptFirstZIPForTest(archive.Bytes(), "секрет-1")
	if err != nil || !bytes.Equal(plain, first) {
		t.Fatalf("расшифровка верным паролем: %v", err)
	}
	if _, err := decryptFirstZIPForTest(archive.Bytes(), "неверный"); err == nil {
		t.Fatal("неверный пароль прошёл проверку")
	}
	path := filepath.Join(t.TempDir(), "export.zip")
	if err := os.WriteFile(path, archive.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	program, err := exec.LookPath("7z")
	if err != nil {
		program, err = exec.LookPath("bsdtar")
	}
	if err != nil {
		program, err = exec.LookPath("unzip")
	}
	if err != nil {
		t.Log("внешней программы для ZIP нет")
		return
	}
	if !zipProgramAES(program, path) {
		t.Logf("%s не поддерживает WinZip AE-2", filepath.Base(program))
		return
	}
	if out, err := zipProgramRead(program, path, "camera.srt", "секрет-1"); err != nil || !bytes.Contains(out, []byte("text")) {
		t.Fatalf("верный пароль: %v, %q", err, out)
	}
	if out, err := zipProgramRead(program, path, "camera.srt", "неверный"); err == nil {
		t.Fatalf("неверный пароль принят: %s", out)
	}
}

func zipProgramAES(program, path string) bool {
	if filepath.Base(program) == "unzip" {
		out, err := exec.Command(program, "-t", "-P", "секрет-1", path).CombinedOutput()
		return err == nil || !bytes.Contains(out, []byte("unsupported compression")) && !bytes.Contains(out, []byte("compression method")) && !bytes.Contains(out, []byte("not supported")) && !bytes.Contains(out, []byte("AES"))
	}
	return true
}

func zipProgramRead(program, path, name, password string) ([]byte, error) {
	var command *exec.Cmd
	switch filepath.Base(program) {
	case "7z":
		command = exec.Command(program, "x", "-so", "-p"+password, path, name)
	case "bsdtar":
		command = exec.Command(program, "-xOf", path, "--passphrase", password, name)
	default:
		command = exec.Command(program, "-p", "-P", password, path, name)
	}
	out, err := command.CombinedOutput()
	if err != nil && !strings.Contains(string(out), "incorrect password") && !strings.Contains(string(out), "Wrong password") {
		return out, err
	}
	if err != nil {
		return out, errors.New("неверный пароль")
	}
	return out, nil
}

func TestZIPUsesAE2AndLittleEndianCounter(t *testing.T) {
	keys, err := newZIPKeys("password", 1)
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("secret")
	files := []zipFile{{name: "a.mkv", size: uint64(len(content)), key: keys[0], reader: func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(content)), nil
	}}}
	var archive bytes.Buffer
	if err := writeZIP(&archive, files); err != nil {
		t.Fatal(err)
	}
	raw := archive.Bytes()
	if got := binary.LittleEndian.Uint16(raw[8:10]); got != 99 {
		t.Fatalf("compression = %d", got)
	}
	extra := raw[30+len("a.mkv"):]
	if len(extra) < 11 || binary.LittleEndian.Uint16(extra[0:2]) != 0x9901 || binary.LittleEndian.Uint16(extra[4:6]) != 2 || string(extra[6:8]) != "AE" || extra[8] != 3 {
		t.Fatalf("AES extra = %x", extra)
	}
	if binary.LittleEndian.Uint32(raw[14:18]) != 0 {
		t.Fatal("AE-2 требует нулевой CRC32")
	}
}
