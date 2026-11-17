#!/usr/bin/env python3
"""План 1.3: разбор строк-кандидатов S1/S2 и отложенных строк против видов нашего бакенда.

Читает список кандидатов из tests_p13_inventory.out.txt, needs каждой строки и тело теста
в ../consolem/tests/*.js. Для каждой строки печатает:
  * пропустит ли её harness на нашем /kinds (internal/kinds/data/kinds.json) — SKIP-причины;
  * признаки риска на поддельном NGP: версия объекта из набора, поля без источника в NGP,
    поток событий, тестовые виды (PUT /test/kinds).
Количества по группам — в конце. Запуск: python3 docs/dev-notes/работа/plan_p13_rows.py
"""
import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
C = ROOT.parent / "consolem"
INV = ROOT / "docs/dev-notes/работа/tests_p13_inventory.out.txt"
KINDS = json.loads((ROOT / "internal/kinds/data/kinds.json").read_text())["items"]

S2_OPS = set("""getMe getReference stream listUnits getUnit getTreeChildren getTreePaths listKinds getKind
getUnitSchema putStreamWatch patchUnit listOperations createOperation getOperation cancelOperation
retryFailedOperation revertOperation redoOperation createUnits deleteUnit deleteObjects getCreatable
validateUnits moveUnit runUnitAction runKindAction""".split())

# Поля без источника в NGP (ответы-0.2:71, ответы-1.3 П-64…П-66) и признаки, которые бакенд не воспроизводит
RISK = {
    "FXver": re.compile(r"\b(?:cam|a|s|v|f|x|arch|vol|srv|folder|det|c0|unit|u)\w*\.version\b(?!\s*=)"),
    "noNGP": re.compile(r"\b(rtspUrl|candidateId|configMode|templateId|labels|alarmKinds|recordMode|replicaFrom|"
                        r"detectorOptions|minDepthDays|zone|serverLabels|fingerprint)\b"),
    "stream": re.compile(r"subscribeForTest|/stream\b|entity\.(created|deleted|changed)"),
    "testKind": re.compile(r"/test/kinds|fixturePatch"),
    "storage": re.compile(r"\b(DISK_TAKEN|disks|usedPercent|state:\s*\"ready\")"),
}


def kind(code):
    return next((k for k in KINDS if k["kind"] == code), None)


def usable(code):
    k = kind(code)
    return bool(k and "create" in (k.get("capabilities") or []))  # объекты есть у всех восьми видов набора NGP


def lacks(needs):
    out = []
    for n in needs:
        if n.startswith(("kind:", "type:")):
            ok = kind(n.split(":", 1)[1]) is not None
        elif n.startswith("implements:"):
            ok = any(n[11:] in (k.get("implements") or []) for k in KINDS)
        elif n.startswith("action:"):
            kk, a = n[7:].split("/")
            ok = bool(kind(kk)) and any(x.get("id") == a for x in kind(kk).get("actions") or [])
        elif n.startswith("cap:"):
            kk, c = n[4:].rsplit(":", 1)
            ok = bool(kind(kk)) and c in (kind(kk).get("capabilities") or [])
        elif n.startswith("under:"):
            ok = bool(kind(n[6:])) and bool(kind(n[6:]).get("createParents"))
        else:
            ok = n in S2_OPS
        if not ok:
            out.append(n)
    return out


def body(path, line):
    lines = (C / path).read_text().splitlines()
    start = line - 1
    ind = len(lines[start]) - len(lines[start].lstrip())
    end = start + 1
    while end < len(lines):
        s = lines[end]
        if s.strip().startswith(("test(", "})", "/* =====")) and len(s) - len(s.lstrip()) == ind and s.strip().startswith("test("):
            break
        end += 1
    return "\n".join(lines[start:end])


def rows():
    text = INV.read_text().splitlines()
    group = None
    for i, s in enumerate(text):
        if s.startswith("NEW_PASS p12->p13-s1"):
            group = "S1"
        elif s.startswith("NEW_PASS p13-s1->p13-s2"):
            group = "S2"
        elif s.startswith("NEW_PASS p13-s2"):
            group = None
        elif s.startswith("DEFERRED"):
            group = "DEF"
        elif s.startswith(("REPORT", "PARSED")) or not s.strip():
            continue
        m = re.match(r"\S+\tC/(tests/[\w-]+\.js):(\d+)\t(.*)", s)
        if m and group:
            nxt = text[i + 1] if i + 1 < len(text) else ""
            nm = re.search(r"needs=(\[.*?\])", nxt)
            needs = json.loads(nm.group(1)) if nm else []
            yield group, m.group(1), int(m.group(2)), m.group(3), needs


def main():
    seen = set()
    tally = {}
    for group, path, line, name, needs in rows():
        if (path, line) in seen:
            continue
        seen.add((path, line))
        miss = lacks(needs)
        b = body(path, line)
        flags = [f for f, rx in RISK.items() if rx.search(b)]
        verdict = "SKIP" if miss else ("RISK" if flags else "CLEAN")
        tally[(group, verdict)] = tally.get((group, verdict), 0) + 1
        print(f"{group}\t{verdict}\tC/{path}:{line}\t{name[:90]}")
        if miss:
            print(f"\tнет: {', '.join(miss)}")
        if flags:
            print(f"\tпризнаки: {', '.join(flags)}")
    print()
    for g in ("S1", "S2", "DEF"):
        print(g, " ".join(f"{v}={tally.get((g, v), 0)}" for v in ("CLEAN", "RISK", "SKIP")))
    print("ВСЕГО строк", len(seen))


if __name__ == "__main__":
    sys.exit(main())
