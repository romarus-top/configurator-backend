package index_test

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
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
