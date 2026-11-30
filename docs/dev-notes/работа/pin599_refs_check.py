#!/usr/bin/env python3
"""Проверяет перенос ссылок, отсутствие старых номеров и форму diff."""
from collections import Counter
from pathlib import Path
import re
import subprocess
import sys

import pin599_refs_apply as apply

ROOT = apply.ROOT

# Эти автоматические диапазоны на новой ревизии расширены или их текст изменён.
# Сам перенос задан таблицей; точное сравнение текстов для них неприменимо.
CHANGED_SOURCE = {
    ("consolem", "api/server.js:597-615", "api/server.js:623-642"),
    ("consolem", "../consolem/api/profiles/vms.server.json:102-121", "../consolem/api/profiles/vms.server.json:350-373"),
    ("consolem", "../consolem/index.html:7843-7845", "../consolem/index.html:8369-8372"),
    ("consolem", "../consolem/index.html:5340-5348", "../consolem/index.html:5721-5729"),
    ("consolem", "../consolem/index.html:17975-18000", "../consolem/index.html:19254-19279"),
    ("consolem", "../consolem/index.html:22069-22077", "../consolem/index.html:24213-24221"),
    ("consolem", "../consolem/index.html:4760,5321-5363", "../consolem/index.html:5113,5697-5744"),
    ("ngp", "../ngp.axxon/BL/NativeBL.common/include/common/PackEvent.h:19-22", "../ngp.axxon/BL/NativeBL.common/include/common/PackEvent.h:20-23"),
    ("ngp", "../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:157-161", "../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:159-170"),
    ("ngp", "../ngp.axxon/BL/NativeBL/EventSender.cpp:156-216", "../ngp.axxon/BL/NativeBL/EventSender.cpp:159-219"),
}


def fail(errors, message):
    errors.append(message)
    print("РАСХОЖДЕНИЕ", message)


def check_references(errors):
    unique = {}
    manual = set()
    for entry in apply.entries():
        if entry.kind == "CHECK" or entry.adr:
            continue
        key = entry.system, entry.old, entry.new
        unique[key] = entry
        if entry.kind == "MANUAL":
            manual.add(key)
    checked = 0
    for key, entry in unique.items():
        if key in manual or key in CHANGED_SOURCE:
            continue
        try:
            if not apply.check_text(entry):
                fail(errors, f"текст ссылки изменился: {entry.system} {entry.old} -> {entry.new}")
            checked += 1
        except (OSError, ValueError, subprocess.CalledProcessError) as exc:
            fail(errors, f"не удалось сверить {entry.system} {entry.old}: {exc}")
    unknown_changed = CHANGED_SOURCE - unique.keys()
    for key in unknown_changed:
        fail(errors, f"исключение изменённого источника не используется: {key}")
    print(f"текст автоматических переносов проверен: {checked}; ручные соответствия приняты по таблице: {len(manual)}; изменённые источники по таблице: {len(CHANGED_SOURCE)}")


def check_targets_and_old(errors):
    checked = 0
    for entry in apply.entries():
        if entry.kind == "CHECK" or entry.adr:
            continue
        text = (ROOT / entry.path).read_text(encoding="utf-8")
        if entry.new not in text:
            fail(errors, f"нет новой ссылки {entry.path}: {entry.new}")
        if entry.old != entry.new and entry.old in text:
            fail(errors, f"осталась старая ссылка {entry.path}: {entry.old}")
        checked += 1
    print(f"новые ссылки и отсутствие старых проверены: {checked}")
    checks = [entry for entry in apply.console_entries() if entry.kind == "CHECK"]
    for entry in checks:
        if not apply.check_text(entry):
            fail(errors, f"CHECK больше не совпадает: {entry.path}: {entry.old}")
    print(f"CHECK без изменений и с прежним текстом: {len(checks)}")


def check_diff(errors):
    paths = sorted({entry.path for entry in apply.entries() if not entry.adr})
    paths.append("tests/acceptance/manifest.yaml")
    diff = subprocess.check_output(["git", "diff", "--unified=0", "--", *paths], cwd=ROOT, text=True)
    removed, added = Counter(), Counter()
    for line in diff.splitlines():
        if line.startswith(("---", "+++")):
            continue
        normalized = line[1:].replace("564ba43", "<rev>").replace("599fce7", "<rev>")
        if line.startswith("-"):
            removed[re.sub(r"\d+", "#", normalized)] += 1
        elif line.startswith("+"):
            added[re.sub(r"\d+", "#", normalized)] += 1
    for line, count in (removed - added).items():
        fail(errors, f"удалён нечисловой текст ({count}): {line}")
    for line, count in (added - removed).items():
        fail(errors, f"добавлен нечисловой текст ({count}): {line}")
    print(f"строк diff только с числовыми изменениями: {sum(added.values())}")


def main():
    errors = []
    check_references(errors)
    check_targets_and_old(errors)
    check_diff(errors)
    header = (ROOT / "tests/acceptance/manifest.yaml").read_text(encoding="utf-8").splitlines()[0]
    if header != "# ссылки consolem — 599fce7":
        fail(errors, f"неверная первая строка манифеста: {header}")
    print(f"расхождений: {len(errors)}")
    return bool(errors)


if __name__ == "__main__":
    sys.exit(main())
