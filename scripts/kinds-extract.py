#!/usr/bin/env python3
"""Извлекает виды прототипа 0.2 из набора one-domain и применяет ADR-006."""

import argparse
from copy import deepcopy
import json
from pathlib import Path

KIND_ORDER = (
    "domain",
    "server",
    "folder",
    "camera",
    "stream",
    "det",
    "archive.local",
    "volume",
)

UNSOURCED = {
    "camera": (
        "alarmKinds",
        "audioDeviceId",
        "configMode",
        "detectorOptions",
        "labels",
        "minDepthDays",
        "privacyMasks",
        "presetMax",
        "presets",
        "recordMode",
        "recordScheduleId",
        "replicaFrom",
        "rtspUrl",
        "templateId",
        "unitOptions",
    ),
    "server": (
        "ip",
        "port",
        "role",
        "netmask",
        "gateway",
        "dns",
        "labels",
        "webServer",
    ),
    "det": (
        "alarmKinds",
        "builtin",
        "labels",
        "params",
        "sensitivity",
        "stream",
        "template",
        "zone",
    ),
    "archive.local": ("admits", "encrypted", "provider", "recordMode"),
    "volume": (
        "account",
        "bucket",
        "confirmShrinkBytes",
        "dir",
        "disk",
        "enabled",
        "endpoint",
        "file",
        "host",
        "keyId",
        "login",
        "mode",
        "path",
        "port",
        "proto",
        "region",
        "sizeBytes",
        "state",
        "style",
    ),
    "stream": ("width", "height", "resOptions"),
}

# План 1.3, раздел 2.3: вид объявляет только реализованные capabilities и команды
# (../consolem/api/BACKEND.md:467-470). Сервер не заводится по адресу; из команд runUnitAction
# у камеры — только probe, у тома — format. Действия ruleOnly — шаги правил, а не команды
# (POST /units/{uid}/actions/{id} — 404, ActionDescriptor.ruleOnly в openapi.json): они остаются.
CAPABILITIES_DROP = {
    "server": ("create",),
}
ACTIONS_KEEP = {
    "server": (),
    "camera": ("probe",),
    "volume": ("format",),
}

RANGES = {
    ("camera", "port"): (0, 65535),
    ("camera", "retentionDays"): (0, 10000),
    ("camera", "preRecordSec"): (0, 30),
    ("camera", "lat"): (-90, 90),
    ("camera", "lon"): (-180, 180),
    ("camera", "azimuth"): (0, 360),
}


def only_p02_kinds(relations):
    return [
        value
        for value in relations
        if not isinstance(value, str) or value in KIND_ORDER
    ]


def add_profile_properties(items, fixture_kinds, profiles):
    profiles_by_id = {profile["id"]: profile for profile in profiles}
    for item in items:
        properties = item.setdefault("schema", {}).setdefault("properties", {})
        for profile_id in item.get("implements", []):
            for name in profiles_by_id[profile_id].get("properties", []):
                if name in properties:
                    continue
                donor = next(
                    (
                        kind
                        for kind in fixture_kinds
                        if profile_id in kind.get("implements", [])
                        and name in kind.get("schema", {}).get("properties", {})
                    ),
                    None,
                )
                if donor is None:
                    raise ValueError(
                        f"для {item['kind']} не найдено свойство {name} профиля {profile_id}"
                    )
                properties[name] = deepcopy(donor["schema"]["properties"][name])
                print(
                    f"В-17: {item['kind']}.{name} скопировано из {donor['kind']} "
                    f"для профиля {profile_id}"
                )


def extract(fixture):
    fixture_kinds = {kind["kind"]: kind for kind in fixture["kinds"]}
    items = [deepcopy(fixture_kinds[code]) for code in KIND_ORDER]

    for item in items:
        for field in ("parents", "children", "createParents"):
            if field in item:
                item[field] = only_p02_kinds(item[field])

    next(item for item in items if item["kind"] == "server")["implements"] = [
        profile
        for profile in fixture_kinds["server"]["implements"]
        if profile != "vms.webserver/1"
    ]
    # Пути профилей vms.scenarios/1 и vms.relays/1 (0.29.0) бакенд не делает: виду домена их не объявляем
    next(item for item in items if item["kind"] == "domain")["implements"] = [
        profile
        for profile in fixture_kinds["domain"]["implements"]
        if profile not in ("vms.scenarios/1", "vms.relays/1")
    ]
    next(item for item in items if item["kind"] == "camera").pop(
        "dynamicCreate", None
    )

    add_profile_properties(items, fixture["kinds"], fixture["profiles"])

    for item in items:
        properties = item.get("schema", {}).get("properties", {})
        for name in UNSOURCED.get(item["kind"], ()):
            if not properties[name].get("writeOnly", False):
                properties[name]["readOnly"] = True

    for item in items:
        drop = CAPABILITIES_DROP.get(item["kind"], ())
        if "capabilities" in item:
            item["capabilities"] = [c for c in item["capabilities"] if c not in drop]
        keep = ACTIONS_KEEP.get(item["kind"])
        if keep is not None and "actions" in item:
            item["actions"] = [
                a for a in item["actions"] if a.get("ruleOnly") or a["id"] in keep
            ]

    for (code, name), (minimum, maximum) in RANGES.items():
        item = next(item for item in items if item["kind"] == code)
        prop = item["schema"]["properties"][name]
        prop["minimum"] = minimum
        prop["maximum"] = maximum

    # Раскладки дерева (обязательны с 0.32.0) — как в наборе: дерево бакенда строит те же четыре
    # раскладки (internal/index/tree.go), а их правила place описывают это поведение данными.
    return {
        "items": items,
        "profiles": deepcopy(fixture["profiles"]),
        "layouts": deepcopy(fixture["layouts"]),
    }


def main():
    root = Path(__file__).resolve().parents[1]
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--fixture",
        type=Path,
        default=root.parent / "consolem/api/fixtures/one-domain.json",
    )
    parser.add_argument(
        "--output",
        type=Path,
        default=root / "internal/kinds/data/kinds.json",
    )
    args = parser.parse_args()

    with args.fixture.open(encoding="utf-8") as source:
        fixture = json.load(source)
    result = extract(fixture)

    args.output.parent.mkdir(parents=True, exist_ok=True)
    with args.output.open("w", encoding="utf-8") as target:
        json.dump(result, target, ensure_ascii=False, indent=2)
        target.write("\n")
    print(f"записано {args.output}: {args.output.stat().st_size} байт")


if __name__ == "__main__":
    main()
