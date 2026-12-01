package main

// Фазы этапа 2.1 пробы -z1 (план docs/plans/2.1-архивы-и-выгрузки.md, задача S1), только по явному
// списку: go run ./tests/stand/probe -z1 -z1-phases hist21,bm21,bind21,edge21.
//
//   - hist21 (П-С-58, только чтение): привязки камер стенда, GetHistory2 в режимах EXACT/APPROXIMATE,
//     с max_count=1, через соседний узел, с обратными границами и несуществующей точкой; GetHistoryStream;
//     GetCalendar за 31 сутки с разбором единиц.
//   - bm21 (П-С-60, ЗАПИСЬ): CreateBookmark на камере 1 (отрезок, момент, PROTECTED), ListBookmarks сразу
//     после создания, по страницам, через Node2; события 74 — в журнале. Созданные отметки удаляются.
//   - bind21 (П-С-62, П-С-69, ЗАПИСЬ): пробное устройство Virtual, два ArchiveContext (AliceBlue и
//     AntiqueWhite), is_default и default_archive канала, правка prerecord_sec/day_depth/specific_fps,
//     удаление и повторное добавление контекста. Пробное устройство и контексты удаляются.
//   - edge21 (П-С-71, П-С-61, П-С-72, ЗАПИСЬ): камера 6 (TestDevice) со встроенным хранилищем; живой
//     контекст в AliceBlue, затем Replication из встроенного архива — что стало с живым контекстом;
//     точки BackupSource, MakeBackup с обычным, пустым и обратным интервалом, «потерянный ответ»
//     (срок 1 мс), два одновременных вызова, через Node2, на обычном StorageSource; IsBackupInProgress,
//     GetRestProgress, CancelBackup, BundleBackup; specific_fps репликации; удаление Replication.
//     Состояние камеры 6 возвращается: Replication и контексты удаляются, enabled встроенного
//     хранилища — как было. События 31 и 32 — в журнале.
//
// Пароли и токены не печатаются.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
	bookmarkspb "configurator-backend/gen/ngp/axxonsoft/bl/bookmarks"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	primitivepb "configurator-backend/gen/ngp/axxonsoft/bl/primitive"
	"configurator-backend/internal/ngp"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	p21Alice    = "hosts/Node1/MultimediaStorage.AliceBlue"
	p21Antique  = "hosts/Node1/MultimediaStorage.AntiqueWhite"
	p21Cam1     = "hosts/Node1/DeviceIpint.1/SourceEndpoint.video:0:0"
	p21Dev6     = "hosts/Node1/DeviceIpint.6"
	p21Cam6     = "hosts/Node1/DeviceIpint.6/SourceEndpoint.video:0:0"
	p21DayMs    = int64(24 * 3600 * 1000)
	p21NTPDelta = int64(2208988800000)
)

// z1EventTypes — типы событий потоков Z1/Z2: для фаз 2.1 добавляются 31, 32 (репликация) и 74 (отметки).
func z1EventTypes(phases string) []eventspb.EEventType {
	types := append([]eventspb.EEventType(nil), m1Types...)
	for _, ph := range []string{"bm21", "edge21"} {
		if strings.Contains(","+phases+",", ","+ph+",") {
			return append(types, eventspb.EEventType_ET_ReplicationStateEvent,
				eventspb.EEventType_ET_ReplicationProgressEvent, eventspb.EEventType_ET_BookmarkChangedEvent)
		}
	}
	return types
}

func (z *z1Probe) phase21(ph, tag string) {
	switch ph {
	case "hist21":
		z.phaseHist21()
	case "bm21":
		z.phaseBm21(tag)
	case "bind21":
		z.phaseBind21(tag)
	case "edge21":
		z.phaseEdge21(tag)
	case "rec21":
		z.phaseRec21(true)
	case "rec21off":
		z.phaseRec21(false)
	}
}

// ntpAgo — момент архива NGP как «N с назад» относительно now.
func ntpAgo(now time.Time, ms int64) string {
	return fmt.Sprintf("%.1f с назад", float64(ntpMs(now)-ms)/1000)
}

// bindings печатает привязки камер и возвращает их источники: ap источника → «storage|binding|media|origin».
func (z *z1Probe) bindings21(n *m1Node, label string, aps ...string) map[string]string {
	out := map[string]string{}
	for _, cam := range z.cams(n, label, aps...) {
		if len(cam.GetArchiveBindings()) == 0 {
			z.say("%s: %s привязок нет", label, cam.GetAccessPoint())
		}
		for _, b := range cam.GetArchiveBindings() {
			z.say("%s: %s привязка name=%q storage=%q archive=%q embedded=%v type=%v default=%v replica=%v permanent=%v live=%v replicaSrc=%v origin=%q",
				label, cam.GetAccessPoint(), b.GetName(), b.GetStorage(), b.GetArchive().GetAccessPoint(), b.GetArchive().GetIsEmbedded(),
				b.GetArchive().GetStorageType(), b.GetIsDefault(), b.GetIsReplica(), b.GetIsPermanent(), b.GetHasLiveSources(),
				b.GetHasReplicaSources(), b.GetOriginStorage().GetValue())
			for _, s := range b.GetSources() {
				z.say("%s:     источник %s media=%q origin=%q mime=%q originStorage=%q originSource=%q prerec=%d",
					label, s.GetAccessPoint(), s.GetMediaSource(), s.GetOrigin(), s.GetMimetype(), s.GetOriginStorage(), s.GetOriginStorageSource(), s.GetPrerecording())
				out[s.GetAccessPoint()] = strings.Join([]string{b.GetStorage(), b.GetName(), s.GetMediaSource(), s.GetOrigin(), cam.GetAccessPoint()}, "|")
			}
		}
	}
	return out
}

func (z *z1Probe) hist21(n *m1Node, label, src string, begin, end int64, maxCount uint32, mode archivepb.GetHistory2Request_EScanMode) *archivepb.GetHistory2Response {
	c, cancel := n.ctx()
	defer cancel()
	now := time.Now()
	t0 := time.Now()
	h, err := archivepb.NewArchiveServiceClient(n.cc).GetHistory2(c, &archivepb.GetHistory2Request{AccessPoint: src,
		BeginTime: begin, EndTime: end, MaxCount: maxCount, MinGapMs: 1000, ScanMode: mode})
	var iv []string
	for i, x := range h.GetIntervals() {
		if i == 6 {
			iv = append(iv, fmt.Sprintf("… всего %d", len(h.GetIntervals())))
			break
		}
		iv = append(iv, fmt.Sprintf("[%s … %s, %.1f с]", ntpAgo(now, x.GetBeginTime()), ntpAgo(now, x.GetEndTime()), float64(x.GetEndTime()-x.GetBeginTime())/1000))
	}
	order := "по возрастанию"
	for i := 1; i < len(h.GetIntervals()); i++ {
		if h.GetIntervals()[i].GetBeginTime() < h.GetIntervals()[i-1].GetBeginTime() {
			order = "НЕ по возрастанию"
		}
	}
	z.say("%s: GetHistory2 %s [%s] max=%d mode=%v (%d мс): %s result=%v интервалов %d (%s) %v", label, n.name, src, maxCount, mode,
		time.Since(t0).Milliseconds(), errText(err), h.GetResult(), len(h.GetIntervals()), order, iv)
	return h
}

// short21 — краткая подпись источника: «хранилище/поток».
func short21(desc string) string {
	f := strings.Split(desc, "|")
	if len(f) < 3 {
		return desc
	}
	st := f[0][strings.LastIndex(f[0], "/")+1:]
	if i := strings.Index(f[0], "MultimediaStorage."); i >= 0 && !strings.Contains(f[0], "DeviceIpint") {
		st = strings.SplitN(f[0][i+len("MultimediaStorage."):], "/", 2)[0]
	} else if strings.Contains(f[0], "DeviceIpint") {
		st = "встроенный " + strings.Split(f[0], "/")[2]
	}
	return st + " " + f[2][strings.LastIndex(f[2], "/")+1:]
}

func (z *z1Probe) phaseHist21() {
	z.say("П-С-58 тома AliceBlue: %s", t1StateStr(z.states(z.n1, "П-С-58 VS AliceBlue", p21Alice)))
	z.say("П-С-58 тома AntiqueWhite: %s", t1StateStr(z.states(z.n1, "П-С-58 VS AntiqueWhite", p21Antique)))
	z.ctxProps21("П-С-58 каналы камер 1 и 2", "hosts/Node1/DeviceIpint.1/VideoChannel.0", "hosts/Node1/DeviceIpint.2/VideoChannel.0")
	// Подготовка: у камер стенда нет привязок к серверным архивам (desired.json). Камера 1 → AliceBlue
	// (локальный) и AntiqueWhite (SMB) с постоянной записью; разрыв записи 30 с; привязки убираются в конце.
	cA := z.add(z.n1, "П-С-58 подготовка: камера 1 → AliceBlue, constant_recording", p21Alice, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": p21Cam1, "constant_recording": true})
	cB := z.add(z.n1, "П-С-58 подготовка: камера 1 → AntiqueWhite (SMB), constant_recording", p21Antique, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": p21Cam1, "constant_recording": true})
	defer func() {
		for _, c := range []string{cA, cB} {
			if c != "" {
				z.remove(z.n1, "уборка привязки "+c, [2]string{c, "ArchiveContext"})
			}
		}
	}()
	c2 := z.add(z.n1, "П-С-58 подготовка: камера 2 → AliceBlue, constant_recording", p21Alice, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": "hosts/Node1/DeviceIpint.2/SourceEndpoint.video:0:0", "constant_recording": true})
	if c2 != "" {
		defer z.remove(z.n1, "уборка привязки камеры 2", [2]string{c2, "ArchiveContext"})
	}
	tRec := time.Now()
	time.Sleep(60 * time.Second)
	if c2 != "" {
		z.change(z.n1, "П-С-58 разрыв: камера 2 constant_recording=false", c2, "ArchiveContext", map[string]any{"constant_recording": false})
		time.Sleep(30 * time.Second)
		z.change(z.n1, "П-С-58 разрыв окончен: камера 2 constant_recording=true", c2, "ArchiveContext", map[string]any{"constant_recording": true})
		time.Sleep(45 * time.Second)
	}
	z.say("П-С-58 запись начата %.0f с назад", time.Since(tRec).Seconds())

	aps := []string{p21Cam1, "hosts/Node1/DeviceIpint.2/SourceEndpoint.video:0:0", "hosts/Node1/DeviceIpint.5/SourceEndpoint.video:0:0", p21Cam6}
	srcs := z.bindings21(z.n1, "П-С-58 привязки Node1", aps...)
	keys := make([]string, 0, len(srcs))
	for k := range srcs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	now := time.Now()
	for _, src := range keys {
		label := "П-С-58 " + short21(srcs[src])
		z.hist21(z.n1, label+" 1 ч", src, ntpMs(now.Add(-time.Hour)), ntpMs(now), 50, archivepb.GetHistory2Request_SM_EXACT)
		z.hist21(z.n1, label+" 1 ч APPROX", src, ntpMs(now.Add(-time.Hour)), ntpMs(now), 50, archivepb.GetHistory2Request_SM_APPROXIMATE)
		z.hist21(z.n1, label+" 1 ч max=1", src, ntpMs(now.Add(-time.Hour)), ntpMs(now), 1, archivepb.GetHistory2Request_SM_EXACT)
		z.hist21(z.n1, label+" 40 сут", src, ntpMs(now.Add(-40*24*time.Hour)), ntpMs(now), 1000, archivepb.GetHistory2Request_SM_EXACT)
		z.calendar21(z.n1, label, src, now)
	}
	// Опорный источник: видео камеры 1 в AliceBlue.
	src := ""
	for _, k := range keys {
		if strings.HasPrefix(srcs[k], p21Alice) && strings.Contains(srcs[k], "video") {
			src = k
		}
	}
	if src == "" {
		z.say("П-С-58: источника камеры 1 в AliceBlue нет — дальше не проверяется")
		return
	}
	z.say("П-С-58 опорный источник %s", src)
	for _, gap := range []uint64{0, 1000, 60000} {
		c, cancel := z.n1.ctx()
		h, err := archivepb.NewArchiveServiceClient(z.n1.cc).GetHistory2(c, &archivepb.GetHistory2Request{AccessPoint: src,
			BeginTime: ntpMs(now.Add(-time.Hour)), EndTime: ntpMs(now), MaxCount: 50, MinGapMs: gap})
		cancel()
		var iv []string
		for _, x := range h.GetIntervals() {
			iv = append(iv, fmt.Sprintf("[%s … %s]", ntpAgo(now, x.GetBeginTime()), ntpAgo(now, x.GetEndTime())))
		}
		z.say("П-С-58 min_gap_ms=%d: %s result=%v %v", gap, errText(err), h.GetResult(), iv)
	}
	z.hist21(z.n2, "П-С-58 через Node2", src, ntpMs(now.Add(-time.Hour)), ntpMs(now), 50, archivepb.GetHistory2Request_SM_EXACT)
	z.calendar21(z.n2, "П-С-58 через Node2", src, now)
	z.hist21(z.n1, "П-С-58 обратные границы", src, ntpMs(now), ntpMs(now.Add(-time.Hour)), 50, archivepb.GetHistory2Request_SM_EXACT)
	z.hist21(z.n1, "П-С-58 begin=end", src, ntpMs(now), ntpMs(now), 50, archivepb.GetHistory2Request_SM_EXACT)
	z.hist21(z.n1, "П-С-58 окно внутри записи (−20…−10 с)", src, ntpMs(now.Add(-20*time.Second)), ntpMs(now.Add(-10*time.Second)), 50, archivepb.GetHistory2Request_SM_EXACT)
	z.hist21(z.n1, "П-С-58 будущее", src, ntpMs(now.Add(time.Hour)), ntpMs(now.Add(2*time.Hour)), 50, archivepb.GetHistory2Request_SM_EXACT)
	z.hist21(z.n1, "П-С-58 max=0", src, ntpMs(now.Add(-time.Hour)), ntpMs(now), 0, archivepb.GetHistory2Request_SM_EXACT)
	z.hist21(z.n1, "П-С-58 нет точки", strings.Replace(src, "AliceBlue", "NoSuchColor", 1), ntpMs(now.Add(-time.Hour)), ntpMs(now), 50, archivepb.GetHistory2Request_SM_EXACT)
	z.hist21(z.n1, "П-С-58 точка камеры вместо источника", p21Cam1, ntpMs(now.Add(-time.Hour)), ntpMs(now), 50, archivepb.GetHistory2Request_SM_EXACT)
	// Календарь: окно в пределах одних суток и с границей в полночь UTC.
	mid := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	for _, w := range [][2]time.Time{{now.Add(-time.Hour), now}, {mid, now}, {mid.Add(time.Millisecond), now}, {now.Add(-24 * time.Hour), now.Add(24 * time.Hour)}} {
		c, cancel := z.n1.ctx()
		r, err := archivepb.NewArchiveServiceClient(z.n1.cc).GetCalendar(c, &archivepb.GetCalendarRequest{AccessPoint: src, BeginTime: ntpMs(w[0]), EndTime: ntpMs(w[1])})
		cancel()
		var days []string
		for _, d := range r.GetDays() {
			days = append(days, time.UnixMilli(d-p21NTPDelta).UTC().Format(time.RFC3339Nano))
		}
		z.say("П-С-58 GetCalendar окно %s…%s: %s %v", w[0].UTC().Format(time.RFC3339Nano), w[1].UTC().Format(time.RFC3339Nano), errText(err), days)
	}
	counts := map[string]int{}
	for i := 0; i < 10; i++ {
		c, cancel := z.n1.ctx()
		h, err := archivepb.NewArchiveServiceClient(z.n1.cc).GetHistory2(c, &archivepb.GetHistory2Request{AccessPoint: src,
			BeginTime: ntpMs(time.Now().Add(-10 * time.Minute)), EndTime: ntpMs(time.Now()), MaxCount: 50, MinGapMs: 1000})
		cancel()
		counts[fmt.Sprintf("%s/%v/%d", errText(err), h.GetResult(), len(h.GetIntervals()))]++
	}
	z.say("П-С-58 10 запросов подряд за 10 мин (код/результат/интервалов): %v", counts)
	for _, s := range []string{src, "hosts/Node1/DeviceIpint.1/Sources/src.0"} {
		c, cancel := context.WithTimeout(ngp.WithToken(context.Background(), z.n1.tok()), 20*time.Second)
		t0 := time.Now()
		st, err := archivepb.NewArchiveServiceClient(z.n1.cc).GetHistoryStream(c, &archivepb.GetHistory2Request{AccessPoint: s,
			BeginTime: ntpMs(now.Add(-time.Hour)), EndTime: ntpMs(now), MaxCount: 1000, MinGapMs: 1000})
		chunks, total := 0, 0
		for err == nil {
			r, e := st.Recv()
			if errors.Is(e, io.EOF) {
				break
			}
			if e != nil {
				err = e
				break
			}
			chunks++
			total += len(r.GetIntervals())
		}
		cancel()
		z.say("П-С-58 GetHistoryStream %s 1 ч (%d мс): %s порций %d интервалов %d", s, time.Since(t0).Milliseconds(), errText(err), chunks, total)
	}
}

func (z *z1Probe) calendar21(n *m1Node, label, src string, now time.Time) {
	c, cancel := n.ctx()
	defer cancel()
	r, err := archivepb.NewArchiveServiceClient(n.cc).GetCalendar(c, &archivepb.GetCalendarRequest{AccessPoint: src,
		BeginTime: ntpMs(now.Add(-31 * 24 * time.Hour)), EndTime: ntpMs(now)})
	var days []string
	for _, d := range r.GetDays() {
		utc := time.UnixMilli(d - p21NTPDelta).UTC()
		days = append(days, fmt.Sprintf("%d=%s(остаток суток %d мс)", d, utc.Format(time.RFC3339), (d-p21NTPDelta)%p21DayMs))
	}
	z.say("%s: GetCalendar 31 сут: %s дней %d %v", label, errText(err), len(r.GetDays()), days)
}

// --- отметки ---

func (z *z1Probe) bm21Create(label, msg string, begin, end time.Time, prot bookmarkspb.EProtection) string {
	c, cancel := z.n1.ctx()
	defer cancel()
	t0 := time.Now()
	r, err := bookmarkspb.NewBookmarkServiceClient(z.n1.cc).CreateBookmark(c, &bookmarkspb.CreateBookmarkRequest{Bookmark: &bookmarkspb.Bookmark{
		Message:            msg,
		Range:              &primitivepb.TimeRangeTS{BeginTime: timestamppb.New(begin), EndTime: timestamppb.New(end)},
		Protection:         prot,
		CameraDescriptions: &bookmarkspb.CameraDescriptions{Descriptions: []*bookmarkspb.CameraDescription{{CameraAccessPoint: p21Cam1}}},
	}})
	z.say("%s: CreateBookmark (%d мс): %s %s", label, time.Since(t0).Milliseconds(), errText(err), z1JSON(r))
	return r.GetBookmark().GetId()
}

func (z *z1Probe) bm21List(n *m1Node, label string, from, to time.Time, size int32, msg string) []string {
	c, cancel := n.ctx()
	defer cancel()
	var ids []string
	token := ""
	for page := 1; page <= 20; page++ {
		r, err := bookmarkspb.NewBookmarkServiceClient(n.cc).ListBookmarks(c, &bookmarkspb.ListBookmarksRequest{
			Range:    &primitivepb.TimeRangeTS{BeginTime: timestamppb.New(from), EndTime: timestamppb.New(to)},
			PageSize: size, PageToken: token, Filter: &bookmarkspb.Filter{CameraAccessPoints: []string{p21Cam1}, Message: msg}})
		if err != nil {
			z.say("%s: ListBookmarks %s стр.%d: %s", label, n.name, page, errText(err))
			return ids
		}
		for _, b := range r.GetBookmarks() {
			ids = append(ids, b.GetId())
			z.say("%s: %s стр.%d id=%s msg=%q user=%q range=%s…%s protection=%v period=%v ts=%s created=%s", label, n.name, page,
				b.GetId(), b.GetMessage(), b.GetUserId(), b.GetRange().GetBeginTime().AsTime().Format(time.RFC3339Nano),
				b.GetRange().GetEndTime().AsTime().Format(time.RFC3339Nano), b.GetProtection(), b.GetStoragePeriod().AsDuration(),
				b.GetTimestamp().AsTime().Format(time.RFC3339Nano), b.GetCreationTime().AsTime().Format(time.RFC3339Nano))
		}
		token = r.GetNextPageToken()
		if token == "" {
			z.say("%s: %s страниц %d, отметок %d", label, n.name, page, len(ids))
			return ids
		}
	}
	return ids
}

func (z *z1Probe) phaseBm21(tag string) {
	now := time.Now()
	msg := "P21bm" + tag
	var created []string
	defer func() {
		for _, id := range created {
			c, cancel := z.n1.ctx()
			_, err := bookmarkspb.NewBookmarkServiceClient(z.n1.cc).DeleteBookmark(c, &bookmarkspb.DeleteBookmarkRequest{Id: id})
			cancel()
			z.say("уборка отметки %s: %s", id, errText(err))
		}
	}()
	keep := func(id string) {
		if id != "" {
			created = append(created, id)
		}
	}
	keep(z.bm21Create("П-С-60 отрезок A (PROTECTED)", msg+" A", now.Add(-90*time.Second), now.Add(-60*time.Second), bookmarkspb.EProtection_PROTECTED))
	z.bm21List(z.n1, "П-С-60 сразу после A", now.Add(-time.Hour), now.Add(time.Minute), 50, msg)
	z.bm21List(z.n2, "П-С-60 сразу после A через Node2", now.Add(-time.Hour), now.Add(time.Minute), 50, msg)
	keep(z.bm21Create("П-С-60 момент begin=end", msg+" M", now.Add(-50*time.Second), now.Add(-50*time.Second), bookmarkspb.EProtection_NOT_PROTECTED))
	keep(z.bm21Create("П-С-60 момент 1 мс", msg+" M1", now.Add(-50*time.Second), now.Add(-50*time.Second+time.Millisecond), bookmarkspb.EProtection_NOT_PROTECTED))
	keep(z.bm21Create("П-С-60 обратный", msg+" R", now.Add(-40*time.Second), now.Add(-45*time.Second), bookmarkspb.EProtection_NOT_PROTECTED))
	keep(z.bm21Create("П-С-60 отрезок B позже", msg+" B", now.Add(-30*time.Second), now.Add(-20*time.Second), bookmarkspb.EProtection_NOT_PROTECTED))
	keep(z.bm21Create("П-С-60 отрезок C раньше всех", msg+" C", now.Add(-10*time.Minute), now.Add(-9*time.Minute), bookmarkspb.EProtection_NOT_PROTECTED))
	for _, d := range []time.Duration{0, time.Second, 2 * time.Second, 7 * time.Second} {
		time.Sleep(d)
		z.bm21List(z.n1, "П-С-60 все, страница 50", now.Add(-time.Hour), now.Add(time.Minute), 50, msg)
	}
	z.bm21List(z.n2, "П-С-60 все через Node2", now.Add(-time.Hour), now.Add(time.Minute), 50, msg)
	z.bm21List(z.n1, "П-С-60 порядок, страница 1", now.Add(-time.Hour), now.Add(time.Minute), 1, msg)
	z.bm21List(z.n1, "П-С-60 окно без отметок", now.Add(-3*time.Hour), now.Add(-2*time.Hour), 50, msg)
	z.bm21List(z.n1, "П-С-60 окно пересекает только A", now.Add(-70*time.Second), now.Add(-65*time.Second), 50, msg)
	c, cancel := z.n1.ctx()
	_, err := bookmarkspb.NewBookmarkServiceClient(z.n1.cc).ListBookmarks(c, &bookmarkspb.ListBookmarksRequest{})
	cancel()
	z.say("П-С-60 ListBookmarks без range: %s", errText(err))
	time.Sleep(3 * time.Second)
}

// --- привязка и запись ---

func (z *z1Probe) ctxProps21(label string, uids ...string) {
	us, nf := z.tree(z.n1, label, uids, 0)
	for _, u := range us {
		var props []string
		for _, p := range u.GetProperties() {
			if strings.Contains(strings.ToLower(p.GetId()), "password") {
				continue
			}
			v, _ := z1PropStr(u, p.GetId())
			if len(v) > 120 {
				v = v[:120] + "…"
			}
			props = append(props, fmt.Sprintf("%s=%s", p.GetId(), v))
		}
		z.say("%s: %s [%s] %v", label, u.GetUid(), u.GetType(), props)
	}
	if len(nf) > 0 {
		z.say("%s: not_found %v", label, nf)
	}
}

func (z *z1Probe) phaseBind21(tag string) {
	dev := z.add(z.n1, "П-С-62 пробное устройство Virtual (enabled)", "hosts/Node1", "Node", "DeviceIpint",
		z1Virtual("P21 bind "+tag, map[string]any{"display_id": "P21B" + tag, "enabled": true}))
	if dev == "" {
		return
	}
	ap := dev + "/SourceEndpoint.video:0:0"
	ch := dev + "/VideoChannel.0"
	time.Sleep(5 * time.Second)
	z.bindings21(z.n1, "П-С-62 до привязки", ap)
	z.ctxProps21("П-С-62 канал до привязки", ch)

	cA := z.add(z.n1, "П-С-62 ArchiveContext AliceBlue (constant_recording, prerecord 5, day_depth 3)", p21Alice, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": ap, "constant_recording": true, "prerecord_sec": int32(5), "day_depth": int32(3)})
	time.Sleep(3 * time.Second)
	z.bindings21(z.n1, "П-С-62 после AliceBlue", ap)
	z.ctxProps21("П-С-62 контекст A и канал", cA, ch)

	cB := z.add(z.n1, "П-С-62 второй ArchiveContext AntiqueWhite (без постоянной записи)", p21Antique, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": ap, "constant_recording": false})
	time.Sleep(3 * time.Second)
	z.bindings21(z.n1, "П-С-62 после второго", ap)
	z.ctxProps21("П-С-62 контекст B и канал", cB, ch)
	z.add(z.n1, "П-С-62 повторная привязка к AliceBlue (ожидается отказ)", p21Alice, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": ap, "constant_recording": true})

	// Основной архив — свойство default_archive канала (../ngp.axxon/BL/NativeBL/IpintChangeUnit.cpp:337-339).
	z.change(z.n1, "П-С-62 default_archive=неверная точка (…/MultimediaStorage.0)", ch, "VideoChannel", map[string]any{"default_archive": p21Antique + "/MultimediaStorage.0"})
	time.Sleep(3 * time.Second)
	z.bindings21(z.n1, "П-С-62 после неверного default_archive", ap)
	z.change(z.n1, "П-С-62 default_archive=AntiqueWhite (точка архива)", ch, "VideoChannel", map[string]any{"default_archive": p21Antique + "/MultimediaStorage"})
	time.Sleep(3 * time.Second)
	z.bindings21(z.n1, "П-С-62 после default_archive=AntiqueWhite", ap)
	z.ctxProps21("П-С-62 канал после default_archive", ch)
	z.change(z.n1, "П-С-62 default_archive=AliceBlue", ch, "VideoChannel", map[string]any{"default_archive": p21Alice + "/MultimediaStorage"})
	time.Sleep(3 * time.Second)
	z.bindings21(z.n1, "П-С-62 после default_archive=AliceBlue", ap)

	// П-С-69: поля записи.
	z.change(z.n1, "П-С-69 контекст A: prerecord 7, day_depth 2", cA, "ArchiveContext", map[string]any{"prerecord_sec": int32(7), "day_depth": int32(2)})
	for _, fps := range []float64{-1, 0.05, 5, 0.3, 0} {
		z.change(z.n1, fmt.Sprintf("П-С-69 контекст A: specific_fps=%v", fps), cA, "ArchiveContext", map[string]any{"specific_fps": fps})
		z.ctxProps21(fmt.Sprintf("П-С-69 после specific_fps=%v", fps), cA)
	}
	for _, v := range []int32{-1, 0, 100000} {
		z.change(z.n1, fmt.Sprintf("П-С-69 границы prerecord_sec=%d", v), cA, "ArchiveContext", map[string]any{"prerecord_sec": v})
	}
	z.ctxProps21("П-С-69 хранилище AliceBlue (корневой day_depth)", p21Alice)
	z.change(z.n1, "П-С-62 контекст A: constant_recording=false (режим none?)", cA, "ArchiveContext", map[string]any{"constant_recording": false})
	time.Sleep(3 * time.Second)
	z.bindings21(z.n1, "П-С-62 после constant_recording=false", ap)
	z.ctxProps21("П-С-62 контекст A после false", cA)

	// Отвязка и откат.
	z.remove(z.n1, "П-С-62 удалить контекст B", [2]string{cB, "ArchiveContext"})
	time.Sleep(3 * time.Second)
	z.bindings21(z.n1, "П-С-62 после удаления B", ap)
	cB2 := z.add(z.n1, "П-С-62 откат: снова контекст AntiqueWhite", p21Antique, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": ap, "constant_recording": false})
	z.say("П-С-62 uid контекста B до и после отката: %q → %q (совпадают: %v)", cB, cB2, cB == cB2)
	z.bindings21(z.n1, "П-С-62 после отката", ap)
	z.remove(z.n1, "П-С-62 уборка контекстов", [2]string{cA, "ArchiveContext"}, [2]string{cB2, "ArchiveContext"})
	time.Sleep(2 * time.Second)
	z.bindings21(z.n1, "П-С-62 после удаления всех контекстов", ap)
	z.remove(z.n1, "П-С-62 уборка устройства", [2]string{dev, "DeviceIpint"})
}

// --- edge, дозапись, квота ---

func (z *z1Probe) backup21(n *m1Node, label, src string, iv [][2]time.Time, timeout time.Duration) string {
	req := &archivepb.MakeBackupRequest{AccessPoint: src}
	for _, x := range iv {
		req.Intervals = append(req.Intervals, &archivepb.BackupTimeInterval{BeginTime: uint64(ntpMs(x[0])), EndTime: uint64(ntpMs(x[1]))})
	}
	c, cancel := context.WithTimeout(ngp.WithToken(context.Background(), n.tok()), timeout)
	defer cancel()
	t0 := time.Now()
	r, err := archivepb.NewBackupSourceServiceClient(n.cc).MakeBackup(c, req)
	z.say("%s: MakeBackup %s (%d мс): %s task=%q worker=%q", label, n.name, time.Since(t0).Milliseconds(), errText(err), r.GetTaskId(), r.GetWorkerId())
	return r.GetTaskId()
}

func (z *z1Probe) backupState21(label, src string) {
	c, cancel := z.n1.ctx()
	defer cancel()
	cl := archivepb.NewBackupSourceServiceClient(z.n1.cc)
	in, err := cl.IsBackupInProgress(c, &archivepb.IsBackupInProgressRequest{AccessPoint: src})
	rp, err2 := cl.GetRestProgress(c, &archivepb.GetRestProgressRequest{AccessPoint: src, Time: uint64(ntpMs(time.Now()))})
	z.say("%s: IsBackupInProgress %s in=%v; GetRestProgress %s remaining=%d мс worker=%q", label, errText(err), in.GetInProgress(),
		errText(err2), rp.GetRemainingDuration(), rp.GetWorkerId())
}

func (z *z1Probe) phaseEdge21(tag string) {
	z.ctxProps21("П-С-71 камера 6: устройство и встроенное хранилище", p21Dev6, p21Dev6+"/EmbeddedStorage.0")
	before := z.bindings21(z.n1, "П-С-71 камера 6 до пробы", p21Cam6)
	us, _ := z.tree(z.n1, "П-С-71 EmbeddedStorage.0", []string{p21Dev6 + "/EmbeddedStorage.0"}, 0)
	esEnabled, esFound := false, false
	for _, u := range us {
		if v, ok := z1PropStr(u, "enabled"); ok {
			esFound, esEnabled = true, v == "true"
		}
	}
	z.say("П-С-71 встроенное хранилище найдено=%v enabled=%v; источников до пробы %d", esFound, esEnabled, len(before))
	if esFound && !esEnabled {
		z.change(z.n1, "П-С-71 включить встроенное хранилище", p21Dev6+"/EmbeddedStorage.0", "EmbeddedStorage", map[string]any{"enabled": true})
		defer z.change(z.n1, "уборка: встроенное хранилище enabled=false", p21Dev6+"/EmbeddedStorage.0", "EmbeddedStorage", map[string]any{"enabled": false})
		time.Sleep(5 * time.Second)
	}
	var embedded string
	for _, cam := range z.cams(z.n1, "П-С-71 архив встроенного хранилища", p21Cam6) {
		for _, b := range cam.GetArchiveBindings() {
			if b.GetArchive().GetIsEmbedded() {
				embedded = b.GetArchive().GetAccessPoint()
			}
		}
	}
	if embedded == "" {
		embedded = p21Dev6 + "/MultimediaStorage.0"
		z.say("П-С-71 привязки к встроенному архиву нет; беру %s", embedded)
	}
	z.ctxProps21("П-С-71 хранилище AliceBlue: тип и корневые свойства", p21Alice)

	// 1. Живой контекст, затем Replication: что станет с живым контекстом (Н-124, 12.2).
	live := z.add(z.n1, "П-С-71 живой ArchiveContext камеры 6 в AliceBlue", p21Alice, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": p21Cam6, "constant_recording": true})
	time.Sleep(3 * time.Second)
	z.bindings21(z.n1, "П-С-71 после живого контекста", p21Cam6)
	repl := z.add(z.n1, "П-С-71 Replication on-demand из встроенного архива в AliceBlue", p21Alice, "MultimediaStorage", "Replication",
		map[string]any{"camera_ref": p21Cam6, "replication_archive": embedded, "constant_replication": false})
	time.Sleep(5 * time.Second)
	srcs := z.bindings21(z.n1, "П-С-71 после Replication", p21Cam6)
	z.ctxProps21("П-С-71 живой контекст и Replication после добавления", live, repl)
	z.add(z.n1, "П-С-71 вторая Replication той же камеры (ожидается отказ)", p21Alice, "MultimediaStorage", "Replication",
		map[string]any{"camera_ref": p21Cam6, "replication_archive": embedded, "constant_replication": false})
	for _, fps := range []float64{-1, 0.05, 0.004, 0.3, 0} {
		z.change(z.n1, fmt.Sprintf("П-С-71 Replication specific_fps=%v", fps), repl, "Replication", map[string]any{"specific_fps": fps})
		z.ctxProps21(fmt.Sprintf("П-С-71 Replication после specific_fps=%v", fps), repl)
	}

	// 2. Точки BackupSource и дозапись (П-С-61, П-С-72).
	// Точка BackupSource — сам источник реплики (у него заполнен origin_storage_source):
	// ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:3334-3343, AddBackupSource(s.AccessPoint, s.Reserve, …).
	var backup []string
	for _, cam := range z.cams(z.n1, "П-С-61 источники реплики", p21Cam6) {
		for _, b := range cam.GetArchiveBindings() {
			for _, src := range b.GetSources() {
				if src.GetOriginStorageSource() != "" && strings.Contains(src.GetMediaSource(), "video") {
					backup = append(backup, src.GetAccessPoint())
				}
			}
		}
	}
	_ = srcs
	z.say("П-С-61 точки BackupSource: %v", backup)
	if len(backup) == 0 {
		z.say("П-С-61: точки BackupSource не найдены — дозапись не проверена")
	} else {
		src := backup[0]
		now := time.Now()
		z.hist21(z.n1, "П-С-61 история встроенного источника до заказа", src, ntpMs(now.Add(-time.Hour)), ntpMs(now), 50, archivepb.GetHistory2Request_SM_EXACT)
		for s := range srcs {
			if strings.HasPrefix(s, p21Dev6) && !strings.Contains(s, "Backup") {
				z.hist21(z.n1, "П-С-61 история встроенного архива "+s, s, ntpMs(now.Add(-time.Hour)), ntpMs(now), 50, archivepb.GetHistory2Request_SM_EXACT)
			}
		}
		z.backupState21("П-С-61 до заказа", src)
		t1 := z.backup21(z.n1, "П-С-61 10 мин", src, [][2]time.Time{{now.Add(-10 * time.Minute), now}}, 60*time.Second)
		z.backupState21("П-С-61 сразу после заказа", src)
		z.backup21(z.n1, "П-С-72 пустой интервал", src, [][2]time.Time{{now, now}}, 60*time.Second)
		z.backup21(z.n1, "П-С-72 обратный интервал", src, [][2]time.Time{{now.Add(-5 * time.Minute), now.Add(-6 * time.Minute)}}, 60*time.Second)
		z.backup21(z.n1, "П-С-72 без интервалов", src, nil, 60*time.Second)
		z.backup21(z.n1, "П-С-72 три интервала одним вызовом", src, [][2]time.Time{{now.Add(-30 * time.Minute), now.Add(-29 * time.Minute)},
			{now.Add(-20 * time.Minute), now.Add(-19 * time.Minute)}, {now.Add(-40 * time.Hour), now.Add(-39 * time.Hour)}}, 60*time.Second)
		z.backup21(z.n1, "П-С-72 потерянный ответ (срок 1 мс)", src, [][2]time.Time{{now.Add(-3 * time.Minute), now.Add(-2 * time.Minute)}}, time.Millisecond)
		z.backupState21("П-С-72 после потерянного ответа", src)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				z.backup21(z.n1, fmt.Sprintf("П-С-72 одновременно #%d", i), src, [][2]time.Time{{now.Add(-8 * time.Minute), now.Add(-7 * time.Minute)}}, 60*time.Second)
			}(i)
		}
		wg.Wait()
		z.backup21(z.n2, "П-С-72 через Node2", src, [][2]time.Time{{now.Add(-12 * time.Minute), now.Add(-11 * time.Minute)}}, 60*time.Second)
		z.backup21(z.n1, "П-С-61 на обычном StorageSource камеры 1", p21Alice+"/MultimediaStorage.0", [][2]time.Time{{now.Add(-time.Minute), now}}, 60*time.Second)
		for s, desc := range z.bindings21(z.n1, "П-С-61 источники камеры 1", p21Cam1) {
			if strings.HasPrefix(desc, p21Alice) {
				z.backup21(z.n1, "П-С-61 на StorageSource "+s, s, [][2]time.Time{{now.Add(-time.Minute), now}}, 60*time.Second)
				break
			}
		}
		if t1 != "" {
			c, cancel := z.n1.ctx()
			_, err := archivepb.NewBackupSourceServiceClient(z.n1.cc).CancelBackup(c, &archivepb.CancelBackupRequest{AccessPoint: src, TaskId: t1})
			cancel()
			z.say("П-С-61 CancelBackup %s: %s", t1, errText(err))
			c, cancel = z.n1.ctx()
			_, err = archivepb.NewBackupSourceServiceClient(z.n1.cc).CancelBackup(c, &archivepb.CancelBackupRequest{AccessPoint: src, TaskId: t1})
			cancel()
			z.say("П-С-61 повторный CancelBackup %s: %s", t1, errText(err))
		}
		c, cancel := z.n1.ctx()
		_, err := archivepb.NewBackupSourceServiceClient(z.n1.cc).CancelBackup(c, &archivepb.CancelBackupRequest{AccessPoint: src, TaskId: "00000000-0000-0000-0000-000000000000"})
		cancel()
		z.say("П-С-61 CancelBackup несуществующей задачи: %s", errText(err))
		// BundleBackup: поток отчётов до 20 с.
		bc, bcancel := z.n1.ctx()
		bctx, bstop := context.WithTimeout(bc, 20*time.Second)
		t0 := time.Now()
		bs, err := archivepb.NewBackupSourceServiceClient(z.n1.cc).BundleBackup(bctx, &archivepb.BundleBackupRequest{AccessPoints: []string{src},
			Intervals: []*archivepb.BackupTimeInterval{{BeginTime: uint64(ntpMs(now.Add(-4 * time.Minute))), EndTime: uint64(ntpMs(now.Add(-3 * time.Minute)))}}, ReportTimeoutSec: 2})
		for err == nil {
			r, e := bs.Recv()
			if e != nil {
				if !errors.Is(e, io.EOF) {
					err = e
				}
				break
			}
			z.say("П-С-61 BundleBackup +%.1f с: remainder=%d мс status=%v", time.Since(t0).Seconds(), r.GetRemainderMs(), r.GetStatus())
		}
		z.say("П-С-61 BundleBackup конец (%.1f с): %s", time.Since(t0).Seconds(), errText(err))
		bstop()
		bcancel()
		bc, bcancel = z.n1.ctx()
		_, err = archivepb.NewBackupSourceServiceClient(z.n1.cc).BundleBackup(bc, &archivepb.BundleBackupRequest{})
		bcancel()
		z.say("П-С-61 BundleBackup без точек: %s", errText(err))
		for i := 0; i < 4; i++ {
			time.Sleep(10 * time.Second)
			z.backupState21(fmt.Sprintf("П-С-61 +%d с", 10*(i+1)), src)
		}
		now2 := time.Now()
		z.hist21(z.n1, "П-С-61 история источника реплики после заказа", src, ntpMs(now2.Add(-time.Hour)), ntpMs(now2), 50, archivepb.GetHistory2Request_SM_EXACT)
	}

	// 3. Удаление Replication: вернётся ли живой контекст (Н-124, 12.2).
	if repl != "" {
		z.remove(z.n1, "П-С-71 удалить Replication (mode=off)", [2]string{repl, "Replication"})
		time.Sleep(3 * time.Second)
		z.bindings21(z.n1, "П-С-71 после удаления Replication", p21Cam6)
		z.ctxProps21("П-С-71 живой контекст после удаления Replication", live)
	}
	// 4. Обратный порядок: Replication, затем живой контекст — удалит ли он репликацию (12.2).
	repl2 := z.add(z.n1, "П-С-71 снова Replication", p21Alice, "MultimediaStorage", "Replication",
		map[string]any{"camera_ref": p21Cam6, "replication_archive": embedded, "constant_replication": false})
	live2 := z.add(z.n1, "П-С-71 живой контекст при существующей Replication", p21Alice, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": p21Cam6, "constant_recording": true})
	time.Sleep(3 * time.Second)
	z.bindings21(z.n1, "П-С-71 после живого контекста поверх Replication", p21Cam6)
	z.ctxProps21("П-С-71 Replication и живой контекст", repl2, live2)
	// Уборка: всё, что осталось у камеры 6 в AliceBlue.
	for i, uid := range []string{repl, repl2} {
		if uid != "" && !(i == 1 && repl2 == repl) {
			z.remove(z.n1, "уборка Replication "+uid, [2]string{uid, "Replication"})
		}
	}
	for _, uid := range []string{live, live2} {
		if uid != "" {
			z.remove(z.n1, "уборка ArchiveContext "+uid, [2]string{uid, "ArchiveContext"})
		}
	}
	time.Sleep(3 * time.Second)
	z.bindings21(z.n1, "П-С-71 камера 6 после уборки", p21Cam6)
	_ = tag
}

// phaseRec21 — подготовка для -p21dev export: rec21 привязывает камеры 1 и 2 к AliceBlue с постоянной
// записью и НЕ убирает привязки; rec21off удаляет привязки этих камер к AliceBlue.
func (z *z1Probe) phaseRec21(on bool) {
	cams := []string{p21Cam1, "hosts/Node1/DeviceIpint.2/SourceEndpoint.video:0:0"}
	if on {
		for _, cam := range cams {
			z.add(z.n1, "rec21: "+cam+" → AliceBlue", p21Alice, "MultimediaStorage", "ArchiveContext",
				map[string]any{"camera_ref": cam, "constant_recording": true})
		}
		return
	}
	us, _ := z.tree(z.n1, "rec21off: дети AliceBlue", []string{p21Alice}, 0)
	for _, u := range us {
		for _, ch := range u.GetUnits() {
			if ch.GetType() != "ArchiveContext" {
				continue
			}
			ref, _ := z1PropStr(ch, "camera_ref")
			for _, cam := range cams {
				if ref == cam {
					z.remove(z.n1, "rec21off: удалить "+ch.GetUid(), [2]string{ch.GetUid(), "ArchiveContext"})
				}
			}
		}
	}
}
