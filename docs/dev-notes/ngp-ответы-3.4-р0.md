# Ответы исследователя NGP к прототипу 3.4 (волна Р0): аудит, пределы и поведение временных зон (Н-181…Н-184)

Вопросы взяты из раздела «Вопросы исследователю NGP» плана прототипа 3.4 (`docs/plans/3.4-расписания.md:242-250`, волна Р0). Ответы предназначены для ADR-032 (п. 20 и раздел последствий), решений владельца В-155 и В-157, исполнителя расписаний E1 (`internal/schedexec`), компилятора правил C1 (`internal/rulecomp`) и поддельного NGP F1 (`tests/fakengp`). Базовое поведение временных зон доказано ранее в `docs/dev-notes/ngp-ответы-3.4.md` и здесь не повторяется.

**Термины.** Временная зона NGP (зона) — именованный корень `STimezone` с операцией `OP_UNION` в общей конфигурации домена. Лист зоны — объект `STimezone` с операцией `OP_NONE`, привязанный к зоне через пакет связи `SRelation`. Пакет конфигурации — отдельная запись в репозитории конфигурации (`timezones/<хэш>` для зоны или листа, `relations/<хэш>` для связи).

**Сокращения путей:**
- `NBL/` — `../ngp.axxon/BL/NativeBL/`
- `LS/` — `../ngp.axxon/BL/LogicServer/`
- `IS/` — `../ngp.axxon/CIS/InfraServer/`
- `IDL/` — `../ngp.axxon/CIS/InfraServer_IDL/`
- `SEC/` — `../ngp.axxon/CIS/SecurityManager/`
- `P/` — `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/`
- `GH/` — `../ngp.axxon/Primitives/GrpcHelpers/src/`
- `CU/` — `../ngp.axxon/Primitives/ConsulUtils/src/`
- `RC/` — `../ngp.axxon/Vendor/RuntimeConfig/src/`

Скрипт самопроверки: `docs/dev-notes/работа/ngp_answers_34_r0_audit.py` (вывод: `docs/dev-notes/работа/ngp_answers_34_r0_audit.out.txt`).

## 0. Краткий вывод

- **Н-181 — нет.** `ChangeTimeZones` не пишет аудит NGP ни от имени пользователя, ни от имени системной учётки. Сервис `TimeZoneManager` в NativeBL не получает `PAuditController`, а в ядро передаёт только константную строку комментария без сессии и логина.
- **Н-182 — частично (числа размеров доказаны, точные миллисекунды — на стенд).** Предел приёма gRPC в NativeBL по умолчанию равен 4 МиБ (около 35 000 добавляемых листьев в одном `ChangeTimeZonesRequest`). Однако при хранении конфигурации в Consul (`NGP_ENABLE_CONSUL_CONFIG_MANAGER`) весь запрос уходит в один `PUT /v1/txn` без дробления; при 2 операциях на добавляемый или удаляемый лист и стандартном пределе Consul в 64 операции за транзакцию пройдёт не больше ~31 листа. При каждом коммите зоны каждый узел домена полностью перечитывает все зоны и связи через XML-десериализацию (и в `LogicServer`, и в `SecurityManager`), а `CTimezonesSnapshot::Roots()` работает за $O((Z + L) \cdot Z \cdot \log)$. В `CUnionNode::GetIntervals` найден баг: вектор `rhs` не очищается между итерациями цикла.
- **Н-183 — да (порядок и поведение доказаны).** Обработчик применяет 6 списков строго по порядку: `removed_zones` → `removed_intervals` → `modified_zones` → `modified_intervals` → `added_zones` → `added_intervals`. Один существующий `id` в `removed_intervals` и `added_intervals` одного запроса успешно перезаписывает лист (и перевешивает связь при смене родителя) за один `Commit`, но падает с `XDoesNotExist`, если листа раньше не было. `modified_intervals` обновляет только пакет листа без пересоздания связи (вдвое меньше операций в коммите и транзакции Consul), но также требует существования листа и не меняет его родителя.
- **Н-184 — да.** Запуск по `TimeZoneMacroCondition` всегда проходит через `CRootMacroEventFilter::OnMacroEvent`, который проверяет активность зоны режима `time_zone` до сопоставления условий. Обходных путей для режима `time_zone` нет. При точном совпадении границ зоны-старта и зоны-затвора порядок срабатывания двух независимых таймеров `boost::asio` не определён.
- **Попутная находка для В-157 (закрывает вопрос П-С-135 в коде).** В режимах `COMMON` и `TIMEZONE` метод `CRootMacroEventFilter::UpdateDomainLeader` переписывает `cond->Node = leader`, поэтому на `TimeZoneMacroCondition` подписывается и срабатывает только узел-лидер домена. Это объясняет, почему на стенде прошёл ровно один запуск на домен.

## 1. Н-181. Пишет ли NGP аудит `ChangeTimeZones` и от чьего имени

**Вопрос.** Пишет ли NGP аудит `ChangeTimeZones` и от чьего имени (для ADR-032, п. 20).

**Короткий ответ.** Нет. `ChangeTimeZones` не создаёт записей аудита NGP и не передаёт имя вызывающего пользователя в ядро конфигурации.

### Доказательства

1. Фабрика `TimeZoneManager` в NativeBL передаёт в конструктор только логгер, контейнер и `PPermissionChecker`; аудитор `ctx.GetAuditor()` сервис не получает (`NBL/TimeZonesManager.cpp:287`, `NBL/TimeZonesManager.cpp:803-806`).
2. `ChangeTimeZonesHandler` вызывает `ensureHasPermissions(ctx)` (`NBL/TimeZonesManager.cpp:691`). Этот метод извлекает сессию из метаданных gRPC, проверяет право `FEATURE_ACCESS_SETTINGS_SETUP` и уничтожает локальную переменную `session` при выходе (`NBL/TimeZonesManager.cpp:660-665`).
3. Далее обработчик вызывает `tzManager->Apply(change, "Changing TimeZones from Native BL.")` с фиксированной строкой комментария (`NBL/TimeZonesManager.cpp:788`).
4. В ядре `CTimezonesManager::Apply` делегирует вызов `CGlobalManager::DoApply` (`IS/GlobalManager.h:320-331`), который вызывает `m_repo->Commit(cs.Get(), comment)` (`IS/GlobalManager.h:181-201`). Ни имя пользователя, ни сессия в `DoApply` и `Commit` не поступают.
5. В `P/events/Events.proto:226-260` нет значения `EAuditEventType` для правки временных зон (`AE_ZONE_ARMED` и `AE_ZONE_DISARMED` относятся к охране зон камер). Единственное упоминание временной зоны в аудите NativeBL — правка расписания роли в `NBL/SecurityService.cpp:1779`, что относится к `SecurityService`, а не к `TimeZoneManager`.

### Что значит для адаптера и поддельного NGP

- Для ADR-032 (п. 20): фоновая запись временных зон системной учёткой (под `FEATURE_ACCESS_SETTINGS_SETUP`) не оставляет записей от имени системной учётки в журнале аудита NGP. В истории коммитов репозитория конфигурации остаётся только общий комментарий `"Changing TimeZones from Native BL."`.
- В поддельном NGP (F1) обработчик `ChangeTimeZones` проверяет `FEATURE_ACCESS_SETTINGS_SETUP` и не порождает `AuditEvent`.

### Проверить на стенде

- Убедиться при чтении журнала аудита после `ChangeTimeZones`, что записей аудита от правки зон нет (отдельно учесть, что сам вход системной учётки через `AuthenticateEx2` может писать событие входа в аудит).

## 2. Н-182. Предел размера `ChangeTimeZonesRequest` и стоимость пересоздания планировщиков

**Вопрос.** Предел размера `ChangeTimeZonesRequest` (приём gRPC NativeBL) и стоимость пересоздания планировщиков при сотнях зон и тысячах листьев (для ADR-032, Consequences; В-155).

**Короткий ответ.** Частично: по коду предел приёма gRPC — 4 МиБ по умолчанию (~35 000 добавляемых листьев), но при Consul-репозитории фактический барьер намного ниже — один `PUT /v1/txn` без дробления (стандартный предел Consul — 64 операции ≈ 31 добавляемый или удаляемый лист). Пересоздание планировщиков на каждом узле полностью перечитывает и разбирает все $Z + 2L$ XML-пакетов (и в `LogicServer`, и в `SecurityManager`) и содержит квадратичный поиск корней; точное время в миллисекундах на 100–500 зонах и 1000–5000 листьях нужно измерить на стенде.

### Доказательства: предел размера запроса и транзакции

1. **Приём gRPC в NativeBL.** `CGrpcServer` передаёт каналу `GRPC_ARG_MAX_RECEIVE_MESSAGE_LENGTH` из `NRuntimeConfig::CEnvar::GrpcMaxReceiveMessageLength()` (`GH/GrpcServer.cpp:117`). По умолчанию эта функция возвращает `4 * 1024 * 1024` (4 МиБ), переопределяется переменной `NGP_GRPC_MAX_RECEIVE_MESSAGE_LENGTH` (`RC/Envar.cpp:1052`, `RC/Envar.cpp:1067-1071`).
2. **Оценка вместимости 4 МиБ.** По схеме `P/tz/TimeZonesManager.proto:10-29`, `P/tz/TimeZonesManager.proto:89-98` один `NewIntervalEntry` содержит два 36-символьных GUID (`timezone_id` и `value.id`), 8 полей `int32` (`TZStartPoint`) и два `uint32` (`length_seconds`, `period_seconds`) — примерно 115–120 байт в бинарном protobuf. В 4 МиБ помещается около 35 000 добавляемых листьев.
3. **Узкое место в Consul-бэкенде.** При `NGP_ENABLE_CONSUL_CONFIG_MANAGER` `ConfigBackendConsul::Commit` складывает все `request.created`, `request.modified` и `request.removedKeys` одного `ChangeTimeZones` в один вызов `m_store.ExecTransaction(...)` (`IS/ConfigBackendConsul.cpp:130-140`).
4. В `CU/KVStore.cpp:455-513` каждая часть объекта из `setList` становится операцией `"cas"`, каждый ключ из `deleteTreeList` — `"delete-tree"`, а `sendTransaction` отправляет **весь** вектор `operations` одним `PUT /v1/txn` без разбивки на батчи (`CU/KVStore.cpp:516-524`, `CU/KVStore.cpp:564-574`).
5. Один добавляемый лист в `ChangeTimeZones` порождает 2 пакета (`STimezone` + `SRelation`, `NBL/TimeZonesManager.cpp:677-684`), один удаляемый лист — 2 пакета удаления (`timezones/<хэш>` и `relations/<хэш>`, `IS/GlobalManager.h:106-117`), один `modified_intervals` — 1 пакет (`IS/GlobalManager.h:57-59`). Значит, при стандартном пределе сервера HashiCorp Consul в 64 операции на `/v1/txn` один запрос с более чем 31 добавляемым или удаляемым листом (или более чем 64 `modified_intervals`) будет отклонён Consul. (Само число 64 — свойство сервера Consul, в коде NGP оно не задано.)
6. В бэкенде Hg (`IS/ConfigBackendHg.cpp:137-176`) предела числа файлов в коммите нет, но каждый пакет записывается как отдельный файл `repoPath / object.key / main`, затем запускаются `hg->AddRemove()`, `hg->Commit()` и репликация.

### Доказательства: стоимость пересоздания планировщиков

Пусть в домене $Z$ зон и $L$ листьев (всего $Z + L$ пакетов `Zone` и $L$ пакетов `Relation`, итого $Z + 2L$ пакетов).

1. **Запись (`Apply`).** На каждую попытку `CGlobalManager::DoApply` создаёт `CSnapshot`, который вызывает `GetTypedConfig("Zone")` и `GetTypedConfig("Relation")` и десериализует из XML все $Z + 2L$ пакетов (`IS/GlobalManager.h:190`, `IS/GlobalSnapshot.h:397-419`, `IS/GlobalSnapshot.h:421-460`).
2. **Очередь событий `OnEvents`.** `CTimezonesScheduler::OnEvents` реагирует на каждый `SConfigChangedEvent` типа `NT_TIMEZONE` или `NT_RELATION` и отсекает повторы по `m_lastStatusChangeset == changedEvent->Version.Id.in()` (`LS/TimezonesScheduler.cpp:333-357`). В Consul у всех пакетов одной транзакции общий `ModifyIndex`, поэтому вызов `Update` один на транзакцию. В Hg `Version.Id` — ревизия отдельного пакета, поэтому один коммит из $K$ изменённых пакетов может поставить до $K$ вызовов `Update` в `m_strand`.
3. **Полное пересоздание в `CTimezonesScheduler::Update`.** На каждый `Update` узел гасит все $Z$ старых `CTimezoneFlowManager`, читает все зоны заново через `NTimezone::EnumerateTimezones` и создаёт $Z$ новых `CTimezoneFlowManager` с вызовом `Start()` (`LS/TimezonesScheduler.cpp:255-283`, `LS/TimezonesScheduler.cpp:304`).
4. **Двойное чтение и квадратичный поиск корней.** `EnumerateTimezones` открывает `MakeSlice(false)` (снова `CSnapshot::Reset` с XML-разбором всех $Z + 2L$ пакетов на сервере `TimezonesManager`), передаёт все $Z + 2L$ пакетов по CORBA через `slice->Get(GEN_ALL, 0, 0)` (`IDL/Timezone.cpp:793-825`, `IDL/Snapshot.h:25-51`). Затем `CTimezonesSnapshot::Roots()` для каждого из $Z + L$ объектов перебирает все $Z$ списков `m_relations` и ищет `id` в `std::set` (`IDL/Snapshot.h:81-105`) — сложность $O((Z + L) \cdot Z \cdot \log(L/Z))$. При $Z = 500, L = 5000$ это $2{,}75 \times 10^6$ поисков в `std::set` на один `Update`.
5. **Пересчёт часового окна и баг в `CUnionNode::GetIntervals`.** Каждый `CTimezoneFlowManager::Start()` вызывает `NewCycle` → `m_timezone->GetSchedule(scope)` на 1 час вперёд (`LS/TimezonesScheduler.cpp:125-128`) и заводит 1 `boost::asio::deadline_timer` на час плюс `CCycle` с ещё одним таймером, если в этом часе есть границы (`LS/TimezonesScheduler.cpp:148-159`). В `CUnionNode::GetIntervals` (`IDL/Timezone.cpp:531-546`) вектор `rhs` объявлен до цикла и **не очищается** между итерациями (в отличие от `CIntersectionNode`, где `rhs_periods.clear()` есть на `IDL/Timezone.cpp:663`). Каждый лист, пересекающий текущий час, повторно проходит `Unite`/`Merge` на всех оставшихся листьях этой зоны. Для непересекающихся абсолютных листьев расписания в часовое окно обычно попадает $k \in \{0, 1, 2\}$ интервалов, поэтому при малом $k$ рост остаётся линейным по числу листьев зоны; при большом $k$ внутри одного часа стоимость растёт квадратично по $k$.
6. **Попутная нагрузка на `SecurityManager`.** На каждом узле `SecurityManagerImpl` также отслеживает `NT_TIMEZONE` и `NT_RELATION`, при каждом изменении вызывает `m_tzScheme->Update()` (снова `EnumerateTimezones`, `SEC/SecurityManagerImpl.cpp:557`) и сбрасывает кэш доступа `m_tzAccessCache` (`SEC/SecurityManagerImpl.cpp:1189-1215`).

### Что значит для адаптера и поддельного NGP

- Для E1 (`internal/schedexec`) и ADR-032: дробить `ChangeTimeZonesRequest` приходится не из-за 4 МиБ gRPC, а из-за предела транзакции Consul `/v1/txn` (64 операции = не больше 31 добавляемого/удаляемого листа или 64 `modified_intervals`, с запасом, например 20–25 листьев на запрос). При этом каждый отдельный `ChangeTimeZones` запускает `Update` планировщиков на всех узлах, поэтому батчи нельзя мельчить без нужды, а `modified_intervals` вдвое экономичнее пары `removed_intervals` + `added_intervals`.
- Для В-155 (выбор горизонта $N$): при 500 правилах и $N = 7$ суток типичное число листьев $L \approx 3500\text{–}7000$, что даёт заметный объём XML-разбора и `Roots()` на каждый `Update`. Массовое продление горизонта стоит делать с минимумом запросов, но с учётом лимита Consul.
- Для поддельного NGP (F1): достаточно не накладывать искусственный лимит меньше 4 МиБ по умолчанию (или сделать настраиваемый предел операций на транзакцию, если тест проверяет батчинг).

### Проверить на стенде

- **Предел Consul `/v1/txn`:** отправить на стенде один `ChangeTimeZones` с 35 добавляемыми листьями (70 операций) и с 25 добавляемыми листьями (50 операций) — подтвердить точный порог отказа Consul.
- **Время пересоздания планировщиков:** создать на стенде 100 и 500 зон с 1000 и 5000 листьев, выполнить `ChangeTimeZones` и замерить задержку коммита и доставки границы `TimeZoneEvent` на `Node1` и `Node2`.

## 3. Н-183. Одна дельта с удалением и добавлением одного `id`; поведение `modified_intervals`

**Вопрос.** Что делает одна дельта, где лист с одним `id` удаляется и добавляется; поведение `modified_intervals` (для E1).

**Короткий ответ.** Да, поведение полностью определено кодом. Если лист с этим `id` уже существует, пара `removed_intervals` + `added_intervals` с тем же `id` в одном `ChangeTimeZonesRequest` успешно перезаписывает лист (и перевешивает связь на новый `timezone_id`) за один `Commit`; если листа не было — вся дельта падает с `XDoesNotExist`. `modified_intervals` обновляет только пакет существующего листа без изменения связи (вдвое меньше операций), но не переносит лист в другую зону и также падает с `XDoesNotExist`, если листа нет.

### Доказательства: точный порядок 6 списков

`ChangeTimeZonesHandler` формирует один вектор `changeSet` строго в следующем порядке (`NBL/TimeZonesManager.cpp:715-788`):

1. `removed_zones` (`NBL/TimeZonesManager.cpp:716-744`): читает снимок, собирает поддерево потомков, для корня и каждого потомка вызывает `scheduleRemoving` — добавляет `STimezone{Id, STATE_DEAD}` с дедупликацией по множеству `removedIds` (`NBL/TimeZonesManager.cpp:703-713`).
2. `removed_intervals` (`NBL/TimeZonesManager.cpp:747-750`): для каждого `id` вызывает `scheduleRemoving` (`STimezone{Id, STATE_DEAD}`).
3. `modified_zones` (`NBL/TimeZonesManager.cpp:753-756`): `convert(z)` создаёт `STimezone` с `Oper = OP_UNION` и `State = STATE_NONE` (конструктор по умолчанию `SModifiable`, `IS/GlobalConfig.h:156`); вложенные `z.intervals()` игнорируются (`NBL/TimeZonesManager.cpp:129-137`).
4. `modified_intervals` (`NBL/TimeZonesManager.cpp:759-762`): `convert(i)` создаёт `STimezone` с `Oper = OP_NONE`, полями `Basic` (`Start`, `Length`, `Period`) и `State = STATE_NONE` (`NBL/TimeZonesManager.cpp:108-127`).
5. `added_zones` (`NBL/TimeZonesManager.cpp:767-776`): `convert(z)` с `State = STATE_NEW`, затем для каждого вложенного интервала вызывает `addInterval` (`NBL/TimeZonesManager.cpp:667-685`), который проверяет дубликат в множестве `intervalIds` (`NBL/TimeZonesManager.cpp:764`) и кладёт пару `STimezone{STATE_NEW}` + `SRelation{Parent = tz->Id, Child = iv.id, Dead = false}`.
6. `added_intervals` (`NBL/TimeZonesManager.cpp:779-782`): вызывает `addInterval` с тем же множеством `intervalIds`.

### Доказательства: один `id` в `removed_intervals` и `added_intervals`

1. В NativeBL множества `removedIds` (`NBL/TimeZonesManager.cpp:703`) и `intervalIds` (`NBL/TimeZonesManager.cpp:764`) разделены, поэтому один и тот же `id` в `removed_intervals` и `added_intervals` проходит проверку NativeBL без ошибки.
2. `CGlobalManager::DoApply` прогоняет `packs` через `CCheckerTz` в том же порядке (`IS/GlobalManager.h:193`):
   - На `STATE_DEAD` (`IS/GlobalManager.h:53`, `IS/GlobalManager.h:101-119`): `m_snapshot.Remove(obj)` удаляет лист из `m_objects` (`IS/GlobalSnapshot.h:180-184`). Если листа не было — возвращает `false`, и `CChecker` бросает `globC::XDoesNotExist` (`IS/GlobalManager.h:62`), откатывая весь запрос. Если лист был — пакет листа `timezones/<хэш>` и все его связи `relations/<хэш>` удаляются из `m_relations` и попадают в `m_cs.m_removed` с версиями из `m_versionCache`. При этом сам `m_versionCache` не очищается (`IS/GlobalSnapshot.h:111-139`).
   - На `STATE_NEW` (`IS/GlobalManager.h:45-50`): `m_snapshot.Add(obj)` возвращает `true`, так как `id` уже удалён из `m_objects`. `m_cs.Create(name, *obj, m_snapshot.GetVersion(name))` (`IS/ChangeSet.h:32-40`) **удаляет `name` из `m_removed` и `m_changed`** и кладёт пакет в `m_created` с прежней версией из `m_versionCache`.
   - На `SRelation` (`IS/GlobalManager.h:76-89`): `m_snapshot.Add(rel)` добавляет связь обратно; `m_cs.Create(relName, ...)` стирает `relName` из `m_removed` (если родитель тот же) и кладёт в `m_created`. Если `timezone_id` сменился, старая связь остаётся в `m_removed`, новая идёт в `m_created`.
3. `ConfigSnapshot::BuildCommitRequest` проверяет версию `packet.Version.Id` против текущего кэша (`IS/ConfigSnapshot.cpp:386-399`) — версии совпадают, так как `m_versionCache` сохранил исходную версию. Проверка дубликатов ключей между `Created`/`Modified`/`Removed` (`IS/ConfigSnapshot.cpp:425-440`) проходит, потому что `CChangeSet::Create` уже убрал ключ из `m_removed`.
4. Оба бэкенда принимают `request.created` поверх существующего ключа: Hg перезаписывает файл `WriteFileBytes` (`IS/ConfigBackendHg.cpp:159-165`), Consul формирует `cas` с текущим `ModifyIndex` (`IS/ConfigBackendConsul.cpp:60-80`, `IS/ConfigBackendConsul.cpp:134-140`). `ApplyLocalCommit` видит ключ в `m_cache`, обновляет его на месте и помечает как `modified` (`IS/ConfigSnapshot.cpp:480-497`).
5. **Нюанс Hg при идентичном содержимом:** если перезаписанный лист байт-в-байт совпал со старым XML, `hg->ContainsChanges()` вернёт `false`, коммит и событие изменения не произойдут (`IS/ConfigBackendHg.cpp:170-171`).

### Доказательства: поведение `modified_intervals` и конфликтующие комбинации

1. `modified_intervals` передаёт `STimezone` с `Oper = OP_NONE` и `State = STATE_NONE` (`NBL/TimeZonesManager.cpp:108-127`, `NBL/TimeZonesManager.cpp:759-762`).
2. `CCheckerTz::ExtraControl` проверяет диапазоны полей `Start` и запрещает изменять узел с детьми в лист (`HowManyChildren(tz) > 0` → `XContainsNestedZones`, `IS/GlobalManager.h:260-270`).
3. `m_snapshot.Modify(obj)` заменяет объект по `Id` в `m_objects` (`IS/GlobalSnapshot.h:171-178`); если `Id` нет — `CChecker` бросает `globC::XDoesNotExist` (`IS/GlobalManager.h:57-62`).
4. `m_cs.Modify(name, *obj, version)` кладёт в `SChangeSet` только 1 пакет листа `timezones/<хэш>` (`IS/ChangeSet.h:43-51`); пакет связи `relations/<хэш>` не читается и не перезаписывается.
5. **Конфликтующие комбинации для одного `id` в одном запросе:**
   - `removed_intervals` + `modified_intervals` → `XDoesNotExist` (удаление идёт раньше и убирает лист до `Modify`).
   - `modified_intervals` + `added_intervals` → `XTheIdIsNotUnique` (`Modify` оставляет лист в `m_objects`, и `Add` падает на `IS/GlobalManager.h:47-48`).
   - Один `id` дважды в `added_zones`/`added_intervals` → `INVALID_ARGUMENT` ещё в NativeBL (`NBL/TimeZonesManager.cpp:672-674`).
   - Несуществующий `id` в `removed_intervals` → `XDoesNotExist` (`IS/GlobalManager.h:53`, `IS/GlobalManager.h:62`).

### Что значит для адаптера и поддельного NGP

- Для E1 (`internal/schedexec`): при обновлении существующих листьев с детерминированными `id` внутри той же зоны предпочтительнее использовать `modified_intervals` — это вдвое сокращает число операций в транзакции Consul и не трогает пакеты связей. Если лист отсутствует в текущем снимке зоны, его нужно класть в `added_intervals`, а лишние — в `removed_intervals`. Пара `removed_intervals` + `added_intervals` с одним `id` допустима только для заведомо существующего листа (и нужна лишь при переносе листа в другую зону).
- Для F1 (`tests/fakengp`): воспроизвести точный порядок 6 списков (`removed_zones` → `removed_intervals` → `modified_zones` → `modified_intervals` → `added_zones` → `added_intervals`), отказ при удалении/правке несуществующего `id`, отказ при добавлении уже существующего `id` (если он не был удалён раньше в том же запросе) и отказ `INVALID_ARGUMENT` при дубликате `id` среди добавляемых листьев.

### Проверить на стенде

- Подтвердить на стенде с Consul, что в одном `ChangeTimeZones`: (а) `modified_intervals` меняет существующий лист без потери связи с зоной; (б) `removed_intervals` + `added_intervals` с одним существующим `id` завершается успешно; (в) `removed_intervals` несуществующего `id` возвращает ошибку.

## 4. Н-184. Проходит ли `TimeZoneMacroCondition` через затвор режима `time_zone` того же макроса

**Вопрос.** Проходит ли запуск по `TimeZoneMacroCondition` через корневой фильтр режима `time_zone` того же макроса (затвор для старта по расписанию) (для C1, В-157).

**Короткий ответ.** Да. Событие границы `TimeZoneMacroCondition` всегда проходит через `CRootMacroEventFilter::OnMacroEvent`, который проверяет активность зоны режима `time_zone` до сопоставления условий. Кроме того, для режимов `COMMON` и `TIMEZONE` фильтр переписывает узел условия на лидера домена, поэтому запуск по расписанию идёт только на одном узле.

### Доказательства

1. **Единственный путь запуска для режима `time_zone`.** `CMacroTrigger::Make` вызывает `CheckSubscribtion()` и `CheckForcedLaunch()` (`LS/MacrosManager.cpp:17-24`). `CheckSubscribtion()` создаёт `CRootMacroEventFilter::Make(..., m_macro->Mode, conditions, ...)` (`LS/MacrosManager.cpp:36-47`). `CheckForcedLaunch()` срабатывает только для режимов `SMacroMode::AUTORULE` и `SMacroMode::CONTINUOUS` (`LS/MacrosManager.cpp:72-97`), поэтому для `SMacroMode::TIMEZONE` обходного старта мимо корневого фильтра нет.
2. **Тип и локальность события границы.** `CTimezoneFlowManager::MakeEvent` ставит `result.Node = NgpNodeName()` (`LS/TimezonesScheduler.cpp:172`). `CMacroEventAdapter` для `NVRBL::TimezonesEvent` выставляет `m_type = ORM::MIT_TimezoneEvent` (не `MIT_Keepalive`) и `m_isLocal = (evt.Node.in() == GetNgpNodeName())` (`LS/MacroEventAdapter.cpp:76-86`).
3. **Проверка затвора до сопоставления условий.** `CRootMacroEventFilter::OnMacroEvent` (`LS/MacroEventFilter.cpp:387-422`) проверяет `evt->IsLocal() && m_mode->Enable` (`:391`), затем `evt->GetType() != ORM::MIT_Keepalive` (`:394`). Для `SMacroMode::TIMEZONE` (и `AUTORULE`) он берёт `scheduler = m_helper->GetTimezonesScheduler()` и при непустом `pMode->Timezone` вызывает `!scheduler->IsActiveTimezone(pMode->Timezone)` (`LS/MacroEventFilter.cpp:396-403`). Если зона-затвор неактивна, метод выходит через `return` **до** вызова `CMacroEventFilter::ProcessMacroEvent(evt)` (`LS/MacroEventFilter.cpp:420`), который проверяет `STimezoneMacroCondition`.
4. **Ограничение одним узлом-лидером (объяснение П-С-135).** `CRootMacroEventFilter::Reset()` вызывает `UpdateDomainLeader()` (`LS/MacroEventFilter.cpp:508-515`). Для `SMacroMode::TIMEZONE` и `SMacroMode::COMMON` функция `updateTimezone` заменяет `c->Node = leader` у каждого `MIT_TimezoneEvent` (и корневого, и внутри `MIT_GroupCondition`) (`LS/MacroEventFilter.cpp:444-475`). Затем `CMacroEventFilter::Reset()` передаёт `cond.Node` в виртуальный `CRootMacroEventFilter::Subscribe`, который фиксирует `onlyLocal = true` (`LS/MacroEventFilter.cpp:146-151`, `LS/MacroEventFilter.cpp:491-494`). В `CMacroEventFilter::Subscribe` подписка на `EventChannel.0/EventSupplier` создаётся только при `!onlyLocal || source == s_localNode` (`LS/MacroEventFilter.cpp:40-44`). При смене лидера `OnDomainLeaderChanged` пересоздаёт подписки (`LS/MacroEventFilter.cpp:424-428`). В итоге макрос с `TimeZoneMacroCondition` в режиме `TIMEZONE` или `COMMON` подписывается и запускается только на текущем лидере домена.
5. **Гонка при совпадении границ (К-51).** `IsActiveTimezone` читает `m_lastBoundary == Beginning` у `CTimezoneFlowManager` зоны-затвора (`LS/TimezonesScheduler.cpp:233-242`). Зона-старт и зона-затвор используют независимые `CTimezoneFlowManager` и независимые таймеры `boost::asio` (`LS/TimezonesScheduler.cpp:26`, `LS/TimezonesScheduler.cpp:150-156`). Если граница зоны-старта и граница зоны-затвора приходятся на одну секунду, порядок их срабатывания не гарантирован: событие старта может пройти проверку до обновления `m_lastBoundary` у затвора.

### Что значит для адаптера и поддельного NGP

- Для C1 (`internal/rulecomp`) и решения В-157: правило со стартом по расписанию (`ruleStarts: schedule`) можно компилировать в макрос с `TimeZoneMacroCondition` и зоной-затвором в `mode.time_zone` — затвор блокирует запуск вне разрешённого времени, а сам запуск идёт на одном узле-лидере домена. Ограничение К-51 (совпадение границы старта и границы затвора до секунды) подтверждено кодом.
- Для поддельного NGP (F1): если подделка исполняет макросы по границам зон, проверять активность `mode.time_zone` до запуска по `TimeZoneMacroCondition` и не дублировать запуск по узлам.

### Проверить на стенде

- Повесить на один макрос `TimeZoneMacroCondition` (зона старта) и `mode.time_zone` (зона-затвор): убедиться, что при неактивном затворе запуск не происходит, а при активном — происходит ровно один раз на лидере домена.

## 5. Итог для планировщика

| Вопрос | Ответ | RPC / механизм NGP | Что воспроизвести в поддельном NGP (F1) |
|---|---|---|---|
| Н-181 | Нет | `TimeZoneManager.ChangeTimeZones` | Не писать `AuditEvent` при `ChangeTimeZones`; проверять только `FEATURE_ACCESS_SETTINGS_SETUP` |
| Н-182 | Частично (предел gRPC 4 МиБ, у Consul 1 `PUT /v1/txn` без дробления; миллисекунды — на стенд) | `TimeZoneManager.ChangeTimeZones`, `CTimezonesScheduler`, `ConfigBackendConsul` | Не ограничивать `ChangeTimeZonesRequest` меньше 4 МиБ по умолчанию; при необходимости тестирования батчинга E1 — опциональный лимит числа операций |
| Н-183 | Да (порядок 6 списков и поведение `modified_intervals` доказаны) | `TimeZoneManager.ChangeTimeZones`, `CCheckerTz`, `CChangeSet` | Строгий порядок `removed_zones` → `removed_intervals` → `modified_zones` → `modified_intervals` → `added_zones` → `added_intervals`; `removed` + `added` того же существующего `id` перезаписывает лист; `removed`/`modified` несуществующего `id` — ошибка; дубликат `id` среди добавляемых — `INVALID_ARGUMENT` |
| Н-184 | Да (затвор работает; запуск только на лидере) | `CRootMacroEventFilter`, `TimeZoneMacroCondition`, `mode.time_zone` | Проверять активность `mode.time_zone` перед запуском по `TimeZoneMacroCondition`; не дублировать запуск на втором узле |

**Что поправить в плане `docs/plans/3.4-расписания.md` и ADR-032:**
1. В ADR-032 (п. 20) зафиксировать по Н-181, что `ChangeTimeZones` не пишет аудит NGP — использование системной учётки не засоряет аудит.
2. В ADR-032 (Consequences) и карточке E1 учесть по Н-182/Н-183: (а) батчинг `ChangeTimeZonesRequest` под предел транзакции Consul `/v1/txn` (~20–25 добавляемых/удаляемых листьев или ~50 `modified_intervals` на запрос), (б) предпочтение `modified_intervals` для обновления существующих листьев той же зоны (вдвое меньше операций).
3. В В-157 учесть по Н-184, что оба условия варианта «а» в коде выполнены: затвор `mode.time_zone` фильтрует `TimeZoneMacroCondition`, а `UpdateDomainLeader` обеспечивает один запуск на домен (объясняя П-С-135); остаётся подтвердить связку затвор + старт на стенде.

## 6. Открытые вопросы

- **П-1 (для E1 / ADR-032, решает владелец / архитектор):** Какой размер батча `ChangeTimeZones` выбрать по умолчанию для совместимости с Consul `/v1/txn` (например, ≤ 25 добавляемых/удаляемых листьев или ≤ 50 операций на запрос) и нужно ли проверять точный порог 64 операций на стенде?
- **П-2 (для E1, решает разработчик E1):** Использовать ли для обновления существующих листьев той же зоны `modified_intervals` (вдвое меньше операций в транзакции и коммите) вместо `removed_intervals` + `added_intervals`? По Н-183 оба варианта работают на существующем листе, но `modified_intervals` экономичнее.
- **П-3 (для В-157, решает владелец):** Закрывает ли объяснение `UpdateDomainLeader` (`LS/MacroEventFilter.cpp:444-475`) вопрос П-С-135 достаточно, чтобы объявить `ruleStarts: schedule` после пробы связки затвор + старт на стенде?

## 7. Самопроверка

- Команда: `python3 docs/dev-notes/работа/ngp_answers_34_r0_audit.py > docs/dev-notes/работа/ngp_answers_34_r0_audit.out.txt` (код возврата 0).
- Итог скрипта: опор **74**, расхождений **0**; ссылок **97**, расхождений **0**.
- Критик: проверено отсутствие ссылок в разделе 0, разделено доказанное в коде NGP (отсутствие дробления `operations` в `sendTransaction`) и внешнее ограничение сервера Consul (64 операции на `/v1/txn`), убран канцелярит («данным» → «этим»).

## 8. Источники и ревизии

| Репозиторий | Ветка | Коммит | Рабочее дерево |
|---|---|---|---|
| `../ngp.axxon` | `task/PMD-6407_configurator_backend` | `034b26a545` | чистое (0) |
| `../consolem` | `(detached)` | `07362540` | чистое (0) |
| `../server-vms-course` | `main` | `81244832f` | не используется |
| `configurator-backend` (`.`) | `main` | `b7fac51` | 2 изменённых файла (параллельная задача S1) |

Пин proto `proto/ngp/PIN` — `commit=034b26a545`, совпадает с текущим коммитом `../ngp.axxon`.
