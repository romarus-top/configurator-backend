#!/usr/bin/env python3
"""Проверка заметки ngp-ответы-3.3.md (Н-153…Н-159)."""
import json
import os
import re
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-3.3.md")
ABBR = {
    "C": "../consolem",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "NBC": "../ngp.axxon/BL/NativeBL.common",
    "NBLO": "../ngp.axxon/BL/NativeBL.offers",
    "LS": "../ngp.axxon/BL/LogicServer",
    "LSC": "../ngp.axxon/BL/LogicServiceConfig",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "IDL": "../ngp.axxon/CIS/InfraServer_IDL",
    "W2C": "../server-vms-course",
}

ANCHORS = [
    ("P/logic/Macro.proto", 45, "bool enabled"),
    ("P/logic/Macro.proto", 47, "is_add_to_menu"),
    ("P/logic/Macro.proto", 50, "MacroModeCommon common"),
    ("P/logic/Macro.proto", 51, "MacroModeTimeZone time_zone"),
    ("P/logic/Macro.proto", 52, "MacroModeAutorule autorule"),
    ("P/logic/Macro.proto", 53, "MacroModeContinuous continuous"),
    ("P/logic/Macro.proto", 61, "double lower"),
    ("P/logic/Macro.proto", 62, "double upper"),
    ("P/logic/Macro.proto", 76, "string event_type"),
    ("P/logic/Macro.proto", 80, "repeated SpecialFilter details"),
    ("P/logic/Macro.proto", 270, "repeated string groups"),
    ("P/logic/Macro.proto", 271, "repeated string objects"),
    ("P/logic/Macro.proto", 317, "message WriteArchiveAction"),
    ("P/logic/Macro.proto", 333, "message RaiseAlertAction"),
    ("P/logic/Macro.proto", 355, "message CloseAlertAction"),
    ("P/logic/Macro.proto", 371, "message SwitchRelayAction"),
    ("P/logic/Macro.proto", 384, "message GotoPTZPresetAction"),
    ("P/logic/Macro.proto", 393, "message GotoPTZTourAction"),
    ("P/logic/Macro.proto", 422, "message EmainNotificationAction"),
    ("P/logic/Macro.proto", 443, "message GuiAction"),
    ("P/logic/Macro.proto", 450, "message WebQueryAction"),
    ("P/logic/Macro.proto", 466, "enum EAuthMethod"),
    ("P/logic/Macro.proto", 483, "map<string, string> headers"),
    ("P/logic/Macro.proto", 486, "message ArmStateAction"),
    ("P/logic/Macro.proto", 562, "message ReplicationAction"),
    ("P/logic/Macro.proto", 584, "message ServiceStateAction"),
    ("P/logic/Macro.proto", 596, "message InvokeMacroAction"),
    ("P/logic/Macro.proto", 630, "repeated string groups"),
    ("P/logic/Macro.proto", 631, "repeated string objects"),
    ("P/logic/Macro.proto", 648, "message PushEventAction"),
    ("P/logic/Macro.proto", 698, "message Action"),
    ("P/logic/Macro.proto", 729, "message RecordCheck"),
    ("P/logic/Macro.proto", 734, "CT_CHECK_RECORD_SAFETY"),
    ("P/logic/Macro.proto", 743, "message ArmStateCheck"),
    ("P/logic/Macro.proto", 751, "RecordCheck record"),
    ("P/logic/Macro.proto", 752, "ArmStateCheck arming"),
    ("P/logic/Macro.proto", 766, "message MacroWaitRule"),
    ("P/logic/Macro.proto", 774, "message MacroAfterRule"),
    ("P/logic/Macro.proto", 786, "message MacroAbortRule"),
    ("P/logic/Macro.proto", 792, "MacroActionRule action"),
    ("P/logic/Macro.proto", 793, "MacroWaitRule wait"),
    ("P/logic/Macro.proto", 794, "MacroAfterRule after"),
    ("P/logic/Macro.proto", 795, "MacroTimeoutRule timeout"),
    ("P/logic/Macro.proto", 796, "MacroCheckRule check"),
    ("P/logic/Macro.proto", 797, "MacroAbortRule abort"),
    ("P/logic/Macro.proto", 801, "message MacroConfig"),
    ("P/logic/Macro.proto", 804, "string guid"),
    ("P/logic/Macro.proto", 807, "map<int32, MacroCondition> conditions"),
    ("P/logic/Macro.proto", 808, "map<int32, MacroRule> rules"),
    ("P/logic/Macro.proto", 811, "repeated string camera_bindings"),
    ("P/logic/LogicService.proto", 58, "repeated MacroConfig items"),
    ("P/logic/LogicService.proto", 103, "message ChangeMacrosRequest"),
    ("P/logic/LogicService.proto", 105, "removed_macros"),
    ("P/logic/LogicService.proto", 106, "modified_macros"),
    ("P/logic/LogicService.proto", 107, "added_macros"),
    ("P/logic/LogicService.proto", 110, "message ChangeMacrosResponse"),
    ("P/logic/LogicService.proto", 114, "message LaunchMacroRequest"),
    ("P/logic/LogicService.proto", 118, "string client_id"),
    ("P/logic/LogicService.proto", 121, "message LaunchMacroResponse"),
    ("P/logic/LogicService.proto", 491, "rpc ListMacros"),
    ("P/logic/LogicService.proto", 497, "rpc ListMacrosV2"),
    ("P/logic/LogicService.proto", 506, "rpc BatchGetMacros"),
    ("P/logic/LogicService.proto", 512, "rpc ChangeMacros"),
    ("P/logic/LogicService.proto", 519, "rpc LaunchMacro"),
    ("P/logic/LogicService.proto", 624, "rpc EscalateAlert"),
    ("P/logic/MacroConfigEvent.proto", 17, "string macro"),
    ("P/logic/MacroConfigEvent.proto", 21, "string etag"),
    ("P/events/Events.proto", 1226, "MIT_MANUAL"),
    ("P/events/Events.proto", 1268, "AEP_STARTED"),
    ("P/events/Events.proto", 1269, "AEP_COMPLETED"),
    ("P/events/Events.proto", 1270, "AEP_INTERRUPTED"),
    ("P/events/Events.proto", 1271, "AEP_FAILED"),
    ("P/events/Events.proto", 1283, "action_type"),
    ("P/events/Events.proto", 1284, "phase"),
    ("P/events/Events.proto", 1288, "string event_id"),
    ("P/events/Events.proto", 1289, "string initiator_name"),
    ("P/events/Events.proto", 1299, "string client_id"),
    ("P/events/EventHistory.proto", 206, "message ReadEventsRequest"),
    ("P/events/EventHistory.proto", 220, "unreachable_subjects"),
    ("P/events/EventHistory.proto", 386, "string prompt"),
    ("P/events/EventHistory.proto", 398, "repeated SimilarObject items"),
    ("P/events/EventHistory.proto", 535, "rpc FindByPrompt"),
    ("NBL/LogicService.cpp", 384, "HasMacrosAccess"),
    ("NBL/LogicService.cpp", 412, "if (m_strip)"),
    ("NBL/LogicService.cpp", 515, "m_macroHolder->GetConfig"),
    ("NBL/LogicService.cpp", 585, "hasFullMacrosAccess"),
    ("NBL/LogicService.cpp", 605, "FEATURE_ACCESS_PROGRAMMING_SETUP"),
    ("NBL/LogicService.cpp", 727, "getLogicServer(NRuntimeConfig::CEnvar::NgpNodeName()"),
    ("NBL/LogicService.cpp", 730, "SafeWaitExec"),
    ("NBL/LogicService.cpp", 1370, "ensureCanChangeMacros"),
    ("NBL/LogicService.cpp", 1374, "TryCommit"),
    ("NBL/LogicService.cpp", 1416, "macroFromGrpc"),
    ("NBL/LogicService.cpp", 1425, "req.removed_macros_size()"),
    ("NBL/LogicService.cpp", 1446, "hasFullMacrosAccess"),
    ("NBL/LogicService.cpp", 1455, "LaunchMacroEx"),
    ("LS/ActiveMacro.cpp", 1621, "anyValues[\"macro_rule\"]"),
    ("NBL/LogicService.cpp", 1858, "MACROS_ACCESS_FULL"),
    ("NBL/LogicService.cpp", 1863, "hasFullMacrosAccess"),
    ("NBL/LogicService.cpp", 1873, "ensureCanChangeMacros"),
    ("NBL/LogicService.cpp", 2122, "set_enabled"),
    ("NBL/LogicService.cpp", 2146, "SMacroMode::CONTINUOUS"),
    ("NBL/LogicService.cpp", 2931, "out.set_guid"),
    ("NBL/LogicService.cpp", 3251, "impl->Enable"),
    ("NBL/LogicService.cpp", 3284, "in.continuous().server()"),
    ("NBL/LogicService.cpp", 4030, "in.action().timeout_ms()"),
    ("NBL/LogicService.cpp", 4114, "CT_CHECK_RECORD"),
    ("NBL/LogicService.cpp", 4167, "out.Id"),
    ("NBL/LogicService.cpp", 4170, "in.conditions()"),
    ("NBL/LogicService.cpp", 4264, "in.rules()"),
    ("NBL/LogicService.cpp", 4295, "out.CameraBindings.assign"),
    ("NBL/MacrosHolder.cpp", 22, "changeset.Created"),
    ("NBL/MacrosHolder.cpp", 24, "CONF_MAIN"),
    ("NBL/MacrosHolder.cpp", 35, "MacroConfigEvent evt"),
    ("NBL/MacrosHolder.cpp", 38, "set_etag"),
    ("NBL/MacrosHolder.cpp", 59, "pair.second != iter->second"),
    ("NBL/MacrosHolder.cpp", 122, "MAX_ATTEMPTS = 15"),
    ("NBL/MacrosHolder.cpp", 144, "IsConfigChanged"),
    ("NBL/MacrosHolder.cpp", 151, "m_sharedDb->Commit"),
    ("NBL/MacrosHolder.cpp", 154, "MakeConfigEvents"),
    ("NBL/MacrosHolder.cpp", 163, "XCurrentStateChanged"),
    ("NBL/MacrosHolder.cpp", 199, "TConfigPacketsInfo request"),
    ("NBL/MacrosHolder.cpp", 294, "LOGIC_SERVICE_CONFIG"),
    ("NBL/PermissionsChecker.cpp", 918, "HasMacrosAccess"),
    ("NBL/PermissionsChecker.cpp", 927, "unrestricted_access"),
    ("NBL/PermissionsChecker.cpp", 934, "getMacrosAccess"),
    ("NBL/DomainNotificationService.cpp", 62, "ET_MacroConfigEvent"),
    ("NBL/EventTypeTraits.h", 905, "SetEventSubjects"),
    ("NBL/EventTypeTraits.h", 907, "t.macro()"),
    ("NBL/EventTransform.cpp", 1383, "set_action_type"),
    ("NBL/EventTransform.cpp", 1384, "set_phase"),
    ("NBL/EventTransform.cpp", 1388, "mutable_event_id"),
    ("NBL/EventTransform.cpp", 1392, "mutable_initiator_name"),
    ("NBL/EventTransform.cpp", 1418, "set_guid(in.ObjectId"),
    ("NBL/EventTransform.cpp", 1612, "set_client_id"),
    ("NBLO/src/OffersCache.cpp", 629, "AXXONSMARTIP/NvrLogic.0"),
    ("IS/ConfigBackendHg.cpp", 169, "AddRemove"),
    ("IS/ConfigBackendHg.cpp", 170, "ContainsChanges"),
    ("IS/ConfigBackendHg.cpp", 175, "hg->Commit"),
    ("IS/ConfigBackendConsul.cpp", 130, "RepoStorageSnapshot Commit"),
    ("IS/ConfigBackendConsul.cpp", 140, "ExecTransaction"),
    ("LS/MacrosManager.cpp", 38, "Mode->Enable"),
    ("LS/MacrosManager.cpp", 76, "Mode->Enable"),
    ("LS/MacrosManager.cpp", 106, "ORM::MIT_Macro"),
    ("LS/MacrosManager.cpp", 108, "Mode->Enable"),
    ("LS/MacrosManager.cpp", 122, "IsCyclicContinuousMode"),
    ("LS/MacrosManager.cpp", 127, "CMacroExecContext"),
    ("LS/MacrosManager.cpp", 146, "float rate"),
    ("LS/MacrosManager.cpp", 276, "IsCyclicContinuousMode"),
    ("LS/MacrosManager.cpp", 363, "GetDomainLeader"),
    ("LS/MacrosManager.cpp", 386, "pMode->Random"),
    ("LS/MacrosManager.cpp", 388, "total_seconds"),
    ("LS/MacrosManager.cpp", 461, "AppendEmergencyMacros"),
    ("LS/MacrosManager.cpp", 622, "MD5"),
    ("LS/MacrosManager.cpp", 623, "Emergency write for"),
    ("LS/MacrosManager.cpp", 666, "MIT_Manual"),
    ("LS/MacroEventFilter.cpp", 263, "TriggeredAllElement"),
    ("LS/MacroEventFilter.cpp", 314, "c->Matched"),
    ("LS/MacroEventFilter.cpp", 321, "owner->OnMacroEvent"),
    ("LS/MacroEventFilter.cpp", 391, "evt->IsLocal()"),
    ("LS/MacroEventFilter.cpp", 401, "IsActiveTimezone"),
    ("LS/MacroEventFilter.cpp", 409, "OnlyIfArmed"),
    ("LS/MacroEventFilter.cpp", 491, "Subscribe"),
    ("LS/ActiveMacro.cpp", 203, "Aborted"),
    ("LS/ActiveMacro.cpp", 232, "CMacroTimeoutRuleHandler"),
    ("LS/ActiveMacro.cpp", 303, "PerformCheck"),
    ("LS/ActiveMacro.cpp", 310, "SuccessRules"),
    ("LS/ActiveMacro.cpp", 515, "expires_from_now"),
    ("LS/ActiveMacro.cpp", 726, "EventRules"),
    ("LS/ActiveMacro.cpp", 746, "TimeoutRules"),
    ("LS/ActiveMacro.cpp", 1296, "AEP_Started"),
    ("LS/ActiveMacro.cpp", 1313, "PublishEvent"),
    ("LS/ActiveMacro.cpp", 1575, "AEP_Interrupted"),
    ("LS/ActiveMacro.cpp", 1579, "AEP_Completed"),
    ("LS/ActiveMacro.cpp", 1617, "GenerateGUID"),
    ("LS/ActiveMacro.cpp", 1621, "macro_rule"),
    ("LS/ActiveMacro.cpp", 1635, "GetClientId"),
    ("LS/ActiveMacro.cpp", 1637, "client_id"),
    ("LS/ActiveMacro.cpp", 1687, "SetFinalizer"),
    ("LS/GroupActionHandler.cpp", 36, "EnumerateMembers"),
    ("LS/GroupActionHandler.cpp", 42, "FindDeviceCameras"),
    ("LS/Global.cpp", 426, "const std::string prefix"),
    ("LS/Global.cpp", 433, "member.first == object"),
    ("LS/ArmStateCheck.cpp", 17, "IsGuid"),
    ("LS/ArmStateCheck.cpp", 61, "result->Good &= armed"),
    ("LS/RecordCheck.cpp", 64, "GetHistory"),
    ("LS/RecordCheck.cpp", 65, "intervals->length()"),
    ("LS/ConfigureHandler.cpp", 58, "ApplyProperties"),
    ("LS/InvokeMacroHandler.cpp", 29, "logic->LaunchMacro"),
    ("LS/WebQueryHandler.cpp", 37, "!m_origins.Login.empty()"),
    ("LS/WebQueryHandler.cpp", 198, "m_origins.Auth"),
    ("LS/WebQueryHandler.cpp", 213, "if (!auth.empty())"),
    ("LS/GuiActionHandler.cpp", 52, "RulesActionId"),
    ("LS/GuiActionHandler.cpp", 56, "GetClientId"),
    ("LS/SharedConfigHelper.cpp", 302, "SHARED_CONFIG_NAME"),
    ("LS/SharedConfigHelper.cpp", 335, "m_sharedRevision"),
    ("LS/SharedConfigHelper.cpp", 564, "AXXONSMARTIP/NvrLogic.0"),
    ("LS/LogicServer.cpp", 144, "m_macrosManager->LaunchMacro"),
    ("LSC/MacroCondition.cpp", 32, "std::pair<double, double>"),
    ("LSC/MacroCondition.cpp", 36, "value >= range.first"),
    ("LSC/MacroCondition.cpp", 42, "control == value"),
    ("LSC/MacroCondition.cpp", 46, "boost::any_cast<std::string>"),
    ("LSC/MacroCondition.cpp", 119, "first.EventType.empty()"),
    ("LSC/MacroCondition.cpp", 124, "detailsMatched"),
    ("LSC/MacroCondition.cpp", 143, "Source == det_cond.Source"),
    ("LSC/MacroCondition.cpp", 791, "TriggeredAllElement"),
    ("LSC/MacroCondition.h", 101, "Groups.empty()"),
    ("NBL/ConfigurationService.cpp", 2293, "TryCommit"),
    ("NBL/ConfigurationService.cpp", 2336, "GenerateUUID"),
    ("NBL/ConfigurationService.cpp", 2342, "SAutoruleMacroMode"),
    ("NBL/ConfigurationService.cpp", 2353, "AS_Began"),
    ("NBL/ConfigurationService.cpp", 2361, "AS_Ended"),
    ("NBL/ConfigurationService.cpp", 2364, "DEFAULT_PRERECORD_SEC(3)"),
    ("LS/MacrosManager.cpp", 122, "IsCyclicContinuousMode()"),
    ("LS/MacrosManager.cpp", 324, "IsCyclicContinuousMode()"),
    ("LS/MacrosManager.cpp", 329, "Heartbeat.ticks() == 0"),
    ("LS/MacrosManager.cpp", 374, "GetDomainLeader()"),
    ("LS/MacrosManager.cpp", 377, "Mode->Enable"),
    ("LS/MacrosManager.cpp", 649, "m_triggers.find"),
    ("LS/MacrosManager.cpp", 677, "iter->second->LaunchMacro"),
    ("LS/RecordCheck.cpp", 31, "NvrUtils::IsGuid"),
    ("LS/RecordCheck.cpp", 201, "for (auto& ch : checks)"),
    ("LS/RecordCheck.cpp", 208, "m_result->Good &= result"),
    ("LSC/Check.h", 25, "Good(true)"),
    ("LS/MacroEventAdapter.cpp", 370, "EnumerateGroups"),
    ("LS/MacroEventFilter.cpp", 265, "EnumerateNodes"),
    ("LS/MacroEventFilter.cpp", 358, "OnDomainStructureChanged"),
    ("LS/MacroEventFilter.cpp", 360, "Reset()"),
    ("LS/Global.cpp", 428, "for (const auto& group : m_groups)"),
    ("NBL/Utility.cpp", 42, "cancel.GetFuture().wait_for"),
    ("NBL/MacrosHolder.cpp", 136, "WaitRandomTimeForContextCancel"),
    ("NBL/MacrosHolder.cpp", 137, "return true"),
    ("LS/SharedConfigHelper.cpp", 260, "hostStopped || sharedChanged"),
    ("LS/SharedConfigHelper.cpp", 263, "notify()"),
    ("LS/LogicServer.cpp", 152, "UpdateMacros"),
    ("NBC/include/common/SafeWaitAsyncExec.h", 34, "catch (const CORBA::Exception"),
    ("NBC/include/common/SafeWaitAsyncExec.h", 37, "grpc::StatusCode::INTERNAL"),
    ("IDL/MainConfig.h", 91, "boost::archive::xml_oarchive"),
    ("IDL/MainConfig.h", 196, "ToMainConfig(TConfig config"),
    ("IDL/MainConfig.h", 198, "TMakeSecrets"),
    ("LSC/NvrLogicConfig.h", 95, "make_serializable(\"user_alert_ttl\""),
    ("LSC/NvrLogicConfig.h", 103, "\"macros\""),
    ("LSC/Macro.h", 275, "typedef std::map<Notification::Guid"),
    ("LSC/MacroCondition.h", 35, "typedef std::map<unsigned short"),
    ("LSC/NvrLogicConfig.cpp", 1240, "for (auto& em : EventMacros)"),
    ("IDL/SecretsConfig.cpp", 24, "std::copy"),
    ("LSC/tests/TestNvrLogicSharedConfig.cpp", 93, "XmlConfigUtils::ToMainConfig"),
    ("docs/dev-notes/компромиссы.md", 168, "В NGP папки — группы"),
    (".kimi-code/AGENTS.md", 80, "SharedKVStorageService"),
    ("C/api/openapi.json", 19951, '"RuleCheck"'),
    ("C/api/openapi.json", 9129, "никогда не возвращать прежнее"),
    ("C/api/fixtures/one-domain.json", 34522, '"ruleConditions"'),
    ("C/api/fixtures/one-domain.json", 34548, '"ruleChecks"'),
    ("C/api/fixtures/one-domain.json", 34573, '"ruleControls"'),
    ("C/api/fixtures/one-domain.json", 35074, '"ruleStarts"'),
    ("C/api/fixtures/one-domain.json", 35079, '"ruleTargets"'),
]

ENUMS = [
    (("Rule", "properties", "start", "enum"), ["event", "schedule", "manual"]),
    (("Rule", "properties", "runMode", "enum"), ["always", "manual"]),
    (("Rule", "properties", "whenLogic", "enum"), ["any", "all"]),
    (("Rule", "properties", "condLogic", "enum"), ["any", "all"]),
    (("Rule", "properties", "repeat", "enum"), ["skip", "restart", "queue"]),
    (("RuleTrigger", "properties", "source", "enum"), ["unit"]),
    (("RuleWait", "properties", "control", "enum"), ["wait"]),
    (("RuleWaitEvent", "properties", "control", "enum"), ["waitEvent"]),
    (("RuleAsk", "properties", "control", "enum"), ["ask"]),
    (("RuleEscalate", "properties", "control", "enum"), ["escalate"]),
    (("RuleCheck", "properties", "control", "enum"), ["check"]),
    (("RuleAfter", "properties", "control", "enum"), ["after"]),
    (("RuleAbort", "properties", "control", "enum"), ["abort"]),
]
STEP_REFS = ["RuleAction", "RuleWait", "RuleWaitEvent", "RuleAsk", "RuleEscalate", "RuleCheck", "RuleAfter", "RuleAbort"]
REQUIRED = [
    "## 0. Краткий вывод", "## 1. Н-153.", "## 2. Н-154.", "## 3. Н-155.",
    "## 4. Н-156.", "## 5. Н-157.", "## 6. Н-158.", "## 7. Н-159.",
    "## 8. Итог для планировщика", "## 9. Открытые вопросы", "## 10. Проверить на стенде",
    "## 11. Самопроверка", "## 12. Источники и ревизии",
    '"macro_id"', '"client_id"', "AEP_STARTED=0", "AEP_COMPLETED=1",
    "A→B→A", "Однозначный вывод для ETag", "П33-1", "П33-2", "П33-3", "П33-4",
    "П33-5", "П33-6", "П33-7", "П-33-1", "П-33-2", "П-33-3", "П-33-4",
    "В1. Запуск сразу после создания", "Итог В1", "В2. Повторяет ли", "В3. Ручной запуск",
    "INTERNAL Operation failed", "без нового коммита", "OnDomainStructureChanged",
    "пустая группа оставляет Good=true", "m_instances", "одного in-memory снимка",
]
BANNED = re.compile(r"\b(осуществляется|данный|настоящий|функционал|оптимизация)\b|в рамках|в целях", re.I)


def expand(path):
    for key in sorted(ABBR, key=len, reverse=True):
        if path.startswith(key + "/"):
            return ABBR[key] + path[len(key):]
    return path


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as f:
        return f.read().splitlines()


def anchors():
    print("== Опорные утверждения ==")
    bad = 0
    for path, line, expected in ANCHORS:
        lines = read(expand(path))
        got = lines[line - 1] if line <= len(lines) else ""
        ok = expected in got
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {expected}" + ("" if ok else f" | есть: {got.strip()[:100].rstrip()}"))
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def schemas():
    print("== Схемы consolem ==")
    data = json.load(open(os.path.join(ROOT, "../consolem/api/openapi.json"), encoding="utf-8"))
    schemas = data["components"]["schemas"]
    bad = 0
    for path, expected in ENUMS:
        got = schemas[path[0]]
        for part in path[1:]:
            got = got[part]
        ok = got == expected
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {'.'.join(path)} = {got}")
    refs = [x["$ref"].rsplit("/", 1)[-1] for x in schemas["RuleStep"]["anyOf"]]
    ok = refs == STEP_REFS
    bad += not ok
    print(f"[{'ok' if ok else 'НЕТ'}] RuleStep.anyOf = {refs}")
    print(f"Проверок enum: {len(ENUMS)}, веток RuleStep: {len(refs)}, расхождений: {bad}\n")
    return bad


def table():
    print("== Таблица Н-153 ==")
    text = open(NOTE, encoding="utf-8").read()
    part = text.split("### 1.2. Общая таблица соответствий", 1)[1].split("### 1.3.", 1)[0]
    rows = [line for line in part.splitlines() if line.startswith("| `")]
    statuses = []
    bad = 0
    for row in rows:
        found = re.findall(r"\*\*(пара|частично|нет пары)\*\*", row)
        if len(found) != 1:
            bad += 1
            print(f"[НЕТ] строка без одного исхода: {row[:120]}")
        else:
            statuses.append(found[0])
    counts = {key: statuses.count(key) for key in ("пара", "частично", "нет пары")}
    print(f"Строк таблицы Н-153: {len(rows)}")
    print(f"Полных пар: {counts['пара']}; частичных: {counts['частично']}; нет пары: {counts['нет пары']}")
    print(f"Расхождений: {bad}\n")
    return bad, len(rows), counts


def links():
    print("== Ссылки заметки ==")
    lines = open(NOTE, encoding="utf-8").read().splitlines()
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|md|json|tsv))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    unique = set()
    for no, line in enumerate(lines, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            start, end = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            unique.add((last, start, end))
            full = os.path.join(ROOT, last)
            if not os.path.isfile(full):
                bad += 1
                print(f"[нет файла] заметка:{no} {last}")
                continue
            source = read(last)
            if start < 1 or end > len(source) or start > end:
                bad += 1
                print(f"[вне файла] заметка:{no} {last}:{start}-{end} (строк {len(source)})")
                continue
            print(f"заметка:{no} {last}:{start}{'-' + str(end) if end != start else ''} | {source[start - 1].strip()[:100].rstrip()}")
    print(f"\nВсего ссылок-диапазонов: {total}; уникальных: {len(unique)}; ошибок: {bad}\n")
    return bad, total, len(unique)


def required():
    print("== Обязательные элементы и язык ==")
    text = open(NOTE, encoding="utf-8").read()
    bad = 0
    for item in REQUIRED:
        ok = item in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {item}")
    hits = [(m.start(), m.group(0)) for m in BANNED.finditer(text)]
    bad += len(hits)
    print(f"Обязательных элементов: {len(REQUIRED)}; запрещённых слов: {len(hits)}; расхождений: {bad}\n")
    return bad


def main():
    a = anchors()
    s = schemas()
    t, rows, counts = table()
    l, total, unique = links()
    r = required()
    bad = a + s + t + l + r
    print("ИТОГ:")
    print(f"опор {len(ANCHORS)}; ссылок {total} (уникальных {unique}); строк таблицы {rows}; полных пар {counts['пара']}; частичных {counts['частично']}; нет пары {counts['нет пары']}; расхождений {bad}")
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
