#!/usr/bin/env python3
"""Пересчёт ссылок на строки consolem в tests/acceptance/manifest.yaml с 590e3cc на 564ba43 (Р-5).

Дополняет code_refs_564ba43.py: тот брал только .go, .py и .sh и ссылки вида `../consolem/<путь>:N`.
В манифесте ссылки короткие: `api-hardware.js:74`, `api-units.js:18-20`, `BACKEND.md:731`,
продолжение перечня — `(api-hardware.js:211, :292)`. Способ тот же — map_line из
requests_refs_564ba43.py: текст строки на старой ревизии ищется на новой, при нескольких
совпадениях — по соседним строкам.

Повторный запуск сдвинул бы ссылки ещё раз: после --apply скрипт отказывается работать,
если в манифесте уже стоит метка «ссылки consolem — 564ba43».

Запуск из корня configurator-backend:
  python3 docs/dev-notes/работа/manifest_refs_564ba43.py            # показать
  python3 docs/dev-notes/работа/manifest_refs_564ba43.py --apply    # переписать
"""
import importlib.util
import re
import sys
from pathlib import Path

spec = importlib.util.spec_from_file_location("refs", Path(__file__).with_name("requests_refs_564ba43.py"))
refs = importlib.util.module_from_spec(spec)
spec.loader.exec_module(refs)

MANIFEST = Path("tests/acceptance/manifest.yaml")
MARK = "# ссылки consolem — 564ba43"
ALIAS = {"BACKEND.md": "api/BACKEND.md", "server.js": "api/server.js", "index.html": "index.html"}
# файл:N[-M], затем необязательные продолжения «, :K[-L]»
REF = re.compile(r"\b(api-[a-z]+\.js|BACKEND\.md|index\.html|server\.js):(\d+(?:-\d+)?)((?:, :\d+(?:-\d+)?)*)")
# Ручные поправки: «старая ссылка» → новая (найдены по смыслу, когда текст строки сменился)
MANUAL = {
    # на 590e3cc :731 — пустая строка у раздела «Тестовый стенд»; строка о настоящих часах — :509
    # (так же поправлено в code_refs_564ba43.py для internal/httpapi/testsupport.go)
    "BACKEND.md:731": "BACKEND.md:509",
    # :12 на 590e3cc — строка test(...) «Групповое удаление: устройства, папка…», конец — :28;
    # на 564ba43 тот же тест — :13-29 (git show 590e3cc:tests/api-bulk.js | grep -n)
    "api-bulk.js:12-28": "api-bulk.js:13-29",
}


def path_of(f):
    return ALIAS.get(f, f"tests/{f}")


def map_part(path, part, label):
    a, _, b = part.partition("-")
    na, note = refs.map_line(path, int(a))
    nb, note_b = refs.map_line(path, int(b)) if b else (na, "")
    if na is None or nb is None:
        return None, f"{note or note_b}"
    msg = "; ".join(x for x in (note, note_b) if x)
    if b and (nb < na or (nb - na) != (int(b) - int(a))):
        msg = (msg + "; " if msg else "") + f"длина {int(b) - int(a)} -> {nb - na}"
    return (f"{na}-{nb}" if b else f"{na}"), msg


def main():
    apply = "--apply" in sys.argv
    text = MANIFEST.read_text(encoding="utf-8")
    if MARK in text:
        sys.exit(f"манифест уже пересчитан ({MARK!r}); повторный запуск сдвинул бы ссылки")
    total = changed = bad = 0

    def repl(m):
        nonlocal total, changed, bad
        f, first, rest = m.group(1), m.group(2), m.group(3)
        key = m.group(0)
        if key in MANUAL:
            total += 1
            changed += MANUAL[key] != key
            print(f"  {key} -> {MANUAL[key]} (вручную)")
            return MANUAL[key]
        path = path_of(f)
        parts = [first] + re.findall(r":(\d+(?:-\d+)?)", rest)
        out = []
        for p in parts:
            total += 1
            new, msg = map_part(path, p, key)
            if new is None:
                bad += 1
                print(f"? {key} — {p}: {msg}")
                return key
            if msg:
                print(f"! {key} [{p} -> {new}] {msg}")
            changed += new != p
            out.append(new)
        res = f"{f}:{out[0]}" + "".join(f", :{x}" for x in out[1:])
        if res != key:
            print(f"  {key} -> {res}")
        return res

    new_text = REF.sub(repl, text)
    print(f"== ссылок: {total}, изменилось: {changed}, не найдено: {bad}")
    if apply:
        if bad:
            sys.exit("есть ненайденные ссылки: допиши MANUAL и запусти снова")
        new_text = new_text.replace("\n", f"\n{MARK}\n", 1) if not new_text.startswith("#") else MARK + "\n" + new_text
        MANIFEST.write_text(new_text, encoding="utf-8")
        print("== манифест переписан")


if __name__ == "__main__":
    main()
