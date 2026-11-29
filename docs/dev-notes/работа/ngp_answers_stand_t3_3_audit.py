#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-стенд-т3-3.md (Н-Т4…Н-Т6).

Проверяет опорные строки, все ссылки заметки, обязательные ответы и язык.
Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_stand_t3_3_audit.py > docs/dev-notes/работа/ngp_answers_stand_t3_3_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-стенд-т3-3.md")
ABBR = {
    "NBL": "../ngp.axxon/BL/NativeBL",
    "MMS": "../ngp.axxon/mmss/MMServer",
    "VFS": "../ngp.axxon/mmss/VideoFileSystem",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "T3": "docs/dev-notes/работа/stand_t3_format.out.txt",
}

ANCHORS = [
    ("VFS/newFS.cpp", 2139, "VS_Error"),
    ("VFS/newFS.cpp", 2149, "VS_Error"),
    ("VFS/newFS.cpp", 2261, "VS_Error"),
    ("VFS/newFS.cpp", 2271, "VS_Error"),
    ("VFS/newFS.cpp", 2301, "VS_Error"),
    ("VFS/newFS.cpp", 2310, "VS_Error"),
    ("VFS/newFS.cpp", 2294, "stats.nVersion==0 && stats.blocksCount==0"),
    ("VFS/newFS.cpp", 2295, "VS_FileError"),
    ("VFS/newFS.cpp", 2296, "stats.hasFileErrors"),
    ("VFS/newFS.cpp", 2297, "VS_FileError"),
    ("VFS/Volume.cpp", 764, "VFS_VERSION"),
    ("VFS/Volume.cpp", 786, "nBlocksCount"),
    ("VFS/AsyncVolume.cpp", 871, "pVolume->Load"),
    ("VFS/AsyncVolume.cpp", 879, "TakeStats"),
    ("VFS/AsyncVolume.cpp", 889, "bValid = false"),
    ("VFS/AsyncVolume.cpp", 910, "ptFormatTime"),
    ("VFS/AsyncVolume.cpp", 911, "blockSize"),
    ("VFS/AsyncVolume.cpp", 912, "blocksCount = 0"),
    ("VFS/AsyncVolume.cpp", 916, "pVolume->Format"),
    ("NBL/ArchiveConfigurator.cpp", 1333, "PROP_FORMAT"),
    ("NBL/ArchiveConfigurator.cpp", 1335, "PROP_READ_ONLY"),
    ("NBL/ArchiveConfigurator.cpp", 1336, "bAutoMount = true"),
    ("NBL/ArchiveConfigurator.cpp", 351, "OpenVolume"),
    ("NBL/ArchiveConfigurator.cpp", 354, "pVolume->Format"),
    ("NBL/ArchiveConfigurator.cpp", 1435, "needFormat"),
    ("NBL/ArchiveConfigurator.cpp", 1438, "FormatVolume"),
    ("VFS/Volume.cpp", 2423, "OpenFile"),
    ("VFS/Volume.cpp", 2439, "IsWritable"),
    ("VFS/Volume.cpp", 2441, "Volume is read-only!"),
    ("MMS/StorageVolume.cpp", 53, "storage->Format"),
    ("MMS/StorageVolume.cpp", 54, "Storage::Volume (handle = "),
    ("VFS/AsyncVolume.cpp", 1576, "WaitResult"),
    ("VFS/AsyncVolume.cpp", 1577, "return bValid"),
    ("VFS/../vfs_format/src/main.cpp", 82, "modify-corrupted-flag"),
    ("VFS/../vfs_format/src/main.cpp", 408, "ModifyCorruptedFlagOffline"),
    ("P/archive/ArchiveSupport.proto", 657, "GetVolumesState"),
    ("P/archive/ArchiveSupport.proto", 663, "FormatVolumes"),
    ("MMS/Storage.cpp", 164, "VS_Error"),
    ("MMS/Storage.cpp", 168, "seconds(30)"),
    ("MMS/Storage.cpp", 171, "ReopenVolume"),
    ("VFS/Volume.cpp", 2842, "VOLUME_CORRUPTED_FLAG_ID"),
    ("VFS/Volume.cpp", 2850, "Volume has corrupted flag."),
    ("VFS/Volume.cpp", 2942, "Volume marked as corrupted."),
    ("VFS/AsyncVolume.cpp", 1323, "bValid(false)"),
    ("VFS/AsyncVolume.cpp", 1330, "TakeStats(theStatistics)"),
    ("VFS/Volume.cpp", 4336, "ReadIndexDataAndValidateIndexChecksum"),
    ("VFS/Volume.cpp", 4362, "memcmp"),
    ("../ngp.axxon/Vendor/RuntimeConfig/src/Envar.cpp", 1005, "NgpArchiveUseFastIndexRecovery"),
    ("VFS/Volume.cpp", 4482, "ReadIndexPart"),
    ("VFS/Volume.cpp", 4484, "fastIndexRecoveryEnabled"),
    ("VFS/Volume.cpp", 4489, "scheduling fast index recovery"),
    ("VFS/Volume.cpp", 4390, "Index CRC failed!"),
    ("VFS/Volume.cpp", 2961, "Can't find valid index"),
    ("VFS/AsyncVolume.cpp", 806, "TakeStats"),
    ("VFS/AsyncVolume.cpp", 815, "bValid = false"),
    ("VFS/Volume.cpp", 753, "!pFile || !pFile->IsValid()"),
    ("VFS/Volume.cpp", 756, "File open error!"),
    ("VFS/Volume.cpp", 757, "nVersion = 0"),
    ("VFS/Volume.cpp", 758, "blocksCount = 0"),
    ("VFS/VolumeImpl.h", 143, "nVersion"),
    ("VFS/VolumeImpl.h", 144, "nCheckSum"),
    ("VFS/VolumeImpl.h", 161, "reserved[RESERVED_SPACE]"),
    ("VFS/VolumeImpl.h", 163, "uint32_t flags"),
    ("VFS/VolumeImpl.h", 169, "VOLUME_CORRUPTED_FLAG_ID = 2"),
    ("VFS/VolumeHelper.h", 67, "result = array[0]"),
    ("VFS/VolumeHelper.h", 69, "result ^= array[i]"),
    ("VFS/VolumeHelper.h", 76, "nCheckSum = 0"),
    ("VFS/VolumeHelper.h", 100, "CalculateChecksum"),
    ("VFS/Volume.cpp", 2824, "FillChecksum"),
    ("VFS/Volume.cpp", 636, "if (!pFile)"),
    ("VFS/Volume.cpp", 2927, "OpenFile(true)"),
    ("T3", 110, "Permission denied"),
    ("VFS/Volume.cpp", 4330, "Can't estimate block size"),
    ("VFS/Volume.cpp", 4331, "nBlockSize = 0"),
    ("VFS/Volume.cpp", 4332, "nBlocksCount = 0"),
    ("VFS/AsyncVolume.cpp", 569, "hasFileErrors = true"),
    ("T3", 116, "Can't estimate block size"),
    ("VFS/Volume.cpp", 4292, "nFileSize/MB"),
    ("VFS/Volume.cpp", 4319, "nBlockSize = ph->nBlockSize"),
    ("VFS/Volume.cpp", 4320, "nFileSize/nBlockSize"),
    ("T3", 111, "blocks count = 64"),
    ("VFS/Volume.cpp", 4394, "m_descriptors.size() - 1"),
    ("T3", 40, "cap=268435456"),
    ("MMS/Storage.cpp", 100, "CheckVolumeHealths"),
    ("MMS/Storage.cpp", 115, "Mount(v)"),
    ("MMS/Storage.cpp", 1035, "VS_Unmounted"),
    ("MMS/Storage.cpp", 1038, "AcquireLeases"),
    ("MMS/Storage.cpp", 1040, "MountVolume"),
    ("VFS/newFS.cpp", 2322, "VS_Unmounted"),
    ("VFS/newFS.cpp", 2325, "VS_Mounted"),
    ("MMS/Storage.cpp", 449, "autoMount"),
    ("MMS/Storage.cpp", 450, "m_volumesToRemount.insert"),
    ("MMS/Storage.cpp", 174, "info.Automount"),
    ("MMS/Storage.cpp", 177, "m_volumesToRemount.insert"),
    ("MMS/Storage.cpp", 185, "m_volumesToRemount.erase"),
    ("NBL/ArchiveConfigurator.cpp", 2825, "PROP_READ_ONLY"),
    ("P/license/LicenseService.proto", 201, "acquired"),
    ("P/license/LicenseService.proto", 202, "total"),
    ("NBL/LicenseService.cpp", 420, "GetAcquiredLeasesInfo"),
    ("NBL/LicenseService.cpp", 429, "GetConstraints"),
    ("MMS/Storage.cpp", 1075, "blockSize/1024/1024*stats.blocksCount+512"),
    ("MMS/Storage.cpp", 1084, "MultimediaStorage_Space"),
    ("MMS/Storage.cpp", 1092, "Acquire"),
    ("MMS/Storage.cpp", 1114, "Can't acquire the lease for a storage volume."),
    ("NBL/ArchiveSupport.cpp", 1056, "ResolveServant<MMSS::Storage>"),
    ("NBL/ArchiveSupport.cpp", 1059, "INVALID_ARGUMENT"),
    ("T3", 35, "InvalidArgument"),
    ("VFS/AsyncVolume.cpp", 872, "Volume is empty"),
    ("VFS/AsyncVolume.cpp", 875, "pVolume->Format"),
    ("VFS/Volume.cpp", 633, "RDONLY"),
    ("VFS/Volume.cpp", 2446, "IsLocked()"),
    ("NBL/ArchiveSupport.cpp", 1162, "FileName()"),
    ("NBL/ArchiveSupport.cpp", 1173, "Format(DEFAULT_BLOCK_SIZE_IN_MEGABYTES"),
    ("NBL/ArchiveSupport.cpp", 1177, "EStatusCode_FAILED"),
    ("P/archive/ArchiveSupport.proto", 435, "DONE = 0"),
    ("VFS/VFS.h", 390, "VS_Mounted == state || VS_Maintenance == state"),
    ("MMS/Storage.cpp", 1194, "bMount"),
    ("MMS/Storage.cpp", 1204, "FormatVolume"),
    ("MMS/Storage.cpp", 1206, "if (bMount)"),
    ("MMS/Storage.cpp", 1209, "m_volumesToRemount.insert"),
    ("VFS/newFS.cpp", 2283, "DoUnmount"),
    ("VFS/newFS.cpp", 2284, "BeginFormat"),
    ("VFS/AsyncVolume.cpp", 677, "if (bStop)"),
    ("VFS/AsyncVolume.cpp", 678, "return 0"),
    ("VFS/AsyncVolume.cpp", 1564, "CFormatCommand"),
    ("VFS/Volume.cpp", 2472, "Format: volume size="),
    ("VFS/Volume.cpp", 2529, "formatted successfully"),
    ("internal/opstep/action.go", 89, "FormatVolumes"),
    ("internal/opstep/action.go", 99, "volumePollInterval"),
    ("internal/opstep/action.go", 107, "MOUNTED"),
    ("internal/opstep/action.go", 109, "ERROR_STATE"),
    ("internal/opstep/action.go", 117, "ctx.Done()"),
    ("internal/opstep/action.go", 119, "unknownResult"),
    ("internal/oprun/runner.go", 347, "r.options().Call"),
    ("internal/oprun/runner.go", 351, "context.WithDeadline"),
    ("internal/oprun/runner.go", 83, "8 * time.Second"),
    ("internal/oprun/runner.go", 89, "120 * time.Second"),
    ("internal/opstep/action.go", 135, "now.Before(waitUntil)"),
    ("internal/opstep/action.go", 143, "unknownOutcome"),
    ("T3", 49, "UNMOUNTED"),
    ("T3", 50, "MOUNTED"),
    ("proto/ngp/PIN", 1, "commit=64aaee1c65"),
]

REQUIRED_TEXT = [
    "**Н-Т4 — частично.**",
    "**Н-Т5 — да.**",
    "**Н-Т6 — да.**",
    "создать block-том с `readonly=true`",
    "`Volume is read-only!` без `Format:`",
    "Неудачное форматирование после успешного открытия",
    "Неудачное открытие после ранее успешной статистики",
    "Неудачное открытие на индексе",
    "Невалидная статистика в `MOUNTED` или `IN_MAINTENANCE`",
    "Новый `CAsyncVolume` заранее вызывает `TakeStats`",
    "прежнее число 128",
    "отказ аренды лицензии",
    "У block-тома нельзя задать `autoMount=false` через NativeBL",
    "Выключенное хранилище отвечает `InvalidArgument`",
    "`readonly` и занятость файла не удерживают `UNMOUNTED`",
    "После успешной разметки без автомонтажа том остаётся `UNMOUNTED`",
    "Бакенд в `ERROR_STATE` завершает шаг сразу",
    "в устойчивом `UNMOUNTED` опрашивает том до срока вызова",
    "## 5. Открытые вопросы\n\nНет.",
]

FORBIDDEN_WORDS = [
    "осуществляется",
    "в целях",
    "данный",
    "настоящий",
    "в рамках",
    "функционал",
    "оптимизация",
]


def expand(path):
    for key in sorted(ABBR, key=len, reverse=True):
        if path == key or path.startswith(key + "/"):
            return ABBR[key] + path[len(key):]
    return path


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as src:
        return src.read().splitlines()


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


def audit_links():
    print("== Ссылки заметки ==")
    text = open(NOTE, encoding="utf-8").read().splitlines()
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|txt|PIN)|T3)?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for no, line in enumerate(text, 1):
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
                print(f"[нет файла] заметка:{no} {last}")
                continue
            lines = read(last)
            if start < 1 or end > len(lines) or start > end:
                bad += 1
                print(f"[вне файла] заметка:{no} {last}:{start}-{end} (строк {len(lines)})")
                continue
            print(f"заметка:{no} {last}:{start}{'-' + str(end) if end != start else ''} | {lines[start - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad, total


def required():
    print("\n== Обязательные элементы ==")
    text = open(NOTE, encoding="utf-8").read()
    bad = 0
    for item in REQUIRED_TEXT:
        ok = item in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {item}")
    print(f"Обязательных элементов: {len(REQUIRED_TEXT)}, расхождений: {bad}")
    return bad


def language():
    print("\n== Язык ==")
    text = open(NOTE, encoding="utf-8").read().lower()
    bad = 0
    for word in FORBIDDEN_WORDS:
        found = word in text
        bad += found
        print(f"[{'НЕТ' if found else 'ok'}] {word}")
    print(f"Запрещённых слов: {bad}")
    return bad


def counters():
    print("\n== Количества ==")
    source = "\n".join(read(expand("VFS/newFS.cpp")))
    assignments = len(re.findall(r"theLastState\s*=\s*VideoFileSystem::VS_Error\s*;", source))
    note = open(NOTE, encoding="utf-8").read()
    questions = len(re.findall(r"^## [123]\. Н-Т[456]\.", note, re.M))
    bad = (assignments != 6) + (questions != 3)
    print(f"Присваиваний VS_Error в newFS.cpp: {assignments}, ожидалось 6")
    print(f"Разделов вопросов: {questions}, ожидалось 3")
    return bad


if __name__ == "__main__":
    anchor_bad = anchors()
    link_bad, link_total = audit_links()
    required_bad = required()
    language_bad = language()
    counter_bad = counters()
    total_bad = anchor_bad + link_bad + required_bad + language_bad + counter_bad
    print(f"\nИТОГ: опор {len(ANCHORS)}, ссылок-диапазонов {link_total}, обязательных элементов {len(REQUIRED_TEXT)}, запрещённых слов {language_bad}, расхождений {total_bad}")
