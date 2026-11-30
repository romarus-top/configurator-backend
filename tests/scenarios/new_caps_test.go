package scenarios

// Сценарии A6 плана 1.3б (docs/plans/1.3б-новые-возможности.md, разделы 4.1, 4.3 и 5): перенос папки,
// writeStopped тома, freeBytes дисков сервера и Me.serverId на двух экземплярах и поддельном NGP.

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"
)

// Папки набора one-domain (tests/fakengp/data/one-domain.json): «Офис на Тверской» — корень;
// «Главное здание» с подпапками «Входная группа», «Помещения», «Инженерные системы»;
// «Цех» и «КПП» — соседи под корнем. Камера «Главный вход» — член «Входной группы».
const (
	folderRoot     = "40000001-0000-4000-8000-000000000000"
	folderMain     = "40000002-0000-4000-8000-000000000000"
	folderEntrance = "40000003-0000-4000-8000-000000000000"
	folderRooms    = "40000004-0000-4000-8000-000000000000"
	folderEngineer = "40000005-0000-4000-8000-000000000000"
	folderShop     = "40000006-0000-4000-8000-000000000000"
	folderGate     = "40000007-0000-4000-8000-000000000000"

	// Том-каталог D: сервера «Офис» и том на разделе D: сервера «КПП».
	dirVolumeUID       = "60000001-0000-4000-8000-000000000000"
	partitionServerUID = "20000005-0000-4000-8000-000000000000"
	otherNodeUID       = "20000004-0000-4000-8000-000000000000"

	changeGroupsMethod = "/axxonsoft.bl.groups.GroupManager/ChangeGroups"
	gib                = uint64(1) << 30
	tib                = uint64(1) << 40
)

type folderView struct {
	UID      string   `json:"uid"`
	ParentID *string  `json:"parentId"`
	Version  string   `json:"version"`
	Folders  []string `json:"folders"`
}

func (f folderView) parent() string {
	if f.ParentID == nil {
		return ""
	}
	return *f.ParentID
}

func getFolder(t *testing.T, base, uid string) folderView {
	t.Helper()
	var view folderView
	if err := json.Unmarshal(mustDo(t, http.MethodGet, base+"/units/"+uid, nil, http.StatusOK), &view); err != nil {
		t.Fatal(err)
	}
	return view
}

func waitFolderParent(t *testing.T, base, label, uid, parent string) {
	t.Helper()
	eventually(t, 5*time.Second, label+": родитель папки "+uid+" не стал «"+parent+"»", func() bool {
		return getFolder(t, base, uid).parent() == parent
	})
}

func moveBody(parent string) map[string]any {
	if parent == "" {
		return map[string]any{"parentId": nil}
	}
	return map[string]any{"parentId": parent}
}

func startMove(t *testing.T, base, uid, version, parent string) <-chan operationResult {
	t.Helper()
	headers := map[string]string{}
	if version != "" {
		headers["If-Match"] = `"` + version + `"`
	}
	return startRequest(t, http.MethodPost, base+"/units/"+uid+"/move", moveBody(parent), headers)
}

func moveFolder(t *testing.T, base, uid, parent string, want ...int) (folderView, operationResult) {
	t.Helper()
	current := getFolder(t, base, uid)
	result := awaitRequest(t, startMove(t, base, uid, current.Version, parent), want...)
	var view folderView
	if result.code == http.StatusOK {
		if err := json.Unmarshal(result.body, &view); err != nil {
			t.Fatalf("ответ move: %v; %s", err, result.body)
		}
	}
	return view, result
}

type problemView struct {
	Code  string `json:"code"`
	Field string `json:"field"`
}

func problemOf(t *testing.T, raw []byte) problemView {
	t.Helper()
	var p problemView
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("Problem: %v; %s", err, raw)
	}
	return p
}

func operationFor(t *testing.T, s stand, target, action string) scenarioOperationRecord {
	t.Helper()
	return waitScenarioOperation(t, s, func(op scenarioOperationRecord) bool {
		return len(op.Items) == 1 && op.Items[0].TargetID == target && op.Items[0].Action == action
	})
}

func revertOn(t *testing.T, base, id string) operationView {
	t.Helper()
	reverted := decodeOperationResult(t, awaitOperation(t, startOperationActionAfter(t, base, id, "revert", closedStart()), http.StatusAccepted))
	return waitOperation(t, base, reverted.ID, 15*time.Second)
}

func closedStart() <-chan struct{} {
	start := make(chan struct{})
	close(start)
	return start
}

// A6, раздел 4.3: откат переноса — папка у прежнего родителя, подпапки и члены на месте;
// плюс то, что закрывала строка C/tests/api-domains.js:348: перенос в корень и обратно,
// PARENT_MISMATCH под потомка, 428 без If-Match. Порог move — раздел 5.
func TestA6FolderMoveAndRevert(t *testing.T) {
	s := operationStand(t)
	camera := getFolder(t, s.a, cameraUID)
	if !slices.Contains(camera.Folders, folderEntrance) {
		t.Fatalf("камера %s не член «Входной группы»: %v", cameraUID, camera.Folders)
	}

	t.Run("428 без If-Match", func(t *testing.T) {
		result := awaitRequest(t, startMove(t, s.a, folderMain, "", folderShop), http.StatusPreconditionRequired)
		if code := problemOf(t, result.body).Code; code != "PRECONDITION_REQUIRED" {
			t.Fatalf("код 428: %q", code)
		}
	})

	t.Run("PARENT_MISMATCH под потомка", func(t *testing.T) {
		s.resetCalls(t)
		_, result := moveFolder(t, s.a, folderMain, folderEntrance, http.StatusUnprocessableEntity)
		if p := problemOf(t, result.body); p.Code != "PARENT_MISMATCH" || p.Field != "/parentId" {
			t.Fatalf("перенос под потомка: %+v", p)
		}
		if n := callsAt(t, s.control)[changeGroupsMethod]; n != 0 {
			t.Fatalf("отказ до вызова, а ChangeGroups=%d", n)
		}
	})

	t.Run("с подпапками на другом экземпляре и откат", func(t *testing.T) {
		moved, result := moveFolder(t, s.a, folderMain, folderShop, http.StatusOK)
		checkScenarioLatency(t, "POST /units/{uid}/move папки", result.duration, 500*time.Millisecond)
		if moved.parent() != folderShop {
			t.Fatalf("ответ move: parentId=%q", moved.parent())
		}
		waitFolderParent(t, s.b, "B", folderMain, folderShop)
		for _, child := range []string{folderEntrance, folderRooms, folderEngineer} {
			if got := getFolder(t, s.b, child).parent(); got != folderMain {
				t.Errorf("B: подпапка %s после переноса под %q", child, got)
			}
		}
		op := operationFor(t, s, folderMain, "move")
		done := revertOn(t, s.b, op.ID)
		if done.State != "done" || done.OK != 1 {
			t.Fatalf("откат переноса: %+v", done)
		}
		for base, label := range map[string]string{s.a: "A", s.b: "B"} {
			waitFolderParent(t, base, label, folderMain, folderRoot)
			for _, child := range []string{folderEntrance, folderRooms, folderEngineer} {
				if got := getFolder(t, base, child).parent(); got != folderMain {
					t.Errorf("%s: подпапка %s после отката под %q", label, child, got)
				}
			}
			if got := getFolder(t, base, cameraUID).Folders; !slices.Equal(got, camera.Folders) {
				t.Errorf("%s: члены камеры после отката %v, было %v", label, got, camera.Folders)
			}
		}
	})

	t.Run("в корень и обратно", func(t *testing.T) {
		moved, result := moveFolder(t, s.b, folderShop, "", http.StatusOK)
		checkScenarioLatency(t, "POST /units/{uid}/move папки в корень", result.duration, 500*time.Millisecond)
		if moved.ParentID != nil {
			t.Fatalf("ответ move в корень: parentId=%q, want null", moved.parent())
		}
		waitFolderParent(t, s.a, "A", folderShop, "")
		back, _ := moveFolder(t, s.a, folderShop, folderRoot, http.StatusOK)
		if back.parent() != folderRoot {
			t.Fatalf("возврат из корня: parentId=%q", back.parent())
		}
	})
}

// A6, раздел 4.3: два экземпляра одновременно переносят A под B и B под A — один успех, второй
// PARENT_MISMATCH или VERSION_MISMATCH; цикла в NGP нет. Захват у переноса — только сама папка,
// поэтому гонку решает отказ ChangeGroups и повторная проверка шага.
func TestA6FolderMoveSwapRace(t *testing.T) {
	s := operationStand(t)
	shop := getFolder(t, s.a, folderShop)
	s.resetCalls(t)
	mustDo(t, http.MethodPost, s.control+"/control/hold-change", map[string]any{"on": true, "method": "ChangeGroups"}, http.StatusNoContent)
	t.Cleanup(func() { s.holdChange(t, false, false) })

	first := startMove(t, s.a, folderShop, shop.Version, folderGate)
	s.waitHold(t)
	second, result := moveFolder(t, s.b, folderGate, folderShop, http.StatusOK)
	if second.parent() != folderShop {
		t.Fatalf("B под A: parentId=%q", second.parent())
	}
	s.holdChange(t, false, false)
	loser := awaitRequest(t, first, http.StatusUnprocessableEntity, http.StatusPreconditionFailed)
	code := problemOf(t, loser.body).Code
	t.Logf("проигравший: %d %s за %s; победитель за %s; ChangeGroups=%d", loser.code, code,
		loser.duration.Round(time.Millisecond), result.duration.Round(time.Millisecond), callsAt(t, s.control)[changeGroupsMethod])
	if code != "PARENT_MISMATCH" && code != "VERSION_MISMATCH" {
		t.Fatalf("проигравший перенос: %d %s", loser.code, loser.body)
	}
	for base, label := range map[string]string{s.a: "A", s.b: "B"} {
		waitFolderParent(t, base, label, folderGate, folderShop)
		if got := getFolder(t, base, folderShop).parent(); got != folderRoot {
			t.Fatalf("%s: «Цех» под %q — цикл или лишний перенос", label, got)
		}
	}
}

// A6, раздел 4.3: экземпляр убит после ChangeGroups до записи результата — другой разбирает исход
// чтением групп, второго вызова нет (ADR-010). «Убит» — заморожен (SIGSTOP): остановка чередователем
// мягкая (SIGTERM), и B успел бы сам дождаться синхронного move. Пока B заморожен, закончить
// операцию может только A.
func TestA6FolderMoveUnknownOutcomeOtherInstance(t *testing.T) {
	s := operationStand(t)
	t.Cleanup(func() {
		s.resumeB(t)
		s.stopB(t)
		s.startB(t)
	})
	shop := getFolder(t, s.b, folderShop)
	s.resetCalls(t)
	mustDo(t, http.MethodPost, s.control+"/control/hold-change", map[string]any{"on": true, "after": true, "method": "ChangeGroups"}, http.StatusNoContent)
	t.Cleanup(func() { s.holdChange(t, false, false) })

	_ = startMove(t, s.b, folderShop, shop.Version, folderGate)
	s.waitHold(t)
	op := operationFor(t, s, folderShop, "move")
	s.pauseB(t)
	paused := time.Now()
	s.holdChange(t, false, false)
	done := waitOperation(t, s.a, op.ID, testOpLease+testOpSkew+testOpPoll+testOpResolve+5*time.Second)
	t.Logf("A закончил перенос за %s после заморозки B: %+v", time.Since(paused).Round(time.Millisecond), done)
	if done.State != "done" || done.OK != 1 {
		t.Fatalf("итог переноса после перехвата: %+v", done)
	}
	waitFolderParent(t, s.a, "A", folderShop, folderGate)
	if n := callsAt(t, s.control)[changeGroupsMethod]; n != 1 {
		t.Fatalf("перенос повторён: ChangeGroups=%d, want 1", n)
	}
}

type volumeView struct {
	Version    string         `json:"version"`
	Properties map[string]any `json:"properties"`
}

func getVolume(t *testing.T, base, uid string) volumeView {
	t.Helper()
	var view volumeView
	if err := json.Unmarshal(mustDo(t, http.MethodGet, base+"/units/"+uid, nil, http.StatusOK), &view); err != nil {
		t.Fatal(err)
	}
	return view
}

func (v volumeView) writeStopped() bool {
	stopped, _ := v.Properties["writeStopped"].(bool)
	return stopped
}

// A6, раздел 4.3: writeStopped — включение, повторный GET на другом экземпляре, откат; state и
// enabled не меняются; кратковременный UNMOUNTED block-тома наружу не виден. Порог — раздел 5.
func TestA6VolumeWriteStopped(t *testing.T) {
	s := operationStand(t)
	before := getVolume(t, s.a, dirVolumeUID)
	if before.writeStopped() || before.Properties["state"] != "ready" {
		t.Fatalf("исходный том: %v", before.Properties)
	}
	patched := patchUnit(t, s.a, dirVolumeUID, before.Version, map[string]any{"properties": map[string]any{"writeStopped": true}}, http.StatusOK)
	checkScenarioLatency(t, "PATCH тома writeStopped", patched.duration, 500*time.Millisecond)
	var after volumeView
	if err := json.Unmarshal(patched.body, &after); err != nil {
		t.Fatal(err)
	}
	if !after.writeStopped() || after.Properties["state"] != "ready" || after.Properties["enabled"] != before.Properties["enabled"] {
		t.Fatalf("ответ PATCH: %v, было %v", after.Properties, before.Properties)
	}
	eventually(t, 5*time.Second, "B не увидел writeStopped", func() bool {
		got := getVolume(t, s.b, dirVolumeUID)
		return got.writeStopped() && got.Properties["state"] == "ready"
	})
	op := operationFor(t, s, dirVolumeUID, "patch")
	if done := revertOn(t, s.b, op.ID); done.State != "done" {
		t.Fatalf("откат writeStopped: %+v", done)
	}
	for base, label := range map[string]string{s.a: "A", s.b: "B"} {
		eventually(t, 5*time.Second, label+": writeStopped не снят откатом", func() bool {
			got := getVolume(t, base, dirVolumeUID)
			return !got.writeStopped() && got.Properties["state"] == "ready"
		})
	}

	t.Run("перемонтирование 1 с", func(t *testing.T) {
		mustDo(t, http.MethodPost, s.control+"/control/volume-remount", map[string]any{"ms": 1000}, http.StatusNoContent)
		t.Cleanup(func() {
			mustDo(t, http.MethodPost, s.control+"/control/volume-remount", map[string]any{"ms": 0}, http.StatusNoContent)
		})
		current := getVolume(t, s.a, dirVolumeUID)
		result := patchUnit(t, s.a, dirVolumeUID, current.Version, map[string]any{"properties": map[string]any{"writeStopped": true}}, http.StatusOK)
		var got volumeView
		if err := json.Unmarshal(result.body, &got); err != nil {
			t.Fatal(err)
		}
		t.Logf("PATCH с перемонтированием 1 с: %s", result.duration.Round(time.Millisecond))
		if !got.writeStopped() || got.Properties["state"] != "ready" {
			t.Fatalf("ответ PATCH при перемонтировании: %v", got.Properties)
		}
	})
}

func serverDiskValues(t *testing.T, base, server, disk string) (free, size uint64, ok bool) {
	t.Helper()
	var body struct {
		Status struct {
			Observed struct {
				Disks []struct {
					Disk      string  `json:"disk"`
					SizeBytes uint64  `json:"sizeBytes"`
					FreeBytes *uint64 `json:"freeBytes"`
				} `json:"disks"`
			} `json:"observed"`
		} `json:"status"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, base+"/units/"+server, nil, http.StatusOK), &body); err != nil {
		t.Fatal(err)
	}
	for _, d := range body.Status.Observed.Disks {
		if d.Disk == disk {
			if d.FreeBytes == nil {
				return 0, d.SizeBytes, false
			}
			return *d.FreeBytes, d.SizeBytes, true
		}
	}
	t.Fatalf("у сервера %s нет диска %s", server, disk)
	return 0, 0, false
}

func mustDiskFree(t *testing.T, base, server, disk string) uint64 {
	t.Helper()
	free, size, ok := serverDiskValues(t, base, server, disk)
	if !ok {
		t.Fatalf("у диска %s сервера %s нет freeBytes", disk, server)
	}
	if free > size {
		t.Fatalf("диск %s: freeBytes=%d больше sizeBytes=%d", disk, free, size)
	}
	return free
}

// A6, раздел 4.3, ADR-025: создание хранилища с томом 100 ГиБ уменьшает freeBytes на квоту и
// метаданные тома; удаление возвращает; диск под разделом — 0; значение в [0, sizeBytes].
// Замена строки C/tests/api-storage.js:349. Порог GET сервера при тёплом кэше — раздел 5.
func TestA6ServerDiskFreeBytes(t *testing.T) {
	s := operationStand(t)
	const disk = "F:"
	physical := 5 * tib
	mustDo(t, http.MethodPost, s.control+"/control/disks", map[string]any{
		"node": scenarioServerUID, "path": `F:\`, "capacity": 8 * tib, "free": physical,
	}, http.StatusNoContent)
	// Кэш GetSpace — 5 с (internal/serverdisks); после смены дисков ждём, пока оба экземпляра его сбросят.
	for base, label := range map[string]string{s.a: "A", s.b: "B"} {
		eventually(t, 7*time.Second, label+": freeBytes F: не стал физическим остатком", func() bool {
			free, _, ok := serverDiskValues(t, base, scenarioServerUID, disk)
			return ok && free == physical
		})
	}

	started := time.Now()
	mustDiskFree(t, s.a, scenarioServerUID, disk)
	checkScenarioLatency(t, "GET сервера с freeBytes, тёплый кэш", time.Since(started), 300*time.Millisecond)

	const quota = 100 * gib
	row := map[string]any{
		"kind": "archive.local", "parentId": scenarioServerUID, "name": scenarioName("A6 место"),
		"properties": map[string]any{"storage": "object", "encrypted": false, "retentionDays": 14, "provider": nil},
		"children": []map[string]any{{
			"kind": "volume", "name": `F:\a6`,
			"properties": map[string]any{"disk": disk, "dir": `F:\a6`, "sizeBytes": quota, "mode": "dir"},
		}},
	}
	created := mustCreateRow(t, s.a, scenarioName("a6-free-key"), row)
	storage := created.Units[0]
	if len(created.Units) != 2 {
		t.Fatalf("создано %d объектов, ждали хранилище и том", len(created.Units))
	}
	volumeUID := created.Units[1].UID
	// Каталожный том занимает 20 КиБ метаданных (tests/fakengp/filesystem.go, adjustVolumeSpace).
	const metadata = 20_480
	if got := mustDiskFree(t, s.a, scenarioServerUID, disk); physical-got != quota+metadata {
		t.Fatalf("A после создания: freeBytes=%d, разница %d, want %d", got, physical-got, quota+metadata)
	}
	// B читает GetSpace из своего кэша (5 с) и узнаёт о томе из событий.
	eventually(t, 7*time.Second, "B не увидел уменьшение freeBytes", func() bool {
		free, _, ok := serverDiskValues(t, s.b, scenarioServerUID, disk)
		return ok && physical-free == quota+metadata
	})
	// А6-2: том одинаков на обоих экземплярах после точечного перечитывания по событиям,
	// а sizeBytes (обязательное поле вида volume) — квота из GetVolumesState.
	for base, label := range map[string]string{s.a: "A", s.b: "B"} {
		props := s.unit(t, base, volumeUID).Properties
		if props["disk"] != disk || props["dir"] != `F:\a6` || props["mode"] != "dir" || props["sizeBytes"] != float64(quota) {
			t.Fatalf("%s: свойства тома %v", label, props)
		}
	}

	current := s.unit(t, s.a, storage.UID)
	deleteUnit(t, s.a, current)
	if got := mustDiskFree(t, s.a, scenarioServerUID, disk); got != physical {
		t.Fatalf("A после удаления: freeBytes=%d, want %d", got, physical)
	}

	if got := mustDiskFree(t, s.a, partitionServerUID, "D:"); got != 0 {
		t.Fatalf("диск под разделом: freeBytes=%d, want 0", got)
	}
}

type meView struct {
	ServerID string `json:"serverId"`
}

func meServer(t *testing.T, base string) (string, time.Duration) {
	t.Helper()
	started := time.Now()
	var me meView
	if err := json.Unmarshal(mustDo(t, http.MethodGet, base+"/me", nil, http.StatusOK), &me); err != nil {
		t.Fatal(err)
	}
	return me.ServerID, time.Since(started)
}

// A6, раздел 4.3: GET /me на экземплярах, подключённых к разным узлам, — разные serverId; после
// продления токена на другом узле — новый. Узел подделки задаёт /control/current-node: B входит
// заново на «Цех», затем продлевает токен на узле по набору («Офис»). A держит токен «Офиса».
func TestA6MeServerID(t *testing.T) {
	s := operationStand(t)
	t.Cleanup(func() {
		mustDo(t, http.MethodPost, s.control+"/control/current-node", map[string]any{"node": ""}, http.StatusNoContent)
		mustDo(t, http.MethodPost, s.control+"/control/token-ttl", map[string]any{"seconds": 300}, http.StatusNoContent)
		s.startB(t)
	})
	a, elapsed := meServer(t, s.a)
	t.Logf("GET /me A: %s", elapsed.Round(time.Millisecond))
	if a != scenarioServerUID {
		t.Fatalf("A: serverId=%q, want %s", a, scenarioServerUID)
	}

	mustDo(t, http.MethodPost, s.control+"/control/current-node", map[string]any{"node": otherNodeUID}, http.StatusNoContent)
	mustDo(t, http.MethodPost, s.control+"/control/token-ttl", map[string]any{"seconds": 2}, http.StatusNoContent)
	s.stopB(t)
	s.startB(t)
	s.warm(t)
	b, elapsed := meServer(t, s.b)
	t.Logf("GET /me B после входа: %s", elapsed.Round(time.Millisecond))
	if b != otherNodeUID {
		t.Fatalf("B после входа на другом узле: serverId=%q, want %s", b, otherNodeUID)
	}
	if a, _ := meServer(t, s.a); a != scenarioServerUID {
		t.Fatalf("A при B на другом узле: serverId=%q, want %s", a, scenarioServerUID)
	}

	mustDo(t, http.MethodPost, s.control+"/control/current-node", map[string]any{"node": ""}, http.StatusNoContent)
	eventually(t, 5*time.Second, "B не сменил serverId после продления на другом узле", func() bool {
		b, _ := meServer(t, s.b)
		return b == scenarioServerUID
	})
}
