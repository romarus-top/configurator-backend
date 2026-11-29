package main

// П-С-40 (Т3-3; Н-Т4, Н-Т6 — docs/dev-notes/ngp-ответы-стенд-т3-3.md): ERROR_STATE block-тома без sudo.
// Фаза volfmtro пробы -z1 (ЗАПИСЬ): хранилище T3rx<метка> на Node1, том-файл /mnt/diskd/t3-r-<метка>.afs
// 512 МиБ с format=true и readonly=true. Начальная разметка идёт отдельным записываемым OpenVolume
// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:346-355), том монтируется readonly.
// FormatVolumes ставит CFormatCommand: она обнуляет blocksCount, но не nVersion
// (../ngp.axxon/mmss/VideoFileSystem/AsyncVolume.cpp:903-929), CVolume::Format отказывает
// «Volume is read-only!» до строки Format: (../ngp.axxon/mmss/VideoFileSystem/Volume.cpp:2439-2444),
// и том ожидается в ERROR_STATE. Сразу после первого ERROR_STATE — второй FormatVolumes (Н-Т6),
// затем опрос 70 с: первое повторное открытие — сразу, следующие — через 30 с
// (../ngp.axxon/mmss/MMServer/Storage.cpp:163-178). Уборка — volrm.

import (
	"time"

	"github.com/romarus-top/configurator-backend/internal/ngp"
)

func (z *z1Probe) phaseVolFmtRO(tag string, gap time.Duration) {
	t0 := time.Now()
	color := "T3rx" + tag
	sr := z.add(z.n1, "T3 SR block readonly (П-С-40)", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": color, "display_name": "Т3 readonly " + tag, "storage_type": "block"})
	if sr == "" {
		return
	}
	time.Sleep(gap)

	fileR := "/mnt/diskd/t3-r-" + tag + ".afs"
	props := ngp.VolumeProps("block", fileR, t3Size)
	props["readonly"] = true
	uid, res, err := z.n1.conn.AddVolume(z.t2Ctx(), sr, props)
	z.say("ro: том R uid=%q failed=%+v err=%v", uid, res.Failed, err)
	z.watch(z.n1, "ro: до MOUNTED", sr, 30*time.Second)
	z.t1Files("ro: файлы после создания")

	z.t2During("ro: FormatVolumes 1", sr, nil, func() {
		z.format(z.n1, "ro: FormatVolumes 1", sr, fileR)
	})
	// Первый ERROR_STATE может держаться меньше секунды: опрос 100 мс и второй вызов без паузы.
	first := time.Now()
	got := false
	last := ""
	for time.Since(first) < 20*time.Second {
		st := z.states(z.n1, "ro: после FormatVolumes 1", sr)
		s := t1StateStr(st)
		if s != last {
			z.say("ro: после FormatVolumes 1 +%.1f с: %s", time.Since(first).Seconds(), s)
			last = s
		}
		if v, ok := st[fileR]; ok && v.GetState().String() == "ERROR_STATE" {
			got = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !got {
		z.say("ro: ERROR_STATE за 20 с не получено, последнее %s", last)
	} else {
		z.t2During("ro: FormatVolumes 2 (в ERROR_STATE)", sr, nil, func() {
			z.format(z.n1, "ro: FormatVolumes 2 (в ERROR_STATE)", sr, fileR)
		})
	}
	z.t2Watch("ro: после FormatVolumes 2", sr, 70*time.Second, 100*time.Millisecond)
	z.t3Logs([]string{color}, t0)
	z.t1Files("ro: файлы после volfmtro")
}
