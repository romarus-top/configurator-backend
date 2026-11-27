# Ответы исследователя NGP к этапу С: встроенные хранилища устройств (Н-Е1…Н-Е6)

Вопросы поставлены для планировщика части «встроенные хранилища» этапа С (`docs/plans/С-встроенные-хранилища.md`). Ответы нужны, чтобы решить, что бакенд может показать и изменить, а что поддельный NGP должен воспроизвести. Заметка продолжает Н-Б3 и не повторяет доказательства uid, точки доступа и общего правила `ListArchives` (`docs/dev-notes/ngp-ответы-стенд-чтение.md:100-157`). Контракт consolem здесь не исследуется.

Сокращения: `NBL` = `../ngp.axxon/BL/NativeBL`, `P` = `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`, `MMS` = `../ngp.axxon/mmss/DeviceIpint_3`, `MMSS` = `../ngp.axxon/mmss/MMServer`, `LS` = `../ngp.axxon/BL/LogicServer`, `RC` = `../ngp.axxon/Vendor/RuntimeConfig`, `DRV` = `/opt/AxxonSoft/Ipint.DriverPack/3.0.0`, `OUT` = `docs/dev-notes/работа`. Скрипт самопроверки — `docs/dev-notes/работа/ngp_answers_c_edge_audit.py`, его вывод — `docs/dev-notes/работа/ngp_answers_c_edge_audit.out.txt`.

Термины. `EmbeddedStorage` — конфигурационный ребёнок `DeviceIpint`. `MultimediaStorage.<id>` — точка доступа его рабочего архива. `StorageSource` — источник записей одного канала внутри архива; это не дочерний `Unit` и не `ArchiveContext`. Offer — опубликованное описание компонента, из которого NativeBL строит топологию. Репликация здесь — перенос записей из встроенного архива в серверное хранилище.

## 0. Краткий вывод

- **Н-Е1 — да.** У `Virtual/TestDevice` `ListUnits` отдаёт четыре свойства: `display_name`, `enabled`, `cacheUpdatePeriod`, `cacheDepth`. Все четыре можно менять через `ChangeConfig`; `enabled` и есть выключатель хранилища. Отдельного режима записи нет. Пять возможностей `NVR` из `.rep` остаются служебными и в ответ не попадают.
- **Н-Е2 — частично.** NGP создаёт по одному `StorageSource` на видеоканал и на микрофон, с `defaultState=false`; встроенное хранилище не имеет `ArchiveContext` и отдельной привязки каждой камеры через `ChangeConfig`. Состав камер виден через `ListCameras.archive_bindings` и `ListArchives.bindings`, а не через детей `EmbeddedStorage`.
- **Н-Е3 — частично.** Перенос во внешний архив есть: `Replication` создаётся в пакете серверного хранилища-приёмника и ссылается на встроенный архив. Есть режим, FPS и глубина, но нет поля исключённых камер и настройки скорости в `Unit`; предел скорости задаётся переменной окружения приёмника. Состояние дают `BackupSourceService` и `ReplicationProgressEvent`, а не единая готовая сводка.
- **Н-Е4 — частично.** Включённость видна в `Unit.status`, активность — в `Archive.is_activated` и `ObjectActivatedEvent`. Прямого `mediaOk` и отдельного флага Profile G не найдено. `GetVolumesState` неприменим: томов у встроенного хранилища нет. Чтение записей проверяется запросами истории к `StorageSource`.
- **Н-Е5 — частично.** Модель создаёт объект автоматически, смена модели строит его заново, удаление устройства убирает весь пакет. Отдельные `added`/`removed` реализованы, но на новом `TestDevice` `added` отклонится как дубликат; сначала надо удалить существующий объект. По коду модель без хранилища объекта не создаёт, хотя `AddStorage` возвращает uid. По коду выключенное устройство остаётся в `ListArchives`, а архив без источников скрывается; оба случая — на стенд.
- **Н-Е6 — да.** Без `FEATURE_ACCESS_DEVICES_SETUP` прямое чтение устройства отклоняется, поэтому и `EmbeddedStorage` среди детей не появляется. Правка требует это же глобальное право и `CAMERA_ACCESS_FULL` хотя бы к одному каналу; `FEATURE_ACCESS_ARCHIVES_SETUP` не проверяется.

Попутная находка. Конфигурационные offers встроенных источников не зависят от `enabled` устройства и хранилища. Поэтому наличие `ListArchives` и `archive_bindings` не доказывает ни запись на носитель, ни доступность воспроизведения (`NBL/IpintConfiguratorHelper.cpp:2997-3025`, `NBL/NodeService.cpp:65-95`).

## 1. Н-Е1. Свойства

**Вопрос brief.** «Какие свойства отдаёт `ListUnits` у объекта `EmbeddedStorage` (полный список, типы, значения по умолчанию для модели `TestDevice` вендора `Virtual`, хранилище `NVR`)? Какие из них можно менять через `ChangeConfig`, есть ли среди них «включено» и режим записи?»

**Короткий ответ.** Да. Список из четырёх свойств приведён ниже. Все они изменяемы; `enabled` — выключатель. Режима записи среди свойств нет.

### 1.1. Полный список для `Virtual/TestDevice`

`fillEmbeddedStorageUnit` добавляет имя, `enabled`, два метапараметра и публичные свойства модели (`NBL/IpintListUnit.cpp:1853-1864`). У `TestDevice` публичных свойств хранилища нет: все пять записей `NVR` имеют `value`, поэтому инициализация относит их к `privateParams`, а `ListUnits` читает только `publicParams` (`NBL/IpintConfiguratorHelper.cpp:1700-1703`, `NBL/IpintConfigurator.cpp:2187-2248`, `DRV/Ipint.Virtual.rep:126-132`). Стенд тоже показал ровно четыре свойства (`OUT/stand_ch3_rights.out.txt:137-141`).

| Свойство | Тип значения | Значение по умолчанию для `Virtual/TestDevice` | Диапазон | `ChangeConfig.changed` |
|---|---|---:|---|---|
| `display_name` | строка | `""`, пока имя не задано | — | да |
| `enabled` | bool | `false` | — | да |
| `cacheUpdatePeriod` | int32 | `0` | `0…86400` | да |
| `cacheDepth` | int32 | `0` | `0…365` | да |

Имя читается из `settings.names`; при отсутствии ключа `getName` возвращает пустую строку (`NBL/IpintConfigurator.cpp:2168-2175`). Начальное `enabled` равно `true` только у вендора `ECHD`; у `Virtual` оно `false` (`NBL/IpintConfiguratorHelper.cpp:1685-1698`). Диапазоны и значения по умолчанию двух cache-свойств заданы таблицей метапараметров (`NBL/IpintConfiguratorHelper.cpp:264-268`). Добавление int-свойств и диапазонов показано в `listMetaParams` (`NBL/IpintConfiguratorHelper.cpp:3405-3436`).

Пять служебных int-значений `NVR`: `supportsRecordingSearch=1`, `supportsRecordingPlayback=1`, `playbackSpeed=1`, `supportsTurnOffRateControl=1`, `supportsAudio=1` (`DRV/Ipint.Virtual.rep:126-132`). Их нельзя считать свойствами ответа `ListUnits`: `addPublicParams` получает другой контейнер (`NBL/IpintListUnit.cpp:1860-1864`).

### 1.2. Что меняет `ChangeConfig`

`ChangeStorage` сохраняет `display_name`, затем общий `changeUnit` применяет `enabled`, свойства модели и метапараметры (`NBL/IpintChangeUnit.cpp:763-786`, `NBL/IpintChangeUnit.cpp:17-23`). Неизвестные свойства без записи в модели или таблице метапараметров игнорируются (`NBL/IpintChangeUnit.cpp:1184-1216`). Для cache-значений проверяются указанные выше границы (`NBL/IpintChangeUnit.cpp:1065-1083`).

Свойства `enabled` и `status` связаны: при чтении `true` даёт `UNIT_STATUS_ACTIVE`, `false` — `UNIT_STATUS_INACTIVE` (`NBL/IpintListUnit.cpp:1832-1838`). Отдельных `constant_recording`, `recordMode`, `archive_ref` или `camera_ref` у `EmbeddedStorage` нет: заполнение ответа заканчивается перечисленными полями (`NBL/IpintListUnit.cpp:1818-1864`). Режим записи относится к `ArchiveContext` обычного серверного хранилища, а не к этому объекту (`NBL/ArchiveConfigurator.cpp:568-647`).

### Что значит для адаптера и поддельного NGP

- Подделке для `Virtual/TestDevice` нужны четыре свойства с указанными типами, значениями и диапазонами. Пять возможностей `NVR` в `properties` добавлять не надо.
- Правка меняет пакет `DeviceIpint`, а не отдельный пакет хранилища: объект читается из `mainConf.embeddedStorages` устройства (`NBL/IpintListUnit.cpp:1876-1883`, `NBL/IpintConfigurator.cpp:1074-1085`).
- `enabled=false` нельзя превращать в отсутствие объекта или архива: конфигурационная запись остаётся.

### Проверить на стенде

- Прочитать свежесозданный `TestDevice` и сверить четыре значения и диапазоны. Изменить каждое свойство по очереди и повторно прочитать. **Запись нужна.**
- Проверить границы `cacheUpdatePeriod=-1/86401` и `cacheDepth=-1/366`, а также неизвестное свойство. **Запись нужна.**

## 2. Н-Е2. Связь с камерами

**Вопрос brief.** «Как настраивается запись камеры (`VideoChannel`) устройства во встроенное хранилище и как по конфигурации узнать, какие камеры устройства в него пишут? Что такое `StorageSource` и источники `src.<n>` (`MMS/EmbeddedStorage.cpp:400-486`) с точки зрения конфигурации: объекты в `ListUnits`, привязки `ArchiveContext`, что-то иное?»

**Короткий ответ.** Частично. `StorageSource` — компонент топологии и рабочий источник записей, а не `Unit` и не `ArchiveContext`. NGP публикует источники для каналов устройства автоматически. Отдельной записи привязки камеры к встроенному хранилищу, которую можно было бы редактировать как серверный `ArchiveContext`, нет.

### 2.1. Конфигурационные offers

Для каждого видеоканала и каждого встроенного хранилища `Settings::saveOffers` создаёт offer `StorageSource` с точкой `<устройство>/Sources/src.<канал>`, ссылкой `storage` на `MultimediaStorage.<id>`, `mediaSource` и `origin` видеоканала и `defaultState=false` (`NBL/IpintConfiguratorHelper.cpp:2997-3014`). Для каждого микрофона создаётся аналогичный источник `src.audio:<id>` (`NBL/IpintConfiguratorHelper.cpp:3028-3059`). Сам `MultimediaStorage` публикуется отдельным offer с флагом `enabled` (`NBL/IpintConfiguratorHelper.cpp:3017-3025`).

Эти offers не зависят от `GetEnabled()` и `strg.enabled`: цикл не имеет такой проверки (`NBL/IpintConfiguratorHelper.cpp:2997-3025`). Выключение меняет флаг архива, но не убирает конфигурационные источники.

### 2.2. Рабочие `src.<n>` драйвера

Драйвер создаёт `EmbeddedStorage` для каждой записи конфигурации (`MMS/CIpInt30.cpp:245-252`, `MMS/CIpInt30.cpp:679-695`). После ответа устройства о записях он создаёт до одного видеоисточника на канал с ключом `src.<index>` и активирует их в контейнере `Sources` (`MMS/EmbeddedStorage.cpp:400-417`, `MMS/EmbeddedStorage.cpp:434-457`). Для аудиодорожки он добавляет `src.audio:<index>` (`MMS/EmbeddedStorage.cpp:459-470`). При отключении рабочие servants источников и уведомитель удаляются (`MMS/EmbeddedStorage.cpp:328-342`).

Следовательно, конфигурационный offer и рабочий объект имеют один путь, но разную природу. Первый нужен топологии и правам, второй обслуживает историю и воспроизведение. Ни тот ни другой не появляется ребёнком в `ListUnits`: `ListEmbeddedStorages` добавляет только сам `EmbeddedStorage`, а factory — только при отсутствии записи (`NBL/IpintListUnit.cpp:1886-1930`).

### 2.3. Как увидеть камеры и что можно настроить

NativeBL превращает offer в `StorageSource` топологии. Для видео без `bindingName` он назначает `BindingName=Origin`, то есть камеру (`NBL/ComponentModel.cpp:949-985`). Затем `NodeService` создаёт `ArchiveBinding` по паре камера и хранилище и добавляет туда источники (`NBL/NodeService.cpp:339-377`). Поэтому перечень камер доступен через `ListCameras.archive_bindings`; `ListArchives` собирает обратную связь по `Archive.Sources` (`NBL/NodeService.cpp:1019-1074`, `NBL/ComponentModel.cpp:1680-1703`).

`ArchiveContext` принадлежит пакету обычного `MultimediaStorage` и хранит `constant_recording`, глубину, предзапись и поток (`NBL/ArchiveConfigurator.cpp:1805-1824`). Встроенный uid обслуживает `DeviceIpintConfigurator`, а `ArchiveConfigurator` принимает только корневой тип `MultimediaStorage` (`NBL/IpintConfigurator.cpp:128-131`, `NBL/ArchiveConfigurator.cpp:837-847`). Поэтому создать такую привязку под `EmbeddedStorage` нельзя. Его `Unit` также не имеет детей `ArchiveContext` (`NBL/IpintListUnit.cpp:1886-1913`).

Макрос `WriteArchiveAction` может менять состояние найденного `StorageSource` через `CArchiveBinding.Write` (`LS/WriteArchiveHandler.cpp:15-55`, `LS/ArchiveBinding.cpp:21-35`, `LS/ArchiveBinding.cpp:64-79`). Это управление состоянием источника NGP, а не найденное свойство постоянного режима записи на самом устройстве. Фактическую запись `Virtual/TestDevice` на его носитель надо проверять отдельно.

### Пример для одноканального `TestDevice`

| Сущность | Значение |
|---|---|
| конфигурационный объект | `hosts/Node1/DeviceIpint.1/EmbeddedStorage.0` |
| архив | `hosts/Node1/DeviceIpint.1/MultimediaStorage.0` |
| источник канала 0 | `hosts/Node1/DeviceIpint.1/Sources/src.0` |
| `ArchiveBinding.name` и `binding` | `hosts/Node1/DeviceIpint.1/SourceEndpoint.video:0:0` |
| `defaultState` | `false` |

Форма путей следует из построения offers (`NBL/IpintConfiguratorHelper.cpp:2997-3025`). Стенд подтверждает точку архива и четыре таких архива у четырёх устройств (`OUT/stand_ch3_rights.out.txt:134-138`).

### Что значит для адаптера и поддельного NGP

- Не создавать `ArchiveContext` под `EmbeddedStorage`. Подделке нужны `Archive` с `is_embedded=true`, `StorageSource` на каналы и `ArchiveBinding` в `ListCameras`/`ListArchives`.
- Наличие привязки означает наличие конфигурационного источника, а не доказанную запись. Для фактической истории нужен отдельный источник состояния или ответ `ArchiveService`.
- `defaultState=false` следует сохранить: он отличает встроенный источник от постоянной записи в серверный архив.

### Проверить на стенде

- Для включённого `TestDevice` снять `ListCameras(VIEW_MODE_FULL)` и `ListArchives(VIEW_MODE_FULL)`, сопоставить `Sources/src.0` с камерой и вызвать историю источника. Часть чтения записи не требует; **включение хранилища — запись.**
- Проверить макрос записи на встроенный архив отдельно от записи на самом устройстве. **Запись нужна.**

## 3. Н-Е3. Репликация

**Вопрос brief.** «Есть ли в NGP перенос записей встроенного архива в архив сервера (аналог `replication` контракта: режим, хранилище-приёмник, предел скорости, исключённые камеры)? Где он настраивается (свойства, RPC, объекты), где видно его состояние (отставание, последний перенос, пропуски)? Если нет — «не найдено» с местами, где искал.»

**Короткий ответ.** Частично, перенос найден. Он настраивается объектом `Replication` в серверном хранилище-приёмнике. Предела скорости и списка исключений в этом объекте нет. Состояние распределено между RPC `BackupSourceService` и событием `ReplicationProgressEvent`.

### 3.1. Где находится настройка

`ArchiveConfigurator` имеет тип `Replication` и читает его детями обычного `MultimediaStorage` (`NBL/ArchiveConfigurator.cpp:837-847`, `NBL/ArchiveConfigurator.cpp:2601-2648`). При создании свойство `replication_archive` задаёт архив-источник. `DomainTopology` запрашивает его через `BatchGetArchives` (`NBL/BatchLoader.cpp:424-449`). Обработчик ищет любой `Archive` топологии, включая встроенный, проверяет доступ к его источникам и отдаёт полное описание (`NBL/NodeService.cpp:1538-1556`). Затем `addReplication` использует его привязки и не имеет отдельного запрета `IsEmbedded` (`NBL/ArchiveConfigurator.cpp:1864-1906`).

| Свойство `Replication` | Смысл | Можно менять |
|---|---|---|
| `replication_archive` | точка встроенного архива-источника | только при создании |
| `camera_ref` | камера; при одной привязке источника её можно не указывать | только при создании |
| `constant_replication` | `false` — по требованию, `true` — постоянно | да |
| `specific_fps` | FPS переноса | да |
| `day_depth` | глубина хранения в приёмнике | да |

Состав и признак read-only видны в `fillBackupContextUnit` (`NBL/ArchiveConfigurator.cpp:791-810`). Создание заполняет режим, FPS и глубину (`NBL/ArchiveConfigurator.cpp:1915-1934`), изменение повторно применяет три редактируемых параметра (`NBL/ArchiveConfigurator.cpp:2747-2761`). Один `Replication` соответствует одной камере; повтор для той же камеры отклоняется (`NBL/ArchiveConfigurator.cpp:1908-1913`). Поэтому исключение выражается отсутствием объекта для камеры, а не отдельным списком.

Для встроенного источника даже постоянная репликация сохраняется как `BackupSource`: ветка `embedded` не использует путь обычной непрерывной репликации (`NBL/ArchiveConfigurator.cpp:3317-3355`). Offer получает `reserve_source` встроенного `StorageSource` и `storage` приёмника (`NBL/ArchiveConfigurator.cpp:3451-3500`). В топологии это видно как `origin_storage_source` (`NBL/ComponentModel.cpp:987-993`, `NBL/ComponentConverter.cpp:622-632`).

### 3.2. Предел скорости

В `Replication` нет свойства скорости: полный набор приведён выше (`NBL/ArchiveConfigurator.cpp:791-810`). Приёмник создаёт общий traffic tuner из `NGP_REPLICATION_TRAFFIC_LIMIT_FOR_<ЦВЕТ>`; по умолчанию значение `0`, период настройки — `10` (`MMSS/Storage.cpp:894-924`, `RC/src/Envar.cpp:574-580`). `CBackupSource` получает этот tuner и ставит его на канал чтения (`MMSS/StorageBackupSource.cpp:11-44`, `MMSS/StorageBackupSource.cpp:462-465`). Это настройка процесса приёмника, а не `ChangeConfig` и не поле объекта.

### 3.3. Где видно состояние

`BackupSourceService` предоставляет `MakeBackup`, `CancelBackup`, `IsBackupInProgress`, `GetRestProgress` и потоковый `BundleBackup` (`P/archive/BackupSource.proto:46-87`). `IsBackupInProgress` возвращает `!m_idle`, а `GetRestProgress` — остаток до переданного времени и worker (`MMSS/StorageBackupSource.cpp:145-179`, `NBL/BackupSourceService.cpp:260-298`, `NBL/BackupSourceService.cpp:346-389`). `BundleBackup` суммирует остаток по нескольким источникам и периодически отдаёт `BUSY/DONE` (`NBL/BackupSourceService.cpp:142-198`).

`CBackupSource` публикует кэшируемое `ReplicationProgressEvent` с `progress_time`, `begin_time`, `end_time` и состоянием (`MMSS/StorageBackupSource.cpp:282-304`, `NBL/EventTransform.cpp:2338-2369`). Возможны `BSP_IN_PROGRESS`, `BSP_FINISHED`, `BSP_TIMEOUT_ERROR`, `BSP_INTERNAL_ERROR`, `BSP_NO_DATA` (`P/events/Events.proto:1782-1803`). Subject события — точка `BackupSource` приёмника (`NBL/EventTypeTraits.h:340-351`). Так доступны позиция последнего переноса и ошибки, но единого поля «отставание» и журнала пропущенных камер нет.

### Что значит для адаптера и поддельного NGP

- Репликацию надо создавать под серверным хранилищем, передавая точку `MultimediaStorage.<id>` встроенного архива. Подделке нужен `BackupSource` с `origin_storage_source`, а не только обычный `ReplicaSource`.
- Предел скорости нельзя обещать как записываемое свойство `Replication`. Переменная окружения относится к приёмнику и общая для его каналов.
- Для состояния подделке нужны `IsBackupInProgress`, `GetRestProgress` и тип 32 с позицией и результатом. `StorageRecordState` и состояния томов здесь не заменяют эти данные.

### Проверить на стенде

- Создать `Replication` из встроенного архива в block-хранилище в обоих режимах, дождаться переноса и снять offers, `IsBackupInProgress`, `GetRestProgress`, тип 32. **Запись нужна.**
- Проверить переменную предела скорости на приёмнике и её действие на `BackupSource`. **Запись и изменение окружения процесса нужны.**
- Проверить отказ и повтор при недоступном устройстве, включая `BSP_NO_DATA` и ошибки. **Запись нужна.**

## 4. Н-Е4. Состояние

**Вопрос brief.** «Откуда взять состояние встроенного хранилища: носитель на месте и пишет (аналог `mediaOk`), устройство отдаёт записи (аналог Profile G), включено ли хранилище? Какие события или RPC состояния (`GetVolumesState`, статусы объектов, поток событий) это несут, и какие события приходят при появлении и исчезновении встроенного архива?»

**Короткий ответ.** Частично. Включённость и активность доступны, а прямых `mediaOk` и Profile G не найдено. События конфигурации и топологии сообщают о появлении и исчезновении; событие активации идёт отдельно.

### 4.1. Что доступно

| Проверка | Источник | Граница |
|---|---|---|
| Включено ли в конфигурации | `EmbeddedStorage.enabled` и `Unit.status` | Не доказывает запуск драйвера (`NBL/IpintListUnit.cpp:1832-1838`) |
| Активен ли архив | `ListArchives.Archive.is_activated`; `ObjectActivatedEvent` | Состояние уведомителя драйвера, не проверка носителя (`NBL/ComponentConverter.cpp:261-282`, `NBL/StateEventsBroker.cpp:24-65`) |
| Отдаёт ли записи | `ArchiveService.GetHistory2`/`GetHistoryStream` по точке `Sources/src.<n>` | Это запрос к данным, а не флаг здоровья (`NBL/ArchiveSupport.cpp:641-689`, `MMS/StorageSource.cpp:486-518`) |
| Носитель на месте и пишет | **не найдено** отдельного поля или RPC | Томов и `StorageRecordState` у драйверного хранилища нет |

Драйвер включает уведомитель с точкой `MultimediaStorage.<id>` при `OnEnabled` и убирает его вместе с рабочими источниками при `OnDisabled` (`MMS/EmbeddedStorage.cpp:318-342`). `StateEventsBroker` переводит изменения состояния в кэшируемое и обычное `ObjectActivatedEvent` с `object_id_ext.access_point` (`NBL/StateEventsBroker.cpp:24-65`, `NBL/StateEventsBroker.cpp:366-428`). Конвертер читает текущее состояние из того же broker (`NBL/ComponentConverter.cpp:261-282`).

`GetVolumesState` разрешает `MMSS::Storage` и вызывает у него `GetVolumes` (`NBL/ArchiveSupport.cpp:1017-1063`). `EmbeddedStorage` не создаёт такой серверный объект и не имеет детей `ArchiveVolume`; драйвер работает через свой контейнер `Sources` (`MMS/CIpInt30.cpp:679-695`, `MMS/EmbeddedStorage.cpp:400-457`). Поэтому состояния `MOUNTED`, `ERROR_STATE` и `StorageRecordState` серверного хранилища нельзя переносить на встроенное.

`supportsRecordingPlayback=1` и `supportsRecordingSearch=1` описаны у `NVR`, но остаются `privateParams` и не выводятся (`DRV/Ipint.Virtual.rep:126-132`, `NBL/IpintConfiguratorHelper.cpp:1700-1703`). Фактический путь чтения есть: `StorageSource::GetHistory2` запрашивает историю устройства (`MMS/StorageSource.cpp:486-518`). Успешный ответ подтверждает чтение в момент запроса, но не является постоянным Profile G.

### 4.2. События появления и исчезновения

При добавлении хранилища меняется пакет `DeviceIpint`, потому что запись находится в его `mainConf` (`NBL/IpintConfiguratorHelper.cpp:1700-1704`). Модель создаёт `Archive` и связывает его с источниками (`NBL/ComponentModel.cpp:1667-1703`). `TopologyProvider` публикует `ArchiveChangedEvent` для архива и `ComponentChangedEvent` для `MultimediaStorage` и `StorageSource` (`NBL/TopologyProvider.cpp:176-198`, `NBL/TopologyProvider.cpp:261-279`). При удалении те же механизмы дают `REMOVED` (`NBL/ComponentModel.cpp:1890-1923`).

На стенде создание устройства дало `ArchiveChangedEvent ADDED` и `ComponentChangedEvent ADDED` для `MultimediaStorage.0`; удаление дало оба `REMOVED` (`OUT/stand_e1_write.out.txt:239-246`, `OUT/stand_e1_write.out.txt:272-278`). В том же прогоне `ConfigChangedEvent` относился к пакету устройства (`OUT/stand_e1_write.out.txt:224-229`, `OUT/stand_e1_write.out.txt:258-262`).

Правка `enabled` меняет хэш `MultimediaStorage` и `Archive`, поэтому даёт `ArchiveChangedEvent CHANGED` (`NBL/ComponentModel.cpp:47-54`, `NBL/ComponentModel.cpp:392-397`, `NBL/ComponentModel.cpp:1667-1677`). `ObjectActivatedEvent` не заменяет эти события: оно описывает рабочее состояние и может прийти позже или отсутствовать у выключенного объекта.

### Что значит для адаптера и поддельного NGP

- Хранить отдельно `enabled`, `is_activated` и результат чтения истории. Ни одно из этих значений нельзя выводить из другого.
- Подделке нужны три семейства событий: конфигурация пакета, топология архива/источников, активация. Не выдавать `StorageRecordState` и тома для встроенного архива.
- Для `mediaOk` требуется отдельное решение планировщика: код NGP готового источника не даёт.

### Проверить на стенде

- Включить и выключить только `EmbeddedStorage`, затем устройство целиком. Снять `ListArchives.is_activated`, историю и типы 3/22/44/49/52 с фактическим порядком. **Запись нужна.**
- Если драйвер позволяет имитировать потерю носителя, проверить, появляется ли отдельное состояние или ошибка истории. **Запись нужна; на `Virtual` сценарий может быть недоступен.**
- Повторить добавление и удаление только `EmbeddedStorage` и сверить события `src.<n>`. **Запись нужна.**

## 5. Н-Е5. Жизненный цикл

**Вопрос brief.** «Когда объект создаётся и удаляется: при `AddUnit` устройства модели с `embeddedStorageRef`, при смене модели, при удалении устройства; работает ли отдельный `added EmbeddedStorage` и `removed` на `TestDevice`? По коду ответь на П-С-22 (модель без встроенного хранилища: появляется ли объект) и П-С-23 (`ListArchives` при выключенном устройстве и без `StorageSource`).»

**Короткий ответ.** Частично. Автоматический жизненный цикл понятен. Отдельные операции есть с ограничениями. П-С-22: объекта нет, но ответ `added` может содержать uid. П-С-23: по коду выключенное устройство остаётся в списке, без источников архив скрыт.

### 5.1. Создание и смена модели

`initModel` вызывает `initEmbeddedStorages` вместе с остальными модельными детьми (`NBL/IpintChangeBrandModel.cpp:58-75`). Инициализация использует `deviceInfo.storageRef`, индекс 0 и вставляет объект после успешного чтения описания (`NBL/IpintConfiguratorHelper.cpp:1677-1721`). `TestDevice` ссылается на `NVR` (`DRV/Ipint.Virtual.rep:505-541`). Стенд подтвердил создание `EmbeddedStorage.0` даже у первоначально выключенного устройства (`OUT/stand_e1_write.out.txt:224-246`).

При смене brand/model `ChangeDevice` создаёт `newSettings` и заново вызывает `initModel` (`NBL/IpintChangeUnit.cpp:269-310`). `normalizeSettings` сохраняет имена, часть общих настроек и метапараметры каналов, но не `embeddedStorages`; затем заменяет всю конфигурацию новой (`NBL/IpintChangeBrandModel.cpp:78-156`). Поэтому объект и его настройки строятся по новой модели, а не переносятся со старой.

### 5.2. Отдельные `added` и `removed`

`AddUnit` направляет `EmbeddedStorage` в `AddStorage` (`NBL/IpintConfigurator.cpp:640-643`). Добавление возможно только при пустой коллекции; второй объект даёт `CONFIG_ERROR_INVALID_ARGUMENT` (`NBL/IpintAddUnit.cpp:416-437`). На новом `TestDevice` коллекция уже заполнена моделью, поэтому сценарий «отдельный added» сначала требует `removed`.

`RemoveUnit` проверяет права и удаляет запись из `mainConf.embeddedStorages` (`NBL/IpintConfigurator.cpp:1259-1267`). После этого factory снова предлагает объект с `display_id=0`, пустым именем, `enabled=true` и нулевыми cache-настройками (`NBL/IpintListUnit.cpp:1915-1930`). Обратите внимание: factory показывает `enabled=true`, тогда как повторный `added` инициализирует `Virtual` с `enabled=false` (`NBL/IpintConfiguratorHelper.cpp:1685-1698`).

Удаление корня `DeviceIpint` помечает весь пакет удалённым; отдельные дети не требуют собственных `removed` (`NBL/IpintConfigurator.cpp:1122-1140`). Это удаляет и встроенное хранилище вместе с пакетом.

### 5.3. Ответ на П-С-22

`initEmbeddedStorages` передаёт пустой `storageRef` в `initEmbeddedStorage`. `getComponentInfo` выбрасывает исключение, которое поглощается, а вставка после него не выполняется (`NBL/IpintConfiguratorHelper.cpp:1692-1708`, `NBL/IpintConfiguratorHelper.cpp:1711-1721`). **По коду объект не появляется.**

Однако `AddStorage` возвращает uid после вызова инициализации и не проверяет, вставлен ли объект (`NBL/IpintAddUnit.cpp:422-433`). Общий обработчик помещает эту строку в `response.added` (`NBL/ConfigurationService.cpp:2765-2769`). Поэтому возможен ответ с uid без последующего объекта в `ListUnits`; фактический внешний результат надо проверить на стенде. Factory при пустом `storageRef` объект не предлагает (`NBL/IpintListUnit.cpp:1915-1920`).

### 5.4. Ответ на П-С-23

Offers источников и архива создаются независимо от `enabled` устройства (`NBL/IpintConfiguratorHelper.cpp:2997-3025`). `ListArchives` проверяет права и фильтры, но не `Archive.IsEnabled` (`NBL/NodeService.cpp:1019-1074`). Поэтому **по коду выключенное устройство остаётся в `ListArchives`**, если у пользователя есть доступ хотя бы к одному источнику. Его `is_activated` — отдельное поле рабочего состояния (`NBL/ComponentConverter.cpp:261-282`).

Для встроенного архива `hasArchiveAccess` использует `std::any_of` по источникам (`NBL/NodeService.cpp:76-95`). Пустой набор даёт `false`, поэтому **без `StorageSource` архив не попадает в `ListArchives`**. Наличие объекта `EmbeddedStorage` само по себе этот фильтр не проходит.

### Что значит для адаптера и поддельного NGP

- Создание устройства должно создавать хранилище по модели; смена модели — пересоздавать его со значениями по умолчанию. Удаление устройства удаляет хранилище каскадно.
- Подделке нужен явный сценарий «модель без `storageRef`»: не создавать объект, но воспроизвести возможный uid в `response.added` после проверки на стенде.
- `ListArchives` должен фильтровать по наличию источников и правам, а не по `enabled`.

### Проверить на стенде

- П-С-22: на модели без хранилища выполнить отдельный `added`, затем `ListUnits` и `ListArchives`. **Запись нужна.**
- П-С-23: выключить устройство и повторить `ListArchives`; получить случай без источников и повторить запрос. **Запись нужна.**
- На `TestDevice`: `removed`, отдельный `added`, повторный `added`, смена модели туда и обратно. Проверить свойства и события. **Запись нужна.**

## 6. Н-Е6. Права

**Вопрос brief.** «Подтверди по коду для прав: чтение `ListUnits` устройства без `FEATURE_ACCESS_DEVICES_SETUP` — есть ли `EmbeddedStorage` среди детей; правка свойств встроенного хранилища — какое право проверяется (к П-С-24).»

**Короткий ответ.** Да. Без права настройки устройств объекта и его детей в ответе нет. Правка требует `FEATURE_ACCESS_DEVICES_SETUP` и полного объектного доступа к камере; права настройки архивов не требуется.

### 6.1. Чтение

`PrepareListUnit` для `DeviceIpint` возвращает `false` без `FEATURE_ACCESS_DEVICES_SETUP`; поэтому конфигуратор не строит ни устройство, ни детей (`NBL/IpintConfigurator.cpp:155-172`). Точка доступа встроенного хранилища проходит ту же проверку (`NBL/IpintConfigurator.cpp:175-206`). Стенд подтвердил `not_found` по uid и точке (`OUT/stand_ch3_rights.out.txt:137-142`, `OUT/stand_ch3_rights.out.txt:159-163`). Это уточняет Н-Б2/Н-Б3 без изменения прежнего вывода.

При наличии глобального права `fillEmbeddedStorageUnit` дополнительно проверяет объектный доступ. Без `CAMERA_ACCESS_FULL`, но с правом просмотра свойства становятся read-only; без просмотра объект становится opaque (`NBL/IpintListUnit.cpp:1840-1849`, `NBL/IpintConfiguratorHelper.cpp:2101-2129`). `canViewDevice` требует `CAMERA_ACCESS_ONLY_ARCHIVE`, `canModifyDevice` — `CAMERA_ACCESS_FULL` хотя бы к одному каналу (`NBL/IpintConfiguratorHelper.cpp:3315-3336`, `NBL/IpintConfiguratorHelper.cpp:3492-3506`).

### 6.2. Запись

`PrepareChangeUnit` требует `FEATURE_ACCESS_DEVICES_SETUP` (`NBL/IpintConfigurator.cpp:697-706`). Затем ветка `EmbeddedStorage` отдельно требует `canModifyDevice` (`NBL/IpintConfigurator.cpp:1074-1085`). Таким образом нужны оба условия: глобальное право настройки устройств и `CAMERA_ACCESS_FULL` хотя бы к одному каналу. При отсутствии каналов `canAccessDevice` возвращает `true` (`NBL/IpintConfiguratorHelper.cpp:3322-3335`).

`FEATURE_ACCESS_ARCHIVES_SETUP` в этом пути не встречается: ветка целиком принадлежит `DeviceIpintConfigurator` (`NBL/IpintConfigurator.cpp:697-706`, `NBL/IpintConfigurator.cpp:1074-1085`). Оно нужно для `Replication` и обычных `ArchiveContext`, которые обслуживает `ArchiveConfigurator` (`NBL/ArchiveConfigurator.cpp:1022-1029`, `NBL/ArchiveConfigurator.cpp:1090-1097`). `added` и `removed` хранилища также требуют право настройки устройств (`NBL/IpintConfigurator.cpp:541-552`, `NBL/IpintConfigurator.cpp:1095-1105`).

### Что значит для адаптера и поддельного NGP

- Не показывать `EmbeddedStorage` после отказа прямого чтения устройства. При ограниченном объектном доступе воспроизводить immutable или opaque, как у родителя.
- Проверку PATCH делать по правам устройства, а не архива. Настройку репликации проверять отдельно по правам архивов.
- Для системного чтения `ListArchives` помнить другой механизм: доступ к источнику камеры, а не `FEATURE_ACCESS_DEVICES_SETUP` (`NBL/NodeService.cpp:65-95`).

### Проверить на стенде

- П-С-24: роль с `FEATURE_ACCESS_DEVICES_SETUP`, без `FEATURE_ACCESS_ARCHIVES_SETUP`, с `CAMERA_ACCESS_FULL`: изменить `enabled`, имя и cache-свойство. Повторить без полного объектного доступа и без глобального права. **Запросы записи нужны; успешная правка — только в первом случае.**
- Повторить чтение устройства для этих ролей и проверить immutable/opaque. **Запись не нужна.**

## 7. Итог для планировщика

### 7.1. Таблица для поддельного NGP

| Объект или RPC | Что следует из кода NGP | Что воспроизвести |
|---|---|---|
| Создание `DeviceIpint` | По `storageRef` создаётся один `EmbeddedStorage.0`; `Virtual` выключен | Четыре свойства с defaults; uid/AP; нет томов и `ArchiveContext` |
| `ListUnits*` | Имя, `enabled`, два cache-int; `status` из `enabled` | Диапазоны, immutable/opaque; `not_found` без device setup |
| `ChangeConfig` хранилища | Имя, `enabled`, cache-поля; duplicate `added` отклоняется | Правки пакета устройства, валидация диапазонов, `removed` → `added` |
| Смена модели | Конфигурация строится заново; старая коллекция не сохраняется | Появление/исчезновение и сброс настроек по новой модели |
| Offers и `ListCameras` | `MultimediaStorage` + `StorageSource` на видеоканал и микрофон | `is_embedded`, `Sources/src.<n>`, `defaultState=false`, `archive_bindings` |
| `ListArchives` | Нужен хотя бы один доступный источник; `enabled` не фильтруется | Скрытие без источников; выключенный архив в списке; отдельный `is_activated` |
| История и тома | История идёт через `StorageSource`; `GetVolumesState` требует `MMSS::Storage` | История/ошибки источника; отказ volumes, без выдуманных томов |
| `Replication` | Живёт в приёмнике; встроенный источник становится `BackupSource` | Пять полей, одна камера на объект, `origin_storage_source`, режим always/on-demand |
| Состояние репликации | `IsBackupInProgress`, `GetRestProgress`, тип 32 | Остаток, позиция, `BSP_*`; отдельный предел скорости только через env |
| События | Config пакета + Archive/Component + активация | ADDED/REMOVED/CHANGED архива и источников; не требовать activation для disabled |

### 7.2. Что учесть в плане

1. Не использовать карточку обычного хранилища без изменений: у встроенного нет томов и `ArchiveContext`, а набор свойств другой.
2. Не объявлять `mediaOk` и Profile G как прямые поля NGP. Для них нужны вычисление по доступным ответам или явное «неизвестно».
3. Привязки камер показывать из `ListCameras`/`ListArchives`; запись их через серверный `ArchiveContext` не предлагать.
4. Репликацию настраивать на стороне серверного приёмника. Предел скорости в `Unit` не включать: это env процесса.
5. Для П-С-22…П-С-24 оставить стендовые проверки, потому что код допускает неочевидный `response.added` без объекта и сохраняет выключенный архив в списке.

## 8. Открытые вопросы

Новых решений владельца не требуется. Выбор отображения `mediaOk`, Profile G и состояния репликации остаётся за планировщиком; исследование не подменяет его готовым полем NGP.

## 9. Проверить на стенде: сводный список

| Проверка | Нужна запись на стенде |
|---|---|
| Четыре defaults, правка свойств и границы cache-полей | да |
| `ListCameras`/`ListArchives` и история `src.0`; макрос записи | чтение — нет; включение и макрос — да |
| Создание и работа `Replication`, тип 32 и остаток | да |
| Предел скорости `NGP_REPLICATION_TRAFFIC_LIMIT_FOR_*` | да, плюс изменение окружения процесса |
| Активация и события при enable/disable и add/remove | да |
| Потеря носителя и чтение истории | да, если драйвер поддерживает сценарий |
| П-С-22: модель без хранилища и `response.added` | да |
| П-С-23: выключенное устройство и отсутствие источников | да |
| П-С-24: изолированные права устройства и архива | запросы записи — да; чтение — нет |

## 10. Самопроверка

Команда: `python3 docs/dev-notes/работа/ngp_answers_c_edge_audit.py > docs/dev-notes/работа/ngp_answers_c_edge_audit.out.txt`. Итог: **209 опор, 139 ссылок-диапазонов, 6 вопросов, 4 свойства, 10 строк таблицы подделки, 9 стендовых проверок; расхождений 0**.

Первый прогон нашёл три неверные строки в опорах скрипта и ошибку подсчёта структуры; они исправлены. При рецензии отдельно проверена цепочка `OrderArchive` → `BatchGetArchives` → `Archive.bindings`: она подтверждает, что создание `Replication` получает и встроенный архив, а не только допускает его по отсутствию запрета (`NBL/BatchLoader.cpp:424-449`, `NBL/NodeService.cpp:1538-1556`). Разделы разграничивают конфигурационный offer, рабочее состояние и чтение записей; `enabled` и `is_activated` не приравниваются к `mediaOk`.

## 11. Источники и ревизии

| Репозиторий | Ветка | Коммит | Рабочее дерево |
|---|---|---|---|
| `../ngp.axxon` | `task/PMD-6407_configurator_backend` | `64aaee1c65` | чистое при исследовании |
| `../consolem` | `main` | `5c3d80f` | чистое; контракт не исследовался |
| `../server-vms-course` | `main` | `81244832f` | 2034 изменённых пути при исследовании; не использовался |
| `.` | `kimi/ngp-c-edge` | `fc732dd` | чистое до заметки |
| `proto/ngp/PIN` | — | `64aaee1c65` | совпадает с `../ngp.axxon` |
| `axxon-drivers-pack` | — | `3.94.571` | чтение `Ipint.Virtual.rep` |
| `axxon-detector-pack` | — | `3.17.2.2` | не использовался |
