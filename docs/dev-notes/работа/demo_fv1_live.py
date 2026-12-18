#!/usr/bin/env python3
"""Показ ФВ-1, пункт 3 (план ФВ-1, раздел 2.1): смена права без перезапуска бакенда.

Аргументы — адреса экземпляров A (root) и B (visnarrow); их поднимает demo_fv1.sh. Проба пишет
visNarrow FULL на скрытую камеру (HIDDEN) (фаза grant), скрипт ждёт, когда B начнёт отдавать камеру; затем
возвращает FORBID (фаза setup) и ждёт, когда камера скроется. Срок — от конца записи пробы.
"""
import json
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

A, B, PROBE = sys.argv[1], sys.argv[2], sys.argv[3]
FAILS = []


# Скрытая у visnarrow камера (FORBID, tests/stand/probe/fv1.go: fv1ForbidAP). С 2026-12-18 — «Камера 5»:
# «Камеру 2» тест api-bulk удаляет, и сброс заводит её заново без прав (П-С-183, решение владельца (а)).
HIDDEN = "Камера 5 (несколько потоков)"
HIDDEN_Q = "Камера 5"

def status(base, path):
    try:
        with urllib.request.urlopen(base + path, timeout=15) as r:
            return r.status, json.loads(r.read() or b"null")
    except urllib.error.HTTPError as e:
        return e.code, None


def check(ok, text):
    print(("PASS " if ok else "FAIL ") + text)
    if not ok:
        FAILS.append(text)


def camera2():
    code, body = status(A, "/units?" + urllib.parse.urlencode({"q": HIDDEN_Q}))
    for u in (body or {}).get("items", []):
        if u.get("name") == HIDDEN:
            return u["uid"]
    sys.exit(f"у root нет «{HIDDEN}» (код {code})")


def probe(phase):
    out = subprocess.run([PROBE, "-fv1", "-fv1-phases", phase], capture_output=True, text=True, check=False).stdout
    for line in out.splitlines():
        if "SetObjectPermissions" in line:
            print("  проба:", line.split("] ", 1)[-1])


def wait(uid, want, limit=60):
    t0 = time.time()
    while time.time() - t0 < limit:
        code, _ = status(B, f"/units/{uid}")
        if code == want:
            return time.time() - t0
        time.sleep(0.1)
    return None


uid = camera2()
print(f"«{HIDDEN}» uid={uid}")
code, _ = status(B, f"/units/{uid}")
check(code == 404, f"visnarrow до смены права: GET /units/{{uid}} → {code} (ждём 404)")

probe("grant")
took = wait(uid, 200)
check(took is not None, f"visnarrow видит «{HIDDEN}» после FULL" + (f" через {took:.2f} с" if took is not None else " — не дождались 60 с"))
code, body = status(B, f"/units/{uid}")
if code == 200:
    print(f"  writable у visnarrow: {len(body.get('writable') or [])} полей")

probe("setup")
took = wait(uid, 404)
check(took is not None, f"visnarrow снова не видит «{HIDDEN}» после FORBID" + (f" через {took:.2f} с" if took is not None else " — не дождались 60 с"))
print(f"== ошибок: {len(FAILS)}")
sys.exit(1 if FAILS else 0)
