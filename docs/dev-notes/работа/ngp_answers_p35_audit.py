#!/usr/bin/env python3
"""Проверяет опоры, ссылки и состав контракта для ответов Н-186…Н-195."""

import json
from functools import cache
from pathlib import Path
import re
import subprocess

ROOT = Path(__file__).resolve().parents[3]
NOTE = ROOT / "docs/dev-notes/ngp-ответы-3.5.md"
NGP = ROOT.parent / "ngp.axxon"
CONSOLEM = ROOT.parent / "consolem"
W2C = ROOT.parent / "server-vms-course"
DETECTORS = Path("/opt/AxxonSoft/DetectorPack")
DRIVERS = Path("/opt/AxxonSoft/Ipint.DriverPack/3.0.0")
PATH_ROOTS = {
    "NGP": NGP,
    "NBL": NGP / "BL/NativeBL",
    "P": NGP / "BL/bl.grpc.proto/protos/axxonsoft/bl",
    "MM": NGP / "mmss",
    "C": CONSOLEM,
    "W2C": W2C,
    "DP": DETECTORS,
    "DRV": DRIVERS,
}
REFERENCE = re.compile(r"`([\w./-]+):(\d+)(?:-(\d+))?`")
ANCHORS = [
    ("NBL/VMDAService.cpp", 27, "PAGE_SIZE = 20"),
    ("NBL/VMDAService.cpp", 81, "FEATURE_ACCESS_SEARCH"),
    ("NBL/VMDAService.cpp", 125, "qd->EnumerateSchemes("),
    ("NBL/VMDAService.cpp", 187, "qd->Cleanup("),
    ("NBL/VMDAService.cpp", 242, "doQueryVmda(req, resp, ctx)"),
    ("NBL/VMDAService.cpp", 257, "req.camera_id()).Unqualify()"),
    ("NBL/VMDAService.cpp", 270, "HEARTBEAT_PERIOD = std::chrono::seconds(6)"),
    ("NBL/VMDAService.cpp", 313, "GetNextPortion(processResult, PAGE_SIZE)"),
    ("NBL/VMDAService.cpp", 340, "packet.intervals_size() != 0"),
    ("NBL/TrackDataSource.cpp", 40, "GetComponent<NComponents::VideoDecoder>"),
    ("NGP/vmda/Database.cpp", 1795, "schemas[i].first.c_str()"),
    ("NBL/VMDAService.cpp", 134, "set_camera_id(schemaIDs[i])"),
    ("NGP/vmda/Database.cpp", 1881, "db->Query(firstTime, lastTime, sQuery"),
    ("NGP/vmda/Database.cpp", 1921, "db->Cleanup(boost::posix_time::pos_infin)"),
    ("NGP/vmda2/vmda2.cpp", 272, "GetTableNameForSource(sourceAP)"),
    ("NGP/vmda2/SearchSession.cpp", 68, "ResourceExhousted"),
    ("NGP/vmda2/SearchSession.cpp", 144, "tran.exec(query)"),
    ("NGP/vmda2/queryExecutor/src/QueryExecutor.cpp", 271, "CleanResults("),
    ("NGP/vmda2/queryExecutor/src/QueryExecutor.cpp", 438, "m_progress = interval.limit().end_time()"),
    ("NBL/DetectorConfigurator.cpp", 1374, "setObjectsTrackingSources("),
    ("NBL/DetectorConfigurator.cpp", 1784, "ChangeVmda2Binding("),
    ("NBL/VMDAConfigurator.cpp", 900, "current.AddSource(offer.AccessPoint)"),
    ("NBL/VMDA2Configurator.cpp", 671, "ChangeVmda2Binding("),
    ("NBL/NodesConfigurator.cpp", 300, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/NodesConfigurator.cpp", 344, "return AddOfflineAnalyticsUnit("),
    ("NBL/OfflineAnalyticsConfig.cpp", 26, 'PROP_STORAGE_SOURCE = "source"'),
    ("NBL/OfflineAnalyticsConfig.cpp", 68, "sStartupType = STARTUP_TYPE_AUTO"),
    ("NBL/OfflineAnalyticsConfig.cpp", 215, "set_status(bl::config::UNIT_STATUS_ACTIVE)"),
    ("NBL/OfflineAnalyticsConfig.cpp", 237, "CONFIG_ERROR_UNIMPLEMENTED"),
    ("NBL/OfflineAnalyticsConfig.cpp", 256, "current.displayName = "),
    ("NBL/OfflineAnalyticsConfig.cpp", 334, "archive.IsEmbedded()"),
    ("NBL/OfflineAnalyticsConfig.cpp", 339, "BACKUP_SOURCE_OFFER"),
    ("NBL/OfflineAnalyticsConfig.cpp", 354, "Unqualify().ToString()"),
    ("NBL/OfflineAnalyticsConfig.cpp", 358, "GetComponent<NComponents::StorageSource>"),
    ("NBL/OfflineAnalyticsConfig.cpp", 373, "detector->IsEmbedded()"),
    ("NBL/OfflineAnalyticsConfig.cpp", 410, "CONFIG_ERROR_NOT_FOUND"),
    ("NBL/OfflineAnalyticsConfig.cpp", 462, "state->MarkRemoved()"),
    ("NBL/NodeService.cpp", 342, "mutable_has_archive_bindings()"),
    ("NBL/NodeService.cpp", 421, "add_offline_detectors()"),
    ("NBL/ComponentConverter.cpp", 271, "set_is_embedded"),
    ("NBL/ComponentConverter.cpp", 633, "set_origin_storage_source"),
    ("NBL/IpintConfiguratorHelper.cpp", 3004, "STORAGE_SOURCE_OFFER"),
    ("MM/DeviceIpint_3/StorageSource.cpp", 366, "RecordingPlaybackFactory "),
    ("MM/DeviceIpint_3/EmbeddedStorage.cpp", 184, 'Acquire("OfflineAnalytics"'),
    ("MM/DeviceIpint_3/EmbeddedStorage.cpp", 422, "GetAllowedConnectionsCount()"),
    ("DRV/Ipint.Virtual.rep", 541, '<embeddedStorageRef id="NVR"/>'),
    ("DP/CoreDetector.rep", 82, '<visualElement id="MotionDetection_mask">'),
    ("DP/CoreDetector.rep", 93, '<event id="TargetList"'),
    ("MM/MMServer/OfflineAnalytics.cpp", 248, "passEvent(messages, m_db)"),
    ("MM/MMServer/OfflineAnalytics.cpp", 249, "passEvent(messages, m_objSearcher)"),
    ("MM/MMServer/OfflineAnalytics.cpp", 458, "SetupAdditionalTags(getEventTags())"),
    ("MM/MMServer/OfflineAnalytics.cpp", 656, "requestLastTs(cont)"),
    ("MM/MMServer/OfflineAnalytics.cpp", 686, "MMSS::spAtKeyFrame, false"),
    ("MM/MMServer/OfflineAnalytics.cpp", 855, "FromMainConfig(packet.Main, settings)"),
    ("MM/MMServer/OfflineAnalytics.cpp", 857, "packet.Meta.StartupType != InfraServer::New::START_AUTO"),
    ("MM/MMServer/OfflineAnalytics.cpp", 893, "? 30 : 10"),
    ("MM/MMServer/OfflineAnalytics.cpp", 938, "SendCachedEvent("),
    ("MM/MMServer/OfflineAnalytics.cpp", 943, 'MIN_TS = "19700101T000001"'),
    ("MM/MMServer/OfflineAnalytics.cpp", 965, "ReadConfigEvents("),
    ("MM/MMServer/OfflineAnalytics.cpp", 1006, "return timestamps.back()"),
    ("MM/MMServer/OfflineAnalytics.cpp", 1041, "tags[OFFLINE_ANALYTICS_SOURCE] = m_cameraAccessPoint"),
    ("MM/MMServer/OfflineAnalytics.cpp", 1109, "m_position + 1 > sample->Header().dtTimeBegin"),
    ("NGP/Notification/EventDatabase/EventSubscription.h", 74, "m_callbackConfigurationExstension(event)"),
    ("NGP/Notification/EventDatabase/EventDatabase.cpp", 984, "m_eventWriter->Write(row)"),
    ("NGP/Notification/EventDatabase/CEventWriter.h", 21, "DEQUE_ROWS_LIMIT = 52000"),
    ("NGP/Notification/EventDatabase/CEventWriter.cpp", 68, "m_rows.erase("),
    ("NGP/Notification/CommonNotificationCpp/src/EventSendWorker.cpp", 57, "chunkedEventsMaxLength = 128"),
    ("NBL/NodeEventHistoryService.cpp", 812, "m_asipDatabase->ReadInternalEvents("),
    ("NBL/EventTransform.cpp", 759, "out.set_offline_analytics_source("),
    ("NBL/EventPermissions.cpp", 70, "CAMERA_ACCESS_ONLY_ARCHIVE"),
    ("MM/MMClient/DetectorEventFactory.cpp", 1427, "GenerateGUID(je->Id)"),
    ("MM/MMClient/DetectorEventFactory.cpp", 1429, "timestampStr.c_str()"),
    ("NBL/ArchiveConfigurator.cpp", 1026, "FEATURE_ACCESS_ARCHIVES_SETUP"),
    ("NBL/ArchiveConfigurator.cpp", 1921, "removeLiveContext("),
    ("NBL/ArchiveConfigurator.cpp", 3488, "RESERVE_SOURCE_PROP"),
    ("NBL/BackupSourceService.cpp", 79, "ARCHIVE_ACCESS_FULL"),
    ("NBL/BackupSourceService.cpp", 215, "//ensureHasPrivileges"),
    ("NBL/BackupSourceService.cpp", 241, "bs->MakeBackup(intervals)"),
    ("NBL/BackupSourceService.cpp", 315, "//ensureHasPrivileges"),
    ("NBL/BackupSourceService.cpp", 376, "bs->GetRestProgress(req.time())"),
    ("MM/MMServer/StorageBackupSource.h", 60, "public virtual CStorageSource"),
    ("MM/MMServer/StorageSource.cpp", 230, "GetArchiveReader(m_sourceId"),
    ("MM/MMServer/StorageBackupSource.cpp", 76, "NCrypto::GenerateUUID()"),
    ("MM/MMServer/StorageBackupSource.cpp", 358, "(history & task) ^ task"),
    ("MM/MMServer/StorageBackupSource.cpp", 379, "i.lower() > m_lastTimestamp"),
    ("MM/MMServer/StorageBackupSource.cpp", 466, "m_channel->GetSource(), m_sink.Get()"),
    ("MM/MMServer/StorageBackupSource.cpp", 621, "BSP_NoData"),
    ("NBL/ArchiveSupport.cpp", 574, "grpc::UNAVAILABLE"),
    ("NBL/ArchiveSupport.cpp", 577, "storage->GetHistory2("),
    ("NBL/ConfigurationService.cpp", 2733, "CONFIG_ERROR_NOT_FOUND"),
    ("NGP/Vendor/RuntimeConfig/src/Envar.cpp", 1070, "4 * 1024 * 1024"),
    ("C/api/openapi.json", 15513, "метки серверов"),
    ("C/api/openapi.json", 15526, "устройство стёрло"),
    ("C/api/openapi.json", 15728, "Секунд записи просмотрено"),
    ("notes/14-архитектура-и-решения.md", 118, "вертикального сценария keep:hits"),
]

EXPECTED_OPERATIONS = {
    "listArchiveScans", "createArchiveScan", "deleteArchiveScan",
    "listArchiveWatches", "createArchiveWatch", "patchArchiveWatch", "deleteArchiveWatch",
}
EXPECTED_SCHEMAS = {
    "ArchiveScan", "ArchiveScanCreate", "ArchiveScanResult",
    "ArchiveWatch", "ArchiveWatchCreate", "ArchiveWatchPatch",
}
EXPECTED_RPCS = {
    "P/vmda/VMDA.proto": {"EnumerateSchemes", "Cleanup", "ExecuteQuery", "ExecuteQueryTyped"},
    "P/archive/BackupSource.proto": {
        "BundleBackup", "MakeBackup", "CancelBackup", "IsBackupInProgress", "GetRestProgress",
    },
}


def git(repo, *args):
    return subprocess.check_output(["git", "-C", str(repo), *args], text=True).strip()


@cache
def source_text(name):
    first, _, rest = name.partition("/")
    if first == "W2C":
        return subprocess.check_output(["git", "-C", str(W2C), "show", f"HEAD:{rest}"], text=True)
    path = PATH_ROOTS[first] / rest if first in PATH_ROOTS else ROOT / name
    return path.read_text(encoding="utf-8-sig")


def main():
    note = NOTE.read_text(encoding="utf-8")
    errors = []

    def verify(condition, error):
        if not condition:
            errors.append(error)

    for repo, commit in ((NGP, "034b26a545"), (CONSOLEM, "07362540"), (W2C, "81244832f6")):
        actual = git(repo, "rev-parse", "HEAD")
        verify(actual.startswith(commit), f"{repo.name}: ожидался {commit}, получен {actual}")
        print(f"Ревизия {repo.name}: {actual}")

    for source, line, expected in ANCHORS:
        rows = source_text(source).splitlines()
        verify(line <= len(rows) and expected in rows[line - 1], f"Опора {source}:{line}: {expected}")

    references = list(REFERENCE.finditer(note))
    for reference in references:
        source, begin, end = reference.groups()
        first, last = int(begin), int(end or begin)
        try:
            rows = source_text(source).splitlines()
        except (OSError, UnicodeError, subprocess.CalledProcessError) as exc:
            errors.append(f"Ссылка {reference[0]}: {exc}")
            continue
        if 1 <= first <= last <= len(rows):
            print(f"{source}:{begin}{f'-{end}' if end else ''} — {rows[first - 1].strip()}")
        else:
            errors.append(f"Ссылка {reference[0]}: {len(rows)} строк")

    questions = re.findall(r"^## \d+\. Н-(\d+)", note, re.MULTILINE)
    verify(questions == list(map(str, range(186, 196))), "Вопросы должны идти от Н-186 до Н-195")
    verify(note.count("**Что значит для адаптера и поддельного NGP.**") == len(questions),
           "Нужны следствия для адаптера и подделки на каждый вопрос")

    contract = json.loads(source_text("C/api/openapi.json"))
    operations = {
        operation["operationId"]
        for path in contract["paths"].values()
        for operation in path.values()
        if isinstance(operation, dict) and "operationId" in operation
    } & EXPECTED_OPERATIONS
    schemas = set(contract["components"]["schemas"]) & EXPECTED_SCHEMAS
    verify(operations == EXPECTED_OPERATIONS, "Набор операций consolem отличается")
    verify(schemas == EXPECTED_SCHEMAS, "Набор схем consolem отличается")
    for path, expected in EXPECTED_RPCS.items():
        methods = set(re.findall(r"\brpc\s+(\w+)", source_text(path)))
        verify(methods == expected, f"{path}: набор RPC отличается")
        print(f"{path}: {len(methods)} RPC")

    detectors = sorted(DETECTORS.rglob("*.rep"))
    marker = re.compile(r"offline|archive|off[-_ ]line", re.IGNORECASE)
    matches = [path.relative_to(DETECTORS) for path in detectors
               if marker.search(path.read_text(encoding="utf-8-sig"))]
    verify(bool(detectors), "Пакет детекторов не найден")
    verify(not matches, f"Нужна проверка признаков в DetectorPack: {matches}")
    print(f"DetectorPack: {len(detectors)} файлов .rep, совпадений с offline/archive/off-line: {len(matches)}")
    print(f"Контракт: {len(operations)} операций, {len(schemas)} схем")
    for error in errors:
        print(f"РАСХОЖДЕНИЕ: {error}")
    print(f"Итог: опор {len(ANCHORS)}, ссылок {len(references)}, расхождений {len(errors)}")
    return bool(errors)


if __name__ == "__main__":
    raise SystemExit(main())

