#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-0.1.md (Н-7…Н-11).

1. Считает перечисления NGP, на которые опирается заметка.
2. Сверяет опорные утверждения: в указанной строке NGP есть ожидаемый текст.
3. Проверяет каждую ссылку `путь:строка` заметки: файл есть, строки в пределах файла.
   Короткая ссылка `:N` относится к последнему полному пути, упомянутому выше в заметке.
   Печатает первую строку каждого диапазона для ручной сверки.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_01_audit.py > docs/dev-notes/работа/ngp_answers_01_audit.out.txt
Пишет только в stdout.
"""
import os
import re
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-0.1.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "CIS": "../ngp.axxon/CIS",
}


def expand(path):
    for k, v in ABBR.items():
        if path.startswith(k + "/"):
            return v + path[len(k):]
    return path


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as f:
        return f.read().splitlines()


def block(lines, start_re, end_re=r"^\s*}"):
    out, inside = [], False
    for ln in lines:
        if not inside and re.search(start_re, ln):
            inside = True
            continue
        if inside:
            if re.search(end_re, ln):
                break
            out.append(ln)
    return out


def counts():
    print("== Перечисления ==")
    gm = read(expand("P/groups/GroupManager.proto"))
    rpcs = re.findall(r"rpc (\w+)", "\n".join(gm))
    print(f"GroupManager: RPC {len(rpcs)}: {', '.join(rpcs)}")

    cfg = read(expand("P/config/ConfigurationService.proto"))
    modes = [re.search(r"(VM_\w+)\s*=\s*(0x[0-9a-fA-F]+)", l) for l in block(cfg, r"enum EUnitDisplayMode")]
    modes = [f"{m.group(1)}={m.group(2)}" for m in modes if m]
    print(f"EUnitDisplayMode: значений {len(modes)}: {', '.join(modes)}")
    req = [re.search(r"(\w+)\s*=\s*\d+;", l).group(1) for l in block(cfg, r"^message ListUnitsRequest") if re.search(r"=\s*\d+;", l)]
    print(f"ListUnitsRequest: полей {len(req)}: {', '.join(req)}")

    dom = read(expand("P/domain/Domain.proto"))
    lcr = [re.search(r"(\w+)\s*=\s*\d+", l).group(1) for l in block(dom, r"^message ListCamerasRequest", r"^}") if re.search(r"\w+\s*=\s*\d+", l)]
    print(f"ListCamerasRequest: полей {len(lcr)}: {', '.join(lcr)}")
    cam = [re.search(r"(\w+)\s*=\s*\d+", l).group(1) for l in block(dom, r"^message Camera$", r"^}") if re.search(r"^\s*(repeated\s+)?[\w.]+\s+\w+\s*=\s*\d+", l)]
    need = ["access_point", "display_name", "display_id", "ip_address", "port", "vendor", "model", "group_ids", "enabled", "device_id", "archive_bindings", "detectors"]
    print(f"Camera: полей {len(cam)}; нужные заметке есть: " + ", ".join(f"{n}={'да' if n in cam else 'НЕТ'}" for n in need))

    amp = "\n".join(read(expand("NBL/AuthMetadataProcessor.cpp")))
    ex = re.search(r"NonAuthenticatedMethods = \{(.*?)\};", amp, re.S).group(1)
    ex = re.findall(r'"([^"]+)"', ex)
    print(f"Методы без токена: {len(ex)}; RenewSession2 среди них: {'да' if any('RenewSession' in e for e in ex) else 'нет'}")

    il = "\n".join(read(expand("NBL/IpintListUnit.cpp")))
    print(f"IpintListUnit.cpp: вхождений group_ids/GROUPS_PROPERTY: {len(re.findall(r'group_ids|GROUPS_PROPERTY', il))}")

    av = "\n".join(read(expand("P/archive/ArchiveVolumeService.proto")))
    print(f"ArchiveVolumeService: RPC {len(re.findall(r'rpc (\w+)', av))}: {', '.join(re.findall(r'rpc (\w+)', av))}")
    print()


# (путь, строка, ожидаемый текст)
ANCHORS = [
    ("NBL/ConfiguratorUtils.cpp", 22, 'DEFUALT_GROUP_ID = "e2f20843-7ce5-d04c-8a4f-826e8b16d39c"'),
    ("NBL/GroupManager.cpp", 89, "groups.insert(Config::DEFUALT_GROUP_ID)"),
    ("NBL/GroupManager.cpp", 339, "ensureHasPermissions(ctx)"),
    ("NBL/GroupManager.cpp", 409, "g.parent().empty() ? Config::DEFUALT_GROUP_ID"),
    ("NBL/GroupManager.cpp", 442, "relation->Dead = true"),
    ("NBL/GroupManager.cpp", 466, "if (id == Config::DEFUALT_GROUP_ID)"),
    ("NBL/GroupManager.cpp", 506, "loadAllGroups(m_groups->getGroups()"),
    ("NBL/GroupManager.cpp", 510, "loadGroupTree(m_groups->getGroups()"),
    ("NBL/GroupManager.cpp", 539, "add_not_found_groups"),
    ("NBL/GroupManager.cpp", 570, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/GroupManager.cpp", 580, "GetDomainFriendlyName"),
    ("NBL/GroupManager.cpp", 286, "Max attempts reached"),
    ("NBL/GroupsHelper.cpp", 37, "group.set_parent"),
    ("NBL/GroupsHelper.cpp", 16, "UNAVAILABLE"),
    ("NBL/GroupsProvider.cpp", 155, "seconds(3)"),
    ("NBL/IpintConfiguratorHelper.cpp", 2142, "MEMBERSHIP_OFFER_TYPE"),
    ("NBL/IpintConfiguratorHelper.cpp", 2762, "composeVideoAP(qualifiedServiceName, ch.id, 0)"),
    ("NBL/IpintConfiguratorHelper.cpp", 1827, 'std::to_string(channel) + ":" + std::to_string(streamIndex)'),
    ("NBL/UnitConfigurator.h", 23, 'SOURCE_ENDPOINT = "SourceEndpoint"'),
    ("NBL/ComponentModel.cpp", 506, "groups.find(id)"),
    ("NBL/ComponentModel.cpp", 1629, "groupless camera"),
    ("NBL/ComponentConverter.cpp", 254, "groups.contains(g)"),
    ("NBL/ComponentConverter.cpp", 137, "camera.set_device_id(info.Id())"),
    ("NBL/NodeService.cpp", 894, "CamerasSorted()"),
    ("NBL/NodeService.cpp", 906, "CAMERA_ACCESS_ONLY_ARCHIVE"),
    ("NBL/NodeService.cpp", 912, "searchable groups"),
    ("NBL/NodeService.cpp", 942, "nextPageToken = id"),
    ("NBL/NodeService.cpp", 764, "list.find(pageToken)"),
    ("NBL/NodeService.cpp", 2145, "VIEW_MODE_FULL"),
    ("NBL/BroadcastSearch.h", 73, "Wrong page_token."),
    ("NBL/BroadcastSearch.h", 127, "!status.ok()"),
    ("NBL/BroadcastSearch.h", 195, "DEFAULT_PAGE_SIZE = 1000"),
    ("NBL/BroadcastSearch.h", 201, "MAX_BATCH = 50"),
    ("NBL/BroadcastSearch.cpp", 53, "ObfuscatePageToken"),
    ("NBL/ArchiveConfigurator.cpp", 51, 'UNIT_TYPE_ARCHIVE = "MultimediaStorage"'),
    ("NBL/ArchiveConfigurator.cpp", 61, 'UNIT_TYPE_VOLUME = "ArchiveVolume"'),
    ("NBL/ArchiveConfigurator.cpp", 817, "FEATURE_ACCESS_ARCHIVES_SETUP"),
    ("NBL/ArchiveConfigurator.cpp", 1926, "PropertyName::PASSWORD"),
    ("NBL/ArchiveConfigurator.cpp", 407, "ToBase32"),
    ("NBL/ArchiveConfigurator.cpp", 2538, "TODO: check permissions"),
    ("NBL/ArchiveConfigurator.cpp", 720, "PROP_CAMERA_REF"),
    ("NBL/ConfigurationService.cpp", 612, "add_not_found_objects"),
    ("NBL/NodesConfigurator.cpp", 192, "UNIT_TYPE_ARCHIVE"),
    ("NBL/NodesConfigurator.cpp", 166, "RequestedUnit {fullServiceId, reqUnit.displayMode}"),
    ("NBL/IpintConfigurator.cpp", 2476, "PROP_NAME_VENDOR"),
    ("NBL/IpintConfigurator.cpp", 2479, "PROP_NAME_ADDRESS"),
    ("NBL/IpintConfigurator.cpp", 2480, "addIntPropLocalized(deviceUnit, PROP_NAME_PORT"),
    ("NBL/IpintConfigurator.cpp", 2471, "UNIT_STATUS_ACTIVE"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 102, "ENABLED_PROP"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 118, "PROP_NAME_PASSWORD"),
    ("NBL/PropertyHelper.h", 106, '"password"'),
    ("NBL/PropertyHelper.h", 404, '"int32"'),
    ("NBL/PropertyHelper.h", 855, '"bool"'),
    ("NBL/DetectorConfigurator.cpp", 3139, "PROP_CAMERA_REF"),
    ("NBL/AuthMetadataProcessor.cpp", 161, "expired auth token"),
    ("NBL/AuthMetadataProcessor.cpp", 173, "invalid audience"),
    ("NBL/AuthMetadataProcessor.cpp", 180, "no active roles"),
    ("NBL/AuthenticateService.cpp", 785, "sm->RenewSession2("),
    ("NBL/AuthenticateService.cpp", 815, "catch (std::exception const& e)"),
    ("NBL/AuthenticateService.cpp", 942, "to_iso_string(reader->GetExpirationTime())"),
    ("CIS/SecurityManager/SecurityManagerImpl.cpp", 810, "MakeRestrictedAudience(domain)"),
    ("CIS/SecurityManager/SecurityManagerImpl.cpp", 862, "IssueToken(sessionInfo.sid, sessionInfo.audience"),
    ("CIS/SecurityManager/TokenManager.cpp", 53, "claims.IssuedAt + m_defaultAuthTokenTtl"),
    ("CIS/SecurityManagerCommon/src/JWT.cpp", 536, "UNRESTRICTED_AUDIENCE"),
    ("../ngp.axxon/BL/NativeBL/Module.cpp", 350, "CreateAuthMetadataProcessor"),
    ("NBL/ConfigurationService.cpp", 100, "DEFAULT_PORTION_SIZE = 100"),
    ("P/config/ConfigurationService.proto", 137, "Add paging"),
]


def anchors():
    print("== Опорные утверждения ==")
    bad = 0
    for path, line, text in ANCHORS:
        lines = read(expand(path))
        got = lines[line - 1] if line <= len(lines) else ""
        ok = text in got
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}")
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def audit():
    print("== Ссылки заметки ==")
    text = open(NOTE, encoding="utf-8").read().splitlines()
    tok_re = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|md|js))?:(\d+)(?:-(\d+))?`|`([^`\s]+?\.(?:cpp|h|proto|md|js))`")
    last = None
    total = bad = 0
    for no, ln in enumerate(text, 1):
        for m in tok_re.finditer(ln):
            if m.group(4):
                continue
            if m.group(1):
                last = expand(m.group(1))
            if last is None:
                continue
            a, b = int(m.group(2)), int(m.group(3) or m.group(2))
            total += 1
            full = os.path.join(ROOT, last)
            if not os.path.isfile(full):
                bad += 1
                print(f"[нет файла] заметка:{no} {last}")
                continue
            lines = read(last)
            if b > len(lines) or a > b:
                bad += 1
                print(f"[вне файла] заметка:{no} {last}:{a}-{b} (строк {len(lines)})")
                continue
            print(f"заметка:{no} {last.replace('../ngp.axxon/', '')}:{a}{'-' + str(b) if b != a else ''} | {lines[a - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    counts()
    nb = anchors()
    na = audit()
    sys.exit(1 if nb or na else 0)
