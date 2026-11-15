#!/usr/bin/env python3
"""Сводит тесты и срезы 1.1, свойства камеры и данные one-domain; только читает источники."""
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
        match = re.match(r"(PASS|FAIL|SKIP)  (.+)$", line)
        if match:
            rows.append((match.group(1), match.group(2)))
    counts = {status: sum(1 for line in lines if line.startswith(status + "  ")) for status in ("PASS", "FAIL", "SKIP")}
    return rows, counts


def status_of(rows, name):
    found = [status for status, text in rows if text == name or text.startswith(name + " — ")]
    return found[0] if len(found) == 1 else "NOT_FOUND" if not found else "AMBIGUOUS"


all_tests = [item for path in sorted((C / "tests").glob("api-*.js")) for item in tests(path)]
names = ["p03", "p11"] + [name for name in ("p11-list", "p11-history", "p11-ops", "p11-delete") if (W / f"simulate_caps.{name}.out.txt").exists()]
reports = {name: report(name) for name in names}
for name, (_, counts) in reports.items():
    print(f"REPORT {name}: " + " ".join(f"{key}={value}" for key, value in counts.items()))

for right in names[1:]:
    changes = []
    for item in all_tests:
        old = status_of(reports["p03"][0], item["name"])
        new = status_of(reports[right][0], item["name"])
        if old != new:
            source = next(path for path in sorted((C / "tests").glob("api-*.js")) if item in tests(path))
            changes.append((item["name"], old, new, source.name, item["line"]))
    print(f"\nCHANGES p03 -> {right}: {len(changes)}")
    for name, old, new, source, line in changes:
        print(f"{old}->{new}\tC/tests/{source}:{line}\t{name}")

print("\nHARDWARE")
for item in tests(C / "tests/api-hardware.js"):
    statuses = " ".join(f"{name}={status_of(reports[name][0], item['name'])}" for name in names)
    print(f"C/tests/api-hardware.js:{item['line']}\t{statuses}\t{item['name']}")

passed03 = (ROOT / "tests/acceptance/passed-0.3.txt").read_text(encoding="utf-8").splitlines()
print(f"\nPASSED_03 required_lines={len(passed03)}")
for name in names:
    missing = [line for line in passed03 if status_of(reports[name][0], line) != "PASS"]
    print(f"PASSED_03 {name} not_pass={len(missing)}")

kinds = json.loads((ROOT / "internal/kinds/data/kinds.json").read_text(encoding="utf-8"))
camera = next(item for item in kinds["items"] if item["kind"] == "camera")
profile = next(item for item in kinds["profiles"] if item["id"] == "vms.camera/1")
source_text = (ROOT / "internal/kinds/source.go").read_text(encoding="utf-8")
sources = set(re.findall(r'\{kind: "camera", prop: "([^"]+)"', source_text))
print(f"\nCAMERA schema_properties={len(camera['schema']['properties'])} profile_properties={len(profile['properties'])}")
dispositions = {"writable": [], "readonly": [], "secret": []}
for prop in profile["properties"]:
    schema = camera["schema"]["properties"][prop]
    flags = [flag for flag in ("readOnly", "x-immutable", "writeOnly") if schema.get(flag)]
    disposition = "readonly" if "readOnly" in flags or "x-immutable" in flags else "secret" if "writeOnly" in flags else "writable"
    dispositions[disposition].append(prop)
    print(f"CAMERA {prop}\t{disposition}\tsource={'yes' if prop in sources else 'no'}\tflags={','.join(flags) or '-'}")
for disposition, props in dispositions.items():
    print(f"CAMERA_{disposition.upper()} count={len(props)} source_yes={sum(prop in sources for prop in props)} source_no={sum(prop not in sources for prop in props)}")

fixture = json.loads((C / "api/fixtures/one-domain.json").read_text(encoding="utf-8"))
cameras = [unit for unit in fixture["units"] if unit.get("kind") == "camera"]
main = next(unit for unit in cameras if unit["name"] == "Главный вход")
servers = [unit for unit in fixture["units"] if unit.get("kind") == "server"]
offline_servers = {server["uid"] for server in servers if (server.get("status") or {}).get("link") == "offline" and (server.get("properties") or {}).get("allocated", True)}
offline = next(unit for unit in cameras if (unit.get("properties") or {}).get("serverId") in offline_servers)
licensed = [unit for unit in cameras if (unit.get("status") or {}).get("licenseExceeded")]
print(f"\nFIXTURE cameras={len(cameras)} main={main['uid']} version={main['version']} offline={offline['uid']} licenseExceeded={len(licensed)}")
print(f"FIXTURE main_properties={json.dumps(main.get('properties', {}), ensure_ascii=False, sort_keys=True)}")
print(f"FIXTURE main_folders={main.get('folders', [])}")
