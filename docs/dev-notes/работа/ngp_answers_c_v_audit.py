#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-стенд-отказы.md (Н-В1, Н-В2).

1. Опорные утверждения: в строке есть ожидаемый текст.
2. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.
3. Структура: 2 вопроса, 8 строк матрицы RPC, 5 строк состояний, нет местholders и канцелярита.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_c_v_audit.py > docs/dev-notes/работа/ngp_answers_c_v_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-стенд-отказы.md")
ABBR = {
    "NBL": "../ngp.axxon/BL/NativeBL",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "CH": "../ngp.axxon/Primitives/CorbaHelpers/include/CorbaHelpers",
    "MMS": "../ngp.axxon/mmss",
    "OUT": "docs/dev-notes/работа",
}

ANCHORS = [
    ("NBL/ConfigurationService.cpp", 1757, "listUnits(uidList"),
    ("NBL/ConfigurationService.cpp", 1805, "AsyncListUnits"),
    ("NBL/ConfigurationService.cpp", 1971, "listUnitsByAps(aps"),
    ("NBL/ConfigurationService.cpp", 1990, "listUnitsByAps(aps"),
    ("NBL/ConfigurationService.cpp", 1922, "PrepareListUnitByAPs(ap"),
    ("NBL/ConfigurationService.cpp", 1933, "RequestedUnit(uid"),
    ("NBL/ConfigurationService.cpp", 1945, "add_not_found_objects(ap)"),
    ("NBL/ConfigurationService.cpp", 600, "RequestedUnit(unitId"),
    ("NBL/ConfigurationService.cpp", 612, "add_not_found_objects(unitId)"),
    ("NBL/UnitConfigurator.cpp", 299, "sregex srex2"),
    ("NBL/UnitConfigurator.cpp", 303, "return FullUnitId{}"),
    ("NBL/IpintConfigurator.cpp", 161, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/IpintConfigurator.cpp", 177, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/IpintConfigurator.cpp", 193, "composeUid(on)"),
    ("NBL/IpintConfigurator.cpp", 271, "add_not_found_objects(reqUnit.id)"),
    ("NBL/IpintConfigurator.cpp", 538, "add_not_found_objects(reqUnit.id)"),
    ("NBL/IpintConfiguratorHelper.cpp", 1985, 'starts_with(ap, "SourceEndpoint.video:")'),
    ("NBL/IpintConfiguratorHelper.cpp", 1991, "VIDEO_CHANNEL_UNITTYPE"),
    ("NBL/ArchiveConfigurator.cpp", 855, "FEATURE_ACCESS_ARCHIVES_SETUP"),
    ("NBL/ArchiveConfigurator.cpp", 864, "FEATURE_ACCESS_ARCHIVES_SETUP"),
    ("NBL/ArchiveConfigurator.cpp", 882, 'ReplaceAccessPoint("")'),
    ("NBL/ArchiveConfigurator.cpp", 892, "add_not_found_objects(reqUnit.id)"),
    ("NBL/ArchiveConfigurator.cpp", 943, "add_not_found_objects(reqUnit.id)"),
    ("CH/ObjectName.h", 724, "res.m_data.AccessPoint = value"),
    ("internal/ngp/units.go", 118, "for _, uid := range attemptNotFound"),
    ("internal/ngp/units.go", 136, "if !loaded[uid] && !notFoundSet[uid]"),
    ("NBL/ArchiveSupport.cpp", 1088, "volume->GetState(stat.out())"),
    ("NBL/ArchiveSupport.cpp", 1089, "fillVolumeState(state"),
    ("NBL/ArchiveSupport.cpp", 104, "Volume::EVolOpening"),
    ("NBL/ArchiveSupport.cpp", 108, "Volume::EVolUnmounted"),
    ("NBL/ArchiveSupport.cpp", 112, "Volume::EVolError"),
    ("NBL/ArchiveSupport.cpp", 114, "Volume::EVolFileError"),
    ("NBL/ArchiveSupport.cpp", 116, "Volume::EVolInMaintenance"),
    ("MMS/MMServer/StorageVolume.cpp", 144, "GetVolumeState(nHandle"),
    ("MMS/MMServer/StorageVolume.cpp", 170, "VS_Error"),
    ("MMS/MMServer/StorageVolume.cpp", 171, "VS_FileError"),
    ("MMS/MMServer/StorageVolume.cpp", 174, "VS_Opening"),
    ("MMS/MMServer/StorageVolume.cpp", 175, "VS_Unmounted"),
    ("MMS/MMServer/StorageVolume.cpp", 176, "VS_Maintenance"),
    ("P/archive/ArchiveSupport.proto", 349, "Opening is in progress"),
    ("P/archive/ArchiveSupport.proto", 355, "open but not mounted"),
    ("P/archive/ArchiveSupport.proto", 361, "volume structure"),
    ("P/archive/ArchiveSupport.proto", 362, "after formatting or restore"),
    ("P/archive/ArchiveSupport.proto", 365, "error occurred during opening"),
    ("P/archive/ArchiveSupport.proto", 369, "Restore is in progress"),
    ("MMS/VideoFileSystem/newFS.cpp", 2137, "VS_Unmounted"),
    ("MMS/VideoFileSystem/newFS.cpp", 2154, "VS_Formatting"),
    ("MMS/VideoFileSystem/newFS.cpp", 2164, "VS_Unmounted"),
    ("MMS/VideoFileSystem/newFS.cpp", 2191, "VS_Opening"),
    ("MMS/VideoFileSystem/newFS.cpp", 2248, "VS_Opening"),
    ("MMS/VideoFileSystem/newFS.cpp", 2295, "VS_FileError"),
    ("MMS/VideoFileSystem/newFS.cpp", 2296, "stats.hasFileErrors"),
    ("MMS/VideoFileSystem/newFS.cpp", 2303, "VS_Maintenance"),
    ("MMS/VideoFileSystem/newFS.cpp", 2312, "VS_Mounted"),
    ("MMS/VideoFileSystem/newFS.cpp", 2322, "VS_Unmounted"),
    ("MMS/VideoFileSystem/AsyncVolume.cpp", 569, "theStatistics.hasFileErrors = true"),
    ("MMS/VideoFileSystem/AsyncVolume.cpp", 872, 'GetStatus() == "ERROR: Volume is empty"'),
    ("MMS/VideoFileSystem/AsyncVolume.cpp", 875, "pVolume->Format"),
    ("MMS/VideoFileSystem/ObjectStorageVolumeAdaptor.cpp", 145, "VS_Opening"),
    ("MMS/VideoFileSystem/ObjectStorageVolumeAdaptor.cpp", 304, "VS_Opening"),
    ("MMS/VideoFileSystem/ObjectStorageVolumeAdaptor.cpp", 322, "VS_Unmounted"),
    ("MMS/VideoFileSystem/ObjectStorageVolumeAdaptor.cpp", 332, "errorCodeToVolumeState"),
    ("MMS/VideoFileSystem/ObjectStorageVolumeAdaptor.cpp", 376, "VS_Opening"),
    ("MMS/VideoFileSystem/ObjectStorageVolumeAdaptor.cpp", 404, "VS_Mounted"),
    ("MMS/VideoFileSystem/ObjectStorageVolumeAdaptor.cpp", 440, "VS_Unmounted"),
    ("MMS/VideoFileSystem/ObjectStorageVolumeAdaptor.cpp", 755, "VS_Error"),
    ("MMS/VideoFileSystem/ObjectStorageVolumeAdaptor.cpp", 806, "VS_Maintenance"),
    ("MMS/VideoFileSystem/ObjectStorageVolumeAdaptor.cpp", 810, "VS_Mounted"),
    ("MMS/VideoFileSystem/ObjectStorageVolumeAdaptor.cpp", 813, "VS_Error"),
    ("MMS/VideoFileSystem/ObjectStorageVolumeAdaptor.cpp", 1022, "return VFS::VS_Error"),
    ("MMS/VideoFileSystem/ObjectStorageFS.cpp", 763, "FormatVolume for ObjectStorage is not allowed"),
    ("MMS/VideoFileSystem/ObjectStorageFS.cpp", 808, "newState == VFS::VS_Mounted"),
    ("MMS/VideoFileSystem/ObjectStorageFS.cpp", 818, "RemoveWriter(volumeIndex)"),
    ("MMS/VideoFileSystem/ObjectStorageFS.cpp", 820, "RemoveVolume(volumeIndex)"),
    ("MMS/VideoFileSystem/VFS.h", 390, "VS_Mounted == state || VS_Maintenance == state"),
    ("MMS/MMServer/Storage.cpp", 449, "if (autoMount)"),
    ("MMS/MMServer/Storage.cpp", 450, "m_volumesToRemount.insert(nHandle)"),
    ("MMS/MMServer/Storage.cpp", 529, "Automount = autoMount"),
    ("MMS/MMServer/Storage.cpp", 531, "m_volumesToRemount.insert(iter->first)"),
    ("MMS/MMServer/Storage.cpp", 533, "m_volumesToRemount.erase(iter->first)"),
    ("MMS/MMServer/Storage.cpp", 1035, "VS_Unmounted"),
    ("MMS/MMServer/Storage.cpp", 1038, "AcquireLeases(nHandle)"),
    ("MMS/MMServer/Storage.cpp", 1040, "MountVolume(nHandle)"),
    ("MMS/MMServer/Storage.cpp", 1092, "m_licenseChecker->Acquire"),
    ("MMS/MMServer/Storage.cpp", 1125, "return false"),
    ("MMS/MMServer/Storage.cpp", 1194, "IsVolumeMounted"),
    ("MMS/MMServer/Storage.cpp", 1201, "Format for ObjectStorage is not supported"),
    ("MMS/MMServer/Storage.cpp", 1204, "FormatVolume(nHandle"),
    ("MMS/MMServer/Storage.cpp", 168, "ReopenTime"),
    ("MMS/MMServer/Storage.cpp", 171, "ReopenVolume(volume)"),
    ("NBL/ArchiveConfigurator.cpp", 1958, "volume.bAutoMount"),
    ("NBL/ArchiveConfigurator.cpp", 1982, "volume.autoMount"),
    ("NBL/ArchiveConfigurator.cpp", 3397, "STARTUP_TYPE_DISABLED"),
    ("NBL/ArchiveSupport.cpp", 1059, "INVALID_ARGUMENT"),
    ("NBL/ArchiveSupport.cpp", 1060, "Can't resolve reference"),
    ("NBL/ArchiveSupport.cpp", 1151, "resp.mutable_results()->Reserve"),
    ("NBL/ArchiveSupport.cpp", 1173, "(*it)->Format"),
    ("OUT/stand_lic_volumes.out.txt", 65, "FormatVolumes object"),
    ("OUT/stand_lic_volumes.out.txt", 66, "=MOUNTED"),
    ("NBL/ArchiveVolumeService.cpp", 84, "not implemented"),
    ("NBL/ArchiveVolumeService.cpp", 88, "NOT_A_VOLUME"),
    ("internal/httpapi/units.go", 186, 'case "FORMATTING"'),
    ("internal/httpapi/units.go", 191, "strings.ToLower(state.State)"),
    ("../consolem/api/profiles/vms.volume.md", 33, "`ready`, `format`, `open`, `off`, `maint`, `broken`, `unfmt`, `error`"),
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
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}" + ("" if ok else f"  | есть: {got.strip()[:90]}"))
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def audit_refs(lines):
    print("== Ссылки заметки ==")
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|txt|idl))?:(\d+)(?:-(\d+))?`")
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
            if not os.path.isfile(os.path.join(ROOT, last)):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            source = read(last)
            if end > len(source) or start > end:
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{start}-{end} (строк {len(source)})")
                continue
            print(f"заметка:{number} {last}:{start}{'-' + str(end) if end != start else ''} | {source[start - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}\n")
    return bad, total


def audit_structure(lines):
    print("== Структура и язык ==")
    text = "\n".join(lines)
    matrix = text.split("### 1.1. Матрица четырёх RPC", 1)[1].split("### 1.2.", 1)[0]
    states = text.split("### 2.2. Таблица состояний", 1)[1].split("Для полноты:", 1)[0]
    matrix_rows = len(re.findall(r"^\| `(?:ListUnits|ListUnitsStream|ListUnitsByAccessPoints|ListUnitsByAccessPointsStream)`", matrix, re.M))
    state_rows = len(re.findall(r"^\| `(?:OPENING|UNMOUNTED|ERROR_STATE|FILE_ERROR_STATE|IN_MAINTENANCE)`", states, re.M))
    questions = len(re.findall(r"^## [12]\. Н-В[12]\.", text, re.M))
    checks = [
        (questions == 2, f"вопросов: {questions}, ожидалось 2"),
        (matrix_rows == 8, f"строк матрицы RPC: {matrix_rows}, ожидалось 8"),
        (state_rows == 5, f"строк состояний: {state_rows}, ожидалось 5"),
        ("будут добавлены после прогона" not in text, "нет placeholder итога самопроверки"),
    ]
    forbidden = ["осуществляется", "в целях", "данный", "настоящий", "в рамках", "функционал", "оптимизация"]
    for word in forbidden:
        checks.append((word not in text.lower(), f"нет слова «{word}»"))
    bad = 0
    for ok, description in checks:
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {description}")
    print(f"Структурных расхождений: {bad}\n")
    return bad


if __name__ == "__main__":
    note_lines = read(os.path.relpath(NOTE, ROOT))
    ref_errors, ref_total = audit_refs(note_lines)
    errors = anchors() + ref_errors + audit_structure(note_lines)
    print(f"ИТОГ: опор {len(ANCHORS)}, ссылок-диапазонов {ref_total}, расхождений {errors}")
