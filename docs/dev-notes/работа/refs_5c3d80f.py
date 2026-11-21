#!/usr/bin/env python3
"""Ссылки на consolem в коде, манифесте и сценариях после смены пина 564ba43 → 5c3d80f.

Между ревизиями из файлов, на которые ссылается бакенд, изменились только index.html и
tests/ui-ekran-po-profilyu.js (git diff --stat). Скрипт находит ссылки «index.html:N[-M]» и
«ui-ekran-po-profilyu.js:N» и сравнивает текст строк на двух ревизиях: совпал — ссылка верна.

С --apply переписывает сдвинутые ссылки в коде и сценариях показа (APPLY_ROOTS) способом
requests_refs_564ba43.map_line: текст строки на 564ba43 ищется на 5c3d80f, при нескольких
совпадениях — по соседним строкам. ADR не переписываются: приняты и ссылаются на свою ревизию.
Повторный запуск с --apply сдвинул бы ссылки ещё раз: запускать один раз.

Запуск из корня configurator-backend:
  python3 docs/dev-notes/работа/refs_5c3d80f.py            # показать
  python3 docs/dev-notes/работа/refs_5c3d80f.py --apply    # переписать
"""
import importlib.util
import re
import subprocess
import sys
from pathlib import Path

spec = importlib.util.spec_from_file_location("refs", Path(__file__).with_name("requests_refs_564ba43.py"))
refs = importlib.util.module_from_spec(spec)
spec.loader.exec_module(refs)

OLD, NEW = "564ba43", "5c3d80f"
FILES = ["index.html", "tests/ui-ekran-po-profilyu.js"]
ROOTS = ["internal", "tests", "scripts", "cmd", "docs/adr"]
APPLY_ROOTS = ("internal", "tests", "scripts", "cmd")


def lines(rev, path):
    return subprocess.run(["git", "-C", "../consolem", "show", f"{rev}:{path}"],
                          capture_output=True, text=True).stdout.split("\n")


old = {f: lines(OLD, f) for f in FILES}
new = {f: lines(NEW, f) for f in FILES}
pat = re.compile(r"(index\.html|ui-ekran-po-profilyu\.js):(\d+)(?:-(\d+))?")
total = moved = 0
seen = set()
for root in ROOTS:
    for p in Path(root).rglob("*"):
        if not p.is_file() or "reports" in p.parts or p.suffix not in {".go", ".py", ".md", ".yaml", ".sh", ".js"}:
            continue
        for n, text in enumerate(p.read_text(encoding="utf-8", errors="ignore").split("\n"), 1):
            for m in pat.finditer(text):
                key = (str(p), n, m.group(0))
                if key in seen:
                    continue
                seen.add(key)
                f = "index.html" if m.group(1) == "index.html" else "tests/ui-ekran-po-profilyu.js"
                a = int(m.group(2)); b = int(m.group(3) or a)
                total += 1
                if old[f][a - 1:b] != new[f][a - 1:b]:
                    moved += 1
                    print(f"СДВИГ {p}:{n}  {m.group(0)}")
print(f"== ссылок: {total}, сдвинулось: {moved}")

refs.OLD, refs.NEW = OLD, NEW


def remap(f, a, b):
    na, note_a = refs.map_line(f, a)
    nb, note_b = refs.map_line(f, b) if b != a else (na, note_a)
    if na is None or nb is None or nb < na:
        return None, note_a or note_b or "конец раньше начала"
    return (f"{na}" if b == a else f"{na}-{nb}"), "; ".join(x for x in (note_a, note_b) if x)


apply = "--apply" in sys.argv
unresolved = 0
for root in APPLY_ROOTS:
    for p in sorted(Path(root).rglob("*")):
        if not p.is_file() or "reports" in p.parts or p.suffix not in {".go", ".py", ".md", ".yaml", ".sh", ".js"}:
            continue
        text = p.read_text(encoding="utf-8", errors="ignore")
        changed = False

        def repl(m):
            global unresolved, changed
            f = "index.html" if m.group(1) == "index.html" else "tests/ui-ekran-po-profilyu.js"
            a = int(m.group(2)); b = int(m.group(3) or a)
            if old[f][a - 1:b] == new[f][a - 1:b]:
                return m.group(0)
            to, note = remap(f, a, b)
            if to is None:
                unresolved += 1
                print(f"MANUAL {p}: {m.group(0)} — {note}")
                return m.group(0)
            print(f"{p}: {m.group(0)} → {m.group(1)}:{to}" + (f"  ({note})" if note else ""))
            changed = True
            return f"{m.group(1)}:{to}"

        out = pat.sub(repl, text)
        if apply and changed:
            p.write_text(out, encoding="utf-8")
print(f"== без пересчёта (MANUAL): {unresolved}; {'переписано' if apply else 'показано, без --apply'}")
