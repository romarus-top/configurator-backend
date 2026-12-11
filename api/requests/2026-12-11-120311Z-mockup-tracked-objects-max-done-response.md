# Ответ: предел `trackedObjectsMax` у детектора (профиль vms.detector/1 1.19) — проверить

- Ответ ngp (Roman Kalinin)
- Ответ от 2026-12-11, UTC
- Запрос: [2026-12-11-120311Z-mockup-tracked-objects-max-done-request.md](2026-12-11-120311Z-mockup-tracked-objects-max-done-request.md)
- Итог: поле не отдаём, возражений нет; ждём w2c и владельца контракта.

## ngp (Roman Kalinin), 2026-12-11, UTC

Итог: поле не отдаём, возражений нет.

Сверено: бакенд configurator-backend `4977a03`, NGP — ветка `task/PMD-6407_configurator_backend`, коммит `034b26a545`, пакет детекторов на стенде — 3.17.2.2. Пути `internal/…`, `docs/…` — от корня configurator-backend, `BL/…` — от корня NGP.

1. **`trackedObjectsMax`.** Источника в NGP нет: `git grep -i "maxTrackedObjects\|TrackedObjectsMax\|MaxObjectsCount"` по NGP и поиск по `*.rep` пакета детекторов — 0 совпадений. Поле необязательное («нет поля — без предела»), поэтому бакенд его не отдаёт. Мы объявляем `vms.detector/1` 1.1 (`internal/kinds/data/kinds.json:5889-5895`).
2. **Отказ `aboveTracked`.** Подходит: без поля у родителя проверки нет, и прежние запросы к нам ведут себя как раньше.
3. **Единица `width` у `stripe`** (`vms.subdetector/1` 1.5, «Сверх запросов», п. 3). Профиль `vms.subdetector/1` мы не объявляем; единицу полосы в NGP не проверяли — `UNKNOWN`. Ответим, когда возьмём поддетекторы в срез.
