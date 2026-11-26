package index_test

import (
	"errors"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

// Ч3-2, В-Б2: системная учётка без FEATURE_ACCESS_ARCHIVES_SETUP. NGP скрывает хранилище по uid и
// по точке доступа (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:837-865), среди детей узла
// оставляет. По В-Б2 это ошибка развёртывания; тесты фиксируют, как бакенд её переживает.

// Снимок строится, хранилищ в нём нет, архивы не полны: группа archive у камер пуста, и хэши
// без права не считаются изменением.
func TestSnapshotWithoutArchiveSetup(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	limitedConn, _, limitedCtx := startLoadFake(t, nil, fakengp.Options{NoArchiveSetup: true})

	snapshot, err := index.Load(limitedCtx, limitedConn)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Storages) != 0 || snapshot.ArchivesComplete || len(snapshot.MissingNodes) != 0 {
		t.Fatalf("хранилищ %d, ArchivesComplete=%v, выпавшие узлы %v",
			len(snapshot.Storages), snapshot.ArchivesComplete, snapshot.MissingNodes)
	}
	if len(snapshot.Cameras) == 0 || len(snapshot.Devices) == 0 {
		t.Fatalf("камер %d, устройств %d: право архивов не должно скрывать устройства",
			len(snapshot.Cameras), len(snapshot.Devices))
	}

	full := hashes(t, buildFrom(t, ctx, conn))
	limited := hashes(t, buildFrom(t, limitedCtx, limitedConn))
	for uid, h := range full {
		l, ok := limited[uid]
		if !ok {
			t.Fatalf("камера %s не видна без права настройки архивов", uid)
		}
		if l.Archive != "" || l.Core != h.Core || l.Device != h.Device || l.Channel != h.Channel {
			t.Fatalf("%s: группы без права архивов %+v, полный снимок %+v", uid, l, h)
		}
		if h.Differs(l) {
			t.Fatalf("%s: хэши без права архивов считаются изменением", uid)
		}
	}
}

// Точечное обновление хранилища по uid и по точке доступа — ErrNotFound: индекс не меняется молча.
func TestStorageRefreshWithoutArchiveSetup(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	idx := buildFrom(t, ctx, conn)
	storage := byKind(t, idx, "archive.local")[0]
	limitedConn, _, limitedCtx := startLoadFake(t, nil, fakengp.Options{NoArchiveSetup: true})
	for name, ref := range map[string]index.RefreshStorage{
		"по uid":           {UID: storage.NGPUID},
		"по точке доступа": {AccessPoint: storage.NGPUID + "/MultimediaStorage", ByAccessPoint: true},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := index.ReadRefresh(limitedCtx, limitedConn, nil, nil, idx, index.RefreshRequest{
				Storages: []index.RefreshStorage{ref},
			})
			if !errors.Is(err, index.ErrNotFound) {
				t.Fatalf("ReadRefresh: %v, ждали ErrNotFound", err)
			}
		})
	}
}
