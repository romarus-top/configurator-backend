package index_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

func controlEdit(t *testing.T, server *fakengp.Server, body string) {
	t.Helper()
	rec := httptest.NewRecorder()
	server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/edit", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("/control/edit: %d %s", rec.Code, rec.Body)
	}
}

// БД-4: точечное перечитывание камеры даёт тот же индекс, что Rebuild, и те же изменения, что Diff —
// иначе сверка раз в 10 мин находила бы расхождение, а ETag менялся бы без правки.
func TestPatchCamerasMatchesRebuild(t *testing.T) {
	for _, tc := range []struct {
		name string
		op   string
	}{
		{"переименование", `"op":"rename","name":"Точечная"`},
		{"выключение", `"op":"disable"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn, server, ctx := startLoadFake(t, nil, fakengp.Options{})
			idx := buildFrom(t, ctx, conn)
			camera := byKind(t, idx, "camera")[0]
			controlEdit(t, server, `{"uid":"`+camera.NGPUID+`",`+tc.op+`}`)

			refresh, err := index.ReadCameraRefresh(ctx, conn, nil, nil, idx, []string{camera.UID})
			if err != nil {
				t.Fatal(err)
			}
			patched, changes, err := idx.PatchCameras(refresh)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := index.Load(ctx, conn)
			if err != nil {
				t.Fatal(err)
			}
			want, err := index.Rebuild(snapshot, idx)
			if err != nil {
				t.Fatal(err)
			}
			if diff := index.Diff(patched, want); len(diff) != 0 {
				t.Fatalf("точечный путь расходится с Rebuild: %+v", diff)
			}
			wantChanges := index.Diff(idx, want)
			if len(changes) != len(wantChanges) || len(changes) == 0 {
				t.Fatalf("изменения %+v, Diff %+v", changes, wantChanges)
			}
			// Целиком: поток отбирает изменения по Near и ParentIDs, а не только по UID (api-pages.js:481).
			for n := range changes {
				if !reflect.DeepEqual(changes[n], wantChanges[n]) {
					t.Errorf("изменение %d:\n%+v\nDiff:\n%+v", n, changes[n], wantChanges[n])
				}
			}
		})
	}
}

// С записями SharedKV версия точечного пути — <epoch>.<n>, и n поднимается так же, как в BuildVersioned.
func TestPatchCamerasVersionedMatchesBuildVersioned(t *testing.T) {
	conn, server, ctx := startLoadFake(t, nil, fakengp.Options{})
	versions := unitver.New(unitver.Options{})
	idx, err := index.BuildVersioned(ctx, conn, conn, versions, nil)
	if err != nil {
		t.Fatal(err)
	}
	camera := byKind(t, idx, "camera")[0]
	controlEdit(t, server, `{"uid":"`+camera.NGPUID+`","op":"rename","name":"Мимо бакенда"}`)

	refresh, err := index.ReadCameraRefresh(ctx, conn, conn, versions, idx, []string{camera.UID})
	if err != nil {
		t.Fatal(err)
	}
	patched, changes, err := idx.PatchCameras(refresh)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := patched.Get(camera.UID)
	if _, n, ok := unitver.ParseVersion(got.Version); !ok || n != 2 {
		t.Fatalf("версия после правки мимо бакенда %q, ожидали n=2", got.Version)
	}
	if len(changes) == 0 || changes[0].UID != camera.UID || changes[0].Version != got.Version {
		t.Fatalf("изменения %+v", changes)
	}
	want, err := index.BuildVersioned(ctx, conn, conn, versions, patched)
	if err != nil {
		t.Fatal(err)
	}
	if diff := index.Diff(patched, want); len(diff) != 0 {
		t.Fatalf("точечный путь расходится с BuildVersioned: %+v", diff)
	}
}

// Совпавший etag: индекс хранит ревизию пакета устройства камер.
func TestDeviceETag(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	idx := buildFrom(t, ctx, conn)
	camera := byKind(t, idx, "camera")[0]
	fresh, err := index.LoadCameras(ctx, conn, idx, []string{camera.UID})
	if err != nil {
		t.Fatal(err)
	}
	device, ok := idx.Device(fresh[camera.UID].DeviceUID)
	if !ok || device.ETag == "" || len(device.Cameras) == 0 {
		t.Fatalf("устройство: %+v, ok %v", device, ok)
	}
	if _, ok := idx.Device("нет-такого"); ok {
		t.Fatal("неизвестное устройство найдено")
	}
}

// БД-4: полная сборка не даёт новому etag права пропуска — она могла прочесть NGP посреди чужой
// записи, когда версия ещё старая (приёмка 1.3, ../consolem/tests/api-pages.js:481). Подтверждённый
// etag (точечный путь) сборка переносит, пока пакет не менялся.
func TestBuildVersionedKeepsOnlyConfirmedETags(t *testing.T) {
	conn, server, ctx := startLoadFake(t, nil, fakengp.Options{})
	built, err := index.BuildVersioned(ctx, conn, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	camera := byKind(t, built, "camera")[0]
	deviceOf := func(idx *index.Index) index.DeviceInfo {
		t.Helper()
		for _, d := range idx.Devices() {
			if slices.Contains(d.Cameras, camera.UID) {
				return d
			}
		}
		t.Fatal("устройства камеры нет в индексе")
		return index.DeviceInfo{}
	}
	if etag := deviceOf(built).ETag; etag != "" {
		t.Fatalf("первая сборка: etag %q, ожидали пустой", etag)
	}
	refresh, err := index.ReadCameraRefresh(ctx, conn, nil, nil, built, []string{camera.UID})
	if err != nil {
		t.Fatal(err)
	}
	confirmed, _, err := built.PatchCameras(refresh)
	if err != nil {
		t.Fatal(err)
	}
	etag := deviceOf(confirmed).ETag
	if etag == "" {
		t.Fatal("точечный путь не записал etag")
	}
	again, err := index.BuildVersioned(ctx, conn, nil, nil, confirmed)
	if err != nil {
		t.Fatal(err)
	}
	if got := deviceOf(again).ETag; got != etag {
		t.Fatalf("сборка без правки: etag %q, ожидали подтверждённый %q", got, etag)
	}
	rec := httptest.NewRecorder()
	server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/edit",
		strings.NewReader(`{"op":"rename","uid":"`+camera.NGPUID+`","name":"Мимо бакенда"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("/control/edit: %d %s", rec.Code, rec.Body)
	}
	changed, err := index.BuildVersioned(ctx, conn, nil, nil, again)
	if err != nil {
		t.Fatal(err)
	}
	if got := deviceOf(changed).ETag; got != "" {
		t.Fatalf("сборка после правки мимо бакенда: etag %q, ожидали пустой", got)
	}
}

// БД-4б: вставка и удаление камер дают тот же индекс и те же изменения, что полная сборка.
func TestPatchRefreshCameraInsertDeleteMatchesRebuild(t *testing.T) {
	for _, versioned := range []bool{false, true} {
		t.Run(map[bool]string{false: "без записей", true: "SharedKV"}[versioned], func(t *testing.T) {
			t.Run("создание камеры с привязкой", func(t *testing.T) {
				conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
				versions := (*unitver.Store)(nil)
				if versioned {
					versions = unitver.New(unitver.Options{})
				}
				idx := buildRefreshBase(t, ctx, conn, versions)
				server := byKind(t, idx, "server")[0]
				storage := byKind(t, idx, "archive.local")[0]
				uid, result, err := conn.AddDevice(ctx, server.NGPUID, map[string]any{
					"vendor": "ACME", "model": "Camera1", "display_id": "99101", "display_name": "Новая камера",
					"address": "192.0.2.101", "archiveBinding": storage.NGPUID + "/MultimediaStorage",
				})
				if err != nil || len(result.Failed) != 0 {
					t.Fatalf("AddDevice: uid %q, result %+v, err %v", uid, result, err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{
					AddedDevices: []index.RefreshDevice{{UID: uid, NodeUID: server.NGPUID}},
				})
			})

			t.Run("удаление камеры с детектором", func(t *testing.T) {
				conn, server, ctx := startLoadFake(t, nil, fakengp.Options{})
				versions := (*unitver.Store)(nil)
				if versioned {
					versions = unitver.New(unitver.Options{})
				}
				idx := buildRefreshBase(t, ctx, conn, versions)
				var camera index.Entry
				detectors := byKind(t, idx, "det")
				for _, candidate := range byKind(t, idx, "camera") {
					for _, detector := range detectors {
						if detector.ParentID == candidate.UID {
							camera = candidate
							break
						}
					}
					if camera.UID != "" {
						break
					}
				}
				if camera.UID == "" {
					t.Fatal("в наборе нет камеры с детектором")
				}
				controlEdit(t, server, `{"uid":"`+camera.NGPUID+`","op":"delete"}`)
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{RemovedCameras: []string{camera.UID}})
			})

			t.Run("удаление устройства с двумя камерами", func(t *testing.T) {
				conn, _, ctx := startLoadFake(t, []byte(`{"stand":{"multiChannel":true}}`), fakengp.Options{})
				versions := (*unitver.Store)(nil)
				if versioned {
					versions = unitver.New(unitver.Options{})
				}
				idx := buildRefreshBase(t, ctx, conn, versions)
				var deviceUID string
				for uid, device := range idx.Devices() {
					if len(device.Cameras) == 2 {
						deviceUID = uid
						break
					}
				}
				if deviceUID == "" {
					t.Fatal("в наборе нет устройства с двумя камерами")
				}
				result, err := conn.Remove(ctx, []ngp.UnitRemove{{UID: deviceUID, Type: "DeviceIpint"}})
				if err != nil || len(result.Failed) != 0 {
					t.Fatalf("Remove: %+v, %v", result, err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{RemovedDevices: []string{deviceUID}})
			})
		})
	}
}

func buildRefreshBase(t *testing.T, ctx context.Context, conn *ngp.Conn, versions *unitver.Store) *index.Index {
	t.Helper()
	if versions == nil {
		return buildFrom(t, ctx, conn)
	}
	idx, err := index.BuildVersioned(ctx, conn, conn, versions, nil)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func checkRefreshAgainstRebuild(t *testing.T, ctx context.Context, conn *ngp.Conn, versions *unitver.Store, idx *index.Index, req index.RefreshRequest) *index.Index {
	t.Helper()
	var kv unitver.KV
	if versions != nil {
		kv = conn
	}
	read, err := index.ReadRefresh(ctx, conn, kv, versions, idx, req)
	if err != nil {
		t.Fatal(err)
	}
	patched, changes, err := idx.PatchRefresh(read)
	if err != nil {
		t.Fatal(err)
	}
	var want *index.Index
	if versions == nil {
		snapshot, err := index.Load(ctx, conn)
		if err != nil {
			t.Fatal(err)
		}
		want, err = index.Rebuild(snapshot, idx)
		if err != nil {
			t.Fatal(err)
		}
	} else {
		want, err = index.BuildVersioned(ctx, conn, conn, versions, patched)
		if err != nil {
			t.Fatal(err)
		}
	}
	if diff := index.Diff(patched, want); len(diff) != 0 {
		for _, change := range diff {
			got, _ := patched.Get(change.UID)
			expected, _ := want.Get(change.UID)
			t.Logf("запись %s:\n%+v\nRebuild:\n%+v", change.UID, got, expected)
		}
		t.Fatalf("точечный путь расходится с полной сборкой: %+v", diff)
	}
	if got, exp := patched.Dangling(), want.Dangling(); !reflect.DeepEqual(got, exp) {
		t.Fatalf("Dangling точечного пути %+v, полной сборки %+v", got, exp)
	}
	for _, archive := range byKind(t, want, "archive.local") {
		assertRefreshListEqual(t, patched, want, index.Filter{ArchiveID: archive.UID})
	}
	for _, server := range byKind(t, want, "server") {
		assertRefreshListEqual(t, patched, want, index.Filter{ServerID: server.UID})
	}
	for _, folder := range byKind(t, want, "folder") {
		assertRefreshListEqual(t, patched, want, index.Filter{FolderID: folder.UID})
	}
	if !reflect.DeepEqual(patched.Dangling(), want.Dangling()) {
		t.Fatalf("Dangling точечного пути %+v, полной сборки %+v", patched.Dangling(), want.Dangling())
	}
	wantChanges := index.Diff(idx, want)
	if !reflect.DeepEqual(changes, wantChanges) || len(changes) == 0 {
		t.Fatalf("изменения:\n%+v\nDiff:\n%+v", changes, wantChanges)
	}
	return patched
}

// БД-4б: чтение одного хранилища обновляет его тома и привязки камер точно как полная сборка.
func TestPatchRefreshStorageMatchesRebuild(t *testing.T) {
	for _, versioned := range []bool{false, true} {
		t.Run(map[bool]string{false: "без записей", true: "SharedKV"}[versioned], func(t *testing.T) {
			t.Run("добавление тома", func(t *testing.T) {
				conn, _, ctx, versions, idx, storage := refreshStorageBase(t, versioned)
				_, result, err := conn.AddVolume(ctx, storage.NGPUID, ngp.VolumeProps("object", "D:\\refresh-add", 1<<30))
				if err != nil || len(result.Failed) != 0 {
					t.Fatalf("AddVolume: %+v, %v", result, err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{
					Storages: []index.RefreshStorage{{UID: storage.NGPUID}},
				})
			})

			t.Run("удаление тома", func(t *testing.T) {
				conn, _, ctx, versions, idx, storage := refreshStorageBase(t, versioned)
				volumes := storageChildren(t, idx, storage.UID, "volume")
				if len(volumes) == 0 {
					t.Fatal("у хранилища нет тома")
				}
				result, err := conn.Remove(ctx, []ngp.UnitRemove{{UID: volumes[0].NGPUID, Type: "ArchiveVolume"}})
				if err != nil || len(result.Failed) != 0 {
					t.Fatalf("Remove volume: %+v, %v", result, err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{
					Storages: []index.RefreshStorage{{UID: storage.NGPUID}},
				})
			})

			t.Run("смена срока хранения по точке доступа", func(t *testing.T) {
				conn, _, ctx, versions, idx, storage := refreshStorageBase(t, versioned)
				result, err := conn.ChangeConfig(ctx, nil, []ngp.UnitChange{{
					UID: storage.NGPUID, Type: "MultimediaStorage", Props: map[string]any{"day_depth": int32(45)},
				}}, nil)
				if err != nil || len(result.Failed) != 0 {
					t.Fatalf("ChangeConfig storage: %+v, %v", result, err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{
					Storages: []index.RefreshStorage{{AccessPoint: storage.NGPUID + "/MultimediaStorage", ByAccessPoint: true}},
				})
			})

			t.Run("новая привязка камеры", func(t *testing.T) {
				conn, _, ctx, versions, idx, storage := refreshStorageBase(t, versioned)
				boundCamera := ""
				for _, camera := range byKind(t, idx, "camera") {
					if slices.Contains(camera.Archives, storage.UID) {
						boundCamera = camera.NGPUID
					}
				}
				if boundCamera == "" {
					t.Fatal("у хранилища нет привязанной камеры")
				}
				target := ""
				for _, camera := range byKind(t, idx, "camera") {
					if camera.NGPUID != boundCamera && !slices.Contains(camera.Archives, storage.UID) {
						target = camera.NGPUID
						break
					}
				}
				units, _, _, err := conn.ListUnitsStream(ctx, []string{storage.NGPUID}, 5)
				if err != nil {
					t.Fatal(err)
				}
				bindingUID := ""
				for _, child := range units[0].Children {
					if child.Type == "ArchiveContext" && child.Properties["camera_ref"] == boundCamera {
						bindingUID = child.UID
					}
				}
				if target == "" || bindingUID == "" {
					t.Fatalf("цель %q, привязка %q", target, bindingUID)
				}
				result, err := conn.ChangeConfig(ctx, nil, []ngp.UnitChange{{
					UID: bindingUID, Type: "ArchiveContext", Props: map[string]any{"camera_ref": target},
				}}, nil)
				if err != nil || len(result.Failed) != 0 {
					t.Fatalf("ChangeConfig binding: %+v, %v", result, err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{
					Storages: []index.RefreshStorage{{UID: storage.NGPUID}},
				})
			})

			// СП-1: поток записи и прочие свойства привязки NGP отдаёт только по её uid, ребёнок хранилища укорочен.
			t.Run("смена потока записи привязки", func(t *testing.T) {
				conn, _, ctx, versions, idx, storage := refreshStorageBase(t, versioned)
				var camera index.Entry
				var second string
				for _, candidate := range byKind(t, idx, "camera") {
					if candidate.Archives == nil || candidate.Archives[0] != storage.UID {
						continue
					}
					page, err := idx.List(index.Filter{ParentID: candidate.UID, Kinds: []string{"stream"}}, "", 10)
					if err != nil {
						t.Fatal(err)
					}
					if len(page.Items) > 1 {
						camera = candidate
						second, _ = page.Items[1].Entry.Properties["streamId"].(string)
						break
					}
				}
				if camera.UID == "" || second == "" {
					t.Fatal("нет камеры с двумя потоками и основным архивом в хранилище")
				}
				if camera.Properties["stream"] == second {
					t.Fatalf("камера уже пишет поток %q", second)
				}
				result, err := conn.ChangeConfig(ctx, nil, []ngp.UnitChange{{
					UID: ngp.ArchiveContextUID(storage.NGPUID, camera.NGPUID), Type: "ArchiveContext",
					Props: map[string]any{"stream_index": second},
				}}, nil)
				if err != nil || len(result.Failed) != 0 {
					t.Fatalf("ChangeConfig binding: %+v, %v", result, err)
				}
				read, err := index.ReadRefresh(ctx, conn, nil, nil, idx, index.RefreshRequest{
					Storages: []index.RefreshStorage{{UID: storage.NGPUID}},
				})
				if err != nil {
					t.Fatal(err)
				}
				if got := read.Fresh[camera.UID].Entry.Properties["stream"]; got != second {
					t.Fatalf("stream после обновления хранилища = %#v, ждали %q", got, second)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{
					Storages: []index.RefreshStorage{{UID: storage.NGPUID}},
				})
			})

			t.Run("создание хранилища", func(t *testing.T) {
				conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
				versions := (*unitver.Store)(nil)
				if versioned {
					versions = unitver.New(unitver.Options{})
				}
				idx := buildRefreshBase(t, ctx, conn, versions)
				server := byKind(t, idx, "server")[0]
				uid, result, err := conn.AddStorage(ctx, server.NGPUID, map[string]any{
					"color": "refresh-storage", "display_name": "Новый архив", "storage_type": "block", "day_depth": int32(12),
				})
				if err != nil || len(result.Failed) != 0 {
					t.Fatalf("AddStorage: %+v, %v", result, err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{
					Storages: []index.RefreshStorage{{UID: uid, NodeUID: server.NGPUID, Added: true}},
				})
			})

			// А6-2: события нового хранилища приходят и по uid, и по точке доступа (живой индекс
			// сливает их в один план). Узел хранилища по точке доступа не известен заранее, а без
			// корней узла disk тома становился путём целиком; два запроса одного хранилища давали
			// «совпадение внешнего uid».
			for name, byUID := range map[string]string{"по точке доступа": "", "по uid и точке доступа": "uid", "по uid с именем узла": "name"} {
				t.Run("создание хранилища с томом "+name, func(t *testing.T) {
					conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
					versions := (*unitver.Store)(nil)
					if versioned {
						versions = unitver.New(unitver.Options{})
					}
					idx := buildRefreshBase(t, ctx, conn, versions)
					server, disk := serverWithDisk(t, idx)
					uid, result, err := conn.AddStorage(ctx, server.NGPUID, map[string]any{
						"color": "refresh-volume", "display_name": "Архив с томом", "storage_type": "object", "day_depth": int32(14),
					})
					if err != nil || len(result.Failed) != 0 {
						t.Fatalf("AddStorage: %+v, %v", result, err)
					}
					path := strings.TrimRight(disk, `/\`) + `\a6-refresh`
					if _, result, err := conn.AddVolume(ctx, uid, ngp.VolumeProps("object", path, 1<<30)); err != nil || len(result.Failed) != 0 {
						t.Fatalf("AddVolume: %+v, %v", result, err)
					}
					req := index.RefreshRequest{Storages: []index.RefreshStorage{{AccessPoint: uid + "/MultimediaStorage", Added: true, ByAccessPoint: true}}}
					switch byUID {
					case "uid":
						req.Storages = append(req.Storages, index.RefreshStorage{UID: uid, NodeUID: server.NGPUID, Added: true})
					case "name":
						// Событие NGP называет узел именем, без hosts/ (internal/ngp/events.go, ev.Node).
						req.Storages = []index.RefreshStorage{{UID: uid, NodeUID: strings.TrimPrefix(server.NGPUID, "hosts/"), Added: true}}
					}
					patched := checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, req)
					volumes := storageChildren(t, patched, extid.FromNGP(uid), "volume")
					if len(volumes) != 1 || volumes[0].Properties["disk"] != disk || volumes[0].Properties["mode"] != "dir" {
						t.Fatalf("том нового хранилища: %+v", volumes)
					}
				})
			}

			t.Run("удаление хранилища с привязками", func(t *testing.T) {
				conn, _, ctx, versions, idx, storage := refreshStorageBase(t, versioned)
				bound := false
				for _, camera := range byKind(t, idx, "camera") {
					bound = bound || slices.Contains(camera.Archives, storage.UID)
				}
				if !bound {
					t.Fatal("у хранилища нет привязок")
				}
				result, err := conn.Remove(ctx, []ngp.UnitRemove{{UID: storage.NGPUID, Type: "MultimediaStorage"}})
				if err != nil || len(result.Failed) != 0 {
					t.Fatalf("Remove storage: %+v, %v", result, err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{RemovedStorages: []string{storage.NGPUID}})
			})
		})
	}
}

func refreshStorageBase(t *testing.T, versioned bool) (*ngp.Conn, *fakengp.Server, context.Context, *unitver.Store, *index.Index, index.Entry) {
	t.Helper()
	conn, server, ctx := startLoadFake(t, nil, fakengp.Options{})
	versions := (*unitver.Store)(nil)
	if versioned {
		versions = unitver.New(unitver.Options{})
	}
	idx := buildRefreshBase(t, ctx, conn, versions)
	var storage index.Entry
	for _, candidate := range byKind(t, idx, "archive.local") {
		for _, camera := range byKind(t, idx, "camera") {
			if slices.Contains(camera.Archives, candidate.UID) && len(storageChildren(t, idx, candidate.UID, "volume")) > 0 {
				storage = candidate
				break
			}
		}
		if storage.UID != "" {
			break
		}
	}
	if storage.UID == "" {
		storage = byKind(t, idx, "archive.local")[0]
	}
	return conn, server, ctx, versions, idx, storage
}

func storageChildren(t *testing.T, idx *index.Index, parentUID, kind string) []index.Entry {
	t.Helper()
	page, err := idx.List(index.Filter{ParentID: parentUID, Kinds: []string{kind}}, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]index.Entry, 0, len(page.Items))
	for _, item := range page.Items {
		out = append(out, item.Entry)
	}
	return out
}

func TestPatchRefreshRejectsAlreadyRemovedTarget(t *testing.T) {
	conn, server, ctx := startLoadFake(t, nil, fakengp.Options{})
	idx := buildFrom(t, ctx, conn)
	camera := byKind(t, idx, "camera")[0]
	controlEdit(t, server, `{"uid":"`+camera.NGPUID+`","op":"delete"}`)
	read, err := index.ReadRefresh(ctx, conn, nil, nil, idx, index.RefreshRequest{RemovedCameras: []string{camera.UID}})
	if err != nil {
		t.Fatal(err)
	}
	patched, _, err := idx.PatchRefresh(read)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := patched.PatchRefresh(read); err == nil {
		t.Fatal("повтор удаления на индексе без камеры не вернул ошибку")
	}
}

func TestBuildVersionedKeepsOnlyConfirmedStorageETag(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	idx, err := index.BuildVersioned(ctx, conn, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	storage := byKind(t, idx, "archive.local")[0]
	if info, _ := idx.StorageByUID(storage.NGPUID); info.ETag != "" {
		t.Fatalf("первая сборка подтвердила etag %q", info.ETag)
	}
	read, err := index.ReadRefresh(ctx, conn, nil, nil, idx, index.RefreshRequest{
		Storages: []index.RefreshStorage{{UID: storage.NGPUID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	confirmed, _, err := idx.PatchRefresh(read)
	if err != nil {
		t.Fatal(err)
	}
	etag := ""
	if info, _ := confirmed.StorageByUID(storage.NGPUID); info.ETag != "" {
		etag = info.ETag
	}
	if etag == "" {
		t.Fatal("точечный путь не записал etag хранилища")
	}
	again, err := index.BuildVersioned(ctx, conn, nil, nil, confirmed)
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := again.StorageByUID(storage.NGPUID); info.ETag != etag {
		t.Fatalf("сборка без правки: etag %q, ожидали %q", info.ETag, etag)
	}
	result, err := conn.ChangeConfig(ctx, nil, []ngp.UnitChange{{
		UID: storage.NGPUID, Type: "MultimediaStorage", Props: map[string]any{"day_depth": int32(77)},
	}}, nil)
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("ChangeConfig: %+v, %v", result, err)
	}
	changed, err := index.BuildVersioned(ctx, conn, nil, nil, again)
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := changed.StorageByUID(storage.NGPUID); info.ETag != "" {
		t.Fatalf("сборка после чужой правки подтвердила etag %q", info.ETag)
	}
}

func assertRefreshListEqual(t *testing.T, got, want *index.Index, filter index.Filter) {
	t.Helper()
	gotPage, err := got.List(filter, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	wantPage, err := want.List(filter, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	gotUIDs := make([]string, 0, len(gotPage.Items))
	wantUIDs := make([]string, 0, len(wantPage.Items))
	for _, item := range gotPage.Items {
		gotUIDs = append(gotUIDs, item.Entry.UID)
	}
	for _, item := range wantPage.Items {
		wantUIDs = append(wantUIDs, item.Entry.UID)
	}
	if !reflect.DeepEqual(gotUIDs, wantUIDs) {
		t.Fatalf("корзина %+v: got %v, want %v", filter, gotUIDs, wantUIDs)
	}
}

type countingRefreshKV struct {
	unitver.KV
	gets int
}

func (k *countingRefreshKV) KVGet(ctx context.Context, items []ngp.KVRecord, stripped bool) ([]ngp.KVRecord, error) {
	k.gets++
	return k.KV.KVGet(ctx, items, stripped)
}

func TestReadRefreshDetectorRecordsBatchedBeforeNGP(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	versions := unitver.New(unitver.Options{})
	idx := buildRefreshBase(t, ctx, conn, versions)
	detectors := byKind(t, idx, "det")
	byCamera := map[string]int{}
	camera := ""
	for _, detector := range detectors {
		byCamera[detector.ParentID]++
		if byCamera[detector.ParentID] > 1 {
			camera = detector.ParentID
		}
	}
	if camera == "" {
		t.Fatal("в наборе нет камеры с несколькими детекторами")
	}
	kv := &countingRefreshKV{KV: conn}
	if _, err := index.ReadRefresh(ctx, conn, kv, versions, idx, index.RefreshRequest{Cameras: []string{camera}}); err != nil {
		t.Fatal(err)
	}
	if kv.gets != 1 {
		t.Fatalf("KVGet вызван %d раз для %d детекторов, ожидали один", kv.gets, len(detectors))
	}
}

func TestPatchRefreshDetectorMatchesRebuild(t *testing.T) {
	for _, versioned := range []bool{false, true} {
		t.Run(map[bool]string{false: "без записей", true: "SharedKV"}[versioned], func(t *testing.T) {
			t.Run("переименование", func(t *testing.T) {
				conn, _, ctx, versions, idx, detector := refreshDetectorBase(t, versioned)
				result, err := conn.ChangeConfig(ctx, nil, []ngp.UnitChange{{
					UID: detector.NGPUID, Type: "AVDetector", Props: map[string]any{"display_name": "Детектор точечно"},
				}}, nil)
				if err != nil || len(result.Failed) != 0 {
					t.Fatalf("ChangeConfig detector: %+v, %v", result, err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{Cameras: []string{detector.ParentID}})
			})

			t.Run("создание", func(t *testing.T) {
				conn, _, ctx, versions, idx, detector := refreshDetectorBase(t, versioned)
				fresh, err := index.LoadCameras(ctx, conn, idx, []string{detector.ParentID})
				if err != nil {
					t.Fatal(err)
				}
				result, err := conn.ChangeConfig(ctx, []ngp.UnitAdd{{
					ParentUID: fresh[detector.ParentID].ChannelUID, ParentType: "VideoChannel", Type: "AVDetector",
					Props: map[string]any{"detector": "MotionDetection", "display_name": "Новый детектор"},
				}}, nil, nil)
				if err != nil || len(result.Failed) != 0 || len(result.Added) != 1 {
					t.Fatalf("создание детектора: %+v, %v", result, err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{DetectorPackages: []string{result.Added[0].UID}})
			})

			t.Run("удаление с привязкой архива", func(t *testing.T) {
				conn, _, ctx, versions, idx, detector := refreshDetectorBase(t, versioned)
				camera, err := idx.Get(detector.ParentID)
				if err != nil || len(camera.Archives) == 0 {
					t.Fatalf("у камеры детектора нет архива: %+v, %v", camera, err)
				}
				result, err := conn.Remove(ctx, []ngp.UnitRemove{{UID: detector.NGPUID, Type: "AVDetector"}})
				if err != nil || len(result.Failed) != 0 {
					t.Fatalf("Remove detector: %+v, %v", result, err)
				}
				req := index.RefreshRequest{Cameras: []string{detector.ParentID}}
				for _, archiveUID := range camera.Archives {
					archive, _ := idx.Get(archiveUID)
					req.Storages = append(req.Storages, index.RefreshStorage{UID: archive.NGPUID})
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, req)
			})
		})
	}
}

func refreshDetectorBase(t *testing.T, versioned bool) (*ngp.Conn, *fakengp.Server, context.Context, *unitver.Store, *index.Index, index.Entry) {
	t.Helper()
	conn, server, ctx := startLoadFake(t, nil, fakengp.Options{})
	versions := (*unitver.Store)(nil)
	if versioned {
		versions = unitver.New(unitver.Options{})
	}
	idx := buildRefreshBase(t, ctx, conn, versions)
	return conn, server, ctx, versions, idx, byKind(t, idx, "det")[0]
}

func TestPatchRefreshFoldersMatchRebuild(t *testing.T) {
	for _, versioned := range []bool{false, true} {
		t.Run(map[bool]string{false: "без записей", true: "SharedKV"}[versioned], func(t *testing.T) {
			t.Run("создание папки", func(t *testing.T) {
				conn, _, ctx, versions, idx := refreshFolderBase(t, versioned)
				group := ngp.Group{UID: "4100ffff-0000-4000-8000-000000000001", Name: "Новая папка"}
				if err := conn.ChangeGroups(ctx, []ngp.Group{group}, nil); err != nil {
					t.Fatal(err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{GroupConfig: true})
			})
			t.Run("переименование папки", func(t *testing.T) {
				conn, _, ctx, versions, idx := refreshFolderBase(t, versioned)
				folder := byKind(t, idx, "folder")[0]
				if err := conn.ChangeGroup(ctx, ngp.Group{UID: folder.NGPUID, Name: "Папка точечно"}); err != nil {
					t.Fatal(err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{GroupConfig: true})
			})
			t.Run("перенос папки", func(t *testing.T) {
				conn, _, ctx, versions, idx := refreshFolderBase(t, versioned)
				folders := byKind(t, idx, "folder")
				parent := ngp.Group{UID: "4100ffff-0000-4000-8000-000000000002", Name: "Новый родитель"}
				if err := conn.ChangeGroups(ctx, []ngp.Group{parent}, nil); err != nil {
					t.Fatal(err)
				}
				if err := conn.ChangeGroup(ctx, ngp.Group{UID: folders[0].NGPUID, Name: folders[0].Name, ParentID: parent.UID}); err != nil {
					t.Fatal(err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{GroupConfig: true})
			})
			t.Run("удаление папки с камерами", func(t *testing.T) {
				conn, _, ctx, versions, idx := refreshFolderBase(t, versioned)
				folder := refreshFolderWithCamera(t, idx)
				if err := conn.ChangeGroups(ctx, nil, []ngp.Group{{UID: folder.NGPUID}}); err != nil {
					t.Fatal(err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{GroupConfig: true})
			})
			t.Run("удаление двух папок с разными камерами", func(t *testing.T) {
				conn, _, ctx, versions, idx := refreshFolderBase(t, versioned)
				var withMembers []index.Entry
				for _, folder := range byKind(t, idx, "folder") {
					members, err := idx.List(index.Filter{FolderID: folder.UID}, "", 1)
					if err != nil {
						t.Fatal(err)
					}
					if len(members.Items) > 0 {
						withMembers = append(withMembers, folder)
					}
				}
				if len(withMembers) < 2 {
					t.Skip("нужны две папки с камерами")
				}
				if err := conn.ChangeGroups(ctx, nil, []ngp.Group{{UID: withMembers[0].NGPUID}, {UID: withMembers[1].NGPUID}}); err != nil {
					t.Fatal(err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{GroupConfig: true})
			})
			t.Run("добавление камеры в папку", func(t *testing.T) {
				conn, _, ctx, versions, idx := refreshFolderBase(t, versioned)
				camera := byKind(t, idx, "camera")[0]
				folder := byKind(t, idx, "folder")[0]
				if slices.Contains(camera.Folders, folder.UID) {
					camera = byKind(t, idx, "camera")[1]
				}
				failed, err := conn.SetMembership(ctx, camera.NGPUID, []string{folder.NGPUID}, nil)
				if err != nil || failed {
					t.Fatalf("SetMembership: failed %v, %v", failed, err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{MembershipGroups: []string{folder.NGPUID}})
			})
			t.Run("удаление камеры из папки", func(t *testing.T) {
				conn, _, ctx, versions, idx := refreshFolderBase(t, versioned)
				folder := refreshFolderWithCamera(t, idx)
				members, err := idx.List(index.Filter{FolderID: folder.UID}, "", 1)
				if err != nil {
					t.Fatal(err)
				}
				camera := members.Items[0].Entry
				failed, err := conn.SetMembership(ctx, camera.NGPUID, nil, []string{folder.NGPUID})
				if err != nil || failed {
					t.Fatalf("SetMembership: failed %v, %v", failed, err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{MembershipGroups: []string{folder.NGPUID}})
			})
			t.Run("перенос камеры между папками", func(t *testing.T) {
				conn, _, ctx, versions, idx := refreshFolderBase(t, versioned)
				from := refreshFolderWithCamera(t, idx)
				members, err := idx.List(index.Filter{FolderID: from.UID}, "", 1)
				if err != nil {
					t.Fatal(err)
				}
				camera := members.Items[0].Entry
				var to index.Entry
				for _, folder := range byKind(t, idx, "folder") {
					if folder.UID != from.UID {
						to = folder
						break
					}
				}
				failed, err := conn.SetMembership(ctx, camera.NGPUID, []string{to.NGPUID}, []string{from.NGPUID})
				if err != nil || failed {
					t.Fatalf("SetMembership: failed %v, %v", failed, err)
				}
				checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, index.RefreshRequest{MembershipGroups: []string{from.NGPUID, to.NGPUID}})
			})
		})
	}
}

func refreshFolderBase(t *testing.T, versioned bool) (*ngp.Conn, *fakengp.Server, context.Context, *unitver.Store, *index.Index) {
	t.Helper()
	conn, server, ctx := startLoadFake(t, nil, fakengp.Options{})
	versions := (*unitver.Store)(nil)
	if versioned {
		versions = unitver.New(unitver.Options{})
	}
	return conn, server, ctx, versions, buildRefreshBase(t, ctx, conn, versions)
}

func refreshFolderWithCamera(t *testing.T, idx *index.Index) index.Entry {
	t.Helper()
	for _, folder := range byKind(t, idx, "folder") {
		members, err := idx.List(index.Filter{FolderID: folder.UID}, "", 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(members.Items) > 0 {
			return folder
		}
	}
	t.Fatal("в наборе нет папки с камерой")
	return index.Entry{}
}

func TestPatchRefreshDetectorSubtreeMatchesRebuild(t *testing.T) {
	for _, versioned := range []bool{false, true} {
		t.Run(map[bool]string{false: "без записей", true: "SharedKV"}[versioned], func(t *testing.T) {
			conn, server, ctx := startLoadFake(t, nil, fakengp.Options{})
			versions := (*unitver.Store)(nil)
			if versioned {
				versions = unitver.New(unitver.Options{})
			}
			initial := buildRefreshBase(t, ctx, conn, versions)
			detectors := byKind(t, initial, "det")
			parent, child := detectors[0], detectors[1]
			if !server.SetDetectorParent(child.NGPUID, parent.NGPUID) {
				t.Fatal("не удалось привязать поддетектор")
			}
			idx := buildRefreshBase(t, ctx, conn, versions)
			camera, err := idx.Get(parent.ParentID)
			if err != nil {
				t.Fatal(err)
			}
			result, err := conn.Remove(ctx, []ngp.UnitRemove{{UID: parent.NGPUID, Type: "AVDetector"}})
			if err != nil || len(result.Failed) != 0 {
				t.Fatalf("Remove detector subtree: %+v, %v", result, err)
			}
			req := index.RefreshRequest{Cameras: []string{parent.ParentID}}
			for _, archiveUID := range camera.Archives {
				archive, _ := idx.Get(archiveUID)
				req.Storages = append(req.Storages, index.RefreshStorage{UID: archive.NGPUID})
			}
			checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, req)
		})
	}
}

// serverWithDisk — сервер набора с прочитанными корнями и путь его первого диска.
func serverWithDisk(t *testing.T, idx *index.Index) (index.Entry, string) {
	t.Helper()
	for _, server := range byKind(t, idx, "server") {
		if disks := index.DisksOf(server); len(disks) > 0 {
			return server, disks[0].Path
		}
	}
	t.Fatal("в наборе нет сервера с дисками")
	return index.Entry{}, ""
}
