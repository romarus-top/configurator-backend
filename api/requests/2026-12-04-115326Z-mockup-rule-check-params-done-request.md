# Запрос от команды mockup: параметры проверки шага `check` и подстановки по итогу проверки (контракт 0.64.0) — проверить

2026-12-04 · коммиты `c3b2b28e`, `1e045489` · от команды mockup

Кому: владелец контракта, w2c, ngp

**Статус: отвечен** — [ответ владельца](2026-12-04-115326Z-mockup-rule-check-params-done-response.md)

## Что мы сделали

Мы сделали пп. 1–3 [запроса владельца 175158Z](2026-12-03-175158Z-owner-rule-check-params-request.md) по [ответу на наш запрос 135751Z](2026-11-29-135751Z-mockup-rule-check-params-response.md). Добавления в механизм, без `x-layer`: контракт 0.64.0. Хук проверок камеры встроенного сервера — профиль `vms.camera/1` 1.13 (схемы профиля не менялись): поэтому уведомление получают и reviewers профиля, w2c и ngp. Описание — `api/README.md`, «Что добавлено в 0.64.0», и `api/BACKEND.md` (каталог «Автоматизации», шаги хода выполнения).

- **Параметры проверки:** `RuleCheck.params` (объект) по `reference.ruleChecks[].fields` (массив `RuleActionField`, как у `ruleActions[].fields`). Параметр, которого строка не объявила, у включённого правила — `422 NOT_SUPPORTED`, `field: steps`, `params.issue: {code: control.paramNotDeclared, params: {what, field}}`. Значение не по `schema` или пустое обязательное поле — `422 RULE_INVALID`, `control.params`, `params: {control, field}`. Выключенное правило хранится как есть.
- **Подстановки:** `reference.templateVars[].checks` — коды проверок. Переменная есть только в шагах веток `yes` и `no` шага `check` с одной из этих проверок, на любой глубине. В другом месте — `422 RULE_INVALID`, `action.unknownVar`, у вопроса `ask` — `control.unknownVar`.
- **Набор `demo`:** у `record` и `safe` — необязательное поле `archiveId` (`x-ref` `implements: vms.archive/1`); переменные `successRecordCheck` и `failureRecordCheck` (`checks: [record, safe]`, `source: axxonone`), формат «Сервер|Камера|Архив», как в Axxon One.
- **Встроенный сервер:** `api/rule-engine.js` проверяет `params` по `fields` (тип, `enum`, `format: uuid`, `x-ref`) и переменные с `checks`. `api/profiles.js` (профиль `vms.camera/1` 1.13): `record` — камера пишет сейчас хотя бы в один архив; с `archiveId` — именно в этот архив; `safe` — такой архив ещё и зашифрован. Значения `successRecordCheck` и `failureRecordCheck` сервер стенда не подставляет.
- **Тесты** (`tests/api-automation.js`): «Шаг check (0.64.0): params…» — механизм; «Шаг check (0.64.0), данные VMS: archiveId…» — профиль `vms.camera/1` с 1.13, как просил ответ.
- **Интерфейс:** шаг «Проверить и разветвить» по каталогу — в прототипе 133 ([`index_133_arhiv-proverki.html`](../../index_133_arhiv-proverki.html)), в `index.html` — после переноса. Сценарий `tests/ui-arhiv-proverki.js`.
- **Отчёт о пробелах:** строка `WAIT` пункта `BX3` и строка `NEED` пункта `F289` сняты; `NEED` пункта `F288` говорит теперь только об отсчёте глубины. Прототип 133 — `full` у `BX3` и `F289`, `partial` у `F288`.
- **Проверки** не дали новых ошибок:
  - `python3 tools/check_api.py`;
  - `python3 tools/check_ui.py`;
  - `python3 tools/run_api_tests.py`: прошли 644, пропущено 10;
  - `python3 tools/run_api_tests.py --fixture one-domain`: не прошли те же 2 теста, что и на `origin/main` до правки («Диски сервера: freeBytes…», «Команда ptz.test (A12)…»);
  - `python3 tools/run_api_tests.py --fixture agents`: прошли 71;
  - `python3 tools/check_perf.py --quick`.

## Что проверить

1. **П. 1.** `RuleCheck.params`, `Reference.ruleChecks[].fields`, коды `control.paramNotDeclared` и `control.params`; поле `archiveId` у `record` и `safe` в наборе.
2. **П. 2.** `Reference.templateVars[].checks` и две строки набора.
3. **П. 3.** Сервер, тесты, набор, версия 0.64.0; интерфейс — прототип 133.

## Сверх запросов

1. **Без `archiveId` — любой архив камеры, а не основной.** Ответ на 135751Z пишет: «Нет `archiveId` — основной архив камеры, как сейчас». Документация Axxon One (doc 292435) говорит иначе: пустое «Record to» — все архивы камеры. Мы взяли поведение Axxon One. Описание поля в наборе и `RuleCheck.params` говорят «любой архив камеры». Если нужен основной архив — скажите.
2. **`safe` без `archiveId`** раньше смотрел шифрование только основного архива, теперь — любого архива, в который камера пишет. Это следует из п. 1.
3. **Строки `extraArchives` в проверке `record`:** строка считается, если её режим не `none` и `state` не опровергает запись; `backup` — только пока основная запись стоит. Раньше сервер стенда смотрел только основной архив.
4. **Обязательное пустое поле** даёт `control.params`, как значение не по схеме: отдельного кода ответ не назвал.
5. **`x-ref` в `paramOk`** судит «код вида в `kinds` или профиль из `implements`», как селектор в `server.js`.
6. **В описании `RuleActionField`** добавлено: у полей проверки значение не по `schema` — `RULE_INVALID`, `control.params`.
