#!/usr/bin/env python3
"""Пин 599fce7, Т4: отказ 422 на параметры удаления на стенде (решение П-599-3).

ЗАПИСЬ на стенд: POST /test/reset (fixture one-domain) на экземпляре A; затем три попытки удалить
камеру с параметром keepFiles — все должны получить отказ, камера должна остаться с прежней версией.
    STAND_CMD="python3 docs/dev-notes/работа/pin599_delete_options_stand.py" scripts/accept-stand.sh

Ожидания — по коду Т3: DELETE /units/{uid}?keepFiles=true — 422 VALIDATION_FAILED, field keepFiles
(internal/httpapi/units_write.go); /objects/delete — строка failed VALIDATION_FAILED; шаг delete
операции с params — шаг fail, field /params/keepFiles (internal/opstep/deletion.go).
Код возврата 0 — все проверки прошли, 1 — нет.
"""
import json
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

A = "http://127.0.0.1:18081"


def call(method, path, body=None, headers=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(A + path, data=data, method=method)
    if body is not None:
        req.add_header("Content-Type", "application/json")
    for k, v in (headers or {}).items():
        req.add_header(k, v)
    try:
        with urllib.request.urlopen(req, timeout=300) as resp:
            raw, code, hdr = resp.read(), resp.status, resp.headers
    except urllib.error.HTTPError as err:
        raw, code, hdr = err.read(), err.code, err.headers
    return code, (json.loads(raw) if raw else None), hdr


def main():
    bad = 0

    def check(ok, text):
        nonlocal bad
        print(("OK   " if ok else "FAIL ") + text)
        if not ok:
            bad += 1

    code, _, _ = call("POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False})
    print(f"== POST /test/reset: {code}")
    code, res, _ = call("GET", "/units?kind=camera&limit=1")
    uid = res["items"][0]["uid"]
    q = urllib.parse.quote(uid, safe="")
    code, card, hdr = call("GET", "/units/" + q)
    version = hdr.get("ETag", "").strip('"')
    print(f"== камера {uid}: GET {code}, версия {version}")

    code, body, _ = call("DELETE", f"/units/{q}?keepFiles=true", headers={"If-Match": f'"{version}"'})
    check(code == 422 and (body or {}).get("code") == "VALIDATION_FAILED" and (body or {}).get("field") == "keepFiles",
          f"DELETE ?keepFiles=true: {code} {json.dumps(body, ensure_ascii=False)[:200]}")

    code, body, _ = call("POST", "/objects/delete", {"idempotencyKey": f"pin599-stand-{int(time.time())}",
                                                      "items": [{"id": uid, "version": version, "options": {"keepFiles": True}}]})
    print(f"   /objects/delete: {code} {json.dumps(body, ensure_ascii=False)[:300]}")
    done, failed = (body or {}).get("done") or [], (body or {}).get("failed") or []
    check(code == 200 and not done and len(failed) == 1 and failed[0].get("code") == "VALIDATION_FAILED",
          "/objects/delete с items[].options — строка в failed, VALIDATION_FAILED")

    code, body, _ = call("POST", "/operations", {"idempotencyKey": f"pin599-stand-op-{int(time.time())}",
                                                 "items": [{"uid": uid, "delete": True, "params": {"keepFiles": True}}],
                                                 "expectedVersions": {uid: version}})
    print(f"   POST /operations: {code} {json.dumps(body, ensure_ascii=False)[:300]}")
    op_id = (body or {}).get("id")
    item = None
    for _ in range(30):
        if not op_id:
            break
        _, op, _ = call("GET", "/operations/" + urllib.parse.quote(op_id, safe=""))
        item = ((op or {}).get("items") or [None])[0]
        if (op or {}).get("state") not in ("pending", "running"):
            break
        time.sleep(1)
    field = ((item or {}).get("params") or {}).get("field") or (item or {}).get("field")
    check(item is not None and item.get("state") == "fail" and item.get("code") == "VALIDATION_FAILED" and field == "/params/keepFiles",
          f"шаг delete с params: {json.dumps(item, ensure_ascii=False)[:300]}")

    code, card2, hdr2 = call("GET", "/units/" + q)
    check(code == 200 and hdr2.get("ETag", "").strip('"') == version, f"камера на месте: GET {code}, версия {hdr2.get('ETag')}")
    print(f"== проверок с ошибкой: {bad}")
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
