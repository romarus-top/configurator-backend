#!/usr/bin/env python3
"""Запуск образца и проверка заметки 3.5. Требуется закреплённый consolem."""

import argparse
import ast
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import re
import subprocess
import sys

WORK = Path(__file__).resolve().parent
ROOT = WORK.parents[2]
CONSOLEM = ROOT.parent / "consolem"
PIN = "07362540"
SCAN = ("listArchiveScans", "createArchiveScan", "deleteArchiveScan")
WATCH = ("listArchiveWatches", "createArchiveWatch", "patchArchiveWatch", "deleteArchiveWatch")
RUNS = {"base": (), "scan": SCAN, "watch": SCAN + WATCH}
NOTE = WORK.parent / "контракт-3.5-обход-архива.md"
OLD_BASE = WORK / f"simulate_caps.p34-plan.{PIN}.out.txt"
MATCH = re.compile(r"archive(?:[-_]?(?:scans?|watch(?:es)?|jobs))", re.I)
DECL = re.compile(r'^[ \t]*test\(\s*("(?:[^"\\]|\\.)*")', re.M)
END = re.compile(r"^  \}[ \t]*[),]", re.M)
ROW = re.compile(r"^(PASS|FAIL|SKIP)  (?:\[[^]]+\] )?(.+)$")
GROUPS = {
    "Чтение и признак": ("api-pages.js:29",),
    "Скан": ("api-archive.js:621",),
    "Обход без сохранения": ("api-archive.js:430",),
    "Обход с сохранением": ("api-archive.js:588", "api-archive.js:610"),
}
GROUP_OPS = dict(zip(GROUPS, (
    (SCAN[0], WATCH[0]), SCAN[1:], WATCH[1:], (),
)))
RULE_ROWS = tuple(f"api-automation.js:{line}" for line in (382, 395, 408))
CONTROL_ROWS = {
    "api-read.js:240": "Возможности системы",
    "harness.js:560": "Ответы соответствуют openapi.json",
    "harness.js:587": "Каждая объявленная операция покрыта тестами",
    "harness.js:571": "Неподдержанные операции отвечают 404 NO_ROUTE",
}
ANCHORS = {
    "C/api/BACKEND.md:230": "Создание требует `edit` на камеру",
    "C/api/BACKEND.md:235": "1 событие на 10 минут",
    "C/api/BACKEND.md:585": "&clock=real",
    "C/api/openapi.json:4409": "entity.changed с kind: archiveScan",
    "C/api/openapi.json:15521": "до какого времени записи обход дошёл",
    "C/api/openapi.json:15526": "сколько секунд устройство стёрло",
    "C/api/openapi.json:15744": "том или кусок устройства",
    "C/api/profiles/vms.camera.md:69": "нет поля — доступны",
    "C/api/fixtures/one-domain.json:38734": '"archiveWatches": []',
    "C/api/fixtures/demo.json:41779": '"archiveJobs": false',
    "C/api/profiles.js:688": "db.archiveWatches.filter",
    "C/api/server.js:1380": "forEach(dropScan)",
    "C/api/server.js:1549": "fieldBad(\"detectorKind\"",
    "C/api/server.js:1568": "Math.floor(asked / 600)",
    "C/api/server.js:2798": 'fired.push({ kind: "archiveScan", id })',
    "C/tests/api-pages.js:32": "!ApiTest.can(op)",
    "C/tests/api-archive.js:432": "FX.devices.find",
    "C/tests/api-archive.js:591": "list[0].through",
    "C/tests/api-archive.js:604": "412",
    "C/tests/api-archive.js:615": '["none", null]',
    "C/tests/api-archive.js:628": "env.advance(2)",
    "C/tests/api-archive.js:631": "env.until",
    "C/tests/api-archive.js:635": "7200, 7200, 12",
    "C/tests/api-automation.js:393": "ruleAction:camera.scan",
    "C/tests/api-automation.js:406": "ruleAction:camera.scan",
    "C/tests/api-automation.js:416": "ruleAction:camera.scan",
    "C/tests/api-read.js:243": "FX.reference.capabilities",
    "C/tests/harness.js:205": "sleep(250)",
    "C/tests/harness.js:584": "!called.has(op)",
    "tests/acceptance/manifest.yaml:68": "testClock: {status: excluded",
    "notes/14-архитектура-и-решения.md:118": "вертикального сценария keep:hits",
}


def report_path(name):
    return WORK / f"simulate_caps.p35-{name}.{PIN}.out.txt"


def inputs():
    manifest = (ROOT / "tests/acceptance/manifest.yaml").read_text()
    operations = dict(re.findall(r'^  (\w+): \{([^\n]+)\}$', manifest.split("prototypes:")[0], re.M))
    caps = (ROOT / "internal/caps/caps.go").read_text()
    declared = re.findall(r'"(\w+)"', caps.split("var Declared =")[1].split("}")[0])
    features = re.findall(r'"(\w+)"', caps.split("var Features =")[1].split("}")[0])
    if any(not re.search(r"status: (declared|planned)\b", operations[op]) for op in declared):
        raise ValueError("Объявленная операция вне среза манифеста")
    if any(op in declared for op in SCAN + WATCH):
        raise ValueError("Опорный срез уже включает 3.5")
    return operations, declared, features


def simulate(name, declared, features):
    command = [
        sys.executable, str(WORK / "simulate_caps.py"),
        "--ops", ",".join(declared + list(RUNS[name])),
        "--features", ",".join(features), "--implements", "domain:vms.discovery/1",
        "--rule-catalog", str((WORK / "p34_rule_catalog.json").relative_to(ROOT)),
        "--fixture", "one-domain", "--clock", "real", "--out", str(report_path(name)),
    ]
    output = subprocess.run(command, cwd=ROOT, check=True, capture_output=True, text=True).stdout
    return output.splitlines()[0]


def test_inventory():
    items = {}
    for path in sorted((CONSOLEM / "tests").glob("api-*.js")):
        source = path.read_text()
        layer = re.search(r'ApiTest\.fileLayer\("([^"]+)"\)', source)[1]
        prefix_block = re.search(r'ApiTest\.prefixLayers\(\[(.*?)\]\)', source, re.S)
        prefixes = (re.findall(r'\["([^"]+)",\s*"([^"]+)"\]', prefix_block[1])
                    if prefix_block else [])
        matches = list(DECL.finditer(source))
        for index, match in enumerate(matches):
            start = match.start()
            end = matches[index + 1].start() if index + 1 < len(matches) else len(source)
            body = source[start:end]
            closing = END.search(body)
            if closing:
                line_end = body.find("\n", closing.start())
                if line_end >= 0:
                    body = body[:line_end]
            name = json.loads(match[1])
            needs = re.search(r"needs:\s*\[([^\]]*)\]", body)
            since = re.search(r'since:\s*"([^"]+)"', body)
            explicit_layer = re.search(r'layer:\s*"([^"]+)"', body)
            items[f"{path.name}:{source.count(chr(10), 0, start) + 1}"] = {
                "name": name, "body": body, "source": path.name,
                "needs": re.findall(r'"([^"]+)"', needs[1]) if needs else [],
                "since": since[1] if since else None,
                "layer": explicit_layer[1] if explicit_layer else
                next((value for prefix, value in prefixes if name.startswith(prefix)), layer),
            }
    direct = {key for key, item in items.items()
              if MATCH.search(re.sub(r"^\s*//.*$", "", item["body"], flags=re.M))}
    pages = CONSOLEM / "tests/api-pages.js"
    page_list = pages.read_text().split("async function allPages", 1)[0]
    if MATCH.search(page_list):
        direct.update(key for key, item in items.items()
                      if item["source"] == pages.name and "of LISTS" in item["body"])
    return items, direct


def read_report(path, names):
    lines = path.read_text().splitlines()
    if lines[-1] not in ("RESULT pass", "RESULT fail"):
        raise ValueError(f"Отчёт не завершён: {path}")
    rows = []
    for number, line in enumerate(lines, 1):
        match = ROW.match(line)
        if match:
            status, title = match.groups()
            # Полное имя теста может включать « — ». В отчёте после имени идёт пояснение.
            name = next((name for name in names if title == name or title.startswith(name + " — ")),
                        title.split(" — ", 1)[0])
            rows.append((name, status, number, title))
    return lines[0], rows


def titles(rows):
    return {name: (status, line, title) for name, status, line, title in rows}


def compare(old, new, locations, passed):
    old_keys, new_keys = [row[0] for row in old], [row[0] for row in new]
    if old_keys != new_keys:
        raise ValueError("Порядок или состав строк отчётов различается")
    changed = []
    ratchet = []
    for (name, before, bline, btext), (_, after, aline, atext) in zip(old, new):
        if before != after:
            changed.append((name, before, bline, after, aline))
        if name in passed and (before, btext) != (after, atext):
            ratchet.append((name, before, bline, after, aline))
    print(f"сменили статус: {len(changed)}, строки храповика с изменением: {len(ratchet)}")
    for group, rows in (("статус", changed), ("храповик", ratchet)):
        for name, before, bline, after, aline in rows:
            print(f"  {group} {locations.get(name, 'итог')}: {before}@{bline} → {after}@{aline} | {name}")


def locate(path):
    prefixes = {"C/": CONSOLEM, "W/": WORK, "R/": ROOT,
                "N/": ROOT.parent / "configurator-backend",
                "W2C/": ROOT.parent / "server-vms-course"}
    for prefix, root in prefixes.items():
        if path.startswith(prefix):
            return root / path.removeprefix(prefix)
    return ROOT / path


def audit_refs(note):
    errors = []
    cache = {}

    def read(path):
        if path not in cache:
            cache[path] = path.read_text().splitlines()
        return cache[path]

    for ref, expected in ANCHORS.items():
        path, line = ref.split(":")
        lines = read(locate(path))
        if expected not in lines[int(line) - 1]:
            errors.append(f"Опора {ref}: ожидалось {expected!r}")

    refs = set(re.findall(r"`((?:(?:C|W|R|N|W2C)/)?[^\s`():]+\.[a-z]+):(\d+)(?:-(\d+))?`", note))
    print("\nСсылки заметки")
    for name, first, last in sorted(refs):
        try:
            lines = read(locate(name))
            start, end = int(first), int(last or first)
            if not 1 <= start <= end <= len(lines):
                raise ValueError("строки вне файла")
            print(f"  {name}:{first}{'-' + last if last else ''} | {lines[start - 1].strip()[:180]}")
        except (OSError, ValueError) as error:
            errors.append(f"{name}:{first}: {error}")
    print(f"Опор: {len(ANCHORS)}, ссылок: {len(refs)}, расхождений ссылок и опор: {len(errors)}")
    return errors


def audit(operations, declared, features, inventory_only):
    items, direct = test_inventory()
    grouped = set().union(*GROUPS.values())
    errors = []
    if grouped != direct:
        errors.append(f"Инвентарь и нарезка расходятся: {sorted(grouped ^ direct)}")
    spec = json.loads((CONSOLEM / "api/openapi.json").read_text())
    schemas = spec["components"]["schemas"]
    routes = {op["operationId"]: (method, path, op)
              for path, methods in spec["paths"].items()
              for method, op in methods.items()
              if isinstance(op, dict) and op.get("operationId") in SCAN + WATCH}
    print(f"Скан: {len(SCAN)}, обход: {len(WATCH)}, операций в OpenAPI: {len(routes)}")
    for op, (method, path, spec_op) in routes.items():
        print(f"  {op} {method.upper()} {path} | {', '.join(spec_op['responses'])}")
    models = [name for name in schemas if name.startswith(("ArchiveScan", "ArchiveWatch"))]
    print(f"Схем: {len(models)}")
    for name in models:
        model = schemas[name]
        required = model.get("required", [])
        optional = [key for key in model["properties"] if key not in required]
        print(f"  {name}: обязательны {', '.join(required) or '—'} | прочие {', '.join(optional) or '—'}")
    statuses = Counter(re.search(r"status: ([\w-]+)", entry)[1] for entry in operations.values())
    print(f"Манифест: {dict(statuses)}")
    print(f"Срезы: {', '.join(f'{name} {len(declared) + len(extra)}' for name, extra in RUNS.items())}")
    stage_features = sorted({need.removeprefix("feature:") for key in direct
                             for need in items[key]["needs"] if need.startswith("feature:")})
    clocks = sum("clock" in items[key]["needs"] for key in direct)
    optional_clocks = sum("env.frozen" in items[key]["body"] for key in direct)
    print(f"Строк этапа: {len(direct)}, needs clock: {clocks}, ветка env.frozen: {optional_clocks}")
    print(f"Features этапа: {stage_features}, унаследованы: {features}")
    for key in sorted(direct | set(RULE_ROWS)):
        item = items[key]
        print(f"  {key} | {item['layer']} | {item['since'] or '—'} | "
              f"{', '.join(item['needs']) or '—'} | {item['name']}")
    for group, keys in GROUPS.items():
        print(f"{group}: тестов {len(keys)}, новых операций {len(GROUP_OPS[group])}")
    print(f"Без обхода: {len(SCAN)} операции, строк {sum(len(GROUPS[g]) for g in tuple(GROUPS)[:2])}")
    for fixture in ("one-domain", "demo"):
        data = json.loads((CONSOLEM / "api/fixtures" / f"{fixture}.json").read_text())
        units = data["units"]
        counts = {
            "archiveScans": len(data["archiveScans"]),
            "archiveWatches": len(data["archiveWatches"]),
            "archiveJobs:false": sum(u.get("status", {}).get("observed", {}).get("archiveJobs") is False for u in units),
            "storage (units)": sum(u["kind"] == "storage" for u in units),
            "storage (kinds)": sum(k["kind"] == "storage" for k in data["kinds"]),
        }
        print(f"{fixture}: {counts}")
        for task in data["archiveScans"]:
            print(f"  скан {task['id']} | {task['state']} | {task['result']}")
    if inventory_only:
        return errors

    names = sorted({item["name"] for item in items.values()}, key=lambda name: (-len(name), name))
    passed = set((ROOT / "tests/acceptance/passed-3.4.txt").read_text().splitlines())
    locations = {item["name"]: key for key, item in items.items()}
    locations.update({name: key for key, name in CONTROL_ROWS.items() if key.startswith("harness")})
    reports = {}
    print("\nПрогоны")
    for label, path in [("p34", OLD_BASE), *((name, report_path(name)) for name in RUNS)]:
        header, rows = read_report(path, names)
        reports[label] = rows
        counts = Counter(row[1] for row in rows)
        found = set(ast.literal_eval(header.split("; ops=")[1].split("; features=")[0]))
        print(f"{path.name}: операций {len(found)}, строк {len(rows)}, "
              + ", ".join(f"{key} {counts[key]}" for key in ("PASS", "FAIL", "SKIP")))
        if label == "p34":
            print(f"  операции относительно base: +{sorted(found - set(declared))}, −{sorted(set(declared) - found)}")
            continue
        if found != set(declared).union(RUNS[label]) or f"rev={PIN};" not in header or "fixture=one-domain; clock=real" not in header:
            errors.append(f"Параметры прогона расходятся: {label}")
        if ast.literal_eval(header.split("; features=")[1].split("; ruleFeatures=")[0]) != features:
            errors.append(f"Features прогона расходятся: {label}")
    for before, after in (("p34", "base"), ("base", "scan"), ("scan", "watch"), ("base", "watch")):
        print(f"{before} → {after}: ", end="")
        compare(reports[before], reports[after], locations, passed)

    snapshots = {label: titles(rows) for label, rows in reports.items()}
    coverage = CONTROL_ROWS["harness.js:587"]
    uncovered = {
        label: set(snapshots[label][coverage][2].partition("без тестов: ")[2].split(", ")) - {""}
        for label in RUNS
    }
    for before, after in (("base", "scan"), ("scan", "watch")):
        added = sorted(uncovered[after] - uncovered[before])
        print(f"{before} → {after}: новых маршрутов без тестов {len(added)}: {', '.join(added) or '—'}")
    print("\nЦелевые строки и проверки храповика")
    note = NOTE.read_text()
    for key in sorted(direct | set(RULE_ROWS) | CONTROL_ROWS.keys()):
        name = items[key]["name"] if key in items else CONTROL_ROWS[key]
        print(f"{key} | в храповике {'да' if name in passed else 'нет'}")
        shown = []
        for label in RUNS:
            status, line, title = snapshots[label][name]
            shown.append(status)
            print(f"  {label}:{line}: {status} {title[:230]}")
        if key in direct and not any(
            f"`C/tests/{key}`" in line and f"| {' / '.join(shown)} |" in line
            for line in note.splitlines()
        ):
            errors.append(f"Статусы строки в таблице заметки расходятся: {key}")

    errors.extend(audit_refs(note))
    return errors


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--simulate", action="store_true", help="прогнать три среза")
    parser.add_argument("--inventory", action="store_true", help="только инвентарь, без отчётов и заметки")
    args = parser.parse_args()
    if subprocess.check_output(["git", "-C", str(CONSOLEM), "rev-parse", "--short=8", "HEAD"], text=True).strip() != PIN:
        raise ValueError("Нужен пин " + PIN)
    operations, declared, features = inputs()
    if args.simulate:
        with ThreadPoolExecutor(max_workers=len(RUNS)) as pool:
            for line in pool.map(lambda name: simulate(name, declared, features), RUNS):
                print(line)
        return
    errors = audit(operations, declared, features, args.inventory)
    for error in errors:
        print("РАСХОЖДЕНИЕ:", error)
    print(f"Расхождений: {len(errors)}")
    if errors:
        sys.exit(1)


if __name__ == "__main__":
    main()
