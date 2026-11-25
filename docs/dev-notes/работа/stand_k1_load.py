#!/usr/bin/env python3
"""Нагрузка волны К1, шаг 2 (запускает stand_k1_two.sh): два экземпляра бакенда A и B.

1. POST /test/reset через A — чистая история.
2. П12-13: A правит short камер 1 и 2, B — камер 3 и 4; фазы «по одному потоку на экземпляр» и
   «по два потока»; каждая правка — GET /units/{id} за версией, затем PATCH с If-Match.
3. П-С-16: сбросы подряд через A и B по очереди, затем пары одновременных сбросов через A и B.
4. Последний сброс через A возвращает стенд к tests/stand/desired.json.
Каждый запрос — строка JSONL в --out: фаза, экземпляр, код, время.
"""
import argparse
import json
import threading
import time
import urllib.error
import urllib.request

ap = argparse.ArgumentParser()
ap.add_argument("--a")
ap.add_argument("--b")
ap.add_argument("--n", type=int, default=60)
ap.add_argument("--resets", type=int, default=6)
ap.add_argument("--out")
args = ap.parse_args()
out = open(args.out, "w", encoding="utf-8")
lock = threading.Lock()
T0 = time.time()


def log(rec):
    rec["t"] = round(time.time() - T0, 3)
    rec["wall"] = time.strftime("%H:%M:%S", time.localtime()) + f"{time.time() % 1:.3f}"[1:]
    with lock:
        out.write(json.dumps(rec, ensure_ascii=False) + "\n")
        out.flush()


def call(method, url, body=None, headers=None, timeout=300):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method, headers=headers or {})
    if data is not None:
        req.add_header("Content-Type", "application/json")
    t = time.time()
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            return r.status, r.read(), dict(r.headers), time.time() - t
    except urllib.error.HTTPError as e:
        return e.code, e.read(), dict(e.headers), time.time() - t


def reset(base, phase, who):
    code, body, _, took = call("POST", base + "/test/reset", {"fixture": "one-domain", "freezeClock": False})
    log({"phase": phase, "who": who, "op": "reset", "code": code, "ms": round(took * 1000),
         "body": body[:300].decode(errors="replace") if code != 200 else ""})
    print(f"{phase}: сброс через {who} — {code} за {took:.1f} с", flush=True)
    return code


def cameras(base):
    code, body, _, _ = call("GET", base + "/units?kind=camera&limit=100")
    items = json.loads(body).get("items") or json.loads(body).get("data") or []
    return sorted(items, key=lambda u: str(u.get("name")))


def patcher(base, who, uid, phase, n):
    for i in range(n):
        code, body, headers, took = call("GET", base + "/units/" + uid)
        if code != 200:
            log({"phase": phase, "who": who, "op": "get", "uid": uid, "code": code})
            continue
        version = json.loads(body).get("version")
        code, body, _, took = call("PATCH", base + "/units/" + uid,
                                   {"properties": {"short": f"К1 {who} {i} {time.time():.3f}"}},
                                   {"If-Match": f'"{version}"'})
        rec = {"phase": phase, "who": who, "op": "patch", "uid": uid, "i": i, "code": code, "ms": round(took * 1000)}
        if code != 200:
            rec["body"] = body[:300].decode(errors="replace")
        log(rec)


def run_parallel(jobs):
    ts = [threading.Thread(target=patcher, args=j) for j in jobs]
    for t in ts:
        t.start()
    for t in ts:
        t.join()


reset(args.a, "начало", "A")
time.sleep(5)  # B узнаёт о новом поколении опросом раз в 500 мс и строит индекс
cams = cameras(args.a)
print("камеры:", [(c.get("name"), c.get("uid")) for c in cams], flush=True)
ids = [c["uid"] for c in cams]
if len(ids) < 4:
    raise SystemExit(f"камер {len(ids)}, нужно 4")
log({"phase": "start", "cameras": [(c.get("name"), c.get("uid")) for c in cams]})

print("== П12-13, фаза 1: по одному потоку на экземпляр", flush=True)
log({"phase": "cas1", "op": "begin"})
run_parallel([(args.a, "A", ids[0], "cas1", args.n), (args.b, "B", ids[2], "cas1", args.n)])
print("== П12-13, фаза 2: по два потока на экземпляр", flush=True)
log({"phase": "cas2", "op": "begin"})
run_parallel([(args.a, "A", ids[0], "cas2", args.n), (args.a, "A", ids[1], "cas2", args.n),
              (args.b, "B", ids[2], "cas2", args.n), (args.b, "B", ids[3], "cas2", args.n)])

print("== П-С-16: сбросы подряд по очереди", flush=True)
log({"phase": "reset-seq", "op": "begin"})
for k in range(args.resets):
    reset(args.a if k % 2 == 0 else args.b, "reset-seq", "A" if k % 2 == 0 else "B")
print("== П-С-16: пары одновременных сбросов", flush=True)
log({"phase": "reset-pair", "op": "begin"})
for k in range(max(1, args.resets // 2)):
    ts = [threading.Thread(target=reset, args=(args.a, "reset-pair", "A")),
          threading.Thread(target=reset, args=(args.b, "reset-pair", "B"))]
    for t in ts:
        t.start()
    for t in ts:
        t.join()
log({"phase": "конец", "op": "begin"})
reset(args.a, "конец", "A")
