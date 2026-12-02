package exports

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

func (s *Service) Link(ctx context.Context, session ngp.Session, id, fileID string, options LinkOptions) (Link, error) {
	record, found, err := s.readJob(ctx, id)
	if err != nil {
		return Link{}, err
	}
	if !found {
		return Link{}, notFoundExport()
	}
	if !owns(session, record) {
		return Link{}, exportError(http.StatusForbidden, problem.CodePermissionDenied, "Файл получает только автор", "", nil)
	}
	if record.State == "expired" || record.ExpiresAt != nil && !s.Now().Before(*record.ExpiresAt) {
		return Link{}, exportError(http.StatusGone, "EXPORT_EXPIRED", "Файл удалён по сроку", "", nil)
	}
	file, found := findFile(record, fileID)
	if !found {
		return Link{}, exportError(http.StatusNotFound, problem.CodeNotFound, "Файл не найден", "", nil)
	}
	expires := s.Now().Add(s.LinkTTL)
	token, err := s.linkToken(ctx, record.ID, file.ID, expires.Unix())
	if err != nil {
		return Link{}, err
	}
	if options.Stub {
		return Link{URL: "stub://export/" + record.ID + "/" + file.ID + "/" + url.PathEscape(file.Name) + "?t=" + token, ExpiresAt: expires}, nil
	}
	base := strings.TrimRight(options.BaseURL, "/")
	address := base + "/exports/" + record.ID + "/files/" + file.ID + "/content?expires=" +
		strconv.FormatInt(expires.Unix(), 10) + "&token=" + url.QueryEscape(token)
	return Link{URL: address, ExpiresAt: expires}, nil
}

func findFile(record jobRecord, id string) (fileRecord, bool) {
	for _, file := range record.Files {
		if file.ID == id {
			return file, true
		}
	}
	return fileRecord{}, false
}

func (s *Service) linkToken(ctx context.Context, id, file string, expires int64) (string, error) {
	key, err := s.linkKey(ctx)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = io.WriteString(mac, id+"\n"+file+"\n"+strconv.FormatInt(expires, 10))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func (s *Service) linkKey(ctx context.Context) ([]byte, error) {
	s.linkMu.Lock()
	defer s.linkMu.Unlock()
	if len(s.LinkKey) > 0 {
		return s.LinkKey, nil
	}
	for attempt := 0; attempt < 3; attempt++ {
		records, err := s.kv.KVGet(ctx, []ngp.KVRecord{{Key: linkKeyRecord}}, false)
		if err != nil {
			return nil, err
		}
		revision := ""
		for _, record := range records {
			if record.Key == linkKeyRecord && len(record.Value) == 32 {
				s.LinkKey = append([]byte(nil), record.Value...)
				return s.LinkKey, nil
			}
			if record.Key == linkKeyRecord {
				revision = record.Revision
			}
		}
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		result, err := s.kv.KVCommit(ctx, []ngp.KVRecord{{Key: linkKeyRecord, Revision: revision, Value: key}})
		if err != nil {
			return nil, err
		}
		if !result.Conflict {
			s.LinkKey = key
			return key, nil
		}
	}
	return nil, exportError(http.StatusConflict, problem.CodeBusy, "Ключ ссылок выгрузки меняется параллельно", "", nil)
}

// ForgetLinkKey забывает ключ ссылок: сброс тестового стенда очищает SharedKV, где он лежит.
func (s *Service) ForgetLinkKey() {
	s.linkMu.Lock()
	defer s.linkMu.Unlock()
	s.LinkKey = nil
}

func (s *Service) Stat(ctx context.Context, _ ngp.Session, id, fileID string, expires int64, token string) (File, error) {
	_, file, err := s.authorizedFile(ctx, id, fileID, expires, token)
	return publicFile(file), err
}

func (s *Service) authorizedFile(ctx context.Context, id, fileID string, expires int64, token string) (jobRecord, fileRecord, error) {
	var record jobRecord
	var file fileRecord
	err := s.withAuthor(ctx, "", func(ctx context.Context, _ ngp.Session) error {
		var found bool
		var err error
		record, found, err = s.readJob(ctx, id)
		if err != nil {
			return err
		}
		if !found {
			return notFoundExport()
		}
		if expires < s.Now().Unix() || record.State == "expired" || record.ExpiresAt != nil && !s.Now().Before(*record.ExpiresAt) {
			return exportError(http.StatusGone, "EXPORT_EXPIRED", "Ссылка или файл истекли", "", nil)
		}
		expected, err := s.linkToken(ctx, id, fileID, expires)
		if err != nil {
			return err
		}
		if subtle.ConstantTimeCompare([]byte(expected), []byte(token)) != 1 {
			return exportError(http.StatusForbidden, problem.CodePermissionDenied, "Подпись ссылки не совпадает", "", nil)
		}
		file, found = findFile(record, fileID)
		if !found {
			return exportError(http.StatusNotFound, problem.CodeNotFound, "Файл не найден", "", nil)
		}
		return nil
	})
	return record, file, err
}

func (s *Service) Open(ctx context.Context, _ ngp.Session, id, fileID string, expires int64, token string, offset int64) (Download, error) {
	record, file, err := s.authorizedFile(ctx, id, fileID, expires, token)
	if err != nil {
		return Download{}, err
	}
	if offset < 0 || offset >= file.SizeBytes && file.SizeBytes > 0 {
		return Download{}, exportError(http.StatusRequestedRangeNotSatisfiable, "RANGE_NOT_SATISFIABLE", "Смещение за пределами файла", "", map[string]any{"size": file.SizeBytes})
	}
	if file.ZIP {
		var reader io.ReadCloser
		err = s.withAuthor(ctx, record.By, func(ctx context.Context, _ ngp.Session) error {
			var err error
			reader, err = s.openZIP(ctx, record, file)
			return err
		})
		if err != nil {
			return Download{}, err
		}
		if offset > 0 {
			if _, err := io.CopyN(io.Discard, reader, offset); err != nil {
				reader.Close()
				return Download{}, err
			}
		}
		return Download{File: publicFile(file), Reader: reader}, nil
	}
	var reader io.ReadCloser
	err = s.withAuthor(ctx, record.By, func(ctx context.Context, _ ngp.Session) error {
		var err error
		reader, err = s.ngp.ExportDownloadRange(ctx, file.Session, file.Path, offset)
		return err
	})
	if err != nil {
		return Download{}, err
	}
	return Download{File: publicFile(file), Reader: reader}, nil
}

func (s *Service) openZIP(ctx context.Context, record jobRecord, file fileRecord) (io.ReadCloser, error) {
	if record.ZIP == nil {
		return nil, exportError(http.StatusNotFound, problem.CodeNotFound, "Ключи ZIP не найдены", "", nil)
	}
	files := make([]zipFile, 0, len(file.ZIPEntries))
	for _, index := range file.ZIPEntries {
		if index < 0 || index >= len(record.ZIP.Entries) {
			return nil, exportError(http.StatusNotFound, problem.CodeNotFound, "Запись ZIP не найдена", "", nil)
		}
		entry := record.ZIP.Entries[index]
		if entry.Session == "" || entry.Name == "" {
			return nil, exportError(http.StatusNotFound, problem.CodeNotFound, "Исходный файл ZIP не найден", "", nil)
		}
		entryCopy := entry
		files = append(files, zipFile{name: entry.Name, size: entry.Size, key: entryCopy, reader: func() (io.ReadCloser, error) {
			return s.ngp.ExportDownload(ctx, entryCopy.Session, entryCopy.File)
		}})
	}
	reader, writer := io.Pipe()
	go func() {
		_ = writer.CloseWithError(writeZIP(writer, files))
	}()
	return reader, nil
}
