# Контракт consolem: групповые операции (прототип 1.2)

**Вопросы:**

1. Что бакенд обязан отдать для `createOperation` (`POST /operations`): схема запроса и ответа, поля `idempotencyKey`, `items`, `expectedVersions`; что значит каждый вид шага (`patch`, `folders`, `createUnit`); что значат поля ответа (`id`, `ok`, `failed`, `items[].state`, `items[].code`).
2. `GET /operations` — контракт списка: порядок, размер, срок хранения (50 последних, 7 суток по `BACKEND.md:117`); когда одиночная правка (`PATCH /units/{uid}` из 1.1) тоже попадает в `GET /operations`; формат объекта операции.
3. `POST /operations/{id}/revert` («Отменить») и `POST /operations/{id}/redo` («Повторить»): когда доступны, что возвращают, коды ошибок `409 NOT_REVERTIBLE` и его причины (`notLast`, `isRevert`, `expired`, `reverted`, `running`, `empty`, `stale`).
4. Путь правки из карточки WebUI: какой HTTP-запрос отправляется при нажатии кнопки «Изменить» в WebUI (`../consolem/index.html:7451`, `:15883`, `:37312`), чем он отличается от прямого `PATCH`; когда WebUI ждёт `createOperation` вместо `PATCH`.
5. Обязательные тесты приёмки 1.2 (`api-bulk.js`, строки `needs: ["createOperation", ...]` и связанные): перечень с кратким смыслом каждой строки и ссылкой `../consolem/tests/api-bulk.js:<строка>`.
6. `capabilities` прототипа 1.2: какие операции (`operations` и `features`) нужны, чтобы прошли выбранные строки тест-манифеста.

**Для кого:** архитектор и разработчик 1.2 — для ADR 009–011 (длительные операции, аренда, поколение), плана прототипа и кода `createOperation`, `GET /operations`, `revert`, `redo`.

**Заметка:** `docs/dev-notes/контракт-1.2-групповые-операции.md`; скрипт самопроверки — `docs/dev-notes/работа/contract_p12_audit.py`

**capabilities прототипа:** нужно выяснить по вопросу 6; как отправную точку — из заметки 1.1: `docs/dev-notes/контракт-1.1-одна-правка.md:50-100` (срез 1.1 и capabilities).

**Отправные точки:**
- `../consolem/api/BACKEND.md:110-130` — стопка операций, откат, повтор;
- `../consolem/tests/api-bulk.js` — все тесты файла (короткий файл, ~60 строк);
- `../consolem/index.html:7445-7460`, `:15878-15895`, `:37307-37320` — путь `POST /operations` из карточки WebUI;
- `docs/dev-notes/контракт-1.1-одна-правка.md:1-30` — результаты 1.1, откуда растёт 1.2;
- `../consolem/api/openapi.json` — схема операций (ищи по `createOperation`, `revertOperation`, `redoOperation`, `listOperations`).

**Ограничения:** не исследовать `deleteObjects` (`POST /objects/delete`) — это 1.3. Черновик запроса в `api/requests/` не нужен (вопросы к владельцу будут позже). Строки тестов `needs: ["deleteObjects"]` — только перечислить, не раскрывать детально.

**Приёмка:**
- на каждый вопрос — ответ со ссылками `путь:строка` на consolem;
- количества строк тестов — из вывода скрипта;
- самопроверка скриптом: расхождений 0;
- таблица строк `api-bulk.js`: строка, смысл, ссылка, `needs`;
- список данных без источника в NGP (что бакенд хранит сам — история, ключи идемпотентности, поколение, аренда).

<!-- Запуск: KIMI_AGENT=contract-analyst KIMI_EFFORT=high KIMI_TIMEOUT=1800 scripts/kimi-run.sh contract-p12 docs/dev-notes/работа/kimi-brief-contract-p12.md
Правила роли и форма заметки — в .kimi-code/agents/contract-analyst.md и навыке contract-research: в brief их не повторяй.
Раунд исправлений (тот же slug): только «Раунд N: замечания» — «заметка:строка → что сделать» — и приёмка. -->
