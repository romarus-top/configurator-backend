#!/usr/bin/env python3
"""Инвентарь тестов consolem для этапа 3.2 и сравнение двух прогонов."""
import json
import pathlib
import re
from collections import Counter

ROOT = pathlib.Path(__file__).resolve().parents[3]
C = ROOT.parent / "consolem"
W = ROOT / "docs/dev-notes/работа"
REPORTS = {
    "base": W / "simulate_caps.p31-s5.out.txt",
    "no": W / "simulate_caps.p32-no-apply.out.txt",
    "yes": W / "simulate_caps.p32-with-apply.out.txt",
}
DECL = re.compile(r'^[ \t]*test\(\s*"((?:[^"\\]|\\.)*)"', re.M)
MAIN_READ = {34, 68, 78, 161, 204, 248, 255, 263, 271}
POLICY = {604, 634, 656, 678, 717, 754}
APPLY = {50, 69, 78, 94, 110, 136, 152, 169, 214, 238, 250, 286, 335, 366, 376, 391, 434, 571}
LOGIN_ACCESS = {214, 238, 274, 286, 300, 323, 489, 513, 717, 754}
ME_READ = {68, 248, 263, 271}
GROUP_NAMES = {
    "read": "чтение модели",
    "apply": "applyAccess",
    "catalog": "каталоги",
    "history": "история",
    "policy": "политика и блокировка",
    "me": "getMe",
    "mechanism": "механизм",
    "other": "вне среза",
}


def tests(path):
    text = path.read_text(encoding="utf-8")
    file_layer = re.search(r'ApiTest\.fileLayer\("([^"]+)"\)', text)
    default_layer = file_layer.group(1) if file_layer else None
    prefix_block = re.search(r'ApiTest\.prefixLayers\(\[(.*?)\]\)', text, re.S)
    prefixes = re.findall(r'\["([^"]+)",\s*"([^"]+)"\]', prefix_block.group(1)) if prefix_block else []
    matches = list(DECL.finditer(text))
    out = []
    for i, match in enumerate(matches):
        end = matches[i + 1].start() if i + 1 < len(matches) else len(text)
        body = text[match.start():end]
        name = json.loads('"' + match.group(1) + '"')
        needs_match = re.search(r"needs:\s*\[([^\]]*)\]", body)
        raw_needs = needs_match.group(1) if needs_match else ""
        needs = re.findall(r'"([^"]+)"', raw_needs) + re.findall(r'`([^`]+)`', raw_needs)
        needs = [n.replace("${AREA}", "core.domain/1").replace("${FOLDER}", "core.folder/1") for n in needs]
        explicit_layer = re.search(r'layer:\s*"([^"]+)"', body)
        layer = explicit_layer.group(1) if explicit_layer else None
        if not layer:
            layer = next((value for prefix, value in prefixes if name.startswith(prefix)), default_layer)
        since_match = re.search(r'since:\s*"([^"]+)"', body)
        since = since_match.group(1) if since_match else None
        if layer and layer.startswith("profile:"):
            token = layer + ("@" + since if since else "")
            if token not in needs:
                needs.append(token)
        out.append({
            "name": name,
            "line": text.count("\n", 0, match.start()) + 1,
            "needs": needs,
            "since": since,
            "layer": layer,
            "fx": sorted(set(re.findall(r"\bFX\.([A-Za-z_][A-Za-z_0-9]*)", body))),
            "source": path.name,
            "body": body,
            "paths": sorted(set(re.findall(r'["`](/(?:access|me)(?:/[^"`?]*)?)', body))),
        })
    return out


def report(path):
    if not path.is_file():
        return [], {key: "NOT_RUN" for key in ("PASS", "FAIL", "SKIP")}
    lines = path.read_text(encoding="utf-8").splitlines()
    rows = []
    for number, line in enumerate(lines, 1):
        match = re.match(r"(PASS|FAIL|SKIP)  (.+)$", line)
        if match:
            rows.append((match.group(1), match.group(2), number))
    counts = {status: sum(1 for line in lines if line.startswith(status + "  ")) for status in ("PASS", "FAIL", "SKIP")}
    return rows, counts


def status_of(rows, name):
    found = []
    for status, text, number in rows:
        clean = re.sub(r"^\[[^]]+\] ", "", text)
        if clean == name or clean.startswith(name + " — "):
            found.append((status, number, clean))
    return found[0] if len(found) == 1 else ("NOT_FOUND", None, name) if not found else ("AMBIGUOUS", None, name)


def group_of(item):
    source, line = item["source"], item["line"]
    if source == "api-access.js":
        if line in POLICY:
            return "policy"
        if line in {382, 531}:
            return "catalog"
        if line in APPLY:
            return "apply"
        if line == 553:
            return "other"
        return "read"
    if source == "api-domains.js" and line == 703:
        return "policy"
    if source == "api-pages.js" and line == 525:
        return "apply"
    if source == "api-pages.js" and line == 29:
        return "history"
    if source == "api-read.js" and line in {34, 161}:
        return "mechanism"
    if source == "api-read.js" and line == 78:
        return "history"
    if "/me" in item["paths"]:
        return "me"
    return "read"


def is_main(item):
    source, line = item["source"], item["line"]
    if source == "api-access.js":
        return True
    if source == "api-read.js" and line in MAIN_READ:
        return True
    if source == "api-pages.js" and line in {29, 525}:
        return True
    if source == "api-domains.js" and line == 703:
        return True
    return "/me" in item["paths"]


def needs_login(item):
    source, line = item["source"], item["line"]
    if source == "api-access.js":
        return line in LOGIN_ACCESS
    if source == "api-read.js":
        return line == 263
    if source == "api-automation.js":
        return line in {394, 409, 450, 466, 491, 500, 519, 540, 552, 568, 579, 595, 615, 624, 645, 684, 1015}
    if source == "api-units.js" and line == 156:
        return True
    return "actAs" in item["body"]


def is_role_test(item):
    source, line = item["source"], item["line"]
    if is_main(item):
        return False
    if source == "api-automation.js":
        return line in {394, 409, 418, 450, 466, 491, 500, 519, 540, 552, 568, 579, 595, 615, 624, 645, 684, 1015}
    if source == "api-units.js" and line == 156:
        return True
    return "actAs" in item["body"]


def candidate(item, states):
    source, line = item["source"], item["line"]
    group = group_of(item)
    if group in {"apply", "policy"}:
        return "решает владелец"
    if group == "catalog":
        return "после стенда"
    if group == "other":
        return "нет"
    if source == "api-read.js" and line in {78, 161, 204}:
        return "нет" if line != 161 else "решает владелец"
    if source == "api-pages.js" and line == 29:
        return "нет"
    if needs_login(item):
        return "после стенда"
    if source == "api-access.js" and line in {300, 323, 489, 513}:
        return "после стенда"
    if group == "me":
        return "после стенда" if source == "api-read.js" and line == 263 else "нет"
    if states["no"][0] == "PASS":
        return "да"
    if states["yes"][0] == "PASS":
        return "да"
    return "после стенда"


FP_LINES = {
    "api-access.js": {214, 238, 366, 391, 434, 489, 513, 571, 634, 717, 754},
    "api-automation.js": {450, 466, 491, 500, 519, 540, 552, 568, 579, 595, 615, 624, 645, 684, 1015},
    "api-read.js": {248, 255},
    "api-export.js": {272},
    "api-pages.js": {600},
    "api-rules.js": {341, 378},
    "api-units.js": {156},
}
STAND_LINES = {"api-access.js": {571}, "api-export.js": {272}}


def data_of(item):
    names = []
    for key in item["fx"]:
        if key not in names:
            names.append(key)
    if (item["source"] == "api-access.js" or is_role_test(item)) and "access" not in names:
        names.insert(0, "access")
    if item["source"] == "api-access.js" and item["line"] in {335, 366, 553}:
        names.append("streamAccounts")
    if item["source"] == "api-access.js" and item["line"] in {382, 531}:
        names.append("catalogs=0")
    if item["line"] in FP_LINES.get(item["source"], set()):
        names.append("fixturePatch")
    if item["line"] in STAND_LINES.get(item["source"], set()):
        names.append("stand")
    return ",".join(names) or "—"


def print_item(item, reports):
    states = {key: status_of(rows, item["name"]) for key, (rows, _) in reports.items()}
    status_text = "/".join(states[key][0] for key in ("no", "yes"))
    refs = "/".join(str(states[key][1] or "—") for key in ("no", "yes"))
    print(f"{group_of(item)}\tC/tests/{item['source']}:{item['line']}\t{item['name']}")
    print(f"  needs={json.dumps(item['needs'], ensure_ascii=False)} since={item['since']} layer={item['layer']}")
    print(f"  no/yes={status_text} reportLines={refs} data={data_of(item)} login={'да' if needs_login(item) else 'нет'} candidate={candidate(item, states)} paths={','.join(item['paths']) or '—'}")


all_tests = [item for path in sorted((C / "tests").glob("api-*.js")) for item in tests(path)]
reports = {key: report(path) for key, path in REPORTS.items()}
for key, (_, counts) in reports.items():
    print(f"REPORT {key}: " + " ".join(f"{k}={v}" for k, v in counts.items()))
print(f"PARSED tests={len(all_tests)}")

main = [item for item in all_tests if is_main(item)]
main.append({
    "name": "Каждая объявленная операция покрыта тестами", "line": 488, "needs": [], "since": None,
    "layer": "mechanism", "fx": [], "source": "harness.js", "body": "", "paths": [],
})
print("\nMAIN")
for item in main:
    print_item(item, reports)
print(f"MAIN total={len(main)}")
print("MAIN groups=" + json.dumps(Counter(group_of(item) for item in main), ensure_ascii=False, sort_keys=True))
print(f"MAIN login={sum(needs_login(item) for item in main)}")
print("MAIN states no=" + json.dumps(Counter(status_of(reports['no'][0], item['name'])[0] for item in main), sort_keys=True))
print("MAIN states yes=" + json.dumps(Counter(status_of(reports['yes'][0], item['name'])[0] for item in main), sort_keys=True))

roles = [item for item in all_tests if is_role_test(item)]
print("\nROLE_TESTS_OTHER_FILES")
for item in roles:
    print_item(item, reports)
print(f"ROLE_TESTS total={len(roles)}")
print("ROLE_TESTS files=" + json.dumps(Counter(item["source"] for item in roles), sort_keys=True))

fixture = json.loads((C / "api/fixtures/one-domain.json").read_text(encoding="utf-8"))
access = fixture["access"]
print("\nFIXTURE")
for key in ("roles", "users", "groups", "catalogs", "history", "cellHistory"):
    print(f"access.{key}={len(access.get(key, []))}")
print(f"access.streamGrants={len(access.get('streamGrants', []))} streamAccounts={len(fixture.get('streamAccounts', []))}")
print("roleObjectCounts=" + json.dumps({r["name"]: len(r.get("objectAccess", {})) for r in access["roles"]}, ensure_ascii=False))
print("reference.features=" + json.dumps(fixture["reference"]["capabilities"]["features"], ensure_ascii=False))

print("\nSLICES")
slices = {
    "Чтение модели": ["getAccess", "listAccessUsers", "listAccessGroups", "listRoleObjects"],
    "История": ["listAccessHistory", "listAccessCellHistory"],
    "Каталоги": ["syncCatalog"],
    "applyAccess": ["applyAccess"],
    "Политика и блокировка": ["getAccessPolicy", "patchAccessPolicy", "unlockAccessUser"],
}
for name, ops in slices.items():
    groups = {"Чтение модели": {"read", "me"}, "История": {"history"}, "Каталоги": {"catalog"}, "applyAccess": {"apply"}, "Политика и блокировка": {"policy"}}[name]
    selected = [item for item in main if group_of(item) in groups]
    print(f"{name}: ops={len(ops)} tests={len(selected)} groups={','.join(sorted(groups))}")
print(f"Без applyAccess: newOps=7 testsNoApply={sum(group_of(item) != 'apply' for item in main)} excludedApply={sum(group_of(item) == 'apply' for item in main)}")

print("\nCHANGES")
for item in main:
    before = status_of(reports["no"][0], item["name"])[0]
    after = status_of(reports["yes"][0], item["name"])[0]
    if before != after:
        print(f"{before}->{after}\tC/tests/{item['source']}:{item['line']}\t{item['name']}")

print("\nP31_CHANGES_MAIN")
for item in main:
    before = status_of(reports["base"][0], item["name"])[0]
    after = status_of(reports["no"][0], item["name"])[0]
    if before != after:
        print(f"{before}->{after}\tC/tests/{item['source']}:{item['line']}\t{item['name']}")

print("\nMANIFEST_SELECTED")
manifest = (ROOT / "tests/acceptance/manifest.yaml").read_text(encoding="utf-8").splitlines()
by_name = {item["name"]: item for item in main}
section = None
found = 0
for number, line in enumerate(manifest, 1):
    stripped = line.strip()
    if stripped in {"required:", "known_fail:", "allowed_skip:", "stand_known_fail:"}:
        section = stripped[:-1]
    match = re.search(r'\{test:\s*"((?:[^"\\]|\\.)*)"', line)
    if match:
        name = json.loads('"' + match.group(1) + '"')
        if name in by_name:
            found += 1
            item = by_name[name]
            print(f"{section}\tmanifest.yaml:{number}\tC/tests/{item['source']}:{item['line']}\t{name}")
print(f"MANIFEST_SELECTED total={found}")
