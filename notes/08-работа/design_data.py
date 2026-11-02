from project_data import PROTO, SRC, OPENAPI, BACKEND

OBSTACLES = [
    {
        "id": "П-01",
        "title": "Составные записи и строгая проверка версии",
        "place": "Все записывающие операции hardware и storage; прежде всего patchDevice, updateDevices, patchArchive, patchVolume, patchServer, setFolderDevices. Схемы Device#/version, Archive#/version, Volume#/version, Server#/version, Folder#/version; заголовки If-Match и ETag.",
        "requirement": "Версия меняется при изменении любой видимой части, не возвращается после возврата содержимого и не зависит от наблюдаемого состояния. If-Match защищает всю составную запись; 412 возвращает current (`/home/roman/Work/consolem/api/BACKEND.md:105`).",
        "capability": "UnitDescriptor имеет config_etag, а ChangeConfigRequest не принимает ожидаемую версию (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:27`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`). Реализация распределяет пакет по узлам и затем выполняет Commit (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ConfigurationService.cpp:176`, `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2542`).",
        "problem": "Предварительное чтение и сравнение config_etag оставляет гонку до Commit. Хэш содержимого повторяется после возврата значения, а склейка только текущих частей теряет удалённые и вновь созданные части.",
        "consequence": "Два администратора могут молча затереть изменения друг друга. Возврат прежнего ETag принял бы устаревший черновик за актуальный.",
        "solution": "Добавить CAS в ChangeConfig и сравнивать все uid видимых частей в одной транзакции владельца. Внешнюю версию формировать из монотонных config_etag и версий остальных источников. Для объектов без revision вести журнал назначения версий: новая семантическая проекция и каждое новое изменение получают новое значение даже при возврате содержимого. Наблюдаемые online/fault/telemetry в версию не включать.",
        "openapi": "Не требуется. Контракт уже задаёт нужную модель.",
        "native": "ChangeConfigRequest.expected_config_etags: повторённые пары uid/config_etag. Проверка происходит в NativeBL до Commit и охватывает changed, removed и существующие части added. Ошибка — FAILED_PRECONDITION; бакенд перечитывает current и возвращает 412.",
        "compromise": "Не принят. Предварительная проверка без CAS не объявляется полной проекцией.",
        "compatibility": "Новое необязательное поле proto не меняет старых клиентов. OpenAPI и WebUI не меняются. Другие клиенты NativeBL могут постепенно переходить на CAS.",
        "verification": "Два клиента читают одну запись и меняют разные её части. Второй получает 412 и current, первая запись не содержит смеси значений. Серия A→B→A даёт три разные версии. Колебания online не меняют ETag.",
        "confidence": "Подтверждено отсутствие CAS; предложенная доработка закрывает его. Атомарность распределённого Commit нескольких узлов нужно подтвердить отдельным тестом, потому что fanout объединяет ответы (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ConfigurationService.cpp:223`).",
    },
    {
        "id": "П-02",
        "title": "Длительные операции, повторы и откат",
        "place": "listOperations, createOperation, getOperation, pauseOperation, resumeOperation, cancelOperation, retryFailedOperation, revertOperation, redoOperation; createDevices, updateDevices, deleteObjects, assignServers, updateRules, syncCatalog, formatVolume. Схемы Operation*, Devices*Request/Result, ObjectsDelete*, Assign*, RulesUpdate*.",
        "requirement": "Ключ повторяется 10 минут с прежним ответом и без новой записи. Операция исполняет шаги по одному, хранит исходы и восстанавливается после перезапуска (`/home/roman/Work/consolem/api/BACKEND.md:114`, `/home/roman/Work/consolem/api/BACKEND.md:119`).",
        "capability": "ChangeConfig принимает пакет и возвращает failed/failed_reason, но не idempotencyKey (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:211`). W2C хранит repeats/undo в собственных таблицах (`/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.4-backend.norms.md:174`, `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.4-backend.norms.md:430`).",
        "problem": "Один RPC не даёт общей модели шагов, блокировок, памяти повторов, отмены и отката. Повтор после потери ответа может создать дубликат.",
        "consequence": "Двойной клик или повтор после сетевой ошибки создаёт объект дважды. Перезапуск теряет операцию и делает откат небезопасным.",
        "solution": "Бакенд владеет только техническим журналом операций: ключ, хэш тела, состояние started/done, итог каждого шага, корни блокировок, before/after без секретов. Запись итога шага и вызов связываются уникальным step_key. Повтор сначала читает журнал и продолжает только незавершённые шаги. Revert/redo создают новые операции и проверяют значения before/after, а не затирают чужие правки.",
        "openapi": "Не требуется. Память повторов в продукте должна быть не короче 10 минут; для восстановления длительных операций журнал сохраняется дольше.",
        "native": "Дополнительного поля идемпотентности не требуется: гарантия внешнего ключа принадлежит бакенду и не подменяет предметную транзакцию. CAS из П-01 обязателен.",
        "compromise": "Секреты не хранятся в журнале. Шаг, которому нужен новый секрет, требует повторного ввода; это осознанное ограничение безопасности, а не скрытая потеря.",
        "compatibility": "Внешний контракт не меняется. W2C повторяет ту же модель. Клиенты NativeBL не видят технический журнал.",
        "verification": "Повтор в начале, середине и после завершения возвращает тот же ответ без второго RPC. Перезапуск продолжает шаги. BUSY блокирует корни. Revert не трогает изменённое другим полем и соблюдает стопку; redo идёт в обратном порядке.",
        "confidence": "Предложено по подтверждённой модели W2C. Отсутствие общей операции в NativeBL подтверждено прочтением ChangeConfigRequest.",
    },
    {
        "id": "П-03",
        "title": "SSE, досылка и большие перечни",
        "place": "stream, putStreamWatch, listDevices, listJournal, getTreeChildren, getTreePaths, listOperations, listRuleFires, listAccessHistory. Схемы StreamMessage, StreamWatch, DeviceRow, TreeNode, TreePath, JournalEvent.",
        "requirement": "SSE начинается со stream.hello, несёт id/data, досылает Last-Event-ID по порядку или отправляет stream.reset. Watch ограничивает устройства и их детей (`/home/roman/Work/consolem/api/BACKEND.md:168`, `/home/roman/Work/consolem/api/BACKEND.md:176`). Курсоры непрозрачны и стабильны (`/home/roman/Work/consolem/api/BACKEND.md:169`).",
        "capability": "DomainNotifier поддерживает подписку и обновление фильтров (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Notification.proto:124`, `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DomainNotificationService.cpp:408`). DomainService поддерживает page_token, а fanout EventHistory предупреждает об ограничениях offsets (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/EventHistory.proto:493`).",
        "problem": "DomainNotifier не хранит внешнюю историю Last-Event-ID и не создаёт сообщения operation/discovery/tree/prompt. Распределённые списки не дают единого курсора.",
        "consequence": "Переподключение теряет или дублирует события. Страницы повторяются или пропадают при fanout.",
        "solution": "Бакенд назначает монотонные SSE id и хранит ограниченный журнал сообщений с исходными at. При утере истории честно отправляет stream.reset. Watch переводится в фильтры DomainNotifier и реестр потока. Курсоры страниц содержат native page tokens или ключ (time,event id) и подпись фильтра; устаревший/чужой курсор — INVALID_CURSOR.",
        "openapi": "Не требуется.",
        "native": "Нет. История и внешние типы сообщений относятся к бакенду. Не выдавать heartbeat за изменение конфигурации.",
        "compromise": "После потери журнала допускается только stream.reset с перечитыванием кэша, а не выдуманная досылка. Это предусмотренный контрактом исход.",
        "compatibility": "WebUI продолжает использовать EventSource. Старые клиенты NativeBL не затрагиваются.",
        "verification": "Обрыв между производными сообщениями, повторное подключение, смена экземпляра и потеря буфера. Проверить hello, watch, tree.changed, prompt.*, operation.*, discovery.*, reset и дедупликацию.",
        "confidence": "Механизм подписки подтверждён; журнал и преобразования предложены.",
    },
    {
        "id": "П-04",
        "title": "Личность, права и секреты",
        "place": "Все операции; особенно applyAccess, getAccess, createDevices, updateDevices, createArchive, patchVolume, listStreamAccounts. Схемы AccessUserWrite#/password, Device#/password, Volume#/secret, Problem.",
        "requirement": "Невидимый объект ведёт себя как 404; операции не повышают права; секреты только записываются и не попадают в ответы, diff, журналы и откаты (`/home/roman/Work/consolem/api/BACKEND.md:209`, `/home/roman/Work/consolem/api/BACKEND.md:215`).",
        "capability": "NativeBL проверяет auth_token и предметные права (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:100`). SecretPropertyAttribute прямо говорит, что возвращаемое значение не является настоящим (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/PropertyAttribute.proto:58`). BatchGetMacros скрывает недоступный macro как not_found (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/LogicService.cpp:585`).",
        "problem": "Системный JWT имеет неограниченные права, а маска секрета может попасть в diff как будто это значение. Раздельные RPC прав усложняют атомарность.",
        "consequence": "Утечка секрета или повышение привилегий делает единый контракт небезопасным даже при правильных полях.",
        "solution": "На каждый RPC передавать JWT того же пользователя, client type и origin. Системный токен использовать только для разрешённых служебных вызовов, не для предметных. Секреты пропускать только в write-канале, хранить отдельно от плана и удалять из логов. Невидимые записи исключать из списков и возвращать 404 при прямом доступе.",
        "openapi": "Не требуется.",
        "native": "Изменения не нужны для передачи личности и масок. Атомарный ApplyConfig рассматривается в П-10.",
        "compromise": "Признак hasPassword/hasSecret вычисляется только по факту наличия, без чтения секрета. Если источник не даёт признака, поле отсутствует, а не принимается равным false.",
        "compatibility": "Ограничения только усиливаются. WebUI и W2C используют те же правила.",
        "verification": "Пользователь без прав получает 403/404 по контракту. Подписанная медиа-ссылка и системный JWT не проходят как пользовательская сессия. Пароли отсутствуют в ответах, SSE, журналах, before/after и дампах.",
        "confidence": "Правила NativeBL подтверждены кодом; состав фильтрации секретов предложен.",
    },
    {
        "id": "П-05",
        "title": "Домены, серверы и ретрансляторы",
        "place": "createDomain, patchDomain, deleteDomain, createServer, probeServers, assignServers, patchServer, listRelays, getRelay. Схемы DomainCreate/Patch, ServerCreate, ProbeRequest/Result, AssignRequest/Result, Relay/RelayMember.",
        "requirement": "Смена бакенда сохраняет идентификаторы, перенос содержимого, fingerprint, allocated и топологию (`/home/roman/Work/consolem/api/BACKEND.md:180`, `/home/roman/Work/consolem/api/BACKEND.md:188`).",
        "capability": "DomainManager умеет ProclaimDomain, AddNode, DropNode и EnumerateNodes (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:9`). Proto не предоставляет PatchDomain/DeleteDomain, ProbeNodes или список ретрансляторов; область поиска — все 122 proto каталога `axxonsoft/bl`.",
        "problem": "Операции жизненного цикла и топология шире существующих RPC. Нельзя заменить их синтетическими записями в бакенде.",
        "consequence": "Удаление домена или приём сервера мог бы потерять конфигурацию, а выдуманная топология — показать неверные связи.",
        "solution": "Сохранить ProclaimDomain/AddNode/DropNode. Добавить ConfigureDomain/DeleteDomain с CAS и каскадом moveTo, NodeProvisioningService.Probe с fingerprint, TopologyService.ListRelays/GetRelay. Владелец подтверждает допустимость создания и удаления доменов и регистрации серверов из конфигуратора.",
        "openapi": "Не требуется.",
        "native": "Минимальные новые RPC DomainManager, NodeProvisioningService и TopologyService; AddNode/DropNode получают expected fingerprint/domain_etag.",
        "compromise": "Открытые вопросы Q-01 и Q-02. Пока владелец не подтвердил жизненный цикл, нельзя объявлять полную поддержку этих операций.",
        "compatibility": "Старые RPC сохраняются. Новые операции добавляются без изменения существующих клиентов.",
        "verification": "Создание/переименование/удаление с moveTo, последний домен, неверный fingerprint, повтор assign, чтение relays и 404 неизвестного имени.",
        "confidence": "Существующие возможности подтверждены. Отсутствие проекций — по полному инвентарю proto; жизненный цикл требует решения владельца.",
    },
    {
        "id": "П-06",
        "title": "Устройства, live и PTZ",
        "place": "createDevices, updateDevices, patchDevice, deleteDevice, createStream, patchStream, deleteStream, startLive, putPreset, deletePreset, putPtz, deletePtz, runDeviceOperation, putRecordingTarget. Схемы Device, DeviceCreate/Patch, DeviceStream, LiveResult, PresetWrite, PtzMove, RecordingTargetRequest.",
        "requirement": "Запись читается с тем же типом, ссылками и отличием null от отсутствия. Live выдаёт временный WHEP URL, PTZ — аренду, пресет различает позицию и подпись (`/home/roman/Work/consolem/api/BACKEND.md:144`, `/home/roman/Work/consolem/api/BACKEND.md:155`, `/home/roman/Work/consolem/api/BACKEND.md:156`).",
        "capability": "ChangeConfig создаёт и меняет Unit, DomainService даёт предметные проекции. TelemetryService различает SetPreset/ConfigurePreset и сессии (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/ptz/Telemetry.proto:155`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/ptz/Telemetry.proto:404`). AcfaService.PerformAction принимает uid/action (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/acfa/AcfaService.proto:337`). MediaService предоставляет медиапоток (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/media/MediaService.proto:171`).",
        "problem": "Составная Device шире одного Unit и требует CAS. MediaService не выдаёт WHEP URL/token. Остальные действия имеют прямые RPC, но их исход нельзя выводить из названия.",
        "consequence": "Потеря дочерних ссылок, фальшивый live URL или незавершённая аренда нарушат одинаковое поведение WebUI.",
        "solution": "CRUD выполнять через Unit с CAS и повторным чтением DomainService. WHEP-шлюз разместить в бакенде и хранить только медиасессию. PTZ использовать Acquire/KeepAlive/Release, пресеты — SetPreset2/ConfigurePreset, команды — AcfaService.PerformAction. Проверять фактический результат каждого RPC.",
        "openapi": "Не требуется.",
        "native": "Только CAS ChangeConfig и условное размещение записи. Новых RPC live/PTZ/ACFA не нужно.",
        "compromise": "WHEP-шлюз — новое состояние бакенда, а не изменение NativeBL. Токен выдаётся один раз и не журналируется.",
        "compatibility": "WebUI получает привычный LiveResult и PtzLease. Другие клиенты NativeBL не меняются.",
        "verification": "Round-trip всех типов и потоков, live до expiresAt, повтор продления, удаление пресета, отказ устройства, отмена медиапотока при разрыве.",
        "confidence": "RPC и поведение прав подтверждены. Проекции полей Unit требуют предметных тестов каждого драйвера.",
    },
    {
        "id": "П-07",
        "title": "Хранилища, тома, обход и скан",
        "place": "createArchive, patchArchive, deleteArchive, createVolume, patchVolume, deleteVolume, formatVolume, listArchiveWatches, createArchiveWatch, patchArchiveWatch, deleteArchiveWatch, listArchiveScans, createArchiveScan, deleteArchiveScan. Схемы Archive*, Volume*, ArchiveWatch*, ArchiveScan*.",
        "requirement": "Создание и удаление сохраняет ссылки, shrink требует подтверждения, format возвращает 202 и фактическое состояние, watch живёт постоянно, scan завершается с честным result (`/home/roman/Work/consolem/api/BACKEND.md:146`, `/home/roman/Work/consolem/api/BACKEND.md:152`, `/home/roman/Work/consolem/api/BACKEND.md:154`).",
        "capability": "ArchiveService предоставляет Resize, FormatVolumes и GetVolumesState (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:308`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:395`). VMDAService выполняет конечный typed query и Cleanup (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/VMDA.proto:66`). QueryDescription перечисляет поддерживаемые варианты (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/Query.proto:190`).",
        "problem": "Resize не принимает ожидаемый размер. VMDA не хранит постоянный watch, а набор query не покрывает все внешние detectorKind/params/alarms/labels.",
        "consequence": "Гонка размеров стирает данные, выдуманный watch останавливается после первого запроса, неподдерживаемый скан выдаёт нулевой результат за полный.",
        "solution": "Добавить expected_old_size в Resize и CAS конфигурации. Format отслеживать через операцию и VolumeState. Для watch создать отдельный ArchiveWatchService. Для сканов использовать ExecuteQueryTyped и расширить QueryDescription только необходимыми полями; result строить из реального ответа, а Cleanup отменяет выполнение.",
        "openapi": "Не требуется.",
        "native": "Resize.expected_old_size; новый ArchiveWatchService; дополнительные критерии QueryDescription с сохранением старых oneof.",
        "compromise": "Виды, которые VMDA не умеет исполнять после расширения, не объявляются в reference.detectorKinds. Это не отменяет обязательство реализовать общий набор перед полным переходом.",
        "compatibility": "Старые поля и запросы VMDA не меняются. Существующие клиенты Format/Resize видят новое поведение только при передаче ожидаемого размера.",
        "verification": "Гонка shrink, повтор format после потери ответа, watch после перезапуска, scan каждого объявленного вида, отмена и частичный результат без имитации чисел.",
        "confidence": "Существующие RPC и ограничения подтверждены. Доработки runtime предложены.",
    },
    {
        "id": "П-08",
        "title": "Правила, запуски и ответы операторов",
        "place": "createRule, putRule, updateRules, reorderRules, testRule, runRule, retryRuleFire, listRuleFires, listRuleVersions, listRulePrompts, answerRulePrompt, deleteObjects. Схемы Rule*, RuleFire, RuleVersion, RulePrompt*. ",
        "requirement": "Правило хранит типизированные события, условия и дерево шагов; история создаёт новую версию; запуск имеет трассу; повтор идёт только failed шагам; ответ оператора продолжает ожидание (`/home/roman/Work/consolem/api/BACKEND.md:159`, `/home/roman/Work/consolem/api/BACKEND.md:192`, `/home/roman/Work/consolem/api/BACKEND.md:198`).",
        "capability": "MacroConfig содержит типизированные условия и правила (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:801`). ChangeMacros меняет конфигурацию, LaunchMacro запускает её (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/LogicService.cpp:1363`, `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/LogicService.cpp:1437`). EventHistory читает MacroEvent (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:1207`).",
        "problem": "Нет CAS, истории версий и mute/order в контракте. LaunchMacro не принимает draft, не повторяет failed шаги и не управляет prompt. MacroConfig не хранит runtime вопросов.",
        "consequence": "Нельзя честно реализовать test/retry/prompt через простой повтор LaunchMacro: действия выполнились бы дважды или не в том порядке.",
        "solution": "Конфигурацию преобразовывать в MacroConfig, включая logOnly, mute и order, чтобы исполнитель видел те же значения. Историю версий и внешние связи операций хранить в бакенде. Добавить TestMacro с изоляцией, RetryMacro по fireId, ListMacroPrompts/AnswerMacroPrompt и GetScenarioStatus. Ручной запуск связывать client_id с MacroEvent. Все записи — с CAS.",
        "openapi": "Не требуется.",
        "native": "MacroConfig.config_etag, log_only, log_only_since, mute, order и expected_macro_versions в ChangeMacros; новые runtime RPC и сообщения. Старый LaunchMacro остаётся для runRule.",
        "compromise": "Если исполнитель не может подтвердить тестовую изоляцию, testRule не выдаётся за read-only проверку: требуется доработка, а не запуск настоящих действий.",
        "compatibility": "MacroConfig расширяется необязательным полем. Новые RPC не меняют старое поведение LaunchMacro.",
        "verification": "Round-trip всех ветвей, undo/restore, тест без побочных действий, повтор только failed, первый ответ, expired/stopped, logOnly без prompt, восстановление запуска после перезапуска.",
        "confidence": "Структура MacroConfig и ограничения RPC подтверждены. Новые runtime контракты предложены; детали трассы проверяются на событиях реального исполнителя.",
    },
    {
        "id": "П-09",
        "title": "Расписания, особые дни, режимы и окна",
        "place": "listSchedules, getSchedule, createSchedule, putSchedule, deleteSchedule, все операции day-groups, getModes, putModes, getModeCurrent, setModeCurrent, все операции maintenance-windows. Схемы Schedule, ScheduleWrite, DayGroup*, ObjectMode, Modes*, ModeCurrent*, MaintenanceWindow*.",
        "requirement": "Сервер вычисляет расписания в timezone системы, каскады сохраняют ссылки, режимы имеют одну версию снимка, окно создаётся с owner-расписанием (`/home/roman/Work/consolem/api/BACKEND.md:162`, `/home/roman/Work/consolem/api/BACKEND.md:165`).",
        "capability": "TimeZoneManager хранит TimeZone и TZInterval (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:10`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:161`). Моделей DayGroup, ObjectMode и MaintenanceWindow в полном инвентаре proto нет.",
        "problem": "TimeZone не содержит astro/overrides и не покрывает все каскады и библиотеку. GenericSettings мог бы хранить JSON, но сделал бы бакенд вторым владельцем предметной конфигурации и не вычислял бы режим.",
        "consequence": "Удаление ссылок, потеря солнечного расписания или расчёт режима на клиенте привело бы к разным решениям W2C и NGP в один момент.",
        "solution": "TimeZone сохранить для Schedule и дополнить astro/overrides. Добавить AutomationLibraryService с DayGroup, ObjectMode, MaintenanceWindow, GetModeCurrent/SetModeCurrent и CAS. Вычисление выполняет сервер. Каскады исполняет владелец или сага с явным исходом каждого шага.",
        "openapi": "Не требуется.",
        "native": "TimeZone.config_etag, astro, overrides и expected_timezone_versions; новый AutomationLibrary.proto со всеми типами и RPC.",
        "compromise": "Не хранить эти основные данные в GenericSettings ради меньшего диффа: это был бы второй владелец и отдельный вычислитель.",
        "compatibility": "TimeZone и новые модели добавляются без изменения MacroConfig и существующих клиентов.",
        "verification": "Все виды week/cycle/dates/astro/overrides, удаление schedule/dayGroup/mode/window, ручной режим до срока, смена тестового времени без изменения version.",
        "confidence": "Отсутствие моделей подтверждено инвентарём; новые контракты предложены.",
    },
    {
        "id": "П-10",
        "title": "Права, каталоги и учётки потоков",
        "place": "getAccess, applyAccess, syncCatalog, listStreamAccounts, createStreamAccount, patchStreamAccount, deleteStreamAccount, resetStreamAccountPassword, listAccessUsers, listAccessGroups, listAccessHistory, listAccessCellHistory, listRoleObjects. Схемы Access*, StreamAccount*, StreamGrant, Catalog*.",
        "requirement": "Снимок прав применяется атомарно с единой версией; dryRun не пишет; защита встроенной роли и самоблокировки; пароль возвращается один раз (`/home/roman/Work/consolem/api/BACKEND.md:220`, `/home/roman/Work/consolem/api/BACKEND.md:140`).",
        "capability": "SecurityService читает и меняет пользователей, роли, LDAP и разные семейства permissions (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:20`). StartLDAPSynchronization и GetState существуют (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:116`). RPC учёток потоков в инвентаре нет.",
        "problem": "Набор отдельных RPC не даёт одной атомарной транзакции и версии Access. Отдельной модели UserGroup нет, а подмена группы ролью меняет смысл назначений. Учётки потоков требуют нового владельца. История UI-ячеек не совпадает с общим аудитом.",
        "consequence": "Частичное применение прав создаёт непредсказуемый доступ. Смешение группы и роли меняет права. Повтор пароля в ответе или журнале раскрывает секрет.",
        "solution": "Добавить отдельную модель UserGroup и SecurityService.ApplyConfig: единый запрос diff всех семейств и expected_security_etag, одна транзакция и новая версия. Создать StreamAccountService с CAS и одноразовой выдачей секрета. LDAP sync отслеживать операцией. Историю apply/cell хранить отдельно в бакенде без секретов.",
        "openapi": "Не требуется.",
        "native": "Новые UserGroup, ListUserGroups, ApplyConfig и StreamAccountService. Существующие RPC чтения и записи сохраняются для совместимости.",
        "compromise": "notApplied допускается только для распространения роли по кластерам после принятой атомарной записи владельца, как и в контракте. Его нельзя использовать для сокрытия частичного apply локального снимка.",
        "compatibility": "Старые SecurityService RPC остаются. Пароли не меняют формат ответа OpenAPI.",
        "verification": "Атомарность при отказе одной части, dryRun, stale version, SELF_LOCKOUT, PASSWORD_NOT_ADMIN, LDAP sync, отсутствие пароля после первого ответа, каскад streamGrants.",
        "confidence": "Раздельные RPC и отсутствие учёток подтверждены. Атомарный контракт и владелец учёток предложены.",
    },
    {
        "id": "П-11",
        "title": "Настройки и журнал",
        "place": "getSettings, patchSettings, listJournal. Схемы Settings, SettingsPatch, JournalEvent.",
        "requirement": "Settings возвращает только известные значения и единую версию; Journal фильтрует по deviceId/from/to/source и выдаёт truncated/withheldCount честно (`/home/roman/Work/consolem/api/openapi.json:9986`, `/home/roman/Work/consolem/api/BACKEND.md:139`).",
        "capability": "NTP, TimeZone, PasswordPolicy и Logic config имеют отдельные RPC (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:106`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:248`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:631`). EventHistory поддерживает фильтры и предупреждает о fanout (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/EventHistory.proto:206`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/EventHistory.proto:493`).",
        "problem": "Значения mail.smtp/mail.hook и alarms.domain не имеют однозначного подтверждённого источника. Единого CAS снимка нет. Журнал требует слияния узлов.",
        "consequence": "Постоянная заглушка для неизвестной настройки исказит конфигурацию. Неверный курсор журнала потеряет события.",
        "solution": "Сопоставить ntp/sec/events/alarms с реальными сервисами. Владелец отвечает на Q-03 о mail.* и alarms.domain. Общую версию настроек считать по всем частям и добавить CAS. Журнал сливать по (occurredAt,id) с подписанным курсором и сохранять признаки неполноты.",
        "openapi": "Не требуется до ответа владельца. Если окажется, что общего смысла mail.* нет, предложить минимальное уточнение общей модели, а не скрывать рассинхронизацию.",
        "native": "CAS снимка настроек; предметные поля Q-03 определяются после ответа владельца.",
        "compromise": "Открытый вопрос Q-03. Не заполнять mail.* постоянными строками и не объявлять операции готовыми до решения.",
        "compatibility": "Существующие настройки остаются у своих владельцев. Журнал не требует новых RPC.",
        "verification": "Round-trip каждого ключа, stale If-Match без частичной записи, фильтры журнала, дубликаты узлов, усечение и права на записи.",
        "confidence": "Источники ntp/sec/events/alarms подтверждены. Остальное требует решения владельца.",
    },
    {
        "id": "П-12",
        "title": "Ассистент и потоковый ход",
        "place": "assistTurn. Схемы AssistTurnRequest, AssistEvent, AssistPlanItem, AssistChange, AssistRuleEdit, AssistWorld.",
        "requirement": "Ход возвращает SSE с progress и одним terminal событием, ничего не пишет сам и не передаёт секреты модели (`/home/roman/Work/consolem/api/BACKEND.md:204`, `/home/roman/Work/consolem/api/BACKEND.md:232`).",
        "capability": "W2C задаёт два харнеса, read-only инструменты, проверку плана и запись человеком (`/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.7-backend.norms.md:30`, `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.13-backend.norms.md:152`). NativeBL не предоставляет модель или харнес.",
        "problem": "Нужно выбрать модель и перенести проверку смысла, а не только перевести JSON. Секреты и права ограничивают инструменты.",
        "consequence": "Правдоподобный неверный план опаснее отказа. Прямая запись моделью нарушила бы контракт.",
        "solution": "Перенести два харнеса W2C на проекции OpenAPI, закрыть набор read-only инструментов, проверять план детерминированно по свежему чтению и словам просьбы. Модель получает только номера секретов. WebUI применяет план отдельными операциями с версиями.",
        "openapi": "Не требуется.",
        "native": "Не требуется: ассистент использует проекции бакенда. Размещение модели и владельца харнеса определяет Q-04.",
        "compromise": "Открытый вопрос Q-04 о модели, размещении и допустимом охвате. До решения потоковый транспорт можно проверять заглушкой, но продуктовую готовность не объявлять.",
        "compatibility": "WebUI получает существующий AssistEvent. Запись остаётся у пользователя и W2C совместима по контракту.",
        "verification": "Оба kind, terminal события, отказ на непроверенный план, несанкционированные цели, секреты отсутствуют в prompts/logs, новые правила logOnly и окна disabled.",
        "confidence": "Правила W2C подтверждены документацией. Выбор модели и эксплуатационные параметры неизвестны.",
    },
    {
        "id": "П-13",
        "title": "Сценарии между камерами и их состояние",
        "place": "getScenarios, putScenarios, getScenariosStatus. Схемы ScenarioDoc/Write, Scenario, ScenarioWhen/Then, ScenarioStatus.",
        "requirement": "Документ хранится целиком с одной версией и содержит member в обе стороны; состояние приходит из пульса исполнителя и не меняет версию (`/home/roman/Work/consolem/api/BACKEND.md:190`).",
        "capability": "MacroConfig может хранить условия и действия с access points (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:801`). ChangeMacros изменяет их (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/LogicService.cpp:1363`).",
        "problem": "Нужно отличать сценарии от Rule и получать полный текущий статус, а не реконструировать его по названию события. ChangeMacros не имеет CAS.",
        "consequence": "Смешение моделей меняет поведение автоматизации. Выдуманный watching скрывает неисправность.",
        "solution": "Помечать сценарии типовой метаданной в MacroConfig и преобразовывать deviceId ↔ access point+member. Документ заменять атомарно с CAS. Добавить GetScenarioStatus с фактическими phase/outcomes/holding исполнителя.",
        "openapi": "Не требуется.",
        "native": "MacroConfig.config_etag и ChangeMacros expected versions; новый GetScenarioStatus.",
        "compromise": "Отсутствие ответа кластера возвращает отсутствие элементов, а не синтетический статус. Это соответствует контракту и явно проверяется.",
        "compatibility": "Старые макросы без пометки остаются Rule. Новая пометка не меняет исполнение.",
        "verification": "Полная замена с stale 412, member/ref round-trip, статус по двум кластерам, отказ одного не выдумывается, версия не меняется от пульса.",
        "confidence": "Хранение предложено на существующей модели. Runtime статус требует нового RPC.",
    },
    {
        "id": "П-14",
        "title": "Тестовый стенд",
        "place": "testReset, testClock, testEvent, testStreamElsewhere. Схемы TestReset*, TestClock*, TestEvent*.",
        "requirement": "Четыре test-support операции нужны только стенду и не входят в продуктовый NativeBL (`/home/roman/Work/consolem/api/BACKEND.md:289`).",
        "capability": "OpenAPI прямо описывает наборы, часы, события и второй экземпляр (`/home/roman/Work/consolem/api/BACKEND.md:293`, `/home/roman/Work/consolem/api/BACKEND.md:295`, `/home/roman/Work/consolem/api/BACKEND.md:297`, `/home/roman/Work/consolem/api/BACKEND.md:298`).",
        "problem": "Нельзя эмулировать сброс основного домена или останавливать его часы. Нужен отдельный управляемый контур.",
        "consequence": "Тесты могли бы удалить реальную конфигурацию или дать ложное подтверждение.",
        "solution": "Поднять выделенный NGP стенд и отдельный fixture loader, виртуальный планировщик, генератор событий и реестр потоков. Продуктовый профиль возвращает TEST_SUPPORT_OFF.",
        "openapi": "Не требуется.",
        "native": "Продуктовый NativeBL не меняется. ExternalDetectorService можно использовать только для отдельных событий стенда (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/detectors/ExternalDetectorService.proto:11`).",
        "compromise": "Стенд, который не поддерживает freezeClock, принимает только freezeClock=false и тестирует real clock. Это разрешённый контрактом профиль, а не продуктовая эмуляция.",
        "compatibility": "Тестовый API изолирован и не расширяет права продуктового контура.",
        "verification": "Сброс fixture, fixturePatch, actAs, ровный сдвиг часов, события без смены version, 404 старого clientId и успешный watch нового.",
        "confidence": "Требования подтверждены контрактом. Проект стенда предложен.",
    },
]

OPEN_QUESTIONS = [
    {
        "id": "Q-01",
        "operations": "createDomain, patchDomain, deleteDomain",
        "owner": "Владелец доменной модели NGP и владелец продукта",
        "question": "Разрешено ли конфигуратору создавать, переименовывать и удалять домены, и какой каскад moveTo должен выполнить владелец при переносе конфигурации?",
        "why": "ProclaimDomain существует, но ConfigureDomain/DeleteDomain отсутствует. Нельзя безопасно имитировать жизненный цикл вторым хранилищем.",
        "recommendation": "Разрешить через новые ConfigureDomain/DeleteDomain с domain_etag и каскадом; до решения не объявлять операции.",
        "evidence": PROTO+"domain/DomainManager.proto:9",
    },
    {
        "id": "Q-02",
        "operations": "createServer, probeServers",
        "owner": "Владелец установки и регистрации узлов NGP",
        "question": "Какой процесс проверки адреса, аутентификации и регистрации нового узла разрешён из конфигуратора, и где формируется fingerprint?",
        "why": "AddNode принимает существующий известный узел, но не выполняет полный сценарий поиска и регистрации по IP.",
        "recommendation": "Создать NodeProvisioningService с Probe/ProbeAndRegister и возвращать fingerprint; не создавать запись сервера как обычный Unit.",
        "evidence": PROTO+"domain/DomainManager.proto:17",
    },
    {
        "id": "Q-03",
        "operations": "getSettings, patchSettings",
        "owner": "Владельцы DomainSettings, почтовых уведомлений и общей модели consolem",
        "question": "Каков точный смысл mail.smtp/mail.hook и alarms.domain, и какая группа настроек должна входить в единый CAS снимка?",
        "why": "OpenAPI объявляет строки и список кодов, но не связывает их с одним RPC. Нельзя назначить источник по имени поля.",
        "recommendation": "Подтвердить владельца каждого ключа и состав снимка. ntp/sec/events/alarms проецировать по существующим сервисам, неизвестные не заполнять.",
        "evidence": OPENAPI+":9994",
    },
    {
        "id": "Q-04",
        "operations": "assistTurn",
        "owner": "Владелец ассистента, безопасности и вычислительной инфраструктуры",
        "question": "Какая модель и размещение допустимы для двух харнесов, и какой предметный охват проверки плана требуется в первом продуктовом выпуске?",
        "why": "NativeBL не содержит модель. Качество проверки и пределы окна нельзя вывести из proto.",
        "recommendation": "Использовать харнесы W2C и read-only инструменты, затем расширять охват только после набора мутантов и сквозных проверок.",
        "evidence": "/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.13-backend.norms.md:152",
    },
]

NATIVE_CHANGES = [
    {
        "id": "N-01",
        "title": "CAS ConfigurationService",
        "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto",
        "reason": "If-Match нельзя гарантировать предварительным чтением: до Commit остаётся гонка. OpenAPI и бакенд не могут стать владельцем этой проверки.",
        "diff": '''message UnitVersion {
  string uid = 1;
  string config_etag = 2;
}

message ChangeConfigRequest {
  repeated Unit added = 1;
  bool force_add_units = 5;
  repeated Unit changed = 2;
  repeated Unit removed = 3;
  repeated ResetUnit reset_units = 4;
  repeated UnitVersion expected_config_etags = 6;
}''',
        "implementation": "Перед Commit сопоставить ожидания со всеми существующими Unit из одного снимка. При любом расхождении не формировать changeSet и вернуть FAILED_PRECONDITION. Пустой список сохраняет старое поведение.",
        "operations": "Все записи ConfigurationService: patchServer, createDevices, updateDevices, patchDevice, deleteDevice, streams, archives, volumes, recordingTarget и связанные каскады.",
        "evidence": PROTO+"config/ConfigurationService.proto:199",
    },
    {
        "id": "N-02",
        "title": "Доменный жизненный цикл и регистрация узлов",
        "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto; новый BL/bl.grpc.proto/protos/axxonsoft/bl/domain/NodeProvisioning.proto",
        "reason": "Существующие RPC не закрывают patch/delete, probe и подтверждение fingerprint. Бакенд не владеет доменом.",
        "diff": '''message ConfigureDomainRequest {
  Domain domain = 1;
  string expected_domain_etag = 2;
}
message ConfigureDomainResponse {
  Domain domain = 1;
  string domain_etag = 2;
}
message DeleteDomainRequest {
  string name = 1;
  string move_to = 2;
  string expected_domain_etag = 3;
}
message DeleteDomainResponse {}
// В DomainManager:
rpc ConfigureDomain(ConfigureDomainRequest) returns (ConfigureDomainResponse);
rpc DeleteDomain(DeleteDomainRequest) returns (DeleteDomainResponse);
// EnumerateNodesResponse дополняется: string domain_etag = 4;
// AddNodeRequest дополняется:
// string expected_fingerprint = 3;
// string expected_domain_etag = 4;
// DropNodeRequest дополняется:
// string expected_fingerprint = 2;
// string expected_domain_etag = 3;

// NodeProvisioning.proto:
service NodeProvisioningService {
  rpc Probe(ProbeNodesRequest) returns (ProbeNodesResponse);
  rpc ProbeAndRegister(ProbeAndRegisterRequest) returns (ProbeAndRegisterResponse);
}
message ProbeNodesRequest { repeated string addresses = 1; }
message ProbeNodesResponse { repeated ProbeNodeResult items = 1; }
message ProbeNodeResult {
  string address = 1;
  string outcome = 2; // found | already | error
  string fingerprint = 3;
  string error = 4;
}
message ProbeAndRegisterRequest { string address = 1; string fingerprint = 2; }
message ProbeAndRegisterResponse { Node node = 1; }''',
        "implementation": "ConfigureDomain меняет display_name с CAS. DeleteDomain атомарно переносит содержимое move_to и удаляет домен. AddNode/DropNode проверяют fingerprint и версию до изменения. NodeProvisioningService.Probe только возвращает сведения кандидата и fingerprint, не регистрирует его.",
        "operations": "createDomain, patchDomain, deleteDomain, createServer, probeServers, assignServers.",
        "evidence": PROTO+"domain/DomainManager.proto:9",
    },
    {
        "id": "N-03",
        "title": "Версии и CAS групп",
        "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto",
        "reason": "Папка и членство меняются отдельными RPC без ожидаемой версии. Бакенд не может исключить гонку.",
        "diff": '''message Group {
  // существующие поля 1…6
  string config_etag = 7;
}
message GroupVersion {
  string group_id = 1;
  string config_etag = 2;
}
message ChangeGroupsRequest {
  repeated string removed_groups = 1;
  repeated Group changed_groups_info = 2;
  repeated Group added_groups = 3;
  repeated GroupVersion expected_versions = 4;
}
message SetObjectsMembershipRequest {
  repeated Membership added_objects = 1;
  repeated Membership removed_objects = 2;
  repeated GroupVersion expected_versions = 3;
}''',
        "implementation": "Читать версии групп из config repository и проверять их в той же транзакции. При удалении поддерева проверять все удаляемые группы. Частичные failed сохранить только для отдельных членов, а не для конфликта версий.",
        "operations": "createFolder, patchFolder, deleteFolder, setFolderDevices и каскады папок.",
        "evidence": PROTO+"groups/GroupManager.proto:17",
    },
    {
        "id": "N-04",
        "title": "Версии макросов и runtime автоматизации",
        "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto; BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto",
        "reason": "ChangeMacros не имеет CAS. LaunchMacro не выражает test/retry/prompt/status и не должен имитировать их.",
        "diff": '''// MacroConfig:
string config_etag = 7;
bool log_only = 8;
google.protobuf.Timestamp log_only_since = 9;
MacroMute mute = 10;
int32 order = 11;
message MacroMute {
  google.protobuf.Timestamp since = 1;
  google.protobuf.Timestamp until = 2;
  string by = 3;
  string reason = 4;
}
message MacroAskRule {
  string text = 1;
  string role_id = 2;
  int32 timeout_ms = 3;
  int32 default_branch = 4;
  map<int32, MacroRule> yes_rules = 5;
  map<int32, MacroRule> no_rules = 6;
}
message MacroEscalateLevel {
  string role_id = 1;
  int32 wait_min = 2;
}
message MacroEscalateRule {
  repeated MacroEscalateLevel levels = 1;
  string stop = 2;
}
// MacroRule.oneof type дополняется:
// MacroAskRule ask = 10;
// MacroEscalateRule escalate = 11;
message MacroVersion {
  string macro_id = 1;
  string config_etag = 2;
}
// ChangeMacrosRequest:
repeated MacroVersion expected_versions = 4;

message TestMacroRequest {
  MacroConfig draft = 1;
  string macro_id = 2;
  repeated MacroCondition events = 3;
  google.protobuf.Timestamp at = 4;
  map<string, int32> branches = 5;
  bool log = 6;
}
message RetryMacroRequest {
  string macro_id = 1;
  string fire_id = 2;
  string idempotency_key = 3;
}
message MacroPrompt {
  string id = 1;
  string macro_id = 2;
  string fire_id = 3;
  string step = 4;
  string kind = 5;
  string role_id = 6;
  string text = 7;
  int32 level = 8;
  google.protobuf.Timestamp opened_at = 9;
  google.protobuf.Timestamp until = 10;
  bool can_answer = 11;
}
message ListMacroPromptsRequest {}
message ListMacroPromptsResponse { repeated MacroPrompt items = 1; }
message AnswerMacroPromptRequest {
  string prompt_id = 1;
  string answer = 2;
  int32 level = 3;
}
message GetScenarioStatusRequest { string domain = 1; }
message ScenarioStatus {
  string name = 1;
  string phase = 2; // running | refused
  string reason = 3;
  google.protobuf.Timestamp since = 4;
  uint32 asked = 5;
  message Outcomes {
    uint32 performed = 1;
    uint32 refused = 2;
    uint32 expired = 3;
    uint32 unknown = 4;
  }
  Outcomes outcomes = 6;
  bool holding = 7;
  uint32 decided_without = 8;
}
message ScenarioStatusResponse { repeated ScenarioStatus items = 1; }
// В LogicService:
rpc TestMacro(TestMacroRequest) returns (MacroEvent);
rpc RetryMacro(RetryMacroRequest) returns (MacroEvent);
rpc ListMacroPrompts(ListMacroPromptsRequest) returns (ListMacroPromptsResponse);
rpc AnswerMacroPrompt(AnswerMacroPromptRequest) returns (google.protobuf.Empty);
rpc GetScenarioStatus(GetScenarioStatusRequest) returns (ScenarioStatusResponse);''',
        "implementation": "CAS проверяется до изменения MacroConfig. TestMacro не вызывает реальные действия. RetryMacro повторяет только failed. Prompt принимает первый ответ и продолжает запуск. ScenarioStatus возвращает фактический runtime snapshot, а не событие по имени.",
        "operations": "createRule, putRule, updateRules, reorderRules, testRule, retryRuleFire, listRulePrompts, answerRulePrompt, getScenarios, putScenarios, getScenariosStatus и удаление правил.",
        "evidence": PROTO+"logic/LogicService.proto:103",
    },
    {
        "id": "N-05",
        "title": "Библиотека автоматизации",
        "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto; новый BL/bl.grpc.proto/protos/axxonsoft/bl/logic/AutomationLibrary.proto",
        "reason": "TimeZone не содержит DayGroup, ObjectMode и MaintenanceWindow. GenericSettings сделал бы второго владельца и не вычислял бы режим.",
        "diff": '''// TimeZone:
string config_etag = 4;
repeated DayGroupOverride overrides = 5;
// TZInterval дополняется: AstroSchedule astro = 4;
message AstroSchedule {
  int32 offset_start_min = 1;
  int32 offset_end_min = 2;
  int32 utc_offset_hours = 3;
}
message DayGroupOverride {
  string day_group_id = 1;
  TimeZone schedule = 2;
}
message TimeZoneVersion { string id = 1; string config_etag = 2; }
// ChangeTimeZonesRequest:
repeated TimeZoneVersion expected_versions = 7;

// AutomationLibrary.proto (также импортируются timestamp.proto и TimeZonesManager.proto):
message DayGroup {
  string id = 1;
  string name = 2;
  repeated string dates = 3;
  string version = 4;
}
message ListDayGroupsRequest {}
message ListDayGroupsResponse { repeated DayGroup items = 1; }
message ChangeDayGroupsRequest {
  repeated DayGroup added = 1;
  repeated DayGroup modified = 2;
  repeated string removed = 3;
  string expected_version = 4;
}
message ChangeDayGroupsResponse { DayGroup day_group = 1; }
message ObjectMode {
  string id = 1;
  string name = 2;
  bool system = 3;
  string color = 4;
  string schedule_id = 5;
}
message Modes {
  repeated ObjectMode items = 1;
  string otherwise = 2;
  string version = 3;
}
message GetModesRequest {}
message ChangeModesRequest {
  Modes modes = 1;
  string expected_version = 2;
}
message ManualMode {
  string mode_id = 1;
  google.protobuf.Timestamp until = 2;
}
message ModeCurrent {
  string mode_id = 1;
  ManualMode manual = 2;
}
message GetModeCurrentRequest {}
message SetModeCurrentRequest { ManualMode manual = 1; }
message MaintenanceWindow {
  string id = 1;
  string name = 2;
  bool enabled = 3;
  string schedule_id = 4;
  repeated string rule_ids = 5;
  string version = 6;
}
message ListMaintenanceWindowsRequest {}
message ListMaintenanceWindowsResponse { repeated MaintenanceWindow items = 1; }
message ChangeMaintenanceWindowsRequest {
  MaintenanceWindow window = 1;
  TimeZone owner_schedule = 2;
  string expected_version = 3;
  bool delete_unused_owner_schedule = 4;
}
message ChangeMaintenanceWindowsResponse {
  MaintenanceWindow window = 1;
  TimeZone owner_schedule = 2;
}
service AutomationLibraryService {
  rpc ListDayGroups(ListDayGroupsRequest) returns (ListDayGroupsResponse);
  rpc ChangeDayGroups(ChangeDayGroupsRequest) returns (ChangeDayGroupsResponse);
  rpc GetModes(GetModesRequest) returns (Modes);
  rpc ChangeModes(ChangeModesRequest) returns (Modes);
  rpc GetModeCurrent(GetModeCurrentRequest) returns (ModeCurrent);
  rpc SetModeCurrent(SetModeCurrentRequest) returns (ModeCurrent);
  rpc ListMaintenanceWindows(ListMaintenanceWindowsRequest) returns (ListMaintenanceWindowsResponse);
  rpc ChangeMaintenanceWindows(ChangeMaintenanceWindowsRequest) returns (ChangeMaintenanceWindowsResponse);
}
// Все Change*Request содержат expected_version.
// ChangeMaintenanceWindowsRequest дополнительно содержит
// TimeZone owner_schedule и delete_unused_owner_schedule.''',
        "implementation": "Сервер хранит типизированные DayGroup/Modes/Window и вычисляет текущий режим в timezone системы. Каскады ссылок выполняются в одной транзакции или явной саге с исходами. Встроенные режимы защищены.",
        "operations": "createSchedule, putSchedule, deleteSchedule, все day-groups, getModes, putModes, getModeCurrent, setModeCurrent и все maintenance-windows.",
        "evidence": PROTO+"tz/TimeZonesManager.proto:69",
    },
    {
        "id": "N-06",
        "title": "Атомарное применение прав",
        "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto",
        "reason": "Раздельные ChangeConfig и Set*Permissions не образуют единую транзакцию Access и не принимают версию всего снимка.",
        "diff": '''message ApplyConfigRequest {
  ChangeConfigRequest config = 1;
  map<string, GlobalPermissions> global = 2;
  repeated RoleBasedGroupsPermissions groups = 3;
  map<string, ObjectsPermissions> objects = 4;
  map<string, MacrosAccess> macros = 5;
  repeated StreamGrant stream_grants = 6;
  repeated UserGroup user_groups = 7;
  string expected_security_etag = 8;
}
message ApplyConfigResponse {
  string security_etag = 1;
  repeated ClusterApplyError not_applied = 2;
}
message UserGroup {
  string id = 1;
  string name = 2;
  string comment = 3;
  repeated string member_ids = 4;
  repeated string role_ids = 5;
  google.protobuf.Timestamp roles_until = 6;
  string source = 7;
}
message ListUserGroupsRequest {
  int32 page_size = 1;
  string page_token = 2;
}
message ListUserGroupsResponse {
  repeated UserGroup items = 1;
  string next_page_token = 2;
}
message StreamGrant {
  string account = 1;
  bool all = 2;
  repeated string folder_ids = 3;
  repeated string device_ids = 4;
}
message ClusterApplyError {
  string cluster = 1;
  string server_id = 2;
  string role_id = 3;
  string code = 4;
}
// В SecurityService:
rpc ApplyConfig(ApplyConfigRequest) returns (ApplyConfigResponse);
rpc ListUserGroups(ListUserGroupsRequest) returns (ListUserGroupsResponse);''',
        "implementation": "Проверить весь diff и права, применить локальный снимок атомарно и выдать новую версию. Только последующее распространение по кластерам может иметь notApplied. Пароли передаются по защищённому каналу и не журналируются.",
        "operations": "getAccess, listAccessGroups, applyAccess и каскады streamGrants.",
        "evidence": PROTO+"security/SecurityService.proto:395",
    },
    {
        "id": "N-07",
        "title": "Учётки потоков",
        "files": "Новый BL/bl.grpc.proto/protos/axxonsoft/bl/security/StreamAccountService.proto",
        "reason": "Опубликованного владельца StreamAccount нет. Бакенд не должен создавать отдельную систему учёток.",
        "diff": '''service StreamAccountService {
  rpc ListAccounts(ListAccountsRequest) returns (ListAccountsResponse);
  rpc CreateAccount(CreateAccountRequest) returns (StreamAccountSecret);
  rpc UpdateAccount(UpdateAccountRequest) returns (StreamAccount);
  rpc DeleteAccount(DeleteAccountRequest) returns (google.protobuf.Empty);
  rpc ResetPassword(ResetPasswordRequest) returns (StreamAccountSecret);
}
message StreamAccount {
  string name = 1;
  bool disabled = 2;
  google.protobuf.Timestamp at = 3;
  string by = 4;
  string version = 5;
}
message ListAccountsRequest {}
message ListAccountsResponse { repeated StreamAccount items = 1; }
message CreateAccountRequest { string name = 1; bool disabled = 2; }
message DeleteAccountRequest { string name = 1; string expected_version = 2; }
message UpdateAccountRequest {
  string name = 1;
  bool disabled = 2;
  string expected_version = 3;
}
message ResetPasswordRequest { string name = 1; }
message StreamAccountSecret { string name = 1; string password = 2; }''',
        "implementation": "Учётка владеет паролем и грантами. Create/Reset генерируют криптографически стойкий секрет и возвращают его один раз с no-store. Delete удаляет связанные гранты в той же транзакции.",
        "operations": "listStreamAccounts, createStreamAccount, patchStreamAccount, deleteStreamAccount, resetStreamAccountPassword.",
        "evidence": OPENAPI+":16621",
    },
    {
        "id": "N-08",
        "title": "Условное изменение размера тома",
        "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto",
        "reason": "Resize подтверждает операцию по текущему состоянию, но не по ожидаемому размеру; гонка может стереть архив.",
        "diff": '''message ResizeRequest {
  string access_point = 1;
  string volume_id = 2;
  uint64 new_size = 3;
  uint64 expected_old_size = 4;
}''',
        "implementation": "Перед Resize сравнить текущий размер с expected_old_size и вернуть FAILED_PRECONDITION без вызова стирания. Отсутствие поля сохраняет прежнее поведение.",
        "operations": "patchVolume и шаги операций, меняющие sizeBytes.",
        "evidence": PROTO+"archive/ArchiveSupport.proto:308",
    },
    {
        "id": "N-09",
        "title": "Постоянный обход архива",
        "files": "Новый BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/ArchiveWatchService.proto",
        "reason": "ExecuteQueryTyped конечен и не хранит задачу обхода и её курсор. Бакенд не должен становиться вторым владельцем watch.",
        "diff": '''service ArchiveWatchService {
  rpc ListWatches(ListWatchesRequest) returns (ListWatchesResponse);
  rpc CreateWatch(CreateWatchRequest) returns (ArchiveWatch);
  rpc UpdateWatch(UpdateWatchRequest) returns (ArchiveWatch);
  rpc DeleteWatch(DeleteWatchRequest) returns (google.protobuf.Empty);
}
message ArchiveWatch {
  string id = 1;
  string device_id = 2;
  string detector_kind = 3;
  string start = 4;
  string keep = 5;
  bool enabled = 6;
  google.protobuf.Struct params = 7;
  DetectorZone mask = 8;
  string archive_id = 9;
  uint32 pre_sec = 10;
  uint32 post_sec = 11;
  uint32 join_sec = 12;
  google.protobuf.Timestamp through = 13;
  uint64 overrun_sec = 14;
  string version = 15;
  repeated string alarms = 16;
  repeated string labels = 17;
}
message DetectorZone {
  string shape = 1;
  repeated primitive.Point points = 2;
}
message ListWatchesRequest { string domain = 1; }
message ListWatchesResponse { repeated ArchiveWatch items = 1; }
message CreateWatchRequest { ArchiveWatch watch = 1; }
message UpdateWatchRequest {
  string id = 1;
  ArchiveWatch watch = 2;
  string expected_version = 3;
}
message DeleteWatchRequest {
  string id = 1;
  string expected_version = 2;
}''',
        "implementation": "Сервис хранит задачи, параметры и курсоры, продолжает обход после перезапуска и меняет version только при изменении конфигурации. through/overrunSec — наблюдение.",
        "operations": "listArchiveWatches, createArchiveWatch, patchArchiveWatch, deleteArchiveWatch.",
        "evidence": PROTO+"vmda/VMDA.proto:66",
    },
    {
        "id": "N-10",
        "title": "Полные критерии сканирования",
        "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/Query.proto",
        "reason": "Существующий QueryDescription не покрывает все внешние detectorKind, alarms, labels и произвольные params.",
        "diff": '''// QueryDescription дополняется без изменения существующего oneof query:
string detector_kind = 25;
google.protobuf.Struct detector_params = 26;
repeated string alarm_kinds = 27;
repeated string labels = 28;''',
        "implementation": "Исполнитель применяет дополнительные критерии к каждому интервалу и возвращает covered/asked/events/partial честно. Неподдерживаемый detectorKind отклоняется до запуска и не объявляется справочником.",
        "operations": "createArchiveScan и связанный result.",
        "evidence": PROTO+"vmda/Query.proto:190",
    },
    {
        "id": "N-11",
        "title": "Топология ретрансляторов",
        "files": "Новый BL/bl.grpc.proto/protos/axxonsoft/bl/domain/TopologyService.proto",
        "reason": "Полный инвентарь proto не содержит RPC списка ретрансляторов и их членов. Бакенд не может вывести её из названий узлов.",
        "diff": '''service TopologyService {
  rpc ListRelays(ListRelaysRequest) returns (ListRelaysResponse);
  rpc GetRelay(GetRelayRequest) returns (Relay);
}
message ListRelaysRequest { string domain = 1; }
message ListRelaysResponse { repeated Relay items = 1; }
message GetRelayRequest { string domain = 1; string name = 2; }
message Relay { string name = 1; repeated RelayMember members = 2; }
message RelayMember { string name = 1; }''',
        "implementation": "Сервис возвращает фактическую топологию маршрутизации и состав членов. Неизвестное имя — NOT_FOUND.",
        "operations": "listRelays, getRelay.",
        "evidence": OPENAPI+":18241",
    },
]
