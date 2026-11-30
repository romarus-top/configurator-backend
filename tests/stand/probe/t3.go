package main

// Волна Т3 плана docs/plans/С-пробы-П-С-29-36.md (раздел 2.3; П-С-31, Н-Р3): FormatVolumes тома
// в разных состояниях. Фаза volfmt пробы -z1 (ЗАПИСЬ): хранилища T3* на Node1, тома-файлы t3-*
// по 512 МиБ в /mnt/disk{d,e,f}. Для каждого случая — ответ FormatVolumes, GetVolumesState
// каждые 100 мс во время вызова и 60 с после, в конце — строки журналов хранилищ T3*
// (APP_HOST.MultimediaStorage<color>.log Node1) о форматировании и монтировании.
//
//	а — block-том MOUNTED;
//	в — block-том без доступа к файлу (владелец: chmod 000) после переоткрытия хранилища;
//	в2 — block-том с обрезанным файлом (владелец: truncate, заголовок цел) — попытка ERROR_STATE;
//	г — block-том с испорченным началом (владелец: dd) после переоткрытия;
//	б — повторный FormatVolumes тех томов, что после в, в2, г стали UNMOUNTED
//	    (CStorage::Format перемонтирует только смонтированный том, ../ngp.axxon/mmss/MMServer/Storage.cpp:1227-1248);
//	д — object-том: задачи нет, данные каталога не меняются;
//	е — неизвестный id: ожидание NOT_FOUND (../ngp.axxon/BL/NativeBL/ArchiveSupport.cpp:1157-1167).
//
// Ручные шаги — одна пауза с командами sudo и файлом-меткой .run/t3/continue, вторая пауза
// возвращает права файла в. Уборка — volrm (хранилища T1*/T2*/T3*, файлы t1-*/t2-*/t3-*).

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/romarus-top/configurator-backend/internal/ngp"
)

const (
	t3Marker = ".run/t3/continue"
	t3Size   = uint64(512) << 20
	t3Logs   = "/opt/AxxonSoft/RaFT/data/Nodes/Node1/Logs"
)

// t3Format — FormatVolumes одного тома с опросом всех томов хранилища во время вызова и 60 с после.
func (z *z1Probe) t3Format(label, storage, id string) {
	z.t2During(label+": FormatVolumes", storage, nil, func() {
		z.format(z.n1, label+": FormatVolumes", storage, id)
	})
	z.t2Watch(label+": после FormatVolumes", storage, 60*time.Second, 100*time.Millisecond)
}

func (z *z1Probe) phaseVolFmt(tag string, gap time.Duration) {
	z.t1Files("файлы до")
	if err := os.MkdirAll(".run/t3", 0o755); err != nil {
		z.say("каталог .run/t3: %v", err)
	}
	t0 := time.Now()
	colors := []string{"T3ax" + tag, "T3ex" + tag, "T3ox" + tag}
	sa := z.add(z.n1, "T3 SA block (а)", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": colors[0], "display_name": "Т3 а " + tag, "storage_type": "block"})
	se := z.add(z.n1, "T3 SE block (б, в, г)", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": colors[1], "display_name": "Т3 ошибки " + tag, "storage_type": "block"})
	so := z.add(z.n1, "T3 SO object (д)", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": colors[2], "display_name": "Т3 object " + tag, "storage_type": "object"})
	if sa == "" || se == "" || so == "" {
		return
	}
	time.Sleep(gap)

	// а: смонтированный block-том.
	fileA := "/mnt/diskd/t3-a-" + tag + ".afs"
	uidA, res, err := z.n1.conn.AddVolume(z.t2Ctx(), sa, ngp.VolumeProps("block", fileA, t3Size))
	z.say("а: том A uid=%q failed=%+v err=%v", uidA, res.Failed, err)
	z.watch(z.n1, "а: до MOUNTED", sa, 30*time.Second)
	z.t3Format("а", sa, fileA)

	z.t3Object(tag, so)

	// е: неизвестный id в существующем хранилище.
	z.format(z.n1, "е: FormatVolumes неизвестного id", sa, "/mnt/diskd/t3-none-"+tag+".afs")

	// в, в2, г: тома для порчи владельцем.
	fileC := "/mnt/diske/t3-c-" + tag + ".afs"
	fileH := "/mnt/diskd/t3-h-" + tag + ".afs"
	fileG := "/mnt/diskf/t3-g-" + tag + ".afs"
	for _, v := range [][2]string{{"в", fileC}, {"в2", fileH}, {"г", fileG}} {
		uid, res, err := z.n1.conn.AddVolume(z.t2Ctx(), se, ngp.VolumeProps("block", v[1], t3Size))
		z.say("%s: том %s uid=%q failed=%+v err=%v", v[0], v[1], uid, res.Failed, err)
	}
	z.t2Watch("в, в2, г: после создания", se, 10*time.Second, 300*time.Millisecond)
	modeC := "644"
	if fi, err := os.Stat(fileC); err == nil {
		modeC = fmt.Sprintf("%o", fi.Mode().Perm())
	}
	marker, _ := filepath.Abs(t3Marker)
	z.pauseFor(t3Marker, "в, в2, г: испортить тома",
		"sudo chmod 000 "+fileC,
		"sudo truncate -s 256M "+fileH,
		"sudo dd if=/dev/urandom of="+fileG+" bs=1M count=16 conv=notrunc",
		"touch "+marker)
	z.t2Reopen("в, в2, г: переоткрыть хранилище", se)
	z.t2Watch("в, в2, г: после переоткрытия", se, 40*time.Second, 500*time.Millisecond)
	z.t3Format("в", se, fileC)
	z.t3Format("в2", se, fileH)
	z.t3Format("г", se, fileG)

	// б: повторное форматирование томов, ставших UNMOUNTED.
	st := z.states(z.n1, "б: состояния перед повтором", se)
	var unmounted []string
	for id, s := range st {
		if s.GetState().String() == "UNMOUNTED" {
			unmounted = append(unmounted, id)
		}
	}
	z.say("б: тома в UNMOUNTED: %v (всё: %s)", unmounted, t1StateStr(st))
	for _, id := range unmounted {
		z.t3Format("б "+filepath.Base(id), se, id)
	}
	if len(unmounted) == 0 {
		z.say("б: UNMOUNTED не получено — случай не проведён")
	}

	z.pauseFor(t3Marker, "вернуть права файла в", "sudo chmod "+modeC+" "+fileC, "touch "+marker)
	z.t2Watch("в: после возврата прав", se, 70*time.Second, time.Second)
	z.t3Logs(colors, t0)
	z.t1Files("файлы после volfmt")
}

// t3Object — случай «д»: FormatVolumes object-тома по его volume_id (uuid из uid тома, а не путь каталога:
// по пути NGP отвечает NOT_FOUND, первый прогон 2026-11-29). Данные сверяются по дереву каталога.
func (z *z1Probe) t3Object(tag, so string) {
	dirO := "/mnt/diskf/t3-o-" + tag
	uidO, res, err := z.n1.conn.AddVolume(z.t2Ctx(), so, ngp.VolumeProps("object", dirO, t3Size))
	z.say("д: object-том O uid=%q failed=%+v err=%v", uidO, res.Failed, err)
	z.watch(z.n1, "д: до MOUNTED", so, 40*time.Second)
	idO := t1VolID(uidO)
	z.say("д: дерево каталога до FormatVolumes — %s", t3Tree(dirO))
	z.t3Format("д", so, idO)
	z.say("д: дерево каталога после FormatVolumes — %s", t3Tree(dirO))
}

// t3Tree — файлы каталога рекурсивно: путь, размер, время изменения.
func t3Tree(dir string) string {
	var rows []string
	err := filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			rows = append(rows, p+" ошибка "+err.Error())
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		rows = append(rows, fmt.Sprintf("%s %d %s", rel, fi.Size(), fi.ModTime().Format("15:04:05.000")))
		return nil
	})
	if err != nil {
		return "ошибка " + err.Error()
	}
	return strings.Join(rows, "; ")
}

// phaseVolFmtObject — только случай «д» (фаза volfmto): хранилище T3o2x<метка>.
func (z *z1Probe) phaseVolFmtObject(tag string, gap time.Duration) {
	t0 := time.Now()
	color := "T3o2x" + tag
	so := z.add(z.n1, "T3 SO object (д)", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": color, "display_name": "Т3 object 2 " + tag, "storage_type": "object"})
	if so == "" {
		return
	}
	time.Sleep(gap)
	z.t3Object(tag, so)
	z.t3Logs([]string{color}, t0)
}

var t3LogRe = regexp.MustCompile(`(?i)format|mount|reopen|Volume statistics|can't|error`)

// t3Logs копирует журналы хранилищ T3* Node1 в .run/t3/logs и печатает строки о форматировании и монтировании.
func (z *z1Probe) t3Logs(colors []string, since time.Time) {
	_ = os.MkdirAll(".run/t3/logs", 0o755)
	for _, c := range colors {
		src := filepath.Join(t3Logs, "APP_HOST.MultimediaStorage"+c+".log")
		f, err := os.Open(src)
		if err != nil {
			z.say("журнал %s: %v", c, err)
			continue
		}
		dst, _ := os.Create(filepath.Join(".run/t3/logs", filepath.Base(src)))
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		n := 0
		for sc.Scan() {
			line := sc.Text()
			if dst != nil {
				fmt.Fprintln(dst, line)
			}
			if t3LogRe.MatchString(line) && n < 400 {
				if len(line) > 260 {
					line = line[:260] + "…"
				}
				fmt.Printf("    [%s] %s\n", c, strings.TrimSpace(line))
				n++
			}
		}
		f.Close()
		if dst != nil {
			dst.Close()
		}
		z.say("журнал %s: строк о форматировании и монтировании %d (с %s)", c, n, since.Format("15:04:05"))
	}
}
