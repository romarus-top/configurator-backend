# Ответы исследователя NGP на запросы mockup 093950Z и 132832Z (Н-252…Н-256)

Для Claude, который готовит ответ NGP и решает, какие возможности включить в будущий этап. Вопросы взяты из запросов consolem `C/api/requests/2026-12-17-093950Z-mockup-pos-parse-done-request.md:13-30` и `C/api/requests/2026-12-17-132832Z-mockup-system-security-done-request.md:31-39`. Возможности текущего бакенда сверены с `docs/dev-notes/контракт-пин-1207419f.md:145-160`.

`NBL` — `../ngp.axxon/BL/NativeBL`, `P` — `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`, `N` — корень `../ngp.axxon`, `C` — корень `../consolem`. POS — касса и её текстовые события. Точка доступа NGP адресует источник событий, а uid единицы адресует объект конфигурации.

## 0. Краткий вывод

- **Н-252 — не найдено.** NGP отдаёт строки журнала и сохранённые слова начала и конца. Пробный разбор, чтение функций из XML, ошибки парсера и предел строк чека через RPC не найдены.
- **Н-253 — не найдено для самостоятельного POS.** NGP умеет удалить дочерний `TextEventSource` из конфигурации `DeviceIpint`.
- **Н-254 — частично.** NGP отдаёт имена портов узла в форме создания GSM-уведомителя. Описаний портов и отдельного RPC перечисления не найдено.
- **Н-255 — частично.** NGP проверяет файлы, отдаёт состояние и список ошибок и хранит режимы реакции. В событии есть время, число файлов и состояние манифестов, но преобразователь теряет путь к файлу.
- **Н-256 — да для наборов и общего выбора.** NGP отдаёт пять наборов с подписями. Подтверждённое серверное применение — экспорт, размеры относятся к кадру в месте нанесения знака.

## 1. Н-252. Пробный разбор строк кассы

**Вопрос.** «Есть ли в NGP RPC, который разбирает сырые строки источника событий POS (кассы) парсером (`vendor`, `encoding`, `parserFile`, `terminalType`) без сохранения настроек? Может ли NGP назвать функции начала и конца чека из парсера XML, ошибку файла парсера (нет файла, нет доступа, формат), число строк чека (`receiptLinesMax`)? Откуда бакенд сейчас читает сырые строки POS (`internal/index/build.go:528-548`) и годится ли этот путь.»

**Ответ.** Пробный разбор и запрошенные сведения о парсере в публичном API NGP этой ревизии не найдены.

- `TextEventSupportService.GetTextEvent(access_point)` читает сохранённое оформление привязки источника. Обработчик берёт данные из снимка пакетов устройств и возвращает `NOT_FOUND` при отсутствии привязки. `begin_words` и `end_words` он копирует из параметров источника. Те же значения есть в свойствах дочерней единицы. Функции XML, ошибки файла и `receiptLinesMax` в этих ответах отсутствуют. `P/domain/TextEventSourceSupport.proto:11-40`, `NBL/TextEventSupport.cpp:31-43`, `NBL/TextEventSupport.cpp:258-271`, `NBL/TextEventSupport.cpp:402-421`, `NBL/IpintListUnit.cpp:1718-1738`.
- `EventHistoryService.ReadTextEvents` ищет уже записанные события. Запрос принимает `range`, `filters.filters[].subjects`, `limit`, `offset`, `descending` и при необходимости `node_descriptions`. Доменный обработчик распределяет запрос по узлам, а узловой читает базу событий. Ответ содержит `items[].text_source.access_point`, `items[].data[].{timestamp,text,json}` и признак `entirety`: одиночная строка или группа строк. Параметров пробного разбора в запросе нет. `P/events/EventHistory.proto:178-193`, `P/events/EventHistory.proto:238-253`, `P/events/EventHistory.proto:521`, `P/events/Events.proto:1870-1902`, `NBL/EventHistoryService.cpp:817-850`, `NBL/NodeEventHistoryService.cpp:862-893`.
- Бакенд берёт `TextEventSource` из детей устройства без камеры и хранит в `Entry.NGPUID` точку событий. Например, из `hosts/node/DeviceIpint.4/TextEventSource.0` он получает `hosts/node/DeviceIpint.4/SourceEndpoint.textEvent:0`. `listUnitPosRaw` читает по этой точке до 200 событий от новых к старым, разворачивает события, извлекает время и текст каждой строки и оставляет до `limit` последних строк. Источник данных — журнал NGP. `internal/index/load.go:255-269`, `internal/index/load.go:563-575`, `internal/index/build.go:528-548`, `internal/index/build.go:1308-1318`, `internal/httpapi/pos.go:43-67`, `internal/httpapi/pos.go:79-85`, `internal/ngp/textevents.go:42-54`, `internal/ngp/textevents.go:68-90`, `internal/ngp/textevents.go:129-135`.
- Журнал годится как источник текста для уже записанных строк при доступной истории. Драйверный код отправляет текст строки, а для формата JSON с `titles` извлекает `text_message`. Смену кодировки исходного байтового потока по уже записанному тексту этот путь не обеспечивает. `N/mmss/DeviceIpint_3/CTextEventSource.cpp:371-389`, `N/mmss/DeviceIpint_3/CTextEventSource.cpp:721-760`.

**Для адаптера и поддельного NGP.** Чтение строк сохраняет действующий источник для `pos/raw`. Доказательств для подделки RPC пробного разбора, ошибок файла, `skipped`, отметок `start/end` из выбранного XML и лимита 2000 нет. `PosGate` при наличии MixForward запускает отдельный процесс. Возможности установленного пакета вне исследуемого кода остаются открыты. `N/CIS/InfraServer/ConfigUpdate/CreatePosGate.cpp:50-64`, `N/mmss/PosGate/src/PosGate.cpp:17-20`, `N/mmss/PosGate/src/PosGate.cpp:33-62`.

## 2. Н-253. Удаление самостоятельного источника

**Вопрос.** «Можно ли через `ChangeConfig` (`removed`) удалить источник событий POS без родителя-устройства (не дочерний объект `DeviceIpint`)? Как NGP отличает самостоятельный источник от источника под IP-устройством; что ответит на удаление каждого.»

**Ответ.** Удаление самостоятельного POS не найдено. У дочернего источника есть ветка удаления.

- `ConfigurationService.ChangeConfig` принимает `removed[].uid`. Устройство выдаёт uid дочернего источника вида `hosts/node/DeviceIpint.4/TextEventSource.0`. NativeBL разбирает uid на `ServiceType` и `UnitPath`. Конфигуратор IP-устройства принимает только `ServiceType=DeviceIpint` и требует `FEATURE_ACCESS_DEVICES_SETUP`. Для последнего шага `TextEventSource.<id>` он удаляет элемент из `mainConf.textEventSources`; для неизвестного индекса helper бросает исключение. Для этой ветки нет отдельной проверки `canModifyDevice`: её применяет ветка удаления самого устройства. `P/config/ConfigurationService.proto:101-112`, `P/config/ConfigurationService.proto:199-223`, `P/config/ConfigurationService.proto:432-437`, `NBL/IpintListUnit.cpp:1797-1815`, `NBL/UnitConfigurator.cpp:280-309`, `NBL/IpintConfigurator.cpp:128-131`, `NBL/IpintConfigurator.cpp:1095-1129`, `NBL/IpintConfigurator.cpp:1268-1283`, `NBL/IpintConfiguratorHelper.h:327-333`.
- При успешном удалении NGP сохраняет новый пакет устройства и планирует его перезапуск. Публичный ответ содержит `failed` и `failed_reason`, которые для успешного одиночного удаления пусты. Подтверждения с uid удалённой единицы в ответе нет. `NBL/IpintConfigurator.cpp:1143-1163`, `NBL/IpintConfiguratorHelper.h:510-515`, `NBL/ConfigurationService.cpp:2485-2505`, `NBL/ConfigurationService.cpp:2533-2568`, `NBL/ConfigurationService.cpp:2283-2291`, `P/config/ConfigurationService.proto:211-224`.
- Для uid вида `hosts/node/TextEventSource.0` конфигуратор IP-устройства откажется обрабатывать объект, а конфигуратор узла принимает только `hosts/<узел>`. В списке конфигураторов отдельного обработчика источника нет. Когда ни один обработчик не принял uid, внутренний `ChangeConfig` бросает gRPC `INTERNAL`. Публичный вызов при ошибке узла отвечает с uid в `failed[]` и `failed_reason[]` со значениями `CONFIG_ERROR_UNKNOWN` и `fanout request has failed`. Так же выглядит отказ узла при отсутствующем дочернем индексе. `NBL/NodesConfigurator.cpp:86-90`, `NBL/NodesConfigurator.cpp:417-423`, `NBL/ConfigurationService.cpp:392-413`, `NBL/ConfigurationService.cpp:2847-2860`, `NBL/ConfigurationService.cpp:2044-2048`, `NBL/ConfigurationService.cpp:2062-2085`, `NBL/SendFanoutRequest.h:39-52`, `NBL/SendFanoutRequest.h:212-225`, `NBL/ConfigurationService.cpp:165-174`.

**Для адаптера и поддельного NGP.** Пустой `parentId` у нынешнего `eventsrc` появляется при построении индекса из дочерней единицы. Точка журнала в `Entry.NGPUID` отличается от uid, который ждёт `removed[]`. Успех удаления дочерней единицы в NGP расходится с отказом `422 NOT_SUPPORTED`, который mockup требует для источника под IP-устройством. `internal/index/load.go:255-269`, `internal/index/build.go:528-548`, `C/api/requests/2026-12-17-093950Z-mockup-pos-parse-done-request.md:24-29`.

## 3. Н-254. Последовательные порты сервера

**Вопрос.** «Отдаёт ли NGP список COM-портов узла (имя и описание), годный как значение `comPort`?»

**Ответ.** Частично. Имена доступны через форму создания GSM-уведомителя. Описаний портов в ней нет.

1. `Category_SerialPort` — имя группы свойств. `ConfigurationService.ListUnitsStream` принимает `unit_uids=["hosts/<узел>"]`, `display_mode=8` (`VM_WITH_FACTORY`). Поток маршрутизирует uid на нужный узел и вызывает его `ListUnits`. Конфигуратор узла добавляет форму GSM, которая всегда заполняет ограничения свойств. `NBL/UnitConfigurator.cpp:137-143`, `NBL/GsmModuleConfigurator.cpp:30-43`, `P/config/ConfigurationService.proto:126-174`, `P/config/ConfigurationService.proto:413-420`, `NBL/UnitConfigurator.cpp:53-59`, `NBL/ConfiguratorUtils.cpp:450-461`, `NBL/ConfigurationService.cpp:1778-1805`, `NBL/NodesConfigurator.cpp:263-284`, `NBL/GsmModuleConfigurator.cpp:269-272`, `NBL/BaseConfigurator.h:273-277`.
2. Ответ — `units[].factory[]` с `type=GSMModule`, далее `properties[]` с `id=port` и `enum_constraint.items[].value_string`. Имя порта идёт в `value_string` без описания. При записи GSM NGP присваивает строку напрямую в `PortName`. `P/config/ConfigurationService.proto:27-62`, `P/config/PropertyDescriptor.proto:14-23`, `P/config/PropertyDescriptor.proto:69-72`, `P/config/PropertyDescriptor.proto:112-136`, `N/BL/NativeBL.offers/include/offers/OffersCache.h:440`, `NBL/GsmModuleConfigurator.cpp:51-55`, `NBL/UnitConfigurator.cpp:99-100`, `NBL/GsmModuleConfigurator.cpp:161-172`, `NBL/GsmModuleConfigurator.cpp:199-211`, `NBL/GsmModuleConfigurator.cpp:219-228`.
3. GSM читает локальный CORBA-сервис `PortDiscovery.0/Discovery`, объединяет `GetPorts` и `GetGSMPorts` по имени и кэширует результат. Обычное обнаружение берёт имена из реестра Windows или из `/sys/class/tty` в Linux. Если поиск не сработал, GSM может вернуть прежний кэш или пустой список. Отдельного публичного gRPC для инвентаря портов узла не найдено. `N/CIS/Discovery_IDL/Discovery.idl:65-68`, `N/CIS/InfraServer/SerialPortDiscovery.cpp:500-526`, `N/CIS/InfraServer/SerialPortDiscovery.cpp:531-545`, `NBL/GsmModuleConfigurator.cpp:96-149`, `P/config/ServerSettings.proto:54-76`.

**Для адаптера и поддельного NGP.** Эти имена, например `COM3`, можно проверить как кандидатов для `items[].name`; `description` в consolem необязателен. Подтверждение, что тот же список подходит для `comPort` нужного POS-драйвера на узле, остаётся за стендом. Подделка может воспроизвести форму без описаний и пустой ответ. `C/api/requests/2026-12-17-093950Z-mockup-pos-parse-done-request.md:25`, `NBL/GsmModuleConfigurator.cpp:199-211`.

## 4. Н-255. Целостность системы

**Вопрос.** «Есть ли в NGP проверка целостности файлов сервера (манифест, подпись, файлы `notFound`/`modified`/`forbidden`), её состояние и событие нарушения? Может ли бакенд прочитать состояние (`state`, `checkedAt`, `filesChecked`, `files[]`) и получать событие с причиной и путём? Есть ли настройка реакции на нарушение (аналог `integrityAction`: предупредить администраторов, закрыть вход, остановить службы)?»

**Ответ.** Частично. Проверка и режимы реакции есть. Чтение состояния и поток событий дают разные части результата.

### Проверка и снимок

HostAgent при запуске проверяет `core.sha256sums` в каталоге установки. Проверяющий код ищет файл `.sig`, проверяет подпись манифеста и сверяет файлы. При несовпадении хэша он учитывает отдельную подпись файла. Итог содержит `notFound` и `modified`. Ветка Windows отдельно ищет запрещённый файл и возвращает `forbidden`. Ошибка манифеста или файла даёт состояние `compromised`. `N/CIS/InfraServer/HostAgent.cpp:195-243`, `N/CIS/InfraServer/HostAgent.cpp:354-362`, `N/CIS/SystemIntegrity/src/SystemIntegrity.cpp:107-137`, `N/CIS/SystemIntegrity/src/SystemIntegrity.cpp:168-244`.

- `DomainService.GetHostPlatformInfo(node_name)` с именем удалённого узла переадресует вызов туда. Ответ содержит `host_system_integrity_state` и `host_system_integrity_info[].{file_path,file_error_type}`. Обработчик копирует сохранённый итог HostAgent и сводит ошибки всех манифестов в один список. Порядок значений ошибок CORBA совпадает с proto. Полей `checkedAt`, `filesChecked` и `manifest` в ответе нет. Текущая обёртка бакенда читает этот RPC, но не переносит поля целостности. `P/domain/Domain.proto:488-500`, `P/domain/Domain.proto:528-559`, `P/domain/Domain.proto:1066`, `NBL/DomainService.cpp:429-470`, `N/CIS/InfraServer/HostAgent.cpp:791-804`, `N/CIS/InfraServer_IDL/HostAgent.idl:110-115`, `N/CIS/InfraServer_IDL/SystemIntegrityHelpers.cpp:101-116`, `internal/ngp/server_p31.go:12-30`.

### Событие

- По завершении проверки HostAgent публикует кэшируемый `JE_Integrity` со временем и массивом результатов манифестов. Канал `EventChannel.1` пересылает события в `EventChannel.0`, который слушает NodeNotifier. NativeBL преобразует событие в тип 30. `DomainNotifier.PullEvents` принимает `filters.include[].event_type=ET_IntegrityEvent`; можно читать и `NodeNotifier.PullEvents` у конкретного узла. Ответ — `Events.items[].body` с `IntegrityEvent`, а subject — имя узла. `N/CIS/InfraServer/HostAgent.cpp:156-192`, `N/CIS/InfraServer/HostAgent.cpp:314-317`, `N/CIS/InfraServer/ConfigUpdate/CreateDomainEventsSender.cpp:80-84`, `NBL/NodeNotificationService.cpp:45-60`, `NBL/Events.cpp:86-93`, `NBL/Events.cpp:384-404`, `NBL/EventTypeTraits.h:614-624`, `NBL/DomainNotificationService.cpp:317-354`, `P/events/Events.proto:61`, `P/events/Notification.proto:17-27`, `P/events/Notification.proto:53-67`, `P/events/Notification.proto:110-132`, `P/events/Notification.proto:178-185`, `P/events/Notification.proto:214-221`.
- Из тела события доступны `timestamp` (время публикации сразу после проверки), `node_info.name`, `state` и `manifests[].{tag,state,files_checked}`. Например, `tag=Core` означает основной манифест, `state=SI_MANIFEST_UNSIGNED` указывает на отсутствующую подпись. Путь самого манифеста в событие не передаётся. `N/CIS/InfraServer/HostAgent.cpp:156-192`, `N/CIS/InfraServer/HostAgent.cpp:221-243`, `NBL/EventTransform.cpp:2524-2600`, `P/events/Events.proto:1905-1944`.
- В исходном событии есть `File` и `Error`. Преобразователь дважды вызывает `set_file`: сначала с путём, затем с причиной. В результате `manifests[].file_error[].file` содержит причину, а `error` остаётся пустым. Пара «причина, путь» есть в снимке `GetHostPlatformInfo`, но отсутствует в самом событии. `N/CIS/InfraServer/HostAgent.cpp:166-174`, `NBL/EventTransform.cpp:2602-2608`, `P/events/Events.proto:1929-1941`, `NBL/DomainService.cpp:462-470`.

### Реакция

- `SecurityService.GetPolicies({})` отдаёт повторяемое `system_integrity_reaction_modes`. `SecurityService.ChangeConfig` принимает `modified_system_integrity_reaction_modes[]` и возвращает пустой ответ. NativeBL собирает флаги и передаёт их в `SetConfig`. Перечень соответствует предупреждениям для администраторов и для всех, отключению интерфейса для пользователей без прав администратора и остановке некритичных сервисов. Отключение интерфейса в перечислении не доказывает отказ при аутентификации, который требует consolem. `P/security/SecurityService.proto:234-252`, `P/security/SecurityService.proto:374-384`, `P/security/SecurityService.proto:419-425`, `P/security/Policies.proto:105-113`, `NBL/SecurityService.cpp:1001-1025`, `NBL/SecurityService.cpp:1406-1410`, `NBL/SecurityService.cpp:3761-3780`, `NBL/SecurityService.cpp:3949-3956`, `C/api/BACKEND.md:384`.
- Для `STOP_NON_VITAL_SERVICES` код проверяет сохранённый итог HostAgent и при нарушении вызывает обработчик. Сервис лицензий отзывает лицензии узла, запрашивает перезапуск сервисов и отклоняет обращения за лицензиями. В бакенде адаптер уже читает режимы, а политика принимает `warnAdmins` как значение по умолчанию и отвергает изменение на остальные. `N/CIS/InfraServer/SystemIntegrityChecker.cpp:47-59`, `N/CIS/InfraServer/SystemIntegrityChecker.cpp:85-119`, `N/CIS/InfraServer/LicenseService.cpp:125-143`, `N/CIS/InfraServer/LicenseService.cpp:263`, `N/CIS/InfraServer/LicenseService.cpp:291`, `N/CIS/InfraServer/LicenseService.cpp:799-803`, `internal/ngp/security.go:69-87`, `internal/access/policy.go:188-193`, `internal/access/policy.go:324-325`.

**Для адаптера и поддельного NGP.** Снимок даёт состояние и ошибки файлов. Тип 30 даёт время и сведения о манифестах. При проверке адаптера важно воспроизвести реальное повреждённое поле события: иначе тест подделки пропустит отсутствие пути на живом NGP. Выдача `integrity.violation` по контракту требует достоверной связи между снимком и событием и источника пути манифеста. `C/api/BACKEND.md:384`, `NBL/DomainService.cpp:462-470`, `NBL/EventTransform.cpp:2567-2608`.

## 5. Н-256. Наборы водяного знака

**Вопрос.** «Есть ли в NGP наборы водяного знака (`watermarkPreset`: непрозрачность, высота текста, промежутки, угол) и где они задаются — домен, камера, экспорт? Размеры — в пикселях потока камеры или иначе?»

**Ответ.** Да, каталог и общий выбор есть. В исследованном серверном коде набор применяется при экспорте. Применение набора к обычному видеопотоку камеры не найдено.

- RPC `WatermarkSettingsService.GetDefaultWatermarkPresets({})` отдаёт `watermark_presets[]`, а `GetActiveWatermarkPreset({})` — один набор в `settings`. Оба содержат `id`, `display_name` и `params.{opacity,text_height_px,vertical_gap_px,horizontal_gap_px,rotate_angle_deg}`. Обработчик чтения локализует имена по языку запроса. Если активный ID не сохранён или неизвестен, он возвращает набор по умолчанию. `P/watermarks/WatermarkSettingsService.proto:11-57`, `P/watermarks/WatermarkPreset.proto:6-35`, `NBL/watermarks/src/WatermarkSettingsService.cpp:86-103`, `NBL/watermarks/src/WatermarkSettingsService.cpp:171-181`, `NBL/watermarks/src/WatermarkPresetManager.cpp:116-124`, `NBL/watermarks/src/WatermarkPresetManager.cpp:136-157`.
- `SetActiveWatermarkPreset(watermark_preset_id)` с `FEATURE_ACCESS_SETTINGS_SETUP` проверяет ID, возвращает `INVALID_ARGUMENT` для неизвестного и пустой ответ при успешной записи. NGP хранит ID в общем пакете конфигурации домена `Settings/WatermarkStorageSettings.ActivePreset`. RPC не принимает камеру или сеанс экспорта. `P/watermarks/WatermarkSettingsService.proto:43-51`, `NBL/watermarks/src/WatermarkSettingsService.cpp:106-124`, `NBL/watermarks/src/WatermarkSettingsService.cpp:184-196`, `NBL/watermarks/src/WatermarkSettingsConverters.cpp:5-10`, `NBL/watermarks/src/WatermarkSettingsProvider.cpp:29`, `NBL/watermarks/src/WatermarkSettingsProvider.cpp:96-126`.
- Агент экспорта перечитывает выбранный набор и передаёт размеры фильтру вместе с именем автора экспорта. При создании задания NativeBL задаёт включение знака по ограничению роли `force_username_watermarking`. Фильтр рассчитывает сетку по размеру текста и промежуткам и рисует её на кадре, который получил в экспортном конвейере. В этом конвейере изменение размера и обрезка могут предшествовать водяному знаку. Поэтому промежутки — в пикселях кадра на входе фильтра, высота текста задаёт размер шрифта в тех же единицах. Поворот задаётся в градусах. `NBL/ExportService.cpp:2288-2290`, `N/mmss/MMExport/MMExportAgent.cpp:232-244`, `N/mmss/MMExport/MMExportAgent.cpp:329-335`, `N/mmss/MMExport/MMExportAgent.cpp:486-489`, `N/mmss/MMExport/FilteredMediaSink.h:126-171`, `N/mmss/MMExport/FilteredMediaSink.h:1054-1073`, `N/mmss/MMCoding/TextWatermarkFilter.cpp:50-76`, `N/mmss/MMCoding/TextWatermarkFilter.cpp:343-354`, `N/mmss/MMCoding/TextWatermarkFilter.cpp:369-395`.
- `OverlayTextSettings` камеры задаёт явный текст, цвет и прямоугольник в относительных координатах кадра. Компонент камеры получает эти настройки отдельно. `P/domain/OverlayText.proto:9-23`, `NBL/ComponentModel.cpp:476-479`, `NBL/ComponentConverter.cpp:232`.

Русские подписи и параметры NGP. У всех пяти угол `-30°`. Третий набор активен по умолчанию. `NBL/watermarks/src/WatermarkPresetManager.cpp:13`, `NBL/watermarks/src/WatermarkPresetManager.cpp:30-95`, `NBL/Localization/NgpStringResources.ru.resx:4114-4128`.

| Подпись NGP | Непрозрачность | Высота | Промежуток по Y | Промежуток по X |
| --- | ---: | ---: | ---: | ---: |
| Минимальный | 0,3 | 20 | 40 | 116 |
| Умеренный | 0,3 | 24 | 81 | 85 |
| Стандартный | 0,4 | 36 | 81 | 19 |
| Строгий | 0,3 | 64 | 80 | 80 |
| Максимальный | 0,6 | 64 | 50 | 50 |

**Для адаптера и поддельного NGP.** Каталог можно прочитать с сервера. Например, `Стандартный` имеет NGP ID `3c4d5e6f-e89b-12d3-a456-426655440003`, а enum consolem для среднего набора использует `medium`. Объявление настройки знака на живом видео требует подтверждения этого применения и согласования ID. Подделка может отдать те же пять наборов и активный ID. `NBL/watermarks/src/WatermarkPresetManager.cpp:13`, `NBL/watermarks/src/WatermarkPresetManager.cpp:57-67`, `C/api/profiles/vms.domain.video.json:23-35`, `C/api/profiles/vms.domain.video.json:40-74`.

## 6. Итог для планировщика

| Возможность | Можно ли объявить | Чего не хватает |
| --- | --- | --- |
| `pos.parse` | Нет на найденных RPC | Источник текста есть через `ReadTextEvents`. Требуется подтверждённый пробный разбор на узле и доступ к метаданным выбранного парсера. |
| Удаление самостоятельного `eventsrc` | Нет на найденных RPC | В NGP нужен самостоятельный объект и обработчик его удаления. Плоская проекция дочерней единицы не подтверждает самостоятельность. |
| `serialPorts.list` | Условно по именам | `ListUnitsStream` даёт список для GSM. Нужна проверка полноты на узле и совместимости имени с POS. Описание необязательно. |
| `status.observed.integrity` | Да для состояния и списка файлов | `GetHostPlatformInfo` даёт эти поля. Время, число файлов и состояние манифеста доступны через тип 30, если бакенд получил событие для узла. |
| `integrity.violation` | Полное объявление пока не подтверждено | Нужны путь файла для каждого события и путь манифеста. Преобразователь типа 30 теряет первый путь, второй не входит в сообщение. |
| `integrityAction` | Частично по смыслу режимов | NGP читает и записывает флаги. Нужна проверка блокировки входа, области остановки сервисов и отображения предупреждений. |
| `watermarkPresets`, `watermarkPreset` | Каталог и общий выбор доступны | Согласовать NGP UUID с enum consolem и проверить, применяется ли набор к живому видео. Серверный экспорт уже использует эти параметры. |

## 7. Проверить на стенде

- **Н-252.** На POS-драйвере сравнить текст журнала с поступившими строками, включая JSON, многосрочный чек и кодировку. Уточнить наличие в поставке отдельного интерфейса парсера, если установлен MixForward.
- **Н-253.** На одноразовом устройстве проверить удаление дочернего источника с правом настройки устройств и без него, ответ `failed` и исчезновение источника после перечитывания. Если в поставке есть самостоятельная касса, получить её uid и тип до пробы удаления.
- **Н-254.** Сравнить имена из формы GSM и из настроек POS на каждом целевом узле. Проверить холодный запуск PortDiscovery, пустой ответ и обновление после смены состава портов.
- **Н-255.** На изолированном стенде сверить снимок и тип 30 при ошибке файла и манифеста, включая доставку кэшированного события после переподключения. Проверить, кто видит результат, как работают предупреждения и блокировка входа, какие сервисы теряют лицензию.
- **Н-256.** Сравнить ID и подписи живого RPC, наличие знака на живом и архивном видео и размеры на экспорте с изменённым разрешением.

## 8. Открытые вопросы

- **П-01. Claude и владелец consolem.** Считать ли кассу без камер с дочерним `TextEventSource` самостоятельной в UI. От этого зависит контракт удаления, поскольку удаление источника и удаление пакета устройства в NGP — разные операции.
- **П-02. Claude и владелец контракта.** Достаточно ли состояния и списка файлов для этапа целостности и какую семантику выбрать для события и `blockNonAdmins`. Повторяемые флаги NGP и один режим consolem требуют согласования.
- **П-03. Claude и владелец контракта.** Нужен ли общий набор именно на живом видео и какие ID должен отдать бакенд. RPC NGP использует UUID и локализованные подписи, профиль consolem задаёт перечисление.

## 9. Самопроверка

`python3 docs/dev-notes/работа/ngp_answers_mockup_pos_integrity_audit.py`. Сохранённый вывод — `docs/dev-notes/работа/ngp_answers_mockup_pos_integrity_audit.out.txt`.

Итог скрипта — 53 опоры, 170 ссылок, 5 наборов, 0 расхождений. Внутренний `INTERNAL` удаления превращается в публичный `failed`. Снимок целостности сохраняет путь, преобразователь события его затирает. Пиксельные размеры относятся к кадру в месте нанесения знака, которое в экспорте может идти после изменения размера.

## 10. Источники и ревизии

| Репозиторий | Ветка | Коммит | Рабочее дерево при начале |
| --- | --- | --- | --- |
| `../ngp.axxon` | `task/PMD-6407_configurator_backend` | `034b26a545` | чисто |
| `../consolem` | detached HEAD | `1207419f` | чисто |
| `../server-vms-course` | `main` | `81244832f` | 2034 записи git status, исходники не использованы |
| `configurator-backend` | `codex/ngp-tails2` | `4b832f2` | чисто |

Ревизия NGP совпадает с `proto/ngp/PIN:1`. Запросы mockup прочитаны на `1207419f` в consolem. Выводы о живой поставке вынесены в раздел проверки на стенде.
