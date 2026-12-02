package archfetch_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"configurator-backend/internal/archfetch"
	"configurator-backend/internal/extid"
	"configurator-backend/internal/ngp"
)

type kvFake struct {
	mu          sync.Mutex
	records     map[string]ngp.KVRecord
	seq         int
	commitCalls int
}

func newKVFake() *kvFake { return &kvFake{records: map[string]ngp.KVRecord{}} }

func (f *kvFake) KVGet(_ context.Context, items []ngp.KVRecord, _ bool) ([]ngp.KVRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var result []ngp.KVRecord
	for _, item := range items {
		if record, ok := f.records[item.Key]; ok {
			record.Value = append([]byte(nil), record.Value...)
			result = append(result, record)
		}
	}
	return result, nil
}

func (f *kvFake) KVCommit(_ context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.commitCalls++
	for _, record := range set {
		current, exists := f.records[record.Key]
		if exists && current.Revision != record.Revision || !exists && record.Revision != "" {
			return ngp.KVCommitResult{Conflict: true}, nil
		}
	}
	result := ngp.KVCommitResult{}
	for _, record := range set {
		f.seq++
		record.Revision = time.Duration(f.seq).String()
		record.Value = append([]byte(nil), record.Value...)
		f.records[record.Key] = record
		result.Updated = append(result.Updated, ngp.KVRecord{Key: record.Key, Revision: record.Revision})
	}
	return result, nil
}

type fetchNGP struct {
	mu              sync.Mutex
	contexts        []ngp.ArchiveContext
	replications    []ngp.Replication
	backupErr       error
	backupCalls     int
	backupIntervals [][]ngp.BackupInterval
	backupStarted   chan struct{}
	backupRelease   chan struct{}
	histories       map[string]ngp.History
}

func (f *fetchNGP) ArchiveContexts(context.Context, string) ([]ngp.ArchiveContext, error) {
	return f.contexts, nil
}

func (f *fetchNGP) Replications(context.Context, string) ([]ngp.Replication, error) {
	return f.replications, nil
}

func (f *fetchNGP) MakeBackup(_ context.Context, _ string, intervals []ngp.BackupInterval) (ngp.BackupTask, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.backupCalls++
	f.backupIntervals = append(f.backupIntervals, append([]ngp.BackupInterval(nil), intervals...))
	started, release := f.backupStarted, f.backupRelease
	f.mu.Unlock()
	if started != nil {
		started <- struct{}{}
	}
	if release != nil {
		<-release
	}
	f.mu.Lock()
	if f.backupErr != nil {
		return ngp.BackupTask{}, f.backupErr
	}
	return ngp.BackupTask{TaskID: "task", WorkerID: "worker"}, nil
}

func (f *fetchNGP) History(_ context.Context, source string, _, _ time.Time) (ngp.History, error) {
	return f.histories[source], nil
}

func fetchCamera() archfetch.Camera {
	return archfetch.Camera{
		UID: extid.FromNGP("camera-ap"), AccessPoint: "camera-ap", ArchiveID: extid.FromNGP("primary"), Location: time.UTC,
	}
}

func primaryContext() ngp.ArchiveContext {
	return ngp.ArchiveContext{StorageUID: "primary", IsDefault: true, Sources: []ngp.ArchiveSource{{AccessPoint: "primary-source"}}}
}

func primaryReplication() ngp.Replication {
	return ngp.Replication{StorageUID: "primary", BackupSource: "backup-source"}
}

func fetchService(client *fetchNGP, kv *kvFake) *archfetch.Service {
	service := archviewlessNew(client, kv)
	service.Now = func() time.Time { return time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC) }
	return service
}

func archviewlessNew(client *fetchNGP, kv *kvFake) *archfetch.Service {
	return archfetch.New(client, kv)
}

func TestFetchQuotaSevenDays(t *testing.T) {
	client := &fetchNGP{contexts: []ngp.ArchiveContext{primaryContext()}, replications: []ngp.Replication{primaryReplication()}}
	service := fetchService(client, newKVFake())
	from := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	result, err := service.Fetch(t.Context(), ngp.Session{UserID: "user-1"}, fetchCamera(), from, from.AddDate(0, 0, 9), false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Accepted != 7 || len(result.Refused) != 2 {
		t.Fatalf("result = %+v", result)
	}
	for _, refusal := range result.Refused {
		if refusal.Reason != "per_person" {
			t.Fatalf("refusal = %+v", refusal)
		}
	}
	client.mu.Lock()
	calls := client.backupCalls
	client.mu.Unlock()
	if calls != 7 {
		t.Fatalf("MakeBackup calls = %d, want 7", calls)
	}
}

func TestFetchNoSourceRefused(t *testing.T) {
	client := &fetchNGP{contexts: []ngp.ArchiveContext{primaryContext()}}
	kv := newKVFake()
	from := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	result, err := fetchService(client, kv).Fetch(t.Context(), ngp.Session{UserID: "user-1"}, fetchCamera(), from, from.AddDate(0, 0, 2), false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Accepted != 0 || len(result.Refused) != 2 {
		t.Fatalf("result = %+v", result)
	}
	for _, refusal := range result.Refused {
		if refusal.Reason != "no_source" {
			t.Fatalf("refusal = %+v", refusal)
		}
	}
	if result.EdgeOrdered == nil || *result.EdgeOrdered != 0 {
		t.Fatalf("edgeOrdered = %+v", result.EdgeOrdered)
	}
	client.mu.Lock()
	calls := client.backupCalls
	client.mu.Unlock()
	kv.mu.Lock()
	commits := kv.commitCalls
	kv.mu.Unlock()
	if calls != 0 || commits != 0 {
		t.Fatalf("MakeBackup = %d, KVCommit = %d", calls, commits)
	}
}

func TestFetchBackupOutcomeCodes(t *testing.T) {
	tests := []struct {
		name      string
		err       error
		wantState string
	}{
		{name: "canceled is unknown", err: status.Error(codes.Canceled, "connection closed"), wantState: "unknown"},
		{name: "unavailable is unknown", err: status.Error(codes.Unavailable, "connection closed"), wantState: "unknown"},
		{name: "resolve is refused", err: status.Error(codes.Unavailable, "Can't resolve reference"), wantState: "refused"},
		{name: "permission is refused", err: status.Error(codes.PermissionDenied, "denied"), wantState: "refused"},
		{name: "internal is refused", err: status.Error(codes.Internal, "wrong source"), wantState: "refused"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := &fetchNGP{
				contexts: []ngp.ArchiveContext{primaryContext()}, replications: []ngp.Replication{primaryReplication()}, backupErr: tc.err,
			}
			from := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
			service := fetchService(client, newKVFake())
			result, err := service.Fetch(t.Context(), ngp.Session{UserID: "user-1"}, fetchCamera(), from, from.AddDate(0, 0, 1), false)
			if err != nil {
				t.Fatal(err)
			}
			switch tc.wantState {
			case "unknown":
				if result.Accepted != 0 || len(result.Refused) != 0 {
					t.Fatalf("first result = %+v", result)
				}
				result, err = service.Fetch(t.Context(), ngp.Session{UserID: "user-1"}, fetchCamera(), from, from.AddDate(0, 0, 1), false)
				if err != nil || result.Accepted != 1 || len(result.Refused) != 0 {
					t.Fatalf("repeat result = %+v err = %v", result, err)
				}
			case "refused":
				if result.Accepted != 0 || len(result.Refused) != 1 {
					t.Fatalf("result = %+v", result)
				}
			}
			client.mu.Lock()
			calls := client.backupCalls
			client.mu.Unlock()
			if calls != 1 {
				t.Fatalf("MakeBackup calls = %d", calls)
			}
		})
	}
}

func TestFetchUnknownIntentHoldsQuota(t *testing.T) {
	client := &fetchNGP{
		contexts: []ngp.ArchiveContext{primaryContext()}, replications: []ngp.Replication{primaryReplication()},
		backupErr: status.Error(codes.DeadlineExceeded, "reply lost"), histories: map[string]ngp.History{},
	}
	service := fetchService(client, newKVFake())
	from := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	if _, err := service.Fetch(t.Context(), ngp.Session{UserID: "user-1"}, fetchCamera(), from, from.AddDate(0, 0, 1), false); err != nil {
		t.Fatal(err)
	}
	client.mu.Lock()
	client.backupErr = nil
	client.mu.Unlock()
	result, err := service.Fetch(t.Context(), ngp.Session{UserID: "user-1"}, fetchCamera(), from, from.AddDate(0, 0, 1), false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Accepted != 1 || len(result.Refused) != 0 {
		t.Fatalf("repeat result = %+v", result)
	}
	client.mu.Lock()
	calls := client.backupCalls
	client.mu.Unlock()
	if calls != 1 {
		t.Fatalf("MakeBackup repeated: calls = %d", calls)
	}
	otherFrom := from.AddDate(0, 0, 1)
	result, err = service.Fetch(t.Context(), ngp.Session{UserID: "user-1"}, fetchCamera(), otherFrom, otherFrom.AddDate(0, 0, 7), false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Accepted != 6 || len(result.Refused) != 1 || result.Refused[0].Reason != "per_person" {
		t.Fatalf("quota after unknown = %+v", result)
	}
}

func TestFetchUnknownFirstResponseIsNotAccepted(t *testing.T) {
	client := &fetchNGP{
		contexts: []ngp.ArchiveContext{primaryContext()}, replications: []ngp.Replication{primaryReplication()},
		backupErr: status.Error(codes.DeadlineExceeded, "reply lost"), histories: map[string]ngp.History{},
	}
	from := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	result, err := fetchService(client, newKVFake()).Fetch(t.Context(), ngp.Session{UserID: "user-1"}, fetchCamera(), from, from.AddDate(0, 0, 1), false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Accepted != 0 || len(result.Refused) != 0 {
		t.Fatalf("unknown result = %+v", result)
	}
}

func TestFetchNoPrimary409(t *testing.T) {
	client := &fetchNGP{contexts: []ngp.ArchiveContext{{StorageUID: "other", IsDefault: false}}}
	camera := fetchCamera()
	_, err := fetchService(client, newKVFake()).Fetch(t.Context(), ngp.Session{UserID: "user-1"}, camera,
		time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC), false)
	if !errors.Is(err, archfetch.ErrNoPrimary) {
		t.Fatalf("error = %v", err)
	}
	client.mu.Lock()
	calls := client.backupCalls
	client.mu.Unlock()
	if calls != 0 {
		t.Fatalf("MakeBackup calls = %d", calls)
	}
}

func TestFetchEdgeOnlyOrdersGapsWithoutQuota(t *testing.T) {
	day := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	client := &fetchNGP{
		contexts: []ngp.ArchiveContext{
			primaryContext(),
			{StorageUID: "embedded", Sources: []ngp.ArchiveSource{{AccessPoint: "embedded-source"}}},
		},
		replications: []ngp.Replication{{StorageUID: "primary", Origin: "device/MultimediaStorage.0", OriginStorageSource: "embedded-source", BackupSource: "backup-source"}},
		histories: map[string]ngp.History{
			"primary-source": {Result: "FULL"},
			"embedded-source": {Result: "FULL", Intervals: []ngp.HistoryInterval{
				{Begin: day.Add(time.Hour), End: day.Add(2 * time.Hour)},
				{Begin: day.Add(3 * time.Hour), End: day.Add(4 * time.Hour)},
			}},
		},
	}
	kv := newKVFake()
	result, err := fetchService(client, kv).Fetch(t.Context(), ngp.Session{UserID: "user-1"}, fetchCamera(), day, day.AddDate(0, 0, 1), true)
	if err != nil {
		t.Fatal(err)
	}
	if result.Accepted != 0 || len(result.Refused) != 0 || result.EdgeOrdered == nil || *result.EdgeOrdered != 2 {
		t.Fatalf("result = %+v", result)
	}
	client.mu.Lock()
	calls := client.backupCalls
	var intervals []ngp.BackupInterval
	if len(client.backupIntervals) > 0 {
		intervals = append(intervals, client.backupIntervals[0]...)
	}
	client.mu.Unlock()
	if calls != 1 || len(intervals) != 2 {
		t.Fatalf("calls = %d intervals = %+v", calls, intervals)
	}
	kv.mu.Lock()
	records := len(kv.records)
	kv.mu.Unlock()
	if records != 0 {
		t.Fatalf("edgeOnly wrote %d quota records", records)
	}
}

func TestFetchEdgeIgnoresServerArchiveOrigin(t *testing.T) {
	day := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	client := &fetchNGP{
		contexts: []ngp.ArchiveContext{primaryContext()},
		replications: []ngp.Replication{{
			StorageUID: "primary", Origin: "hosts/Node1/MultimediaStorage.AliceBlue/MultimediaStorage", OriginStorageSource: "archive-source", BackupSource: "backup-source",
		}},
		histories: map[string]ngp.History{"primary-source": {Result: "FULL"}},
	}
	result, err := fetchService(client, newKVFake()).Fetch(t.Context(), ngp.Session{UserID: "user-1"}, fetchCamera(), day, day.AddDate(0, 0, 1), true)
	if err != nil {
		t.Fatal(err)
	}
	if result.EdgeOrdered == nil || *result.EdgeOrdered != 0 {
		t.Fatalf("result = %+v", result)
	}
	client.mu.Lock()
	calls := client.backupCalls
	client.mu.Unlock()
	if calls != 0 {
		t.Fatalf("MakeBackup calls = %d", calls)
	}
}

func TestFetchEdgeUnknownOutcomeDoesNotFailResponse(t *testing.T) {
	day := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	client := &fetchNGP{
		contexts: []ngp.ArchiveContext{primaryContext()},
		replications: []ngp.Replication{{
			StorageUID: "primary", Origin: "device/MultimediaStorage.0", OriginStorageSource: "embedded-source", BackupSource: "backup-source",
		}},
		backupErr: status.Error(codes.DeadlineExceeded, "reply lost"),
		histories: map[string]ngp.History{
			"primary-source":  {Result: "FULL"},
			"embedded-source": {Result: "FULL", Intervals: []ngp.HistoryInterval{{Begin: day.Add(time.Hour), End: day.Add(2 * time.Hour)}}},
		},
	}
	result, err := fetchService(client, newKVFake()).Fetch(t.Context(), ngp.Session{UserID: "user-1"}, fetchCamera(), day, day.AddDate(0, 0, 1), true)
	if err != nil {
		t.Fatal(err)
	}
	if result.Accepted != 0 || len(result.Refused) != 0 || result.EdgeOrdered == nil || *result.EdgeOrdered != 0 {
		t.Fatalf("result = %+v", result)
	}
}

func TestFetchTwoInstancesReserveExactlySeven(t *testing.T) {
	client := &fetchNGP{
		contexts: []ngp.ArchiveContext{primaryContext()}, replications: []ngp.Replication{primaryReplication()},
		backupStarted: make(chan struct{}, 10), backupRelease: make(chan struct{}),
	}
	kv := newKVFake()
	services := []*archfetch.Service{fetchService(client, kv), fetchService(client, kv)}
	from := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	results := make([]archfetch.Result, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range services {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = services[i].Fetch(context.Background(), ngp.Session{UserID: "user-1"}, fetchCamera(), from, from.AddDate(0, 0, 5), false)
		}()
	}
	<-client.backupStarted
	<-client.backupStarted
	close(client.backupRelease)
	wg.Wait()
	accepted, refused := 0, 0
	for i := range results {
		if errs[i] != nil {
			t.Fatalf("instance %d: %v", i, errs[i])
		}
		accepted += results[i].Accepted
		refused += len(results[i].Refused)
	}
	if accepted != 7 || refused != 3 {
		t.Fatalf("accepted = %d refused = %d, results = %+v", accepted, refused, results)
	}
	client.mu.Lock()
	calls := client.backupCalls
	client.mu.Unlock()
	if calls != 7 {
		t.Fatalf("MakeBackup calls = %d, want 7", calls)
	}
}
