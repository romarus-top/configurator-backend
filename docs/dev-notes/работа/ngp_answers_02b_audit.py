#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-0.2б.md (Н-25…Н-27).

1. Опорные утверждения: в строке есть ожидаемый текст.
2. Все ссылки `путь:строка` заметки (C++, proto, Go): файл есть, строки в пределах файла.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_02b_audit.py > docs/dev-notes/работа/ngp_answers_02b_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-0.2б.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBLO": "../ngp.axxon/BL/NativeBL.offers",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "CH": "../ngp.axxon/Primitives/CorbaHelpers/include/CorbaHelpers",
}

ANCHORS = [
    ("NBL/ComponentConverter.cpp", 639, "set_stream_acess_point(in.Id())"),
    ("NBL/ComponentModel.cpp", 620, "VideoStreaming streaming{ f.AccessPoint()"),
    ("NBL/ComponentModel.cpp", 632, "return std::make_pair(f.AccessPoint(), streaming)"),
    ("NBL/ComponentModel.h", 303, "VideoStreaming(const std::string& ap"),
    ("NBL/IpintConfiguratorHelper.cpp", 2811, "origin = composeVideoAP(serviceName, chIndex, 0)"),
    ("NBL/IpintConfiguratorHelper.cpp", 2882, "sourceAP = composeVideoAP(serviceName, chIndex, streamIndex)"),
    ("NBL/IpintConfiguratorHelper.cpp", 2896, ".addAccessPoint(sourceAP)"),
    ("NBL/IpintConfiguratorHelper.cpp", 1827, 'setPointSeparator(SOURCE_ENDPOINT, VIDEO) + ":"'),
    ("NBL/UnitConfigurator.h", 23, 'SOURCE_ENDPOINT = "SourceEndpoint"'),
    ("NBL/UnitConfigurator.h", 51, 'head + "."  + tail'),
    ("NBL/ConfiguratorUtils.cpp", 42, "NT_INCOMPLETE"),
    ("NBLO/src/OffersCache.cpp", 335, "CPropertyConverter::Qualify"),
    ("NBLO/src/OffersCache.cpp", 382, "result.AccessPoint = "),
    ("NBL/ComponentModel.cpp", 1616, "if (vs.Camera == vs.Id())"),
    ("CH/ObjectName.h", 691, "NgpNodeName()"),
    ("NBL/IpintListUnit.cpp", 576, "cameraAP = composeVideoAP(qualifiedServiceName, vc.id, 0)"),
    ("NBL/IpintListUnit.cpp", 605, "videoUnit->set_access_point(cameraAP)"),
    ("NBL/IpintListUnit.cpp", 714, "streamAP = composeVideoAP(qualifiedServiceName, vc.id, streamIndex)"),
    ("NBL/IpintListUnit.cpp", 716, "VIDEO_STREAMING_UNITTYPE, std::to_string(streamIndex)"),
    ("NBL/IpintListUnit.cpp", 186, "GetComponent<NComponents::VideoStreaming>(streamAP)"),
    ("NBL/IpintListUnit.cpp", 191, "streamUnit->set_access_point(streamAP)"),
    ("NBL/ConfigurationService.cpp", 523, "GetHandlerNodeByUID(uid, currentNode)"),
    ("P/domain/Domain.proto", 385, "string device_id = 42"),
    ("NBL/ComponentConverter.cpp", 137, "camera.set_device_id(info.Id())"),
    ("NBL/IpintConfiguratorHelper.cpp", 1967, "VIDEO_CHANNEL_UNITTYPE"),
    ("P/config/ConfigurationService.proto", 150, "repeated string access_points"),
    ("P/config/ConfigurationService.proto", 424, "rpc ListUnitsByAccessPoints"),
    ("NBL/IpintConfigurator.cpp", 193, "composeUid(on)"),
    ("NBL/IpintConfigurator.cpp", 177, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/IpintConfigurator.cpp", 161, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/ConfigurationService.cpp", 1922, "PrepareListUnitByAPs(ap"),
    ("NBL/ConfigurationService.cpp", 1945, "add_not_found_objects(ap)"),
    ("NBL/ConfigurationService.cpp", 1839, "GetHandlerNodeByUID(ap, currentNode)"),
    ("NBL/IpintConfigurator.cpp", 463, "GetVideoSourceUnit(resp, channelId"),
    ("P/domain/Domain.proto", 482, "VIEW_MODE_NO_CHILD_OBJECTS = 0"),
    ("P/domain/Domain.proto", 614, "EViewMode view = 2"),
    ("NBL/NodeService.cpp", 886, "req.view()"),
    ("NBL/NodeService.cpp", 937, "fillCamera(camera, resp.add_items(), devices, view"),
    ("NBL/NodeService.cpp", 2145, "mode == bl::domain::VIEW_MODE_FULL"),
    ("NBL/NodeService.cpp", 407, "HasCameraAccess(v.Camera"),
    ("NBL/NodesConfigurator.cpp", 162, "QualifyNode(nodeName)"),
    ("NBL/NodesConfigurator.cpp", 173, "UNIT_TYPE_AVDETECTOR"),
    ("NBL/DetectorConfigurator.cpp", 3074, "ReplaceAccessPoint(EVENT_SUPPLIER)"),
    ("NBL/DetectorConfigurator.cpp", 3078, "detectorUnit->set_access_point(accessPoint)"),
    ("NBL/DetectorConfigurator.cpp", 3084, "Facilities().find(accessPoint)"),
    ("NBL/DetectorConfigurator.cpp", 755, "ReplaceAccessPoint(EVENT_SUPPLIER)"),
    ("NBL/DetectorConfigurator.cpp", 805, "detectorUnit->set_access_point(accessPoint)"),
    ("NBL/DetectorConfigurator.cpp", 837, "PROP_CAMERA_REF, cameraAP"),
    ("NBL/DetectorConfigurator.cpp", 490, "ReplaceAccessPoint(EVENT_SUPPLIER)"),
    ("NBL/DetectorConfigurator.cpp", 516, ".addAccessPoint(detectorEventSupplier)"),
    ("NBL/ComponentModel.cpp", 1105, "f.AccessPoint(),"),
    ("NBL/ComponentConverter.cpp", 100, "out->set_access_point(inLogical.Id())"),
    ("NBL/ComponentConverter.cpp", 648, "fillPrimaryInfo(in, detector"),
    ("NBL/ConfigurationService.cpp", 810, "det.substr(0, det.find(ES))"),
    ("NBL/ConfigurationService.cpp", 886, 'req.uid() + "/EventSupplier"'),
    ("NBL/TopologyProvider.h", 187, "BackwardLinks(comp)"),
    ("NBL/NodeService.cpp", 421, "add_offline_detectors()"),
    ("NBL/IpintConfiguratorHelper.cpp", 2923, "composeAnalyticsAP(serviceName, chIndex"),
    ("NBL/DetectorConfigurator.cpp", 713, "AppDataDetector.1/EventSupplier"),
    ("NBL/ComponentConverter.cpp", 720, "detector->add_events()"),
    ("P/logic/Macro.proto", 317, "message WriteArchiveAction"),
    ("P/logic/LogicService.proto", 491, "rpc ListMacros"),
    ("P/logic/LogicService.proto", 526, "rpc ChangeArmState"),
    ("internal/ngp/cameras.go", 37, "ListCamerasRequest{PageToken: pageToken, PageSize: pageSize}"),
    ("internal/index/load.go", 84, 'case "AVDetector":'),
    ("tests/fakengp/config.go", 466, 'detector.UID + "/EventSupplier"'),
    ("tests/fakengp/fixture.go", 229, "VideoAP: u.UID"),
]


def expand(path):
    for k in sorted(ABBR, key=len, reverse=True):
        if path.startswith(k + "/"):
            return ABBR[k] + path[len(k):]
    return path


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as f:
        return f.read().splitlines()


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


def audit():
    print("== Ссылки заметки ==")
    text = open(NOTE, encoding="utf-8").read().splitlines()
    tok = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for no, ln in enumerate(text, 1):
        for m in tok.finditer(ln):
            if m.group(1):
                last = expand(m.group(1))
            if last is None:
                continue
            a, b = int(m.group(2)), int(m.group(3) or m.group(2))
            total += 1
            if not os.path.isfile(os.path.join(ROOT, last)):
                bad += 1
                print(f"[нет файла] заметка:{no} {last}")
                continue
            lines = read(last)
            if b > len(lines) or a > b:
                bad += 1
                print(f"[вне файла] заметка:{no} {last}:{a}-{b} (строк {len(lines)})")
                continue
            print(f"заметка:{no} {last}:{a}{'-' + str(b) if b != a else ''} | {lines[a - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    b = anchors() + audit()
    print(f"\nИТОГ: расхождений {b}")
