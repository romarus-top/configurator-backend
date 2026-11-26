#!/usr/bin/env python3
"""Разбор журнала пробы О1: go run ./tests/stand/probe -o1 (.run/o1/o1-*.jsonl).

Печатает: события узлов (HostStatusChangedEvent), ConfigChangedEvent REMOVED, отзыв кэша,
конец потоков, состав пакетов первой секунды каждого потока по камерам (П-БД-25), снимки чтений,
правки во время отказа и сравнение uid до и после перезапуска (П0-1).
Использование: python3 docs/dev-notes/работа/stand_o1_events.py [журнал]
"""
import glob
import json
import sys
from collections import defaultdict

CAMS = [f"hosts/Node{n}/DeviceIpint.{d}/SourceEndpoint.video:0:0" for n, d in ((1, 1), (1, 2), (2, 3), (2, 4))]


def main():
    path = sys.argv[1] if len(sys.argv) > 1 else sorted(glob.glob(".run/o1/o1-*.jsonl"))[-1]
    rows = [json.loads(l) for l in open(path, encoding="utf-8")]
    print(f"== журнал {path}, строк {len(rows)}")
    t0 = None
    host, removed, withdraw, closed, snaps, writes, notes = [], [], [], [], [], [], []
    first = defaultdict(lambda: defaultdict(set))  # поток → камера → виды событий за первую секунду
    first_n = {}
    for r in rows:
        k = r.get("kind")
        if k == "packet":
            items = r.get("items", [])
            if r["since_open_ms"] <= 1000:
                first_n[r["stream"]] = first_n.get(r["stream"], 0) + len(items)
            for it in items:
                name = (it.get("name") or "").split(".")[-1]
                body = it.get("body") or {}
                subj = it.get("subjects") or []
                if it["type"] == "ET_HostStatusChangedEvent":
                    host.append((r["stream"], r["since_open_ms"], body.get("node_name"), body.get("status", "HOST_STARTED (поле опущено)"),
                                 body.get("native_bl_endpoints"), body.get("timestamp")))
                if it["type"] == "ET_ConfigChangedEvent" and body.get("action") == "REMOVED":
                    removed.append((r["stream"], body.get("name")))
                if name == "WithdrawCachedEvent":
                    withdraw.append((r["stream"], r["since_open_ms"], subj))
                if r["since_open_ms"] <= 1000:
                    for c in CAMS:
                        if any(s == c or s == c.rsplit("/", 1)[0] for s in subj):
                            first[r["stream"]][c].add(f'{it["type"].removeprefix("ET_")}/{name}')
        elif k == "closed":
            closed.append((r["stream"], r["code"], r["msg"]))
        elif k == "snap":
            snaps.append(r)
        elif k == "write" or k == "renew":
            writes.append(r)
        elif k == "note" and r.get("stream") in ("H", "A"):
            notes.append(r["msg"])
    print("== HostStatusChangedEvent (поток, мс от открытия, узел, статус, endpoints, timestamp)")
    for h in host:
        print("  ", *h)
    print(f"== ConfigChangedEvent REMOVED: {len(removed)} {removed}")
    print(f"== WithdrawCachedEvent: {withdraw}")
    print(f"== закрытые потоки: {closed}")
    print("== первая секунда потоков: число событий; виды событий по камерам")
    for s in sorted(first_n):
        print(f"  {s}: событий {first_n[s]}")
        for c in CAMS:
            print(f"     {c.split('/')[1]}/{c.split('/')[2]}: {sorted(first[s][c]) or '—'}")
    print("== снимки чтений через Node1")
    for s in snaps:
        ix = s.get("index", {})
        print(f"  [{s['label']}] EnumerateNodes {s['enumerate']}; ListCameras {len(s['list_cameras'])}; "
              f"mixed unreachable {s['mixed']['unreachable']}; BatchGetCameras unreachable {s['BatchGetCameras']['unreachable']}; "
              f"индекс камер {len(ix.get('cameras', []))}, MissingNodes {ix.get('missing_nodes')}")
    print("== правки во время отказа")
    for w in writes:
        print("  ", {k: v for k, v in w.items() if k not in ("kind", "stream")})
    print("== супервизор и Node2 после PUT")
    for n in notes:
        print("  ", n)
    u = [r for r in rows if r.get("kind") == "uids"]
    if u:
        b, a = u[0]["before"], u[0]["after"]
        print(f"== uid до {len(b)}, после {len(a)}, совпадают {b == a}")


if __name__ == "__main__":
    main()
