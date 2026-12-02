package exports

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"configurator-backend/internal/ngp"
)

type leaseRecord struct {
	Instance string    `json:"instance"`
	Gen      int64     `json:"gen"`
	Until    time.Time `json:"until"`
}

type rawFileRecord struct {
	Path string `json:"path"`
	Size uint64 `json:"size"`
	MIME string `json:"mime"`
}

type partRecord struct {
	UID     string          `json:"uid"`
	From    *time.Time      `json:"from,omitempty"`
	To      *time.Time      `json:"to,omitempty"`
	At      *time.Time      `json:"at,omitempty"`
	State   string          `json:"state"`
	Percent int             `json:"percent"`
	Code    string          `json:"code,omitempty"`
	Partial bool            `json:"partial,omitempty"`
	Session string          `json:"session,omitempty"`
	Files   []rawFileRecord `json:"files,omitempty"`
}

type fileRecord struct {
	ID         string    `json:"id"`
	UID        string    `json:"uid,omitempty"`
	Name       string    `json:"name"`
	SizeBytes  int64     `json:"sizeBytes"`
	SHA256     string    `json:"sha256,omitempty"`
	MediaType  string    `json:"mediaType"`
	ExpiresAt  time.Time `json:"expiresAt"`
	Session    string    `json:"session"`
	Path       string    `json:"path"`
	Part       int       `json:"part"`
	ZIP        bool      `json:"zip,omitempty"`
	ZIPEntries []int     `json:"zipEntries,omitempty"`
}

type zipRecord struct {
	Entries []zipEntry `json:"entries"`
}

type jobRecord struct {
	V                 int           `json:"v"`
	ID                string        `json:"id"`
	ByID              string        `json:"byId"`
	By                string        `json:"by"`
	CreatedAt         time.Time     `json:"createdAt"`
	FinishedAt        *time.Time    `json:"finishedAt,omitempty"`
	ExpiresAt         *time.Time    `json:"expiresAt,omitempty"`
	RetryOf           string        `json:"retryOf,omitempty"`
	Request           CreateRequest `json:"request"`
	Cameras           []Camera      `json:"cameras"`
	Names             []CheckFile   `json:"names"`
	State             string        `json:"state"`
	Progress          Progress      `json:"progress"`
	Parts             []partRecord  `json:"parts"`
	Files             []fileRecord  `json:"files"`
	Enforced          Enforced      `json:"enforced"`
	Transcode         bool          `json:"transcode"`
	ZIP               *zipRecord    `json:"zip,omitempty"`
	PasswordProtected bool          `json:"passwordProtected,omitempty"`
	Lease             *leaseRecord  `json:"lease,omitempty"`
	TouchedAt         time.Time     `json:"touchedAt,omitempty"`
	Revision          string        `json:"-"`
}

type idemRecord struct {
	ExportID string    `json:"exportId"`
	BodyHash string    `json:"bodyHash"`
	At       time.Time `json:"at"`
}

func jobKey(id string) string { return JobPrefix + id }

func idemKey(userID, key string) string {
	sum := sha256.Sum256([]byte(userID + "\x00" + key))
	return idemPrefix + hex.EncodeToString(sum[:])
}

func requestHash(req CreateRequest, salt string) string {
	raw, _ := json.Marshal(req)
	if req.Password == "" {
		password := sha256.Sum256(nil)
		sum := sha256.Sum256(append(raw, password[:]...))
		return hex.EncodeToString(sum[:])
	}
	derived, err := pbkdf2.Key(sha1.New, req.Password, []byte(salt), 100000, 32)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(append(raw, derived...))
	return hex.EncodeToString(sum[:])
}

func newUUID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic(err)
	}
	raw[6] = raw[6]&0x0f | 0x40
	raw[8] = raw[8]&0x3f | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16])
}

func publicJob(record jobRecord) Job {
	parts := make([]Part, len(record.Parts))
	for i, part := range record.Parts {
		parts[i] = Part{UID: part.UID, From: part.From, To: part.To, At: part.At, State: part.State,
			Percent: part.Percent, Code: part.Code, Partial: part.Partial}
	}
	files := make([]File, len(record.Files))
	for i, file := range record.Files {
		files[i] = publicFile(file)
	}
	if parts == nil {
		parts = []Part{}
	}
	if files == nil {
		files = []File{}
	}
	return Job{
		ID: record.ID, State: record.State, CreatedAt: record.CreatedAt, FinishedAt: record.FinishedAt,
		ExpiresAt: record.ExpiresAt, By: record.By, Progress: record.Progress, Parts: parts, Files: files,
		Request: record.Request, Enforced: record.Enforced, Transcode: record.Transcode, RetryOf: record.RetryOf,
	}
}

func publicFile(file fileRecord) File {
	return File{ID: file.ID, UID: file.UID, Name: file.Name, SizeBytes: file.SizeBytes,
		SHA256: file.SHA256, MediaType: file.MediaType, ExpiresAt: file.ExpiresAt}
}

func (s *Service) readJob(ctx context.Context, id string) (jobRecord, bool, error) {
	return readJobRecord(ctx, s, id)
}

func readJobRecord(ctx context.Context, s *Service, id string) (jobRecord, bool, error) {
	records, err := s.kv.KVGet(ctx, []ngp.KVRecord{{Key: jobKey(id)}}, false)
	if err != nil {
		return jobRecord{}, false, err
	}
	for _, record := range records {
		if record.Key != jobKey(id) || record.Revision == "" || len(record.Value) == 0 {
			continue
		}
		var job jobRecord
		if err := json.Unmarshal(record.Value, &job); err != nil {
			return jobRecord{}, false, fmt.Errorf("exports: запись %s: %w", id, err)
		}
		job.Revision = record.Revision
		return job, true, nil
	}
	return jobRecord{}, false, nil
}

func (s *Service) listJobs(ctx context.Context) ([]jobRecord, error) {
	records, err := s.kv.KVGet(ctx, nil, false)
	if err != nil {
		return nil, err
	}
	jobs := make([]jobRecord, 0)
	for _, record := range records {
		if !strings.HasPrefix(record.Key, JobPrefix) || record.Key == linkKeyRecord || record.Revision == "" || len(record.Value) == 0 {
			continue
		}
		var job jobRecord
		if err := json.Unmarshal(record.Value, &job); err != nil {
			return nil, fmt.Errorf("exports: запись %s: %w", record.Key, err)
		}
		job.Revision = record.Revision
		jobs = append(jobs, job)
	}
	return jobs, nil
}

func (s *Service) writeJob(ctx context.Context, job jobRecord) (string, bool, error) {
	raw, err := json.Marshal(job)
	if err != nil {
		return job.Revision, false, err
	}
	result, err := s.kv.KVCommit(ctx, []ngp.KVRecord{{Key: jobKey(job.ID), Revision: job.Revision, Value: raw}})
	if err != nil {
		return job.Revision, false, err
	}
	if result.Conflict {
		return job.Revision, true, nil
	}
	for _, updated := range result.Updated {
		if updated.Key == jobKey(job.ID) {
			return updated.Revision, false, nil
		}
	}
	return job.Revision, false, nil
}

func (s *Service) readIdem(ctx context.Context, userID, key string) (idemRecord, string, bool, error) {
	if key == "" {
		return idemRecord{}, "", false, nil
	}
	records, err := s.kv.KVGet(ctx, []ngp.KVRecord{{Key: idemKey(userID, key)}}, false)
	if err != nil {
		return idemRecord{}, "", false, err
	}
	for _, record := range records {
		if record.Key != idemKey(userID, key) || len(record.Value) == 0 {
			continue
		}
		var value idemRecord
		if err := json.Unmarshal(record.Value, &value); err != nil {
			return idemRecord{}, "", false, err
		}
		return value, record.Revision, true, nil
	}
	return idemRecord{}, "", false, nil
}

func (s *Service) createRecords(ctx context.Context, job jobRecord, idem idemRecord, idemKey string) (bool, error) {
	jobRaw, err := json.Marshal(job)
	if err != nil {
		return false, err
	}
	set := []ngp.KVRecord{{Key: jobKey(job.ID), Value: jobRaw}}
	if idemKey != "" {
		idemRaw, err := json.Marshal(idem)
		if err != nil {
			return false, err
		}
		set = append(set, ngp.KVRecord{Key: idemKey, Value: idemRaw})
	}
	result, err := s.kv.KVCommit(ctx, set)
	return result.Conflict, err
}

func owns(session ngp.Session, job jobRecord) bool {
	if job.ByID != "" {
		return session.UserID == job.ByID
	}
	return session.Login == job.By
}

func activeJob(job jobRecord) bool { return job.State == "queued" || job.State == "running" }

func finishedJob(job jobRecord) bool {
	return job.State == "done" || job.State == "failed" || job.State == "cancelled"
}

func (s *Service) ImportFixture(ctx context.Context, patch []byte) error {
	if len(patch) == 0 {
		return nil
	}
	var input struct {
		Exports []Job `json:"exports"`
	}
	if err := json.Unmarshal(patch, &input); err != nil {
		return err
	}
	for _, public := range input.Exports {
		record := jobRecord{
			V: 1, ID: public.ID, By: public.By, CreatedAt: public.CreatedAt, FinishedAt: public.FinishedAt,
			ExpiresAt: public.ExpiresAt, RetryOf: public.RetryOf, Request: public.Request, State: public.State,
			Progress: public.Progress, Enforced: public.Enforced, Transcode: public.Transcode,
			Parts: make([]partRecord, len(public.Parts)), Files: make([]fileRecord, len(public.Files)),
		}
		for i, part := range public.Parts {
			record.Parts[i] = partRecord{UID: part.UID, From: part.From, To: part.To, At: part.At,
				State: part.State, Percent: part.Percent, Code: part.Code, Partial: part.Partial}
		}
		for i, file := range public.Files {
			record.Files[i] = fileRecord{ID: file.ID, UID: file.UID, Name: file.Name, SizeBytes: file.SizeBytes,
				SHA256: file.SHA256, MediaType: file.MediaType, ExpiresAt: file.ExpiresAt, Part: i}
		}
		conflict, err := s.createRecords(ctx, record, idemRecord{}, "")
		if err != nil {
			return err
		}
		if conflict {
			return fmt.Errorf("exports: fixture %s уже существует", record.ID)
		}
	}
	return nil
}
