#!/usr/bin/env python3
"""Сверка пина consolem 0.85.0. Git-объекты и отчёты читаются без запуска consolem."""
import argparse
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from functools import cache
from hashlib import sha256
import json
import re
import runpy
import subprocess
import sys
from tempfile import TemporaryDirectory

import yaml

import contract_pin_5f6ebe4c_audit as previous

OLD, INTERIM, NEW = "5f6ebe4c", "e6978df6", "dcdb7b64"
ROOT, WORK, MANIFEST = previous.ROOT, previous.WORK, previous.MANIFEST
NOTE = WORK.parent / "контракт-пин-dcdb7b64.md"
REVISIONS = {"C": NEW, "C0": OLD, "C87": INTERIM}
ANCHORS = [
    ("C/api/openapi.js", 2, "window.CONSOLEM_OPENAPI="),
    ("C/api/openapi.json", 962, '"putRule"'),
    ("C/api/openapi.json", 1121, '"workId"'),
    ("C/api/openapi.json", 1130, '"active"'),
    ("C/api/openapi.json", 12180, '"ruleDepth"'),
    ("C/api/openapi.json", 12241, '"starts"'),
    ("C/api/openapi.json", 13419, "params.usedBy"),
    ("C/api/openapi.json", 21312, '"apiRights"'),
    ("C/api/openapi.json", 23837, "control.noWait"),
    ("C/api/openapi.json", 23845, "reference.ruleControls[].starts"),
    ("C87/api/openapi.json", 12187, '"workNesting"'),
    ("C87/api/openapi.json", 12487, '"ruleCreateKey"'),
    ("C87/api/openapi.json", 23818, '"paramsFrom"'),
    ("C/api/BACKEND.md", 189, "det.triggered"),
    ("C/api/BACKEND.md", 197, "целые секунды"),
    ("C/api/BACKEND.md", 245, "SERVER_OFFLINE"),
    ("C/api/BACKEND.md", 253, "те же `id`, `at` и `occurredAt`"),
    ("C/api/BACKEND.md", 494, "необязательно"),
    ("C/api/BACKEND.md", 618, "LAYER vms.talk/1"),
    ("C/api/README.md", 305, "RuleCreate.idempotencyKey"),
    ("C/api/server.js", 4667, "holders"),
    ("C/api/server.js", 7148, '"work.outcome"'),
    ("C/api/profiles/core.task.json", 3, '"1.2"'),
    ("C/api/profiles/core.step.json", 3, '"1.0"'),
    ("C/api/profiles/core.work.json", 91, '"removed"'),
    ("C/api/fixtures/agents.json", 932, '"onDelete": "refuse"'),
    ("C/api/fixtures/agents.json", 3213, '"ruleDepth": 5'),
    ("C/api/fixtures/one-domain.json", 29524, '"discovery": []'),
    ("C/tests/api-agents.js", 340, 'code: "IN_USE"'),
    ("C/tests/api-journal.js", 240, "Math.floor"),
    ("C/tests/api-pages.js", 484, "env.until"),
    ("C/tests/api-read.js", 321, "ApiTest.skip"),
    ("C/tests/api-view.js", 102, "timelineUnavailable"),
    ("C/tools/check_stand.py", 42, "WAIT_SEC = 1800"),
    ("C/webui/src/core/video/live.ts", 141, "fresh.gateway === door.gateway"),
    ("internal/rulecomp/data/rule_catalog.json", 3, '["event", "schedule", "manual"]'),
    ("internal/httpapi/journal_export.go", 126, "InjectJournalExport"),
    ("internal/httpapi/unitrender.go", 116, "replicationStatus"),
    ("scripts/snapshot.sh", 28, "reference_sha256"),
    ("scripts/run2.sh", 101, "--old"),
    ("tests/acceptance/manifest.yaml", 1916, "105945Z"),
]


def git(*args):
    return subprocess.check_output(["git", "-C", ROOT.parent / "consolem", *args])


@cache
def blob(rev, path):
    return git("show", f"{rev}:{path}")


@cache
def lines(path):
    prefix, _, name = path.partition("/")
    data = blob(REVISIONS[prefix], name) if prefix in REVISIONS else (ROOT / path).read_bytes()
    return data.decode().splitlines()


def names_delta(label, old, new, changed=None):
    print(f"{label}: {len(old)} → {len(new)}; +{len(new - old)} −{len(old - new)}"
          + (f" ~{len(changed)}" if changed is not None else ""))
    for mark, names in (("+", new - old), ("−", old - new), ("~", changed or set())):
        if names:
            print(f"  {mark} {', '.join(sorted(names))}")


def object_delta(label, old, new):
    modified = {key for key in old.keys() & new.keys() if old[key] != new[key]}
    names_delta(label, old.keys(), new.keys(), modified)
    return modified


def tree_fields(data, path=""):
    if isinstance(data, dict):
        result = set()
        for key, value in data.items():
            field = f"{path}/{key}"
            result.add(field)
            if key not in {"description", "x-label", "examples", "example"}:
                result.update(tree_fields(value, field))
        return result
    if isinstance(data, list):
        if all(isinstance(value, str) for value in data):
            return {f"{path}={value}" for value in data}
        return set().union(*(tree_fields(value, f"{path}/{i}") for i, value in enumerate(data)))
    return set()


def contract(errors):
    documents = [json.loads(blob(rev, "api/openapi.json")) for rev in (OLD, INTERIM, NEW)]
    for rev, doc in zip((OLD, INTERIM, NEW), documents):
        source = blob(rev, "api/openapi.js").decode().split("window.CONSOLEM_OPENAPI=", 1)[1]
        bundle, _ = json.JSONDecoder().raw_decode(source)
        equal = bundle == doc
        print(f"Версия {rev}: {doc['info']['version']}; openapi.js совпадает={equal}")
        if not equal:
            errors.append(f"{rev}: openapi.js расходится с JSON")
    stat = git("diff", "--numstat", OLD, NEW, "--", "api/openapi.json").decode().strip()
    print("OpenAPI добавлено/удалено строк:", stat)
    bags = [
        ("Пути", [doc["paths"] for doc in documents]),
        ("Операции", [{obj["operationId"]: (method, path, obj)
                       for path, verbs in doc["paths"].items() for method, obj in verbs.items()
                       if method in previous.METHODS} for doc in documents]),
        ("Схемы", [doc["components"]["schemas"] for doc in documents]),
    ]
    for label, (old, interim, new) in bags:
        for start, stop, a, b in ((OLD, INTERIM, old, interim), (INTERIM, NEW, interim, new), (OLD, NEW, old, new)):
            edited = object_delta(f"{label} {start} → {stop}", a, b)
            if (start, stop) == (OLD, NEW) and label == "Операции":
                for key in sorted(edited):
                    print(f"  {key}: {b[key][0].upper()} {b[key][1]}")
                    fields = [tree_fields(item[key][2]) for item in (a, b)]
                    names_delta("    поля", *fields)
            if (start, stop) == (OLD, NEW) and label == "Схемы":
                for key in sorted(edited | (b.keys() - a.keys())):
                    names_delta(f"  {key}: поля", tree_fields(a.get(key, {})), tree_fields(b[key]))
    schemas = bags[-1][1]
    rules = [{f"{key}{field}" for key, value in doc.items()
              if key.startswith("Rule") or key in {"Reference", "Capabilities", "UnitKind", "Problem"}
              for field in tree_fields(value)} for doc in schemas]
    for a, b, start, stop in ((0, 1, OLD, INTERIM), (1, 2, INTERIM, NEW), (0, 2, OLD, NEW)):
        names_delta(f"Поля правил, возможностей, вида и ошибок {start} → {stop}", rules[a], rules[b])
    required = [{field for name, value in doc.items() for field in tree_fields(value, name)
                 if "/required=" in field} for doc in (schemas[0], schemas[2])]
    names_delta("Обязательные ключи схем", *required)
    feature_match = schemas[0]["Feature"] == schemas[2]["Feature"]
    caps_match = schemas[0]["Capabilities"] == schemas[2]["Capabilities"]
    print(f"Feature совпадает={feature_match}; Capabilities совпадает={caps_match}")


def fixture_data(rev):
    source = blob(rev, "api/fixture.js").decode()
    table, _ = json.JSONDecoder().raw_decode(source.split("window.CONSOLEM_FIXTURES=", 1)[1])
    return table


def fixture_audit(errors):
    tables = [fixture_data(rev) for rev in (OLD, NEW)]
    for key in ("agents", "one-domain", "demo", "large"):
        path = f"api/fixtures/{key}.json"
        old, new = (json.loads(blob(rev, path)) for rev in (OLD, NEW))
        equal = [table[key] == obj for table, obj in zip(tables, (old, new))]
        unchanged = blob(OLD, path) == blob(NEW, path)
        print(f"{path}: байты одинаковы={unchanged}, fixture.js совпадает={equal}")
        if not all(equal):
            errors.append(f"{path}: fixture.js расходится с JSON")
        for section in sorted(old.keys() | new.keys()):
            a, b = old.get(section), new.get(section)
            if a == b:
                continue
            if isinstance(a, list) and isinstance(b, list):
                if all(isinstance(row, dict) for row in a + b):
                    for identity in ("id", "uid", "kind"):
                        if all(identity in row for row in a + b):
                            old_rows = {row[identity]: row for row in a}
                            new_rows = {row[identity]: row for row in b}
                            if len(old_rows) == len(a) and len(new_rows) == len(b):
                                modified = object_delta(section, old_rows, new_rows)
                                for key in sorted(modified | (new_rows.keys() - old_rows.keys())):
                                    names_delta(f"  {key}: поля", tree_fields(old_rows.get(key, {})),
                                                tree_fields(new_rows[key]))
                                break
                    else:
                        print(section, "изменился массив без идентификаторов")
                else:
                    names_delta(section, set(a), set(b))
            elif isinstance(a, dict) and isinstance(b, dict):
                for key in sorted(object_delta(section, a, b) | (b.keys() - a.keys())):
                    for mark, field, value in previous.prev.json_delta(a.get(key), b.get(key), key, ("control",)):
                        print(f"  {mark} {field}: {json.dumps(value, ensure_ascii=False)}")
            else:
                print(section, "изменилось значение")
    for path, data in (
        ("api/openapi.json@C0", blob(OLD, "api/openapi.json")),
        ("api/openapi.json@C", blob(NEW, "api/openapi.json")),
        ("api/fixtures/one-domain.json@C", blob(NEW, "api/fixtures/one-domain.json")),
        ("reference из one-domain@C", (json.dumps(tables[1]["one-domain"]["reference"],
                                                   ensure_ascii=False, indent=2) + "\n").encode()),
        ("tests/fakengp/data/one-domain.json", (ROOT / "tests/fakengp/data/one-domain.json").read_bytes()),
        ("internal/caps/reference.json", (ROOT / "internal/caps/reference.json").read_bytes()),
    ):
        print(f"SHA256 {path} {sha256(data).hexdigest()}")


def inventory(rev):
    # Предыдущий аудит разворачивает обе регистрации детекторных тестов в циклах.
    previous.NEW = rev
    return previous.inventory(rev)


def needs(rev, row):
    path, _, body, layer, _ = row
    opts = body.splitlines()[-1]
    source = blob(rev, path).decode()
    if path == "tests/api-agents.js":
        variables = dict(re.findall(r'(\w+) = "(kind:[^"]+)"', source))
        work = json.loads(re.search(r'const WORK = \{ needs: (\[.*?\])', source)[1])
        if opts.endswith(", WORK);"):
            result = work
        elif match := re.search(r'needs: \[(.*?)\]', opts):
            result = []
            for item in match[1].split(", "):
                if item == "...WORK.needs":
                    result.extend(work)
                else:
                    result.append(variables[item] if item in variables else json.loads(item))
        else:
            raise ValueError(f"не найдены needs: {opts}")
    elif path == "tests/api-edge.js":
        shared = json.loads(re.search(r'const needs = (\[.*?\])', source)[1])
        result = shared + re.findall(r'"([^"]+)"', opts) if "...needs" in opts else (
            shared if re.search(r'\{ needs(?:,| \})', opts) else previous.needs(rev, path, opts))
        result = [item for item in result if item != layer]
    elif "KEY_OPS" in opts:
        result = json.loads(re.search(r'const KEY_OPS = (\[.*?\])', source)[1])
    else:
        result = previous.needs(rev, path, opts)
    if layer.startswith("profile:"):
        since = re.search(r'since: "([^"]+)"', opts)
        condition = layer + (f"@{since[1]}" if since else "")
        if condition not in result:
            result = [*result, condition]
    return result


def test_changes(old, new):
    added, removed = new.keys() - old.keys(), old.keys() - new.keys()
    renamed = {}
    for base in ("Шкала: спаны с spanId", "Набор без VMS: виды"):
        a = [name for name in removed if name.startswith(base)]
        b = [name for name in added if name.startswith(base)]
        if len(a) != 1 or len(b) != 1:
            raise ValueError(f"неоднозначное переименование: {base}")
        renamed[a[0]] = b[0]
    groups = {
        "добавлен": added - set(renamed.values()),
        "снят": removed - renamed.keys(),
        "переименован": set(renamed.values()),
        "изменён": {name for name in old.keys() & new.keys() if old[name][2:4] != new[name][2:4]},
    }
    print(f"Реестр API: {len(old)} → {len(new)}; " +
          ", ".join(f"{group} {len(names)}" for group, names in groups.items()))
    for group, names in groups.items():
        for name in sorted(names, key=lambda name: (*new.get(name, old.get(name))[:2], name)):
            rev, prefix, data = (NEW, "C", new) if name in new else (OLD, "C0", old)
            row = data[name]
            print(f"{group}\t{prefix}/{row[0]}:{row[1]}-{row[4]}\t{row[3]}\t{name}\t{json.dumps(needs(rev, row), ensure_ascii=False)}")
    for a, b in renamed.items():
        print(f"Имя: {a} → {b}")
    indirect = "Справочник механизма: ключи reference и reference.limits — только механизма, ruleChecks есть"
    row = new[indirect]
    old_source, new_source = (blob(rev, row[0]).decode() for rev in (OLD, NEW))
    limits = re.compile(r"const LIMIT_KEYS = (\[.*?\]);")
    if limits.search(old_source)[1] == limits.search(new_source)[1]:
        raise ValueError("у теста справочника не изменились общие LIMIT_KEYS")
    print(f"косвенно\tC/{row[0]}:{row[1]}-{row[4]}\t{row[3]}\t{indirect}\t{needs(NEW, row)}")
    return set.union(*groups.values(), removed, {indirect}), renamed


def manifest_audit(target, operations):
    document = yaml.compose((ROOT / MANIFEST).read_text())
    data = dict((key.value, value) for key, value in document.value)
    selected = []
    for proto in data["prototypes"].value:
        fields = dict((key.value, value) for key, value in proto.value)
        for key in previous.prev.FIELDS:
            for row in getattr(fields.get(key), "value", []):
                name = row.value if isinstance(row, yaml.ScalarNode) else dict(
                    (k.value, v.value) for k, v in row.value)["test"]
                if name in target:
                    selected.append((fields["id"].value, key, row.start_mark.line + 1, name))
        for run in getattr(fields.get("extra_runs"), "value", []):
            fields_run = dict((key.value, value) for key, value in run.value)
            for key in previous.prev.FIELDS:
                for row in getattr(fields_run.get(key), "value", []):
                    name = row.value if isinstance(row, yaml.ScalarNode) else dict(
                        (k.value, v.value) for k, v in row.value)["test"]
                    if name in target:
                        selected.append((fields["id"].value, f"extra_runs.{fields_run['name'].value}.{key}",
                                         row.start_mark.line + 1, name))
    for key, node in data["operations"].value:
        fields = dict((k.value, v.value) for k, v in node.value)
        if key.value in operations:
            selected.append(("operations", fields["status"], key.start_mark.line + 1, key.value))
    for proto, key, line, name in selected:
        print(f"манифест\t{proto}\t{key}\t{MANIFEST}:{line}\t{name}")
    print(f"Строк манифеста: {len(selected)} {dict(Counter(row[1] for row in selected))}")
    return selected


def baseline_files():
    manifest = yaml.safe_load((ROOT / MANIFEST).read_text())
    for proto in ("3.3", "4"):
        file = next(row["baseline"] for row in manifest["prototypes"] if row["id"] == proto)
        old = ROOT / file
        yield proto, old, old.with_name(old.name.replace(OLD, NEW))


def simulate():
    args_of = runpy.run_path(str(WORK / "simulate_caps_rebaseline_07362540.py"))["args_of"]
    revision = git("rev-parse", NEW).decode().strip()
    with TemporaryDirectory(prefix="consolem-pin-dcdb7b64.") as clone:
        subprocess.run(["git", "clone", "--quiet", "--shared", "--no-checkout",
                        ROOT.parent / "consolem", clone], check=True)
        subprocess.run(["git", "-C", clone, "update-ref", "--no-deref", "HEAD", revision], check=True)
        subprocess.run(["git", "-C", clone, "read-tree", "--reset", "-u", "HEAD"], check=True)

        def run(row):
            _, old, new = row
            subprocess.run([sys.executable, str(WORK / "simulate_caps.py"), "--consolem", clone,
                            *args_of(old), "--out", str(new)], cwd=ROOT, check=True)
            report = new.read_text().splitlines()
            if f"rev={NEW};" not in report[0] or report[-1] not in {"RESULT ok", "RESULT fail", "RESULT pass"}:
                raise ValueError(f"нет полного отчёта: {new.name}")

        with ThreadPoolExecutor(2) as pool:
            list(pool.map(run, baseline_files()))


def bases(old, new, changed, renames, errors):
    previous.prev.OLD, previous.prev.NEW = OLD, NEW
    names = sorted(old.keys() | new.keys(), key=lambda name: (-len(name), name))
    for proto, a, b in baseline_files():
        print(f"База {proto}")
        before, after, diffs = previous.prev.baseline(a, b, names, (len(old), len(new)))
        errors.extend(diffs)
        for name in sorted(changed & (old.keys() | new.keys())):
            if (name in old and name not in before) or (name in new and name not in after):
                errors.append(f"{proto}: нет строки в отчёте: {name}")
            if name in renames:
                print(f"  имя: {before[name][0]} → {after[renames[name]][0]} {name}")
            if name in new:
                print(f"  тест: {before.get(name, ('—',))[0]} → {after[name][0]} {name}")


def audit_refs(errors):
    for path, line, expected in ANCHORS:
        if expected not in lines(path)[line - 1]:
            errors.append(f"{path}:{line}: нет {expected}")
    refs = re.findall(r'((?:C(?:0|87)?/|(?:docs|internal|api|scripts|tests)/)[^\s`|<>():#,]+|Makefile|CLAUDE\.md)'
                      r':(\d+)(?:[-–](\d+))?', NOTE.read_text())
    for path, start, stop in refs:
        try:
            data = lines(path)
            if not 1 <= int(start) <= int(stop or start) <= len(data):
                raise ValueError("диапазон за границами файла")
            print(f"ссылка {path}:{start}" + (f"-{stop}" if stop else "") + f" {data[int(start)-1].strip()[:220]}")
        except (OSError, ValueError, subprocess.CalledProcessError) as error:
            errors.append(f"ссылка {path}:{start}: {error}")
    print(f"Опор {len(ANCHORS)}, ссылок {len(refs)}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--inventory-only", action="store_true")
    parser.add_argument("--simulate", action="store_true", help="переснять базы 3.3 и 4 во временном клоне")
    args = parser.parse_args()
    if args.simulate:
        simulate()
        return 0
    errors = []
    for scope in ("api", "api/requests", "api/profiles", "api/fixtures", "tools", "tests/api-*.js",
                  "tests/harness.js", "tests/api.html"):
        files = git("diff", "--name-status", OLD, NEW, "--", scope).decode().splitlines()
        print(f"Файлы {scope}: {len(files)}")
        for file in files:
            print(" ", file)
    for day_id in ("080023Z", "105945Z", "142012Z", "165242Z", "202043Z"):
        for path in sorted((ROOT / "api/requests").glob(f"*{day_id}*.md")):
            relative = str(path.relative_to(ROOT))
            equal = path.read_bytes() == blob(NEW, relative)
            print(f"Запрос/ответ совпадает={equal}: {relative}")
            if not equal:
                errors.append(relative)
    contract(errors)
    fixture_audit(errors)
    old, new = inventory(OLD), inventory(NEW)
    changed, renames = test_changes(old, new)
    target = changed | {name for name in new if name.startswith((
        "Живое видео:", "Разговор:", "Правка при молчащем сервере", "Журнал: не все серверы",
        "Правило: сохранить целиком", "Правило: создать — id", "Выгрузка журнала:",
    ))}
    affected_ops = {"createRule", "putRule", "listRules", "getRule", "listRuleFires", "deleteUnit",
                    "deleteObjects", "startUnitLive", "moveUnitLive", "startUnitTalk", "getUnitTimeline",
                    "listArchivePasses", "createArchiveScan", "createArchivePass", "deleteArchivePass",
                    "listAccessKeys", "createAccessKey", "revokeAccessKey", "testEvent", "testClock",
                    "exportJournal", "listJournal", "uploadFile", "answerRulePrompt",
                    "listRulePrompts", "listMaintenanceWindows", "createMaintenanceWindow",
                    "getMaintenanceWindow", "putMaintenanceWindow", "deleteMaintenanceWindow"}
    manifest_audit(target, affected_ops)
    if not args.inventory_only:
        bases(old, new, changed, renames, errors)
        audit_refs(errors)
    for error in errors:
        print("РАСХОЖДЕНИЕ", error)
    print(f"Расхождений {len(errors)}")
    return bool(errors)


if __name__ == "__main__":
    raise SystemExit(main())
