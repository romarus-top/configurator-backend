#!/usr/bin/env python3
"""П0 этапа 4: что скрыто за первой ошибкой строк api-pages.js:29 и api-read.js:155.

Повторяет шаги обоих тестов против стенда подделки, но не останавливается на первом отказе.
Запуск (стенд: WEBUI=0 scripts/run2.sh): python3 docs/dev-notes/работа/p4_masked_probe.py http://127.0.0.1:18080
"""
import json, re, sys, urllib.error, urllib.parse, urllib.request
from datetime import datetime

BASE = sys.argv[1]
SRC = open("../consolem/tests/api-pages.js", encoding="utf-8").read()
LISTS = re.findall(r'\["(/[^"]+)"(?:, "(\w+)")?\]', re.search(r"const LISTS = \[(.*?)\n  \];", SRC, re.S)[1])


def call(method, path, body=None):
    req = urllib.request.Request(BASE + path, method=method, data=None if body is None else json.dumps(body).encode(),
                                 headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=60) as r:
            return r.status, json.loads(r.read() or b"null")
    except urllib.error.HTTPError as e:
        return e.code, json.loads(e.read() or b"null")


def q(path, **p):
    return path + ("&" if "?" in path else "?") + urllib.parse.urlencode(p)


def walk(path, limit):
    got, cur = [], None
    while True:
        st, b = call("GET", q(path, limit=limit, **({"cursor": cur} if cur else {})))
        assert st == 200, (path, st, b)
        got += b["items"]
        cur = b.get("nextCursor")
        if not cur:
            return got


ts = lambda s: datetime.fromisoformat(s.replace("Z", "+00:00")).timestamp()
st, reset = call("POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False})
assert st == 200, (st, reset)
ops = call("GET", "/reference")[1]["capabilities"]["operations"]
print("== api-pages.js:29")
for path, op in LISTS:
    if op and op not in ops:
        print(f"нет      {path}: {op} не объявлена")
        continue
    key = lambda x: x.get("id") or x.get("uid") or x.get("objectId")
    whole, small = walk(path, 1000), walk(path, 3)
    bad = [] if [*map(key, whole)] == [*map(key, small)] else ["порядок страниц различается"]

    def want(label, code, **p):
        s, b = call("GET", q(path, **p))
        got = f"{s} {(b or {}).get('code', '')}".strip()
        if got != f"422 {code}":
            bad.append(f"{label}: {got}")
    first = call("GET", q(path, limit=1))[1]
    if len(whole) > 1:
        if not first.get("nextCursor"):
            bad.append("нет nextCursor")
        want("чужой курсор", "INVALID_CURSOR", limit=1, cursor="чужой")
        other = call("GET", q(next(p for p, _ in LISTS if p != path), limit=1))[1]
        if other.get("nextCursor"):
            want("курсор другого перечня", "INVALID_CURSOR", limit=1, cursor=other["nextCursor"])
    elif first.get("nextCursor"):
        bad.append("лишний nextCursor")
    want("limit 0", "VALIDATION_FAILED", limit=0)
    want("limit 1001", "VALIDATION_FAILED", limit=1001)
    print(f"{'ПРОВАЛ' if bad else 'ок':8} {path} ({len(whole)}) {'; '.join(bad)}")

print("== api-read.js:155")
fx = json.load(open("../consolem/api/fixtures/one-domain.json", encoding="utf-8"))
shift = ts(reset["now"]) - ts(fx["capturedAt"])
e = next(x for x in walk("/journal", 1000) if x["id"] == fx["journal"][0]["id"])
print(f"журнал: расхождение со сдвигом {ts(e['at']) - ts(fx['journal'][0]['at']) - shift:.1f} с (допуск 5 с)")
u = next(x for x in fx["access"]["users"] if x.get("lastLoginDate"))
got = next(x for x in walk("/access/users", 1000) if x["id"] == u["id"])["lastLoginDate"]
print(f"lastLoginDate пользователя {u['login']}: {got!r}, в наборе {u['lastLoginDate']}")
