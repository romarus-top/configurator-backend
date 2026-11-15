#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-0.2в.md (П2-5, П2-7).

1. Опорные утверждения: в строке есть ожидаемый текст.
2. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_02c_audit.py > docs/dev-notes/работа/ngp_answers_02c_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-0.2в.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBLO": "../ngp.axxon/BL/NativeBL.offers",
    "NBL": "../ngp.axxon/BL/NativeBL",
}

ANCHORS = [
    ("NBL/ConfigurationService.cpp", 1970, "std::unordered_set<std::string> aps"),
    ("NBL/ConfigurationService.cpp", 1971, "listUnitsByAps(aps, req.display_mode()"),
    ("NBL/ConfigurationService.cpp", 1922, "PrepareListUnitByAPs(ap"),
    ("NBL/ConfigurationService.cpp", 1933, "ListUnit(RequestedUnit(uid, displayMode)"),
    ("NBL/ConfigurationService.cpp", 600, "ListUnit(RequestedUnit(unitId, displayMode)"),
    ("NBL/IpintConfigurator.cpp", 177, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/IpintConfigurator.cpp", 193, "composeUid(on)"),
    ("NBL/IpintConfiguratorHelper.cpp", 1961, 'starts_with(ap, "SourceEndpoint.video:"'),
    ("NBL/IpintConfiguratorHelper.cpp", 1967, "VIDEO_CHANNEL_UNITTYPE"),
    ("NBL/IpintConfigurator.cpp", 161, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/ConfigurationService.cpp", 612, "add_not_found_objects(unitId)"),
    ("NBL/ConfigurationService.cpp", 1945, "add_not_found_objects(ap)"),
    ("NBL/IpintConfigurator.cpp", 463, "GetVideoSourceUnit(resp, channelId"),
    ("NBL/IpintListUnit.cpp", 822, "FillVideoSourceUnit(resp.add_units()"),
    ("NBL/IpintConfigurator.h", 417, "bool stripped = false"),
    ("NBL/IpintListUnit.cpp", 620, "if (stripped)"),
    ("P/config/ConfigurationService.proto", 128, "VM_WITH_PROPERTIES = 0x001"),
    ("P/config/ConfigurationService.proto", 130, "VM_WITH_SUB_UNITS = 0x004"),
    ("NBL/IpintListUnit.cpp", 632, "if (reqUnit.WithProperties())"),
    ("NBL/IpintListUnit.cpp", 709, "if (reqUnit.WithSubunits())"),
    ("NBL/IpintListUnit.cpp", 712, "streamIndex < static_cast<int>(vc.streamings.size())"),
    ("NBL/IpintListUnit.cpp", 716, "VIDEO_STREAMING_UNITTYPE, std::to_string(streamIndex)"),
    ("NBL/IpintListUnit.cpp", 718, "RequestedUnit {fullStreamId, reqUnit.displayMode}"),
    ("NBL/ConfigurationService.cpp", 141, "add_unreachable_objects(uid)"),
    ("NBL/ConfigurationService.cpp", 1857, "add_unreachable_objects(ap)"),
    ("NBL/ConfigurationService.cpp", 605, "add_unreachable_objects(unitId)"),
    ("NBL/ConfigurationService.cpp", 1938, "add_unreachable_objects(ap)"),
    ("NBL/ConfigurationService.cpp", 499, "result.add_units()->CopyFrom(ud)"),
    ("NBL/ConfigurationService.cpp", 1876, "resp.add_units()->CopyFrom(ud)"),
    ("NBL/ConfigurationService.cpp", 1882, "extern_enum_constraints"),
    ("NBL/NodeService.cpp", 2145, "mode == bl::domain::VIEW_MODE_FULL"),
    ("NBL/NodeService.cpp", 2150, "addChilds(in, filler, topology)"),
    ("NBL/TopologyProvider.h", 275, "device->Linked()"),
    ("NBL/TopologyProvider.h", 277, "VisitComponent(scopedAccess, comp"),
    ("NBL/TopologyProvider.h", 187, "BackwardLinks(comp)"),
    ("NBLO/src/OffersCache.cpp", 191, "boost::get<ReferenceProperty>"),
    ("NBLO/src/OffersCache.cpp", 194, "Link link(o.ServiceConfig"),
    ("NBL/ComponentModel.cpp", 1525, "DETECTOR_EVENT_OFFER, &createDetectorComponent"),
    ("NBL/ComponentModel.cpp", 1105, "f.AccessPoint()"),
    ("NBL/NodeService.cpp", 420, "d.IsOfflineAnalytics"),
    ("NBL/NodeService.cpp", 421, "add_offline_detectors()"),
    ("NBL/NodeService.cpp", 422, "add_detectors()"),
    ("NBL/ComponentConverter.cpp", 648, "fillPrimaryInfo(in, detector"),
    ("NBL/ComponentConverter.cpp", 100, "set_access_point(inLogical.Id())"),
    ("NBL/ComponentModel.h", 793, "UNIT_TYPE_OFFLINE_ANALYTICS"),
    ("NBL/ComponentModel.h", 794, "IsOfflineAnalytics = true"),
    ("NBL/ComponentModel.h", 798, "if (isEmbedded)"),
    ("P/domain/Domain.proto", 357, "repeated Detector detectors"),
    ("P/domain/Domain.proto", 359, "repeated Detector offline_detectors"),
    ("NBL/DetectorConfigurator.cpp", 673, "UNIT_TYPE_AVDETECTOR"),
    ("NBL/DetectorConfigurator.cpp", 675, "UNIT_TYPE_APP_DATA_DETECTOR"),
    ("NBL/DetectorConfigurator.cpp", 504, "CreateOffer(OffersConsts::DETECTOR_EVENT_OFFER)"),
    ("NBL/DetectorConfigurator.cpp", 505, "addMedia_Source(mainConf.sourceName)"),
    ("NBL/DetectorConfigurator.cpp", 516, "addAccessPoint(detectorEventSupplier)"),
    ("NBL/DetectorConfigurator.cpp", 2312, "GetComponent<NComponents::AppDataSource>(streamId)"),
    ("NBL/DetectorConfigurator.cpp", 2316, "sourceName = streamId"),
    ("NBL/DetectorConfigurator.cpp", 2317, "s.ParentDetector = streaming->ParentDetector"),
    ("NBL/DetectorConfigurator.cpp", 2421, "detector->AppDataSources"),
    ("NBL/DetectorConfigurator.cpp", 2429, "s.ParentDetector = detectorId"),
    ("NBL/NodesConfigurator.cpp", 173, "UNIT_TYPE_AVDETECTOR"),
    ("NBL/NodesConfigurator.cpp", 174, "UNIT_TYPE_APP_DATA_DETECTOR"),
    ("NBL/DetectorConfigurator.cpp", 3074, "ReplaceAccessPoint(EVENT_SUPPLIER)"),
    ("NBL/DetectorConfigurator.cpp", 3078, "set_access_point(accessPoint)"),
    ("NBL/DetectorConfigurator.cpp", 3079, "set_type(serviceName.GetObjectType())"),
    ("NBL/IpintConfiguratorHelper.cpp", 2925, "CreateOffer(DETECTOR_EVENT_OFFER)"),
    ("NBL/IpintConfiguratorHelper.cpp", 2926, "addMedia_Source(origin)"),
    ("NBL/IpintConfiguratorHelper.cpp", 2923, "composeAnalyticsAP(serviceName"),
    ("NBL/IpintConfiguratorHelper.cpp", 2935, "addAccessPoint(sourceAP)"),
    ("NBL/IpintConfiguratorHelper.cpp", 1894, "ANALYTICS"),
    ("NBL/IpintListUnit.cpp", 733, "vc.detectors"),
    ("NBL/IpintListUnit.cpp", 743, "VIDEO_DETECTOR_UNITTYPE"),
    ("NBL/IpintListUnit.cpp", 401, "composeAnalyticsAP(serviceNameQualified"),
    ("NBL/IpintListUnit.cpp", 414, "set_access_point(accessPoint)"),
    ("NBL/IpintConfigurator.cpp", 90, 'VIDEO_DETECTOR_UNITTYPE = "Detector"'),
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
        suffix = "" if ok else f"  | есть: {got.strip()[:90]}"
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}{suffix}")
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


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
            start, end = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            if not os.path.isfile(os.path.join(ROOT, last)):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            lines = read(last)
            if end > len(lines) or start > end:
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{start}-{end} (строк {len(lines)})")
                continue
            suffix = "-" + str(end) if end != start else ""
            print(f"заметка:{number} {last}:{start}{suffix} | {lines[start - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    errors = anchors() + audit()
    print(f"\nИТОГ: расхождений {errors}")
