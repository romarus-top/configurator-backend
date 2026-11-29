#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-стенд-т3.md (Н-Т1…Н-Т3).

1. Опорные утверждения: в указанной строке есть ожидаемый текст.
2. Все ссылки `путь:строка` заметки: файл есть, диапазон находится в файле.
3. Проверяются обязательные выводы по двум томам, отложенному запуску и RPC.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_stand_t3_audit.py > docs/dev-notes/работа/ngp_answers_stand_t3_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-стенд-т3.md")
ABBR = {
    "NBL": "../ngp.axxon/BL/NativeBL",
    "MMS": "../ngp.axxon/mmss/MMServer",
    "VFS": "../ngp.axxon/mmss/VideoFileSystem",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "T3": "docs/dev-notes/работа/stand_t3_format.out.txt",
}

ANCHORS = [
    ("NBL/ArchiveSupport.cpp", 1173, "(*it)->Format(DEFAULT_BLOCK_SIZE_IN_MEGABYTES, false)"),
    ("NBL/ArchiveSupport.cpp", 1177, "EStatusCode_FAILED"),
    ("P/archive/ArchiveSupport.proto", 435, "DONE = 0"),
    ("P/archive/ArchiveSupport.proto", 442, "string volume_id"),
    ("P/archive/ArchiveSupport.proto", 443, "EStatusCode status_code"),
    ("MMS/StorageVolume.cpp", 53, "storage->Format"),
    ("MMS/StorageVolume.cpp", 54, "Storage::Volume (handle = "),
    ("MMS/Storage.cpp", 1204, "fs->FormatVolume"),
    ("VFS/newFS.cpp", 2283, "DoUnmount()"),
    ("VFS/newFS.cpp", 2284, "BeginFormat"),
    ("VFS/newFS.cpp", 2493, "volume->Format"),
    ("VFS/AsyncVolume.cpp", 1556, "m_isFormatPending = true"),
    ("VFS/AsyncVolume.cpp", 1564, "MakeCommand<CFormatCommand>"),
    ("VFS/AsyncVolume.cpp", 677, "if (bStop)"),
    ("VFS/AsyncVolume.cpp", 678, "return 0"),
    ("VFS/AsyncVolume.cpp", 506, "pCommand->Execute"),
    ("VFS/AsyncVolume.cpp", 507, "err = false"),
    ("VFS/AsyncVolume.cpp", 540, "theResults.insert"),
    ("VFS/AsyncVolume.cpp", 916, "pVolume->Format"),
    ("VFS/AsyncVolume.cpp", 917, "return"),
    ("VFS/Volume.cpp", 2423, "if(!OpenFile())"),
    ("VFS/Volume.cpp", 2424, "return false"),
    ("VFS/Volume.cpp", 2472, "Format: volume size="),
    ("VFS/Volume.cpp", 632, "pFile = NGP::IO::OpenFile"),
    ("VFS/Volume.cpp", 636, "if (!pFile)"),
    ("VFS/Volume.cpp", 637, "return false"),
    ("T3", 122, "12:01:08.678"),
    ("T3", 122, "Storage::Volume (handle = 1) formatted."),
    ("T3", 123, "3272949"),
    ("T3", 123, "Permission denied"),
    ("T3", 124, "12:01:08.678"),
    ("T3", 119, "12:01:00.338"),
    ("T3", 125, "12:01:31.348"),
    ("T3", 166, "formatted = 2026-Nov-29 06:59:20"),
    ("VFS/AsyncVolume.cpp", 628, 'aborted: " << typeid'),
    ("VFS/AsyncVolume.cpp", 630, "it->second.clear()"),
    ("VFS/AsyncVolume.cpp", 632, "thePriorityMap.clear()"),
    ("VFS/AsyncVolume.cpp", 633, "theResults.clear()"),
    ("VFS/AsyncVolume.cpp", 551, "ClearQueue()"),
    ("VFS/AsyncVolume.cpp", 1536, "ClearQueue()"),
    ("VFS/Volume.cpp", 4330, "Can't estimate block size"),
    ("VFS/Volume.cpp", 4331, "nBlockSize = 0"),
    ("VFS/Volume.cpp", 4332, "nBlocksCount = 0"),
    ("VFS/Volume.cpp", 818, "bool CVolume::IsNotDead()"),
    ("VFS/Volume.cpp", 820, "if (nBlocksCount == 0)"),
    ("VFS/Volume.cpp", 821, "return false"),
    ("VFS/AsyncVolume.cpp", 451, "while (!bStop && thePriorityMap.empty())"),
    ("VFS/AsyncVolume.cpp", 461, "!pVolume->IsNotDead()"),
    ("VFS/AsyncVolume.cpp", 464, "ptLastDeadCheck = now"),
    ("VFS/AsyncVolume.cpp", 569, "theStatistics.hasFileErrors = true"),
    ("VFS/AsyncVolume.cpp", 570, "m_hasFileErrors = true"),
    ("VFS/AsyncVolume.cpp", 571, "bStop = true"),
    ("VFS/AsyncVolume.cpp", 468, "if (bStop && (m_hasFileErrors || thePriorityMap.empty()))"),
    ("T3", 142, "3274989"),
    ("T3", 142, "Can't estimate block size"),
    ("T3", 143, "12:03:09.010"),
    ("T3", 144, "3274989"),
    ("T3", 144, "Command #8 aborted"),
    ("T3", 144, "CFormatCommand"),
    ("T3", 147, "12:03:36.024"),
    ("MMS/Storage.cpp", 168, "ReopenTime > boost::posix_time::seconds(30)"),
    ("MMS/Storage.cpp", 171, "pFS->ReopenVolume(volume)"),
    ("VFS/newFS.cpp", 2246, "BeginOpen()"),
    ("VFS/newFS.cpp", 2247, "nFormatCommand = 0"),
    ("VFS/AsyncVolume.cpp", 1548, "pThread.reset(new thread"),
    ("VFS/AsyncVolume.cpp", 1550, "MakeCommand<SLoadCommand>()"),
    ("VFS/AsyncVolume.cpp", 909, "m_isFormatPending = false"),
    ("VFS/AsyncVolume.cpp", 1488, "if (m_isFormatPending)"),
    ("VFS/AsyncVolume.cpp", 1490, "FORMAT operation is pending"),
    ("P/archive/ArchiveSupport.proto", 376, "EState state = 1"),
    ("P/archive/ArchiveSupport.proto", 382, "google.protobuf.UInt32Value progress = 6"),
    ("NBL/ArchiveSupport.cpp", 124, "out.set_state"),
    ("NBL/ArchiveSupport.cpp", 131, "set_value(statistics.nProgress)"),
    ("NBL/ArchiveSupport.cpp", 1088, "volume->GetState"),
    ("NBL/ArchiveSupport.cpp", 1089, "fillVolumeState"),
    ("VFS/VFS.h", 403, "::uint64_t ptFormatTime"),
    ("VFS/AsyncVolume.cpp", 910, "theStatistics.ptFormatTime"),
    ("VFS/Volume.cpp", 4321, "m_formatTime = ph->tFormatTime"),
    ("VFS/Volume.cpp", 4325, "formatted = "),
    ("proto/ngp/PIN", 1, "commit=64aaee1c65"),
]

REQUIRED_TEXT = [
    "**Н-Т1 — да, с поправкой к предпосылке.**",
    "**Н-Т2 — нет.**",
    "**Н-Т3 — нет.**",
    "«в» — не отмена, а неудачное выполнение на `OpenFile()`",
    "«г» — очистка ещё не выполненной команды при выходе рабочего потока",
    "Строку формирует только `ClearQueue`",
    "при выходе рабочего `ThreadCycle`",
    "в `BeginOpen`, если прежний поток ещё существует",
    "`IsNotDead` сразу считает том неживым при `nBlocksCount==0`",
    "`CFsVolume::Reopen` присваивает `nOpenCommand=BeginOpen()`, обнуляет `nFormatCommand`",
    "`BeginOpen` после остановки прежнего потока создаёт новый и ставит только `SLoadCommand`",
    "`FormatVolumesResponse.Result` содержит только `volume_id` и `status_code`",
    "времени разметки и результата команды среди них нет",
    "**П-Т-1. Регистрировать ли дефект NGP.**",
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
    if path == "T3":
        return ABBR[path]
    for key in sorted(ABBR, key=len, reverse=True):
        if path.startswith(key + "/"):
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


if __name__ == "__main__":
    anchor_bad = anchors()
    link_bad, link_total = audit_links()
    required_bad = required()
    language_bad = language()
    total_bad = anchor_bad + link_bad + required_bad + language_bad
    print(f"\nИТОГ: опор {len(ANCHORS)}, ссылок-диапазонов {link_total}, обязательных элементов {len(REQUIRED_TEXT)}, запрещённых слов {language_bad}, расхождений {total_bad}")
