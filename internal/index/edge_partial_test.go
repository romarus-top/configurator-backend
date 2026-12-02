package index_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

// edgeRecorder — поддельный NGP с регистратором из трёх каналов и встроенным хранилищем.
func edgeRecorder(t *testing.T) (*ngp.Conn, *fakengp.Server, context.Context) {
	t.Helper()
	var document struct {
		Units []map[string]any `json:"units"`
	}
	if err := json.Unmarshal(data.OneDomain, &document); err != nil {
		t.Fatal(err)
	}
	for _, unit := range document.Units {
		if unit["kind"] != "camera" {
			continue
		}
		properties := unit["properties"].(map[string]any)
		properties["vendor"], properties["model"] = "Virtual", "Virtual"
		delete(properties, "extraArchives")
	}
	patch, err := json.Marshal(map[string]any{"units": document.Units, "stand": map[string]any{"channels": 3}})
	if err != nil {
		t.Fatal(err)
	}
	return startLoadFake(t, patch, fakengp.Options{})
}

// edgeOfRecorder — встроенное хранилище регистратора и его каналы.
func edgeOfRecorder(t *testing.T, idx *index.Index) (index.Entry, []string) {
	t.Helper()
	for _, storage := range byKind(t, idx, "storage") {
		if cameras, _ := storage.Properties["edgeCameraUIDs"].([]string); len(cameras) == 3 {
			return storage, cameras
		}
	}
	t.Fatal("нет встроенного хранилища с тремя каналами")
	return index.Entry{}, nil
}

func setEdgeReplica(t *testing.T, ctx context.Context, conn *ngp.Conn, idx *index.Index, cameraUID string, on bool) {
	t.Helper()
	camera, err := idx.Get(cameraUID)
	if err != nil {
		t.Fatal(err)
	}
	archiveID, _ := camera.Properties["archiveId"].(string)
	archive, err := idx.Get(archiveID)
	if err != nil {
		t.Fatalf("архив %q камеры %s: %v", archiveID, cameraUID, err)
	}
	plan := ngp.ReplicationPlan{}
	if on {
		device := idx.DeviceCameras(cameraUID)
		if len(device) != 3 {
			t.Fatalf("каналов %v", device)
		}
		storage, _ := edgeOfRecorder(t, idx)
		plan.Added = []ngp.UnitAdd{{ParentUID: archive.NGPUID, ParentType: "MultimediaStorage", Type: "Replication", Props: map[string]any{
			"camera_ref": camera.NGPUID, "replication_archive": storage.ArchiveAccessPoint, "constant_replication": false,
		}}}
	} else {
		replications, err := conn.Replications(ctx, camera.NGPUID)
		if err != nil || len(replications) != 1 {
			t.Fatalf("Replications: %+v, %v", replications, err)
		}
		plan.Removed = []ngp.UnitRemove{{UID: replications[0].UID, Type: "Replication"}}
	}
	if result, err := conn.ChangeReplications(ctx, plan); err != nil || len(result.Failed) != 0 {
		t.Fatalf("ChangeReplications: %+v, %v", result, err)
	}
}

// partialReads — все пути, которыми чтение части камер попадает в индекс.
var partialReads = []struct {
	name string
	read func(t *testing.T, ctx context.Context, conn *ngp.Conn, kv unitver.KV, versions *unitver.Store, idx *index.Index, uids []string) *index.Index
}{
	{"WithCameras", func(t *testing.T, ctx context.Context, conn *ngp.Conn, _ unitver.KV, _ *unitver.Store, idx *index.Index, uids []string) *index.Index {
		fresh, err := index.LoadCameras(ctx, conn, idx, uids)
		if err != nil {
			t.Fatal(err)
		}
		return idx.WithCameras(fresh)
	}},
	{"PatchCameras", func(t *testing.T, ctx context.Context, conn *ngp.Conn, kv unitver.KV, versions *unitver.Store, idx *index.Index, uids []string) *index.Index {
		read, err := index.ReadCameraRefresh(ctx, conn, kv, versions, idx, uids)
		if err != nil {
			t.Fatal(err)
		}
		patched, _, err := idx.PatchCameras(read)
		if err != nil {
			t.Fatal(err)
		}
		return patched
	}},
	{"PatchRefresh", func(t *testing.T, ctx context.Context, conn *ngp.Conn, kv unitver.KV, versions *unitver.Store, idx *index.Index, uids []string) *index.Index {
		read, err := index.ReadRefresh(ctx, conn, kv, versions, idx, index.RefreshRequest{Cameras: uids})
		if err != nil {
			t.Fatal(err)
		}
		patched, _, err := idx.PatchRefresh(read)
		if err != nil {
			t.Fatal(err)
		}
		return patched
	}},
}

func assertEdgeEqual(t *testing.T, got, want *index.Index, uid string) {
	t.Helper()
	g, err := got.Get(uid)
	if err != nil {
		t.Fatal(err)
	}
	w, err := want.Get(uid)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("встроенное хранилище после частичного чтения:\n%+v\nполная сборка:\n%+v", g, w)
	}
}

// А8-1: чтение части каналов регистратора не сужает встроенное хранилище до прочитанных каналов.
func TestPartialReadKeepsEmbeddedStorage(t *testing.T) {
	for _, path := range partialReads {
		for _, tc := range []struct {
			name   string
			before []int // каналы, которые забирают запись до правки
			toggle int   // канал, режим которого меняется; -1 — ничего
			on     bool
			read   []int
		}{
			{"первый канал", nil, -1, false, []int{0}},
			{"средний канал", nil, -1, false, []int{1}},
			{"два канала", nil, -1, false, []int{1, 2}},
			{"все забирают", []int{0, 1, 2}, -1, false, []int{1}},
			{"последний включён", []int{0, 1}, 2, true, []int{2}},
			{"один выключен", []int{0, 1, 2}, 1, false, []int{1}},
			{"первый выключен", []int{0, 1, 2}, 0, false, []int{0}},
		} {
			t.Run(path.name+"/"+tc.name, func(t *testing.T) {
				conn, _, ctx := edgeRecorder(t)
				base := buildFrom(t, ctx, conn)
				_, cameras := edgeOfRecorder(t, base)
				for _, n := range tc.before {
					setEdgeReplica(t, ctx, conn, base, cameras[n], true)
				}
				idx := buildFrom(t, ctx, conn)
				storage, _ := edgeOfRecorder(t, idx)
				if tc.toggle >= 0 {
					setEdgeReplica(t, ctx, conn, base, cameras[tc.toggle], tc.on)
				}
				var uids []string
				for _, n := range tc.read {
					uids = append(uids, cameras[n])
				}
				patched := path.read(t, ctx, conn, nil, nil, idx, uids)
				assertEdgeEqual(t, patched, buildFrom(t, ctx, conn), storage.UID)
			})
		}
	}
}

// А8-1: частичное чтение не теряет версию и поля бакенда из записи SharedKV встроенного хранилища,
// а режим all с исключением остаётся режимом all, пока его держат остальные каналы.
func TestPartialReadKeepsEmbeddedStorageRecord(t *testing.T) {
	for _, path := range partialReads {
		t.Run(path.name, func(t *testing.T) {
			conn, _, ctx := edgeRecorder(t)
			versions := unitver.New(unitver.Options{})
			base := buildFrom(t, ctx, conn)
			storage, cameras := edgeOfRecorder(t, base)
			setEdgeReplica(t, ctx, conn, base, cameras[0], true)
			setEdgeReplica(t, ctx, conn, base, cameras[1], true)
			recs, conflict, err := versions.Acquire(ctx, conn, nil, []string{storage.UID}, "test")
			if err != nil || conflict {
				t.Fatalf("Acquire: %v, %v", conflict, err)
			}
			if _, err := versions.Finish(ctx, conn, recs, "test", map[string]unitver.Update{storage.UID: {
				SetProps: true, Bump: true, Props: map[string]any{"replication": map[string]any{
					"mode": "all", "excludedCameras": []any{cameras[2]}, "frameSkip": "keyframes",
				}},
			}}); err != nil {
				t.Fatal(err)
			}
			full := func(prev *index.Index) *index.Index {
				idx, err := index.BuildVersioned(ctx, conn, conn, versions, prev)
				if err != nil {
					t.Fatal(err)
				}
				return idx
			}
			idx := full(nil)
			before, _ := idx.Get(storage.UID)
			if replication, _ := before.Properties["replication"].(map[string]any); replication["mode"] != "all" {
				t.Fatalf("исходный режим: %+v", replication)
			}
			patched := path.read(t, ctx, conn, conn, versions, idx, []string{cameras[1]})
			assertEdgeEqual(t, patched, full(idx), storage.UID)

			// Канал перестал забирать и снова забирает: сохранённый режим all не теряется по дороге.
			setEdgeReplica(t, ctx, conn, base, cameras[1], false)
			patched = path.read(t, ctx, conn, conn, versions, patched, []string{cameras[1]})
			assertEdgeEqual(t, patched, full(idx), storage.UID)
			setEdgeReplica(t, ctx, conn, base, cameras[1], true)
			patched = path.read(t, ctx, conn, conn, versions, patched, []string{cameras[1]})
			assertEdgeEqual(t, patched, full(idx), storage.UID)
		})
	}
}

// П1-1: удаление устройства убирает его встроенное хранилище, удаление канала — канал из хранилища.
func TestRefreshRemovalUpdatesEmbeddedStorage(t *testing.T) {
	for _, versioned := range []bool{false, true} {
		for _, tc := range []struct {
			name    string
			device  bool
			removed []int
			read    []int // каналы той же пачки, которые перечитываются
		}{
			{"устройство", true, nil, nil},
			{"первый канал", false, []int{0}, nil},
			{"средний канал", false, []int{1}, nil},
			{"первый канал и чтение соседа", false, []int{0}, []int{2}},
			{"все каналы", false, []int{0, 1, 2}, nil},
		} {
			t.Run(map[bool]string{false: "без записей/", true: "SharedKV/"}[versioned]+tc.name, func(t *testing.T) {
				conn, server, ctx := edgeRecorder(t)
				versions := (*unitver.Store)(nil)
				if versioned {
					versions = unitver.New(unitver.Options{})
				}
				base := buildRefreshBase(t, ctx, conn, versions)
				storage, cameras := edgeOfRecorder(t, base)
				for _, uid := range cameras {
					setEdgeReplica(t, ctx, conn, base, uid, true)
				}
				idx := buildRefreshBase(t, ctx, conn, versions)
				req := index.RefreshRequest{}
				if tc.device {
					deviceUID := ""
					for uid, device := range idx.Devices() {
						if len(device.Cameras) == 3 {
							deviceUID = uid
						}
					}
					result, err := conn.Remove(ctx, []ngp.UnitRemove{{UID: deviceUID, Type: "DeviceIpint"}})
					if err != nil || len(result.Failed) != 0 {
						t.Fatalf("Remove: %+v, %v", result, err)
					}
					req.RemovedDevices = []string{deviceUID}
				}
				for _, n := range tc.removed {
					camera, _ := idx.Get(cameras[n])
					controlEdit(t, server, `{"uid":"`+camera.NGPUID+`","op":"delete"}`)
					req.RemovedCameras = append(req.RemovedCameras, cameras[n])
				}
				for _, n := range tc.read {
					req.Cameras = append(req.Cameras, cameras[n])
				}
				patched := checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, req)
				var want *index.Index
				var err error
				if versioned {
					want, err = index.BuildVersioned(ctx, conn, conn, versions, idx)
				} else {
					var snapshot index.Snapshot
					if snapshot, err = index.Load(ctx, conn); err == nil {
						want, err = index.Rebuild(snapshot, idx)
					}
				}
				if err != nil {
					t.Fatal(err)
				}
				if !want.Has(storage.UID) {
					if patched.Has(storage.UID) {
						t.Fatal("встроенное хранилище осталось в индексе")
					}
					return
				}
				assertEdgeEqual(t, patched, want, storage.UID)
			})
		}
	}
}

// П1-2: пачка с новой камерой читает хранилища только своих серверов; архив реплики на другом сервере,
// известный индексу, не считается пропавшим.
func TestRefreshAddedCameraKeepsRemoteReplicaArchive(t *testing.T) {
	conn, _, ctx := edgeRecorder(t)
	base := buildFrom(t, ctx, conn)
	storage, cameras := edgeOfRecorder(t, base)
	recorder, err := base.Get(cameras[0])
	if err != nil {
		t.Fatal(err)
	}
	serverID, _ := recorder.Properties["serverId"].(string)
	server, err := base.Get(serverID)
	if err != nil {
		t.Fatal(err)
	}
	var remote index.Entry
	for _, archive := range byKind(t, base, "archive.local") {
		if archive.ParentID != serverID {
			remote = archive
			break
		}
	}
	if remote.UID == "" {
		t.Fatal("нет архива на другом сервере")
	}
	plan, contexts := ngp.ReplicationPlan{}, ngp.ArchiveContextPlan{}
	for _, uid := range cameras {
		camera, err := base.Get(uid)
		if err != nil {
			t.Fatal(err)
		}
		contexts.Added = append(contexts.Added, ngp.UnitAdd{ParentUID: remote.NGPUID, ParentType: "MultimediaStorage", Type: "ArchiveContext", Props: map[string]any{
			"camera_ref": camera.NGPUID, "constant_recording": false,
		}})
		plan.Added = append(plan.Added, ngp.UnitAdd{ParentUID: remote.NGPUID, ParentType: "MultimediaStorage", Type: "Replication", Props: map[string]any{
			"camera_ref": camera.NGPUID, "replication_archive": storage.ArchiveAccessPoint, "constant_replication": false,
		}})
	}
	if result, err := conn.ChangeArchiveContexts(ctx, contexts); err != nil || len(result.Failed) != 0 {
		t.Fatalf("ChangeArchiveContexts: %+v, %v", result, err)
	}
	if result, err := conn.ChangeReplications(ctx, plan); err != nil || len(result.Failed) != 0 {
		t.Fatalf("ChangeReplications: %+v, %v", result, err)
	}
	idx := buildFrom(t, ctx, conn)
	before, _ := idx.Get(storage.UID)
	if replication, _ := before.Properties["replication"].(map[string]any); replication["mode"] != "all" || replication["archiveId"] != remote.UID {
		t.Fatalf("исходный режим: %+v", replication)
	}
	deviceUID, result, err := conn.AddDevice(ctx, server.NGPUID, map[string]any{
		"vendor": "ACME", "model": "Camera1", "display_id": "99101", "display_name": "Новая камера", "address": "192.0.2.101",
	})
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("AddDevice: %+v, %v", result, err)
	}
	req := index.RefreshRequest{
		Cameras: cameras, AddedDevices: []index.RefreshDevice{{UID: deviceUID, NodeUID: server.NGPUID}},
	}
	read, err := index.ReadRefresh(ctx, conn, nil, nil, idx, req)
	if err != nil {
		t.Fatal(err)
	}
	patched, _, err := idx.PatchRefresh(read)
	if err != nil {
		t.Fatal(err)
	}
	assertEdgeEqual(t, patched, buildFrom(t, ctx, conn), storage.UID)
}
