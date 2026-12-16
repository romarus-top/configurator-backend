#!/usr/bin/env python3
"""Сдвиг ссылок «файл:строка» на consolem в tests/acceptance/manifest.yaml при смене пина
5f6ebe4c → dcdb7b64 (план пин-dcdb7b64, Т4).

Ссылка — `<путь>/<имя>.(js|md|json):N[-M]` и продолжения `, :K` или `; :K` за ней. Файл ищется в consolem по имени
(tests/, api/); новый номер строки считается по ханкам `git diff -U0 5f6ebe4c dcdb7b64`. Строка,
попавшая в изменённый ханк, не сдвигается, а печатается как «ПРОВЕРИТЬ». Для каждой сдвинутой ссылки
скрипт сверяет текст старой и новой строки.

Запуск из корня репозитория: python3 docs/dev-notes/работа/manifest_refs_dcdb7b64.py [--write]
"""
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
C = ROOT.parent / "consolem"
OLD, NEW = "5f6ebe4c", "dcdb7b64"
MANIFEST = ROOT / "tests/acceptance/manifest.yaml"


def git(*args):
    return subprocess.run(["git", "-C", str(C), *args], capture_output=True, text=True, check=True).stdout


def locate(name):
    files = [p for p in git("ls-tree", "-r", "--name-only", OLD).splitlines()
             if p.endswith("/" + name) and (p.startswith("tests/") or p.startswith("api/"))
             and not p.startswith("api/requests/")]
    return files[0] if len(files) == 1 else None


hunks_cache, text_cache = {}, {}


def hunks(path):
    if path not in hunks_cache:
        out = git("diff", "-U0", OLD, NEW, "--", path)
        hunks_cache[path] = [tuple(int(x or 1) for x in m.groups())
                             for m in re.finditer(r"^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@", out, re.M)]
    return hunks_cache[path]


def lines(rev, path):
    key = (rev, path)
    if key not in text_cache:
        text_cache[key] = git("show", f"{rev}:{path}").splitlines()
    return text_cache[key]


def shift(path, n):
    """Новый номер строки или None, если строка в изменённом ханке."""
    delta = 0
    for old_start, old_len, new_start, new_len in hunks(path):
        old_len = 0 if old_len is None else old_len
        # git: при длине 0 номер — строка перед вставкой
        if old_len == 0:
            if n > old_start:
                delta += new_len - 0
            continue
        if n < old_start:
            break
        if n < old_start + old_len:
            return None
        delta += new_len - old_len
    return n + delta


def parse_hunk_lengths(path):
    out = git("diff", "-U0", OLD, NEW, "--", path)
    res = []
    for m in re.finditer(r"^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@", out, re.M):
        os_, ol, ns, nl = m.groups()
        res.append((int(os_), 1 if ol is None else int(ol), int(ns), 1 if nl is None else int(nl)))
    hunks_cache[path] = res


REF = re.compile(r"(?<![\w/.-])((?:[\w.-]+/)*)([\w-]+\.(?:js|md|json)):(\d+(?:-\d+)?)((?:[,;] :\d+(?:-\d+)?)*)")


def main():
    write = "--write" in sys.argv
    text = MANIFEST.read_text(encoding="utf-8")
    report, changed, check = [], 0, 0

    def fix_num(path, num, lineno):
        nonlocal changed, check
        parts = [int(x) for x in num.split("-")]
        new = [shift(path, p) for p in parts]
        if None in new:
            check += 1
            report.append(f"ПРОВЕРИТЬ manifest:{lineno} {path}:{num} — строка в изменённом ханке")
            return num
        if new != parts:
            changed += 1
            a, b = lines(OLD, path)[parts[0] - 1].strip(), lines(NEW, path)[new[0] - 1].strip()
            mark = "ok" if a == b else "ТЕКСТ РАЗНЫЙ"
            report.append(f"{mark} manifest:{lineno} {path}:{num} -> {'-'.join(map(str, new))}")
        return "-".join(map(str, new))

    out_lines = []
    for lineno, line in enumerate(text.split("\n"), 1):
        def repl(m):
            prefix, name, num, cont = m.groups()
            path = locate(name)
            if path is None:
                return m.group(0)
            parse_hunk_lengths(path)
            num2 = fix_num(path, num, lineno)
            cont2 = re.sub(r":(\d+(?:-\d+)?)", lambda c: ":" + fix_num(path, c.group(1), lineno), cont)
            return f"{prefix}{name}:{num2}{cont2}"
        out_lines.append(REF.sub(repl, line))
    for r in report:
        print(r)
    print(f"сдвинуто ссылок {changed}, проверить вручную {check}")
    if write:
        MANIFEST.write_text("\n".join(out_lines), encoding="utf-8")


if __name__ == "__main__":
    main()
