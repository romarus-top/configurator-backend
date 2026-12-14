#!/usr/bin/env python3
"""Сверка двух ревизий consolem, базы прототипа 4 и ссылок заметки."""
import argparse
from collections import Counter
from functools import cache
import json
from pathlib import Path
import re
import subprocess

import yaml

WORK = Path(__file__).resolve().parent
ROOT = WORK.parents[2]
CONSOLEM = ROOT.parent / "consolem"
OLD, NEW = "c698371e", "e14a3f17"
NOTE = WORK.parent / "контракт-пин-e14a3f17.md"
MANIFEST = "tests/acceptance/manifest.yaml"
FIXTURE = "api/fixtures/one-domain.json"
CATALOG = "internal/kinds/data/kinds.json"
JS_STRING = r'"(?:[^"\\]|\\.)*"'
START = re.compile(rf'^  (?:test|posTest|kindTest)\((?:{JS_STRING}, )?({JS_STRING}),', re.M)
END = re.compile(r'^  \}\s*(?:, [^\n]*)?\);', re.M)
FIELDS = ("required", "known_fail", "stand_known_fail", "allowed_skip", "forbidden_fail")
REPORT_LINE = re.compile(r"^(PASS|FAIL|SKIP)  (?:\[([^\]]+)\] )?(.*)$")
REF = re.compile(r'(?<![./\w])((?:[\w.-]+/)+[\w.-]+|Makefile):([0-9]+)(?:-([0-9]+))?')


def git(*args):
    return subprocess.check_output(["git", "-C", CONSOLEM, *args], text=True)


@cache
def show(rev, path):
    return git("show", f"{rev}:{path}")


def json_delta(old, new, path="", identity=None):
    """Словари сравниваем по ключам, массивы записей — по выбранному идентификатору."""
    if old == new:
        return
    if isinstance(old, dict) and isinstance(new, dict):
        for key in sorted(old.keys() | new.keys()):
            subpath = f"{path}/{key}"
            if key not in old:
                yield "+", subpath, new[key]
            elif key not in new:
                yield "-", subpath, old[key]
            else:
                yield from json_delta(old[key], new[key], subpath, identity)
    elif isinstance(old, list) and isinstance(new, list) and identity:
        for key in identity:
            a, b = ({item[key]: item for item in seq if isinstance(item, dict) and key in item}
                    for seq in (old, new))
            if a or b:
                if len(a) == len(old) and len(b) == len(new):
                    yield from json_delta(a, b, path, identity)
                    return
        if len(old) == len(new) and all(isinstance(i, dict) for i in old + new):
            for index, (a, b) in enumerate(zip(old, new)):
                yield from json_delta(a, b, f"{path}[{index}]", identity)
        else:
            yield "~", path, new
    else:
        yield "~", path, new


def compact(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":"))


def openapi():
    a, b = (json.loads(show(rev, "api/openapi.json")) for rev in (OLD, NEW))
    methods = {"get", "put", "post", "delete", "options", "head", "patch", "trace"}
    size = lambda d: sum(len(methods & node.keys()) for node in d["paths"].values())
    print(f"OpenAPI {a['info']['version']} → {b['info']['version']}: операции {size(a)} → {size(b)};"
          f" схемы {len(a['components']['schemas'])} → {len(b['components']['schemas'])}")
    changes = list(json_delta(a, b))
    print(f"Изменённые пути JSON: {len(changes)}")
    for tag, path, value in changes:
        print(f"  {tag} {path} {compact(value)[:135]}")
    for path in ("api/BACKEND.md", "api/README.md", "api/TESTS.md", "api/profiles.js",
                 "api/fixture.js", "api/server.js", "tests/harness.js", "tests/api.html",
                 "tools/check_stand.py", "tools/serve_api.mjs"):
        print(f"  {path}: {'без дельты' if show(OLD, path) == show(NEW, path) else 'изменён'}")
    print(git("diff", "--name-only", OLD, NEW, "--", "api/profiles/").strip())


def fixtures():
    a, b = (json.loads(show(rev, FIXTURE)) for rev in (OLD, NEW))
    embedded = json.loads((ROOT / "tests/fakengp/data/one-domain.json").read_text())
    sections = [key for key in sorted(a.keys() | b.keys()) if a.get(key) != b.get(key)]
    print("Изменённые разделы one-domain:", ", ".join(sections))
    for key in sections:
        print(f"  {key}: {len(a[key])} → {len(b[key])}")
        for tag, path, value in json_delta(a[key], b[key], key, ("uid", "id", "kind")):
            if key == "journal" and tag == "+":
                value = {name: value[name] for name in ("at", "kind", "deviceId", "cameraId", "fields")}
            print(f"    {tag} {path} {compact(value)[:200]}")
    for label, data in ((OLD, a), (NEW, b), ("embed", embedded)):
        kinds = [u["kind"] for u in data["units"]]
        microphone_counts = Counter(u.get("parentId") for u in data["units"] if u["kind"] == "mic")
        cameras = {u["uid"] for u in data["units"] if u["kind"] == "camera"}
        print(f"  {label}: journal={len(data['journal'])}; det.triggered="
              f"{sum(e.get('kind') == 'det.triggered' for e in data['journal'])};"
              f" units={len(kinds)}; eventsrc={kinds.count('eventsrc')}; storage={kinds.count('storage')};"
              f" discovery={len(data.get('discovery', []))}; network={len(data.get('network', []))};"
              f" камер с двумя и более mic={sum(microphone_counts[k] > 1 for k in cameras)}")
        sample = next((e for e in data["journal"] if len(e["text"].split(" ")) >= 3), data["journal"][0])
        print(f"    journal[0]={data['journal'][0]['id']}; SAMPLE api-journal.js={sample['id']};"
              f" properties профиля det содержат biometricData="
              f"{'biometricData' in next(p for p in data['profiles'] if p['id'] == 'vms.detector/1')['properties']}")
    demo_a, demo_b = (json.loads(show(rev, "api/fixtures/demo.json")) for rev in (OLD, NEW))
    for rev, demo in ((OLD, demo_a), (NEW, demo_b)):
        det = next(k for k in demo["kinds"] if k["kind"] == "det")
        print(f"  demo {rev}: det.triggered={sum(e.get('kind') == 'det.triggered' for e in demo['journal'])};"
              f" det.biometricData={'biometricData' in det['schema']['properties']}")
    for rev, data in ((OLD, a), (NEW, b)):
        assignment = show(rev, "api/fixture.js").split("window.CONSOLEM_FIXTURES=", 1)[1]
        fixtures_js, _ = json.JSONDecoder().raw_decode(assignment)
        equal = data == fixtures_js["one-domain"]
        print(f"  {rev}: fixture.js и JSON one-domain совпадают: {equal}")
        if not equal:
            yield f"fixture.js и JSON расходятся в {rev}"


def detector_catalog():
    cat = json.loads((ROOT / CATALOG).read_text())
    profile = {p["id"]: p for p in cat["profiles"]}
    det = next(k for k in cat["items"] if k["kind"] == "det")
    for key in ("vms.detector/1", "vms.edge/1", "vms.discovery/1"):
        print(f"Каталог {key}: {profile[key]['version']}")
    print("  det actions:", [a["id"] for a in det.get("actions", [])])
    for key in ("analyticsKind", "neuralNet", "neuralFilter", "metaQueries", "biometricData", "trackedObjectsMax"):
        schema = key in det["schema"]["properties"]
        prop = key in profile["vms.detector/1"]["properties"]
        print(f"  det.{key}: схема={schema}, профиль={prop}")
    for rev in ("5c3d80f", "599fce7", NEW):
        data = json.loads(show(rev, FIXTURE))
        det = next(k for k in data["kinds"] if k["kind"] == "det")
        actions = {a["id"] for a in det.get("actions", [])}
        properties = det["schema"]["properties"]
        print(f"  consolem {rev} det: defaults={'defaults' in actions},"
              f" neuralNet={'neuralNet' in properties}, neuralFilter={'neuralFilter' in properties},"
              f" metaQueries={'metaQueries' in properties}")


def inventories(rev):
    result = {}
    for path in git("ls-tree", "-r", "--name-only", rev, "tests").splitlines():
        if not re.fullmatch(r"tests/api-.*\.js", path):
            continue
        source = show(rev, path)
        prefix_layers = [(json.loads(prefix), json.loads(layer)) for prefix, layer in
                         re.findall(rf'^    \[({JS_STRING}), ({JS_STRING})\],$', source, re.M)]
        default = re.search(rf'ApiTest\.fileLayer\(({JS_STRING})\)', source)
        default_layer = json.loads(default[1]) if default else "mechanism"

        def record(name, start, stop, body):
            explicit = re.search(rf'\blayer: ({JS_STRING})', body.splitlines()[-1])
            layer = json.loads(explicit[1]) if explicit else next(
                (layer for prefix, layer in prefix_layers if name.startswith(prefix)), default_layer)
            if body.endswith("NEURAL_122);") or body.endswith("NEURAL_122)));"):
                layer = "profile:vms.detector/1"
            if name in result:
                raise ValueError(f"повтор теста {rev}:{path}: {name}")
            result[name] = (path, source.count("\n", 0, start) + 1, body, layer,
                            source.count("\n", 0, stop) + 1)

        for start in START.finditer(source):
            end = END.search(source, start.end())
            if end is None:
                raise ValueError(f"нет конца объявления {rev}:{path}: {start[1]}")
            record(json.loads(start[1]), start.start(), end.end(), source[start.start():end.end()])
        if path == "tests/api-devices.js" and rev == NEW:
            # Раскрываем изменённую регистрацию, не исполняя JS.
            table = re.search(r'^  const NEURAL_FIELDS = \{ (.*) \};$', source, re.M)
            start = re.search(r'^  Object\.entries\(NEURAL_FIELDS\).*?test\(`([^`]+)`', source, re.M)
            end = source.index("}, NEURAL_122)));", start.end()) + len("}, NEURAL_122)));")
            for field, items in re.findall(r"(\w+): (\[.*?\])", table[1]):
                for kind in json.loads(items):
                    title = start[1].replace("${name}", field).replace("${ak}", kind)
                    extra = re.search(r'\$\{name === "neuralFilter" \? ("[^"]+") : ""\}', title)
                    title = title.replace(extra[0], json.loads(extra[1]) if field == "neuralFilter" else "")
                    record(title, start.start(), end, source[start.start():end])
    return result


def test_diff(a, b):
    added = b.keys() - a.keys()
    removed = a.keys() - b.keys()
    changed = {k for k in a.keys() & b.keys() if a[k][2:4] != b[k][2:4]}
    pure = [(left, right) for left in removed for right in added
            if a[left][2].replace(compact(left), '""', 1) == b[right][2].replace(compact(right), '""', 1)]
    splits = {}
    for key in sorted(removed):
        if a[key][0] == "tests/api-domains.js" and ("шаблон экспорта" in key or key.startswith("Шаблон экспорта")):
            body = {line.strip() for line in a[key][2].splitlines()[1:-1]}
            splits[key] = [k for k in sorted(added) if b[k][0] == a[key][0]
                           and len(body & {line.strip() for line in b[k][2].splitlines()[1:-1]}) >= 2]
    print(f"Учтённые объявления (литералы + NEURAL_FIELDS): {len(a)} → {len(b)};"
          f" новых имён {len(added)}, исчезнувших {len(removed)}, прежних с дельтой {len(changed)};"
          f" чистых переименований {len(pure)}, разделений {len(splits)}")
    for tag, names, index, prefix in (("+", added, b, "C"), ("-", removed, a, "C0"), ("~", changed, b, "C")):
        for key in sorted(names, key=lambda k: (*index[k][:2], k)):
            path, line, body, layer, end = index[key]
            print(f"  {tag} {prefix}/{path}:{line}-{end} [{layer}] {key}")
            print(f"      {body.splitlines()[-1].strip()}")
    for key, new_names in splits.items():
        print(f"  разделён {key}")
        for name in new_names:
            print(f"    → {name}")
    return added | removed | changed


def edge_tests(index):
    matches = []
    for name, (path, first, body, _, _) in index.items():
        if path != "tests/api-edge.js":
            continue
        lines = [first + i for i, line in enumerate(body.splitlines())
                 if re.search(r'\.gaps\b|\["gaps"\]|"gaps" in', line)]
        if lines:
            matches.append(name)
            print(f"gaps {path}:{first}, утверждения {lines}: {name}")
    print(f"Тесты api-edge с чтением gaps: {len(matches)}")
    return set(matches)


def baseline(old_path, new_path, names, registered):
    diagnostics = ("У каждого теста есть слой", "Ответы соответствуют openapi.json")
    names = (*names, *diagnostics)

    def read(path, revision, expected_count):
        text = path.read_text().splitlines()
        if f"rev={revision};" not in text[0] or not text[-1].startswith("RESULT "):
            raise ValueError(f"нет полного отчёта {revision}: {path}")
        rows = {}
        for line in text:
            if m := REPORT_LINE.match(line):
                status, layer, detail = m.groups()
                name = next((name for name in names if detail == name or detail.startswith(name + " — ")), detail)
                if name in rows:
                    raise ValueError(f"повтор в {path.name}: {name}")
                rows[name] = (status, layer)
        summary = dict((key, int(value)) for key, value in re.findall(r'(PASS|FAIL|SKIP) (\d+)', text[2]))
        if summary != Counter(status for status, _ in rows.values()):
            raise ValueError(f"шапка и строки расходятся: {path.name}")
        if f"PASS  У каждого теста есть слой — {expected_count} тестов" not in text:
            raise ValueError(f"состав реестра и число тестов в отчёте расходятся: {path.name}")
        print(f"{path.name}: {len(rows)} строк, {summary}")
        return rows, (text[0].split("; ops=", 1)[1], text[1])

    a, old_args = read(old_path, OLD, registered[0])
    b, new_args = read(new_path, NEW, registered[1])
    statuses = {name for name in a.keys() & b.keys() if a[name][0] != b[name][0]}
    layers = {name for name in a.keys() & b.keys() if a[name][1] != b[name][1]}
    print(f"База: смена статуса {len(statuses)}, слоя {len(layers)},"
          f" новых имён {len(b.keys() - a.keys())}, исчезнувших {len(a.keys() - b.keys())}")
    for name in sorted(statuses | layers | (a.keys() ^ b.keys())):
        print(f"  {a.get(name, ('—', None))} → {b.get(name, ('—', None))}: {name}")
    return a, b, [] if old_args == new_args else ["параметры баз различаются"]


def manifest_rows(document, target):
    prototypes = next(value for key, value in document.value if key.value == "prototypes")
    seen = set()
    rows = []
    for item in prototypes.value:
        data = {k.value: v for k, v in item.value}
        proto = data["id"].value
        for field in FIELDS:
            for node in getattr(data.get(field), "value", []):
                if isinstance(node, yaml.MappingNode):
                    attrs = {k.value: v.value for k, v in node.value}
                    name = attrs["test"]
                    if "192007Z" in attrs.get("reason", ""):
                        target.add(name)
                else:
                    name = node.value
                if name in target:
                    seen.add(name)
                    rows.append((proto, field, node.start_mark.line + 1, name))
        for run in getattr(data.get("extra_runs"), "value", []):
            fields = {k.value: v for k, v in run.value}
            for node in getattr(fields.get("required"), "value", []):
                if node.value in target:
                    seen.add(node.value)
                    rows.append((proto, f"extra_runs.{fields['name'].value}.required",
                                 node.start_mark.line + 1, node.value))
    print("Строки манифеста: дельта тестов, gaps, чтение журнала набора и запросы 203041Z / 192007Z")
    for proto, field, line, name in rows:
        print(f"  {proto}\t{field}\t{MANIFEST}:{line}\t{name}")
    print(f"Всего {len(rows)} строк, по спискам {dict(Counter(field for _, field, _, _ in rows))}")
    missing = target - seen
    print(f"Тестов вне этих списков: {len(missing)}")
    for name in sorted(missing):
        print(f"  вне списков: {name}")
    return rows


ANCHORS = [
    ("C/api/openapi.json", 723, '"startDiscovery"'),
    ("C/api/openapi.json", 812, '"409"'),
    ("C/api/openapi.json", 17240, "Том или хранилище"),
    ("C/api/openapi.json", 17271, "отдаёт false"),
    ("C/api/openapi.json", 20437, '"state"'),
    ("C/api/openapi.json", 20486, "историю пропусков не ведёт"),
    ("C/api/openapi.json", 20498, '"cameraId"'),
    ("C/api/openapi.json", 20535, "историю пропусков не ведёт"),
    ("C/api/TESTS.md", 142, "своём наборе"),
    ("C/api/profiles.js", 2156, '"stoppedObject"'),
    ("C/api/profiles.js", 2167, "set.analyticsKind"),
    ("C/api/profiles.js", 2421, "readOnly"),
    ("C/api/profiles/vms.detector.json", 412, "Сервер язык не проверяет"),
    ("C/api/fixtures/one-domain.json", 37383, "c0000051"),
    ("C/tests/api-devices.js", 215, "first.length <= 1"),
    ("C/tests/api-devices.js", 2339, "deviceMatch=exact"),
    ("C/tests/api-read.js", 321, "known.domainId"),
    ("C/tests/api-read.js", 326, "if (silent)"),
    ("C/tests/api-view.js", 70, "typeof s.fenced"),
    ("C/tests/api-view.js", 79, "timelineUnavailable"),
    ("C/tests/harness.js", 292, "usableKind"),
    ("C/tools/serve_api.mjs", 96, "206"),
    ("C/webui/src/form/storage/edge.ts", 49, "(own ?? status)"),
    ("C/webui/src/cards/vms.edge/Status.tsx", 75, "status.gaps"),
    ("C/webui/src/shell/storages/EdgeOverview.tsx", 85, "unknownGaps"),
    ("internal/httpapi/unitrender.go", 116, '"gaps": []any{}'),
    ("internal/httpapi/discovery.go", 122, "problem.Write(w, p)"),
    ("internal/discovery/service.go", 214, '"otherClient"'),
    ("internal/httpapi/driver_params.go", 42, 'entry.Kind != "camera"'),
    ("internal/httpapi/units_write.go", 1264, "http.StatusNotFound"),
    ("tests/fakengp/journal_fixture.go", 121, "strings.Cut"),
    ("scripts/stand-fixture.py", 408, "journal и другие"),
    ("tests/acceptance/manifest.yaml", 1875, "Журнал: новые первыми"),
]


@cache
def ref_lines(path):
    if path.startswith(("C/", "C0/")):
        prefix, rest = path.split("/", 1)
        return show(NEW if prefix == "C" else OLD, rest).splitlines()
    return (ROOT / path).read_text().splitlines()


def audit_refs():
    errors = []
    for path, number, fragment in ANCHORS:
        lines = ref_lines(path)
        if not 1 <= number <= len(lines) or fragment not in lines[number - 1]:
            errors.append(f"опора {path}:{number}: {fragment!r}")
    refs = list(REF.finditer(NOTE.read_text()))
    for match in refs:
        path, first, last = match.groups()
        first, last = int(first), int(last or first)
        try:
            lines = ref_lines(path)
        except (OSError, subprocess.CalledProcessError):
            errors.append(f"нет файла {path}")
            continue
        if not 1 <= first <= last <= len(lines):
            errors.append(f"диапазон {match[0]}, строк {len(lines)}")
        else:
            print(f"  {match[0]} {lines[first - 1].strip()[:155]}")
    print(f"Опор {len(ANCHORS)}, ссылок {len(refs)}")
    return errors


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--inventory-only", action="store_true", help="без проверки заметки и свежего отчёта")
    args = parser.parse_args()
    openapi()
    errors = list(fixtures())
    detector_catalog()
    a, b = (inventories(rev) for rev in (OLD, NEW))
    changed = test_diff(a, b)
    gaps = edge_tests(b)
    targets = changed | gaps | {name for name in b if name.startswith((
        "Журнал: новые первыми", "Журнал: отбор по устройству", "Времена набора сдвинуты",
        "Поиск в сети: страницы у candidates",
        "Поиск в сети: сервер и категория", "Добавить из найденного: строка уходит", "Хранилище: replicateFrom",
        "Опции домена: шаблон экспорта", "Репликация: mode all", "Память о камере", "Прореживание frameSkip",
    )) or (b[name][0] == "tests/api-archive.js" and b[name][2].splitlines()[-1].strip() == "}, needs);")
        or re.search(r'"kind:(?:eventsrc|storage)"', b[name][2].splitlines()[-1])}
    manifest_text = (ROOT / MANIFEST).read_text()
    manifest_rows(yaml.compose(manifest_text), targets)
    p4 = next(p for p in yaml.safe_load(manifest_text)["prototypes"] if str(p["id"]) == "4")
    old_path = ROOT / p4["baseline"]
    new_path = WORK / old_path.name.replace(OLD, NEW)
    if not args.inventory_only:
        names = sorted(a.keys() | b.keys(), key=len, reverse=True)
        old_rows, new_rows, issues = baseline(old_path, new_path, names, (len(a), len(b)))
        errors.extend(issues)
        for key in sorted(changed):
            if key in a and key not in old_rows:
                errors.append(f"не найдена строка прежней базы: {key}")
            if key in b and key not in new_rows:
                errors.append(f"не найдена строка новой базы: {key}")
        errors.extend(audit_refs())
    for error in errors:
        print("РАСХОЖДЕНИЕ:", error)
    print(f"Расхождений {len(errors)}")
    return bool(errors)


if __name__ == "__main__":
    raise SystemExit(main())
