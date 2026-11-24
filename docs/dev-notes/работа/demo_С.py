#!/usr/bin/env python3
"""Показ этапа С через HTTP на стенде NGP (tests/demo/С.md, раздел 3).

Нужны экземпляры А (18081) и Б (18082), запущенные docs/dev-notes/работа/demo_С_stand.sh.
Шаги: сброс стенда, дерево домена, правка на А видна на Б и в потоке Б, устаревшая правка — 412,
групповая операция на А, остановка А посреди неё, Б доводит операцию до конца.
Пароли и токены не печатает. Экземпляр А останавливает сигналом TERM по --a-pid.
"""
import argparse
import json
import os
import signal
import threading
import time
import urllib.error
import urllib.request

A = "http://127.0.0.1:18081"
B = "http://127.0.0.1:18082"


def call(base, method, path, body=None, headers=None, timeout=60):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(base + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    for k, v in (headers or {}).items():
        req.add_header(k, v)
    started = time.monotonic()
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            raw = resp.read()
            code, hdrs = resp.status, resp.headers
    except urllib.error.HTTPError as e:
        raw, code, hdrs = e.read(), e.code, e.headers
    ms = (time.monotonic() - started) * 1000
    try:
        out = json.loads(raw) if raw else None
    except ValueError:
        out = raw.decode(errors="replace")
    return code, out, hdrs, ms


def items(page):
    return page.get("items", []) if isinstance(page, dict) else []


def watch_stream(base, found, stop):
    """Читает SSE экземпляра и кладёт пары (время, событие, данные) в found."""
    req = urllib.request.Request(base + "/stream", headers={"Accept": "text/event-stream"})
    with urllib.request.urlopen(req, timeout=120) as resp:
        # Тип события — в data.type; строк «event:» бакенд не шлёт.
        for line in resp:
            if stop.is_set():
                return
            line = line.decode().rstrip("\n")
            if line.startswith("data:"):
                try:
                    payload = json.loads(line[5:].strip())
                except ValueError:
                    continue
                found.append((time.monotonic(), payload.get("type"), payload))


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--a-pid", type=int, required=True, help="PID экземпляра А для остановки")
    args = ap.parse_args()

    print("== 1. Сброс стенда")
    code, _, _, ms = call(A, "POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False}, timeout=180)
    print(f"POST /test/reset на A → {code} за {ms / 1000:.1f} с")

    print("== 2. Дерево домена")
    code, me, _, _ = call(A, "GET", "/me")
    print(f"GET /me → {code}: login={me.get('login') if isinstance(me, dict) else me}")
    def tree(layout, parent, depth):
        q = f"/tree/children?layout={layout}" + (f"&parentId={parent}" if parent else "")
        _, page, _, _ = call(A, "GET", q)
        for it in items(page):
            print(f"  {'  ' * depth}{it.get('kind'):<14} {it.get('name')}")
            if it.get("hasChildren") and depth < 2:
                tree(layout, it["id"], depth + 1)
    for layout in ("servers", "folders"):
        print(f"раскладка {layout}:")
        tree(layout, None, 0)
    code, cams, _, _ = call(A, "GET", "/units?kind=camera&limit=50")
    cameras = items(cams)
    print(f"GET /units?kind=camera → {code}: камер {len(cameras)}: " + ", ".join(c.get("name", "?") for c in cameras))

    print("== 3. Правка на А видна на Б, устаревшая — 412")
    cam = next(c for c in cameras if c.get("name") == "Главный вход")
    uid = cam["uid"]
    found, stop = [], threading.Event()
    reader = threading.Thread(target=watch_stream, args=(B, found, stop), daemon=True)
    reader.start()
    time.sleep(1.0)
    hello = [e for e in found if e[1] == "stream.hello"]
    client_id = hello[0][2].get("clientId") if hello and isinstance(hello[0][2], dict) else None
    if client_id:
        code, _, _, _ = call(B, "PUT", f"/stream/{client_id}/watch", {"ids": [uid]})
        print(f"поток Б открыт, PUT /stream/…/watch на камеру → {code}")
    code, before, hdrs, _ = call(A, "GET", f"/units/{uid}")
    old = before["version"]
    name = f"Главный вход (показ С {time.strftime('%H:%M:%S')})"
    sent = time.monotonic()
    code, after, _, ms = call(A, "PATCH", f"/units/{uid}", {"name": name}, {"If-Match": f'"{old}"'})
    print(f"PATCH имени на A → {code} за {ms:.0f} мс; версия {old} → {after.get('version')}")
    seen = None
    for _ in range(100):
        code, onb, _, _ = call(B, "GET", f"/units/{uid}")
        if onb.get("name") == name:
            seen = time.monotonic() - sent
            break
        time.sleep(0.05)
    print(f"GET на B: имя новое через {seen:.2f} с, версия {onb.get('version')}" if seen is not None else "GET на B: имя не сменилось за 5 с")
    time.sleep(2.0)
    changed = [e for e in found if e[1] in ("entity.changed", "entity.updated") and isinstance(e[2], dict) and e[2].get("entityId") == uid]
    if changed:
        print(f"поток Б: {changed[0][1]} камеры через {changed[0][0] - sent:.2f} с после PATCH на A")
    else:
        print("поток Б: события камеры нет; события: " + ", ".join(sorted({e[1] for e in found})))
    stop.set()
    code, problem, _, _ = call(B, "PATCH", f"/units/{uid}", {"name": "Устаревшая правка"}, {"If-Match": f'"{old}"'})
    print(f"PATCH на B со старой версией → {code} {problem.get('code') if isinstance(problem, dict) else ''}")

    print("== 4. Групповая операция: А остановлен посреди неё, Б доводит до конца")
    targets = [c for c in cameras][:4]
    versions = {}
    for c in targets:
        _, u, _, _ = call(A, "GET", f"/units/{c['uid']}")
        versions[c["uid"]] = u["version"]
    body = {
        "idempotencyKey": f"demo-С-{int(time.time())}",
        "items": [{"uid": c["uid"], "patch": {"name": f"Камера показа С {i + 1}"}} for i, c in enumerate(targets)],
        "expectedVersions": versions,
        "wait": False,
    }
    code, op, _, ms = call(A, "POST", "/operations", body)
    print(f"POST /operations на A ({len(targets)} шага) → {code} за {ms:.0f} мс, операция {op.get('id', '?')[:8]}…")
    os.kill(args.a_pid, signal.SIGTERM)
    stopped = time.monotonic()
    print("экземпляр A остановлен (SIGTERM) сразу после ответа")
    state = None
    for _ in range(240):
        code, cur, _, _ = call(B, "GET", f"/operations/{op['id']}")
        state = cur.get("state") if isinstance(cur, dict) else None
        if state in ("done", "failed", "cancelled"):
            break
        time.sleep(0.5)
    print(f"операция на B: state={state} total={cur.get('total')} ok={cur.get('ok')} failed={cur.get('failed')} через {time.monotonic() - stopped:.1f} с после остановки A")
    for c in targets:
        _, u, _, _ = call(B, "GET", f"/units/{c['uid']}")
        print(f"  {u.get('name')}")
    print("== 5. Сброс стенда на B")
    code, _, _, ms = call(B, "POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False}, timeout=180)
    print(f"POST /test/reset на B → {code} за {ms / 1000:.1f} с")


if __name__ == "__main__":
    main()
