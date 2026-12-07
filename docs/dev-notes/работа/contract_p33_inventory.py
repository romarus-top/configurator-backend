#!/usr/bin/env python3
"""Сводит тесты правил consolem, срезы 3.3 и данные one-domain."""
import json
import pathlib
import re
from collections import Counter

ROOT = pathlib.Path(__file__).resolve().parents[3]
C = ROOT.parent / "consolem"
W = ROOT / "docs/dev-notes/работа"
SLICES = ("base", "s1", "s2", "s3", "s4", "s5-whenAny", "s5-condAny", "s5-every", "s5-all")
FILES = {
    "base": "simulate_caps.p32-caps.599fce7.out.txt",
    **{name: f"simulate_caps.p33-{name}.out.txt" for name in SLICES[1:]},
    "s5-all": "simulate_caps.p33-s5.out.txt",
}
DECL = re.compile(r'^[ \t]*test\(\s*"((?:[^"\\]|\\.)*)"', re.M)
NEW_OPS = {
    "listRules", "getRule", "listRuleVersions", "createRule", "putRule", "updateRules", "reorderRules",
    "runRule", "testRule", "retryRuleFire", "listRulePrompts", "answerRulePrompt",
}
FEATURE_NEEDS = {"whenAny": "feature:whenAny", "condAny": "feature:condAny", "every": "feature:every"}
SCHEDULE_OPS = {
    "listSchedules", "createSchedule", "getSchedule", "putSchedule", "deleteSchedule", "listDayGroups",
    "createDayGroup", "getDayGroup", "putDayGroup", "deleteDayGroup", "getModes", "putModes",
    "getModeCurrent", "setModeCurrent", "listMaintenanceWindows", "createMaintenanceWindow",
    "getMaintenanceWindow", "putMaintenanceWindow", "deleteMaintenanceWindow", "getScenarios",
    "putScenarios", "getScenariosStatus",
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
        if "...PROMPTS" in raw_needs:
            needs = ["listRulePrompts", "answerRulePrompt"] + needs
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
            "fires": bool(re.search(r"/fires(?:/|\?|\"|`)|\b(?:fireList|fireOf)\s*\(|listRuleFires|retryRuleFire", body)),
            "schedule": bool(re.search(r"/(?:schedules|day-groups|modes|maintenance-windows)(?:/|\?|\"|`)", body))
                      or bool(SCHEDULE_OPS.intersection(needs))
                      or bool(re.search(r'\bstart:\s*"schedule"|\brunAt:\s*\{|\bkind:\s*"(?:time|mode)"|\b(?:scheduleId|modeId)\b|\bobjectMode\b', body)),
            "features": [name for name, pattern in (("whenAny", r'\bwhenLogic:\s*"any"'), ("condAny", r'\bcondLogic:\s*"any"'), ("every", r'\b(?:everyMin|randomShift)\b')) if re.search(pattern, body)],
            "fixturePatch": "fixturePatch" in body,
            "actAs": "actAs" in body,
        })
    return out


def report(name):
    path = W / FILES[name]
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


def data_of(item):
    if (item["source"], item["line"]) == ("api-read.js", 16):
        return "domains,servers,devices,folders,archives,volumes,rules"
    if (item["source"], item["line"]) == ("api-read.js", 47):
        return "domains,servers,devices,folders,archives,volumes,rules"
    data = list(item["fx"])
    body = item["body"]
    endpoint_data = (
        (r'"(/rules|/rules/)', "rules"), (r'/versions', "ruleVersions"), (r'/fires', "ruleFires"),
        (r'\b(?:fireList|fireOf)\s*\(', "ruleFires"),
        (r'"(/reference|/reference")', "reference"), (r'/kinds', "kinds"),
        (r'/units', "units"), (r'/schedules', "schedules"), (r'/day-groups', "dayGroups"),
        (r'/modes', "modes"), (r'/maintenance-windows', "maintenanceWindows"),
    )
    for pattern, label in endpoint_data:
        if re.search(pattern, body) and label not in data:
            data.append(label)
    for pattern, label in (
        (r'\b(?:cam|camA|camB|cams)\b', "devices"), (r'\b(?:ctrl|sensor)\b', "units"),
        (r'\b(?:r1|r2|base)\b', "rules"), (r'\b(?:guard|weak|guardRole|envWith)\b', "access"),
        (r'\bsched\s*\(', "schedules"),
    ):
        if re.search(pattern, body) and label not in data:
            data.append(label)
    for key, label in (("fixturePatch", "fixturePatch"), ("actAs", "actAs")):
        if item[key] and label not in data:
            data.append(label)
    return ",".join(dict.fromkeys(data)) or "—"


def show(item, reports):
    states = "/".join(status_of(reports[name][0], item["name"])[0] for name in SLICES)
    refs = "/".join(str(status_of(reports[name][0], item["name"])[1] or "—") for name in SLICES)
    print(f"{states}\tC/tests/{item['source']}:{item['line']}\t{item['name']}")
    print(f"  needs={json.dumps(item['needs'], ensure_ascii=False)} since={item['since']} layer={item['layer']}")
    print(f"  data={data_of(item)} fires={str(item['fires']).lower()} scheduleModes={str(item['schedule']).lower()} features={','.join(item['features']) or '—'} reportLines={refs}")


all_tests = [item for path in sorted((C / "tests").glob("api-*.js")) for item in tests(path)]
reports = {name: report(name) for name in SLICES}
for name, (_, counts) in reports.items():
    print(f"REPORT {name}: " + " ".join(f"{key}={value}" for key, value in counts.items()))
print(f"PARSED tests={len(all_tests)}")
all_tests.append({
    "name": "Каждая объявленная операция покрыта тестами", "line": 488,
    "needs": [], "since": None, "layer": "mechanism", "fx": [], "source": "harness.js", "body": "",
    "fires": False, "schedule": False, "features": [], "fixturePatch": False, "actAs": False,
})

for old, new in zip(SLICES[:5], SLICES[1:5]):
    changes = [item for item in all_tests
               if status_of(reports[old][0], item["name"])[0] != "PASS"
               and status_of(reports[new][0], item["name"])[0] == "PASS"]
    print(f"\nNEW_PASS {old}->{new}: total={len(changes)}")
    for item in changes:
        show(item, reports)
    new_fail = [item for item in all_tests
                if status_of(reports[old][0], item["name"])[0] != "FAIL"
                and status_of(reports[new][0], item["name"])[0] == "FAIL"]
    print(f"NEW_FAIL {old}->{new}: total={len(new_fail)}")
    for item in new_fail:
        show(item, reports)

for feature in ("whenAny", "condAny", "every"):
    new = "s5-" + feature
    changes = [item for item in all_tests
               if status_of(reports["s4"][0], item["name"])[0] != "PASS"
               and status_of(reports[new][0], item["name"])[0] == "PASS"]
    print(f"\nNEW_PASS s4->{new}: total={len(changes)}")
    for item in changes:
        show(item, reports)
    new_fail = [item for item in all_tests
                if status_of(reports["s4"][0], item["name"])[0] != "FAIL"
                and status_of(reports[new][0], item["name"])[0] == "FAIL"]
    print(f"NEW_FAIL s4->{new}: total={len(new_fail)}")
    for item in new_fail:
        show(item, reports)

print("\nREGRESSIONS from base")
for item in all_tests:
    before = status_of(reports["base"][0], item["name"])[0]
    for new in SLICES[1:]:
        after = status_of(reports[new][0], item["name"])[0]
        if before == "PASS" and after != "PASS":
            print(f"PASS->{after} at {new}\tC/tests/{item['source']}:{item['line']}\t{item['name']}")

print("\nTARGET tests of rules, prompts or new needs")
targets = []
for item in all_tests:
    if (item["source"] in {"api-rules.js", "api-automation.js"}
            or NEW_OPS.intersection(item["needs"])
            or re.search(r"/(?:rules|rule-prompts)(?:/|\?|\"|`)", item["body"])):
        targets.append(item)
        show(item, reports)
print(f"TARGET total={len(targets)}")
print("TARGET files=" + json.dumps(Counter(item["source"] for item in targets), ensure_ascii=False, sort_keys=True))
print("TARGET states=" + json.dumps({s: Counter(status_of(reports[s][0], item["name"])[0] for item in targets) for s in SLICES}, ensure_ascii=False, sort_keys=True))
print(f"TARGET fires={sum(item['fires'] for item in targets)} scheduleModes={sum(item['schedule'] for item in targets)}")

for title, predicate in (("DEFERRED_FIRES", lambda x: x["fires"]), ("DEFERRED_SCHEDULE_MODES", lambda x: x["schedule"])):
    selected = [item for item in targets if predicate(item) and status_of(reports["s5-all"][0], item["name"])[0] != "PASS"]
    print(f"\n{title} total={len(selected)}")
    for item in selected:
        show(item, reports)

print("\nOTHER_FILES")
for item in targets:
    if item["source"] not in {"api-rules.js", "api-automation.js"}:
        show(item, reports)


def markdown(item):
    name = item["name"].replace("|", "\\|")
    needs = ", ".join(item["needs"]) or "—"
    data = data_of(item).replace("|", "\\|")
    return f"| `C/tests/{item['source']}:{item['line']}` — {name} | {needs} | {item['since'] or '—'}; {item['layer'] or '—'} | {data} |"


for old, new in zip(SLICES[:5], SLICES[1:5]):
    changes = [item for item in all_tests
               if status_of(reports[old][0], item["name"])[0] != "PASS"
               and status_of(reports[new][0], item["name"])[0] == "PASS"]
    print(f"\nMARKDOWN_NEW_PASS {old}->{new}")
    for item in changes:
        print(markdown(item))
for feature in ("whenAny", "condAny", "every"):
    new = "s5-" + feature
    changes = [item for item in all_tests
               if status_of(reports["s4"][0], item["name"])[0] != "PASS"
               and status_of(reports[new][0], item["name"])[0] == "PASS"]
    print(f"\nMARKDOWN_NEW_PASS s4->{new}")
    for item in changes:
        print(markdown(item))

fixture = json.loads((C / "api/fixtures/one-domain.json").read_text(encoding="utf-8"))
print("\nFIXTURE one-domain")
for key in ("rules", "ruleVersions", "ruleFires", "schedules", "dayGroups", "modes", "maintenanceWindows", "settings"):
    value = fixture.get(key)
    count = len(value.get("items", [])) if key == "modes" and isinstance(value, dict) else len(value) if isinstance(value, list) else type(value).__name__
    print(f"{key}={count}")
reference = fixture["reference"]
for key in ("ruleStarts", "ruleConditions", "ruleControls", "ruleChecks", "ruleActions", "templateVars"):
    value = reference.get(key)
    print(f"reference.{key}={len(value) if isinstance(value, list) else type(value).__name__}")
print("reference.ruleTargets=" + json.dumps(reference.get("ruleTargets"), ensure_ascii=False))
print("reference.ruleFeatures=" + json.dumps(reference.get("ruleFeatures"), ensure_ascii=False))
print("reference.features=" + json.dumps(reference["capabilities"].get("features"), ensure_ascii=False))
print("ruleNames=" + json.dumps([r.get("name") for r in fixture.get("rules", [])], ensure_ascii=False))
print("ruleVersionsByRule=" + json.dumps(dict(Counter(v.get("ruleId") for v in fixture.get("ruleVersions", []))), ensure_ascii=False, sort_keys=True))
print("ruleFiresByRule=" + json.dumps(dict(Counter(v.get("ruleId") for v in fixture.get("ruleFires", []))), ensure_ascii=False, sort_keys=True))
