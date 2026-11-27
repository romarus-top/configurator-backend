#!/usr/bin/env python3
"""Самопроверка заметки об object ACL при удалении камеры (Н-П1…Н-П4).

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_rights_delete_audit.py > docs/dev-notes/работа/ngp_answers_rights_delete_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE_REL = "docs/dev-notes/ngp-ответы-стенд-права-удаление.md"
NOTE = os.path.join(ROOT, NOTE_REL)
ABBR = {
    "NBL": "../ngp.axxon/BL/NativeBL",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "SM": "../ngp.axxon/CIS/SecurityManager",
    "CH": "../ngp.axxon/Primitives/CorbaHelpers/include/CorbaHelpers",
    "BC": "../ngp.axxon/BL/NativeBL.common/include/common",
}

ANCHORS = [
    ("NBL/SecurityService.cpp", 2181, "CAMERA_ACCESS_UNSPECIFIED"),
    ("NBL/SecurityService.cpp", 2182, "AccessInherited"),
    ("NBL/SecurityService.cpp", 4154, "CObjectName::FromString(n)"),
    ("NBL/SecurityService.cpp", 4157, "CONF_META"),
    ("NBL/PermissionsIO.cpp", 1036, "packet.Meta.AccessControlList"),
    ("NBL/PermissionsIO.h", 59, "roleId2Permissions_t"),
    ("NBL/PermissionsIO.cpp", 1081, "packet.Meta.AccessControlList = acl"),
    ("NBL/SecurityService.cpp", 4479, "Object Permissions update"),
    ("NBL/IpintConfigurator.cpp", 1122, "parsedUnitId.UnitPath.empty()"),
    ("NBL/IpintConfigurator.cpp", 1129, "state->MarkRemoved()"),
    ("NBL/ConfiguratorUtils.h", 127, "h.changeSet.Removed"),
    ("NBL/ConfiguratorUtils.cpp", 52, "if (stripped)"),
    ("NBL/ConfigurationService.cpp", 2546, "CommitAsync"),
    ("NBL/ConfigurationService.cpp", 2566, "commitStatus->Done"),
    ("NBL/ConfigurationService.cpp", 2074, "SendFanoutRequest"),
    ("IS/ConfigSnapshot.cpp", 423, "removedKeys"),
    ("IS/ConfigSnapshot.cpp", 466, "m_cache.erase(it)"),
    ("IS/ConfigBackendHg.cpp", 140, "hg->Remove(rnames)"),
    ("IS/ConfigBackendConsul.cpp", 140, "request.removedKeys"),
    ("NBL/IpintConfigurator.cpp", 1184, "removeUnitLeaveOne"),
    ("NBL/ConfiguratorUtils.h", 129, "h.changeSet.Modified"),
    ("NBL/IpintConfiguratorHelper.h", 347, "collection.size() == 1"),
    ("NBL/ConfiguratorUtils.cpp", 348, "m_meta(packet.Meta)"),
    ("NBL/ConfiguratorUtils.cpp", 381, "if (m_meta)"),
    ("NBL/PermissionsChecker.cpp", 557, "SubscribeLocal"),
    ("NBL/PermissionsChecker.cpp", 1132, "p.Mask == nis::CONF_NONE"),
    ("NBL/PermissionsChecker.cpp", 1144, "m_objects.erase(r)"),
    ("P/security/SecurityService.proto", 456, "repeated string camera_ids"),
    ("NBL/SecurityService.cpp", 4218, "CAMERA_ACCESS_UNSPECIFIED"),
    ("NBL/SecurityService.cpp", 4222, "rp.mutable_camera_access()"),
    ("IS/ConfigRepo.cpp", 421, "InitEmptyPacket"),
    ("IS/ConfigSnapshot.cpp", 272, "m_cache.end()"),
    ("NBL/PermissionsIO.cpp", 1032, "CONF_META"),
    ("NBL/PermissionsIO.cpp", 1048, "map.end()"),
    ("NBL/PermissionsIO.cpp", 1052, "permissions.end()"),
    ("NBL/SecurityService.cpp", 4182, "add_unreachable_objects"),
    ("P/security/SecurityService.proto", 764, "parent_access_point"),
    ("NBL/SecurityService.cpp", 4307, "scoppedAccess.Cameras().find(parentAccessPoint)"),
    ("NBL/SecurityService.cpp", 4333, "PermissionInfoPaginationEngine"),
    ("NBL/SecurityService.cpp", 993, "resp.add_items()"),
    ("NBL/SecurityService.cpp", 4362, "CamerasSorted()"),
    ("NBL/SecurityService.cpp", 833, "result.AccessLevel"),
    ("NBL/SecurityService.cpp", 4396, "USER_RIGHTS_SETUP_ACCESS_DEVICES_RIGHTS_ONLY"),
    ("NBL/SecurityService.cpp", 4397, "validateRequest"),
    ("NBL/SecurityService.cpp", 2875, "cannot modify its own object permissions"),
    ("NBL/PermissionsIO.cpp", 1060, "map[serviceName].Permissions"),
    ("NBL/PermissionsIO.cpp", 529, "NCorbaHelpers::AppendBack(acls)"),
    ("NBL/PermissionsIO.cpp", 1079, "auto packet = Packet"),
    ("CH/ObjectName.h", 533, "if(name.empty())"),
    ("CH/ObjectName.h", 534, "An empty name is not acceptable"),
    ("IS/ConfigSnapshot.cpp", 388, "PacketKeyChecked(packet.ServiceName)"),
    ("BC/SafeWaitAsyncExec.h", 32, "grpc::StatusCode::INTERNAL"),
    ("NBL/SecurityService.cpp", 4484, "resp.add_failed(uid)"),
    ("NBL/SendFanoutRequest.h", 51, "m_makeErrorResponseFunc(request)"),
    ("NBL/PermissionsIO.cpp", 1076, "if (noChanges)"),
    ("NBL/SecurityService.cpp", 4478, "changeSet.Modified.length()"),
    ("NBL/SecurityService.cpp", 1598, "mutable_camera_access()"),
    ("NBL/IpintConfiguratorHelper.cpp", 957, "Settings settings{id}"),
    ("NBL/IpintConfiguratorHelper.cpp", 2145, "SettingsBase(id, enable)"),
    ("NBL/ConfiguratorUtils.cpp", 380, "CMetaConfig meta"),
    ("NBL/ConfiguratorUtils.cpp", 387, "APP_HOST."),
    ("IS/MetaConfig.h", 247, "TObjectACL m_acl"),
    ("IS/MetaConfig.h", 250, "CMetaConfig()"),
    ("NBL/IpintConfiguratorHelper.cpp", 1201, "CreateNewState<IpintConfigState>"),
    ("NBL/ConfiguratorUtils.h", 131, "h.changeSet.Created"),
    ("NBL/ConfigurationService.cpp", 167, "result->add_failed()"),
    ("NBL/ConfigurationService.cpp", 193, "GetHandlerNodeByUID"),
    ("NBL/IpintAddUnit.cpp", 32, "channelIndex"),
    ("NBL/IpintAddUnit.cpp", 37, "unitAlreadyExists"),
    ("NBL/IpintAddUnit.cpp", 43, "composeVideoAP"),
    ("tests/stand/probe/edge.go", 567, "p.setCamera"),
    ("tests/stand/probe/edge.go", 610, "restore()"),
    ("tests/stand/probe/edge.go", 150, "удалить устройство"),
    ("NBL/SecurityService.cpp", 3067, "CConfigRepoGetter(container, std::string())"),
    ("SM/ObjrefGetters.h", 67, "ConfigManagement/Manager"),
    ("SM/ObjrefGetters.h", 76, "ConfigRepository()"),
    ("SM/ObjrefGetters.h", 40, "GetSharedRepository()"),
    ("NBL/SecurityService.cpp", 1551, "map[getNodeName(objId)]"),
    ("NBL/SecurityService.cpp", 1640, "map[getNodeName(id)]"),
    ("NBL/PermissionsChecker.cpp", 562, "SubscribeShared"),
    ("NBL/PermissionsChecker.cpp", 1242, "updateObjectPermissions(filteredPackets)"),
    ("docs/dev-notes/работа/stand_edge.run1.out.txt", 442, "CAMERA_ACCESS_ARCHIVE"),
    ("docs/dev-notes/работа/stand_edge_unset.out.txt", 4, "CAMERA_ACCESS_UNSPECIFIED"),
    ("proto/ngp/PIN", 1, "commit=64aaee1c65"),
]


def expand(path):
    for key in sorted(ABBR, key=len, reverse=True):
        if path.startswith(key + "/"):
            return ABBR[key] + path[len(key):]
    return path


def read(rel):
    with open(os.path.join(ROOT, expand(rel)), encoding="utf-8", errors="replace") as handle:
        return handle.read().splitlines()


def anchors():
    print("== Опорные утверждения ==")
    bad = 0
    for path, line, text in ANCHORS:
        lines = read(expand(path))
        got = lines[line - 1] if line <= len(lines) else ""
        ok = text in got
        bad += not ok
        suffix = "" if ok else f" | есть: {got.strip()[:100]}"
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}{suffix}")
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def note_checks():
    print("== Состав заметки ==")
    text = open(NOTE, encoding="utf-8").read()
    bad = 0
    questions = re.findall(r"^## \d+\. (Н-П[1-4])\.", text, re.M)
    rows = re.findall(r"^\| `(?:removed|List|Set|Новый)", text, re.M)
    for fragment in [
        "Н-П1: частично",
        "Н-П2: частично",
        "Н-П3: частично",
        "Н-П4: на узле камеры",
        "Первый прогон записал `CAMERA_ACCESS_ARCHIVE` до удаления устройства",
        "П-П-1, владельцу",
    ]:
        ok = fragment in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] фрагмент: {fragment}")
    traits = read("NBL/PermissionsTraits.inl")
    camera_mapping = "\n".join(traits[138:147])
    unspecified_absent = "CAMERA_ACCESS_UNSPECIFIED" not in camera_mapping
    bad += not unspecified_absent
    print(f"[{'ok' if unspecified_absent else 'НЕТ'}] сериализация: UNSPECIFIED отсутствует в CameraAccessTraits")
    print(f"Вопросов: {len(questions)} ({', '.join(questions)}), строк таблицы подделки: {len(rows)}, расхождений: {bad}\n")
    if questions != ["Н-П1", "Н-П2", "Н-П3", "Н-П4"]:
        bad += 1
    if len(rows) != 11:
        bad += 1
    return bad


def audit_refs():
    print("== Ссылки заметки ==")
    lines = open(NOTE, encoding="utf-8").read().splitlines()
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|txt|inl)|[^`\s]*/PIN)?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for number, line in enumerate(lines, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            start, end = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            full = os.path.join(ROOT, last)
            if not os.path.isfile(full):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            source = read(last)
            if start < 1 or end > len(source) or start > end:
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{start}-{end} (строк {len(source)})")
                continue
            print(f"заметка:{number} {last}:{start}{'-' + str(end) if end != start else ''} | {source[start - 1].strip()[:100]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    failures = anchors() + note_checks() + audit_refs()
    print(f"\nИТОГ: расхождений {failures}")
    raise SystemExit(1 if failures else 0)
