package main

// Волна Т2 плана docs/plans/С-пробы-кластера-В.md (П-С-26, Н-В2): состояния тома на стенде.
// Фаза volst пробы -z1 (ЗАПИСЬ): пробные хранилища T2* на Node1, тома-файлы t2-* в /mnt/disk{d,e,f}.
// Сценарии раздела 2.2 плана: а — format=true с лицензией (опрос во время ChangeConfig и FormatVolumes);
// б — block-том без format; е — object-том с auto_mount=false и обратно; ж — GetVolumesState
// выключенного хранилища; з — запись камеры 2 и повторное открытие после включения хранилища.
// С -t2-manual — только в и д: проба печатает команды для владельца и ждёт файла-метки .run/t2/continue
// (В-Т2-1). После каждого шага — GetVolumesState, статус тома в ListUnits и state тома в индексе
// бакенда (список GET /units, internal/index/load.go:440-453) рядом с ожиданием по В-В2 для
// GET /units/{том} (internal/httpapi/units.go:206). Уборка — volrm (хранилища T1*/T2*, файлы t1-*/t2-*).

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	archivepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/archive"
	"github.com/romarus-top/configurator-backend/internal/extid"
	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

const t2Marker = ".run/t2/continue"

// t2Contract — копия отображения В-В2 (internal/httpapi/units.go:206-226) для печати ожидания
// GET /units/{том}; само отображение проверяет TestVolumeStateMapping.
func t2Contract(ngpState string, inactive bool) string {
	state := "error"
	switch ngpState {
	case "OPENING", "UNMOUNTED":
		state = "open"
	case "FORMATTING":
		state = "format"
	case "MOUNTED":
		state = "ready"
	case "ERROR_STATE":
		state = "broken"
	case "IN_MAINTENANCE":
		state = "maint"
	}
	if inactive && state != "broken" && state != "error" {
		return "off"
	}
	return state
}

// t2Backend — статус тома в ListUnits и state тома в снимке индекса бакенда; рядом — ожидание по В-В2.
func (z *z1Probe) t2Backend(label, storage string, vols ...string) {
	c, cancel := context.WithTimeout(ngp.WithToken(context.Background(), z.n1.tok()), 2*time.Minute)
	defer cancel()
	us, nf := z.tree(z.n1, label+": ListUnits тома", vols, 4)
	status := map[string]string{}
	for _, u := range us {
		status[u.GetUid()] = u.GetStatus().String()
	}
	states := z.states(z.n1, label+": GetVolumesState", storage)
	snapshot, err := index.Load(c, z.n1.conn)
	if err != nil {
		z.say("%s: index.Load: %v", label, err)
		return
	}
	idx, err := index.Build(snapshot)
	if err != nil {
		z.say("%s: index.Build: %v", label, err)
		return
	}
	for _, uid := range vols {
		listState := "—"
		volumeID := t1VolID(uid)
		if entry, err := idx.Get(extid.FromNGP(uid)); err == nil {
			listState = fmt.Sprint(entry.Properties["state"], " usedPercent=", entry.Properties["usedPercent"])
			if v, _ := entry.Properties["volume_id"].(string); v != "" {
				volumeID = v
			}
		} else {
			listState = "нет в индексе: " + err.Error()
		}
		ngpState := "—"
		detail := "без state (ошибка GetVolumesState)"
		if states != nil {
			s, ok := states[volumeID]
			if !ok {
				s, ok = states[uid]
			}
			if ok {
				ngpState = s.GetState().String()
				detail = t2Contract(ngpState, status[uid] == "UNIT_STATUS_INACTIVE")
			} else {
				detail = "тома нет в ответе"
			}
		}
		z.say("%s: том %s ListUnits=%s NGP=%s; список бакенда state=%s; GET /units/{том} по В-В2=%s",
			label, uid, status[uid], ngpState, listState, detail)
	}
	if len(nf) > 0 {
		z.say("%s: not_found %v", label, nf)
	}
}

// t2Watch — опрос GetVolumesState с шагом step до maxWait; печатает смены состояния.
func (z *z1Probe) t2Watch(label, storage string, maxWait, step time.Duration, ids ...string) {
	t0 := time.Now()
	last := ""
	for time.Since(t0) < maxWait {
		s := t1StateStr(z.states(z.n1, label, storage, ids...))
		if s != last {
			z.say("%s +%.1f с: %s", label, time.Since(t0).Seconds(), s)
			last = s
		}
		time.Sleep(step)
	}
	z.say("%s: конец опроса %s, последнее %s", label, maxWait, last)
}

// t2During — опрос GetVolumesState каждые 100 мс, пока идёт f (ChangeConfig или FormatVolumes).
func (z *z1Probe) t2During(label, storage string, ids []string, f func()) {
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		t0 := time.Now()
		last := ""
		for {
			select {
			case <-done:
				return
			default:
			}
			c, cancel := z.n1.ctx()
			r, err := archivepb.NewArchiveServiceClient(z.n1.cc).GetVolumesState(c, &archivepb.GetVolumesStateRequest{
				AccessPoint: storage + "/MultimediaStorage", VolumeIds: ids})
			cancel()
			s := ""
			if err != nil {
				s = "ошибка " + r1Err(err)
			} else {
				s = t1StateStr(r.GetVolumesState())
			}
			if s != last {
				z.say("%s, во время +%.2f с: %s", label, time.Since(t0).Seconds(), s)
				last = s
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()
	f()
	close(done)
	wg.Wait()
}

// t2Pause печатает команды владельцу и ждёт файла-метки (В-Т2-1).
func (z *z1Probe) t2Pause(label string, cmds ...string) { z.pauseFor(t2Marker, label, cmds...) }

// pauseFor печатает команды владельцу и ждёт файла-метки marker (до 30 мин).
func (z *z1Probe) pauseFor(marker, label string, cmds ...string) {
	_ = os.Remove(marker)
	z.say("ПАУЗА %s: владелец выполняет в терминале команды ниже, затем создаётся %s", label, marker)
	for _, c := range cmds {
		fmt.Printf("    %s\n", c)
	}
	t0 := time.Now()
	for {
		if _, err := os.Stat(marker); err == nil {
			_ = os.Remove(marker)
			z.say("ПАУЗА %s: продолжение через %.0f с", label, time.Since(t0).Seconds())
			return
		}
		if time.Since(t0) > 30*time.Minute {
			z.say("ПАУЗА %s: метки нет 30 мин, шаг пропущен", label)
			return
		}
		time.Sleep(time.Second)
	}
}

func (z *z1Probe) t2Reopen(label, storage string) {
	z.change(z.n1, label+": выключить хранилище", storage, "MultimediaStorage", map[string]any{"enabled": false})
	time.Sleep(3 * time.Second)
	z.states(z.n1, label+": GetVolumesState выключенного", storage)
	z.change(z.n1, label+": включить хранилище", storage, "MultimediaStorage", map[string]any{"enabled": true})
}

func (z *z1Probe) phaseVolSt(tag string, gap time.Duration, manual string) {
	z.t1Files("файлы до")
	if err := os.MkdirAll(".run/t2", 0o755); err != nil {
		z.say("каталог .run/t2: %v", err)
	}
	sb := z.add(z.n1, "T2 SB block Node1", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": "T2bx" + tag, "display_name": "Т2 block " + tag, "storage_type": "block"})
	so := z.add(z.n1, "T2 SO object Node1", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": "T2ox" + tag, "display_name": "Т2 object " + tag, "storage_type": "object"})
	if sb == "" || so == "" {
		return
	}
	time.Sleep(gap)
	if manual != "" {
		// Автоматические сценарии уже сняты отдельным прогоном без -t2-manual.
		z.phaseVolStManual(tag, so, manual)
		return
	}

	// а: format=true с лицензией — опрос во время ChangeConfig, затем FormatVolumes смонтированного тома.
	fileA := "/mnt/diskd/t2-a-" + tag + ".afs"
	var volA string
	z.t2During("а: создание block 1 ГиБ format=true", sb, []string{fileA}, func() {
		uid, res, err := z.n1.conn.AddVolume(z.t2Ctx(), sb, ngp.VolumeProps("block", fileA, t1GiB))
		volA = uid
		z.say("а: создание: uid=%q failed=%+v err=%v", uid, res.Failed, err)
	})
	z.t2Watch("а: после создания", sb, 10*time.Second, 200*time.Millisecond, fileA)
	z.t2Backend("а: после создания", sb, volA)
	z.t2During("а: FormatVolumes смонтированного", sb, []string{fileA}, func() {
		z.format(z.n1, "а: FormatVolumes", sb, fileA)
	})
	z.t2Watch("а: после FormatVolumes", sb, 10*time.Second, 200*time.Millisecond, fileA)

	// б: block-том без format с volume_size на новом пути.
	fileB := "/mnt/diskd/t2-b-" + tag + ".afs"
	volB := z.addVol(z.n1, "б: block 1 ГиБ без format", sb,
		t1S("volume_type", "block", t1G("connection_params", t1S("path", fileB))), t1U("volume_size", t1GiB), t1B("format", false))
	z.t2Watch("б: после создания", sb, 60*time.Second, 500*time.Millisecond, fileB)
	z.t2Backend("б: через 60 с", sb, volB)

	// е: object-том с auto_mount=false; затем true; затем правка другого свойства без auto_mount
	// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1468: умолчание true при каждой правке).
	dirE := "/mnt/diskf/t2-e-" + tag
	volE := z.addVol(z.n1, "е: object auto_mount=false", so,
		t1S("volume_type", "object", t1G("connection_params", t1S("schema", "file"), t1S("path", dirE)), t1S("label", "t2-e-"+tag)),
		t1U("volume_size", t1GiB), t1B("format", true), t1B("auto_mount", false))
	z.t2Watch("е: auto_mount=false", so, 30*time.Second, 500*time.Millisecond)
	z.t2Backend("е: auto_mount=false", so, volE)
	if volE != "" {
		z.change(z.n1, "е: auto_mount=true", volE, "ArchiveVolume", map[string]any{"auto_mount": true})
		z.t2Watch("е: после auto_mount=true", so, 20*time.Second, 300*time.Millisecond)
		z.t2Backend("е: после auto_mount=true", so, volE)
		z.change(z.n1, "е: снова auto_mount=false", volE, "ArchiveVolume", map[string]any{"auto_mount": false})
		z.t2Watch("е: снова auto_mount=false", so, 20*time.Second, 300*time.Millisecond)
		z.t2Backend("е: снова auto_mount=false", so, volE)
		z.change(z.n1, "е: правка readonly=false без auto_mount", volE, "ArchiveVolume", map[string]any{"readonly": false})
		z.t2Watch("е: после правки readonly", so, 20*time.Second, 300*time.Millisecond)
		z.t2Backend("е: после правки readonly", so, volE)
	}

	// з (запись), затем ж (выключенное хранилище) и повторное открытие после включения.
	ctxUID := z.add(z.n1, "з: привязка камеры 2 → T2 SB (constant_recording=true)", sb, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": volrecAP, "constant_recording": true})
	z.say("з: привязка %q", ctxUID)
	time.Sleep(40 * time.Second)
	z.t2Watch("з: запись 40 с", sb, 2*time.Second, time.Second)
	z.change(z.n1, "ж: выключить хранилище SB", sb, "MultimediaStorage", map[string]any{"enabled": false})
	for _, d := range []time.Duration{time.Second, 5 * time.Second, 20 * time.Second} {
		time.Sleep(d)
		z.states(z.n1, fmt.Sprintf("ж: GetVolumesState выключенного (+%v)", d), sb)
	}
	z.t2Backend("ж: хранилище выключено", sb, volA, volB)
	z.change(z.n1, "з: включить хранилище SB", sb, "MultimediaStorage", map[string]any{"enabled": true})
	z.t2Watch("з: после включения", sb, 60*time.Second, 200*time.Millisecond)
	z.t2Backend("з: после включения", sb, volA, volB)
	if ctxUID != "" {
		z.remove(z.n1, "з: снять привязку", [2]string{ctxUID, "ArchiveContext"})
	}

	z.say("в, д: пропущены, нет -t2-manual")
}

// phaseVolStManual — сценарии «в» и «д» с паузами для владельца (В-Т2-1).
func (z *z1Probe) phaseVolStManual(tag, so, manual string) {
	want := func(s string) bool { return strings.Contains(","+manual+",", ","+s+",") }
	sb2 := z.add(z.n1, "T2 SB2 block Node1 (в, д)", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": "T2cx" + tag, "display_name": "Т2 block 2 " + tag, "storage_type": "block"})
	if sb2 == "" {
		return
	}
	if want("в") {
		z.t2Corrupt(tag, sb2)
	}
	if want("д") {
		z.t2Detach(tag, sb2, so)
	}
	z.t1Files("файлы после volst")
}

// t2Corrupt — сценарий «в»: испорченный block-том.
func (z *z1Probe) t2Corrupt(tag, sb2 string) {
	// в: испорченный block-том — владелец перезаписывает начало файла, проба открывает том заново.
	fileC := "/mnt/diske/t2-c-" + tag + ".afs"
	volC, _, err := z.n1.conn.AddVolume(z.t2Ctx(), sb2, ngp.VolumeProps("block", fileC, t1GiB))
	z.say("в: том C %q err=%v", volC, err)
	z.t2Watch("в: после создания", sb2, 5*time.Second, 300*time.Millisecond, fileC)
	z.t2Pause("в: испортить начало тома C", "sudo dd if=/dev/urandom of="+fileC+" bs=1M count=16 conv=notrunc")
	z.t2Watch("в: после порчи, без переоткрытия", sb2, 40*time.Second, time.Second, fileC)
	z.t2Reopen("в: переоткрыть", sb2)
	z.t2Watch("в: после переоткрытия", sb2, 90*time.Second, 500*time.Millisecond, fileC)
	z.t2Backend("в: испорченный том", sb2, volC)
	z.format(z.n1, "в: FormatVolumes испорченного", sb2, fileC)
	z.t2Watch("в: после FormatVolumes", sb2, 30*time.Second, 300*time.Millisecond, fileC)
	z.t2Backend("в: после FormatVolumes", sb2, volC)

}

// t2Detach — сценарий «д».
func (z *z1Probe) t2Detach(tag, sb2, so string) {
	// д: недоступный файл block-тома и каталог object-тома, затем возврат.
	fileD := "/mnt/diske/t2-d-" + tag + ".afs"
	volD, _, err := z.n1.conn.AddVolume(z.t2Ctx(), sb2, ngp.VolumeProps("block", fileD, t1GiB))
	z.say("д: block-том D %q err=%v", volD, err)
	dirD := "/mnt/diskf/t2-d-" + tag
	volDO, _, err := z.n1.conn.AddVolume(z.t2Ctx(), so, ngp.VolumeProps("object", dirD, t1GiB))
	z.say("д: object-том D %q err=%v", volDO, err)
	z.t2Watch("д: после создания", sb2, 5*time.Second, 300*time.Millisecond, fileD)
	z.t2Watch("д: object после создания", so, 5*time.Second, 300*time.Millisecond)
	modeD := "644"
	if fi, err := os.Stat(fileD); err == nil {
		modeD = fmt.Sprintf("%o", fi.Mode().Perm())
	}
	z.say("д: права файла D до отключения %s, каталог object-тома — %s", modeD, t1Stat(dirD))
	z.t2Pause("д: отключить том D и каталог object-тома",
		"sudo chmod 000 "+fileD, "sudo mv "+dirD+" "+dirD+".off")
	z.t2Watch("д: block без доступа", sb2, 70*time.Second, time.Second, fileD)
	z.t2Watch("д: object без каталога", so, 70*time.Second, time.Second)
	z.t2Reopen("д: переоткрыть block", sb2)
	z.t2Reopen("д: переоткрыть object", so)
	z.t2Watch("д: block после переоткрытия", sb2, 40*time.Second, time.Second, fileD)
	z.t2Watch("д: object после переоткрытия", so, 40*time.Second, time.Second)
	z.t2Backend("д: block отключён", sb2, volD)
	z.t2Backend("д: object отключён", so, volDO)
	z.t2Pause("д: вернуть том D и каталог", "sudo chmod "+modeD+" "+fileD, "sudo mv "+dirD+".off "+dirD)
	z.t2Watch("д: block после возврата", sb2, 70*time.Second, time.Second, fileD)
	z.t2Watch("д: object после возврата", so, 70*time.Second, time.Second)
	z.t2Backend("д: block возвращён", sb2, volD)
	z.t2Backend("д: object возвращён", so, volDO)
}

// z1T2Manual — флаг -t2-manual: ручные сценарии фазы volst через запятую («в», «д»); пусто — автоматические.
var z1T2Manual string

// t2Ctx — контекст со свежим токеном администратора Node1: токен продлевается (m1Node.renew),
// а захваченный в начале фазы истекает через ~5 мин (UNAUTHORIZED в первом ручном прогоне).
func (z *z1Probe) t2Ctx() context.Context {
	c, cancel := context.WithTimeout(ngp.WithToken(context.Background(), z.n1.tok()), 5*time.Minute)
	_ = cancel // контекст живёт до конца вызова; утечка таймера на время пробы допустима
	return c
}
