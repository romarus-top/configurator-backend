import importlib.util
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parent
OLD_DIR = ROOT.parent / "08-работа"
_spec = importlib.util.spec_from_file_location("previous_schema_data", OLD_DIR / "schema_data.py")
_previous = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(_previous)
PROTO = _previous.PROTO
OPENAPI = _previous.OPENAPI
BACKEND = _previous.BACKEND
OLD_BY_NAME = {item["name"]: item for item in _previous.SCHEMAS}


def s(name, source, conversion, kind="existing", evidence=None):
    return {"name": name, "source": source, "conversion": conversion, "kind": kind, "evidence": evidence or []}


NEW_SCHEMAS = [
    s("AccessClass", "UnitKind.access + SecurityService permissions", "class — общий класс доступа; levels — упорядоченные view/edit/admin или специальные уровни; also — дополнительные классы; правила преобразования в Global/Group/Object permissions."),
    s("ActionDescriptor", "AcfaService.Action; ConfigurationService.ResetOperation; предметные действия", "id/label/execution/scope — описание действия; params/result — PropertyDescriptor; right/ruleAction/ruleOnly/ruleRight — правила доступа и автоматизации."),
    s("ArchiveFetchRequest", "Новый ArchiveService.FetchRequest", "archiveId/from/to — владелец и период; edgeOnly — только забор без закрепления; владелец проверяет квоту.", "native", [PROTO+"archive/ArchiveSupport.proto:90"]),
    s("ArchiveFetchResult", "Новый ArchiveService.FetchResponse + журнал", "accepted — фактически поданные интервалы; refused — диапазон и reason; итог позже читается из журнала/события.", "native"),
    s("AssistExport", "Проверенный ExportCreate без записи", "Тело — ExportCreate без password/supervisor/idempotencyKey; план ничего не запускает; проверка и запуск — отдельными действиями человека."),
    s("AssistFoundFilter", "Фильтры GET /units", "kinds/implements/q/fields/domainId/status/noFolder/noRecord/noDetector — слова контракта; бакенд отбирает по свежим данным, а не модели."),
    s("AssistLearnLink", "Каталог обучения бакенда/WebUI", "catalog — версия каталога; topic/chapter — существующие устойчивые id; ссылка не содержит URL/команд и не запускается без подходящей версии."),
    s("Bookmark", "bookmarks.Bookmark", "id — id; note — message; occurred/to — range; type — moment/span; cameraId — camera access point; by/at — user_id/timestamp; protection не входит в обычную отметку.", evidence=[PROTO+"bookmarks/Bookmark.proto:127"]),
    s("BookmarkCreate", "BookmarkService.CreateBookmarkRequest", "note/type/occurred/to — Bookmark.message/range; camera — camera_descriptions; protection остаётся NOT_PROTECTED; to у moment отклоняется."),
    s("BookmarkPage", "BookmarkService.ListBookmarksResponse", "items — bookmarks; nextCursor — next_page_token; фильтр окна пересекается с диапазоном отметки."),
    s("Creatable", "ConfigurationService.BatchGetFactories и UnitDescriptor.factory", "items — допустимые дочерние типы; каждый содержит kind, label, schema, actions/events и unitOptions; пустой createParents запрещает отдельное создание."),
    s("EdgeReplicationGap", "События/состояние репликации и журнал", "from/to — границы пропуска; result=queued/done/lost — фактический исход; пропуск не создаётся по времени без подтверждения."),
    s("EdgeReplicationStatus", "ArchiveBinding и состояние репликации исполнителя", "state/lagSec/timeLeft/last/next/bytesToday/gaps/cameras — фактический runtime; excludedCameras не смешиваются с работающими; версия объекта не меняется."),
    s("EventDescriptor", "Domain.DetectorEventInfo; AcfaService.Event; предметные события NativeBL", "id/label/severity/params — событие; right — требуемое право; ends — двухфазность; rule/alarm управляют допуском в правила и настройки тревог."),
    s("Export", "ExportService.Session + State + Result", "id — session.id; state/created/finished — состояние; request — Options; items — части; files — Result.files; retryOf — журнал; supervisor не считается подтверждением.", evidence=[PROTO+"mmexport/ExportService.proto:8"]),
    s("ExportArea", "mmexport.ViewArea", "x/y/w/h — left/top и размеры в долях кадра; валидация 0≤x,y≤1, w,h>0, x+w,y+h≤1."),
    s("ExportCamera", "mmexport.LiveMode.Source/ArchiveMode.Source + Unit.uid", "uid — внешний UUID access_point; area — crop_area; settings — SourceSetting; запись/период — отдельные ExportPart."),
    s("ExportCheck", "Проверка ExportCreate без StartSession", "errors — все ошибки с field/params; files — планируемые файлы; grants — права; запись не создаётся."),
    s("ExportCreate", "mmexport.Options + память ключа", "cameras/periods/format/quality/titles/area — LiveMode/ArchiveMode и настройки; password/supervisor/idempotencyKey — только запрос, в журнал Options попадают без секрета.", evidence=[PROTO+"mmexport/Export.proto:361"]),
    s("ExportFile", "mmexport.Result.File + журнал", "id — path или opaque key; uid — камера; size/timestamps/mime — из File; link не хранится постоянно."),
    s("ExportFileLink", "HTTP-шлюз ExportService.DownloadFile", "url/expiresAt — короткая подписанная ссылка; contentDisposition=attachment и Range выполняет шлюз; локальный путь не раскрывается.", "state"),
    s("ExportGrant", "SecurityService global/object permissions", "allowed/refusal/supervisorRequired — вычисленные права; devices — решения по каждой uid; privacy и supervisor не подменяются паролем."),
    s("ExportPage", "ExportService.ListSessionsResponse", "items — SessionInfo; nextCursor — native next_page_token; порядок определяется владельцем сессий."),
    s("ExportPart", "Элементарный источник ExportService Session", "uid — камера; state/code/progress — ход части; files — связанные File; ошибка части не скрывается общим succeeded."),
    s("ExportPeriod", "primitive.TimeRange/TimeRangeTS", "from/to — start/end timestamps; пересечения и пустой диапазон валидируются до запуска."),
    s("ExportQuality", "mmexport EQuality/EVideoCodec/EAudioCodec/EFrameFrequency", "video/audio/codecs/fps — типизированные настройки StreamSetting; отсутствие означает исходное качество."),
    s("ExportReference", "Допустимые mmexport Options и ограничения адаптера", "formats/qualities/codecs/limits — фактически поддерживаемые типы и значения; features export* объявляются только при полной поддержке."),
    s("ExportTitles", "mmexport.SubtitleInfo/CommonSetting", "mode/details/font/position — subtitle_cast и FontInfo; soft/hard/file различаются по возможностям агента."),
    s("Hold", "Защищённый bookmarks.Bookmark", "id — bookmark.id; deviceId — камера; from/to — range; recordingIds — связанные записи; note — message; state — bindings.status; releasedAt — снятие защиты.", evidence=[PROTO+"bookmarks/Bookmark.proto:127"]),
    s("HoldCreate", "BookmarkService.CreateBookmarkRequest с PROTECTED", "deviceId/from/to/recordingIds/note — камера, диапазон и связи; protection=PROTECTED; повтор ключа объединяет записи, но не стирает заметку.", "native"),
    s("HoldPage", "BookmarkService.ListBookmarksResponse с фильтром защищённых", "items — Hold; nextCursor — native token; отсутствие держателя не скрывается."),
    s("HoldState", "bookmarks.EProtectionStatus и ArchiveBinding", "inProgress/protected/failed/expired — PS_*; trulyProtectedRange сохраняет фактический диапазон."),
    s("HoldVerifyResult", "BookmarkService.GetBookmark + bindings", "state — общий итог; items — состояние по записям; ошибка отдельной записи не исчезает."),
    s("JsonSchema", "ConfigurationService.PropertyDescriptor и ограничения", "type/properties/required/items/enum/minimum/maximum/default/readOnly/writeOnly — тип и constraints; x-* — атрибуты reference/secret/inherit/dependent; unknown type остаётся readOnly.", evidence=[PROTO+"config/PropertyDescriptor.proto:14"]),
    s("KindActionResult", "Результат Discovery.Probe/ArchiveVolume.Probe/DomainManager.ProbeNodes", "result — результат по схеме действия; errors — по адресу/элементу; секреты не возвращаются.", "native"),
    s("KindsList", "Собранный реестр UnitKind и Profile", "items — все виды; profiles — профили; ETag — SHA-256 нормализованного описания; If-None-Match → 304."),
    s("LiveMove", "MediaService.RequestTunnel + реестр раздач", "network — желаемая сеть; labels из результата помогают выбрать; переразмещение закрывает прежние сессии.", "state"),
    s("PlaybackResult", "ArchiveService.CreateReaderEndpoint + playback gateway", "url/from/to/expiresAt/spanId — временный адрес чтения и фактический диапазон; токен остаётся внутри URL."),
    s("PosRawLine", "events.TextEvent", "text — строка; at — occurred; id — идентификатор события; fields — предметные поля без маскировки типов."),
    s("PosRawLines", "EventHistoryService.ReadTextEventsResponse", "items — строки в порядке ответа; truncated/unavailable сохраняют неполноту."),
    s("ProblemError", "Детали схемы/предметной ошибки", "field — JSON Pointer; keyword — слово JSON Schema; message — безопасное описание; params — машинные детали."),
    s("Profile", "Версионируемый реестр общих профилей consolem", "id/version/properties/status/apis — контрактный смысл имени; не копировать NativeBL типы наружу; несовместимое изменение требует новой версии профиля."),
    s("RecordingDays", "ArchiveService.GetCalendarResponse", "days — даты с записью; camera uid и timezone применяются к диапазону запроса."),
    s("Right", "UnitKind apiRights/action/event right + SecurityService", "class/level/operation — требуемое право; параметры right при отказе называют класс и уровень."),
    s("RuleAbort", "logic.MacroAbortRule", "control=abort; прекращает последующие и охватывающие шаги по правилам MacroRule.", evidence=[PROTO+"logic/Macro.proto:786"]),
    s("RuleAfter", "logic.MacroAfterRule", "control=after; sec — timeout; ветви — rules/timeout_rules; ждёт конец предыдущего шага.", evidence=[PROTO+"logic/Macro.proto:774"]),
    s("RuleCheck", "logic.MacroCheckRule", "what=record/safe/armed/online; target/depthSec — RecordCheck/ArmStateCheck; yes/no — success_rules/failure_rules.", evidence=[PROTO+"logic/Macro.proto:729"]),
    s("TalkResult", "MediaService.PushStream + WHEP gateway", "url/token/expiresAt/gateway — адрес отправки микрофона, токен и фактический шлюз; no-store.", "state"),
    s("Text", "Локализованные имена PropertyDescriptor/Action/Event", "key — стабильный ключ словаря; text — fallback; lang — язык; WebUI сначала ищет key."),
    s("TimelinePage", "ArchiveService.GetHistory2/Stream + курсор", "items — интервалы; nextCursor — место продолжения; unavailable — недоступные источники, не пропуски записей.", "state"),
    s("TimelineSpan", "ArchiveService.Interval + ArchiveBinding", "spanId/start/end/archiveId/recordingId/epoch/source/backupOnly/fenced — интервал и его источник; слияние не скрывает пробелы."),
    s("TimelineUnavailable", "Ошибки/недоступность источников ArchiveService", "what/id/reason — вид, объект и причина; не заменять отсутствующим интервалом."),
    s("Unit", "ConfigurationService.UnitDescriptor + DomainService + GroupManager", "uid/kind/parentId/name/domainId — дерево; properties — PropertyDescriptor; secrets — только признак; inherited — источник значения; status — наблюдение; version — config_etag/журнал; folders — membership; capabilities/writable — фактические права и схема.", evidence=[PROTO+"config/ConfigurationService.proto:27"]),
    s("UnitActionRequest", "Параметры ActionDescriptor", "params — JSON по схеме действия; idempotencyKey используется для длительной/небезопасной операции по правилам; секреты только writeOnly."),
    s("UnitActionResult", "Результат предметного действия или Operation", "result — выход по ActionDescriptor.result; operation — ссылка на долгую операцию; ошибки — Problem с params.field."),
    s("UnitBrief", "Краткая проекция Unit", "uid/kind/name/parentId/domainId/version — обязательные поля; subtype — x-ui-category; status/brief — только поля поиска и наблюдения."),
    s("UnitCondition", "Предметные состояния Domain/Acfa/Archive", "code/severity/state/since — условие; link/observed/observedVersion — состояние связи и применения; нет heartbeat — не выдумывать ok."),
    s("UnitCreate", "ConfigurationService.Unit + factory + вложенные children", "kind/parentId/name/properties/folders — новый Unit; children — вложенные UnitCreate; transient поля не сохраняются; id выдаёт сервер.", "native"),
    s("UnitKind", "UnitDescriptor/factory + PropertyDescriptor + Acfa Action/Event + права", "kind/labels/parents/implements/capabilities — типовая модель; schema — JSON Schema; actions/events/access/apiRights — предметные каталоги; setupUi и x-* — данные плагина; schemaPerUnit/shape управляют чтением.", evidence=[PROTO+"config/ConfigurationService.proto:27"]),
    s("UnitMoveRequest", "ChangeConfig parent или DomainManager Add/Drop", "parentId — новый родитель или null; params.fingerprint — подтверждение сервера; moveTo домена передаётся отдельным правилом удаления.", "native"),
    s("UnitStatus", "DomainService и предметные наблюдения NativeBL", "link/observedVersion — связь и применённая версия; observed — фактические размещение и измерения; conditions — UnitCondition; replicationStatus и лаг читаются только у подтверждённого источника.", "state"),
    s("UnitPatch", "ChangeConfig Unit + folders + Resize", "name/folders/properties — Merge Patch; null снимает nullable; readOnly/immutable/transient запрещены по правилам; секреты не читаются.", "native"),
    s("UnitsCreateRequest", "Пакет UnitCreate + память повторов", "idempotencyKey — ключ пакета; items — независимые записи с детьми; ошибки одного не отменяют остальные.", "native"),
    s("UnitsCreateResult", "ChangeConfigResponse + чтение Unit", "done — index и unit; failed — index/code/field; полное дерево созданных детей читается, а не предсказывается.", "native"),
    s("UnitsValidateRequest", "UnitCreate/UnitPatch + контекст валидатора", "items — документы на проверку; mode — create/patch; existing uid и parentId используются для ссылок, запись не происходит."),
    s("UnitsValidateResult", "Результат валидатора", "items — исход по каждой строке; errors — все ProblemError с указателем; валидная строка не получает записанный id."),
]

NEW_BY_NAME = {item["name"]: item for item in NEW_SCHEMAS}

OVERRIDES = {
    "AssistEvent": s("AssistEvent", "События харнеса и проверенных отборов", "type=progress/question/plan/refused/error/answer/found; context непрозрачен; items — uid+patch; rules/export — только план; learn — существующие ссылки; action — действие для человека; terminal событие обязательно."),
    "AssistPlanItem": s("AssistPlanItem", "Проверенный UnitPatch", "uid/version/patch — шаг будущей операции; name — имя объекта; changes — AssistChange; секреты не попадают в diff."),
    "AssistTurnRequest": s("AssistTurnRequest", "Вход универсального харнеса", "text обязателен; context не доверен; secrets отдельно; world содержит kinds+units; тип реплики выбирает бакенд, отдельного kind нет."),
    "AssistWorld": s("AssistWorld", "Снимок универсальных проекций demo", "kinds+units вместо старых devices/folders/servers; остальные ссылки используют uid; секреты отсутствуют; продуктовый backend world отклоняет."),
    "Capabilities": s("Capabilities", "Фактическая карта операций и видов", "operations — реализованные operationId; features — полные возможности; виды/создание/правка — в UnitKind и Unit, а не в старых deviceTypes/writableFields."),
    "Feature": s("Feature", "Возможности предметных API и экспорта", "Объявлять assist/streamGrants/export* только при полной поддержке; старые server/archive/access признаки сохраняют прежний смысл."),
    "OperationItem": s("OperationItem", "Фактический исход шага", "index/uid/state/code/version/createdId — журнал; params.field — JSON Pointer; params.keyword — слово схемы; секреты отсутствуют.", "state"),
    "OperationItemRequest": s("OperationItemRequest", "Универсальный шаг операции", "uid и ровно одно из patch/folders/createUnit/move/action/delete; params по действию; секреты выделяются и не сохраняются.", "state"),
    "OperationRequest": s("OperationRequest", "Универсальный план операции", "idempotencyKey/items/expectedVersions — как раньше; wait=true допускает только мгновенные шаги и возвращает законченную операцию.", "state"),
    "Problem": s("Problem", "gRPC и предметные ошибки", "code/message/field/params/current — прежние; errors[] содержит все ошибки с указателями; field на ядре — JSON Pointer, включая /moveTo."),
    "Reference": s("Reference", "Профили, предметные справочники и capabilities", "Каталоги видов вынесены в /kinds; Reference содержит access/rule/settings/export/limits/serverLabels; capabilities рассчитываются по фактической реализации."),
    "Role": s("Role", "SecurityService.Role + permissions", "kindAccess — уровни по классам доступа из UnitKind; folderAccess/objectAccess — uid; старые dCam/dTel не смешиваются с новой картой."),
    "RoleGlobal": s("RoleGlobal", "GlobalPermissions и классы доступа", "feat/alert/bm/unr/ur — существующие права; kindAccess — уровни по классам; старые категорийные d* не эмулируются, если класс существует."),
    "RoleRow": s("RoleRow", "Role + permissions + распространение", "kindAccess — по классам; objectAccessCount — число исключений; spread — local/pending/refused; снимок и страницы согласованы."),
    "Rule": s("Rule", "MacroConfig + GetMacroStates + история", "whenLogic/condLogic — логика блоков; runAt.everyMin/randomShift — расписание; status приходит из GetMacroStates и содержит off/modeId/windowId; targets/actions используют uid и UnitKind.", "native"),
    "RuleAction": s("RuleAction", "logic.Action и UnitKind.actions", "type=unitAction использует action+target+params; системные действия используют source/action и поля MacroAction; ссылки — uid, а не имена."),
    "RuleCondition": s("RuleCondition", "Условия MacroRule", "kind/value/target/scheduleId/modeIds сохраняются; новые off/ruleIds режима задаются самим режимом; condLogic=any/all проверяется исполнителем."),
    "RuleContent": s("RuleContent", "MacroConfig с полями N-04", "События/действия ссылаются на UnitKind; logOnly/mute/order и whenLogic/condLogic/check/after/abort/everyMin/randomShift требуют N-04; права и каскады используют uid.", "native"),
    "RuleFire": s("RuleFire", "Новая типизированная LogicService.MacroRun", "id/ruleId/at/by/logOnly/sourceDeviceIds/events/checks/steps/result читаются из MacroRun; существующий MacroEvent не содержит полной трассы.", "native", [PROTO+"events/Events.proto:1209"]),
    "RuleStatus": s("RuleStatus", "Новый LogicService.GetMacroStates", "state=watching/refused/unfit/unchecked/off; modeId/windowId называют действующее выключение; reason — причина; статус не входит в version.", "native"),
    "RuleStep": s("RuleStep", "MacroRule + UnitKind.actions", "anyOf включает unitAction/wait/waitEvent/ask/escalate/check/after/abort; escalate.levels[].via обязателен; вложенные ветви и params сохраняют типы.", "native"),
    "RuleTarget": s("RuleTarget", "Unit/GroupCondition цели", "include/exclude содержат {uid} или {area,uid}; gone — имя удалённого; fromEvent — источник события; права не расширяются."),
    "RuleTestRequest": s("RuleTestRequest", "Новый TestMacroRequest", "events используют source=unit/event/match/deviceId; старое kind отклоняется; draft/at/branches/log сохраняются.", "native"),
    "RuleTrigger": s("RuleTrigger", "MacroCondition + UnitKind.events", "source=unit; kinds/implements выбирают виды; event — EventDescriptor.id; match — типизированные params; target — uid/area."),
    "ScenarioDoc": s("ScenarioDoc", "Помеченные MacroConfig + версия документа", "version — единый CAS документа; items — сценарии; устройства — uid; не смешивать с Rule.", "native"),
    "ScenarioStatus": s("ScenarioStatus", "Новый GetScenarioStatus", "phase/reason/since/asked/outcomes/holding/decidedWithout — фактический runtime; unknown не превращается в watching.", "native"),
    "ArchiveScan": s("ArchiveScan", "Новая VMDAService.QueryJob + журнал", "id/deviceId/archiveId/from/to — задание; params — строка; mask/alarms/labels сохраняются; state/result приходят из QueryJob; version меняется только при смене конфигурации.", "native", [PROTO+"vmda/VMDA.proto:48"]),
    "ArchiveScanResult": s("ArchiveScanResult", "Новая VMDAService.QueryJobResult", "end/covered/asked/events/partial/why возвращает владелец выполнения; существующий ExecuteQueryResponse с intervals/progress/origin недостаточен.", "native", [PROTO+"vmda/VMDA.proto:48"]),
    "StreamMessage": s("StreamMessage", "DomainNotifier + журнал бакенда", "kind — открытый вид объекта или записи; добавлены kinds.changed, export.*, replication.* и prompt.*; payload сохраняет профильные данные; replay не меняет at/id.", "state"),
    "TestEventRequest": s("TestEventRequest", "Генератор стенда", "unit.event использует eventId/match по UnitKind; found.type — открытый kind; добавлены pos.raw и edge.*; наблюдение не меняет version.", "test"),
    "TestResetRequest": s("TestResetRequest", "Fixture loader стенда", "fixture допускает demo/one-domain/large/xl; fixturePatch/actAs/freezeClock применяются только к стенду.", "test"),
    "TreeNode": s("TreeNode", "Узел дерева универсальных Unit", "kind — открытый код вида; unit — UnitBrief; icon/implements — описание вида; hasChildren не считает stream и document."),
    "TreePathStep": s("TreePathStep", "Шаг пути Unit", "id/kind/name — объект; kind — открытый вид, не старый enum."),
}

SCHEMAS = []
for source in json.loads((OLD_DIR / "openapi-inventory.json").read_text())["schemas"]:
    name = source["name"]
    item = dict(OVERRIDES.get(name, NEW_BY_NAME[name] if name in NEW_BY_NAME else OLD_BY_NAME[name]))
    item["line"] = source["line"]
    item["evidence"] = [value for value in item["evidence"] if not value.startswith(OPENAPI+":")]
    item["evidence"].append(OPENAPI+f":{source['line']}")
    item["evidence"] = list(dict.fromkeys(item["evidence"]))
    SCHEMAS.append(item)
assert len(SCHEMAS) == 187
