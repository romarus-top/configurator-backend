#!/usr/bin/env python3
"""Пересчёт ссылок `файл:строка` запросов api/requests/ с consolem 590e3cc на 564ba43.

Для каждой ссылки берёт текст строки на старой ревизии и ищет ту же строку (без отступов)
на новой. Несколько совпадений — выбирает то, у которого больше совпавших соседних строк
(окно ±3). Нет совпадения — печатает `?` для ручной правки. Короткая ссылка `:N` относится
к последнему названному файлу в той же строке документа.

Запуск из корня configurator-backend:
  python3 docs/dev-notes/работа/requests_refs_564ba43.py            # только показать
  python3 docs/dev-notes/работа/requests_refs_564ba43.py --apply    # переписать ссылки и шапку
Ссылки словами («в строке 329») скрипт не видит: в запросе 234408Z их поправили вручную (329 → 475, 346 → 492).
Ручные поправки — словарь MANUAL (ключ: «файл запроса|старая ссылка»).
"""
import glob
import re
import subprocess
import sys

OLD, NEW = "590e3cc", "564ba43"
C = "../consolem"
REF = re.compile(r"`((?:[A-Za-z_./-]+\.(?:js|html|md|json|py|mjs))?):(\d+)(?:-(\d+))?`")
ALIAS = {"BACKEND.md": "api/BACKEND.md"}
MANUAL = {
    # строки сменились, место найдено вручную по смыслу
    "2026-11-14-193101Z-ngp-partial-profile-request.md|`api/BACKEND.md:361`": "`api/BACKEND.md:411`",
    "2026-11-14-193101Z-ngp-partial-profile-request.md|`BACKEND.md:361`": "`BACKEND.md:411`",
    "2026-11-14-193101Z-ngp-partial-profile-request.md|`:925-926`": "`:1080-1081`",
    "2026-11-15-072855Z-ngp-discovery-without-can-request.md|`index.html:30599`": "`index.html:34671`",
    "2026-11-19-100935Z-ngp-undo-toast-race-request.md|`index.html:6287`": "`index.html:8187`",
    "2026-11-19-111532Z-ngp-rename-without-writable-request.md|`index.html:11243`": "`index.html:13340`",
    # конец диапазона — конец теста, совпадение по строке «  });» неоднозначно
    "2026-11-15-204822Z-ngp-fixture-version-request.md|`tests/api-units.js:401-416`": "`tests/api-units.js:521-536`",
    "2026-11-15-204822Z-ngp-fixture-version-request.md|`tests/api-pages.js:317-347`": "`tests/api-pages.js:463-493`",
    "2026-11-15-204822Z-ngp-fixture-version-request.md|`tests/api-pages.js:349-377`": "`tests/api-pages.js:495-523`",
}
cache = {}


def lines(rev, path):
    key = (rev, path)
    if key not in cache:
        out = subprocess.run(["git", "-C", C, "show", f"{rev}:{path}"], capture_output=True, text=True)
        cache[key] = out.stdout.split("\n") if out.returncode == 0 else None
    return cache[key]


def score(old, new, i, j):
    s = 0
    for d in range(-3, 4):
        if 0 <= i + d < len(old) and 0 <= j + d < len(new) and old[i + d].strip() == new[j + d].strip():
            s += 1
    return s


def map_line(path, n):
    old, new = lines(OLD, path), lines(NEW, path)
    if old is None or new is None or n > len(old):
        return None, "нет файла"
    text = old[n - 1].strip()
    if not text:
        return None, "пустая строка"
    hits = [j for j, l in enumerate(new) if l.strip() == text]
    if not hits:
        return None, "строки нет"
    best = max(hits, key=lambda j: score(old, new, n - 1, j))
    note = "" if len(hits) == 1 else f"совпадений {len(hits)}, окно {score(old, new, n - 1, best)}/7"
    return best + 1, note


def main():
    apply = "--apply" in sys.argv
    unresolved = 0
    for req in sorted(glob.glob("api/requests/2026-*-request.md")):
        name = req.split("/")[-1]
        text = open(req, encoding="utf-8").read()
        if f"коммит контракта `{NEW}`" in text:
            print(f"= {name}: уже пересчитан, пропущен")  # повторный пересчёт сдвинул бы ссылки ещё раз
            continue
        out_lines = []
        for ln, line in enumerate(text.split("\n"), 1):
            last = None

            def repl(m):
                nonlocal last, unresolved
                f, a, b = m.group(1), int(m.group(2)), m.group(3)
                if f:
                    last = f
                path = ALIAS.get(last, last)
                key = f"{name}|{m.group(0)}"
                if key in MANUAL:
                    new = MANUAL[key]
                    print(f"  {name[:40]}:{ln} {m.group(0)} -> {new} (вручную)")
                    return new
                na, note_a = map_line(path, a)
                nb, note_b = (map_line(path, int(b)) if b else (na, ""))
                if na is None or nb is None:
                    unresolved += 1
                    print(f"? {name[:40]}:{ln} {m.group(0)} [{path}]: {note_a or note_b}")
                    return m.group(0)
                new = f"`{f}:{na}" + (f"-{nb}" if b else "") + "`"
                notes = "; ".join(x for x in (note_a, note_b if b else "") if x)
                flag = "!" if notes or (b and nb - na != int(b) - a) else " "
                print(f"{flag} {name[:40]}:{ln} {m.group(0)} -> {new}{'  [' + notes + ']' if notes else ''}")
                return new

            out_lines.append(REF.sub(repl, line))
        new_text = "\n".join(out_lines)
        new_text = new_text.replace(f"коммит контракта `{OLD}` (0.12.0)", f"коммит контракта `{NEW}` (0.35.0; ссылки пересчитаны 2026-11-20, первая редакция — `{OLD}`)", 1)
        if apply and new_text != text:
            open(req, "w", encoding="utf-8").write(new_text)
    print(f"== не найдено: {unresolved}")


if __name__ == "__main__":
    main()
