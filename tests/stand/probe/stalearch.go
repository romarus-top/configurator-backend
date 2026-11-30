package main

// Фаза stalearch пробы -z1 (ЗАПИСЬ, только явно: -z1-phases stalearch). Вопрос «устаревшее наличие»
// из В3 (docs/plans/С-ADR-024.md, раздел 11): индекс экземпляра B ещё держит хранилище, удалённое на A,
// и бакенд создаёт камеру с archiveBinding удалённого хранилища. По коду NGP AddDevice зовёт
// AcquireExistingState для хранилища (../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:978-1012),
// и незагруженный пакет даёт CONFIG_ERROR_NOT_FOUND (../ngp.axxon/BL/NativeBL/BatchLoader.h:183-193).
// Проба создаёт хранилище SA<метка> на Node1 без томов, удаляет его и добавляет устройство Virtual
// с archiveBinding в двух видах: как шлёт бакенд (<uid>/MultimediaStorage, internal/opstep/creation.go,
// archiveAccessPoint) и голым uid хранилища (как фаза mainst). Созданное устройство убирает cleanup.
// С force=false (фаза stalearchnf) устройство добавляется без force_add_units: по коду NGP отказ тогда
// уходит исключением из scheduleAddUnits до FlushChangedStates (../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2783-2785,
// :2493-2504), а падение ACR-89595 с force_add_units — в FlushChangedStates (BatchLoader.cpp:527-530).

import (
	"time"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
)

func (z *z1Probe) phaseStaleArchive(tag string, gap time.Duration, force bool) {
	st := z.add(z.n1, "хранилище SA (удалим)", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": "SA" + tag, "display_name": "Устаревшее хранилище " + tag})
	if st == "" {
		return
	}
	time.Sleep(gap)
	r := z.remove(z.n1, "удалить хранилище SA", [2]string{st, "MultimediaStorage"})
	z.say("stalearch: удаление хранилища %s — %s", st, z1JSON(r))
	time.Sleep(gap)
	for _, c := range []struct{ label, binding string }{
		{"вид бакенда", st + "/MultimediaStorage"},
		{"голый uid", st},
	} {
		props := z1Virtual("SA "+c.label+" "+tag, map[string]any{"archiveBinding": c.binding, "recordingMode": "always"})
		var dev string
		if force {
			dev = z.add(z.n1, "SA камера ("+c.label+")", "hosts/Node1", "Node", "DeviceIpint", props)
		} else {
			r := z.raw(z.n1, "SA камера без force_add_units ("+c.label+")", &configpb.ChangeConfigRequest{
				Added: []*configpb.Unit{{Uid: "hosts/Node1", Type: "Node", Units: []*configpb.Unit{z1Unit("", "DeviceIpint", props)}}}})
			z.say("stalearch: без force_add_units ответ %s", z1JSON(r))
			if len(r.GetAdded()) > 0 {
				dev = r.GetAdded()[0]
				z.created = append(z.created, dev)
			}
		}
		z.say("stalearch: %s archiveBinding=%q force_add_units=%v → устройство %q", c.label, c.binding, force, dev)
		if dev != "" {
			for _, cam := range z.cams(z.n1, "stalearch "+c.label, z1AP(dev, 0)) {
				z.say("stalearch: %s привязки %s", cam.GetAccessPoint(), z1JSON(cam))
			}
		}
		time.Sleep(gap)
	}
}
