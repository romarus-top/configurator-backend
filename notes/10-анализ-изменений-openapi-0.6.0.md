# Анализ изменений контракта OpenAPI: 0.1.0 → 0.6.0

Дата анализа: 2026-11-10. Сравниваю новый `/home/roman/Work/consolem/api/openapi.json` с ревизией, зафиксированной в предыдущем анализе «Путь к единому OpenAPI» (`notes/08-путь-к-единому-openapi.md`).

## 1. Как проводил сравнение

Старый состав подтверждаю программным инвентарём `notes/08-работа/openapi-inventory.json` (снимок ревизии 0.1.0), новый состав строю тем же скриптом `notes/08-работа/inventory_openapi.py` (без контрольных assert'ов) по текущему файлу. Ручным чтением 682 КБ контракта не занимаюсь: все списки операций и схем, тела запросов и ответы сравниваю как JSON.

| Признак | Было (0.1.0) | Стало (0.6.0) |
|---|---|---|
| git-коммит consolem | `6a398ef` | `31d60c9` (HEAD, рабочее дерево чистое) |
| SHA-256 `api/openapi.json` | `44acc1d7…` | `b1ea4293…` |
| Версия в `info.version` | 0.1.0 | 0.6.0 |
| Продуктовые операции | 127 | 122 |
| Операции `test-support` | 4 | 5 |
| Схем `components.schemas` | 168 | 187 |
| Методы | DELETE 15, GET 49, PATCH 10, POST 47, PUT 10 | DELETE 12, GET 52, PATCH 4, POST 47, PUT 12 |

Между ревизиями 27 коммитов, менявших контракт. По сообщениям коммитов видна история версий:

- **0.2.0** (`cc95651`, прототип 27) — новая модель объектов `units`: основной склад объектов переведён с `devices/servers/domains/folders` на `units/kinds`.
- **0.3.0** (`8312eb8`, прототип 30) — правила автоматизации: «или» в условиях, шаги «Проверить», «Дождаться», «Прервать», расписание с интервалом.
- **0.4.0** (`c090d86`, прототип 33) — режимы: одно понятие вместо режимов объекта и окон обслуживания; окна обслуживания объявлены устаревшими.
- **0.5.0** (`ed44f5a`, прототип 35) — карточка POS: титры на нескольких камерах, разбор чека, строки POS-терминала.
- **0.6.0** (`4b67da4`, прототип 37) — репликация со встроенного хранилища: состояние и пропуски репликации, камеры регистратора.

## 2. Главное изменение: смена предметной модели оборудования и хранилищ

Контракт 0.1.0 описывал серверы, домены, папки, устройства и тома как отдельные сущности. Контракт 0.6.0 заменяет их единым складом объектов `units` с видами `kinds`. Это не перестановка полей, а другая модель данных:

- Удалены все 46 операций тегов `hardware` и `storage`, которые работали с серверами, доменами, папками, устройствами, архивами и томами (полный список — раздел 4).
- Добавлены 42 операции вокруг `units`, `kinds`, `exports`, закладок, удержаний, живого видео и двусторонней аудиосвязи.
- Тег `hardware` сократился с 39 до 22 операций, тег `storage` — с 19 до 7. Остались `archive-scans`, `archive-watches`, реле доменов и дерево объектов; CRUD серверов, доменов, папок, архивов и томов из контракта ушёл.

Соответствие старых операций новым (где оно есть):

| 0.1.0 | 0.6.0 | Что изменилось |
|---|---|---|
| `listDevices` `GET /devices` | `listUnits` `GET /units` | единый склад объектов |
| `getDevice` / `patchDevice` / `deleteDevice` | `getUnit` / `patchUnit` / `deleteUnit` | путь `/units/{uid}` |
| `createDevices` `POST /devices` | `createUnits` `POST /units` | плюс `validateUnits` `POST /units/validate` |
| `startLive` `POST /devices/{id}/live` | `startUnitLive` `POST /units/{uid}/live` | добавлены `network` и `streamId` в `LiveRequest` |
| `putPtz` / `deletePtz` | `putUnitPtz` / `deleteUnitPtz` | путь `/units/{uid}/ptz` |
| `putPreset` / `deletePreset` | `putUnitPreset` / `deleteUnitPreset` | путь `/units/{uid}/presets/{n}` |
| `putRecordingTarget` | `putUnitRecordingTarget` | `copies` стал массивом серверов, не числом |
| `runDeviceOperation` | `runUnitAction` / `runKindAction` | команды стали действиями вида |
| `probeDevice`, `probeServers` | — нет прямого соответствия | обнаружение ушло из контракта |
| `updateDevices`, `assignServers`, `createStream`, `patchStream`, `deleteStream`, `setFolderDevices` | — нет прямого соответствия | групповая правка и потоки переработаны в `units` |
| CRUD `/servers`, `/domains`, `/folders` (12 операций) | — нет соответствия | сущности ушли из контракта |
| CRUD `/archives`, `/volumes` + `checkArchive`, `formatVolume` (14 операций) | — нет соответствия | архивы и тома ушли из контракта |
| `getDevice` (live/playback сведения) | `getUnitPlayback`, `getUnitTimeline`, `getUnitRecordingDays`, `listUnitPosRaw` | просмотр записи разложен на отдельные операции |
| — | `startUnitTalk` `POST /units/{uid}/talk` | новая возможность: двусторонняя аудиосвязь |
| — | закладки и удержания (`bookmarks`, `holds`, `verifyHold`) | новые сущности 0.6.0 |
| — | `moveUnitLive` `PUT /units/{uid}/live` | переразмещение раздачи живого видео |

## 3. Новые разделы контракта

**Экспорт записей (тег `export`, 10 операций).** Раздел появился в 0.6.0 по ADR-0117: `createExport`, `checkExport`, `getExport`, `listExports`, `cancelExport`, `retryExport`, `deleteExport`, `getExportFileLink`, `getExportGrant` (`GET /me/export`), `getUnitRecordingDays`. Экспорт вводит собственные сущности: `Export`, `ExportFile`, `ExportPart`, `ExportPeriod`, `ExportQuality`, `ExportGrant` и другие (16 новых схем с префиксом `Export`). Выгрузка ставится под контроль прав: коды `SUPERVISOR_REQUIRED`, `SUPERVISOR_REJECTED`, `PASSWORD_REQUIRED`, `EXPORT_EXPIRED`, `LIMIT_EXCEEDED`, `NO_RECORDING` (раздел 5).

**Виды и действия (`kinds`).** `listKinds`, `getKind`, `getUnitSchema`, `getCreatable`, `runKindAction`, `runUnitAction` — контракт описывает объекты через дескрипторы видов (`KindActionResult`, `ActionDescriptor`, `Creatable`, `JsonSchema`). Внешний контракт стал самоописываемым: клиент читает схему вида, а не жёстко знает поля камеры. Служебная операция стенда `testPutKind` (`PUT /test/kinds/{kind}`, тег `test-support`) расширяет стенд до 5 операций.

**Удержания и закладки.** `createUnitHold`, `listUnitHolds`, `deleteHold`, `verifyHold` и `createUnitBookmark`, `listUnitBookmarks` — сущности `Hold`, `HoldState`, `HoldVerifyResult`, `Bookmark`, `BookmarkPage`.

**POS и титры (0.5.0).** Схемы `Text`, `PosRawLine`, `PosRawLines` и операция `listUnitPosRaw` поддерживают карточку кассового терминала.

**Репликация со встроенного хранилища (0.6.0).** Схемы `EdgeReplicationStatus`, `EdgeReplicationGap` и событие потока `replication.changed`.

## 4. Полный список изменений операций

Удалено 46 операций (все — теги `hardware` и `storage` 0.1.0): `assignServers`, `checkArchive`, `createArchive`, `createDevices`, `createDomain`, `createFolder`, `createServer`, `createStream`, `createVolume`, `deleteArchive`, `deleteDevice`, `deleteDomain`, `deleteFolder`, `deletePreset`, `deletePtz`, `deleteStream`, `deleteVolume`, `formatVolume`, `getArchive`, `getDevice`, `getDomain`, `getFolder`, `getServer`, `getVolume`, `listArchives`, `listDevices`, `listDomains`, `listFolders`, `listServers`, `listVolumes`, `patchArchive`, `patchDevice`, `patchDomain`, `patchFolder`, `patchServer`, `patchStream`, `patchVolume`, `probeDevice`, `probeServers`, `putPreset`, `putPtz`, `putRecordingTarget`, `runDeviceOperation`, `setFolderDevices`, `startLive`, `updateDevices`.

Добавлено 42 операции: `cancelExport`, `checkExport`, `createExport`, `createUnitBookmark`, `createUnitHold`, `createUnits`, `deleteExport`, `deleteHold`, `deleteUnit`, `deleteUnitPreset`, `deleteUnitPtz`, `fetchUnitArchive`, `getCreatable`, `getExport`, `getExportFileLink`, `getExportGrant`, `getKind`, `getUnit`, `getUnitPlayback`, `getUnitRecordingDays`, `getUnitSchema`, `getUnitTimeline`, `listExports`, `listKinds`, `listUnitBookmarks`, `listUnitHolds`, `listUnitPosRaw`, `listUnits`, `moveUnit`, `moveUnitLive`, `patchUnit`, `putUnitPreset`, `putUnitPtz`, `putUnitRecordingTarget`, `retryExport`, `runKindAction`, `runUnitAction`, `startUnitLive`, `startUnitTalk`, `testPutKind` (`test-support`), `validateUnits`, `verifyHold`.

Изменено 15 операций с сохранённым `operationId`:

- `createOperation`: добавлен ответ `200` — операция может выполниться синхронно, если `wait` и все шаги мгновенные (patch, folders, move); раньше был только `202`.
- `getModes`, `putModes`, `setModeCurrent`, `getModeCurrent`: переименованы summary и description под единое понятие «режим» (0.4.0); `putModes` добавляет отказ `409 SCHEDULE_OVERLAP`.
- `listMaintenanceWindows`, `getMaintenanceWindow`, `createMaintenanceWindow`, `putMaintenanceWindow`, `deleteMaintenanceWindow`: помечены устаревшими в 0.4.0 — окно обслуживания теперь режим (`ObjectMode`), старые операции работают как раньше.
- `assistTurn`, `getTreePaths`, `createArchiveScan`, `createArchiveWatch`, `listOperations`: уточнены описания под модель `units`.

Без изменений остались разделы `access` (13 операций), `automation` (35), `journal`, `session`, `reference`, `stream` и две `assist`.

## 5. Изменения схем

Удалено 47 схем — все сущности 0.1.0: `Archive*`, `Volume*`, `Device*`, `Server*`, `Domain*`, `Folder*`, `Gpu`, `StreamCreate/Patch`, `Probe*`, `Assign*`, `EventWord`, `UnitOption`, `UnitProperty` и другие.

Добавлено 66 схем. По группам: `Unit*` и `KindsList`, `KindActionResult` (модель объектов); `Export*` и `AssistExport` (выгрузка); `Hold*`, `Bookmark*` (удержания и закладки); `PlaybackResult`, `TimelinePage`, `TimelineSpan`, `TimelineUnavailable`, `RecordingDays`, `PosRaw*` (просмотр записи и POS); `EdgeReplication*` (репликация); `AccessClass`, `Right`, `Profile`, `Text`, `JsonSchema`, `ProblemError`.

Изменено 55 схем. Ключевые для интеграции:

- **`Capabilities`**: удалено обязательное поле `deviceTypes` (виды устройств). Остались `operations` и `features`. Клиент больше не узнаёт виды оборудования из capabilities — он читает их через `listKinds`.
- **`ProblemCode`**: добавлено 9 кодов — `EXPORT_EXPIRED`, `LIMIT_EXCEEDED`, `NO_PRIMARY`, `NO_RECORDING`, `OTHER_NETWORK`, `PASSWORD_REQUIRED`, `SCHEDULE_OVERLAP`, `SUPERVISOR_REJECTED`, `SUPERVISOR_REQUIRED`. Старые коды не удалены. Уточнены описания `BUILTIN` и `SERVER_OFFLINE` (правка хранится и применится с периодом камеры).
- **`Problem.field`**: на путях ядра (`/units…`) отказ всегда возвращает JSON Pointer в теле запроса (`/properties/mode`, `/parentId`, `/params/zone`), на старых путях — имя поля.
- **`StreamMessage`**: добавлено 5 типов событий потока — `export.progress`, `export.finished`, `journal.event`, `kinds.changed`, `replication.changed`. Механика SSE не изменилась.
- **`JournalEvent`**: добавлено необязательное поле `cameraId`.
- **`RecordingTargetRequest`**: `copies` стал массивом идентификаторов серверов вместо числа: копия записи — кластер серверов, а не счётчик.
- **`LiveRequest`**: добавлены `network` (`local`/`outside`) и `streamId` — раздача живого видео учитывает сеть и шлюз.
- **Семейство `Rule*`**: шаги `RuleCheck`, `RuleAfter`, `RuleAbort`, условие `RuleCondition` с «или» — отражение 0.3.0 в схемах правил.
- **`Modes*`/`ObjectMode`**: единое понятие режима, `ObjectMode.builtin` вместо «системного режима».

Глобальные компоненты (`components.responses`, `components.parameters`, `components.securitySchemes`, обёртка ошибок `Problem`) не изменились.

## 6. Что это меняет для предыдущего анализа

Документ `notes/08-путь-к-единому-openapi.md` построен на контракте 0.1.0 (контрольные числа: 127 продуктовых операций, 4 `test-support`, 168 схем). После смены контракта его выводы требуют пересмотра в трёх местах:

1. **Разделы проекции `devices/servers/domains/folders/archives/volumes` устарели.** Все 46 проектируемых тогда операций удалены из контракта; построенные для них отображения на NativeBL NGP больше не имеют предмета. Новая модель `units/kinds` сама по себе ближе к NativeBL (единый склад объектов с видами), поэтому часть выводов о несоответствии моделей может потерять силу — это нужно проверить отдельным прогоном.
2. **Появились непокрытые разделы.** Экспорт (10 операций, 16+ схем), виды и действия, удержания и закладки, POS-титры, репликация встроенных хранилищ и синхронное выполнение операций (ответ `200` у `createOperation`) в анализе 0.1.0 отсутствуют и требуют проекции на NativeBL с нуля.
3. **Инвентарь `notes/08-работа/` обновлён под новый контракт.** Снимок 0.1.0 сохранён как `openapi-inventory-0.1.0.json/.md`, новый инвентарь 0.6.0 записан как `openapi-inventory.json/.md`, контрольные числа скрипта `inventory_openapi.py` переведены на 122/5/187, разница операций и схем сохранена в `openapi-diff-operations.json` и `openapi-diff-schemas.json`.

Не изменилось и остаётся в силе: механика версий и `If-Match`, обёртка `application/problem+json`, поток SSE и `Last-Event-ID`, семантика `capabilities.operations` с отказом `404 NO_ROUTE`, набор операций `access`, `automation`, `session`, `reference`, `stream`.

## 7. Открытые вопросы

- Куда в новой модели проецируются обнаружение устройств (`probeDevice`, `probeServers`) и групповая правка (`updateDevices`, `assignServers`): исключены из внешнего контракта сознательно или перенесены в действия видов (`runKindAction`)?
- Соответствует ли модель `kinds` самоописываемых объектов модели NativeBL NGP: достаточно ли дескрипторов `kinds` для проекции без второго владельца конфигурации в бакенде?
- Как проецируются удержания (`holds`) и двусторонняя аудиосвязь (`talk`) на NativeBL: есть ли соответствующие RPC или это состояние бакенда?

## 8. Самопроверка

- Состав нового контракта подтверждён программным инвентарём: 122 продуктовые операции, 5 операций `test-support`, 187 схем; SHA-256 `b1ea4293ee9d5d7562590d852609c55a8029e799faeffffed81d7651c5310391`.
- Старый состав взят из сохранённого снимка `notes/08-работа/openapi-inventory-0.1.0.json` (ревизия 0.1.0, SHA-256 `44acc1d7…`), а не из памяти. Новый инвентарь сохранён в `notes/08-работа/openapi-inventory.json` (SHA-256 `b1ea4293…`).
- Списки удалённых, добавленных и изменённых операций и схем получены сравнением множеств `operationId` и имён схем двух инвентарей, а не ручным перебором файла.
- Все 15 изменённых операций и все перечисленные изменения схем сверены по JSON-телу в инвентарях.
