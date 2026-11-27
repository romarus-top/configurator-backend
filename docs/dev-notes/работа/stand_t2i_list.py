#!/usr/bin/env python3
"""Волна Т2и (Т2-1): состояние тома в списке GET /units на стенде. ПИШЕТ в стенд.

Поднимает бакенд с CONFIGURATOR_TEST_STAND=ngp (как stand_reset.sh), создаёт через POST /units
хранилище object с томом-каталогом в /mnt/diskf на Node1, читает список томов хранилища и карточку
тома сразу, через 1 и 30 с. Хранилище удаляет stand_reset.sh; каталог тома (владелец ngp) остаётся.
Выключить хранилище через бакенд нельзя: PATCH enabled — 422 additionalProperties (первый прогон).
Вывод — stdout; журнал бакенда — .run/stand-t2i.log. Паролей и токенов не печатает.
Запуск: python3 docs/dev-notes/работа/stand_t2i_list.py > docs/dev-notes/работа/stand_t2i_list.out.txt
"""
import json
import os
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.request

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
PORT = 18092
BASE = f"http://127.0.0.1:{PORT}"


def env():
    out = dict(os.environ)
    for name in ("deploy/stand.env", "deploy/stand-nodes.env"):
        for line in open(os.path.join(ROOT, name), encoding="utf-8"):
            line = line.strip()
            if line.startswith("CONFIGURATOR_") and "=" in line:
                k, v = line.split("=", 1)
                out[k] = v
    out.update(CONFIGURATOR_DEV_LOGIN="1", CONFIGURATOR_VISIBILITY_ALL="1",
               CONFIGURATOR_TEST_SUPPORT="1", CONFIGURATOR_TEST_STAND="ngp")
    return out


def call(method, path, body=None, headers=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(BASE + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    for k, v in (headers or {}).items():
        req.add_header(k, v)
    try:
        with urllib.request.urlopen(req, timeout=120) as r:
            return r.status, json.loads(r.read() or b"null"), dict(r.headers)
    except urllib.error.HTTPError as e:
        raw = e.read()
        try:
            return e.code, json.loads(raw), dict(e.headers)
        except ValueError:
            return e.code, raw.decode(errors="replace"), dict(e.headers)


def t(start):
    return f"t={time.time() - start:6.1f}s"


def vols(start, label, storage):
    code, body, _ = call("GET", f"/units?parentId={storage}&implements=vms.volume/1")
    for it in (body or {}).get("items", []) if code == 200 else []:
        p = it.get("properties", {})
        print(f"{t(start)} ФАКТ {label}: список: том {it['uid']} state={p.get('state', '—')} "
              f"usedPercent={it.get('status', {}).get('observed', {}).get('usedPercent')}", flush=True)
        c2, card, _ = call("GET", f"/units/{it['uid']}")
        print(f"{t(start)} ФАКТ {label}: карточка: код {c2} state={(card or {}).get('properties', {}).get('state', '—') if c2 == 200 else card}", flush=True)
    if code != 200:
        print(f"{t(start)} ФАКТ {label}: список: код {code} {body}", flush=True)


def main():
    subprocess.run([os.path.join(ROOT, "scripts/build.sh")], check=True, stdout=subprocess.DEVNULL)
    subprocess.run([sys.executable, os.path.join(ROOT, "scripts/stand-nodes.py")], check=True, stdout=subprocess.DEVNULL)
    with socket.socket() as s:
        if s.connect_ex(("127.0.0.1", PORT)) == 0:
            sys.exit(f"Порт {PORT} занят")
    os.makedirs(os.path.join(ROOT, ".run"), exist_ok=True)
    log = open(os.path.join(ROOT, ".run/stand-t2i.log"), "w")
    proc = subprocess.Popen([os.path.join(ROOT, "bin/configurator"), "--listen", f"127.0.0.1:{PORT}"],
                            cwd=ROOT, env=env(), stdout=log, stderr=subprocess.STDOUT)
    start = time.time()
    try:
        for _ in range(300):
            try:
                if urllib.request.urlopen(BASE + "/ready", timeout=2).status == 200:
                    break
            except Exception:
                time.sleep(1)
        print(f"# Т2и: python3 docs/dev-notes/работа/stand_t2i_list.py (ЗАПИСЬ), {time.strftime('%Y-%m-%dT%H:%M:%S%z')}", flush=True)
        code, servers, _ = call("GET", "/units?kind=server&q=Node1")
        server = next(it for it in servers["items"] if it.get("name") == "Node1")["uid"]
        tag = str(int(time.time()) % 100000)
        body = {"items": [{"kind": "archive.local", "parentId": server, "name": "Т2и " + tag,
                           "properties": {"storage": "object", "encrypted": False, "retentionDays": 1, "provider": None},
                           "children": [{"kind": "volume", "name": "t2i-" + tag,
                                         "properties": {"disk": "/mnt/diskf", "mode": "dir", "dir": "/mnt/diskf/t2i-" + tag,
                                                        "sizeBytes": 1 << 30}}]}]}
        code, created, _ = call("POST", "/units", body)
        if code != 200 or not created.get("done"):
            print(f"{t(start)} ФАКТ создание: код {code} {created}", flush=True)
            return
        storage, volume = created["done"][0]["units"][0], created["done"][0]["units"][1]
        print(f"{t(start)} ФАКТ создание: хранилище {storage['uid']}; том в ответе POST state={volume['properties'].get('state', '—')} "
              f"usedPercent={volume.get('status', {}).get('observed', {}).get('usedPercent')}", flush=True)
        time.sleep(3)
        vols(start, "включено", storage["uid"])
        for wait in (1, 30):
            time.sleep(wait)
            vols(start, f"ещё +{wait} с", storage["uid"])
    finally:
        proc.terminate()
        proc.wait(timeout=30)


if __name__ == "__main__":
    main()
