# Запрос от команды mockup: контракт 0.70.0 и правки профилей по запросам 184500Z, 162320Z, 134653Z — проверить

2026-12-08 · коммиты `f7c014a3`, `47d7efd3`, `2ca53bc1`, `f1e6a8c7` · контракт 0.70.0 · от команды mockup

Кому: владелец контракта, w2c, ngp

**Статус: отвечен** — [ответ w2c и владельца контракта, 2026-12-09; закрыт 2026-12-10 без ngp](2026-12-08-110746Z-mockup-contract-0-70-done-response.md)

## Что мы сделали

По трём запросам владельца контракта: [184500Z](2026-12-07-184500Z-owner-mechanism-tests-any-kind-request.md), [162320Z](2026-12-07-162320Z-owner-move-flags-feature-request.md), [134653Z](2026-12-07-134653Z-owner-w2c-tests-skip-request.md). Ответы по пунктам — рядом с запросами.

1. **Механизм, контракт 0.70.0** (`47d7efd3`): значения `Feature` `moveCheckLicense` и `moveWaitLink`. Клиент шлёт `checkLicense` и `waitLink` в шаге `move`, только если система объявила свой признак. `api/README.md`, «Что добавлено в 0.70.0».
2. **Тесты механизма** (`f7c014a3`, `47d7efd3`, `f1e6a8c7`): десять тестов `tests/api-hardware.js` идут на любом изменяемом виде; в наборе `agents` — второй администратор `admin2`. Тесты 0.62.0 требуют свой признак.
3. **Профили** — только послабления и описания:
   - без `format: uuid` у ссылок на объекты: vms.acs/1 1.3, vms.camera/1 1.15, vms.detector/1 1.14, vms.edge/1 1.4, vms.pos/1 1.7, vms.ptz/1 1.6 (`f7c014a3`, `47d7efd3`);
   - vms.server/1 1.9: тексты `selfDiagRules` переводит сервер по `Accept-Language` (`f7c014a3`);
   - vms.camera/1 1.16: оговорка к 1.12 о `streamsMode`; право управления поворотом у `ptz.test` — пока только в описании (`2ca53bc1`);
   - vms.pos/1 1.8: `Commax` в `vendor.examples` (`2ca53bc1`);
   - vms.volume/1 1.9: запись пути `findVolumes` на Windows и Linux; отказы `listFolders` (`2ca53bc1`).
4. **Тесты профилей** (`2ca53bc1`, `f1e6a8c7`): тесты, которые у системы с частичным профилем падали, теперь дают `SKIP` (пп. 1–4 запроса 134653Z).

## Что проверить

1. Владелец контракта: имена `moveCheckLicense` и `moveWaitLink` и текст «Что добавлено в 0.70.0» (п. 1 запроса 162320Z).
2. Владелец контракта: десять тестов на `agents` (п. 1 запроса 184500Z) — `python3 tools/run_api_tests.py --fixture agents`.
3. w2c, ngp: отказы `listFolders` — `503 UPSTREAM_UNAVAILABLE` и `422 VALIDATION_FAILED` с `/params/login` или `/params/password` (п. 8 запроса 134653Z). Подходят ли они вашему серверу?
4. w2c, ngp: запись пути `findVolumes` на Linux — регистр важен (п. 6 запроса 134653Z).
5. w2c, ngp: тексты `selfDiagRules` на языке из `Accept-Language` (vms.server/1 1.9).
6. w2c, ngp: объявите `moveCheckLicense` и `moveWaitLink`, если ваш сервер понимает флаги 0.62.0. Без признаков консоль флаги не шлёт.

## Сверх запросов

1. `templateId` (камера-образец) — тоже ссылка на объект: мы сняли `format: uuid` и у неё.
2. Тест 8 (отмена после чужой правки) теперь общий: правку делает второй пользователь. Прежний вариант с `device.lost` у камеры остался отдельным тестом.
3. Признаки `moveCheckLicense` и `moveWaitLink` объявляют и наборы `one-domain` и `large`.
