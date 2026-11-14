#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/исследование-0.2-виды.md.

1. Опорные утверждения: в указанной строке есть ожидаемый текст.
2. Каждая ссылка `путь:строка[-строка]` заметки: файл есть, строки в пределах файла; печатает первую строку
   диапазона для ручной сверки. Короткая ссылка `:N` относится к последнему полному пути выше в заметке.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/research_p02_audit.py > docs/dev-notes/работа/research_p02_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "исследование-0.2-виды.md")
ABBR = {
    "C": "../consolem",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "W": "docs/dev-notes/работа",
}


def expand(path):
    for k, v in ABBR.items():
        if path.startswith(k + "/"):
            return v + path[len(k):]
    return path


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as f:
        return f.read().splitlines()


ANCHORS = [
    ("C/tests/api-units.js", 7, "PLUGIN_NEEDS"),
    ("C/tests/api-units.js", 56, "/kinds отдаёт все виды набора и ETag"),
    ("C/tests/api-units.js", 919, "Профили: свойства ручных экранов"),
    ("C/tests/api-units.js", 925, 'has("vms.talk/1"'),
    ("C/tests/api-units.js", 930, "own.some"),
    ("C/tests/api-units.js", 783, "запись ядром: вид без описания"),
    ("C/tests/api-units.js", 816, "вид с обязательным секретом"),
    ("C/tests/harness.js", 200, "const usableKind"),
    ("C/tests/harness.js", 302, "waived.add"),
    ("C/tests/harness.js", 334, 'op.id !== "testClock"'),
    ("C/index.html", 4113, "const HAND_SCREENS"),
    ("C/index.html", 4213, "CAPS.writable[kind]"),
    ("C/index.html", 4532, "function hasStreams"),
    ("C/index.html", 4562, "schemaPerUnit"),
    ("C/index.html", 4567, "isSchemaNode(n)"),
    ("C/index.html", 13642, "ЗАГЛУШКА до ответа на запрос"),
    ("C/api/requests/README.md", 78, "| новый |"),
    ("C/api/BACKEND.md", 361, "Свой вид системы берёт из профиля то, что у него есть"),
    ("C/api/openapi.json", 17755, '"schemaPerUnit"'),
    ("P/config/ConfigurationService.proto", 129, "VM_WITH_PROPERTY_RANGES = 0x002"),
    ("P/config/PropertyDescriptor.proto", 27, "bool readonly = 4;"),
    ("NBL/UnitConfigurator.cpp", 42, "VM_WITH_PROPERTY_RANGES"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 114, "setIntRange(propRange, 0, 65535)"),
    ("NBL/IpintListUnit.cpp", 82, "set_max_int(picture.fpsRange.max)"),
    ("NBL/ArchiveConfigurator.cpp", 103, "DAY_DEPTH_MAX = 10000"),
    ("NBL/ArchiveConfigurator.cpp", 106, "PRERECORD_SEC_MAX = 30"),
    ("NBL/ArchiveConfigurator.cpp", 1096, "getLimited<int>(PROP_DAY_DEPTH"),
    ("NBL/PropertyHelper.h", 998, "INVALID_ARGUMENT"),
    ("NBL/PropertyHelper.h", 166, "prop->set_readonly(readonly)"),
    ("NBL/IpintConfiguratorHelper.cpp", 2068, "prop.set_readonly(true)"),
    ("NBL/NodesConfigurator.cpp", 143, "PropertyName::DISPLAY_NAME"),
    ("NBL/DetectorConfigurator.cpp", 1009, "addPublicParams(detectorUnit"),
    ("NBL/PropertyHelper.cpp", 282, "void addPublicParams"),
    ("tests/acceptance/manifest.yaml", 151, "Каждая объявленная операция покрыта тестами"),
]


def anchors():
    print("== Опорные утверждения ==")
    bad = 0
    for path, line, text in ANCHORS:
        lines = read(expand(path))
        got = lines[line - 1] if line <= len(lines) else ""
        ok = text in got
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}")
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def audit():
    print("== Ссылки заметки ==")
    text = open(NOTE, encoding="utf-8").read().splitlines()
    tok = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|md|js|json|html|yaml|py))?:(\d+)(?:-(\d+))?`")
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
