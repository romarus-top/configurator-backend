#!/usr/bin/env python3
"""Инвентарь тестов и данных one-domain для новых возможностей этапа 1.3б."""
import json
import re
from collections import Counter
from pathlib import Path

C = Path("../consolem")
REPORT = Path("docs/dev-notes/работа/simulate_caps.p13b-caps.599fce7.out.txt")
BASELINE = Path("docs/dev-notes/работа/simulate_caps.p13-s2.599fce7.out.txt")
TEST_RE = re.compile(r'\btest\(\s*(["`\'])((?:\\.|(?!\1).)*)\1')
MARKERS = [
    "cap:folder:move", "profile:vms.server/1", "profile:vms.volume/1",
    "prop:volume.", "action:volume/", "action:archive.local/findVolumes",
    "action:archive.network/findVolumes", "action:archive.network/listFolders",
    "LAST_VOLUME", "keepFiles", "ownConfig", "freeBytes",
]
SELECTED = {
    ("api-domains.js", 348): "папка",
    ("api-access.js", 323): "папка",
    ("api-cluster.js", 187): "папка",
    ("api-domains.js", 167): "сервер 1.2",
    ("api-storage.js", 349): "сервер 1.3",
    ("api-archive.js", 179): "том 1.3",
    ("api-archive.js", 220): "том 1.4",
    ("api-archive.js", 238): "том 1.5",
    ("api-archive.js", 270): "том 1.2",
    ("api-storage.js", 371): "том 1.6",
    ("api-storage.js", 400): "том 1.6 / хранилище",
    ("api-storage.js", 430): "том 1.6 / группа",
    ("api-storage.js", 454): "том 1.6 / шифрование",
    ("api-storage.js", 486): "том 1.6 / шифрование",
    ("api-units.js", 1236): "механизм / без deleteOptions",
}
DEL_NEEDS = ["createUnits", "deleteUnit", "runKindAction", "kind:archive.local",
             "action:archive.local/findVolumes", "cap:volume:delete"]


def test_body(text, match, fallback_end):
    start = match.start()
    line_start = text.rfind("\n", 0, start) + 1
    indent = re.match(r"[ \t]*", text[line_start:start]).group(0)
    lines = text[start:fallback_end].splitlines(keepends=True)
    offset = start
    for i, line in enumerate(lines):
        if line.startswith(indent + "}, { needs:"):
            for following in lines[i:]:
                offset += len(following)
                if following.strip().endswith("});"):
                    return text[start:offset]
        if line.startswith(indent + "});") and line.strip() == "});":
            return text[start:offset + len(line)]
        offset += len(line)
    return text[start:fallback_end]


def tests():
    out = []
    for path in sorted((C / "tests").glob("api-*.js")):
        text = path.read_text(encoding="utf-8")
        file_layer = (re.search(r'ApiTest\.fileLayer\("([^"]+)"\)', text) or [None, None])[1]
        prefix_match = re.search(r'ApiTest\.prefixLayers\(\[([\s\S]*?)\]\)', text)
        prefixes = re.findall(r'\["((?:\\.|[^"])*)",\s*"([^"]+)"\]', prefix_match.group(1)) if prefix_match else []
        matches = list(TEST_RE.finditer(text))
        for i, match in enumerate(matches):
            end = matches[i + 1].start() if i + 1 < len(matches) else len(text)
            body = test_body(text, match, end)
            opt_at = body.rfind("}, { needs:")
            opts = body[opt_at:] if opt_at >= 0 else ""
            needs_match = re.search(r'needs:\s*(\[[\s\S]*?\])', opts)
            needs_text = needs_match.group(1) if needs_match else ""
            needs = re.findall(r'["`]([^"`]+)["`]', needs_text)
            needs = [x.replace("${FOLDER}", "core.folder/1").replace("${AREA}", "core.domain/1") for x in needs]
            if re.search(r'needs:\s*DEL_NEEDS\b', opts) or "...DEL_NEEDS" in needs_text:
                needs = DEL_NEEDS + needs
            layer_match = re.search(r'layer:\s*"([^"]+)"', opts)
            layer = layer_match.group(1) if layer_match else next((lay for pre, lay in prefixes if match.group(2).startswith(pre)), file_layer)
            since_match = re.search(r'since:\s*"([^"]+)"', opts)
            since = since_match.group(1) if since_match else ""
            if layer and layer.startswith("profile:"):
                token = layer + ("@" + since if since else "")
                if token not in needs:
                    needs.append(token)
            out.append({
                "title": match.group(2), "file": path.name,
                "line": text.count("\n", 0, match.start()) + 1,
                "layer": layer or "", "since": since, "needs": needs,
                "body": body, "markers": [m for m in MARKERS if m in body],
            })
    return out


def report_map(path, all_tests):
    out = {}
    if not path.exists():
        return out
    for line in path.read_text(encoding="utf-8").splitlines():
        m = re.match(r"^(PASS|FAIL|SKIP)\s+(?:\[([^]]+)\]\s+)?(.*)$", line)
        if not m:
            continue
        status, layer, rest = m.groups()
        for t in all_tests:
            if rest == t["title"] or rest.startswith(t["title"] + " — "):
                out[(t["file"], t["line"])] = (status, rest[len(t["title"]):].removeprefix(" — "))
                break
    return out


def main():
    all_tests = tests()
    current = report_map(REPORT, all_tests)
    baseline = report_map(BASELINE, all_tests)
    marked = [t for t in all_tests if t["markers"]]
    broad = [t for t in all_tests if "serverId" in t["body"]]
    chosen = [t for t in all_tests if (t["file"], t["line"]) in SELECTED]
    print(f"TESTS all={len(all_tests)} marker_candidates={len(marked)} selected={len(chosen)} serverId_candidates={len(broad)}")
    print("GROUPS " + json.dumps(Counter(SELECTED[(t["file"], t["line"])] for t in chosen), ensure_ascii=False, sort_keys=True))
    print("MARKER_CANDIDATES")
    for t in marked:
        selected = (t["file"], t["line"]) in SELECTED
        print(f"  {'SELECT' if selected else 'OTHER'} {t['file']}:{t['line']} {t['title']} :: {','.join(t['markers'])}")
    print("SERVER_ID_CANDIDATES")
    for t in broad:
        selected = (t["file"], t["line"]) in SELECTED
        print(f"  {'SELECT' if selected else 'OTHER'} {t['file']}:{t['line']} {t['title']}")
    print("SELECTED")
    for t in chosen:
        key = (t["file"], t["line"])
        status, reason = current.get(key, baseline.get(key, ("НЕТ", "")))
        calls = sorted(set(re.findall(r'["`](/test/[^"`?]+)', t["body"])))
        if "makeEnv(" in t["body"]:
            calls.insert(0, "/test/reset")
        data = sorted(set(re.findall(r'FX\.([A-Za-z][A-Za-z0-9_]*)', t["body"])))
        print(json.dumps({
            "group": SELECTED[key], "title": t["title"], "at": f"{t['file']}:{t['line']}",
            "needs": t["needs"], "layer": t["layer"], "since": t["since"] or None,
            "result": status, "reason": reason, "fixture": data, "test_calls": calls,
            "actAs": "actAs:" in t["body"],
        }, ensure_ascii=False))
    missing = set(SELECTED) - {(t["file"], t["line"]) for t in chosen}
    print(f"SELECTED missing={len(missing)} report_current={len(current)} report_baseline={len(baseline)}")
    current_selected = {key: current.get(key, ("НЕТ", ""))[0] for key in SELECTED}
    baseline_selected = {key: baseline.get(key, ("НЕТ", ""))[0] for key in SELECTED}
    changed = [key for key in SELECTED if current_selected[key] != baseline_selected[key]]
    print("SELECTED_CURRENT " + json.dumps(Counter(current_selected.values()), ensure_ascii=False, sort_keys=True))
    print("SELECTED_NEW_14 " + json.dumps(Counter(current_selected[key] for key in SELECTED if key != ("api-units.js", 1236)), ensure_ascii=False, sort_keys=True))
    print(f"REPORT_SELECTED differences={len(changed)}")
    for key in changed:
        print(f"  TRANSITION {key[0]}:{key[1]} {baseline_selected[key]} -> {current_selected[key]}")
    for path in [BASELINE, REPORT]:
        text = path.read_text(encoding="utf-8") if path.exists() else ""
        m = re.search(r"# строк PASS (\d+), FAIL (\d+), SKIP (\d+);", text)
        print(f"REPORT_TOTAL {path.name} " + (f"PASS={m.group(1)} FAIL={m.group(2)} SKIP={m.group(3)}" if m else "missing"))
    for layer in ["profile:vms.server/1", "profile:vms.volume/1", "profile:vms.archive/1"]:
        rows = [t for t in all_tests if t["layer"] == layer]
        print(f"LAYER_TESTS {layer} total={len(rows)} since={dict(sorted(Counter(t['since'] or '-' for t in rows).items()))}")

    fixture = json.loads((C / "api/fixtures/one-domain.json").read_text(encoding="utf-8"))
    units = fixture["units"]
    kinds = {k["kind"]: k for k in fixture["kinds"]}
    profiles = {p["id"]: p.get("version") for p in fixture["profiles"]}
    print(f"FIXTURE units={len(units)} kinds={len(kinds)} profiles={len(profiles)}")
    print("PROFILE_VERSIONS " + json.dumps({k: profiles.get(k) for k in ["vms.server/1", "vms.volume/1", "vms.archive/1"]}, ensure_ascii=False))
    for code in ["folder", "server", "volume", "archive.local", "archive.network"]:
        k = kinds[code]
        print("KIND " + json.dumps({
            "kind": code, "implements": k.get("implements"), "capabilities": k.get("capabilities"),
            "actions": [a["id"] for a in k.get("actions", []) if a["id"] in ["findVolumes", "listFolders", "generateKey"]],
            "deleteOptions": list((k.get("deleteOptions", {}).get("properties") or {})),
            "newProps": [p for p in ["writeStopped", "attachExisting", "recordsFrom", "recordsTo", "encrypted", "encryptionKey"] if p in (k.get("schema", {}).get("properties") or {})],
        }, ensure_ascii=False))
    folders = [u for u in units if u["kind"] == "folder"]
    by_id = {u["uid"]: u for u in units}
    roots = [f for f in folders if not f.get("parentId") and any(x.get("parentId") == f["uid"] for x in folders)]
    print("FOLDERS " + json.dumps({
        "count": len(folders),
        "rootsWithChildren": [{"uid": f["uid"], "name": f["name"], "domainId": f["domainId"], "children": [x["uid"] for x in folders if x.get("parentId") == f["uid"]]} for f in roots],
        "nested": sum(bool(f.get("parentId")) for f in folders),
    }, ensure_ascii=False))
    servers = [u for u in units if u["kind"] == "server"]
    print("ME " + json.dumps(fixture.get("me"), ensure_ascii=False))
    print("OWN_CONFIG " + json.dumps([{"uid": s["uid"], "name": s["name"], "ownConfig": s.get("status", {}).get("observed", {}).get("ownConfig")} for s in servers if s.get("status", {}).get("observed", {}).get("ownConfig")], ensure_ascii=False))
    archives = {u["uid"]: u for u in units if u["kind"].startswith("archive.")}
    volumes = [u for u in units if u["kind"] == "volume"]
    for s in servers:
        disks = s.get("status", {}).get("observed", {}).get("disks", [])
        local = {a["uid"] for a in archives.values() if a.get("parentId") == s["uid"] and a["kind"] == "archive.local"}
        used = {v.get("properties", {}).get("disk") for v in volumes if v.get("parentId") in local}
        free = [d for d in disks if not d.get("system") and d.get("disk") not in used]
        if len(free) >= 3:
            print("FREE_SERVER " + json.dumps({"uid": s["uid"], "name": s["name"], "freeDisks": free}, ensure_ascii=False))
    stand = fixture.get("stand", {})
    print("STAND_KEYS " + ",".join(sorted(stand)))
    for key in sorted(stand):
        if re.search(r'volume|nas|folder|record', key, re.I):
            value = stand[key]
            print(f"STAND {key} type={type(value).__name__} count={len(value) if hasattr(value, '__len__') else '-'}")
    print("VOLUMES " + json.dumps({"count": len(volumes), "writeStoppedTrue": sum(v.get("properties", {}).get("writeStopped") is True for v in volumes), "encryptedTrue": sum(v.get("properties", {}).get("encrypted") is True for v in volumes), "withRecordsPeriod": sum("recordsFrom" in v.get("properties", {}) for v in volumes)}, ensure_ascii=False))


if __name__ == "__main__":
    main()
