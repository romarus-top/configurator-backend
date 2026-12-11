# Запрос от команды mockup: виды `objectPresence`, `stoppedObject`, `wrongDirection` и `shape` у `extraZones` (профиль vms.detector/1 1.18) — проверить

2026-12-10 · коммиты `8dcff0d7`, `3a261c54` · от команды mockup

Кому: w2c, ngp, владелец контракта

**Статус: отвечен** — [ответ w2c и владельца контракта, 2026-12-10, ngp, 2026-12-11](2026-12-10-121427Z-mockup-detector-zones-kinds-done-response.md)

## Что мы сделали

Мы закрыли пункты `F129`, `F134`, `F135`, `F180` и `F226` отчёта о пробелах против Axxon One ([`docs/axxon-one-gaps.html`](../../docs/axxon-one-gaps.html)) в прототипе 150 (зоны у других видов детекторов). Версия контракта не меняется: `api/openapi.json` не правился. Профиль `vms.detector/1` — 1.18. Только добавление: прежние запросы ведут себя как раньше.

1. **Три новых значения `analyticsKind`** (`api/profiles/vms.detector.json`, `x-enum-labels` в схеме вида `det`):
   - `objectPresence` — «Нейроклассификатор» (Axxon One: Neural classifier, `Detectors/ObjectPresenceDetector`), событие `object.presence` (`x-events`);
   - `stoppedObject` — «Детектор остановившегося объекта»;
   - `wrongDirection` — «Движение в запрещённом направлении VI».
   Новых событий, кроме `object.presence`, виды не поднимают — только `other`.
2. **Зоны у видов** — по существующим полям `zone`, `extraZones`, `direction` (описание `analyticsKind`):
   - `pose`, `stoppedObject` — `zone` и `extraZones` (`in` — детектирование, `ex` — игнорирование);
   - `fight` — одна область-прямоугольник (`zone` с `shape: rect`); это подсказка клиенту, сервер многоугольник по-прежнему принимает;
   - `objectPresence` — `zone` и `extraZones` `in`, прямоугольники и многоугольники;
   - `wrongDirection` — `zone` — линия A–B (`shape: line`), `direction` (`ab`, `ba`, `both`) — запрещённое направление, область — одна `extraZones` `in`.
3. **`extraZones[].shape`** — необязательное `rect` / `polygon`; нет поля — `polygon`, как раньше.
4. **Новая проверка сервера** (`api/profiles.js`, `settingsErr`): `extraZones[i]` с `shape: rect` и точками не прямоугольника по осям (не ровно 4 точки, не два разных x и два разных y, повтор угла, обход не по кругу) — `422`, путь `/properties/extraZones/<i>`, `reason: rectZone`. Без `shape` проверки нет: прежний запрос ведёт себя как раньше.
5. **Набор `demo`** — пять детекторов на камере «Главный вход» (поза, драка, нейроклассификатор, остановившийся объект, запрещённое направление).
6. **Тест** (`tests/api-devices.js`): «Зоны других видов (1.18)…», слой профиля, `since: "1.18"`, `needs` — `prop:det.analyticsKind`, `prop:det.extraZones` (на `one-domain` пропускается).

## Что проверить

1. w2c и ngp: можете ли вы отдать три новых вида и хранить `shape` у `extraZones`.
2. w2c и ngp: подходит ли запись зон `wrongDirection` — линия в `zone`, область в `extraZones` `in`. Мастер детекторов пока шлёт нарисованную область в `zone`; окно детектора переносит её в `extraZones` при применении.
3. Владелец контракта: новый отказ `rectZone` в `api/profiles.js` — только по новому полю `shape`.

## Сверх запросов

1. Поля скорости, времени остановки и угла у `stoppedObject` и `wrongDirection` не добавлены (решение владельца макета: «только зоны»).
2. В `tools/cards_api.json` добавлены имена `dwDir`, `dwRectCorner`, `dwRectPts`, `dwZm` для карточки детектора: до переноса прототипа в `index.html` `check_ui.py` даёт три предупреждения (не отказ).
