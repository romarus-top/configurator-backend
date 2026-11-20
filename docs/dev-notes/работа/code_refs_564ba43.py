#!/usr/bin/env python3
"""Пересчёт ссылок `../consolem/<путь>:<строка>` в коде и скриптах бакенда с 590e3cc на 564ba43.

Способ тот же, что у requests_refs_564ba43.py (map_line: текст строки на старой ревизии ищется
на новой, при нескольких совпадениях — по соседним строкам). Перечни через запятую
(`index.html:9183,12262`) пересчитываются по каждому числу.

Ссылки, уже поставленные по 564ba43 при смене пина, перечислены в SKIP и не трогаются.
Повторный запуск сдвинул бы ссылки ещё раз: запускать один раз.

Запуск из корня configurator-backend:
  python3 docs/dev-notes/работа/code_refs_564ba43.py            # показать
  python3 docs/dev-notes/работа/code_refs_564ba43.py --apply    # переписать
"""
import importlib.util
import re
import subprocess
import sys
from pathlib import Path

spec = importlib.util.spec_from_file_location("refs", Path(__file__).with_name("requests_refs_564ba43.py"))
refs = importlib.util.module_from_spec(spec)
spec.loader.exec_module(refs)

REF = re.compile(r"\.\./consolem/([A-Za-z_./-]+):(\d+(?:-\d+)?(?:, ?\d+(?:-\d+)?)*)")
SKIP = {
    "tests/smoke/webui_smoke.py": {"index.html:15036-15059,15485-15486", "api/BACKEND.md:240"},
    "tests/smoke/test_webui_smoke.py": {"api/BACKEND.md:240"},
}
# Ручные поправки: «файл|старая ссылка» → новая ссылка (без ../consolem/)
MANUAL = {
    # раздел «Тестовый стенд» и строка о настоящих часах
    "internal/httpapi/testsupport.go|api/BACKEND.md:729-737": "api/BACKEND.md:490-500",
    "internal/httpapi/testsupport.go|api/BACKEND.md:731": "api/BACKEND.md:509",
    # строки изменились; места найдены по тексту
    "tests/smoke/webui_smoke.py|index.html:7451": "index.html:9457",
    # 12262 — paintMain(mainHd(flUpBtn(n)…) карточки
    "tests/smoke/webui_smoke.py|index.html:9183,12262": None,
    # код дерева встроенного сервера переписан общим движком раскладок (0.26.0): прежнего места нет
    "internal/httpapi/tree.go|api/server.js:2668": "api/server.js:2668 на 590e3cc",
    "internal/index/diff.go|api/server.js:3135-3139": "api/server.js:3135-3139 на 590e3cc; с 0.26.0 — :1146",
    "internal/index/links.go|api/server.js:2660": "api/server.js:2660 на 590e3cc",
}


def files():
    out = subprocess.run(["git", "grep", "-l", "-E", r"\.\./consolem/[A-Za-z_./-]+:[0-9]", "--",
                          "internal", "tests", "cmd", "scripts"], capture_output=True, text=True).stdout.split()
    return [f for f in out if not f.startswith("tests/acceptance/reports/") and f.endswith((".go", ".py", ".sh"))]


def main():
    apply = "--apply" in sys.argv
    bad = 0
    for f in files():
        text = open(f, encoding="utf-8").read()

        def repl(m):
            nonlocal bad
            path, nums = m.group(1), m.group(2)
            key = f"{path}:{nums}"
            if key in SKIP.get(f, set()):
                return m.group(0)
            if MANUAL.get(f"{f}|{key}", "") is None:
                na, _ = refs.map_line(path, int(nums.split(",")[0]))
                new = f"{path}:{na},14474"
                print(f"  {f}: {key} -> {new} (вручную)")
                return "../consolem/" + new
            if f"{f}|{key}" in MANUAL:
                new = MANUAL[f"{f}|{key}"]
                print(f"  {f}: {key} -> {new} (вручную)")
                return "../consolem/" + new
            parts = re.split(r"(, ?)", nums)
            out = []
            for part in parts:
                if part.startswith(","):
                    out.append(part)
                    continue
                a, _, b = part.partition("-")
                na, note = refs.map_line(path, int(a))
                nb, note_b = (refs.map_line(path, int(b)) if b else (na, ""))
                if na is None or nb is None:
                    bad += 1
                    print(f"? {f}: {key} — {part}: {note or note_b}")
                    return m.group(0)
                if b and (nb < na or (nb - na) != (int(b) - int(a))):
                    note = (note + "; " if note else "") + f"длина {int(b) - int(a)} -> {nb - na}"
                out.append(f"{na}-{nb}" if b else f"{na}")
                if note or note_b:
                    print(f"! {f}: {key} [{part} -> {out[-1]}] {note} {note_b}")
            new = f"{path}:{''.join(out)}"
            if new != key:
                print(f"  {f}: {key} -> {new}")
            return "../consolem/" + new

        new_text = REF.sub(repl, text)
        if apply and new_text != text:
            open(f, "w", encoding="utf-8").write(new_text)
    print(f"== не найдено: {bad}")


if __name__ == "__main__":
    main()
