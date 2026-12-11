#!/usr/bin/env python3
"""Перенос ссылок consolem документов 3.4 со старого пина на новый — с короткими `:N`.

В отличие от p34_pin_refs.py (ищет текст строки), номера строк сопоставляются по
difflib.SequenceMatcher между версиями файла: строка, попавшая в неизменённый блок,
переходит однозначно, даже если такой же текст встречается в файле много раз.

Голые `api-*.js:N`, `BACKEND.md:N` считаются ссылками consolem (tests/, api/).
Короткая ссылка `:N` наследует файл последней полной ссылки в той же строке документа.
Упоминание другого документа («контракт-3.4», «ответы-3.4», «план 3.3» …) или полная
ссылка не на consolem сбрасывает наследование: такие `:N` не трогаются.

Печатает каждую ссылку consolem, номер которой меняется или которую нельзя перенести:
  move   — старый → новый номер (для диапазона — обе границы);
  CHANGED — строка попала в изменённый блок: читать вручную.
С --apply переписывает документы (только move), CHANGED оставляет как есть.
Запуск из корня репозитория:
  python3 docs/dev-notes/работа/p34_pin_refs_map.py 94a5291a 07362540 [--apply] [--only=plans/3.4]
Документы держат ссылки на разных пинах: план 3.4 и ADR-032 — на последнем пине сверки,
заметка контракта-3.4 — на 599fce70 (её абзац «Сверка с пином …»). Старый пин задавай по документу.
"""
import difflib
import re
import subprocess
import sys
from collections import Counter

OLD, NEW = sys.argv[1], sys.argv[2]
APPLY = "--apply" in sys.argv
# --only=<подстрока>: обработать только документы, чей путь её содержит
ONLY = next((a.split("=", 1)[1] for a in sys.argv if a.startswith("--only=")), "")
DOCS = [
    "docs/plans/3.4-расписания.md",
    "docs/dev-notes/контракт-3.4-расписания.md",
    "docs/dev-notes/ngp-ответы-3.4.md",
    "docs/adr/032-schedule-executor-gate-zones/032-schedule-executor-gate-zones.md",
]
# Полная ссылка любого репозитория: путь с расширением и номер строки.
FULL = re.compile(r"(?<![A-Za-z0-9_./-])((?:\.\./)?[A-Za-z0-9_][A-Za-z0-9_./-]*\.[a-z]+):(\d+)(?:-(\d+))?")
SHORT = re.compile(r"`:(\d+)(?:-(\d+))?`")
RESET = re.compile(r"контракт-3\.4|ответы-3\.4|план[а-я]* 3\.3|ADR-\d+|BACKEND\.md\b(?!:)")
ALIASES = {"BACKEND.md": "api/BACKEND.md", "openapi.json": "api/openapi.json", "server.js": "api/server.js"}

_maps = {}


def show(rev, path):
    r = subprocess.run(["git", "-C", "../consolem", "show", f"{rev}:{path}"], capture_output=True, text=True)
    return r.stdout.split("\n") if r.returncode == 0 else None


def linemap(path):
    if path not in _maps:
        a, b = show(OLD, path), show(NEW, path)
        m = {}
        if a is not None and b is not None:
            for tag, i1, i2, j1, _ in difflib.SequenceMatcher(None, a, b, autojunk=False).get_opcodes():
                if tag == "equal":
                    for k in range(i2 - i1):
                        m[i1 + k + 1] = j1 + k + 1
        _maps[path] = m
    return _maps[path]


def consolem_path(p):
    if p.startswith("C/"):
        p = p[2:]
    elif p.startswith("../consolem/"):
        p = p[len("../consolem/"):]
    elif re.fullmatch(r"api-[a-z0-9]+\.js", p):
        return "tests/" + p  # голое имя файла тестов consolem
    elif p not in ALIASES:
        return None
    return ALIASES.get(p, p)


def remap(path, a, b):
    m = linemap(path)
    na = m.get(a)
    nb = m.get(b) if b is not None else None
    if na is None or (b is not None and nb is None):
        return None
    return na, nb


def process_line(doc, lineno, line, stats):
    events = []
    for m in FULL.finditer(line):
        events.append((m.start(), "full", m))
    for m in SHORT.finditer(line):
        events.append((m.start(), "short", m))
    for m in RESET.finditer(line):
        events.append((m.start(), "reset", m))
    events.sort(key=lambda e: e[0])
    cur = None
    repl = []  # (start, end, new_text)
    for _, kind, m in events:
        if kind == "reset":
            cur = None
            continue
        if kind == "full":
            path = consolem_path(m.group(1))
            cur = path
            if path is None:
                continue
            gs, ga, gb = 2, m.group(2), m.group(3)
        else:
            if cur is None:
                continue
            path, gs, ga, gb = cur, 1, m.group(1), m.group(2)
        a, b = int(ga), (int(gb) if gb else None)
        r = remap(path, a, b)
        label = f"{path}:{a}{'-' + str(b) if b else ''}"
        if r is None:
            stats["CHANGED"] += 1
            print(f"CHANGED\t{doc}:{lineno}\t{kind}\t{label}")
            continue
        na, nb = r
        if na == a and nb == b:
            stats["same"] += 1
            continue
        stats["move"] += 1
        print(f"move\t{doc}:{lineno}\t{kind}\t{label} -> {na}{'-' + str(nb) if nb else ''}")
        repl.append((m.start(gs), m.end(gs), str(na)))
        if gb:
            repl.append((m.start(gs + 1), m.end(gs + 1), str(nb)))
    for s, e, t in sorted(repl, reverse=True):
        line = line[:s] + t + line[e:]
    return line


def main():
    stats = Counter()
    for doc in (d for d in DOCS if ONLY in d):
        with open(doc, encoding="utf-8") as f:
            src = f.read().split("\n")
        out = [process_line(doc, i + 1, l, stats) for i, l in enumerate(src)]
        if APPLY and out != src:
            with open(doc, "w", encoding="utf-8") as f:
                f.write("\n".join(out))
    print("# итог:", dict(stats), "(применено)" if APPLY else "(без записи)")


if __name__ == "__main__":
    main()
