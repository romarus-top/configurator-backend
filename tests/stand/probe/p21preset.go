package main

// Проба П-С-78 (П3-1): теряется ли положение пресета при переименовании, как его делал бакенд
// через ConfigurePreset (до В-112). ЗАПИСЬ: двигает TestDevice, пишет и удаляет пробный пресет,
// меняет savePresetsOnDevice телеметрии камеры 6 и возвращает исходное значение.

import (
	"context"
	"fmt"
	"time"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	ptzpb "configurator-backend/gen/ngp/axxonsoft/bl/ptz"
	"google.golang.org/protobuf/types/known/emptypb"
)

type presetPos struct {
	p       *p21Probe
	client  ptzpb.TelemetryServiceClient
	ap      string
	session int32
}

func (p *p21Probe) presetPosition() {
	fmt.Println("\n=== presetpos: П-С-78")
	t := &presetPos{p: p, client: ptzpb.NewTelemetryServiceClient(p.n1.cc), ap: p.ptzTelemetryAP()}
	if t.ap == "" || !p21TelemetryEnabled {
		fmt.Println("точка Telemetry не найдена или выключена: проба не выполняется")
		return
	}
	fmt.Println("\n--- П3-2: пустая точка доступа")
	p.ptzPresets(t.client, "", "GetPresetsInfo с пустой точкой")
	t.configure("ConfigurePreset с пустой точкой", "", 90, &ptzpb.Preset{Label: "P78"})

	initial, ok := p.saveOnDevice()
	if !ok {
		fmt.Println("savePresetsOnDevice не прочитан: проба не выполняется")
		return
	}
	fmt.Printf("\nsavePresetsOnDevice исходно: %v\n", initial)
	position := p21FreePreset(p.ptzPresets(t.client, t.ap, "GetPresetsInfo до изменений"))
	if position == 0 {
		fmt.Println("свободного номера пресета нет")
		return
	}
	defer func() {
		if now, ok := p.saveOnDevice(); !ok || now != initial {
			p.setSaveOnDevice(initial)
			time.Sleep(5 * time.Second)
		}
		now, ok := p.saveOnDevice()
		fmt.Printf("\nsavePresetsOnDevice после пробы: %v (прочитан %v)\n", now, ok)
		p.ptzPresets(t.client, t.ap, "GetPresetsInfo после пробы")
	}()
	for _, value := range []bool{initial, !initial} {
		if now, _ := p.saveOnDevice(); now != value {
			p.setSaveOnDevice(value)
			time.Sleep(5 * time.Second)
		}
		fmt.Printf("\n--- savePresetsOnDevice=%v\n", value)
		t.scenario(position)
	}
}

func (t *presetPos) scenario(position int32) {
	t.session = t.p.ptzAcquire(t.client, t.ap, "admin", "AcquireSessionId").GetSessionId()
	if t.session == 0 {
		return
	}
	written := false
	defer func() {
		t.keep()
		if written {
			t.p.ptzRemovePreset(t.client, t.ap, t.session, position, "RemovePreset при уборке", &written)
		}
		t.p.ptzRelease(t.client, t.ap, "admin", t.session)
	}()
	t.move(40, 30, 5)
	saved := t.position("положение перед SetPreset2")
	t.p.ptzSetPreset(t.client, t.ap, t.session, position, "P78 исходный", &written)
	info := t.p.ptzPresets(t.client, t.ap, "GetPresetsInfo после SetPreset2")
	t.move(10, 5, 2)
	away := t.position("положение после ухода")
	t.p.ptzGoPreset(t.client, t.ap, t.session, position, "GoPreset до переименования")
	time.Sleep(time.Second)
	before := t.position("положение после GoPreset до переименования")

	t.keep()
	// Как прежний RenamePreset: всё, что вернул GetPresetsInfo, плюс новая подпись.
	preset := &ptzpb.Preset{Label: "P78 новый"}
	for _, item := range info.GetPresetInfo() {
		if item.GetPosition() == position {
			preset.SavedOnDevice = item.GetSavedOnDevice()
			preset.AbsolutePan, preset.AbsoluteTilt, preset.AbsoluteZoom = item.GetAbsolutePan(), item.GetAbsoluteTilt(), item.GetAbsoluteZoom()
		}
	}
	t.configure("ConfigurePreset как RenamePreset", t.ap, position, preset)
	t.p.ptzPresets(t.client, t.ap, "GetPresetsInfo после переименования")
	t.move(10, 5, 2)
	t.position("положение перед вторым GoPreset")
	t.p.ptzGoPreset(t.client, t.ap, t.session, position, "GoPreset после переименования")
	time.Sleep(time.Second)
	after := t.position("положение после GoPreset после переименования")
	fmt.Printf("\nИТОГ: записано %s; ушли в %s; GoPreset до переименования %s; после переименования %s\n", saved, away, before, after)
}

func (t *presetPos) keep() {
	t.p.ptzKeepAlive(t.client, t.ap, "admin", t.session, "KeepAlive")
}

func (t *presetPos) move(pan, tilt, zoom int32) {
	t.keep()
	req := &ptzpb.AbsoluteMoveRequest{AccessPoint: t.ap, SessionId: t.session,
		AbsolutePosition: &ptzpb.AbsolutePosition{Pan: pan, Tilt: tilt, Zoom: zoom}}
	_, _ = p21Call(t.p.ctx("admin"), "AbsoluteMove", req, func(c context.Context) (*emptypb.Empty, error) {
		return t.client.AbsoluteMove(c, req)
	})
	time.Sleep(time.Second)
}

func (t *presetPos) position(label string) string {
	req := &ptzpb.GetPositionInformationRequest{AccessPoint: t.ap}
	resp, err := p21Call(t.p.ctx("admin"), label, req, func(c context.Context) (*ptzpb.GetPositionInformationResponse, error) {
		return t.client.GetPositionInformation(c, req)
	})
	if err != nil {
		return "не прочитано"
	}
	a := resp.GetAbsolutePosition()
	return fmt.Sprintf("{pan %d, tilt %d, zoom %d, mask %d}", a.GetPan(), a.GetTilt(), a.GetZoom(), a.GetMask())
}

func (t *presetPos) configure(label, ap string, position int32, preset *ptzpb.Preset) {
	req := &ptzpb.ConfigurePresetRequest{AccessPoint: ap, Position: position, Preset: preset}
	_, _ = p21Call(t.p.ctx("admin"), label, req, func(c context.Context) (*emptypb.Empty, error) {
		return t.client.ConfigurePreset(c, req)
	})
}

// saveOnDevice читает savePresetsOnDevice телеметрии камеры 6.
func (p *p21Probe) saveOnDevice() (value, ok bool) {
	c, cancel := context.WithTimeout(p.ctx("admin"), 30*time.Second)
	defer cancel()
	resp, err := configpb.NewConfigurationServiceClient(p.n1.cc).ListUnits(c, &configpb.ListUnitsRequest{
		UnitUids:    []string{p21TelemetryUID},
		DisplayMode: int32(configpb.EUnitDisplayMode_VM_WITH_PROPERTIES)})
	if err != nil {
		fmt.Printf("  ListUnits телеметрии: %s\n", r1Err(err))
		return false, false
	}
	for _, u := range resp.GetUnits() {
		for _, pr := range u.GetProperties() {
			if pr.GetId() == "savePresetsOnDevice" {
				return pr.GetValueBool(), true
			}
		}
	}
	return false, false
}

func (p *p21Probe) setSaveOnDevice(on bool) {
	req := &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{{Uid: p21TelemetryUID, Type: "Telemetry",
		Properties: []*configpb.Property{{Id: "savePresetsOnDevice", Value: &configpb.Property_ValueBool{ValueBool: on}}}}}}
	_, _ = p21Call(p.ctx("admin"), fmt.Sprintf("savePresetsOnDevice=%v", on), req, func(c context.Context) (*configpb.ChangeConfigResponse, error) {
		return configpb.NewConfigurationServiceClient(p.n1.cc).ChangeConfig(c, req)
	})
}
