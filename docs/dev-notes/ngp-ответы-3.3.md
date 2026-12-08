# Ответы исследователя NGP к прототипу 3.3: правила и макросы (Н-153…Н-162)

Вопросы поставлены для планирования прототипа 3.3 «Правила» 0.11.0. Планировщик по ним выбирает элементы справочника, хранение метаданных, версию и ETag, реализацию `runRule` и проверки прав. Поддельный NGP должен воспроизвести `ListMacros`, `ChangeMacros`, `LaunchMacro`, `MacroConfigEvent` и `MacroEvent`.

Сокращения: `C` = `../consolem`; `P` = `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`; `NBL` = `../ngp.axxon/BL/NativeBL`; `NBC` = `../ngp.axxon/BL/NativeBL.common`; `NBLO` = `../ngp.axxon/BL/NativeBL.offers`; `LS` = `../ngp.axxon/BL/LogicServer`; `LSC` = `../ngp.axxon/BL/LogicServiceConfig`; `IS` = `../ngp.axxon/CIS/InfraServer`; `IDL` = `../ngp.axxon/CIS/InfraServer_IDL`; `MM` = `../ngp.axxon/mmss`; `NID` = `../ngp.axxon/Notification/Notification_IDL`; `PC` = `../ngp.axxon/Primitives/Crypto`; `DP` = `/opt/AxxonSoft/DetectorPack`; `DRV` = `/opt/AxxonSoft/Ipint.DriverPack/3.0.0`; `W2C` = `../server-vms-course`.

Макрос NGP — запись `MacroConfig`: режим запуска, события-триггеры и дерево правил-действий. Точка доступа (`access point`, AP) — строковый адрес объекта NGP. Не путать `MacroCondition` в корне макроса с условием-предикатом consolem: в NGP корневое условие подписывается на событие и запускает макрос.

Скрипт самопроверки — `docs/dev-notes/работа/ngp_answers_p33_audit.py`.

## 0. Краткий вывод

- **Н-153 — частично.** Прямые пары есть у одиночного события, ручного запуска, `whenLogic:any`, объектных и папочных целей, `wait`, `waitEvent`, `after`, `abort`, а также у основных действий записи, тревоги, PTZ, архива, HTTP и цепочки макросов. Проверки `record` и `armed` частичны: NGP ограничивает цель одной камерой/архивом или GUID группы и не принимает общий `RuleTarget` с областями и `exclude`. Нет прямой пары у `whenLogic:all` с окном, `repeat`, `ratePerMinute`, `validForSec`, `exclude`, условий `mode` и `online`, проверок `safe` и `online`, шагов `ask` и `escalate`. Таблица содержит 47 строк: 14 полных пар, 20 частичных и 13 «нет пары».
- **Н-154 — частично.** Макросы лежат в общем пакете `AXXONSMARTIP/NvrLogic.0`; `ChangeMacros` правит отдельные макросы и отдельные элементы их map-полей, но не принимает ожидаемую ревизию. Наружный `MacroConfig` не содержит `etag`; ревизия есть только в локальном `MacroConfigEvent`. На Hg неизменённая запись не создаёт ревизию, а на Consul отдельной проверки равенства нет. ETag можно честно держать как отдельную SharedKV-версию полного правила с хэшем для обнаружения изменений, но это не пакетная ревизия NGP и не устраняет гонку с прямым клиентом NGP.
- **Н-155 — частично.** `enabled` управляет автоматическими запусками, но ручной `LaunchMacro` обычно запускает и выключенный макрос. Исключение: у циклического continuous с `heartbeat_ms=0` ручной вызов во время прежнего instance молча отбрасывается, а RPC возвращает `{}`. Режимы задают обычный событийный макрос, окно расписания, авторправило камеры и периодический макрос на лидере домена. Полей «приглушено до даты» и «только журнал» нет; одним `MacroConfig` их не выразить.
- **Н-156 — частично.** `LaunchMacro` возвращает пустой ответ после вызова обработчика, а не после действий и без `fireId`; для активного cyclic continuous пустой успех возможен даже без нового instance. Публичный `MacroEvent` сообщает фазу одного действия; внутренний `client_id` в него не попадает, поэтому надёжной корреляции параллельных запусков нет. RPC пробного запуска и повтора шага не найдены. Историю фаз действий можно читать через `ReadEvents`, но полную трассу `RuleFire` она не восстанавливает.
- **Н-157 — нет.** В `MacroRule` нет вопроса оператору и эскалации с ответами `yes/no/ack`; RPC `listRulePrompts` и `answerRulePrompt` в NGP не найдены. Тревоги и `EscalateAlert` — другая модель, не ожидание ответа в шаге макроса.
- **Н-158 — частично.** `ListMacros`, `ChangeMacros` и `LaunchMacro` требуют `MACROS_ACCESS_FULL` на макрос. NGP не проверяет права автора на все объекты, папки, серверы и домены, названные в правиле. Бакенд обязан проверить их сам; `runAsRoleId` и `allowChain` исполнитель макросов не обеспечивает.
- **Н-159 — частично.** Авторправила записи можно распознать по `mode.autorule` и характерной структуре, но отдельного признака «создано системой» нет; аварийные макросы вообще существуют только в памяти исполнителя. Обычные событийные макросы загружены на всех узлах и реагируют на локальные события; ручной запуск идёт на входном узле, continuous — на лидере. `ListMacros` не делает fanout и при отказе соседнего узла возвращает локальный снимок общего пакета без списка недоступных узлов.
- **Н-160 — частично.** Для 22 из 32 кандидатов есть пригодная для компиляции пара. У `abandoned` и `disappeared` найден общий `lostObject`, но не доказано поле, которое их различает. У томов есть условие по хранилищу, но найденный производитель пишет `volume_id`, а исполнитель читает `volume`, поэтому конкретный том не выбирается. У шести событий `replication.*` нет ветки `MacroCondition`, а их внутренние события не попадают в исполнитель. `fromEvent` поддержан только у перечисленных веток; он не универсален.
- **Н-161 — частично.** NGP подставляет 30 переменных в поля email, push и HTTP, но не обрабатывает текст тревоги. Полностью выразить пять русских переменных контракта нельзя: нет общего идентификатора объекта, кода consolem и имени правила, а `dateTime` означает время действия. Основные поля трёх действий переводятся; теряются `oneLetter`, часть семантики вложений, порядок и повторы HTTP-заголовков, а `auth:none` не имеет собственного значения enum.
- **Н-162 — нет без нормализации.** `BatchGetMacros` и полный `ListMacros` используют один конвертер, но не возвращают запись побайтово в форме запроса: map не имеют порядка, GUID канонизируются, часть умолчаний появляется, а несколько полей теряются. Хэш нужно считать после перечитывания и нормализации; нестабильные поля групповых действий надо исключить или запретить. На Hg повтор без изменений не создаёт ревизию и событие; на Consul событие неизменённого макроса всё равно отсекается сравнением, а новая пакетная ревизия остаётся на проверке П33-1.

Попутно: прежний план новых RPC для базового среза не нужен. Новые RPC не решат и отсутствие модели запуска: её может дать собственный журнал бакенда в SharedKV, но не пустой `LaunchMacroResponse`.

## 1. Н-153. Таблица перевода условий и действий

**Вопрос brief.** Для каждого вида события-запуска, условия и шага правила consolem найти пару в `Macro.proto` или записать «нет пары»; проверить реализацию целей, `match`, `whenLogic`, `condLogic`, `windowSec` и `every`; определить обратное чтение и обращение с чужими макросами NGP.

**Короткий ответ: частично.** Общий `MacroConfig` покрывает ядро, но не всю модель consolem. Нельзя объявлять все коды `UnitKind.events` и `UnitKind.actions` только потому, что в NGP есть общие `DetectorMacroCondition` и `ConfigureAction`.

### 1.1. Как читать перечень consolem

Схемы задают форму правила в `C/api/openapi.json:8628`, `:8697`, `:8928`, `:12482`, `:12535`, `:12577`, `:12599`, `:12639`, `:12696`, `:12757`, `:12786`. Значения `start`, `runMode`, `whenLogic`, `condLogic`, `repeat`, источники действий и управляющие шаги заданы через `enum`/`anyOf`. В `RuleStep` восемь веток: действие, `wait`, `waitEvent`, `ask`, `escalate`, `check`, `after`, `abort` (`C/api/openapi.json:12757-12776`, `:19951-20038`).

`RuleTrigger.event`, `RuleCondition.kind`, `RuleCheck.what` и `RuleAction.action` — открытые строки, а не `enum`. Поэтому таблица ниже исчерпывает структурные значения схем, а конкретные коды сверяет с закреплённым каталогом набора, не с пояснительным текстом. В наборе объявлены условия `time/mode/armed/recording/online` и проверки `record/safe/armed/online` (`C/api/fixtures/one-domain.json:34522-34571`). Там же перечислены семь управляющих шагов и области `folder/server/domain` (`C/api/fixtures/one-domain.json:34573-34615`, `:35074-35093`).

### 1.2. Общая таблица соответствий

| Элемент consolem (схема, значение) | Сообщение и поле NGP / причина | Итог и потери |
|---|---|---|
| `Rule.start=event` | `MacroConfig.conditions` + `MacroModeCommon` (`P/logic/Macro.proto:43-55`, `:801-812`) | **пара** для поддержанного одиночного триггера |
| `Rule.start=schedule`, `runAt.days/time` | `TimeZoneMacroCondition` (`P/logic/Macro.proto:83-94`) | **частично**: NGP запускается на границе временной зоны, не по произвольному списку «дни + ЧЧ:ММ» |
| `Rule.start=manual` | `LogicService.LaunchMacro` (`P/logic/LogicService.proto:519-524`) | **пара** |
| `Rule.runMode=manual` | Пустые `conditions` и `LaunchMacro` | **частично**: отдельного флага нет; ручной запуск не меняет автоматические подписки |
| `Rule.operatorMenu` | `MacroMode.is_add_to_menu` (`P/logic/Macro.proto:43-54`) | **пара** как хранение признака; показ меню делает клиент |
| `Rule.ratePerMinute` | Поля нет; статистика `MacroHitRate` только измеряет частоту (`LS/MacrosManager.cpp:138-153`) | **нет пары** |
| `Rule.repeat=skip/restart/queue` | Поля нет; обычный запуск создаёт новый instance и добавляет его в `m_instances` (`LS/MacrosManager.cpp:122-136`) | **нет пары**: нет ни отмены прежнего, ни очереди до 16 |
| `Rule.whenLogic=any`, `windowSec=0` | Корневой фильтр вызывает владельца на первом совпавшем условии (`LS/MacroEventFilter.cpp:308-325`, `:387-421`) | **пара** |
| `Rule.whenLogic=all`, `windowSec>0` | Корневые условия не ждут набор; `MacroWaitRule` ждёт первое из своих условий (`LS/MacroEventFilter.cpp:308-325`, `LS/ActiveMacro.cpp:715-746`) | **нет пары** как одного элемента; нужна разветвлённая компиляция и своё окно |
| `Rule.condLogic=all` | Последовательность `MacroCheckRule` с веткой failure → abort (`P/logic/Macro.proto:748-757`) | **частично**: только `record` и `armed` |
| `Rule.condLogic=any` | Отдельной связки OR у проверок нет | **нет пары** как поля; возможен только искусственный граф веток |
| `Rule.runAt.everyMin/randomShift` | `MacroModeContinuous.heartbeat_ms/random` (`P/logic/Macro.proto:31-41`, `LS/MacrosManager.cpp:370-404`) | **частично**: повтор есть, но привязки «от time до конца суток в days» нет; random работает с секундами |
| `Rule.validForSec` | `MacroActionRule.timeout_ms` ограничивает ожидание конца действия, а не срок годности события (`P/logic/Macro.proto:759-764`) | **нет пары** |
| `RuleTrigger.source=unit` | Типизированный `MacroCondition.oneof condition` (`P/logic/Macro.proto:292-315`) | **частично**: нет универсального приёмника любого `EventDescriptor.id` |
| `RuleTrigger.kinds/implements` | В условиях NGP есть AP, GUID групп и тип события, но нет вида или профиля consolem (`P/logic/Macro.proto:268-290`) | **нет пары** в исполнителе; проверка возможна только при компиляции |
| `RuleTarget.include={uid}` | `source_ap`/поле объекта действия или `GroupActionEx.objects` (`P/logic/Macro.proto:628-646`) | **пара** |
| `RuleTarget.include={area:folder}` | Папка consolem уже отображена на группу `GroupManager` (`docs/dev-notes/компромиссы.md:164-181`, `docs/dev-notes/набор-one-domain.md:109`). `GroupCondition.groups`/`GroupActionEx.groups` принимают её GUID; адаптер события заново получает группы камеры, а действие — членов группы (`LS/MacroEventAdapter.cpp:369-371`, `LS/GroupActionHandler.cpp:29-47`) | **пара** для сопоставленных групп и типов, допущенных в групповых oneof; `exclude` остаётся отдельным ограничением |
| `RuleTarget.include={area:server}` | Для действия `objects=[hosts/<узел>]` `FindDeviceCameras` ищет равенство или подстроку `object + "/"`, но перебирает только камеры, входящие хотя бы в одну группу `m_groups` (`LS/GroupActionHandler.cpp:40-44`, `LS/Global.cpp:422-439`) | **частично**: камера вне всех групп не попадает в развёртку; у группового триггера такого префиксного разворачивания нет; не все действия групповые |
| `RuleTarget.include={area:domain}` | Пустые `GroupCondition.groups/objects` означают все элементы. При `Reset` подписка строится по текущему `EnumerateNodes()`; она пересоздаётся по `OnDomainStructureChanged`, а не растёт сама при появлении узла (`LSC/MacroCondition.h:83-102`, `LS/MacroEventFilter.cpp:259-277`, `:353-360`) | **частично**: новый узел попадает только после пересоздания подписок; для группового действия пустой набор не означает весь домен, нужен список узлов |
| `RuleTarget.exclude/gone` | Полей нет в `GroupCondition` и `GroupActionEx` (`P/logic/Macro.proto:268-290`, `:628-646`) | **нет пары**; `gone` ещё и метаданные consolem |
| `RuleTarget.fromEvent` | Пустая цель подставляется из события в `FitAction`/`FitConditions` (`LS/ActiveMacro.cpp:553-656`, `:1153-1264`) | **частично**: только перечисленные типы условий и действий |
| `RuleTrigger.match`, строка/число | `SpecialFilter.string_value/double_value`; сравнение по ключу и типу (`P/logic/Macro.proto:57-72`, `LSC/MacroCondition.cpp:21-60`) | **частично**: только details детектора, распознавания и СКУД; bool/object не передаются |
| `RuleTrigger.match`, диапазон `{min,max}` | `SpecialFilter.Range.lower/upper`, сравнение включительно (`P/logic/Macro.proto:57-72`, `LSC/MacroCondition.cpp:32-37`) | **частично**: обе границы в proto не имеют presence; открытую границу надо кодировать отдельно |
| `match.detector`, `match.port/value` | Точный `DetectorMacroCondition.source_ap` и `state` (`P/logic/Macro.proto:74-81`, `LSC/MacroCondition.cpp:115-144`) | **пара** после перевода uid/порта в AP и `active/normal` в фазы |
| `RuleCondition.kind=time` | `MacroModeTimeZone.timezone_id` (`P/logic/Macro.proto:16-20`, `LS/MacroEventFilter.cpp:391-403`) | **частично**: ручной и вызванный другим макросом запуск обходят часть проверок; расписания — 3.4 |
| `RuleCondition.kind=mode` | В `MacroMode` нет `ObjectMode` consolem (`P/logic/Macro.proto:43-55`) | **нет пары**; режимы — 3.4 |
| `RuleCondition.kind=armed` | `MacroCheckRule.arming`; для `value=false` меняются ветки (`P/logic/Macro.proto:743-757`, `LS/ArmStateCheck.cpp:15-62`) | **частично**: одна камера или GUID группы, не произвольный `RuleTarget` |
| `RuleCondition.kind=recording` | `MacroCheckRule.record` с `depth_ms=0` (`P/logic/Macro.proto:729-757`) | **частично**: проверка читает историю `[now-depth, now]`, поведение нулевой глубины надо подтвердить (`LS/RecordCheck.cpp:50-76`) |
| `RuleCondition.kind=online` | `DeviceStateMacroCondition` и `ServerStateMacroCondition` — события, не проверка текущего состояния (`P/logic/Macro.proto:115-120`, `:161-173`) | **нет пары** |
| `RuleAction.anyOf[0]`, `type=unitAction` | `MacroActionRule.action` с `Action.oneof type` (`P/logic/Macro.proto:698-727`, `:759-764`) | **частично**: по конкретным командам, см. следующую таблицу |
| `RuleAction.anyOf[1]`, `source=client` | `GuiAction{id,data,cancel_data}` (`P/logic/Macro.proto:443-448`) | **частично**: нужен внешний каталог GUID и JSON; сам NGP его не даёт |
| `source=ntf` | `EmainNotificationAction`, `PushEventAction`, `SendSMSAction` (`P/logic/Macro.proto:422-441`, `:648-660`) | **частично**: Telegram нет; `oneLetter` нет |
| `source=net` | `WebQueryAction` (`P/logic/Macro.proto:450-484`) | **пара** для HTTP/HTTPS |
| `source=rule` | `InvokeMacroAction.macro` (`P/logic/Macro.proto:596-599`) | **пара** для `runrule`; `allowChain` NGP не проверяет |
| `method=GET/POST/PUT/DELETE` | `WebQueryAction.EQueryMethod` (`P/logic/Macro.proto:450-458`) | **пара** |
| `auth=none/basic/digest/bearer` | `EAuthMethod` содержит только basic/digest/bearer; пустые basic-учётки не добавляют заголовок (`P/logic/Macro.proto:466-483`, `LS/WebQueryHandler.cpp:35-48`, `:195-219`) | **частично**: `none` кодируется косвенно и при обратном чтении неотличим от пустого basic |
| `attach=none/snapshot/video` | `atach_video` + `span_ms` у email/push (`P/logic/Macro.proto:422-434`, `:648-660`; `LS/SendEMailHandler.cpp:126`) | **частично**: snapshot выводится из нулевого span, отдельного enum нет |
| `RuleStep=wait` | `MacroTimeoutRule.timeout_ms` (`P/logic/Macro.proto:781-798`, `LS/ActiveMacro.cpp:488-543`) | **пара** |
| `RuleStep=waitEvent` | `MacroWaitRule{timeout_ms,event_rules,timeout_rules}` (`P/logic/Macro.proto:766-772`, `LS/ActiveMacro.cpp:715-764`) | **пара** для поддержанного события |
| `RuleStep=ask` | В `MacroRule.oneof` нет такого типа (`P/logic/Macro.proto:788-799`) | **нет пары** |
| `RuleStep=escalate` | В `MacroRule.oneof` нет такого типа; `EscalateAlert` относится к уже созданной тревоге (`P/logic/LogicService.proto:320-327`, `:624-628`) | **нет пары** |
| `RuleCheck.what=record` | `MacroCheckRule.record` принимает одну камеру/GUID группы и необязательный набор архивов, тогда как consolem допускает полный `RuleTarget` (`C/api/openapi.json:19951-19985`, `P/logic/Macro.proto:735-740`). По группе NGP вычисляет AND всех сформированных проверок (`LS/RecordCheck.cpp:28-40`, `:201-220`; начальное Good=true — `LSC/Check.h:20-26`) | **частично**: «все» совпадает для непустой группы, но нет общих областей/`exclude`; пустая группа оставляет Good=true |
| `RuleCheck.what=safe` | `CT_CHECK_RECORD_SAFETY` объявлен deprecated и отклоняется конвертером (`P/logic/Macro.proto:729-741`, `NBL/LogicService.cpp:4110-4122`) | **нет пары** |
| `RuleCheck.what=armed` | `MacroCheckRule.arming` принимает одну камеру или GUID группы, а consolem — полный `RuleTarget` (`C/api/openapi.json:19951-19985`, `LS/ArmStateCheck.cpp:15-25`). Для группы NGP делает AND по всем камерам (`LS/ArmStateCheck.cpp:56-62`; начальное Good=true — `LSC/Check.h:20-26`) | **частично**: «все» совпадает для непустой группы, но нет общих областей/`exclude`; пустая группа оставляет Good=true |
| `RuleCheck.what=online` | `MacroCheckRule.oneof` содержит только record/arming (`P/logic/Macro.proto:748-757`) | **нет пары** |
| `RuleStep=after` | `MacroAfterRule{rules,timeout_rules,timeout_ms}` (`P/logic/Macro.proto:774-779`, `LS/ActiveMacro.cpp:1678-1721`) | **пара** |
| `RuleStep=abort` | `MacroAbortRule` (`P/logic/Macro.proto:786-799`, `LS/ActiveMacro.cpp:237-245`) | **пара** |

### 1.3. Конкретные действия закреплённого каталога

Эти коды не заданы `enum` в `RuleAction`; их объявляют `UnitKind.actions` и `reference.ruleActions`. Поэтому они вынесены отдельно от исчерпывающей таблицы структурных значений.

| Действие consolem | Пара NGP | Что объявлять в 3.3 |
|---|---|---|
| `camera.record` | `WriteArchiveAction{camera,archive,min_prerecord_ms,post_event_timeout_ms,fps}` (`P/logic/Macro.proto:317-324`) | Брать базовую запись, `preSec`, `fps`; `duration/endEvent` компилировать через timeout/cancel conditions и проверить на стенде |
| `camera.alarm` | `RaiseAlertAction` (`P/logic/Macro.proto:333-353`) | Брать с ограничениями: `required_comment` — обязательный выбор оценки, не произвольный `comment` |
| `camera.alarmclose` | `CloseAlertAction` (`P/logic/Macro.proto:355-369`) | Брать `resolution`; пустая zone закрывает тревоги этого instance (`LS/ActiveMacro.cpp:1172-1177`) |
| `camera.preset` | `GotoPTZPresetAction{preset_number,speed,priority,keep_time}` (`P/logic/Macro.proto:384-391`) | Брать `speed/holdSec`; приоритет — отдельное поле NGP |
| `camera.arm/disarm` | `ArmStateAction.new_state` (`P/logic/Macro.proto:486-490`) | Брать |
| `camera.export` | `MMExportAction`/`MMExportActionEx` (`P/logic/Macro.proto:492-553`) | Брать только заданный интервал/кадр; schedule/endEvent требуют отдельной компиляции |
| `camera.export.stop` | В `Action.oneof` нет остановки экспорта (`P/logic/Macro.proto:698-727`) | `422 NOT_SUPPORTED` |
| `camera.replicate`, `archive.replicateFrom` | `ReplicationAction` (`P/logic/Macro.proto:562-582`) | Брать заданный интервал; источники и пустой набор проверить на стенде |
| `camera.ptz.tour` | `GotoPTZTourAction` (`P/logic/Macro.proto:393-406`) | Брать start/stop после проверки имени тура |
| `relay.output` | `SwitchRelayAction` (`P/logic/Macro.proto:371-382`) | Брать on/off; возврат состояния по сроку — отдельная ветвь |
| `server.program` | `SpecialAction{script,server,arguments}` (`P/logic/Macro.proto:555-560`) | Брать только после проверки каталога разрешённых сценариев |
| `server.service` | `ServiceStateAction{service,enable}` (`P/logic/Macro.proto:584-588`) | Брать |
| СКУД `unit` | `AcfaPerformAction{action_id,parameters}` (`P/logic/Macro.proto:662-682`) | Брать по конкретному `action_id`, не по универсальному `ConfigureAction` |
| `ntf.email` | `EmainNotificationAction` (`P/logic/Macro.proto:422-434`) | Брать без `oneLetter`; snapshot/video кодируются через `atach_video/span_ms` |
| `ntf.push` | `PushEventAction` (`P/logic/Macro.proto:648-660`) | Брать с тем же ограничением вложений |
| `ntf.tg` | В `Action.oneof` нет Telegram (`P/logic/Macro.proto:698-727`) | `422 NOT_SUPPORTED` |
| `net.http` | `WebQueryAction` (`P/logic/Macro.proto:450-484`) | Брать; секреты basic/digest/bearer хранить в secrets-пути бакенда |
| `rule.runrule` | `InvokeMacroAction` (`P/logic/Macro.proto:596-599`) | Брать; `allowChain` проверяет бакенд при записи |
| `disable/enable` камеры, детектора, входа | `ConfigureAction` лишь вызывает `ApplyProperties` (`P/logic/Macro.proto:590-594`, `LS/ConfigureHandler.cpp:14-72`) | Не объявлять как равнозначную пару: нет ни временного состояния consolem, ни автоматического возврата |
| `camera.detect/scan` | Отдельных действий нет в `Action.oneof` (`P/logic/Macro.proto:698-727`) | `422 NOT_SUPPORTED` в базовом срезе |
| Динамик `play/stop` | `SinkAudioNotificationAction` задаёт source/sink/timeout (`P/logic/Macro.proto:414-420`) | Только после стендовой проверки файла, остановки и восстановления звука |
| `client.layout/sound/voice/view/program` | Общий `GuiAction`, GUID и данные задаёт клиент (`P/logic/Macro.proto:443-448`, `LS/GuiActionHandler.cpp:48-58`) | Не объявлять, пока нет проверенного каталога GUID/JSON |

### 1.4. События: где нужна таблица кодов

`DetectorMacroCondition.event_type` сравнивается со строкой события NGP, а `state` и `details` проверяются отдельно (`LSC/MacroCondition.cpp:115-144`). Другие ветки oneof соответствуют семействам: `AlertMacroCondition` — тревогам, `DeviceStateMacroCondition` — связи устройства, `WriteArchiveMacroCondition` — записи, `PtzMacroCondition` — PTZ, `RelayMacroCondition` — реле, `VolumeHealthMacroCondition` — томам, `ServerStateMacroCondition` — узлам, `TextEventCondition` — POS, `ArmStateCondition` — охране, `RecognitionMacroCondition` — лицам/номерам, `StatisticsCondition` — метрикам, `LicenseServerCondition` — лицензиям, `AcfaMacroCondition` — СКУД (`P/logic/Macro.proto:74-316`).

Код consolem не обязан совпадать со строкой NGP. Например, consolem различает `device.lost`, `device.restored`, `device.auth`, а NGP хранит числовой `IpDeviceStateChangedEvent.State` и `threshold`; `alarm.*` кодируются битовым `alert_case`, `arm.*` — `ECameraArmState` (`P/logic/Macro.proto:96-120`, `:175-179`). Поэтому адаптеру нужна явная двусторонняя таблица «код consolem + match → тип NGP + состояние + фильтры». Объявлять весь список событий набора без такой таблицы нельзя.

### 1.5. Обратное чтение

Без потерь восстанавливается только канонический срез, для которого бакенд сохранил исходные связи и не покрытые NGP поля. Сам `MacroConfig` содержит лишь `guid`, `name`, `mode`, `conditions`, `rules`, `camera_bindings` (`P/logic/Macro.proto:801-812`). Он не хранит `purpose`, владельца, `runMode`, `ratePerMinute`, `whenLogic`, `condLogic`, `repeat`, `serverId`, `runAsRoleId`, `allowChain`, метки, срок годности, исключения и `gone`.

`path` помогает сохранить путь шага: конвертер переносит его в обе стороны (`NBL/LogicService.cpp:4021-4030`, `:4264-4292`). Но это не общий контейнер метаданных правила. Пути веток NGP имеют свой формат `/E:<n>` и `/T:<n>` (`LSC/Macro.cpp:63-83`, `:200-218`), поэтому исходный путь consolem лучше хранить в SharedKV вместе с каноническим представлением.

Для макроса другого клиента нельзя молча присваивать потерянные поля и затем перезаписывать его. Возможны два поведения: показать его как внешнее правило только для чтения либо не включать в список consolem. Выбор — П-33-1.

### Что значит для адаптера и поддельного NGP

- Адаптер должен компилировать ограниченный `RuleContent` в канонический `MacroConfig`, а исходное содержимое и связи хранить в SharedKV. Обратное чтение сначала проверяет соответствие макроса канонической форме.
- Поддельному NGP нужны типизированные условия, OR корневых триггеров, map-порядок правил, подстановка `fromEvent`, динамические группы и ветки wait/check/after/abort. Нельзя моделировать `whenLogic:all` простым ожиданием всех корневых условий.
- Справочник 3.3 должен содержать только строки с проверенной парой. Для свободных кодов событий нужна отдельная таблица перевода; `422 NOT_SUPPORTED` обязателен для остальных.

### Проверить на стенде

П33-2 проверяет фактические строки `event_type`, фазы и details каждого выбранного события. П33-5 проверяет динамические области и `fromEvent`. Без этих проб таблица доказывает форму и исполнитель, но не полный словарь кодов.

## 2. Н-154. Хранение, версии и гонки макросов

**Вопрос brief.** Где NGP хранит макросы, что пишет `ChangeMacros`, есть ли наружная ревизия и условие записи, создаёт ли неизменённый вызов новую ревизию, когда и кому отправляется `MacroConfigEvent`, где хранить поля `Rule`, которых нет в `MacroConfig`.

**Короткий ответ: частично.** Общий репозиторий и внутренние CAS-повторы есть; внешнего precondition и ревизии в ответе чтения нет. Метаданные и собственную версию правила надо держать в SharedKV.

### 2.1. Пакет и границы записи

`MacrosHolder` получает общий репозиторий через `CSharedRepoGetter` и читает/пишет `OffersConsts::LOGIC_SERVICE_CONFIG` (`NBL/MacrosHolder.cpp:108-115`, `:199-210`). Константа равна `AXXONSMARTIP/NvrLogic.0` (`NBLO/src/OffersCache.cpp:629`). При записи `FlushChangedState` помещает весь сериализованный `SNvrLogicSharedConfig` в одну запись `Created` или `Modified` с маской main+secrets (`NBL/MacrosHolder.cpp:20-28`). То есть накопитель хранит макросы и счётчики одним пакетом, хотя RPC позволяет менять их по отдельности.

`ChangeMacrosRequest` содержит `removed_macros`, `modified_macros`, `added_macros`; ответ пуст (`P/logic/LogicService.proto:103-112`). Обработчик выполняет удаление, затем изменение, затем добавление в одном редакторе (`NBL/LogicService.cpp:1374-1427`).

Для `modified_macros` семантика смешанная:

- `guid`, `name` и `mode` присваиваются из запроса; отсутствующие в proto3 scalar получат значения по умолчанию (`NBL/LogicService.cpp:4165-4175`).
- `conditions` и `rules` применяются по ключам map. Неуказанные ключи сохраняются, элемент с пустым oneof удаляет соответствующий ключ (`NBL/LogicService.cpp:4170-4175`, `:4264-4292`).
- `camera_bindings` заменяется целиком, включая очистку пустым списком (`NBL/LogicService.cpp:4295`).
- Вложенные `rules` в wait/check/after тоже применяются по ключам, а пустой oneof удаляет ветку (`NBL/LogicService.cpp:4042-4093`, `:4134-4148`).

Поэтому адаптер не должен посылать неполный `MacroConfig` как будто это JSON Merge Patch. Для обычной правки правила безопаснее прочитать весь макрос, собрать полный желаемый объект и явно передать все сохраняемые map-ключи и bindings.

### 2.2. Ревизия и гонки

Внутри `MacrosHolder.TryCommit` до 15 попыток заново берёт редактор свежей локальной копии, выполняет изменение и вызывает `Commit`; пауза между попытками случайная от 1 до 2000 мс (`NBL/MacrosHolder.cpp:118-139`). `XCurrentStateChanged` вызывает обновление локальной копии и следующую попытку (`NBL/MacrosHolder.cpp:142-173`). Это серверный CAS всего пакета, а не условие на версию конкретного макроса от клиента.

Если контекст отменён во время паузы после неудачной попытки, `WaitRandomTimeForContextCancel` возвращает true, а `TryCommit` завершается с `return true` без нового коммита (`NBL/Utility.cpp:35-42`, `NBL/MacrosHolder.cpp:131-139`). Поэтому `ChangeMacrosHandler` считает запись успешной и переходит к аудиту, хотя изменение могло не попасть в пакет (`NBL/LogicService.cpp:1429-1438`). Отменивший клиент ответа не видит; после неизвестного исхода бакенд обязан перечитать макрос, а не считать отмену доказательством записи или отката.

`ChangeMacrosRequest` не содержит `etag`, ревизии или `expected_version` (`P/logic/LogicService.proto:103-108`). `MacroConfig` тоже не содержит ревизию (`P/logic/Macro.proto:801-812`). `ListMacrosResponse` возвращает только элементы и `next_page_token` (`P/logic/LogicService.proto:40-60`). Клиент не может отправить «записать, только если пакет всё ещё версии X».

Запоздавший писатель поэтому может перезаписать более новое решение. Внутренние 15 попыток не помогают: каждая попытка заново применяет тот же запрос к новой версии. Для двух экземпляров бакенда нужна собственная аренда/CAS в SharedKV и контрольное чтение; для прямого клиента NGP гонка остаётся, потому что он не знает об этой аренде.

### 2.3. Неизменённый `ChangeMacros`

Обработчик вызывает `editor.SetChanged()` при любом непустом наборе removed/modified/added, даже если содержимое макроса после применения совпало (`NBL/LogicService.cpp:1425-1427`). Дальше результат зависит от backend общего репозитория:

- **Hg:** после записи файлов вызывается `ContainsChanges`; при отсутствии байтовых отличий возвращается пустой incremental без `hg commit` (`IS/ConfigBackendHg.cpp:129-175`). Новой ревизии нет.
- **Consul:** код всегда собирает set/delete и вызывает `ExecTransaction`; проверки равенства старого и нового значения нет (`IS/ConfigBackendConsul.cpp:130-156`). Изменит ли живой Consul индекс при побайтово равном set, надо проверить на стенде, а не выводить из имени операции.

### 2.3.1. В2. Повторяет ли `ToMainConfig` байты XML

**Ответ: да для повторной сериализации одного in-memory снимка в одной сборке; отдельный байтовый тест в коде не найден.** `ToMainConfig` сначала выделяет secrets из копии конфигурации, затем создаёт новый `boost::archive::xml_oarchive` и сериализует элемент `config` (`IDL/MainConfig.h:86-99`, `:187-200`). Порядок полей общего пакета задан явно в `SNvrLogicSharedConfig.save` (`LSC/NvrLogicConfig.h:91-105`). Макросы, условия и правила лежат в упорядоченных `std::map` (`LSC/Macro.h:20`, `:275`, `LSC/MacroCondition.h:35`), поэтому обход не зависит от случайного порядка хэш-таблицы.

`MakeSecrets` идёт по тем же упорядоченным макросам/правилам и только перемещает строки Login/Password/Token; `ConvertSecrets` копирует их байты без времени, нового UUID или шифрования (`LSC/NvrLogicConfig.cpp:1236-1269`, `IDL/SecretsConfig.cpp:10-26`). Сериализация макроса также задаёт поля явно (`LSC/MacroSerialization.h:26-35`). В коде этого пути нет источника меняющихся байтов для неизменённого снимка.

Существующий тест проверяет roundtrip и восстановление secrets, но не сравнивает две последовательные сериализации (`LSC/tests/TestNvrLogicSharedConfig.cpp:89-127`). Поэтому код поддерживает вывод про Hg no-op, а фактическое равенство двух вызовов и ревизию подтверждает П33-1.

`MacrosHolder` меняет локальную версию и отправляет события только если `ChangedPackets.length()>0` (`NBL/MacrosHolder.cpp:151-160`). Даже при новой пакетной ревизии `MakeConfigEvents` сравнивает макросы и не создаёт `MacroConfigEvent` для неизменённого макроса (`NBL/MacrosHolder.cpp:30-72`).

### 2.4. `MacroConfigEvent`: состав и получатели

Событие содержит UUID макроса, `ADDED/CHANGED/REMOVED` и `etag` ревизии общего пакета (`P/logic/MacroConfigEvent.proto:6-22`). Оно создаётся после успешного коммита на узле писателя; subject события — UUID макроса (`NBL/MacrosHolder.cpp:30-40`, `NBL/EventTypeTraits.h:897-909`).

`ET_MacroConfigEvent` входит в список строго локальных типов `DomainNotificationService` (`NBL/DomainNotificationService.cpp:38-66`). Обновление `MacrosHolder` на соседнем узле лишь перечитывает пакет по shared-config watch (`NBL/MacrosHolder.cpp:289-315`); оно не вызывает `MakeConfigEvents`. Следовательно, подписчик того же узла, где выполнен `ChangeMacros`, может получить событие; подписчик соседнего узла не должен на него полагаться. Нужны опрос/перечитывание списка и собственные события бакенда.

### 2.5. Где ETag и метаданные

Полей для `purpose`, `owner`, `order`, описания, автора и времени версии, истории, `mute`, `logOnly`, `logOnlySince`, `runAsRoleId`, `allowChain`, `labels`, `validForSec`, `serverId`, `gone` и исходных областей целей в `MacroConfig` нет (`P/logic/Macro.proto:801-812`). Отдельного metadata-сообщения у макроса тоже нет. `name` нельзя использовать для служебного JSON без порчи видимого имени, а `path` уже описывает элементы дерева правил.

**Однозначный вывод для ETag.** Честный ETag возможен без правок NGP, но одного хэша содержимого недостаточно. Контракт запрещает вернуть прежнюю версию той же записи, в том числе после цепочки A→B→A (`C/api/openapi.json:9129`). Бакенд должен хранить в SharedKV отдельную непрозрачную версию, например `<epoch>.<n>`, и поднимать её CAS-ом при каждом изменении полного `Rule`: декодированного `MacroConfig` и всех метаданных. Хэш полного снимка нужен наблюдателю, чтобы обнаружить внешнюю правку и выделить новую версию; сам хэш в ETag не используется.

Чтение сравнивает текущий снимок с сохранённым хэшем. При различии оно сначала поднимает SharedKV-версию и сохраняет новый хэш, затем отвечает. Поэтому внешняя правка и возврат содержимого A→B→A получают новые ETag, а чтение без изменений версию не меняет. Хранить только ревизию `MacroConfigEvent` нельзя: событие локально, его можно пропустить, а `ListMacros` ревизию не возвращает.

Эта версия не даёт сильной блокировки прямого клиента NGP. `If-Match` можно проверить против свежего чтения и сериализовать записи бакенда через SharedKV, но между проверкой и `ChangeMacros` другой клиент всё ещё может записать пакет. Это ограничение надо признать в плане, а не называть собственную версию пакетной ревизией NGP.

Метаданным место в SharedKV под `configurator/` по действующему архитектурному ограничению бакенда (`.kimi-code/AGENTS.md:80`). Документ 11 лишь выносил этот вариант на решение владельца; сам список вопросов не является принятым решением (`notes/11-единый-openapi-сначала-бакенд.md:363-370`). W2C разделяет содержимое сценария и связанные строки состояния/версий в собственном хранилище (`W2C/VMS/11-backend/data/mapping.tsv:50`, `:87-91`), но это только сравнение, не доказательство поведения NGP.

### Что значит для адаптера и поддельного NGP

- Адаптер: полное чтение перед правкой, явные tombstone для удаляемых map-ключей, SharedKV-аренда, новый хэш после перечитывания. Пустой `MacroConfigEvent` не считать подтверждением записи.
- Поддельный NGP: общий пакет, 15 попыток можно не копировать, но CAS-конфликт и внутреннее обновление нужны. Hg no-op не меняет ревизию; событие только при фактической разнице макроса и только на узле писателя.
- Для сценария гонки нужен прямой второй писатель `ChangeMacros`, который игнорирует SharedKV-аренду бакенда.

### Проверить на стенде

П33-1: одинаковый `ChangeMacros` на Hg и Consul; ревизия пакета, локальные/соседние события, пустой ответ и фактическое содержимое. П33-7: отставание соседнего `ListMacros` после записи и при недоступном узле.

## 3. Н-155. Включение, приглушение, «Только журнал», режим макроса

**Вопрос brief.** Что делают `MacroMode.enabled` и четыре вида режима; можно ли выразить «приглушить до даты» и «только журнал» без нового RPC; запускает ли `LaunchMacro` выключенный макрос.

**Короткий ответ: частично.** Автоматическое включение и ручной запуск разделены. Двух состояний consolem в `MacroMode` нет.

### 3.1. Семантика режимов по исполнителю

| Режим/поле | Что действительно делает NGP |
|---|---|
| `enabled` | При false корневой фильтр не создаёт автоматическую подписку (`LS/MacrosManager.cpp:36-46`). Принудительный autorule/continuous запуск тоже проверяет флаг (`LS/MacrosManager.cpp:72-96`). |
| `common` | Обычный макрос: при enabled и непустых conditions/rules подписывается на локальные события; дополнительного окна нет (`LS/MacrosManager.cpp:36-46`, `LS/MacroEventFilter.cpp:387-421`). |
| `time_zone` | Наследует поведение common и перед автоматическим запуском проверяет активность `timezone_id`; пустой GUID не ограничивает (`LS/MacroEventFilter.cpp:391-403`). Сам режим не создаёт событие: для запуска на границе нужна `TimeZoneMacroCondition`. |
| `autorule` | Добавляет камеру `zone_ap`, окно временной зоны и `only_if_armed`; при последнем отсутствие локальной зоны или снятая охрана отсекает событие (`LS/MacroEventFilter.cpp:405-415`). На загрузке может запуститься по уже активной/завершённой временной зоне первого условия (`LS/MacrosManager.cpp:72-90`). |
| `continuous` | `LaunchContinuous` сначала сравнивает доменного лидера с локальным узлом и на остальных возвращается (`LS/MacrosManager.cpp:370-379`). Положительный heartbeat задаёт период, random добавляет случайный сдвиг, нулевой heartbeat запускает следующий цикл после конца прежнего (`LS/MacrosManager.cpp:324-405`, `:264-278`). Поле `server` сериализуется, но в этом пути выбора узла не читается (`NBL/LogicService.cpp:3277-3287`). |

`user_role` и `is_add_to_menu` переносятся конвертером (`NBL/LogicService.cpp:2115-2154`, `:3244-3287`). В исполнителе `LaunchMacro` используется initiator, а не `user_role` (`LS/MacrosManager.cpp:646-679`). Признак меню и роль не превращать в доказательство прав запуска.

### 3.2. Выключенный макрос и ручной запуск

`LaunchMacro` создаёт событие `MIT_Manual` и передаёт его триггеру (`NBL/LogicService.cpp:1441-1456`, `LS/MacrosManager.cpp:646-679`). Проверка `Mode.Enable` внутри `CMacroTrigger.LaunchMacro` относится только к `MIT_Macro` и `MIT_AlertReaction`; continuous также отклоняется только для этих типов (`LS/MacrosManager.cpp:99-123`). Ручной тип обходит обе проверки.

**Ответ: да, но не всегда.** `LaunchMacro` запускает выключенный common/timezone/autorule и может запустить выключенный continuous, если макрос существует и у вызывающего есть `MACROS_ACCESS_FULL`. Вызов макроса шагом `InvokeMacroAction` — другое: он имеет тип `MIT_Macro`, поэтому выключенная цель не запускается (`LS/InvokeMacroHandler.cpp:24-43`, `LS/MacrosManager.cpp:106-119`).

У continuous с `heartbeat_ms=0` есть отдельный single-flight: если `m_instances` непуст, ручной вызов возвращается из `CMacroTrigger.LaunchMacro` до создания нового instance (`LS/MacrosManager.cpp:122-136`, `:324-333`). Менеджер при этом возвращает true, поэтому gRPC получает обычный пустой успех (`LS/MacrosManager.cpp:677-679`). Новый запуск не ставится в очередь и не даёт `MacroEvent`. Нельзя считать `{}` доказательством запуска циклического continuous.

### 3.3. Приглушение и «Только журнал»

В `MacroMode` нет абсолютных `since/until/by/reason` (`P/logic/Macro.proto:43-55`). `time_zone` задаёт повторяющееся расписание, не срок «до такой-то даты». Переключение `enabled=false` остановит автоматический запуск, сохранив ручной, но NGP сам не вернёт флаг в `until`; потребуется внешний планировщик и место для прежнего состояния. Кроме того, выключенный макрос не создаёт запуск и его журнальную трассу.

Поля `logOnly` тоже нет. Удаление действий из скомпилированного макроса предотвращает их исполнение, но тогда NGP не порождает даже `MacroEvent` действий: эти события создаются только `CMacroActionRuleHandler` (`LS/ActiveMacro.cpp:1283-1315`, `:1595-1609`). Пустой запуск не даёт контрактного «сделал бы».

**Ответ: нет, одним `MacroConfig` оба режима не выразить.** Без нового RPC бакенд может эмулировать mute через отложенные `ChangeMacros`, а logOnly — через собственный исполнитель/наблюдатель и журнал. Это уже поведение бакенда с SharedKV-метаданными, не возможность NGP. Для 3.3 честнее не объявлять logOnly как исполняемую возможность, если собственного исполнителя нет.

### Что значит для адаптера и поддельного NGP

- Хранить исходные `enabled`, `mute`, `logOnly` и сроки в SharedKV; не смешивать выключение правила и приглушение.
- Поддельный NGP обязан запускать disabled вручную, отклонять disabled при `InvokeMacroAction`, применять timezone/armed только к автоматическим путям и выполнять continuous на лидере. Для cyclic continuous при активном instance он возвращает `{}` без нового instance и событий.
- Не создавать `MacroEvent` для пустого logOnly-макроса: в реальном NGP его нет.

### Проверить на стенде

П33-3: ручной disabled/common/timezone/autorule/continuous, вызов disabled через `InvokeMacroAction`, активная временная зона при ручном запуске, heartbeat 0 и random, повторный ручной вызов во время активного cyclic continuous, чтение поля `server`.

## 4. Н-156. Ручной запуск, пробный запуск, повтор шага, наблюдение запуска

**Вопрос brief.** Определить синхронность и ответ `LaunchMacro`, связь с `MacroEvent`, существование пробного запуска и повтора шага, возможность прочитать ход по шагам после конца.

**Короткий ответ: частично.** Запуск ставится синхронно относительно вызова CORBA, но действия выполняются асинхронно. Готового `RuleFire` и его идентификатора NGP не возвращает.

### 4.1. Что возвращает `LaunchMacro`

`AsyncLogicRun` ждёт завершения только переданного functor через `SafeWaitExec` (`NBL/LogicService.cpp:715-731`). Functor вызывает `LaunchMacroEx`; менеджер проверяет существование макроса, создаёт `CMacroRulesExecutor` и вызывает `instance->Execute()` (`NBL/LogicService.cpp:1441-1456`, `LS/MacrosManager.cpp:646-679`, `:125-136`). Обработчики действий запускаются через reactor и позже публикуют завершение (`LS/ActiveMacro.cpp:1283-1315`, `:1568-1593`). Ответ не ждёт всю цепочку.

Пример запроса и ответа для поддельного NGP:

```json
{"macro_id":"7d7b5f8d-87a1-4c4f-9390-c0d2409dd001","client_id":"run-01JYK3M7Q8"}
```

```json
{}
```

Пустая форма задана `LaunchMacroResponse` (`P/logic/LogicService.proto:114-123`). Нельзя добавлять в ответ `fireId`, процент или итог действий. Несуществующий UUID приводит к `InvalidMacroId` из LogicServer (`LS/LogicServer.cpp:141-145`); наружный код этого отказа разобран в В1 ниже.

Пустой успех не доказывает создание instance. Циклический continuous с активным прежним instance молча отбрасывает ручной вызов и возвращает `{}` без `MacroEvent` (`LS/MacrosManager.cpp:122-136`, `:677-679`). Если бакенд создал запись `RuleFire` до RPC, после такого ответа она будет описывать запуск, которого не было. Поэтому `runRule` нельзя строить как безусловный переход записи в `waiting/running`: для cyclic continuous нужна собственная блокировка/модель пропуска либо такой запуск не объявляется. Это ограничение добавлено к П-33-2.

### 4.2. Последовательность `MacroEvent`

Для одного успешного `SwitchRelayAction` поддельный NGP должен выдать два события типа `ET_MacroEvent` (9):

| Порядок | `phase` | Общие поля | Различие |
|---|---|---|---|
| 1 | `AEP_STARTED=0` | новый событийный `guid`; `macro.guid=<UUID>`; `initiator_type=MIT_MANUAL=9`; `initiator_name=<login>`; `action_type=RAT_SWITCH_RELAY=2`; `node_info.name=<узел входа>` | Начало действия |
| 2 | `AEP_COMPLETED=1` | тот же macro/action/initiator; новый событийный `guid` и timestamp | Конец действия |

Фазы и action types заданы в `P/events/Events.proto:1213-1241`, `:1243-1289`. При ошибке второе событие — `AEP_FAILED=3`, при отмене — `AEP_INTERRUPTED=2` (`LS/ActiveMacro.cpp:1568-1593`). Каждое действие многошагового макроса порождает свою пару; общего «macro started/finished» нет.

Внутреннее событие содержит `macro_rule` и `client_id` (`LS/ActiveMacro.cpp:1611-1649`). Преобразователь публичного `MacroEvent` копирует guid, timestamp, initiator, action, phase, camera/node и macro, но не `macro_rule` и не `client_id` (`NBL/EventTransform.cpp:1368-1425`). В proto публичного события этих полей тоже нет (`P/events/Events.proto:1274-1290`).

`ExternalMacroEvent.client_id` существует, но относится к GUI-событию типа 20, не к обычному `MacroEvent` (`P/events/Events.proto:1293-1299`, `NBL/EventTransform.cpp:1604-1613`). Его наличие не решает корреляцию обычных действий.

**Связь запуска.** По `macro.guid + MIT_MANUAL + initiator_name + близкое время` можно отнести события к вероятному запуску. Надёжно различить два параллельных ручных запуска одного макроса одним пользователем нельзя: ни ответ, ни события не содержат общего fire/client ID, а `guid` у каждой фазы свой (`LS/ActiveMacro.cpp:1615-1618`).

### 4.3. Чтение после конца, `testRule`, `retryRuleFire`

`EventHistoryService.ReadEvents` принимает диапазон, фильтры и узлы и возвращает поток событий с `unreachable_subjects` (`P/events/EventHistory.proto:206-222`, `:513-516`). Служба распределяет чтение по узлам (`NBL/EventHistoryService.cpp:752-786`). Значит, сохранённые фазы действий можно прочитать позже, если они попали в журнал и не вышли за срок хранения.

Это не полная трасса `RuleFire`: нет общего запуска, исходных событий и checks, пути шага, ветвления, wait, пропущенных шагов и итогового результата. Публичный преобразователь теряет даже внутренний `macro_rule`. Глубина `listRuleFires` остаётся owner-pending и здесь не исследуется.

Все RPC LogicService перечислены в `P/logic/LogicService.proto:489-687`. Среди них есть только `LaunchMacro`; RPC для пробного запуска без действий и повтора отдельного невыполненного шага не найдены. Поиск по всем публичным proto не нашёл `TestMacro`, `RetryMacro`, `TestRule` или `RetryRuleFire`.

Формы consolem при этом такие:

| Операция | Вызов | Что должен дать бакенд |
|---|---|---|
| `testRule` | `POST /rules/test`, тело `RuleTestRequest{ruleId,rule,events,at,branches,log}` (`C/api/openapi.json:1200`, `:13465-13544`) | Синхронный `RuleFire` без действий; NGP RPC нет, нужна собственная симуляция |
| `runRule` | `POST /rules/{ruleId}/run`, `{idempotencyKey}` (`C/api/openapi.json:1244`, `:13452-13463`) | `201 RuleFire`; `LaunchMacro` может быть командой запуска, но запись и id создаёт бакенд |
| `retryRuleFire` | `POST /rules/{ruleId}/fires/{fireId}/retry`, `{idempotencyKey}` (`C/api/openapi.json:1352`, `:13545-13558`) | Новый `RuleFire` с повтором выбранных шагов; `LaunchMacro` повторяет весь макрос и не является парой |
| `listRuleFires` | `GET /rules/{ruleId}/fires?limit&cursor` (`C/api/openapi.json:1018`) | Собственный журнал; здесь не исследуется |

### 4.4. Ответы на вопросы ревью: В1 и В3

**В1. Запуск сразу после создания.** Между `ChangeMacros` и обновлением `m_triggers` есть окно. `MacrosHolder` отвечает после своего коммита и смены локального снимка (`NBL/MacrosHolder.cpp:151-160`), а LogicServer получает общий пакет через отдельное config-event уведомление и только затем вызывает `UpdateMacros` (`LS/SharedConfigHelper.cpp:260-284`, `LS/LogicServer.cpp:148-153`). Если `LaunchMacro` пришёл раньше, поиск в `m_triggers` возвращает false (`LS/MacrosManager.cpp:649-654`), а LogicServer бросает CORBA `InvalidMacroId` (`LS/LogicServer.cpp:141-145`).

`SafeWaitExec` преобразует CORBA-исключение в `XGrpcServiceException(grpc::INTERNAL, "Operation failed")`; отдельной ветки для `InvalidMacroId` нет (`NBC/include/common/SafeWaitAsyncExec.h:29-38`, `:50-62`). **Итог В1: да, возможен `InvalidMacroId`; снаружи это `INTERNAL Operation failed`.** По коду состояния `runRule` не отличает ещё не загруженный новый макрос от несуществующего и от другого внутреннего отказа. Для только что созданного правила нужен ограниченный повтор после свежего `BatchGetMacros`, а произвольный INTERNAL нельзя автоматически превращать в 404 или повторять бесконечно. Фактическое окно и код — П33-4.

**В3. Ручной запуск циклического continuous во время прежнего цикла.** Через `LaunchMacro` — **никак**: при `heartbeat_ms=0` и непустом `m_instances` вызов молча завершается без очереди, отмены или нового instance (`LS/MacrosManager.cpp:122-136`, `:324-333`). После конца прежнего instance включённый циклический continuous запускается заново из `Finalized`; у выключенного автоматический перезапуск не проходит проверку `LaunchContinuous` (`LS/MacrosManager.cpp:264-278`, `:370-405`). Только тогда новый ручной вызов может создать instance. Правка макроса через `ChangeMacros` ради отмены прежнего цикла не является операцией ручного запуска и не предлагается как обход.

### Что значит для адаптера и поддельного NGP

- `runRule`: создать запись намерения и идемпотентность до RPC, но не объявлять запуск принятым только по `{}`. Для cyclic continuous нужна собственная защита от ложного запуска; для только что созданного макроса — ограниченный разбор `INTERNAL` после свежего чтения. После неизвестного исхода нельзя уверенно решить, был ли запуск: публичного client/fire ID нет.
- Не выдавать `LaunchMacro` за `retryRuleFire`. Для точного повтора шага нужен собственный исполнитель или отказ `NO_ROUTE/NOT_SUPPORTED` по решению планировщика.
- Поддельный NGP: пустой ответ, пара фаз на действие, новый guid каждой фазы, отсутствие client_id/macro_rule в публичном событии, задержка завершения и сохранение событий для `ReadEvents`. Дополнительно воспроизвести `INTERNAL Operation failed` при задержке появления macro в `m_triggers` и `{}` без событий при повторном ручном вызове активного cyclic continuous.

### Проверить на стенде

П33-4: момент ответа относительно STARTED/COMPLETED, события параллельных запусков, видимость `client_id` в PullDetailedEvents/ReadEvents, сохранность фаз и поведение несуществующего/disabled макроса. Отдельно: LaunchMacro сразу после ChangeMacros до обновления m_triggers, его фактический gRPC-код и отличие от отсутствующего макроса; `{}` без MacroEvent при активном cyclic continuous и отсутствие ложного RuleFire.

## 5. Н-157. Вопрос оператору и эскалация

**Вопрос brief.** Есть ли шаг макроса, который ждёт ответа оператора (`RuleAsk`, `RuleEscalate`, `listRulePrompts`, `answerRulePrompt`); нужны только существование и источник.

**Короткий ответ: нет.** `MacroRule.oneof` содержит action/wait/after/timeout/check/abort и не содержит ask/escalate (`P/logic/Macro.proto:788-799`). `RaiseAlertAction` умеет назначить роли, время pending и реакции на состояния тревоги (`P/logic/Macro.proto:333-353`). Это создание тревоги, а не вопрос с ветками yes/no.

В LogicService есть `EscalateAlert` и batch-вариант (`P/logic/LogicService.proto:582-587`, `:624-628`). Запрос принимает camera AP, alert id, приоритет, роли и комментарий (`P/logic/LogicService.proto:320-327`). Он эскалирует существующую тревогу и не создаёт ожидающий шаг макроса. Публичных RPC со списком `RulePrompt` и ответом `yes/no/ack` не найдено.

Название `EventHistoryService.FindByPrompt` не меняет вывод: это поиск событий MetaDetector по текстовому описанию и `minimal_score`, а ответ содержит `SimilarObject` (`P/events/EventHistory.proto:384-399`, `:533-535`). Он не возвращает `RulePrompt` и не принимает ответ оператора.

На стороне consolem форма вызова — `GET /rule-prompts` и `POST /rule-prompts/{promptId}/answer` с `{answer:"yes"|"no"|"ack"}` (`C/api/openapi.json:4541`, `:4581`, `:15818-15839`). Контракт требует ожидание запуска и события `prompt.opened/closed` (`C/api/BACKEND.md:308-313`).

### Что значит для адаптера и поддельного NGP

Не компилировать ask/escalate в `RaiseAlertAction`: потеряются ответы, ветки и состояние waiting. В 3.3 эти шаги — `422 NOT_SUPPORTED`, если не реализован собственный runtime. Поддельному NGP не нужно добавлять вымышленные RPC вопросов.

### Проверить на стенде

Нет: отсутствие подтверждено схемой MacroRule и списком RPC. Поведение Alert review не заменяет отдельную модель RulePrompt.

## 6. Н-158. Права при записи и запуске

**Вопрос brief.** Какие права проверяют `ChangeMacros`, `LaunchMacro`, `ListMacros`; проверяет ли NGP права на объекты правила и выполняет ли сам требование, что автор отвечает за все устройства, папки и серверы.

**Короткий ответ: частично.** NGP проверяет только доступ к макросу. Контрактную проверку всех целей бакенд делает сам.

### 6.1. Фактические проверки RPC

| RPC | Проверка |
|---|---|
| `ListMacros` | Каждый макрос без `MACROS_ACCESS_FULL` пропускается (`NBL/LogicService.cpp:380-397`). Отдельного view-уровня в этом пути нет. |
| `BatchGetMacros` | Отсутствующий или недоступный на FULL макрос попадает в `not_found_macros` (`NBL/LogicService.cpp:570-595`). |
| `ChangeMacros.removed` | `ensureMacroVisible` требует FULL, иначе `NOT_FOUND` (`NBL/LogicService.cpp:1855-1865`, `:1873-1885`). |
| `ChangeMacros.modified` | Та же проверка FULL и `NOT_FOUND` (`NBL/LogicService.cpp:1873-1882`). |
| `ChangeMacros.added` | `ensureCanAddMacro` требует FULL на новый UUID, иначе `PERMISSION_DENIED` (`NBL/LogicService.cpp:1867-1885`). Проверяются объектное разрешение этого UUID или `default_macros_access`; unrestricted role даёт FULL (`NBL/PermissionsChecker.cpp:918-947`). |
| `LaunchMacro` | FULL на `macro_id`, иначе `PERMISSION_DENIED` (`NBL/LogicService.cpp:1441-1455`). |

`ensureHasPermissions` с `FEATURE_ACCESS_PROGRAMMING_SETUP` относится к `GetConfig/ChangeConfig` LogicService, а не вызывается в `ChangeMacrosHandler` (`NBL/LogicService.cpp:597-607`, `:1363-1371`). Нельзя подменять проверку макроса этой глобальной функцией.

### 6.2. Цели правила и роль исполнения

`ensureCanChangeMacros` перебирает только UUID в трёх списках запроса (`NBL/LogicService.cpp:1873-1886`). Он не обходит `conditions` и `rules` и не вызывает `HasCameraAccess`, `HasArchiveAccess`, групповые или серверные проверки. После этой проверки `macroFromGrpc` лишь конвертирует поля и пишет общий пакет (`NBL/LogicService.cpp:1413-1427`, `:4165-4175`).

При запуске проверяется `hasFullMacrosAccess`, затем внутреннему LogicServer передаются лишь UUID, логин initiator и client_id (`NBL/LogicService.cpp:1441-1456`). Обработчики действий работают через внутренние CORBA-ссылки, без JWT автора; например, Configure вызывает `ApplyProperties`, а InvokeMacro вызывает внутренний `LaunchMacro` (`LS/ConfigureHandler.cpp:14-72`, `LS/InvokeMacroHandler.cpp:24-43`). Проверки прав автора на каждую цель в этом пути не найдены.

`MacroMode.user_role` сохраняется конвертером, но менеджер запуска его не читает (`NBL/LogicService.cpp:3244-3287`, `LS/MacrosManager.cpp:646-679`). Поэтому он не реализует `runAsRoleId`. `InvokeMacroAction` принимает любой UUID и не содержит `allowChain` (`P/logic/Macro.proto:596-599`, `LS/InvokeMacroHandler.cpp:24-43`).

Контракт требует при записи проверить устройства событий и шагов, папки, серверы, домены и цель waitEvent, включая выключенное правило; условия и exclude не судятся (`C/api/BACKEND.md:315`). NGP эту норму не выполняет.

### Что значит для адаптера и поддельного NGP

- До `ChangeMacros` бакенд проверяет все обязательные цели своей моделью прав и событий/действий видов. Право на макрос NGP не заменяет эти проверки.
- `runAsRoleId` и `allowChain` нужно либо исполнять в собственном runtime, либо сохранять как ограничения и отклонять неподдержанные правила. Нельзя обещать их на основании `user_role`.
- Поддельный NGP должен пропускать макрос с FULL даже при запрете на его камеры; отдельный тест докажет, что бакенд сам отвечает 403 до записи.
- Для List/BatchGet воспроизводить FULL-фильтрацию и `not_found`, а не общий `PERMISSION_DENIED` на весь список.

### Проверить на стенде

П33-6: пользователь с FULL на макрос и FORBID на целевой камере выполняет ChangeMacros/LaunchMacro; отдельно проверить фактическое действие после logout/истечения JWT, отсутствие влияния `user_role`, запуск чужого макроса через `InvokeMacroAction` и отказы недоступной цели.

## 7. Н-159. Служебные макросы и кластер

**Вопрос brief.** Как отличить макросы, которые NGP создаёт сам для записи по движению, от пользовательских; на каком узле исполняется макрос в домене и что видит `ListMacros` при недоступном узле.

**Короткий ответ: частично.** Для авторправил есть узнаваемая форма, но нет надёжного системного признака. Исполнение распределено по локальным событиям, а чтение списка не зависит от fanout узлов.

### 7.1. Авторправила записи

После ChangeConfig устройств `runMacrosRequest` отдельно вызывает `MacrosHolder.TryCommit` (`NBL/ConfigurationService.cpp:2283-2294`). Для нового relevant autorule он создаёт макрос со случайным UUID и именем `<камера>: <детектор>` (`NBL/ConfigurationService.cpp:2328-2340`). Структура характерная:

- `mode.autorule`: enabled=true, menu=false, пустая временная зона, zone=камера, only_if_armed=false (`NBL/ConfigurationService.cpp:2342-2348`);
- одно detector condition: тип и AP детектора, `AS_Began` (`NBL/ConfigurationService.cpp:2350-2354`);
- одно write action с camera/archive, prerecord 3 с и cancel condition того же детектора `AS_Ended` (`NBL/ConfigurationService.cpp:2356-2373`).

При чтении NativeBL дополнительно украшает имя autorule по текущим именам камеры и детектора (`NBL/LogicService.cpp:1758-1791`). Поэтому имя нельзя использовать как стабильный ключ.

Удаление камеры обновляет макросы отдельным коммитом и может вернуть `removed_macros` (`NBL/ConfigurationService.cpp:2293-2326`; форма полей — `P/config/ConfigurationService.proto:211-224`). На стенде создание on_motion дало `MacroConfigEvent`, но `added_macros` ответа создания был пуст; связи пришлось перечитывать (`docs/dev-notes/стенд-проверки-находки.md:81`).

Публичный `ChangeMacros` тоже принимает `mode.autorule`; конвертер не запрещает такой режим (`NBL/LogicService.cpp:3265-3275`). Отдельных `builtin/system/origin` у `MacroConfig` нет (`P/logic/Macro.proto:801-812`). **Вывод:** сочетание autorule + характерная структура позволяет распознать кандидата, но не доказать происхождение. Бакенд должен исключать autorule из пользовательского списка по явному правилу среза либо показывать отдельно; не следует удалять или переписывать их как обычные правила.

Есть второй класс — аварийные макросы. `AppendEmergencyMacros` строит их при загрузке конфигурации, вычисляет UUID как MD5 AP источника и имя `Emergency write for <AP>` (`LS/MacrosManager.cpp:520-545`, `:617-642`). Они добавляются только в локальную копию `macros` исполнителя (`LS/MacrosManager.cpp:454-488`). `ListMacros` читает `MacrosHolder`, а не `CMacrosManager.m_macros`, поэтому этих аварийных записей в ответе нет (`NBL/LogicService.cpp:511-524`).

### 7.2. Узлы исполнения

Каждый LogicServer загружает общий `AXXONSMARTIP/NvrLogic.0` и создаёт свой набор триггеров (`LS/SharedConfigHelper.cpp:287-340`, `LS/LogicServer.cpp:148-153`, `LS/MacrosManager.cpp:454-488`). Корневой фильтр принимает событие только при `evt->IsLocal()`; подписка корня принудительно локальна (`LS/MacroEventFilter.cpp:387-421`, `:491-499`). Поэтому обычный событийный макрос исполняется на узле, получившем событие своего объекта. Общий пакет не означает один доменный исполнитель.

Ручной `LaunchMacro` выбирает LogicServer по `NgpNodeName()` текущего NativeBL (`NBL/LogicService.cpp:715-730`). Значит, запуск начинается на узле, принявшем RPC; переноса на узел первой камеры нет. Действие может обратиться к объекту другого узла по его CORBA-имени, но это не смена исполнителя всего макроса.

Continuous дополнительно сравнивает доменного лидера с локальным именем и возвращается на остальных узлах (`LS/MacrosManager.cpp:360-405`). Временные условия common/timezone переназначаются на лидера при смене лидерства (`LS/MacroEventFilter.cpp:424-475`). Autorule реагирует на локальную камеру и её охрану.

### 7.3. `ListMacros` при недоступном узле

`ListMacrosHandler` берёт `m_macroHolder->GetConfig()` и странично проходит локальную копию общего пакета (`NBL/LogicService.cpp:511-524`). В обработчике нет fanout и нет поля unreachable в `ListMacrosResponse` (`P/logic/LogicService.proto:56-60`). При недоступном **соседнем** узле живой входной узел возвращает тот же общий список; макросы соседа не исчезают и не помечаются offline. Декоратор autorule делает fanout за именами камер, но ошибки узлов в нём игнорируются; в худшем случае остаётся недекорированное имя (`NBL/LogicService.cpp:1758-1791`, `:1816-1836`).

При недоступности общего репозитория или разрыве watch обработчик всё равно читает последнюю локальную копию; freshness в ответе нет. Таймер refresh перечитывает пакет, но не добавляет диагностику в ListMacros (`NBL/MacrosHolder.cpp:187-215`, `:267-287`). Поэтому код допускает устаревший список на изолированном узле; длительность и видимое расхождение проверяются на стенде.

### Что значит для адаптера и поддельного NGP

- Не смешивать autorule записи и правила consolem. Для уже созданных бакендом макросов хранить собственный реестр; по одному режиму происхождение не восстанавливать.
- В поддельном NGP держать общий список на всех узлах, локальные события и ручной запуск на входном узле; continuous — только на лидере.
- При node-offline соседа `ListMacros` не уменьшается и не возвращает unreachable. MacroConfigEvent остаётся на узле записи, а соседний список обновляется отдельной репликацией.
- В ответ ListMacros не включать runtime emergency macros.

### Проверить на стенде

П33-7: определить autorule среди макросов других клиентов, проверить узел MacroEvent для локального события и ручного запуска через каждый вход, continuous после смены лидера, список и его свежесть при node-offline/изоляции общего репозитория.

## 7а. Н-160. Таблица кодов событий и `fromEvent`

**Вопрос brief.** Для каждого из 32 событий `p33_rule_catalog.json` указать ветку `MacroCondition.oneof`, код и фазу, фильтры `details`, источник AP, групповую форму и способность подставить объект события в условие или действие.

**Короткий ответ: частично.** Таблица содержит все 32 строки: 22 пригодные пары, 4 частичные и 6 без пары. «Пара» означает, что компилятор может построить условие с доказанными полями; ограничения источника и `fromEvent` остаются в отдельных столбцах. События без строки нельзя объявлять только по наличию похожего публичного события.

### 7а.1. Как исполнитель получает коды и фазы

Для обычного детектора `MacroEventAdapter` берёт `event_type` из `anyValues["detector_type"]`, AP источника из `JsonEvent.ObjectId`, фазу из `phase`; остальные скалярные поля рекурсивно становятся `SpecialFilter` (`LS/MacroEventAdapter.cpp:261-275`, `:325-371`). `SDetectorMacroCondition.Matched` сравнивает непустой `event_type` точно, затем фазу, AP и каждый фильтр (`LSC/MacroCondition.cpp:115-144`). Поэтому код задаёт производитель детектора, а не переводчик proto.

Каталог `.rep` объявляет допустимые коды событий драйвера. Например, серверный детектор движения объявляет `MotionDetected`, пересечение линии — `oneLine`, скопление — `lotsObjects`, а основной детектор повреждения изображения — `TamperingDetected` (`DP/CoreDetector.rep:47-93`, `:20-38`; `DP/SituationDetector.rep:65-79`, `:755-773`). `DetectorExImpl` проверяет переданный детектором код по `.rep` и копирует его в `detector_type`; однофазное событие получает `HAPPENED`, двухфазное — `BEGAN` или `ENDED` (`MM/DetectorEx/src/DetectorExImpl.cpp:400-431`, `:441-477`, `:482-533`). Ссылки на `.rep` ниже доказывают код и допустимые фазы; сравнение всегда выполняет `LSC/MacroCondition.cpp:115-144`.

`face.detected` — отдельный случай. Общий путь `DetectorEventFactory` превращает `FaceEvent` в `faceAppeared` с числовой фазой 3, то есть `SPECIFIED` (`MM/MMClient/DetectorEventFactory.cpp:1463-1497`; `P/events/Events.proto:448-455`). Внешний детектор тоже объявляет `faceAppeared`, но общий однофазный путь ставит `HAPPENED` (`MM/DetectorEx/ExternalDetector.rep:17-21`, `MM/DetectorEx/src/DetectorExImpl.cpp:465-477`). Для обоих производителей нужны две OR-формы одного триггера. `plateRecognized` объявлен однофазным (`MM/DetectorEx/ExternalDetector.rep:26-31`).

Входы используют код `Ray`: сухой контакт даёт `BEGAN`/`ENDED`, а изменение аналогового уровня — `HAPPENED` с числовыми `level/min/max` (`MM/MMClient/GrabberCallback.cpp:33-60`, `:92-118`; `MM/MMIDL/MMVideo.idl:28-45`). Это позволяет перевести `match.value=active/normal` в фазы для сухого контакта. `match.port` выбирает AP входа до записи макроса, а не становится `SpecialFilter`.

### 7а.2. Полная таблица 32 кандидатов

В первом столбце использована форма `вид:код`. `AP детектора` — именно `JsonEvent.ObjectId`, а не AP камеры. Поэтому при отсутствии `match.detector` компилятор должен перечислить AP подходящих детекторов камеры; один AP камеры не совпадёт с источником (`LS/MacroEventAdapter.cpp:261-275`, `:369-371`). Новый детектор после записи требует отдельной перестройки условий.

| Вид:событие (+ `match`) | Ветка и значения NGP | Источник события | `GroupCondition` | `fromEvent` | Итог |
|---|---|---|---|---|---|
| `camera:motion` (+ `detector`) | `detector`: `MotionDetected`; у Virtual также `motion`; `BEGAN`, конец `ENDED` (`MM/MMIDL/MMVideo.idl:28-36`, `DRV/Ipint.Virtual.rep:164-170`) | AP детектора; `detector` выбирает его напрямую | есть | да: `detector`, камера и источник | **пара**; aliases других драйверов остаются открытым словарём |
| `camera:linecross` (+ `detector`) | `detector`: `oneLine`, `BEGAN`, конец `ENDED` (`DP/SituationDetector.rep:65-79`) | AP детектора | есть | да: `detector`, камера и источник | **пара** |
| `camera:abandoned` (+ `detector`) | `detector`: `lostObject`, `HAPPENED` (`DP/SituationDetector.rep:390-406`) | AP детектора | есть | да: `detector`, камера и источник | **частично**: поле `details`, отличающее оставленный предмет, не найдено |
| `camera:disappeared` (+ `detector`) | Тот же `detector`: `lostObject`, `HAPPENED` (`DP/SituationDetector.rep:390-406`) | AP детектора | есть | да: `detector`, камера и источник | **частично**: поле `details`, отличающее унесённый предмет, не найдено |
| `camera:crowd` (+ `detector`) | `detector`: `lotsObjects`, `BEGAN`, конец `ENDED`; у Virtual — `HAPPENED` (`DP/SituationDetector.rep:755-773`, `DRV/Ipint.Virtual.rep:285-290`) | AP детектора | есть | да: `detector`, камера и источник | **пара** |
| `camera:tamper` | `detector`: `TamperingDetected`, `HAPPENED` (`DP/CoreDetector.rep:20-32`) | AP детектора | есть | да: `detector`, камера и источник | **пара** для основного кода; остальные коды повреждения изображения не входят в эту строку |
| `camera:device.lost` (+ `thresholdSec`) | `device`: `IPDS_SIGNAL_LOST`, `threshold` в секундах (`P/logic/Macro.proto:115-120`; `P/events/Events.proto:1185-1201`) | AP `DeviceIpint`; порог сравнивается с интервалом от `prevTS` (`LS/MacroEventAdapter.cpp:219-234`, `LSC/MacroCondition.cpp:272-286`) | есть | да для действий; условие получает ошибочный AP камеры | **пара** с переводом камеры в AP устройства |
| `camera:device.restored` | `device`: `IPDS_SIGNAL_RESTORED` (`P/events/Events.proto:1185-1201`) | AP `DeviceIpint` | есть | да для действий; условие получает ошибочный AP камеры | **пара** |
| `camera:alarm.raised` | `alert`: `AC_ALERT_RAISED` (`P/logic/Macro.proto:96-113`; `LSC/MacroCondition.cpp:235-247`) | AP камеры в `zone_ap`; внутренний Alert.Id нужен для связи фаз | есть | да: `alert` и камера | **пара** |
| `camera:alarm.closed` | `alert`: `AC_ALERT_CLOSED` (`P/logic/Macro.proto:100-110`; `LSC/MacroCondition.cpp:235-247`) | AP камеры | есть | да: `alert` и камера | **пара** |
| `camera:rec.started` | `archive_write`: `ON` (`P/logic/Macro.proto:122-126`; `P/events/Events.proto:1050-1058`) | AP камеры из `parent_source` события `StateControl` хранилища (`LS/MacroEventAdapter.cpp:236-248`) | есть | да: `archive_write` и камера | **пара** |
| `camera:rec.stopped` | `archive_write`: `OFF` (`P/events/Events.proto:1050-1058`) | AP камеры из `parent_source` | есть | да: `archive_write` и камера | **пара** |
| `camera:arm.on` | `arm`: `CS_Arm` (`P/logic/Macro.proto:175-179`; `P/events/Events.proto:1302-1316`) | AP камеры в `zone` (`LS/MacroEventAdapter.cpp:421-428`) | есть | да: `arm` и камера | **пара** |
| `camera:arm.off` | `arm`: `CS_Disarm` (`P/events/Events.proto:1302-1316`) | AP камеры | есть | да: `arm` и камера | **пара** |
| `camera:ptz.moved` | `ptz`: `PER_ENTERED_PRESET`; `preset=-1` означает любой (`P/events/Events.proto:1360-1387`; `LSC/MacroCondition.cpp:304-316`) | AP камеры, найденной по AP телеметрии (`LS/MacroEventAdapter.cpp:199-208`) | есть | да: `ptz` и камера | **пара** |
| `camera:face.detected` | `detector`: `faceAppeared`, `SPECIFIED` либо `HAPPENED` у внешнего детектора (`MM/MMClient/DetectorEventFactory.cpp:1474-1495`; `MM/DetectorEx/src/DetectorExImpl.cpp:465-477`) | AP детектора | есть | да: `detector` и камера; не `recognition` | **пара** через две OR-формы |
| `camera:plate.recognized` | `detector`: `plateRecognized`, `HAPPENED` (`MM/DetectorEx/ExternalDetector.rep:26-31`) | AP детектора | есть | да: `detector` и камера; не `recognition` | **пара** |
| `server:server.down` | `server_state`: `SS_OFFLINE`; `observer` обязан совпасть с наблюдателем, `subject` — с именем узла (`P/logic/Macro.proto:161-173`; `LSC/MacroCondition.cpp:596-616`) | Не AP: `observer=HostStatus.Source`, `subject=HostStatus.HostName` (`LS/MacroEventAdapter.cpp:88-98`) | есть | нет | **пара**; компилятор обязан выбрать узел-наблюдатель |
| `server:server.up` | `server_state`: `SS_ONLINE`; те же `observer/subject` (`P/logic/Macro.proto:161-173`) | Имена наблюдателя и целевого узла | есть | нет | **пара** с тем же ограничением |
| `server:license.lost` | `license`: `LS_Unavailable` (`P/logic/Macro.proto:218-223`; `P/license/LicenseService.proto:11-23`) | Имя узла в `node`, не AP (`LS/MacroEventAdapter.cpp:100-110`) | есть | нет | **пара** |
| `server:license.ok` | `license`: `LS_OK`; сравнение статуса точное (`P/license/LicenseService.proto:11-23`; `LSC/MacroCondition.cpp:698-711`) | Имя узла | есть | нет | **пара** |
| `archive.local:replication.started` (+ `sourceId/from/to`) | Нет ветки `MacroCondition`; публичный `BSP_IN_PROGRESS` не становится условием (`P/events/Events.proto:1528-1549`, `P/logic/Macro.proto:292-315`) | Публичное событие знает приёмник, источник и origin (`NBL/EventTransform.cpp:2218-2249`) | нет | нет | **нет пары** |
| `archive.local:replication.done` (+ `sourceId/from/to`) | Нет ветки; `BSP_FINISHED` доступен только как данные события (`P/events/Events.proto:1528-1549`) | Приёмник и источник | нет | нет | **нет пары** |
| `archive.local:replication.failed` (+ `reason`) | Нет ветки; `BSP_TIMEOUT_ERROR/BSP_INTERNAL_ERROR` не различают `no_link/space` контракта (`P/events/Events.proto:1528-1549`) | Приёмник и источник | нет | нет | **нет пары** |
| `archive.network:replication.started` (+ `sourceId/from/to`) | Нет ветки `MacroCondition` | `ReplicationProgressEvent.replica` (`P/events/Events.proto:1784-1805`; `NBL/EventTransform.cpp:2337-2368`) | нет | нет | **нет пары** |
| `archive.network:replication.done` (+ `sourceId/from/to`) | Нет ветки `MacroCondition` | `ReplicationProgressEvent.replica` | нет | нет | **нет пары** |
| `archive.network:replication.failed` (+ `reason`) | Нет ветки; две ошибки NGP не образуют причины контракта | `ReplicationProgressEvent.replica` | нет | нет | **нет пары** |
| `volume:volume.error` | `volume_health`: `VH_CORRUPTED` (`P/logic/Macro.proto:147-152`; `P/events/Events.proto:1519-1526`) | AP хранилища в `storage`; фильтр `volume` (`LS/MacroEventAdapter.cpp:210-217`) | есть | да: только `volume_health`, без камеры | **частично**: производитель пишет `volume_id`, адаптер читает `volume`, поэтому конкретный том не выбирается (`MM/MMServer/Storage.cpp:253-267`) |
| `volume:volume.ok` | `volume_health`: `VH_RESTORED` (`P/events/Events.proto:1519-1526`) | AP хранилища; та же потеря идентификатора тома | есть | да: только `volume_health` | **частично** по той же причине |
| `sensor:io.input` (+ `value`, `port`) | `detector`: `Ray`; `active=BEGAN`, `normal=ENDED`; аналоговый уровень — `HAPPENED` (`MM/MMClient/GrabberCallback.cpp:33-60`, `:92-108`) | AP входа; `port` выбирает AP до записи | есть | да: `detector`, камера и источник | **пара** |
| `relay:output.on` | `relay`: `ON`; конец — `OFF` (`P/logic/Macro.proto:135-139`; `P/events/Events.proto:1041-1058`) | AP реле (`LS/MacroEventAdapter.cpp:249-258`) | есть | да: `relay`, связанная камера и источник | **пара** |
| `det:det.triggered` (+ `event`) | `detector`: `source_ap=AP детектора`; `event` переводится в `event_type`, без него код пуст и разрешает любой; запуск требует OR для `BEGAN/HAPPENED/SPECIFIED`, конец — `ENDED` (`LSC/MacroCondition.cpp:115-144`) | AP детектора | есть | да: `detector`, камера и источник | **пара**; это проекция разных событий, а не код NGP |

### 7а.3. Что именно делает `fromEvent`

`FitConditions` вызывается для условий ожидания и отмены, а не для корневых триггеров (`LS/ActiveMacro.cpp:546-556`, `:768-773`). Она заполняет пустой источник у `alert`, `ptz`, `volume_health`, `device`, `archive_write`, `relay`, `detector`, `text`, `arm`; отдельно связывает фазы alert и detector (`LS/ActiveMacro.cpp:553-656`). Веток `server_state`, `license`, `recognition` там нет. У `device` код ошибочно подставляет `FindCameraReference()` в поле устройства (`LS/ActiveMacro.cpp:596-602`), тогда как производитель записывает туда AP `DeviceIpint` (`LS/MacroEventAdapter.cpp:219-234`). Такое условие ожидания с пустой целью не совпадёт с событием устройства.

`FitAction` подставляет камеру в `write_archive`, `raise_alert`, `arm_state`, `export`, `replication`; у email и push она ещё заполняет камеру вложения. `ConfigureAction` получает источник события. Эти же вызовы заменяют переменные в текстах (`LS/ActiveMacro.cpp:1153-1264`). `CloseAlertAction` намеренно сохраняет пустую зону для закрытия тревог текущего instance (`LS/ActiveMacro.cpp:1172-1177`). `SwitchRelayAction`, `GotoPTZPresetAction`, `GotoPTZTourAction`, `ServiceStateAction` и `InvokeMacroAction` в switch не обрабатываются, поэтому их цель из события не появляется (`LS/ActiveMacro.cpp:1153-1264`).

Для события без связанной камеры `FindCameraReference()` возвращает пустую строку; для устройства NGP выбирает первую связанную камеру из набора (`LS/ActiveMacro.cpp:103-123`, `LS/MacroEventAdapter.cpp:219-223`). Это не общая подстановка произвольного объекта контракта.

### Что значит для адаптера и поддельного NGP

- X18 должен хранить таблицу как код + `match` → одна или несколько OR-форм. Для `detector` нужны AP детекторов, для `device` — AP устройства, для `server/license` — имена узлов.
- Поддельный NGP должен сравнивать `event_type`, фазу, AP и details по коду исполнителя. Нельзя принимать русский или consolem-код как автоматический alias.
- Для `abandoned/disappeared` подделка не должна придумывать discriminator. Для тома она должна воспроизвести расхождение `volume_id`/`volume`, пока не доказан другой производитель.
- События `replication.*` не должны запускать макрос: `MacroEventProcessor` принимает перечисленные JSON-типы, а `JE_Internal` репликации в него не входит (`LS/MacroEventProcessor.cpp:292-313`).

## 7б. Н-161. Тексты действий и переменные

**Вопрос brief.** Найти синтаксис и полный список подстановок в email, push, HTTP и тревоге; сопоставить пять переменных и поля `ntf.email`, `ntf.push`, `net.http` контракта с полями макроса.

**Короткий ответ: частично.** В proto email называется `EmainNotificationAction` с ошибкой в слове (`P/logic/Macro.proto:422-434`). Исполнитель подставляет переменные только в выбранные текстовые поля. Полный шаблонный контракт он не покрывает.

### 7б.1. Синтаксис и все 30 переменных

Поддерживаются `{name}` и старая форма `%name%`; пробелы внутри скобок допускаются. Общие и детекторные регулярные выражения строятся из списков имён (`LS/ActiveMacro.cpp:43-68`, `:775-849`, `:852-991`). Времена дополнительно принимают `{dateTime@<boost-format>@}` и аналоги с `%`; пустой формат заменяется встроенным (`LS/ActiveMacro.cpp:1031-1129`).

| Семейство | Полный список | Источник значений |
|---|---|---|
| Общие, 8 | `cameraName`, `cameraRef`, `cameraLabel`, `cameraId`, `cameraNode`, `cameraIpAddress`, `eventNode`, `userLogin` | `cameraName=<display_id>.<display_name>`; `cameraRef` — AP камеры; `eventNode` — узел источника (`LS/ActiveMacro.cpp:775-849`) |
| Детекторы и распознавание, 13 | `plate`, `rectangles`, `name`, `list`, `age`, `gender`, `plateDirection`, `comment`, `vehicleBrand`, `vehicleModel`, `vehicleClass`, `vehicleColor`, `eventName` | Поля JSON события; `eventName=detector_type`; отсутствующие значения становятся `null` (`LS/ActiveMacro.cpp:852-991`) |
| Статистика, 5 | `cpuUsage`, `netUsage`, `memoryUsage`, `diskUsage`, `archiveUsage` | Значение и дельта текущего `StatisticsCondition` (`LS/ActiveMacro.cpp:994-1029`) |
| Время, 4 | `dateTime`, `serverDateTime`, `appearedTime`, `serverAppearedTime` | `dateTime` — `now` в момент действия; `appearedTime` — timestamp события с особыми поправками для распознавания (`LS/ActiveMacro.cpp:1031-1129`) |

Тесты подтверждают обе скобочные формы и очистку известных переменных даже без реальных данных (`LS/tests/ReplaceWildcardsTests.cpp:62-98`, `:100-136`).

### 7б.2. Пять переменных контракта

Контракт описывает `{камера}`, `{устройство}`, `{событие}`, `{время}`, `{правило}` и допускает явный каталог `Reference.templateVars` (`C/api/openapi.json:10931-10973`).

| Контракт | Чем NGP может ответить | Итог |
|---|---|---|
| `камера` — имя камеры события | `{cameraLabel}`; `{cameraName}` добавляет короткий идентификатор | **частично**: только при найденной камере, иначе `null` |
| `устройство` — идентификатор объекта события | `{cameraRef}` содержит AP камеры | **частично**: универсальной переменной для детектора, входа, реле, сервера и тома нет |
| `событие` — код consolem | `{eventName}` содержит `detector_type` NGP | **частично**: только у detector/face/plate и с кодом NGP, не consolem; общей переменной нет |
| `время` — запуск правила | `{dateTime}` вычисляет `now` заново в каждом действии; `{appearedTime}` означает событие | **частично**: точного времени запуска макроса нет |
| `правило` — имя правила | Переменной нет в четырёх списках | **нет**; бакенд мог бы подставить имя статически при записи, но это не переменная NGP и требует правки всех текстов при переименовании |

Следовательно, обещать пять переменных по умолчанию нельзя. Явный каталог с доказанными именами возможен по форме контракта, но сокращение обязательного набора — вопрос П-33-5.

### 7б.3. Поля трёх действий

Все поля контракта объявлены необязательными в общей ветке `RuleAction` (`C/api/openapi.json:8759-8768`, `:8785-8837`, `:8889-8923`). Сопоставление ниже исчерпывает поля, относящиеся к `ntf.email`, `ntf.push`, `net.http`.

| Поле контракта | Поле `Macro.proto` / перевод | Что теряется |
|---|---|---|
| `ntf.email.to` | Один элемент `email_notification.recipients` (`P/logic/Macro.proto:422-434`) | Порядок одного адреса сохраняется |
| `ntf.email.subject` | `subject`; NGP заменяет переменные (`LS/ActiveMacro.cpp:1179-1186`) | — |
| `ntf.email.body` | `msg_text`; NGP заменяет переменные | — |
| `ntf.email.attach` | `none → atach_video=false`; `snapshot/video → true`; `span_ms=0` означает кадр, положительный — видео (`LS/SendEMailHandler.cpp:103-128`) | Только вместе с длиной для video |
| `ntf.email.notifier` | `notifier`, после перевода внешнего uid в объект NGP | Умолчание «первый email» бакенд должен разрешить сам |
| `ntf.email.exportAgent` | `export_agent` | — |
| `ntf.email.attachCameraId` | Один элемент `camera`; пустой список при вложении заполняется камерой события (`LS/ActiveMacro.cpp:1179-1185`) | — |
| `ntf.email.attachArchive` | `archive` | — |
| `ntf.email.videoSec` | `span_ms = videoSec × 1000` | — |
| `ntf.email.videoOffsetSec` | `offset_ms = videoOffsetSec × 1000` | — |
| `ntf.email.oneLetter` | Поля нет (`P/logic/Macro.proto:422-434`) | **Теряется**; запретить `true` |
| `ntf.push.to` | Один элемент `push_event.recipients` (`P/logic/Macro.proto:648-660`) | — |
| `ntf.push.subject` | `title`; NGP заменяет переменные (`LS/ActiveMacro.cpp:1251-1259`) | — |
| `ntf.push.body` | `body`; NGP заменяет переменные | — |
| `ntf.push.attach` | `atach_video`; `span_ms<=0` даёт кадр, положительный — видео (`LS/PushEventHandler.cpp:73-96`) | **Частично**: контракт push не задаёт длину и смещение видео, поэтому для video нужно отдельное умолчание |
| `net.http.method` | `web_query.method`: GET/POST/PUT/DELETE (`P/logic/Macro.proto:450-458`) | — |
| `net.http.url` | Разбирается в `proto`, `Host`, `Port`, `Path`; пустой Host или нулевой Port отклоняются исполнителем (`LS/WebQueryHandler.cpp:15-33`, `:186-194`) | Подстановки работают только в Path; Host, scheme и Port не шаблонизируются |
| `net.http.body` | `Body`; переменные заменяются без URL-escape (`LS/ActiveMacro.cpp:1238-1243`) | — |
| `net.http.headers` | Строки `Имя: значение` переводятся в `map<string,string> headers` (`P/logic/Macro.proto:473-484`) | **Теряются порядок и повторные имена**; переменные в заголовках не заменяются (`LS/WebQueryHandler.cpp:177-180`, `:221-229`) |
| `net.http.auth` | `basic/digest/bearer → Auth`; у `none` нет enum. Пустые basic-учётки не создают заголовок (`LS/WebQueryHandler.cpp:35-48`, `:195-219`) | **Частично**: `none` нельзя отличить от пустого basic при обратном чтении |

Общий `RuleAction.target` у системных действий не получает универсальной пары. У email/push NGP знает только камеру вложения, у HTTP своей объектной цели нет. У `PushEventAction` также есть `subtitle`, `export_agent`, `camera`, `archive`, которых контракт push не задаёт; бакенд должен выбрать пустые значения или камеру события, а не объявлять их полями контракта (`P/logic/Macro.proto:648-660`).

### 7б.4. `RaiseAlertAction`

В `RaiseAlertAction` нет текстового поля или комментария-шаблона: сообщение содержит зону, архив, режим, реакции, приоритет, роли, срок и правила обязательной оценки (`P/logic/Macro.proto:333-353`). `FitAction` только подставляет пустую `zone`, никакой `ReplaceWildcards` не вызывает (`LS/ActiveMacro.cpp:1165-1170`). Поэтому `camera.alarm.params.text` контракта с `x-template` теряется; у NGP нет места для этого текста.

### Что значит для адаптера и поддельного NGP

- Подстановку выполняет LogicServer при запуске, а не NativeBL при `ChangeMacros`. Подделка должна менять только перечисленные поля, а не весь макрос при записи.
- Для HTTP path сначала заменяются общие и детекторные значения с URL-escape, затем `WebQueryHandler` ещё раз кодирует URI (`LS/ActiveMacro.cpp:1238-1243`, `LS/WebQueryHandler.cpp:186-194`). Это поведение нужно проверить на реальных значениях, а не чинить по предположению.
- Три действия имеют рабочие пары, но полный шаблонный контракт не доказан. Их объявление зависит от П-33-5 и от запрета потерянных полей.

## 7в. Н-162. Канонизация чтения и no-op

**Вопрос brief.** Совпадает ли `MacroConfig` после `BatchGetMacros`/`ListMacros` с формой `ChangeMacros`; какие map, умолчания, `path`, повторяемые поля и GUID надо нормализовать для одинакового хэша писателя и наблюдателя; что происходит при повторной записи без разницы.

**Короткий ответ: нет, без нормализации формы не совпадают.** Оба чтения вызывают `convert2Grpc` для внутреннего `SMacro` (`NBL/LogicService.cpp:398-418`, `:568-595`, `:2929-2950`). Запись сначала превращает proto во внутренние типы (`NBL/LogicService.cpp:4165-4175`, `:4264-4295`). Канонический хэш следует считать из свежего ответа после перечитывания, а не из исходного JSON запроса и не из сырых байтов protobuf.

### 7в.1. Чтение, порядок и `path`

`ListMacros` в режиме `VIEW_MODE_STRIPPED` очищает conditions/rules; для хэша нужен `VIEW_MODE_FULL` (`P/logic/LogicService.proto:40-60`, `NBL/LogicService.cpp:408-419`). `BatchGetMacros` всегда отдаёт полный объект. Оба вызова дополнительно меняют имя autorule по текущим именам камеры и детектора (`NBL/LogicService.cpp:1741-1791`). Такие макросы уже исключены из пользовательских правил по П-33-1; их имя нельзя включать в стабильный хэш.

Внутренние conditions/rules — `std::map<unsigned short,…>`, а макросы — `std::map<Guid,…>` (`LSC/MacroCondition.h:29-36`, `LSC/Macro.h:248-275`). Конвертер обходит их по числовому ключу и внутреннему GUID-порядку (`NBL/LogicService.cpp:2934-2949`). Protobuf map не сохраняет порядок как часть значения, поэтому канонический JSON должен представлять map неупорядоченным объектом с одинаковой сортировкой ключей на обоих экземплярах. `BatchGetMacros` идёт по порядку запрошенных id, а `ListMacros` — по внутреннему GUID-порядку (`NBL/LogicService.cpp:576-592`, `:336-378`). Для хэша одного макроса порядок списка не нужен.

Обычные `MacroCondition.path` и `MacroRule.path` копируются в обе стороны (`NBL/LogicService.cpp:2161-2168`, `:2828-2843`, `:2952-2960`, `:4021-4030`). `ChangeMacros` не вызывает `ResetPaths`; единственный найденный вызов относится к аварийным макросам в памяти (`LS/MacrosManager.cpp:617-642`). Пустой path остаётся пустым, заданный сохраняется. Исключение — wrapper `GroupCondition`: его `fromGrpcMacroCondition` не присваивает `impl->Path` (`NBL/LogicService.cpp:3371-3378`), поэтому при чтении внешний `path` группы потерян.

### 7в.2. Поля для нормализации или запрета

| Поле | Фактическое поведение roundtrip | Правило для `macroHash` |
|---|---|---|
| `conditions`, `rules`, вложенные rule-map, `headers`, `reactions`, `audit.data` | Конвертеры создают protobuf map из внутренних map (`NBL/LogicService.cpp:2224-2229`, `:2662-2665`, `:2833-2864`) | Нормализовать как unordered map; не хэшировать порядок wire/json-обхода |
| Ключи `map<int32,…>` условий и правил | Внутренний ключ — `unsigned short` (`LSC/MacroCondition.h:35`, `LSC/Macro.h:20-26`) | Принимать только 0…65535; иначе возможно преобразование ключа до записи |
| `MacroConfig.guid`, UUID в timezone, recognition, GUI, macro/counter, roles | Строка разбирается в UUID и заново выводится через `boost::uuids::to_string` (`NID/src/Notification.cpp:47-64`, `PC/src/Uuid.cpp:81-110`) | Нормализовать в нижний канонический UUID; короткая строка становится nil, поэтому вход бакенд валидирует сам |
| Обычные `path` | Сохраняются; ResetPaths не вызывается | Включать в хэш как записанные |
| `GroupCondition.path` | Не копируется во внутренний `SGroupCondition` | Исключить path wrapper-группы; компилятор не должен хранить там смысл |
| Пустые repeated: bindings, recipients, groups, objects, tracks | Они остаются пустыми; bindings заменяются целиком (`NBL/LogicService.cpp:4295`) | Сохранять порядок repeated; пустой список приравнять к пустому списку, не удалять смысл поля |
| `MacroConfig.mode` | Отсутствие oneof отклоняется; чтение явно создаёт common/timezone/autorule/continuous (`NBL/LogicService.cpp:3244-3295`, `:2115-2154`) | Требовать mode при записи; после чтения включать явную ветку и scalar-умолчания |
| `RecognitionMacroCondition.lists` и устаревший `list` | При отсутствии `lists` входной `list` превращается в один элемент; чтение всегда создаёт `lists` и дублирует первый элемент в `list` (`NBL/LogicService.cpp:3120-3169`, `:2010-2041`) | Основной формой считать `lists`; устаревший `list` из хэша исключить; отсутствие lists после чтения может стать `[nil]` |
| `ReplicationAction.prevention_ms` | Отсутствие wrapper становится 20000 мс; чтение возвращает wrapper с этим значением (`NBL/LogicService.cpp:20-30`, `:3856-3868`, `:2629-2639`) | После чтения записывать явные 20000; не считать absent и 20000 разными |
| `RaiseAlertAction.required_comment` | Absent означает общую настройку; present с false-полями означает пустой набор и возвращается present (`NBL/LogicService.cpp:3647-3664`, `:2666-2686`) | Не смешивать absent и all-false; нормализация идёт от прочитанной формы |
| `SpecialFilter` | Пустой ключ пропускается; отсутствие value читается как пустая строка (`NBL/LogicService.cpp:2962-2981`) | Отклонять пустой ключ; для канонической формы явно использовать `string_value=""` |
| `GroupActionEx.random` | Запись сохраняет значение, а чтение его не выводит (`NBL/LogicService.cpp:3834-3844`, `:2738-2755`) | Запретить `true`; из прочитанного хэша поле исключить, потому что внешняя смена всё равно не видна |
| `group/group_ex.write_archive.fps` | Групповой конвертер записи не присваивает `Fps`, а чтение выводит поле (`NBL/LogicService.cpp:3471-3478`, `:2344-2353`) | Не использовать fps в групповой записи; из хэша исключить. Код не позволяет обещать стабильный ноль |
| `RecognitionMacroCondition.details` у face | Входной face-конвертер details не читает, выходной тоже не пишет; у plate отдельный код сохраняет их (`NBL/LogicService.cpp:3120-3147`, `:2010-2025`) | Непустые face details отклонять, не включать в хэш |
| `name` у autorule | Чтение может заменить сохранённое имя текущими названиями объектов (`NBL/LogicService.cpp:1758-1791`) | Autorule не сравнивать как пользовательское правило; его name из хэша исключить |

**Однозначный вывод.** Писатель после собственной записи обязан перечитать макрос и применить таблицу. Наблюдатель применяет её к такому же прочитанному макросу. Тогда совпадение возможно для разрешённого среза. Без этих правил одинаковые внутренние макросы могут дать разные JSON, а часть полей нельзя сделать наблюдаемой вовсе.

### 7в.3. Дополнение к разделу 2.3: повтор без изменений

Любой непустой набор removed/modified/added вызывает `SetChanged`, даже если преобразованный макрос равен прежнему (`NBL/LogicService.cpp:1413-1427`). Дальше `FlushChangedState` сериализует общий пакет, а `MacrosHolder.commit` обрабатывает ответ репозитория (`NBL/MacrosHolder.cpp:20-28`, `:142-160`).

- **Hg.** `ContainsChanges` возвращает пустой incremental без `hg commit`, если main+secrets не отличаются (`IS/ConfigBackendHg.cpp:129-175`). `ChangedPackets` пуст, поэтому версия `MacrosHolder` не меняется и `MakeConfigEvents` не вызывается (`NBL/MacrosHolder.cpp:151-160`). Ни новой ревизии, ни `MacroConfigEvent` нет.
- **Consul.** `ExecTransaction` вызывается без проверки равенства (`IS/ConfigBackendConsul.cpp:130-156`). Если репозиторий вернул изменённый пакет, `MakeConfigEvents` всё равно сравнивает внутренние макросы и не создаёт событие для равного (`NBL/MacrosHolder.cpp:30-72`). Изменение индекса Consul при равном set остаётся на П33-1; оно не должно порождать событие макроса.

Таким образом, no-op не должен поднимать собственную версию правила по одному факту вызова `ChangeMacros`. Писатель сравнивает прочитанный канонический снимок с прежним хэшем; событие NGP служит только локальной подсказкой.

### Что значит для адаптера и поддельного NGP

- F13 должна хранить внутреннюю каноническую модель, а не возвращать сохранённый JSON запроса. Ей нужны явные преобразования умолчаний и потерь из таблицы, FULL/STRIPPED и декорация autorule.
- Не копировать неопределённый `fps` в тестах как случайное значение: бакенд обязан исключить это поле, а подделке достаточно зафиксировать ноль с пометкой об ограничении модели.
- Хэш считается после `BatchGetMacros`/полного `ListMacros`; повторный no-op не меняет ни хэш, ни SharedKV-версию.

## 8. Итог для планировщика

| Часть 3.3 | Что входит по силам NGP | RPC/хранение | Что отложить или отклонить; что воспроизвести в поддельном NGP |
|---|---|---|---|
| Чтение и запись | Один домен, канонические common/autorule/timezone/continuous макросы; List/BatchGet с страницами и FULL-права | `ListMacrosV2` или `ListMacros`, `BatchGetMacros`, `ChangeMacros`; SharedKV для RuleContent и метаданных | Чужой макрос не перезаписывать молча; локальное MacroConfigEvent и отдельная репликация списка |
| Запуск | `start:event` с одним триггером или `whenLogic:any`; `start:manual`; ограниченный continuous повтор | `LaunchMacro`; своя запись запуска, если `runRule` объявлен | `whenLogic:all+windowSec`, `repeat`, `ratePerMinute`, `validForSec`; OR корня, пустой ответ Launch, гонка m_triggers и молчаливый пропуск активного cyclic continuous |
| Условия | Проверки `armed` и `record` для одной камеры или непустой GUID-группы; `condLogic:all` через граф check/abort | `MacroCheckRule` | Общий `RuleTarget`, области/`exclude` и пустые группы не совпадают; `mode`, `online`, `condLogic:any`, нулевая глубина recording до П33-2 |
| Цели | Объект, папка для групповых типов, только перечисленные в Н-160 формы `fromEvent` | `GroupCondition`, `GroupActionEx` | `exclude/gone`; server зависит от m_groups, domain — от Reset по узлам; `preset`, `output`, `service`, `runrule` не получают цель из события; исходную область хранить в SharedKV |
| События | Оставить 22 кода с парой из таблицы Н-160; для detector перечислять AP детекторов, для device/server/license переводить AP и имена узлов | Типизированные `MacroCondition` и `GroupCondition` | Убрать 6 `replication.*`: нет условия макроса. Не объявлять `abandoned/disappeared`, пока П33-2 не нашёл различие `lostObject`; не объявлять `volume.error/ok` для конкретного тома из-за `volume_id`/`volume`. Фазы, aliases и узел-наблюдатель — на П33-2 |
| Шаги | `wait`, `waitEvent`, `after`, `abort`; `check:record/armed` только для ограниченной цели | `MacroRule` | Полный `RuleTarget` у check, `ask`, `escalate`, `check:safe/online`; собственный runtime не изображать полями NGP |
| Действия | Базовые record/alarm/alarmclose/preset/arm/disarm/export/replicate/ptz.tour/output/service; runrule. У email/push/http есть технические пары и 20 сопоставлений полей | Соответствующий `Action.oneof` | `export.stop`, `detect/scan`, Telegram, временные disable/enable, client.* без GUID-каталога; program/play только после проб. Email/push/http объявлять только после П-33-5: пять переменных целиком не поддержаны; запретить `oneLetter:true`, неполное push-video и повторные HTTP-заголовки. Текст `camera.alarm` теряется |
| Версии | Отдельная SharedKV-версия ETag + хэш полного Rule для обнаружения изменений; CAS/аренда экземпляров бакенда | SharedKV + свежее List/BatchGet + ChangeMacros | Не использовать MacroConfigEvent.etag как ETag; гонка прямого клиента NGP остаётся. `macroHash` считать после перечитывания: нормализовать map/GUID/умолчания по Н-162, запретить нестабильные поля; no-op версию не поднимает |
| Состояния | `enabled` для автоматических запусков; disabled manual сохраняется, кроме молчаливого single-flight cyclic continuous | `MacroMode.enabled` | Пустой ответ не доказывает запуск; mute until и logOnly требуют собственного планировщика/исполнителя, иначе не объявлять |
| Наблюдение | Фазы отдельных действий в realtime и ReadEvents | `PullEvents`/`PullDetailedEvents`, `ReadEvents` | Полный RuleFire, testRule, retryRuleFire и prompts не имеют пары; отложить или строить собственный журнал/симулятор |
| Права | FULL на макрос при List/Change/Launch | Существующие ACL макросов | Все цели, runAsRoleId и allowChain проверяет бакенд; тест FULL на макрос + FORBID на камеру |
| Кластер | Локальные событийные запуски, ручной на входном узле, continuous на лидере | Общий пакет NvrLogic.0 | Нет доменного exactly-once и нет unreachable в ListMacros; воспроизвести локальность и stale snapshot |

Новых RPC для минимального среза не требуется. Старые предположения о новых RPC для `testRule`, prompts и retry не нужны, если эти операции не объявлять; если контрактный срез их требует, одним существующим NGP их не закрыть. Расписания, особые дни и ObjectMode остаются 3.4: от них зависят `runAt`, `RuleCondition.time/mode`, `MacroModeTimeZone/Autorule/Continuous.timezone_id` и `RuleStatus.off/modeId`.

## 9. Открытые вопросы

- **П-33-1.** Как показывать макрос другого клиента NGP: внешнее правило только для чтения или скрытый объект? Важно для обратного чтения и защиты от перезаписи. Решает владелец контракта. **Решение владельца (2026-12-08):** скрывать — правилами считаются только макросы с метаданными бакенда в SharedKV; автомакросы записи по движению скрыты всегда. Это компромисс: показать в ADR и плане, при необходимости — запрос владельцу контракта.
- **П-33-2.** Допустим ли для 3.3 `runRule` с неполной трассой из MacroEvent и собственным fireId, либо операцию отложить вместе с listRuleFires? Важно из-за отсутствия корреляции, гонки появления нового макроса в m_triggers и пустого успеха без instance у активного cyclic continuous. Решает владелец. **Решение владельца (2026-12-08):** объявить `runRule` без трассы — `LaunchMacro` и собственный `fireId`; полная трасса — вместе с `listRuleFires` (`owner-pending`); `testRule` и `retryRuleFire` не объявлять.
- **П-33-3.** Строить ли собственный runtime для logOnly/mute/ask/escalate/repeat либо ограничить справочник прямыми парами NGP? Это разные границы прототипа; решение не следует из кода NGP. **Решение владельца (2026-12-08):** только пары NGP — справочник объявляет полные и годные частичные пары, остальное — `422 NOT_SUPPORTED`; собственного исполнения правил нет (исполнение вне объёма конфигуратора, `notes/11-единый-openapi-сначала-бакенд.md:365`).
- **П-33-4.** Принимается ли окно гонки If-Match с прямым клиентом NGP до отдельной правки NGP? SharedKV сериализует экземпляры бакенда, но не внешний ChangeMacros. Решает владелец; прежний документ уже относил гонку прямых клиентов к этапу правок (`notes/11-единый-openapi-сначала-бакенд.md:334-341`, `:363-371`). **Решение владельца (2026-12-08):** окно принять — свежее чтение перед записью и хэш правила, окно записать в ADR как компромисс; правка NGP с ожидаемой ревизией — этап 5.
- **П-33-5.** Можно ли объявить `ntf.email`, `ntf.push`, `net.http` с явным ограниченным `Reference.templateVars`, если пять русских переменных полностью не переводятся? Альтернатива — не объявлять все три действия в 3.3. Важно ещё и то, что `{правило}` и `{событие}` можно статически подставить лишь для части правил, а `{время}` NGP вычисляет на действии. Решает владелец контракта; до решения справочник их не объявляет.

## 10. Проверить на стенде

- **П33-1. Ревизия и no-op.** Повторить неизменённый ChangeMacros на Hg и Consul; сравнить пакетную ревизию, ChangedPackets и MacroConfigEvent на узле писателя и соседе. Сравнить байты двух сериализаций main+secrets одного снимка. Проверить map-tombstone, сохранение неуказанных ключей, очистку пустых camera_bindings и отмену клиентского контекста во время паузы TryCommit: отсутствие коммита, аудит и итоговое содержимое.
- **П33-2. Словарь событий и условий.** Для каждого объявляемого кода снять MacroConfig штатного клиента или живые события: event_type, state, details, threshold, AP и групповые формы. Дополнение Н-160: проверить все aliases motion, фазы faceAppeared HAPPENED/SPECIFIED, lostObject с различием abandoned/disappeared в details, Ray для входов, выбор узла-наблюдателя server_state, конкретный volume при несовпадении volume_id/volume и перечисление нового детектора камеры после записи правила. Проверить inclusive/open range, нулевой depth RecordCheck, AND и пустую группу у record/armed, а также цели server/domain/fromEvent, включая ошибочную подстановку AP камеры в device-условие ожидания.
- **П33-3. Режимы.** LaunchMacro для disabled всех режимов; InvokeMacroAction в disabled; активная/неактивная timezone при manual и macro chain; autorule only_if_armed; continuous heartbeat 0/положительный/random/server и смена лидера. Для heartbeat 0 дождаться активного instance и повторить LaunchMacro: подтвердить `{}` без нового instance/MacroEvent, отсутствие очереди и запуск только после конца прежнего цикла.
- **П33-4. Запуск и события.** Зафиксировать ответ `{}`, время до STARTED/COMPLETED/FAILED/INTERRUPTED, отсутствие client_id и macro_rule в публичных событиях, два параллельных запуска одним пользователем, чтение фаз через ReadEvents и поведение при потере ответа LaunchMacro. Вызвать LaunchMacro сразу после создания макроса: измерить окно до m_triggers, подтвердить `INTERNAL Operation failed` и невозможность отличить его от несуществующего UUID по статусу. Для активного cyclic continuous подтвердить `{}` без MacroEvent и проверить, что runRule не создаёт ложный запуск.
- **П33-5. Области и действия.** Динамическое добавление/удаление члена папки, объекта сервера и нового узла; group_ex с `hosts/<узел>`; камера вне всех групп не должна попасть в развёртку сервера; пустые groups/objects; пересоздание domain-подписок по OnDomainStructureChanged и поведение при пропущенном событии структуры; конкретные record/export/replicate/ptz.tour/play/client GUI и возврат временных действий.
- **П33-6. Права.** FULL на макрос + FORBID на каждую цель при Change/Launch; PROGRAMMING_SETUP без macro FULL; default_macros_access для added; исполнение после logout/истечения JWT; user_role и allowChain; частичный отказ группового действия.
- **П33-7. Служебные макросы и отказ узла.** Autorule, созданный штатной записью по движению, и похожий пользовательский; отсутствие emergency в ListMacros; узел MacroEvent при событии и ручном входе; node-offline, изоляция общего репозитория и freshness ListMacros на каждом входе.
- **П33-8. Каноническая форма Н-162.** Для common-макроса записать и перечитать через BatchGetMacros и полный ListMacros/V2 на двух узлах: разный порядок map, uppercase UUID, пустые repeated, обычные и групповые path, recognition lists/list, absent prevention_ms, required_comment absent/all-false, пустой SpecialFilter. Отдельно подтвердить потерю GroupCondition.path, GroupActionEx.random, group fps и face details; сравнить нормализованные хэши писателя и наблюдателя. Повторить тот же ChangeMacros и снять ревизию/события по П33-1.
- **П33-9. Тексты и поля Н-161.** Выполнить email/push/http с обеими формами скобок, всеми 30 переменными и форматами времени; проверить пять русских переменных после предполагаемого перевода, отсутствие камеры и событие без detector_type. Проверить snapshot/video, offset, oneLetter, несколько получателей, push-video без длины, HTTP headers с повтором/переменными, auth none/basic/digest/bearer и URL-подстановки. У RaiseAlertAction подтвердить отсутствие текста по штатному клиенту.

## 11. Самопроверка

Аудит запускается командой:

```bash
python3 docs/dev-notes/работа/ngp_answers_p33_audit.py > docs/dev-notes/работа/ngp_answers_p33_audit.out.txt
```

Итог аудита после Н-160…Н-162: **410 опор, 488 ссылок-диапазонов (373 уникальные), 47 строк таблицы Н-153: 14 полных пар, 20 частичных, 13 «нет пары»; 32 строки Н-160: 22 пары, 4 частичные, 6 «нет пары», 22 с `fromEvent`; 20 полей действий Н-161; 15 строк нормализации Н-162; 13 проверок enum и 8 веток RuleStep; запрещённых слов 0; расхождений 0**. Первый прогон первой версии нашёл две неверные опоры; обе исправлены. Ручной разбор после аудита исправил вывод ETag: один хэш допускал бы запрещённое возвращение версии после A→B→A. Добавлено различие `FindByPrompt` и `RulePrompt`.

Раунд 2: `record/armed` переведены в частичные пары, а итоги пересчитаны скриптом. Добавлены молчаливый пропуск активного cyclic continuous и его последствие для ложного `RuleFire`, гонка нового макроса в `m_triggers` с `INTERNAL Operation failed`, повторяемость XML по коду, отмена `TryCommit` без коммита и уточнения групповых/доменных целей.

Раунд 3: первый новый аудит нашёл пять неверных опор и ошибку разбора `(+ match)`; они исправлены. Критик добавил точный источник AP детектора, ошибку `fromEvent` у device-условия, несовпадение `volume_id`/`volume`, потери групповых полей и различие фаз `faceAppeared`. Варианты Virtual перенесены из тестового `.rep` на установленный драйвер; у `lotsObjects` отмечена однофазная форма. Действия не объявлены полноценными из-за неподдержанных пяти переменных.

## 12. Источники и ревизии

| Репозиторий | Ветка | Коммит | Рабочее дерево |
|---|---|---|---|
| `../ngp.axxon` | `task/PMD-6407_configurator_backend` | `034b26a545` | чистое, 0 изменений |
| `../consolem` | `main` | `599fce70` | чистое, 0 изменений; совпадает с пином `599fce7` |
| `../server-vms-course` | `main` | `81244832f` | 2034 изменённые/неотслеживаемые записи; использовано только чтение mapping.tsv |
| `configurator-backend` worktree | `kimi/ngp-p33b` | `34f8036` | исходно чистое; меняются только разрешённые заметки и память |

Пин proto — `034b26a545` (`proto/ngp/PIN:1`). Коммит `../ngp.axxon` совпадает с пином. Контракт consolem — 0.47.0 (`C/api/openapi.json:4`). Для кодов детекторов дополнительно прочитан DetectorPack 3.17.2.2 из `/opt/AxxonSoft/DetectorPack`; версия установленного пакета получена через `dpkg-query`. Драйверы — 3.94.571; для вариантов Virtual дополнительно прочитан `DRV/Ipint.Virtual.rep`.
