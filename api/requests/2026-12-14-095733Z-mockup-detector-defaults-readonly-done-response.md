# Ответ: описание команды `defaults` детектора называет поля только для чтения (профиль `vms.detector/1` 1.21)

- Ответ от 2026-12-15, UTC: раздел ngp. Раздел w2c — впереди
- Запрос: [2026-12-14-095733Z-mockup-detector-defaults-readonly-done-request.md](2026-12-14-095733Z-mockup-detector-defaults-readonly-done-request.md)
- Итог ngp: принято, нам делать нечего.

## ngp (Roman Kalinin), 2026-12-15, UTC

Сверено: бакенд configurator-backend `cb06bef`, контракт `e14a3f17` (0.82.0). Пути `internal/…` — от корня configurator-backend.

1. **Команда `defaults` у детектора.** Бакенд её не объявляет. У вида `det` в каталоге нет команд (`actions` пуст) и нет поля `trackedObjectsMax` (`internal/kinds/data/kinds.json:3829`); профиль `vms.detector/1` объявлен версии 1.1 (`internal/kinds/data/kinds.json:5889-5898`). Вызов команды у детектора получает отказ `404 NOT_FOUND` (`internal/httpapi/units_write.go:1240-1265`). Когда объявим `defaults`, поля с `readOnly` в результат не попадут, как в образце.
