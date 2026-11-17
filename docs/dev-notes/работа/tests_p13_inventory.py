#!/usr/bin/env python3
"""Сводит тесты consolem и сохранённые прогоны capabilities прототипа 1.3."""
import json
import pathlib
import re

ROOT = pathlib.Path(__file__).resolve().parents[3]
C = ROOT.parent / "consolem"
W = ROOT / "docs/dev-notes/работа"
SLICES = ("p12", "p13-s1", "p13-s2", "p13-s3")
TARGETS = {"api-units.js", "api-devices.js", "api-storage.js", "api-bulk.js", "api-hardware.js",
           "api-domains.js", "api-cluster.js", "api-archive.js", "api-pages.js"}
DECL = re.compile(r'^[ \t]*(?:(test)\(\s*"|kindTest\(\s*"([^"]+)",\s*"|posTest\(\s*")((?:[^"\\]|\\.)*)"', re.M)
PLUGIN = [
    (r"CONTROLLER", "kind:security_controller/CONTROLLER"),
    (r"\bSENSOR\b|security_controller\/SENSOR", "kind:security_controller/SENSOR"),
    (r"test\.unknown|\bT\b|\bt[12]\(\)", "kind:test.unknown"),
    (r"test\.perunit|\bPER\b", "kind:test.perunit"),
    (r"w2c\.example\/rows|\bROWS\b", "kind:w2c.example/rows"),
    (r"domain\.shared|\bDOC\b", "kind:domain.shared"),
]


def tests(path):
    text = path.read_text(encoding="utf-8")
    matches = list(DECL.finditer(text))
    out = []
    for i, match in enumerate(matches):
        end = matches[i + 1].start() if i + 1 < len(matches) else len(text)
        body = text[match.start():end]
        needs_match = re.search(r"needs:\s*\[([^\]]*)\]", body)
        needs = re.findall(r'"([^"]+)"', needs_match.group(1)) if needs_match else []
        if match.group(2):
            needs = [f"kind:{match.group(2)}", "createUnits", "patchUnit"]
        elif path.name == "api-devices.js" and match.group(0).lstrip().startswith("posTest"):
            needs = ["kind:eventsrc", "implements:vms.pos/1", "patchUnit", "createUnits"] + needs
        if path.name == "api-units.js":
            for rx, need in PLUGIN:
                if re.search(rx, body) and need not in needs:
                    needs.append(need)
        out.append({
            "name": json.loads('"' + match.group(3) + '"'),
            "line": text.count("\n", 0, match.start()) + 1,
            "needs": needs,
            "fx": sorted(set(re.findall(r"\bFX\.([A-Za-z_][A-Za-z_0-9]*)", body))),
            "source": path.name,
        })
    return out


def report(name):
    lines = (W / f"simulate_caps.{name}.out.txt").read_text(encoding="utf-8").splitlines()
    rows = []
    for line in lines:
        match = re.match(r"(PASS|FAIL|SKIP)  (.+)$", line)
        if match:
            rows.append((match.group(1), match.group(2)))
    counts = {status: sum(1 for line in lines if line.startswith(status + "  ")) for status in ("PASS", "FAIL", "SKIP")}
    return rows, counts


def status_of(rows, name):
    found = [status for status, text in rows if text == name or text.startswith(name + " — ")]
    return found[0] if len(found) == 1 else "NOT_FOUND" if not found else "AMBIGUOUS"


def show(item, reports):
    states = "/".join(status_of(reports[name][0], item["name"]) for name in SLICES)
    print(f"{states}\tC/tests/{item['source']}:{item['line']}\t{item['name']}")
    print(f"  needs={json.dumps(item['needs'], ensure_ascii=False)} FX={','.join(item['fx']) or '—'}")


all_tests = [item for path in sorted((C / "tests").glob("api-*.js")) for item in tests(path)]
reports = {name: report(name) for name in SLICES}
for name, (_, counts) in reports.items():
    print(f"REPORT {name}: " + " ".join(f"{key}={value}" for key, value in counts.items()))
print(f"PARSED tests={len(all_tests)}")

for old, new in zip(SLICES, SLICES[1:]):
    changes = []
    for item in all_tests:
        before = status_of(reports[old][0], item["name"])
        after = status_of(reports[new][0], item["name"])
        if before != after and after == "PASS":
            changes.append((item, before, after))
    print(f"\nNEW_PASS {old}->{new}: total={len(changes)} target={sum(i['source'] in TARGETS for i, _, _ in changes)}")
    for item, before, after in changes:
        show(item, reports)

print("\nDEFERRED requested rows")
wanted = {
    ("api-bulk.js", 12), ("api-bulk.js", 30),
    ("api-hardware.js", 211), ("api-hardware.js", 231), ("api-hardware.js", 393),
    ("api-domains.js", 103), ("api-domains.js", 119), ("api-domains.js", 192), ("api-cluster.js", 141),
    ("api-domains.js", 40), ("api-domains.js", 157), ("api-storage.js", 95),
    ("api-archive.js", 96), ("api-archive.js", 125), ("api-archive.js", 330), ("api-archive.js", 345),
    ("api-devices.js", 1077),
}
for item in all_tests:
    if (item["source"], item["line"]) in wanted:
        show(item, reports)
missing = wanted - {(i["source"], i["line"]) for i in all_tests}
print(f"DEFERRED found={len(wanted) - len(missing)} missing={sorted(missing)}")

print("\nRELATED manifest rows for write/move/action/revert")
related = {
    ("api-domains.js", 170), ("api-domains.js", 222), ("api-domains.js", 303),
    ("api-storage.js", 167), ("api-storage.js", 248), ("api-storage.js", 266),
    ("api-storage.js", 282), ("api-storage.js", 303), ("api-archive.js", 138), ("api-archive.js", 152),
}
for item in all_tests:
    if (item["source"], item["line"]) in related:
        show(item, reports)
missing_related = related - {(i["source"], i["line"]) for i in all_tests}
print(f"RELATED found={len(related) - len(missing_related)} missing={sorted(missing_related)}")

print("\nTARGET tests with new operation in needs (including not passing)")
added = {"createUnits", "deleteUnit", "deleteObjects", "getCreatable", "validateUnits", "moveUnit", "runUnitAction", "runKindAction", "startDiscovery", "getDiscovery", "stopDiscovery"}
for item in all_tests:
    if item["source"] in {"api-units.js", "api-devices.js", "api-storage.js"} and added.intersection(item["needs"]):
        show(item, reports)

print("\nSPECIAL report rows")
for name in SLICES:
    for status, text in reports[name][0]:
        if text.startswith("Каждая объявленная операция покрыта тестами"):
            print(f"{name}\t{status}\t{text}")

print("\nNEW_FAIL p13-s2->p13-s3")
new_fail = []
for item in all_tests:
    before = status_of(reports["p13-s2"][0], item["name"])
    after = status_of(reports["p13-s3"][0], item["name"])
    if before != "FAIL" and after == "FAIL":
        new_fail.append(item)
        show(item, reports)
print(f"NEW_FAIL total={len(new_fail)}")
