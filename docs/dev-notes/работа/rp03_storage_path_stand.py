#!/usr/bin/env python3
"""Р-П0-3: почему на стенде создание archive.local с первым томом даёт UPSTREAM_UNAVAILABLE /children/0.

ЗАПИСЬ на стенд: создаёт локальные хранилища «Р-П0-3 …» с томом и удаляет их.
Запуск — только при поднятых A и B на стенде:
    STAND_CMD="python3 docs/dev-notes/работа/rp03_storage_path_stand.py" scripts/accept-stand.sh

Сервер и свободный диск выбираются как в ../consolem/tests/api-storage.js:14-19.
Варианты пути тома: как в тесте (dir = disk + "\\AxxonArchive\\Тест", api-storage.js:28)
и тот же путь с разделителем "/".

Режим reset (аргумент «reset», проверка правки Р3-2): хранилище с двумя томами по 1 ГБ на двух дисках,
как в тесте «Новое хранилище с двумя томами» (api-storage.js:94-98); затем POST /test/reset и проверка,
что каталоги томов на дисках стенда исчезли.
"""
import os
import sys
import json
import time
import urllib.error
import urllib.request

A = "http://127.0.0.1:18081"
GB = 1024 ** 3


def call(method, path, body=None, version=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(A + path, data=data, method=method)
    if body is not None:
        req.add_header("Content-Type", "application/json")
    if version:
        req.add_header("If-Match", f'"{version}"')
    try:
        with urllib.request.urlopen(req, timeout=300) as resp:
            raw, code = resp.read(), resp.status
    except urllib.error.HTTPError as err:
        raw, code = err.read(), err.code
    return code, (json.loads(raw) if raw else None)


def items(path):
    code, page = call("GET", path)
    if code != 200:
        raise SystemExit(f"{path}: {code} {page}")
    return page["items"]


def main():
    servers = items("/units?kind=server&limit=100")
    archives = items("/units?kind=archive.local&limit=100")
    volumes = items("/units?kind=volume&limit=500")
    for s in servers:
        disks = (s.get("properties") or {}).get("disks") or (s.get("status") or {}).get("observed", {}).get("disks")
        print("сервер", s["uid"], s.get("name"), "disks:", json.dumps(disks, ensure_ascii=False))
    print("локальные хранилища:", [(a["uid"], a["name"], a.get("parentId")) for a in archives])
    print("тома:", [(v["uid"], v["parentId"], (v.get("properties") or {}).get("disk"), (v.get("properties") or {}).get("dir")) for v in volumes])

    mark = time.strftime("%H%M%S")
    srv, disk = None, None
    for s in servers:
        disks = (s.get("properties") or {}).get("disks") or (s.get("status") or {}).get("observed", {}).get("disks") or []
        own = {a["uid"] for a in archives if a.get("parentId") == s["uid"]}
        used = {(v.get("properties") or {}).get("disk") for v in volumes if v["parentId"] in own}
        free = [d["disk"] for d in disks if not d.get("system") and d["disk"] not in used]
        print("свободные диски", s["uid"], free)
        if len(free) >= 3 and srv is None:
            srv, disk = s, free[0]
    if srv is None:
        raise SystemExit("нет сервера с тремя свободными дисками")

    variants = [("как в тесте", f"{disk}\\AxxonArchive\\Тест"), ("через /", f"{disk}/AxxonArchive/Тест-{mark}")]
    for label, path in variants:
        spec = {"kind": "archive.local", "parentId": srv["uid"], "name": f"Р-П0-3 {mark} {label}",
                "properties": {"storage": "object", "encrypted": False, "retentionDays": 14, "provider": None},
                "children": [{"kind": "volume", "name": path, "properties": {"disk": disk, "sizeBytes": 500 * GB, "mode": "dir", "dir": path}}]}
        code, res = call("POST", "/units", {"idempotencyKey": f"rp03-{mark}-{label}", "items": [spec]})
        print(f"== {label}: dir={path!r} → {code}")
        print(json.dumps(res, ensure_ascii=False, indent=1)[:3000])
        for done in (res or {}).get("done", []):
            for unit in reversed(done.get("units", [])):
                if unit["kind"] == "archive.local":
                    dcode, dres = call("DELETE", f"/units/{unit['uid']}", version=unit["version"])
                    print("удаление", unit["uid"], dcode, json.dumps(dres, ensure_ascii=False)[:500] if dres else "")


def reset_mode():
    servers = items("/units?kind=server&limit=100")
    srv = next(s for s in servers if s.get("name") == "Node1")
    mark = time.strftime("%H%M%S")
    paths = ["/mnt/diskd\\A", "/mnt/diske\\B"]
    spec = {"kind": "archive.local", "parentId": srv["uid"], "name": f"Р-П0-3 {mark} сброс",
            "properties": {"storage": "object", "encrypted": False, "retentionDays": 14, "provider": None},
            "children": [{"kind": "volume", "name": p, "properties": {"disk": p[:10], "sizeBytes": GB, "mode": "dir", "dir": p}} for p in paths]}
    code, res = call("POST", "/units", {"idempotencyKey": f"rp03-reset-{mark}", "items": [spec]})
    print(f"== создание: {code} failed={json.dumps((res or {}).get('failed'), ensure_ascii=False)}")
    for d in ("/mnt/diskd/A", "/mnt/diske/B"):
        print("  после создания", d, "есть" if os.path.isdir(d) else "нет", sorted(os.listdir(d)) if os.path.isdir(d) else "")
    code, res = call("POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False})
    print(f"== POST /test/reset: {code} {json.dumps(res, ensure_ascii=False)[:300] if res else ''}")
    time.sleep(5)  # NGP стирает данные тома в задаче после Commit (ArchiveConfigurator.cpp:2913-2925)
    for d in ("/mnt/diskd/A", "/mnt/diske/B"):
        print("  после сброса", d, "есть" if os.path.isdir(d) else "нет", sorted(os.listdir(d)) if os.path.isdir(d) else "")


if __name__ == "__main__":
    reset_mode() if sys.argv[1:] == ["reset"] else main()
