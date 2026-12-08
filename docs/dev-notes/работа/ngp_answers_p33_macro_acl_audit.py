#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-3.3-макрос-системой.md.

Проверяет опорные строки C++/proto/Go, все ссылки заметки, шесть вопросов и запрещённые слова.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_p33_macro_acl_audit.py > docs/dev-notes/работа/ngp_answers_p33_macro_acl_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-3.3-макрос-системой.md")
ABBR = {
    "NBL": "../ngp.axxon/BL/NativeBL",
    "LS": "../ngp.axxon/BL/LogicServer",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "HP": "../ngp.axxon/mmss/HttpPlugin",
    "GH": "../ngp.axxon/Primitives/GrpcHelpers/src",
    "C": "../consolem",
}

ANCHORS = [
    ("P/logic/Macro.proto", 801, "message MacroConfig"),
    ("P/logic/Macro.proto", 811, "camera_bindings"),
    ("NBL/LogicService.cpp", 1363, "void ChangeMacrosHandler"),
    ("NBL/LogicService.cpp", 1370, "ensureCanChangeMacros"),
    ("NBL/LogicService.cpp", 1374, "TryCommit"),
    ("NBL/LogicService.cpp", 1410, "EventMacros.erase"),
    ("NBL/LogicService.cpp", 1422, "macroFromGrpc"),
    ("NBL/LogicService.cpp", 1436, "m_auditor->Send"),
    ("NBL/LogicService.cpp", 1441, "void LaunchMacroHandler"),
    ("NBL/LogicService.cpp", 1446, "hasFullMacrosAccess"),
    ("NBL/LogicService.cpp", 1453, "GetLogin()"),
    ("NBL/LogicService.cpp", 1455, "LaunchMacroEx"),
    ("NBL/LogicService.cpp", 1867, "void ensureCanAddMacro"),
    ("NBL/LogicService.cpp", 1873, "void ensureCanChangeMacros"),
    ("NBL/LogicService.cpp", 1884, "req.added_macros()"),
    ("NBL/LogicService.cpp", 380, "bool shouldSkip"),
    ("NBL/LogicService.cpp", 384, "HasMacrosAccess"),
    ("NBL/LogicService.cpp", 568, "void BatchGetMacrosHandler"),
    ("NBL/LogicService.cpp", 585, "hasFullMacrosAccess"),
    ("NBL/LogicService.cpp", 587, "add_not_found_macros"),
    ("NBL/LogicService.cpp", 2122, "set_enabled"),
    ("NBL/LogicService.cpp", 2123, "set_is_add_to_menu"),
    ("NBL/LogicService.cpp", 2124, "set_user_role"),
    ("NBL/LogicService.cpp", 3252, "IsAddToMenu = in.is_add_to_menu()"),
    ("NBL/LogicService.cpp", 3253, "UserRole = in.user_role()"),
    ("NBL/LogicService.cpp", 4181, "AE_MACRO_ADD"),
    ("NBL/LogicService.cpp", 4182, "AE_MACRO_SETUP"),
    ("NBL/LogicService.cpp", 4295, "CameraBindings.assign"),
    ("NBL/PermissionsChecker.cpp", 918, "HasMacrosAccess"),
    ("NBL/PermissionsChecker.cpp", 923, "GetActiveRoles"),
    ("NBL/PermissionsChecker.cpp", 927, "unrestricted_access"),
    ("NBL/PermissionsChecker.cpp", 934, "getMacrosAccess"),
    ("NBL/PermissionsChecker.cpp", 939, "defaultAccess"),
    ("NBL/PermissionsChecker.cpp", 943, "result.first |= res.first"),
    ("NBL/PermissionsChecker.cpp", 944, "std::max"),
    ("NBL/PermissionsChecker.cpp", 949, "GetMacroAccess"),
    ("NBL/PermissionsChecker.cpp", 959, "set_inherited(true)"),
    ("NBL/PermissionsChecker.cpp", 962, "getMacrosAccess"),
    ("NBL/PermissionsChecker.cpp", 970, "defaultGetter"),
    ("NBL/PermissionsChecker.cpp", 600, "GetReader(std::multimap"),
    ("NBL/PermissionsChecker.cpp", 605, "GetNGPAuthToken"),
    ("NBL/PermissionsIO.cpp", 727, "SerializeMacrosACL"),
    ("NBL/PermissionsIO.cpp", 746, "ParseMacrosACL"),
    ("NBL/PermissionsIO.cpp", 799, "set_default_macros_access"),
    ("NBL/MacrosHolder.cpp", 20, "FlushChangedState"),
    ("NBL/MacrosHolder.cpp", 24, "CONF_MAIN | nis::CONF_SECRETS"),
    ("NBL/MacrosHolder.cpp", 151, "m_sharedDb->Commit"),
    ("NBL/SecurityService.cpp", 230, "class MacroPermissionsPaginationEngine"),
    ("NBL/SecurityService.cpp", 231, "BasePaginationEngine<NEventMacro::TMacroCollection"),
    ("NBL/SecurityService.cpp", 257, "GetMacroAccess"),
    ("NBL/SecurityService.cpp", 2456, "void trySetMacrosPermissions"),
    ("NBL/SecurityService.cpp", 2475, "ParseMacrosACL"),
    ("NBL/SecurityService.cpp", 2489, "permissions["),
    ("NBL/SecurityService.cpp", 2492, "MACROS_ACCESS_UNSPECIFIED"),
    ("NBL/SecurityService.cpp", 2493, "val.erase"),
    ("NBL/SecurityService.cpp", 2495, "getMacrosAccess"),
    ("NBL/SecurityService.cpp", 2498, "AccessControlList = SerializeMacrosACL"),
    ("NBL/SecurityService.cpp", 2517, "Macros Permissions update"),
    ("NBL/SecurityService.cpp", 3145, "HasUserRightsSetupAccess"),
    ("NBL/SecurityService.cpp", 3967, "void ListGlobalPermissionsHandler"),
    ("NBL/SecurityService.cpp", 3988, "resp.mutable_permissions()"),
    ("NBL/SecurityService.cpp", 4490, "void ListMacrosPermissionsHandler"),
    ("NBL/SecurityService.cpp", 4504, "CONF_META"),
    ("NBL/SecurityService.cpp", 4506, "ParseMacrosACL"),
    ("NBL/SecurityService.cpp", 4512, "mutable_macros_access"),
    ("NBL/SecurityService.cpp", 4528, "void ListMacrosPermissionsPagedHandler"),
    ("NBL/SecurityService.cpp", 4536, "EventMacros"),
    ("NBL/SecurityService.cpp", 4545, "ensureHasPermissions(ctx)"),
    ("NBL/audit/src/AuditController.cpp", 469, "void CAuditController::appendCommon"),
    ("NBL/audit/src/AuditController.cpp", 477, "session->GetLogin()"),
    ("NBL/audit/src/AuditController.cpp", 490, "GetActiveRoles()"),
    ("NBL/EventTransform.cpp", 1368, "MacroEvent& out"),
    ("NBL/EventTransform.cpp", 1392, "mutable_initiator_name"),
    ("NBL/EventTransform.cpp", 2619, "AuditEvent& out"),
    ("NBL/EventTransform.cpp", 2650, "set_name"),
    ("P/security/ObjectsPermissions.proto", 115, "enum EMacrosAccess"),
    ("P/security/ObjectsPermissions.proto", 118, "MACROS_ACCESS_FORBID"),
    ("P/security/ObjectsPermissions.proto", 119, "MACROS_ACCESS_FULL"),
    ("P/security/SecurityService.proto", 145, "rpc ListGlobalPermissions"),
    ("P/security/SecurityService.proto", 471, "message ListMacrosPermissionsRequest"),
    ("P/security/SecurityService.proto", 513, "message SetMacrosPermissionsRequest"),
    ("P/logic/LogicService.proto", 103, "message ChangeMacrosRequest"),
    ("P/logic/LogicService.proto", 114, "message LaunchMacroRequest"),
    ("P/logic/LogicService.proto", 118, "client_id"),
    ("P/events/Events.proto", 249, "AE_RULE_ADD"),
    ("P/events/Events.proto", 266, "AE_MACRO_ADD"),
    ("P/events/Events.proto", 268, "AE_MACRO_SETUP"),
    ("P/events/Events.proto", 1213, "message MacroEvent"),
    ("P/events/Events.proto", 1289, "initiator_name"),
    ("P/events/EventHistory.proto", 206, "message ReadEventsRequest"),
    ("LS/MacrosManager.cpp", 99, "void CMacroTrigger::LaunchMacro"),
    ("LS/MacrosManager.cpp", 106, "evt->GetType()"),
    ("LS/MacrosManager.cpp", 108, "Mode->Enable"),
    ("LS/MacrosManager.cpp", 127, "CMacroExecContext"),
    ("LS/MacrosManager.cpp", 243, "void CMacroTrigger::OnMacroEvent"),
    ("LS/MacrosManager.cpp", 261, "LaunchMacro(evt)"),
    ("LS/MacrosManager.cpp", 646, "bool CMacrosManager::LaunchMacro"),
    ("LS/MacrosManager.cpp", 666, "initiator.UserName()"),
    ("LS/ActiveMacro.h", 85, "struct CMacroExecContext"),
    ("LS/ActiveMacro.h", 89, "PMacro"),
    ("LS/ActiveMacro.h", 95, "Events"),
    ("LS/ActiveMacro.cpp", 1611, "MakePhaseEvent"),
    ("LS/ActiveMacro.cpp", 1624, "GetOriginId"),
    ("LS/ActiveMacro.cpp", 1630, "initiator_name"),
    ("LS/ActiveMacro.cpp", 1635, "GetClientId"),
    ("LS/ConfigureHandler.cpp", 58, "ApplyProperties"),
    ("LS/InvokeMacroHandler.cpp", 29, "logic->LaunchMacro"),
    ("LS/MacroEventFilter.cpp", 387, "CRootMacroEventFilter::OnMacroEvent"),
    ("LS/MacroEventFilter.cpp", 391, "m_mode->Enable"),
    ("HP/MacroPlugin.cpp", 66, "bool ParseListCommand"),
    ("HP/MacroPlugin.cpp", 77, "AsyncListMacros"),
    ("HP/MacroPlugin.cpp", 107, "kAutorule"),
    ("HP/MacroPlugin.cpp", 126, "bool ParseExecCommand"),
    ("HP/MacroPlugin.cpp", 151, "GetAuthSession().user"),
    ("HP/MacroPlugin.cpp", 153, "ls->LaunchMacro"),
    ("HP/RightsInterceptor.cpp", 70, "UNRESTRICTED_ACCESS_YES"),
    ("HP/RightsInterceptor.cpp", 77, "FEATURE_ACCESS_WEB_UI_LOGIN"),
    ("HP/Service.cpp", 463, "Install(\"/macro\""),
    ("GH/MetaCredentials.cpp", 80, "GetNGPAuthToken"),
    ("GH/MetaCredentials.cpp", 89, "dist > 1"),
    ("internal/ngp/security.go", 116, "func (c *Conn) MacrosPermissions"),
    ("internal/ngp/security.go", 120, "ListMacrosPermissionsPaged"),
    ("internal/ngp/security.go", 246, "func (c *Conn) SetMacrosPermissions"),
    ("internal/ngp/security_recover.go", 28, "ServiceRoleID"),
    ("internal/ngp/security_recover.go", 145, "SetGlobalPermissions"),
    ("tests/fakengp/macros.go", 211, "func (ls logicServer) ChangeMacros"),
    ("tests/fakengp/macros.go", 251, "delete(next, id)"),
    ("tests/fakengp/macros.go", 313, "func (ls logicServer) LaunchMacro"),
    ("tests/fakengp/macros.go", 337, "macroLaunches"),
    ("tests/fakengp/security_read.go", 219, "ListMacrosPermissionsPaged"),
    ("tests/fakengp/security_read.go", 232, "role.Macros"),
    ("tests/fakengp/security_model.go", 36, "Macros"),
    ("C/tests/api-automation.js", 409, "Права: своё право годится"),
    ("C/tests/api-automation.js", 415, "201"),
]


def expand(path):
    for key in sorted(ABBR, key=len, reverse=True):
        if path.startswith(key + "/"):
            return ABBR[key] + path[len(key):]
    return path


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as stream:
        return stream.read().splitlines()


def anchors():
    print("== Опорные утверждения ==")
    bad = 0
    for path, line, text in ANCHORS:
        lines = read(expand(path))
        got = lines[line - 1] if line <= len(lines) else ""
        ok = text in got
        bad += not ok
        suffix = "" if ok else f"  | есть: {got.strip()[:100]}"
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}{suffix}")
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def audit_links(text):
    print("== Ссылки заметки ==")
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    unique = set()
    for no, line in enumerate(text, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            first, end = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            unique.add((last, first, end))
            full = os.path.join(ROOT, last)
            if not os.path.isfile(full):
                bad += 1
                print(f"[нет файла] заметка:{no} {last}")
                continue
            lines = read(last)
            if end > len(lines) or first > end or first < 1:
                bad += 1
                print(f"[вне файла] заметка:{no} {last}:{first}-{end} (строк {len(lines)})")
                continue
            print(f"заметка:{no} {last}:{first}{'-' + str(end) if end != first else ''} | {lines[first - 1].strip()[:100]}")
    print(f"\nВсего ссылок-диапазонов: {total}, уникальных: {len(unique)}, ошибок: {bad}\n")
    return bad, total, len(unique)


def audit_text(text):
    print("== Структура и язык ==")
    bad = 0
    for number in range(163, 169):
        count = sum(f"Н-{number}" in line for line in text)
        ok = count >= 3
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] Н-{number}: упоминаний {count}")
    for phrase in ("осуществляется", "в целях", "данный", "настоящий", "в рамках", "функционал", "оптимизация"):
        found = [(no, line.strip()) for no, line in enumerate(text, 1) if phrase in line.lower()]
        bad += len(found)
        print(f"[{'ok' if not found else 'НЕТ'}] запрет «{phrase}»: {len(found)}")
        for no, line in found:
            print(f"  заметка:{no} {line[:120]}")
    print(f"Структурных и языковых расхождений: {bad}\n")
    return bad


if __name__ == "__main__":
    note_lines = read(os.path.relpath(NOTE, ROOT))
    anchor_bad = anchors()
    link_bad, links, unique = audit_links(note_lines)
    text_bad = audit_text(note_lines)
    total_bad = anchor_bad + link_bad + text_bad
    print(f"ИТОГ: опор {len(ANCHORS)}, ссылок {links} (уникальных {unique}), расхождений {total_bad}")
