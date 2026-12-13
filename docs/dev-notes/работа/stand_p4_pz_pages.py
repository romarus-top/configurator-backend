#!/usr/bin/env python3
"""ПЗ-1: смысл api-pages.js:29 для /journal на стенде, только чтение.

Журнал стенда велик и растёт, поэтому верхняя граница `to` закреплена, а страницы по 3 сверяются на начале обхода.
Запуск: STAND_CMD='python3 docs/dev-notes/работа/stand_p4_pz_pages.py' scripts/accept-stand.sh
"""
import datetime as dt
import json
import time
import urllib.error
import urllib.parse
import urllib.request

BASE = "http://127.0.0.1:18080"
TO = (dt.datetime.now(dt.timezone.utc) - dt.timedelta(minutes=2)).strftime("%Y-%m-%dT%H:%M:%SZ")


def call(path, **params):
    url = BASE + path + "?" + urllib.parse.urlencode(params)
    try:
        with urllib.request.urlopen(url, timeout=60) as r:
            return r.status, json.load(r)
    except urllib.error.HTTPError as e:
        return e.code, json.load(e)


def walk(limit, pages=None):
    ids, cursor, n, start = [], None, 0, time.monotonic()
    while True:
        status, body = call("/journal", to=TO, limit=limit, **({"cursor": cursor} if cursor else {}))
        assert status == 200 and len(body["items"]) <= limit, (status, str(body)[:300])
        ids += [x["id"] for x in body["items"]]
        n += 1
        cursor = body.get("nextCursor")
        if not cursor or n == pages:
            print(f"limit={limit}: страниц {n}, записей {len(ids)}, {time.monotonic() - start:.1f} с", flush=True)
            return ids


whole = walk(1000)
for limit, pages in ((200, None), (3, 600)):
    got = walk(limit, pages)
    same = got == whole[:len(got)] and (pages or len(got) == len(whole))
    print(f"limit={limit}: порядок и состав как у 1000 — {bool(same)}")
print("повторов id:", len(whole) - len(set(whole)))
for title, params in (("limit=0", {"limit": 0}), ("limit=1001", {"limit": 1001}),
                      ("чужой курсор", {"limit": 1, "cursor": "чужой"})):
    status, body = call("/journal", **params)
    print(f"{title}: {status} {body.get('code') or body.get('error')}")
status, body = call("/units", limit=1)
status, body = call("/journal", limit=1, cursor=body["nextCursor"])
print(f"курсор /units: {status} {body.get('code') or body.get('error')}")
