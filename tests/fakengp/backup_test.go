package fakengp_test

import (
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
)

func newBackupEnv(t *testing.T) (archiveBindingEnv, string) {
	t.Helper()
	fixture, origin := newReplicationEnv(t)
	_, resp := addTestArchiveContext(t, fixture, fixture.storages[0], boolChangeProperty("constant_recording", true))
	if len(resp.GetFailed()) != 0 {
		t.Fatalf("живой контекст: %v", resp.GetFailedReason())
	}
	_, resp = addTestReplication(t, fixture, origin)
	if len(resp.GetFailed()) != 0 {
		t.Fatalf("Replication: %v", resp.GetFailedReason())
	}
	binding := bindingByStorage(t, testArchiveBindings(t, fixture), fixture.storages[0])
	for _, source := range binding.GetSources() {
		if source.GetOriginStorageSource() != "" {
			return fixture, source.GetAccessPoint()
		}
	}
	t.Fatal("BackupSource не найден")
	return fixture, ""
}

func makeTestBackup(fixture archiveBindingEnv, source string, intervals []*archivepb.BackupTimeInterval) (*archivepb.MakeBackupResponse, error) {
	return archivepb.NewBackupSourceServiceClient(fixture.env.conn).MakeBackup(withToken(fixture.token), &archivepb.MakeBackupRequest{
		AccessPoint: source, Intervals: intervals,
	})
}

func TestMakeBackupAcceptsAnyIntervals(t *testing.T) {
	fixture, source := newBackupEnv(t)
	tests := [][]*archivepb.BackupTimeInterval{
		nil,
		{{BeginTime: 0, EndTime: 0}},
		{{BeginTime: 2000, EndTime: 1000}},
		{{BeginTime: 1000, EndTime: 2000}, {BeginTime: 3000, EndTime: 4000}, {BeginTime: 5000, EndTime: 6000}},
	}
	seen := map[string]bool{}
	for _, intervals := range tests {
		resp, err := makeTestBackup(fixture, source, intervals)
		if err != nil || resp.GetTaskId() == "" || seen[resp.GetTaskId()] {
			t.Fatalf("MakeBackup(%v): resp=%v err=%v", intervals, resp, err)
		}
		seen[resp.GetTaskId()] = true
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			resp, err := makeTestBackup(fixture, source, nil)
			if err == nil && resp.GetTaskId() == "" {
				err = fmt.Errorf("пустой task_id")
			}
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("одновременный MakeBackup: %v", err)
		}
	}
}

func TestMakeBackupPlainSourceInternal(t *testing.T) {
	fixture, source := newHistoryEnv(t)
	_, err := makeTestBackup(fixture, source, nil)
	if status.Code(err) != codes.Internal {
		t.Fatalf("MakeBackup на обычном StorageSource: %v", err)
	}
}

func TestCancelUnknownBackupOk(t *testing.T) {
	fixture, source := newBackupEnv(t)
	_, err := archivepb.NewBackupSourceServiceClient(fixture.env.conn).CancelBackup(withToken(fixture.token), &archivepb.CancelBackupRequest{
		AccessPoint: source, TaskId: "no-such-task",
	})
	if err != nil {
		t.Fatalf("CancelBackup неизвестной задачи: %v", err)
	}
}

func TestMakeBackupLostReply(t *testing.T) {
	fixture, source := newBackupEnv(t)
	recorder := postControlPath(t, fixture.server.ControlHandler(), "/control/backup-lost-reply", `{"on":true}`)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("POST /control/backup-lost-reply: %d %s", recorder.Code, recorder.Body)
	}
	resp, err := makeTestBackup(fixture, source, []*archivepb.BackupTimeInterval{{BeginTime: 1000, EndTime: 2000}})
	if status.Code(err) != codes.DeadlineExceeded || resp != nil {
		t.Fatalf("потерянный ответ: resp=%v err=%v", resp, err)
	}
	client := archivepb.NewBackupSourceServiceClient(fixture.env.conn)
	progress, err := client.IsBackupInProgress(withToken(fixture.token), &archivepb.IsBackupInProgressRequest{AccessPoint: source})
	if err != nil || !progress.GetInProgress() {
		t.Fatalf("задача не применена: progress=%v err=%v", progress, err)
	}
	rest, err := client.GetRestProgress(withToken(fixture.token), &archivepb.GetRestProgressRequest{AccessPoint: source, Time: 2000})
	if err != nil || rest.GetWorkerId() == "" {
		t.Fatalf("GetRestProgress: resp=%v err=%v", rest, err)
	}

	deadline := time.Now().Add(time.Second)
	for {
		history, historyErr := archivepb.NewArchiveServiceClient(fixture.env.conn).GetHistory2(withToken(fixture.token), &archivepb.GetHistory2Request{
			AccessPoint: source, BeginTime: 0, EndTime: 3000,
		})
		if historyErr == nil && len(history.GetIntervals()) == 1 && history.GetIntervals()[0].GetBeginTime() == 1000 && history.GetIntervals()[0].GetEndTime() == 2000 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("интервал не появился в истории источника реплики: history=%v err=%v", history, historyErr)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestBundleBackupEmptyOK(t *testing.T) {
	fixture := newArchiveBindingEnv(t)
	stream, err := archivepb.NewBackupSourceServiceClient(fixture.env.conn).BundleBackup(withToken(fixture.token), &archivepb.BundleBackupRequest{})
	if err != nil {
		t.Fatalf("BundleBackup: %v", err)
	}
	resp, err := stream.Recv()
	if err != nil || resp.GetStatus() != archivepb.BundleBackupResponse_DONE {
		t.Fatalf("BundleBackup без точек: resp=%v err=%v", resp, err)
	}
}
