# Запрос от команды mockup: счётчик людей `peopleCounter` и шкала уровня воды `waterGauge` внесены в профиль vms.detector/1 1.15 — проверить

2026-12-08 · коммиты `61f64be8`, `8a9ca54a` · от команды mockup

Кому: w2c, ngp, владелец контракта

**Статус: отвечен** — [ответ w2c, 2026-12-09](2026-12-08-122417Z-mockup-people-counter-water-gauge-done-response.md)

## Что мы сделали

Мы закрыли пункты `F239`, `F207` и `F150` отчёта о пробелах против Axxon One ([`docs/axxon-one-gaps.html`](../../docs/axxon-one-gaps.html)) в прототипе 144. Версия контракта не меняется: `api/openapi.json` не правился.

1. Профиль `vms.detector/1` 1.15 ([`vms.detector.json`](../profiles/vms.detector.json), таблица [`vms.detector.md`](../profiles/vms.detector.md)): новое значение `analyticsKind` — `peopleCounter` («Счётчик людей»). События камеры — `visitor.in` и `visitor.out` (`x-events`), как у счётчика посетителей.
2. Поле `peopleZone` (только у `peopleCounter`): `rect` — два противоположных угла прямоугольника в долях кадра; `entryDeg` — два луча из центра прямоугольника, углы от 0 до 359 от направления вверх по часовой стрелке. Сектор «Вход» идёт от первого луча до второго по часовой стрелке, остальные направления — «Выход». В Axxon One это прямоугольник с секторами (`SectoredRectangle`).
3. Поле `waterGauge` (только у `analyticsKind: waterLevel`): `scale` — четыре угла мерной шкалы в кадре; `eventLine` — верхняя линия (вода выше — событие `water`); `warningLine` — нижняя линия (вода выше — предупреждение); `max`, `min`, `step` — числа шкалы; `visibleMin`, `visibleMax` — значения, которые видно в кадре при обычном уровне воды.
4. Проверки сервера (`detB2Err` в `api/profiles.js`), `422 VALIDATION_FAILED`, только когда запрос задаёт новое поле:
   - поле у другого семейства — `field: /properties/peopleZone`, `reason: notPeopleCounter`; `field: /properties/waterGauge`, `reason: notWater`;
   - прямоугольник без ширины или высоты — `reason: emptyRect`;
   - равные лучи — `field: /properties/peopleZone/entryDeg`, `reason: sameRays`;
   - `min` не меньше `max` — `field: /properties/waterGauge/min`, `reason: minAboveMax`;
   - `visibleMin` больше `visibleMax` — `field: /properties/waterGauge/visibleMin`, `reason: visibleAboveMax`.
5. Сброс визуальных настроек (`DET_VISUAL` в `api/profiles.js`) снимает и `peopleZone`, и `waterGauge`.
6. Набор `demo` ([`demo.json`](../fixtures/demo.json)): вид `det` — значение `peopleCounter`, поля `peopleZone` и `waterGauge`, ветки `allOf` по семейству; детекторы «Счётчик людей» (`30000013-0078-…-000000000002`) и «Уровень воды» (`30000013-0079-…-000000000002`) на камере «Главный вход». Наборы `one-domain` и `large` собраны заново.
7. Тест — `tests/api-devices.js`, «Счётчик людей и уровень воды (1.15)…», слой `profile:vms.detector/1`, `since: "1.15"`.

## Что проверить

1. w2c, ngp: семейство `peopleCounter` и его события `visitor.in` и `visitor.out`. Есть ли у вашего сервера такой счётчик?
2. w2c, ngp: модель `peopleZone` — прямоугольник и два луча. Совпадает ли она с вашей? Если ваш сервер хранит сектора иначе (четыре луча, свои углы), назовите формат.
3. w2c, ngp: модель `waterGauge` — четыре угла шкалы, две линии и пять чисел. Совпадает ли она с вашей? Значения по умолчанию: `max` 20, `min` 0, `step` 1, `visibleMin` 0, `visibleMax` 1.
4. w2c, ngp: правка `waterGauge` — JSON Merge Patch. Часть полей можно передать без остальных, сервер проверяет итог целиком.
5. Владелец контракта: проверки в `detB2Err` и `DET_VISUAL` (`api/profiles.js`, хуки профиля `vms.detector/1`).

## Сверх запросов

1. Запроса на эти поля не было. Поля закрывают пункты F239, F207 и F150 отчёта о пробелах. Вы можете отклонить правку.
2. Мы решили сами: сектора — новое семейство `peopleCounter`, а не поле у `neuralCounter` (решение владельца макета).
3. Мы решили сами: два луча вместо четырёх — «Вход» от луча 1 до луча 2, «Выход» — остальное.
4. Мы решили сами: равные лучи сервер не принимает (`sameRays`): тогда секторов нет.
