package index_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

// timeoutChannels — пакет видеоканалов не дочитан: истёк срок сообщения потока.
type timeoutChannels struct{ *ngp.Conn }

func (timeoutChannels) ListUnitsByAccessPointsStream(context.Context, []string, int32) ([]ngp.Unit, []string, []string, error) {
	return nil, nil, nil, context.DeadlineExceeded
}

func buildFrom(t *testing.T, ctx context.Context, src index.SnapshotSource) *index.Index {
	t.Helper()
	snapshot, err := index.Load(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := index.Build(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func hashes(t *testing.T, idx *index.Index) map[string]unitver.Hashes {
	t.Helper()
	all, err := idx.HashGroups(nil)
	if err != nil {
		t.Fatal(err)
	}
	h := make(map[string]unitver.Hashes, len(all))
	for uid, hashes := range all {
		entry, err := idx.Get(uid)
		if err != nil {
			t.Fatal(err)
		}
		if entry.Kind == "camera" {
			h[uid] = hashes
		}
	}
	if len(h) == 0 {
		t.Fatal("нет камер для хэшей")
	}
	return h
}

func TestHashGroupsIndependentOfDeviceRights(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	limitedConn, _, limitedCtx := startLoadFake(t, nil, fakengp.Options{NoDeviceSetup: true})

	full := hashes(t, buildFrom(t, ctx, conn))
	limited := hashes(t, buildFrom(t, limitedCtx, limitedConn))
	for uid, h := range full {
		l, ok := limited[uid]
		if !ok {
			t.Fatalf("камера %s не видна без права настройки устройств", uid)
		}
		if h.Core == "" || h.Device == "" || h.Channel == "" || h.Archive == "" {
			t.Fatalf("%s: полный снимок дал неполные группы %+v", uid, h)
		}
		if l.Core != h.Core || l.Archive != h.Archive {
			t.Fatalf("%s: core/archive зависят от прав: %+v и %+v", uid, h, l)
		}
		// Путь стенда (Ч3-1): без права NGP не отдаёт видеоканалы по точке доступа и DeviceIpint и
		// VideoChannel по uid (../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:155-193); среди детей узла
		// устройство укорочено (NodesConfigurator.cpp:150-172), дочитывание его не находит, Full = false.
		// Поэтому группы device и channel пусты, а пустая группа — «не прочитано», не изменение.
		if l.Channel != "" || l.Device != "" {
			t.Fatalf("%s: группы без права: %+v, полный снимок %+v", uid, l, h)
		}
		if h.Differs(l) {
			t.Fatalf("%s: хэши без права считаются изменением", uid)
		}
	}
}

func TestChannelTimeoutLeavesGroupEmpty(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	full := hashes(t, buildFrom(t, ctx, conn))
	timedOut := hashes(t, buildFrom(t, ctx, timeoutChannels{conn}))
	for uid, h := range full {
		got := timedOut[uid]
		if got.Channel != "" || got.Core != h.Core || got.Device != h.Device || got.Archive != h.Archive {
			t.Fatalf("%s: тайм-аут каналов: %+v, полный %+v", uid, got, h)
		}
	}
}

// Б1-2 (поправка к К-20, решение владельца 2026-11-30): identifier — ListCameras.display_id с группой
// channel и без неё; пустое сырое display_id канала поле не убирает.
func TestIdentifierFromListCameras(t *testing.T) {
	conn, server, ctx := startLoadFake(t, nil, fakengp.Options{})
	idx := buildFrom(t, ctx, conn)
	camera := byKind(t, idx, "camera")[0]

	control := httptest.NewServer(server.ControlHandler())
	t.Cleanup(control.Close)
	resp, err := http.Post(control.URL+"/control/edit", "application/json", strings.NewReader(
		`{"op":"set","uid":"`+camera.NGPUID+`","field":"display_id","value":"","direct":true}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("правка display_id: %d", resp.StatusCode)
	}

	cleared, err := buildFrom(t, ctx, conn).Get(camera.UID)
	if err != nil {
		t.Fatal(err)
	}
	if id, _ := cleared.Properties["identifier"].(string); id == "" || id != camera.Properties["identifier"] {
		t.Fatalf("identifier при пустом канале = %v, ожидали номер ListCameras %v", cleared.Properties["identifier"], camera.Properties["identifier"])
	}
	// Без группы channel — ListCameras.display_id с подстановкой декоратора.
	fallback, err := buildFrom(t, ctx, timeoutChannels{conn}).Get(camera.UID)
	if err != nil {
		t.Fatal(err)
	}
	if id, _ := fallback.Properties["identifier"].(string); id == "" {
		t.Fatalf("без пакета каналов identifier пуст: %+v", fallback.Properties)
	}
}

func TestWithVersionsRejectsLowerN(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	idx := buildFrom(t, ctx, conn)
	camera := byKind(t, idx, "camera")[0]
	stream := byKind(t, idx, "stream")[0]

	v5, rejected := idx.WithVersions(map[string]unitver.Record{
		camera.UID: {Epoch: "aaaa0001", N: 5, Props: map[string]any{"short": "1a"}, Revision: "r5"},
		stream.UID: {Epoch: "aaaa0002", N: 1, Revision: "rs"},
		"orphan":   {Epoch: "aaaa0003", N: 1, Revision: "ro"},
	}, idx)
	if len(rejected) != 0 {
		t.Fatalf("rejected = %v", rejected)
	}
	got, _ := v5.Get(camera.UID)
	if got.Version != "aaaa0001.5" || got.Properties["short"] != "1a" {
		t.Fatalf("камера после записи: version %q, short %v", got.Version, got.Properties["short"])
	}
	if s, _ := v5.Get(stream.UID); s.Version != stream.Version {
		t.Fatalf("версия потока сменилась: %q", s.Version)
	}
	if rev := v5.KVRevisions(); rev[camera.UID] != "r5" || rev["orphan"] != "ro" {
		t.Fatalf("ревизии = %v", rev)
	}
	if changes := index.Diff(idx, v5); len(changes) != 1 || changes[0].UID != camera.UID {
		t.Fatalf("разница = %+v, ожидали одну камеру", changes)
	}

	v4, rejected := v5.WithVersions(map[string]unitver.Record{camera.UID: {Epoch: "aaaa0001", N: 4, Revision: "r4"}}, v5)
	if len(rejected) != 1 || rejected[0] != camera.UID {
		t.Fatalf("меньший n принят: rejected = %v", rejected)
	}
	if got, _ := v4.Get(camera.UID); got.Version != "aaaa0001.5" || got.Properties["short"] != "1a" {
		t.Fatalf("после отказа: %q %v", got.Version, got.Properties["short"])
	}

	// Пересборка: свежий индекс с меньшим n берёт запись floor целиком.
	fresh, rejected := idx.WithVersions(map[string]unitver.Record{camera.UID: {Epoch: "aaaa0001", N: 3}}, v5)
	if got, _ := fresh.Get(camera.UID); len(rejected) != 1 || got.Version != "aaaa0001.5" || got.Properties["short"] != "1a" {
		t.Fatalf("пересборка с меньшим n: %v %q", rejected, got.Version)
	}

	// Новая epoch (запись пересоздана) принимается с любым n; null в props убирает short.
	newEpoch, rejected := v5.WithVersions(map[string]unitver.Record{camera.UID: {Epoch: "bbbb0001", N: 1}}, v5)
	if got, _ := newEpoch.Get(camera.UID); len(rejected) != 0 || got.Version != "bbbb0001.1" || got.Properties["short"] != nil {
		t.Fatalf("новая epoch: %v %q %v", rejected, got.Version, got.Properties["short"])
	}
}

func TestBuildVersionedStableAndBumpsOnRename(t *testing.T) {
	conn, server, ctx := startLoadFake(t, nil, fakengp.Options{})
	versions := unitver.New(unitver.Options{})
	build := func(src index.SnapshotSource, prev *index.Index) *index.Index {
		t.Helper()
		idx, err := index.BuildVersioned(ctx, src, conn, versions, prev)
		if err != nil {
			t.Fatal(err)
		}
		return idx
	}
	first := build(conn, nil)
	cameras := byKind(t, first, "camera")
	for _, c := range cameras {
		if _, n, ok := unitver.ParseVersion(c.Version); !ok || n != 1 {
			t.Fatalf("%s: версия %q, ожидали <epoch>.1", c.UID, c.Version)
		}
	}
	// Повтор и неполный снимок (тайм-аут пакета каналов) версию не меняют.
	second := build(conn, first)
	third := build(timeoutChannels{conn}, second)
	for _, c := range cameras {
		for _, idx := range []*index.Index{second, third} {
			if got, _ := idx.Get(c.UID); got.Version != c.Version {
				t.Fatalf("%s: версия %q → %q без изменения", c.UID, c.Version, got.Version)
			}
		}
	}

	target := cameras[0]
	control := httptest.NewServer(server.ControlHandler())
	t.Cleanup(control.Close)
	resp, err := http.Post(control.URL+"/control/edit", "application/json", strings.NewReader(
		`{"op":"rename","uid":"`+target.NGPUID+`","name":"Новое имя"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	renamed := build(conn, third)
	for _, c := range cameras {
		got, _ := renamed.Get(c.UID)
		epoch, n, _ := unitver.ParseVersion(got.Version)
		wantN := 1
		if c.UID == target.UID {
			wantN = 2
		}
		if oldEpoch, _, _ := unitver.ParseVersion(c.Version); epoch != oldEpoch || n != wantN {
			t.Fatalf("%s: версия %q, ожидали n=%d", c.UID, got.Version, wantN)
		}
	}
}

type detectorEditSource struct {
	index.SnapshotSource
	renameUID string
	newName   string
	lostUID   string
}

func (s detectorEditSource) ListUnitsStream(ctx context.Context, uids []string, mask int32) ([]ngp.Unit, []string, []string, error) {
	units, notFound, unreachable, err := s.SnapshotSource.ListUnitsStream(ctx, uids, mask)
	for i := range units {
		children := make([]ngp.Unit, 0, len(units[i].Children))
		for _, child := range units[i].Children {
			if child.Type == "AVDetector" {
				if child.UID == s.lostUID {
					continue
				}
				if child.UID == s.renameUID {
					child.DisplayName = s.newName
				}
			}
			children = append(children, child)
		}
		units[i].Children = children
	}
	return units, notFound, unreachable, err
}

func TestDetectorVersionChangesOnRename(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	versions := unitver.New(unitver.Options{})
	first, err := index.BuildVersioned(ctx, conn, conn, versions, nil)
	if err != nil {
		t.Fatal(err)
	}
	detector := byKind(t, first, "det")[0]
	oldEpoch, oldN, ok := unitver.ParseVersion(detector.Version)
	if !ok {
		t.Fatalf("версия детектора %q не <epoch>.<n>", detector.Version)
	}
	edited := detectorEditSource{SnapshotSource: conn, renameUID: detector.NGPUID, newName: "Переименованный детектор"}
	second, err := index.BuildVersioned(ctx, edited, conn, versions, first)
	if err != nil {
		t.Fatal(err)
	}
	got, err := second.Get(detector.UID)
	if err != nil {
		t.Fatal(err)
	}
	epoch, n, ok := unitver.ParseVersion(got.Version)
	if !ok || epoch != oldEpoch || n != oldN+1 || got.Name != "Переименованный детектор" {
		t.Fatalf("после переименования: версия %q → %q, имя %q", detector.Version, got.Version, got.Name)
	}
}

func TestLostDetectorRemovedFromRecordProps(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	versions := unitver.New(unitver.Options{})
	first, err := index.BuildVersioned(ctx, conn, conn, versions, nil)
	if err != nil {
		t.Fatal(err)
	}
	detectors := byKind(t, first, "det")
	cameraUID := detectors[0].ParentID
	ids := []string{detectors[0].UID, detectors[1].UID}
	held, conflict, err := versions.Acquire(ctx, conn, mustReadKeys(t, ctx, versions, conn, cameraUID), []string{cameraUID}, "w/1")
	if err != nil || conflict {
		t.Fatalf("захват записи камеры: conflict=%v err=%v", conflict, err)
	}
	props := map[string]any{"recordDetectorIds": ids}
	hashes, err := first.HashGroups(map[string]map[string]any{cameraUID: props})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := versions.Finish(ctx, conn, held, "w/1", map[string]unitver.Update{cameraUID: {
		Hashes: hashes[cameraUID], Props: props, SetProps: true, Bump: true,
	}}); err != nil {
		t.Fatal(err)
	}
	second, err := index.BuildVersioned(ctx, conn, conn, versions, first)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := second.Get(cameraUID)
	if !reflect.DeepEqual(before.Properties["recordDetectorIds"], []any{ids[0], ids[1]}) {
		t.Fatalf("recordDetectorIds до пропажи: %#v", before.Properties["recordDetectorIds"])
	}
	_, oldN, _ := unitver.ParseVersion(before.Version)

	edited := detectorEditSource{SnapshotSource: conn, lostUID: detectors[1].NGPUID}
	third, err := index.BuildVersioned(ctx, edited, conn, versions, second)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := third.Get(cameraUID)
	if !reflect.DeepEqual(after.Properties["recordDetectorIds"], []any{ids[0]}) {
		t.Fatalf("recordDetectorIds после пропажи: %#v", after.Properties["recordDetectorIds"])
	}
	_, n, _ := unitver.ParseVersion(after.Version)
	if n != oldN+1 {
		t.Fatalf("версия камеры после чужой правки props: %q → %q", before.Version, after.Version)
	}
	stored := mustReadKeys(t, ctx, versions, conn, cameraUID)[cameraUID]
	if !reflect.DeepEqual(stored.Props["recordDetectorIds"], []any{ids[0]}) {
		t.Fatalf("props в SharedKV после пропажи: %#v", stored.Props["recordDetectorIds"])
	}
}

func TestBuildVersionedAppliesShortFromRecord(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	versions := unitver.New(unitver.Options{})
	first, err := index.BuildVersioned(ctx, conn, conn, versions, nil)
	if err != nil {
		t.Fatal(err)
	}
	camera := byKind(t, first, "camera")[0]
	held, _, err := versions.Acquire(ctx, conn, mustReadKeys(t, ctx, versions, conn, camera.UID), []string{camera.UID}, "w/1")
	if err != nil {
		t.Fatal(err)
	}
	h, err := first.HashGroups(map[string]map[string]any{camera.UID: {"short": "7"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := versions.Finish(ctx, conn, held, "w/1", map[string]unitver.Update{camera.UID: {
		Hashes: h[camera.UID], Props: map[string]any{"short": "7"}, SetProps: true, Bump: true,
	}}); err != nil {
		t.Fatal(err)
	}
	// Наблюдатель с props из записи считает тот же хэш core, что и писатель: n не растёт второй раз.
	next, err := index.BuildVersioned(ctx, conn, conn, versions, first)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := next.Get(camera.UID)
	if _, n, _ := unitver.ParseVersion(got.Version); n != 2 || got.Properties["short"] != "7" {
		t.Fatalf("после правки short: %q %v", got.Version, got.Properties["short"])
	}
}

func mustReadKeys(t *testing.T, ctx context.Context, s *unitver.Store, kv unitver.KV, uid string) map[string]unitver.Record {
	t.Helper()
	recs, err := s.ReadKeys(ctx, kv, []string{uid})
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func TestRefreshDropsStaleBuild(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	key := index.Key{}
	base := buildFrom(t, ctx, conn)
	if _, err := cache.Get(ctx, key, func(context.Context) (*index.Index, error) { return base, nil }); err != nil {
		t.Fatal(err)
	}
	camera := byKind(t, base, "camera")[0]
	var written *index.Index
	_, _, err := cache.Refresh(ctx, key, func(context.Context, *index.Index) (*index.Index, error) {
		// Писатель подставил новую версию, пока шла пересборка.
		_, written, _ = cache.Update(key, func(idx *index.Index) *index.Index {
			next, _ := idx.WithVersions(map[string]unitver.Record{camera.UID: {Epoch: "cccc0001", N: 2}}, idx)
			return next
		})
		return buildFrom(t, ctx, conn), nil
	})
	if !errors.Is(err, index.ErrStaleBuild) {
		t.Fatalf("Refresh: %v, ожидали ErrStaleBuild", err)
	}
	if cache.Current(key) != written {
		t.Fatal("устаревшая пересборка заменила запись писателя")
	}
}

// БД-4: точечная правка Edit во время пересборки не теряется и не делает пересборку устаревшей:
// Refresh применяет её заново к построенному индексу.
func TestRefreshReplaysEdits(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	key := index.Key{}
	base := buildFrom(t, ctx, conn)
	if _, err := cache.Get(ctx, key, func(context.Context) (*index.Index, error) { return base, nil }); err != nil {
		t.Fatal(err)
	}
	camera := byKind(t, base, "camera")[0]
	rec := map[string]unitver.Record{camera.UID: {Epoch: "cccc0001", N: 2}}
	edit := func(idx *index.Index) (*index.Index, []index.Change, error) {
		next, _ := idx.WithVersions(rec, idx)
		return next, nil, nil
	}
	_, updated, err := cache.Refresh(ctx, key, func(context.Context, *index.Index) (*index.Index, error) {
		if _, _, _, err := cache.Edit(key, edit); err != nil {
			t.Error(err)
		}
		if _, _, _, err := cache.Edit(key, edit); err != nil { // вторая правка: журнал держит обе
			t.Error(err)
		}
		return buildFrom(t, ctx, conn), nil
	})
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if cache.Current(key) != updated {
		t.Fatal("пересборка не записана")
	}
	got, err := updated.Get(camera.UID)
	if err != nil || got.Version != "cccc0001.2" {
		t.Fatalf("версия камеры после пересборки %q, ожидали правку Edit cccc0001.2", got.Version)
	}
	// Журнал очищен: Edit после пересборки не повторяется в следующей.
	_, again, err := cache.Refresh(ctx, key, func(context.Context, *index.Index) (*index.Index, error) {
		return buildFrom(t, ctx, conn), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := again.Get(camera.UID); got.Version == "cccc0001.2" {
		t.Fatal("правка прошлой пересборки применилась снова")
	}
}

func byKind(t *testing.T, idx *index.Index, kind string) []index.Entry {
	t.Helper()
	page, err := idx.List(index.Filter{Kinds: []string{kind}}, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	entries := make([]index.Entry, 0, len(page.Items))
	for _, item := range page.Items {
		entries = append(entries, item.Entry)
	}
	if len(entries) == 0 {
		t.Fatalf("нет объектов вида %s", kind)
	}
	return entries
}
