#!/usr/bin/env python3
"""Сравнивает контракт, объявления тестов и базы этапа 4, проверяет опоры и ссылки заметки."""
import argparse
from collections import Counter
from functools import cache
import json
from pathlib import Path
import re
import subprocess
import tempfile

import yaml

ROOT = Path(__file__).resolve().parents[3]
WORK = Path(__file__).resolve().parent
CONSOLEM = ROOT.parent / "consolem"
OLD, NEW = "07362540", "c698371e"
NOTE = WORK.parent / "контракт-пин-c698371e.md"
MANIFEST = "tests/acceptance/manifest.yaml"
JS_STRING = r'"(?:[^"\\]|\\.)*"'
START = re.compile(rf'^  (?:test|posTest|kindTest)\((?:{JS_STRING}, )?({JS_STRING}),', re.M)
END = re.compile(r'^  \}\s*(?:, [^\n]*)?\);', re.M)
REPORT = re.compile(r"^(PASS|FAIL|SKIP)  (?:\[[^\]]+\] )?(.*)$")


def git(*args):
    return subprocess.check_output(["git", "-C", CONSOLEM, *args], text=True)


@cache
def show(revision, path):
    return git("show", f"{revision}:{path}")


def operations(doc):
    return {op["operationId"]: op for path in doc["paths"].values()
            for op in path.values() if isinstance(op, dict) and "operationId" in op}


def contract():
    old, new = (json.loads(show(rev, "api/openapi.json")) for rev in (OLD, NEW))
    old_ops, new_ops = operations(old), operations(new)
    print(f"OpenAPI {old['info']['version']} → {new['info']['version']}: операции {len(old_ops)} → {len(new_ops)}")
    a, b = (doc["components"]["schemas"] for doc in (old, new))
    print(f"Схемы {len(a)} → {len(b)}; изменено {sum(a.get(k) != b.get(k) for k in a.keys() | b.keys())}")
    for op in sorted(old_ops.keys() | new_ops.keys()):
        a, b = old_ops.get(op, {}), new_ops.get(op, {})
        changes = [key for key in sorted(a.keys() | b.keys()) if a.get(key) != b.get(key)]
        if "responses" in changes:
            changes.remove("responses")
            x, y = a.get("responses", {}), b.get("responses", {})
            changes.extend(f"responses.{code}" for code in sorted(x.keys() | y.keys()) if x.get(code) != y.get(code))
        if changes:
            print(f"  {op}: {', '.join(changes)}")
    for path in ("tests/harness.js", "tests/api.html", "tools/check_stand.py", "tools/serve_api.mjs"):
        print(f"{path}: {'прежний' if show(OLD, path) == show(NEW, path) else 'изменён'}")
    references = []
    for rev in (OLD, NEW):
        fx = json.loads(show(rev, "api/fixtures/one-domain.json"))
        references.append(fx["reference"])
        camera = next(k for k in fx["kinds"] if k["kind"] == "camera")
        ptz = next(x for x in camera["actions"] if x["id"] == "ptz.test")
        off = [u["uid"] for u in fx["units"] if u.get("status", {}).get("observed", {}).get("archiveJobs") is False]
        print(f"one-domain {rev}: ptz.test.right={ptz.get('right')}; archiveJobs=false: {off}")
    print(f"Справочник reference набора: {'прежний' if references[0] == references[1] else 'изменён'}")
    cat = json.loads((ROOT / "internal/kinds/data/kinds.json").read_text())
    camera = next(k for k in cat["items"] if k["kind"] == "camera")
    profiles = {p["id"]: p for p in cat["profiles"]}
    for code in ("vms.detector/1", "vms.ptz/1", "vms.subdetector/1"):
        print(f"Каталог бакенда {code}: {profiles.get(code, {}).get('version', 'нет')}")
    keys = ("stopTimeSec", "stopWaitSec")
    print(f"Каталог бакенда: поля остановки {sorted(set(keys) & set(profiles['vms.detector/1']['properties']))}; "
          f"ptz.test={any(a['id'] == 'ptz.test' for a in camera['actions'])}; "
          f"archiveJobs в справочнике профиля={'archiveJobs' in profiles['vms.camera/1']['status']}; "
          f"классы={sorted({c for k in cat['items'] if (a := k.get('access')) for c in [a['class'], *(x['class'] for x in a.get('also', []))]})}")


def tests(rev):
    result = {}
    for path in git("ls-tree", "-r", "--name-only", rev, "tests").splitlines():
        if not re.fullmatch(r"tests/api-.*\.js", path):
            continue
        source = show(rev, path)
        starts = list(START.finditer(source))
        for index, start in enumerate(starts):
            next_start = starts[index + 1].start() if index + 1 < len(starts) else len(source)
            end = END.search(source, start.end(), next_start)
            if end is None:
                raise ValueError(f"не найден конец объявления: {rev}:{path}: {start[1]}")
            name = json.loads(start[1])
            if name in result:
                raise ValueError(f"повтор заголовка: {rev}:{path}: {name}")
            result[name] = (path, source.count("\n", 0, start.start()) + 1, source[start.start():end.end()])
    return result


def test_diff(old, new):
    added, removed = new.keys() - old.keys(), old.keys() - new.keys()
    changed = {name for name in old.keys() & new.keys() if old[name][2] != new[name][2]}
    print(f"Тесты с буквальным заголовком {len(old)} → {len(new)}; добавлено {len(added)}, снято {len(removed)}, "
          f"изменено под прежним именем {len(changed)}")
    renames = []
    for a in sorted(removed):
        for b in sorted(added):
            if old[a][2].replace(json.dumps(a, ensure_ascii=False), '""', 1) == new[b][2].replace(
                json.dumps(b, ensure_ascii=False), '""', 1
            ):
                renames.append((a, b))
    print(f"Чистые переименования {len(renames)} (совпадает тело и параметры); разделение см. по телам")
    for tag, names, index in (("+", added, new), ("-", removed, old), ("~", changed, new)):
        for name in sorted(names):
            path, line, body = index[name]
            print(f"{tag} {path}:{line} {name}")
            print(f"    {body.splitlines()[-1].strip()}")
    return added | removed | changed


def manifest_rows(old, new, delta):
    document = yaml.compose((ROOT / MANIFEST).read_text())
    prototypes = next(value for key, value in document.value if key.value == "prototypes")
    targets = {}
    for field in ("known_fail", "stand_known_fail", "required"):
        for proto in prototypes.value:
            fields = {key.value: value for key, value in proto.value}
            for value in getattr(fields.get(field), "value", []):
                attrs = ({key.value: attr.value for key, attr in value.value}
                         if isinstance(value, yaml.MappingNode) else {"test": value.value})
                name = attrs["test"]
                body = new.get(name, old.get(name, (None, None, "")))[2]
                if name in delta:
                    group = "изменённый тест"
                elif re.search(r"/test/kinds/|testKindPath\(", body):
                    group = "testPutKind"
                elif re.search(r'/test/clock["\x27]', body):
                    group = "прямой testClock"
                elif field == "stand_known_fail" and "/test/events" in attrs.get("reason", "") and "404" in attrs["reason"]:
                    group = "testEvent: 404 на стенде"
                else:
                    continue
                targets.setdefault(group, []).append((fields["id"].value, field, value.start_mark.line + 1, name))
    print("Строки манифеста по вызовам в теле (testPutKind, прямой testClock), отказу стенда 404 и дельте тестов")
    for group, rows in sorted(targets.items()):
        print(f"  {group}: {len(rows)}")
        for proto, field, line, name in rows:
            print(f"    {proto} {field} {MANIFEST}:{line} {name}")
    print(f"Всего отобрано {sum(map(len, targets.values()))} строк; совпадения с дельтой {len(targets.get('изменённый тест', []))}")
    put_kind = targets.get("testPutKind", [])
    reaches_put = [row for row in put_kind if row[3].startswith(("Событие с rule:false", "вид с обязательным секретом"))]
    print(f"Кандидаты FAIL → SKIP после testPutKind NO_ROUTE: {len(reaches_put)} строк; "
          f"отказы до testPutKind: {len(put_kind) - len(reaches_put)}")
    stand_names = {row[3] for row in targets.get("testEvent: 404 на стенде", [])}
    required = []
    for proto in prototypes.value:
        fields = {key.value: value for key, value in proto.value}
        for value in getattr(fields.get("required"), "value", []):
            if isinstance(value, yaml.ScalarNode) and value.value in stand_names:
                required.append((fields["id"].value, value.start_mark.line + 1, value.value))
    print(f"Прямые required для этих stand_known_fail: {len(required)}")
    for proto, line, name in required:
        print(f"    {proto} required {MANIFEST}:{line} {name}")
    return yaml.safe_load((ROOT / MANIFEST).read_text())


def read_report(path, names, revision):
    lines = path.read_text().splitlines()
    if not lines or f"rev={revision};" not in lines[0] or not lines[-1].startswith("RESULT "):
        raise ValueError(f"нет полного отчёта ожидаемой ревизии: {path}")
    by_name = {}
    for line in lines:
        match = REPORT.match(line)
        if match:
            status, detail = match.groups()
            name = next((name for name in names if detail == name or detail.startswith(name + " — ")), None)
            if name is None:
                name = detail.split(" — ", 1)[0]
            if name in by_name:
                raise ValueError(f"повтор в отчёте {path.name}: {name}")
            by_name[name] = status
    return by_name


def baseline(manifest, old, new):
    p4 = next(item for item in manifest["prototypes"] if item["id"] == "4")
    prev = ROOT / p4["baseline"]
    fresh = WORK / prev.name.replace(OLD, NEW)
    if not fresh.exists():
        return ["нет новой базы этапа 4"]
    names = sorted(old.keys() | new.keys(), key=len, reverse=True)
    a, b = (read_report(path, names, rev) for path, rev in ((prev, OLD), (fresh, NEW)))
    counts = lambda rows: "/".join(str(Counter(rows.values())[key]) for key in ("PASS", "FAIL", "SKIP"))
    print(f"База этапа 4 PASS/FAIL/SKIP: {counts(a)} → {counts(b)}")
    print(f"Совпадающие имена со сменой статуса: {sum(a[k] != b[k] for k in a.keys() & b.keys())}")
    for name in sorted(a.keys() | b.keys()):
        if a.get(name) != b.get(name):
            print(f"  {a.get(name, '—')} → {b.get(name, '—')} {name}")
    header = lambda path: path.read_text().splitlines()[0].split("; ops=", 1)[1]
    flags = lambda path: path.read_text().splitlines()[1]
    return [] if (header(prev), flags(prev)) == (header(fresh), flags(fresh)) else ["разные параметры баз"]


ANCHORS = [
    ("C/api/openapi.json", 2945, '"minItems": 1'),
    ("C/api/openapi.json", 3529, "Access-Control-Expose-Headers"),
    ("C/api/openapi.json", 21860, '"additionalProperties": false'),
    ("C/api/BACKEND.md", 568, "404 NO_ROUTE"),
    ("C/api/server.js", 7236, '.join(", ")'),
    ("C/tests/harness.js", 89, 'res.body.code === "NO_ROUTE"'),
    ("C/tests/api-journal.js", 77, "/journal/export?limit=5"),
    ("C/tests/api-access.js", 532, '"class:tel"'),
    ("C/tests/api-archive.js", 652, "env.builtin"),
    ("internal/httpapi/testsupport.go", 99, "problem.CodeNotFound"),
    ("internal/httpapi/routes.go", 174, "problem.CodeTestSupportOff"),
    ("internal/journal/reader.go", 458, 'node.link == "online"'),
    ("internal/httpapi/journal_export.go", 169, '"limit", "cursor"'),
    ("internal/httpapi/cors.go", 30, "Access-Control-Expose-Headers"),
]
LINK = re.compile(r'(?P<path>(?:(?:C0?|[\w.-]+)/)+[\w.-]+):(?P<start>\d+)(?:-(?P<end>\d+))?')


@cache
def lines(path):
    if path.startswith(("C/", "C0/")):
        prefix, rest = path.split("/", 1)
        return show(NEW if prefix == "C" else OLD, rest).splitlines()
    return (ROOT / path).read_text().splitlines()


def audit():
    errors = []
    for path, line, expected in ANCHORS:
        content = lines(path)
        if line > len(content) or expected not in content[line - 1]:
            errors.append(f"опора {path}:{line}: {expected!r}")
    refs = list(LINK.finditer(NOTE.read_text()))
    for ref in refs:
        path, start, end = ref.group("path", "start", "end")
        start, end = int(start), int(end or start)
        try:
            content = lines(path)
            if not 1 <= start <= end <= len(content):
                errors.append(f"диапазон {ref[0]} (строк {len(content)})")
            else:
                print(f"  {ref[0]} {content[start - 1].strip()[:120]}")
        except (OSError, subprocess.CalledProcessError):
            errors.append(f"файл {path}")
    print(f"Опор {len(ANCHORS)}, ссылок {len(refs)}")
    return errors


def probe_routes():
    source = r'''
package main

import (
    "encoding/json"
    "fmt"
    "net/http/httptest"
    "strings"

    "configurator-backend/api"
    "configurator-backend/internal/caps"
    "configurator-backend/internal/httpapi"
)

func main() {
    table, err := caps.Load(api.OpenAPI)
    if err != nil {
        panic(err)
    }
    scenarios := [][2]string{
        {"PUT", "/test/kinds/camera"}, {"PUT", "/test/kinds/vendor%2Fkind"},
        {"POST", "/test/clock"}, {"POST", "/test/events"}, {"POST", "/test/partial"},
        {"POST", "/test/warmup"}, {"POST", "/test/act-as"}, {"POST", "/test/stream-elsewhere"},
        {"POST", "/test/unknown"},
    }
    for _, enabled := range []bool{false, true} {
        handler := httpapi.New(httpapi.Deps{Caps: table, Tests: httpapi.TestSupport{Enabled: enabled}})
        for _, scenario := range scenarios {
            result := httptest.NewRecorder()
            handler.ServeHTTP(result, httptest.NewRequest(scenario[0], scenario[1], strings.NewReader("{}")))
            var problem struct { Code string }
            if result.Code == 404 {
                if err := json.Unmarshal(result.Body.Bytes(), &problem); err != nil {
                    panic(err)
                }
            }
            fmt.Printf("  enabled=%t %s %s → %d", enabled, scenario[0], scenario[1], result.Code)
            if problem.Code != "" {
                fmt.Print(" ", problem.Code)
            }
            fmt.Println()
        }
    }
}
'''
    print("Локальная проба маршрутов в памяти (без Flags и Signaler):")
    with tempfile.TemporaryDirectory(prefix="pin-routes-", dir=WORK) as directory:
        path = Path(directory) / "main.go"
        path.write_text(source)
        print(subprocess.check_output(["go", "run", path], cwd=ROOT, text=True), end="")


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--inventory", action="store_true", help="инвентарь без проверки заметки")
    cli.add_argument("--probe-routes", action="store_true", help="добавить локальную пробу маршрутов через httptest")
    args = cli.parse_args()
    contract()
    old, new = tests(OLD), tests(NEW)
    manifest = manifest_rows(old, new, test_diff(old, new))
    errors = baseline(manifest, old, new)
    if args.probe_routes:
        probe_routes()
    if args.inventory:
        for error in errors:
            print(error)
        return
    errors += audit()
    for error in errors:
        print(f"РАСХОЖДЕНИЕ {error}")
    print(f"Расхождений {len(errors)}")
    raise SystemExit(bool(errors))


if __name__ == "__main__":
    main()
