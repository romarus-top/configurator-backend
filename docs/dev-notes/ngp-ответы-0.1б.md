# Ответы исследователя NGP к прототипу 0.1б (Н-12, Н-15)

Вопросы — `docs/plans/0.1-дерево.md`, раздел 9. Заметка нужна тому, кто решает, делать ли 0.1б, и тому, кто дописывает загрузчик снимка и поддельный NGP. Остальные вопросы раздела 9 (Н-13, Н-14, Н-16…Н-19) здесь не разбираются.

Сокращения: `P` = `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`, `NBL` = `../ngp.axxon/BL/NativeBL`.

## 0. Краткий вывод

- **Н-12: источник есть.** `DomainManager.EnumerateNodes` отдаёт три списка узлов: члены домена, свободные узлы (`free_nodes`) и узлы чужих доменов. Свободный узел — тот, у которого пустое имя домена. Это и есть «нераспределённый сервер» consolem: сервер найден в сети, но в домен не добавлен (`../consolem/api/BACKEND.md:377`). Права RPC не проверяет, нужен только действующий токен. 0.1б-1 делается.
- **Н-15: источника нет.** У хранилища NGP есть только тип `storage_type`: `block` (блочное, тома на дисках и SMB) или `object` (облачное). Понятий «резервное», «на камере» и «хранилище инцидентов» у объекта `MultimediaStorage` нет. Строка 7 требует хранилище вида `archive.incidents` (`../consolem/tests/api-pages.js:93-97`), поэтому она остаётся `known_fail` до решения владельца. 0.1б-2 не делается.
- **Последствие Н-12 для uid.** `EnumerateNodes` отдаёт имя узла, а не uid. Uid узла в домене NGP строит как `hosts/<имя>` (`NBL/DomainConfigurator.cpp:229-233`). Бакенд строит uid свободного узла так же, поэтому после добавления в домен сервер сохранит uid. На поддельном NGP узлы хранятся под uid набора (К-2), поэтому внешний uid нераспределённого сервера там не совпадёт с uid набора. Строке 15 это не мешает: она проверяет только вид узлов. Тестам переноса серверов между доменами (`../consolem/tests/api-domains.js:7-8`, прототип 1.x) это помешает: вопрос для К-2 на этапе записи.

## 1. Н-12. Нераспределённые серверы

**Короткий ответ.** Да, есть: `DomainManager.EnumerateNodes`, поле `free_nodes`. Один RPC без параметров, без страниц, без проверки прав.

### Доказательства

| Что | Где |
|---|---|
| RPC без параметров, ответ — домен и три списка узлов: `nodes` (члены домена), `free_nodes` (свободные), `other_nodes` (чужие и переходные) | `P/domain/DomainManager.proto:11-15`, `:85-99` |
| У узла есть `name`, `display_name`, `state` (`STARTED`, `STOPPED`, `CRASHED`, `ALIEN`, `FORBIDDEN`), `integrity_state` и адреса | `P/domain/DomainManager.proto:47-69` |
| Раскладка по спискам: имя домена узла равно имени текущего домена — член; пустое имя домена — свободный; иное — чужой | `NBL/DomainManager.cpp:104-127` |
| Обработчик берёт снимок наблюдателя узлов и заполняет ответ; прав не проверяет | `NBL/DomainManager.cpp:201-212` |
| Права проверяют только `AddNode`, `DropNode` (`FEATURE_ACCESS_DOMAIN_MANAGING_OPS`) | `NBL/DomainManager.cpp:220`, `:375`, `:629-635` |
| Токен нужен: метода нет в списке исключений проверки токена | `NBL/AuthMetadataProcessor.cpp:15-25` |
| Список узлов наблюдатель берёт у объекта домена CORBA `EnumerateHostStatuses`; у свободного узла (без домена) список пуст | `NBL/NodeStatesWatchdog.cpp:400-427` |
| Отображаемое имя узла — из конфигурации домена `GetNodeFriendlyName` | `NBL/NodeStatesWatchdog.cpp:413-417` |

**Смысл в consolem.** `allocated: false` — «сервер найден в сети домена, но ещё не добавлен» (`../consolem/api/BACKEND.md:377`). Нераспределённый сервер принадлежит домену: тест берёт его по `domainId` (`../consolem/tests/api-domains.js:7`). Встроенный сервер кладёт такие серверы под узел `unalloc:<домен>` (`../consolem/api/server.js:2662-2670`).

### UNVERIFIED (стенд)

- Отдаёт ли `EnumerateHostStatuses` домена узлы без домена, найденные в сети. Реализация объекта домена CORBA лежит вне NativeBL и не прочитана. Раскладка `NBL/DomainManager.cpp:115-120` предполагает, что такие узлы приходят. Строка П1-21 в `docs/dev-notes/проверки-на-стенде.md`.
- Какое `display_name` у свободного узла: `GetNodeFriendlyName` берёт имя из конфигурации домена, а свободного узла в ней нет. Бакенд при пустом `display_name` показывает `name`.

### Что значит для загрузчика и поддельного NGP

- Загрузчик снимка делает шестой RPC `EnumerateNodes` и добавляет каждый узел из `free_nodes` как узел с `Allocated: false` и uid `hosts/<name>`. `ListUnits` для свободных узлов не вызывается: их нет в домене, и NGP ответит `unreachable` (`NBL/ConfigurationService.cpp:519-544`, `docs/dev-notes/ngp-ответы-0.1.md`).
- Поддельный NGP отвечает на `EnumerateNodes`: `nodes` — распределённые серверы набора, `free_nodes` — серверы `allocated: false`. Пометка `UNVERIFIED` с П1-14 снимается частично: место нераспределённых серверов в NGP найдено.
- Узел `unalloc` и раскладку под ним индекс уже строит по `Allocated` (`internal/index/tree.go:98-110`, `:179-196`).

## 2. Н-15. Вид хранилища

**Короткий ответ.** Нет. NGP различает хранилища только по `storage_type`: `block` или `object`. Видов consolem `archive.network`, `backup`, `edge`, `incidents` у `MultimediaStorage` нет.

### Доказательства

| Что | Где |
|---|---|
| Свойства хранилища в `ListUnits`: `display_name`, `enabled`, `storage_type`, `day_depth` — и только они | `NBL/ArchiveConfigurator.cpp:920-931` |
| `storage_type` — `block` для `ST_BlockStorage`, иначе `object` | `NBL/ArchiveConfigurator.cpp:924-925`, `:58-59` |
| Тип хранилища — перечисление из двух значений | `../ngp.axxon/mmss/StorageSettings/StorageSettings.h:244-248` |
| Тома блочного и объектного хранилищ перечисляются по-разному; схема тома (`local`, SMB, облака) — свойство тома, а не хранилища | `NBL/ArchiveConfigurator.cpp:934-937`, `:86-97`, `:2095-2125` |
| Дети хранилища: тома, привязки `ArchiveContext`, репликации `Replication` | `NBL/ArchiveConfigurator.cpp:799-808`, `:939-942` |
| Слово `incident` в NativeBL встречается только в событиях макросов и счётчиков | `NBL/MacrosHolder.cpp:33-46`, `P/logic/MacroConfigEvent.proto:19` |

**Что требует строка 7.** Отбор `kind=archive.incidents&domainId=…` должен вернуть хотя бы одно хранилище этого вида (`../consolem/tests/api-pages.js:93-97`). Вид `archive.incidents` в consolem — хранилище удержанных записей с держателем `heldBy` (`../consolem/api/BACKEND.md:195-196`). Аналога в NGP не найдено.

**Что можно взять, но строке 7 не поможет.** Хранилище, которое служит целью репликации (`replication_archive` у `Replication`, `NBL/ArchiveConfigurator.cpp:76-79`), близко к `archive.backup`. Встроенное хранилище камеры (`EmbeddedStorage`, вне 0.1) близко к `archive.edge`. Оба соответствия меняют ADR-016 и требуют решения владельца; в 0.1б они не входят.

### Решение для 0.1б

Строка 7 остаётся `known_fail` с `until: owner`: вид `archive.incidents` описывает понятие consolem, которого в NGP нет (К-6). Все хранилища по-прежнему `archive.local` (ADR-016).

## 3. Источники и ревизии

| Репозиторий | Ветка | Коммит |
|---|---|---|
| `../ngp.axxon` | `task/ai-bootstrap` | `13eb1a57fb` |
| `../consolem` | `main` | `590e3cc` |
| `configurator-backend` | `main` | `701f22f` |
