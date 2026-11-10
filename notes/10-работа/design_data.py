import copy
import importlib.util
from pathlib import Path
from project_data import PROTO, SRC, OPENAPI, BACKEND

ROOT = Path(__file__).resolve().parent
OLD_DIR = ROOT.parent / "08-работа"
_spec = importlib.util.spec_from_file_location("previous_design_data", OLD_DIR / "design_data.py")
_previous = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(_previous)


def obstacle(id, title, place, requirement, capability, problem, consequence, solution, native, verification, confidence, openapi="Не требуется. Новый контракт уже выражает нужную семантику.", compromise="Не принят. Частичная эмуляция не объявляется полной поддержкой.", compatibility="Существующие поля и RPC сохраняются; новые возможности добавляются как необязательные поля или отдельные RPC."):
    return {
        "id": id, "title": title, "place": place, "requirement": requirement,
        "capability": capability, "problem": problem, "consequence": consequence,
        "solution": solution, "openapi": openapi, "native": native,
        "compromise": compromise, "compatibility": compatibility,
        "verification": verification, "confidence": confidence,
    }


OBSTACLES = [
    obstacle(
        "П-01", "Универсальные записи и строгая проверка версии",
        "createUnits, patchUnit, deleteUnit, moveUnit, putUnitRecordingTarget, deleteObjects; Unit.version, If-Match и ETag.",
        "Версия меняется при каждой смене конфигурации, включая A→B→A, но не меняется от наблюдений. If-Match защищает всю запись; конфликт возвращает 412 и current (`/home/roman/Work/consolem/api/BACKEND.md:105`).",
        "UnitDescriptor возвращает config_etag, а ChangeConfigRequest не принимает ожидаемые версии (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:27`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`). GroupManager, DomainManager и ArchiveService имеют такой же пробел для своих изменений.",
        "Предварительное чтение и сравнение etag оставляет гонку до записи. Составной Unit может затрагивать ConfigurationService, GroupManager, DomainManager и ArchiveService.",
        "Два администратора могут молча затереть изменения друг друга. Повтор старого содержимого может вернуть прежний ETag и принять устаревший черновик за актуальный.",
        "Для Unit-only записи добавить CAS в ChangeConfig. Для составной записи вызвать ChangeUnitAggregate у одного владельца транзакции, который проверит все версии и атомарно зафиксирует части. Независимые последовательные CAS не используются. Внешняя версия объединяет монотонные версии источников; наблюдаемый status в неё не входит.",
        "expected_config_etags в ChangeConfig и агрегатный ChangeUnitAggregate с ожиданиями групп, домена и томов; expected_old_size в Resize; fingerprint/domain_etag при переносе узла.",
        "Две конкурирующие правки; отказ между ConfigurationService и GroupManager; отказ между узлами fanout; A→B→A; изменение папки и размера тома; отсутствие частичной записи после 412.",
        "Отсутствие CAS подтверждено proto. Атомарность распределённого Commit требует отдельной проверки, потому что NativeBL распределяет пакет по узлам (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ConfigurationService.cpp:176`).",
        openapi="Не ослаблять If-Match и не заменять его хэшем ответа. Такое изменение OpenAPI устранило бы гарантию конкурентной записи, но не работу владельца данных.",
    ),
    obstacle(
        "П-02", "Длительные операции, повторы и откат",
        "listOperations, createOperation, getOperation, pauseOperation, resumeOperation, cancelOperation, retryFailedOperation, revertOperation, redoOperation; все пакетные записи.",
        "Ключ повтора возвращает прежний ответ без новой записи. Операция выполняет шаги по одному, сохраняет исходы и восстанавливается после перезапуска (`/home/roman/Work/consolem/api/BACKEND.md:114`, `/home/roman/Work/consolem/api/BACKEND.md:119`).",
        "ChangeConfig принимает пакет, но не хранит внешний idempotencyKey и общий жизненный цикл Operation (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`). W2C уже задаёт собственный технический журнал (`/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.4-backend.norms.md:174`).",
        "Один RPC не даёт памяти повторов, блокировок, отмены и отката. Повтор после потери ответа может создать дубликат.",
        "Двойной клик создаёт объект дважды, а перезапуск теряет операцию и делает откат небезопасным.",
        "Бакенд хранит технический журнал: ключ, хэш тела, состояние, исход шага, корни блокировок и before/after без секретов. Повтор продолжает только незавершённые шаги. Revert/redo создают новые операции и проверяют before/after.",
        "Дополнительная идемпотентность NativeBL не нужна. Обязателен CAS из П-01.",
        "Повтор до, во время и после шага; перезапуск; BUSY; отмена; retry только failed; revert/redo после чужой правки.",
        "Модель журнала подтверждена нормами W2C; её перенос на универсальные шаги предложен.",
        openapi="Не требуется. Перенос журнала в NativeBL увеличил бы общий контракт каждой VMS, хотя повтор HTTP-запроса остаётся обязанностью бакенда.",
        compromise="Секреты не хранятся в журнале. Шаг, которому нужен новый секрет, требует повторного ввода; это ограничение безопасности.",
    ),
    obstacle(
        "П-03", "SSE, досылка и большие перечни",
        "stream, putStreamWatch, listUnits, listJournal, getTreeChildren, getTreePaths, listOperations, listRuleFires, listAccessHistory.",
        "SSE начинается с hello, досылает Last-Event-ID или честно отправляет stream.reset. Watch ограничивает поток, а курсоры остаются непрозрачными (`/home/roman/Work/consolem/api/BACKEND.md:168`, `/home/roman/Work/consolem/api/BACKEND.md:176`).",
        "DomainNotifier поддерживает подписку и обновление фильтров (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Notification.proto:124`). DomainService и EventHistory дают предметные события и страницы.",
        "NativeBL не хранит внешнюю историю Last-Event-ID и не создаёт сообщения operation/export/replication/prompt. Распределённые списки не дают единого курсора.",
        "Переподключение теряет или дублирует события, а страницы повторяются или пропадают.",
        "Бакенд назначает монотонные SSE id, хранит ограниченный журнал и при потере отправляет reset. Курсор содержит native tokens или устойчивый ключ и подпись фильтра.",
        "Нет. История и внешние типы сообщений относятся к бакенду.",
        "Обрыв между событиями, смена экземпляра, потеря буфера, watch, kinds.changed, export.*, replication.*, prompt.*, reset и большие страницы.",
        "Механизм подписки подтверждён proto; журнал и преобразования предложены.",
        compromise="После потери журнала допускается только stream.reset с повторным чтением, а не выдуманная досылка.",
    ),
    obstacle(
        "П-04", "Личность, права и секреты",
        "Все операции; особенно applyAccess, createUnits, patchUnit, createExport и StreamAccount.",
        "Невидимый объект ведёт себя как 404, операции не повышают права, а секреты только записываются и не попадают в ответы и журналы (`/home/roman/Work/consolem/api/BACKEND.md:209`, `/home/roman/Work/consolem/api/BACKEND.md:215`).",
        "NativeBL проверяет auth_token и предметные права (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:100`). SecretPropertyAttribute указывает, что возвращаемое значение не является настоящим секретом (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/PropertyAttribute.proto:58`).",
        "Системный JWT имеет широкие права, а маска секрета может попасть в diff как значение. Раздельные RPC прав усложняют атомарность.",
        "Утечка секрета или повышение привилегий делает единый API небезопасным.",
        "Каждый предметный RPC получает JWT того же пользователя. Бакенд пропускает секреты только в write-канале, удаляет их из журналов и скрывает невидимые объекты.",
        "Для личности и масок изменений нет. Атомарный ApplyConfig описан в П-10.",
        "403/404 по правам, системный JWT как пользовательская сессия, пароли в ответах, SSE, журналах, before/after и assist.",
        "Правила NativeBL подтверждены кодом; состав фильтрации предложен.",
    ),
    obstacle(
        "П-05", "Домены, серверы и ретрансляторы в универсальной модели",
        "moveUnit, deleteUnit, runKindAction, listRelays, getRelay; виды vms.domain и vms.server.",
        "Универсальные Unit сохраняют идентификаторы, перенос содержимого, fingerprint и топологию. Действие probe сервера возвращает результат по каждому адресу (`/home/roman/Work/consolem/api/BACKEND.md:180`).",
        "DomainManager умеет ProclaimDomain, AddNode, DropNode и EnumerateNodes (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:9`). Полный инвентарь не содержит ProbeNodes и TopologyService.",
        "Универсальный маршрут сам по себе не выполняет доменный каскад и не узнаёт топологию. Нельзя заменить эти действия синтетическими записями бакенда.",
        "Перенос сервера или удаление домена может потерять конфигурацию, а выдуманная топология покажет неверные связи.",
        "Сохранить ProclaimDomain/AddNode/DropNode. Добавить ConfigureDomain/DeleteDomain с CAS, ProbeNodes с fingerprint и TopologyService. Бакенд маршрутизирует действия по UnitKind.",
        "Минимальные дополнения DomainManager и новый TopologyService. Отдельные HTTP-маршруты domains/servers больше не нужны.",
        "Создание, переименование и удаление домена с moveTo; последний домен; неверный fingerprint; probe; повтор переноса; состав relays и 404.",
        "Существующие RPC подтверждены. Отсутствие проекций установлено по полному инвентарю из 125 proto-файлов.",
        openapi="Уже применено: домены и серверы вошли в /units и /kinds/{kind}/actions. Это сократило повторяющиеся HTTP-проекции, но не отменило доменные гарантии NativeBL.",
    ),
    obstacle(
        "П-06", "Динамические виды, запись и предметные действия",
        "listKinds, getKind, getCreatable, listUnits, getUnit, getUnitSchema, validateUnits, createUnits, patchUnit, runUnitAction, PTZ и пресеты.",
        "WebUI получает новый вид, схему, действия и события без отдельного кода клиента. Запись сохраняет типы, ссылки, null и отсутствие поля (`/home/roman/Work/consolem/api/README.md:130`).",
        "ConfigurationService возвращает UnitDescriptor, PropertyDescriptor и factory (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:27`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/PropertyDescriptor.proto:14`). AcfaService, TelemetryService и MediaService покрывают предметные действия.",
        "Схема и factory упрощают отображение, но не дают CAS. Медиашлюз и временные URL не принадлежат NativeBL.",
        "Постоянная проекция по имени типа потеряет новые драйверы, а запись без CAS потеряет чужие изменения.",
        "Строить JSON Schema из descriptors, ограничений и PropertyAttribute. Для записи строить минимальный diff и вызывать CAS. Действия маршрутизировать по каталогу, а не по названию operationId.",
        "Только общий CAS ConfigurationService и условный Resize. Новых RPC для PTZ, пресетов и ACFA не нужно.",
        "Round-trip произвольного вида и вложенных детей; новый плагин без изменения WebUI; null/writeOnly/readOnly; отказ устройства; отмена live и talk.",
        "RPC и descriptors подтверждены. Каждое семейство драйверов требует собственного round-trip теста.",
        openapi="Уже применено: универсальная модель /kinds и /units — главное сокращение NativeBL. Возврат к отдельным схемам Device/Archive/Volume увеличил бы адаптер.",
    ),
    obstacle(
        "П-07", "Архивы, постоянный обход, скан и забор записей",
        "patchUnit, fetchUnitArchive, listArchiveWatches, createArchiveWatch, patchArchiveWatch, deleteArchiveWatch, listArchiveScans, createArchiveScan, deleteArchiveScan.",
        "Resize не должен стирать данные при гонке. Watch продолжается после перезапуска. Scan возвращает фактический результат. Fetch заказывает копирование интервала из edge в архив (`/home/roman/Work/consolem/api/BACKEND.md:183`).",
        "ArchiveService предоставляет Resize, FormatVolumes, GetHistory2 и CreateReaderEndpoint (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:90`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:308`). VMDAService выполняет конечный typed query (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/VMDA.proto:66`).",
        "Resize не принимает ожидаемый размер. VMDA query не является постоянным watch. CreateReaderEndpoint читает поток, но не заказывает забор. QueryDescription не покрывает все критерии, а ExecuteQueryResponse не содержит ArchiveScanResult (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/VMDA.proto:48`).",
        "Гонка размера стирает архив, конечный query останавливается после первого прохода, playback не создаёт копию, а intervals/progress/origin не дают covered/partial/why.",
        "Добавить условный Resize, ArchiveWatchService и ArchiveService.Fetch. Расширить QueryDescription, ввести job_id, ListQueryJobs и QueryJobResult. Cleanup должен адресовать job_id, а не только camera/schema.",
        "optional expected_old_size; ArchiveWatchService со строковым params и страницами; QueryDescription, QueryJobResult, ListQueryJobs и Cleanup.job_id; Fetch с accepted/refused.",
        "Гонка shrink; watch после перезапуска; строковые params; страницы; scan каждого объявленного вида; end/covered/asked/events/partial/why; отмена job; accepted/refused; фактический интервал после Fetch.",
        "Существующие RPC и ограничения подтверждены proto. Новые runtime-контракты предложены.",
        openapi="Не заменять fetch чтением playback и не сводить watch к scan. Не вычислять ArchiveScanResult из числа интервалов: covered и partial знает только исполнитель.",
        compromise="Виды сканов, которые VMDA не исполняет, не объявляются справочником. Это временная стадия, а не полный целевой набор.",
    ),
    obstacle(
        "П-08", "Правила, запуски и ответы операторов",
        "listRules, getRule, listRuleFires, createRule, putRule, updateRules, reorderRules, testRule, runRule, retryRuleFire, listRulePrompts, answerRulePrompt и удаление правил.",
        "Правило хранит типизированные события, условия и дерево шагов. Чтение возвращает фактический RuleStatus. RuleFire содержит events/checks/steps. Test не выполняет действия, retry повторяет только failed, prompt продолжает конкретный запуск (`/home/roman/Work/consolem/api/BACKEND.md:159`, `/home/roman/Work/consolem/api/BACKEND.md:196`).",
        "MacroConfig содержит условия и правила (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:801`). ChangeMacros меняет конфигурацию, а LaunchMacro запускает её. MacroEvent содержит базовую идентичность и фазу, но не полную трассу (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:1209`).",
        "Нет CAS, mute/order, GetMacroStates и типизированной MacroRun. LaunchMacro не принимает draft, не повторяет только failed и не управляет prompt. MacroEscalateLevel должен сохранять via.",
        "Простой повтор LaunchMacro выполнит действия дважды. Тест без изоляции изменит систему. Из MacroEvent нельзя честно собрать RuleFire, а из ScenarioStatus нельзя получить RuleStatus.",
        "Добавить поля MacroConfig и CAS, GetMacroStates, типизированную MacroRun, ListMacroRuns/GetMacroRun, TestMacro, RetryMacro и prompt RPC. Историю версий хранить в бакенде, а фактический запуск — у исполнителя.",
        "config_etag, log_only/log_only_since, mute, order, ask/escalate с via; expected versions; MacroState, MacroRun и runtime RPC.",
        "Round-trip всех ветвей и via; RuleStatus включая off/modeId/windowId; events/checks/steps; тест без действий; повтор только failed; первый ответ; восстановление после перезапуска.",
        "Структура MacroConfig и ограничения RPC подтверждены. Детали новой трассы требуют проверки на реальном исполнителе.",
        openapi="Не заменять test/retry/prompt обычным LaunchMacro и не убирать трассу из контракта. Это уменьшит proto, но изменит обещанное поведение API.",
        compromise="Если исполнитель не подтверждает изоляцию теста, testRule не объявляется доступным.",
    ),
    obstacle(
        "П-09", "Расписания, особые дни, режимы и окна",
        "Все операции schedules, day-groups, modes и maintenance-windows.",
        "Сервер вычисляет расписания в timezone системы, каскады сохраняют ссылки, а режимы имеют одну версию снимка (`/home/roman/Work/consolem/api/BACKEND.md:162`, `/home/roman/Work/consolem/api/BACKEND.md:165`).",
        "TimeZoneManager хранит TimeZone и TZInterval (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:10`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:161`). Полный инвентарь не содержит DayGroup, ObjectMode и MaintenanceWindow.",
        "TimeZone не содержит kind/week/cycle/dates/astro/overrides/valid/owner/builtin. GenericSettings сделал бы бакенд вторым владельцем и не вычислял бы режим. Плоская модель также потеряла бы DayGroup.rules и nullable-поля режимов.",
        "Разные вычислители W2C и NGP выберут разные режимы в один момент, а неполный proto не сможет вернуть исходный документ.",
        "Дополнить TimeZone всеми вариантами Schedule и добавить AutomationLibraryService с типизированными DayGroup.rules, ObjectMode.off/builtin, ModeCurrent.source/until/by и MaintenanceWindow.rule_scope. Вычисление выполняет сервер.",
        "TimeZone.config_etag и полные поля Schedule; CAS; AutomationLibrary.proto с presence/oneof для null и deprecated-полей.",
        "Week/cycle/dates/astro со всеми координатами; range/ord; valid/owner/builtin; off/builtin; null против пустого списка; удаление связей; ручной режим до срока.",
        "Отсутствие моделей подтверждено полным инвентарём proto, включая TimeZonesManager (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:10`); новые контракты предложены.",
        openapi="Не переносить основные данные в GenericSettings и не вычислять режим в WebUI. Это сократит NativeBL только ценой второго владельца и разного поведения бакендов.",
    ),
    obstacle(
        "П-10", "Права, группы пользователей и учётки потоков",
        "getAccess, applyAccess, listAccessGroups, listStreamAccounts, createStreamAccount, patchStreamAccount, deleteStreamAccount, resetStreamAccountPassword, syncCatalog.",
        "Снимок прав применяется атомарно с единой версией. dryRun не пишет, retryClusters повторяет только распространение. Группа пользователей не совпадает с ролью. Пароль возвращается один раз (`/home/roman/Work/consolem/api/BACKEND.md:220`, `/home/roman/Work/consolem/api/BACKEND.md:238`).",
        "SecurityService читает и меняет пользователей, роли, LDAP и разные семейства permissions (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:20`). StartLDAPSynchronization существует. RPC учёток потоков в инвентаре нет.",
        "Отдельные RPC не образуют транзакцию Access. Отдельной модели UserGroup нет. UserGroup.source является nullable-объектом каталога, а rolesUntil — nullable date.",
        "Частичный apply создаёт непредсказуемый доступ, а потеря source меняет состояние синхронизации группы.",
        "Добавить UserGroup и SecurityService.ApplyConfig с expected_security_etag, dry_run и retry_clusters. Создать StreamAccountService. Историю apply/cell хранить в бакенде без секретов.",
        "ApplyConfig с dryRun/retryClusters и AccessSnapshot; ListUserGroups с типизированным UserGroupSource; StreamAccountService. Старые RPC сохраняются.",
        "Отказ одной части откатывает локальный apply; dryRun возвращает applied=false/access=null; retryClusters при пустом changes; stale version; SELF_LOCKOUT; LDAP source; одноразовый пароль.",
        "Раздельные RPC и отсутствие учёток подтверждены. Атомарный контракт предложен.",
        openapi="Не разбивать applyAccess на независимые HTTP-записи и не отождествлять UserGroup с Role. Оба упрощения меняют атомарность или смысл прав.",
        compromise="notApplied допускается только для последующего распространения роли по кластерам, а не для частичной локальной записи.",
    ),
    obstacle(
        "П-11", "Настройки и журнал",
        "getSettings, patchSettings, listJournal.",
        "Settings возвращает только известные значения и единую версию. Journal сохраняет фильтры и признаки неполноты (`/home/roman/Work/consolem/api/BACKEND.md:139`).",
        "NTP, TimeZone, PasswordPolicy и Logic config имеют отдельные RPC (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:106`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:248`). EventHistory поддерживает фильтры (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/EventHistory.proto:206`).",
        "Значения mail.smtp/mail.hook и alarms.domain не имеют однозначного подтверждённого источника. Единого CAS снимка нет. Журнал требует слияния узлов.",
        "Постоянная заглушка исказит конфигурацию, а неверный курсор потеряет события.",
        "Сопоставить известные ключи с реальными сервисами. Владелец отвечает на Q-01. После ответа определить состав снимка и CAS. Журнал сливать по (occurredAt,id) с подписанным курсором.",
        "CAS настроек и предметные поля Q-01 определяются после ответа владельца.",
        "Round-trip каждого ключа; stale If-Match без частичной записи; фильтры; дубликаты узлов; усечение и права.",
        "Источники ntp/sec/events/alarms подтверждены proto. Остальное остаётся открытым вопросом.",
        openapi="Возможное уточнение состава Settings рассматривается только после Q-01. Удаление непонятных полей до подтверждения их смысла сломало бы совместимость с W2C.",
        compromise="getSettings и patchSettings не объявляются готовыми до ответа владельца; неизвестные значения не заполняются постоянными строками.",
    ),
    obstacle(
        "П-12", "Ассистент и потоковый ход",
        "assistTurn; AssistTurnRequest, AssistEvent, AssistPlanItem и AssistWorld.",
        "Ход возвращает SSE с progress и одним terminal событием, ничего не пишет сам и не передаёт секреты модели (`/home/roman/Work/consolem/api/BACKEND.md:204`, `/home/roman/Work/consolem/api/BACKEND.md:232`).",
        "W2C задаёт read-only инструменты, проверку плана и запись человеком (`/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.7-backend.norms.md:30`, `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.13-backend.norms.md:152`). NativeBL не предоставляет модель.",
        "Нужно выбрать модель и проверять смысл плана, а не только JSON. Новый AssistWorld содержит kinds+units вместо старых предметных коллекций.",
        "Правдоподобный неверный план опаснее отказа. Прямая запись моделью нарушила бы контракт.",
        "Перенести харнесы W2C на универсальные проекции, закрыть read-only инструменты и детерминированно проверять план по свежему чтению. WebUI применяет план отдельными операциями с версиями.",
        "Не требуется: ассистент использует проекции бакенда. Размещение модели определяет Q-02.",
        "Terminal события; отказ непроверенного плана; несанкционированные цели; отсутствие секретов; применение человеком; новые UnitKind и Unit.",
        "Правила W2C подтверждены документацией. Выбор модели и эксплуатационные параметры неизвестны.",
        openapi="Не разрешать модели прямую запись и не передавать ей секреты ради упрощения NativeBL. NativeBL здесь не является владельцем работы.",
        compromise="До Q-02 можно проверять транспорт на стенде, но нельзя объявлять продуктовую готовность ассистента.",
    ),
    obstacle(
        "П-13", "Сценарии между камерами и их состояние",
        "getScenarios, putScenarios, getScenariosStatus.",
        "Документ хранится целиком с одной версией, а состояние приходит из исполнителя и не меняет version (`/home/roman/Work/consolem/api/BACKEND.md:190`).",
        "MacroConfig хранит условия и действия с access points (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:801`). ChangeMacros изменяет их.",
        "Нужно отличать сценарии от Rule и получать фактический статус. ChangeMacros не имеет CAS.",
        "Смешение моделей меняет автоматизацию, а синтетический watching скрывает неисправность.",
        "Помечать сценарии метаданной MacroConfig, заменять документ с CAS и добавить GetScenarioStatus.",
        "CAS макросов и новый GetScenarioStatus.",
        "Полная замена со stale 412; member/ref round-trip; статус двух кластеров; отказ одного; пульс не меняет версию.",
        "Хранение на MacroConfig предложено по подтверждённой модели. Runtime статус требует нового RPC.",
    ),
    obstacle(
        "П-14", "Тестовый стенд",
        "testReset, testClock, testEvent, testStreamElsewhere, testPutKind.",
        "Пять test-support операций нужны только стенду и не входят в продуктовый NativeBL (`/home/roman/Work/consolem/api/BACKEND.md:289`).",
        "OpenAPI описывает наборы, часы, события, второй экземпляр и изменение реестра видов (`/home/roman/Work/consolem/api/BACKEND.md:293`, `/home/roman/Work/consolem/api/BACKEND.md:297`).",
        "Нельзя сбрасывать продуктовый домен или останавливать его часы. testPutKind меняет только реестр стенда.",
        "Тест мог бы удалить реальную конфигурацию или дать ложное подтверждение нового вида.",
        "Поднять отдельный NGP стенд, fixture loader, виртуальный планировщик, генератор событий, реестр потоков и реестр видов. Продуктовый профиль возвращает TEST_SUPPORT_OFF.",
        "Продуктовый NativeBL не меняется.",
        "Сброс fixture; fixturePatch; actAs; ровный сдвиг часов; события без смены version; 404 старого clientId; kinds.changed после testPutKind.",
        "Требования подтверждены контрактом. Проект стенда предложен.",
        compatibility="Тестовый API изолирован и не расширяет права продуктового контура.",
    ),
    obstacle(
        "П-15", "Удержание записей через защищённые отметки",
        "createUnitHold, listUnitHolds, deleteHold, verifyHold; Hold и HoldState.",
        "Hold защищает интервал от перезаписи и показывает фактическое состояние каждой связанной записи. Обычная отметка не даёт такой гарантии (`/home/roman/Work/consolem/api/BACKEND.md:177`).",
        "Bookmark уже содержит protection и ArchiveBinding (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/bookmarks/Bookmark.proto:70`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/bookmarks/Bookmark.proto:127`). Реализация принудительно ставит NOT_PROTECTED при создании и обновлении (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/BookmarkService.cpp:2187`, `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/BookmarkService.cpp:2221`).",
        "Проблема находится в реализации, а не в отсутствии proto-модели. Запуск scheduler защиты закомментирован около BookmarkService.cpp:1063 (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/BookmarkService.cpp:1063`).",
        "Если представить обычную отметку как Hold, архив сможет перезаписать нужный интервал.",
        "Исправить BookmarkService: сохранять PROTECTED, запускать существующий механизм защиты и читать ArchiveBinding. Новый HoldService не нужен.",
        "Только реализация BookmarkService. List/Get/Delete используют существующие RPC.",
        "После создания интервал действительно защищён; trulyProtectedRange; частичная ошибка записи; снятие защиты не стирает запись; обычные отметки не меняются.",
        "Ограничение подтверждено исходным кодом BookmarkService (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/BookmarkService.cpp:2187`). Минимальное исправление предложено без нового proto.",
        openapi="Не объявлять Hold обычной отметкой и не убирать состояние защиты. Это скроет отсутствие гарантии, а не сократит работу.",
        compatibility="Proto и существующие клиенты Bookmark не меняются. Исправление затрагивает только запросы с protection=PROTECTED.",
    ),
    obstacle(
        "П-16", "Остановка фактического поиска устройств",
        "stopDiscovery; состояние Discovery и кандидаты.",
        "После stopped новых находок нет, прежние кандидаты сохраняются, а итог читается через GET (`/home/roman/Work/consolem/api/README.md:75`).",
        "DiscoveryService предоставляет DiscoverNode и GetNodeDiscoveryProgress, но не StopNodeDiscovery (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/discovery/Discovery.proto:74`). Обработчик прогресса при отмене контекста только выходит из цикла чтения (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DiscoveryService.cpp:296`).",
        "Отмена подписки не отменяет сам поиск. Журнал бакенда не может превратить закрытие SSE в фактическое stopped.",
        "Клиент получит ложное подтверждение, а фоновый поиск продолжит находить устройства.",
        "Добавить StopNodeDiscovery у владельца DiscoverNode. Бакенд вызывает его, ждёт PROGRESS_STATE_INTERRUPTED и только затем помечает поиск stopped.",
        "Новый DiscoveryService.StopNodeDiscovery и реализация отмены владельца.",
        "Остановить идущий поиск; дождаться INTERRUPTED; проверить отсутствие новых находок; повтор; сохранение кандидатов; независимость второго наблюдателя.",
        "Отсутствие stop RPC и поведение отмены подписки подтверждены proto и кодом (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DiscoveryService.cpp:328`).",
        openapi="Не менять OpenAPI и не объявлять stopped после закрытия чтения прогресса. Это разные действия.",
    ),
]

OPENAPI_ALTERNATIVES = [
    {"id": "A-01", "title": "Убрать If-Match или считать версию хэшем ответа", "decision": "Отклонить", "effect": "Не сокращает предметную запись и убирает защиту от гонок. A→B→A снова даст прежний хэш.", "stage": "Нельзя принимать даже временно как полную поддержку."},
    {"id": "A-02", "title": "Разделить applyAccess на независимые записи", "decision": "Отклонить", "effect": "Уменьшит один новый RPC, но разрешит частично применённый снимок прав и нарушит атомарность.", "stage": "Существующие RPC можно использовать только внутри атомарного владельца, не как последовательную эмуляцию."},
    {"id": "A-03", "title": "Хранить DayGroup, Modes и окна в GenericSettings", "decision": "Отклонить", "effect": "Уберёт AutomationLibraryService, но создаст второго владельца конфигурации и потребует отдельного вычислителя режима.", "stage": "Не использовать как временную схему: миграция и прямые изменения NGP сделают её дороже."},
    {"id": "A-04", "title": "Отождествить UserGroup и Role", "decision": "Отклонить", "effect": "Сократит модель SecurityService, но изменит назначение прав и состав участников.", "stage": "Недопустимо."},
    {"id": "A-05", "title": "Заменить постоянный ArchiveWatch конечным VMDA query", "decision": "Отклонить", "effect": "Уберёт новый сервис, но обход завершится после первого запроса и не восстановится после перезапуска.", "stage": "На ранней стадии watch не объявляется в capabilities."},
    {"id": "A-06", "title": "Свести test/retry/prompt к LaunchMacro", "decision": "Отклонить", "effect": "Уберёт runtime RPC, но тест выполнит реальные действия, retry повторит успешные шаги, а prompt не продолжит ожидание.", "stage": "Сначала реализовать обычные Rule; test/retry/prompt остаются скрыты до готовности."},
    {"id": "A-07", "title": "Заменить Archive Fetch вызовом CreateReaderEndpoint", "decision": "Отклонить", "effect": "Существующий RPC читает поток и не копирует интервал в целевой архив.", "stage": "fetchUnitArchive остаётся недоступным до N-12."},
    {"id": "A-08", "title": "Представить Hold обычной отметкой", "decision": "Отклонить", "effect": "Уберёт исправление BookmarkService, но запись останется незащищённой от перезаписи.", "stage": "Обычные bookmarks выпускаются отдельно; holds ждут N-13."},
    {"id": "A-09", "title": "Вернуть отдельные CRUD для каждого вида оборудования", "decision": "Отклонить", "effect": "Увеличит число проекций и повторит одинаковую работу ConfigurationService под разными именами.", "stage": "Сохранить универсальные /kinds и /units."},
    {"id": "A-10", "title": "Перенести вычисление ModeCurrent в WebUI", "decision": "Отклонить", "effect": "Уберёт RPC, но разные клиенты и бакенды смогут вычислить разные режимы для одного времени.", "stage": "GetModeCurrent остаётся серверным."},
    {"id": "A-11", "title": "Объявлять только готовые operations и features", "decision": "Принять для поэтапного выпуска", "effect": "Не меняет схемы и не сокращает целевую работу, но позволяет выпускать независимые части без ложных обещаний.", "stage": "capabilities и UnitKind.capabilities обновляются только после сквозных проверок; это не критерий полного перехода."},
    {"id": "A-12", "title": "Изменить состав Settings до ответа владельца", "decision": "Отложить", "effect": "Может упростить CAS только после подтверждения смысла mail.* и alarms.domain. До этого удаление полей будет необоснованным.", "stage": "Q-01 предшествует решению; getSettings/patchSettings пока open."},
]

OPEN_QUESTIONS = [
    {
        "id": "Q-01", "operations": "getSettings, patchSettings",
        "owner": "Владельцы DomainSettings, почтовых уведомлений и общей модели consolem",
        "question": "Каков точный смысл mail.smtp/mail.hook и alarms.domain, и какая группа настроек входит в единый CAS снимка?",
        "why": "OpenAPI объявляет строки и список кодов, но не связывает их с одним RPC. Нельзя назначить источник по имени поля.",
        "recommendation": "Подтвердить владельца каждого ключа и состав снимка. Известные настройки проецировать по существующим сервисам, неизвестные не заполнять.",
        "evidence": OPENAPI+":9994",
    },
    {
        "id": "Q-02", "operations": "assistTurn",
        "owner": "Владелец ассистента, безопасности и вычислительной инфраструктуры",
        "question": "Какая модель и размещение допустимы для харнесов, и какой предметный охват проверки плана требуется в первом продуктовом выпуске?",
        "why": "NativeBL не содержит модель. Качество проверки и пределы контекста нельзя вывести из proto.",
        "recommendation": "Использовать read-only инструменты W2C на проекциях kinds+units, затем расширять охват после мутантов и сквозных проверок.",
        "evidence": "/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.13-backend.norms.md:152",
    },
]

NATIVE_CHANGES = copy.deepcopy(_previous.NATIVE_CHANGES)
by_id = {item["id"]: item for item in NATIVE_CHANGES}
import json
_OPENAPI_INVENTORY = json.loads((OLD_DIR / "openapi-inventory.json").read_text())

def openapi_schema(name):
    item = next(value for value in _OPENAPI_INVENTORY["schemas"] if value["name"] == name)
    return OPENAPI + f":{item['line']}"

OPEN_QUESTIONS[0]["evidence"] = openapi_schema("Settings")
by_id["N-07"]["evidence"] = openapi_schema("StreamAccount")
by_id["N-11"]["evidence"] = openapi_schema("Relay")
by_id["N-01"] = {
    "id": "N-01", "title": "CAS и атомарная запись составного Unit",
    "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto; новый UnitAggregate.proto",
    "reason": "Независимые CAS в ConfigurationService, GroupManager, DomainManager и ArchiveService не исключают частичную запись: конфликт следующего сервиса наступит после записи предыдущего. Fanout ChangeConfig также требует общей координации версий между узлами.",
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
}
message UnitAggregateChangeRequest {
  ChangeConfigRequest config = 1;
  repeated GroupMembershipChange memberships = 2;
  repeated NodeMove node_moves = 3;
  repeated VolumeResize volume_resizes = 4;
  repeated GroupVersion expected_group_versions = 5;
  string expected_domain_etag = 6;
  repeated VolumeVersion expected_volume_versions = 7;
}
message UnitAggregateChangeResponse {
  ChangeConfigResponse config = 1;
  string aggregate_etag = 2;
}
// В ConfigurationService:
rpc ChangeUnitAggregate(UnitAggregateChangeRequest)
    returns (UnitAggregateChangeResponse);''',
    "implementation": "ChangeConfig с expected_config_etags достаточен только для записи одного владельца. ChangeUnitAggregate направляет владельцу всей внешней записи все изменения и ожидаемые версии. Владелец проверяет их в одной транзакции и атомарно фиксирует все части. Координатор распространяет ожидания на узлы и не допускает Commit подмножества. Если пакет затрагивает только ConfigurationService, используется расширенный ChangeConfig без нового RPC.",
    "operations": "createUnits, patchUnit, deleteUnit, moveUnit, putUnitRecordingTarget, deleteObjects и универсальные шаги createOperation.",
    "evidence": PROTO+"config/ConfigurationService.proto:199",
}
by_id["N-02"] = {
    "id": "N-02", "title": "Доменный жизненный цикл и проверка узлов",
    "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto",
    "reason": "Существующие RPC не закрывают изменение и удаление домена, проверку кандидатов и CAS fingerprint. Бакенд не владеет доменом.",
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
message ProbeNodesRequest { repeated string addresses = 1; }
message ProbeNodesResponse { repeated ProbeNodeResult items = 1; }
message ProbeNodeResult {
  string address = 1;
  string outcome = 2;
  string fingerprint = 3;
  string error = 4;
}
// В DomainManager:
rpc ConfigureDomain(ConfigureDomainRequest) returns (ConfigureDomainResponse);
rpc DeleteDomain(DeleteDomainRequest) returns (DeleteDomainResponse);
rpc ProbeNodes(ProbeNodesRequest) returns (ProbeNodesResponse);
// EnumerateNodesResponse дополняется: string domain_etag = 4;
// AddNodeRequest дополняется:
// string expected_fingerprint = 3;
// string expected_domain_etag = 4;
// DropNodeRequest дополняется:
// string expected_fingerprint = 2;
// string expected_domain_etag = 3;''',
    "implementation": "ConfigureDomain меняет представление с CAS. DeleteDomain атомарно переносит содержимое move_to и удаляет домен. ProbeNodes только проверяет кандидатов и возвращает fingerprint. AddNode/DropNode проверяют ожидания до изменения.",
    "operations": "runKindAction для probe серверов; createUnits, patchUnit, deleteUnit и moveUnit для доменов и серверов.",
    "evidence": PROTO+"domain/DomainManager.proto:9",
}
by_id["N-03"]["operations"] = "createUnits, patchUnit, deleteUnit и deleteObjects при изменении folders/membership."
by_id["N-04"] = {
    "id": "N-04", "title": "Макросы, состояние правил и типизированные запуски",
    "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto; LogicService.proto",
    "reason": "ChangeMacros не имеет CAS. MacroConfig не хранит все внешние поля, а MacroEvent не содержит events/checks/steps и RuleStatus. LaunchMacro не выражает test/retry/prompt/status.",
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
  google.protobuf.StringValue role_id = 2;
  int32 timeout_ms = 3;
  int32 default_branch = 4;
  map<int32, MacroRule> yes_rules = 5;
  map<int32, MacroRule> no_rules = 6;
}
message MacroEscalateLevel {
  google.protobuf.StringValue role_id = 1;
  string via = 2; // client | tg | email
  int32 wait_min = 3;
}
message MacroEscalateRule {
  repeated MacroEscalateLevel levels = 1;
  string stop = 2; // ack | reset
}
// MacroRule.oneof type дополняется ask и escalate.
message MacroVersion { string macro_id = 1; string config_etag = 2; }
// ChangeMacrosRequest:
repeated MacroVersion expected_versions = 4;

message MacroState {
  string macro_id = 1;
  string state = 2; // watching | refused | unfit | unchecked | off
  string reason = 3;
  google.protobuf.StringValue mode_id = 4;
  google.protobuf.StringValue window_id = 5;
}
message GetMacroStatesRequest { repeated string macro_ids = 1; }
message GetMacroStatesResponse { repeated MacroState items = 1; }
message MacroMessage {
  string code = 1;
  google.protobuf.Struct params = 2;
}
message MacroRunEvent {
  string source = 1;
  string event = 2;
  google.protobuf.Struct match = 3;
  google.protobuf.StringValue device_id = 4;
  google.protobuf.Timestamp at = 5;
}
message MacroRunCheck {
  string code = 1;
  google.protobuf.Struct params = 2;
  bool ok = 3;
  MacroMessage reason = 4; // отсутствие сообщения = null
}
message MacroRunStep {
  string path = 1;
  google.protobuf.StringValue device_id = 2;
  MacroAction action = 3; // отсутствие сообщения = null
  MacroMessage label = 4;
  bool control = 5;
  bool skip = 6;
  string state = 7; // ok | fail | skip | would | waiting
  MacroMessage reason = 8;
  MacroMessage note = 9;
  uint32 depth = 10;
}
message MacroRun {
  string id = 1;
  google.protobuf.StringValue rule_id = 2;
  google.protobuf.Timestamp at = 3;
  string by = 4; // event | sched | manual | test
  bool log_only = 5;
  repeated string source_device_ids = 6;
  repeated MacroRunEvent events = 7;
  repeated MacroRunCheck checks = 8;
  repeated MacroRunStep steps = 9;
  string result = 10; // ok | part | fail | skip | watch | waiting
  string client_id = 11;
}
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
message ListMacroRunsRequest {
  string macro_id = 1;
  int32 page_size = 2;
  string page_token = 3;
}
message ListMacroRunsResponse {
  repeated MacroRun items = 1;
  string next_page_token = 2;
}
message GetMacroRunRequest { string fire_id = 1; }
message MacroPrompt {
  string id = 1;
  string macro_id = 2;
  string fire_id = 3;
  string step = 4;
  string kind = 5;
  google.protobuf.StringValue role_id = 6;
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
  string phase = 2;
  string reason = 3;
  google.protobuf.Timestamp since = 4;
  uint32 asked = 5;
  uint32 performed = 6;
  uint32 refused = 7;
  uint32 expired = 8;
  uint32 unknown = 9;
  bool holding = 10;
  uint32 decided_without = 11;
}
message ScenarioStatusResponse { repeated ScenarioStatus items = 1; }
// В LogicService:
rpc TestMacro(TestMacroRequest) returns (MacroRun);
rpc RetryMacro(RetryMacroRequest) returns (MacroRun);
rpc ListMacroRuns(ListMacroRunsRequest) returns (ListMacroRunsResponse);
rpc GetMacroRun(GetMacroRunRequest) returns (MacroRun);
rpc GetMacroStates(GetMacroStatesRequest) returns (GetMacroStatesResponse);
rpc ListMacroPrompts(ListMacroPromptsRequest) returns (ListMacroPromptsResponse);
rpc AnswerMacroPrompt(AnswerMacroPromptRequest) returns (google.protobuf.Empty);
rpc GetScenarioStatus(GetScenarioStatusRequest) returns (ScenarioStatusResponse);''',
    "implementation": "CAS проверяется до изменения MacroConfig. GetMacroStates вычисляет watching/refused/unfit/unchecked/off и причины по фактическому исполнителю. MacroRun хранит полную типизированную трассу и восстанавливается после перезапуска. TestMacro не вызывает реальные действия. RetryMacro повторяет только failed. Prompt принимает первый ответ и продолжает запуск.",
    "operations": "listRules, getRule, listRuleFires, runRule, createRule, putRule, updateRules, reorderRules, testRule, retryRuleFire, listRulePrompts, answerRulePrompt, getScenarios, putScenarios, getScenariosStatus и удаление правил.",
    "evidence": PROTO+"events/Events.proto:1209",
}
by_id["N-05"] = {
    "id": "N-05", "title": "Полная библиотека автоматизации",
    "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto; новый logic/AutomationLibrary.proto",
    "reason": "TimeZone хранит только id/name/intervals. OpenAPI требует типизированные week/cycle/dates/astro/overrides/valid/owner, правила DayGroup, режимы и nullable-поля. GenericSettings создал бы второго владельца.",
    "diff": '''enum ScheduleKind {
  SCHEDULE_KIND_UNSPECIFIED = 0;
  SCHEDULE_ALWAYS = 1;
  SCHEDULE_NEVER = 2;
  SCHEDULE_WEEK = 3;
  SCHEDULE_CYCLE = 4;
  SCHEDULE_DATES = 5;
  SCHEDULE_ASTRO = 6;
}
message TimeInterval { string from = 1; string to = 2; }
message DayIntervals { repeated TimeInterval items = 1; }
message ScheduleValid { string from = 1; string to = 2; }
message ScheduleCycle {
  uint32 length = 1;
  string start = 2;
  repeated DayIntervals days = 3;
}
message ScheduleDate {
  string date = 1;
  repeated TimeInterval intervals = 2;
}
message AstroSchedule {
  string window = 1; // day | night
  int32 offset_start_min = 2;
  int32 offset_end_min = 3;
  double lat = 4;
  double lon = 5;
  double utc_offset_hours = 6;
}
message ScheduleOwner {
  string kind = 1; // maintenanceWindow | rule
  string id = 2;
}
message DayGroupOverride {
  string day_group_id = 1;
  string mode = 2; // none | full | same | custom
  uint32 dow = 3;
  repeated TimeInterval intervals = 4;
}
// TimeZone сохраняет существующие id/name/intervals и получает:
string config_etag = 4;
ScheduleKind kind = 5;
repeated DayIntervals week = 6;
repeated DayGroupOverride overrides = 7;
ScheduleValid valid = 8;
ScheduleCycle cycle = 9;
repeated ScheduleDate dates = 10;
AstroSchedule astro = 11;
ScheduleOwner owner = 12; // отсутствие сообщения = null
bool builtin = 13;
message TimeZoneVersion { string id = 1; string config_etag = 2; }
// ChangeTimeZonesRequest:
repeated TimeZoneVersion expected_versions = 7;

message DayGroupRule {
  string type = 1; // range | ord
  string from = 2;
  string to = 3;
  bool yearly = 4;
  oneof nth {
    uint32 nth_number = 5;
    bool nth_last = 6;
  }
  uint32 dow = 7;
  uint32 month = 8;
}
message DayGroup {
  string id = 1;
  string name = 2;
  repeated DayGroupRule rules = 3;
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
message ModeOff {
  bool all = 1;
  repeated string rule_ids = 2;
}
message ObjectMode {
  string id = 1;
  string name = 2;
  google.protobuf.StringValue schedule_id = 3;
  string system = 4; // deprecated string, не bool
  google.protobuf.StringValue color = 5;
  ModeOff off = 6;
  bool builtin = 7;
}
message Modes {
  repeated ObjectMode items = 1;
  google.protobuf.StringValue otherwise = 2; // deprecated nullable
  string version = 3;
}
message GetModesRequest {}
message ChangeModesRequest {
  Modes modes = 1;
  string expected_version = 2;
}
message ManualMode {
  google.protobuf.StringValue mode_id = 1;
  google.protobuf.Timestamp until = 2; // presence отличает null
}
message ModeCurrent {
  google.protobuf.StringValue mode_id = 1;
  ManualMode manual = 2; // deprecated nullable
  string source = 3; // schedule | manual
  google.protobuf.Timestamp until = 4;
  string by = 5;
}
message GetModeCurrentRequest {}
message SetModeCurrentRequest { ManualMode manual = 1; }
message RuleIds { repeated string items = 1; }
message MaintenanceWindow {
  string id = 1;
  string name = 2;
  string schedule_id = 3;
  oneof rule_scope {
    bool all_rules = 4; // true соответствует OpenAPI null
    RuleIds selected_rules = 5;
  }
  bool enabled = 6;
  string version = 7;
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
}''',
    "implementation": "Владелец хранит все варианты Schedule без преобразования их в плоские интервалы. Он вычисляет режим в timezone системы, сохраняет deprecated-поля для совместимости и различает null, пустой список и отсутствие через presence/oneof. Каскады и проверка пересечений выполняются до Commit.",
    "operations": "listSchedules, createSchedule, getSchedule, putSchedule, deleteSchedule, все day-groups, modes и maintenance-windows.",
    "evidence": openapi_schema("Schedule"),
}
by_id["N-06"] = {
    "id": "N-06", "title": "Атомарное применение прав и группы пользователей",
    "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto",
    "reason": "Раздельные ChangeConfig и Set*Permissions не образуют единую транзакцию Access. Apply должен поддерживать dryRun и retryClusters, а UserGroup.source и rolesUntil имеют nullable/structured смысл.",
    "diff": '''message ApplyConfigRequest {
  ChangeConfigRequest config = 1;
  map<string, GlobalPermissions> global = 2;
  repeated RoleBasedGroupsPermissions groups = 3;
  map<string, ObjectsPermissions> objects = 4;
  map<string, MacrosAccess> macros = 5;
  repeated StreamGrant stream_grants = 6;
  repeated UserGroup user_groups = 7;
  string expected_security_etag = 8;
  bool dry_run = 9;
  repeated string retry_clusters = 10;
}
message ApplyConfigResponse {
  string security_etag = 1;
  repeated ClusterApplyError not_applied = 2;
  bool applied = 3;
  AccessSnapshot access = 4; // отсутствие при dryRun = null
  uint32 clusters = 5;
}
message UserGroupSource {
  string catalog_id = 1;
  string dn = 2;
  string kind = 3; // group | ou
  string status = 4; // ok | err | run | never
  google.protobuf.Timestamp at = 5; // presence отличает null
  string message = 6;
}
message UserGroup {
  string id = 1;
  string name = 2;
  string comment = 3;
  repeated string member_ids = 4;
  repeated string role_ids = 5;
  google.protobuf.StringValue roles_until = 6; // date или null
  UserGroupSource source = 7; // отсутствие = null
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
    "implementation": "ApplyConfig проверяет весь diff и права. dry_run возвращает applied=false и access=null без записи. Обычный apply атомарно меняет локальный снимок. retry_clusters повторяет только распространение на названные кластеры при пустом diff и не меняет локальный снимок повторно.",
    "operations": "getAccess, listAccessGroups, applyAccess и каскады streamGrants.",
    "evidence": openapi_schema("AccessApplyRequest"),
}
by_id["N-08"] = {
    "id": "N-08", "title": "Условное изменение размера тома",
    "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto",
    "reason": "Resize не принимает ожидаемый размер. Поле должно иметь presence, иначе отсутствие неотличимо от ожидаемого нулевого размера.",
    "diff": '''message ResizeRequest {
  string access_point = 1;
  string volume_id = 2;
  uint64 new_size = 3;
  optional uint64 expected_old_size = 4;
}''',
    "implementation": "Перед Resize сравнить текущий размер с expected_old_size и вернуть FAILED_PRECONDITION без вызова стирания. Отсутствие optional-поля сохраняет прежнее поведение. Составной Unit использует агрегатный RPC из N-01.",
    "operations": "patchUnit и шаги операций, меняющие размер ArchiveVolume.",
    "evidence": PROTO+"archive/ArchiveSupport.proto:308",
}
by_id["N-09"] = {
    "id": "N-09", "title": "Постоянный обход архива",
    "files": "Новый BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/ArchiveWatchService.proto",
    "reason": "ExecuteQueryTyped конечен и не хранит задачу обхода. Watch.params является строкой, а внешний перечень требует страниц.",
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
  string params = 7;
  DetectorZone mask = 8; // отсутствие = null
  google.protobuf.StringValue archive_id = 9;
  uint32 pre_sec = 10;
  uint32 post_sec = 11;
  uint32 join_sec = 12;
  google.protobuf.Timestamp through = 13; // presence отличает null
  uint64 overrun_sec = 14;
  string version = 15;
  repeated string alarms = 16;
  repeated string labels = 17;
}
message DetectorZone {
  string shape = 1;
  repeated primitive.Point points = 2;
}
message ListWatchesRequest {
  string domain = 1;
  int32 page_size = 2;
  string page_token = 3;
}
message ListWatchesResponse {
  repeated ArchiveWatch items = 1;
  string next_page_token = 2;
}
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
    "implementation": "Сервис хранит задачи, строковые params и курсоры, продолжает обход после перезапуска и возвращает непрозрачные страницы. through/overrunSec — наблюдение и не меняют version.",
    "operations": "listArchiveWatches, createArchiveWatch, patchArchiveWatch, deleteArchiveWatch.",
    "evidence": openapi_schema("ArchiveWatch"),
}
by_id["N-10"] = {
    "id": "N-10", "title": "Задание и типизированный результат сканирования",
    "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/Query.proto; VMDA.proto",
    "reason": "QueryDescription не покрывает все критерии. ExecuteQueryResponse содержит только intervals/progress/origin и не может заполнить end/covered/asked/events/partial/why.",
    "diff": '''// QueryDescription дополняется без изменения существующего oneof query:
string detector_kind = 25;
string detector_params = 26;
repeated string alarm_kinds = 27;
repeated string labels = 28;
// ExecuteQueryTypedRequest:
string job_id = 7;
// ExecuteQueryResponse дополняется последним кадром:
QueryJobResult result = 4;
message QueryJobResult {
  string end = 1; // done | failed
  double covered = 2;
  double asked = 3;
  uint64 events = 4;
  repeated string partial = 5;
  string why = 6;
}
message QueryJob {
  string id = 1;
  string device_id = 2;
  string archive_id = 3;
  string detector_kind = 4;
  string from = 5;
  string to = 6;
  string params = 7;
  DetectorZone mask = 8;
  repeated string alarms = 9;
  repeated string labels = 10;
  string state = 11; // running | done | failed
  QueryJobResult result = 12; // отсутствие во время выполнения = null
  string version = 13;
}
message ListQueryJobsRequest {
  string domain = 1;
  int32 page_size = 2;
  string page_token = 3;
}
message ListQueryJobsResponse {
  repeated QueryJob items = 1;
  string next_page_token = 2;
}
// CleanupRequest дополняется:
string job_id = 3;
// В VMDAService:
rpc ListQueryJobs(ListQueryJobsRequest) returns (ListQueryJobsResponse);''',
    "implementation": "Владелец сохраняет job_id, применяет критерии к каждому интервалу и в последнем кадре возвращает фактический QueryJobResult. ListQueryJobs читает устойчивые задачи и результаты. Cleanup с job_id отменяет конкретный скан. Неподдерживаемый detectorKind отклоняется до запуска.",
    "operations": "createArchiveScan, listArchiveScans, deleteArchiveScan и связанный ArchiveScanResult.",
    "evidence": PROTO+"vmda/VMDA.proto:48",
}
by_id["N-12"] = {
    "id": "N-12", "title": "Забор записей из edge в архив",
    "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto",
    "reason": "CreateReaderEndpoint только открывает чтение. Он не назначает целевой архив и не подтверждает копирование интервала.",
    "diff": '''// В ArchiveService:
rpc Fetch(FetchRequest) returns (FetchResponse);
message FetchRequest {
  string source_archive_id = 1;
  string target_archive_id = 2;
  primitive.TimeRange range = 3;
  bool edge_only = 4;
}
message FetchResponse {
  repeated primitive.TimeRange accepted = 1;
  repeated FetchRefusal refused = 2;
}
message FetchRefusal {
  primitive.TimeRange range = 1;
  string reason = 2;
}''',
    "implementation": "Владелец архива проверяет квоту и права, принимает непересекающиеся интервалы и сохраняет задачу копирования. Фактический итог читается из журнала и последующего GetHistory2; accepted не означает завершение.",
    "operations": "fetchUnitArchive.",
    "evidence": PROTO+"archive/ArchiveSupport.proto:90",
}
by_id["N-13"] = {
    "id": "N-13", "title": "Исправление защиты Bookmark",
    "files": "BL/NativeBL/BookmarkService.cpp; существующий bookmarks/Bookmark.proto не меняется",
    "reason": "Proto уже содержит protection и ArchiveBinding, но реализация принудительно назначает NOT_PROTECTED. Новый сервис не нужен.",
    "diff": '''// Существующий контракт сохраняется:
// Bookmark.protection принимает PROTECTED;
// Bookmark.bindings содержит ArchiveBinding;
// ArchiveBinding.status содержит EProtectionStatus.
// Изменяется реализация CreateBookmark/UpdateBookmark и запуск scheduler,
// а не схема RPC.''',
    "implementation": "Не затирать protection при Create/Update. Включить существующий scheduler защиты, сохранить состояние bindings и не менять поведение обычных отметок.",
    "operations": "createUnitHold; listUnitHolds, deleteHold и verifyHold используют исправленную реализацию через существующие RPC.",
    "evidence": SRC+"BookmarkService.cpp:2187",
}
by_id["N-14"] = {
    "id": "N-14", "title": "Остановка поиска устройств",
    "files": "BL/bl.grpc.proto/protos/axxonsoft/bl/discovery/Discovery.proto; BL/NativeBL/DiscoveryService.cpp",
    "reason": "DiscoverNode запускает поиск, а отмена GetNodeDiscoveryProgress только завершает цикл чтения. Без RPC владельца stopDiscovery дал бы ложное подтверждение.",
    "diff": '''message StopNodeDiscoveryRequest { string node = 1; }
message StopNodeDiscoveryResponse {
  EProgressState state = 1; // требуется PROGRESS_STATE_INTERRUPTED
}
// В DiscoveryService:
rpc StopNodeDiscovery(StopNodeDiscoveryRequest)
    returns (StopNodeDiscoveryResponse);''',
    "implementation": "Владелец DiscoverNode отменяет сам поиск, дожидается прекращения новых находок и возвращает INTERRUPTED. Отмена stream прогресса не вызывает StopNodeDiscovery автоматически, потому что другие клиенты могут наблюдать тот же поиск.",
    "operations": "stopDiscovery.",
    "evidence": SRC+"DiscoveryService.cpp:296",
}
NATIVE_CHANGES = [by_id[f"N-{index:02d}"] for index in range(1, 15)]

from project_data import OPERATIONS
OPERATION_PACKAGES = {item["operationId"]: [] for item in OPERATIONS}

def require(operations, *packages):
    for operation in operations.split():
        OPERATION_PACKAGES[operation].extend(packages)
        OPERATION_PACKAGES[operation] = list(dict.fromkeys(OPERATION_PACKAGES[operation]))

require("createUnits patchUnit deleteUnit moveUnit putUnitRecordingTarget deleteObjects", "N-01")
require("runKindAction createUnits patchUnit deleteUnit moveUnit", "N-02")
require("createUnits patchUnit deleteUnit deleteObjects", "N-03")
require("listRules getRule listRuleFires runRule createRule putRule updateRules reorderRules testRule retryRuleFire listRulePrompts answerRulePrompt getScenarios putScenarios getScenariosStatus deleteObjects", "N-04")
require("listSchedules createSchedule getSchedule putSchedule deleteSchedule listDayGroups createDayGroup getDayGroup putDayGroup deleteDayGroup getModes putModes getModeCurrent setModeCurrent listMaintenanceWindows createMaintenanceWindow getMaintenanceWindow putMaintenanceWindow deleteMaintenanceWindow createRule putRule deleteObjects", "N-05")
require("getAccess applyAccess listAccessGroups", "N-06")
require("applyAccess listStreamAccounts createStreamAccount patchStreamAccount deleteStreamAccount resetStreamAccountPassword", "N-07")
require("patchUnit", "N-08")
require("listArchiveWatches createArchiveWatch patchArchiveWatch deleteArchiveWatch", "N-09")
require("createArchiveScan listArchiveScans deleteArchiveScan", "N-10")
require("listRelays getRelay", "N-11")
require("fetchUnitArchive", "N-12")
require("createUnitHold listUnitHolds deleteHold verifyHold", "N-13")
require("stopDiscovery", "N-14")
require("createOperation retryFailedOperation revertOperation redoOperation", "N-01", "N-02", "N-03", "N-04", "N-05", "N-06", "N-07", "N-08", "N-09", "N-10", "N-12", "N-13", "N-14")

STAGES = [
    {"id": "0", "title": "Каркас и машинные карты", "content": "HTTP, cookie/JWT, gRPC TLS, Problem, SSE, отмена; реестр UnitKind/Profile; capabilities по факту.", "depends": "Все 127 маршрутов проходят транспортные проверки. Секреты отсутствуют в логах."},
    {"id": "1", "title": "Чтение универсальной модели", "content": "listKinds/getKind, listUnits/getUnit, getCreatable, getUnitSchema, validateUnits, дерево, права, справочники и лицензии.", "depends": "Новый вид появляется без кода WebUI. Round-trip схем и корректные 404 проходят на реальных драйверах."},
    {"id": "2", "title": "Безопасная запись Unit", "content": "N-01, N-02, N-03, N-08; createUnits, patchUnit, deleteUnit, moveUnit, recordingTarget; журнал операций и повторов.", "depends": "Агрегатная транзакция проходит отказ между сервисами и узлами. CAS-гонки, A→B→A, повторы, перезапуск и каскады проходят."},
    {"id": "3", "title": "Медиа, архив, выгрузка и поиск", "content": "Live/talk/playback, timeline, bookmarks, N-12/N-13/N-14, ExportService, файловый шлюз, SSE и курсоры.", "depends": "PushStream работает через NAT; Fetch копирует; Hold защищает; StopNodeDiscovery прекращает новые находки; выгрузка и Range проходят."},
    {"id": "4", "title": "Правила и библиотека автоматизации", "content": "N-04 и N-05; история, GetMacroStates, MacroRun, test, retry failed, prompt, schedules, DayGroup, Modes и MaintenanceWindow.", "depends": "Полный round-trip и трасса проходят. Изолированный test и точный retry доказаны. Runtime восстанавливается после перезапуска."},
    {"id": "5", "title": "Права и учётки", "content": "N-06 и N-07; Access, UserGroup, StreamAccount, LDAP и история без секретов.", "depends": "Apply атомарен, dryRun ничего не пишет, retryClusters не повторяет локальный diff, пароль возвращается один раз."},
    {"id": "6", "title": "Обход, скан и топология", "content": "N-09, N-10 и N-11; watch/scan/relays; настройки после Q-01.", "depends": "Watch переживает перезапуск, QueryJobResult сообщает covered/partial/why, Cleanup адресует job, топология читается из владельца."},
    {"id": "7", "title": "Взаимозаменяемость W2C и NGP", "content": "W2C обновляет pinned OpenAPI и нормы; ассистент после Q-02; единый набор контрактных и UI-тестов.", "depends": "Все 122 продуктовые операции реализованы на обеих системах. Пять test-support работают только на стенде. WebUI не меняется при смене VMS."},
]
