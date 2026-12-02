package exports

import (
	"archive/zip"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	"configurator-backend/internal/problem"
)

func reviewZIPRecord(t *testing.T, paths ...string) (jobRecord, *exportNGPFake) {
	t.Helper()
	keys, err := newZIPKeys("секрет", 2*len(paths))
	if err != nil {
		t.Fatal(err)
	}
	client := newExportNGPFake()
	record := jobRecord{ID: "job-review", Request: CreateRequest{Mode: "video", Format: "mkv"}, ZIP: &zipRecord{Entries: keys}}
	for i, rawPath := range paths {
		sessionID := fmt.Sprintf("hosts/test/session-%d", i+1)
		data := bytes.Repeat([]byte{byte('A' + i)}, 31+i)
		client.sessions[sessionID] = &exportSessionFake{id: sessionID, files: map[string][]byte{rawPath: data}}
		record.Parts = append(record.Parts, partRecord{UID: fmt.Sprintf("camera-%d", i+1), State: "ok", Percent: 100, Session: sessionID,
			Files: []rawFileRecord{{Path: rawPath, Size: uint64(len(data)), MIME: "video/x-matroska"}}})
		record.Names = append(record.Names, CheckFile{UID: fmt.Sprintf("camera-%d", i+1), Name: fmt.Sprintf("camera-%d.mkv", i+1)})
	}
	expires := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	record.ExpiresAt = &expires
	return record, client
}

func openReviewZIP(t *testing.T, service *Service, record jobRecord, file fileRecord) []byte {
	t.Helper()
	reader, err := service.openZIP(t.Context(), record, file)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestExportZipKeepsSessionPerCamera(t *testing.T) {
	record, client := reviewZIPRecord(t, "file.mkv", "file.mkv")
	service := New(client, newExportKVFake())
	files := buildFiles(&record)
	if len(files) != 2 {
		t.Fatalf("files = %d", len(files))
	}
	for i, file := range files {
		archive := openReviewZIP(t, service, record, file)
		plain, err := decryptFirstZIPForTest(archive, "секрет")
		if err != nil {
			t.Fatal(err)
		}
		want := bytes.Repeat([]byte{byte('A' + i)}, 31+i)
		if !bytes.Equal(plain, want) {
			t.Fatalf("ZIP %d содержит % x вместо % x", i, plain, want)
		}
	}
}

type shortReader struct {
	data  []byte
	chunk int
}

func (r *shortReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := min(r.chunk, len(r.data), len(p))
	copy(p, r.data[:n])
	r.data = r.data[n:]
	return n, nil
}

func TestZIPShortReadsPreserveCTR(t *testing.T) {
	for _, chunk := range []int{1, 7} {
		t.Run(fmt.Sprint(chunk), func(t *testing.T) {
			keys, err := newZIPKeys("секрет", 1)
			if err != nil {
				t.Fatal(err)
			}
			plain := bytes.Repeat([]byte("0123456789abcdef"), 101)
			var archive bytes.Buffer
			mac, err := encryptZIPFile(&archive, &shortReader{data: plain, chunk: chunk}, keys[0], uint64(len(plain)))
			if err != nil {
				t.Fatal(err)
			}
			if len(mac) != 10 {
				t.Fatalf("MAC = %d", len(mac))
			}
			ciphertext := archive.Bytes()
			if len(ciphertext) != len(plain) {
				t.Fatalf("ciphertext = %d", len(ciphertext))
			}
			block := reviewAESBlock(t, keys[0].Key)
			decryptWinzipCTRForTest(block, ciphertext)
			if !bytes.Equal(ciphertext, plain) {
				t.Fatal("последовательность гаммы изменилась между короткими чтениями")
			}
		})
	}
}

func reviewAESBlock(t *testing.T, rawKey string) cipher.Block {
	t.Helper()
	key, err := hex.DecodeString(rawKey)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	return block
}

func TestExportZipNameLengthAndDuplicates(t *testing.T) {
	record, client := reviewZIPRecord(t, "a/file.mkv", "b/file.mkv")
	record.Request.SingleFile = true
	record.Parts[0].Files = append(record.Parts[0].Files, record.Parts[1].Files[0])
	client.sessions["hosts/test/session-1"].files["b/file.mkv"] = client.sessions["hosts/test/session-2"].files["b/file.mkv"]
	service := New(client, newExportKVFake())
	files := buildFiles(&record)
	if len(files) != 1 || len(files[0].ZIPEntries) != 2 {
		t.Fatalf("files = %+v", files)
	}
	archive := openReviewZIP(t, service, record, files[0])
	if int64(len(archive)) != files[0].SizeBytes {
		t.Fatalf("len=%d Content-Length=%d", len(archive), files[0].SizeBytes)
	}
	first := record.ZIP.Entries[files[0].ZIPEntries[0]].Name
	second := record.ZIP.Entries[files[0].ZIPEntries[1]].Name
	if first == second {
		t.Fatalf("одинаковые basename не разведены: %q", first)
	}
}

func TestZIP64Layout(t *testing.T) {
	keys, err := newZIPKeys("секрет", 2)
	if err != nil {
		t.Fatal(err)
	}
	zip32Max = 1000
	t.Cleanup(func() { zip32Max = uint64(^uint32(0)) })
	const size = 5000
	entry := func(name string, key zipKey) zipFile {
		return zipFile{name: name, size: size, key: key, reader: func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(make([]byte, size))), nil
		}}
	}
	files := []zipFile{entry("big.mkv", keys[0]), entry("second.srt", keys[1])}
	var archive bytes.Buffer
	if err := writeZIP(&archive, files); err != nil {
		t.Fatal(err)
	}
	if int64(archive.Len()) != zipSize(files) {
		t.Fatalf("written=%d zipSize=%d", archive.Len(), zipSize(files))
	}
	legacy := archive.Bytes()[archive.Len()-22:]
	if binary.LittleEndian.Uint32(legacy[12:16]) != ^uint32(0) || binary.LittleEndian.Uint32(legacy[16:20]) != ^uint32(0) {
		t.Fatalf("legacy EOCD = %x", legacy)
	}
	// Независимый разбор: archive/zip читает ZIP64 extra, запись конца и локатор.
	reader, err := zip.NewReader(bytes.NewReader(archive.Bytes()), int64(archive.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(reader.File) != 2 || reader.File[1].Name != "second.srt" || reader.File[1].UncompressedSize64 != size || reader.File[1].CompressedSize64 != size+28 {
		t.Fatalf("каталог = %+v", reader.File)
	}
	offset, err := reader.File[1].DataOffset()
	if err != nil {
		t.Fatal(err)
	}
	if salt := hex.EncodeToString(archive.Bytes()[offset : offset+16]); salt != keys[1].Salt {
		t.Fatalf("соль второго файла по смещению каталога = %s", salt)
	}
}

func TestExportZipKeyLimit(t *testing.T) {
	record, _ := reviewZIPRecord(t, "file.mkv")
	record.ZIP.Entries = nil
	buildFiles(&record)
	if record.Parts[0].State != "fail" || record.Parts[0].Code != "limit" {
		t.Fatalf("part = %+v", record.Parts[0])
	}
}

func TestExportPDFPasswordUsesZIP(t *testing.T) {
	format, found := exportFormat("pdf")
	if !found || format.Password != "zip" {
		t.Fatalf("PDF password = %q", format.Password)
	}
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	req := fixture.request()
	req.Mode, req.Format, req.Password = "frame", "pdf", "секрет"
	at := fixture.now.Add(-time.Hour)
	req.At = &at
	job, err := service.Create(t.Context(), exportTestSession(), cameras, req, PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	finished := finishExportForTest(t, service, fixture.client, job)
	if len(finished.Files) != 1 || finished.Files[0].MediaType != "application/zip" {
		t.Fatalf("files = %+v", finished.Files)
	}
}

func TestExportPlainFileNamesKeepExtensions(t *testing.T) {
	record, _ := reviewZIPRecord(t, "file [1.DeviceIpint].srt", "file.avi")
	record.ZIP = nil
	record.Request.Format = "avi"
	record.Names[0].Name = "camera[2026].avi"
	record.Names[1].Name = "camera[2026].avi"
	files := buildFiles(&record)
	if len(files) != 2 || files[0].Name != "camera[2026].srt" || files[1].Name != "camera[2026].avi" {
		t.Fatalf("names = %+v", files)
	}
}

func TestRequestHashUsesSaltedPBKDF2(t *testing.T) {
	req := CreateRequest{Mode: "video", Format: "mkv", Password: "секрет"}
	const salt = "idem/test"
	got := requestHash(req, salt)
	raw, _ := json.Marshal(req)
	derived, err := pbkdf2.Key(sha1.New, req.Password, []byte(salt), 100000, 32)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(append(raw, derived...))
	if got != hex.EncodeToString(sum[:]) {
		t.Fatalf("hash = %s, want %s", got, hex.EncodeToString(sum[:]))
	}
	if other := requestHash(req, "idem/other"); other == got {
		t.Fatal("соль не влияет на отпечаток")
	}
	req.Password = ""
	if requestHash(req, salt) != requestHash(req, "idem/other") {
		t.Fatal("пустой пароль изменил прежний отпечаток")
	}
}

func TestExportExpiredDropsZIPKeysRetryNeedsPassword(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	req := fixture.request()
	req.Password = "секрет"
	job, err := service.Create(t.Context(), exportTestSession(), cameras, req, PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	finished := finishExportForTest(t, service, fixture.client, job)
	if finished.State != "done" {
		t.Fatalf("state = %s", finished.State)
	}
	fixture.now = finished.ExpiresAt.Add(time.Second)
	if _, err := service.Get(t.Context(), exportTestSession(), job.ID); err != nil {
		t.Fatal(err)
	}
	record, found, err := service.readJob(t.Context(), job.ID)
	if err != nil || !found {
		t.Fatal(err)
	}
	if record.ZIP != nil {
		t.Fatal("ключи ZIP сохранились после срока")
	}
	record.Parts[0].State, record.Parts[0].Code = "fail", "unreachable"
	if _, conflict, err := service.writeJob(t.Context(), record); err != nil || conflict {
		t.Fatalf("conflict=%v err=%v", conflict, err)
	}
	_, err = service.Retry(t.Context(), exportTestSession(), job.ID, RetryRequest{}, PolicyOverride{})
	var p *problem.Problem
	if !errors.As(err, &p) || p.Code != "PASSWORD_REQUIRED" {
		t.Fatalf("retry = %v", err)
	}
}
