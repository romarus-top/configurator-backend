---
status: superseded by ADR-006
date: 2026-11-14
deciders: владелец проекта (вид хранилища до ответа Н-15, профиль vms.webserver/1), архитектор бакенда
consulted: аналитик контракта (docs/dev-notes/контракт-0.1-дерево.md), исследователь NGP (docs/dev-notes/ngp-ответы-0.1.md)
informed: координатор, разработчики бакенда
---

# ADR-016: Минимальная таблица видов 0.1 — тип NGP → вид консоли, вид → профили и белый список свойств как данные в коде

Сокращения: `P` = `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`, `NBL` = `../ngp.axxon/BL/NativeBL`.

## Context and Problem Statement

Класс системы: прикладной сервис.

Полная таблица видов (схемы, диапазоны, `GET /kinds`) — прототип 0.2 и ADR-006 (`prompts/разработка-бакенда-конфигуратора.md:137`). Но 0.1 уже не обходится без её части:

* WebUI при старте читает домены, серверы, папки, хранилища и тома через `/units?implements=…` (`../consolem/index.html:5132-5148`). Тест «Страницы: отбор только по implements…» требует `vms.camera/1`, `vms.folder/1`, `vms.archive/1` (`../consolem/tests/api-pages.js:66-98`).
* Без `GET /kinds` WebUI узнаёт вид по коду, поэтому коды `domain`, `server`, `folder`, `camera`, `det`, `volume`, `archive.*` должны совпадать с кодами набора (`../consolem/index.html:4117-4124`).
* Поиск `q` без `fields` ищет по имени, короткому имени и свойствам с `x-search` (`../consolem/api/openapi.json:5462`). У камеры набора это `identifier`, `ip`, `model`, `short`, `vendor` (вывод скрипта ниже).
* Схемы `Unit`, `UnitBrief`, `TreeNode` закрыты (`additionalProperties: false`): лишнее поле ломает строку «Ответы соответствуют openapi.json» (`docs/dev-notes/контракт-0.1-дерево.md:158-163`).
* NGP отдаёт объекты типами `Domain`, `Node`, `DeviceIpint`, `MultimediaStorage`, `ArchiveVolume`, `ArchiveContext`, `AVDetector` (`docs/dev-notes/ngp-ответы-0.0.md`, Н-1; `docs/dev-notes/ngp-ответы-0.1.md:95-102`, `:187-191`) и группы `GroupManager` вне `ListUnits` (`docs/dev-notes/ngp-ответы-0.1.md:21`).

```text
$ python3 -c "…kinds набора: x-search…"   # tests/fakengp/data/one-domain.json
camera x-search ['identifier', 'ip', 'model', 'short', 'vendor'] secret ['password']
volume secret ['password', 'secret']
server implements ['vms.server/1', 'vms.webserver/1']
```

Вопрос: где и в какой форме бакенд 0.1 держит соответствие «тип NGP → вид», «вид → профили» и «свойство NGP → свойство консоли».

## Decision Drivers

* 0.1 не ждёт 0.2: шаг дерева важнее полноты (`prompts/разработка-бакенда-конфигуратора.md:260`).
* Таблица должна вырасти в ADR-006 без переписывания индекса и обработчиков.
* Решение 4.2.5: не объявлять `vms.webserver/1` (`prompts/разработка-бакенда-конфигуратора.md:72`).
* Секреты не уходят в WebUI (ADR-018): что не названо в таблице, не копируется.

## Considered Options

* А. Статическая таблица в пакете `internal/kinds` (данные Go), проверяемая тестом против `kinds` набора `one-domain`.
* Б. Читать `kinds` из встроенной копии набора `one-domain.json`.
* В. Сразу полная таблица видов ADR-006 со схемами.

## Decision Outcome

Выбран вариант «А», потому что он даёт 0.1 ровно нужное, а тест против набора ловит расхождение кодов и профилей.

**Тип NGP → вид консоли (0.1).**

| Источник NGP | Вид | Родитель в консоли | Примечание |
|---|---|---|---|
| `Domain` (`ListUnits([])`) | `domain` | `null` | группа `Default` — тот же домен (К-7) |
| `Node` под доменом | `server` | `null`, `domainId` — домен | `allocated: true` для каждого узла домена; нераспределённые — Н-12, прототип 0.1б |
| `Group` кроме `Default` | `folder` | группа-родитель; `null`, если родитель `Default` | `NBL/ConfiguratorUtils.cpp:22`, `NBL/GroupManager.cpp:409-413` |
| видеоканал `domain.Camera` | `camera` | `null` | идентичность и связи — ADR-017 |
| `AVDetector` под узлом | `det` | камера по `traits.camera_ref` | `NBL/DetectorConfigurator.cpp:3139` |
| `MultimediaStorage` под узлом | `archive.local` (временно) | сервер-узел | вид `archive.network/backup/edge/incidents` — Н-15, прототип 0.1б |
| `ArchiveVolume` под хранилищем | `volume` | хранилище | `NBL/ArchiveConfigurator.cpp:1913-1950` |
| `ArchiveContext` | не объект консоли | — | только связь «камера → хранилище» (`archiveId`, `extraArchives`, `noRecord`) |

`AppDataDetector`, `Replication`, встроенные `Detector`, потоки и `EmbeddedStorage` в 0.1 в индекс не входят: тестам 0.1 они не нужны, а потоки — объекты карточки (0.2).

**Вид → профили.** Копия `implements` из `kinds` набора `one-domain` (`../consolem/api/fixtures/one-domain.json`, раздел `kinds`) для видов таблицы выше. Исключение — у `server` нет `vms.webserver/1` по решению 4.2.5 (противоречие П-27).

**Свойства (белый список).** В `Unit.properties` попадают только перечисленные свойства:

| Вид | Свойство консоли | Источник NGP |
|---|---|---|
| `camera` | `identifier` | `Camera.display_id` |
| `camera` | `ip`, `port`, `vendor`, `model` | `Camera.ip_address`, `port`, `vendor`, `model` (`P/domain/Domain.proto:331-335`) |
| `camera` | `enabled` | `Camera.enabled` (`P/domain/Domain.proto:365`) |
| `camera` | `serverId` | узел устройства `Camera.device_id` по индексу (без разбора uid, ADR-015) |
| `camera` | `archiveId`, `extraArchives` | `ArchiveContext.camera_ref` хранилищ; какой из них основной — Н-16 |
| `server` | `allocated` | `true` для узла домена |
| `archive.*` | `retentionDays`, `storage` | `day_depth`, `storage_type` (`NBL/ArchiveConfigurator.cpp:917-929`) |
| `det` | `enabled` | `status` укороченного детектора (`NBL/DetectorConfigurator.cpp:3066-3091`) |

`short` камеры не выводится: источника нет (Н-9, дополнение). Скрипт показал, что на строках теста поиска поле `short` ничего не добавляет (`docs/dev-notes/работа/plan_p01_fixture_checks.out.txt`, раздел 1).

**Наблюдаемое.** У сервера `status.observed.disks: []`, потому что без массива WebUI падает при старте (`../consolem/index.html:4311-4321`), а источник дисков не найден (Н-17, К-6). Связь `status.link` и `fault` в 0.1 не выводятся (Н-14).

**Поиск.** Поля `q` без `fields`: `name` и свойства с `x-search` в таблице выше (`identifier`, `ip`, `vendor`, `model`); `uid` — только целиком.

### Consequences

* Good, because 0.1 проходит отборы `implements` и `kind` без `/kinds`.
* Good, because белый список не даёт пройти в WebUI ни одному свойству, которое никто не проверял, в том числе `password`.
* Good, because в 0.2 таблица становится частью ADR-006: формат данных Go остаётся, добавляются схемы.
* Bad, because все хранилища в 0.1 — `archive.local`. Строка «Страницы: отбор только по implements…» требует хранилище `archive.incidents` и до ответа Н-15 падает (`../consolem/tests/api-pages.js:93-97`, К-6).
* Bad, because `disks: []` утверждает «дисков нет», хотя источник неизвестен. WebUI покажет пустой список дисков.
* Bad, because таблица дублирует `implements` набора; тест сверки ловит расхождение только против набора пина, а не против будущего `/kinds`.

### Confirmation

1. `TestImplementsMatchFixtureKinds` (задача 0.1-B2): для каждого вида таблицы `implements` равен `kinds[].implements` набора, кроме `vms.webserver/1`.
2. `TestOnlyAllowlistedPropertiesPass`: свойство NGP вне таблицы (в том числе `password`, `user`) не попадает в `Unit.properties`.
3. Строка приёмки «Ответы соответствуют openapi.json» — `PASS` в 0.1а.
4. Ревью: в `internal/index` и `internal/httpapi` нет литералов кодов видов вне `internal/kinds`.

## Pros and Cons of the Options

### А. Статическая таблица в `internal/kinds`

* Good, because ровно нужное 0.1 и проверяется тестом.
* Bad, because ручная копия `implements` набора.

### Б. `kinds` из встроенного набора

* Good, because копии нет.
* Bad, because бакенд на настоящем NGP зависит от тестового набора consolem; набор не знает типов NGP, и таблица «тип → вид» всё равно нужна в коде.

### В. Полная таблица ADR-006 сразу

* Good, because 0.2 не переделывает.
* Bad, because схемы, диапазоны и `PropertyDescriptor` → JSON Schema — самая долгая часть этапа 0 (`notes/11-единый-openapi-сначала-бакенд.md:334`); 0.1 ждал бы её.

## More Information

* Пересмотр: ответы Н-12, Н-15, Н-16, Н-17 (`docs/plans/0.1-дерево.md`, раздел 9); ADR-006 к прототипу 0.2 поглощает этот ADR (статус станет `superseded by ADR-006`).
* Связанные: ADR-005, ADR-017, ADR-018.
* Смена пина consolem `590e3cc` → `564ba43` (0.35.0, коммит `fb64a01`; этап 1.3а, 2026-11-21). Текст выше не переписан, потому что ADR закрыт заменой на ADR-006. С `564ba43` домен объявляет профиль `core.domain/1`, а папка — `core.folder/1` вместо `vms.domain/1` и `vms.folder/1` (`internal/kinds/data/kinds.json:16`, `:581`; тест `internal/kinds/catalog_test.go:172-174`). Ссылки на строки `../consolem/…` в разделах выше сняты по `590e3cc`. Актуальную таблицу видов ведёт ADR-006.
