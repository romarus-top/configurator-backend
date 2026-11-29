#!/usr/bin/env python3
"""Р3-3, второй отказ: block-хранилище с файловым томом 32 ТиБ — больше предела файла ext4 (16 ТиБ).

NGP растягивает файл тома через ftruncate (../ngp.axxon/Primitives/ngp_io/src/nix_io.cpp:233-256);
EFBIG превращается в std::runtime_error «Expand for … failed» и в CONFIG_ERROR_UNKNOWN
(../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:316-341). Текст не «fanout request has failed»,
поэтому бакенд должен закрыть шаг коротким окном (~13 с), а не сроком Q (~2 мин).

ЗАПИСЬ на стенд: создаёт локальное хранилище «Р3-3e …»; бакенд откатывает созданное.
    STAND_CMD="python3 docs/dev-notes/работа/rp03_expand_stand.py" scripts/accept-stand.sh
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
    path = f"{disk}"
    spec = {"kind": "archive.local", "parentId": srv["uid"], "name": f"Р3-3e {mark}",
            "properties": {"storage": "block", "encrypted": False, "retentionDays": 14, "provider": None},
            "children": [{"kind": "volume", "name": f"{disk}/rp33e-{mark}.afs",
                          "properties": {"disk": disk, "sizeBytes": 32 * 1024 * GB, "mode": "file", "file": f"rp33e-{mark}.afs"}}]}
    started = time.monotonic()
    code, res = call("POST", "/units", {"idempotencyKey": f"rp33e-{mark}", "items": [spec]})
    elapsed = time.monotonic() - started
    print(f"== POST /units: {code} за {elapsed:.1f} с")
    print(json.dumps(res, ensure_ascii=False, indent=1)[:2000])
    op_id = (res or {}).get("operationId") or ((res or {}).get("operation") or {}).get("id")
    if op_id:
        ocode, op = call("GET", f"/operations/{op_id}")
        print(f"== GET /operations/{op_id}: {ocode}")
        print(json.dumps({k: op.get(k) for k in ("createdAt", "finishedAt", "items")}, ensure_ascii=False, indent=1)[:2500])
    left = [a for a in items("/units?kind=archive.local&limit=100") if a["name"] == f"Р3-3e {mark}"]
    print("осталось хранилищ «Р3-3e …»:", len(left))
    import glob
    print("файлы rp33e на диске:", glob.glob(f"{disk}/rp33e-*"))


if __name__ == "__main__":
    main()
