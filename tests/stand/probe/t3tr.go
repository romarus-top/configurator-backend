package main

// П-С-39 (docs/dev-notes/проверки-на-стенде.md; Н-Т1, Н-Т2 — docs/dev-notes/ngp-ответы-стенд-т3.md:77-79, :103-105):
// повтор случаев «в» и «г» волны Т3 при уровне журнала TRACE на Node1 (поле logLevel описания узла
// в супервизоре, ../supervisor2/svisor/tasks/ngp_tasks.go:31 → --debug-level AppHost,
// ../supervisor2/cmd/ngprunner/apphost_cmd.go:255). Фаза volfmttr пробы -z1 (ЗАПИСЬ, только явно).
// В отличие от volfmt «в» и «г» — в разных хранилищах (T3cx<метка>, T3gx<метка>), чтобы номера команд
// одной очереди не смешивались. Журналы хранилищ копируются целиком в .run/t3tr/logs, на экран — строки
// о командах, форматировании и ошибках файла. Перед возвратом прав «в» том наблюдается ещё 70 с —
// больше двух периодов повторного открытия (~31 с, Т3-2). Ручные шаги — паузы с файлом .run/t3/continue.
// Уборка — volrm (хранилища T3*, файлы t3-*).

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

var t3trLogRe = regexp.MustCompile(`(?i)command #|format|mount|permission denied|abort|executing|can't|error|FileError|BeginOpen|ClearQueue`)

func (z *z1Probe) phaseVolFmtTrace(tag string, gap time.Duration) {
	z.t1Files("файлы до")
	if err := os.MkdirAll(".run/t3", 0o755); err != nil {
		z.say("каталог .run/t3: %v", err)
	}
	t0 := time.Now()
	colors := []string{"T3cx" + tag, "T3gx" + tag}
	sc := z.add(z.n1, "T3 SC block (в)", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": colors[0], "display_name": "Т3 в " + tag, "storage_type": "block"})
	sg := z.add(z.n1, "T3 SG block (г)", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": colors[1], "display_name": "Т3 г " + tag, "storage_type": "block"})
	if sc == "" || sg == "" {
		return
	}
	time.Sleep(gap)

	fileC := "/mnt/diske/t3-c-" + tag + ".afs"
	fileG := "/mnt/diskf/t3-g-" + tag + ".afs"
	for _, v := range [][3]string{{"в", sc, fileC}, {"г", sg, fileG}} {
		uid, res, err := z.n1.conn.AddVolume(z.t2Ctx(), v[1], ngp.VolumeProps("block", v[2], t3Size))
		z.say("%s: том %s uid=%q failed=%+v err=%v", v[0], v[2], uid, res.Failed, err)
	}
	z.watch(z.n1, "в: до MOUNTED", sc, 30*time.Second)
	z.watch(z.n1, "г: до MOUNTED", sg, 30*time.Second)
	modeC := "644"
	if fi, err := os.Stat(fileC); err == nil {
		modeC = fmt.Sprintf("%o", fi.Mode().Perm())
	}
	marker, _ := filepath.Abs(t3Marker)
	z.pauseFor(t3Marker, "в, г: испортить тома",
		"sudo chmod 000 "+fileC,
		"sudo dd if=/dev/urandom of="+fileG+" bs=1M count=16 conv=notrunc",
		"touch "+marker)
	z.t2Reopen("в: переоткрыть хранилище", sc)
	z.t2Reopen("г: переоткрыть хранилище", sg)
	z.t2Watch("в: после переоткрытия", sc, 40*time.Second, 500*time.Millisecond)
	z.t2Watch("г: после переоткрытия", sg, 5*time.Second, 500*time.Millisecond)
	z.t3Format("в", sc, fileC)
	z.t3Format("г", sg, fileG)
	z.t2Watch("в: ещё до возврата прав", sc, 70*time.Second, time.Second)

	z.pauseFor(t3Marker, "вернуть права файла в", "sudo chmod "+modeC+" "+fileC, "touch "+marker)
	z.t2Watch("в: после возврата прав", sc, 70*time.Second, time.Second)
	z.t3trLogs(colors, t0)
	z.t1Files("файлы после volfmttr")
}

// t3trLogs копирует журналы хранилищ целиком в .run/t3tr/logs и печатает строки о командах и форматировании.
func (z *z1Probe) t3trLogs(colors []string, since time.Time) {
	_ = os.MkdirAll(".run/t3tr/logs", 0o755)
	for _, c := range colors {
		src := filepath.Join(t3Logs, "APP_HOST.MultimediaStorage"+c+".log")
		f, err := os.Open(src)
		if err != nil {
			z.say("журнал %s: %v", c, err)
			continue
		}
		dst, _ := os.Create(filepath.Join(".run/t3tr/logs", filepath.Base(src)))
		s := bufio.NewScanner(f)
		s.Buffer(make([]byte, 1<<20), 1<<20)
		total, n := 0, 0
		for s.Scan() {
			line := s.Text()
			total++
			if dst != nil {
				fmt.Fprintln(dst, line)
			}
			if t3trLogRe.MatchString(line) && n < 800 {
				if len(line) > 300 {
					line = line[:300] + "…"
				}
				fmt.Printf("    [%s] %s\n", c, strings.TrimSpace(line))
				n++
			}
		}
		f.Close()
		if dst != nil {
			dst.Close()
		}
		z.say("журнал %s: строк всего %d, показано %d (с %s), копия — .run/t3tr/logs", c, total, n, since.Format("15:04:05"))
	}
}
