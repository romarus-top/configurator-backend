#!/usr/bin/env python3
"""Проверяет опоры, ссылки и состав таблиц заметки Н-196…Н-202."""

import json
import re
from functools import cache
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
NOTE = ROOT / "docs/dev-notes/ngp-ответы-3.5-средства-ngp.md"
ABBREVIATIONS = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "LS": "../ngp.axxon/BL/LogicServer",
    "MM": "../ngp.axxon/mmss",
    "NOT": "../ngp.axxon/Notification",
    "EX": "../ngp.axxon/CIS/ExecManager2",
    "C": "../consolem",
    "DRV": "/opt/AxxonSoft/Ipint.DriverPack/3.0.0",
    "DP": "/opt/AxxonSoft/DetectorPack",
}
# Предыдущие заметки доступны и до их переноса из основной копии.
PREVIOUS_NOTES = {
    "docs/dev-notes/ngp-ответы-3.5.md",
    "docs/dev-notes/контракт-3.5-обход-архива.md",
}
LINK = re.compile(
    r"`((?:(?:P|NBL|LS|MM|NOT|EX|C|DRV|DP|docs|proto)/)"
    r"[^:`\s]+):([0-9]+)(?:-([0-9]+))?`"
)
ANCHORS = [
    ("DRV/Ipint.Virtual.rep", 127, 'id="supportsRecordingSearch"'),
    ("DRV/Ipint.Virtual.rep", 527, '<detectorRef id="motion_detection-test"'),
    ("DRV/Ipint.Virtual.rep", 541, '<embeddedStorageRef id="NVR"'),
    ("DRV/Ipint.Hikvision.rep", 175690, "<name>DS-2TD4167-50/WY</name>"),
    ("DRV/Ipint.Hikvision.rep", 175717, "<embeddedStorageRef"),
    ("DRV/Ipint.HikvisionNvr.rep", 1503, 'id="supportsRecordingPlayback"'),
    ("MM/DeviceInfo/src/DataParsers.cpp", 1600, ".detectors.push_back"),
    ("MM/DeviceIpint_3/CVideoAnalytics.cpp", 464, "device->CreateVideoAnalytics"),
    ("MM/DeviceIpint_3/StorageSource.cpp", 224, "EMetadataTrack"),
    ("MM/DeviceIpint_3/StorageSource.cpp", 356, "EVideoTrack"),
    ("MM/DeviceIpint_3/StorageSource.cpp", 361, "tracks.push_back(trackName)"),
    ("MM/DeviceIpint_3/StorageSource.cpp", 918, "makeHistoryIntervalSet"),
    ("MM/DeviceIpint_3/RecordingPlayback.cpp", 119, "m_eventCallback(true"),
    ("MM/DeviceIpint_3/StorageEndpoint.cpp", 210, "m_eventFactory->BeginOccasionalEventRaising"),
    ("NBL/NodeService.cpp", 422, "m_device.add_detectors()"),
    ("NBL/NodeEventHistoryService.cpp", 818, "m_asipDatabase->ReadEvents"),
    ("NBL/ArchiveConfigurator.cpp", 809, "PROP_CONSTANT_REPLICATION"),
    ("NBL/ArchiveConfigurator.cpp", 1920, "constantReplication || settings.MainConf().storageType == ST_BlockStorage"),
    ("NBL/ArchiveConfigurator.cpp", 3488, "RESERVE_SOURCE_PROP, s.Reserve"),
    ("P/logic/Macro.proto", 577, "offset_ms = 4"),
    ("NBL/LogicService.cpp", 3863, "milliseconds(repl.offset_ms())"),
    ("LS/MacroEventFilter.cpp", 155, "Subscribe(ORM::MIT_DetectorEvent, cond.Source)"),
    ("LS/MacroEventAdapter.cpp", 176, "from_iso_string(ev.Timestamp.value.in())"),
    ("LS/ReplicationHandler.cpp", 140, "baseTime - m_origins.Offset"),
    ("LS/ReplicationHandler.cpp", 141, "baseTime + m_origins.Span - m_origins.Offset"),
    ("LS/ReplicationHandler.cpp", 199, "bcp->MakeBackup(m_intervals)"),
    ("LS/NativeBLHelper.h", 238, "!pair.second.IsEmbeddedStorage"),
    ("MM/MMServer/StorageBackupSource.cpp", 345, "tasks.add"),
    ("MM/MMServer/StorageBackupSource.cpp", 621, "BSP_NoData"),
    ("NBL/OfflineAnalyticsConfig.cpp", 26, 'PROP_STORAGE_SOURCE = "source"'),
    ("NBL/OfflineAnalyticsConfig.cpp", 68, "STARTUP_TYPE_AUTO"),
    ("NBL/OfflineAnalyticsConfig.cpp", 215, "UNIT_STATUS_ACTIVE"),
    ("NBL/OfflineAnalyticsConfig.cpp", 256, "current.displayName ="),
    ("NBL/OfflineAnalyticsConfig.cpp", 273, "MarkRemoved()"),
    ("NBL/OfflineAnalyticsConfig.cpp", 334, "archive.IsEmbedded()"),
    ("NBL/OfflineAnalyticsConfig.cpp", 358, "GetComponent<NComponents::StorageSource>"),
    ("NBL/OfflineAnalyticsConfig.cpp", 373, "detector->IsEmbedded()"),
    ("NBL/OfflineAnalyticsConfig.cpp", 462, "state->MarkRemoved()"),
    ("MM/MMServerSettings/include/MMServerSettings/OfflineAnalyticsSettings.h", 83, '"settings_providers"'),
    ("MM/MMServer/OfflineAnalytics.cpp", 248, "passEvent(messages, m_db)"),
    ("MM/MMServer/OfflineAnalytics.cpp", 263, "eventGetter->PassEvents(messages)"),
    ("MM/MMServer/OfflineAnalytics.cpp", 490, "m_eventWriterName.c_str()"),
    ("MM/MMServer/OfflineAnalytics.cpp", 685, "source->GetSourceReaderEndpoint"),
    ("MM/MMServer/OfflineAnalytics.cpp", 855, "FromMainConfig(packet.Main, settings)"),
    ("MM/MMServer/OfflineAnalytics.cpp", 893, "scheduleStart"),
    ("MM/MMServer/OfflineAnalytics.cpp", 943, '"19700101T000001"'),
    ("MM/MMServer/OfflineAnalytics.cpp", 957, "ET_ReplicationStateEvent"),
    ("MM/MMServer/OfflineAnalytics.cpp", 1119, "reportPosition()"),
    ("MM/MMServer/StorageSource.cpp", 282, "CreateStorageSourceRestrainer"),
    ("NBL/ArchiveSupport.cpp", 557, "GetHistory2Response::PARTIAL"),
    ("NOT/EventDatabase/EventDatabase.cpp", 948, "m_eventWriter->Write(row)"),
    ("NOT/EventDatabase/CEventWriter.cpp", 72, "m_rows.push_back(row)"),
    ("NOT/EventDatabase/CEventWriter.cpp", 119, "commitPortion"),
    ("NBL/ConfigurationService.cpp", 2077, "InheritNGPAuthToken"),
    ("NBL/ConfigurationService.cpp", 2728, "PrepareAddUnit(parentUnit.uid()"),
    ("NBL/NodesConfigurator.cpp", 300, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/NodesConfigurator.cpp", 344, "return AddOfflineAnalyticsUnit"),
    ("NBL/LogicService.cpp", 1858, "MACROS_ACCESS_FULL"),
    ("C/api/BACKEND.md", 230, "Создание требует `edit` на камеру, правка и снятие — `admin`"),
    ("C/api/BACKEND.md", 235, "поток на сервер не идёт"),
]


def resolve(name):
    prefix, _, rest = name.partition("/")
    path = ROOT / ABBREVIATIONS[prefix] / rest if prefix in ABBREVIATIONS else ROOT / name
    if name in PREVIOUS_NOTES and not path.is_file():
        return ROOT / "../configurator-backend" / name
    return path


@cache
def lines(name):
    return resolve(name).read_text(encoding="utf-8").splitlines()


def excerpt(name, start, end):
    content = lines(name)
    if not 1 <= start <= end <= len(content):
        raise ValueError(f"строки {start}–{end} вне файла из {len(content)} строк")
    return content[start - 1 : end]


def check_anchors():
    failures = 0
    for name, line, expected in ANCHORS:
        try:
            actual, = excerpt(name, line, line)
            if expected not in actual:
                raise ValueError(f"ожидалось {expected!r}, найдено {actual.strip()!r}")
        except (OSError, ValueError) as error:
            failures += 1
            print(f"ОШИБКА опоры {name}:{line} — {error}")
        else:
            print(f"ОПОРА {name}:{line} — {expected}")
    return failures


def check_links(body):
    links = list(LINK.finditer(body))
    failures = 0
    for match in links:
        name, first, last = match.groups()
        start, end = int(first), int(last or first)
        try:
            source = excerpt(name, start, end)
        except (OSError, ValueError) as error:
            failures += 1
            print(f"ОШИБКА ссылки {match.group(0)} — {error}")
        else:
            first_line = next((line.strip() for line in source if line.strip()), "")
            print(f"ССЫЛКА {match.group(0)} — {first_line}")
    return len(links), failures


def check_tables(body):
    schemas = json.loads(resolve("C/api/openapi.json").read_text(encoding="utf-8"))["components"]["schemas"]
    sections = re.split(r"(?m)^## ", body)
    errors = 0
    for number, schema in ((198, "ArchiveWatch"), (199, "ArchiveScanResult")):
        section = next(section for section in sections if f"Н-{number}." in section.splitlines()[0])
        fields = re.findall(r"(?m)^\| `([A-Za-z][A-Za-z0-9]*)` \|", section)
        expected = set(schemas[schema]["properties"])
        if set(fields) != expected or len(fields) != len(expected):
            errors += 1
            print(f"ОШИБКА таблицы Н-{number} — получено {fields}, ожидалось {sorted(expected)}")
        print(f"ПОЛЯ {schema} — {len(fields)}/{len(expected)}")

    options = re.findall(r"(?m)^\| \*\*([АБВГ])\. ", body)
    if options != list("АБВГ"):
        errors += 1
        print(f"ОШИБКА таблицы Н-202 — получено {options}")
    print(f"ВАРИАНТЫ Н-202 — {len(options)}/4")

    verdicts = re.findall(r"(?m)^- Н-([0-9]{3}) — \*\*(?:да|нет|частично|не найдено)\b", body)
    if verdicts != [str(number) for number in range(196, 203)]:
        errors += 1
        print(f"ОШИБКА кратких ответов — получено {verdicts}")
    print(f"ОТВЕТЫ Н-196…Н-202 — {len(verdicts)}/7")
    return errors


def main():
    body = NOTE.read_text(encoding="utf-8")
    anchor_failures = check_anchors()
    link_count, link_failures = check_links(body)
    table_failures = check_tables(body)
    discrepancies = anchor_failures + link_failures + table_failures
    print(f"ИТОГ: опор {len(ANCHORS)}, ссылок {link_count}, расхождений {discrepancies}")
    return int(discrepancies != 0)


if __name__ == "__main__":
    raise SystemExit(main())
