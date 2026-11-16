# Контракт consolem: ход операции, отмена и повтор, карточка через операции (прототип 1.2б)

**Вопросы:**

(а) Форма `payload` событий `operation.progress` и `operation.finished` в потоке: какие поля обязательны, когда каждое событие приходит, что сверяет `../consolem/tests/api-hardware.js:101-109` и другие тесты.

(б) Ответы `cancelOperation` и `retryFailedOperation`: коды, тело, состояние операции после вызова; что делает отмена с уже идущим шагом; что повторяет `retry-failed` и с каким id.

(в) Какие обязательные строки прототипа 1.1 меняют поведение, если карточка объекта WebUI начнёт сохранять правку через `POST /operations`, а не через `PATCH`; что при этом проверяет WebUI в ответе.

(г) Черновики запросов владельцу контракта в `api/requests/`:
- тот же `idempotencyKey` с другим телом запроса: какой код ждёт контракт (бакенд пока отвечает `422 VALIDATION_FAILED`);
- стопка отката общая для всех пользователей или своя у каждого: что следует из `revertOperation`/`redoOperation` и `GET /operations`.

**Для кого:** реализация 1.2. Поток E1 строит `payload` по (а). HTTP W2 строит ответы по (б). Манифест A1 и решение владельца В-51 опираются на (в). Запросы (г) уходят владельцу контракта.

**Заметка:** `docs/dev-notes/контракт-1.2б.md`; скрипт самопроверки — `docs/dev-notes/работа/contract_p12b_audit.py`

**capabilities прототипа:** операции 1.1 плюс `listOperations`, `createOperation`, `getOperation`, `cancelOperation`, `retryFailedOperation`, `revertOperation`, `redoOperation`; без `pauseOperation`/`resumeOperation`. Прогон `simulate_caps.py` — только если ответ на (в) его требует.

**Отправные точки:**
- `docs/dev-notes/контракт-1.2-групповые-операции.md:68-156` — `createOperation`, список, откат и повтор, запрос WebUI; `:197-201` — открытые вопросы.
- `docs/dev-notes/контракт-1.1-одна-правка.md` — строки 1.1 и раздел 7 (П-42 `idempotencyKey` у `patchUnit`).
- `../consolem/api/openapi.json:196-239` (`GET /operations`), `:10705-10808` (схема `Operation`).

**Ограничения:** pause/resume не исследовать (исключены, В-46). Черновики запросов — да, два, в формате `../consolem/api/requests/README.md`; строку для `api/requests/README-rows.md` не писать.

**Приёмка:**
- на каждый вопрос — ответ со ссылками `путь:строка` на consolem;
- количества — из вывода скрипта;
- самопроверка скриптом: расхождений 0;
- для (а) — пример `payload` каждого события; для (в) — таблица «строка 1.1 → что меняется → нужен ли `known_fail`».
