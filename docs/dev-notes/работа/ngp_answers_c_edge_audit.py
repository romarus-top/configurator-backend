#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-стенд-встроенные-хранилища.md.

1. Опорные утверждения: в строке есть ожидаемый текст.
2. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.
3. Шесть ответов, четыре свойства, десять строк таблицы подделки и девять стендовых проверок.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_c_edge_audit.py > docs/dev-notes/работа/ngp_answers_c_edge_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-стенд-встроенные-хранилища.md")
ABBR = {
    "NBL": "../ngp.axxon/BL/NativeBL",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "MMS": "../ngp.axxon/mmss/DeviceIpint_3",
    "MMSS": "../ngp.axxon/mmss/MMServer",
    "LS": "../ngp.axxon/BL/LogicServer",
    "RC": "../ngp.axxon/Vendor/RuntimeConfig",
    "DRV": "/opt/AxxonSoft/Ipint.DriverPack/3.0.0",
    "OUT": "docs/dev-notes/работа",
}

ANCHORS = [
    ("NBL/IpintListUnit.cpp", 1855, "DISPLAY_NAME"),
    ("NBL/IpintListUnit.cpp", 1856, "ENABLED_PROP"),
    ("NBL/IpintListUnit.cpp", 1858, "STORAGE_META_PARAMS_MAP"),
    ("NBL/IpintListUnit.cpp", 1863, "s.publicParams"),
    ("NBL/IpintConfiguratorHelper.cpp", 1690, 'settings.mainConf.vendor == "ECHD"'),
    ("NBL/IpintConfiguratorHelper.cpp", 1694, "CACHE_UPDATE_PERIOD"),
    ("NBL/IpintConfiguratorHelper.cpp", 1697, "CACHE_DEPTH"),
    ("NBL/IpintConfiguratorHelper.cpp", 1700, "getComponentInfo"),
    ("NBL/IpintConfiguratorHelper.cpp", 1701, "storage.publicParams"),
    ("NBL/IpintConfiguratorHelper.cpp", 1702, "storage.privateParams"),
    ("NBL/IpintConfiguratorHelper.cpp", 1703, "insertUnitOrderlyByIndex"),
    ("DRV/Ipint.Virtual.rep", 126, '<embeddedStorage id="NVR">'),
    ("DRV/Ipint.Virtual.rep", 127, 'id="supportsRecordingSearch"'),
    ("DRV/Ipint.Virtual.rep", 128, 'id="supportsRecordingPlayback"'),
    ("DRV/Ipint.Virtual.rep", 129, 'id="playbackSpeed"'),
    ("DRV/Ipint.Virtual.rep", 130, 'id="supportsTurnOffRateControl"'),
    ("DRV/Ipint.Virtual.rep", 131, 'id="supportsAudio"'),
    ("DRV/Ipint.Virtual.rep", 541, '<embeddedStorageRef id="NVR"/>'),
    ("NBL/IpintConfigurator.cpp", 2187, "void initProperties"),
    ("NBL/IpintConfigurator.cpp", 2228, "void initReadOnlyProperties"),
    ("NBL/IpintConfigurator.cpp", 2234, "GDRV::PropertyInt"),
    ("NBL/IpintConfigurator.cpp", 2174, "return{}"),
    ("OUT/stand_ch3_rights.out.txt", 138, "свойств=4"),
    ("NBL/IpintConfiguratorHelper.cpp", 266, "CACHE_UPDATE_PERIOD"),
    ("NBL/IpintConfiguratorHelper.cpp", 267, "CACHE_DEPTH"),
    ("NBL/IpintConfiguratorHelper.cpp", 3427, "addIntProp"),
    ("NBL/IpintConfiguratorHelper.cpp", 3433, "set_default_int"),
    ("NBL/IpintConfiguratorHelper.cpp", 3434, "set_min_int"),
    ("NBL/IpintConfiguratorHelper.cpp", 3435, "set_max_int"),
    ("NBL/IpintChangeUnit.cpp", 773, "settings.names[key]"),
    ("NBL/IpintChangeUnit.cpp", 784, "changeUnit"),
    ("NBL/IpintChangeUnit.cpp", 21, "v.enabled"),
    ("NBL/IpintChangeUnit.cpp", 22, "changePropertiesFromPublicParams"),
    ("NBL/IpintChangeUnit.cpp", 1081, "checkLimits<int>"),
    ("NBL/IpintChangeUnit.cpp", 1212, "metaParams && pExist"),
    ("NBL/IpintListUnit.cpp", 1838, "s.enabled"),
    ("NBL/ArchiveConfigurator.cpp", 624, "PROP_CONSTANT_REC"),
    ("NBL/IpintListUnit.cpp", 1878, "mainConf.embeddedStorages"),
    ("NBL/IpintConfiguratorHelper.cpp", 3001, '"Sources/src."'),
    ("NBL/IpintConfiguratorHelper.cpp", 3003, "STORAGE_SOURCE_OFFER"),
    ("NBL/IpintConfiguratorHelper.cpp", 3005, "DEFAULT_STATE_PROP, false"),
    ("NBL/IpintConfiguratorHelper.cpp", 3012, "addAccessPoint(sourceAP)"),
    ("NBL/IpintConfiguratorHelper.cpp", 3020, "MULTIMEDIA_STORAGE_OFFER"),
    ("NBL/IpintConfiguratorHelper.cpp", 3023, "ENABLED_PROP, strg.enabled"),
    ("NBL/IpintConfiguratorHelper.cpp", 3047, '"Sources/src."'),
    ("NBL/IpintConfiguratorHelper.cpp", 3049, "STORAGE_SOURCE_OFFER"),
    ("NBL/IpintConfiguratorHelper.cpp", 3051, "DEFAULT_STATE_PROP, false"),
    ("NBL/IpintConfiguratorHelper.cpp", 3058, "addAccessPoint(source)"),
    ("MMS/EmbeddedStorage.cpp", 412, "std::min"),
    ("MMS/EmbeddedStorage.cpp", 448, '"src."'),
    ("MMS/EmbeddedStorage.cpp", 452, "new StorageSource"),
    ("MMS/EmbeddedStorage.cpp", 455, "ActivateServant"),
    ("MMS/EmbeddedStorage.cpp", 463, '"src.audio:"'),
    ("MMS/EmbeddedStorage.cpp", 337, "m_sourcesList.clear"),
    ("MMS/EmbeddedStorage.cpp", 341, "SetNotifier(nullptr)"),
    ("NBL/IpintListUnit.cpp", 1897, "reqUnit.WithSubunits"),
    ("NBL/IpintListUnit.cpp", 1899, "mainConf.embeddedStorages"),
    ("NBL/IpintListUnit.cpp", 1919, "deviceInfo.storageRef.empty()"),
    ("NBL/ComponentModel.cpp", 953, "source.Storage"),
    ("NBL/ComponentModel.cpp", 954, "source.MediaSource"),
    ("NBL/ComponentModel.cpp", 969, 'Embedded storages does not have "binding" property'),
    ("NBL/ComponentModel.cpp", 973, "return source.Origin"),
    ("NBL/ComponentModel.cpp", 1692, "m_archives.insert"),
    ("NBL/ComponentModel.cpp", 1700, "createNewCamera"),
    ("NBL/NodeService.cpp", 364, "mutable_archive_bindings"),
    ("NBL/NodeService.cpp", 372, "add_archive_bindings"),
    ("NBL/NodeService.cpp", 377, "addBindingSource"),
    ("NBL/NodeService.cpp", 457, "StorageSource& s"),
    ("NBL/NodeService.cpp", 473, "add_bindings"),
    ("NBL/NodeService.cpp", 478, "addBindingSource"),
    ("NBL/ArchiveConfigurator.cpp", 1811, "PROP_CONSTANT_REC"),
    ("NBL/ArchiveConfigurator.cpp", 1817, "RefreshSources"),
    ("NBL/IpintConfigurator.cpp", 130, "UNIT_TYPE_DEVICEIPINT"),
    ("NBL/ArchiveConfigurator.cpp", 845, "fullUnitId.ServiceType == UNIT_TYPE_ARCHIVE"),
    ("LS/WriteArchiveHandler.cpp", 54, "m_binding->Write(true)"),
    ("LS/ArchiveBinding.cpp", 28, "Domain::StorageSource"),
    ("LS/ArchiveBinding.cpp", 77, "for(auto channel"),
    ("LS/ArchiveBinding.cpp", 78, "channel->SetState"),
    ("OUT/stand_ch3_rights.out.txt", 135, "ListArchives (администратор)"),
    ("NBL/ArchiveConfigurator.cpp", 791, "fillBackupContextUnit"),
    ("NBL/ArchiveConfigurator.cpp", 805, "addPropertySpecificFPS"),
    ("NBL/ArchiveConfigurator.cpp", 806, "PROP_DAY_DEPTH"),
    ("NBL/ArchiveConfigurator.cpp", 807, "PROP_REPLICATION_ARCHIVE"),
    ("NBL/ArchiveConfigurator.cpp", 808, "PROP_CAMERA_REF"),
    ("NBL/ArchiveConfigurator.cpp", 809, "PROP_CONSTANT_REPLICATION"),
    ("NBL/ArchiveConfigurator.cpp", 1866, "PROP_REPLICATION_ARCHIVE"),
    ("NBL/BatchLoader.cpp", 427, "BatchGetArchivesRequest"),
    ("NBL/BatchLoader.cpp", 435, "AsyncBatchGetArchives"),
    ("NBL/BatchLoader.cpp", 449, "callForArchivesFuture.get"),
    ("NBL/NodeService.cpp", 1542, "archives.find"),
    ("NBL/NodeService.cpp", 1549, "hasArchiveAccess"),
    ("NBL/NodeService.cpp", 1556, "fillArchive"),
    ("NBL/ArchiveConfigurator.cpp", 1884, "bindings_size() == 1"),
    ("NBL/ArchiveConfigurator.cpp", 1908, "replicationAlreadyExists"),
    ("NBL/ArchiveConfigurator.cpp", 1915, "PROP_CONSTANT_REPLICATION"),
    ("NBL/ArchiveConfigurator.cpp", 1926, "StorageAccessPoint"),
    ("NBL/ArchiveConfigurator.cpp", 1927, "getSpecificFPSFromProps"),
    ("NBL/ArchiveConfigurator.cpp", 1930, "ConstantRecording"),
    ("NBL/ArchiveConfigurator.cpp", 2748, "PROP_CONSTANT_REPLICATION"),
    ("NBL/ArchiveConfigurator.cpp", 2756, "getSpecificFPSFromProps"),
    ("NBL/ArchiveConfigurator.cpp", 2759, "ConstantRecording"),
    ("NBL/ArchiveConfigurator.cpp", 3317, "IsEmbedded"),
    ("NBL/ArchiveConfigurator.cpp", 3318, "!replication.ConstantRecording"),
    ("NBL/ArchiveConfigurator.cpp", 3343, "AddBackupSource"),
    ("NBL/ArchiveConfigurator.cpp", 3456, "IsEmbedded"),
    ("NBL/ArchiveConfigurator.cpp", 3487, "BACKUP_SOURCE_OFFER"),
    ("NBL/ArchiveConfigurator.cpp", 3488, "RESERVE_SOURCE_PROP"),
    ("NBL/ArchiveConfigurator.cpp", 3489, "addStorageRef(storageAP)"),
    ("NBL/ComponentModel.cpp", 990, "RESERVE_SOURCE_PROP"),
    ("NBL/ComponentModel.cpp", 991, "OriginStorageSource"),
    ("NBL/ComponentConverter.cpp", 631, "set_origin_storage_source"),
    ("MMSS/Storage.cpp", 909, "archiveColor"),
    ("MMSS/Storage.cpp", 912, "NgpReplicationTrafficLimit"),
    ("MMSS/Storage.cpp", 913, "NgpReplicationTrafficTunePeriod"),
    ("RC/src/Envar.cpp", 576, "NGP_REPLICATION_TRAFFIC_LIMIT_FOR_"),
    ("RC/src/Envar.cpp", 580, "NGP_REPLICATION_TRAFFIC_TUNE_PERIOD_FOR_"),
    ("MMSS/StorageBackupSource.cpp", 31, "GetTrafficTuner"),
    ("MMSS/StorageBackupSource.cpp", 462, "m_trafficTuner->CreateChannel"),
    ("P/archive/BackupSource.proto", 82, "rpc BundleBackup"),
    ("P/archive/BackupSource.proto", 83, "rpc MakeBackup"),
    ("P/archive/BackupSource.proto", 84, "rpc CancelBackup"),
    ("P/archive/BackupSource.proto", 85, "rpc IsBackupInProgress"),
    ("P/archive/BackupSource.proto", 86, "rpc GetRestProgress"),
    ("MMSS/StorageBackupSource.cpp", 166, "time_duration rest"),
    ("MMSS/StorageBackupSource.cpp", 170, "reply.PassedTime"),
    ("MMSS/StorageBackupSource.cpp", 171, "reply.RemainingTimeMs"),
    ("MMSS/StorageBackupSource.cpp", 178, "return !m_idle"),
    ("NBL/BackupSourceService.cpp", 194, "set_status"),
    ("NBL/BackupSourceService.cpp", 289, "set_in_progress"),
    ("NBL/BackupSourceService.cpp", 376, "GetRestProgress"),
    ("NBL/BackupSourceService.cpp", 377, "set_remaining_duration"),
    ("MMSS/StorageBackupSource.cpp", 293, "progressTime"),
    ("MMSS/StorageBackupSource.cpp", 294, "beginTime"),
    ("MMSS/StorageBackupSource.cpp", 295, "endTime"),
    ("MMSS/StorageBackupSource.cpp", 303, "SendCachedEvent"),
    ("NBL/EventTransform.cpp", 2362, "set_progress_time"),
    ("NBL/EventTransform.cpp", 2363, "set_begin_time"),
    ("NBL/EventTransform.cpp", 2364, "set_end_time"),
    ("NBL/EventTransform.cpp", 2367, "set_state"),
    ("P/events/Events.proto", 1791, "BSP_IN_PROGRESS"),
    ("P/events/Events.proto", 1792, "BSP_FINISHED"),
    ("P/events/Events.proto", 1793, "BSP_TIMEOUT_ERROR"),
    ("P/events/Events.proto", 1794, "BSP_INTERNAL_ERROR"),
    ("P/events/Events.proto", 1795, "BSP_NO_DATA"),
    ("NBL/EventTypeTraits.h", 350, "replica().access_point()"),
    ("NBL/ComponentConverter.cpp", 269, "set_is_embedded"),
    ("NBL/ComponentConverter.cpp", 281, "set_is_activated"),
    ("MMS/EmbeddedStorage.cpp", 322, "MultimediaStorage."),
    ("MMS/EmbeddedStorage.cpp", 323, "SetNotifier"),
    ("NBL/StateEventsBroker.cpp", 32, "ObjectActivatedEvent"),
    ("NBL/StateEventsBroker.cpp", 41, "object_id_ext"),
    ("NBL/StateEventsBroker.cpp", 62, "SendCachedEvent"),
    ("NBL/StateEventsBroker.cpp", 64, "SendOneShotEvent"),
    ("NBL/ArchiveSupport.cpp", 1056, "ResolveServant<MMSS::Storage>"),
    ("NBL/ArchiveSupport.cpp", 1059, "INVALID_ARGUMENT"),
    ("NBL/ArchiveSupport.cpp", 1063, "GetVolumes"),
    ("MMS/CIpInt30.cpp", 690, "CreateContainer(SOURCES_CONTAINER_NAME"),
    ("MMS/StorageSource.cpp", 517, "requestHistory2"),
    ("NBL/ComponentModel.cpp", 394, "LogicalEntry::CalculateHash()"),
    ("NBL/TopologyProvider.cpp", 195, "diff.added"),
    ("NBL/TopologyProvider.cpp", 196, "diff.removed"),
    ("NBL/TopologyProvider.cpp", 197, "diff.changed"),
    ("NBL/TopologyProvider.cpp", 270, "ArchiveChangedEvent"),
    ("NBL/TopologyProvider.cpp", 272, "ComponentChangedEvent"),
    ("OUT/stand_e1_write.out.txt", 241, "ET_ArchiveChangedEvent"),
    ("OUT/stand_e1_write.out.txt", 246, "ET_ComponentChangedEvent"),
    ("OUT/stand_e1_write.out.txt", 273, "ET_ArchiveChangedEvent"),
    ("OUT/stand_e1_write.out.txt", 278, "ET_ComponentChangedEvent"),
    ("NBL/IpintChangeBrandModel.cpp", 72, "initEmbeddedStorages(settings)"),
    ("NBL/IpintConfiguratorHelper.cpp", 1719, "deviceInfo.storageRef"),
    ("NBL/IpintConfiguratorHelper.cpp", 1720, "initEmbeddedStorage"),
    ("NBL/IpintChangeUnit.cpp", 286, "brand.get() != mainConf.vendor"),
    ("NBL/IpintChangeUnit.cpp", 309, "initModel"),
    ("NBL/IpintChangeUnit.cpp", 310, "normalizeSettings"),
    ("NBL/IpintChangeBrandModel.cpp", 156, "settings = newSettings"),
    ("NBL/IpintAddUnit.cpp", 422, "mainConf.embeddedStorages.empty()"),
    ("NBL/IpintAddUnit.cpp", 431, "initEmbeddedStorage"),
    ("NBL/IpintAddUnit.cpp", 433, "EMBEDDEDSTORAGE_UNITTYPE"),
    ("NBL/IpintAddUnit.cpp", 436, "maximum reached"),
    ("NBL/IpintConfigurator.cpp", 1266, "removeUnit(errorMessage, mainConf.embeddedStorages"),
    ("NBL/IpintListUnit.cpp", 1925, "DISPLAY_ID, 0"),
    ("NBL/IpintListUnit.cpp", 1927, "ENABLED_PROP, true"),
    ("NBL/IpintConfigurator.cpp", 1129, "state->MarkRemoved()"),
    ("NBL/IpintConfiguratorHelper.cpp", 1705, "catch"),
    ("NBL/ConfigurationService.cpp", 2768, "resp.add_added"),
    ("NBL/NodeService.cpp", 1050, "hasArchiveAccess"),
    ("NBL/NodeService.cpp", 81, "std::any_of"),
    ("NBL/IpintConfigurator.cpp", 161, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/IpintConfigurator.cpp", 177, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("OUT/stand_ch3_rights.out.txt", 139, "not_found"),
    ("OUT/stand_ch3_rights.out.txt", 161, "not_found"),
    ("NBL/IpintListUnit.cpp", 1842, "canModifyDevice"),
    ("NBL/IpintListUnit.cpp", 1844, "canViewDevice"),
    ("NBL/IpintListUnit.cpp", 1845, "makeUnitImmutable"),
    ("NBL/IpintListUnit.cpp", 1847, "makeUnitOpaque"),
    ("NBL/IpintConfiguratorHelper.cpp", 2117, "clear_display_id"),
    ("NBL/IpintConfiguratorHelper.cpp", 2120, "clear_properties"),
    ("NBL/IpintConfiguratorHelper.cpp", 3497, "CAMERA_ACCESS_FULL"),
    ("NBL/IpintConfiguratorHelper.cpp", 3505, "CAMERA_ACCESS_ONLY_ARCHIVE"),
    ("NBL/IpintConfiguratorHelper.cpp", 3323, "videoChannels.empty()"),
    ("NBL/IpintConfiguratorHelper.cpp", 3324, "return true"),
    ("NBL/IpintConfiguratorHelper.cpp", 3334, "HasCameraAccess"),
    ("NBL/IpintConfigurator.cpp", 703, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/IpintConfigurator.cpp", 1076, "!canModify"),
    ("NBL/IpintConfigurator.cpp", 548, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/IpintConfigurator.cpp", 1101, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/ArchiveConfigurator.cpp", 1026, "FEATURE_ACCESS_ARCHIVES_SETUP"),
    ("NBL/ArchiveConfigurator.cpp", 1094, "FEATURE_ACCESS_ARCHIVES_SETUP"),
    ("NBL/NodeService.cpp", 72, "HasCameraAccess"),
]


def expand(path):
    for key in sorted(ABBR, key=len, reverse=True):
        if path.startswith(key + "/"):
            return ABBR[key] + path[len(key):]
    return path


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as file:
        return file.read().splitlines()


def anchors():
    print("== Опорные утверждения ==")
    bad = 0
    for path, line, text in ANCHORS:
        lines = read(expand(path))
        got = lines[line - 1] if line <= len(lines) else ""
        ok = text in got
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}" + ("" if ok else f"  | есть: {got.strip()[:90]}"))
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def structure(text):
    print("== Структура ==")
    bad = 0
    for question in ("Н-Е1", "Н-Е2", "Н-Е3", "Н-Е4", "Н-Е5", "Н-Е6"):
        count = sum(line.startswith(f"## {question[3:]}. {question}.") for line in text)
        bad += count != 1
        print(f"[{'ok' if count == 1 else 'НЕТ'}] вопрос {question}: {count}")
    joined = "\n".join(text)
    properties = sum(line.startswith("| `") and ("cache" in line or "display_name" in line or "enabled" in line) for line in joined[joined.index("### 1.1."):joined.index("### 1.2.")].splitlines())
    bad += properties != 4
    print(f"[{'ok' if properties == 4 else 'НЕТ'}] свойств Н-Е1: {properties}")
    start = joined.index("### 7.1.")
    end = joined.index("### 7.2.")
    fake_rows = sum(line.startswith("| ") and not line.startswith("|---") and "Объект или RPC" not in line for line in joined[start:end].splitlines())
    bad += fake_rows != 10
    print(f"[{'ok' if fake_rows == 10 else 'НЕТ'}] строк таблицы подделки: {fake_rows}")
    start = joined.index("## 9.")
    end = joined.index("## 10.")
    stand_rows = sum(line.startswith("| ") and not line.startswith("|---") and "Проверка |" not in line for line in joined[start:end].splitlines())
    bad += stand_rows != 9
    print(f"[{'ok' if stand_rows == 9 else 'НЕТ'}] стендовых проверок: {stand_rows}")
    for required in ("П-С-22", "П-С-23", "П-С-24", "mediaOk", "Profile G", "NGP_REPLICATION_TRAFFIC_LIMIT_FOR_"):
        count = sum(required in line for line in text)
        bad += count == 0
        print(f"[{'ok' if count else 'НЕТ'}] обязательный фрагмент {required}: {count}")
    print()
    return bad


def audit(text):
    print("== Ссылки заметки ==")
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|out\.txt|txt))?:(\d+)(?:-(\d+))?`")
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
            print(f"заметка:{number} {last}:{first}{'-' + str(last_line) if last_line != first else ''} | {lines[first - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    note_lines = open(NOTE, encoding="utf-8").read().splitlines()
    discrepancies = anchors() + structure(note_lines) + audit(note_lines)
    print(f"\nИТОГ: расхождений {discrepancies}")
