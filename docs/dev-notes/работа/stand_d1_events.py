#!/usr/bin/env python3
"""Разбор журналов пробы Д1: go run ./tests/stand/probe -d1 (.run/d1/d1-*.jsonl).

Печатает по каждому журналу: ответы AddNode и DropNode, смены состояния Node3 в EnumerateNodes и
корне (мс от операции), события узлов — тип 18 HostStatusChangedEvent и 50 InternalHostStatus
(поток, мс от последней операции, узел, domain, status, external), отзыв кэша типа 50,
закрытые потоки и порядок узлов в снимках.
Кэш первых пакетов (is_retransmit) пропускается: в нём состояние всех узлов до операций.
Использование: python3 docs/dev-notes/работа/stand_d1_events.py [журнал ...]
"""
import glob
import json
import sys
from datetime import datetime


def ts(r):
    return datetime.fromisoformat(r["t"][:26] + r["t"][-6:]).timestamp()


def domain(d, dom):
    if not d:
        return "—"
    if d == dom:
        return "<домен>"
    if d.startswith(dom):
        return "<домен>" + d[len(dom):]
    return d


def one(path):
    rows = [json.loads(l) for l in open(path, encoding="utf-8")]
    print(f"== журнал {path}, строк {len(rows)}")
    dom = ""
    for r in rows:
        for it in r.get("items", []):
            b = it.get("body") or {}
            d = (b.get("item") or b).get("domain", "")
            if d and not d.endswith("-TRANSIENT"):
                dom = d
                break
        if dom:
            break
    print(f"   домен {dom}")
    ops = []  # (время, метка)
    print("== операции (метка, статус, ошибка gRPC, мс)")
    for r in rows:
        if r.get("kind") in ("add", "drop"):
            print(f"   {r['kind']:4} {r['label']:22} status={r['status']:16} err={r['err']} {r['ms']} мс")
            if r["label"] == "штатно":
                ops.append((ts(r), r["kind"]))

    def rel(t):
        best = None
        for t0, name in ops:
            if t >= t0:
                best = f"{name}+{int((t - t0) * 1000)} мс"
        return best or f"до операций ({int((t - ts(rows[0])) * 1000)} мс от старта)"

    print("== смены состояния Node3 через Node1")
    for r in rows:
        if r.get("kind") == "watch":
            print(f"   [{r['label']}] +{r['since_ms']} мс: {r['state']}")
    print("== события узлов (поток, время от операции, тип, узел, domain, status, external)")
    for r in rows:
        if r.get("kind") != "packet":
            continue
        for it in r.get("items", []):
            if it["type"] not in ("ET_HostStatusChangedEvent", "ET_InternalHostStatus"):
                continue
            name = (it.get("name") or "").split(".")[-1]
            b = it.get("body") or {}
            if name in ("CacheableEvent", "RenewCachedEvent") and b.get("is_retransmit") or name == "RenewCachedEvent":
                continue
            if r["since_open_ms"] < 2000 and r["stream"].find("#") < 0 and not ops:
                continue  # кэш при открытии потока
            if name == "CacheableEvent":
                print(f"   {r['stream']:5} {rel(ts(r)):>16}  тип 50 CacheableEvent        {it['subjects']}")
                continue
            if name == "WithdrawCachedEvent":
                print(f"   {r['stream']:5} {rel(ts(r)):>16}  тип 50 WithdrawCachedEvent   {it['subjects']}")
                continue
            body = b.get("item") or b
            t = "18" if it["type"] == "ET_HostStatusChangedEvent" else "50"
            print(f"   {r['stream']:5} {rel(ts(r)):>16}  тип {t} {name:20} {body.get('node_name')} domain={domain(body.get('domain'), dom)} "
                  f"status={body.get('status', 'HOST_STARTED (поле опущено)')} external={it.get('external')} subjects={it['subjects']}")
    print("== закрытые потоки")
    for r in rows:
        if r.get("kind") == "closed":
            print(f"   {r['stream']} {rel(ts(r))}: {r['code']} {r['msg']!r}")
    print("== порядок узлов в снимках (nodes | free_nodes → число вызовов из 20)")
    for r in rows:
        if r.get("kind") == "snap":
            print(f"   [{r['label']}] {r['orders']}; корень {r['root_hosts']}; index {r.get('index', {}).get('nodes')}")


def main():
    paths = sys.argv[1:] or sorted(glob.glob(".run/d1/d1-*.jsonl"))
    for p in paths:
        one(p)


if __name__ == "__main__":
    main()
