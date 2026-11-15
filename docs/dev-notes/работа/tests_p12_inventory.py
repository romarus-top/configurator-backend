#!/usr/bin/env python3
"""Сводит тесты и срезы 1.2; только читает источники и сохранённые отчёты."""
import json
import pathlib
import re

ROOT = pathlib.Path(__file__).resolve().parents[3]
C = ROOT.parent / "consolem"
W = ROOT / "docs/dev-notes/работа"


def tests(path):
    text = path.read_text(encoding="utf-8")
    matches = list(re.finditer(r'^[ \t]*test\("((?:[^"\\]|\\.)*)"', text, re.M))
    out = []
    for i, match in enumerate(matches):
        end = matches[i + 1].start() if i + 1 < len(matches) else len(text)
        body = text[match.start():end]
        needs_match = re.search(r'needs:\s*\[([^\]]*)\]', body)
        needs = re.findall(r'"([^"]+)"', needs_match.group(1)) if needs_match else []
        out.append({
            "name": json.loads('"' + match.group(1) + '"'),
            "line": text.count("\n", 0, match.start()) + 1,
            "needs": needs,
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


all_tests = [item for path in sorted((C / "tests").glob("api-*.js")) for item in tests(path)]
reports = {name: report(name) for name in ("p11", "p12")}
for name, (_, counts) in reports.items():
    print(f"REPORT {name}: " + " ".join(f"{key}={value}" for key, value in counts.items()))

changes = []
for item in all_tests:
    old = status_of(reports["p11"][0], item["name"])
    new = status_of(reports["p12"][0], item["name"])
    if old != new:
        changes.append((item, old, new))
print(f"\nCHANGES p11 -> p12: {len(changes)}")
for item, old, new in changes:
    print(f"{old}->{new}\tC/tests/{item['source']}:{item['line']}\t{item['name']}")


def selected(item):
    if item["source"] == "api-hardware.js" and 84 <= item["line"] <= 467:
        return not ({"deleteUnit", "deleteObjects"} & set(item["needs"]))
    if item["source"] == "api-pages.js":
        return item["name"].startswith("Папка: состав — шаги folders")
    if item["source"] == "api-bulk.js":
        return "createOperation" in item["needs"]
    return False


chosen = [item for item in all_tests if selected(item)]
print(f"\nSELECTED total={len(chosen)}")
for source in ("api-hardware.js", "api-pages.js", "api-bulk.js"):
    print(f"SELECTED {source}={sum(item['source'] == source for item in chosen)}")
for item in chosen:
    print(f"{status_of(reports['p12'][0], item['name'])}\tC/tests/{item['source']}:{item['line']}\tneeds={json.dumps(item['needs'], ensure_ascii=False)}\t{item['name']}")

new_pass_outside = [item for item, old, new in changes if new == "PASS" and not selected(item)]
print(f"\nNEW_PASS_OUTSIDE total={len(new_pass_outside)}")
for item in new_pass_outside:
    print(f"C/tests/{item['source']}:{item['line']}\t{item['name']}")

bulk = tests(C / "tests/api-bulk.js")
print(f"\nAPI_BULK total={len(bulk)} deleteObjects={sum('deleteObjects' in item['needs'] for item in bulk)} createOperation={sum('createOperation' in item['needs'] for item in bulk)}")
for item in bulk:
    print(f"C/tests/api-bulk.js:{item['line']}\tneeds={json.dumps(item['needs'], ensure_ascii=False)}\t{item['name']}")

manifest = (ROOT / "tests/acceptance/manifest.yaml").read_text(encoding="utf-8").splitlines()
planned = [re.match(r"  (\w+):", line).group(1) for line in manifest if re.match(r"  (\w+): .*prototype: \"1\.2\"", line)]
print(f"\nCAPABILITIES operations={len(planned)} features=0 list={','.join(planned)}")

in_11 = False
in_required = False
required_11 = []
for line in manifest:
    if line.startswith('  - id: "1.1"'):
        in_11 = True
        continue
    if in_11 and line.startswith("  - id:"):
        break
    if in_11 and line.strip() == "required:":
        in_required = True
        continue
    if in_required and line.startswith("      - "):
        required_11.append(line)
    elif in_required and line.startswith("    ") and not line.startswith("      "):
        in_required = False
print(f"REQUIRED inherited_1.1={len(required_11)} new_1.2={len(chosen)} total={len(required_11) + len(chosen)}")
