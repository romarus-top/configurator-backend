package ngp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
)

const adapterArchiveStorage = "50000001-0000-4000-8000-000000000000"

func addAdapterContext(t *testing.T, conn *ngp.Conn, ctx context.Context, camera, storage string, constant bool) string {
	t.Helper()
	result, err := conn.ChangeArchiveContexts(ctx, ngp.ArchiveContextPlan{Added: []ngp.UnitAdd{{
		ParentUID: storage, ParentType: "MultimediaStorage", Type: "ArchiveContext",
		Props: map[string]any{"camera_ref": camera, "constant_recording": constant},
	}}})
	if err != nil || len(result.Failed) != 0 || len(result.Added) != 1 {
		t.Fatalf("ChangeArchiveContexts(add): result=%+v err=%v", result, err)
	}
	return result.Added[0].UID
}

func newAdapterArchiveCamera(t *testing.T) (*ngp.Conn, *fakengp.Server, context.Context, string) {
	t.Helper()
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	device, _, err := conn.AddDevice(ctx, adapterNode, adapterDeviceProps("9301"))
	if err != nil {
		t.Fatal(err)
	}
	return conn, server, ctx, device + "/SourceEndpoint.video:0:0"
}

func newAdapterReplication(t *testing.T) (*ngp.Conn, *fakengp.Server, context.Context, string, ngp.Replication) {
	t.Helper()
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	device, _, err := conn.AddDevice(ctx, adapterNode, map[string]any{
		"vendor": "Virtual", "model": "TestDevice", "display_id": "9302", "display_name": "Edge",
	})
	if err != nil {
		t.Fatal(err)
	}
	camera := device + "/SourceEndpoint.video:0:0"
	result, err := conn.ChangeConfig(ctx, nil, []ngp.UnitChange{{
		UID: device + "/EmbeddedStorage.0", Type: "EmbeddedStorage", Props: map[string]any{"enabled": true},
	}}, nil)
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("enable embedded: %+v %v", result, err)
	}
	addAdapterContext(t, conn, ctx, camera, adapterArchiveStorage, true)
	result, err = conn.ChangeReplications(ctx, ngp.ReplicationPlan{Added: []ngp.UnitAdd{{
		ParentUID: adapterArchiveStorage, ParentType: "MultimediaStorage", Type: "Replication",
		Props: map[string]any{
			"camera_ref": camera, "replication_archive": device + "/MultimediaStorage.0", "constant_replication": false,
		},
	}}})
	if err != nil || len(result.Failed) != 0 || len(result.Added) != 1 {
		t.Fatalf("ChangeReplications(add): result=%+v err=%v", result, err)
	}
	replications, err := conn.Replications(ctx, camera)
	if err != nil || len(replications) != 1 {
		t.Fatalf("Replications: %+v err=%v", replications, err)
	}
	return conn, server, ctx, camera, replications[0]
}

func TestAdapterArchiveContextsAndChanges(t *testing.T) {
	conn, server, ctx, camera := newAdapterArchiveCamera(t)
	server.ResetCalls()
	uid := addAdapterContext(t, conn, ctx, camera, adapterArchiveStorage, true)
	if got := server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; got != 1 {
		t.Fatalf("ChangeConfig calls=%d, want 1", got)
	}
	contexts, err := conn.ArchiveContexts(ctx, camera)
	if err != nil || len(contexts) != 1 {
		t.Fatalf("ArchiveContexts: %+v err=%v", contexts, err)
	}
	got := contexts[0]
	if got.UID != uid || got.CameraRef != camera || got.StorageUID != adapterArchiveStorage || !got.IsDefault ||
		!got.ConstantRecording || got.PrerecordSec != 3 || got.DayDepth != 0 || got.SpecificFPS != 0 || len(got.Sources) != 1 {
		t.Fatalf("ArchiveContext = %+v", got)
	}
	result, err := conn.ChangeArchiveContexts(ctx, ngp.ArchiveContextPlan{
		Changed: []ngp.UnitChange{{UID: uid, Type: "ArchiveContext", Props: map[string]any{
			"prerecord_sec": int32(-1), "specific_fps": float64(0.3),
		}}},
		DefaultArchive: &ngp.DefaultArchive{CameraAccessPoint: camera, ArchiveAccessPoint: adapterArchiveStorage + "/MultimediaStorage"},
	})
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("ChangeArchiveContexts(change): %+v err=%v", result, err)
	}
	contexts, err = conn.ArchiveContexts(ctx, camera)
	if err != nil || contexts[0].PrerecordSec != -1 || contexts[0].SpecificFPS != 0.3 || !contexts[0].IsDefault {
		t.Fatalf("после правки: %+v err=%v", contexts, err)
	}
	result, err = conn.ChangeArchiveContexts(ctx, ngp.ArchiveContextPlan{Removed: []ngp.UnitRemove{{UID: uid, Type: "ArchiveContext"}}})
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("ChangeArchiveContexts(remove): %+v err=%v", result, err)
	}
	contexts, err = conn.ArchiveContexts(ctx, camera)
	if err != nil || len(contexts) != 0 {
		t.Fatalf("после удаления: %+v err=%v", contexts, err)
	}
}

func TestAdapterReplicationsAndChanges(t *testing.T) {
	conn, _, ctx, camera, replication := newAdapterReplication(t)
	if replication.UID == "" || replication.CameraRef != camera || replication.StorageUID != adapterArchiveStorage ||
		replication.Origin == "" || replication.OriginStorageSource == "" || replication.BackupSource == "" || replication.ConstantReplication {
		t.Fatalf("Replication = %+v", replication)
	}
	result, err := conn.ChangeReplications(ctx, ngp.ReplicationPlan{Changed: []ngp.UnitChange{{
		UID: replication.UID, Type: "Replication", Props: map[string]any{"specific_fps": float64(5)},
	}}})
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("ChangeReplications(change): %+v err=%v", result, err)
	}
	items, err := conn.Replications(ctx, camera)
	if err != nil || len(items) != 1 || items[0].SpecificFPS != 5 {
		t.Fatalf("после правки: %+v err=%v", items, err)
	}
	result, err = conn.ChangeReplications(ctx, ngp.ReplicationPlan{Removed: []ngp.UnitRemove{{UID: replication.UID, Type: "Replication"}}})
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("ChangeReplications(remove): %+v err=%v", result, err)
	}
	items, err = conn.Replications(ctx, camera)
	if err != nil || len(items) != 0 {
		t.Fatalf("после удаления: %+v err=%v", items, err)
	}
	contexts, err := conn.ArchiveContexts(ctx, camera)
	if err != nil || len(contexts) != 1 || contexts[0].ReplicaSrc {
		t.Fatalf("живой контекст после удаления реплики: %+v err=%v", contexts, err)
	}
}

func TestAdapterHistoryAndCalendar(t *testing.T) {
	conn, server, ctx, camera := newAdapterArchiveCamera(t)
	addAdapterContext(t, conn, ctx, camera, adapterArchiveStorage, false)
	contexts, err := conn.ArchiveContexts(ctx, camera)
	if err != nil || len(contexts) != 1 || len(contexts[0].Sources) != 1 {
		t.Fatalf("ArchiveContexts: %+v err=%v", contexts, err)
	}
	source := contexts[0].Sources[0].AccessPoint
	base := time.Date(2026, 11, 30, 23, 59, 0, 0, time.UTC)
	postAdapterControl(t, server, "/control/history", `{"source":`+strconvQuote(source)+`,"intervals":[[`+historyNumber(base)+`,`+historyNumber(base.Add(time.Minute))+`],[`+historyNumber(base.Add(60500*time.Millisecond))+`,`+historyNumber(base.Add(3*time.Minute))+`]]}`)
	from, to := base.Add(-time.Hour), base.Add(time.Hour)
	history, err := conn.History(ctx, source, from, to)
	if err != nil || history.Result != archivepb.GetHistory2Response_FULL.String() || len(history.Intervals) != 1 ||
		!history.Intervals[0].Begin.Equal(base) || !history.Intervals[0].End.Equal(base.Add(3*time.Minute)) {
		t.Fatalf("History = %+v err=%v", history, err)
	}
	days, err := conn.Calendar(ctx, source, from, to)
	if err != nil || len(days) != 2 || !days[0].Equal(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)) ||
		!days[1].Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("Calendar = %v err=%v", days, err)
	}
	_, err = conn.History(ctx, "hosts/Node1/MultimediaStorage.missing/Sources/src.none", from, to)
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("отказ NGP переведён: %T %v", err, err)
	}
}

func historyNumber(value time.Time) string {
	return fmt.Sprintf("%d", value.UnixMilli()+2208988800000)
}

func strconvQuote(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

func TestAdapterUserLogins(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	logins, err := conn.UserLogins(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, login := range logins {
		found = found || login == "root"
	}
	if !found {
		t.Fatalf("UserLogins = %+v", logins)
	}
}

func TestAdapterProbeVolume(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	storage, _, err := conn.AddStorage(ctx, adapterNode, map[string]any{
		"color": "adapter-probe", "display_name": "Probe", "storage_type": "object",
	})
	if err != nil {
		t.Fatal(err)
	}
	const path = "/var/lib/ngp/adapter-probe"
	_, _, err = conn.AddVolume(ctx, storage, ngp.VolumeProps("object", path, 1<<30))
	if err != nil {
		t.Fatal(err)
	}
	probe, err := conn.ProbeVolume(ctx, "20000001-0000-4000-8000-000000000000", path, "not-written-key")
	if err != nil || probe.Status != archivepb.ProbeVolumeResponse_OK.String() || probe.Label != "adapter-probe" || probe.CapacityBytes != 1<<30 {
		t.Fatalf("ProbeVolume = %+v err=%v", probe, err)
	}
}

func TestAdapterBackupAndLostReply(t *testing.T) {
	conn, _, ctx, _, replication := newAdapterReplication(t)
	begin := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	task, err := conn.MakeBackup(ctx, replication.BackupSource, []ngp.BackupInterval{{Begin: begin, End: begin.Add(time.Minute)}})
	if err != nil || task.TaskID == "" || task.WorkerID == "" {
		t.Fatalf("MakeBackup = %+v err=%v", task, err)
	}
	progress, err := conn.BackupProgress(ctx, replication.BackupSource)
	if err != nil || progress.WorkerID == "" {
		t.Fatalf("BackupProgress = %+v err=%v", progress, err)
	}
	if err := conn.CancelBackup(ctx, replication.BackupSource, "unknown-task"); err != nil {
		t.Fatalf("CancelBackup: %v", err)
	}
}

func TestMakeBackupLostReplyUnknown(t *testing.T) {
	conn, server, ctx, _, replication := newAdapterReplication(t)
	postAdapterControl(t, server, "/control/backup-lost-reply", `{"on":true}`)
	_, err := conn.MakeBackup(ctx, replication.BackupSource, nil)
	if !errors.Is(err, ngp.ErrUnknownOutcome) || status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("потерянный ответ: %T %v", err, err)
	}
}

func TestArchiveChangesKeepNGPError(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	postAdapterControl(t, server, "/control/fail-next", `{"method":"ChangeConfig","n":1}`)
	_, err := conn.ChangeArchiveContexts(ctx, ngp.ArchiveContextPlan{Removed: []ngp.UnitRemove{{UID: "context", Type: "ArchiveContext"}}})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("ChangeArchiveContexts перевёл отказ NGP: %T %v", err, err)
	}
	postAdapterControl(t, server, "/control/fail-next", `{"method":"ChangeConfig","n":1}`)
	_, err = conn.ChangeReplications(ctx, ngp.ReplicationPlan{Removed: []ngp.UnitRemove{{UID: "replication", Type: "Replication"}}})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("ChangeReplications перевёл отказ NGP: %T %v", err, err)
	}
}

func TestArchiveWritesExpiredContextNoSend(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	server.ResetCalls()
	expired, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancel()
	calls := []struct {
		name string
		call func() error
	}{
		{"ChangeArchiveContexts", func() error {
			_, err := conn.ChangeArchiveContexts(expired, ngp.ArchiveContextPlan{Removed: []ngp.UnitRemove{{UID: "context", Type: "ArchiveContext"}}})
			return err
		}},
		{"ChangeReplications", func() error {
			_, err := conn.ChangeReplications(expired, ngp.ReplicationPlan{Removed: []ngp.UnitRemove{{UID: "replication", Type: "Replication"}}})
			return err
		}},
		{"CreateBookmark", func() error { _, err := conn.CreateBookmark(expired, ngp.Bookmark{}); return err }},
		{"MakeBackup", func() error { _, err := conn.MakeBackup(expired, "source", nil); return err }},
		{"CancelBackup", func() error { return conn.CancelBackup(expired, "source", "task") }},
	}
	for _, call := range calls {
		t.Run(call.name, func(t *testing.T) {
			if err := call.call(); !errors.Is(err, ngp.ErrNotSent) {
				t.Fatalf("err=%v, ожидали ErrNotSent", err)
			}
		})
	}
	for method, count := range server.Calls() {
		if count != 0 {
			t.Fatalf("истёкший контекст вызвал %s: %d", method, count)
		}
	}
}

// ПС-1: NGP отдаёт в StorageSource.binding точку камеры, привязку встроенного архива без юнита ArchiveContext и
// звуковые источники. Привязки и реплики читаются по хранилищу и камере, источник — видеодорожка камеры.
func TestAdapterArchiveContextsSkipEmbeddedAndAudio(t *testing.T) {
	conn, _, ctx, camera, replication := newAdapterReplication(t)
	contexts, err := conn.ArchiveContexts(ctx, camera)
	if err != nil || len(contexts) != 1 {
		t.Fatalf("ArchiveContexts: %+v err=%v", contexts, err)
	}
	got := contexts[0]
	if got.UID != ngp.ArchiveContextUID(adapterArchiveStorage, camera) || got.StorageUID != adapterArchiveStorage ||
		len(got.Sources) != 1 || !got.ReplicaSrc {
		t.Fatalf("ArchiveContext = %+v", got)
	}
	if replication.BackupSource == "" || strings.HasSuffix(replication.BackupSource, ".audio") ||
		strings.HasSuffix(replication.OriginStorageSource, "audio:0") || replication.CameraRef != camera {
		t.Fatalf("Replication = %+v", replication)
	}
}

// ПС-1: постоянная реплика из серверного архива — источник с origin_storage, а не живая привязка.
func TestAdapterConstantReplicaIsNotLiveContext(t *testing.T) {
	conn, _, ctx, camera := newAdapterArchiveCamera(t)
	const other = "50000004-0000-4000-8000-000000000000"
	addAdapterContext(t, conn, ctx, camera, adapterArchiveStorage, true)
	addAdapterContext(t, conn, ctx, camera, other, false)
	result, err := conn.ChangeReplications(ctx, ngp.ReplicationPlan{Added: []ngp.UnitAdd{{
		ParentUID: other, ParentType: "MultimediaStorage", Type: "Replication",
		Props: map[string]any{
			"camera_ref": camera, "replication_archive": adapterArchiveStorage + "/MultimediaStorage", "constant_replication": true,
		},
	}}})
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("ChangeReplications: %+v err=%v", result, err)
	}
	contexts, err := conn.ArchiveContexts(ctx, camera)
	if err != nil || len(contexts) != 2 {
		t.Fatalf("ArchiveContexts: %+v err=%v", contexts, err)
	}
	for _, item := range contexts {
		if len(item.Sources) != 1 {
			t.Errorf("источники %s: %+v", item.StorageUID, item.Sources)
		}
	}
	replications, err := conn.Replications(ctx, camera)
	if err != nil || len(replications) != 1 || !replications[0].ConstantReplication || replications[0].BackupSource != "" {
		t.Fatalf("Replications: %+v err=%v", replications, err)
	}
}
