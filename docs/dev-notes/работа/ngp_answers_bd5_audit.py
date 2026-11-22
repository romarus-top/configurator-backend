#!/usr/bin/env python3
"""Самопроверка docs/dev-notes/ngp-ответы-бд-5.md (Н-77).

Проверяет опорные строки, обязательные фрагменты, шесть строк таблицы
«RPC × уровень доступа» и все ссылки на строки исходников.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_bd5_audit.py > docs/dev-notes/работа/ngp_answers_bd5_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-бд-5.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "RC": "../ngp.axxon/Vendor/RuntimeConfig",
    "SM": "../ngp.axxon/CIS/SecurityManager",
}

ANCHORS = [
    ("P/config/ConfigurationService.proto", 125, "enum EUnitDisplayMode"),
    ("P/config/ConfigurationService.proto", 128, "VM_WITH_PROPERTIES = 0x001"),
    ("P/config/ConfigurationService.proto", 130, "VM_WITH_SUB_UNITS = 0x004"),
    ("P/security/ObjectsPermissions.proto", 35, "CAMERA_ACCESS_FORBID = 10"),
    ("P/security/ObjectsPermissions.proto", 36, "CAMERA_ACCESS_ONLY_ARCHIVE = 15"),
    ("P/security/ObjectsPermissions.proto", 37, "CAMERA_ACCESS_MONITORING_ON_PROTECTION = 20"),
    ("P/security/ObjectsPermissions.proto", 38, "CAMERA_ACCESS_MONITORING = 30"),
    ("P/security/ObjectsPermissions.proto", 41, "CAMERA_ACCESS_FULL = 60"),
    ("NBL/ConfigurationService.cpp", 584, "for (const std::string& unitId : uidList)"),
    ("NBL/ConfigurationService.cpp", 590, "PrepareListUnit(unitId"),
    ("NBL/ConfigurationService.cpp", 600, "unitConfigurator->ListUnit"),
    ("NBL/ConfigurationService.cpp", 612, "resp.add_not_found_objects(unitId)"),
    ("NBL/ConfigurationService.cpp", 1913, "PSessionReader session"),
    ("NBL/ConfigurationService.cpp", 1922, "PrepareListUnitByAPs(ap"),
    ("NBL/ConfigurationService.cpp", 1933, "unitConfigurator->ListUnit"),
    ("NBL/ConfigurationService.cpp", 1945, "resp.add_not_found_objects(ap)"),
    ("NBL/ConfigurationService.cpp", 1974, "ListUnitsByAccessPointsStreamHandler"),
    ("NBL/ConfigurationService.cpp", 1990, "listUnitsByAps(aps"),
    ("NBL/IpintConfigurator.cpp", 155, "DeviceIpintConfigurator::PrepareListUnit"),
    ("NBL/IpintConfigurator.cpp", 161, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/IpintConfigurator.cpp", 175, "PrepareListUnitByAPs"),
    ("NBL/IpintConfigurator.cpp", 177, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/IpintConfigurator.cpp", 296, "!parsedUnitId.UnitPath.empty()"),
    ("NBL/IpintConfigurator.cpp", 298, "ListSubUnit(reqUnit"),
    ("NBL/IpintConfigurator.cpp", 302, "resp.add_units()"),
    ("NBL/IpintConfigurator.cpp", 314, "canModifyDevice"),
    ("NBL/IpintConfigurator.cpp", 316, "canViewDevice"),
    ("NBL/IpintConfigurator.cpp", 317, "makeUnitImmutable"),
    ("NBL/IpintConfigurator.cpp", 319, "makeUnitOpaque"),
    ("NBL/IpintConfigurator.cpp", 370, "DeviceIpintConfigurator::ListSubUnit"),
    ("NBL/IpintConfigurator.cpp", 458, "VIDEO_CHANNEL_UNITTYPE"),
    ("NBL/IpintConfigurator.cpp", 463, "GetVideoSourceUnit"),
    ("NBL/IpintConfigurator.cpp", 481, "canModifyCameraComponent"),
    ("NBL/IpintConfigurator.cpp", 483, "canViewCameraComponent"),
    ("NBL/IpintConfigurator.cpp", 486, "makeUnitOpaque"),
    ("NBL/IpintConfigurator.cpp", 493, "GetVideoStreamingUnit"),
    ("NBL/IpintListUnit.cpp", 563, "FillVideoSourceUnit"),
    ("NBL/IpintListUnit.cpp", 601, "VIDEO_CHANNEL_UNITTYPE"),
    ("NBL/IpintListUnit.cpp", 604, "videoUnit->set_uid"),
    ("NBL/IpintListUnit.cpp", 605, "videoUnit->set_access_point"),
    ("NBL/IpintListUnit.cpp", 606, "videoUnit->set_stripped"),
    ("NBL/IpintListUnit.cpp", 607, "videoUnit->set_status"),
    ("NBL/IpintListUnit.cpp", 611, "canModifyCameraComponent"),
    ("NBL/IpintListUnit.cpp", 613, "canViewCameraComponent"),
    ("NBL/IpintListUnit.cpp", 614, "makeUnitImmutable"),
    ("NBL/IpintListUnit.cpp", 616, "makeUnitOpaque"),
    ("NBL/IpintListUnit.cpp", 620, "if (stripped)"),
    ("NBL/IpintListUnit.cpp", 704, "EnumerateSupportedVideoStreamings"),
    ("NBL/IpintListUnit.cpp", 717, "FillVideoStreamingUnit"),
    ("NBL/IpintListUnit.cpp", 804, "ListAVDetectors"),
    ("NBL/IpintListUnit.cpp", 826, "ListVideoSources"),
    ("NBL/IpintListUnit.cpp", 839, "for (const auto& vc"),
    ("NBL/IpintListUnit.cpp", 842, "FillVideoSourceUnit"),
    ("NBL/IpintListUnit.cpp", 853, "NgpToggleStrippedVideoChannel"),
    ("NBL/IpintListUnit.cpp", 168, "FillVideoStreamingUnit"),
    ("NBL/IpintListUnit.cpp", 187, "VIDEO_STREAMING_UNITTYPE"),
    ("NBL/IpintListUnit.cpp", 190, "streamUnit->set_uid"),
    ("NBL/IpintListUnit.cpp", 191, "streamUnit->set_access_point"),
    ("NBL/IpintListUnit.cpp", 199, "reqUnit.WithProperties()"),
    ("NBL/IpintConfiguratorHelper.cpp", 2068, "prop.set_readonly(true)"),
    ("NBL/IpintConfiguratorHelper.cpp", 2072, "std::string(size, '*')"),
    ("NBL/IpintConfiguratorHelper.cpp", 2081, "unit.clear_reset_operations()"),
    ("NBL/IpintConfiguratorHelper.cpp", 2082, "unit.clear_factory()"),
    ("NBL/IpintConfiguratorHelper.cpp", 2087, "makeUnitImmutable(subunit"),
    ("NBL/IpintConfiguratorHelper.cpp", 2093, "unit.clear_display_id()"),
    ("NBL/IpintConfiguratorHelper.cpp", 2094, "unit.clear_display_name()"),
    ("NBL/IpintConfiguratorHelper.cpp", 2095, "unit.clear_factory()"),
    ("NBL/IpintConfiguratorHelper.cpp", 2096, "unit.clear_properties()"),
    ("NBL/IpintConfiguratorHelper.cpp", 2097, "unit.clear_reset_operations()"),
    ("NBL/IpintConfiguratorHelper.cpp", 2098, "unit.clear_status()"),
    ("NBL/IpintConfiguratorHelper.cpp", 2099, "unit.clear_traits()"),
    ("NBL/IpintConfiguratorHelper.cpp", 2104, "makeUnitOpaque(subunit"),
    ("NBL/IpintConfiguratorHelper.cpp", 3291, "bool canAccessDevice"),
    ("NBL/IpintConfiguratorHelper.cpp", 3298, "videoChannels"),
    ("NBL/IpintConfiguratorHelper.cpp", 3304, "std::any_of"),
    ("NBL/IpintConfiguratorHelper.cpp", 3310, "HasCameraAccess"),
    ("NBL/IpintConfiguratorHelper.cpp", 3314, "bool canAccessCameraComponent"),
    ("NBL/IpintConfiguratorHelper.cpp", 3321, "FindCameraByComponent"),
    ("NBL/IpintConfiguratorHelper.cpp", 3322, "HasCameraAccess"),
    ("NBL/IpintConfiguratorHelper.cpp", 3468, "bool canModifyDevice"),
    ("NBL/IpintConfiguratorHelper.cpp", 3473, "CAMERA_ACCESS_FULL"),
    ("NBL/IpintConfiguratorHelper.cpp", 3476, "bool canViewDevice"),
    ("NBL/IpintConfiguratorHelper.cpp", 3481, "CAMERA_ACCESS_ONLY_ARCHIVE"),
    ("NBL/IpintConfiguratorHelper.cpp", 3484, "bool canModifyCameraComponent"),
    ("NBL/IpintConfiguratorHelper.cpp", 3489, "CAMERA_ACCESS_FULL"),
    ("NBL/IpintConfiguratorHelper.cpp", 3492, "bool canViewCameraComponent"),
    ("NBL/IpintConfiguratorHelper.cpp", 3497, "CAMERA_ACCESS_ONLY_ARCHIVE"),
    ("NBL/IpintConfiguratorHelper.cpp", 3500, "bool canModifyDetectors"),
    ("NBL/IpintConfiguratorHelper.cpp", 3502, "FEATURE_ACCESS_DETECTORS_SETUP"),
    ("NBL/IpintConfiguratorHelper.cpp", 3505, "bool canModifyDetector"),
    ("NBL/IpintConfiguratorHelper.cpp", 3511, "canModifyDetectors"),
    ("NBL/TopologyProvider.cpp", 20, "findNearestCameraImpl"),
    ("NBL/TopologyProvider.cpp", 36, "cameras.find(current)"),
    ("NBL/TopologyProvider.cpp", 40, "return it->second"),
    ("NBL/TopologyProvider.cpp", 43, "offers.ForwardLinks(current)"),
    ("NBL/TopologyProvider.cpp", 552, "FindCameraByComponent"),
    ("NBL/TopologyProvider.cpp", 557, "offers.BackwardLinks(component)"),
    ("NBL/TopologyProvider.cpp", 563, "findNearestCameraImpl"),
    ("NBL/NodesConfigurator.cpp", 92, "PrepareListUnit"),
    ("NBL/NodesConfigurator.cpp", 97, "loader.Nodes()->Order()"),
    ("NBL/NodesConfigurator.cpp", 164, "UNIT_TYPE_DEVICEIPINT"),
    ("NBL/NodesConfigurator.cpp", 166, "AddStrippedDeviceUnit"),
    ("NBL/NodesConfigurator.cpp", 173, "UNIT_TYPE_AVDETECTOR"),
    ("NBL/NodesConfigurator.cpp", 176, "AddStrippedDetectorUnit"),
    ("NBL/IpintConfigurator.cpp", 2450, "AddStrippedDeviceUnit"),
    ("NBL/IpintConfigurator.cpp", 2460, "parentUnit->add_units()"),
    ("NBL/IpintConfigurator.cpp", 2464, "deviceUnit->set_stripped(true)"),
    ("NBL/IpintConfigurator.cpp", 2474, "reqUnit.WithProperties()"),
    ("NBL/IpintConfigurator.cpp", 2476, "PROP_NAME_VENDOR"),
    ("NBL/IpintConfigurator.cpp", 2479, "PROP_NAME_ADDRESS"),
    ("NBL/IpintConfigurator.cpp", 2480, "PROP_NAME_PORT"),
    ("NBL/DetectorConfigurator.cpp", 689, "PrepareListUnit"),
    ("NBL/DetectorConfigurator.cpp", 695, "ConfigPackets()->Order"),
    ("NBL/DetectorConfigurator.cpp", 704, "return true"),
    ("NBL/DetectorConfigurator.cpp", 707, "PrepareListUnitByAPs"),
    ("NBL/DetectorConfigurator.cpp", 733, "return on.ReplaceAccessPoint"),
    ("NBL/DetectorConfigurator.cpp", 771, "canModifyDetector"),
    ("NBL/DetectorConfigurator.cpp", 772, "makeUnitImmutable"),
    ("NBL/DetectorConfigurator.cpp", 803, "resp.add_units()"),
    ("NBL/DetectorConfigurator.cpp", 804, "detectorUnit->set_uid"),
    ("NBL/DetectorConfigurator.cpp", 805, "detectorUnit->set_access_point"),
    ("NBL/DetectorConfigurator.cpp", 809, "detectorUnit->set_display_name"),
    ("NBL/DetectorConfigurator.cpp", 810, "detectorUnit->set_status"),
    ("NBL/DetectorConfigurator.cpp", 817, "reqUnit.WithProperties()"),
    ("NBL/DetectorConfigurator.cpp", 837, "PROP_CAMERA_REF"),
    ("NBL/DetectorConfigurator.cpp", 2791, "ListAVDetectors"),
    ("NBL/DetectorConfigurator.cpp", 2844, "reqUnit.WithSubunits()"),
    ("NBL/DetectorConfigurator.cpp", 2849, "AddStrippedDetectorUnit"),
    ("NBL/DetectorConfigurator.cpp", 3066, "AddStrippedDetectorUnit"),
    ("NBL/DetectorConfigurator.cpp", 3076, "parentUnit->add_units()"),
    ("NBL/DetectorConfigurator.cpp", 3077, "detectorUnit->set_uid"),
    ("NBL/DetectorConfigurator.cpp", 3078, "detectorUnit->set_access_point"),
    ("NBL/DetectorConfigurator.cpp", 3080, "detectorUnit->set_display_id"),
    ("NBL/DetectorConfigurator.cpp", 3081, "detectorUnit->set_stripped(true)"),
    ("NBL/DetectorConfigurator.cpp", 3094, "reqUnit.WithProperties()"),
    ("NBL/DetectorConfigurator.cpp", 3114, "PROP_DETECTOR_TYPE"),
    ("NBL/DetectorConfigurator.cpp", 3138, "FindCameraByComponent"),
    ("NBL/DetectorConfigurator.cpp", 3139, "PROP_CAMERA_REF"),
    ("NBL/NodeService.cpp", 892, "GetReader"),
    ("NBL/NodeService.cpp", 906, "CAMERA_ACCESS_ONLY_ARCHIVE"),
    ("NBL/NodeService.cpp", 907, "if (!access.first)"),
    ("NBL/NodeService.cpp", 909, "continue"),
    ("NBL/NodeService.cpp", 937, "fillCamera"),
    ("NBL/NodeService.cpp", 1481, "GetReader"),
    ("NBL/NodeService.cpp", 1490, "CAMERA_ACCESS_ONLY_ARCHIVE"),
    ("NBL/NodeService.cpp", 1494, "resp.add_not_found_objects"),
    ("NBL/NodeService.cpp", 1505, "fillCamera"),
    ("NBL/NodeService.cpp", 2131, "void fillCamera"),
    ("NBL/NodeService.cpp", 2142, "out->set_camera_access(access)"),
    ("NBL/NodeService.cpp", 405, "NComponents::VideoStreaming"),
    ("NBL/NodeService.cpp", 408, "CAMERA_ACCESS_MONITORING_ON_PROTECTION"),
    ("NBL/NodeService.cpp", 411, "if (access.first)"),
    ("NBL/NodeService.cpp", 413, "add_video_streams"),
    ("NBL/PermissionsChecker.cpp", 633, "for (const SRole::index_type& r : roles)"),
    ("NBL/PermissionsChecker.cpp", 637, "getGlobalPermissionsOrDefault"),
    ("NBL/PermissionsChecker.cpp", 647, "getObjectPermissionsOrDefault"),
    ("NBL/PermissionsChecker.cpp", 654, "calcGroupPermissions"),
    ("NBL/PermissionsChecker.cpp", 672, "HasCameraAccess"),
    ("NBL/PermissionsChecker.cpp", 676, "GetActiveRoles(), session->GetLogin()"),
    ("NBL/PermissionsChecker.cpp", 718, "CAMERA_ACCESS_MONITORING_ON_PROTECTION"),
    ("NBL/PermissionsChecker.cpp", 720, "GetCameraState(accessPoint)"),
    ("NBL/PermissionsChecker.cpp", 721, "EZS_ArmPrivate && cs.User == login"),
    ("NBL/PermissionsChecker.cpp", 722, "result.HasAccess = isArmedForUser"),
    ("NBL/PermissionsChecker.cpp", 1501, "compareAccessLevel"),
    ("NBL/PermissionsChecker.cpp", 1503, "access >= level"),
    ("SM/SessionImpl.cpp", 132, "RolesRange GetActiveRoles"),
    ("SM/SessionImpl.cpp", 135, "m_claims.Roles"),
    ("RC/src/Envar.cpp", 1532, "NgpToggleStrippedVideoChannel"),
    ("RC/src/Envar.cpp", 1534, "NGP_TOGGLE_STRIPPED_VIDEO_CHANNEL"),
    ("RC/src/Envar.cpp", 1534, "true"),
    ("internal/index/load.go", 64, "ListUnitsStream(ctx, nodeUIDs, 5)"),
    ("internal/index/load.go", 111, "loadFullDevices"),
    ("internal/index/load.go", 138, "ListCameras(ctx, 1000)"),
    ("internal/index/load.go", 151, "loadChannelBatch"),
    ("internal/index/load.go", 280, "ListUnitsByAccessPointsStream"),
    ("tests/fakengp/config.go", 21, "func (s *Server) ListUnits"),
    ("tests/fakengp/config.go", 49, "s.lookup"),
    ("tests/fakengp/config.go", 169, "if noDeviceSetup"),
    ("tests/fakengp/config.go", 176, "st.Hidden[accessPoint]"),
    ("tests/fakengp/config.go", 188, "videoChannelUnit"),
    ("tests/fakengp/config.go", 529, "withSubunits(mode) && !st.Hidden"),
    ("tests/fakengp/config.go", 539, "idx.byChannel[uid]"),
    ("tests/fakengp/config.go", 540, "videoChannelUnit"),
    ("tests/fakengp/config.go", 541, "addDetectorUnits"),
    ("tests/fakengp/config.go", 598, "cameraUnit(*camera, true"),
    ("tests/fakengp/config_test.go", 480, "TestFakeHiddenDeviceIsOpaque"),
    ("tests/fakengp/config_test.go", 488, "укороченное скрытое устройство"),
]

REQUIRED = [
    "Н-77 в целом — нет",
    "Подвопрос 1 — нет",
    "Подвопрос 2 — да",
    "Подвопрос 3 — частично",
    "Подвопрос 4 — частично",
    "CAMERA_ACCESS_ONLY_ARCHIVE",
    "FEATURE_ACCESS_DEVICES_SETUP",
    "FEATURE_ACCESS_DETECTORS_SETUP",
    "MONITORING_ON_PROTECTION",
    "makeUnitOpaque",
    "makeUnitImmutable",
    "NGP_TOGGLE_STRIPPED_VIDEO_CHANNEL",
    "ListUnitsStream([uid устройства],5)",
    "ListUnitsStream([uid канала],5)",
    "ListUnitsByAccessPointsStream([AP канала],5)",
    "ListUnitsStream([uid узла],5)",
    "BatchGetCameras",
    "отдельный `AVDetector`",
    "частная охрана другого логина",
    "П-БД-20",
    "П-БД-21",
    "П-БД-22",
    "П-БД-23",
    "Эти правки кода в задаче Н-77 не выполнялись",
]

RPC_ROWS = [
    "ListUnitsStream([uid устройства],5)",
    "ListUnitsStream([uid канала],5)",
    "ListUnitsByAccessPointsStream([AP канала],5)",
    "ListUnitsStream([uid узла],5)",
    "ListCameras",
    "BatchGetCameras",
]


def expand(path):
    for key in sorted(ABBR, key=len, reverse=True):
        if path.startswith(key + "/"):
            return ABBR[key] + path[len(key):]
    return path


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as handle:
        return handle.read().splitlines()


def anchors():
    print("== Опорные утверждения ==")
    bad = 0
    for path, line, text in ANCHORS:
        lines = read(expand(path))
        got = lines[line - 1] if line <= len(lines) else ""
        ok = text in got
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}" + ("" if ok else f" | есть: {got.strip()[:100]}"))
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def required():
    print("== Обязательные фрагменты ==")
    text = open(NOTE, encoding="utf-8").read()
    bad = 0
    for fragment in REQUIRED:
        ok = fragment in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {fragment}")
    print(f"Всего фрагментов: {len(REQUIRED)}, расхождений: {bad}\n")
    return bad


def table():
    print("== Основная таблица RPC × уровень доступа ==")
    text = open(NOTE, encoding="utf-8").read()
    section = text.split("### 1.1.", 1)[1].split("### 1.2.", 1)[0]
    rows = [line for line in section.splitlines() if line.startswith("| `")]
    names = [line.split("`", 2)[1] for line in rows]
    bad = names != RPC_ROWS
    print(f"Строки RPC: {names}")
    print(f"Всего строк таблицы: {len(rows)}, расхождений: {bad}\n")
    return int(bad)


def audit():
    print("== Ссылки заметки ==")
    text = open(NOTE, encoding="utf-8").read().splitlines()
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for number, line in enumerate(text, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            first, last_line = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            full = os.path.join(ROOT, last)
            if not os.path.isfile(full):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            lines = read(last)
            if last_line > len(lines) or first > last_line:
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{first}-{last_line} (строк {len(lines)})")
                continue
            print(f"заметка:{number} {last}:{first}{'-' + str(last_line) if last_line != first else ''} | {lines[first - 1].strip()[:100]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    failures = anchors() + required() + table() + audit()
    print(f"\nИТОГ: расхождений {failures}")
