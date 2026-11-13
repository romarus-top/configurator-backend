#!/usr/bin/env python3
"""Сессия и вход в контракте consolem: что видно бакенду. Только чтение ../consolem.

Печатает: схему безопасности, операции с ответом 401 и без него, код UNAUTHORIZED, заголовки CORS
в BACKEND.md и в образце стенда serve_api.mjs, есть ли где-то выдача cookie, порядок «поток — сброс»
в стенде тестов, вызовы actAs в тестах, проверки 401 в тестах.

Запуск из корня репозитория: python3 docs/dev-notes/работа/session_inventory.py [../consolem]
"""
import json
import os
import re
import subprocess
import sys

ROOT = os.path.abspath(sys.argv[1] if len(sys.argv) > 1 else "../consolem")


def rd(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8") as f:
        return f.read()


def grep(rel, pattern):
    out = []
    for i, line in enumerate(rd(rel).splitlines(), 1):
        if re.search(pattern, line):
            out.append(i)
    return out


rev = subprocess.run(["git", "-C", ROOT, "rev-parse", "--short", "HEAD"], capture_output=True, text=True).stdout.strip()
print(f"consolem {rev}")
spec = json.loads(rd("api/openapi.json"))
print("версия контракта:", spec["info"]["version"])
print("security (глобально):", json.dumps(spec.get("security")))
print("securitySchemes:", json.dumps(spec["components"]["securitySchemes"], ensure_ascii=False))
ops, with401, without401, own_sec = 0, 0, [], []
for path, item in spec["paths"].items():
    for m, o in item.items():
        if m not in ("get", "post", "put", "patch", "delete"):
            continue
        ops += 1
        if "security" in o:
            own_sec.append(o["operationId"])
        if "401" in o.get("responses", {}):
            with401 += 1
        else:
            without401.append(f"{o['operationId']} {m.upper()} {path}")
print(f"операций {ops}; с ответом 401 — {with401}; без 401 — {len(without401)}: {without401}; со своим security — {own_sec}")
pc = spec["components"]["schemas"]["ProblemCode"]
print("ProblemCode содержит UNAUTHORIZED:", "UNAUTHORIZED" in pc["enum"], "| подпись:", (pc.get("x-enum-descriptions") or pc.get("x-enumDescriptions") or {}).get("UNAUTHORIZED"))
print("строки openapi.json с \"securitySchemes\":", grep("api/openapi.json", r'"securitySchemes"'))
print("строки openapi.json с подписью UNAUTHORIZED:", grep("api/openapi.json", r'"UNAUTHORIZED":'))
print("операции входа в контракте (login|logout|session|auth в пути):",
      [p for p in spec["paths"] if re.search(r"login|logout|session|auth", p)])

print("\nCORS в BACKEND.md:", grep("api/BACKEND.md", r"Access-Control|SameSite"))
srv = rd("tools/serve_api.mjs")
print("CORS в serve_api.mjs:")
for i, line in enumerate(srv.splitlines(), 1):
    if "Access-Control" in line:
        print(f"  :{i} {line.strip()}")
for rel in ("tools/serve_api.mjs", "api/server.js", "api/client.js", "tests/harness.js", "tools/check_stand.py"):
    print(f"Set-Cookie/document.cookie в {rel}:", grep(rel, r"(?i)set-cookie|document\.cookie"))

print("\nclient.js credentials/401/EventSource:", grep("api/client.js", r'credentials|status === 401|EventSource\(|"/me"'))
print("index.html consolem-login / apiUnauthorized:", grep("index.html", r"consolem-login|function apiUnauthorized|Сессия истекла"))
print("harness.js: подписка на поток", grep("tests/harness.js", r"api\.subscribe\(\(message\)"),
      "| первый POST /test/reset", grep("tests/harness.js", r'const probe = await api\.raw\("POST", "/test/reset"'))
print("check_stand.py: новый профиль Chrome на каждый прогон", grep("tools/check_stand.py", r"mkdtemp|user-data-dir"))

act = {}
for name in sorted(os.listdir(os.path.join(ROOT, "tests"))):
    if name.startswith("api-") and name.endswith(".js"):
        n = len(grep(f"tests/{name}", r"actAs"))
        if n:
            act[name] = n
print("\nactAs в тестах API:", act, "всего", sum(act.values()))
t401 = {}
for name in sorted(os.listdir(os.path.join(ROOT, "tests"))):
    if name.startswith("api-") and name.endswith(".js"):
        n = len(grep(f"tests/{name}", r"\b401\b|UNAUTHORIZED"))
        if n:
            t401[name] = n
print("проверки 401/UNAUTHORIZED в тестах API:", t401 or "нет")
