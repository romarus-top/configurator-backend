#!/usr/bin/env python3
"""Проверка заметки docs/dev-notes/ngp-ответы-2.1.md (Н-113…Н-125).

1. Опорные утверждения: ожидаемый текст есть в указанной строке.
2. Все ссылки `путь:строка` заметки: файл существует, диапазон входит в файл.
3. Структура: 13 вопросов, 13 следствий, операции этапа, запрещённые слова.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_p21_audit.py > docs/dev-notes/работа/ngp_answers_p21_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-2.1.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "NBC": "../ngp.axxon/BL/NativeBL.common/include/common",
    "MMSS": "../ngp.axxon/mmss/MMServer",
    "DIP": "../ngp.axxon/mmss/DeviceIpint_3",
    "MME": "../ngp.axxon/mmss/MMExport",
    "HP": "../ngp.axxon/mmss/HttpPlugin",
    "C": "../consolem",
}

ANCHORS = [
    ("P/archive/ArchiveSupport.proto", 197, "message GetHistory2Request"),
    ("P/archive/ArchiveSupport.proto", 231, "FULL = 0"),
    ("P/archive/ArchiveSupport.proto", 256, "message GetCalendarRequest"),
    ("P/archive/ArchiveSupport.proto", 267, "Requested days list"),
    ("NBL/ArchiveSupport.cpp", 572, "ResolveServant<MMSS::StorageSource>"),
    ("NBL/ArchiveSupport.cpp", 574, "grpc::UNAVAILABLE"),
    ("NBL/ArchiveSupport.cpp", 600, "RESOURCE_EXHAUSTED"),
    ("NBL/ArchiveSupport.cpp", 615, "grpc::StatusCode::INTERNAL"),
    ("NBL/ArchiveSupport.cpp", 655, "10s"),
    ("NBL/ArchiveSupport.cpp", 657, "std::min(1024u"),
    ("NBL/ArchiveSupport.cpp", 681, "storage->GetHistory2"),
    ("NBL/ArchiveSupport.cpp", 697, "HR_FULL"),
    ("NBL/ArchiveSupport.cpp", 742, "storage->GetCalendar"),
    ("NBC/ForwardRequestToRemoteNode.h", 39, "grpc::UNAVAILABLE"),
    ("P/domain/Domain.proto", 154, "bool is_default"),
    ("NBL/NodeService.cpp", 354, "DEFAULT_ARCHIVE_OFFER_TYPE"),
    ("NBL/NodeService.cpp", 373, "ConvertBinding"),
    ("HP/CommonUtility.cpp", 446, "hasArchiveName || ab.is_default()"),
    ("NBL/ArchiveSupport.cpp", 398, "HasArchiveAccess"),
    ("NBL/ArchiveSupport.cpp", 427, "HasCameraAccess"),
    ("NBL/ArchiveSupport.cpp", 446, "GetSourceReaderEndpoint2"),
    ("NBL/ArchiveSupport.cpp", 457, "Get null endpoint"),
    ("P/media/Media.proto", 137, "object reference"),
    ("P/media/MediaService.proto", 23, "proposed_channel_idle_ms"),
    ("P/media/MediaService.proto", 29, "max_channel_idle_ms"),
    ("HP/Service.cpp", 449, 'Install("/archive"'),
    ("HP/ArchivePlugin.cpp", 280, "media / ep / begin"),
    ("HP/ArchivePlugin.cpp", 314, "PARAM_ENABLE_TOKEN_AUTH"),
    ("HP/ArchivePlugin.cpp", 315, "PARAM_TOKEN_VALID_HOURS"),
    ("HP/ArchivePlugin.cpp", 689, "24 * 7"),
    ("HP/ArchivePlugin.cpp", 698, "m_enableTokenAuth"),
    ("HP/ArchivePlugin.cpp", 713, "handleHttpToken"),
    ("HP/ArchivePlugin.cpp", 730, "EMP4"),
    ("HP/UrlBuilder.cpp", 67, '"&nonce="'),
    ("HP/UrlBuilder.cpp", 70, "HMAC_PARAM"),
    ("HP/UrlBuilder.cpp", 119, "EXPIRATION_FIELD"),
    ("HP/UrlBuilder.cpp", 233, "m_helper->verify"),
    ("NBL/ArchiveSupport.cpp", 307, "ChangeBookmarks deprecated"),
    ("P/bookmarks/BookmarkService.proto", 65, "maximum number"),
    ("P/bookmarks/BookmarkService.proto", 67, "maximum value is 100"),
    ("NBL/BookmarkService.cpp", 2000, "Range must be provided"),
    ("NBL/BookmarkService.cpp", 2026, "GetIdsByRange"),
    ("NBL/BookmarkService.cpp", 2058, "CONFIDENTIAL"),
    ("NBL/BookmarkService.cpp", 2088, "set_next_page_token"),
    ("NBL/BookmarkService.cpp", 2158, "At least one camera"),
    ("NBL/BookmarkService.cpp", 2161, "Incorrect time range"),
    ("NBL/BookmarkService.cpp", 2166, "BOOKMARK_ACCESS_CREATE_PROTECT"),
    ("NBL/BookmarkService.cpp", 2177, "set_user_id"),
    ("NBL/BookmarkService.cpp", 2183, "GenerateUUIDString"),
    ("NBL/BookmarkService.cpp", 2189, "NOT_PROTECTED"),
    ("NBL/BookmarkService.cpp", 2193, "GetRetentionPeriod"),
    ("NBL/BookmarkService.cpp", 1064, "//scheduleProtection()"),
    ("NBL/BookmarkService.cpp", 1193, "ProtectInterval"),
    ("NBL/BookmarkService.cpp", 758, "std::set<std::string> ids"),
    ("NBL/BookmarkService.cpp", 575, "BookmarkChangedEvent changed"),
    ("NBL/EventTypeTraits.h", 403, "ET_BookmarkChangedEvent"),
    ("NBL/EventTypeTraits.h", 408, "t.id()"),
    ("P/archive/BackupSource.proto", 46, "message MakeBackupRequest"),
    ("P/archive/BackupSource.proto", 82, "rpc BundleBackup"),
    ("NBL/BackupSourceService.cpp", 79, "ARCHIVE_ACCESS_FULL"),
    ("NBL/BackupSourceService.cpp", 94, "PERMISSION_DENIED"),
    ("NBL/BackupSourceService.cpp", 135, "MakeBackup(intervals)"),
    ("NBL/BackupSourceService.cpp", 157, "totalRest / bundle.size()"),
    ("NBL/BackupSourceService.cpp", 164, "CancelBackup"),
    ("NBL/BackupSourceService.cpp", 194, "remainder > 0"),
    ("NBL/BackupSourceService.cpp", 215, "//ensureHasPrivileges"),
    ("NBL/BackupSourceService.cpp", 226, "ResolveServant<MMSS::BackupSource>"),
    ("NBL/BackupSourceService.cpp", 241, "bs->MakeBackup"),
    ("NBL/BackupSourceService.cpp", 242, "set_task_id"),
    ("NBL/ArchiveConfigurator.cpp", 1879, "replication archive not found"),
    ("NBL/ArchiveConfigurator.cpp", 1908, "replicationAlreadyExists"),
    ("NBL/ArchiveConfigurator.cpp", 1915, "PROP_CONSTANT_REPLICATION"),
    ("NBL/ArchiveConfigurator.cpp", 1926, "StorageAccessPoint"),
    ("NBL/ArchiveConfigurator.cpp", 3317, "IsEmbedded"),
    ("NBL/ArchiveConfigurator.cpp", 3318, "!replication.ConstantRecording"),
    ("NBL/ArchiveConfigurator.cpp", 3343, "AddBackupSource"),
    ("NBL/ArchiveConfigurator.cpp", 3379, "AddReplicationSource"),
    ("MMSS/StorageBackupSource.cpp", 292, "EJEI_ReplicationProgress"),
    ("MMSS/StorageBackupSource.cpp", 296, '"state"'),
    ("MMSS/StorageBackupSource.cpp", 303, "SendCachedEvent"),
    ("P/events/Events.proto", 1793, "BSP_IN_PROGRESS"),
    ("P/events/Events.proto", 1797, "BSP_NO_DATA"),
    ("NBL/ArchiveConfigurator.cpp", 1727, "PROP_CAMERA_REF"),
    ("NBL/ArchiveConfigurator.cpp", 1739, "CONFIG_ERROR_NOT_FOUND"),
    ("NBL/ArchiveConfigurator.cpp", 1792, "CONFIG_ERROR_INVALID_ARGUMENT"),
    ("NBL/ArchiveConfigurator.cpp", 1810, "PROP_PRERECORD_SEC"),
    ("NBL/ArchiveConfigurator.cpp", 1811, "PROP_CONSTANT_REC"),
    ("NBL/ArchiveConfigurator.cpp", 1218, "removeLiveContext"),
    ("NBL/ArchiveConfigurator.cpp", 1026, "FEATURE_ACCESS_ARCHIVES_SETUP"),
    ("NBL/ArchiveConfigurator.cpp", 2667, "ConstantRecording"),
    ("NBL/ArchiveConfigurator.cpp", 2669, "PreRecording"),
    ("NBL/IpintConfiguratorHelper.cpp", 990, "RECORDING_MODE_ALWAYS"),
    ("NBL/IpintConfiguratorHelper.cpp", 994, "RECORDING_MODE_ON_MOTION"),
    ("NBL/IpintConfiguratorHelper.cpp", 1004, "INVALID_ARGUMENT"),
    ("NBL/IpintConfiguratorHelper.cpp", 1127, "GetMacroses()"),
    ("NBL/IpintConfiguratorHelper.cpp", 1184, "ConstantRecording"),
    ("NBL/IpintConfiguratorHelper.cpp", 1186, "DEFAULT_PRERECORD_MSEC"),
    ("DIP/CTelemetry.cpp", 195, "ALIVE_TIME(10)"),
    ("DIP/CTelemetry.cpp", 203, "m_releaseHandler"),
    ("DIP/CTelemetry.cpp", 250, "GetPriority() > priority"),
    ("DIP/CTelemetry.cpp", 686, "isSessionAvailable(keeper, priority)"),
    ("DIP/CTelemetry.cpp", 706, "isSessionAvailableWithMultipleControl"),
    ("DIP/CTelemetry.cpp", 710, "keeper->Release()"),
    ("DIP/CTelemetry.cpp", 754, "ESessionUnavailable"),
    ("DIP/CTelemetry.cpp", 763, "ScheduleExpiration()"),
    ("DIP/CTelemetry.cpp", 823, "MoveContinuous(0, 0)"),
    ("DIP/CTelemetry.cpp", 886, "MoveContinuous(panSpeedOrStep"),
    ("NBL/TelemetryService.cpp", 93, "OUT_OF_RANGE"),
    ("NBL/TelemetryService.cpp", 318, "HasPTZAccess"),
    ("NBL/TelemetryService.cpp", 320, "AcquireSessionId2"),
    ("NBL/TelemetryService.cpp", 321, "expiration_time"),
    ("NBL/TelemetryService.cpp", 448, "KeepAlive2"),
    ("NBL/TelemetryService.cpp", 490, "ReleaseSessionId"),
    ("NBL/TelemetryService.cpp", 557, "etp->Move"),
    ("NBL/TelemetryService.cpp", 560, "Move operation returned error"),
    ("NBL/TelemetryService.cpp", 1092, "RemovePreset"),
    ("NBL/TelemetryService.cpp", 1096, "SetPreset"),
    ("NBL/TelemetryService.cpp", 1103, "saveConfiguration"),
    ("NBL/TelemetryService.cpp", 1260, "ConfigurePreset"),
    ("NBL/TelemetryService.cpp", 1353, "RemovePreset"),
    ("NBL/TelemetryService.cpp", 1359, "saveConfiguration"),
    ("DIP/CTextEventSource.cpp", 379, 'anyValues["text"'),
    ("DIP/CTextEventSource.cpp", 388, "SendOneShotEvent"),
    ("DIP/CTextEventSource.cpp", 696, "parseFromStream"),
    ("DIP/CTextEventSource.cpp", 728, "emitTextEvent"),
    ("DIP/CTextEventSource.cpp", 754, "text_message.asString"),
    ("DIP/CTextEventSource.cpp", 641, "m_data.erase"),
    ("P/events/Events.proto", 1898, "raw text from driver"),
    ("P/events/EventHistory.proto", 240, "primitive.TimeRange range"),
    ("P/events/EventHistory.proto", 245, "bool descending"),
    ("NBL/EventHistoryService.cpp", 842, "PerformEventsNeedleSearch"),
    ("NBL/EventTypeTraits.h", 584, "ET_TextEvent"),
    ("P/mmexport/ExportService.proto", 128, "rpc StartSession"),
    ("P/mmexport/ExportService.proto", 133, "rpc DownloadFile"),
    ("P/mmexport/Export.proto", 346, "message StreamType"),
    ("P/mmexport/Export.proto", 351, "MKV"),
    ("P/mmexport/Export.proto", 354, "MP4"),
    ("NBL/ExportService.cpp", 92, "SESSION_TTL{ 1 }"),
    ("NBL/ExportService.cpp", 99, "DEFAULT_FILE_CHUNK_SIZE"),
    ("NBL/ExportService.cpp", 786, "ACCESS_POINT_PREFIX"),
    ("NBL/ExportService.cpp", 807, "exportDirectory / id"),
    ("NBL/ExportService.cpp", 899, "RESOURCE_EXHAUSTED"),
    ("NBL/ExportService.cpp", 1087, "remove_all"),
    ("NBL/ExportService.cpp", 1162, "SESSION_TTL"),
    ("NBL/ExportService.cpp", 1438, "HasUnrestrictedAccess"),
    ("NBL/ExportService.cpp", 1477, "HasUnrestrictedAccess"),
    ("NBL/ExportService.cpp", 1553, "IsExpired()"),
    ("NBL/ExportService.cpp", 1556, "sendExportEvent"),
    ("NBL/ExportService.cpp", 1639, "WebExportContentDir"),
    ("NBL/ExportService.cpp", 1655, "removeExportDirectory"),
    ("NBL/ExportService.cpp", 1670, "removeExportDirectory"),
    ("NBL/ExportService.cpp", 1755, "GetAvailableNodes"),
    ("NBL/ExportService.cpp", 1809, "ForwardRequestToRemoteNode"),
    ("NBL/ExportService.cpp", 1837, "Export agent must be local"),
    ("NBL/ExportService.cpp", 1845, "Export agent is unavailable"),
    ("NBL/ExportService.cpp", 1898, "GenerateUUIDString"),
    ("NBL/ExportService.cpp", 1914, "set_started_session_id"),
    ("NBL/ExportService.cpp", 1966, "Touch()"),
    ("NBL/ExportService.cpp", 1993, "session->Stop()"),
    ("NBL/ExportService.cpp", 2020, "session->Stop()"),
    ("NBL/ExportService.cpp", 2021, "session->CleanUp()"),
    ("NBL/ExportService.cpp", 2048, "FindFile"),
    ("NBL/ExportService.cpp", 2098, "FEATURE_ACCESS_EXPORT"),
    ("NBL/ExportService.cpp", 2162, "HasArchiveViewDepthAccess"),
    ("NBL/ExportService.cpp", 2363, "FAILED_PRECONDITION"),
    ("NBL/ExportService.cpp", 2439, "is_default()"),
    ("NBL/ExportService.cpp", 2461, "CAMERA_ACCESS_MONITORING"),
    ("NBL/ExportService.cpp", 2748, "Passcode"),
    ("NBL/ExportService.cpp", 1464, "sendExportEvent"),
    ("NBL/ExportService.cpp", 1569, "ExportEvent ev"),
    ("NBL/EventTypeTraits.h", 873, "ET_ExportEvent"),
    ("NBL/EventTypeTraits.h", 880, "t.session().id()"),
    ("NBL/SecurityService.cpp", 4021, "GetActiveRoles"),
    ("NBL/SecurityService.cpp", 4028, "mutable_permissions"),
    ("NBL/SecurityService.cpp", 3213, "currentUserId != req.user_id()"),
    ("NBL/SecurityService.cpp", 3215, "ensureHasPermissions"),
    ("NBL/SecurityService.cpp", 3855, "activeRoles.find"),
    ("NBL/SecurityService.cpp", 3856, "add_current_roles"),
    ("P/security/Role.proto", 23, "export_supervisor"),
    ("NBL/PermissionsChecker.cpp", 1483, "ALLOW_SHOW_PRIVACY_VIDEO_IN_ARCHIVE"),
    ("MME/MetadataHelper.cpp", 319, "MD5"),
    ("internal/index/versions.go", 109, "UNVERIFIED"),
    ("internal/index/versions.go", 110, 'properties["archiveId"] = archives[0]'),
    ("NBL/ArchiveConfigurator.cpp", 960, "DISPLAY_NAME"),
    ("NBL/ArchiveConfigurator.cpp", 961, "ENABLED_PROP"),
    ("NBL/ArchiveConfigurator.cpp", 962, "STORAGE_TYPE"),
    ("NBL/ArchiveConfigurator.cpp", 965, "nDepthRestriction"),
    ("NBL/ArchiveConfigurator.cpp", 979, "listLiveContexts"),
    ("NBL/ArchiveConfigurator.cpp", 980, "listReplications"),
    ("NBL/ArchiveSupport.cpp", 1097, "set_is_failover_mode"),
    ("NBL/ArchiveSupport.cpp", 1098, "set_is_temporary_storage"),
    ("NBL/IpintConfigurator.cpp", 1943, "defaultArchives.find"),
    ("NBL/IpintConfigurator.cpp", 1944, "defaultArchives[objectTypeId]"),
    ("NBL/IpintConfigurator.cpp", 1958, "getVideoStreamingByStorage"),
    ("NBL/IpintConfigurator.cpp", 2003, "settings.defaultArchives = result"),
    ("NBL/ArchiveConfigurator.cpp", 205, "Grooming_NO"),
    ("NBL/ArchiveConfigurator.cpp", 210, "Grooming_ByKeyFrames"),
    ("NBL/ArchiveConfigurator.cpp", 211, "set_value_double(-1)"),
    ("NBL/ArchiveConfigurator.cpp", 214, "perseconds"),
    ("NBL/ArchiveConfigurator.cpp", 219, "set_value_double(ps.second)"),
    ("../ngp.axxon/mmss/VideoFileSystem/VFS.cpp", 32, "Seconds == 0"),
    ("../ngp.axxon/mmss/VideoFileSystem/VFS.cpp", 76, "std::max"),
    ("MMSS/Storage.cpp", 632, "SetDepth(depth"),
    ("MMSS/Storage.cpp", 649, "UpdateDepth(depth"),
    ("NBL/ArchiveConfigurator.cpp", 517, "Microphone"),
    ("NBL/ArchiveConfigurator.cpp", 519, "addSource(mic->Id())"),
    ("NBL/IpintChangeUnit.cpp", 337, "DEFAULT_ARCHIVE_PROP"),
    ("NBL/IpintChangeUnit.cpp", 338, "if (!arc.empty())"),
    ("NBL/IpintChangeUnit.cpp", 339, "defaultArchives[key] = arc"),
    ("MMSS/StorageReplicationSource.cpp", 190, "EJEI_ReplicationProgress"),
    ("MMSS/StorageReplicationSource.cpp", 201, "SendCachedEvent"),
    ("MMSS/StorageReplicationSource.cpp", 428, "GetRestProgressReply"),
    ("NBL/BackupSourceService.cpp", 372, "ResolveServant<MMSS::BackupSource>"),
    ("P/events/Events.proto", 1038, "ESRSwitch state"),
    ("NBL/EventTransform.cpp", 2166, "out.set_state"),
    ("P/settings/ExportSettings.proto", 15, "pdf_background"),
    ("P/settings/ExportSettings.proto", 18, "watermark_image"),
    ("P/settings/ExportSettings.proto", 55, "pdf_layout"),
    ("P/settings/ExportSettings.proto", 57, "pdf_snapshot_place"),
    ("P/settings/ExportSettings.proto", 59, "pdf_comment_place"),
    ("P/settings/ExportSettings.proto", 61, "pdf_timestamp_place"),
    ("P/settings/ExportSettings.proto", 98, "1MB"),
    ("P/settings/DomainSettingsService.proto", 29, "rpc GetExportSettings"),
    ("P/settings/DomainSettingsService.proto", 33, "rpc UpdateExportSettings"),
    ("NBL/settings/src/DomainSettingsProvider.cpp", 41, "Settings/ExportSettings.0"),
    ("NBL/settings/src/DomainSettingsProvider.cpp", 274, "GetConfig"),
    ("NBL/settings/src/DomainSettingsProvider.cpp", 322, "changed.set_etag"),
    ("NBL/settings/src/DomainSettingsProvider.cpp", 329, "SendEvents"),
    ("NBL/settings/src/DomainSettingsService.cpp", 383, "req.etag()"),
    ("NBL/settings/src/DomainSettingsService.cpp", 386, "ABORTED"),
    ("NBL/settings/src/DomainSettingsService.cpp", 396, "FromPublicInterface"),
    ("NBL/settings/src/DomainSettingsService.cpp", 400, "UpdateSnapshot"),
    ("NBL/settings/src/DomainSettingsService.cpp", 406, "resp.set_etag"),
    ("NBL/settings/src/ExportSettings.cpp", 28, "PDF_BACKGROUND_PREFIX"),
    ("NBL/settings/src/ExportSettings.cpp", 121, "pdf_snapshot_place"),
    ("MME/MMExportAgent.cpp", 82, "export_assets"),
    ("MME/MMExportAgent.cpp", 113, "PNG_MAGIC"),
    ("MME/MMExportAgent.cpp", 143, "BMP_MAGIC"),
    ("MME/MMExportAgent.cpp", 145, "JPEG_MAGIC"),
    ("MME/MMExportAgent.cpp", 147, "PNG_MAGIC"),
    ("MME/MMExportAgent.cpp", 312, "pdf_background"),
    ("MME/MMExportAgent.cpp", 399, "ET_ExportSettingsChanged"),
    ("MME/MMExportAgent.cpp", 443, "exportMask"),
    ("P/layout/LayoutImagesManager.proto", 108, "rpc UploadLayoutImage"),
    ("P/layout/LayoutImagesManager.proto", 109, "rpc DownloadLayoutImage"),
    ("NBL/ArchiveConfigurator.cpp", 1920, "constantReplication"),
    ("NBL/ArchiveConfigurator.cpp", 1921, "removeLiveContext"),
    ("NBL/ArchiveConfigurator.cpp", 1801, "constantRecording"),
    ("NBL/ArchiveConfigurator.cpp", 1802, "removeReplication"),
    ("NBL/ArchiveConfigurator.cpp", 2804, "replications.erase"),
    ("../ngp.axxon/Vendor/RuntimeConfig/src/Envar.cpp", 576, "NGP_REPLICATION_TRAFFIC_LIMIT_FOR_"),
    ("../ngp.axxon/Vendor/RuntimeConfig/src/Envar.cpp", 580, "NGP_REPLICATION_TRAFFIC_TUNE_PERIOD_FOR_"),
    ("MMSS/StorageBackupSource.cpp", 76, "GenerateUUID"),
    ("MMSS/StorageBackupSource.cpp", 86, "bTime > eTime"),
    ("MMSS/StorageBackupSource.cpp", 89, "bTime == eTime"),
    ("MMSS/StorageBackupSource.cpp", 93, "m_tasks[id].add"),
    ("MMSS/StorageBackupSource.cpp", 101, "MakeBackupReply reply"),
    ("MMSS/StorageBackupSource.cpp", 644, "Success"),
    ("MMSS/StorageBackupSource.cpp", 645, "TimeoutError"),
    ("MMSS/StorageBackupSource.cpp", 649, "m_currentInterval.end()"),
    ("MMSS/StorageBackupSource.cpp", 699, "Interrupted"),
    ("MMSS/StorageBackupSource.cpp", 700, "BSP_Finished"),
]

OPERATIONS = [
    "getUnitTimeline", "getUnitPlayback", "getUnitRecordingDays",
    "listUnitBookmarks", "createUnitBookmark", "fetchUnitArchive",
    "putUnitRecordingTarget", "replicateFrom", "putUnitPtz", "deleteUnitPtz",
    "putUnitPreset", "deleteUnitPreset", "listUnitPosRaw", "checkExport",
    "listExports", "createExport", "getExportReference", "getExport",
    "deleteExport", "cancelExport", "retryExport", "getExportFileLink",
    "getExportGrant",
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
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}" + ("" if ok else f" | есть: {got.strip()[:100].rstrip()}"))
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def references():
    print("== Ссылки заметки ==")
    with open(NOTE, encoding="utf-8") as stream:
        text = stream.read().splitlines()
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|json|js|py))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    unique = set()
    for number, line in enumerate(text, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            begin, end = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            unique.add((last, begin, end))
            if not os.path.isfile(os.path.join(ROOT, last)):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            lines = read(last)
            if begin < 1 or begin > end or end > len(lines):
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{begin}-{end} (строк {len(lines)})")
                continue
            print(f"заметка:{number} {last}:{begin}{'-' + str(end) if end != begin else ''} | {lines[begin - 1].strip()[:100].rstrip()}".rstrip())
    print(f"\nВсего ссылок-диапазонов: {total}, уникальных: {len(unique)}, ошибок: {bad}\n")
    return bad


def structure():
    print("== Структура и язык ==")
    with open(NOTE, encoding="utf-8") as stream:
        text = stream.read()
    bad = 0
    questions = re.findall(r"^## \d+\. Н-(\d+)\.", text, re.M)
    expected = [str(number) for number in range(113, 126)]
    ok = questions == expected
    bad += not ok
    print(f"[{'ok' if ok else 'НЕТ'}] вопросы: {questions}")
    consequences = len(re.findall(r"^### Что значит для адаптера и поддельного NGP$", text, re.M))
    ok = consequences == 13
    bad += not ok
    print(f"[{'ok' if ok else 'НЕТ'}] разделов следствий: {consequences}")
    missing = [operation for operation in OPERATIONS if f"`{operation}`" not in text]
    bad += len(missing)
    print(f"[{'ok' if not missing else 'НЕТ'}] операций в таблице/тексте: {len(OPERATIONS) - len(missing)}/{len(OPERATIONS)}; отсутствуют: {missing}")
    required_terms = [
        "serverWide", "archiveModes", "minDepthDays", "depthDays", "audioDeviceId",
        "alarmArchiveId", "replicaLagSec", "pdf_background", "GetExportSettings",
        "UpdateExportSettings", "frameSkip", "speedLimitMbps", "replication.changed",
        "edgeOrdered", "per_person", "SharedKV",
    ]
    absent_terms = [term for term in required_terms if term not in text]
    bad += len(absent_terms)
    print(f"[{'ok' if not absent_terms else 'НЕТ'}] новых обязательных терминов: {len(required_terms) - len(absent_terms)}/{len(required_terms)}; отсутствуют: {absent_terms}")
    forbidden = re.findall(r"\b(?:осуществляется|данный|настоящий|в рамках|функционал|оптимизация)\b", text, re.I)
    bad += len(forbidden)
    print(f"[{'ok' if not forbidden else 'НЕТ'}] запрещённые слова: {forbidden}")
    print(f"Структурных расхождений: {bad}")
    return bad


if __name__ == "__main__":
    errors = anchors() + references() + structure()
    print(f"\nИТОГ: опор {len(ANCHORS)}, операций {len(OPERATIONS)}, расхождений {errors}")
