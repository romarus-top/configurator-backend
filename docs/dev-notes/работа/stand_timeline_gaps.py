#!/usr/bin/env python3
"""Проба ПП-1 (пин 0df3d9d): разрывы записи камеры стенда, чтобы у неё было больше 10 спанов.

Тест consolem «Шкала: спаны с spanId и записью…» ждёт больше 10 спанов у первой камеры набора с архивом
(.run/stand-c/tests/api-view.js:12, :85). Камера стенда пишет постоянно, и NGP отдаёт один интервал.
Проба выключает запись (recordMode none) на OFF_SEC и включает на ON_SEC, CYCLES раз, через PATCH бакенда,
и печатает число спанов до и после. Разрыв короче секунды бакенд склеивает (internal/ngp/archive_history.go:12).

  python3 docs/dev-notes/работа/stand_timeline_gaps.py [uid] [циклы]
Нужен бакенд на стенде: bash docs/dev-notes/работа/demo_С_stand.sh (А — 127.0.0.1:18081).
"""
import json
import sys
import time
import urllib.request

BASE = "http://127.0.0.1:18081"
UID = sys.argv[1] if len(sys.argv) > 1 else "2b3589c5-42af-53cb-899e-3ffda952f31e"  # «Камера 2»
CYCLES = int(sys.argv[2]) if len(sys.argv) > 2 else 12
OFF_SEC, ON_SEC = 30, 30


def call(method, path, body=None, headers=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(BASE + path, data=data, method=method,
                                 headers={"Content-Type": "application/json", **(headers or {})})
    try:
        with urllib.request.urlopen(req, timeout=120) as r:
            return r.status, json.loads(r.read() or b"null")
    except urllib.error.HTTPError as e:
        return e.code, json.loads(e.read() or b"null")


def spans():
    status, body = call("GET", f"/units/{UID}/timeline")
    items = body["items"]
    return len(items), (items[0]["start"] if items else None), (items[-1]["end"] if items else None)


def patch(mode):
    status, body = call("GET", f"/units/{UID}")
    version = body.get("version")
    started = time.monotonic()
    status, answer = call("PATCH", f"/units/{UID}", {"properties": {"recordMode": mode}},
                          {"If-Match": f'"{version}"'})
    return status, round(time.monotonic() - started, 2), (answer or {}).get("properties", {}).get("recordMode", answer)


print(f"камера {UID}: до пробы спанов {spans()}")
for i in range(1, CYCLES + 1):
    off = patch("none")
    time.sleep(OFF_SEC)
    on = patch("always")
    time.sleep(ON_SEC)
    print(f"цикл {i}: none → {off}, always → {on}; спанов {spans()[0]}")
print(f"после пробы: спанов {spans()}")
