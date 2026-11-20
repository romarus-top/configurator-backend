#!/usr/bin/env python3
"""Имена тестов манифеста приёмки против тестов consolem двух ревизий.

Для каждого имени из required, known_fail, forbidden_fail, allowed_skip всех прототипов
tests/acceptance/manifest.yaml ищет тест consolem с тем же именем или именем «<имя> — …»
(так сравнивает tests/acceptance/run.py:_matches_name). Тесты — строки `test("…"` в
tests/*.js и служебные строки харнесса. Читает только через `git show`.

Также проверяет, что в tests/api.html новой ревизии есть метка, к которой цепляется
обёртка З-3 (tests/acceptance/run.py:HARNESS_TAG).

Запуск из корня configurator-backend:
  python3 docs/dev-notes/работа/consolem_manifest_names_564ba43.py [старый [новый]]
"""
import re
import subprocess
import sys

OLD = sys.argv[1] if len(sys.argv) > 1 else "590e3cc"
NEW = sys.argv[2] if len(sys.argv) > 2 else "564ba43"
C = "../consolem"
HARNESS_TAG = '<script src="harness.js"></script>'


def git(*a):
    return subprocess.run(["git", "-C", C, *a], check=True, capture_output=True, text=True).stdout


def titles(rev):
    files = [f for f in git("ls-tree", "-r", "--name-only", rev, "tests").split()
             if f.endswith(".js")]
    out = set()
    for f in files:
        text = git("show", f"{rev}:{f}")
        for m in re.finditer(r'\btest\(\s*(["`\'])((?:\\.|(?!\1).)*)\1', text):
            out.add(m.group(2).replace('\\"', '"'))
        # служебные строки харнесса: lines.push(`PASS  …`) и подобные
        for m in re.finditer(r'(?:PASS|FAIL|SKIP|INFO)\s+([^`$"]{6,})', text):
            out.add(m.group(1).strip())
    return out


def manifest_names():
    names, cur = [], None
    for line in open("tests/acceptance/manifest.yaml", encoding="utf-8"):
        m = re.match(r'\s{2}- id: "([^"]+)"', line)
        if m:
            cur = m.group(1)
            continue
        m = re.match(r'\s+- (?:\{test: )?"((?:\\.|[^"])*)"', line)
        if m and cur:
            names.append((cur, m.group(1).replace('\\"', '"')))
    return names


def found(name, pool):
    return any(t == name or t.startswith(name + " — ") for t in pool)


def main():
    old, new = titles(OLD), titles(NEW)
    print(f"== тестов (строк test(…) и служебных): {OLD} {len(old)}, {NEW} {len(new)}")
    names = manifest_names()
    uniq = sorted(set(n for _, n in names))
    print(f"== имён в манифесте: {len(names)} (разных {len(uniq)})")
    lost = [n for n in uniq if found(n, old) and not found(n, new)]
    never = [n for n in uniq if not found(n, old)]
    print(f"== были в {OLD} и не найдены в {NEW}: {len(lost)}")
    for n in lost:
        protos = sorted(set(p for p, x in names if x == n))
        print(f"  - [{', '.join(protos)}] {n}")
    print(f"== не найдены и в {OLD} (служебные строки или другой разбор): {len(never)}")
    for n in never:
        print(f"  ? {n}")
    page = git("show", f"{NEW}:tests/api.html")
    print(f"\n== tests/api.html {NEW}: метка харнесса {page.count(HARNESS_TAG)} раз, <head> {page.count('<head>')} раз")


if __name__ == "__main__":
    main()
