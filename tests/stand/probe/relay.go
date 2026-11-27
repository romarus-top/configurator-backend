package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	statepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/state"
)

// ---- Фаза relay пробы -z1 (`-z1-phases relay`, ЗАПИСЬ). Остаток строки П13-10: переключение реле
// и событие StateControlStateChangeEvent на работающем устройстве с реле.
//
// В фазе lic реле не разрешались («Can't resolve reference … StateControl.relay0:0»): у модели
// Virtual нет ioDeviceRef. У TestDevice он есть: io-virtual-test, rayCount=2, relayCount=5
// (/opt/AxxonSoft/Ipint.DriverPack/3.0.0/Ipint.Virtual.rep:134-137, :540). NGP заводит IO.0 с
// датчиками и реле выключенными (../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:1482-1546);
// точка реле — StateControl.relay<IO>:<номер>, датчика — EventSupplier.ray<IO>:<номер>
// (там же, :2033-2061). Пробное устройство одно, под Node1; уборка — z.cleanup.

// relayTypes — подписка фазы: типы фазы lic и DetectorEvent (событие датчика — UNVERIFIED).
var relayTypes = append([]eventspb.EEventType{eventspb.EEventType_ET_DetectorEvent}, z3Types...)

func (z *z1Probe) phaseRelay(ctx context.Context, tag string, gap time.Duration) {
	streams := map[string]*evStream{}
	ev := &evProbe{j: z.j, ev: eventspb.NewDomainNotifierClient(z.n1.cc), filter: m1Filter(relayTypes, false)}
	if s, err := ev.open(ctx, "R1", fmt.Sprintf("cfg-probe-relay-%s-%d", tag, time.Now().UnixNano()), z.n1.sys.Token, 10*time.Second); err != nil {
		z.j.note("R1", "открыть не удалось: %v", err)
	} else {
		streams["R1"] = s
	}
	time.Sleep(6 * time.Second)
	defer func() {
		if s := streams["R1"]; s != nil {
			z.report(s)
		}
	}()

	v := z.add(z.n1, "П13-10 TestDevice включён", "hosts/Node1", "Node", "DeviceIpint",
		z1Virtual("З3 реле "+tag, map[string]any{"model": "TestDevice", "enabled": true}))
	if v == "" {
		z.say("П13-10: устройство TestDevice не создано, фаза остановлена")
		return
	}
	time.Sleep(20 * time.Second)
	z.devSummary(z.n1, "П13-10 TestDevice после создания", v)

	io0 := v + "/IO.0"
	relay0, ray0 := io0+"/Relay.0", io0+"/Ray.0"
	z.ioSummary("П13-10 IO.0 при создании", io0)
	rap0, rap1, rayAP := v+"/StateControl.relay0:0", v+"/StateControl.relay0:1", v+"/EventSupplier.ray0:0"

	// Реле до включения IO: разрешается ли ссылка у выключенного реле.
	z.relayRead(z.n1, "П13-10 реле 0 до включения IO", rap0)
	z.setState(z.n1, "П13-10 SetState ON выключенного реле 0", rap0, statepb.EStateDirective_STATE_DIRECTIVE_ON)

	z.change(z.n1, "П13-10 включить IO.0", io0, "IO", map[string]any{"enabled": true})
	z.change(z.n1, "П13-10 включить Relay.0", relay0, "Relay", map[string]any{"enabled": true})
	z.change(z.n1, "П13-10 включить Ray.0", ray0, "Ray", map[string]any{"enabled": true})
	time.Sleep(gap + 5*time.Second)
	z.ioSummary("П13-10 IO.0 после включения", io0)

	z.relayRead(z.n1, "П13-10 реле 0 после включения", rap0)
	z.relayRead(z.n1, "П13-10 реле 1 (не включено)", rap1)
	z.relayRead(z.n1, "П13-10 датчик 0 через StateControl", rayAP)

	u := z.u1()
	if u != nil {
		z.relayRead(u, "П13-10 реле 0 узкой u1", rap0)
		z.setState(u, "П13-10 SetState ON реле 0 узкой u1", rap0, statepb.EStateDirective_STATE_DIRECTIVE_ON)
		time.Sleep(gap)
		z.relayRead(z.n1, "П13-10 реле 0 после попытки u1", rap0)
	}

	for _, step := range []struct {
		name string
		d    statepb.EStateDirective
	}{
		{"ON", statepb.EStateDirective_STATE_DIRECTIVE_ON},
		{"ON повторно", statepb.EStateDirective_STATE_DIRECTIVE_ON},
		{"OFF", statepb.EStateDirective_STATE_DIRECTIVE_OFF},
		{"NEUTRAL", statepb.EStateDirective_STATE_DIRECTIVE_NEUTRAL},
	} {
		z.say("П13-10: SetState %s реле 0 в %s", step.name, time.Now().Format("15:04:05.000"))
		z.setState(z.n1, "П13-10 SetState "+step.name+" реле 0 администратором", rap0, step.d)
		time.Sleep(gap)
		z.relayRead(z.n1, "П13-10 реле 0 после "+step.name, rap0)
	}
	z.setState(z.n1, "П13-10 SetState ON выключенного реле 1 при включённом IO", rap1, statepb.EStateDirective_STATE_DIRECTIVE_ON)
	z.setState(z.n1, "П13-10 SetState ON реле 0:9 вне relayCount", v+"/StateControl.relay0:9", statepb.EStateDirective_STATE_DIRECTIVE_ON)
	time.Sleep(gap)

	// Действия ACFA у реле и устройства TestDevice: устройство не ACFA, ожидаем пустой список.
	z.acfa(z.n1, "П13-10 ACFA TestDevice", []string{v, io0, relay0})
	z.perform(z.n1, "П13-10 PerformAction на реле администратором", relay0, "nonexistent-action")

	// Выключение реле при ON: что NGP делает с состоянием.
	z.setState(z.n1, "П13-10 SetState ON реле 0 перед выключением", rap0, statepb.EStateDirective_STATE_DIRECTIVE_ON)
	time.Sleep(gap)
	z.change(z.n1, "П13-10 выключить Relay.0 во включённом состоянии", relay0, "Relay", map[string]any{"enabled": false})
	time.Sleep(gap + 5*time.Second)
	z.relayRead(z.n1, "П13-10 реле 0 после выключения объекта", rap0)
}

// ioSummary печатает IO-устройство и его датчики и реле: enabled и normal_state.
func (z *z1Probe) ioSummary(label, io string) {
	us, _ := z.tree(z.n1, label, []string{io}, 0)
	d := z1Find(us, io)
	if d == nil {
		z.say("%s: %s не найден", label, io)
		return
	}
	var rows []string
	for _, c := range d.GetUnits() {
		en, _ := z1PropStr(c, "enabled")
		ns, _ := z1PropStr(c, "normal_state")
		rows = append(rows, fmt.Sprintf("%s [%s] enabled=%s normal_state=%s", c.GetUid(), c.GetType(), en, ns))
	}
	en, _ := z1PropStr(d, "enabled")
	z.say("%s: %s enabled=%s детей %d: %s", label, io, en, len(rows), strings.Join(rows, "; "))
}
