#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-1.3а.md (Н-75…Н-76).

1. Опорные утверждения: в строке есть ожидаемый текст.
2. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_1.3a_audit.py > docs/dev-notes/работа/ngp_answers_1.3a_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-1.3а.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "IS": "../ngp.axxon/CIS/InfraServer",
}

ANCHORS = [
    ("P/domain/Domain.proto", 299, "message CameraPrivacyMask"),
    ("P/domain/Domain.proto", 380, "repeated CameraPrivacyMask privacy_mask = 40"),
    ("P/primitive/Primitives.proto", 117, "message PrivacyMask"),
    ("P/primitive/Primitives.proto", 121, "Default = 0"),
    ("P/primitive/Primitives.proto", 122, "Mosaic = 1"),
    ("P/config/Property.proto", 42, "primitive.SimplePolygon"),
    ("P/config/ConfigurationService.proto", 171, "repeated string unreachable_objects"),
    ("P/config/ConfigurationService.proto", 420, "rpc ListUnitsStream"),
    ("NBL/IpintConfigurator.cpp", 100, 'PRIVACY_MASK_UNITTYPE = "PrivacyMask"'),
    ("NBL/IpintConfigurator.cpp", 104, 'PRIVACY_MASK_PROP = "privacy_mask"'),
    ("NBL/IpintConfigurator.cpp", 632, "added->type() == PRIVACY_MASK_UNITTYPE"),
    ("NBL/IpintConfigurator.cpp", 634, "AddPrivacyMask"),
    ("NBL/IpintConfigurator.cpp", 919, "subUnitIt->Type == PRIVACY_MASK_UNITTYPE"),
    ("NBL/IpintConfigurator.cpp", 1203, "subUnitIt->Type == PRIVACY_MASK_UNITTYPE"),
    ("NBL/IpintConfigurator.cpp", 1218, "metaParams.erase(it)"),
    ("NBL/IpintConfigurator.cpp", 1161, "settings.needRestart = true"),
    ("NBL/IpintAddUnit.cpp", 274, "SavePrivacyMask"),
    ("NBL/IpintChangeUnit.cpp", 933, "getPropertySimplePolygon"),
    ("NBL/IpintChangeUnit.cpp", 949, "getPropertyIntOrDefault"),
    ("NBL/IpintChangeUnit.cpp", 952, "PrivacyMaskToValue"),
    ("NBL/VisualElementHelper.cpp", 32, "PRIVACY_MASK_MAX_AMOUNT = 100"),
    ("NBL/VisualElementHelper.cpp", 261, "points.size() < 3"),
    ("NBL/VisualElementHelper.cpp", 266, "MessageToJsonString"),
    ("NBL/VisualElementHelper.cpp", 868, "addPoint(0.4, 0.4)"),
    ("NBL/VisualElementHelper.cpp", 1424, "PRIVACY_MASK_MAX_AMOUNT <="),
    ("NBL/VisualElementHelper.cpp", 1446, "GenerateUUIDString"),
    ("NBL/VisualElementHelper.cpp", 1448, "CopyFrom(polygon.get())"),
    ("NBL/VisualElementHelper.cpp", 1456, "setPointSeparator(PRIVACY_MASK_UNITTYPE"),
    ("NBL/PropertyHelper.cpp", 529, "JsonStringToMessage"),
    ("NBL/PropertyHelper.cpp", 539, "kValueSimplePolygon"),
    ("NBL/PropertyHelper.h", 867, "mutable_value_simple_polygon"),
    ("NBL/IpintConfiguratorHelper.cpp", 2855, 'param.name + "|" + param.ValueUtf8()'),
    ("NBL/IpintConfiguratorHelper.cpp", 2860, "PROP_NAME_PRIVACY_MASKS"),
    ("NBL/ComponentModel.cpp", 488, "SetPrivacyMasks"),
    ("NBL/ComponentModel.cpp", 346, "Camera::CalculateHash"),
    ("NBL/ComponentConverter.cpp", 165, "boost::algorithm::split"),
    ("NBL/ComponentConverter.cpp", 169, "getPrivacyMaskInfo"),
    ("NBL/ComponentConverter.cpp", 174, "set_id"),
    ("NBL/ComponentConverter.cpp", 226, "fillPrivacyMasks"),
    ("NBL/IpintListUnit.cpp", 363, "getPrivacyMaskInfo"),
    ("NBL/IpintListUnit.cpp", 547, "PRIVACY_MASK_UNITTYPE"),
    ("NBL/IpintListUnit.cpp", 765, "IsPrivacyMaskLimitReached"),
    ("NBL/ConfigurationService.cpp", 2722, "parentUnit.units()"),
    ("NBL/ConfigurationService.cpp", 2768, "AddUnit"),
    ("NBL/ConfigurationService.cpp", 2546, "CommitAsync"),
    ("IS/ConfigRepo.cpp", 854, "packet.revision"),
    ("NBL/EventTransform.cpp", 1741, "set_etag"),
    ("NBL/IpintConfigurator.cpp", 279, "settings.GetVersion()"),
    ("NBL/ConfiguratorUtils.cpp", 310, "FillConfigInfo"),
    ("NBL/NodeStatesWatchdog.cpp", 409, "EnumerateHostStatuses"),
    ("NBL/NodeStatesWatchdog.cpp", 445, "bl::events::HostStatus out"),
    ("NBL/NodeStatesWatchdog.cpp", 526, "InfraServer::HOST_STOPPED"),
    ("NBL/NodeStatesWatchdog.cpp", 544, "InfraServer::HOST_STOPPED"),
    ("NBL/NodeStatesWatchdog.cpp", 546, "nodes.erase(it)"),
    ("NBL/NodeStatesWatchdog.cpp", 581, "MakeBinaryEvent(hostEv)"),
    ("NBL/DomainNotificationService.cpp", 57, "ET_HostStatusChangedEvent"),
    ("NBL/DomainManager.cpp", 45, "HOST_STARTED"),
    ("NBL/DomainManager.cpp", 84, "set_state"),
    ("NBL/DomainManager.cpp", 114, "add_nodes"),
    ("NBL/DomainConfigurator.cpp", 235, "node.Status.State"),
    ("NBL/ConfigurationService.cpp", 141, "add_unreachable_objects"),
    ("NBL/ConfigurationService.cpp", 1782, "GetHandlerNodeByUID"),
    ("NBL/ConfigurationService.cpp", 1804, "on_listunits_error"),
    ("NBL/SendFanoutRequest.h", 47, "void onError"),
    ("NBL/FanoutCall.h", 85, "!status.ok()"),
    ("NBL/ConfiguratorUtils.cpp", 454, 'srex = "hosts/"'),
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
            suffix = f"-{end}" if end != start else ""
            print(f"заметка:{number} {last}:{start}{suffix} | {lines[start - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    mismatches = anchors() + audit()
    print(f"\nИТОГ: расхождений {mismatches}")
