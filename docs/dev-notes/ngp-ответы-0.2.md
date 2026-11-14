# Ответы исследователя NGP к прототипу 0.2 (Н-20…Н-24)

Вопросы — `docs/dev-notes/исследование-0.2-виды.md`, раздел 8.1. Заметка нужна тому, кто пишет план 0.2 и ADR-006, дописывает поддельный NGP и адаптер. Ответы на Н-1…Н-19 — в `ngp-ответы-0.0.md`, `ngp-ответы-0.1.md`, `ngp-ответы-0.1б.md`; здесь они только используются.

Сокращения: `P` = `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`, `NBL` = `../ngp.axxon/BL/NativeBL`. Ревизия NGP — `task/ai-bootstrap` `13eb1a57fb`, рабочее дерево чистое. Ссылки проверены скриптом `docs/dev-notes/работа/ngp_answers_02_audit.py` (раздел 6).

Поведение, которое видно только на живой системе, помечено `UNVERIFIED` и внесено в `docs/dev-notes/проверки-на-стенде.md` (П2-1…П2-4).

## 0. Краткий вывод

- **Н-20. Потоки камеры — один `ListUnits` на uid видеоканала, а не на устройство.** По умолчанию NGP отдаёт видеоканалы в ответе на устройство укороченными, без потоков. Поток — объект типа `Streaming` с uid `<uid канала>/Streaming.<номер>`. Частота кадров, разрешение и кодек приходят свойствами потока. Запрос можно делать пакетом по многим каналам.
- **Н-21. Диапазоны стоят дёшево.** NGP берёт каталог драйвера из репозитория устройств в памяти и камеру не опрашивает. Но у «универсальной» модели (`generic`) каталога нет: у её потоков нет ни частоты кадров, ни разрешения, ни кодека.
- **Н-22. Из 41 свойства профиля `vms.camera/1` источник в NGP нашёлся у 25.** Это устройство, видеоканал, поток, привязка к хранилищу и наличие PTZ. Для остальных 16 в `ConfigurationService` источника нет. По решению В-17 они идут в схему с `readOnly`.
- **Н-23. Прямого соответствия видам детекторов консоли нет.** У детектора NGP есть имя из каталога и группы `EDetectorsGroup`. Группы дают `motion` и `lpr`. Для `linecross`, `abandoned`, `disappeared`, `crowd` своей группы нет: нужна таблица имён детекторов, а её можно собрать только по каталогу на стенде. Общего свойства «чувствительность» нет: у каждого детектора свои параметры.
- **Н-24. Из полей сервера есть только адрес и порт, и то без гарантии.** Их можно взять из `grpc_endpoints` узла, но формат строки не проверен. Роли, маски, шлюза и DNS в NGP нет.

Ниже — доказательства по каждому вопросу.

## 1. Н-20. Потоки камеры

**Короткий ответ.** `ListUnits(["hosts/<узел>/DeviceIpint.<n>/VideoChannel.<канал>"])` с маской `VM_WITH_SUB_UNITS | VM_WITH_PROPERTIES` отдаёт канал с потоками.

### Доказательства

- Типы: канал — `VideoChannel`, поток — `Streaming` (`NBL/IpintConfigurator.cpp:86-87`).
- В ответе на устройство каналы заполняет `ListVideoSources`, и признак укорачивания берётся из переменной `NGP_TOGGLE_STRIPPED_VIDEO_CHANNEL` (`NBL/IpintListUnit.cpp:839-853`). По умолчанию она включена (`../ngp.axxon/Vendor/RuntimeConfig/src/Envar.cpp:1532-1536`). Укороченный канал заканчивается до свойств и детей (`NBL/IpintListUnit.cpp:620-621`).
- Запрос на uid канала идёт в `GetVideoSourceUnit` (`NBL/IpintConfigurator.cpp:463`). Тот вызывает `FillVideoSourceUnit` без укорачивания (`NBL/IpintListUnit.cpp:807-823`).
- Потоки — дети канала: uid `<uid канала>/Streaming.<номер>` (`NBL/IpintListUnit.cpp:710-730`). Поля потока: `type`, `display_id`, `display_name`, `uid`, `access_point` = точка доступа `SourceEndpoint.video:<канал>:<номер>`, `status` по включённости (`NBL/IpintListUnit.cpp:187-192`).
- Свойства потока: `stream_index`, `streaming_id` (`NBL/IpintListUnit.cpp:199-212`); `enabled` — у всех, кроме основного, который выключить нельзя (`:214-217`); параметры драйвера, кодек, ТВ-стандарт, частота кадров и разрешение (`:228-262`).
- Привязки потока к хранилищам приходят в том же ответе (`NBL/IpintListUnit.cpp:196`).

### Что значит для адаптера и поддельного NGP

- Карточка камеры: 1 `ListUnits` на uid канала. Потоки многих камер можно прочитать одним пакетом uid; страниц у `ListUnits` нет (Н-11).
- uid потока консоли строится из uid канала и номера (ADR-015), без разбора uid NGP.
- Поддельный NGP: на uid канала отдавать `Streaming` с `fps`, разрешением и кодеком; на uid устройства — канал с `stripped=true` и без детей.
- `UNVERIFIED`: значение `NGP_TOGGLE_STRIPPED_VIDEO_CHANNEL` на стенде.

## 2. Н-21. Цена `VM_WITH_PROPERTY_RANGES`

**Короткий ответ.** Ограничения берутся из каталога драйвера в памяти; камеру NGP при этом не опрашивает.

### Доказательства

- Каталог модели (`ModelInfo`) находится при загрузке настроек устройства по производителю, модели и прошивке в индексе репозитория устройств (`NBL/IpintConfiguratorHelper.cpp:3593-3613`). Индекс хранится в загрузчике репозитория (`NBL/DeviceInfoLoader.h:144-145`).
- `DriverInfo` и `DeviceInfo` возвращают ссылку на уже найденный каталог (`NBL/IpintConfiguratorHelper.cpp:2360-2380`).
- Для модели `generic` (`NBL/ComponentModel.cpp:30`, проверка — `NBL/IpintConfiguratorHelper.cpp:2333-2336`) обе функции возвращают пустой каталог. Тогда описание потока обрывается на поиске потока в каталоге (`NBL/IpintListUnit.cpp:232-234`): нет ни кодека, ни частоты кадров, ни разрешения.

### Что значит для адаптера

- Запрашивать ограничения можно на каждую карточку: дополнительных обращений к устройству нет. Время ответа надо измерить на стенде (`UNVERIFIED`).
- У камеры `generic` поля `fps`, `res`, `codec`, `resOptions` пустые. Карточка должна это выдерживать.

## 3. Н-22. Источники свойств профиля `vms.camera/1`

**Короткий ответ.** Источник есть у 25 свойств из 41 (счёт — скрипт, раздел 6).

| Свойство консоли | Источник NGP | Где |
|---|---|---|
| `identifier`, `ip`, `port`, `vendor`, `model`, `serverId` | устройство и индекс (ADR-016) | `docs/dev-notes/ngp-ответы-0.1.md`, Н-9 |
| `enabled` | `enabled` видеоканала | `NBL/IpintListUnit.cpp:682` |
| `videoChannel` | `channel_id` видеоканала (только чтение) | `NBL/IpintListUnit.cpp:634` |
| `firmware`, `mac` | `firmware`, `mac_address` устройства | `NBL/IpintConfigurator_DeviceProperties.cpp:107-108` |
| `login`, `password` | `user`, `password` устройства; пароль — секрет (ADR-018) | `NBL/IpintConfigurator_DeviceProperties.cpp:117-118` |
| `lat`, `lon`, `azimuth` | `geoLocationLatitude`, `…Longitude`, `…Azimuth`: у устройства, у канала регистратора; пределы −90…90, −180…180, 0…360 | `NBL/IpintConfigurator_DeviceProperties.cpp:135`, `NBL/IpintListUnit.cpp:660-671`, `NBL/IpintConfiguratorHelper.cpp:147-152` |
| `fps`, `res`, `codec`, `resOptions` | свойства основного потока; `resOptions` — перечень разрешений при `VM_WITH_PROPERTY_RANGES` | раздел 1, `NBL/IpintListUnit.cpp:87-115` |
| `archiveId`, `extraArchives` | привязки `ArchiveContext` (ADR-016; основная — Н-16) | `docs/dev-notes/ngp-ответы-0.1.md`, Н-8 |
| `retentionDays`, `preRecordSec`, `stream` | `day_depth`, `prerecord_sec`, `streaming_id` привязки | `NBL/ArchiveConfigurator.cpp:67-69`, `:586-621` |
| `ptz` | есть объект `Telemetry` у устройства или канала | `NBL/IpintConfigurator.cpp:1855-1861` |

Без источника в `ConfigurationService` остались 16 свойств: `alarmKinds`, `audioDeviceId`, `configMode`, `detectorOptions`, `labels`, `minDepthDays`, `presetMax`, `presets`, `recordDetectorIds`, `recordMode`, `recordScheduleId`, `replicaFrom`, `rtspUrl`, `short`, `templateId`, `unitOptions`.

Кандидаты, которые не проверялись и требуют отдельного вопроса:
- `presets`, `presetMax` — `TelemetryService.GetPresetsInfo` (`P/ptz/Telemetry.proto:537`), не `ConfigurationService`;
- `recordMode` — `constant_recording` привязки даёт только «пишет всегда или нет» (`NBL/ArchiveConfigurator.cpp:586`);
- `detectorOptions` — перечень детекторов в фабрике видеоканала (`NBL/IpintListUnit.cpp:798`);
- `templateId`, `configMode` — шаблоны устройства (`assigned_templates`, `P/config/ConfigurationService.proto:89`); это поля создания, а не чтения.

## 4. Н-23. Вид детектора и чувствительность

**Короткий ответ.** Вид консоли выводится из групп детектора только для `motion` и `lpr`. Остальное требует таблицы имён детекторов. Чувствительность — параметр конкретного детектора.

### Доказательства

- В конфигурации тип детектора — строковое свойство `detector` только для чтения: имя из каталога (`NBL/DetectorConfigurator.cpp:106`, `:821-825`). В коде NativeBL названы только `MotionDetection` и `SceneDescription` (`NBL/DetectorConfigurator.cpp:99-100`). Остальные имена — данные каталога детекторов, а не код.
- `domain.Detector` несёт `type`, `type_name` и `groups` (`P/domain/Domain.proto:255-264`). Группы копируются из описания детектора в каталоге (`NBL/ComponentConverter.cpp:711-716`).
- Группы `EDetectorsGroup` (`P/events/Events.proto:153-178`): движение, трекер, лица, ситуационный, номера, звук, огонь и другие. Отдельных групп для пересечения линии, оставленного предмета, исчезновения и скопления нет.
- Общего свойства чувствительности в коде нет. Параметры детектора приходят из каталога (`NBL/DetectorConfigurator.cpp:1009-1010`). Имя `Sensitivity` встречается только в модульном тесте (`NBL/test/TestGenerics.cpp:51`).

### Что значит для адаптера

| `detectorKind` консоли | Источник |
|---|---|
| `motion` | группа `DG_MOTION_DETECTOR` |
| `lpr` | группа `DG_LPR_DETECTOR` |
| `linecross`, `abandoned`, `disappeared`, `crowd` | таблица имён каталога — собрать на стенде (`UNVERIFIED`) |
| `other` | всё остальное |

`sensitivity` — без источника, по решению В-17 `readOnly`. Параметры детектора целиком — кандидат для схемы на объект, как у камеры (П2-2).

## 5. Н-24. Поля сервера

**Короткий ответ.** `ip` и `port` можно взять из `grpc_endpoints` узла, но формат не проверен. `role`, `netmask`, `gateway`, `dns` в NGP нет.

### Доказательства

- `ListUnits` описывает узел только именем (`NBL/NodesConfigurator.cpp:140-144`).
- `DomainManager.Node`: `name`, `display_name`, `state`, `integrity_state`, `grpc_endpoints`, `corba_endpoints` (`P/domain/DomainManager.proto:46-54`). `grpc_endpoints` — строка `NativeBLEndpoints` состояния узла, разрезанная по запятым (`NBL/DomainManager.cpp:79-101`).
- `GetHostPlatformInfo` отдаёт ОС, имя компьютера, версию сервера и сведения о целостности, без сети (`P/domain/Domain.proto:547-559`).
- В proto NGP нет полей `netmask`, `gateway`, `dns` (поиск по `bl.grpc.proto/protos`, раздел 6).

### Что значит для адаптера

- `ip` и `port` — из первой точки `grpc_endpoints`, если формат окажется «адрес:порт» (`UNVERIFIED`, проверка на стенде). Иначе — без источника.
- `role`, `netmask`, `gateway`, `dns`, `labels` — без источника, `readOnly` (В-17).

## 6. Самопроверка

Скрипт `docs/dev-notes/работа/ngp_answers_02_audit.py`: опорные строки, ссылки `путь:строка`, счёт свойств профиля `vms.camera/1` с источником и без, поиск сетевых полей в proto. Вывод — `docs/dev-notes/работа/ngp_answers_02_audit.out.txt`: свойств профиля 41, с источником 25, без источника 16; полей `netmask`/`gateway`/`dns` в proto — 0; опор 30, ссылок-диапазонов 45, расхождений 0.

Исправлено при самопроверке: ручной счёт «21 из 41» заменён счётом скрипта «25 из 41»; поправлены шесть ссылок: четыре сдвинуты на одну строку, две указывали не на то место (`NBL/IpintListUnit.cpp:798`, `P/config/ConfigurationService.proto:89`).
