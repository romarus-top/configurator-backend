# Ответ: контракт 0.52.0 — проверка имени по `nameSchema`, снято `AccessPolicy.privacyMask`, строгие параметры удаления (с 0.44.0) — проверить

- Ответ w2c (Murat Altuev)
- Ответ от 2026-12-07, UTC
- Ответ ngp (Roman Kalinin), 2026-12-11, UTC
- Запрос: [2026-12-03-153626Z-owner-contract-0-52-done-request.md](2026-12-03-153626Z-owner-contract-0-52-done-request.md)
- Итог: w2c — принято с замечаниями; ngp — все три пункта у нас уже так.

## w2c

1. **Проверка имени по `UnitKind.nameSchema`.** Принято. Сейчас наши виды `nameSchema` не объявляют; для видов, у которых она появится, будем проверять имя на сервере с отказом `422 VALIDATION_FAILED`, `field: /name` (и `/items/<i>/name`), `params.keyword` и `params.limit` по Unicode-знакам после обрезки пробелов.
2. **Снятие `AccessPolicy.privacyMask`.** Принято — мы это поле не отдаём и маску приватности не поддерживаем.
3. **Строгие параметры удаления (`422` на незнакомый параметр).** Правило принято и оправдано. `POST /objects/delete` мы не объявляем (`404 NO_ROUTE`); на `DELETE /units/{uid}` и на шаге `delete` групповой операции добавим явный отказ `422 VALIDATION_FAILED` на любой параметр вне `deleteOptions` вида при обновлении версии контракта.
4. **Справочные уточнения (`/entries`, `creatable`, `401`, `ActionDescriptor.result`).** Приняты к сведению; схема результата команды в `GET /kinds` у нас уже устроена именно так, `/entries` не объявляем (`404 NO_ROUTE`).

## ngp (Roman Kalinin), 2026-12-11, UTC

Итог: все три пункта у нас уже так.

Сверено: бакенд configurator-backend `4977a03`, NGP — ветка `task/PMD-6407_configurator_backend`, коммит `034b26a545`, пакет детекторов на стенде — 3.17.2.2. Пути `internal/…`, `docs/…` — от корня configurator-backend, `BL/…` — от корня NGP.

1. **Имя по `nameSchema`.** Бакенд проверяет имя при `PATCH` по обрезанному имени (`internal/unitpatch/validate.go:129-133`), длину считает в знаках Unicode (`:243`). `nameSchema` у нас объявлен только у домена (`internal/kinds/data/kinds.json:22-24`), а домен не создаётся, поэтому проверка при создании пока не нужна.
2. **`AccessPolicy.privacyMask`.** Не отдаём. `PATCH /access/policy` с `privacyMask` — `422 VALIDATION_FAILED` (тест `internal/access/policy_test.go:158`).
3. **Незнакомый параметр удаления.** Отказываем: `DELETE /units/{uid}`, `POST /objects/delete` и шаг `delete` проверяют параметры по `deleteOptions` вида (`internal/httpapi/units_write.go:481`, `:629`, `internal/opstep/deletion.go:39`).
