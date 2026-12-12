#!/usr/bin/env python3
"""Инвентаризация и самопроверка заметки о журнале на закреплённом consolem."""
import argparse
import ast
from collections import Counter, defaultdict
from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[3]
C = ROOT.parent / "consolem"
W = Path(__file__).resolve().parent
NOTE = W.parent / "контракт-4-журнал.md"
MANIFEST = ROOT / "tests/acceptance/manifest.yaml"
BRIEF = ROOT.parent / "configurator-backend/.agent-runs/briefs/ngp-p4.md"
PIN = "07362540"
PREVIOUS = W / f"simulate_caps.p35-base.{PIN}.out.txt"
STAGE = ("listJournal", "exportJournal", "listJournalKinds")
RUNS = ("base", "stage", "audit")
STATUS = re.compile(r"^(PASS|FAIL|SKIP)  (.+)$")
TEST = re.compile(r'^  (test|posTest|kindTest)\(("(?:\\.|[^"\\])*"),', re.M)
MARKER = re.compile(r"/journal(?:[/`?\s\"]|$)|listJournal\w*|journal(?:Audit|Search)|\b(?:LISTS|journalOf|SECTION_OPS)\b")
PATHS = {"/journal", "/journal/kinds", "/journal/export", "/journal/facets"}
REQUIRED = {"api-journal.js:53", "api-journal.js:115"}
AFTER_STAND = {"api-pages.js:29", "api-read.js:155", "api-storage.js:547", "api-view.js:52"}
# api-read.js:298 и :384 ждут 18 или 2018 записей и исходные ID набора (C/tests/api-read.js:13, :301-303, :388):
# журнал NGP на стенде этому не совпадёт — решает владелец (ревью координатора 2026-12-12)
OWNER = {"api-journal.js:192", "api-read.js:298", "api-read.js:384"}
PARTS = {
    "listJournal": {"api-journal.js:53", "api-read.js:298", "api-read.js:384", "api-pages.js:29"},
    "listJournalKinds": {"api-journal.js:115"},
    "exportJournal": {"api-journal.js:192"},
}
ANCHORS = [
    ("tests/acceptance/manifest.yaml", 60, "listJournal:"),
    ("tests/acceptance/manifest.yaml", 61, "owner-pending"),
    ("tests/acceptance/manifest.yaml", 62, "exportJournal:"),
    ("tests/acceptance/manifest.yaml", 63, "listJournalKinds:"),
    ("prompts/разработка-бакенда-конфигуратора.md", 166, "4 Журнал"),
    ("C/api/BACKEND.md", 188, "withheldCount"),
    ("C/api/BACKEND.md", 195, "UnitKind.events"),
    ("C/api/BACKEND.md", 196, "`offset` необязателен"),
    ("C/api/BACKEND.md", 197, "`jexport`"),
    ("C/api/BACKEND.md", 198, "с 0.14.0 обязателен у каждой записи"),
    ("C/api/BACKEND.md", 295, "просроченный или чужой — `422 INVALID_CURSOR`"),
    ("C/api/BACKEND.md", 559, "`listJournal`"),
    ("C/api/openapi.json", 2901, '"listJournal"'),
    ("C/api/openapi.json", 2936, "возможностью journalAudit"),
    ("C/api/openapi.json", 3112, "Только с возможностью journalSearch"),
    ("C/api/openapi.json", 3132, "422 INVALID_CURSOR"),
    ("C/api/openapi.json", 3135, "по occurredAt, если он есть, иначе по at"),
    ("C/api/openapi.json", 3140, '"listJournalFacets"'),
    ("C/api/openapi.json", 3325, '"exportJournal"'),
    ("C/api/openapi.json", 3330, "UTF-8 с BOM"),
    ("C/api/openapi.json", 3534, '"listJournalKinds"'),
    ("C/api/openapi.json", 10863, '"actor"'),
    ("C/api/openapi.json", 12292, "Нет права на операцию (403)"),
    ("C/api/server.js", 909, "права на журнал не проверяет"),
    ("C/api/server.js", 1135, "journalStand(db.stand.journal)"),
    ("C/tests/api-journal.js", 59, 'needs: ["listJournal"]'),
    ("C/tests/api-journal.js", 124, 'needs: ["listJournalKinds"]'),
    ("C/tests/api-journal.js", 210, 'needs: ["feature:journalSearch", "exportJournal"]'),
    ("C/tests/api-pages.js", 11, '["/journal"], ["/operations"]'),
    ("C/tests/api-pages.js", 53, '"/units"'),
    ("C/tests/api-read.js", 389, "all.truncated, all.withheldCount"),
    ("C/tests/api-view.js", 58, "source=pos"),
    ("C/tests/harness.js", 516, "тест не назвал её в needs"),
    ("C/api/fixtures/one-domain.json", 38771, '"count": 2000'),
    ("V/VMS/11-backend/data/mapping.tsv", 405, "GET /events"),
]
REF = re.compile(r"`((?:[A-Za-zА-Яа-яЁё_.-][^\s`]*/[^\s`]+|B)):(\d+)(?:-(\d+))?`")


def candidate(item):
    key = f"{item.file}:{item.line}"
    if key in REQUIRED:
        return "да"
    if key in AFTER_STAND:
        return "после стенда"
    if key in OWNER:
        return "решает владелец"
    if key == "api-read.js:34":
        return "да"
    return "нет"


@dataclass
class Test:
    file: str
    line: int
    title: str
    needs: list
    layer: str
    since: str
    body: str

    @property
    def ref(self):
        return f"C/tests/{self.file}:{self.line}"


def command(*args, **kwargs):
    return subprocess.check_output(args, cwd=ROOT, text=True, **kwargs).strip()


def literal(text, key, end):
    return ast.literal_eval(text.split(key + "=", 1)[1].split(end, 1)[0])


def operations():
    registry = MANIFEST.read_text().split("prototypes:")[0]
    return dict(re.findall(r"^  (\w+): \{[^\n]*?status: ([\w-]+)", registry, re.M))


def report_path(name):
    return W / f"simulate_caps.p4-{name}.{PIN}.out.txt"


def configuration():
    previous = PREVIOUS.read_text().splitlines()
    registry = operations()
    base = [op for op, status in registry.items() if status not in {"planned", "owner-pending"}]
    features = literal(previous[0], "features", ";")
    return registry, base, features


def simulate(base, features):
    def run(name):
        ops = base + (list(STAGE) if name != "base" else [])
        extra = ["journalAudit"] if name == "audit" else []
        args = [
            sys.executable, str((W / "simulate_caps.py").relative_to(ROOT)),
            "--ops", ",".join(ops), "--features", ",".join(features + extra),
            "--implements", "domain:vms.discovery/1",
            "--rule-catalog", str((W / "p34_rule_catalog.json").relative_to(ROOT)),
            "--fixture", "one-domain", "--clock", "real",
            "--out", str(report_path(name).relative_to(ROOT)),
        ]
        print(shlex.join(args), flush=True)
        # Короткий путь нужен Unix-сокету Chrome. Временные файлы остаются в worktree.
        with tempfile.TemporaryDirectory(prefix="p4-", dir=W.relative_to(ROOT)) as temp:
            temp_relative = Path(temp).resolve().relative_to(ROOT)
            return command(*args, env=dict(os.environ, TMPDIR=str(temp_relative))).splitlines()[0]

    with ThreadPoolExecutor(max_workers=len(RUNS)) as executor:
        for result in executor.map(run, RUNS):
            print(result, flush=True)


def inventory():
    tests = {}
    for path in sorted((C / "tests").glob("api-*.js")):
        source = path.read_text()
        default = re.search(r'ApiTest.fileLayer\("([^"]+)"\)', source)
        prefix_declaration = re.search(r"ApiTest.prefixLayers\(\[(.*?)\]\)", source, re.S)
        prefixes = re.findall(r'\["([^"]+)", "([^"]+)"\]', prefix_declaration[1]) if prefix_declaration else []
        matches = list(TEST.finditer(source))
        for index, match in enumerate(matches):
            stop = matches[index + 1].start() if index + 1 < len(matches) else len(source)
            body = source[match.end():stop]
            line = source.count("\n", 0, match.start()) + 1
            title = json.loads(match[2])
            close = re.search(r"^  \}(?:, (\{[^\n]+\}|needs))?\);", body, re.M)
            options = (close[1] or "") if close else ""
            if options == "needs":
                options = re.search(r"const needs = \{([^\n]+)\};", source)[1]
            needs_match = re.search(r"needs: (\[[^\]]*\])", options)
            layer_match = re.search(r'layer: "([^"]+)"', options)
            since_match = re.search(r'since: "([^"]+)"', options)
            needs = re.findall(r'"([^"]+)"', needs_match[1]) if needs_match else []
            if needs_match and "...needs" in needs_match[1]:
                needs = re.findall(r'"([^"]+)"', re.search(r"const needs = (\[[^\]]*\]);", source)[1]) + needs
            if match[1] == "posTest":
                shared = re.search(r"const posTest = .*?needs: (\[[^\]]*\])", source)
                needs = re.findall(r'"([^"]+)"', shared[1]) + needs
            layer = layer_match[1] if layer_match else next(
                (layer for prefix, layer in prefixes if title.startswith(prefix)), default[1] if default else "—"
            )
            since = since_match[1] if since_match else "—"
            if layer.startswith("profile:"):
                condition = f"{layer}@{since}" if since_match else layer
                if condition not in needs:
                    needs.append(condition)
            tests[title] = Test(path.name, line, title, needs, layer, since, body[:close.start()] if close else body)
    return tests


def report(path, names):
    rows = {}
    for line, text in enumerate(path.read_text().splitlines(), 1):
        match = STATUS.match(text)
        if not match:
            continue
        status, payload = match.groups()
        payload = re.sub(r"^\[[^\]]+\] ", "", payload)
        title = next((name for name in names if payload == name or payload.startswith(name + " — ")), None)
        title = title or payload.split(" — ", 1)[0]
        if title in rows:
            raise ValueError(f"Повтор строки {path.name}:{line}: {title}")
        detail = payload[len(title):].removeprefix(" — ")
        rows[title] = (status, detail, line)
    return rows


def compare(a, b, first, second, errors):
    if list(a) != list(b):
        errors.append(f"Порядок или состав строк {first} / {second}")
    transitions = Counter()
    details = Counter()
    for title in a.keys() & b.keys():
        old, new = a[title], b[title]
        if old[0] != new[0]:
            transitions[old[0], new[0]] += 1
        elif old[1] != new[1]:
            details[old[0]] += 1
    print(f"Дельта {first} → {second}: статусов {sum(transitions.values())} {dict(sorted(transitions.items()))}, пояснений при том же статусе {sum(details.values())} {dict(sorted(details.items()))}")
    for title in a:
        if title not in b:
            continue
        old, new = a[title], b[title]
        if old[:2] != new[:2]:
            print(f"  {first}:{old[2]} {old[0]} → {second}:{new[2]} {new[0]} | {title}")
            print(f"    {old[1]} → {new[1]}")


def manifest_rows():
    grouped = defaultdict(list)
    prototype = ""
    for number, line in enumerate(MANIFEST.read_text().splitlines(), 1):
        scope = re.match(r'^  - id: "([^"]+)"', line)
        if scope:
            prototype = scope[1]
        if 'reason: "требует listJournal' in line:
            title = json.loads(re.search(r'test: ("(?:\\.|[^"\\])*")', line)[1])
            grouped[title].append((prototype, number))
    return grouped


def audit(inventory_only):
    errors = []
    registry, base, features = configuration()
    tests = inventory()
    targets = {t.title: t for t in tests.values() if t.file == "api-journal.js" or MARKER.search(t.body)}
    windows = manifest_rows()
    previous_ops = literal(PREVIOUS.read_text().splitlines()[0], "ops", ";")
    print(f"Операции: base={len(base)}, этап={len(STAGE)}, stage=audit={len(base + list(STAGE))}, facets={registry['listJournalFacets']}")
    print("По статусу в base:", dict(Counter(registry[op] for op in base)), ", служебные и исключённые:", [op for op in base if registry[op] != "declared"])
    print(f"База 3.5: {len(previous_ops)}, общих {len(set(base) & set(previous_ops))}; только base {sorted(set(base) - set(previous_ops))}; только 3.5 {sorted(set(previous_ops) - set(base))}")
    print(f"Возможности опоры ({len(features)}): {', '.join(features)}")
    print(f"Тесты: {len(tests)} имён; журнал {len(targets)}, из api-journal {sum(t.file == 'api-journal.js' for t in targets.values())}")
    print("Группы тестов:", dict(Counter(t.file for t in targets.values())))
    print("Кандидаты:", dict(Counter(candidate(t) for t in targets.values())), ", новых в required:", len(REQUIRED))
    for op, keys in PARTS.items():
        part = [t for t in targets.values() if f"{t.file}:{t.line}" in keys]
        print(f"Часть {op}: операций {len([op])}, целевых строк {len(part)} {dict(Counter(candidate(t) for t in part))}")
        if len(part) != len(keys):
            errors.append(f"Неполная часть {op}")
    for feature in ("journalSearch", "journalAudit"):
        gated = [t for t in targets.values() if f"feature:{feature}" in t.needs]
        conditional = [t for t in targets.values() if feature in t.body and t not in gated]
        print(f"{feature}: needs у {len(gated)}, условие в теле у {len(conditional)}")
        for item in gated + conditional:
            print(f"  {item.ref} | {item.title}")
        supported = set(base + list(STAGE))
        gated_mechanism = [t for t in gated if t.file == "api-journal.js"]
        ready = [t for t in gated_mechanism if all(need == f"feature:{feature}" or need in supported for need in t.needs)]
        print(f"  Добавление только {feature} к срезу этапа, строки api-journal без других условий: {len(ready)}")
    reports = {}
    names = sorted(tests, key=len, reverse=True)
    if not inventory_only:
        for label, path in [("p35-base", PREVIOUS)] + [(name, report_path(name)) for name in RUNS]:
            rows = report(path, names)
            reports[label] = rows
            print(f"{label}: {len(rows)} строк, {dict(Counter(status for status, _, _ in rows.values()))}")
            lines = path.read_text().splitlines()
            if f"rev={PIN};" not in lines[0] or not rows or "RESULT нет отчёта" in lines:
                errors.append(f"Пин или неполный отчёт: {path.name}")
            summary = re.search(r"строк PASS (\d+), FAIL (\d+), SKIP (\d+)", lines[2])
            counted = Counter(status for status, _, _ in rows.values())
            if not summary or tuple(map(int, summary.groups())) != tuple(counted[k] for k in ("PASS", "FAIL", "SKIP")):
                errors.append(f"Счётчики отчёта: {path.name}")
            if label in RUNS:
                expect_ops = base + (list(STAGE) if label != "base" else [])
                expect_features = features + (["journalAudit"] if label == "audit" else [])
                if literal(lines[0], "ops", ";") != expect_ops or literal(lines[0], "features", ";") != expect_features:
                    errors.append(f"Срез отчёта: {path.name}")
                if "fixture=one-domain; clock=real" not in lines[0]:
                    errors.append(f"Набор или часы: {path.name}")
        for first, second in (("p35-base", "base"), ("base", "stage"), ("stage", "audit")):
            compare(reports[first], reports[second], first, second, errors)
    for item in targets.values():
        print(f"{item.ref} | {item.title} | {', '.join(item.needs) or '—'} | {item.layer} | {item.since}")
        for label in RUNS:
            if label in reports:
                row = reports[label].get(item.title)
                if not row:
                    errors.append(f"Нет теста в {label}: {item.ref}")
                else:
                    print(f"  {label}:{row[2]} {row[0]} {row[1]}")
    print(f"В-91: {sum(map(len, windows.values()))} строк манифеста, {len(windows)} имён")
    for title, rows in windows.items():
        t = tests[title]
        print(f"{t.ref} | {title} | {t.layer} | {t.since} | {', '.join(t.needs) or '—'} | {rows}")
        for label in RUNS:
            if label in reports:
                row = reports[label][title]
                print(f"  {label}:{row[2]} {row[0]} {row[1]}")
    model = json.loads((C / "api/openapi.json").read_text())
    schemas = model["components"]["schemas"]
    for path in sorted(PATHS):
        op = model["paths"][path]["get"]
        params = [p["name"] for p in op.get("parameters", [])]
        print(f"{op['operationId']}: {len(params)} параметров {params}, ответы {list(op['responses'])}")
    for name in ("JournalEvent", "JournalLevel", "JournalKind", "Text"):
        schema = schemas[name]
        required = schema.get("required", [])
        print(f"{name}: свойства {list(schema.get('properties', {}))}, обязательных {len(required)} {required}, значения {schema.get('enum', [])}")
    fixture = json.loads((C / "api/fixtures/one-domain.json").read_text())
    setup = fixture["stand"]["journal"]
    total = len(fixture["journal"]) + setup["count"]
    print(f"one-domain: {len(fixture['journal'])} исходных + {setup['count']} сгенерированных = {total}; stand.journal={setup}; категории {dict(Counter(e['category'] for e in fixture['journal']))}")
    print("one-domain: поля записей", dict(sorted(Counter(key for event in fixture["journal"] for key in event).items())))
    for key in ("source", "kind"):
        print(f"one-domain: значения {key} у исходных записей", dict(Counter(e[key] for e in fixture["journal"])))
    print("one-domain: исходных записей с kind=replica.lost:", sum(e["kind"] == "replica.lost" for e in fixture["journal"]))
    print("one-domain: виды с событиями / все виды:", sum(bool(k.get("events")) for k in fixture["kinds"]), len(fixture["kinds"]))
    print("one-domain: различных кодов UnitKind.events:", len({e["id"] for k in fixture["kinds"] for e in k.get("events", [])}))
    return targets, reports, errors


def source_path(name):
    if name == "B":
        return BRIEF
    for prefix, folder in (("C/", C), ("W/", W), ("V/", ROOT.parent / "server-vms-course")):
        if name.startswith(prefix):
            return folder / name.removeprefix(prefix)
    return ROOT / name


def audit_note(targets, reports, errors):
    note = NOTE.read_text()
    sources = {}

    def lines(name):
        if name not in sources:
            path = source_path(name)
            sources[name] = path.read_text().splitlines() if path.is_file() else []
        return sources[name]

    for name, number, expected in ANCHORS:
        content = lines(name)
        if number > len(content) or expected not in content[number - 1]:
            errors.append(f"Опора {name}:{number} — ожидалось {expected!r}")
        else:
            print(f"ОПОРА {name}:{number} | {expected}")
    questions = sorted(set(re.findall(r"\*\*Н-(\d+)\.", "\n".join(lines("B")))))
    if questions != list(map(str, range(203, 213))):
        errors.append(f"Вопросы brief NGP: {questions}")
    print(f"Вопросов в brief NGP: {len(questions)} ({', '.join(questions)})")
    refs = list(dict.fromkeys(REF.findall(note)))
    for name, first, last in refs:
        content = lines(name)
        start, end = int(first), int(last or first)
        if not 1 <= start <= end <= len(content):
            errors.append(f"Ссылка {name}:{first}-{last}")
        else:
            print(f"ССЫЛКА {name}:{first}{'-' + last if last else ''} | {content[start - 1].strip()}")
    table = {}
    for row in note.splitlines():
        if not row.startswith("| `C/tests/"):
            continue
        cols = [col.strip() for col in re.split(r"(?<!\\)\|", row)[1:-1]]
        if len(cols) != 8:
            errors.append(f"Столбцы таблицы: {cols[0]}")
            continue
        ref = cols[0].strip("`")
        if ref in table:
            errors.append(f"Повтор в таблице: {ref}")
        table[ref] = cols[1:]

    if set(table) != {test.ref for test in targets.values()}:
        errors.append("Состав таблицы тестов")
    for item in targets.values():
        if item.ref not in table:
            continue
        title, needs, layer, since, kind, statuses, decision = table[item.ref]
        expected_needs = ", ".join(f"`{n}`" for n in item.needs) or "—"
        expected_statuses = " / ".join(reports[label][item.title][0] for label in RUNS)
        expected = (item.title, expected_needs, item.layer, item.since, expected_statuses, candidate(item))
        actual = (title.replace("\\|", "|"), needs, layer.strip("`"), since, statuses, decision)
        if actual != expected or not kind:
            errors.append(f"Метаданные, исходы или назначение {item.ref}: {actual!r} != {expected!r}")
    print(f"Итого: опор {len(ANCHORS)}, уникальных ссылок {len(refs)}, строк таблицы {len(table)}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--simulate", action="store_true", help="перезаписать три отчёта образца")
    parser.add_argument("--inventory-only", action="store_true", help="прочитать объявления без отчётов и заметки")
    args = parser.parse_args()
    if command("git", "-C", str(C), "rev-parse", "--short=8", "HEAD") != PIN:
        sys.exit("HEAD consolem отличается от пина")
    if args.simulate:
        _, base, features = configuration()
        simulate(base, features)
        return 0
    targets, reports, errors = audit(args.inventory_only)
    if not args.inventory_only:
        audit_note(targets, reports, errors)
    print(f"Расхождений: {len(errors)}")
    for error in errors:
        print(error)
    return bool(errors)


if __name__ == "__main__":
    sys.exit(main())
