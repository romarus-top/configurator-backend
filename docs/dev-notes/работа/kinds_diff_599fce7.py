#!/usr/bin/env python3
"""Т2 плана пины-599fce7-034b26a545: разница kinds.json пина 599fce7 с kinds.json коммита до смены пина.

Критерий: единственная разница — items[domain].nameSchema (решение П-599-3).
Запуск: python3 docs/dev-notes/работа/kinds_diff_599fce7.py [база, по умолчанию 4dd4a29]
"""
import json
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BASE = sys.argv[1] if len(sys.argv) > 1 else "4dd4a29"
PATH = "internal/kinds/data/kinds.json"


def walk(a, b, path, out):
    if isinstance(a, dict) and isinstance(b, dict):
        for key in sorted(set(a) | set(b)):
            sub = f"{path}.{key}"
            if key not in a:
                out.append(("+", sub, b[key]))
            elif key not in b:
                out.append(("-", sub, a[key]))
            else:
                walk(a[key], b[key], sub, out)
    elif isinstance(a, list) and isinstance(b, list) and len(a) == len(b):
        for i, (x, y) in enumerate(zip(a, b)):
            name = x.get("kind") or x.get("id") if isinstance(x, dict) else None
            walk(x, y, f"{path}[{name or i}]", out)
    elif a != b:
        out.append(("~", path, b))


old = json.loads(subprocess.run(["git", "-C", str(ROOT), "show", f"{BASE}:{PATH}"],
                                check=True, capture_output=True).stdout)
new = json.loads((ROOT / PATH).read_text(encoding="utf-8"))
diff = []
walk(old, new, "", diff)
for sign, path, value in diff:
    print(f"{sign} {path} = {json.dumps(value, ensure_ascii=False)}")
expected = [("+", ".items[domain].nameSchema", {"maxLength": 100})]
ok = diff == expected
print(f"разниц: {len(diff)}; критерий П-599-3 — {'выполнен' if ok else 'НЕ выполнен'}")
sys.exit(0 if ok else 1)
