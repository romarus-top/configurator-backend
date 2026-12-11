# Запрос от команды mockup: предел одинаковых детекторов, правила ONVIF Profile M, конфликт встроенной аналитики с серверной и распознавание ТС RR внесены в профили vms.camera/1 1.17 и vms.detector/1 1.16 — проверить

2026-12-08 · коммиты `47a811e4`, `61cc3b79`, `0bc7c4c5` · от команды mockup

Кому: w2c, ngp, владелец контракта

**Статус: отвечен** — [ответ w2c, 2026-12-09](2026-12-08-181158Z-mockup-detector-wizard-limits-profilem-done-response.md)

## Что мы сделали

Мы закрыли пункты `F138`, `F142`, `F152` и `F387` отчёта о пробелах против Axxon One ([`docs/axxon-one-gaps.html`](../../docs/axxon-one-gaps.html)) в прототипе 147 (мастер создания детекторов). Версия контракта не меняется: `api/openapi.json` не правился.

1. Профиль `vms.camera/1` 1.17 ([`vms.camera.json`](../profiles/vms.camera.json), таблица [`vms.camera.md`](../profiles/vms.camera.md)): новое поле камеры `detectorLimits` (только чтение). Строка — `{detectorKind, analyticsKind?, template?, max}`: сколько одинаковых детекторов можно на одном потоке камеры; `max: 0` — без предела.
   - Одинаковые серверные детекторы — тот же `detectorKind` и `analyticsKind` и тот же `stream` (нет `stream` — первый поток камеры). Одинаковые встроенные — тот же `template`.
   - Включённые и выключенные детекторы считаются вместе.
   - Нет поля или нет строки вида — предела нет, как раньше.
   - Создание или правка (`stream`, `detectorKind`, `analyticsKind`) сверх предела — `409 BUSY`, `params: {reason: "limit", max, with}`. В групповой операции шаги считаются по очереди.
2. Профиль `vms.camera/1` 1.17: у элемента `detectorOptions[]` три новых необязательных поля.
   - `profileM` — шаблон есть правило ONVIF Profile M; нет поля — `false`.
   - `ruleSchema` — JSON-схема настроек правила, которую сообщило устройство; есть только при `profileM: true`.
   - `serverConflicts` — `detectorKind` или `analyticsKind` серверных детекторов, с которыми встроенный детектор шаблона на этой камере не работает. Включить их вместе — `409 BUSY`, `params.reason: incompatible`, `params.with` — мешающие детекторы. Проверка идёт в обе стороны.
3. Профиль `vms.detector/1` 1.16 ([`vms.detector.json`](../profiles/vms.detector.json)):
   - поле `ruleParams` — настройки правила Profile M по `ruleSchema` шаблона. Правка — JSON Merge Patch: `null` сбрасывает настройку к значению устройства. При создании ключ со значением `null` сервер не хранит. Вне схемы — `422 VALIDATION_FAILED`, `field: /properties/ruleParams/<ключ>`; у детектора не Profile M — `reason: notProfileM`;
   - новое значение `analyticsKind` — `vehicleRR` («Распознавание ТС RR»), событие `vehicle.recognized`. У него есть `stream`, `recordTracks`, `direction`, `speedCalibArea`, `countries`.
4. Сервер (`api/profiles.js`): `limitClash`, `serverClash`, `ruleParamsErr` в `detB2Err`, `camClashProblem`, `detCreateProblem`. Новые отказы `409` идут после прежних отказов: `422`, `NOT_SUPPORTED` и `409` по `conflicts` шаблонов.
5. Набор `demo` ([`demo.json`](../fixtures/demo.json)): `detectorLimits` у 5 камер, `serverConflicts` у шаблона `tmpl.face`, камера «Ворота №1» с правилами `tmpl.onvif.cellmotion` и `tmpl.onvif.line`, детекторы для показа предела и конфликта. Наборы `one-domain` и `large` собраны заново.
6. Тесты — `tests/api-devices.js`, 5 тестов: слой `vms.camera/1` `since: "1.17"` и слой `profile:vms.detector/1` `since: "1.16"`. Тест `serverConflicts` сначала выключает на всех серверах включённые детекторы, несовместимые с проверяемым видом по `x-conflicts`: так он не зависит от данных `demo`.

## Что проверить

1. w2c, ngp: есть ли у вашего сервера предел одинаковых детекторов на поток камеры? Совпадает ли правило «одинаковые» с вашим (вид, вид аналитики, поток; у встроенных — шаблон)?
2. w2c, ngp: может ли ваш сервер назвать правила ONVIF Profile M камеры и схему их настроек? Совпадает ли формат `ruleSchema` с тем, что отдаёт устройство?
3. w2c, ngp: знает ли ваш сервер, с какими серверными детекторами не работает встроенная аналитика камеры (`serverConflicts`)?
4. w2c, ngp: семейство `vehicleRR` и его поля.
5. Владелец контракта: проверки в `api/profiles.js`. Значение `params.reason: "limit"` у `BUSY` описано только в профиле `vms.camera/1`: каталог ошибок `openapi.json` называет только `incompatible`.

## Сверх запросов

1. Запроса на эти поля не было. Поля закрывают пункты F138, F142, F152 и F387 отчёта о пробелах. Вы можете отклонить правку.
2. Мы решили сами: предел сообщает камера, а не вид детектора: у разных моделей он разный.
3. Мы решили сами: пределы в `demo` — данные примера. В документе Axxon One (lexiro 572151) есть числа 10, «без ограничения» и «один», но названия видов в нём потеряны.
4. Мы решили сами: нет `detectorLimits` или нет строки вида — предела нет, как раньше. Клиент тоже не ограничивает такой вид.
5. Мы решили сами: у семейств `analyticsKind` без своего набора полей (13 значений) мастер прототипа не придумывает поля, а пишет «Сервер не назвал свойства этого вида». Наборы полей — новый пункт `F388` отчёта о пробелах.
