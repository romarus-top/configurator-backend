#!/usr/bin/env python3
"""Б1-2: есть ли identifier у камер стенда после сброса — в списке и в карточке GET /units/{id}.

ЗАПИСЬ на стенд: POST /test/reset (fixture one-domain) на экземпляре A, затем только чтение.
    STAND_CMD="python3 docs/dev-notes/работа/b12_identifier_stand.py" scripts/accept-stand.sh

По коду (internal/index/build.go:309-317) у одноканальной камеры с прочитанной группой channel
identifier — сырое display_id канала; пустое сырое значение даёт отсутствие поля (К-20).
"""
import json
import urllib.error
import urllib.parse
import urllib.request

A = "http://127.0.0.1:18081"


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


def main():
    code, res = call("POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False})
    print(f"== POST /test/reset: {code}")
    code, res = call("GET", "/units?kind=camera&limit=100")
    print(f"== GET /units?kind=camera: {code}, камер {len(res.get('items', []))}")
    missing = 0
    for unit in res.get("items", []):
        uid = unit["uid"]
        listed = (unit.get("properties") or {}).get("identifier")
        ccode, card = call("GET", "/units/" + urllib.parse.quote(uid, safe=""))
        props = (card or {}).get("properties") or ((card or {}).get("unit") or {}).get("properties") or {}
        carded = props.get("identifier")
        if carded in (None, ""):
            missing += 1
        print(f"{uid}  name={unit.get('name')!r}  список={listed!r}  карточка[{ccode}]={carded!r}")
    print(f"== камер без identifier в карточке: {missing}")


if __name__ == "__main__":
    main()
