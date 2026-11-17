#!/usr/bin/env python3
"""Самопроверка docs/dev-notes/ngp-ответы-1.3.md (Н-61…Н-73).

1. Опорные утверждения: ожидаемый текст есть в указанной строке.
2. Все ссылки `путь:строка` заметки: файл существует, строки в пределах файла.
3. Приёмочные разделы, примеры, вопросы и проверки стенда присутствуют.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_p13_audit.py > docs/dev-notes/работа/ngp_answers_p13_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-1.3.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "NBLO": "../ngp.axxon/BL/NativeBL.offers",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "CIS": "../ngp.axxon/CIS",
    "DI3": "../ngp.axxon/mmss/DeviceIpint_3",
    "AH": "../ngp.axxon/CIS/AppHost",
    "EM2": "../ngp.axxon/CIS/ExecManager2",
    "DM": "../ngp.axxon/ITV/DeviceManager",
    "MMS": "../ngp.axxon/mmss/MMServer",
    "VFS": "../ngp.axxon/mmss/VideoFileSystem",
    "OS": "../ngp.axxon/mmss/ObjectStorage",
    "SS": "../ngp.axxon/mmss/StorageSettings",
}

ANCHORS = [
    ("P/license/LicenseService.proto", 173, "message LeaseInfo"),
    ("P/license/LicenseService.proto", 201, "LeasesInfo acquired"),
    ("P/license/LicenseService.proto", 202, "Constraints total"),
    ("P/license/LicenseService.proto", 339, "rpc GetNodeRestrictions"),
    ("NBL/LicenseService.cpp", 420, "GetAcquiredLeasesInfo"),
    ("NBL/LicenseService.cpp", 429, "GetConstraints"),
    ("P/license/LicenseService.proto", 360, "rpc IsPossibleToLaunch"),
    ("NBL/LicenseService.cpp", 576, "m_ls->Probe"),
    ("NBL/LicenseService.cpp", 577, "resp.set_is_possible(true)"),
    ("P/license/Status.proto", 31, "LIMIT_EXCEEDED = 5"),
    ("DI3/DeviceIpintApp.cpp", 138, 'Acquire("DeviceIpint"'),
    ("DI3/DeviceIpintApp.cpp", 151, 'Acquire("DeviceNVR"'),
    ("AH/HostProcess/HostProcessImpl.cpp", 413, "ESSLicenseFailed"),
    ("EM2/HostProcessSynchronizer.cpp", 610, "S_LicenseFailed"),
    ("NBL/EventTransform.cpp", 1714, "ServiceStatus::LICENSE_FAILED"),
    ("NBL/EventTransform.cpp", 1723, "out.set_service_name"),
    ("NBL/Events.cpp", 120, "InfraServer::SServiceStatus"),
    ("P/events/Notification.proto", 180, "rpc PullEvents"),
    ("P/events/Events.proto", 84, "ET_ServiceStatus = 81"),
    ("NBL/ConfigurationService.cpp", 2722, "parentUnit.units()"),
    ("NBL/NodesConfigurator.cpp", 323, "UNIT_TYPE_DEVICEIPINT"),
    ("NBL/IpintConfiguratorHelper.cpp", 930, "findStringPropertyOrThrow"),
    ("NBL/IpintConfiguratorHelper.cpp", 939, "SuggestObjectId"),
    ("NBL/IpintChangeBrandModel.cpp", 36, "SetEnabled"),
    ("NBL/IpintChangeBrandModel.cpp", 66, "initVideoSources"),
    ("NBL/IpintChangeBrandModel.cpp", 67, "initAudioSources"),
    ("NBL/IpintChangeBrandModel.cpp", 70, "initIoDevices"),
    ("NBL/IpintConfiguratorHelper.cpp", 1339, "std::min(2"),
    ("NBL/IpintConfiguratorHelper.cpp", 1201, "CreateNewState<IpintConfigState>"),
    ("NBL/IpintConfiguratorHelper.cpp", 977, "PROP_NAME_ARCHIVE_BINDING"),
    ("NBL/IpintConfiguratorHelper.cpp", 1186, "archiveSettings.AddContext"),
    ("NBL/GroupManager.cpp", 160, "changeSet.Modified"),
    ("NBL/BatchLoader.h", 178, "std::make_unique<TConfigState>"),
    ("IS/ConfigSnapshot.cpp", 396, "!incomingVersion.empty()"),
    ("IS/ConfigBackendHg.cpp", 164, "writeObjects(request.created)"),
    ("NBL/IpintConfigurator.cpp", 1129, "state->MarkRemoved()"),
    ("NBL/DetectorConfigurator.cpp", 2675, "state->MarkRemoved()"),
    ("NBL/DetectorConfigurator.cpp", 2732, "state->MarkRemoved()"),
    ("NBL/DetectorConfigurator.cpp", 2780, "DeleteDetectorTrakers"),
    ("NBL/ArchiveInterceptors.cpp", 91, "contexts.erase(it)"),
    ("NBL/ArchiveInterceptors.cpp", 101, "replications.erase(replIt)"),
    ("NBL/ConfigurationService.cpp", 189, "req.removed()"),
    ("NBL/ConfigurationService.cpp", 165, "req.removed()"),
    ("NBL/BatchLoader.h", 191, "configuration packet is not found"),
    ("NBL/TopologyProvider.cpp", 196, "TEvent::REMOVED"),
    ("NBL/DetectorConfigurator.cpp", 2121, "SuggestObjectId"),
    ("NBL/DetectorConfigurator.cpp", 2201, "GenerateUUID"),
    ("NBL/ArchiveConfigurator.cpp", 3685, 'getPropertyString(props, "color")'),
    ("NBL/ArchiveConfigurator.cpp", 3479, "SettingsBase(color)"),
    ("NBL/ArchiveConfigurator.cpp", 1563, "volumeId.empty()"),
    ("NBL/ArchiveConfigurator.cpp", 1565, "GenerateUUIDString"),
    ("P/config/ConfigurationService.proto", 420, "rpc ListUnitsStream"),
    ("NBL/IpintConfigurator.cpp", 323, "reqUnit.WithProperties()"),
    ("NBL/IpintConfigurator.cpp", 358, "reqUnit.WithSubunits()"),
    ("NBL/ArchiveConfigurator.cpp", 1006, "ConfigPackets()->Loaded"),
    ("NBL/ArchiveConfigurator.cpp", 1016, "UNIT_TYPE_VOLUME"),
    ("NBL/ArchiveConfigurator.cpp", 1329, "file path is empty"),
    ("NBL/ArchiveConfigurator.cpp", 1368, "such volume already exists"),
    ("NBL/ArchiveConfigurator.cpp", 1395, "ResizeVolumeFile"),
    ("NBL/ArchiveConfigurator.cpp", 1400, "FormatVolume"),
    ("NBL/ArchiveConfigurator.cpp", 1575, "connection_params"),
    ("NBL/ArchiveConfigurator.cpp", 1601, "VerifyVolumeParams"),
    ("NBL/ArchiveConfigurator.cpp", 1646, "volume->Format"),
    ("NBL/FileSystemBrowser.cpp", 102, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/FileSystemBrowser.cpp", 103, "FEATURE_ACCESS_ARCHIVES_SETUP"),
    ("NBL/FileSystemBrowser.cpp", 104, "FEATURE_ACCESS_DETECTORS_SETUP"),
    ("IS/FileBrowser.cpp", 207, '"lsblk"'),
    ("IS/FileBrowser.cpp", 2494, "listRawDevices"),
    ("NBL/ArchiveVolumeService.cpp", 83, "TODO: block volume part"),
    ("NBL/ArchiveVolumeService.cpp", 183, "MountReadOnly"),
    ("NBL/ArchiveSupport.cpp", 1088, "volume->GetState"),
    ("NBL/ArchiveSupport.cpp", 1173, "Format(DEFAULT_BLOCK_SIZE"),
    ("MMS/Storage.cpp", 554, "pFS->CloseVolume(handle)"),
    ("NBL/IpintConfigurator.cpp", 1999, "defaultArchive.empty()"),
    ("P/discovery/Discovery.proto", 78, "rpc DiscoverNode"),
    ("P/discovery/Discovery.proto", 81, "rpc GetNodeDiscoveryProgress"),
    ("P/discovery/Discovery.proto", 82, "rpc Probe"),
    ("P/discovery/Discovery.proto", 36, "string mac_address"),
    ("NBL/DiscoveryService.cpp", 306, "GetDiscoveryProgress()"),
    ("NBL/DiscoveryService.cpp", 307, "GetDiscoveryResult()"),
    ("NBL/DiscoveryService.cpp", 322, "AsyncWrite"),
    ("NBL/DiscoveryService.cpp", 379, 'info += "|" + req.brand()'),
    ("DM/DeviceManager.cpp", 667, "parseConnectionInfo"),
    ("CIS/Discovery_IDL/Discovery.idl", 62, "void StopDiscovery()"),
    ("NBL/DetectorConfigurator.cpp", 1455, "cameraAP != currentCameraAP"),
    ("NBL/LogicService.cpp", 1336, "CAMERA_ACCESS_MONITORING_ARCHIVE_MANAGE"),
    ("NBL/LogicService.cpp", 1352, "zone->ChangeArmState"),
    ("P/events/Events.proto", 1298, "message CameraArmStateEvent"),
    ("P/state/StateControl.proto", 56, "rpc SetState"),
    ("NBL/StateControlService.cpp", 122, "etp->SetState"),
    ("NBL/StateControlService.cpp", 201, "etp->CurrentState()"),
    ("NBL/ACFAService.cpp", 1017, "EAccessLevel::MANAGE"),
    ("NBL/ACFAService.cpp", 1035, "etp->PerformAction"),
    ("NBL/ConfigurationService.cpp", 2619, "ForceSyncConfigSnapshot"),
    ("NBL/DetectorConfigurator.cpp", 2302, "GetComponent<NComponents::VideoStreaming>"),
    ("NBL/ComponentModel.cpp", 30, 'GENERIC = "generic"'),
    ("NBL/DeviceCategoryHelper.cpp", 72, "deviceIndex.equal_range"),
    ("NBL/GenericDeviceConfigurator.cpp", 549, "dd->Probe"),
    ("NBL/GenericDeviceConfigurator.cpp", 594, "mainConf.host"),
    ("NBL/GenericDeviceConfigurator.cpp", 600, "mainConf.vendor"),
    ("NBL/GenericDeviceConfigurator.cpp", 1416, "settings.mainConf.macAddress"),
    ("NBL/GenericDeviceConfigurator.cpp", 1426, "parseVideoSources"),
    ("P/config/ConfigurationService.proto", 122, "repeated string assigned_templates"),
    ("NBL/IpintConfiguratorHelper.cpp", 971, "OverrideTemplateAssignments"),
    ("NBL/ConfigTemplatesExecutor.cpp", 519, "takeUnassignedN"),
    ("NBL/ConfigTemplatesExecutor.cpp", 564, "applySomeTemplates"),
    ("NBL/ConfigTemplatesExecutor.cpp", 567, "sendChanges"),
    ("NBL/ConfigTemplatesExecutor.cpp", 571, "markTemplatesApplyed"),
    ("NBL/IpintConfiguratorHelper.cpp", 2191, "IP_SERVER"),
    ("NBLO/include/offers/OffersCache.h", 441, 'UNIT_TYPE_EMAIL_MODULE = "EMailModule"'),
    ("NBL/BaseConfigurator.h", 281, "SuggestObjectId"),
    ("NBL/IpintConfigurator.cpp", 88, 'RAY = "Ray"'),
    ("NBL/IpintConfigurator.cpp", 89, 'RELAY = "Relay"'),
    ("NBLO/src/OffersCache.cpp", 580, 'UNIT_TYPE_APP_DATA_DETECTOR = "AppDataDetector"'),
    ("IS/ConfigRepo.cpp", 520, "m_snapshot->GetNames"),
    ("IS/ConfigRepo.cpp", 525, "name.GetObjectType() != objectTypeView"),
    ("IS/ConfigRepo.cpp", 541, "m_idMutex"),
    ("IS/ConfigRepo.cpp", 542, "m_suggestedIds.emplace"),
    ("P/discovery/Discovery.proto", 36, "string mac_address"),
    ("DI3/CDiscovery.cpp", 693, "m_deviceInfoCache.length(0)"),
    ("DI3/CDiscovery.cpp", 677, "EP_RUNNING"),
    ("DI3/CDiscovery.cpp", 682, "ENotReady"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 46, "mainConf.macAddress"),
    ("NBL/DiscoveryService.cpp", 119, "UNSUPPORTED"),
    ("NBL/IpintListUnit.cpp", 65, "addIntPropLocalized(streamUnit, OffersConsts::FPS_PROP"),
    ("NBL/IpintListUnit.cpp", 96, "getValue(OffersConsts::RESOLUTION_PROP"),
    ("NBL/IpintListUnit.cpp", 105, "reqUnit.WithPropertyRanges()"),
    ("NBL/IpintListUnit.cpp", 108, "picture.resolutions"),
    ("NBL/IpintConfiguratorHelper.cpp", 572, "pictureInfo.defaultFPS"),
    ("NBL/IpintConfiguratorHelper.cpp", 578, "pictureInfo.defaultResolution"),
    ("NBL/IpintListUnit.cpp", 712, "vc.streamings.size()"),
    ("NBL/IpintAddUnit.cpp", 70, "PropertyName::STREAMING_ID"),
    ("NBL/IpintAddUnit.cpp", 88, "chIter->streamings.emplace_back"),
    ("NBL/IpintAddUnit.cpp", 90, "chIter->streamings.size()"),
    ("NBL/IpintConfigurator.cpp", 1197, "Don't allow to remove the first or not-the-last stream"),
    ("NBL/IpintConfigurator.cpp", 1201, "chIt->streamings.pop_back()"),
    ("NBL/EncoderDecoderConfigurators.cpp", 294, "vs->Decoder"),
    ("NBL/DetectorConfigurator.cpp", 1455, "cameraAP != currentCameraAP"),
    ("NBL/ArchiveConfigurator.cpp", 2847, "volumes.erase(it)"),
    ("NBL/ArchiveConfigurator.cpp", 2849, "PROP_REMOVE_VOLUME_FILE"),
    ("NBL/ArchiveConfigurator.cpp", 2865, "volumes.erase(it)"),
    ("NBL/ArchiveConfigurator.cpp", 2867, "needEraseVolumeData"),
    ("NBL/ArchiveVolumeService.cpp", 121, "INVALID_ARGUMENT"),
    ("NBL/ArchiveVolumeService.cpp", 111, "permission_denied"),
    ("OS/src/CreateVolume.cpp", 226, "SMB_SHARE, REQUIRED_PARAM"),
    ("OS/src/CreateVolume.cpp", 231, "parameterGetter(USER)"),
    ("OS/src/CreateVolume.cpp", 332, "BUCKET, REQUIRED_PARAM"),
    ("OS/src/CreateVolume.cpp", 310, "USER, REQUIRED_PARAM"),
    ("VFS/newFS.cpp", 2284, "BeginFormat"),
    ("VFS/AsyncVolume.cpp", 1564, "MakeCommand<CFormatCommand>"),
    ("MMS/Storage.cpp", 1195, "Format for ObjectStorage is not supported"),
    ("MMS/Storage.cpp", 222, "IsVolumeMounted"),
    ("MMS/Storage.cpp", 246, "SendCachedEvent"),
    ("NBL/EventTransform.cpp", 2152, "out.mutable_archive()"),
    ("P/events/Events.proto", 1025, "ComponentRef archive"),
    ("NBL/IpintConfigurator.cpp", 2000, "defaultArchive.begin()"),
    ("NBL/ArchiveConfigurator.cpp", 1887, "replCtx.StorageAccessPoint"),
    ("NBL/ArchiveConfigurator.cpp", 1772, "ctx.ConstantRecording"),
    ("NBL/ArchiveConfigurator.cpp", 1775, "ctx.DayDepth"),
    ("P/domain/DomainManager.proto", 93, "repeated Node free_nodes"),
    ("P/domain/DomainManager.proto", 102, "string node_name"),
    ("NBL/DomainManager.cpp", 220, "ensureHasManagingPrivileges"),
    ("NBL/DomainManager.cpp", 276, "GetSelfInfo"),
    ("NBL/DomainManager.cpp", 298, "req.node_name() != realNodeName"),
    ("NBL/DomainManager.cpp", 308, "DomainName.in()"),
    ("NBL/DomainManager.cpp", 311, "NODE_IS_NOT_FREE"),
    ("NBL/DomainManager.cpp", 334, "E_ADDING"),
    ("NBL/DomainManager.cpp", 435, "E_REMOVING"),
    ("NBL/DomainManager.cpp", 631, "FEATURE_ACCESS_DOMAIN_MANAGING_OPS"),
    ("NBL/NodeStatesWatchdog.h", 41, "std::unordered_map<NodeName_t, SNode>"),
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
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}" + ("" if ok else f"  | есть: {got.strip()[:100]}"))
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def audit():
    print("== Ссылки заметки ==")
    text = open(NOTE, encoding="utf-8").read().splitlines()
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|idl))?:(\d+)(?:-(\d+))?`")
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
            if not os.path.isfile(os.path.join(ROOT, last)):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            lines = read(last)
            if last_line > len(lines) or first > last_line:
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{first}-{last_line} (строк {len(lines)})")
                continue
            print(f"заметка:{number} {last}:{first}{'-' + str(last_line) if last_line != first else ''} | {lines[first - 1].strip()[:100]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}\n")
    return bad, total


def acceptance():
    print("== Приёмка заметки ==")
    text = open(NOTE, encoding="utf-8").read()
    checks = {
        "тринадцать вопросов brief": len(re.findall(r"\*\*Вопрос brief\.\*\*", text)) == 13,
        "краткие ответы Н-61…Н-73": all(f"Н-{number}:" in text for number in range(61, 74)),
        "пример камеры": 'type: "DeviceIpint"' in text and 'id: "archiveBinding"' in text,
        "пример хранилища": 'type: "MultimediaStorage"' in text,
        "пример первого тома": 'type: "ArchiveVolume"' in text and 'id: "volume_size"' in text,
        "таблица каскадов": "| Что связано с устройством | Кто убирает |" in text,
        "однозначный вывод отката": "Откат с прежним uid возможен только частично" in text,
        "итог планировщика": "## 14. Итог для планировщика" in text,
        "открытые вопросы": all(f"П-{number}." in text for number in range(61, 68)),
        "П13-1…П13-16": all(f"П13-{number}." in text for number in range(1, 17)),
    }
    bad = 0
    for name, ok in checks.items():
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {name}")
    print(f"Проверок: {len(checks)}, расхождений: {bad}\n")
    return bad


if __name__ == "__main__":
    failures = anchors()
    reference_failures, references = audit()
    failures += reference_failures + acceptance()
    print(f"ИТОГ: опор {len(ANCHORS)}, ссылок-диапазонов {references}, расхождений {failures}")
