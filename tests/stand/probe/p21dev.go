package main

// Проба этапа 2.1: П-С-63 (PTZ), П-С-64 (POS), П-С-65…67 (выгрузки).
// ЗАПИСЬ. PTZ захватывает и освобождает сессии, двигает TestDevice, создаёт один свободный пресет,
// переименовывает и удаляет его; при обрыве удаление повторяется через defer. Выгрузки создают
// временные сессии и файлы на узле; каждая сессия уничтожается через DestroySession в defer,
// скачанные байты на диск не пишутся. Проба не создаёт и не удаляет устройства и хранилища,
// не меняет права, роли, учётки и лицензию. Пароли и токены не печатаются.

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"time"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	mmexportpb "configurator-backend/gen/ngp/axxonsoft/bl/mmexport"
	primitivepb "configurator-backend/gen/ngp/axxonsoft/bl/primitive"
	ptzpb "configurator-backend/gen/ngp/axxonsoft/bl/ptz"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/internal/ngp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
)

const (
	p21PTZDevice     = "hosts/Node1/DeviceIpint.6"
	p21ExportCamera1 = "hosts/Node1/DeviceIpint.1/SourceEndpoint.video:0:0"
	p21ExportCamera2 = "hosts/Node1/DeviceIpint.2/SourceEndpoint.video:0:0"
	p21ExportArchive = "hosts/Node1/MultimediaStorage.AliceBlue/MultimediaStorage.0"
	p21ExportRoot    = "hosts/Node1/MultimediaStorage.AliceBlue"
)

var p21Phases = []string{"ptz", "pos", "export", "exportnodes", "exportrights"}

type p21Probe struct {
	n1 *r2Node
}

func p21PhaseSet(s string) map[string]bool {
	want := map[string]bool{}
	for _, ph := range strings.Split(s, ",") {
		if ph = strings.TrimSpace(ph); ph != "" {
			want[ph] = true
		}
	}
	if len(want) == 0 {
		for _, ph := range p21Phases {
			want[ph] = true
		}
	}
	return want
}

func probeP21Dev(nodes, creds map[string]string, phases string) {
	want := p21PhaseSet(phases)
	known := map[string]bool{}
	for _, ph := range p21Phases {
		known[ph] = true
	}
	known["presetpos"] = true // П-С-78: только по имени, в «все фазы» не входит
	known["motion"] = true    // П-С-79: только по имени, создаёт и удаляет камеры
	for ph := range want {
		if !known[ph] {
			fmt.Printf("неизвестная фаза %q пропущена\n", ph)
		}
	}
	p := &p21Probe{n1: r2Dial(nodes, creds, "Node1")}
	defer p.n1.close()
	fmt.Printf("== -p21dev %s; фазы %v\n", time.Now().Format(time.RFC3339), keys(want))
	if want["ptz"] {
		p.ptz()
	}
	if want["presetpos"] {
		p.presetPosition()
	}
	if want["motion"] {
		p.motion()
	}
	if want["pos"] {
		p.pos()
	}
	if want["export"] {
		p.export()
	}
	if want["exportnodes"] {
		p.exportNodes(nodes, creds)
	}
	if want["exportrights"] {
		p.exportRights()
	}
}

func (p *p21Probe) ctx(who string) context.Context {
	token := p.n1.admin
	if who == "u1" {
		token = p.n1.u1
	}
	return ngp.WithToken(context.Background(), token)
}

func p21Call[T proto.Message](ctx context.Context, label string, req proto.Message, fn func(context.Context) (T, error)) (T, error) {
	fmt.Printf("\n%s\n  запрос: %s\n", label, z1JSON(req))
	c, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	t0 := time.Now()
	resp, err := fn(c)
	took := time.Since(t0).Round(time.Millisecond)
	if err != nil {
		fmt.Printf("  ошибка %s (%v)\n", r1Err(err), took)
		var zero T
		return zero, err
	}
	fmt.Printf("  ответ (%v): %s\n", took, z1JSON(resp))
	return resp, nil
}

// --- П-С-63: PTZ ---

func (p *p21Probe) ptz() {
	fmt.Println("\n=== ptz: П-С-63")
	p.printSecurity("admin")
	if p.n1.u1 == "" {
		fmt.Println("u1 не вошёл: приоритеты второго пользователя не проверяются")
	} else {
		p.printSecurity("u1")
	}
	client := ptzpb.NewTelemetryServiceClient(p.n1.cc)
	ap := p.ptzTelemetryAP()
	if ap == "" {
		fmt.Println("точка Telemetry не найдена, команды PTZ не выполняются")
		return
	}
	fmt.Printf("точка управления PTZ: %s (uid %s, enabled=%v)\n", ap, p21TelemetryUID, p21TelemetryEnabled)
	if p21TelemetryUID != "" && !p21TelemetryEnabled {
		p.telemetryEnabled(true)
		defer p.telemetryEnabled(false)
		time.Sleep(5 * time.Second)
	}
	for _, normalized := range []bool{false, true} {
		label := "GetPositionInformation"
		if normalized {
			label = "GetPositionInformationNormalized"
		}
		req := &ptzpb.GetPositionInformationRequest{AccessPoint: ap}
		if normalized {
			_, _ = p21Call(p.ctx("admin"), label, req, func(c context.Context) (*ptzpb.GetPositionInformationNormalizedResponse, error) {
				return client.GetPositionInformationNormalized(c, req)
			})
		} else {
			_, _ = p21Call(p.ctx("admin"), label, req, func(c context.Context) (*ptzpb.GetPositionInformationResponse, error) {
				return client.GetPositionInformation(c, req)
			})
		}
	}
	fmt.Println("описания возможностей отдельным RPC нет: TelemetryHelper содержит только Capabilities и Limits")

	initial := p.ptzPresets(client, ap, "GetPresetsInfo до изменений")
	position := p21FreePreset(initial)
	if position == 0 {
		fmt.Println("свободный номер пресета 1…99 не найден, запись пресетов пропущена")
	} else {
		fmt.Printf("пробный пресет: position=%d\n", position)
	}
	presetWritten := false
	if position != 0 {
		defer func() {
			if !presetWritten {
				return
			}
			fmt.Println("уборка пресета через defer")
			resp := p.ptzAcquire(client, ap, "admin", "AcquireSessionId для уборки пресета")
			if resp.GetSessionId() == 0 {
				return
			}
			_, _ = p21Call(p.ctx("admin"), "RemovePreset при уборке", &ptzpb.RemovePresetRequest{AccessPoint: ap, SessionId: resp.GetSessionId(), Position: position}, func(c context.Context) (*emptypb.Empty, error) {
				return client.RemovePreset(c, &ptzpb.RemovePresetRequest{AccessPoint: ap, SessionId: resp.GetSessionId(), Position: position})
			})
			p.ptzRelease(client, ap, "admin", resp.GetSessionId())
		}()
	}

	var adminSession int32
	defer func() { p.ptzRelease(client, ap, "admin", adminSession) }()
	adminResp := p.ptzAcquire(client, ap, "admin", "AcquireSessionId admin: приоритет вычисляется из ролей")
	adminSession = adminResp.GetSessionId()
	if p.n1.u1 != "" {
		fmt.Println("AcquireSessionRequest не принимает приоритет; меньший, равный и больший приоритеты без смены ролей воспроизвести нельзя")
		var u1Session int32
		defer func() { p.ptzRelease(client, ap, "u1", u1Session) }()
		for _, relation := range []string{"меньший", "равный", "больший"} {
			label := fmt.Sprintf("AcquireSessionId u1: сценарий %q, фактический приоритет прежний", relation)
			u1Resp := p.ptzAcquire(client, ap, "u1", label)
			u1Session = u1Resp.GetSessionId()
			p.ptzKeepAlive(client, ap, "admin", adminSession, "ответ прежнего держателя admin после AcquireSessionId u1")
		}
	}
	adminResp = p.ptzAcquire(client, ap, "admin", "AcquireSessionId admin перед движением")
	adminSession = adminResp.GetSessionId()

	p.ptzMove(client, ap, 0, 0.2, 0, "Move без сессии")
	p.ptzMove(client, ap, 0, 0, 0, "остановка без сессии")
	noSession := &ptzpb.SessionRequest{AccessPoint: ap, SessionId: 0}
	_, _ = p21Call(p.ctx("admin"), "KeepAlive без сессии", noSession, func(c context.Context) (*ptzpb.KeepAliveResponse, error) {
		return client.KeepAlive(c, noSession)
	})
	_, _ = p21Call(p.ctx("admin"), "ReleaseSessionId без сессии", noSession, func(c context.Context) (*emptypb.Empty, error) {
		return client.ReleaseSessionId(c, noSession)
	})
	p.ptzMove(client, ap, adminSession, 0.2, 0, "Move continuous с сессией admin")
	p.ptzMove(client, ap, adminSession, 0, 0, "остановка continuous с сессией admin")

	p.ptzMove(client, ap, adminSession, 0.2, 0, "Move перед проверкой 10-секундного срока")
	fmt.Println("ожидание 12 с без KeepAlive")
	time.Sleep(12 * time.Second)
	p.ptzMove(client, ap, adminSession, 0.1, 0, "Move старой сессией после 12 с")
	p.ptzKeepAlive(client, ap, "admin", adminSession, "KeepAlive старой сессии после 12 с")
	p.ptzMove(client, ap, adminSession, 0, 0, "остановка после проверки истечения")
	adminResp = p.ptzAcquire(client, ap, "admin", "AcquireSessionId admin перед циклом KeepAlive")
	adminSession = adminResp.GetSessionId()
	for i := 1; i <= 3; i++ {
		time.Sleep(5 * time.Second)
		p.ptzKeepAlive(client, ap, "admin", adminSession, fmt.Sprintf("KeepAlive %d/3 через %d с", i, i*5))
	}
	p.ptzMove(client, ap, adminSession, 0.1, 0, "Move после 15 с с KeepAlive")
	p.ptzMove(client, ap, adminSession, 0, 0, "остановка после цикла KeepAlive")

	if position == 0 {
		return
	}
	p.ptzSetPreset(client, ap, 0, position, "P21 без сессии", &presetWritten)
	p.ptzGoPreset(client, ap, 0, position, "GoPreset без сессии")
	p.ptzRemovePreset(client, ap, 0, position, "RemovePreset без сессии", nil)
	adminResp = p.ptzAcquire(client, ap, "admin", "AcquireSessionId admin перед пресетами")
	adminSession = adminResp.GetSessionId()
	p.ptzSetPreset(client, ap, adminSession, position, "P21 исходный", &presetWritten)
	info := p.ptzPresets(client, ap, "GetPresetsInfo после SetPreset2")
	preset := &ptzpb.Preset{Label: "P21 переименованный", SavedOnDevice: true}
	for _, item := range info.GetPresetInfo() {
		if item.GetPosition() == position {
			preset.SavedOnDevice = item.GetSavedOnDevice()
			preset.AbsolutePan = item.GetAbsolutePan()
			preset.AbsoluteTilt = item.GetAbsoluteTilt()
			preset.AbsoluteZoom = item.GetAbsoluteZoom()
		}
	}
	configureReq := &ptzpb.ConfigurePresetRequest{AccessPoint: ap, Position: position, Preset: preset}
	_, _ = p21Call(p.ctx("admin"), "ConfigurePreset (session_id в запросе отсутствует)", configureReq, func(c context.Context) (*emptypb.Empty, error) {
		return client.ConfigurePreset(c, configureReq)
	})
	p.ptzPresets(client, ap, "GetPresetsInfo после ConfigurePreset")
	p.ptzGoPreset(client, ap, adminSession, position, "GoPreset с сессией admin")
	p.ptzRemovePreset(client, ap, adminSession, position, "RemovePreset с сессией admin", &presetWritten)
	p.ptzPresets(client, ap, "GetPresetsInfo после RemovePreset")
}

func (p *p21Probe) ptzTelemetryAP() string {
	// Telemetry и IO — дети VideoChannel.0, а не устройства (docs/dev-notes/работа/stand_relay_z1.out.txt:100);
	// ListUnits с VM_WITH_SUB_UNITS отдаёт один уровень, поэтому читаем канал отдельно.
	req := &configpb.ListUnitsRequest{UnitUids: []string{p21PTZDevice + "/VideoChannel.0"},
		DisplayMode: int32(configpb.EUnitDisplayMode_VM_WITH_SUB_UNITS | configpb.EUnitDisplayMode_VM_WITH_PROPERTIES)}
	client := configpb.NewConfigurationServiceClient(p.n1.cc)
	resp, err := p21Call(p.ctx("admin"), "ListUnits дерева PTZ-устройства", req, func(c context.Context) (*configpb.ListUnitsResponse, error) {
		return client.ListUnits(c, req)
	})
	if err != nil {
		return ""
	}
	var points []string
	var walk func([]*configpb.UnitDescriptor)
	walk = func(units []*configpb.UnitDescriptor) {
		for _, u := range units {
			if u.GetType() != "VideoChannel" {
				enabled := ""
				for _, pr := range u.GetProperties() {
					if pr.GetId() == "enabled" {
						enabled = fmt.Sprint(pr.GetValueBool())
					}
				}
				fmt.Printf("  ребёнок канала: uid=%s type=%s access_point=%s enabled=%s\n", u.GetUid(), u.GetType(), u.GetAccessPoint(), enabled)
				if strings.HasPrefix(u.GetType(), "Telemetry") {
					p21TelemetryUID, p21TelemetryEnabled = u.GetUid(), enabled == "true"
				}
			}
			if strings.HasPrefix(u.GetType(), "Telemetry") && u.GetAccessPoint() != "" {
				points = append(points, u.GetAccessPoint())
			}
			walk(u.GetUnits())
		}
	}
	walk(resp.GetUnits())
	if len(points) > 1 {
		fmt.Printf("найдено точек Telemetry: %d, используется первая\n", len(points))
	}
	if len(points) == 0 {
		return ""
	}
	return points[0]
}

func p21FreePreset(resp *ptzpb.PresetCollectionResponse) int32 {
	used := map[int32]bool{}
	for _, p := range resp.GetPresetInfo() {
		used[p.GetPosition()] = true
	}
	for i := int32(90); i <= 99; i++ {
		if !used[i] {
			return i
		}
	}
	for i := int32(1); i < 90; i++ {
		if !used[i] {
			return i
		}
	}
	return 0
}

func (p *p21Probe) ptzAcquire(client ptzpb.TelemetryServiceClient, ap, who, label string) *ptzpb.AcquireSessionResponse {
	req := &ptzpb.AcquireSessionRequest{AccessPoint: ap, HostName: p.n1.name}
	resp, _ := p21Call(p.ctx(who), label, req, func(c context.Context) (*ptzpb.AcquireSessionResponse, error) {
		return client.AcquireSessionId(c, req)
	})
	return resp
}

func (p *p21Probe) ptzRelease(client ptzpb.TelemetryServiceClient, ap, who string, session int32) {
	if session == 0 || (who == "u1" && p.n1.u1 == "") {
		return
	}
	req := &ptzpb.SessionRequest{AccessPoint: ap, SessionId: session}
	_, _ = p21Call(p.ctx(who), fmt.Sprintf("ReleaseSessionId %s", who), req, func(c context.Context) (*emptypb.Empty, error) {
		return client.ReleaseSessionId(c, req)
	})
}

func (p *p21Probe) ptzKeepAlive(client ptzpb.TelemetryServiceClient, ap, who string, session int32, label string) {
	if session == 0 {
		fmt.Printf("%s: session_id=0, вызов пропущен\n", label)
		return
	}
	req := &ptzpb.SessionRequest{AccessPoint: ap, SessionId: session}
	_, _ = p21Call(p.ctx(who), label, req, func(c context.Context) (*ptzpb.KeepAliveResponse, error) {
		return client.KeepAlive(c, req)
	})
}

func (p *p21Probe) ptzMove(client ptzpb.TelemetryServiceClient, ap string, session int32, pan, tilt float64, label string) {
	req := &ptzpb.MoveRequest{AccessPoint: ap, SessionId: session, Mode: &ptzpb.Capabilities{IsContinuous: true}, ValPan: pan, ValTilt: tilt}
	_, _ = p21Call(p.ctx("admin"), label, req, func(c context.Context) (*emptypb.Empty, error) {
		return client.Move(c, req)
	})
}

func (p *p21Probe) ptzPresets(client ptzpb.TelemetryServiceClient, ap, label string) *ptzpb.PresetCollectionResponse {
	req := &ptzpb.GetPresetsInfoRequest{AccessPoint: ap}
	resp, _ := p21Call(p.ctx("admin"), label, req, func(c context.Context) (*ptzpb.PresetCollectionResponse, error) {
		return client.GetPresetsInfo(c, req)
	})
	return resp
}

func (p *p21Probe) ptzSetPreset(client ptzpb.TelemetryServiceClient, ap string, session int32, position int32, label string, written *bool) {
	req := &ptzpb.SetPresetRequest{AccessPoint: ap, SessionId: session, Position: position, Label: label}
	resp, err := p21Call(p.ctx("admin"), "SetPreset2 "+label, req, func(c context.Context) (*ptzpb.SetPresetResponse, error) {
		return client.SetPreset2(c, req)
	})
	if err == nil && resp.GetErrorCode() == ptzpb.EErrorCode_NotError && written != nil {
		*written = true
	}
}

func (p *p21Probe) ptzGoPreset(client ptzpb.TelemetryServiceClient, ap string, session int32, position int32, label string) {
	req := &ptzpb.GoPresetRequest{AccessPoint: ap, SessionId: session, Position: position, Speed: 0.5}
	_, _ = p21Call(p.ctx("admin"), label, req, func(c context.Context) (*emptypb.Empty, error) {
		return client.GoPreset(c, req)
	})
}

func (p *p21Probe) ptzRemovePreset(client ptzpb.TelemetryServiceClient, ap string, session int32, position int32, label string, written *bool) {
	req := &ptzpb.RemovePresetRequest{AccessPoint: ap, SessionId: session, Position: position}
	_, err := p21Call(p.ctx("admin"), label, req, func(c context.Context) (*emptypb.Empty, error) {
		return client.RemovePreset(c, req)
	})
	if err == nil && written != nil {
		*written = false
	}
}

// --- П-С-64: POS ---

func (p *p21Probe) pos() {
	fmt.Println("\n=== pos: П-С-64")
	p.posRead("весь домен", nil, nil)
	filters := &eventspb.SearchTextFilterArray{Filters: []*eventspb.SearchTextFilter{{Subjects: []string{p21PTZDevice}}}}
	p.posRead("устройство "+p21PTZDevice, filters, []*eventspb.NodeDescription{{NodeName: "Node1"}})
}

func (p *p21Probe) posRead(label string, filters *eventspb.SearchTextFilterArray, nodes []*eventspb.NodeDescription) {
	now := time.Now().UTC()
	req := &eventspb.ReadTextEventsRequest{
		Range:   &primitivepb.TimeRange{BeginTime: p21ExportTimestamp(now.Add(-7 * 24 * time.Hour)), EndTime: p21ExportTimestamp(now)},
		Filters: filters, Limit: 200, Descending: false, NodeDescriptions: nodes,
	}
	client := eventspb.NewEventHistoryServiceClient(p.n1.cc)
	var first, last *eventspb.TextEvent
	var previous time.Time
	events, tuples, pages, inversions, badTimes := 0, 0, 0, 0, 0
	seenOffsets := map[uint64]bool{}
	for {
		fmt.Printf("\nReadTextEvents %s\n  запрос: %s\n", label, z1JSON(req))
		c, cancel := context.WithTimeout(p.ctx("admin"), 60*time.Second)
		t0 := time.Now()
		stream, err := client.ReadTextEvents(c, req)
		if err != nil {
			cancel()
			fmt.Printf("  ошибка %s (%v)\n", r1Err(err), time.Since(t0).Round(time.Millisecond))
			break
		}
		var next *uint64
		for {
			resp, recvErr := stream.Recv()
			if recvErr == io.EOF {
				break
			}
			if recvErr != nil {
				err = recvErr
				break
			}
			pages++
			next = nil
			fmt.Printf("  страница %d (%v): events=%d unreachable=%v next_offset=%v\n", pages, time.Since(t0).Round(time.Millisecond), len(resp.GetItems()), resp.GetUnreachableSubjects(), resp.GetNextOffset())
			if len(resp.GetItems()) == 0 {
				fmt.Printf("  пустой ответ: %s\n", z1JSON(resp))
			}
			for _, event := range resp.GetItems() {
				if first == nil {
					first = event
				}
				last = event
				events++
				tuples += len(event.GetData())
				at, parseErr := p21EventTime(event.GetTimestamp())
				if parseErr != nil {
					badTimes++
				} else if !previous.IsZero() && at.Before(previous) {
					inversions++
				}
				if parseErr == nil {
					previous = at
				}
			}
			if resp.GetNextOffset() != nil {
				v := resp.GetNextOffset().GetValue()
				next = &v
			}
		}
		cancel()
		if err != nil {
			fmt.Printf("  ошибка потока %s (%v)\n", r1Err(err), time.Since(t0).Round(time.Millisecond))
			break
		}
		if next == nil {
			break
		}
		if seenOffsets[*next] {
			fmt.Printf("  повторный next_offset=%d, чтение остановлено\n", *next)
			break
		}
		seenOffsets[*next] = true
		req.Offset = *next
	}
	fmt.Printf("ИТОГ POS %s: events=%d tuples=%d pages=%d inversions=%d bad_timestamps=%d\n", label, events, tuples, pages, inversions, badTimes)
	if events == 0 {
		fmt.Println("  строк кассы нет (пустой ответ — результат пробы)")
		return
	}
	fmt.Printf("  первое событие: %s\n  последнее событие: %s\n", z1JSON(first), z1JSON(last))
}

func p21EventTime(s string) (time.Time, error) {
	for _, layout := range []string{"20060102T150405.999999999", "20060102T150405", time.RFC3339Nano} {
		if at, err := time.Parse(layout, s); err == nil {
			return at, nil
		}
	}
	return time.Time{}, fmt.Errorf("неизвестное время %q", s)
}

// --- П-С-65…67: выгрузки ---

func p21ExportTimestamp(at time.Time) string {
	return at.UTC().Format("20060102T150405.000")
}

func p21ExportTerminal(state mmexportpb.EState) bool {
	return state == mmexportpb.EState_S_COMPLETED || state == mmexportpb.EState_S_REMOVED
}

func p21ArchiveStream(cameras []string, storage string, begin, end time.Time, format mmexportpb.StreamType_EFormat) *mmexportpb.Options {
	sources := make([]*mmexportpb.ArchiveMode_Source, 0, len(cameras))
	for _, camera := range cameras {
		sources = append(sources, &mmexportpb.ArchiveMode_Source{Origin: camera, Storages: []string{storage}})
	}
	return &mmexportpb.Options{
		Mode: &mmexportpb.Options_Archive{Archive: &mmexportpb.ArchiveMode{
			Sources: sources, StartTimestamp: p21ExportTimestamp(begin), EndTimestamp: p21ExportTimestamp(end), Discrete: false,
		}},
		OutputType: &mmexportpb.Options_Stream{Stream: &mmexportpb.StreamType{Format: format}},
	}
}

func p21ArchiveSnapshot(camera, storage string, at time.Time, format mmexportpb.SnapshotType_EFormat) *mmexportpb.Options {
	return &mmexportpb.Options{
		Mode: &mmexportpb.Options_Archive{Archive: &mmexportpb.ArchiveMode{
			Sources: []*mmexportpb.ArchiveMode_Source{{Origin: camera, Storages: []string{storage}}}, StartTimestamp: p21ExportTimestamp(at),
		}},
		OutputType: &mmexportpb.Options_Snapshot{Snapshot: &mmexportpb.SnapshotType{Format: format}},
	}
}

func p21LiveSnapshot(camera string, format mmexportpb.SnapshotType_EFormat) *mmexportpb.Options {
	return &mmexportpb.Options{
		Mode:       &mmexportpb.Options_Live{Live: &mmexportpb.LiveMode{Sources: []*mmexportpb.LiveMode_Source{{Origin: camera}}}},
		OutputType: &mmexportpb.Options_Snapshot{Snapshot: &mmexportpb.SnapshotType{Format: format}},
	}
}

func (p *p21Probe) export() {
	fmt.Println("\n=== export: П-С-65; общий предел 15 мин")
	ctx, cancel := context.WithTimeout(p.ctx("admin"), 15*time.Minute)
	defer cancel()
	client := mmexportpb.NewExportServiceClient(p.n1.cc)
	storage := p.exportArchiveAP()
	p.exportList(ctx, client, "admin", "ListSessions до пробы")
	begin, end := time.Now().Add(-2*time.Minute), time.Now().Add(-time.Minute)
	for _, format := range []mmexportpb.StreamType_EFormat{mmexportpb.StreamType_MKV, mmexportpb.StreamType_AVI, mmexportpb.StreamType_EXE, mmexportpb.StreamType_MP4} {
		p.exportRun(ctx, client, "admin", "архивное видео "+format.String(), p21ArchiveStream([]string{p21ExportCamera1}, storage, begin, end, format), true)
	}
	for _, format := range []mmexportpb.SnapshotType_EFormat{mmexportpb.SnapshotType_JPEG, mmexportpb.SnapshotType_PDF} {
		p.exportRun(ctx, client, "admin", "кадр архива "+format.String(), p21ArchiveSnapshot(p21ExportCamera1, storage, begin, format), true)
		p.exportRun(ctx, client, "admin", "кадр живого источника "+format.String(), p21LiveSnapshot(p21ExportCamera1, format), true)
	}
	p.exportRun(ctx, client, "admin", "две камеры в одной сессии", p21ArchiveStream([]string{p21ExportCamera1, p21ExportCamera2}, storage, begin, end, mmexportpb.StreamType_MP4), true)
	old := time.Now().AddDate(-1, 0, 0)
	p.exportRun(ctx, client, "admin", "интервал без записи: сутки год назад", p21ArchiveStream([]string{p21ExportCamera1}, storage, old, old.Add(24*time.Hour), mmexportpb.StreamType_MP4), true)

	id := p.exportStart(ctx, client, "admin", "сессия для StopSession посреди хода", p21ArchiveStream([]string{p21ExportCamera1}, storage, begin, end, mmexportpb.StreamType_MP4))
	if id != "" {
		destroyed := false
		defer func() {
			if !destroyed {
				p.exportDestroy(client, "admin", id)
			}
		}()
		stopReq := &mmexportpb.StopSessionRequest{SessionId: id}
		_, _ = p21Call(ctx, "StopSession сразу после StartSession", stopReq, func(c context.Context) (*mmexportpb.StopSessionResponse, error) {
			return client.StopSession(c, stopReq)
		})
		p.exportState(ctx, client, id, "GetSessionState после StopSession")
		p.exportDestroy(client, "admin", id)
		destroyed = true
		p.exportState(ctx, client, id, "GetSessionState после DestroySession")
	}
	p.exportList(ctx, client, "admin", "ListSessions после пробы")
}

func (p *p21Probe) exportArchiveAP() string {
	client := configpb.NewConfigurationServiceClient(p.n1.cc)
	req := &configpb.ListUnitsByAccessPointsRequest{AccessPoints: []string{p21ExportArchive}, DisplayMode: int32(configpb.EUnitDisplayMode_VM_WITH_SUB_UNITS)}
	resp, err := p21Call(p.ctx("admin"), "проверка точки архива AliceBlue", req, func(c context.Context) (*configpb.ListUnitsResponse, error) {
		return client.ListUnitsByAccessPoints(c, req)
	})
	if err == nil && p21HasAP(resp.GetUnits(), p21ExportArchive) {
		fmt.Printf("точка архива подтверждена: %s\n", p21ExportArchive)
		return p21ExportArchive
	}
	fmt.Printf("заданная точка архива не подтверждена: %s; поиск под %s\n", p21ExportArchive, p21ExportRoot)
	rootReq := &configpb.ListUnitsRequest{UnitUids: []string{p21ExportRoot}, DisplayMode: int32(configpb.EUnitDisplayMode_VM_WITH_SUB_UNITS)}
	rootResp, rootErr := p21Call(p.ctx("admin"), "ListUnits хранилища AliceBlue для поиска точки архива", rootReq, func(c context.Context) (*configpb.ListUnitsResponse, error) {
		return client.ListUnits(c, rootReq)
	})
	if rootErr == nil {
		var points []string
		p21CollectStorageAP(rootResp.GetUnits(), &points)
		for _, ap := range points {
			fmt.Printf("  найдена точка архива: %s\n", ap)
		}
		if len(points) > 0 {
			return points[0]
		}
	}
	fmt.Printf("другая точка не найдена; для диагностики отказа используется исходная %s\n", p21ExportArchive)
	return p21ExportArchive
}

func p21HasAP(units []*configpb.UnitDescriptor, ap string) bool {
	for _, u := range units {
		if u.GetAccessPoint() == ap || p21HasAP(u.GetUnits(), ap) {
			return true
		}
	}
	return false
}

func p21CollectStorageAP(units []*configpb.UnitDescriptor, points *[]string) {
	for _, u := range units {
		if u.GetType() == "MultimediaStorage" && u.GetAccessPoint() != "" {
			*points = append(*points, u.GetAccessPoint())
		}
		p21CollectStorageAP(u.GetUnits(), points)
	}
}

func (p *p21Probe) exportStart(ctx context.Context, client mmexportpb.ExportServiceClient, who, label string, options *mmexportpb.Options) string {
	req := &mmexportpb.StartSessionRequest{SessionOptions: options}
	resp, err := p21Call(ctx, label+": StartSession "+who, req, func(c context.Context) (*mmexportpb.StartSessionResponse, error) {
		return client.StartSession(c, req)
	})
	if err != nil || resp.GetStartedSessionId() == "" {
		fmt.Println("  сессия не создана")
		return ""
	}
	return resp.GetStartedSessionId()
}

func (p *p21Probe) exportRun(ctx context.Context, client mmexportpb.ExportServiceClient, who, label string, options *mmexportpb.Options, download bool) *mmexportpb.State {
	fmt.Printf("\n--- %s\n", label)
	id := p.exportStart(ctx, client, who, label, options)
	if id == "" {
		return nil
	}
	defer p.exportDestroy(client, who, id)
	state := p.exportPoll(ctx, client, id, label)
	if download {
		p.exportDownloadFirst(ctx, client, who, id, state)
	}
	return state
}

func (p *p21Probe) exportState(ctx context.Context, client mmexportpb.ExportServiceClient, id, label string) *mmexportpb.State {
	req := &mmexportpb.GetSessionStateRequest{SessionId: id}
	resp, _ := p21Call(ctx, label, req, func(c context.Context) (*mmexportpb.GetSessionStateResponse, error) {
		return client.GetSessionState(c, req)
	})
	return resp.GetSessionState()
}

func (p *p21Probe) exportPoll(ctx context.Context, client mmexportpb.ExportServiceClient, id, label string) *mmexportpb.State {
	deadline := time.Now().Add(120 * time.Second)
	var last string
	var result *mmexportpb.State
	for {
		state := p.exportState(ctx, client, id, label+": опрос GetSessionState")
		if state != nil {
			result = state
			printed := string(z1JSON(state))
			if printed != last {
				fmt.Printf("  ход изменился: %s\n", printed)
				last = printed
			}
			if p21ExportTerminal(state.GetState()) {
				return result
			}
		}
		if time.Now().After(deadline) {
			fmt.Println("  опрос остановлен через 120 с")
			return result
		}
		select {
		case <-ctx.Done():
			fmt.Printf("  опрос остановлен контекстом: %v\n", ctx.Err())
			return result
		case <-time.After(time.Second):
		}
	}
}

func (p *p21Probe) exportDestroy(client mmexportpb.ExportServiceClient, who, id string) {
	if id == "" {
		return
	}
	req := &mmexportpb.DestroySessionRequest{SessionId: id}
	_, _ = p21Call(p.ctx(who), "DestroySession "+who+" "+id, req, func(c context.Context) (*mmexportpb.DestroySessionResponse, error) {
		return client.DestroySession(c, req)
	})
}

func (p *p21Probe) exportDownloadFirst(ctx context.Context, client mmexportpb.ExportServiceClient, who, id string, state *mmexportpb.State) {
	files := state.GetResult().GetFiles()
	fmt.Printf("  файлов в результате: %d\n", len(files))
	for _, f := range files {
		fmt.Printf("  файл: %s\n", z1JSON(f))
	}
	if len(files) == 0 {
		fmt.Println("  DownloadFile пропущен: файлов нет")
		return
	}
	p.exportDownload(ctx, client, who, id, files[0].GetPath())
}

func (p *p21Probe) exportDownload(ctx context.Context, client mmexportpb.ExportServiceClient, who, id, path string) {
	req := &mmexportpb.DownloadFileRequest{SessionId: id, FilePath: path, ChunkSizeKb: 32, StartFromChunkIndex: 0}
	fmt.Printf("\nDownloadFile %s\n  запрос: %s\n", who, z1JSON(req))
	c, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	t0 := time.Now()
	stream, err := client.DownloadFile(c, req)
	if err != nil {
		fmt.Printf("  ошибка %s (%v)\n", r1Err(err), time.Since(t0).Round(time.Millisecond))
		return
	}
	var first []byte
	total, chunks := 0, 0
	for {
		chunk, recvErr := stream.Recv()
		if recvErr == io.EOF {
			break
		}
		if recvErr != nil {
			fmt.Printf("  ошибка потока %s после %d байт (%v)\n", r1Err(recvErr), total, time.Since(t0).Round(time.Millisecond))
			return
		}
		data := chunk.GetData()
		chunks++
		total += len(data)
		if len(first) < 16 {
			first = append(first, data[:min(16-len(first), len(data))]...)
		}
	}
	fmt.Printf("  скачано байт=%d chunks=%d первые_16_hex=%s (%v); файл не сохранён\n", total, chunks, hex.EncodeToString(first), time.Since(t0).Round(time.Millisecond))
}

func (p *p21Probe) exportList(ctx context.Context, client mmexportpb.ExportServiceClient, who, label string) {
	token := ""
	seen := map[string]bool{}
	for {
		req := &mmexportpb.ListSessionsRequest{PageToken: token, PageSize: 100}
		fmt.Printf("\n%s %s\n  запрос: %s\n", label, who, z1JSON(req))
		c, cancel := context.WithTimeout(ctx, 60*time.Second)
		t0 := time.Now()
		stream, err := client.ListSessions(c, req)
		if err != nil {
			cancel()
			fmt.Printf("  ошибка %s (%v)\n", r1Err(err), time.Since(t0).Round(time.Millisecond))
			return
		}
		count := 0
		next := ""
		for {
			resp, recvErr := stream.Recv()
			if recvErr == io.EOF {
				break
			}
			if recvErr != nil {
				err = recvErr
				break
			}
			for _, info := range resp.GetSessions() {
				count++
				session := info.GetSession()
				state := info.GetState()
				fmt.Printf("  session_id=%s state=%s last_frame=%q succeeded=%v files=%d\n", session.GetId(), state.GetState(), state.GetLastFrameTimestamp(), state.GetResult().GetSucceeded(), len(state.GetResult().GetFiles()))
			}
			next = resp.GetNextPageToken()
		}
		cancel()
		fmt.Printf("  страница: sessions=%d next_page_token=%q (%v)\n", count, next, time.Since(t0).Round(time.Millisecond))
		if err != nil {
			fmt.Printf("  ошибка потока %s\n", r1Err(err))
			return
		}
		if next == "" || seen[next] {
			return
		}
		seen[next] = true
		token = next
	}
}

func (p *p21Probe) exportNodes(nodes, creds map[string]string) {
	fmt.Println("\n=== exportnodes: П-С-66")
	n2 := r2Dial(nodes, creds, "Node2")
	defer n2.close()
	ctx, cancel := context.WithTimeout(p.ctx("admin"), 15*time.Minute)
	defer cancel()
	client1 := mmexportpb.NewExportServiceClient(p.n1.cc)
	client2 := mmexportpb.NewExportServiceClient(n2.cc)
	begin, end := time.Now().Add(-2*time.Minute), time.Now().Add(-time.Minute)
	id := p.exportStart(ctx, client1, "admin", "сессия через Node1 для чтения через Node2", p21ArchiveStream([]string{p21ExportCamera1}, p.exportArchiveAP(), begin, end, mmexportpb.StreamType_MP4))
	if id == "" {
		return
	}
	defer p.exportDestroy(client1, "admin", id)
	fmt.Printf("узел-владелец файлов из session_id: %s (полный id %s)\n", p21SessionOwner(id), id)
	p.exportList(ctx, client2, "admin", "ListSessions через Node2")
	state := p.exportPoll(ctx, client2, id, "GetSessionState через Node2")
	p.exportDownloadFirst(ctx, client2, "admin", id, state)
	fmt.Println("перезапуск узла и часовой срок жизни сессии — не проверяется пробой")
}

func p21SessionOwner(id string) string {
	parts := strings.Split(id, "/")
	if len(parts) >= 2 && parts[0] == "hosts" {
		return parts[1]
	}
	return "не определён"
}

func (p *p21Probe) exportRights() {
	fmt.Println("\n=== exportrights: П-С-67; права u1 не меняются")
	if p.n1.u1 == "" {
		fmt.Println("u1 не вошёл, фаза невозможна")
		return
	}
	p.printSecurity("u1")
	ctx, cancel := context.WithTimeout(p.ctx("u1"), 15*time.Minute)
	defer cancel()
	client := mmexportpb.NewExportServiceClient(p.n1.cc)
	begin, end := time.Now().Add(-2*time.Minute), time.Now().Add(-time.Minute)
	p.exportRun(ctx, client, "u1", "StartSession и DownloadFile от u1", p21ArchiveStream([]string{p21ExportCamera1}, p.exportArchiveAP(), begin, end, mmexportpb.StreamType_MP4), true)
}

func (p *p21Probe) printSecurity(who string) {
	client := securitypb.NewSecurityServiceClient(p.n1.cc)
	_, _ = p21Call(p.ctx(who), "ListUserGlobalPermissions "+who, &emptypb.Empty{}, func(c context.Context) (*securitypb.ListUserGlobalPermissionsResponse, error) {
		return client.ListUserGlobalPermissions(c, &emptypb.Empty{})
	})
	req := &securitypb.GetRestrictedConfigRequest{}
	resp, err := p21Call(p.ctx(who), "GetRestrictedConfig "+who, req, func(c context.Context) (*securitypb.GetRestrictedConfigResponse, error) {
		return client.GetRestrictedConfig(c, req)
	})
	if err == nil {
		for _, role := range resp.GetCurrentRoles() {
			fmt.Printf("  роль %s: %s\n", who, z1JSON(role))
		}
	}
}

// p21TelemetryUID и p21TelemetryEnabled — объект Telemetry камеры 6 и его исходный enabled.
var (
	p21TelemetryUID     string
	p21TelemetryEnabled bool
)

// telemetryEnabled включает или выключает Telemetry камеры 6: проба возвращает исходное значение.
func (p *p21Probe) telemetryEnabled(on bool) {
	req := &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{{Uid: p21TelemetryUID, Type: "Telemetry",
		Properties: []*configpb.Property{{Id: "enabled", Value: &configpb.Property_ValueBool{ValueBool: on}}}}}}
	client := configpb.NewConfigurationServiceClient(p.n1.cc)
	_, _ = p21Call(p.ctx("admin"), fmt.Sprintf("Telemetry enabled=%v", on), req, func(c context.Context) (*configpb.ChangeConfigResponse, error) {
		return client.ChangeConfig(c, req)
	})
}
