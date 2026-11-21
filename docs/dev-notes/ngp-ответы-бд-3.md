# Ответы исследователя NGP к «Большому домену»: источники полей камеры (Н-43)

Вопросы пришли из brief для плана `docs/plans/большой-домен.md` (раздел 3.4, задача БД-5) и для решения об индексе, который системный аккаунт строит при старте. Планировщик должен понять, можно ли убрать `ListCameras` из `internal/index/load.go:164-186`. Заметка нужна также адаптеру `internal/ngp` и поддельному NGP.

Сокращения: `P` = `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`, `NBL` = `../ngp.axxon/BL/NativeBL`, `NBLO` = `../ngp.axxon/BL/NativeBL.offers`, `NCN` = `../ngp.axxon/Notification/CommonNotificationCpp`, `SDK` = `../ngp.axxon/external/axxonsoft.sdk`. Скрипт проверки — `docs/dev-notes/работа/ngp_answers_bd3_audit.py`.

Термины. Точка доступа (`access_point`) — строка, под которой объект опубликован в топологии NGP. Предложение (offer) — запись, из которой NativeBL строит топологию. `UnitDescriptor.status` — признак включения объекта, а не наличие связи с ним. Кэшируемое событие — последнее состояние, которое сервер отправляет новому подписчику. В таблицах знак `•` отмечает поле, которое бакенд читает в `internal/ngp/cameras.go:109-148`; остальные поля бакенд не читает. Для `Camera.ptzs` бакенд проверяет только длину списка и не читает поля вложенного `Telemetry`.

## 0. Краткий вывод

- **Н-43.1 — частично.** `ListUnits*` покрывает основные свойства камеры, потоки, детекторы и наличие PTZ, но не заменяет `group_ids`, точный `camera_access`, `incomplete` и ряд вычисленных полей. События обычно содержат только идентификатор и требуют повторного чтения. Таблицы ниже покрывают 40 полей `Camera`, 7 полей `VideoStreaming`, 19 полей `Detector` и 10 полей `Telemetry`.
- **Н-43.2 — нет.** Ни `GroupManager`, ни `ListUnits*`, ни `GroupMembershipChangedEvent` не отдают список камер группы. Состав по-прежнему восстанавливают обходом `ListCameras(group_ids)` или полным снимком `ListCameras`.
- **Н-43.3 — частично.** `DomainNotifier.PullEvents` отдаёт кэшируемые `ObjectActivatedEvent`, но не гарантирует запись для каждой камеры и не повторяет правило «камера активна, если активен любой поток». `GetCamerasByComponents` возвращает ту же активность и `camera_access` для известного компонента, но не решает первоначальный обход домена. Дешёвого RPC с точным `camera_access` всей текущей сессии не найдено.
- **Н-43.4 — да.** `ListUnits*` отдаёт `traits.detectorsGroup` из каталога драйвера. Строки надо разделить по запятой и перевести таблицей `DetectorsGroupFromString`; выводить группу из одного имени `detector` не нужно.
- **Итог.** Полностью убрать `ListCameras` из загрузки нельзя, пока индексу нужны папки и права сессии. Можно убрать `VIEW_MODE_FULL`: базовый ответ сохраняет `group_ids`, `camera_access`, `is_activated` и основные поля, а дети уже доступны через `ListUnits*`.

## 1. Н-43.1. Источники каждого поля `domain.Camera`

**Вопрос brief.** «Для каждого поля `domain.Camera` (`../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto`, сообщение `Camera` и вложенные `VideoStream`, `Detector`, `Ptz`) — есть ли те же данные: (а) в `ConfigurationService.ListUnits*` (свойства и дети устройства, канала, потока, детектора), (б) в `GroupManager`, (в) в событиях NGP, (г) только в `DomainService`. Поля, которые бакенд сейчас читает, — `internal/ngp/cameras.go:109-148».`

**Короткий ответ.** Частично. В proto сообщение называется `VideoStreaming`, а PTZ описывает сообщение `Telemetry` (`P/domain/Domain.proto:15-27`, `:111-130`). Ниже «да» означает, что `ListUnits*` отдаёт то же значение или его непосредственный источник. «Частично» означает, что бакенду нужны дополнительные правила или что совпадает только часть семантики.

### 1.1. Как читать таблицы

`UnitDescriptor` содержит `uid`, `display_id`, `display_name`, `access_point`, свойства, признаки `traits`, детей и `status` (`P/config/ConfigurationService.proto:27-99`). Прямого `ListUnits` устройства с маской 5 NativeBL строит `DeviceIpint`, его `VideoChannel`, потоки и связанные дети (`NBL/IpintConfigurator.cpp:302-367`, `NBL/IpintListUnit.cpp:563-607`, `:709-759`).

В колонке «События» используются три разных ответа:

- **значение** — событие содержит новое значение поля;
- **сигнал** — `ConfigChangedEvent` содержит имя пакета и `etag`, а `CameraChangedEvent`/`ComponentChangedEvent` содержат только `id` и действие; значение надо перечитать (`P/events/Events.proto:1079-1122`, `:2068-2100`, `NBL/TopologyProvider.cpp:261-279`, `:410-428`);
- **нет** — событие с таким значением в проверенных типах не найдено.

`GroupManager.Group` содержит только свойства самой группы, вложенные группы и разрешения; списка объектов в сообщении нет (`P/groups/GroupManager.proto:17-26`). Поэтому «часть ACL» в таблице означает только один вход для вычисления прав, а не готовое право текущей сессии. Вычисление объединяет глобальные, групповые и объектные разрешения всех активных ролей, а для частной охраны использует логин (`NBL/PermissionsChecker.cpp:650-677`, `:687-724`).

### 1.2. Поля `Camera`

Схема полей — `P/domain/Domain.proto:318-389`. Конвертер `DomainService` заполняет основные свойства в `fillCamera`, а права и охрану добавляет `NodeService` (`NBL/ComponentConverter.cpp:186-259`, `NBL/NodeService.cpp:2131-2151`).

| Поле | Бакенд | ConfigurationService `ListUnits*` | GroupManager | События | Только DomainService |
|---|:---:|---|---|---|---|
| `Camera.access_point` | • | Да: `VideoChannel.access_point` (`NBL/IpintListUnit.cpp:576-607`). | Нет (`P/groups/GroupManager.proto:17-26`). | Сигнал; `CameraChangedEvent.id` (`P/events/Events.proto:1079-1094`). | Нет. |
| `Camera.incomplete` | — | Нет: `UnitDescriptor.stripped` описывает укороченный ответ, а не нелокальную камеру (`P/config/ConfigurationService.proto:72-78`, `NBL/ComponentConverter.cpp:197-202`). | Нет. | Сигнал без этого значения. | Да. |
| `Camera.display_name` | • | Частично: есть сырое имя канала; подстановку имени устройства и имени по умолчанию надо повторить (`NBL/IpintListUnit.cpp:591-603`, `NBL/FriendlyNameDecorator.cpp:160-174`). | Нет. | Сигнал. | Частично: готовое украшенное имя. |
| `Camera.display_id` | • | Да: дескриптор канала вызывает тот же `DisplayIdDecorator` (`NBL/IpintListUnit.cpp:580-605`, `NBL/FriendlyNameDecorator.cpp:335-337`). Сырое свойство `display_id` — другое значение (`NBL/IpintListUnit.cpp:644-658`). | Нет. | Сигнал. | Нет. |
| `Camera.ip_address` | • | Да: свойство `address` устройства (`NBL/IpintConfigurator_DeviceProperties.cpp:110-115`). | Нет. | Сигнал. | Нет. |
| `Camera.port` | • | Да: свойство `port` устройства (`NBL/IpintConfigurator_DeviceProperties.cpp:110-115`). | Нет. | Сигнал. | Нет. |
| `Camera.camera_access` | • | Нет: `ListUnits*` лишь скрывает или делает свойства неизменяемыми, но не отдаёт `ECameraAccess` (`NBL/IpintListUnit.cpp:609-617`, `NBL/IpintConfiguratorHelper.cpp:2077-2105`). | Только часть ACL (`NBL/PermissionsChecker.cpp:200-240`). | Нет. | Да для точного значения сессии; роль-based альтернатива разобрана в Н-43.3. |
| `Camera.vendor` | • | Да: `vendor` устройства (`NBL/IpintConfigurator_DeviceProperties.cpp:104-105`). | Нет. | Сигнал. | Нет. |
| `Camera.model` | • | Да: `model` устройства (`NBL/IpintConfigurator_DeviceProperties.cpp:104-106`). | Нет. | Сигнал. | Нет. |
| `Camera.model_display_name` | — | Да: локализованное `model_display_name` устройства (`NBL/IpintConfigurator_DeviceProperties.cpp:104-107`). | Нет. | Сигнал. | Нет. |
| `Camera.firmware` | — | Да: `firmware` устройства (`NBL/IpintConfigurator_DeviceProperties.cpp:106-108`). | Нет. | Сигнал. | Нет. |
| `Camera.comment` | — | Да: свойство `comment` канала (`NBL/IpintListUnit.cpp:673-682`). | Нет. | Сигнал. | Нет. |
| `Camera.armed` | — | Нет. | Нет. | Значение `CameraArmStateEvent.state` и точка доступа (`P/events/Events.proto:1298-1312`, `NBL/EventTransform.cpp:1512-1540`). | Да для начального значения; событие не названо кэшируемым. |
| `Camera.geo_location_latitude` | — | Да с правилом наследования: координаты канала или устройства (`NBL/IpintListUnit.cpp:660-670`, `NBL/IpintConfigurator_DeviceProperties.cpp:132-135`). | Нет. | Сигнал. | Нет, если повторить выбор источника `NBL/ComponentConverter.cpp:204-216`. |
| `Camera.geo_location_longitude` | — | Да с тем же наследованием (`NBL/IpintListUnit.cpp:660-670`). | Нет. | Сигнал. | Нет, с тем же правилом. |
| `Camera.geo_location_azimuth` | — | Да с тем же наследованием (`NBL/IpintListUnit.cpp:660-670`). | Нет. | Сигнал. | Нет, с тем же правилом. |
| `Camera.breaks_unused_connections` | — | Да: одноимённое свойство устройства (`NBL/IpintConfigurator_DeviceProperties.cpp:129-130`). | Нет. | Сигнал. | Нет. |
| `Camera.serial_number` | — | Да: `serial_number` устройства (`NBL/IpintConfigurator_DeviceProperties.cpp:132-133`). | Нет. | Сигнал. | Нет. |
| `Camera.video_streams` | • | Да: дети `Streaming` канала с маской `VM_WITH_SUB_UNITS` (`NBL/IpintListUnit.cpp:709-729`). | Нет. | Сигнал `ComponentChangedEvent`; поток входит в событийные типы (`NBL/ComponentModel.h:1330-1350`). | Нет для состава и настроек. |
| `Camera.microphones` | — | Частично: дети `Microphone` устройства есть (`NBL/IpintConfigurator.cpp:1815-1831`), но `DomainService` отфильтровывает их по `HasMicAccess` и добавляет `microphone_access` (`NBL/NodeService.cpp:285-297`). | Часть ACL. | Сигнал; активность отдельно даёт `ObjectActivatedEvent`. | Частично: видимый сессии состав и право. |
| `Camera.ptzs` | • | Частично: дети `Telemetry` показывают наличие PTZ (`NBL/IpintConfigurator.cpp:1853-1861`), но `DomainService` фильтрует их по `HasPTZAccess` и добавляет приоритет (`NBL/NodeService.cpp:306-314`). | Часть ACL. | Сигнал; активность отдельно даёт `ObjectActivatedEvent`. | Частично: видимый сессии состав и право. |
| `Camera.has_archive_bindings` | — | Частично: `ArchiveContext` доступны только с `FEATURE_ACCESS_ARCHIVES_SETUP` (`NBL/ArchiveConfigurator.cpp:811-821`, `:893-897`). `DomainService` ставит признак для любого невстроенного `StorageSource` до проверки права на архив (`NBL/NodeService.cpp:339-349`). | Нет. | Сигнал пакета хранилища. | Да для чтения без `FEATURE_ACCESS_ARCHIVES_SETUP`; сам признак не фильтруется по archive access. |
| `Camera.archive_bindings` | — | Частично: `ArchiveContext` и его свойства доступны (`NBL/ArchiveConfigurator.cpp:893-897`, `:935-942`), а `DomainService` собирает `ArchiveBinding`, источники и признак default с проверкой прав (`NBL/NodeService.cpp:344-377`). | Нет. | Сигнал пакета хранилища. | Частично: готовая структура и видимость. |
| `Camera.ray` | — | Да: связанные дети и `Ray` с основными свойствами (`NBL/IpintConfigurator.cpp:1733-1773`, `NBL/IpintListUnit.cpp:1360-1374`). | Нет. | Сигнал `ComponentChangedEvent`. | Нет для конфигурации. |
| `Camera.relay` | — | Да: связанные дети и `Relay` (`NBL/IpintConfigurator.cpp:1733-1773`, `NBL/IpintListUnit.cpp:1388-1403`). | Нет. | Сигнал `ComponentChangedEvent`. | Нет для конфигурации. |
| `Camera.detectors` | • | Да: встроенные детекторы — дети канала, серверные — отдельные `AVDetector`/`AppDataDetector` с `traits.camera_ref` (`NBL/IpintListUnit.cpp:732-754`, `NBL/DetectorConfigurator.cpp:803-837`). | Нет. | Сигнал `ComponentChangedEvent`. | Нет для конфигурации; связь серверного детектора надо читать из `camera_ref`. |
| `Camera.offline_detectors` | — | Частично: узел отдаёт `OfflineAnalytics`, а прямой `ListUnits` отдаёт его свойства (`NBL/NodesConfigurator.cpp:212-214`, `NBL/OfflineAnalyticsConfig.cpp:195-224`); связи с родительским детектором и камерой в этом ответе нет. | Нет. | Сигнал. | Частично: готовая связь с камерой. |
| `Camera.group_ids` | • | Нет: свойства и дети канала не содержат членства (`NBL/IpintListUnit.cpp:632-702`, `:709-759`). | Нет: ни `Group`, ни ответы списка не содержат объектов (`P/groups/GroupManager.proto:17-26`, `:61-75`). | Только `group_id`, без камер (`P/events/Events.proto:1715-1718`). | Да. |
| `Camera.is_activated` | • | Нет: `UnitDescriptor.status` строится из `vc.enabled` (`NBL/IpintListUnit.cpp:601-607`). | Нет. | Частично: кэшируемое `ObjectActivatedEvent.is_activated`; оговорки — в Н-43.3 (`NBL/StateEventsBroker.cpp:24-65`). | Да для точного начального значения с правилом любого активного потока (`NBL/ComponentConverter.cpp:223-246`). |
| `Camera.text_sources` | — | Частично: `TextEventSource` читаются как дети (`NBL/IpintConfigurator.cpp:1797-1813`), но `DomainService` показывает только источники со ссылкой (`NBL/NodeService.cpp:329-337`). | Нет. | Сигнал `ComponentChangedEvent`. | Частично: отобранный состав. |
| `Camera.speakers` | — | Да: дети `Speaker` устройства (`NBL/IpintConfigurator.cpp:1834-1850`). | Нет. | Сигнал; активность отдельно даёт `ObjectActivatedEvent`. | Нет для конфигурации. |
| `Camera.enabled` | • | Частично: канал отдаёт только `vc.enabled`; `ListCameras` получает `GetEnabled() && ch.enabled` устройства и канала (`NBL/IpintListUnit.cpp:601-607`, `:682`, `NBL/IpintConfiguratorHelper.cpp:2821-2824`, `:2840`). | Нет. | Сигнал. | Нет, если объединить признаки предков. |
| `Camera.panomorph` | — | Да: мета-параметры канала перечислены в `CHANNEL_META_PARAMS_MAP` и попадают в свойства (`NBL/IpintConfiguratorHelper.cpp:159-205`, `NBL/IpintListUnit.cpp:684`). | Нет. | Сигнал. | Нет, после сборки в `Panomorph`. |
| `Camera.video_buffer_size` | — | Да: `videoBufferSize` канала (`NBL/IpintConfiguratorHelper.cpp:206-210`, `NBL/IpintListUnit.cpp:684`). | Нет. | Сигнал. | Нет. |
| `Camera.video_buffer_enabled` | — | Да: `isVideoBufferOn` канала (`NBL/IpintConfiguratorHelper.cpp:211-212`, `NBL/IpintListUnit.cpp:684`). | Нет. | Сигнал. | Нет. |
| `Camera.alternative_view` | — | Да: `alternativeCameraName` и `secondAlternativeCameraName` канала (`NBL/IpintConfiguratorHelper.cpp:213-220`, `NBL/IpintListUnit.cpp:684`). | Нет. | Сигнал. | Нет, после сборки сообщения. |
| `Camera.type` | — | Да: `cameraType` канала (`NBL/IpintConfiguratorHelper.cpp:221-228`, `NBL/IpintListUnit.cpp:684`). | Нет. | Сигнал. | Нет. |
| `Camera.privacy_mask` | — | Да: дети `PrivacyMask` содержат id, полигон и тип (`NBL/IpintListUnit.cpp:533-560`, `P/primitive/Primitives.proto:112-127`). | Нет. | Сигнал пакета; `CameraChangedEvent` не гарантировано, потому что маски не входят в хэш камеры (`NBL/ComponentModel.cpp:346-390`). | Нет. |
| `Camera.overlay_text_settings` | — | Да: JSON-свойство `overlayTextSettings` канала с описанием protobuf (`NBL/IpintConfiguratorHelper.cpp:229-249`, `NBL/IpintListUnit.cpp:684`). | Нет. | Сигнал. | Нет, после разбора JSON. |
| `Camera.device_id` | • | Да как связь: `ListUnits` устройства возвращает его `uid`, а канал является ребёнком этого устройства (`NBL/IpintConfigurator.cpp:302-310`, `:353-355`, `NBL/IpintListUnit.cpp:601-605`). | Нет. | Сигнал. | Нет. |

### 1.3. Поля `VideoStreaming`

Схема — `P/domain/Domain.proto:15-27`. Бакенд читает пять полей из семи; не читает `decoder_acess_point` и `is_activated` (`internal/ngp/cameras.go:125-133`).

| Поле | Бакенд | ConfigurationService `ListUnits*` | GroupManager | События | Только DomainService |
|---|:---:|---|---|---|---|
| `VideoStreaming.stream_acess_point` | • | Да: `Streaming.access_point` (`NBL/IpintListUnit.cpp:183-192`). | Нет. | Сигнал `ComponentChangedEvent.id`. | Нет. |
| `VideoStreaming.decoder_acess_point` | — | Не найдено среди свойств и детей `Streaming` (`NBL/IpintListUnit.cpp:168-250`). Значение строится из обратной связи предложений (`NBL/ComponentModel.cpp:564-570`, `:617-632`). | Нет. | Сигнал; связь входит в хэш потока (`NBL/ComponentModel.cpp:56-64`). | Да. |
| `VideoStreaming.enabled` | • | Частично: свойство и `status` содержат `vs.enabled`; предложение для `ListCameras` дополнительно умножает его на включение устройства и канала (`NBL/IpintListUnit.cpp:192`, `:213-216`, `NBL/IpintConfiguratorHelper.cpp:2821-2824`, `:2894-2895`). | Нет. | Сигнал. | Нет, если объединить предков. |
| `VideoStreaming.display_name` | • | Да: локализованное имя по номеру потока (`NBL/IpintListUnit.cpp:183-190`, `NBL/ComponentModel.cpp:2251-2254`). | Нет. | Сигнал. | Нет. |
| `VideoStreaming.display_id` | • | Да: дескриптор потока (`NBL/IpintListUnit.cpp:183-191`). | Нет. | Сигнал. | Нет. |
| `VideoStreaming.fps` | • | Частично: есть свойство `fps`; при его отсутствии `ListUnits*` использует `picture.defaultFPS`, а предложение `ListCameras` — 30 (`NBL/IpintListUnit.cpp:62-65`, `NBL/IpintConfiguratorHelper.cpp:621`, `:2882-2888`). | Нет. | Сигнал. | Частично: значение по умолчанию может отличаться. |
| `VideoStreaming.is_activated` | — | Нет: `status` означает `enabled` (`NBL/IpintListUnit.cpp:186-192`). | Нет. | Значение `ObjectActivatedEvent` по точке доступа потока (`NBL/StateEventsBroker.cpp:32-44`). | Нет при наличии кэшированного события; иначе начальное значение надо получить из `DomainService`. |

### 1.4. Поля `Detector`

Схема — `P/domain/Domain.proto:255-287`. Бакенд читает `access_point`, `display_name`, `display_id`, `type`, `enabled` и `groups` (`internal/ngp/cameras.go:134-145`).

| Поле | Бакенд | ConfigurationService `ListUnits*` | GroupManager | События | Только DomainService |
|---|:---:|---|---|---|---|
| `Detector.access_point` | • | Да для серверного и встроенного детектора (`NBL/DetectorConfigurator.cpp:803-810`, `NBL/IpintListUnit.cpp:399-415`). | Нет. | Сигнал `ComponentChangedEvent.id`. | Нет. |
| `Detector.display_name` | • | Да для live-детектора (`NBL/DetectorConfigurator.cpp:803-810`, `NBL/IpintListUnit.cpp:403-415`). У offline `DomainService` добавляет имя родителя, а `ListUnits*` этого не делает (`NBL/FriendlyNameDecorator.cpp:206-216`, `NBL/OfflineAnalyticsConfig.cpp:206-215`). | Нет. | Сигнал. | Частично: украшенное имя offline. |
| `Detector.display_id` | • | Да для live-детектора (`NBL/DetectorConfigurator.cpp:803-810`, `NBL/IpintListUnit.cpp:409-415`). Offline имеет другое правило именования (`NBL/ComponentModel.cpp:1132-1135`, `NBL/OfflineAnalyticsConfig.cpp:206-210`). | Нет. | Сигнал. | Частично: id offline. |
| `Detector.parent_detector` | — | Не найдено в `ListUnits*`: свойства и `traits` серверного детектора перечислены без него (`NBL/DetectorConfigurator.cpp:816-845`, `:1009-1017`). В топологии поле читается из `parent_detector` предложения (`NBL/ComponentModel.cpp:1127-1130`). | Нет. | Сигнал; родитель входит в хэш детектора (`NBL/ComponentModel.cpp:147-162`). | Да для `ListUnits*`-замены. Отдельный `ConfigurationService.ListSimilarUnits` содержит родителя, но это другой RPC (`NBL/ConfigurationService.cpp:1575-1607`). |
| `Detector.type` | • | Да: свойство `detector` серверного или `detector_name` встроенного детектора (`NBL/DetectorConfigurator.cpp:822-829`, `NBL/IpintListUnit.cpp:461-467`). | Нет. | Сигнал. | Нет. |
| `Detector.type_name` | — | Да как `display_value` свойства типа (`NBL/DetectorConfigurator.cpp:825-829`, `NBL/IpintListUnit.cpp:463-467`). | Нет. | Сигнал. | Нет. |
| `Detector.is_activated` | — | Нет: `status` строится из `enabled` (`NBL/DetectorConfigurator.cpp:803-810`, `NBL/IpintListUnit.cpp:410-415`). | Нет. | Значение `ObjectActivatedEvent`; для сервисного состояния NativeBL сопоставляет детектор с `EventSupplier` (`NBL/StateEventsBroker.cpp:317-349`). | Нет при наличии кэша; иначе начальное значение даёт `DomainService`. |
| `Detector.groups` | • | Да: `traits.detectorsGroup`; правило — Н-43.4 (`NBL/DetectorConfigurator.cpp:333-347`, `:825-830`). | Нет. | Сигнал; группы входят в хэш (`NBL/ComponentModel.cpp:147-171`). | Нет при найденном каталоге драйвера. |
| `Detector.scene_descriptions` | — | Не найдено в свойствах и детях `ListUnits*`; конвертер собирает их из связанных `AppDataSource` (`NBL/ComponentConverter.cpp:664-673`). | Нет. | Сигнал `ComponentChangedEvent`; `AppDataSource` входит в событийные типы (`NBL/ComponentModel.h:1330-1347`). | Да. |
| `Detector.events` | — | Да как строка `event_types`; `AddEventTypesProp` соединяет записи через запятую (`NBL/DetectorConfigurator.cpp:1012-1017`, `:3187-3193`, `NBL/IpintListUnit.cpp:469-474`). | Нет. | Сигнал; события входят в хэш (`NBL/ComponentModel.cpp:164-168`). | Нет, после разбора id и типа. |
| `Detector.enabled` | • | Частично: серверный детектор отдаёт свой флаг, а предложение встроенного дополнительно учитывает устройство и канал (`NBL/DetectorConfigurator.cpp:803-810`, `:819-820`, `NBL/IpintConfiguratorHelper.cpp:2821-2824`, `:2931`). | Нет. | Сигнал. | Нет, если объединить предков встроенного детектора. |
| `Detector.is_realtime_recognition_enabled` | — | Частично: `EnableRealtimeRecognition` отдаётся только при найденном источнике распознавания; предложение `ListCameras` по умолчанию считает отсутствующее значение `true` (`NBL/DetectorConfigurator.cpp:976-979`, `:498-510`). | Нет. | Сигнал. | Частично: готовое значение по умолчанию. |
| `Detector.is_recording_objects_tracking_enabled` | — | Частично: `EnableRecordingObjectsTracking` вычисляется из VMDA и отдаётся не всем типам; предложение по умолчанию использует `true` (`NBL/DetectorConfigurator.cpp:983-998`, `:498-510`). | Нет. | Сигнал. | Частично: готовое значение по умолчанию. |
| `Detector.storyboard` | — | Частично: у встроенного детектора есть `traits.storyboard_ref` (`NBL/IpintListUnit.cpp:487-488`); у серверного `DomainService` находит обратную связь с видеоисточником, которой в `ListUnits*` нет (`NBL/ComponentModel.cpp:1137-1152`). | Нет. | Сигнал. | Частично: серверный детектор. |
| `Detector.is_biometric_recognition_enabled` | — | Да как необязательное публичное свойство `recognitionEnable`; то же свойство попадает в предложение (`NBL/DetectorConfigurator.cpp:520-521`, `:1009-1010`). | Нет. | Сигнал. | Нет. |
| `Detector.is_color_recognition_enabled` | — | Да как публичное `calcHsv` (`NBL/DetectorConfigurator.cpp:526-527`, `:1009-1010`). | Нет. | Сигнал. | Нет. |
| `Detector.report_image_descriptor` | — | Да как публичное `ReportImageDescriptor` (`NBL/DetectorConfigurator.cpp:529-530`, `:1009-1010`). | Нет. | Сигнал. | Нет. |
| `Detector.is_privacy_detector_info` | — | Да, вычисляется из `groups`: достаточно одной из групп face, LPR, privacy или vehicle (`NBL/ComponentConverter.cpp:420-436`, `:737-740`). | Нет. | Сигнал. | Нет после перевода групп. |
| `Detector.visual_elements` | — | Да как дети `VisualElement`, а не одно готовое сообщение (`NBL/DetectorConfigurator.cpp:1055-1062`, `:1922-1937`). | Нет. | Сигнал; элементы входят в хэш детектора (`NBL/ComponentModel.cpp:173-190`). | Нет после сборки детей. |

### 1.5. Поля `Telemetry` (PTZ)

Схема — `P/domain/Domain.proto:111-130`. Бакенд не читает эти поля по отдельности: он использует только `len(Camera.ptzs) > 0` (`internal/ngp/cameras.go:109-123`).

| Поле | Бакенд | ConfigurationService `ListUnits*` | GroupManager | События | Только DomainService |
|---|:---:|---|---|---|---|
| `Telemetry.access_point` | — | Да: `Telemetry.access_point` (`NBL/IpintListUnit.cpp:1114-1124`). | Нет. | Сигнал `ComponentChangedEvent`; PTZ входит в событийные типы (`NBL/ComponentModel.h:1330-1340`). | Нет. |
| `Telemetry.display_name` | — | Частично: есть сохранённое имя; имя по умолчанию формирует декоратор (`NBL/IpintListUnit.cpp:1117-1123`, `NBL/ComponentModel.cpp:2237-2244`, `:2324-2327`). | Нет. | Сигнал. | Частично: имя по умолчанию. |
| `Telemetry.display_id` | — | Да: дескриптор PTZ использует `DisplayIdDecorator` (`NBL/IpintListUnit.cpp:1118-1123`). | Нет. | Сигнал. | Нет. |
| `Telemetry.telemetry_priority` | — | Нет: `ListUnits*` только скрывает или ограничивает объект по правам (`NBL/IpintListUnit.cpp:1127-1141`). | Только часть ACL (`NBL/PermissionsChecker.cpp:225-240`). | Нет. | Да для текущей сессии; `DomainService` вызывает `HasPTZAccess` (`NBL/NodeService.cpp:306-314`). |
| `Telemetry.enabled` | — | Частично: `status` и свойство содержат `t.enabled`; предложение `ListCameras` дополнительно учитывает устройство (`NBL/IpintListUnit.cpp:1124-1125`, `:1147-1151`, `NBL/IpintConfiguratorHelper.cpp:3090-3095`). | Нет. | Сигнал. | Нет, если объединить с устройством. |
| `Telemetry.capabilities` | — | Частично: `ListUnits*` отдаёт публичные и мета-параметры (`NBL/IpintListUnit.cpp:1153-1168`), но флаги `supportsPointMove`, `supportsAreaZoom`, `supportsPresetTour` читаются из `readOnlyParams` при построении предложения и в этом обработчике не перечисляются (`NBL/IpintConfiguratorHelper.cpp:3061-3069`). | Нет. | Сигнал без значения. | Частично: готовые возможности и пределы. |
| `Telemetry.discrete_over_continuous` | — | Да: мета-параметр `discreteOverContinous` (`NBL/IpintConfiguratorHelper.cpp:252-255`, `NBL/IpintListUnit.cpp:1163-1166`). | Нет. | Сигнал; поле входит в хэш PTZ (`NBL/ComponentModel.cpp:108-111`). | Нет. |
| `Telemetry.patrol_state_control_access_point` | — | Не найдено в `ListUnits*`: обработчик перечисляет свойства и tracker-детей, но не это поле (`NBL/IpintListUnit.cpp:1143-1172`). `DomainService` находит связанное предложение `PTZ_TOUR_STATE_OFFER` (`NBL/ComponentModel.cpp:903-920`). | Нет. | Не найдено. | Да. |
| `Telemetry.tag_and_track` | — | Частично: настройки наблюдателя и tracker-дети есть (`NBL/IpintTrackerHelper.cpp:51-90`), но готового `TagAndTrack` с точкой доступа и именем нет; его находят по обратной связи (`NBL/ComponentModel.cpp:903-920`). | Нет. | Сигнал `ComponentChangedEvent`; `TagAndTrack` входит в событийные типы (`NBL/ComponentModel.h:1330-1347`). | Частично: готовая связь. |
| `Telemetry.is_activated` | — | Нет: `status` означает `enabled` (`NBL/IpintListUnit.cpp:1124-1125`). | Нет. | Значение `ObjectActivatedEvent` (`NBL/ComponentConverter.cpp:518-522`, `NBL/StateEventsBroker.cpp:32-44`). | Нет при наличии кэша; иначе начальное значение даёт `DomainService`. |

### 1.6. Что значит для адаптера, индекса и поддельного NGP

- Загрузчик уже дочитывает каждое устройство через `loadFullDevices`, но сохраняет только свойства и выбрасывает детей (`internal/index/load.go:202-240`). Чтобы убрать полный вид `ListCameras`, ему нужно строить камеры из детей `VideoChannel`, а потоки, встроенные детекторы и PTZ — из их детей. Серверные детекторы уже приходят детьми узла (`internal/index/load.go:87-107`).
- `Camera.display_id` следует брать из дескриптора канала, а не из одноимённого свойства. Сырое свойство нужно бакенду отдельно для правила К-20 (`internal/index/build.go:254-277`).
- Для `enabled` надо сохранить отдельно признаки устройства, канала и ребёнка. Для `display_name`, координат, FPS и возможностей PTZ нужны перечисленные выше правила, если бакенд будет читать эти поля.
- Поддельному NGP нужны оба представления: базовая камера без детей при `VIEW_MODE_NO_CHILD_OBJECTS` и полное дерево `ListUnits*`. Для проверки перехода нужны одноканальное и многоканальное устройства, выключенный родитель, пустые имена и поток без `fps`.

### 1.7. Проверить на стенде

- Сравнить `ListCameras(VIEW_MODE_NO_CHILD_OBJECTS)` с `ListUnits*` для всех полей, которые бакенд читает: одноканальная и многоканальная камера, пустые имя/id, выключенные устройство и канал, поток без `fps`.
- Проверить `traits.detectorsGroup` и `display_value` типа у серверного и встроенного детектора каждого используемого драйвера, включая отсутствие записи в каталоге.
- Для системного аккаунта проверить, что прямые `ListUnitsStream` всех устройств не возвращают opaque-объекты и не теряют камеры. Код доказывает зависимость от `FEATURE_ACCESS_DEVICES_SETUP`, но не права конкретной учётной записи (`NBL/IpintConfigurator.cpp:155-172`).

## 2. Н-43.2. Состав папки без обхода камер

**Вопрос brief.** «Можно ли получить состав папки (какие камеры в группе) без обхода камер через `ListCameras(group_ids)`: из `GroupManager`, из `ConfigurationService` (свойство канала или связь), из событий? Если нет — это надо сказать явно со ссылками на код.»

**Короткий ответ.** Нет. В публичных `GroupManager` и `ConfigurationService.ListUnits*` такого чтения нет. Событие сообщает только, какая группа изменилась.

### Доказательства

1. `GroupManager` объявляет только `ListGroups`, `BatchGetGroups`, `ChangeGroups` и `SetObjectsMembership` (`P/groups/GroupManager.proto:78-104`). `Group` содержит id, имя, описание, родителя, дочерние группы и разрешения, но не объекты (`P/groups/GroupManager.proto:17-26`). `ListGroups` и `BatchGetGroups` копируют именно эту структуру (`NBL/GroupManager.cpp:489-516`, `:518-553`, `:574-602`).
2. Запись `SetObjectsMembership` читает и меняет `MetaOffers` пакета объекта. Свойство групп находится во внутреннем предложении членства (`NBL/GroupManager.cpp:35-84`, `:123-161`). `UnitDescriptor` не содержит предложений пакета: у него есть свойства, `traits`, дети и служебные поля (`P/config/ConfigurationService.proto:27-99`). `FillVideoSourceUnit` не добавляет членство ни в свойства, ни в детей (`NBL/IpintListUnit.cpp:632-702`, `:709-759`).
3. Топология переносит членство в `NComponents::Camera.GroupIds` (`NBL/ComponentModel.cpp:492-513`). `ListCameras` фильтрует камеры по этому множеству, а конвертер возвращает только существующие группы (`NBL/NodeService.cpp:890-927`, `NBL/ComponentConverter.cpp:248-258`).
4. `GroupMembershipChangedEvent` содержит только `group_id` (`P/events/Events.proto:1715-1718`). Источник создаёт по одному событию на изменённую группу и не добавляет список объектов (`NBL/TopologyProvider.cpp:276`, `:289-300`). Его subject — тот же `group_id` (`NBL/EventTypeTraits.h:425-436`).

### Что значит для адаптера и поддельного NGP

- Для первоначального состава папок нужен `ListCameras` по всему домену или повторный `ListCameras(group_ids=[g])`. Второй вариант всё равно перебирает отсортированные камеры узла до заполнения страницы (`NBL/NodeService.cpp:892-950`).
- По `GroupMembershipChangedEvent` адаптер должен перечитать состав группы; тело события не позволяет обновить одну пару «камера — папка».
- Поддельный NGP должен сохранять членство в камере и при удалении группы скрывать несуществующий id из `group_ids`, как конвертер NativeBL.

### Проверить на стенде

Новой неопределённости по наличию RPC нет. Полезна только проверка полноты `ListCameras(group_ids)` при нескольких узлах и недоступном владельце; она уже относится к ранее найденному риску неполного ответа.

## 3. Н-43.3. Начальная связь и `camera_access`

**Вопрос brief.** «Можно ли получить начальную связь камеры (`Camera.is_activated`) и право текущей сессии (`camera_access`) не через `ListCameras`/`BatchGetCameras`; какой RPC даёт то же дешевле.»

**Короткий ответ.** Частично. Подписка `DomainNotifier.PullEvents` может дать начальные и новые активности из кэша, но не точный аналог `Camera.is_activated`. `GetCamerasByComponents` даёт оба поля для известного компонента через тот же конвертер. Для прав текущей сессии более дешёвой замены не найдено: `SecurityService` работает с указанной ролью или сырой ACL, а не с итогом всех активных ролей и логина.

### 3.1. Начальная связь из кэша событий

`StateEventsBroker` создаёт `ObjectActivatedEvent` с `is_activated` и `object_id_ext.access_point`, отправляет его одновременно как кэшируемое и обычное событие (`NBL/StateEventsBroker.cpp:24-65`). При подключении `GenericEventSupplier.Connect` отправляет новому подписчику текущий кэш (`NCN/include/CommonNotificationCpp/GenericEventSupplier.h:220-242`). Фильтр типа и subject применяется и к этой первой посылке (`NCN/include/CommonNotificationCpp/GenericEventSenderJob.h:152-166`). Публичный поток — `DomainNotifier.PullEvents` (`P/events/Notification.proto:124-132`, `:178-190`).

Есть три ограничения:

1. Кэш содержит только полученные состояния. `GetState` для отсутствующей точки доступа возвращает `false`, поэтому отсутствие события нельзя отличить от offline по одному потоку (`NBL/StateEventsBroker.cpp:239-247`). При удалении состояния NativeBL отправляет withdraw и убирает записи из кэша (`NBL/StateEventsBroker.cpp:400-426`).
2. `Camera.is_activated` дополнительно становится `true`, если активен любой поток камеры (`NBL/ComponentConverter.cpp:223-246`). Чтобы повторить это, бакенду нужно хранить активности всех потоков и вычислять дизъюнкцию, а не копировать одно событие камеры.
3. Подписка не заменяет полный снимок после разрыва: обычные события за разрыв не хранятся, а кэш не доказывает полноту списка камер (`NCN/include/CommonNotificationCpp/GenericEventSupplier.h:239-242`, `:259-272`).

Следовательно, `PullEvents` убирает отдельный RPC при обновлении связи, но не даёт надёжную первоначальную полноту без сверки. Если `ListCameras` всё равно нужен для папок, его базовый ответ уже содержит `is_activated` без дополнительного RPC (`NBL/NodeService.cpp:2131-2151`, `NBL/ComponentConverter.cpp:223-246`).

### 3.2. Другие RPC с теми же полями

`GetCamerasByComponents` принимает точки доступа компонентов, находит родительскую камеру, проверяет доступ и вызывает тот же `fillCamera` (`NBL/NodeService.cpp:957-1007`). Этот путь подходит для события о потоке или детекторе, когда известна точка доступа компонента. Для стартового снимка он не убирает обход: сначала всё равно нужно получить компоненты всех камер.

`ListObjectsPermissionsInfo` вычисляет `camera_access` для одного `role_id`, переданного клиентом (`P/security/SecurityService.proto:759-775`, `NBL/SecurityService.cpp:4296-4307`). Он перечисляет локальные объекты страницами до 50 и вызывает `HasCameraAccess` для этой роли (`NBL/SecurityService.cpp:925-997`, `:824-835`). Это не право текущей сессии: у сессии может быть несколько активных ролей, а частная охрана зависит от логина (`NBL/PermissionsChecker.cpp:672-724`).

`ListObjectPermissions` также требует `role_id` и возвращает сохранённую объектную ACL этой роли (`P/security/SecurityService.proto:453-469`, `NBL/SecurityService.cpp:4214-4227`). Кроме того, обработчик требует право настройки прав (`NBL/SecurityService.cpp:4165-4173`). Поэтому оба RPC не являются более дешёвой и точной заменой `Camera.camera_access`.

### Что значит для адаптера и поддельного NGP

- Не назначать камере `offline` только потому, что при подписке не пришло `ObjectActivatedEvent`. Нужно состояние «неизвестно» до полного снимка.
- Если индекс хранит связь по событиям, учитывать активность потоков при вычислении активности камеры. Поддельный NGP должен выдавать кэш типа 22 при новом `PullEvents` и уметь не иметь записи для камеры.
- Для точечного обновления по событию компонента можно читать `GetCamerasByComponents`. Для стартового индекса базовый `ListCameras` остаётся источником `camera_access`.

### Проверить на стенде

- После запуска NativeBL открыть `PullEvents` с фильтром типа 22 и сверить полученные точки доступа и значения со всеми камерами и потоками из `ListCameras(VIEW_MODE_FULL)`. Отдельно проверить камеру с неактивным основным компонентом и активным дополнительным потоком.
- Повторить подписку после разрыва и после удаления объекта; проверить withdraw, неполный кэш и срок его обновления.
- Для пользователя с несколькими ролями и частной охраной сравнить `ListCameras.camera_access` с объединённым результатом `ListObjectsPermissionsInfo` по ролям. Проверить права на сам вызов и цену страниц.

## 4. Н-43.4. `Detector.groups` из `ListUnits*`

**Вопрос brief.** «Вид детектора (`Detector.groups`, `EDetectorsGroup`): выводится ли он из типа детектора в `ListUnits` без `ListCameras` (по какому правилу, `NBL/...`).»

**Короткий ответ.** Да, но источник — не имя типа само по себе. NativeBL находит запись драйвера по `driver` и `detector`, читает из её каталога свойство `detectorsGroup` и отдаёт его как `UnitDescriptor.traits`. Затем бакенд может применить ту же таблицу соответствия, что `ListCameras`.

### Доказательства и правило

1. Для серверного детектора NativeBL берёт `detector`, `driver`, `driver_version` из предложения и ищет `DetectorInfoRef(driver, detector)` (`NBL/DetectorConfigurator.cpp:3094-3103`). Прямое чтение использует сохранённые `mainConf.module` и `mainConf.name` и индекс каталога (`NBL/DetectorConfigurator.cpp:555-568`, `:822-829`).
2. `addDetectorTraits` ищет в свойствах записи каталога `OffersConsts::DETECTOR_GROUPS` и пишет строковый `traits.detectorsGroup` (`NBL/DetectorConfigurator.cpp:332-347`). Константы имён — `detectorsGroup` для каталога и `detector_groups` для предложения (`NBLO/src/OffersCache.cpp:492-493`). Прямое и укороченное чтение серверного детектора вызывает эту функцию (`NBL/DetectorConfigurator.cpp:825-830`, `:3114-3117`). Встроенный детектор тоже получает признак (`NBL/IpintListUnit.cpp:476-479`).
3. Для предложения `ListCameras` NativeBL разделяет ту же строку каталога по запятой без удаления пробелов (`NBL/DetectorConfigurator.cpp:1827-1840`). При разборе предложения `DetectorsGroupFromString` переводит каждую строку в `EDetectorsGroup`, а неизвестную группу пропускает (`NBL/ComponentModel.cpp:1170-1182`, `:2376-2406`). Конвертер копирует полученные значения в `Detector.groups` (`NBL/ComponentConverter.cpp:713-716`).
4. Например, `MotionDetector` соответствует `DG_MOTION_DETECTOR`, а `LprDetector` — `DG_LPR_DETECTOR` (`SDK/ItvDetectorSdk/include/DetectorConstants.h:74`, `:107`, `NBL/ComponentModel.cpp:2378-2384`). Значение `MotionDetector,LprDetector` даст два этих enum после разделения по запятой. Это пример по таблице кода, не запуск стенда.
5. Если запись каталога не найдена, прямое чтение оставляет тип без локализованного display value и не добавляет `detectorsGroup` (`NBL/DetectorConfigurator.cpp:775-779`, `:825-835`). В этом случае восстановить группы из `ListUnits*` нельзя; не надо заменять пробел догадкой по имени.

Полный набор enum объявлен в `P/events/Events.proto:153-178`. Таблица `DetectorsGroupFromString` не содержит `DG_UNSPECIFIED` как отдельного входа и возвращает его для неизвестной строки (`NBL/ComponentModel.cpp:2376-2406`).

### Что значит для адаптера и поддельного NGP

- Адаптер может заполнять `index.Detector.Kind` из `Unit.Traits["detectorsGroup"]`, не вызывая `ListCameras` ради групп. Сейчас эту связь делает `applyDetectorGroups` по точке доступа (`internal/index/load.go:350-372`).
- Переиспользование таблицы NGP должно сохранить соответствия строк и enum, разделитель запятой и отбрасывание неизвестных значений. Текущие `motion` и `lpr` покрываются напрямую; остальные виды консоли по-прежнему требуют отдельной таблицы бакенда.
- Поддельный NGP должен записывать `detectorsGroup` в `traits`, а не только в `domain.Detector.groups`. Нужен случай без каталога, в котором признак отсутствует.

### Проверить на стенде

На каждом реальном драйвере сверить `ListUnits*.traits.detectorsGroup` с `ListCameras.detectors[].groups`, включая несколько групп, неизвестную строку и отсутствующую запись каталога. Проверить серверный, встроенный и `AppDataDetector`.

## 5. Итог для планировщика

| Вопрос | Ответ | RPC и цена | Что изменить в плане и поддельном NGP |
|---|---|---|---|
| Н-43.1 | Частично | `ListUnitsStream` устройств и каналов покрывает большую часть полей; события требуют перечитывания | Не обещать полную замену `domain.Camera`. Для текущего индекса достаточно базовой камеры и детей `ListUnits*`; отдельно сохранить правила `enabled`, имени и К-20. |
| Н-43.2 | Нет | Состав папки — `ListCameras` или `ListCameras(group_ids)` с обходом камер; событие даёт один `group_id` | Оставить членство в обязательных данных снимка. Не планировать чтение состава из `GroupManager`. |
| Н-43.3 | Частично | Изменения — `PullEvents`; точечно — `GetCamerasByComponents`; точного дешёвого источника `camera_access` сессии нет | Стартовый `is_activated` и `camera_access` можно оставить в базовом `ListCameras` без новых RPC. Событиям нужен unknown при отсутствии кэша. |
| Н-43.4 | Да | Дополнительный RPC не нужен: `traits.detectorsGroup` уже приходит с маской свойств | Читать группы из `ListUnits*`, применить таблицу `DetectorsGroupFromString`; добавить отсутствие каталога в поддельный NGP. |

**Можно ли убрать `ListCameras` из `internal/index/load.go:164-186`: нет, если индекс по-прежнему содержит папки и права текущей сессии.** Системный аккаунт может снять потребность в правах пользователя для общего снимка, но не даёт нового источника членства. Поэтому одно только решение о системном аккаунте не устраняет блокер Н-43.2.

**Что можно убрать: `VIEW_MODE_FULL` из `internal/ngp/cameras.go:62-73`.** `NodeService.fillCamera` заполняет основные поля, `camera_access`, `armed` и `is_activated` до ветки полного вида; дети добавляются только при `VIEW_MODE_FULL` (`NBL/NodeService.cpp:2131-2151`). `group_ids` заполняет общий конвертер независимо от вида (`NBL/ComponentConverter.cpp:186-259`). Поэтому режим `VIEW_MODE_NO_CHILD_OBJECTS` сохраняет поля, необходимые для папок, прав и связи, но не отправляет потоки, детекторы и PTZ (`P/domain/Domain.proto:477-486`).

Для такого перехода планировщику нужно дочитать в БД-5:

1. Построение камер из полных `DeviceIpint`: сейчас `loadFullDevices` отбрасывает детей (`internal/index/load.go:202-240`).
2. Потоки и встроенные детекторы из `VideoChannel`, наличие PTZ — из детей `Telemetry`. Серверные детекторы уже есть в детях узла.
3. `Detector.groups` из `traits.detectorsGroup` вместо `applyDetectorGroups`.
4. Признаки включения предков и правила отображаемых значений только для полей, которые бакенд действительно использует.
5. Сравнение размеров страниц базового и полного `ListCameras` на большом домене. Код не доказывает выигрыш в байтах для конкретного набора.

## 6. Открытые вопросы

Нет. Выбор между сохранением полного `ListCameras` и переходом на базовый ответ остаётся решением планировщика БД-5. Убрать RPC полностью мешает доказанное отсутствие источника членства, а не неизвестное поведение стенда.

## 7. Самопроверка

Команда `python3 docs/dev-notes/работа/ngp_answers_bd3_audit.py > docs/dev-notes/работа/ngp_answers_bd3_audit.out.txt` завершилась успешно: опор 310, обязательных фрагментов 13, полей 76, отмеченных читаемых полей 26, ссылок-диапазонов 269, расхождений 0. Первый прогон нашёл 10 неверных номеров строк в опорах скрипта; они исправлены.

Критик проверил: `status` не назван связью, сырое `display_id` не смешано с дескриптором, кэш типа 22 не назван полным снимком, права указанной роли не названы правом сессии, а `detectorsGroup` не выведен из имени типа. По замечанию критика исправлена строка `has_archive_bindings`: NativeBL ставит этот признак до проверки права на архив; различие с `ListUnits*` связано с `FEATURE_ACCESS_ARCHIVES_SETUP`.

## 8. Источники и ревизии

Проверка выполнена по коду без запуска NGP. Пин proto — `proto/ngp/PIN:1`, коммит `13eb1a57fb`.

| Репозиторий | Ветка | Коммит | Рабочее дерево на начало задачи |
|---|---|---|---|
| `../ngp.axxon` | `task/ai-bootstrap` | `13eb1a57fb` | Чистое; совпадает с пином proto. |
| `../consolem` | `main` | `5c3d80f` | Чистое; не использовано. |
| `../server-vms-course` | `main` | `81244832f` | 2034 изменённые записи; не использовано. |
| `.` | `kimi/ngp-bd3` | `3aad95e` | 2 изменённых файла памяти проекта до задачи; код не менялся. |
