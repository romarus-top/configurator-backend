package scenarios

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

const secondCameraUID = "30000038-0000-4000-8000-000000000000"

func scenarioName(prefix string) string {
	return fmt.Sprintf("%s %s", prefix, time.Now().Format("150405.000"))
}

func versionParts(t *testing.T, version string) (string, int) {
	t.Helper()
	epoch, rawN, ok := strings.Cut(version, ".")
	n, err := strconv.Atoi(rawN)
	if !ok || epoch == "" || err != nil || n < 1 {
		t.Fatalf("версия %q не имеет вид <epoch>.<n>", version)
	}
	return epoch, n
}

func TestT01VersionConflictAndConcurrentWrite(t *testing.T) {
	s := standFromEnv(t)
	t.Run("старый If-Match на другом экземпляре", func(t *testing.T) {
		s.reset(t)
		t.Cleanup(func() { s.reset(t) })
		before := s.unit(t, s.a, cameraUID)
		updated := patchUnit(t, s.a, cameraUID, before.Version,
			map[string]any{"name": scenarioName("T-01 A")}, http.StatusOK).unit(t)
		conflict := patchUnit(t, s.b, cameraUID, before.Version,
			map[string]any{"name": scenarioName("T-01 B")}, http.StatusPreconditionFailed)
		current := problemCurrent(t, conflict.body)
		if current.Version != updated.Version || current.Name != updated.Name {
			t.Fatalf("current после 412 = %+v, ответ A = %+v", current, updated)
		}
	})

	t.Run("одновременная запись", func(t *testing.T) {
		s.reset(t)
		t.Cleanup(func() { s.reset(t) })
		beforeA := s.unit(t, s.a, cameraUID)
		beforeB := s.unit(t, s.b, cameraUID)
		if beforeA.Version != beforeB.Version {
			t.Fatalf("начальные версии A и B: %q и %q", beforeA.Version, beforeB.Version)
		}
		s.resetCalls(t)
		s.holdChange(t, true, false)
		resultA := startPatch(t, s.a, cameraUID, beforeA.Version, map[string]any{"name": scenarioName("T-01 гонка A")})
		s.waitHold(t)
		resultB := startPatch(t, s.b, cameraUID, beforeB.Version, map[string]any{"name": scenarioName("T-01 гонка B")})
		awaitPatch(t, resultB, http.StatusConflict, http.StatusPreconditionFailed)
		s.holdChange(t, false, false)
		awaitPatch(t, resultA, http.StatusOK)
		if got := s.changeCalls(t); got != 1 {
			t.Fatalf("ChangeConfig вызван %d раз, ожидали 1", got)
		}
	})
}

func TestT01BConcurrentLoginOnSharedDevice(t *testing.T) {
	s := standFromEnv(t)
	s.resetFixture(t, map[string]any{"stand": map[string]any{"multiChannel": true}})
	t.Cleanup(func() { s.reset(t) })
	beforeA := s.unit(t, s.a, cameraUID)
	beforeB := s.unit(t, s.b, secondCameraUID)
	loginA := scenarioName("login-a")
	s.resetCalls(t)
	s.holdChange(t, true, false)
	resultA := startPatch(t, s.a, cameraUID, beforeA.Version, map[string]any{"properties": map[string]any{"login": loginA}})
	s.waitHold(t)
	resultB := startPatch(t, s.b, secondCameraUID, beforeB.Version,
		map[string]any{"properties": map[string]any{"login": scenarioName("login-b")}})
	awaitPatch(t, resultB, http.StatusConflict, http.StatusPreconditionFailed)
	s.holdChange(t, false, false)
	awaitPatch(t, resultA, http.StatusOK)
	if got := s.changeCalls(t); got != 1 {
		t.Fatalf("ChangeConfig вызван %d раз, ожидали 1", got)
	}
	if got := s.unit(t, s.a, secondCameraUID).Properties["login"]; got != loginA {
		t.Fatalf("login второго канала = %v, ожидали %q", got, loginA)
	}
}

func TestShortOnlyReachesOtherInstanceWithoutChangeConfig(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })
	streamB, _ := openStream(t, "B", s.b, "watch="+cameraUID, "")
	before := s.unit(t, s.a, cameraUID)
	short := scenarioName("Краткое имя")
	s.resetCalls(t)
	started := time.Now()
	updated := patchUnit(t, s.a, cameraUID, before.Version,
		map[string]any{"properties": map[string]any{"short": short}}, http.StatusOK).unit(t)
	streamB.waitFor(t, started.Add(eventDeadline), "entity.changed после правки short", entityChanged(cameraUID))
	t.Logf("PATCH short на A → entity.changed на B: %s", time.Since(started).Round(time.Millisecond))
	if got := s.changeCalls(t); got != 0 {
		t.Fatalf("правка short вызвала ChangeConfig %d раз", got)
	}
	onB := s.unit(t, s.b, cameraUID)
	if onB.Version != updated.Version || onB.Properties["short"] != short {
		t.Fatalf("камера на B = %+v, ответ A = %+v", onB, updated)
	}
}

func TestT02ADirectObservedEditInvalidatesETag(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })
	streamA, _ := openStream(t, "A", s.a, "watch="+cameraUID, "")
	before := s.unit(t, s.a, cameraUID)
	name := scenarioName("T-02а прямой клиент")
	s.edit(t, map[string]any{"op": "rename", "uid": cameraUID, "name": name})
	streamA.waitFor(t, time.Now().Add(eventDeadline), "entity.changed прямой правки", entityChanged(cameraUID))
	conflict := patchUnit(t, s.a, cameraUID, before.Version,
		map[string]any{"name": scenarioName("T-02а запоздалая правка")}, http.StatusPreconditionFailed)
	current := problemCurrent(t, conflict.body)
	if current.Name != name || current.Version == before.Version {
		t.Fatalf("current после наблюдённой прямой правки = %+v, была версия %q", current, before.Version)
	}
}

func TestT02BUnobservedABAIsNotDetected(t *testing.T) {
	t.Skip("К-15: ненаблюдённое A→B→A не обнаруживается; docs/dev-notes/компромиссы.md, раздел К-15")
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })
	before := s.unit(t, s.a, cameraUID)
	mustDo(t, http.MethodPost, s.control+"/control/events/break", map[string]any{"ms": 10000}, http.StatusOK)
	s.edit(t, map[string]any{"op": "rename", "uid": cameraUID, "name": scenarioName("T-02б B")})
	s.edit(t, map[string]any{"op": "rename", "uid": cameraUID, "name": before.Name})
	// Граница К-15: хэш снова равен A, поэтому старый ETag ошибочно принимается.
	patchUnit(t, s.a, cameraUID, before.Version, map[string]any{"name": scenarioName("T-02б старая копия")}, http.StatusOK)
}

func TestT03NeighborPackageEditKeepsCameraVersionAndStreamQuiet(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })
	streamA, _ := openStream(t, "A", s.a, "watch="+cameraUID, "")
	streamB, _ := openStream(t, "B", s.b, "watch="+cameraUID, "")
	beforeA := s.unit(t, s.a, cameraUID)
	beforeB := s.unit(t, s.b, cameraUID)
	etagBefore := s.cameraConfigETag(t, cameraUID)
	s.edit(t, map[string]any{
		"op": "set", "uid": cameraUID, "field": "Microphone.display_name",
		"value": scenarioName("Микрофон T-03"), "direct": true,
	})
	if etagAfter := s.cameraConfigETag(t, cameraUID); etagAfter == "" || etagAfter == etagBefore {
		t.Fatalf("config_etag пакета не изменился: %q → %q", etagBefore, etagAfter)
	}
	streamA.quiet(t, eventDeadline)
	streamB.quiet(t, eventDeadline)
	if afterA := s.unit(t, s.a, cameraUID); afterA.Version != beforeA.Version {
		t.Fatalf("версия на A: %q → %q", beforeA.Version, afterA.Version)
	}
	if afterB := s.unit(t, s.b, cameraUID); afterB.Version != beforeB.Version {
		t.Fatalf("версия на B: %q → %q", beforeB.Version, afterB.Version)
	}
}

func TestNoOpAndReadsKeepVersion(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })
	streamB, _ := openStream(t, "B", s.b, "watch="+cameraUID, "")
	before := s.unit(t, s.a, cameraUID)
	s.resetCalls(t)
	updated := patchUnit(t, s.a, cameraUID, before.Version,
		map[string]any{"name": before.Name}, http.StatusOK).unit(t)
	if updated.Version != before.Version {
		t.Fatalf("no-op поднял версию: %q → %q", before.Version, updated.Version)
	}
	for i := 0; i < 2; i++ {
		if got := s.unit(t, s.a, cameraUID).Version; got != before.Version {
			t.Fatalf("GET %d изменил версию: %q → %q", i+1, before.Version, got)
		}
	}
	mustDo(t, http.MethodPost, s.control+"/control/events",
		map[string]any{"type": "device.signal", "deviceId": cameraUID, "online": false}, http.StatusOK)
	streamB.waitFor(t, time.Now().Add(eventDeadline), "entity.changed после device.signal", entityChanged(cameraUID))
	if got := s.unit(t, s.b, cameraUID).Version; got != before.Version {
		t.Fatalf("device.signal изменил версию: %q → %q", before.Version, got)
	}
	if got := s.changeCalls(t); got != 0 {
		t.Fatalf("no-op вызвал ChangeConfig %d раз", got)
	}
}

func TestT04DirectClientAroundChangeConfig(t *testing.T) {
	s := standFromEnv(t)
	t.Run("прямая правка до применения ChangeConfig", func(t *testing.T) {
		s.reset(t)
		t.Cleanup(func() { s.reset(t) })
		before := s.unit(t, s.a, cameraUID)
		backendName := scenarioName("T-04а бакенд")
		s.resetCalls(t)
		s.holdChange(t, true, false)
		result := startPatch(t, s.a, cameraUID, before.Version, map[string]any{"name": backendName})
		s.waitHold(t)
		s.edit(t, map[string]any{
			"op": "set", "uid": cameraUID, "field": "display_name",
			"value": scenarioName("T-04а прямой клиент"), "direct": true,
		})
		s.holdChange(t, false, false)
		updated := awaitPatch(t, result, http.StatusOK).unit(t)
		// ADR-008, таблица исходов и К-15: удержанный ChangeConfig применяется после прямого клиента.
		// Повторять запись поверх чужой правки не нужно; одна запись бакенда возвращает фактический объект.
		if updated.Name != backendName || updated.Version == before.Version {
			t.Fatalf("ответ T-04а = %+v, прежняя версия %q", updated, before.Version)
		}
		if got := s.changeCalls(t); got != 1 {
			t.Fatalf("ChangeConfig вызван %d раз, ожидали ровно 1", got)
		}
	})

	t.Run("прямая правка между ChangeConfig и перечитыванием", func(t *testing.T) {
		s.reset(t)
		t.Cleanup(func() { s.reset(t) })
		before := s.unit(t, s.a, cameraUID)
		directName := scenarioName("T-04б прямой клиент")
		s.resetCalls(t)
		s.holdChange(t, true, true)
		result := startPatch(t, s.a, cameraUID, before.Version,
			map[string]any{"name": scenarioName("T-04б бакенд")})
		s.waitHold(t)
		s.edit(t, map[string]any{
			"op": "set", "uid": cameraUID, "field": "display_name", "value": directName, "direct": true,
		})
		s.holdChange(t, false, false)
		updated := awaitPatch(t, result, http.StatusOK).unit(t)
		if updated.Name != directName || updated.Version == before.Version {
			t.Fatalf("ответ T-04б = %+v, ожидали фактическое имя %q и новую версию", updated, directName)
		}
		if got := s.changeCalls(t); got != 1 {
			t.Fatalf("ChangeConfig вызван %d раз, ожидали ровно 1", got)
		}
	})
}

func TestWriterFailureRecoversExpiredLease(t *testing.T) {
	s := standFromEnv(t)
	if s.alternator == "" {
		t.Fatal("нужен SCENARIO_ALTERNATOR для остановки и запуска B")
	}
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })
	before := s.unit(t, s.b, cameraUID)
	s.holdChange(t, true, false)
	resultB := startPatch(t, s.b, cameraUID, before.Version, map[string]any{"name": scenarioName("Писатель B упал")})
	s.waitHold(t)
	t.Cleanup(func() {
		mustDo(t, http.MethodPost, s.alternator+"/control/b/start", nil, http.StatusNoContent)
	})
	mustDo(t, http.MethodPost, s.alternator+"/control/b/stop", nil, http.StatusNoContent)
	select {
	case <-resultB:
	case <-time.After(10 * time.Second):
		t.Fatal("PATCH остановленного B не завершился")
	}
	_, record, ok := s.versionRecord(t, cameraUID)
	if !ok || record.Pending == nil {
		t.Fatalf("после падения B нет захвата: ok=%v record=%+v", ok, record)
	}
	if remaining := time.Until(record.Pending.Deadline); remaining > 10*time.Second {
		t.Fatalf("стенд запущен без короткого CONFIGURATOR_TEST_LEASE: до deadline %s", remaining)
	}
	eventually(t, 12*time.Second, "срок захвата не истёк", func() bool {
		return time.Now().After(record.Pending.Deadline.Add(100 * time.Millisecond))
	})

	oldEpoch, oldN := versionParts(t, before.Version)
	name := scenarioName("A после падения B")
	recovery := patchUnit(t, s.a, cameraUID, before.Version, map[string]any{"name": name}, http.StatusPreconditionFailed)
	recovered := problemCurrent(t, recovery.body)
	recoveredEpoch, recoveredN := versionParts(t, recovered.Version)
	if recoveredEpoch != oldEpoch || recoveredN <= oldN {
		t.Fatalf("A не снял просроченный захват и не поднял n: %q → %q", before.Version, recovered.Version)
	}
	updated := patchUnit(t, s.a, cameraUID, recovered.Version, map[string]any{"name": name}, http.StatusOK).unit(t)
	_, updatedN := versionParts(t, updated.Version)
	if updatedN <= recoveredN {
		t.Fatalf("n после записи A: %d → %d", recoveredN, updatedN)
	}

	mustDo(t, http.MethodPost, s.alternator+"/control/b/start", nil, http.StatusNoContent)
	s.warm(t)
	onB := s.unit(t, s.b, cameraUID)
	if onB.Version != updated.Version || onB.Name != name {
		t.Fatalf("B после перезапуска = %+v, ответ A = %+v", onB, updated)
	}
}

func TestDeletedSharedKVRecordStartsNewEpoch(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })
	before := s.unit(t, s.a, cameraUID)
	oldEpoch, _ := versionParts(t, before.Version)
	s.deleteVersionRecord(t, cameraUID)
	conflict := patchUnit(t, s.a, cameraUID, before.Version,
		map[string]any{"name": scenarioName("После удаления записи")}, http.StatusPreconditionFailed)
	current := problemCurrent(t, conflict.body)
	newEpoch, _ := versionParts(t, current.Version)
	if newEpoch == oldEpoch {
		t.Fatalf("epoch не изменилась после удаления записи: %q", current.Version)
	}
}

func TestPatchLatency(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })
	version := s.unit(t, s.a, cameraUID).Version
	durations := make([]time.Duration, 0, 20)
	for i := 0; i < 20; i++ {
		result := patchUnit(t, s.a, cameraUID, version,
			map[string]any{"name": fmt.Sprintf("Замер %02d %s", i, time.Now().Format("150405.000"))}, http.StatusOK)
		version = result.unit(t).Version
		durations = append(durations, result.duration)
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p50, p95, max := durations[len(durations)/2-1], durations[(len(durations)*95+99)/100-1], durations[len(durations)-1]
	t.Logf("PATCH камеры, 20 правок: p50=%s p95=%s max=%s", p50.Round(time.Millisecond), p95.Round(time.Millisecond), max.Round(time.Millisecond))
	if max > 500*time.Millisecond {
		t.Errorf("max PATCH = %s, порог 500 мс", max)
	}
}
