#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-большой-домен.md (Н-39).

1. Опорные утверждения: в строке есть ожидаемый текст.
2. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.
3. В заметке есть ответы на четыре подвопроса и строки пяти RPC.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_big_audit.py > docs/dev-notes/работа/ngp_answers_big_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-большой-домен.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "GH": "../ngp.axxon/Primitives/GrpcHelpers/src",
    "RC": "../ngp.axxon/Vendor/RuntimeConfig/src",
    "HP": "../ngp.axxon/mmss/HttpPlugin",
}

ANCHORS = [
    ("RC/Envar.cpp", 1047, "NGP_GRPC_MAX_RECEIVE_MESSAGE_LENGTH"),
    ("RC/Envar.cpp", 1048, "NGP_GRPC_MAX_SEND_MESSAGE_LENGTH"),
    ("RC/Envar.cpp", 1065, "4 * 1024 * 1024"),
    ("RC/Envar.cpp", 1073, "-1"),
    ("GH/GrpcServer.cpp", 117, "GRPC_ARG_MAX_RECEIVE_MESSAGE_LENGTH"),
    ("GH/GrpcServer.cpp", 118, "GRPC_ARG_MAX_SEND_MESSAGE_LENGTH"),
    ("GH/GrpcServer.cpp", 293, "new CGrpcServer"),
    ("GH/ConnectionManager.cpp", 66, "SetMaxReceiveMessageSize"),
    ("GH/ConnectionManager.cpp", 67, "SetMaxSendMessageSize"),
    ("NBL/Module.cpp", 216, "CreateGrpcServer"),
    ("NBL/Module.cpp", 337, "NativeBLPort"),
    ("NBL/Module.cpp", 352, "m_grpcServer->Start"),
    ("RC/Envar.cpp", 580, "NGP_NATIVE_BL_PORT"),
    ("NBL/HttpServerConfigurator.cpp", 102, "struct HttpServer"),
    ("NBL/HttpServerConfigurator.cpp", 158, "resp.add_units"),
    ("HP/GrpcHelpers.cpp", 32, "CreateGrpcClientBase"),
    ("HP/GrpcHelpers.cpp", 72, "GetLocalBL"),
    ("HP/Service.cpp", 208, "//m_grpcwebproxyManager"),
    ("HP/Service.cpp", 392, "//m_grpcwebproxyManager->Start"),
    ("NBL/ConfigurationService.cpp", 536, "SendFanoutRequest"),
    ("NBL/ConfigurationService.cpp", 543, "AsyncListUnits"),
    ("NBL/ConfigurationService.cpp", 548, "for (const auto& nodeResp"),
    ("P/config/ConfigurationService.proto", 137, "Add paging"),
    ("P/config/ConfigurationService.proto", 139, "repeated string unit_uids"),
    ("P/config/ConfigurationService.proto", 157, "int32 portion_size"),
    ("P/config/ConfigurationService.proto", 184, "int32 portion_size"),
    ("NBL/ConfigurationService.cpp", 100, "DEFAULT_PORTION_SIZE = 100"),
    ("NBL/ConfigurationService.cpp", 1756, "req.unit_uids().begin()"),
    ("NBL/ConfigurationService.cpp", 1757, "listUnits(uidList"),
    ("NBL/ConfigurationService.cpp", 584, "for (const std::string& unitId"),
    ("NBL/ConfigurationService.cpp", 600, "unitConfigurator->ListUnit"),
    ("NBL/ConfigurationService.cpp", 1764, "DEFAULT_PORTION_SIZE"),
    ("NBL/ConfigurationService.cpp", 1772, "currentPosition + portionSize"),
    ("NBL/ConfigurationService.cpp", 1773, "unordered_set<std::string> uidList"),
    ("NBL/ConfigurationService.cpp", 1805, "AsyncListUnits"),
    ("NBL/ConfigurationService.cpp", 1807, "SplitToChunks"),
    ("NBL/ConfigurationService.cpp", 1811, "set_more_data"),
    ("NBL/ConfigurationService.cpp", 80, "message.units_size()"),
    ("NBL/ConfigurationService.cpp", 88, "message.mutable_units()"),
    ("NBL/Chunker.h", 21, "MAX_BYTES_SIZE = 4 * 1024 * 1024"),
    ("NBL/Chunker.h", 25, "ItemsSize(message) < 2"),
    ("NBL/Chunker.h", 38, "item.ByteSizeLong()"),
    ("NBL/Chunker.h", 39, "byteSize > MAX_BYTES_SIZE"),
    ("NBL/Chunker.h", 41, "std::max(1, i)"),
    ("NBL/Chunker.h", 50, "ExtractSubrange"),
    ("NBL/Chunker.h", 64, "chunks.emplace"),
    ("NBL/test/TestChunker.cpp", 124, "SplitToChunks"),
    ("NBL/test/TestChunker.cpp", 133, "chunk.items_size()"),
    ("NBL/test/TestChunker.cpp", 146, "ITEMS_COUNT"),
    ("P/config/ConfigurationService.proto", 130, "VM_WITH_SUB_UNITS = 0x004"),
    ("NBL/UnitConfigurator.cpp", 45, "WithSubunits"),
    ("NBL/UnitConfigurator.cpp", 47, "displayMode == 0"),
    ("NBL/UnitConfigurator.cpp", 50, "VM_WITH_SUB_UNITS"),
    ("NBL/NodesConfigurator.cpp", 151, "reqUnit.WithSubunits()"),
    ("NBL/NodesConfigurator.cpp", 159, "configNames"),
    ("NBL/NodesConfigurator.cpp", 166, "AddStrippedDeviceUnit"),
    ("P/config/ConfigurationService.proto", 78, "bool stripped"),
    ("P/config/ConfigurationService.proto", 477, "rpc ListSimilarUnits"),
    ("NBL/ConfigurationService.cpp", 1970, "req.access_points().begin()"),
    ("NBL/ConfigurationService.cpp", 1971, "listUnitsByAps"),
    ("NBL/ConfigurationService.cpp", 1839, "GetHandlerNodeByUID(ap"),
    ("NBL/ConfigurationService.cpp", 1868, "AsyncListUnitsByAccessPoints"),
    ("NBL/ConfigurationService.cpp", 1875, "nodeResp->units()"),
    ("NBL/ConfigurationService.cpp", 1933, "unitConfigurator->ListUnit"),
    ("NBL/ConfigurationService.cpp", 1978, "DEFAULT_PORTION_SIZE"),
    ("NBL/ConfigurationService.cpp", 1986, "currentPosition + portionSize"),
    ("NBL/ConfigurationService.cpp", 1990, "listUnitsByAps"),
    ("NBL/ConfigurationService.cpp", 1991, "SplitToChunks"),
    ("NBL/ConfigurationService.cpp", 1995, "set_more_data"),
    ("P/config/ConfigurationService.proto", 150, "repeated string access_points"),
    ("P/config/ConfigurationService.proto", 183, "repeated string access_points"),
    ("internal/index/load.go", 65, "src.ListUnits(ctx, nodeUIDs, 5)"),
    ("internal/index/load.go", 165, "src.ListCameras(ctx, 1000)"),
    ("internal/index/load.go", 225, "append(accessPoints, camera.AccessPoint)"),
    ("internal/index/load.go", 236, "src.ListUnitsByAccessPoints"),
    ("NBL/DomainService.cpp", 173, "PerformBroadcastSearch"),
    ("NBL/BroadcastSearch.h", 195, "DEFAULT_PAGE_SIZE = 1000"),
    ("NBL/BroadcastSearch.h", 196, "set_page_size"),
    ("NBL/NodeService.cpp", 937, "fillCamera(camera, resp.add_items()"),
    ("NBL/NodeService.cpp", 940, "resp.items_size() == pageSize"),
    ("NBL/BroadcastSearch.h", 136, "set_next_page"),
    ("NBL/BroadcastSearch.h", 137, "m_rwriter->write(res)"),
    ("NBL/BroadcastSearch.h", 149, "std::make_shared<TResponsePacket>()"),
    ("NBL/ResponseWriter.h", 47, "m_results.push_back(packet)"),
    ("NBL/ResponseWriter.h", 81, "AsyncWrite"),
    ("P/domain/Domain.proto", 631, "repeated Camera items"),
    ("P/domain/Domain.proto", 633, "repeated SearchMetaData search_meta_data"),
    ("P/domain/Domain.proto", 634, "repeated IpDevice ip_devices"),
    ("P/domain/Domain.proto", 318, "message Camera"),
    ("P/domain/Domain.proto", 347, "repeated VideoStreaming video_streams"),
    ("P/domain/Domain.proto", 357, "repeated Detector detectors"),
    ("P/domain/Domain.proto", 380, "repeated CameraPrivacyMask privacy_mask"),
    ("NBL/NodeService.cpp", 2145, "VIEW_MODE_FULL"),
    ("NBL/NodeService.cpp", 2150, "addChilds"),
    ("P/domain/Domain.proto", 17, "string stream_acess_point"),
    ("P/domain/Domain.proto", 265, "repeated SceneDescription scene_descriptions"),
    ("P/domain/Domain.proto", 266, "repeated DetectorEventInfo events"),
    ("P/domain/Domain.proto", 286, "VisualElements visual_elements"),
    ("P/domain/VisualElements.proto", 38, "repeated Property properties"),
    ("P/domain/VisualElements.proto", 46, "repeated VisualElement visual_elements"),
    ("P/domain/OverlayText.proto", 22, "repeated OverlayText texts"),
]

REQUIRED_TEXT = [
    "## 1. Н-39.1.",
    "## 2. Н-39.2.",
    "## 3. Н-39.3.",
    "## 4. Н-39.4.",
    "## 5. Сводная таблица RPC",
    "## 6. Что значит для бакенда и поддельного NGP",
    "| `ListUnits` |",
    "| `ListUnitsStream` |",
    "| `ListUnitsByAccessPoints` |",
    "| `ListUnitsByAccessPointsStream` |",
    "| `ListCameras` |",
    "П-БД-1",
    "П-БД-2",
    "П-БД-3",
    "П-БД-4",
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


def structure():
    print("== Структура заметки ==")
    text = open(NOTE, encoding="utf-8").read()
    bad = 0
    for expected in REQUIRED_TEXT:
        ok = expected in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {expected}")
    print(f"Обязательных фрагментов: {len(REQUIRED_TEXT)}, расхождений: {bad}\n")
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
            print(f"заметка:{number} {last}:{start}{'-' + str(end) if end != start else ''} | {lines[start - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    failures = anchors() + structure() + audit()
    print(f"\nИТОГ: расхождений {failures}")
