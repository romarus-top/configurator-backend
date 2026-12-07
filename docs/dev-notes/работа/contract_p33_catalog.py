#!/usr/bin/env python3
"""Строит левую колонку таблицы перевода правил consolem для 3.3."""
import csv
import json
import pathlib
import re
from collections import Counter

ROOT = pathlib.Path(__file__).resolve().parents[3]
C = ROOT.parent / "consolem"
OUT = ROOT / "docs/dev-notes/работа/contract_p33_catalog.tsv"
FIXTURE = json.loads((C / "api/fixtures/one-domain.json").read_text(encoding="utf-8"))
REF = FIXTURE["reference"]

SCHEMA = {
    "start": "Rule.start — C/api/openapi.json:8953-8960",
    "trigger": "RuleTrigger — C/api/openapi.json:8628-8695",
    "condition": "RuleCondition — C/api/openapi.json:12535-12575",
    "action": "RuleAction — C/api/openapi.json:8697-8927",
    "target": "RuleTarget — C/api/openapi.json:12482-12533",
    "feature": "Reference.ruleFeatures — C/api/openapi.json:10839-10849",
    "templateVar": "Reference.templateVars[] — C/api/openapi.json:10931-10974",
}
CONTROL_SCHEMA = {
    "wait": "RuleWait — C/api/openapi.json:12577-12597",
    "waitEvent": "RuleWaitEvent — C/api/openapi.json:12599-12637",
    "ask": "RuleAsk — C/api/openapi.json:12639-12694",
    "escalate": "RuleEscalate — C/api/openapi.json:12696-12755",
    "check": "RuleCheck — C/api/openapi.json:19951-20002",
    "after": "RuleAfter — C/api/openapi.json:20004-20025",
    "abort": "RuleAbort — C/api/openapi.json:20027-20041",
}
UNDECLARED = {
    "start": "422 NOT_SUPPORTED; field=start; issue=rule.startNotDeclared (C/tests/api-automation.js:82-94)",
    "trigger": "422 NOT_SUPPORTED; field=triggers; issue=trigger.notDeclared (C/tests/api-automation.js:97-109)",
    "condition": "422 NOT_SUPPORTED; field=conditions; issue=cond.notDeclared (C/tests/api-automation.js:97-109)",
    "action": "422 NOT_SUPPORTED; field=steps; issue=action.notDeclared; поле — action.fieldNotDeclared (C/tests/api-automation.js:47-61,73-95)",
    "control": "422 NOT_SUPPORTED; field=steps; issue=control.notDeclared (C/api/openapi.json:10816-10837)",
    "check": "422 NOT_SUPPORTED; field=steps; issue=control.notDeclared, params={control:check,what} (C/api/openapi.json:10903-10927)",
    "target": "422 NOT_SUPPORTED; field=steps; issue=target.notDeclared (C/tests/api-automation.js:82-94)",
    "feature": "422 NOT_SUPPORTED; issue=rule.featureNotDeclared, params.feature (C/api/openapi.json:10839-10849)",
    "templateVar": "422 RULE_INVALID; issue=action.unknownVar (C/api/openapi.json:10931-10933)",
}

DECL = re.compile(r'^[ \t]*test\(\s*"((?:[^"\\]|\\.)*)"', re.M)
TESTS = []
for path in sorted((C / "tests").glob("api-*.js")):
    text = path.read_text(encoding="utf-8")
    matches = list(DECL.finditer(text))
    for i, match in enumerate(matches):
        end = matches[i + 1].start() if i + 1 < len(matches) else len(text)
        body = text[match.start():end]
        name = json.loads('"' + match.group(1) + '"')
        TESTS.append({"source": path.name, "line": text.count("\n", 0, match.start()) + 1, "name": name, "body": body})


def refs(items):
    return "; ".join(f"C/tests/{x['source']}:{x['line']}" for x in items) or "—"


def matching(pattern):
    rx = re.compile(pattern)
    return [x for x in TESTS if rx.search(x["body"])]


def version_of(*values, test_refs=()):
    for value in values:
        if isinstance(value, str):
            m = re.search(r"(?:^|[ (]с )(\d+\.\d+\.\d+)", value, re.I)
            if m:
                return m.group(1)
    return "—"


def add(rows, element, schema, value, since, declared, undeclared, test_items):
    rows.append({
        "element": element,
        "schema": schema,
        "value": value,
        "since": since,
        "declared": declared,
        "undeclared": undeclared,
        "tests": refs(test_items),
    })


def walk_steps(items):
    for item in items or []:
        yield item
        for key in ("yes", "no"):
            yield from walk_steps(item.get(key))
        for level in item.get("levels") or []:
            yield from walk_steps(level.get("steps"))


rows = []
for value in REF["ruleStarts"]:
    add(rows, "start", SCHEMA["start"], value, "—", "Reference.ruleStarts — C/api/openapi.json:10851-10861", UNDECLARED["start"], matching(rf'\bstart:\s*"{re.escape(value)}"'))

for value in REF["ruleConditions"]:
    kind = value["kind"]
    used = matching(rf'\bkind:\s*"{re.escape(kind)}"')
    add(rows, "condition", SCHEMA["condition"], kind, version_of(kind, test_refs=used), "Reference.ruleConditions[].kind; implements/target — C/api/openapi.json:10789-10814", UNDECLARED["condition"], used)

for value in REF["ruleControls"]:
    ctl = value["control"]
    used = matching(rf'\bcontrol:\s*"{re.escape(ctl)}"')
    since = "0.3.0" if ctl in {"check", "after", "abort"} else version_of(ctl, test_refs=used)
    add(rows, "step.control", CONTROL_SCHEMA[ctl], ctl + "; branches=" + ",".join(value["branches"]), since, "Reference.ruleControls[].control/branches — C/api/openapi.json:10816-10837", UNDECLARED["control"], used)

for value in REF["ruleChecks"]:
    what = value["what"]
    used = matching(rf'\bwhat:\s*"{re.escape(what)}"')
    add(rows, "step.check.what", CONTROL_SCHEMA["check"], what + ("; depthSec 1…86400" if value.get("depth") else ""), "0.31.0", "Reference.ruleChecks[].what/implements/depth — C/api/openapi.json:10903-10927", UNDECLARED["check"], used)

add(rows, "trigger.source", SCHEMA["trigger"], "unit", "—", "UnitKind.events[] с rule != false — C/api/openapi.json:18792-18831", UNDECLARED["trigger"], matching(r'\bsource:\s*"unit"'))
for kind in FIXTURE["kinds"]:
    for event in kind.get("events", []):
        if event.get("rule") is False:
            continue
        value = kind["kind"] + ":" + event["id"]
        used = matching(rf'\b(?:event|eventId):\s*"{re.escape(event["id"])}"|\btrig\("{re.escape(event["id"])}"')
        since = "0.17.0" if kind["kind"] == "camera" and event["id"] in {"abandoned", "disappeared", "crowd"} else version_of(event.get("description", ""))
        add(rows, "trigger.event", SCHEMA["trigger"], value, since, f'GET /kinds → {kind["kind"]}.events[].id; rule != false — C/api/openapi.json:18792-18831', UNDECLARED["trigger"], used)

unit_actions = {}
for kind in FIXTURE["kinds"]:
    for action in kind.get("actions", []):
        if action.get("ruleAction"):
            unit_actions.setdefault(action["id"], []).append((kind["kind"], action))
# Коды, которые называет RuleAction, но вид camera набора не объявляет.
for code in ("wall", "alarmclose"):
    unit_actions.setdefault(code, [])
for code, entries in sorted(unit_actions.items()):
    used = matching(rf'\baction:\s*"{re.escape(code)}"|\bact\("{re.escape(code)}"')
    kinds = ",".join(kind for kind, _ in entries) or "в one-domain не объявлено"
    since = version_of(code, *(a.get("description", "") for _, a in entries), test_refs=used)
    add(rows, "step.unitAction.action", SCHEMA["action"], code + "; kinds=" + kinds, since, "UnitKind.actions[] с ruleAction=true — C/api/openapi.json:18770-18779", UNDECLARED["action"], used)

system_actions = {f'{a["source"]}.{a["action"]}': (a, "Reference.ruleActions[] набора — C/api/fixtures/one-domain.json:34511-34520") for a in REF["ruleActions"]}
for source, action in (
    ("client", "layout"), ("client", "sound"), ("client", "voice"), ("client", "view"), ("client", "program"),
    ("ntf", "email"), ("ntf", "push"), ("ntf", "tg"), ("net", "http"),
):
    system_actions.setdefault(f"{source}.{action}", ({"source": source, "action": action}, "Reference.ruleActions[]; код назван WebUI — C/index.html:27426-27456"))
for action in ("sound.stop", "voice.stop"):
    system_actions[f"client.{action}"] = ({"source": "client", "action": action}, "Reference.ruleActions[]; код назван контрактом — C/api/BACKEND.md:178")
for code, (action, declared) in sorted(system_actions.items()):
    source, name = action["source"], action["action"]
    used = matching(rf'\bsource:\s*"{re.escape(source)}"[\s\S]*?\baction:\s*"{re.escape(name)}"')
    add(rows, "step.systemAction", SCHEMA["action"], code, version_of(code, test_refs=used), declared, UNDECLARED["action"], used)

add(rows, "target.include.object", SCHEMA["target"], "{uid}", "—", "Всегда; Reference.ruleTargets.areas его не перечисляет — C/api/openapi.json:10872-10878", "Не применяется: объектная цель всегда в схеме", matching(r'\binclude:\s*\[\s*\{\s*uid\b|\bdev\('))
for area in REF["ruleTargets"]["areas"]:
    used = matching(rf'\barea:\s*"{area}"|\barea\("{area}"')
    add(rows, "target.include.area", SCHEMA["target"], area, "—", "Reference.ruleTargets.areas; раскладка — areaLayouts — C/api/openapi.json:10863-10893", UNDECLARED["target"], used)
used = matching(r'\bfromEvent:\s*true|\bfromEvent\s*=\s*true')
add(rows, "target.fromEvent", SCHEMA["target"], "true", "—", "Reference.ruleTargets.fromEvent — C/api/openapi.json:10879-10881", UNDECLARED["target"], used)
add(rows, "target.exclude", SCHEMA["target"], "[uid]", "—", "Отдельного объявления нет; поле RuleTarget — C/api/openapi.json:12506-12512", "Не применяется: отдельного отказа необъявленному exclude контракт не называет", matching(r'\bexclude:\s*\[\s*"'))
add(rows, "target.gone", SCHEMA["target"], "[имя удалённого]", "—", "Не выбирается: ставит сервер — C/api/openapi.json:12514-12519", "Не применяется: серверное поле", matching(r'\bgone:\s*\[\s*"'))

for feature, pattern in (("whenAny", r'\bwhenLogic:\s*"any"'), ("condAny", r'\bcondLogic:\s*"any"'), ("every", r'\b(?:everyMin|randomShift)\b')):
    used = matching(pattern)
    add(rows, "ruleFeature", SCHEMA["feature"], feature, "0.3.0", "Reference.ruleFeatures (не capabilities.features) — C/api/openapi.json:10839-10849", UNDECLARED["feature"], used)

for var in REF.get("templateVars", []):
    name = var["name"]
    direct = matching(rf'(?<![$A-Za-z0-9_])\{{{re.escape(name)}(?:@|\}})')
    listed = [x for x in TESTS if x["source"] == "api-automation.js" and x["line"] == 1493 and f'"{name}"' in x["body"]]
    used = {x["line"]: x for x in direct + listed}.values()
    scope = []
    if var.get("events"):
        scope.append("events=" + ",".join(var["events"]))
    if var.get("kinds"):
        scope.append("kinds=" + ",".join(var["kinds"]))
    if var.get("format"):
        scope.append("format=true")
    if var.get("source"):
        scope.append("source=" + var["source"])
    add(rows, "templateVar", SCHEMA["templateVar"], name + ("; " + "; ".join(scope) if scope else ""), "0.45.0", "Reference.templateVars[].name; events/kinds/format/source — C/api/openapi.json:10931-10973", UNDECLARED["templateVar"], list(used))

with OUT.open("w", encoding="utf-8", newline="") as f:
    writer = csv.DictWriter(f, fieldnames=("element", "schema", "value", "since", "declared", "undeclared", "tests"), delimiter="\t", lineterminator="\n")
    writer.writeheader()
    writer.writerows(rows)
print(f"WROTE {OUT.name}: rows={len(rows)}")
print("BY_ELEMENT " + json.dumps(Counter(x["element"] for x in rows), ensure_ascii=False, sort_keys=True))
print(f"USED rows={sum(x['tests'] != '—' for x in rows)} UNUSED rows={sum(x['tests'] == '—' for x in rows)}")
print(f"UNIQUE_TEST_REFS {len(set(re.findall(r'C/tests/[^;]+?:\d+', chr(10).join(x['tests'] for x in rows))))}")
