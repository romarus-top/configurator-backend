#!/usr/bin/env python3
"""Извлекает виды прототипа 0.2 из набора one-domain и применяет ADR-006."""

import argparse
from copy import deepcopy
import json
from pathlib import Path
import subprocess

# Ревизия consolem, с которой берутся описания видов, профилей и раскладок. Решение П-599-3
# (docs/plans/пины-599fce7-034b26a545.md, раздел 3): при смене пина на 599fce7 бакенд объявляет
# прежний срез — без новых профилей, версий, folder.move, deleteOptions и новых команд
# (../consolem/api/BACKEND.md:181, ../consolem/api/profiles/README.md:39-46). При пине c7fa9de
# (0.73.0) срез тот же — решение Р-1 (docs/plans/пин-c7fa9de-доводка.md, раздел 10).
BASE_REVISION = "5c3d80f"

# Ревизия consolem, с наборов которой (api/fixtures/one-domain.json и demo.json) берутся NEW_FIELDS,
# NEW_PROPERTIES, NEW_EVENTS, NEW_KINDS и PROFILE_VERSIONS. Решение Р-1 0.11.1 (docs/plans/пин-c7fa9de-доводка.md,
# раздел 10, задача Т4): при пине c7fa9de каталог не меняется, а набор c7fa9de изменил взятые поля —
# снял format: uuid у serverId и domainId результата probe сервера, archiveId и replicaFrom строк extraArchives
# камеры, archiveId и excludedCameras у replication вида storage (0.69.0: uid не обязательно UUID), добавил
# extraArchives.replicaOnDemand (vms.camera/1 1.14), format: server-file у path команды program сервера и
# переписал описание path команды findVolumes. Поэтому поля берутся с ревизии прежнего пина 599fce7, обе — через
# git show, а не из рабочего дерева consolem. Перенос любого из этих изменений в каталог — смена ревизии здесь
# отдельной задачей.
FIELDS_REVISION = "599fce7"

# Поля вида, которые берутся из набора пина, а не из базовой ревизии (П-599-3).
# Каждое расширение среза — новая строка здесь или смена BASE_REVISION.
NEW_FIELDS = (
    # С 0.38.0: правила имени домена (../consolem/tests/api-domains.js:69-75)
    ("domain", "nameSchema"),
    # План 1.3б, раздел 2.3: перенос папки — capabilities с move (../consolem/tests/api-domains.js:348)
    ("folder", "capabilities"),
    # План 2.1, раздел 2.3, X4: vms.volume/1 1.6 и vms.archive/1 1.2 — keepFiles, keyRequired, команды
    # findVolumes и generateKey (../consolem/api/profiles/vms.volume.md:56-59, vms.archive.md:29).
    # Команды отбирает ACTIONS_KEEP: replicateFrom не объявляем (В-91).
    ("volume", "deleteOptions"),
    ("volume", "statusSchema"),
    ("volume", "actions"),
    ("archive.local", "deleteOptions"),
    ("archive.local", "actions"),
    # План 3.1, раздел 2.3: команды сервера 1.4 — probe и setLogLevel; clearLogs не объявляем (В-119),
    # отбор — ACTIONS_KEEP (../consolem/api/profiles/vms.server.md:30)
    ("server", "actions"),
)

# Свойства схемы вида из набора пина (план 1.3б, раздел 2.3). Порядок — как в наборе пина.
NEW_PROPERTIES = (
    # vms.volume/1 1.2: «только чтение» тома (../consolem/api/profiles/vms.volume.md:40)
    ("volume", "writeStopped"),
    # vms.volume/1 1.3 и 1.6 (../consolem/api/profiles/vms.volume.md:56, :59); recordsFrom и recordsTo
    # не объявляем: источника в NGP нет (В-104)
    ("volume", "attachExisting"),
    ("volume", "encrypted"),
    ("volume", "encryptionKey"),
    # План 2.1, X5: запись камеры 1.3, включая decimation и depthDays строк extraArchives.
    ("camera", "extraArchives"),
    ("camera", "decimation"),
    # X6: frameSkip и null-правила replication из текущего пина.
    ("storage", "replication"),
    # План 3.1, раздел 2.3: сервер 1.4 — версии, имя компьютера, состояние и уровень журнала, все readOnly
    # (../consolem/api/profiles/vms.server.md:23-30). os, logLevelBase, статистика журнала и сеть 1.4 —
    # не объявляем (В-119, раздел 2.3 плана).
    ("server", "version"),
    ("server", "clientVersion"),
    ("server", "driversPackVersion"),
    ("server", "detectorPackVersion"),
    ("server", "hostname"),
    ("server", "state"),
    ("server", "stateText"),
    ("server", "logLevel"),
)

# События видов из набора пина (план 3.3, раздел 2.3, X23): только события справочника правил
# internal/rulecomp/data/rule_catalog.json, которых нет в базовой ревизии. Остальные новые события пина
# не объявляем: бакенд их не порождает. Порядок — как в наборе пина.
NEW_EVENTS = (
    # ../ngp.axxon пары — docs/dev-notes/ngp-ответы-3.3.md:483-484, :488, :499
    ("camera", "face.detected"),
    ("camera", "plate.recognized"),
    ("server", "license.ok"),
    ("det", "det.triggered"),
)

# Версии профилей выше базовой ревизии (план 1.3б, раздел 2.3; В-86, В-87): версия и имена полей,
# которые эта версия добавляет. Поля старших версий (сервер 1.4–1.5, том 1.3–1.6) не объявляются.
PROFILE_VERSIONS = {
    # 1.2 — status.ownConfig (../consolem/api/profiles/vms.server.md:47), 1.3 — disks[].freeBytes
    # в том же поле status.disks (:46). ownConfig бакенд не отдаёт: источника нет (В-86, :49).
    # 1.4 — версии, hostname, state, stateText, logLevel (vms.server.md:23-30; план 3.1, раздел 2.3, В-118, В-119)
    "vms.server/1": ("1.4", {"properties": ("version", "clientVersion", "driversPackVersion", "detectorPackVersion",
                                            "hostname", "state", "stateText", "logLevel"),
                             "status": ("ownConfig",)}),
    # 1.2 — writeStopped (../consolem/api/profiles/vms.volume.md:40)
    # 1.3–1.6 — attachExisting, шифрование, keyRequired (vms.volume.md:56-59); recordsFrom и recordsTo — В-104
    "vms.volume/1": ("1.6", {"properties": ("writeStopped", "attachExisting", "encrypted", "encryptionKey"),
                             "status": ("keyRequired",)}),
    # 1.2 — keepFiles хранилища (../consolem/api/profiles/vms.archive.md:29); replicateFrom — В-91
    "vms.archive/1": ("1.2", {}),
    # 1.3 — decimation у камеры и строки, depthDays у записи (vms.camera.md:92)
    "vms.camera/1": ("1.3", {"properties": ("decimation",), "status": ("depthDays",)}),
    # 1.3 — frameSkip внутри replication; имя профиля уже есть в базовой ревизии.
    "vms.edge/1": ("1.3", {}),
    # 1.1 — тело startDiscovery: serverId и category (../consolem/api/profiles/vms.discovery.md:22);
    # бакенд принимает их с 3.1 (internal/httpapi/discovery.go:34-56, категории — docs/dev-notes/ngp-ответы-3.1.md:442-444).
    # Свойств профиль не добавляет. Тест consolem «сервер и категория в теле» с 0.5x требует since 1.1.
    "vms.discovery/1": ("1.1", {}),
}

# Виды, которых нет в базовой ревизии; описание берётся из набора пина целиком.
NEW_KINDS = ("storage",)

KIND_ORDER = (
    "domain",
    "server",
    "folder",
    "camera",
    "stream",
    "det",
    "storage",
    "archive.local",
    "volume",
    # План 2.1, X9: источник кассы — TextEventSource устройства NGP (vms.pos/1 1.0, listUnitPosRaw);
    # настройки кассы бакенд не правит (В-98), свойства — только чтение
    "eventsrc",
)

UNSOURCED = {
    "camera": (
        "alarmKinds",
        "audioDeviceId",
        "configMode",
        "detectorOptions",
        "labels",
        "minDepthDays",
        "presetMax",
        "presets",
        "recordScheduleId",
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
    # storage — вид из demo.json; W2C-поля карты и её режим в NGP не пишутся.
    "storage": ("recordMode", "sizeBytes", "confirmShrinkBytes"),
    "volume": (
        "account",
        "attachExisting",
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
    "eventsrc": (
        "baudRate", "billsOnly", "cameraId", "comPort", "encoding", "eraseOnEnd", "identifier",
        "ignoreCase", "ip", "login", "model", "overlayBg", "overlayBgTransparency", "overlayColor",
        "overlayDelayMs", "overlayDurationSec", "overlayFont", "overlayFontSize", "overlays", "parity",
        "parserFile", "password", "port", "processing", "protocol", "receiptEndWords", "receiptSplit",
        "receiptStartWords", "retalix", "short", "terminalType", "timeOffsetMs", "timeoutMs",
        "udpMaxPacket", "vendor", "words",
    ),
}

# План 1.3, раздел 2.3: вид объявляет только реализованные capabilities и команды
# (../consolem/api/BACKEND.md:467-470). Сервер не заводится по адресу; из команд runUnitAction
# у камеры — только probe, у тома — format. Действия ruleOnly — шаги правил, а не команды
# (POST /units/{uid}/actions/{id} — 404, ActionDescriptor.ruleOnly в openapi.json): они остаются.
CAPABILITIES_DROP = {
    "server": ("create",),
    # План 2.1, X9: источник кассы бакенд только читает (строки — listUnitPosRaw)
    "eventsrc": ("rename", "enable", "delete", "folders", "bulkSet"),
}
# План 2.1, X4: том удаляет шаг delete (ArchiveVolume, LAST_VOLUME — проверка бакенда), а набор контракта
# возможность delete тому не объявляет — объявляет система (../consolem/tests/harness.js:272-276).
CAPABILITIES_ADD = {
    "volume": ("delete",),
}
ACTIONS_KEEP = {
    # План 3.1, раздел 2.3: probe (scope unit и kind) и setLogLevel; clearLogs — В-119
    "server": ("probe", "setLogLevel"),
    "camera": ("probe",),
    "volume": ("format", "generateKey"),
    "archive.local": ("findVolumes",),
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


def apply_new_fields(items, pin_fixture):
    pin_kinds = {kind["kind"]: kind for kind in pin_fixture["kinds"]}
    for code, field in NEW_FIELDS:
        source = pin_kinds[code]
        if field not in source:
            raise ValueError(f"в наборе пина у вида {code} нет поля {field}")
        index = next(i for i, item in enumerate(items) if item["kind"] == code)
        item = dict(items[index])
        item[field] = deepcopy(source[field])
        # Порядок ключей — как у вида в наборе пина: так разница kinds.json сводится к новому полю
        order = [key for key in source if key in item]
        items[index] = {key: item[key] for key in order + [k for k in item if k not in order]}


def apply_new_properties(items, pin_fixture):
    pin_kinds = {kind["kind"]: kind for kind in pin_fixture["kinds"]}
    for code, name in NEW_PROPERTIES:
        source = pin_kinds[code]["schema"]["properties"]
        if name not in source:
            raise ValueError(f"в наборе пина у вида {code} нет свойства {name}")
        item = next(item for item in items if item["kind"] == code)
        properties = item["schema"]["properties"]
        properties[name] = deepcopy(source[name])
        order = [key for key in source if key in properties]
        item["schema"]["properties"] = {
            key: properties[key] for key in order + [k for k in properties if k not in order]
        }


def apply_new_events(items, pin_fixture):
    pin_kinds = {kind["kind"]: kind for kind in pin_fixture["kinds"]}
    for code, event_id in NEW_EVENTS:
        source = {event["id"]: event for event in pin_kinds[code].get("events", [])}
        if event_id not in source:
            raise ValueError(f"в наборе пина у вида {code} нет события {event_id}")
        item = next(item for item in items if item["kind"] == code)
        events = {event["id"]: event for event in item.get("events", [])}
        events[event_id] = deepcopy(source[event_id])
        order = [event["id"] for event in pin_kinds[code]["events"] if event["id"] in events]
        item["events"] = [events[i] for i in order + [i for i in events if i not in order]]


def apply_profile_versions(profiles, pin_fixture):
    pin_profiles = {profile["id"]: profile for profile in pin_fixture["profiles"]}
    for profile in profiles:
        if profile["id"] not in PROFILE_VERSIONS:
            continue
        version, added = PROFILE_VERSIONS[profile["id"]]
        source = pin_profiles[profile["id"]]
        profile["version"] = version
        for field, names in added.items():
            missing = [name for name in names if name not in source.get(field, [])]
            if missing:
                raise ValueError(f"в наборе пина у профиля {profile['id']}.{field} нет {missing}")
            current = list(profile.get(field, [])) + [n for n in names if n not in profile.get(field, [])]
            # Порядок — как в наборе пина; имена, которых в пине нет, — в конце
            profile[field] = [n for n in source[field] if n in current] + [
                n for n in current if n not in source[field]
            ]


def extract(fixture, pin_fixture=None):
    fixture_kinds = {kind["kind"]: kind for kind in fixture["kinds"]}
    if pin_fixture is not None:
        pin_kinds = {kind["kind"]: kind for kind in pin_fixture["kinds"]}
        for code in NEW_KINDS:
            fixture_kinds[code] = pin_kinds[code]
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
    # План 3.1, раздел 2.3: поиск устройств у домена. В наборе пина виду domain профиль не объявлен, хотя
    # описание профиля в наборе есть (контракт-3.1, раздел 1.1): добавляем явно, сразу за core.domain/1.
    domain = next(item for item in items if item["kind"] == "domain")
    domain["implements"].insert(domain["implements"].index("core.domain/1") + 1, "vms.discovery/1")
    camera = next(item for item in items if item["kind"] == "camera")
    camera.pop("dynamicCreate", None)
    # Схема объекта камеры: параметры драйвера NGP (drv.<объект>.<id>) отдаёт GET /units/{uid}/schema.
    # Набор полей зависит от модели, перечислить их в схеме вида нельзя: patternProperties пропускает
    # их мимо additionalProperties: false (docs/dev-notes/ngp-параметры-драйвера-камеры.md, раздел 6).
    camera_items = list(camera.items())
    camera.clear()
    for key, value in camera_items:
        if key == "schema":
            camera["schemaPerUnit"] = True
            schema_items = list(value.items())
            value = {}
            for name, part in schema_items:
                value[name] = part
                if name == "additionalProperties":
                    value["patternProperties"] = {"^drv\\.": {}}
        camera[key] = value

    add_profile_properties(items, fixture["kinds"], fixture["profiles"])
    if pin_fixture is not None:
        apply_new_fields(items, pin_fixture)
        apply_new_properties(items, pin_fixture)
        apply_new_events(items, pin_fixture)

    for item in items:
        if item["kind"] == "storage":
            # В-101: у NGP нет ChangeConfig для скорости; не принимаем её как настройку SharedKV.
            replication = item.get("schema", {}).get("properties", {}).get("replication", {})
            replication.get("properties", {}).pop("speedLimitMbps", None)
        properties = item.get("schema", {}).get("properties", {})
        for name in UNSOURCED.get(item["kind"], ()):
            if not properties[name].get("writeOnly", False):
                properties[name]["readOnly"] = True

    for item in items:
        drop = CAPABILITIES_DROP.get(item["kind"], ())
        if "capabilities" in item:
            item["capabilities"] = [c for c in item["capabilities"] if c not in drop]
        for capability in CAPABILITIES_ADD.get(item["kind"], ()):
            if capability not in item.setdefault("capabilities", []):
                item["capabilities"].append(capability)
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
    profiles = deepcopy(fixture["profiles"])
    if pin_fixture is not None:
        apply_profile_versions(profiles, pin_fixture)
    return {
        "items": items,
        "profiles": profiles,
        "layouts": deepcopy(fixture["layouts"]),
    }


def main():
    root = Path(__file__).resolve().parents[1]
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--fields-revision",
        default=FIELDS_REVISION,
        help="ревизия ../consolem, с наборов которой берутся NEW_FIELDS и другие списки полей",
    )
    parser.add_argument(
        "--base",
        default=BASE_REVISION,
        help="ревизия ../consolem, с которой берутся виды, профили и раскладки",
    )
    parser.add_argument(
        "--consolem",
        type=Path,
        default=root.parent / "consolem",
    )
    parser.add_argument(
        "--output",
        type=Path,
        default=root / "internal/kinds/data/kinds.json",
    )
    args = parser.parse_args()

    def consolem_json(revision, path):
        return json.loads(
            subprocess.run(
                ["git", "-C", str(args.consolem), "show", f"{revision}:{path}"],
                check=True,
                capture_output=True,
            ).stdout
        )

    pin_fixture = consolem_json(args.fields_revision, "api/fixtures/one-domain.json")
    # Вид storage отсутствует в one-domain: его описание и vms.edge/1 1.3 живут в demo.json.
    demo_fixture = consolem_json(args.fields_revision, "api/fixtures/demo.json")
    demo_kinds = {kind["kind"]: kind for kind in demo_fixture["kinds"]}
    pin_kinds = {kind["kind"]: kind for kind in pin_fixture["kinds"]}
    for code in NEW_KINDS:
        if code not in pin_kinds:
            pin_fixture["kinds"].append(deepcopy(demo_kinds[code]))
    base_fixture = consolem_json(args.base, "api/fixtures/one-domain.json")
    result = extract(base_fixture, pin_fixture)

    args.output.parent.mkdir(parents=True, exist_ok=True)
    with args.output.open("w", encoding="utf-8") as target:
        json.dump(result, target, ensure_ascii=False, indent=2)
        target.write("\n")
    print(f"записано {args.output}: {args.output.stat().st_size} байт")


if __name__ == "__main__":
    main()
