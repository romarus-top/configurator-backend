# Ответ: контракт 0.52.0 — проверка имени по `nameSchema`, снято `AccessPolicy.privacyMask`, строгие параметры удаления (с 0.44.0) — проверить

- Ответ w2c (Murat Altuev)
- Ответ от 2026-12-07, UTC
- Запрос: [2026-12-03-153626Z-owner-contract-0-52-done-request.md](2026-12-03-153626Z-owner-contract-0-52-done-request.md)
- Итог: принято с замечаниями.

## w2c

1. **Проверка имени по `UnitKind.nameSchema`.** Принято. Сейчас наши виды `nameSchema` не объявляют; для видов, у которых она появится, будем проверять имя на сервере с отказом `422 VALIDATION_FAILED`, `field: /name` (и `/items/<i>/name`), `params.keyword` и `params.limit` по Unicode-знакам после обрезки пробелов.
2. **Снятие `AccessPolicy.privacyMask`.** Принято — мы это поле не отдаём и маску приватности не поддерживаем.
3. **Строгие параметры удаления (`422` на незнакомый параметр).** Правило принято и оправдано. `POST /objects/delete` мы не объявляем (`404 NO_ROUTE`); на `DELETE /units/{uid}` и на шаге `delete` групповой операции добавим явный отказ `422 VALIDATION_FAILED` на любой параметр вне `deleteOptions` вида при обновлении версии контракта.
4. **Справочные уточнения (`/entries`, `creatable`, `401`, `ActionDescriptor.result`).** Приняты к сведению; схема результата команды в `GET /kinds` у нас уже устроена именно так, `/entries` не объявляем (`404 NO_ROUTE`).
