#!/usr/bin/env python3
"""Сверка заметки 3.7 с пином и подсчёт правок по рассматриваемым вариантам."""

import hashlib
import json
import re
import subprocess
from copy import deepcopy
from functools import lru_cache
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]
SOURCE = {"B": ROOT, "C": ROOT.parent / "consolem", "M": ROOT.parent / "configurator-backend"}
NOTE = ROOT / "docs/dev-notes/контракт-3.7-ws.md"
SCHEMAS = ("LiveResult", "TalkResult")
VIDEO = "webui/src/core/video/"
VIEW = "webui/src/cards/vms.camera/view/"
CAMERA = "webui/src/cards/vms.camera/"
CHECKED_METHODS = {
    "startUnitLive": ("post", "/units/{uid}/live", "200", "LiveResult"),
    "moveUnitLive": ("put", "/units/{uid}/live", "204", None),
    "startUnitTalk": ("post", "/units/{uid}/talk", "200", "TalkResult"),
}
API_CASES = {
    ("tests/api-devices.js", "Живое видео: адрес"): ("live.whepUrl", "DEVICE_OFFLINE", "NOT_FOUND"),
    ("tests/api-devices.js", "Живое видео: сеть"): ('local.gateway', 'one.whepUrl.includes', 'params.labels', 'env.advance(61)'),
    ("tests/api-devices.js", "Переразместить: право"): ('"PERMISSION_DENIED"', '"OTHER_CLUSTER"', 'kindNo'),
    ("tests/api-cluster.js", "Правка при молчащем сервере"): ('"SERVER_OFFLINE"', 'params.url', '.whepUrl'),
    ("tests/api-view.js", "Разговор: адрес"): ('t.url', '"whepUrl" in t', '"DEVICE_REFUSED"', 'params.url'),
}
UI = ("tests/ui-live.js", "tests/ui-view.js")
PLAYER = {
    "P1": (VIDEO + "live.ts", 160, "whepUrl, gateway"),
    "P2": (VIDEO + "whep.ts", 14, "ConsolemWhepStub.fetch"),
    "P3": (VIDEO + "player.ts", 138, "new LiveSession"),
    "P4": (VIDEO + "talk.ts", 63, "await startUnitTalk"),
    "P5": ("js/video.js", 112, "whepFetch(door.whepUrl"),
    "P6": ("js/video.js", 327, "whepFetch(t.door.url"),
}
ANCHORS = (
    ("api/openapi.json", 7507, "офер WHEP"),
    ("api/openapi.json", 7566, "Рвёт сессии всех зрителей"),
    ("api/openapi.json", 7621, "409 busy"),
    ("api/openapi.json", 12379, '"enum"'),
    ("api/openapi.json", 12526, "Незнакомый код клиент пропускает"),
    ("api/openapi.json", 16286, '"LiveResult"'),
    ("api/openapi.json", 16306, "меньше 5 с"),
    ("api/openapi.json", 18971, '"TalkResult"'),
    ("api/openapi.json", 18996, "vms.talk/1"),
    ("api/openapi.json", 21004, "capabilities.operations"),
    ("api/BACKEND.md", 243, "всего 21 офер"),
    ("api/BACKEND.md", 244, "идущей сессии токен не нужен"),
    ("api/BACKEND.md", 245, "рвёт сессии"),
    ("api/BACKEND.md", 248, "Access-Control-Expose-Headers: Location"),
    ("api/BACKEND.md", 254, "всего 9 оферов"),
    ("api/BACKEND.md", 608, "Нет его и у `vms.live/1`, `vms.talk/1`"),
    ("api/TESTS.md", 80, "vms.talk/1"),
    ("api/TESTS.md", 117, "соответствуют схемам"),
    ("api/TESTS.md", 121, "у `vms.talk/1` свой слой"),
    ("api/TESTS.md", 219, "подставном шлюзе"),
    ("api/TESTS.md", 220, "занятым динамиком"),
    ("api/ACCEPTANCE.md", 466, "показ начнётся заново"),
    ("api/ACCEPTANCE.md", 467, "Переразместить"),
    ("api/ACCEPTANCE.md", 468, "Говорить"),
    ("api/contract.js", 23, "alts.some"),
    ("api/contract.js", 34, "schema.enum"),
    ("api/contract.js", 55, "extra === false"),
    ("api/profiles/vms.live.json", 13, '"live"'),
    ("api/profiles/vms.talk.json", 121, '"talk"'),
    ("api/profiles.js", 2645, "LIVE_GRACE_SEC = 60"),
    ("api/profiles.js", 2674, "stub://live/whep/"),
    ("api/profiles.js", 2681, "status: 204"),
    ("api/profiles.js", 2722, "stub://live/talk/"),
    ("api/server.js", 5195, "kinds.profileOf"),
    ("api/server.js", 5559, "vms.live/1"),
    ("api/server.js", 5564, "hTalk.start"),
    ("api/server.js", 7598, "404"),
    ("api/whep-stub.js", 40, "canvas.captureStream"),
    ("api/whep-stub.js", 75, 'error: "busy"'),
    ("api/whep-stub.js", 108, "^Bearer stub-"),
    ("api/whep-stub.js", 113, "answerTalk"),
    (VIDEO + "live.ts", 91, "new RTCPeerConnection"),
    (VIDEO + "live.ts", 141, "fresh.url === door?.url"),
    (VIDEO + "live.ts", 196, "await this.#freshDoor"),
    (VIDEO + "player.ts", 149, "shown.srcObject = stream"),
    (VIDEO + "talk.ts", 86, "answer.status === 500"),
    ("js/video.js", 162, 'get("gateway")'),
    ("js/video.js", 178, "a.door.gateway===door.gateway"),
    ("js/video.js", 226, "liveStart()"),
    ("tests/ui-live.js", 181, "шлюз из Location"),
    ("tests/ui-view.js", 118, "stub.busy = false"),
    ("tests/harness.js", 298, 'n.startsWith("feature:")'),
    ("tests/harness.js", 567, "ConsolemContract.problems"),
    ("tests/ui-kinds.js", 79, "lv.sess?.door.whepUrl"),
)
COMMON = {
    "api/openapi.json", "api/BACKEND.md", "api/TESTS.md", "api/ACCEPTANCE.md",
    "api/profiles.js", "api/whep-stub.js", "js/video.js", VIDEO + "video.test.ts",
}
LIVE_FILES = {
    VIDEO + name for name in ("live.ts", "player.ts", "ngp-ws.ts")
} | {UI[0], "tests/api-devices.js", "tests/api-cluster.js", "tests/ui-kinds.js"}
TALK_FILES = {VIDEO + "talk.ts", VIDEO + "ngp-ws-talk.ts", UI[1], "tests/api-view.js"}
PROFILE = "api/profiles/vms."
FIXTURE = "api/fixtures/demo.json"
OPERATIONS_UI = {
    "cards/vms.camera.js", "js/journal.js",
    "webui/src/sections/journal/EventPanel.tsx", "webui/src/form/frame/LiveVideo.tsx",
    CAMERA + "index.ts", CAMERA + "GenTab.tsx", CAMERA + "frame/LiveFrame.tsx",
    CAMERA + "streams/VidTab.tsx", VIEW + "VideoFrame.tsx",
}
NEW_FILES = {
    VIDEO + "ngp-ws.ts", VIDEO + "ngp-ws-talk.ts",
    PROFILE + "live.2.json", PROFILE + "talk.2.json",
}
GENERATED_FILES = {
    "api/openapi.js", "webui/src/core/api/gen/contract.schemas.ts",
    "webui/src/core/api/gen/contract.ts", "api/fixture.js",
    "api/profiles/vms.live.md", "api/profiles/vms.talk.md",
    "api/fixtures/one-domain.json", "api/fixtures/large.json",
}
REF = re.compile(r"\b([CBM])/([^\s`]+?):([1-9]\d*)(?:-([1-9]\d*))?(?=`)")


@lru_cache(maxsize=None)
def lines(prefix, path):
    return (SOURCE[prefix] / path).read_text(encoding="utf-8").splitlines()


def git(*args):
    return subprocess.check_output(
        ["git", "--no-optional-locks", "-C", str(SOURCE["C"]), *args], text=True
    ).strip()


def summary_of(line):
    return line.strip()[:180].rstrip() or "(пустая строка)"


def file_variants(mode):
    media, own = ("live", LIVE_FILES) if mode == "L" else ("talk", TALK_FILES)
    base = COMMON | own
    profile = PROFILE + media
    subject = {FIXTURE, "api/server.js"}
    talk_button = {VIEW + "ViewTab.tsx"} if mode == "T" else set()
    return {
        "KIND": base | {profile + ".json"},
        "PROFILE": base | subject | {profile + ".2.json"} | talk_button,
        "FEATURE": base | {FIXTURE} | talk_button,
        "OPERATION": (
            base | subject | {profile + ".json", "tools/check_api.py", "api/SETUP-UI.md"}
            | (OPERATIONS_UI if mode == "L" else talk_button)
        ),
    }


def matches_object(schema, body):
    """Подмножество схем для примеров закрытого объекта, без запуска проверяющего кода consolem."""
    required = set(schema["required"])
    if not required <= body.keys():
        return False
    properties = schema["properties"]
    if schema.get("additionalProperties") is False and body.keys() - properties.keys():
        return False
    for key in properties.keys() & body.keys():
        field, value = properties[key], body[key]
        if field["type"] == "string" and not isinstance(value, str):
            return False
        if "enum" in field and value not in field["enum"]:
            return False
        if field.get("format") == "date-time" and not re.fullmatch(
            r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)", value
        ):
            return False
    return True


def schema_examples(name, current):
    """Проверяем именно совместимость формы. Реквизиты сокета здесь иллюстративны."""
    url = "whepUrl" if name == "LiveResult" else "url"
    tagged = deepcopy(current)
    tagged["properties"]["kind"] = {"type": "string", "enum": ["whep"], "default": "whep"}
    ws = deepcopy(current)
    ws["properties"].pop(url)
    ws["properties"].update({
        "kind": {"type": "string", "enum": ["ngp-ws"]},
        "wsUrl": {"type": "string"},
    })
    ws["required"] = ["kind", "wsUrl", "token", "expiresAt"]
    credentials = {"token": "example", "expiresAt": "2026-12-15T05:00:00Z"}
    old = {url: "https://example.invalid/whep/1", **credentials}
    socket = {"kind": "ngp-ws", "wsUrl": "wss://example.invalid/ws", **credentials}
    return (tagged, ws), {
        "прежняя": (old, True, 1),
        "прежняя с подписью": ({**old, "gateway": "gw"}, True, 1),
        "явная WHEP": ({**old, "kind": "whep"}, False, 1),
        "дверь WS": (socket, False, 1),
        "смешанная": ({**socket, **old}, False, 0),
        "WS без метки": ({k: v for k, v in socket.items() if k != "kind"}, False, 0),
        "WS без адреса": ({k: v for k, v in socket.items() if k != "wsUrl"}, False, 0),
        "неизвестный вид": ({**socket, "kind": "other"}, False, 0),
        "неверный срок": ({**socket, "expiresAt": "later"}, False, 0),
    }


def main():
    errors, counts = [], {}
    note = NOTE.read_text(encoding="utf-8")

    def check(ok, message):
        if not ok:
            errors.append(message)

    pinned = dict(
        line.split("=", 1) for line in lines("B", "api/PIN") if "=" in line
    )
    head = git("rev-parse", "HEAD")
    check(head.startswith(pinned["commit"]), f"HEAD consolem {head} отличается от api/PIN")
    check(not git("status", "--porcelain"), "рабочее дерево consolem изменено")
    check(f'consolem: "{pinned["commit"]}"' in lines("B", "tests/acceptance/manifest.yaml")[2],
          "пин в манифесте отличается")
    data = (SOURCE["C"] / "api/openapi.json").read_bytes()
    spec = json.loads(data)
    version = spec["info"]["version"]
    check(version == pinned["version"], "версия OpenAPI отличается")
    check(hashlib.sha256(data).hexdigest() == pinned["openapi_sha256"], "SHA-256 OpenAPI отличается")
    print(f"consolem {head}, OpenAPI {version}")

    for name, (method, path, status, schema_name) in CHECKED_METHODS.items():
        op = spec["paths"][path][method]
        response_schema = op["responses"][status].get("content", {}).get("application/json", {}).get("schema", {})
        want = f"#/components/schemas/{schema_name}" if schema_name else None
        check(op["operationId"] == name and response_schema.get("$ref") == want, name)
        print(f"операция {name}: {method.upper()} {path} → {status} {schema_name or 'без тела'}")

    schemas = spec["components"]["schemas"]
    counts["DOORS"] = len(SCHEMAS)
    counts["SCHEMA"] = 0
    for name in SCHEMAS:
        current = schemas[name]
        check(current["additionalProperties"] is False, f"схема {name} должна быть закрытой")
        print(f"{name}: обязательные {', '.join(current['required'])}; поля "
              + ", ".join(f"{f} ({s.get('format', s['type'])})" for f, s in current["properties"].items()))
        branches, examples = schema_examples(name, current)
        for label, (body, old_expected, branch_count) in examples.items():
            old = matches_object(current, body)
            new = sum(matches_object(branch, body) for branch in branches)
            check((old, new) == (old_expected, branch_count), f"форма {name}: {label}")
            print(f"  {label}: прежняя схема {'да' if old else 'нет'}, совпавших ветвей новой {new}")
        counts["SCHEMA"] += len(examples)
    for mode in ("L", "T"):
        for label, paths in file_variants(mode).items():
            counts[f"F_{label}_{mode}"] = len(paths)
            for path in paths - NEW_FILES:
                check((SOURCE["C"] / path).is_file(), f"файл оценки отсутствует: {path}")
            print(f"файлы {label}/{mode}: {len(paths)} — " + ", ".join(sorted(paths)))
    print("за пределом оценки: генерация и сборка — " + ", ".join(sorted(GENERATED_FILES)))

    found = {}
    pattern = re.compile(r'(?m)^  test\("([^"\n]+)"')
    for file in sorted({path for path, _ in API_CASES}):
        body = "\n".join(lines("C", file))
        declarations = list(pattern.finditer(body))
        for i, match in enumerate(declarations):
            end = declarations[i + 1].start() if i + 1 < len(declarations) else len(body)
            start = match.start()
            for (path, prefix), expected in API_CASES.items():
                if file != path or not match[1].startswith(prefix):
                    continue
                key = (file, prefix)
                check(key not in found, f"повтор теста: {key}")
                found[key] = body.count("\n", 0, start) + 1
                for needle in expected:
                    check(needle in body[start:end], f"тест {key}: отсутствует {needle}")
                print(f"строка API C/{file}:{found[key]} — {match[1]}")
    check(found.keys() == API_CASES.keys(), "не все прямые строки API найдены")
    counts["API"] = len(found)
    tests_md = "\n".join(lines("C", "api/TESTS.md"))
    documented = re.findall(r"(?m)^\| `(ui-(?:live|view)\.js)` \| (\d+) \|", tests_md)
    check({f"tests/{name}" for name, _ in documented} == set(UI), "строки UI в TESTS.md")
    counts["UI"] = len(documented)
    print("сценарии UI (числа из TESTS.md): " + ", ".join(f"{name} — {n}" for name, n in documented))

    places = re.findall(r"(?m)^\| (P\d+)\.", note)
    check(set(places) == PLAYER.keys() and len(places) == len(PLAYER), "строки плееров")
    counts["PLACES"] = len(places)
    cases = re.findall(r"(?m)^\| ((?:API|UI)-\d+) \|", note)
    check(len(set(cases)) == len(cases) and any(c.startswith("API") for c in cases)
          and any(c.startswith("UI") for c in cases), "группы проверок")
    counts["CASES"] = len(cases)
    print("группы проверок: " + ", ".join(cases))

    anchors = ANCHORS + tuple(PLAYER.values())
    counts["ANCHORS"] = len(anchors)
    for path, line, needle in anchors:
        value = lines("C", path)[line - 1]
        check(needle in value, f"C/{path}:{line}: отсутствует {needle}")
        print(f"опора C/{path}:{line}: {summary_of(value)}")
    for path, line, needle in (
        ("docs/dev-notes/контракт-3.7-превью.md", 38, "Харнесс также сверяет"),
        ("docs/dev-notes/ngp-ответы-3.7.md", 114, "WebSocket `/ws`"),
    ):
        check(needle in lines("M", path)[line - 1], f"M/{path}:{line}: отсутствует {needle}")
        print(f"опора M/{path}:{line}: {summary_of(lines('M', path)[line - 1])}")
        counts["ANCHORS"] += 1

    refs = list(REF.finditer(note))
    for match in refs:
        prefix, path, start, end = match.groups()
        try:
            file_lines = lines(prefix, path)
        except FileNotFoundError:
            errors.append(f"файл отсутствует: {match[0]}")
            continue
        lo, hi = int(start), int(end or start)
        if not 1 <= lo <= hi <= len(file_lines):
            errors.append(f"вне файла: {match[0]}")
            continue
        print(f"ссылка {match[0]}: {summary_of(file_lines[lo - 1])}")
    counts["REFS"] = len(refs)

    for key, value in counts.items():
        print(f"{key}={value}")
    for error in errors:
        print(f"РАСХОЖДЕНИЕ: {error}")
    print(f"DIFF={len(errors)}")
    return bool(errors)


if __name__ == "__main__":
    raise SystemExit(main())
