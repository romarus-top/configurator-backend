# Контракт consolem 0.90.0 для бакенда NGP

И1 этапа 0.13.4 задаёт семь вопросов о смене пина `dcdb7b64` → `0df3d9da`. Ответ предназначен для Claude и задач Т4, Т6 и Т7. Вопросы и действия этих задач записаны в `B/docs/plans/пин-0df3d9da.md:128-137` и `B/docs/plans/пин-0df3d9da.md:150-164`.

В ссылках `C/` — дерево `../consolem` на `0df3d9da`, `B/` — этот worktree, `N/` — `../ngp.axxon`. Прогноз относится к текущему бакенду до правок Т4 и Т7.

## 0. Краткий вывод

1. В API-наборе 6 новых тестов и 1 изменённый. Из 42 сочетаний теста и прототипа прогноз даёт 6 PASS, 13 FAIL и 23 SKIP. Во всех 6 прототипах неполна одна из 9 групп, «Архив камеры».
2. Из 6 свойств правил к объявлению подходит `operatorMenu`. `labels` хранятся, четыре остальных свойства отклоняются при попытке включить их поведение.
3. Из 13 полей политики кандидатами к объявлению служат 6. Ещё 4 поля хранятся или исполняются частично, 3 принимают только умолчания. Объявление списка и ограничение PATCH требуют согласовать прежние строки приёмки.
4. Режимы закрывают автоматические запуски через зоны NGP и дают `status.state: off` у включённого годного правила. Ручной запуск разрешён контрактом. При сбое применения зоны возможен разрыв между статусом и исполнением.
5. Оба теста подмены списков дают FAIL, когда их допускают условия запуска. Один лишь ответ `GET /reference` их не исправит.
6. `scheduleId` сейчас теряется при разборе роли. Контракт требует `422 NOT_SUPPORTED` для непустого значения. Все 3 новых теста расписания входа дают SKIP, включая проверку отказа.
7. `journalAudit` в текущем срезе объявлять рано. Флаг показывает отбор аудита и обещает аудит изменений API и обратную пагинацию. Проверка видимости `jexport` действует отдельно.

## 1. Новые и изменённые тесты

Скрипт берёт изменения `git diff dcdb7b64 0df3d9da -- tests/`, сравнивает объявления и тела тестов и учитывает изменение общей константы `REFERENCE_KEYS`. Слой у всех строк `mechanism`: в каждом файле задан слой по умолчанию, а префиксы из `api-access.js` к этим строкам не относятся. Условия ниже — из `needs` тестов. Загрузчик определяет их по исходному `GET /reference` и `GET /kinds`, до `makeEnv()` конкретного теста. `C/tests/api-access.js:1-9`, `C/tests/api-read.js:1-10`, `C/tests/api-rules.js:1-6`, `C/tests/harness.js:240-271`, `C/tests/harness.js:292-310`, `C/tests/harness.js:419-437`, `C/tests/harness.js:474-490`.

| Строка | Изменение | `needs` | Что проверяет |
|---|---|---|---|
| `C/tests/api-read.js:188` | Изменена зависимость от `REFERENCE_KEYS` | `getReference` | Допускает присутствие `ruleFields`. Сверяет белые списки ключей `reference` и `limits`, требует массив `ruleChecks`. Обязательность самого `ruleFields` здесь не проверяется. `C/tests/api-read.js:185-195`, `B/internal/caps/reference.go:83-111` |
| `C/tests/api-read.js:265` | Новая | `getReference` | Читает объявление. Частичную группу считает FAIL, `assist` и `assistTurn` сверяет парой. Первая неполная группа в наших срезах — архив без `getUnitPlayback`. `C/tests/api-read.js:252-278`, `B/internal/caps/caps.go:22-33` |
| `C/tests/api-access.js:416` | Новая | `feature:accessRoleSchedule`, `listSchedules` | Ставит расписание, проверяет сохранение при пропуске поля, в том числе при delete+set в одном пакете. `null` снимает привязку. Чужой UUID даёт `422 VALIDATION_FAILED`, встроенная роль — `409 BUILTIN`. `C/tests/api-access.js:416-444` |
| `C/tests/api-access.js:446` | Новая | `feature:accessRoleSchedule`, `listSchedules` | После допуска временно убирает флаг через сброс. Существующий и неизвестный UUID должны дать `422 NOT_SUPPORTED` с `field: scheduleId`. Обычная правка комментария проходит. `C/tests/api-access.js:446-460`, `B/internal/access/apply_validate.go:73-92` |
| `C/tests/api-access.js:462` | Новая | `feature:accessRoleSchedule`, `listSchedules`, `deleteSchedule` | Удаление даёт 204, заменяет ссылку роли на «Никогда», меняет версию прав и даёт одно `entity.changed` вида `access`. Ветка `409 IN_USE` с `params.usedBy` выполняется только при `env.builtin`, если «Никогда» отсутствует. `C/tests/api-access.js:462-487`, `C/tests/harness.js:138-142`, `B/cmd/configurator/main.go:125-140` |
| `C/tests/api-access.js:768` | Новая | `getAccessPolicy`, `patchAccessPolicy` | При списке только с `pwdMinLength` другое `lockAfterFails` даёт `422 NOT_SUPPORTED` и имя поля. Старое значение и новая длина 12 принимаются, длина перечитывается. `C/tests/api-access.js:768-776`, `B/internal/access/policy.go:285-298` |
| `C/tests/api-rules.js:37` | Новая | `kind:camera`, `createRule`, `updateRules` | Список только с `operatorMenu`. В create проверяет четыре отказа по имени поля и успешное создание с `operatorMenu: true`, `validForSec: 30`, `labels: []`. В update проверяет коды отказа по строкам для `mute` и `logOnly`, принимает `mute: null` и `logOnly: false`. Тело дополнительно вызывает `getRule`. `C/tests/api-rules.js:37-54`, `B/internal/rules/update.go:111-142` |

### Группы возможностей

Полная группа содержит все операции из столбца «Вместе». Для ассистента необходимы и feature `assist`, и операция `assistTurn`. Неполная группа имеет хотя бы один свой признак, включая необязательную операцию, и ей не хватает обязательного. Тест считает `listRules` и `listAccessUsers` общими операциями и исключает их из признаков начала группы. На этих срезах трактовка совпадает с интерфейсом. В React архив камеры требует `getUnitTimeline` и `getUnitPlayback`, поэтому группа скрыта даже там, где API-тесты шкалы допущены. У них свои `needs`. `C/api/BACKEND.md:531-546`, `C/tests/api-read.js:252-278`, `C/tests/harness.js:357-365`, `C/webui/src/core/kinds/declared.ts:9-53`.

| Прототип | Полные | Отсутствуют | Неполные | Состав |
|---|---:|---:|---:|---|
| 2.1 | 2 | 6 | 1 | Полные — выгрузка, поворот камеры. Отсутствуют ассистент, режимы, расписания, особые дни, поиск в сети, права. Архив камеры неполон |
| 3.1 | 3 | 5 | 1 | Полные — выгрузка, поворот камеры, поиск в сети. Отсутствуют ассистент, режимы, расписания, особые дни, права. Архив камеры неполон |
| 3.2 | 4 | 4 | 1 | Полные — выгрузка, поворот камеры, поиск в сети, права. Отсутствуют ассистент, режимы, расписания, особые дни. Архив камеры неполон |
| 3.3 | 4 | 4 | 1 | Полные — выгрузка, поворот камеры, поиск в сети, права. Отсутствуют ассистент, режимы, расписания, особые дни. Архив камеры неполон |
| 3.4 | 6 | 2 | 1 | Полные — выгрузка, поворот камеры, поиск в сети, права, режимы, расписания. Отсутствуют ассистент и особые дни. Архив камеры неполон |
| 4 | 6 | 2 | 1 | Полные — выгрузка, поворот камеры, поиск в сети, права, режимы, расписания. Отсутствуют ассистент и особые дни. Архив камеры неполон |

Базы заданы в `B/tests/acceptance/manifest.yaml:695`, `B/tests/acceptance/manifest.yaml:887`, `B/tests/acceptance/manifest.yaml:1088`, `B/tests/acceptance/manifest.yaml:1293`, `B/tests/acceptance/manifest.yaml:1567`, `B/tests/acceptance/manifest.yaml:1854`. В шапках 3.2, 3.3, 3.4 и 4 есть дополнительная операция `listAccessGroups`. Скрипт подтверждает, что она не влияет ни на группы, ни на прогноз строк. Объявления в коде совпадают с `capabilities` секции 4 манифеста. `B/internal/caps/caps.go:13-37`, `B/tests/acceptance/manifest.yaml:1870`.

## 2. Исполняемые свойства правила

Отсутствие `ruleFields` означает, что система исполняет весь список. Поле вне списка остаётся со значением «нет». Запись иного значения даёт `422 NOT_SUPPORTED` с именем поля или отказ у строки `updateRules`. `ratePerMinute` и `repeat` по-прежнему объявлены в `ruleStoredOnly`. Сейчас `PutRuleCatalog` такого списка не добавляет. `C/api/BACKEND.md:548`, `C/api/openapi.json:12296-12309`, `B/internal/caps/reference.go:89-111`, `B/internal/rulecomp/data/rule_catalog.json:26`.

| Свойство | Бакенд сейчас | Следствие |
|---|---|---|
| `operatorMenu` | Переводит флаг в `MacroMode.IsAddToMenu`. NativeBL переносит его в конфигурацию режима макроса. `B/internal/rulecomp/compile.go:18-32`, `N/BL/NativeBL/LogicService.cpp:3247-3270` | Кандидат к объявлению |
| `labels` | Принимает и хранит в Content, возвращает при чтении. Компилятор выбирает макрос, события, условия и команды без отбора серверов по меткам. `B/internal/rules/read.go:199-205`, `B/internal/rules/read.go:327-342`, `B/internal/rules/write.go:70-82`, `B/internal/rulecomp/compile.go:14-66` | Оставить вне списка. Новое непустое значение сейчас проходит эту проверку и расходится с контрактом |
| `logOnly` | Create/PUT и пакетная правка отклоняют `true`. `logOnlySince` входит в содержимое записи. Ветка `Run` лишь маркирует ответ после вызова запуска. `B/internal/rules/read.go:327-342`, `B/internal/rules/read.go:374-376`, `B/internal/rules/update.go:122-129`, `B/internal/rules/run.go:118-133`, `B/internal/rulecomp/check.go:35-37` | Оставить вне списка. Т7 отдельно сверяет непустой `logOnlySince` при `logOnly: false` с запретом образца. `C/api/server.js:1989-2001` |
| `mute` | Ответ содержит `mute: null` или старое сохранённое значение. `updateRules` отклоняет объект mute и принимает `null`. В create/PUT `mute` отсутствует в списке ключей Content, поэтому до поздней ветки `unsupportedField("mute")` дело не доходит. `B/internal/rules/read.go:199-213`, `B/internal/rules/read.go:327-338`, `B/internal/rules/read.go:377-378`, `B/internal/rules/update.go:130-136` | Оставить вне списка. Новый тест посылает объект только через `updateRules`. `C/tests/api-rules.js:39-54` |
| `validForSec` | Проставляет 30 при отсутствии. Допустимые по схеме значения, отличные от 30, дают `NOT_SUPPORTED`. Компилятор срока годности не задаёт. `B/internal/rules/read.go:362-372`, `B/internal/rulecomp/check.go:32-34`, `B/internal/rulecomp/compile.go:14-66` | Оставить вне списка |
| `runAsRoleId` | Отклоняет непустое значение, `null` проходит. Ручной запуск вызывает NGP с сессией вызывающего. `B/internal/rules/read.go:380-382`, `B/internal/rulecomp/check.go:41-43`, `B/internal/rules/run.go:80-101`, `B/internal/ngp/macros.go:77-87` | Оставить вне списка |

## 3. Исполняемые поля политики входа

`getAccessPolicy` и `patchAccessPolicy` обслуживают `GET/PATCH /access/policy`. Изменение проверяет право и `If-Match`, читает политику и при изменении пишет NGP или SharedKV. `version` — версия записи для ETag. Список `policyFields` относится к 13 настраиваемым полям. По контракту GET по-прежнему отдаёт поля вне списка со значением без требований, PATCH принимает прежнее значение и отклоняет другое. Правила логина дополнительно требуют `accessLoginRules`. `C/api/openapi.json:9435-9503`, `C/api/openapi.json:12127-12133`, `C/api/openapi.json:23292-23407`, `C/api/server.js:6073-6082`, `B/internal/httpapi/access.go:47-50`, `B/internal/httpapi/access.go:101-117`, `B/internal/access/write.go:151-214`.

| Поля | Чтение, запись и исполнение |
|---|---|
| `pwdMinLength`, `pwdComplexity` | Читаются и записываются в NGP. Бакенд проверяет длину, букву и цифру и отсутствие логина в пароле по настройке при `applyAccess`. Проверки NGP могут быть строже, сопоставление значений принято в В-142. `B/internal/access/policy.go:79-99`, `B/internal/access/policy.go:285-292`, `B/internal/access/apply_validate.go:365-385`, `B/docs/dev-notes/ngp-ответы-3.2.md:510-514` |
| `pwdage` | Читает и пишет срок в NGP, где он применяется. Синхронизация с устаревшим `/settings` проверяется отдельным тестом и требует операций `getSettings` и `patchSettings`, которых в срезе нет. `B/internal/access/policy.go:98-101`, `B/internal/access/policy.go:285-289`, `B/docs/dev-notes/ngp-ответы-3.2.md:514`, `C/tests/api-access.js:821-841`, `B/internal/caps/caps.go:13-34` |
| `lockAfterFails`, `lockMinutes`, `clientIpAllow` | Читаются и записываются в настройки NGP. NGP применяет порог, длительность и IP-фильтры. Нулевой срок у NGP приводит к выключению пользователя, а представление бессрочной блокировки отличается от контракта. Это отдельное ограничение существующей реализации. `B/internal/access/policy.go:100-110`, `B/internal/access/policy.go:285-312`, `B/docs/dev-notes/ngp-ответы-3.2.md:515-519`, `B/docs/dev-notes/ngp-ответы-3.2.md:527-531`, `C/api/BACKEND.md:363` |
| `pwdHistory` | Читается и записывается в NGP, который сам проверяет повтор. При отказе NGP бакенд не обеспечивает `422 PASSWORD_POLICY` с `params.reason: history`. В-137 уже отражён в манифесте. `B/internal/access/policy.go:98`, `B/internal/access/policy.go:286`, `B/internal/access/apply_validate.go:365-385`, `B/tests/acceptance/manifest.yaml:2056`, `C/tests/api-access.js:843-863` |
| `singleLogon` | Маппится на `forbid_multiple_user_sessions`. NGP отклоняет новый вход, тогда как контракт требует закрыть прежний сеанс. `B/internal/access/policy.go:87-105`, `B/internal/access/policy.go:293-295`, `B/docs/dev-notes/ngp-ответы-3.2.md:517`, `C/api/openapi.json:23360-23364` |
| `rememberMe` | Чтение и запись `allow_remember_me_feature` подтверждены. Исполнение поведения «Запомнить меня» в пути входа этого бакенда не подтверждено. `B/internal/access/policy.go:100-105`, `B/internal/access/policy.go:296-299`, `B/internal/httpapi/devlogin.go:297-345`, `B/docs/dev-notes/ngp-ответы-3.2.md:518`, `C/api/openapi.json:23365-23369` |
| `twoFactor` | Хранит `admins` в SharedKV и возвращает при GET. Проверки второго фактора нет. `B/internal/access/policy.go:44-64`, `B/internal/access/policy.go:190-204`, `B/internal/access/write.go:179-195`, `C/api/openapi.json:23397-23405` |
| `loginMinLength`, `loginMinDigits`, `loginNotRoleName` | Возвращает `0`, `0`, `false`. Для отличных от них допустимых по схеме значений уже выдаёт `422 NOT_SUPPORTED`. `B/internal/access/policy.go:89-111`, `B/internal/access/policy.go:218-228`, `B/internal/access/policy.go:261-269`, `C/api/openapi.json:23378-23396` |

Для Т7 важна совместимость с прежними тестами. Тест 2FA ждёт запись `admins` с 200. Тест отсутствующих требований к логину в одном PATCH проверяет умолчания и просит записать `pwdHistory: 3` с 200. Их `needs` не учитывают `policyFields`. При обязательном отказе по обоим полям прежние ожидания нужно разложить с владельцем контракта. `C/tests/api-access.js:811-819`, `C/tests/api-access.js:903-914`, `C/api/openapi.json:12127-12133`.

## 4. Режимы, состояние и запуски

Контракт требует закрыть автоматические запуски по событию и расписанию, показать `off` и `modeId`. `POST /rules/{id}/run` разрешён, пока режим действует. Тест подаёт сигнал датчика через `/test/events`, допускает отсутствие запуска или запись полностью пропущенного запуска, проверяет выборочное выключение и возобновление в «Обычной работе». Ему объявлены `type:sensor` и `clock`, тело использует историю запусков. `C/api/BACKEND.md:286-290`, `C/api/BACKEND.md:545-546`, `C/api/openapi.json:15818-15838`, `C/tests/api-automation.js:1307-1337`, `B/tests/acceptance/manifest.yaml:25`.

- **Статус.** `GetModeCurrent` вычисляет активный режим по снимку. `main` связывает тот же источник с чтением правил. Для включённого годного правила `ruleStatus` отдаёт `off`, причину с именем режима и `modeId` при `off.all` или совпадении `off.ruleIds`. При выключенном правиле статуса нет. `refused`, отсутствие индекса или ошибка проверки правила имеют приоритет. Ошибка чтения режима логируется и даёт чтение без режима. `B/internal/schedules/current.go:30-50`, `B/cmd/configurator/main.go:142-151`, `B/internal/rules/read.go:187-196`, `B/internal/rules/read.go:213-267`.
- **Автоматические запуски.** Компилятор ставит для события и расписания `MacroMode_TimeZone` с зоной правила. `schedule.Inputs.Gate` исключает интервалы активного режима из этой зоны. Исполнитель пишет зоны через `ChangeTimeZones` и перечитывает их. NGP проверяет активность зоны перед исполнением макроса, пришедшего от события. По расписанию используется отдельная зона начала, при этом макрос остаётся под общим затвором. `B/internal/rulecomp/compile.go:15-54`, `B/internal/schedule/gate.go:10-38`, `B/internal/schedule/gate.go:46-57`, `B/internal/schedexec/desired.go:33-61`, `B/internal/schedexec/executor.go:345-379`, `N/BL/LogicServer/MacrosManager.cpp:99-128`.
- **Ручной запуск.** `Run` проверяет запись и годность, затем вызывает `LaunchMacro` без проверки активного режима. NativeBL передаёт запуск от пользователя, `MacrosManager` ставит `MIT_Manual`, который проходит мимо проверки зоны для событий. Это соответствует правилу контракта о ручном запуске. `B/internal/rules/run.go:92-121`, `B/internal/rules/run.go:205-227`, `N/BL/NativeBL/LogicService.cpp:1441-1456`, `N/BL/LogicServer/LogicServer.cpp:141-146`, `N/BL/LogicServer/MacrosManager.cpp:659-677`, `N/BL/LogicServer/MacrosManager.cpp:99-120`, `C/api/BACKEND.md:290`.
- **Прежние пробы.** П-С-138 подтвердил на NGP закрытие запуска по расписанию. П-С-139 через два экземпляра бакенда подтвердил `off`, отсутствие запуска по событию, ручной запуск при активном режиме и возобновление по событию после снятия режима. `B/docs/dev-notes/проверки-на-стенде.md:329-330`.
- **Граница гарантии.** Переключение пишет желаемый режим, ждёт продвижения `appliedAt` и при ошибке ожидания пишет предупреждение. Успешный ответ возможен до подтверждения зоны. При просрочке, сбое записи зон или чтения режима фактический запуск и `state: off` могут разойтись. Для 104551Z исполнение режимов подтверждено по коду, гарантия без окна при сбоях не подтверждена. `B/cmd/configurator/main.go:224-228`, `B/internal/schedules/current.go:42-50`, `B/internal/schedules/service.go:64-72`, `B/internal/schedexec/executor.go:123-148`, `B/internal/schedexec/executor.go:355-378`.

## 5. Подмены справочника при сбросе

`makeEnv` передаёт `fixturePatch` в `POST /test/reset`. Ответ, отличный от 200, завершает тест до проверок записи. У эталона фильтры реально читают списки из справочника. `C/tests/harness.js:118-142`, `C/api/server.js:1989-2001`, `C/api/server.js:6073-6082`.

| Стенд бакенда | `reference.ruleFields` | `reference.access.policyFields` |
|---|---|---|
| Реальный NGP | `parseStandPatch` допускает ограниченный каталог и `capabilities.features`. `ruleFields` в перечне отсутствует. Сброс даёт `422 VALIDATION_FAILED`, поле `fixturePatch` | Вложенный `reference.access` отклоняется тем же разбором до PATCH. `B/internal/standreset/kv.go:138-145`, `B/internal/standreset/kv.go:427-452`, `B/internal/standreset/kv.go:498-502`, `B/internal/httpapi/testsupport.go:339-350` |
| Поддельный NGP | Патч сливается с JSON набора, список не попадает в типизированный каталог. Даже при успешном сбросе `labels: ["x"]` не получает нужный отказ | Тип справочника подделки читает `passwordPolicy`, а `policyFields` отбрасывается. PATCH остаётся под обычной проверкой и принимает допустимое новое `lockAfterFails`. `B/cmd/configurator/main.go:74-82`, `B/tests/fakengp/control.go:230-241`, `B/tests/fakengp/fixture.go:255-263`, `B/tests/fakengp/fixture.go:365-396`, `B/internal/rulecomp/catalog.go:19-34`, `B/internal/rules/read.go:327-342`, `B/internal/access/policy.go:285-298` |

Т7 нужно сверить обе стороны одной подмены: объявление и проверки записи. Статический `ruleFields: ["operatorMenu"]` совпадёт с положительной частью теста правил. Тест политики задаёт более узкий набор и требует, чтобы на время сброса он сужал реальное поведение PATCH. Одна правка `internal/caps` не меняет ни этот путь, ни допуски сброса. `C/tests/api-rules.js:37-54`, `C/tests/api-access.js:768-776`, `B/internal/httpapi/reference.go:27-49`, `B/internal/httpapi/reference.go:56-78`, `B/internal/access/write.go:151-181`.

## 6. Расписание входа роли

При отсутствии `accessRoleSchedule` непустой `scheduleId` должен давать `422 NOT_SUPPORTED`. При объявлении возможности требуется `listSchedules`, неизвестный UUID даёт `422 VALIDATION_FAILED`, опущенное поле сохраняет прежнее значение, `null` снимает привязку. Правило удаления со сменой версии, событием и запасным «Никогда» описано отдельно. `C/api/openapi.json:3996-4023`, `C/api/openapi.json:11103-11110`, `C/api/openapi.json:12514`, `C/api/BACKEND.md:134`, `C/tests/api-access.js:416-487`.

Сейчас `ApplyRequest` оставляет значение изменения в JSON, а `applyChanges` разбирает роль обычным `json.Unmarshal` в `ContractRole`. В структуре есть только прежнее целочисленное поле расписания `loginSchedule`. Разбор его теряет и продолжает обработку. Для иначе допустимой правки получится 200 без этого поля. Отдельный отказ по старому `loginSchedule` от этого не защищает. Код удаления расписания связывает его с правилами и режимами, связки с ролью в точках обратного вызова нет. `B/internal/httpapi/access.go:28-34`, `B/internal/access/apply_types.go:12-25`, `B/internal/access/ngpmap.go:14-38`, `B/internal/access/apply_validate.go:73-92`, `B/internal/access/apply_validate.go:319-324`, `B/internal/access/model.go:20-43`, `B/cmd/configurator/main.go:125-140`.

Сценарий «без возможности» снимает флаг только после допуска. Все текущие срезы пропускают строку. Объявление возможности ради допуска было бы обещанием исполнять вход по расписанию. Исправление потери поля и тест, который реально допускается на срезе без возможности, нужны отдельно. `C/tests/api-access.js:446-460`, `C/tests/harness.js:419-437`, `C/tests/harness.js:474-490`, `B/internal/caps/caps.go:31-37`.

## 7. Аудит журнала

`journalAudit` — необязательный флаг. При объявлении React добавляет «Аудит» в простой список категорий при `listJournal` без `journalSearch`, и контракт обещает запись каждого успешного изменения API с автором, адресом, операцией, методом и путём, для PUT/PATCH — с перечнем изменённых значений. Также обещана обратная пагинация `prevCursor`. `offset` описан как необязательный в абзаце о пагинации. `actor` обязателен и без флага по более свежему правилу 0.14.0 и отдельному тесту, хотя описание перечисления `Feature` ещё говорит иначе. `C/api/BACKEND.md:196-202`, `C/api/openapi.json:12538`, `C/tests/api-journal.js:53-62`, `C/webui/src/sections/journal/Filters.tsx:29-42`, `C/api/requests/2026-12-16-120547Z-owner-optional-parts-request.md:50-56`.

В срезе 4 бакенд читает историю NGP, подставляет автора «система», если источник его не указал, и пишет `jexport`. Модель страницы содержит только прямой `nextCursor`. Общий аудит `api.<operationId>` с изменениями отсутствует. `Reference` подставляет `caps.Features` поверх встроенного набора, в этом списке нет флага. Три API-строки аудита и обратных страниц дополнительно требуют `journalSearch`, которого тоже нет. Одно добавление `journalAudit` создаст обещание по контракту, а все три строки по-прежнему получат SKIP. `B/internal/caps/caps.go:33-37`, `B/internal/caps/reference.go:74-86`, `B/internal/journal/project.go:57-75`, `B/internal/journal/reader.go:48-55`, `B/internal/httpapi/journal_export.go:117-130`, `B/internal/httpapi/journal_export.go:225-232`, `C/tests/api-journal.js:155-219`.

Тест CSV имеет свои условия `listJournal`, `exportJournal` и ищет `jexport` одним чтением среди новых записей. По замеру запись появляется через 0,85–1,5 с. РВ-2 остаётся применимым. Три флага выгрузки из запроса уже объявлены, поэтому со стороны `features` видео, кадр архива и несколько камер доступны. `C/api/BACKEND.md:197`, `C/tests/api-journal.js:221-247`, `B/docs/dev-notes/приёмка-4-находки.md:27`, `B/docs/plans/пин-dcdb7b64.md:191`, `B/internal/caps/caps.go:36-37`.

## 8. Количества, самопроверка и ревизии

Команда из корня worktree:

```sh
python3 docs/dev-notes/работа/contract_pin_0df3d9da_audit.py > docs/dev-notes/работа/contract_pin_0df3d9da_audit.out.txt
```

Проверка читает тесты и схемы через `git show`, считает группы по BACKEND.md и правилам API-теста, сверяет прогноз по шапкам баз и `capabilities` манифеста. Прогноз PASS/FAIL после допуска основан на статическом разборе. Текущие статусы приёмки и новые прогоны образца здесь не измерены. Применены только чтение исходников и аудит заметки.

| Источник | Ревизия и рабочее дерево |
|---|---|
| consolem | Отсоединённый HEAD `0df3d9da`, чистый. Схема 0.90.0 введена в `22f1e102`. В целевой схеме 122 пути, 161 операция, 238 схем. Те же количества у исходной 0.85.0 |
| configurator-backend | `codex/contract-pin-0df3d9da`, `cb67dd2e`, до заметки рабочее дерево чистое. Старый пин в `B/api/PIN:1-2` и `B/tests/acceptance/manifest.yaml:3` |
| NGP | `task/PMD-6407_configurator_backend`, `034b26a5`, чистый. Прочитан код уже существующего затвора и ручного запуска |
| W2C | `main`, `81244832`, рабочее дерево с локальными изменениями. В выводах не использован |

Самопроверка дала 40 опор, 200 уникальных ссылок и 0 расхождений. При разборе сопоставлены `needs` с фактическими вызовами и отдельно проверены пути сброса с реальным и поддельным NGP. Отличие `listAccessGroups` в шапках и манифесте проверено на влияние на все прогнозы.

## 9. Итог для планировщика

### Т4. Переходы строк манифеста

Это прогноз для перечисленных прототипов на их срезах. Ссылки ведут к началу строки теста. Мотивировки — в разделах 1–7.

| Строка теста | 2.1 | 3.1 | 3.2 | 3.3 | 3.4 | 4 | Действие |
|---|---|---|---|---|---|---|---|
| `C/tests/api-read.js:188` | PASS | PASS | PASS | PASS | PASS | PASS | Сохранить прежнюю запись и её статус |
| `C/tests/api-read.js:265` | FAIL | FAIL | FAIL | FAIL | FAIL | FAIL | Зафиксировать `known_fail` в затронутых срезах по РВ-6. После ответа владельца повторить прогон |
| `C/tests/api-access.js:416` | SKIP | SKIP | SKIP | SKIP | SKIP | SKIP | Оставить вне `required` до поддержки `accessRoleSchedule` |
| `C/tests/api-access.js:446` | SKIP | SKIP | SKIP | SKIP | SKIP | SKIP | Оставить вне `required`. Для проверки отказа на текущем срезе нужно другое условие допуска и исправление потери поля |
| `C/tests/api-access.js:462` | SKIP | SKIP | SKIP | SKIP | SKIP | SKIP | Оставить вне `required`. Случай `409 IN_USE` входит в эту строку, отдельной строки в дельте нет |
| `C/tests/api-access.js:768` | SKIP | SKIP | FAIL | FAIL | FAIL | FAIL | По факту П0 разложить FAIL до Т7. После поддержки подмены и ограничений PATCH подтвердить PASS и добавить принятую строку в `required` 4 |
| `C/tests/api-rules.js:37` | SKIP | SKIP | SKIP | FAIL | FAIL | FAIL | По факту П0 разложить FAIL до Т7. После поддержки подмены и запрета непустых `labels` подтвердить PASS и добавить принятую строку в `required` 4 |

В §4.1 плана начало проверки расписания входа следует заменить на SKIP во всех срезах. Для `policyFields` важны обе операции. Для `ruleFields` в `needs` также входит камера. Отметить отдельные старые строки политики, которые затронет отказ полям вне списка. `B/docs/plans/пин-0df3d9da.md:56-65`, `C/tests/api-rules.js:54`, `C/tests/api-access.js:444-487`, `C/tests/api-access.js:776`, `C/tests/api-access.js:811-819`, `C/tests/api-access.js:903-914`.

### Т7. Списки к объявлению

- `reference.ruleFields` — `operatorMenu`. Для полей вне списка Т7 сверяет отказы записи и сохранение допустимых умолчаний. `C/api/openapi.json:12304-12309`, `B/internal/rulecomp/compile.go:18-32`.
- `reference.access.policyFields` — `pwdMinLength`, `pwdComplexity`, `pwdage`, `lockAfterFails`, `lockMinutes`, `clientIpAllow`. Это поля с исполняемым поведением. Для `lockMinutes: 0` сохранить оговорку о бессрочной блокировке NGP. У остальных полей с текущей записью потребуется согласовать отклонение нового значения и выдачу нейтрального значения. `C/api/openapi.json:12127-12133`, `B/internal/access/apply_validate.go:365-385`, `B/internal/access/policy.go:285-312`, `B/docs/dev-notes/ngp-ответы-3.2.md:511-519`.
- Режимы объявлены с 3.4. Автоматический затвор и статус `off` существуют, ручной запуск предусмотрен контрактом. Граница ожидания применения — отдельный открытый вопрос. `C/api/BACKEND.md:286-290`, `B/internal/rulecomp/compile.go:29-54`, `B/internal/rules/read.go:239-244`, `B/internal/schedules/service.go:64-72`.

### Т6. Тезисы ответов

- **090146Z, mockup.** Бакенд 3.3/4 исполняет обычные правила, `start: work` и `runWork` не объявляет. Снятые части 0.86/0.87 не нужны текущему срезу. По прежнему П0 строки работ получили SKIP. `B/docs/dev-notes/приёмка-пин-dcdb7b64-находки.md:37-41`. Владельцу контракта передать вопрос о двух разных схемах под 0.85.0 и явном условии для обычного `runWork`. По РВ-2 просить искать свежую `jexport` повторным чтением в пределах срока. `C/api/requests/2026-12-16-090146Z-mockup-contract-085-rollback-done-request.md:10-27`, `C/tests/api-agents.js:369-443`, `C/tests/api-journal.js:242-247`, `B/internal/rulecomp/data/rule_catalog.json:2-29`, `B/docs/dev-notes/контракт-пин-dcdb7b64.md:205-211`, `B/docs/dev-notes/приёмка-4-находки.md:27`.
- **104551Z, владелец контракта.** Расписания и режимы есть с 3.4. Для режимов бакенд вычисляет выключение по `ObjectMode.off` и использует штатный механизм зон NGP. Для принятого автоматического затвора менять NativeBL не потребовалось. Особые дни и ассистент вне 0.13.x по плану. Уточнить допустимую задержку применения зоны после переключения и при отказе NGP. `C/api/requests/2026-12-16-104551Z-owner-capability-groups-request.md:13-31`, `B/docs/plans/пин-0df3d9da.md:155-158`, `B/internal/schedule/gate.go:46-57`, `B/internal/schedexec/executor.go:345-379`, `N/BL/LogicServer/MacrosManager.cpp:99-120`.
- **120547Z, владелец контракта.** Обязательный минимум есть. Полностью объявлены выгрузка и поворот, с 3.1 — поиск, с 3.2 — права, с 3.4 — расписания и режимы. По РВ-6 просить перенести `getUnitPlayback` в необязательные операции архива, чтобы консоль открывала шкалу и забор с 2.1. Срез 3.3 уже объявляет правила, 3.2 — политику. Перечни полей приведены для Т7. У `logOnly` и `mute` текущего исполнителя нет, вопрос о будущей поддержке остаётся за владельцем. `journalAudit` отложен, три флага выгрузки уже есть. Передать пробел по проверке `scheduleId` у систем без флага. `C/api/requests/2026-12-16-120547Z-owner-optional-parts-request.md:13-56`, `C/api/BACKEND.md:547-548`, `B/docs/plans/пин-0df3d9da.md:184-190`, `B/internal/caps/caps.go:13-37`.

### Открытые вопросы

- **Владелец контракта consolem.** Сделать ли воспроизведение необязательным для группы архива по РВ-6. Согласовать допуск проверки `422` с отсутствующим `accessRoleSchedule` и корректировку прежних тестов политики с частичным `policyFields`. Уточнить согласованное описание `actor` и `offset` для `journalAudit`. Вопросы о номере 0.85.0, допуске обычного `runWork` и задержке `jexport` входят в 090146Z.
- **Владелец бакенда.** Согласовать переход существующих записей `labels` и политики при запрете новых значений, и необходимость исправить `scheduleId` в работе вне Т7. Проверить, достаточны ли для объявления режимов гарантии применения зон при отказе и через два экземпляра. Отдельно определить контрактную границу известных различий NGP по сложности пароля, виду бессрочной блокировки и истории. Поведение `rememberMe` при входе остаётся непроверенным.
