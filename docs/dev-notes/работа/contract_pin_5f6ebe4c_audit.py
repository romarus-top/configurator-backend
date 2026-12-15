#!/usr/bin/env python3
"""Сверка пина 0.84.0: контракт, наборы, тесты, база, манифест и ссылки."""
import argparse
from collections import Counter
from datetime import datetime, timezone
from functools import cache
from hashlib import sha256
import importlib.util
import json
import re
import subprocess
import sys
import tempfile

import yaml

import contract_pin_e14a3f17_audit as prev

OLD, NEW = "e14a3f17", "5f6ebe4c"
ROOT, WORK, MANIFEST = prev.ROOT, prev.WORK, prev.MANIFEST
NOTE = WORK.parent / "контракт-пин-5f6ebe4c.md"
OLD_BASE = WORK / f"simulate_caps.p4-plan.{OLD}.out.txt"
NEW_BASE = WORK / f"simulate_caps.p4-plan.{NEW}.out.txt"
METHODS = {"get", "post", "put", "patch", "delete", "head", "options", "trace"}
FILES = ("api/openapi.json", "api/openapi.js", "api/fixture.js", "api/BACKEND.md", "api/README.md",
         "api/TESTS.md", "api/profiles.js", "api/server.js", "tools/check_api.py", "tools/layers.py",
         "tools/profile_fixture.py", "tools/cards_api.json", "tools/cards.allow.json", "tests/harness.js",
         "tests/api.html", "tools/check_stand.py", "tools/serve_api.mjs", "tests/api-edge.js")
ANCHORS = [
    ("C/api/openapi.json", 4509, '"continueArchiveScan"'),
    ("C/api/openapi.json", 5400, '"compareArchivePasses"'),
    ("C/api/openapi.json", 9843, "заменяет"),
    ("C/api/openapi.json", 16039, '"passIds"'),
    ("C/api/openapi.json", 17266, '"ArchivePassHit"'),
    ("C/api/profiles.js", 2160, "NEURAL_BLOCKS"),
    ("C/api/profiles/vms.detector.md", 135, "scanWindow"),
    ("C/api/fixtures/demo.json", 60162, "30000038-0085"),
    ("C/tests/api-archive.js", 17, '"Проходки", "video"'),
    ("C/tests/api-devices.js", 1425, '"prop:det.confirmFrames"'),
    ("C/tests/api-journal.js", 224, "category=audit"),
    ("C/tests/api-journal.js", 235, "Date.parse"),
    ("C/tests/api-journal.js", 240, '"listJournal", "exportJournal"'),
    ("C/tests/harness.js", 269, "needs.push(cond)"),
    ("C/webui/src/cards/vms.detector/Fires.tsx", 46, 'deviceMatch: "exact"'),
    ("C/webui/src/sections/journal/Journal.tsx", 70, "page.isPlaceholderData"),
    ("C/api/requests/2026-12-13-181909Z-ngp-journal-unavailable-test-response.md", 24, "заменяет"),
    ("C/api/requests/2026-12-14-192440Z-owner-rule-pipeline-profile-request.md", 54, "GET /kinds"),
    ("C/api/requests/2026-12-15-080023Z-ngp-edge-history-needs-request.md", 7, "новый"),
    ("docs/plans/пин-c698371e.md", 169, "В-177"),
    ("internal/httpapi/journal.go", 83, "return override"),
    ("internal/httpapi/journal_export.go", 110, "X-Unavailable"),
    ("internal/httpapi/journal_export.go", 25, "2006-01-02T15:04:05-07:00"),
    ("tests/fakengp/events_read.go", 20, "20060102T150405.000000"),
    ("scripts/snapshot.sh", 28, "reference_sha256"),
    ("tests/acceptance/manifest.yaml", 1901, "В-178"),
]


def show(rev, path):
    return prev.show(rev, path)


def changes_by_file():
    changes = prev.git("diff", "--name-status", OLD, NEW, "--", "api", "tests/api-*.js", "tools", "webui/src")
    groups = {"запросы": [], "тесты": [], "React": [], "профили": []}
    for row in changes.splitlines():
        stat, path = row.split("\t")
        for key, prefix in (("запросы", "api/requests/"), ("тесты", "tests/api-"),
                            ("React", "webui/src/"), ("профили", "api/profiles/")):
            if path.startswith(prefix):
                groups[key].append((stat, path))
    for name, rows in groups.items():
        print(f"{name}: {len(rows)}, {dict(Counter(stat for stat, _ in rows))}")
        for stat, path in rows:
            print(f"  {stat} {path}")
    for path in FILES:
        print(f"  {path}: {'без дельты' if show(OLD, path) == show(NEW, path) else 'изменён'}")
    names = [path for _, path in groups["запросы"]]
    new_response = [p for p in prev.git("ls-tree", "-r", "--name-only", NEW, "api/requests").splitlines()
                    if "080023Z" in p and p.endswith("-response.md")]
    print(f"Ответы 080023Z на пине: {len(new_response)}")
    assert len(names) == 37
    assert {p for _, p in groups["тесты"]} == {f"tests/api-{k}.js" for k in ("archive", "devices", "journal")}


def object_sets(old, new, label):
    added, removed = new.keys() - old.keys(), old.keys() - new.keys()
    common = old.keys() & new.keys()
    changed = {key for key in common if old[key] != new[key]}
    print(f"{label}: {len(old)} → {len(new)}; добавлено {len(added)}, снято {len(removed)}, изменено {len(changed)}")
    return added, removed, changed


def openapi():
    a, b = (json.loads(show(rev, "api/openapi.json")) for rev in (OLD, NEW))
    print(f"OpenAPI {a['info']['version']} → {b['info']['version']}")
    print(prev.git("diff", "--numstat", OLD, NEW, "--", *FILES[:3]).strip())
    object_sets(dict.fromkeys(a["paths"]), dict.fromkeys(b["paths"]), "Множество путей")
    for kind in ("paths", "schemas"):
        left, right = (d[kind] if kind == "paths" else d["components"][kind] for d in (a, b))
        if kind == "paths":
            left, right = ({op["operationId"]: (method, path, op) for path, methods in d.items()
                            for method, op in methods.items() if method in METHODS} for d in (left, right))
            for title, index in ((OLD, left), (NEW, right)):
                print(f"  {title}: служебных {sum(op.get('x-test-only', False) or path.startswith('/test/') for _, path, op in index.values())}")
        added, removed, changed = object_sets(left, right, kind)
        for code, names in (("+", added), ("-", removed), ("~", changed)):
            for name in sorted(names):
                data = (left if code == "-" else right)[name]
                if kind == "paths":
                    method, path, op = data
                    fields = ("" if code != "~" else
                              f" поля={sorted(k for k in left[name][2].keys() | op.keys() if left[name][2].get(k) != op.get(k))}")
                    print(f"  {code} {name}: {method.upper()} {path} tags={op.get('tags', [])}{fields}")
                else:
                    fields = object_sets(left[name].get("properties", {}), data.get("properties", {}),
                                         f"  {name} properties") if code == "~" else None
                    print(f"  {code} {name}: required={data.get('required', [])}; свойства={list(data.get('properties', {}))}")
                    if fields is not None:
                        print(f"      +{sorted(fields[0])} -{sorted(fields[1])} ~{sorted(fields[2])}")
    print("Прочие секции OpenAPI:", [key for key in a.keys() | b.keys() if key not in ("components", "paths") and a.get(key) != b.get(key)])
    print("Прочие компоненты OpenAPI:", [key for key in a["components"].keys() | b["components"].keys()
                                         if key != "schemas" and a["components"].get(key) != b["components"].get(key)])
    for name in ("JournalEvent", "Unit", "UnitKind", "Capabilities", "StreamMessage"):
        old, new = (d["components"]["schemas"].get(name) for d in (a, b))
        if new is not None:
            print(f"  Общая схема {name}: совпадает={old == new}; required={new.get('required', [])}")
    for rev, doc in ((OLD, a), (NEW, b)):
        value = show(rev, "api/openapi.js").split("window.CONSOLEM_OPENAPI=", 1)[1]
        assert json.JSONDecoder().raw_decode(value)[0] == doc, rev
    manifest_ops = yaml.safe_load((ROOT / MANIFEST).read_text())["operations"]
    operation_ids = {op["operationId"] for path in b["paths"].values()
                     for verb, op in path.items() if verb in METHODS}
    print(f"  Манифест: отсутствует {len(operation_ids - manifest_ops.keys())} операций "
          f"из нового OpenAPI; лишних {len(manifest_ops.keys() - operation_ids)}")


def digest(data):
    return sha256(data.encode()).hexdigest()


def indexed(items):
    for name in ("uid", "id", "kind", "name", "code"):
        if not all(isinstance(item, dict) and isinstance(item.get(name), (str, int)) for item in items):
            continue
        result = {item[name]: item for item in items}
        if len(result) == len(items):
            return result
    return None


def printable(value):
    return prev.compact(value)[:160]


def field_delta(a, b, path=""):
    if a == b:
        return
    if isinstance(a, list) and isinstance(b, list) and (a or b):
        left, right = indexed(a), indexed(b)
        if left is not None and right is not None:
            yield from field_delta(left, right, path)
            return
        if all(isinstance(value, str) for value in a + b):
            for value in sorted(set(a) - set(b)):
                yield f"- {path}: {value}"
            for value in sorted(set(b) - set(a)):
                yield f"+ {path}: {value}"
            if a != b and set(a) == set(b):
                yield f"~ {path}, порядок: {printable(a)} → {printable(b)}"
            return
    if isinstance(a, dict) and isinstance(b, dict):
        for key in sorted(a.keys() | b.keys(), key=str):
            sub = f"{path}/{key}"
            if key not in a:
                yield f"+ {sub} = {printable(b[key])}"
            elif key not in b:
                yield f"- {sub} = {printable(a[key])}"
            else:
                yield from field_delta(a[key], b[key], sub)
        return
    yield f"~ {path}: {printable(a)} → {printable(b)}"


def fixtures():
    errors = []
    catalogs = [json.loads(show(rev, "api/fixture.js").split("window.CONSOLEM_FIXTURES=", 1)[1].split(";\n", 1)[0])
                for rev in (OLD, NEW)]
    for name in ("one-domain", "demo", "large"):
        path = f"api/fixtures/{name}.json"
        old, new = (json.loads(show(rev, path)) for rev in (OLD, NEW))
        print(f"Набор {name}")
        for section in sorted(old.keys() | new.keys()):
            a, b = old.get(section), new.get(section)
            if a == b:
                continue
            left, right = (indexed(value) if isinstance(value, list) else None for value in (a, b))
            if left is not None and right is not None:
                added, removed, changed = object_sets(left, right, f"  {section}, записи")
                for key in sorted(added | removed | changed, key=str):
                    v = right.get(key, left.get(key))
                    head = {k: v[k] for k in ("kind", "name", "parentId", "deviceId", "cameraId", "properties") if k in v}
                    if key in changed:
                        for entry in field_delta(left[key], right[key], f"{section}/{key}"):
                            print(f"    {entry}")
                    else:
                        print(f"    {'+' if key in added else '-'} {section}/{key} {prev.compact(head)}")
            else:
                for entry in field_delta(a, b, section):
                    print(f"    {entry}")
        for revision, actual, catalog in zip((OLD, NEW), (old, new), catalogs):
            if actual != catalog.get(name):
                errors.append(f"fixture.js отличается от {path} на {revision}")
            counts = Counter(u["kind"] for u in actual["units"])
            print(f"  {revision}: units={sum(counts.values())}, det={counts['det']}, storage={counts['storage']},"
                  f" recognizer.ext={counts['recognizer.ext']}, journal={len(actual['journal'])},"
                  f" discovery={len(actual.get('discovery', []))}, network={len(actual.get('network', []))},"
                  f" capturedAt={actual.get('capturedAt')}")
        if name == "one-domain":
            # Модель потери точности в тесте CSV, без запуска бакенда или кода consolem.
            # Фиксированный момент сброса показывает случай с дробной миллисекундой.
            reset = datetime(2026, 12, 15, 10, 0, 0, 123456, tzinfo=timezone.utc)
            shift = reset - datetime.fromisoformat(new["capturedAt"])
            audit = next(row for row in new["journal"] if row["category"] == "audit")
            instant = datetime.fromisoformat(audit.get("occurredAt") or audit["at"]) + shift
            as_csv = instant.replace(microsecond=0)
            delta_ms = instant.microsecond // 1000
            print(f"  Модель CSV на {audit['id']}: сброс {reset.isoformat()},"
                  f" JSON {instant.isoformat()}, точность CSV {as_csv.isoformat()},"
                  f" разница по Date.parse {delta_ms} мс")
            for key, data in (
                ("openapi", show(NEW, "api/openapi.json")),
                ("fixture", show(NEW, path)),
                ("reference", json.dumps(new["reference"], ensure_ascii=False, indent=2) + "\n"),
            ):
                print(f"  {key}_sha256={digest(data)}")
            old_ref_hash = digest(json.dumps(old["reference"], ensure_ascii=False, indent=2) + "\n")
            print(f"  reference: {'совпадает' if old['reference'] == new['reference'] else 'изменён'};"
                  f" старый sha256={old_ref_hash}")
    a, b = (json.loads(show(rev, "api/profiles/vms.detector.json")) for rev in (OLD, NEW))
    print(f"Профиль det: {a['version']} → {b['version']}")
    added, removed, changed = object_sets(a["properties"], b["properties"], "Свойства профиля")
    print(f"  +{sorted(added)} -{sorted(removed)} ~{sorted(changed)}")
    catalog = json.loads((ROOT / prev.CATALOG).read_text())
    det = next(k for k in catalog["items"] if k["kind"] == "det")
    profile = next(p for p in catalog["profiles"] if p["id"] == "vms.detector/1")
    kinds = {k["kind"] for k in catalog["items"]}
    props = det["schema"]["properties"]
    print(f"  У NGP {profile['version']}; det: полей {len(props)}, required={det['schema'].get('required', [])},"
          f" новых={sorted(added & props.keys())}, действий={[a['id'] for a in det.get('actions', [])]};"
          f" recognizer.ext={'recognizer.ext' in kinds}")
    spec = importlib.util.spec_from_file_location("kinds_extract", ROOT / "scripts/kinds-extract.py")
    generator = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(generator)
    base = json.loads(show(generator.BASE_REVISION, prev.FIXTURE))
    fields = json.loads(show(generator.FIELDS_REVISION, prev.FIXTURE))
    demo = json.loads(show(generator.FIELDS_REVISION, "api/fixtures/demo.json"))
    demo_kinds = {kind["kind"]: kind for kind in demo["kinds"]}
    existing = {kind["kind"] for kind in fields["kinds"]}
    fields["kinds"].extend(demo_kinds[code] for code in generator.NEW_KINDS if code not in existing)
    generated = generator.extract(base, fields)
    same = json.dumps(generated, ensure_ascii=False, indent=2) + "\n" == (ROOT / prev.CATALOG).read_text()
    print(f"  Статический каталог: вывод неизменённого генератора совпадает побайтно={same}")
    if not same:
        errors.append("статический каталог отличается от вывода генератора")
    return errors


def detector_loop(result, source, start, end, title, values):
    body = source[start:end]
    for name, kind in values:
        text = title.replace("${name}", name).replace("${ak}", kind)
        extra = re.search(r'\$\{name === "neuralFilter" \? ("[^"]+") : ""\}', text)
        if extra:
            text = text.replace(extra[0], json.loads(extra[1]) if name == "neuralFilter" else "")
        assert text not in result, text
        result[text] = ("tests/api-devices.js", source.count("\n", 0, start) + 1, body,
                        "profile:vms.detector/1", source.count("\n", 0, end) + 1)


def inventory(rev):
    # Реестр предыдущего аудита уже разворачивает общий цикл NEURAL_FIELDS.
    # Для новой ревизии раскрываем оба известных цикла и уточняем слои из параметров.
    result = prev.inventories(rev)
    source = show(rev, "tests/api-devices.js")
    if rev == NEW:
        table = re.search(r'^  const NEURAL_FIELDS = \{ (.*) \};$', source, re.M)
        item = re.search(r'^  Object\.entries\(NEURAL_FIELDS\).*?test\(`([^`]+)`', source, re.M)
        end = source.index("}, NEURAL_122)));", item.end()) + len("}, NEURAL_122)));")
        values = [(field, kind) for field, items in re.findall(r"(\w+): (\[.*?\])", table[1])
                  for kind in json.loads(items)]
        detector_loop(result, source, item.start(), end, item[1], values)
        item = re.search(r'^  (\["fireSmoke".*?\])\.forEach\(\(ak\) => test\(`([^`]+)`', source, re.M)
        end = source.index("}, NEURAL_123));", item.end()) + len("}, NEURAL_123));")
        detector_loop(result, source, item.start(), end, item[2], [("neuralNet", k) for k in json.loads(item[1])])
    for name, row in list(result.items()):
        if row[0] == "tests/api-devices.js" and re.search(r'\b(?:NEURAL_12[23]|KIND_123)\b', row[2].splitlines()[-1]):
            result[name] = (*row[:3], "profile:vms.detector/1", row[4])
    return result


@cache
def needs(rev, path, options):
    if match := re.search(r'\bneeds: (\[[^\]]+\])', options):
        if not match[1].startswith('[...'):
            return json.loads(match[1])
    if path == "tests/api-devices.js":
        source = show(rev, path)
        if "KIND_123" in options:
            return needs(rev, path, re.search(r'^  const KIND_123 = (.*)', source, re.M)[1])
        if "NEURAL_122" in options or "NEURAL_123" in options:
            common = needs(rev, path, re.search(r'^  const NEURAL_122 = (.*)', source, re.M)[1])
            return common + (["prop:det.confirmFrames"] if "NEURAL_123" in options else []) + (
                ["prop:det.ppeNets"] if "prop:det.ppeNets" in options else [])
    return re.findall(r'"([^"]+)"', options) if "needs:" in options else []


def rename_key(name):
    if name.startswith("Журнал: не все серверы ответили"):
        return name.split(";")[0]
    if name.startswith("Файл нейросети (1.22):"):
        return name.split(" — ")[0].split(", —")[0].rstrip(",")
    return name


def tests(a, b):
    added, removed = b.keys() - a.keys(), a.keys() - b.keys()
    changed = {k for k in a.keys() & b.keys() if a[k][2:4] != b[k][2:4]}
    old_keys = {rename_key(name): name for name in removed}
    new_keys = {rename_key(name): name for name in added}
    renames = {old_keys[key]: new_keys[key] for key in old_keys.keys() & new_keys.keys()}
    print(f"Реестр api-*.js: {len(a)} → {len(b)}; добавлено {len(added)-len(renames)},"
          f" удалено {len(removed)-len(renames)}, переименовано с правками {len(renames)},"
          f" прежних имён с правками {len(changed)}")
    for name in sorted(added | removed | changed, key=lambda k: (*b.get(k, a.get(k))[:2], k)):
        rev, row = (OLD, a[name]) if name in removed else (NEW, b[name])
        path, line, body, layer, end = row
        print(f"  {'C0' if rev == OLD else 'C'}/{path}:{line}-{end} [{layer}] {name}")
        options = body.splitlines()[-1]
        effective = needs(rev, path, options)
        if layer.startswith("profile:"):
            ver = re.search(r'since: "([^"]+)"', options)
            if not ver:
                ver = re.search(r'(?:KIND|NEURAL)_1(2[23])', options)
                since = f"1.{ver[1]}" if ver else None
            else:
                since = ver[1]
            effective = [*effective, layer + (f"@{since}" if since else "")]
        print(f"    needs={effective} {options.strip()}")
    for before, after in sorted(renames.items()):
        print(f"  переименован: {before}\n             → {after}")
    return added | removed | changed, renames


def manifest(a, b, changed, gaps):
    document = yaml.compose((ROOT / MANIFEST).read_text())
    relevant = changed | gaps | {name for name in a.keys() | b.keys() if name.startswith((
        "Журнал: новые первыми", "Журнал: отбор по устройству", "Времена набора сдвинуты",
        "Журнал: автор", "Журнал: каталог видов", "События детектора",
        "Поиск в сети: последний итог", "Шкала: спаны с spanId",
        "Скан и обход", "Обход архива", "Скан архива", "Проходки",
    )) or "det.triggered" in name or "сработки детектора" in name or "детектора по источнику" in name}
    prototypes = next(value for key, value in document.value if key.value == "prototypes")
    rows = []
    for node in prototypes.value:
        data = {key.value: value for key, value in node.value}
        proto = data["id"].value
        for field in prev.FIELDS:
            for row in getattr(data.get(field), "value", []):
                name = next(val.value for key, val in row.value if key.value == "test") if isinstance(row, yaml.MappingNode) else row.value
                if name in relevant:
                    rows.append((proto, field, row.start_mark.line + 1, name))
        for run in getattr(data.get("extra_runs"), "value", []):
            fields = {key.value: value for key, value in run.value}
            for row in getattr(fields.get("required"), "value", []):
                if row.value in relevant:
                    rows.append((proto, f"extra_runs.{fields['name'].value}.required", row.start_mark.line + 1, row.value))
    for proto, field, line, name in rows:
        print(f"  {proto}\t{field}\t{MANIFEST}:{line}\t{name}")
    print(f"Строк манифеста в выборке: {len(rows)}, по спискам {dict(Counter(field for _, field, _, _ in rows))}")
    print(f"Из них строк этапа 4: {sum(proto == '4' for proto, _, _, _ in rows)}")
    p4 = next({k.value: v for k, v in node.value} for node in prototypes.value
              if any(k.value == "id" and v.value == "4" for k, v in node.value))
    assert p4["baseline"].value == str(OLD_BASE.relative_to(ROOT))
    return relevant


def simulate():
    spec = importlib.util.spec_from_file_location("baseline", WORK / "simulate_caps_rebaseline_07362540.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    manifest = yaml.safe_load((ROOT / MANIFEST).read_text())
    baseline = next(item["baseline"] for item in manifest["prototypes"] if item["id"] == "4")
    with tempfile.TemporaryDirectory(prefix="consolem-pin-5f6ebe4c-") as clone:
        subprocess.run(["git", "clone", "--quiet", "--shared", "--no-checkout", prev.CONSOLEM, clone], check=True)
        subprocess.run(["git", "-C", clone, "checkout", "--quiet", "--detach", NEW], check=True)
        return subprocess.call([sys.executable, str(WORK / "simulate_caps.py"), "--consolem", clone,
                                *module.args_of(baseline), "--out", str(NEW_BASE)], cwd=ROOT)


@cache
def ref_lines(path):
    if path.startswith(("C/", "C0/")):
        prefix, rest = path.split("/", 1)
        return show(NEW if prefix == "C" else OLD, rest).splitlines()
    return (ROOT / path).read_text().splitlines()


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--inventory-only", action="store_true")
    ap.add_argument("--simulate", action="store_true", help="переснять базу во временном клоне и выйти")
    args = ap.parse_args()
    if args.simulate:
        return simulate()
    changes_by_file()
    openapi()
    errors = fixtures()
    a, b = (inventory(rev) for rev in (OLD, NEW))
    changed, renames = tests(a, b)
    gaps = prev.edge_tests(b)
    target = manifest(a, b, changed, gaps)
    if not args.inventory_only:
        names = sorted(a.keys() | b.keys(), key=lambda name: (-len(name), name))
        prev.OLD, prev.NEW = OLD, NEW
        old, new, issues = prev.baseline(OLD_BASE, NEW_BASE, names, (len(a), len(b)))
        errors.extend(issues)
        for name in sorted(changed):
            if any(name in index and name not in rows for index, rows in ((a, old), (b, new))):
                errors.append(f"нет строки базы для {name}")
        print("Целевые строки (окончания и причины см. в полных базах)")
        for name in sorted(target):
            if name in old or name in new:
                print(f"  {old.get(name, ('—',))[0]} → {new.get(name, ('—',))[0]} {name}")
        print(f"Смена имени со сменой статуса: {sum(old[x][0] != new[y][0] for x, y in renames.items())}")
        prev.NOTE, prev.ANCHORS, prev.ref_lines = NOTE, ANCHORS, ref_lines
        errors.extend(prev.audit_refs())
    for error in errors:
        print(f"РАСХОЖДЕНИЕ {error}")
    print(f"Расхождений {len(errors)}")
    return bool(errors)


if __name__ == "__main__":
    raise SystemExit(main())
