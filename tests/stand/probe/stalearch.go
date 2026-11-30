package main

// Фаза stalearch пробы -z1 (ЗАПИСЬ, только явно: -z1-phases stalearch). Вопрос «устаревшее наличие»
// из В3 (docs/plans/С-ADR-024.md, раздел 11): индекс экземпляра B ещё держит хранилище, удалённое на A,
// и бакенд создаёт камеру с archiveBinding удалённого хранилища. По коду NGP AddDevice зовёт
// AcquireExistingState для хранилища (../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:977-1011),
// и незагруженный пакет даёт CONFIG_ERROR_NOT_FOUND (../ngp.axxon/BL/NativeBL/BatchLoader.h:183-193).
// Проба создаёт хранилище SA<метка> на Node1 без томов, удаляет его и добавляет устройство Virtual
// с archiveBinding в двух видах: как шлёт бакенд (<uid>/MultimediaStorage, internal/opstep/creation.go,
// archiveAccessPoint) и голым uid хранилища (как фаза mainst). Созданное устройство убирает cleanup.

import "time"

func (z *z1Probe) phaseStaleArchive(tag string, gap time.Duration) {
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
		dev := z.add(z.n1, "SA камера ("+c.label+")", "hosts/Node1", "Node", "DeviceIpint",
			z1Virtual("SA "+c.label+" "+tag, map[string]any{"archiveBinding": c.binding, "recordingMode": "always"}))
		z.say("stalearch: %s archiveBinding=%q → устройство %q", c.label, c.binding, dev)
		if dev != "" {
			for _, cam := range z.cams(z.n1, "stalearch "+c.label, z1AP(dev, 0)) {
				z.say("stalearch: %s привязки %s", cam.GetAccessPoint(), z1JSON(cam))
			}
		}
		time.Sleep(gap)
	}
}
