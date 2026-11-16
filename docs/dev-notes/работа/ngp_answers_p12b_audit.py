#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-1.2б.md (Н-56…Н-60).

1. Опорные утверждения: ожидаемый текст присутствует в указанной строке.
2. Обязательные фрагменты: вопросы, пример, таблица отказов и проверки стенда.
3. Все ссылки `путь:строка` заметки: файл существует, диапазон находится в нём.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_p12b_audit.py > docs/dev-notes/работа/ngp_answers_p12b_audit.out.txt
"""
import os
import re
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-1.2б.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "GH": "../ngp.axxon/Primitives/GrpcHelpers",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "DI3": "../ngp.axxon/mmss/DeviceIpint_3",
    "AH": "../ngp.axxon/CIS/AppHost",
    "C": "../consolem",
}

ANCHORS = [
    ("C/tests/api-bulk.js", 47, 'createUnit: { kind: "det"'),
    ("C/api/BACKEND.md", 116, "SERVER_OFFLINE"),
    ("P/config/ConfigurationService.proto", 199, "message ChangeConfigRequest"),
    ("P/config/ConfigurationService.proto", 201, "repeated Unit added"),
    ("P/config/ConfigurationService.proto", 204, "bool force_add_units"),
    ("P/config/ConfigurationService.proto", 213, "TODO: add unit id"),
    ("P/config/ConfigurationService.proto", 219, "repeated string added"),
    ("P/config/Property.proto", 20, "string id"),
    ("P/config/Property.proto", 28, "string value_string"),
    ("P/config/Property.proto", 29, "int32 value_int32"),
    ("P/config/Errors.proto", 8, "CONFIG_ERROR_UNKNOWN"),
    ("P/groups/GroupManager.proto", 34, "message SetObjectsMembershipRequest"),
    ("P/groups/GroupManager.proto", 41, "message SetObjectsMembershipResponse"),
    ("P/domain/Domain.proto", 360, "repeated string group_ids"),
    ("P/domain/Domain.proto", 652, "string access_point"),
    ("P/domain/Domain.proto", 659, "message BatchGetCamerasRequest"),
    ("NBL/ConfigurationService.cpp", 146, "on_changeconfig_error"),
    ("NBL/ConfigurationService.cpp", 153, "CONFIG_ERROR_UNKNOWN"),
    ("NBL/ConfigurationService.cpp", 154, "fanout request has failed"),
    ("NBL/ConfigurationService.cpp", 165, "req.removed()"),
    ("NBL/ConfigurationService.cpp", 176, "splitChangeConfigRequest"),
    ("NBL/ConfigurationService.cpp", 179, "req.added()"),
    ("NBL/ConfigurationService.cpp", 223, "struct MergingOutputIteratorChangeConfig"),
    ("NBL/ConfigurationService.cpp", 231, "operator="),
    ("NBL/ConfigurationService.cpp", 239, "other->added()"),
    ("NBL/ConfigurationService.cpp", 2012, "ChangeConfigInternalHandler"),
    ("NBL/ConfigurationService.cpp", 2044, "catch (const std::exception& ex)"),
    ("NBL/ConfigurationService.cpp", 2062, "ChangeConfigHandler"),
    ("NBL/ConfigurationService.cpp", 2081, "std::chrono::seconds(60)"),
    ("NBL/ConfigurationService.cpp", 2486, "scheduleAddUnits"),
    ("NBL/ConfigurationService.cpp", 2492, "loader.Load"),
    ("NBL/ConfigurationService.cpp", 2544, "commitAsyncOp"),
    ("NBL/ConfigurationService.cpp", 2546, "CommitAsync"),
    ("NBL/ConfigurationService.cpp", 2549, "AsyncRun"),
    ("NBL/ConfigurationService.cpp", 2558, "CancelPromise"),
    ("NBL/ConfigurationService.cpp", 2563, "grpc::ABORTED"),
    ("NBL/ConfigurationService.cpp", 2577, "toReload.length()"),
    ("NBL/ConfigurationService.cpp", 2596, "toRestart.length()"),
    ("NBL/ConfigurationService.cpp", 2695, "scheduleAddUnits"),
    ("NBL/ConfigurationService.cpp", 2707, "force_add_units"),
    ("NBL/ConfigurationService.cpp", 2720, "req.added()"),
    ("NBL/ConfigurationService.cpp", 2722, "parentUnit.units()"),
    ("NBL/ConfigurationService.cpp", 2728, "PrepareAddUnit"),
    ("NBL/ConfigurationService.cpp", 2768, "unitConfigurator->AddUnit"),
    ("NBL/ConfigurationService.cpp", 2776, "force_add_units"),
    ("NBL/ConfigurationService.cpp", 1819, "IsCancelled"),
    ("NBL/ConfigurationService.cpp", 2002, "IsCancelled"),
    ("NBL/ConfigurationService.cpp", 361, "void Run"),
    ("NBL/ConfigurationService.cpp", 369, "MakeSpawn"),
    ("NBL/NodesConfigurator.cpp", 288, "PrepareAddUnit"),
    ("NBL/NodesConfigurator.cpp", 290, "UNIT_TYPE_AVDETECTOR"),
    ("NBL/NodesConfigurator.cpp", 294, "PrepareAddDetectorUnit"),
    ("NBL/NodesConfigurator.cpp", 336, "UNIT_TYPE_AVDETECTOR"),
    ("NBL/NodesConfigurator.cpp", 340, "AddDetectorUnit"),
    ("NBL/DetectorConfigurator.cpp", 99, 'MOTION_DETECTOR = "MotionDetection"'),
    ("NBL/DetectorConfigurator.cpp", 1555, "RemoveUnit"),
    ("NBL/DetectorConfigurator.cpp", 1584, "MarkRemoved"),
    ("NBL/DetectorConfigurator.cpp", 2019, "SUBDETECTORS_ONLY_FOR_FULL_TRACKER"),
    ("NBL/DetectorConfigurator.cpp", 2020, "crossoneline"),
    ("NBL/DetectorConfigurator.cpp", 2117, "AddDetectorUnit"),
    ("NBL/DetectorConfigurator.cpp", 2121, "SuggestObjectId"),
    ("NBL/DetectorConfigurator.cpp", 2183, "displayName.empty()"),
    ("NBL/DetectorConfigurator.cpp", 2206, "CreateNewState"),
    ("NBL/DetectorConfigurator.cpp", 2208, "Qualify().ToString()"),
    ("NBL/DetectorConfigurator.cpp", 2218, "return ap"),
    ("NBL/DetectorConfigurator.cpp", 2258, "boost::optional<std::string const&> detector"),
    ("NBL/DetectorConfigurator.cpp", 2281, "cit == index.end()"),
    ("NBL/DetectorConfigurator.cpp", 2283, "PROP_DETECTOR_TYPE"),
    ("NBL/DetectorConfigurator.cpp", 2288, "DISPLAY_NAME"),
    ("NBL/DetectorConfigurator.cpp", 2295, "PROP_STREAMING_ID"),
    ("NBL/DetectorConfigurator.cpp", 2333, "else"),
    ("NBL/DetectorConfigurator.cpp", 2346, "VIDEO_CHANNEL_UNITTYPE"),
    ("NBL/DetectorConfigurator.cpp", 2365, "can't find camera"),
    ("NBL/DetectorConfigurator.cpp", 2442, "streamsMap.empty()"),
    ("NBL/DetectorConfigurator.cpp", 2536, "changePropertiesFromPublicParams"),
    ("NBL/DetectorConfigurator.cpp", 2633, "RemoveDetectorsOnCameraRemove"),
    ("NBL/DetectorConfigurator.cpp", 2675, "MarkRemoved"),
    ("NBL/DetectorConfigurator.cpp", 2689, "RemoveSubDetectorsOnDetectorRemove"),
    ("NBL/DetectorConfigurator.cpp", 2732, "MarkRemoved"),
    ("NBL/DetectorConfigurator.cpp", 2742, "RemoveTrackersOnDetectorRemove"),
    ("NBL/DetectorConfigurator.cpp", 2780, "DeleteDetectorTrakers"),
    ("NBL/DetectorConfigurator.cpp", 2791, "ListAVDetectors"),
    ("NBL/DetectorConfigurator.cpp", 2800, "WithSubunits"),
    ("NBL/DetectorConfigurator.cpp", 2849, "AddStrippedDetectorUnit"),
    ("NBL/DetectorConfigurator.cpp", 2939, "add_factory"),
    ("NBL/DetectorConfigurator.cpp", 2942, "PROP_DETECTOR_TYPE"),
    ("NBL/DetectorConfigurator.cpp", 2965, "detectorInfoRef.detector"),
    ("NBL/DetectorConfigurator.cpp", 3306, "CreateDetectorInterceptors"),
    ("NBL/DetectorConfigurator.cpp", 3310, "RemoveSubDetectorsOnDetectorRemove"),
    ("NBL/DetectorConfigurator.cpp", 1274, "lastModificationTime"),
    ("NBL/DetectorConfigurator.cpp", 1305, "DISPLAY_NAME"),
    ("NBL/DetectorConfigurator.cpp", 440, "saveToPacketFull"),
    ("NBL/DetectorConfigurator.cpp", 471, "FriendlyName.LongForm"),
    ("NBL/IpintConfigurator.cpp", 541, "PrepareAddUnit"),
    ("NBL/IpintConfigurator.cpp", 560, "VIDEO_DETECTOR_UNITTYPE"),
    ("NBL/IpintConfigurator.cpp", 1143, "std::string groupName"),
    ("NBL/IpintConfigurator.cpp", 1157, "coalesceApply"),
    ("NBL/IpintAddUnit.cpp", 94, "AddVideoDetectorUnit"),
    ("NBL/IpintAddUnit.cpp", 116, "dName.empty()"),
    ("NBL/IpintAddUnit.cpp", 150, "Find free ID"),
    ("NBL/IpintAddUnit.cpp", 197, "qualify(parentUnit"),
    ("NBL/IpintAddUnit.cpp", 204, "AddVideoDetector"),
    ("NBL/IpintAddUnit.cpp", 208, "DETECTOR_NAME"),
    ("NBL/IpintChangeUnit.cpp", 18, "changeUnit"),
    ("NBL/IpintChangeUnit.cpp", 22, "changePropertiesFromPublicParams"),
    ("NBL/IpintChangeUnit.cpp", 322, "ChangeVideoChannel"),
    ("NBL/IpintChangeUnit.cpp", 351, "changeUnit"),
    ("NBL/IpintChangeUnit.cpp", 957, "ChangeVideoDetector"),
    ("NBL/IpintChangeUnit.cpp", 968, "DISPLAY_NAME"),
    ("NBL/IpintChangeUnit.cpp", 1183, "changePropertiesFromPublicParams"),
    ("NBL/IpintChangeUnit.cpp", 1193, "modelProps"),
    ("NBL/IpintRemoveUnit.cpp", 31, "RemoveVideoDetector"),
    ("NBL/IpintRemoveUnit.cpp", 43, "detectors.end()"),
    ("NBL/IpintRemoveUnit.cpp", 49, "detectors.erase"),
    ("NBL/IpintConfiguratorHelper.cpp", 1267, "initVideoDetector"),
    ("NBL/IpintConfiguratorHelper.cpp", 1281, "initVideoDetectorProperties"),
    ("NBL/IpintConfiguratorHelper.cpp", 1310, "newDevice.detectors"),
    ("NBL/IpintListUnit.cpp", 804, "ListAVDetectors"),
    ("NBL/UnitConfigurator.cpp", 93, 'DISPLAY_NAME = "display_name"'),
    ("NBL/UnitConfigurator.cpp", 101, 'DETECTOR_NAME = "detector_name"'),
    ("NBL/BatchLoader.h", 183, "AcquireExistingState"),
    ("NBL/BatchLoader.h", 189, "Loaded(id)"),
    ("NBL/BatchLoader.h", 191, "configuration packet is not found"),
    ("NBL/BatchLoader.cpp", 541, "SuggestObjectId"),
    ("NBL/BatchLoader.cpp", 546, "SuggestObjectId"),
    ("NBL/ConfiguratorUtils.h", 87, "ConfigStateAction"),
    ("NBL/ConfiguratorUtils.h", 112, "MarkRemoved"),
    ("NBL/ConfiguratorUtils.h", 126, "ConfigStateAction::Removing"),
    ("NBL/ConfiguratorUtils.h", 127, "changeSet.Removed"),
    ("NBL/SendFanoutRequest.h", 39, "onResponse"),
    ("NBL/SendFanoutRequest.h", 47, "onError"),
    ("NBL/SendFanoutRequest.h", 51, "m_makeErrorResponseFunc"),
    ("NBL/GroupManager.cpp", 53, "addOffer"),
    ("NBL/GroupManager.cpp", 67, "std::set<std::string> groups"),
    ("NBL/GroupManager.cpp", 74, "req.removed_objects()"),
    ("NBL/GroupManager.cpp", 81, "req.added_objects()"),
    ("NBL/GroupManager.cpp", 89, "DEFUALT_GROUP_ID"),
    ("NBL/GroupManager.cpp", 224, "executeOnAnotherNode"),
    ("NBL/GroupManager.cpp", 233, "on_error"),
    ("NBL/GroupManager.cpp", 238, "failed_added_objects"),
    ("NBL/GroupManager.cpp", 241, "failed_removed_objects"),
    ("NBL/GroupManager.cpp", 254, "nodeResp"),
    ("NBL/GroupManager.cpp", 269, "executeOnCurrentNode"),
    ("NBL/GroupManager.cpp", 275, "MAX_ATTEMPTS"),
    ("NBL/GroupManager.cpp", 286, "grpc::StatusCode::INTERNAL"),
    ("NBL/GroupManager.cpp", 334, "SetObjectsMembershipHandler"),
    ("NBL/GroupManager.cpp", 351, "GetNodeName"),
    ("NBL/GroupManager.cpp", 360, "GetNodeName"),
    ("NBL/GroupManager.cpp", 370, "ForceSyncConfigSnapshot"),
    ("NBL/ArchiveInterceptors.cpp", 49, "RemoveBindingOnCameraChange"),
    ("NBL/ArchiveInterceptors.cpp", 58, "VIDEO_SOURCE_OFFER"),
    ("NBL/ArchiveInterceptors.cpp", 111, "RemoveStorageSourceOnOriginRemove"),
    ("NBL/ArchiveInterceptors.cpp", 120, "APPLICATION_DATA_SOURCE_OFFER"),
    ("NBL/ArchiveInterceptors.cpp", 164, "sources.erase"),
    ("NBL/ArchiveInterceptors.cpp", 168, "src.Reserve"),
    ("NBL/ArchiveInterceptors.cpp", 343, "RemoveStorageSourceOnOriginRemove"),
    ("NBL/ComponentConverter.cpp", 252, "GroupIds"),
    ("NBL/ComponentConverter.cpp", 256, "add_group_ids"),
    ("NBL/NodeService.cpp", 1469, "BatchGetCamerasHandler"),
    ("NBL/NodeService.cpp", 1498, "cameras.find"),
    ("NBL/NodeService.cpp", 1505, "fillCamera"),
    ("NBL/DomainService.cpp", 301, "BatchGetCamerasHandler"),
    ("NBL/DomainService.cpp", 306, "split_request_by_node"),
    ("NBL/RequestSender.h", 167, "callTimeout"),
    ("NBL/RequestSender.h", 178, "AsyncSimpleGrpcCall"),
    ("IS/ConfigRepo.cpp", 208, "CommitAsync"),
    ("IS/ConfigRepo.cpp", 213, "commitOp"),
    ("IS/ConfigRepo.cpp", 221, "Commit(changeset"),
    ("IS/ConfigRepo.cpp", 511, "SuggestObjectId"),
    ("IS/ConfigRepo.cpp", 547, "++objectId"),
    ("IS/ConfigRepo.cpp", 552, "GenerateUUIDString"),
    ("IS/ConfigRepo.cpp", 554, "fmt::to_string(objectId)"),
    ("DI3/DeviceIpintApp.cpp", 126, "GetLicenseChecker"),
    ("DI3/DeviceIpintApp.cpp", 138, 'Acquire("DeviceIpint"'),
    ("DI3/DeviceIpintApp.cpp", 151, 'Acquire("DeviceNVR"'),
    ("DI3/CVideoSource.cpp", 594, "setTimerLicense"),
    ("DI3/CVideoSource.cpp", 627, "OnStreamEnabled"),
    ("DI3/CVideoSource.cpp", 628, "NotEnough"),
    ("DI3/VideoChannelLeaseManager.cpp", 88, "ELeaseAcquireResult acquire"),
    ("DI3/VideoChannelLeaseManager.cpp", 118, 'Acquire("DeviceIpint"'),
    ("DI3/VideoChannelLeaseManager.cpp", 123, "NotEnough"),
    ("AH/HostProcess/HostProcessImpl.cpp", 409, "OnLicenseFailed"),
    ("AH/HostProcess/HostProcessImpl.cpp", 413, "ESSLicenseFailed"),
    ("GH/src/GrpcServer.cpp", 255, "m_cancellation.GetToken"),
    ("GH/src/GrpcServer.cpp", 261, "cancellationToken"),
    ("GH/include/GrpcHelpers/GrpcSpawnCommon.h", 21, "struct CancelPromise"),
    ("GH/include/GrpcHelpers/GrpcSpawnCommon.h", 30, "get_cancellable_token"),
    ("GH/include/GrpcHelpers/GrpcSpawnCommon.h", 288, "make_cancellation"),
    ("GH/include/GrpcHelpers/GrpcSpawnCommon.h", 290, "DummyFinalTag"),
    ("GH/include/GrpcHelpers/GrpcSpawnCommon.h", 292, "Proceed(bool)"),
    ("GH/include/GrpcHelpers/GrpcSpawnCommon.h", 295, "AsyncNotifyWhenDone"),
    ("internal/ngp/cameras.go", 151, "BatchGetCameras"),
    ("internal/ngp/cameras.go", 156, "func (c *Conn) BatchGetCameras"),
]

REQUIRED = [
    "## 1. Н-56. Создание детектора",
    "## 2. Н-57. Удаление и имя детектора",
    "## 3. Н-58. Коды отказа по шагу",
    "## 4. Н-59. Состав папок",
    "## 5. Н-60. Срок обработки `ChangeConfig`",
    'type: "AVDetector"',
    'id: "detector" value_string: "MotionDetection"',
    "CONFIG_ERROR_UNKNOWN",
    "SERVER_OFFLINE",
    "LICENSE_EXCEEDED",
    "failed_added_objects",
    "removed=C\\D",
    "added=D\\C",
    "DummyFinalTag::Proceed",
    "П12-8",
    "П12-9",
    "П12-10",
    "П12-11",
    "П12-12",
    "П-56",
    "П-57",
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
        suffix = "" if ok else f"  | есть: {got.strip()[:100]}"
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}{suffix}")
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def required(note_text):
    print("== Обязательные фрагменты ==")
    bad = 0
    for fragment in REQUIRED:
        ok = fragment in note_text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {fragment}")
    print(f"Всего фрагментов: {len(REQUIRED)}, расхождений: {bad}\n")
    return bad


def audit(note_lines):
    print("== Ссылки заметки ==")
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|json|js))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for number, line in enumerate(note_lines, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            first, last_line = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            full_path = os.path.join(ROOT, last)
            if not os.path.isfile(full_path):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            lines = read(last)
            if last_line > len(lines) or first > last_line or first < 1:
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{first}-{last_line} (строк {len(lines)})")
                continue
            print(f"заметка:{number} {last}:{first}{'-' + str(last_line) if last_line != first else ''} | {lines[first - 1].strip()[:100]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    with open(NOTE, encoding="utf-8") as note_file:
        content = note_file.read()
    failures = anchors() + required(content) + audit(content.splitlines())
    print(f"\nИТОГ: расхождений {failures}")
    sys.exit(1 if failures else 0)
