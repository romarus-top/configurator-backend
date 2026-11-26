package main

// Фаза volrec пробы -z1 (`-z1-phases volrec`, ЗАПИСЬ; остаток П13-8, П-БД-19 с лицензией).
// Камера 2 (Node1) пишет в пробное block-хранилище T1rc*: два тома-файла в /mnt/diskd.
// Во время записи проба удаляет том (флаги по умолчанию), затем последний том, затем само
// хранилище (remove_file=true) и после каждого шага читает: привязку камеры (BatchGetCameras),
// GetRecordingInfo архива, GetHistory2 источника камеры, GetVolumesState, файлы на диске.
// События пишет общий журнал PullEvents пробы. Уборка — volrm (хранилища T1*, файлы t1-*).

import (
	"fmt"
	"strings"
	"time"

	archivepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/archive"
)

const volrecAP = "hosts/Node1/DeviceIpint.2/SourceEndpoint.video:0:0"

// ntpMs — миллисекунды от 1900-01-01 UTC (время архива NGP).
func ntpMs(t time.Time) int64 { return t.UnixMilli() + 2208988800000 }

// recState — привязки камеры 2 к хранилищу storage, запись архива и история источника.
func (z *z1Probe) recState(label, storage string) {
	var sources []string
	for _, cam := range z.cams(z.n1, label+": камера 2", volrecAP) {
		for _, b := range cam.GetArchiveBindings() {
			if b.GetStorage() != storage && !strings.HasPrefix(b.GetArchive().GetAccessPoint(), storage) {
				continue
			}
			var src []string
			for _, s := range b.GetSources() {
				src = append(src, s.GetAccessPoint())
				sources = append(sources, s.GetAccessPoint())
			}
			z.say("%s: привязка name=%q storage=%q archive=%q default=%v permanent=%v live=%v источники %v", label, b.GetName(), b.GetStorage(),
				b.GetArchive().GetAccessPoint(), b.GetIsDefault(), b.GetIsPermanent(), b.GetHasLiveSources(), src)
		}
	}
	if len(sources) == 0 {
		z.say("%s: привязки камеры 2 к %s нет", label, storage)
	}
	c, cancel := z.n1.ctx()
	defer cancel()
	ac := archivepb.NewArchiveServiceClient(z.n1.cc)
	ri, err := ac.GetRecordingInfo(c, &archivepb.RecInfoRequest{AccessPoint: storage + "/MultimediaStorage", UpdateCache: true})
	z.say("%s: GetRecordingInfo %s/MultimediaStorage: %s %s", label, storage, errText(err), z1JSON(ri))
	now := time.Now()
	for _, s := range sources {
		h, err := ac.GetHistory2(c, &archivepb.GetHistory2Request{AccessPoint: s, BeginTime: ntpMs(now.Add(-30 * time.Minute)),
			EndTime: ntpMs(now.Add(time.Minute)), MaxCount: 50, MinGapMs: 1000})
		var iv []string
		for _, x := range h.GetIntervals() {
			iv = append(iv, fmt.Sprintf("%.1f…%.1f с назад", float64(ntpMs(now)-x.GetBeginTime())/1000, float64(ntpMs(now)-x.GetEndTime())/1000))
		}
		z.say("%s: GetHistory2 %s: %s result=%v интервалы %v", label, s, errText(err), h.GetResult(), iv)
	}
	z.say("%s: GetVolumesState: %s", label, t1StateStr(z.states(z.n1, label+" VS", storage)))
}

func (z *z1Probe) phaseVolRec(tag string, gap time.Duration) {
	st := z.add(z.n1, "хранилище T1rc block Node1", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": "T1rcx" + tag, "display_name": "Т1 запись " + tag, "storage_type": "block"})
	if st == "" {
		return
	}
	vA := z.addVol(z.n1, "том A 1 ГиБ format", st, t1S("volume_type", "block", t1S("path", "/mnt/diskd/t1-rcA-"+tag+".afs")), t1U("volume_size", t1GiB), t1B("format", true))
	vB := z.addVol(z.n1, "том B 1 ГиБ format", st, t1S("volume_type", "block", t1S("path", "/mnt/diskd/t1-rcB-"+tag+".afs")), t1U("volume_size", t1GiB), t1B("format", true))
	z.watch(z.n1, "тома T1rc после создания", st, 30*time.Second)
	ctx := z.add(z.n1, "привязка камеры 2 → T1rc (constant_recording=true)", st, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": volrecAP, "constant_recording": true})
	z.say("привязка: %q; тома A=%q B=%q", ctx, vA, vB)
	time.Sleep(45 * time.Second)
	z.recState("запись 45 с", st)
	z.t1Files("файлы при записи")

	// П13-8: удалить том A во время записи.
	t0 := time.Now()
	z.removeUnit(z.n1, "П13-8 удалить том A во время записи", vA, "ArchiveVolume")
	z.say("удаление тома A за %d мс", time.Since(t0).Milliseconds())
	time.Sleep(3 * time.Second)
	z.recState("после удаления A +3 с", st)
	time.Sleep(30 * time.Second)
	z.recState("после удаления A +33 с", st)

	// Последний том B.
	z.removeUnit(z.n1, "П13-8 удалить последний том B во время записи", vB, "ArchiveVolume")
	time.Sleep(3 * time.Second)
	z.recState("без томов +3 с", st)
	time.Sleep(20 * time.Second)
	z.recState("без томов +23 с", st)
	z.t1Files("файлы без томов")

	// Том C, запись и удаление хранилища целиком.
	vC := z.addVol(z.n1, "том C 1 ГиБ format", st, t1S("volume_type", "block", t1S("path", "/mnt/diskd/t1-rcC-"+tag+".afs")), t1U("volume_size", t1GiB), t1B("format", true))
	z.watch(z.n1, "том C", st, 30*time.Second)
	time.Sleep(30 * time.Second)
	z.recState("том C, запись 30 с", st)
	z.say("том C %q", vC)
	if z.removeUnit(z.n1, "П13-8 удалить хранилище во время записи (remove_file=true)", st, "MultimediaStorage", t1B("remove_file", true)) {
		z.forget(st)
	}
	time.Sleep(3 * time.Second)
	for _, cam := range z.cams(z.n1, "после удаления хранилища: камера 2", volrecAP) {
		for _, b := range cam.GetArchiveBindings() {
			z.say("после удаления хранилища: привязка камеры 2 storage=%q archive=%q default=%v", b.GetStorage(), b.GetArchive().GetAccessPoint(), b.GetIsDefault())
		}
	}
	us, nf := z.tree(z.n1, "после удаления хранилища: ArchiveContext", []string{ctx, st}, 4)
	z.say("после удаления хранилища: найдено %d, not_found %v", len(us), nf)
	time.Sleep(gap)
	z.t1Files("файлы после удаления хранилища")
}
