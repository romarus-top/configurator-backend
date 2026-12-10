#!/usr/bin/env python3
"""Сравнение тел тестов 3.4 (строки contract_p34_inventory.out.txt) на двух пинах consolem.

Тело теста — от строки test("…") до следующего test( в том же файле.
Печатает same/CHANGED для каждого теста и для CHANGED — unified diff.
Запуск: python3 docs/dev-notes/работа/p34_pin_bodies.py [старый] [новый]
"""
import difflib, re, subprocess, sys
OLD = sys.argv[1] if len(sys.argv) > 1 else "599fce7"
NEW = sys.argv[2] if len(sys.argv) > 2 else "94a5291a"
DECL = re.compile(r'^[ \t]*test\(\s*"((?:[^"\\]|\\.)*)"', re.M)
def show(rev, path):
    return subprocess.run(["git", "-C", "../consolem", "show", f"{rev}:tests/{path}"],
                          capture_output=True, text=True, check=True).stdout
def bodies(text):
    ms = list(DECL.finditer(text))
    return {m.group(1): text[m.start(): ms[i + 1].start() if i + 1 < len(ms) else len(text)]
            for i, m in enumerate(ms)}
rows = [l.split("\t") for l in open("docs/dev-notes/работа/contract_p34_inventory.out.txt", encoding="utf-8")
        if re.match(r"api-[a-z]+\.js:\d+\t", l)]
cache = {}
changed = 0
for r in rows:
    f = r[0].split(":")[0]
    name = r[-1].strip()
    for rev in (OLD, NEW):
        cache.setdefault((rev, f), bodies(show(rev, f)))
    key = next((k for k in cache[(OLD, f)] if k.startswith(name[:60])), None)
    a = cache[(OLD, f)].get(key); b = cache[(NEW, f)].get(key)
    st = "same" if a == b else ("GONE" if b is None else "CHANGED")
    print(f"{st:8}{r[0]}\t{name[:90]}")
    if st == "CHANGED":
        changed += 1
        sys.stdout.writelines(difflib.unified_diff(a.splitlines(True), b.splitlines(True), OLD, NEW, n=1))
print(f"# тестов {len(rows)}, изменилось {changed}")
