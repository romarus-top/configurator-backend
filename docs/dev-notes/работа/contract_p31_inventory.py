#!/usr/bin/env python3
"""Сводит тесты consolem, прогоны 3.1 и данные one-domain."""
import json
import pathlib
import re

ROOT = pathlib.Path(__file__).resolve().parents[3]
C = ROOT.parent / "consolem"
W = ROOT / "docs/dev-notes/работа"
SLICES = ("base", "s1", "s2", "s3", "s4", "s5")
FILES = {
    "base": "simulate_caps.p21-caps.599fce7.out.txt",
    **{name: f"simulate_caps.p31-{name}.out.txt" for name in SLICES[1:]},
}
DECL = re.compile(r'^[ \t]*test\(\s*"((?:[^"\\]|\\.)*)"', re.M)
NEW_NEEDS = {
    "getDiscovery", "startDiscovery", "stopDiscovery", "listLicenses",
    "cap:domain:create", "cap:domain:rename", "cap:domain:delete",
    "prop:server.version", "prop:server.state", "prop:server.logLevel",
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
        needs = re.findall(r'"([^"]+)"', raw_needs)
        needs += re.findall(r'`([^`]+)`', raw_needs)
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
        })
    return out


def report(name):
    lines = (W / FILES[name]).read_text(encoding="utf-8").splitlines()
    rows = []
    for line in lines:
        match = re.match(r"(PASS|FAIL|SKIP)  (.+)$", line)
        if match:
            rows.append((match.group(1), match.group(2)))
    counts = {status: sum(1 for line in lines if line.startswith(status + "  ")) for status in ("PASS", "FAIL", "SKIP")}
    return rows, counts


def status_of(rows, name):
    found = []
    for status, text in rows:
        clean = re.sub(r"^\[[^]]+\] ", "", text)
        if clean == name or clean.startswith(name + " — "):
            found.append(status)
    return found[0] if len(found) == 1 else "NOT_FOUND" if not found else "AMBIGUOUS"


def show(item, reports):
    states = "/".join(status_of(reports[name][0], item["name"]) for name in SLICES)
    print(f"{states}\tC/tests/{item['source']}:{item['line']}\t{item['name']}")
    print(f"  needs={json.dumps(item['needs'], ensure_ascii=False)} since={item['since']} layer={item['layer']} FX={','.join(item['fx']) or '—'}")


all_tests = [item for path in sorted((C / "tests").glob("api-*.js")) for item in tests(path)]
reports = {name: report(name) for name in SLICES}
for name, (_, counts) in reports.items():
    print(f"REPORT {name}: " + " ".join(f"{key}={value}" for key, value in counts.items()))
print(f"PARSED tests={len(all_tests)}")
all_tests.append({
    "name": "Каждая объявленная операция покрыта тестами", "line": 488,
    "needs": [], "since": None, "layer": "mechanism", "fx": [], "source": "harness.js",
})

for old, new in zip(SLICES, SLICES[1:]):
    changes = []
    for item in all_tests:
        before = status_of(reports[old][0], item["name"])
        after = status_of(reports[new][0], item["name"])
        if before != after and after == "PASS":
            changes.append((item, before, after))
    print(f"\nNEW_PASS {old}->{new}: total={len(changes)}")
    for item, before, after in changes:
        show(item, reports)
    new_fail = [item for item in all_tests
                if status_of(reports[old][0], item["name"]) != "FAIL"
                and status_of(reports[new][0], item["name"]) == "FAIL"]
    print(f"NEW_FAIL {old}->{new}: total={len(new_fail)}")
    for item in new_fail:
        show(item, reports)

print("\nTARGET tests whose needs name a 3.1 addition")
targets = []
for item in all_tests:
    if NEW_NEEDS.intersection(item["needs"]) or "profile:vms.discovery/1" in (item["needs"] or []):
        targets.append(item)
        show(item, reports)
print(f"TARGET total={len(targets)}")

print("\nTARGET api-cluster.js:92")
for item in all_tests:
    if (item["source"], item["line"]) == ("api-cluster.js", 92):
        show(item, reports)

print("\nMANIFEST api-domains/api-cluster rows")
manifest = (ROOT / "tests/acceptance/manifest.yaml").read_text(encoding="utf-8").splitlines()
by_name = {}
for item in all_tests:
    if item["source"] in {"api-domains.js", "api-cluster.js"}:
        by_name.setdefault(item["name"], item)
section = None
found = 0
for number, line in enumerate(manifest, 1):
    stripped = line.strip()
    if stripped in {"required:", "known_fail:", "allowed_skip:", "stand_known_fail:"}:
        section = stripped[:-1]
    match = re.search(r'\{test:\s*"((?:[^"\\]|\\.)*)"', line)
    if not match:
        continue
    name = json.loads('"' + match.group(1) + '"')
    if name in by_name:
        found += 1
        item = by_name[name]
        print(f"{section}\tmanifest.yaml:{number}\tC/tests/{item['source']}:{item['line']}\t{name}")

fixture = json.loads((C / "api/fixtures/one-domain.json").read_text(encoding="utf-8"))
units = fixture.get("units", [])
print("\nFIXTURE one-domain")
print(f"units={len(units)} domains={sum(u.get('kind') == 'domain' for u in units)} servers={sum(u.get('kind') == 'server' for u in units)}")
print(f"discovery={len(fixture.get('discovery', []))} network={len(fixture.get('network', []))} licenses={len(fixture.get('licenses', []))} licenseKeys={len(fixture.get('licenseKeys', []))}")
print("domainsOrder=" + json.dumps([u["uid"] for u in units if u.get("kind") == "domain"], ensure_ascii=False))
print("serversOrder=" + json.dumps([u["uid"] for u in units if u.get("kind") == "server"], ensure_ascii=False))
for kind in fixture["kinds"]:
    if kind["kind"] == "domain":
        print("domainKind=" + json.dumps({"implements": kind.get("implements"), "capabilities": kind.get("capabilities"), "nameSchema": kind.get("nameSchema")}, ensure_ascii=False))
    if kind["kind"] == "server":
        print("serverKind=" + json.dumps({"implements": kind.get("implements"), "capabilities": kind.get("capabilities"), "actions": [a["id"] for a in kind.get("actions", [])]}, ensure_ascii=False))
        print("serverProperties=" + json.dumps(sorted(kind.get("schema", {}).get("properties", {})), ensure_ascii=False))
print("ipScanMax=" + str(fixture.get("stand", {}).get("ipScanMax")))
