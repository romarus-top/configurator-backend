#!/usr/bin/env python3
"""П0 смены пина 07362540: строки known_fail прототипа 3.3, причина которых ссылается на запрос,
отвеченный владельцем (план docs/plans/пин-07362540.md, Т9), и их исход в отчёте подделки.

Запуск из корня: python3 docs/dev-notes/работа/pin_07362540_known_fail_answered.py <отчёт>
"""
import re, sys
from pathlib import Path
import yaml

ANSWERED = ["113040Z", "225319Z", "133501Z", "204606Z", "231122Z", "154757Z", "191729Z", "202940Z", "203241Z"]
ROOT = Path(__file__).resolve().parents[3]
m = yaml.safe_load((ROOT / "tests/acceptance/manifest.yaml").read_text(encoding="utf-8"))
proto = next(p for p in m["prototypes"] if str(p["id"]) == "3.3")
outcome = {}
for line in Path(sys.argv[1]).read_text(encoding="utf-8").splitlines():
    mm = re.match(r"(PASS|FAIL|SKIP)\s+(?:\[[^\]]*\]\s+)?(.*)$", line)
    if mm:
        outcome.setdefault(mm.group(2), mm.group(1))
def find(name):
    for text, res in outcome.items():
        if text == name or text.startswith(name + " — "):
            return res
    return "нет в отчёте"
rows = [kf for kf in proto.get("known_fail", []) if isinstance(kf, dict) and any(a in str(kf.get("reason", "")) for a in ANSWERED)]
count = {}
for kf in rows:
    res = find(kf["test"])
    ids = ",".join(a for a in ANSWERED if a in kf["reason"])
    count[res] = count.get(res, 0) + 1
    print(f"{res:12} {ids:16} {kf['test'][:150]}")
print("ИТОГ строк", len(rows), count)
