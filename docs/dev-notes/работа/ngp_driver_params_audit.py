#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-параметры-драйвера-камеры.md.

1. Каждая ссылка `путь:строка[-строка]` (с продолжениями `:N`) — файл есть, строки в пределах.
2. Ключевые фрагменты: в указанном диапазоне строк есть ожидаемый текст.
Только читает. Запуск из корня репозитория: python3 -I docs/dev-notes/работа/ngp_driver_params_audit.py
"""
import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))))
NOTE = os.path.join(ROOT, "docs/dev-notes/ngp-параметры-драйвера-камеры.md")
ALIASES = {
    "P/": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/",
    "NBL/": "../ngp.axxon/BL/NativeBL/",
    "C/": "../consolem/",
}

# (файл, начало, конец, фрагмент) — смысл утверждений заметки
CHECKS = [
    ("P/config/PropertyDescriptor.proto", 22, 23, "string category = 8;"),
    ("P/config/PropertyDescriptor.proto", 69, 74, "RangeConstraint range_constraint"),
    ("P/config/PropertyDescriptor.proto", 146, 147, "repeated PropertyDescriptor properties = 50;"),
    ("P/config/ConfigurationService.proto", 129, 129, "VM_WITH_PROPERTY_RANGES = 0x002"),
    ("P/config/ConfigurationService.proto", 50, 50, "PropertyCategoryDescriptor property_category"),
    ("P/config/DevicesCatalog.proto", 38, 46, "ModelTraits traits"),
    ("P/config/PropertyAttribute.proto", 19, 20, "device_property"),
    ("NBL/IpintConfigurator.cpp", 338, 351, "addPublicParams(deviceUnit"),
    ("NBL/IpintConfigurator.cpp", 338, 351, "setPropertyCategoryDetails(categoryDetails, props"),
    ("NBL/IpintConfigurator.cpp", 294, 294, "TranslationContextSearchers::ByDriver"),
    ("NBL/IpintListUnit.cpp", 686, 699, "addPublicParams(videoUnit"),
    ("NBL/IpintListUnit.cpp", 227, 239, "addPublicParams(streamUnit"),
    ("NBL/PropertyHelper.cpp", 303, 305, "pd->set_category"),
    ("NBL/PropertyHelper.cpp", 326, 363, "if (setConstrains)"),
    ("NBL/PropertyHelper.cpp", 263, 280, "item->set_name"),
    ("NBL/PropertyHelper.cpp", 239, 243, "mutable_device_property()"),
    ("NBL/PropertyHelper.cpp", 211, 214, "addStringTraits"),
    ("NBL/PropertyHelper.cpp", 307, 323, "mutable_allow_multiple_values"),
    ("NBL/PropertyHelper.cpp", 705, 729, "set_name(trCtx->GetText(catProp.name()))"),
    ("NBL/PropertyHelperDrv.cpp", 220, 234, "DefaultCategory()"),
    ("NBL/IpintChangeUnit.cpp", 314, 314, "changePropertiesFromPublicParams(changed, settings.DeviceProperties()"),
    ("NBL/IpintChangeUnit.cpp", 1204, 1229, "// Skip non repository properties."),
    ("NBL/IpintChangeUnit.cpp", 1192, 1196, "return boost::none;"),
    ("NBL/DeviceParametersSupplier.cpp", 128, 160, "deviceInfoLoader->AcquireDynamicParameters"),
    ("internal/index/load.go", 239, 242, "vmWithProperties     = 1"),
    ("internal/kinds/data/kinds.json", 933, 933, "\"additionalProperties\": false"),
    ("NBL/IpintChangeUnit.cpp", 18, 23, "changePropertiesFromPublicParams(changed, modelProps"),
    ("internal/opstep/detector.go", 51, 51, "0x5"),
    ("internal/ngp/units.go", 320, 331, "publicProperties(descriptor.GetProperties()"),
    ("C/api/BACKEND.md", 214, 214, "additionalProperties: false"),
    ("C/api/openapi.json", 8168, 8170, "/units/{uid}/schema"),
    ("C/webui/src/form/schemaSections.tsx", 33, 37, "tab?.key !== tabKey || !group"),
    ("C/webui/src/cards/vms.camera/useCameraSections.ts", 10, 10, "tab.camera."),
    ("C/webui/src/form/deviceEdits.ts", 18, 18, "STREAM_DEVICE"),
]

REF = re.compile(r"`((?:P|NBL|C)/[^`:\s]+|internal/[^`:\s]+|docs/[^`:\s]+)((?::\d+(?:-\d+)?)+)`"
                 r"((?:,\s*`:\d+(?:-\d+)?`)*)")
CONT = re.compile(r"`:(\d+)(?:-(\d+))?`")


def resolve(path):
    for alias, full in ALIASES.items():
        if path.startswith(alias):
            return os.path.normpath(os.path.join(ROOT, full + path[len(alias):]))
    return os.path.join(ROOT, path)


cache = {}


def lines_of(path):
    if path not in cache:
        with open(path, encoding="utf-8", errors="replace") as f:
            cache[path] = f.read().split("\n")
    return cache[path]


text = open(NOTE, encoding="utf-8").read()
refs = bad = 0
for m in REF.finditer(text):
    path = resolve(m.group(1))
    spans = re.findall(r":(\d+)(?:-(\d+))?", m.group(2)) + CONT.findall(m.group(3))
    for a, b in spans:
        refs += 1
        a, b = int(a), int(b or a)
        if not os.path.isfile(path):
            bad += 1
            print(f"НЕТ ФАЙЛА: {m.group(1)}")
            continue
        n = len(lines_of(path))
        if not (1 <= a <= b <= n):
            bad += 1
            print(f"ВНЕ ПРЕДЕЛОВ: {m.group(1)}:{a}-{b} (строк {n})")

print(f"ссылок путь:строка: {refs}; ошибок: {bad}")

fail = 0
for rel, a, b, needle in CHECKS:
    body = "\n".join(lines_of(resolve(rel))[a - 1:b])
    ok = needle in body
    fail += not ok
    print(f"{'OK  ' if ok else 'FAIL'} {rel}:{a}-{b} содержит {needle!r}")
print(f"фрагментов: {len(CHECKS)}; не найдено: {fail}")
sys.exit(1 if bad or fail else 0)
