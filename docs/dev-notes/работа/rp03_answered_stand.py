#!/usr/bin/env python3
"""Р3-3: сколько длится создание archive.local с object-томом, который NGP не форматирует (нет места).

ЗАПИСЬ на стенд: создаёт локальное хранилище «Р3-3 …» с томом 500 ГБ; бакенд откатывает созданное.
Запуск — при поднятых A и B на стенде:
    STAND_CMD="python3 docs/dev-notes/работа/rp03_answered_stand.py" scripts/accept-stand.sh

До правки шаг тома закрывался через срок Q (~2 мин, rp03_storage_path_stand.out.txt:23-55);
после правки — коротким окном (~10 с): NGP ответил отказом «Operation failed», а не «fanout request has failed».
"""
import json
import time
import urllib.error
import urllib.request

A = "http://127.0.0.1:18081"
GB = 1024 ** 3


def call(method, path, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(A + path, data=data, method=method)
    if body is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=300) as resp:
            raw, code = resp.read(), resp.status
    except urllib.error.HTTPError as err:
        raw, code = err.read(), err.code
    return code, (json.loads(raw) if raw else None)


def items(path):
    code, res = call("GET", path)
    if code != 200:
        raise SystemExit(f"GET {path}: {code} {res}")
    return res["items"]


def main():
    srv = next(s for s in items("/units?kind=server&limit=100") if s.get("name") == "Node1")
    disk = "/mnt/diskd"
    mark = time.strftime("%H%M%S")
    path = f"{disk}/AxxonArchive/Р3-3-{mark}"
    spec = {"kind": "archive.local", "parentId": srv["uid"], "name": f"Р3-3 {mark}",
            "properties": {"storage": "object", "encrypted": False, "retentionDays": 14, "provider": None},
            "children": [{"kind": "volume", "name": path, "properties": {"disk": disk, "sizeBytes": 500 * GB, "mode": "dir", "dir": path}}]}
    started = time.monotonic()
    code, res = call("POST", "/units", {"idempotencyKey": f"rp33-{mark}", "items": [spec]})
    elapsed = time.monotonic() - started
    print(f"== POST /units: {code} за {elapsed:.1f} с")
    print(json.dumps(res, ensure_ascii=False, indent=1)[:2000])
    op_id = (res or {}).get("operationId") or ((res or {}).get("operation") or {}).get("id")
    if op_id:
        ocode, op = call("GET", f"/operations/{op_id}")
        print(f"== GET /operations/{op_id}: {ocode}")
        print(json.dumps({k: op.get(k) for k in ("createdAt", "finishedAt", "items")}, ensure_ascii=False, indent=1)[:2500])
    left = [a for a in items("/units?kind=archive.local&limit=100") if a["name"] == f"Р3-3 {mark}"]
    print("осталось хранилищ «Р3-3 …»:", len(left))


if __name__ == "__main__":
    main()
