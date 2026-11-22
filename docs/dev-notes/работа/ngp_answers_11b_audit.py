#!/usr/bin/env python3
"""Самопроверка docs/dev-notes/ngp-ответы-1.1б.md (Н-49…Н-50).

Проверяет опорные строки C++, proto и Go, обязательные выводы и все ссылки
`путь:строка` из заметки. Опоры сняты на ngp.axxon `13eb1a57fb` и коде бакенда
времени заметки: на более поздних ревизиях (пин `64aaee1c65` с 2026-11-23)
расхождения ожидаемы, и опору PIN намеренно не обновляли. Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_11b_audit.py > docs/dev-notes/работа/ngp_answers_11b_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-1.1б.md")
ABBR = {
    "NBL": "../ngp.axxon/BL/NativeBL",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "ISIDL": "../ngp.axxon/CIS/InfraServer_IDL",
    "IS": "../ngp.axxon/CIS/InfraServer",
}

ANCHORS = [
    ("docs/plans/1.1-одна-правка.md", 310, "Н-49. Чтение после записи и очистка полей"),
    ("docs/plans/1.1-одна-правка.md", 311, "Н-50. Права заранее и сосед по пакету"),
    ("NBL/DomainService.cpp", 173, "PerformBroadcastSearch"),
    ("NBL/DomainService.cpp", 180, "AsyncListCameras"),
    ("NBL/BroadcastSearch.h", 194, "nodeReq"),
    ("NBL/BroadcastSearch.h", 201, "MAX_BATCH"),
    ("NBL/BroadcastSearch.h", 220, "InheritNGPAuthToken"),
    ("NBL/NodeService.cpp", 879, "m_repLoader"),
    ("NBL/NodeService.cpp", 893, "m_provider->Get()"),
    ("NBL/NodeService.cpp", 894, "CamerasSorted"),
    ("NBL/NodeService.cpp", 937, "fillCamera"),
    ("NBL/TopologyProvider.cpp", 519, "SubscribeLocal"),
    ("NBL/TopologyProvider.cpp", 524, "SubscribeShared"),
    ("NBL/ConfigSnapshot.cpp", 84, "std::any_of"),
    ("NBL/ConfigSnapshot.cpp", 99, "SConfigChangedEvent"),
    ("NBL/ConfigSnapshot.cpp", 175, "needLaunchTask"),
    ("NBL/ConfigSnapshot.cpp", 195, "boost::asio::post"),
    ("NBL/ConfigSnapshot.cpp", 235, "loadObjectsUnsafe"),
    ("NBL/ConfigSnapshot.cpp", 320, "GetChangedConfig"),
    ("NBL/ConfigSnapshot.cpp", 343, "h.handler"),
    ("NBL/TopologyProvider.cpp", 466, "parseOffers"),
    ("NBL/ComponentConverter.cpp", 101, "set_display_id"),
    ("NBL/ComponentConverter.cpp", 102, "set_display_name"),
    ("NBL/ComponentModel.cpp", 623, "ChannelDisplayName"),
    ("NBL/ComponentModel.cpp", 624, "ChannelDisplayId"),
    ("NBL/ComponentModel.cpp", 627, "ChannelDisplayId.empty()"),
    ("NBL/ComponentModel.cpp", 628, "accessPointIds.front()"),
    ("NBL/ComponentModel.cpp", 1620, "SetDisplayName"),
    ("NBL/ComponentModel.cpp", 1621, "SetDisplayId"),
    ("NBL/ConfigurationService.cpp", 2546, "CommitAsync"),
    ("NBL/ConfigurationService.cpp", 2566, "commitStatus->Done"),
    ("NBL/ConfigurationService.cpp", 2615, "waitConfigRepoInSync"),
    ("NBL/ConfigurationService.cpp", 2619, "ForceSyncConfigSnapshot"),
    ("NBL/ConfigurationService.cpp", 2684, "current->Number >= cr.RepoRevision.Number"),
    ("NBL/ConfigSnapshot.cpp", 387, "cs->Sync"),
    ("NBL/ConfigSnapshot.cpp", 388, "future.get()"),
    ("NBL/ConfigurationService.cpp", 2074, "SendFanoutRequest"),
    ("NBL/ConfigurationService.cpp", 2084, "runMacrosRequest"),
    ("NBL/ConfigurationService.cpp", 1782, "GetHandlerNodeByUID"),
    ("NBL/ConfigurationService.cpp", 1805, "AsyncListUnits"),
    ("NBL/BatchLoader.cpp", 247, "GetSeveralConfigs"),
    ("IS/ConfigRepo.cpp", 415, "WithFillConfig"),
    ("IS/ConfigRepo.cpp", 422, "fill(packet, mask, empty)"),
    ("NBL/NodeService.cpp", 970, "m_provider->Get()"),
    ("NBL/NodeService.cpp", 999, "fillCamera"),
    ("IS/Domain.cpp", 459, "GetNodeRefCache"),
    ("IS/Domain.cpp", 460, "if (!refCache)"),
    ("IS/Domain.cpp", 497, "commit->Execute"),
    ("NBL/IpintChangeUnit.cpp", 333, "DISPLAY_NAME"),
    ("NBL/IpintChangeUnit.cpp", 335, "DISPLAY_ID"),
    ("NBL/FriendlyNameDecorator.cpp", 12, "DEFAULT_SEPARATOR"),
    ("NBL/FriendlyNameDecorator.cpp", 13, "DEFAULT_CHANNEL_ID"),
    ("NBL/FriendlyNameDecorator.cpp", 34, "IsSingleChannelCamera"),
    ("NBL/FriendlyNameDecorator.cpp", 37, "deviceComp->DisplayId()"),
    ("NBL/FriendlyNameDecorator.cpp", 39, "DEFAULT_SEPARATOR"),
    ("NBL/FriendlyNameDecorator.cpp", 41, "extractObjectId"),
    ("NBL/IpintListUnit.cpp", 588, "DisplayIdDecorator"),
    ("NBL/IpintListUnit.cpp", 602, "set_display_id"),
    ("NBL/IpintListUnit.cpp", 648, "it->second.empty()"),
    ("NBL/IpintListUnit.cpp", 654, "if (isNVR || !displayId.empty())"),
    ("NBL/IpintListUnit.cpp", 656, "std::to_string(vc.id)"),
    ("internal/kinds/source.go", 28, "display_id"),
    ("internal/index/build.go", 222, "camera.DisplayID"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 44, "PROP_NAME_PASSWORD"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 45, "useDefaultAuthentication = mainConf.password.empty()"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 116, "PROP_NAME_USE_DEFAULT_AUTHENTICATION"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 118, "PROP_NAME_PASSWORD"),
    ("NBL/SharedKVStorageService.cpp", 208, "req.items_size() == 0"),
    ("NBL/SharedKVStorageService.cpp", 213, "AppendBack"),
    ("NBL/SharedKVStorageService.cpp", 231, "loadRecordsIfChanged"),
    ("NBL/SharedKVStorageService.cpp", 114, "stripped ? nis::CONF_NONE : nis::CONF_MAIN"),
    ("NBL/SharedKVStorageService.cpp", 116, "GetChangedConfig"),
    ("NBL/SharedKVStorageService.cpp", 246, "set_key"),
    ("NBL/SharedKVStorageService.cpp", 247, "set_revision"),
    ("NBL/SharedKVStorageService.cpp", 249, "packet.Main.Data.length() == 0"),
    ("NBL/SharedKVStorageService.cpp", 257, "AsyncWriteAll"),
    ("IS/ConfigSnapshot.cpp", 278, "std::strcmp"),
    ("IS/ConfigSnapshot.cpp", 279, "EIsNotChanged"),
    ("IS/ConfigRepo.cpp", 504, "fill(packet, mask, info.Version)"),
    ("ISIDL/ConfigManagement.idl", 122, "CONF_NONE"),
    ("ISIDL/ConfigManagement.idl", 123, "CONF_MAIN"),
    ("P/config/SharedKeyValueStorage.proto", 68, "GetRecordsStreamRequest"),
    ("P/config/SharedKeyValueStorage.proto", 78, "SharedKVRecordInfo info"),
    ("P/config/SharedKeyValueStorage.proto", 81, "chunk_data"),
    ("P/security/SecurityService.proto", 162, "ListUserGlobalPermissions"),
    ("NBL/SecurityService.cpp", 4025, "GetActiveRoles"),
    ("NBL/SecurityService.cpp", 4031, "MergeUpdate"),
    ("P/security/GlobalPermissions.proto", 16, "feature_access"),
    ("P/security/GlobalPermissions.proto", 57, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/NodeService.cpp", 906, "HasCameraAccess"),
    ("NBL/NodeService.cpp", 2142, "set_camera_access"),
    ("P/domain/Domain.proto", 333, "camera_access"),
    ("P/security/ObjectsPermissions.proto", 41, "CAMERA_ACCESS_FULL = 60"),
    ("NBL/SecurityService.cpp", 4172, "USER_RIGHTS_SETUP_ACCESS_DEVICES_RIGHTS_ONLY"),
    ("NBL/SecurityService.cpp", 4219, "req.role_id()"),
    ("P/security/SecurityService.Internal.proto", 32, "CheckObjectsAccessGranted"),
    ("NBL/IpintConfigurator.cpp", 818, "UnqualifiedServiceName"),
    ("NBL/IpintConfigurator.cpp", 833, "PROP_LAST_MODIFICATION_TIME"),
    ("NBL/IpintConfigurator.cpp", 876, "VIDEO_CHANNEL_UNITTYPE"),
    ("NBL/IpintConfigurator.cpp", 896, "VIDEO_STREAMING_UNITTYPE"),
    ("NBL/IpintConfigurator.cpp", 923, "VIDEO_DETECTOR_UNITTYPE"),
    ("NBL/IpintConfigurator.cpp", 963, "MICROPHONE_UNITTYPE"),
    ("NBL/IpintConfigurator.cpp", 970, "canModifyCameraComponent"),
    ("NBL/IpintConfigurator.cpp", 977, "TELEMETRY_UNITTYPE"),
    ("NBL/IpintConfigurator.cpp", 1002, "IODEVICE_UNITTYPE"),
    ("NBL/IpintConfigurator.cpp", 1036, "SPEAKER_UNITTYPE"),
    ("NBL/IpintConfigurator.cpp", 1050, "TEXTEVENT_UNITTYPE"),
    ("NBL/IpintConfigurator.cpp", 1074, "EMBEDDEDSTORAGE_UNITTYPE"),
    ("NBL/IpintConfigurator.cpp", 86, "VideoChannel"),
    ("NBL/IpintConfigurator.cpp", 87, "Streaming"),
    ("NBL/IpintConfigurator.cpp", 88, "Ray"),
    ("NBL/IpintConfigurator.cpp", 89, "Relay"),
    ("NBL/IpintConfigurator.cpp", 90, "Detector"),
    ("NBL/IpintConfigurator.cpp", 91, "Microphone"),
    ("NBL/IpintConfigurator.cpp", 92, "EmbeddedStorage"),
    ("NBL/IpintConfigurator.cpp", 93, "FormatLink"),
    ("NBL/IpintConfigurator.cpp", 94, "TextEventSource"),
    ("NBL/IpintConfigurator.cpp", 95, "Speaker"),
    ("NBL/IpintConfigurator.cpp", 96, "IO"),
    ("NBL/IpintConfigurator.cpp", 97, "Telemetry"),
    ("NBL/IpintConfigurator.cpp", 98, "Tracker"),
    ("NBL/IpintConfigurator.cpp", 99, "VisualElement"),
    ("NBL/IpintConfigurator.cpp", 100, "PrivacyMask"),
    ("NBL/DetectorConfigurator.cpp", 1197, "ConfigPackets()->Order"),
    ("NBL/DetectorConfigurator.cpp", 1264, "DetectorConfigState"),
    ("NBL/IpintChangeUnit.cpp", 434, "DISPLAY_NAME"),
    ("NBL/IpintConfigurator.cpp", 930, "canModifyDetectors"),
    ("internal/ngp/cameras.go", 115, "len(item.GetPtzs()) > 0"),
    ("internal/ngp/cameras.go", 117, "GetVideoStreams"),
    ("internal/kinds/source.go", 84, '"Streaming"'),
    ("internal/kinds/source.go", 85, '"AVDetector"'),
    ("internal/kinds/source.go", 86, '"MultimediaStorage"'),
    ("internal/index/load.go", 91, 'case "DeviceIpint"'),
    ("proto/ngp/PIN", 1, "commit=13eb1a57fb"),
]

REQUIRED = [
    "Н-49 (а) — частично",
    "Н-49 (б) — да, пустая строка принимается",
    "Н-49 (в) — частично",
    "Н-49 (г) — частично",
    "Н-50 (а) — да",
    "Н-50 (б) — да",
    "info.revision` пуст",
    "одного такого запроса для опроса изменений недостаточно",
    "Microphone.display_name",
    "CAM-17.1",
    "П-52",
]

FORBIDDEN = [
    "Результат будет внесён после прогона скрипта",
    "ListUnitsStream` не отдаёт пароль» верно",
    "хотя бы одна активная роль не даёт нужных прав",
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
        suffix = "" if ok else f"  | есть: {got.strip()[:90]}"
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}{suffix}")
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def phrases():
    print("== Обязательные и запрещённые фрагменты ==")
    text = open(NOTE, encoding="utf-8").read()
    bad = 0
    for fragment in REQUIRED:
        ok = fragment in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] обязательный: {fragment}")
    for fragment in FORBIDDEN:
        ok = fragment not in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] отсутствует: {fragment}")
    print(f"Обязательных: {len(REQUIRED)}, запрещённых: {len(FORBIDDEN)}, расхождений: {bad}\n")
    return bad


def audit():
    print("== Ссылки заметки ==")
    text = open(NOTE, encoding="utf-8").read().splitlines()
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|idl))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for no, line in enumerate(text, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            first, last_line = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            if not os.path.isfile(os.path.join(ROOT, last)):
                bad += 1
                print(f"[нет файла] заметка:{no} {last}")
                continue
            lines = read(last)
            if last_line > len(lines) or first > last_line:
                bad += 1
                print(f"[вне файла] заметка:{no} {last}:{first}-{last_line} (строк {len(lines)})")
                continue
            print(f"заметка:{no} {last}:{first}{'-' + str(last_line) if last_line != first else ''} | {lines[first - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    failures = anchors() + phrases() + audit()
    print(f"\nИТОГ: расхождений {failures}")
