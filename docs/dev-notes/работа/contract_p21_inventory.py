#!/usr/bin/env python3
"""Инвентарь тестов consolem для этапа 2.1."""
import json
import re
from collections import Counter
from pathlib import Path

C = Path("../consolem")
W = Path("docs/dev-notes/работа")
REPORT = W / "simulate_caps.p21.599fce7.out.txt"
BASELINE = W / "simulate_caps.p13b-caps.599fce7.out.txt"
TEST_RE = re.compile(r'\b(?:test|posTest)\(\s*(["`\'])((?:\\.|(?!\1).)*)\1')
OPS = [
    "getExportGrant", "getUnitTimeline", "getUnitPlayback", "listUnitBookmarks",
    "createUnitBookmark", "fetchUnitArchive", "putUnitPtz", "deleteUnitPtz",
    "putUnitPreset", "deleteUnitPreset", "putUnitRecordingTarget",
    "getUnitRecordingDays", "listUnitPosRaw", "checkExport", "listExports",
    "createExport", "getExportReference", "getExport", "deleteExport",
    "cancelExport", "retryExport", "getExportFileLink",
]
PROFILES = ["vms.edge/1", "vms.timeline/1", "vms.ptz/1", "vms.pos/1",
            "vms.archive/1", "vms.volume/1", "vms.domain.export/1"]
MARKERS = OPS + [f"profile:{p}" for p in PROFILES] + [f"implements:{p}" for p in PROFILES] + [
    "archive-fetch", "/timeline", "/playback", "/recording-days", "/recording-target",
    "/pos/raw", "/bookmarks", "/exports", "/me/export", "replicateFrom",
    "replication.", "prop:camera.archiveId", "prop:camera.extraArchives",
    "prop:camera.recordMode", "prop:camera.preRecordSec", "prop:camera.replicaFrom",
    "prop:camera.decimation", "prop:volume.", "action:archive.",
    "prop:domain.export", "heldBy", "archive.incidents", "archiveId", "extraArchives",
    "recordMode", "preRecordSec", "decimation", "depthDays", "recordScheduleId",
    "audioDeviceId", "alarmArchiveId", "replication", "kind:storage", "kind:eventsrc",
]
SELECTED = {}


def select(group, file, lines):
    for line in lines:
        SELECTED[(file, line)] = group


select("тома и архив 1.2", "api-archive.js", [179, 220, 238])
select("тома и архив 1.2", "api-storage.js", [371, 400, 430, 454, 486, 502])
select("привязка и запись", "api-archive.js", [51, 66, 93, 109, 121, 128, 138, 289, 301, 317, 334, 359, 429, 445, 460, 475, 503, 583, 602, 621])
select("edge: настройки", "api-archive.js", [395, 410])
select("edge: настройки", "api-edge.js", [41, 73, 105, 124, 349, 368, 383, 444, 463])
select("шкала и отметки", "api-view.js", [64, 83, 125, 139])
select("шкала и отметки", "api-export.js", [57, 205])
select("шкала и отметки", "api-edge.js", [311])
select("выгрузки", "api-export.js", [32, 49, 71, 100, 139, 164, 188, 235, 247, 259, 272, 299, 312, 322])
select("выгрузки", "api-domains.js", [775, 798])
select("PTZ", "api-access.js", [513])
select("PTZ", "api-cluster.js", [74])
select("PTZ", "api-devices.js", [1435, 1475, 1488, 1505])
select("касса", "api-devices.js", [1857])
GROUP_OPS = {
    "тома и архив 1.2": [],
    "привязка и запись": ["putUnitRecordingTarget"],
    "edge: настройки": [],
    "шкала и отметки": ["getUnitTimeline", "getUnitPlayback", "listUnitBookmarks", "createUnitBookmark", "fetchUnitArchive", "getUnitRecordingDays"],
    "выгрузки": ["getExportGrant", "checkExport", "listExports", "createExport", "getExportReference", "getExport", "deleteExport", "cancelExport", "retryExport", "getExportFileLink"],
    "PTZ": ["putUnitPtz", "deleteUnitPtz", "putUnitPreset", "deleteUnitPreset"],
    "касса": ["listUnitPosRaw"],
}


def test_body(text, match, fallback_end):
    start = match.start()
    line_start = text.rfind("\n", 0, start) + 1
    indent = re.match(r"[ \t]*", text[line_start:start]).group(0)
    lines = text[start:fallback_end].splitlines(keepends=True)
    offset = start
    in_opts = False
    for line in lines:
        offset += len(line)
        if line.startswith(indent + "}, {"):
            in_opts = True
            if "});" in line:
                return text[start:offset]
        elif in_opts and line.strip().endswith("});"):
            return text[start:offset]
        elif line.startswith(indent + "});") and line.strip() == "});":
            return text[start:offset]
    return text[start:fallback_end]


def tests():
    out = []
    for path in sorted((C / "tests").glob("api-*.js")):
        text = path.read_text(encoding="utf-8")
        file_layer_m = re.search(r'ApiTest\.fileLayer\("([^"]+)"\)', text)
        file_layer = file_layer_m.group(1) if file_layer_m else ""
        prefix_match = re.search(r'ApiTest\.prefixLayers\(\[([\s\S]*?)\]\)', text)
        prefixes = re.findall(r'\["((?:\\.|[^"])*)",\s*"([^"]+)"\]', prefix_match.group(1)) if prefix_match else []
        variables = {}
        for m in re.finditer(r'const\s+(\w+)\s*=\s*(?:\{\s*needs:\s*)?(\[[\s\S]*?\])', text):
            variables[m.group(1)] = re.findall(r'["`]([^"`]+)["`]', m.group(2))
        matches = list(TEST_RE.finditer(text))
        for i, match in enumerate(matches):
            end = matches[i + 1].start() if i + 1 < len(matches) else len(text)
            body = test_body(text, match, end)
            tail = body[max(0, len(body) - 2500):]
            needs_match = list(re.finditer(r'needs:\s*(\[[\s\S]*?\])', tail))
            needs_text = needs_match[-1].group(1) if needs_match else ""
            if not needs_text:
                positional = list(re.finditer(r'\},\s*(\[[\s\S]*?\])\s*\)\s*;\s*$', body))
                if positional:
                    needs_text = positional[-1].group(1)
            needs = re.findall(r'["`]([^"`]+)["`]', needs_text)
            shared = re.search(r'\},\s*(\w+)\s*\)\s*;\s*$', body)
            if shared and shared.group(1) in variables:
                needs = variables[shared.group(1)] + needs
            if match.group(0).startswith("posTest("):
                needs = ["kind:eventsrc", "implements:vms.pos/1", "patchUnit", "createUnits"] + needs
            for var, values in variables.items():
                if re.search(r'\.\.\.' + re.escape(var) + r'\b', needs_text):
                    needs = values + needs
            needs = list(dict.fromkeys(needs))
            layer_m = re.search(r'layer:\s*"([^"]+)"', tail)
            layer = layer_m.group(1) if layer_m else next((lay for pre, lay in prefixes if match.group(2).startswith(pre)), file_layer)
            since_m = re.search(r'since:\s*"([^"]+)"', tail)
            since = since_m.group(1) if since_m else ""
            if layer.startswith("profile:"):
                token = layer + ("@" + since if since else "")
                if token not in needs:
                    needs.append(token)
            out.append({
                "title": match.group(2), "file": path.name,
                "line": text.count("\n", 0, match.start()) + 1,
                "layer": layer, "since": since, "needs": needs, "body": body,
                "markers": [m for m in MARKERS if m in body or m in needs or m in layer],
            })
    return out


def report_map(path, all_tests):
    out = {}
    if not path.exists():
        return out
    for number, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
        m = re.match(r"^(PASS|FAIL|SKIP)\s+(?:\[([^]]+)\]\s+)?(.*)$", line)
        if not m:
            continue
        status, _layer, rest = m.groups()
        for t in all_tests:
            if rest == t["title"] or rest.startswith(t["title"] + " — "):
                out[(t["file"], t["line"])] = {
                    "status": status, "reason": rest[len(t["title"]):].removeprefix(" — "),
                    "reportLine": number,
                }
                break
    return out


def main():
    all_tests = tests()
    marked = [t for t in all_tests if t["markers"]]
    direct = [t for t in all_tests if any(op in t["needs"] for op in OPS)]
    print(f"TESTS all={len(all_tests)} marked={len(marked)} direct_ops={len(direct)} stage_ops={len(OPS)}")
    print("CANDIDATES")
    for t in marked:
        print(json.dumps({k: v for k, v in t.items() if k != "body"}, ensure_ascii=False))
    features = sorted({n[8:] for t in marked for n in t["needs"] if n.startswith("feature:")})
    print("CANDIDATE_FEATURES " + json.dumps(features, ensure_ascii=False))
    print("LAYER_COUNTS " + json.dumps({p: sum(t["layer"] == "profile:" + p for t in all_tests) for p in PROFILES}, ensure_ascii=False, sort_keys=True))
    current = report_map(REPORT, all_tests)
    baseline = report_map(BASELINE, all_tests)
    print(f"REPORTS current={len(current)} baseline={len(baseline)}")
    for label, report in [("CURRENT", current), ("BASELINE", baseline)]:
        rows = [report[(t["file"], t["line"])]["status"] for t in marked if (t["file"], t["line"]) in report]
        print(label + "_MARKED " + json.dumps(Counter(rows), ensure_ascii=False, sort_keys=True))
    chosen = [t for t in all_tests if (t["file"], t["line"]) in SELECTED]
    print(f"SELECTED total={len(chosen)} expected={len(SELECTED)} groups={json.dumps(Counter(SELECTED[(t['file'], t['line'])] for t in chosen), ensure_ascii=False, sort_keys=True)}")
    print("SELECTED_ROWS")
    for t in chosen:
        key = (t["file"], t["line"])
        result = current.get(key, {"status": "НЕТ", "reason": "", "reportLine": None})
        old = baseline.get(key, {"status": "НЕТ", "reason": "", "reportLine": None})
        calls = sorted(set(re.findall(r'["`](/test/[^"`?]+)', t["body"])))
        if "makeEnv(" in t["body"]:
            calls.insert(0, "/test/reset")
        if "env.advance(" in t["body"] and "/test/clock" not in calls:
            calls.append("/test/clock")
        data = sorted(set(re.findall(r'FX\.([A-Za-z][A-Za-z0-9_]*)', t["body"])))
        patches = sorted(set(re.findall(r'fixturePatch:\s*\{?\s*(?:stand:\s*\{)?\s*([A-Za-z][A-Za-z0-9_]*)', t["body"])))
        print(json.dumps({
            "group": SELECTED[key], "title": t["title"], "at": f"{t['file']}:{t['line']}",
            "needs": t["needs"], "layer": t["layer"], "since": t["since"] or None,
            "result": result["status"], "reason": result["reason"], "reportLine": result["reportLine"],
            "baseline": old["status"], "baselineLine": old["reportLine"],
            "fixture": data, "test_calls": calls, "fixturePatch": patches,
            "actAs": "actAs:" in t["body"] or "asRole(" in t["body"],
        }, ensure_ascii=False))
    print("SLICES")
    for group in GROUP_OPS:
        rows = [t for t in chosen if SELECTED[(t["file"], t["line"])] == group]
        statuses = Counter(current.get((t["file"], t["line"]), {}).get("status", "НЕТ") for t in rows)
        print(json.dumps({"group": group, "tests": len(rows), "newOps": len(GROUP_OPS[group]), "ops": GROUP_OPS[group], "results": statuses}, ensure_ascii=False))
    print("SLICE_TOTAL " + json.dumps({"tests": len(chosen), "newOps": sum(map(len, GROUP_OPS.values())), "uniqueOps": len({op for ops in GROUP_OPS.values() for op in ops})}, ensure_ascii=False))
    print("SELECTED_CURRENT " + json.dumps(Counter(current.get((t["file"], t["line"]), {}).get("status", "НЕТ") for t in chosen), ensure_ascii=False, sort_keys=True))
    print("SELECTED_BASELINE " + json.dumps(Counter(baseline.get((t["file"], t["line"]), {}).get("status", "НЕТ") for t in chosen), ensure_ascii=False, sort_keys=True))
    transitions = Counter((baseline.get((t["file"], t["line"]), {}).get("status", "НЕТ"), current.get((t["file"], t["line"]), {}).get("status", "НЕТ")) for t in chosen)
    print("SELECTED_TRANSITIONS " + json.dumps({f"{a}->{b}": n for (a, b), n in sorted(transitions.items())}, ensure_ascii=False))
    features = sorted({n[8:] for t in chosen for n in t["needs"] if n.startswith("feature:")})
    print("SELECTED_FEATURES " + json.dumps(features, ensure_ascii=False))
    fixture = json.loads((C / "api/fixtures/one-domain.json").read_text(encoding="utf-8"))
    units = fixture["units"]
    kinds = Counter(u["kind"] for u in units)
    cameras = [u for u in units if u["kind"] == "camera"]
    print("FIXTURE " + json.dumps({
        "topKeys": sorted(fixture), "units": len(units),
        "kinds": {k: kinds[k] for k in ["camera", "ipsrv", "storage", "eventsrc", "archive.edge", "archive.incidents", "volume"]},
        "camerasWithArchive": sum(bool(u.get("properties", {}).get("archiveId")) for u in cameras),
        "ptzCameras": sum(bool(u.get("properties", {}).get("ptz")) for u in cameras),
        "standKeys": sorted(fixture.get("stand", {})),
    }, ensure_ascii=False))


if __name__ == "__main__":
    main()
