#!/usr/bin/env python3
"""Сверяет входные поля контракта с Go-декодерами бакенда и ссылки заметки контракт-отказы-422.md.

Только читает: ../consolem/api/openapi.json (пин), internal/access/*.go, заметку.
"""

import json
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parents[3]
CONSOLE = ROOT.parent / "consolem"
NOTE = ROOT / "docs/dev-notes/контракт-отказы-422.md"
# Поля, которые ведёт сервер: присланное не берётся, отказа нет (описания схемы AccessUserWrite).
SERVER_OWNED = {"builtin", "loginInvalid", "twoFactorEnabled"}
TAG = re.compile(r'json:"([^,"]+)')


def struct_tags(path, name):
    text = (ROOT / path).read_text()
    m = re.search(r"^type " + name + r" struct \{\n(.*?)^\}", text, re.S | re.M)
    return set(TAG.findall(m.group(1)))


def main():
    spec = json.loads((CONSOLE / "api/openapi.json").read_text())["components"]["schemas"]
    pairs = [
        ("AccessUserWrite", struct_tags("internal/access/ngpmap.go", "ContractUser")
         | struct_tags("internal/access/apply_types.go", "applyUser")),
        ("AccessApplyRequest", struct_tags("internal/access/apply_types.go", "ApplyRequest")),
        ("AccessPolicyPatch", struct_tags("internal/access/policy.go", "policyPatch")),
    ]
    silent = 0
    for schema, go in pairs:
        props = set(spec[schema]["properties"])
        missing = sorted(props - go)
        owned = [f for f in missing if f in SERVER_OWNED]
        lost = [f for f in missing if f not in SERVER_OWNED]
        silent += len(lost)
        print(f"{schema}: свойств {len(props)}, нет в декодере {len(missing)}; "
              f"ведёт сервер {owned}; без обработки {lost}")
    print(f"входных полей без обработки: {silent}")

    refs = re.findall(r"`((?:C|B)/[^`:]+|internal/[^`:]+|\.\./consolem/[^`:]+):(\d+)(?:-(\d+))?`",
                      NOTE.read_text()) if NOTE.exists() else []
    bad = []
    for path, a, b in refs:
        base = CONSOLE if path.startswith(("C/", "../consolem/")) else ROOT
        rel = re.sub(r"^(C/|B/|\.\./consolem/)", "", path)
        f = base / rel
        n = len(f.read_text().splitlines()) if f.exists() else 0
        if int(b or a) > n:
            bad.append(f"{path}:{a}")
    print(f"ссылок путь:строка в заметке: {len(refs)}, битых: {len(bad)} {bad}")


main()
