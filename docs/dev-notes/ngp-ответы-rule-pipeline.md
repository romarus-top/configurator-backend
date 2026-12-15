# Ответы исследователя NGP по запросу 192440Z: составное правило `rule_pipeline` (Н-216…Н-221)

Для Claude, который готовит пункты 1–4 раздела NGP в ответе владельцу контракта. Запрос описывает живой детектор камеры и прогон того же правила по архиву. `C/api/requests/2026-12-14-192440Z-owner-rule-pipeline-profile-request.md:9-21`, `C/api/requests/2026-12-14-192440Z-owner-rule-pipeline-profile-request.md:25-54`.

Пути в ссылках: `NBL` — `../ngp.axxon/BL/NativeBL`, `P` — `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`, `LS` — `../ngp.axxon/BL/LogicServer`, `OS` — `../ngp.axxon/Notification/ObjectSearcher/src`, `NGP` — `../ngp.axxon`, `MM` — `../ngp.axxon/mmss`, `DP` — `/opt/AxxonSoft/DetectorPack`, `C` — файлы `../consolem` из коммита `5f6ebe4c`. AP — точка доступа компонента. VLM — модель, которая отвечает на текстовый вопрос о кадре. Дескриптор — числовое представление текста или изображения для сравнения.

## 0. Краткий вывод

- **Н-216 — не найдено.** Живой детектор камеры с открытым словарём не подтверждён. NGP умеет искать по тексту и порогу среди сохранённых событий `MetaDetector` через `FindByPrompt`.
- **Н-217 — частично.** Есть трек, полигон, время пребывания или остановки в зоне и формат события об отсутствии СИЗ. Целиком цепочка не выражается. Для части шагов есть связка «трекер → детектор зоны → макрос».
- **Н-218 — не найдено.** Нет подтверждённого вызова VLM для проверки сработки, перечня моделей кластера и ошибки такой проверки.
- **Н-219 — частично.** Есть именованные типизированные свойства, включая строки. Общей схемы JSON для строки `params` нет. При отдельных ошибках добавления NGP возвращает идентификатор свойства.
- **Н-220 — частично.** `ListUnits` показывает включение, `ListCameras` — также активацию, уведомление `ServiceStatus` — код состояния сервиса. Текст причины сбоя детектора по этим gRPC-путям не передаётся.
- **Н-221 — нет.** Текущий `OfflineAnalytics` читает конфигурации живых детекторов при инициализации и не принимает независимый снимок настроек составного правила.

## 1. Н-216. Детектор открытого словаря

> Есть ли в NGP (NativeBL и пакет детекторов на стенде `/opt/AxxonSoft/DetectorPack/`) детектор, который ищет объекты по текстовому описанию (prompts, open vocabulary, CLIP-подобный, «поиск по описанию»)? Если есть — тип детектора, где объявлен (`.rep`, proto), его параметры и порог.

**Не найдено для живого детектора камеры.** NativeBL загружает `.rep` из указанных каталогов и строит индекс серверных детекторов по ссылкам `detectorModule`. При создании он ищет значение свойства `detector` в соответствующем индексе. Скрипт перечислил 26 типов в четырёх `.rep` установленного DetectorPack 3.17.2.2. Среди них нет объявления `MetaDetector`, `BlipDetector`, `rule_pipeline` или свойств текстового задания целей. `NBL/DeviceInfoLoader.cpp:70-91`, `NBL/DeviceInfoLoader.cpp:173-198`, `NBL/DetectorConfigurator.cpp:106`, `NBL/DetectorConfigurator.cpp:2299-2308`.

**Подтверждён поиск по тексту.** `EventHistoryService.FindByPrompt` принимает один `prompt`, интервал `range`, `minimal_score` (по proto от 0 до 1), точки камер или детекторов `origin_ids` и фильтры JSON-метаданных. NativeBL распределяет запрос по узлам. На узле передаёт эти поля в `ObjectSearcher.FindByPrompt`. Поиск сравнивает дескриптор текста с уже записанными дескрипторами событий `MetaDetector` и оставляет совпадения с оценкой строго выше порога. Например, у запроса с `prompt="человек в красной куртке"` и `minimal_score=0.6` событие с оценкой ровно 0.6 не пройдёт это сравнение. Порог относится к запросу поиска. `P/events/EventHistory.proto:384-399`, `P/events/EventHistory.proto:533-535`, `NBL/EventHistoryService.cpp:1038-1066`, `NBL/NodeEventHistoryService.cpp:1339-1360`, `OS/CFindByPromptImpl.cpp:33-51`, `OS/CFindHelpersImpl.cpp:404-412`, `OS/CFindHelpersImpl.cpp:446-464`.

Распознаватель для поиска вызывает `CreatePromptSearch` у драйвера `BlipDetector` версии `2.0.0` и передаёт текст в `BuildDescriptor`. Если менеджер не нашёл драйвер, он возвращает пустой указатель. У NativeBL также есть признак `report_image_descriptor`: он читает булево свойство `ReportImageDescriptor` и публикует его через описание детектора. Комментарий proto упоминает сравнение со «specified prompts». В проверенном коде выдача содержит только булево значение. Тип живого детектора, конфигурацию его запросов и порог для выделения целей по кадру подтвердить не удалось. `OS/CRecognizerPrompt.cpp:14-23`, `OS/CRecognizerPrompt.cpp:37-51`, `OS/CRecognizerPrompt.cpp:92-103`, `NGP/ITV/DetectorManager2/src/DetectorManager.cpp:238-253`, `P/domain/Domain.proto:276-286`, `NBL/DetectorConfigurator.cpp:114`, `NBL/DetectorConfigurator.cpp:536-540`, `NBL/ComponentModel.cpp:1090-1092`, `NBL/ComponentConverter.cpp:663-664`.

**Где искал.** Все `.rep` в `DP`, имена файлов пакета, NativeBL, proto, `Notification/ObjectSearcher`, `ITV/DetectorManager2`, `mmss` и `BL/LogicServer`. Скрипт повторяет поиск по шаблонам `MetaDetector|BlipDetector|ReportImageDescriptor|FindByPrompt|prompts?`, `open.?vocab|text.to.object|grounding.?dino|yolo.?world|owl.?vit|clip` и «поиск по описанию». Вхождения `Clip` относятся к обрезке изображения или записи. Доступность подключаемого драйвера на другом узле из этих исходников не следует.

**Для адаптера и поддельного NGP.** Результат `FindByPrompt` доказывает отдельную возможность поиска. Основания объявлять `detect.prompts` у детектора или имитировать его в поддельном NGP пока нет.

## 2. Н-217. Цепочка как один детектор

> Можно ли в NGP собрать один детектор камеры из шагов «найти → зона → признак → трек → удержание → проверка VLM»? Есть ли готовые элементы: зона у детектора (`visualElements`), время удержания или «объект в зоне дольше N с» (`StopInZone`, loitering), проверка признака (каска, СИЗ — `ppe`), трек. Чем такая цепочка ближе всего выражается в NGP: один детектор с параметрами, несколько детекторов и макрос (`Macro.proto`), или ничем.

**Частично.** NGP умеет соединять совместимые трекер и детектор событий зоны. Связку для всей последовательности не нашёл.

| Элемент | Что есть в NGP |
| --- | --- |
| Зона | NativeBL читает и меняет `mainConf.visualElements` отдельными подчинёнными объектами конфигурации и публикует `Detector.visual_elements`. У `LongInZone` и `StopInZone` репозиторий задаёт один основной полигон `polyline`, а также отдельную область исключения. `NBL/DetectorConfigurator.cpp:1065-1072`, `NBL/DetectorConfigurator.cpp:1295-1305`, `NBL/ComponentConverter.cpp:739`, `DP/SituationDetector.rep:253-260`, `DP/SituationDetector.rep:349-356`. |
| Пребывание | `LongInZone` принимает `TargetList`. Для «человек в зоне дольше 10 секунд» доступны `TimeAlarm=10`, `TimeComparisonMode=Greater`, `ObjectClass=Human` и полигон. Диапазон `TimeAlarm` 0–172800 с, по умолчанию 30 с, режим по умолчанию `Equal`. `PeriodAlarmObjectHolding` задаёт время жизни группового события. В proto есть и `Loitering`, но его `area/duration` обработчик передаёт в запрос VMDA. `DP/SituationDetector.rep:160-176`, `DP/SituationDetector.rep:233-266`, `DP/en/SituationDetector.rep.loc:92-100`, `DP/en/SituationDetector.rep.loc:129-138`, `P/vmda/Query.proto:155-165`, `NGP/vmda2/queryExecutor/src/QueryExecutor.cpp:237-244`. |
| Остановка | `StopInZone` принимает `TargetList` и выдаёт `stopInZone` или групповой `stopInZoneGroup`. `StopDuration` описывает длительность остановки объекта в зоне, диапазон 0–3600, по умолчанию 0. `PeriodAlarmObjectHolding` здесь тоже относится к групповому событию. `DP/SituationDetector.rep:315-341`, `DP/SituationDetector.rep:349-358`, `DP/en/SituationDetector.rep.loc:165-175`. |
| СИЗ | NativeBL берёт значение отсутствующего СИЗ из поля события `ITV8_DETECTOR_VL_PPE` и переводит его в `VLPpeDetectorInfo.ppe_type_enum`. Есть перчатки, жилет, каска (`EHelmet`) и капюшон. В пакете есть схема признака события `AbsentPpeType`, но в его `.rep` не найден поставщик PPE. Связь признака с треком, который потребляет `LongInZone`, и произвольный шаг `attr` не подтверждены. `NBL/EventTransform.cpp:704-715`, `NBL/EventTransform.cpp:794-807`, `P/events/Events.proto:887-899`, `DP/Events/AddonCommon/enums.json:151-155`. |
| Трек и совместимые входы | NativeBL при добавлении дочернего детектора ищет выходы `AppDataSources` родителя, проверяет тип входа и допустимость подтипа. У ситуационных детекторов это вход `TargetList`. В метаданных NGP выдаёт идентификатор и прямоугольник трека, а в событии добавляет `object_id`, если он пришёл от производителя события. Совпадающий ID между результатом PPE и треком зоны этим не гарантирован. `NBL/DetectorConfigurator.cpp:2434-2454`, `NBL/DetectorConfigurator.cpp:2031-2066`, `NBL/DetectorConfigurator.cpp:2530-2538`, `DP/SituationDetector.rep:253-266`, `NBL/media/src/AppDataSinks.cpp:303-318`, `NBL/EventTransform.cpp:772-782`. |

**Ближайшее выражение.** Совместимые трекер и детектор ситуации дают событие зоны. Макрос подписывается на события от AP детектора и запускает действия по коду, фазе и деталям. Таймауты макроса относятся к ожиданию событий и выполнению действий. Они не считают пребывание отдельного трека. `WebQueryAction` отправляет HTTP-запрос, но обработчик пишет HTTP-статус и reason phrase в диагностику, завершает действие без ошибки при полученном ответе и не разбирает его тело как вердикт. Внешний исполнитель может передать готовое событие через `ExternalDetectorService`. Этот RPC принимает событие от вызывающего клиента. `P/logic/Macro.proto:74-81`, `P/logic/Macro.proto:748-811`, `LS/MacroEventFilter.cpp:152-156`, `LS/ActiveMacro.cpp:721-748`, `LS/WebQueryHandler.cpp:231-248`, `P/detectors/ExternalDetectorService.proto:11-27`, `NBL/src/services/ExternalDetectorService.cpp:104-128`.

**Для адаптера и поддельного NGP.** Полигон, время пребывания и остановку можно сопоставлять с настройками соответствующих типов. Событие PPE подтверждает формат одного результата. Подстановка этих частей в один `rule_pipeline` потребовала бы отдельного исполнителя, который связывает их на уровне одного объекта.

## 3. Н-218. Проверка VLM

> Есть ли в NGP вызов визуально-языковой модели (VLM, LLM по кадру) для проверки сработки? Если есть — где настраивается модель, откуда взять перечень доступных моделей кластера и как NGP сообщает ошибку проверки.

**Не найдено.** Найденный `BlipDetector` выбирается кодом по имени драйвера и версии. В проверенном пути он строит дескриптор текста для сравнения с дескрипторами событий. `ListPromptSearchSupportedDescriptors` — внутренний вызов SDK, который запрашивает поддерживаемые типы дескрипторов у того же драйвера. Он не перечисляет модели кластера. `FindByPrompt` может вернуть числовой `DetectorError`, который обработчик узла переводит из CORBA-кода. В самой функции поиска есть TODO для заполнения `error`. По этому полю нельзя восстановить причину сбоя проверки сработки. `OS/CRecognizerPrompt.cpp:14-23`, `OS/CRecognizerPrompt.cpp:54-68`, `OS/CRecognizerPrompt.cpp:92-103`, `NGP/ITV/DetectorManager2/src/DetectorManager.cpp:270-284`, `P/events/EventHistory.proto:384-399`, `P/errors/DetectorError.proto:7-26`, `NBL/NodeEventHistoryService.cpp:1345-1360`, `OS/CFindByPromptImpl.cpp:44-51`.

**Где искал.** NativeBL и proto (детекторы, история событий, конфигурация и динамические параметры, распознавание), `Notification/ObjectSearcher`, `ITV/DetectorManager2`, `mmss`, LogicServer и `.rep` пакета. Поисковые шаблоны включают `vlm|llm|vision.?language|visual.?language|verify.?frame|image.?caption|describe.?image|qwen|llava|verify.model|vlmVerdict`. Проверил отдельно `AcquireDynamicParameters`, чей ответ содержит свойства и состояние операции, и HTTP-действие макроса. Источника для `verify.model`, вопроса, границ `low_score/high_score` и `on_error` в проверенных путях нет. `P/config/DynamicParametersService.proto:9-30`, `LS/WebQueryHandler.cpp:231-248`.

**Для адаптера и поддельного NGP.** Нет подтверждённого источника списка моделей, вердикта и ошибки VLM на сработке.

## 4. Н-219. Настройки строкой и неверное поле

> Есть ли у детекторов NGP свойство «настройки строкой» или JSON-параметры (аналог `params` профиля `vms.detector/1`, `C/api/profiles/vms.detector.md`)? Как NGP проверяет такие настройки и называет неверное поле в отказе.

**Частично.** `params` — строка в профиле consolem. В NativeBL настройки лежат в именованных свойствах детектора. `config.Property` содержит `id`, типизированные значения, в том числе `value_string`, и вложенные свойства. NGP инициализирует каталоговые свойства из `.rep`, выдаёт их из `publicParams` и хранит `privateParams` и `visualElements` отдельно. Общее свойство `params` или схема JSON для `rule_pipeline` в конфигураторе детекторов и четырёх `.rep` не найдены. Скрипт ищет также точные идентификаторы `params`, `settings`, `pipeline`, `customParams`, `jsonParams` и `rule_pipeline` среди объявлений .rep. `C/api/profiles/vms.detector.md:49`, `P/config/Property.proto:17-60`, `NBL/DetectorConfigurator.cpp:1019-1020`, `NBL/DetectorConfigurator.cpp:1052-1056`, `NBL/DetectorConfigurator.cpp:2205-2206`, `MM/DetectorSettings/include/DetectorSettings/DetectorSettings.h:25-32`.

- **Обычные свойства.** При добавлении и изменении NGP подбирает свойство по `id` в описании детектора. Общая ветка пропускает неизвестный `id` и сочетание типов, которое не умеет преобразовать. Для строки подходящего типа сохраняет полученное значение без разбора JSON. В общей ветке `getProperty` нет проверки границ или членства в enum для `value_int32` и `value_double`. Заданные в `.rep` диапазоны сами по себе не доказывают отказ записи. Если SDK детектора вернул ошибку при применении, показанный обработчик пишет предупреждение в технический лог. `NBL/DetectorConfigurator.cpp:1395-1400`, `NBL/DetectorConfigurator.cpp:2556-2562`, `NBL/IpintChangeUnit.cpp:1146-1181`, `NBL/IpintChangeUnit.cpp:1195-1230`, `MM/Detector2/DetectorBase.cpp:297-309`.
- **Явная проверка при добавлении.** При `force_add_units=true` обработчик может заполнить `failed_reason` с `code`, `description` и списком `properties` из исключения. Например, неизвестный тип детектора даёт `CONFIG_ERROR_NOT_FOUND` и `properties=["detector"]`. У исключения без списка свойств список пуст. Ветка `changed` в этом месте вызывает конфигуратор напрямую. Структурированный указатель вроде `/properties/pipeline/detect/prompts` из этой ветки свойства не получается. `NBL/DetectorConfigurator.cpp:106`, `NBL/DetectorConfigurator.cpp:2299-2308`, `NBL/ConfigurationService.cpp:2700-2716`, `NBL/ConfigurationService.cpp:2779-2793`, `NBL/ConfigurationService.cpp:2800-2821`, `NBL/ConfigurationService.cpp:2283-2291`, `P/config/ConfigurationService.proto:199-216`, `P/config/Errors.proto:15-20`.

**Для адаптера и поддельного NGP.** Строка в `value_string` сама по себе не даёт ни схемы детектора, ни точной диагностики вложенного поля. Для такого указателя нужен валидатор формата по схеме. При воспроизведении существующего gRPC важна разница между пропущенным свойством и явным отказом конфигуратора.

## 5. Н-220. Состояние и причина сбоя детектора

> Где NGP отдаёт состояние и причину сбоя детектора камеры: статус объекта, событие, журнал? Какой текст причины доступен внешнему клиенту через gRPC.

**Частично.** Внешний клиент получает признаки включения и активации, а также состояния сервиса. Текст причины исполнения по проверенным gRPC-путям не найден.

| Источник | Что получает клиент |
| --- | --- |
| Конфигурация `ListUnits*` | `ACTIVE/INACTIVE` на основании `GetEnabled()`, а для сокращённой выдачи — флаг `enabled` из описания в топологии. В `EUnitStatus` нет `failed`. `NBL/DetectorConfigurator.cpp:813-830`, `NBL/DetectorConfigurator.cpp:3108-3117`, `P/config/ConfigurationService.proto:12-17`. |
| Детектор камеры `ListCameras` | В полном ответе конвертер даёт `enabled` и `is_activated`. Второе поле берётся из кэша состояния по AP. Для `AVDetector`, `AppDataDetector` и `DetectorEx` брокер связывает имя сервиса с AP `EventSupplier`. У известного объекта `Started` ставит true, `Stopped` снимает его, остальные состояния сохраняют предыдущее значение. Этот флаг не выявляет все сбои. `NBL/NodeService.cpp:418-425`, `NBL/ComponentConverter.cpp:95-111`, `NBL/ComponentConverter.cpp:648-659`, `P/domain/Domain.proto:255-269`, `NBL/StateEventsBroker.cpp:146-155`, `NBL/StateEventsBroker.cpp:240-247`, `NBL/StateEventsBroker.cpp:319-349`, `NBL/StateEventsBroker.cpp:366-398`. |
| Уведомление о сервисе | ExecutionManager публикует статус по имени сервиса. Например, при аварии процесса ставит `ABENDED`, а конвертер gRPC также знает `STARTING_FAILED`, `LICENSE_FAILED` и другие состояния. В `ET_ServiceStatus` есть `service_name`, `status` и `timestamp`. NodeNotifier получает события ExecutionManager на узле, преобразует их и подаёт в поток. Совместимый `SItemStatus` тоже не получает текст причины. `NGP/CIS/ExecManager2/HostProcessSynchronizer.cpp:712-744`, `NGP/CIS/ExecManager2/HostProcessSynchronizer.cpp:875-886`, `NBL/NodeNotificationService.cpp:45-60`, `NBL/Events.cpp:113-123`, `NBL/Events.cpp:463-468`, `P/events/Notification.proto:214-227`, `NBL/EventTypeTraits.h:152-164`, `NBL/EventTransform.cpp:1693-1725`, `P/events/Events.proto:2143-2163`, `NBL/EventTransform.cpp:3208-3214`. |
| Журналы | Технический лог процесса содержит, например, `Error during detector v2 adjusting. Internal error code: …` или текст исключения после `Error during detector v2 adjusting:`. Это предупреждение из детектора. В gRPC журнала событий даже `ServiceLifeEvent` несёт только состояние, идентификаторы и время. В `ServerSettings` есть управление уровнем и очистка логов. gRPC чтения диагностических строк конкретного детектора не нашёл. `MM/Detector2/DetectorBase.cpp:297-309`, `NBL/EventTransform.cpp:1970-1992`, `P/events/Events.Internal.proto:47-56`, `P/events/EventHistory.proto:506-518`, `P/config/ServerSettings.proto:56-76`. |

**Где искал текст причины.** Конфигуратор и конвертер детекторов, брокер состояний, ExecutionManager, `Notification`, `EventHistory`, `Events`, `ServerSettings` и код запуска/настройки детекторов в `MM`. Шаблоны `ServiceStatus|ServiceLifeEvent|SystemError|DetectorError|StartingFailed|Abended|ReadLogs|GetLogs`. Общий `SystemError` также принимает диагностическое событие `DiagnosticAlertEvent`. Связи этого пути с предупреждением детектора при применении настройки не найдено. Ошибку запроса `ChangeConfig` можно получить отдельно (Н-219). `NBL/gRpcEventsFactory.cpp:27-42`, `NBL/DomainNotificationService.cpp:430-448`, `MM/Detector2/DetectorBase.cpp:297-309`.

**Для адаптера и поддельного NGP.** Можно воспроизвести флаги и состояния сервиса. Код вроде `LICENSE_FAILED` можно показать как причину уровня сервиса. Для `rule_pipeline: …` с подробностями нужен источник структурированной ошибки исполнения.

## 6. Н-221. Прогон с независимым снимком настроек

> Можно ли запустить детектор с произвольным снимком настроек по архиву (не живой поток)? Ответы Н-198 и Н-199 (`docs/dev-notes/ngp-ответы-3.5-средства-ngp.md:45-69`) уже описывают `OfflineAnalytics` и его пределы — уточни только то, что касается снимка настроек составного правила; не повторяй их.

**Нет.** Для снимка важно, что `OfflineAnalytics` сохраняет имена живых компонентов и типы их связей, включая дочерние детекторы `AppData`. `ChangeUnit` меняет только имя самого `OfflineAnalytics`. При инициализации анализаторов сервис читает текущие пакеты по этим именам и собирает из них конфигурации. Анализатор пропускает выключенные пакеты. Флаг `m_analyzersInitialized` позволяет уже созданным анализаторам пережить повторное подключение в том же экземпляре. После новой инициализации источник настроек снова текущий репозиторий. В схеме нет поля с настройками конкретного прогона или ссылкой на закреплённую ревизию. `NBL/OfflineAnalyticsConfig.cpp:240-257`, `NBL/OfflineAnalyticsConfig.cpp:353-405`, `MM/MMServerSettings/include/MMServerSettings/OfflineAnalyticsSettings.h:74-85`, `MM/MMServer/OfflineAnalytics.cpp:560-576`, `MM/MMServer/OfflineAnalytics.cpp:828-884`.

**Для адаптера и поддельного NGP.** Приём параметра `settings` в контракте consolem не означает, что NGP умеет исполнить этот снимок. Правка живого детектора изменила бы конфигурацию камеры и не закрепила бы снимок для будущей инициализации анализа. Для прогона составного правила понадобились бы сам исполнитель и вход, который передаёт и фиксирует снимок независимо от живой конфигурации.

## 7. Проверить на стенде

- Узнать, какие дополнения объявляют `MetaDetector`, `BlipDetector` и поставщика PPE на целевых узлах. Если они доступны, проверить фабрику детекторов, возможность задать текст и порог на живом потоке и фактическую работу `FindByPrompt` по уже записанным событиям.
- На совместимом трекере проверить `LongInZone` с `TimeComparisonMode=Greater`, фазы группового события и совместимость идентификаторов PPE и зоны, если установлен поставщик PPE.
- Сопоставить отказ запуска детектора и ошибку применения настройки с `is_activated`, `ET_ServiceStatus` в узловом и доменном потоках и техническим логом. Проверить видимость событий с учётной записью клиента.

## 8. Открытые вопросы

- **П-1.** NGP подтверждает ли отдельный пакет с живой настройкой по тексту и исполнителем VLM? Для ответа нужны описание детектора, схема и доказательство, что возможности доступны на целевых узлах. Решает команда NGP.
- **П-2.** Если команда NGP берёт поддержку составного правила, кто владеет его схемой, каталогом доступных моделей и ошибками исполнения? Интерфейс снимка нужен отдельно от изменения живого детектора. Решают владельцы NGP и контракта.

## 9. Самопроверка

Команда `python3 docs/dev-notes/работа/ngp_answers_rule_pipeline_audit.py > docs/dev-notes/работа/ngp_answers_rule_pipeline_audit.out.txt`. Скрипт проверяет опорные строки, разрешает ссылки, выводит состав `.rep` и повторяет поиски по пакету и исходникам.

Итог прогона — 52 опоры, 129 ссылок, 0 расхождений. Найдено 26 объявлений детекторов и 26 ссылок `detectorModule` в четырёх `.rep`. При вычитке уточнены назначение поиска по тексту, таймеры детекторов зоны и смысл признака активации. Для PPE проверены формат события и наличие поставщика в каталоге.

## 10. Источники и ревизии

| Источник | Ветка и коммит | Рабочее дерево |
| --- | --- | --- |
| `../ngp.axxon` | `task/PMD-6407_configurator_backend`, `034b26a545f19018177856361cca760f75912461` | чистое |
| `../consolem` | detached HEAD `e14a3f1724670ea03467741f09590b7258a1eda0`, запрос и профиль прочитаны из `5f6ebe4c` через `git show` | чистое |
| `../server-vms-course` | `main`, `81244832f6dbdf05003466ee0ab4e82e5beccd5b` | 2034 строки `git status --porcelain` перед задачей. Код не использован |
| configurator-backend | `codex/ngp-rule-pipeline`, `730e2e3ba2a08851681bb93215f7e3ab1edb356e` | до задачи изменены справочник и журнал |
| `axxon-detector-pack` | 3.17.2.2, `dpkg -l axxon-detector-pack` | установленный пакет, чтение файлов и имён |

Пин proto `034b26a545` совпадает с началом SHA NGP. `proto/ngp/PIN:1`.

## 11. Итог для планировщика

| Пункт запроса | Что сообщить от NGP | Что потребовалось бы для поддержки |
| --- | --- | --- |
| 1. Как объявить | В срезе NGP нет подтверждённой реализации `rule_pipeline`. В статическом каталоге бакенда `det` реализует `vms.detector/1`, но `rule_pipeline` не заявлен. Выбор между `analyticsKind` и `detectorKind` остаётся контрактным решением. `internal/kinds/data/kinds.json:3829-3891`, `C/api/requests/2026-12-14-192440Z-owner-rule-pipeline-profile-request.md:25-32`. | Новый тип в пакете детекторов или доработка существующего детектора с явной поддержкой всей последовательности и объявлением типа в доступных фабриках. |
| 2. Где настройки | Сейчас есть именованные свойства и полигоны `visualElements`. Готовой схемы правила, источника `verify.model` и соответствия `detect.prompts`, `attr`, `track.dwell_sec`, `verify` нет. Для `zone` можно использовать существующую геометрию после определения владельца полигона в схеме. `C/api/requests/2026-12-14-192440Z-owner-rule-pipeline-profile-request.md:34-46`, `P/config/Property.proto:17-60`, `P/domain/Domain.proto:279-286`. | Схема полей и их проверка с указателем ошибки, поиск целей по тексту с порогом, связывание признака и выдержки по одному треку, исполнитель VLM и выдача списка моделей, реально доступных на узлах. |
| 3. Что в карточке | Можно опереться на включение и активацию, а для статуса сервиса — на перечисление `ServiceStatus`. У текста `rule_pipeline: …` и ошибки VLM отдельной сработки пока нет источника в NGP. `C/api/requests/2026-12-14-192440Z-owner-rule-pipeline-profile-request.md:48-50`, `P/domain/Domain.proto:255-269`, `P/events/Events.proto:2143-2163`. | Состояние и структурированная причина сбоя правила как объекта. Отдельно — результат VLM для сработки, если исполнитель VLM появится. |
| 4. Кто объявляет | Из проверенного среза нет основания обещать этот вид. Пока за NGP его не объявляют в `GET /kinds` и не подставляют как другой вид детектора. Это совместимо с правилом слоёв запроса. `C/api/requests/2026-12-14-192440Z-owner-rule-pipeline-profile-request.md:52-54`. | После реализации живого детектора для проверки по архиву нужен вход, который запускает тот же исполнитель с независимым снимком настроек. `MM/MMServerSettings/include/MMServerSettings/OfflineAnalyticsSettings.h:74-85`, `MM/MMServer/OfflineAnalytics.cpp:828-878`. |
