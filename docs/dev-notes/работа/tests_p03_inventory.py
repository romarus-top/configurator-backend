#!/usr/bin/env python3
"""Сводит тесты 0.3 и статусы прогонов эталона; только читает consolem и отчёты."""
import json
import pathlib
import re

ROOT = pathlib.Path(__file__).resolve().parents[3]
C = ROOT.parent / "consolem"
W = ROOT / "docs/dev-notes/работа"


def tests(path):
    text = path.read_text(encoding="utf-8")
    matches = list(re.finditer(r'^\s*test\("((?:[^"\\]|\\.)*)"', text, re.M))
    out = []
    for i, match in enumerate(matches):
        end = matches[i + 1].start() if i + 1 < len(matches) else len(text)
        out.append({
            "name": json.loads('"' + match.group(1) + '"'),
            "line": text.count("\n", 0, match.start()) + 1,
            "body": text[match.start():end],
        })
    return out


def report(name):
    lines = (W / f"simulate_caps.{name}.out.txt").read_text(encoding="utf-8").splitlines()
    rows = []
    for line in lines:
        m = re.match(r"(PASS|FAIL|SKIP)  (.+)$", line)
        if m:
            rows.append((m.group(1), m.group(2)))
    counts = {s: sum(1 for line in lines if line.startswith(s + "  ")) for s in ("PASS", "FAIL", "SKIP")}
    return rows, counts


def status_of(rows, name):
    found = [status for status, text in rows if text == name or text.startswith(name + " — ")]
    return found[0] if len(found) == 1 else "NOT_FOUND" if not found else "AMBIGUOUS"


all_tests = [item for path in sorted((C / "tests").glob("api-*.js")) for item in tests(path)]
reports = {name: report(name) for name in ("p02b", "p03", "p03-patch")}
for name, (_, counts) in reports.items():
    print(f"REPORT {name}: " + " ".join(f"{key}={value}" for key, value in counts.items()))

for left, right in (("p02b", "p03"), ("p03", "p03-patch")):
    changes = []
    for item in all_tests:
        old = status_of(reports[left][0], item["name"])
        new = status_of(reports[right][0], item["name"])
        if old != new:
            changes.append((item["name"], old, new))
    print(f"\nCHANGES {left} -> {right}: {len(changes)}")
    for name, old, new in changes:
        print(f"{old}->{new}\t{name}")

pages = tests(C / "tests/api-pages.js")
print(f"\nAPI-PAGES tests={len(pages)}")
for name in ("p02b", "p03", "p03-patch"):
    counts = {status: 0 for status in ("PASS", "FAIL", "SKIP", "NOT_FOUND")}
    for item in pages:
        counts[status_of(reports[name][0], item["name"])] += 1
    print(f"API-PAGES {name}: " + " ".join(f"{key}={value}" for key, value in counts.items()))
for number, item in enumerate(pages, 1):
    statuses = [f"{name}={status_of(reports[name][0], item['name'])}" for name in ("p02b", "p03", "p03-patch")]
    print(f"{number}\tC/tests/api-pages.js:{item['line']}\t{' '.join(statuses)}\t{item['name']}")

needles = re.compile(r"Last-Event-ID|stream\.reset|stream-elsewhere|/watch|tree\.changed|entity\.(?:created|changed|deleted)")
print("\nSTREAM TESTS OUTSIDE API-PAGES")
stream_items = []
for path in sorted((C / "tests").glob("api-*.js")):
    if path.name == "api-pages.js":
        continue
    for item in tests(path):
        if needles.search(item["body"]):
            stream_items.append((path, item))
            status = status_of(reports["p03"][0], item["name"])
            print(f"C/tests/{path.name}:{item['line']}\tp03={status}\t{item['name']}")
print(f"STREAM outside total={len(stream_items)} p03_pass={sum(status_of(reports['p03'][0], item['name']) == 'PASS' for _, item in stream_items)}")

spec = json.loads((C / "api/openapi.json").read_text(encoding="utf-8"))
stream_schema = spec["components"]["schemas"]["StreamMessage"]
print(f"STREAM types={len(stream_schema['properties']['type']['enum'])} required={','.join(stream_schema['required'])}")
params = spec["paths"]["/units"]["get"]["parameters"]
print(f"\nLISTUNITS parameters={len(params)}")
for param in params:
    print(param["name"])

passed02 = (ROOT / "tests/acceptance/passed-0.2.txt").read_text(encoding="utf-8").splitlines()
print(f"PASSED_02 required_lines={len(passed02)}")
fixture = json.loads((C / "api/fixtures/one-domain.json").read_text(encoding="utf-8"))
cameras = [u for u in fixture["units"] if u.get("kind") == "camera"]
enabled = [u for u in cameras if (u.get("properties") or {}).get("enabled") is not False]
offline = [u for u in enabled if (u.get("status") or {}).get("link") == "offline"]
print(f"FIXTURE cameras={len(cameras)} enabled={len(enabled)} enabled_offline={len(offline)}")
print(f"FIXTURE watchMax={fixture['reference']['limits']['watchMax']} idsMax={fixture['reference']['limits']['idsMax']}")
