"""Список тестов 3.7, сравнение прогонов образца и проверка ссылок заметки."""

import argparse
from ast import literal_eval
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from functools import cache
from pathlib import Path
import json
import re
import runpy
import subprocess
import sys

WORK = Path(__file__).resolve().parent
ROOT = WORK.parents[2]
CONSOLEM = ROOT.parent / "consolem"
BASELINE = "simulate_caps.p4-plan.5f6ebe4c.out.txt"
VARIANTS = {
    "live": ("startUnitLive", "moveUnitLive"),
    "live-talk": ("startUnitLive", "moveUnitLive", "startUnitTalk"),
}
PIN = "5f6ebe4c"
NOTE = ROOT / "docs/dev-notes/контракт-3.7-превью.md"

# Опоры понятий, которые нельзя проверить одной схемой или строкой отчёта.
ANCHORS = (
    ("api/BACKEND.md", 243, "всего 21 офер"),
    ("api/BACKEND.md", 244, "не позже конца `grace`"),
    ("api/BACKEND.md", 245, "`params.labels`"),
    ("api/BACKEND.md", 246, "`params.url`"),
    ("api/BACKEND.md", 248, "Access-Control-Expose-Headers: Location"),
    ("api/BACKEND.md", 249, "выдаёт только стенд"),
    ("api/BACKEND.md", 252, "`journal.event`"),
    ("api/BACKEND.md", 254, "Занятость"),
    ("api/BACKEND.md", 608, "Нет его и у `vms.live/1`, `vms.talk/1`"),
    ("api/TESTS.md", 80, "Сверки слоя теста с `x-layer` нет"),
    ("api/TESTS.md", 121, "у `vms.talk/1` свой слой"),
    ("api/openapi.json", 7507, "503 UPSTREAM_UNAVAILABLE"),
    ("api/openapi.json", 7566, "нужно право admin на камеру"),
    ("api/openapi.json", 7621, "params.reason: refused"),
    ("api/openapi.json", 21004, "Пути без источника система не объявляет"),
    ("api/server.js", 5195, "field: \"/kind\""),
    ("api/profiles.js", 2645, "LIVE_GRACE_SEC = 60"),
    ("api/profiles.js", 2674, "stub://live/whep/"),
    ("api/profiles.js", 2722, "stub://live/talk/"),
    ("api/whep-stub.js", 71, "status: 201"),
    ("tests/api-devices.js", 493, 'other.body.params.labels, []'),
    ("tests/api-devices.js", 498, 'back.body.params.labels, ["public-address"]'),
    ("tests/api-devices.js", 500, "advance(61)"),
    ("tests/api-cluster.js", 96, "SERVER_OFFLINE"),
    ("tests/api-cluster.js", 109, "whepUrl"),
    ("tests/api-view.js", 27, '!("whepUrl" in t)'),
    ("tests/api-view.js", 31, 'params.reason, "refused"'),
    ("tests/harness.js", 337, 'n.startsWith("implements:")'),
    ("tests/harness.js", 481, "waived.add"),
    ("tests/ui-live.js", 170, "window.fetch = async"),
    ("tests/ui-live.js", 180, '=== "Bearer real"'),
    ("tests/ui-view.js", 109, "a=sendonly"),
    ("tools/check_webui.py", 63, "/backend/?selftest"),
    ("js/video.js", 178, "a.door.gateway===door.gateway"),
    ("webui/src/core/video/live.ts", 141, "fresh.url === door?.url"),
    ("webui/src/core/video/whep.ts", 40, 'res.headers.get("Location")'),
    ("webui/src/cards/vms.camera/index.ts", 14, 'can("startUnitLive")'),
    ("webui/src/cards/vms.camera/view/ViewTab.tsx", 47, '"vms.talk/1"'),
    ("webui/src/form/frame/LiveVideo.tsx", 34, "allowed && !offline"),
)
START = re.compile(r'^[ \t]*test\("((?:[^"\\]|\\.)*)",', re.M)
DIRECT = re.compile(r'startUnitLive|moveUnitLive|startUnitTalk|/live[\x60"/]|/talk[\x60"/]')
RELATED = re.compile(r'vms\.(?:live|talk)/1')
REFERENCE = re.compile(r'\b([CB])/([\w./-]+):(\d+)(?:[-–](\d+))?')
REPORT_ROW = re.compile(r"^(PASS|FAIL|SKIP)  (.*)$", re.M)


@cache
def read(path):
    return path.read_text(encoding="utf-8")


def output_path(variant):
    return WORK / f"simulate_caps.p37-{variant}.{PIN}.out.txt"


def simulate(variant):
    args_of = runpy.run_path(str(WORK / "simulate_caps_rebaseline_5f6ebe4c.py"))["args_of"]
    args = args_of(str(WORK / BASELINE))
    args[args.index("--ops") + 1] += "," + ",".join(VARIANTS[variant])
    target = output_path(variant).relative_to(ROOT)
    result = subprocess.run(
        [sys.executable, str(WORK / "simulate_caps.py"), *args, "--out", str(target)],
        cwd=ROOT, check=True, stdout=subprocess.PIPE, text=True,
    )
    print(result.stdout.splitlines()[0], flush=True)


def inventory():
    """Читает объявления выбранных тестов и применяет правила слоя из harness.js."""
    rows = []
    for path in sorted((CONSOLEM / "tests").glob("api-*.js")):
        source = read(path)
        matches = list(START.finditer(source))
        if not matches:
            continue
        head = source[:matches[0].start()]
        default = re.search(r'fileLayer\("([^"]+)"\)', head)
        prefix_table = re.search(r'prefixLayers\(\[(.*?)\]\)', head, re.S)
        prefixes = re.findall(r'\["([^"]+)",\s*"([^"]+)"\]', prefix_table[1]) if prefix_table else []
        for i, match in enumerate(matches):
            # Хвост между двумя test() может содержать комментарий к следующему тесту.
            end = matches[i + 1].start() if i + 1 < len(matches) else len(source)
            start_line = source.count("\n", 0, match.start()) + 1
            body = source[match.end():end]
            declaration = re.search(r'^\s*\}, \{ needs: \[([^\]]*)\](.*?)\}\);', body, re.M)
            if not declaration:
                continue
            name = json.loads('"' + match[1] + '"')
            needs = re.findall(r'"([^"]+)"', declaration[1])
            explicit = re.search(r'layer: "([^"]+)"', declaration[2])
            since = re.search(r'since: "([^"]+)"', declaration[2])
            layer = explicit[1] if explicit else next(
                (layer for prefix, layer in prefixes if name.startswith(prefix)),
                default[1] if default else "",
            )
            if layer.startswith("profile:"):
                needs.append(layer + (f"@{since[1]}" if since else ""))
            direct = any(DIRECT.search(n) for n in needs) or bool(DIRECT.search(body[:declaration.start()]))
            if not direct and not RELATED.search(name + " " + " ".join(needs)):
                continue
            rows.append((path.name, start_line, name, layer, needs, direct))
    return rows


def parsed_report(path, test_names):
    source = read(path)
    counts = Counter()
    occurrences = Counter()
    states = {}
    for status, row in REPORT_ROW.findall(source):
        counts[status] += 1
        row = re.sub(r"^\[[^\]]+\] ", "", row)
        name = next((name for name in test_names if row == name or row.startswith(name + " — ")), None)
        title = name or row.split(" — ", 1)[0]
        # Названия со своим « — » могут начинаться одинаково. Порядок строк
        # в полном прогоне одного пина сохраняется при смене возможностей.
        occurrences[title] += 1
        states[title, occurrences[title]] = status
    return source, counts, states


def audit(note, rows):
    errors = []
    refs = REFERENCE.findall(note)
    for path, line, part in ANCHORS:
        actual = read(CONSOLEM / path).splitlines()[line - 1]
        if part not in actual:
            errors.append(f"опора C/{path}:{line}: ожидали {part!r}")
    for origin, name, first, last in refs:
        path = (CONSOLEM if origin == "C" else ROOT) / name
        lo, hi = int(first), int(last or first)
        if not path.is_file():
            errors.append(f"нет файла {origin}/{name}")
            continue
        lines = read(path).splitlines()
        if not 1 <= lo <= hi <= len(lines):
            errors.append(f"диапазон {origin}/{name}:{lo}-{hi} вне файла")
            continue
        print(f"{origin}/{name}:{lo}" + (f"-{hi}" if lo != hi else "") + f" — {lines[lo - 1].strip()[:180]}")
    for file, line, name, layer, needs, _ in rows:
        entry = next((s for s in note.splitlines() if s.startswith("|") and f"C/tests/{file}:{line}`" in s), "")
        if not all(field in entry for field in (name, f"`{layer}`", *(f"`{n}`" for n in needs))):
            errors.append(f"таблица C/tests/{file}:{line}")
    return errors, len(refs), len(set(refs))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--simulate", action="store_true", help="повторить оба прогона перед аудитом")
    args = parser.parse_args()
    revision = subprocess.check_output(["git", "-C", str(CONSOLEM), "rev-parse", "HEAD"], text=True).strip()
    pin = dict(row.split("=", 1) for row in read(ROOT / "api/PIN").splitlines())
    if not revision.startswith(PIN) or not revision.startswith(pin["commit"]):
        sys.exit(f"Нужен пин {PIN}, получен {revision}")
    if args.simulate:
        with ThreadPoolExecutor(max_workers=len(VARIANTS)) as pool:
            list(pool.map(simulate, VARIANTS))

    rows = inventory()
    names = {row[2] for row in rows}
    direct = [row for row in rows if row[-1]]
    calls = Counter()
    print("Тесты (слой, итоговый needs):")
    for file, line, name, layer, needs, is_direct in rows:
        print(f"  {file}:{line} | {name} | {layer} | {', '.join(needs)}")
        if is_direct:
            calls[file] += 1
    print(f"Прямых тестов {len(direct)} ({dict(calls)}), связанных с профилями {len(rows) - len(direct)}.")

    openapi = json.loads(read(CONSOLEM / "api/openapi.json"))
    feature_enum = openapi["components"]["schemas"]["Feature"]["enum"]
    print(f"Feature для путей live/talk: {sorted(set(feature_enum) & {'live', 'talk', 'vms.live/1', 'vms.talk/1', *VARIANTS['live-talk']})}")
    for path in ("/units/{uid}/live", "/units/{uid}/talk"):
        item = openapi["paths"][path]
        for method, op in item.items():
            if method == "x-layer":
                continue
            body = op.get("requestBody", {}).get("content", {}).get("application/json", {}).get("schema", {}).get("$ref", "—")
            print(f"{method.upper()} {path} {op['operationId']} {item['x-layer']} {body} -> {', '.join(op['responses'])}")
    for name in ("LiveRequest", "LiveResult", "LiveMove", "TalkResult"):
        schema = openapi["components"]["schemas"][name]
        print(f"{name}: обязательные {', '.join(schema['required'])}; все {', '.join(schema['properties'])}")
    for key in ("live", "talk"):
        profile = json.loads(read(CONSOLEM / f"api/profiles/vms.{key}.json"))
        print(f"{profile['id']} {profile['version']}: версий {len(profile['changes'])}; свойств {len(profile['properties'])}; apis {profile['apis']}")
    fixture = json.loads(read(CONSOLEM / "api/fixtures/one-domain.json"))
    for kind in ("camera", "stream", "spk"):
        print(f"one-domain {kind}: видов {sum(x['kind'] == kind for x in fixture['kinds'])}, объектов {sum(u['kind'] == kind for u in fixture['units'])}")

    problems = []
    base_source, _, baseline = parsed_report(WORK / BASELINE, names)
    base_ops = literal_eval(re.search(r'; ops=(\[.*?\]);', base_source)[1])
    base_settings = base_source.splitlines()[0].split("; features=", 1)[1], base_source.splitlines()[1]
    print("Прогоны и изменения к базе 4:")
    for label, path in (("база", WORK / BASELINE), *((v, output_path(v)) for v in VARIANTS)):
        source, counts, states = parsed_report(path, names)
        ops = literal_eval(re.search(r'; ops=(\[.*?\]);', source)[1])
        settings = source.splitlines()[0].split("; features=", 1)[1], source.splitlines()[1]
        delta = [(baseline[k], states[k], k[0]) for k in baseline.keys() & states.keys() if baseline[k] != states[k]]
        changes = Counter((a, b) for a, b, _ in delta)
        summary = f"PASS {counts['PASS']}, FAIL {counts['FAIL']}, SKIP {counts['SKIP']}"
        print(f"  {label}: операций {len(ops)}, {summary}; изменений статуса {len(delta)}")
        if ops != base_ops + list(VARIANTS.get(label, ())) or settings != base_settings:
            problems.append(f"{label}: параметры прогона")
        if f"rev={PIN};" not in source or f"# строк {summary};" not in source or not source.splitlines()[-1].startswith("RESULT "):
            problems.append(f"{label}: пин, счётчики или конец отчёта")
        if tuple(states) != tuple(baseline) or not {(name, 1) for name in names} <= states.keys():
            problems.append(f"{label}: набор строк отчёта")
        if label != "база":
            expected = {name for _, _, name, _, needs, is_direct in rows if is_direct and "startUnitTalk" not in needs}
            if set(delta) != {("SKIP", "PASS", name) for name in expected}:
                problems.append(f"{label}: переходы статусов строк")
        print("    " + ", ".join(f"{a} → {b}: {n}" for (a, b), n in sorted(changes.items())))
        for a, b, name in sorted(delta):
            print(f"    {a} → {b} | {name}")
        for file, line, name, _, _, _ in rows:
            print(f"    {file}:{line}: {states.get((name, 1), 'нет строки')}")
        for marker in ("Каждая объявленная операция", "Ответы соответствуют", "LAYER API видео", "LAYER vms.talk/1"):
            print("    " + next((s for s in source.splitlines() if marker in s), f"нет строки {marker}"))
        if label == "live-talk" and not re.search(r'^(?:SKIP  .*Разговор: адрес.* — система не умеет: implements:vms.talk/1)$', source, re.M):
            problems.append(f"{label}: причина SKIP разговора")

    errors, refs, unique = audit(read(NOTE), rows)
    problems.extend(errors)
    for problem in problems:
        print(f"РАСХОЖДЕНИЕ: {problem}")
    print(f"Итог: {len(ANCHORS)} опор, {refs} ссылок ({unique} уникальных), расхождений {len(problems)}.")
    return bool(problems)


if __name__ == "__main__":
    sys.exit(main())
