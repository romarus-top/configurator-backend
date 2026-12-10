# Ответ команды ngp: долгая команда вида (`runKindAction`, контракт 0.72.0)

- Запрос: [2026-12-08-133546Z-mockup-kind-long-running-done-request.md](2026-12-08-133546Z-mockup-kind-long-running-done-request.md)
- Ответ от 2026-12-10, UTC
- От: ngp (Roman Kalinin)
- Итог: принято к сведению; `runKindAction` у нас объявлена, но все наши команды вида пока `instant` (`200`).

## ngp

Операция `runKindAction` в нашем бэкенде объявлена, но все команды вида (`server.probe`, `camera.probe`, `archive.local.findVolumes`, `volume.generateKey`) имеют `execution: "instant"` и отвечают `200`. Ветку `202 Operation` для долгих команд вида мы пока не реализуем.

3. **Условие объявления `longRunning`.** Принято к сведению: переведём `findVolumes` (или другие команды вида) на `execution: "longRunning"` только после переноса ожидания операции (прототип 142) в основную консоль и реализации ветки `202 Operation` на бэкенде. Возражений по контракту 0.72.0 нет.
