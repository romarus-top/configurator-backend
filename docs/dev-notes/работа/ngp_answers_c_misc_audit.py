#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-стенд-разное.md (Н-Р1…Н-Р9).

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_c_misc_audit.py > docs/dev-notes/работа/ngp_answers_c_misc_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE_REL = "docs/dev-notes/ngp-ответы-стенд-разное.md"
NOTE = os.path.join(ROOT, NOTE_REL)
ABBR = {
    "NBL": "../ngp.axxon/BL/NativeBL",
    "NBLO": "../ngp.axxon/BL/NativeBL.offers",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "SM": "../ngp.axxon/CIS/SecurityManager",
    "AH": "../ngp.axxon/CIS/AppHost",
    "EM2": "../ngp.axxon/CIS/ExecManager2",
    "NCN": "../ngp.axxon/Notification/CommonNotificationCpp",
    "MMS": "../ngp.axxon/mmss/MMServer",
    "VFS": "../ngp.axxon/mmss/VideoFileSystem",
    "DI3": "../ngp.axxon/mmss/DeviceIpint_3",
    "RC": "../ngp.axxon/Vendor/RuntimeConfig",
    "DRV": "/opt/AxxonSoft/Ipint.DriverPack/3.0.0",
}

ANCHORS = [
    ("NBL/DomainNotificationService.cpp", 281, "AddCallBack"),
    ("NBL/DomainNotificationService.cpp", 324, "m_readers.erase"),
    ("NBL/DomainNotificationService.cpp", 338, "AsyncEventReader_t"),
    ("NBL/NotifierImpl.h", 213, "m_supplier->Connect"),
    ("NBL/NotifierImpl.h", 225, "m_supplier->Disconnect"),
    ("../ngp.axxon/Primitives/GrpcHelpers/include/GrpcHelpers/GrpcSpawnCommon.h", 299, "sc->TryCancel"),
    ("../ngp.axxon/Primitives/GrpcHelpers/src/GrpcServer.cpp", 135, "m_cancellation.Cancel"),
    ("NBL/Module.cpp", 367, "m_grpcServer->Shutdown"),
    ("docs/dev-notes/работа/stand_d1_domain.out.txt", 267, "Cancelled on the server side"),
    ("docs/dev-notes/работа/stand_d1_domain.out.txt", 337, "context canceled"),
    ("SM/SecurityManagerImpl.cpp", 1234, "GetConfigPart"),
    ("SM/SecurityManagerImpl.cpp", 1241, "CreateEmptyConfiguration"),
    ("SM/SecurityManagerImpl.cpp", 798, "FindUser"),
    ("SM/PersistenceBackendDecorator.cpp", 227, "GetConfigPart"),
    ("SM/PersistenceBackendDecorator.cpp", 234, "createAndAssignDefaultBackend"),
    ("IS/SecurityManager.cpp", 1455, "security/ShadowPasswdBackend.0"),
    ("IS/Domain.cpp", 1105, "ArchiveSharedDatabase"),
    ("IS/Domain.cpp", 1117, "ReplicateSharedDatabase"),
    ("IS/SharedDatabaseManagerConsul.cpp", 43, "ConsulSharedConfigPrefix"),
    ("IS/SharedDatabaseManagerConsul.cpp", 60, "CreateConfigRepoConsul"),
    ("SM/SecurityManagerImpl.cpp", 1217, "IsCurrentNodeStateChanged"),
    ("SM/PersistenceBackendDecorator.cpp", 344, "isNodeStateChanged"),
    ("NBL/AuthMetadataProcessor.cpp", 106, "GetDomainName"),
    ("NBL/AuthMetadataProcessor.cpp", 110, "server is currently being initialized"),
    ("NBL/ArchiveSupport.cpp", 1166, "NOT_FOUND"),
    ("NBL/ArchiveSupport.cpp", 1173, "Format(DEFAULT_BLOCK_SIZE_IN_MEGABYTES"),
    ("NBL/ArchiveSupport.cpp", 1177, "FAILED"),
    ("P/archive/ArchiveSupport.proto", 435, "DONE = 0"),
    ("MMS/StorageVolume.cpp", 53, "storage->Format"),
    ("MMS/Storage.cpp", 1194, "IsVolumeMounted"),
    ("MMS/Storage.cpp", 1201, "Format for ObjectStorage is not supported"),
    ("MMS/Storage.cpp", 1204, "fs->FormatVolume"),
    ("VFS/newFS.cpp", 2283, "DoUnmount"),
    ("VFS/newFS.cpp", 2284, "BeginFormat"),
    ("VFS/AsyncVolume.cpp", 1556, "m_isFormatPending = true"),
    ("VFS/AsyncVolume.cpp", 1564, "CFormatCommand"),
    ("VFS/AsyncVolume.cpp", 916, "pVolume->Format"),
    ("NBL/ArchiveSupport.cpp", 1130, "grpc::NOT_FOUND"),
    ("DI3/DeviceIpintApp.cpp", 138, "Acquire(\"DeviceIpint\""),
    ("DI3/DeviceIpintApp.cpp", 142, "No free leases for DeviceIpint"),
    ("AH/HostProcess/HostProcessImpl.cpp", 290, "ESSRunning"),
    ("AH/HostProcess/HostProcessImpl.cpp", 309, "ESSStopped"),
    ("../ngp.axxon/CIS/InfraServer_IDL/LicenseChecker.cpp", 305, "OnLicenseFailed"),
    ("../ngp.axxon/CIS/InfraServer_IDL/LicenseChecker.cpp", 405, "LicenseFailed"),
    ("AH/HostProcess/HostProcessImpl.cpp", 405, "ESSRunning"),
    ("AH/HostProcess/HostProcessImpl.cpp", 406, "ESSLicenseFailed"),
    ("EM2/HostProcessSynchronizer.cpp", 610, "S_LicenseFailed"),
    ("NBL/EventTransform.cpp", 1714, "LICENSE_FAILED"),
    ("AH/HostProcess/HostProcessScheduler.cpp", 269, "ESSStopped"),
    ("P/events/Events.proto", 2144, "service_name"),
    ("P/events/Events.proto", 2156, "LICENSE_FAILED = 7"),
    ("NBL/SharedKVStorageService.cpp", 278, "CONF_MAIN"),
    ("NBL/SharedKVStorageService.cpp", 280, "std::string()"),
    ("../ngp.axxon/CIS/InfraServer_IDL/MainConfig.cpp", 25, "mainConfig.Charset"),
    ("IS/ConfigCodec.cpp", 162, "CONF_META"),
    ("IS/ConfigSnapshot.cpp", 483, "CopyMaskedIntoCache"),
    ("IS/ConfigSnapshot.cpp", 135, "DecodeObject"),
    ("IS/ConfigCodec.cpp", 227, "text/xml"),
    ("IS/MetaConfig.h", 307, "START_DISABLED"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 51, "CONF_META"),
    ("NBL/SharedKVStorageService.cpp", 247, "packet.Version.Id"),
    ("NBL/TopologyProvider.cpp", 557, "BackwardLinks"),
    ("NBL/TopologyProvider.cpp", 563, "findNearestCameraImpl"),
    ("NBL/TopologyProvider.cpp", 43, "ForwardLinks"),
    ("NBL/IpintConfiguratorHelper.cpp", 3004, "STORAGE_PROP, storage"),
    ("NBL/IpintConfiguratorHelper.cpp", 3020, "MULTIMEDIA_STORAGE_OFFER"),
    ("NBL/NodeService.cpp", 1542, "archives.find"),
    ("NBL/NodeService.cpp", 2179, "addChilds"),
    ("NBL/NodeService.cpp", 473, "add_bindings"),
    ("NBL/ComponentConverter.cpp", 929, "binding->mutable_camera"),
    ("IS/ConfigSnapshot.cpp", 308, "m_backend->Commit"),
    ("IS/ConfigSnapshot.cpp", 311, "ApplyLocalCommit"),
    ("IS/ConfigBackendConsul.cpp", 163, "stored.complete = false"),
    ("IS/ConfigSnapshot.cpp", 491, "joinPartVersions"),
    ("IS/ConfigCodec.cpp", 334, "srcTokens[SLOT_MAIN]"),
    ("IS/ConfigRepo.cpp", 854, "packet.revision"),
    ("IS/ConfigBackendConsul.cpp", 325, "fullReplace"),
    ("IS/ConfigSnapshot.cpp", 594, "knownVersions"),
    ("IS/ConfigSnapshot.cpp", 466, "m_cache.erase"),
    ("IS/ConfigRepo.cpp", 170, "m_deferredEvents"),
    ("RC/src/Envar.cpp", 1604, "NGP_EVENTS_SUPPLIER_CACHEABLE_TTL_MINUTES"),
    ("NCN/src/GenericEventSupplier.cpp", 54, "m_timeuot / 4"),
    ("NCN/src/GenericEventSupplier.cpp", 55, "keepAliveBase / 2"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 364, "keepAliveAndGet"),
    ("NCN/include/CommonNotificationCpp/GenericEventsCache.h", 226, "item.second.keepAlive"),
    ("NBL/Module.cpp", 274, "REFRESH_CACHED_EVENTS"),
    ("NBL/gRpcEventsFactory.h", 96, "mutable_original"),
    ("NBL/gRpcEventsFactory.h", 108, "set_id"),
    ("P/events/Notification.proto", 104, "message WithdrawCachedEvent"),
    ("NCN/include/CommonNotificationCpp/GenericEventsCache.h", 276, "event.uuid == item.uuid"),
    ("NBL/StateEventsBroker.cpp", 58, "SendWithdrawEvent"),
    ("NCN/include/CommonNotificationCpp/GenericEventsCache.h", 206, "m_autoRefreshCachedEvents"),
    ("DRV/Ipint.Virtual.rep", 453, "as-virtual_1st_channel"),
    ("DRV/Ipint.Virtual.rep", 76, 'value="1"'),
    ("NBL/IpintConfiguratorHelper.cpp", 1413, "GetRelatedChannelOrDefault"),
    ("NBL/IpintConfiguratorHelper.cpp", 1418, "audio.enabled = 0"),
    ("NBL/IpintConfiguratorHelper.cpp", 1428, "mainConf.microphones"),
    ("NBL/IpintConfiguratorHelper.cpp", 1388, "videoChannelExists"),
    ("NBL/IpintConfiguratorHelper.cpp", 1392, "serviceName.ToString"),
    ("NBL/IpintConfigurator.cpp", 1184, "removeUnitLeaveOne"),
    ("NBL/IpintConfigurator.cpp", 1256, "mainConf.microphones"),
    ("NBL/IpintConfigurator.cpp", 1819, "GetParentComponentByAssociation"),
    ("NBL/TopologyContext.cpp", 238, "Components().find"),
    ("NBL/IpintConfigurator.cpp", 1853, "mainConf.telemetries"),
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


def table_rows(text):
    rows = []
    for line in text.splitlines():
        if not line.startswith("|"):
            continue
        if re.match(r"^\|[-| ]+\|?$", line):
            continue
        if line.startswith("| Вход ") or line.startswith("| Вопрос "):
            continue
        rows.append(line)
    return rows


def note_checks():
    print("== Состав заметки ==")
    text = open(NOTE, encoding="utf-8").read()
    bad = 0
    questions = re.findall(r"^## \d+\. (Н-Р[1-9])\.", text, re.M)
    expected_questions = [f"Н-Р{i}" for i in range(1, 10)]
    if questions != expected_questions:
        bad += 1
    fragments = [
        "Н-Р1 — не найдено",
        "Н-Р2 — частично",
        "Н-Р3 — да",
        "Н-Р4 — да",
        "Н-Р5 — частично",
        "Н-Р6 — да",
        "Н-Р7 — да",
        "Н-Р8 — да",
        "Н-Р9 — да",
        "90–135 с",
        "bindings[].camera",
        "О-1, владельцу",
    ]
    for fragment in fragments:
        ok = fragment in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] фрагмент: {fragment}")
    expected_tables = {1: 3, 3: 5, 4: 3, 7: 3, 8: 5}
    actual_tables = {}
    for number, expected in expected_tables.items():
        start = text.index(f"## {number}. Н-Р{number}.")
        end = text.index(f"## {number + 1}. Н-Р{number + 1}.", start)
        count = len(table_rows(text[start:end]))
        actual_tables[number] = count
        ok = count == expected
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] таблица Н-Р{number}: строк {count}, нужно {expected}")
    print(f"Вопросов: {len(questions)} ({', '.join(questions)}), таблиц подделки: {len(actual_tables)}, расхождений: {bad}\n")
    return bad


def audit_refs():
    print("== Ссылки заметки ==")
    lines = open(NOTE, encoding="utf-8").read().splitlines()
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|txt|rep|idl|inl)|[^`\s]*/PIN)?:(\d+)(?:-(\d+))?`")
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
