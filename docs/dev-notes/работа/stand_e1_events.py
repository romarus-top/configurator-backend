#!/usr/bin/env python3
"""Разбор волны Е1 (docs/plans/С-проверки-на-стенде.md): события PullEvents одного узла.

Журнал снимает проба (шаг 1 — только чтение NGP):
    GRPC_GO_LOG_SEVERITY_LEVEL=info GRPC_GO_LOG_VERBOSITY_LEVEL=2 \\
        go run ./tests/stand/probe -node Node1 -events -events-dur 10m \\
        > .run/e1/step1.stdout.txt 2> .run/e1/step1.grpc.log
Проба пишет JSONL .run/e1/events-<узел>-<время>.jsonl: строка на пакет (события в protojson),
открытие и закрытие потока, состояние простаивающего соединения, заметки сценария.
Скрипт печатает факты по строкам Е1; токенов и паролей в журнале нет.

    python3 docs/dev-notes/работа/stand_e1_events.py [журнал.jsonl] [лог gRPC]
"""
import collections
import glob
import json
import os
import re
import statistics
import sys


def latest(pattern):
    files = sorted(glob.glob(pattern), key=os.path.getmtime)
    return files[-1] if files else None


PATH = sys.argv[1] if len(sys.argv) > 1 else latest(".run/e1/events-*.jsonl")
GRPC_LOG = sys.argv[2] if len(sys.argv) > 2 else ".run/e1/step1.grpc.log"
if not PATH:
    sys.exit("нет журнала .run/e1/events-*.jsonl")
recs = [json.loads(line) for line in open(PATH, encoding="utf-8")]
start = recs[0]
print(f"журнал {PATH}")
print(f"узел {start.get('node')}, фильтр {start.get('filter')}, длительность {start.get('dur_s')} с, "
      f"keepalive клиента {start.get('keepalive_s')} с, начало {start['t']}")

by_stream = collections.defaultdict(list)
for r in recs:
    if r.get("stream"):
        by_stream[r["stream"]].append(r)


def short(name):
    return (name or "").replace("axxonsoft.bl.events.", "")


def kind(it):
    return f"{it['type']} {short(it['name'])}" + (" external" if it.get("external") else "")


def gaps(times):
    return [b - a for a, b in zip(times, times[1:])]


def q(xs, f):
    xs = sorted(xs)
    return xs[int(f * (len(xs) - 1))]


# --- Поток A: простой поток на всё время пробы (С-11 под потоком, Д11-3, пульс)
print("\n== Поток A: простой поток без правок")
pk = [r for r in by_stream["A"] if r["kind"] == "packet"]
empty = [r for r in pk if not r.get("items")]
dur = pk[-1]["s"] - pk[0]["s"] if pk else 0
print(f"пакетов {len(pk)} за {dur:.0f} с, пустых (пульс) {len(empty)}, с событиями {len(pk) - len(empty)}")
g = gaps([r["s"] for r in pk])
if g:
    print(f"промежутки между любыми пакетами: min {min(g):.3f}, медиана {statistics.median(g):.3f}, "
          f"p95 {q(g, .95):.3f}, max {max(g):.3f} с")
ge = gaps([r["s"] for r in empty])
if ge:
    print(f"промежутки между пустыми пакетами: min {min(ge):.3f}, медиана {statistics.median(ge):.3f}, "
          f"max {max(ge):.3f} с")

def snap_len(pk):
    """Число пакетов снимка — подряд идущие пакеты с событиями от открытия до первого пульса."""
    n = 0
    for r in pk:
        if not r.get("items"):
            break
        n += 1
    return n


nsnap = snap_len(pk)
cnt = collections.Counter(kind(it) for r in pk[nsnap:] for it in r.get("items", []))
print(f"события после снимка (снимок — первые {nsnap} пакетов, разбор ниже):")
for k, n in sorted(cnt.items()):
    print(f"  {n:5d}  {k}")
cfg = [it for r in pk for it in r.get("items", []) if it["type"] in ("ET_ConfigChangedEvent", "ET_SharedConfigChangedEvent",
                                                                  "ET_CameraChangedEvent", "ET_ComponentChangedEvent",
                                                                  "ET_ArchiveChangedEvent")]
print(f"Д11-3: событий конфигурации (44, 80, 3, 49, 52) за поток без правок — {len(cfg)}")
for it in cfg[:10]:
    print("   ", json.dumps(it, ensure_ascii=False)[:300])

# RenewCachedEvent: какие теги и как часто
renew = collections.defaultdict(list)
for r in pk:
    for it in r.get("items", []):
        if short(it["name"]) == "RenewCachedEvent":
            renew[it["body"].get("tag")].append(r["s"])
if renew:
    allg = [x for ts in renew.values() for x in gaps(ts)]
    print(f"RenewCachedEvent: тегов {len(renew)}, всего {sum(map(len, renew.values()))}; "
          f"период повтора одного тега: " + (f"min {min(allg):.1f}, медиана {statistics.median(allg):.1f}, max {max(allg):.1f} с"
                                             if allg else "один раз"))
    first = min(t for ts in renew.values() for t in ts)
    print(f"  первый RenewCachedEvent на t={first:.1f} с от начала пробы")


# --- Первый пакет после открытия (П3-13, П-С-12)
def check_pairs(items):
    """Пара CacheableEvent + полезное событие: следующий элемент с тем же типом и subjects."""
    bad, pairs, retr, trans = 0, 0, collections.Counter(), collections.Counter()
    i = 0
    while i < len(items):
        it = items[i]
        if short(it["name"]) == "CacheableEvent":
            nxt = items[i + 1] if i + 1 < len(items) else None
            ok = nxt and nxt["type"] == it["type"] and nxt["subjects"] == it["subjects"] and \
                short(nxt["name"]) not in ("CacheableEvent", "RenewCachedEvent")
            if ok:
                pairs += 1
                retr[it["body"].get("is_retransmit", False)] += 1
                trans[it["body"].get("is_transient", False)] += 1
                i += 2
                continue
            bad += 1
        i += 1
    return pairs, bad, retr, trans


print("\n== Что приходит сразу после открытия (П3-13, П-С-12)")
for name, rs in by_stream.items():
    pk = [r for r in rs if r["kind"] == "packet"]
    if not pk:
        continue
    p1 = pk[0]
    items = p1.get("items", [])
    # Пакеты снимка — подряд идущие пакеты с событиями до первого пустого.
    snap = []
    for r in pk:
        if not r.get("items"):
            break
        snap.extend(r["items"])
    pairs, bad, retr, trans = check_pairs(snap)
    print(f"{name}: первый пакет через {p1['since_open_ms']} мс, в нём {len(items)} событий; "
          f"снимок до первого пульса — {len(snap)} событий, пар {pairs}, без пары {bad}, "
          f"is_retransmit {dict(retr)}, is_transient {dict(trans)}")
    kinds = collections.Counter(kind(it) for it in snap)
    for k, n in sorted(kinds.items()):
        print(f"    {n:4d}  {k}")
    subj = collections.Counter(it["subjects"][0] if it["subjects"] else "" for it in snap
                               if short(it["name"]) == "CacheableEvent")
    print(f"    объектов в снимке: {len(subj)}; узлы-источники: "
          f"{dict(collections.Counter((it['body'].get('node_info') or {}).get('name') for it in snap if 'node_info' in it.get('body', {})))}")

# Пары в живом потоке (не в снимке): обычное событие без префикса после пары (StateEventsBroker)
pk = [r for r in by_stream["A"] if r["kind"] == "packet"]
live = [it for r in pk[snap_len(pk):] for it in r.get("items", [])]
pairs, bad, retr, trans = check_pairs([it for it in live if short(it["name"]) != "RenewCachedEvent"])
print(f"A после снимка: пар {pairs}, без пары {bad}, is_retransmit {dict(retr)}; "
      f"RenewCachedEvent {sum(1 for it in live if short(it['name']) == 'RenewCachedEvent')}")
tok = 300
after = [r for r in pk[snap_len(pk):] if r.get("items") and r["s"] > tok]
print(f"С-4: поток A открыт токеном без продления (срок {tok} с); пакетов с событиями после срока — {len(after)}, "
      f"событий {sum(len(r['items']) for r in after)}, виды {sorted({short(it['name']) for r in after for it in r['items']})}")

# --- Переоткрытие с тем же subscription_id (П3-1)
print("\n== Разрыв и тот же subscription_id (П3-1)")
notes = [r for r in recs if r["kind"] == "note" and r["stream"] in ("B1", "B2dup", "B3", "C1", "C2")]
for i, r in enumerate(notes):
    tries = r["msg"].startswith("попытка")
    nxt = notes[i + 1] if i + 1 < len(notes) else None
    prev = notes[i - 1] if i else None
    # Из серии отказов печатаются первый и последний.
    if tries and prev and prev["msg"].startswith("попытка") and nxt and nxt["msg"].startswith("попытка"):
        continue
    print(f"  t={r['s']:7.3f} {r['stream']:6s} {r['msg']}")
for name in ("B1", "C1"):
    cl = [r for r in by_stream[name] if r["kind"] == "closed"]
    if cl:
        print(f"  {name} закрыт: {cl[0]['code']} {cl[0]['msg']!r}")

# --- Простаивающее соединение с keepalive (С-11)
print("\n== Соединение без потоков с keepalive клиента (С-11)")
for r in recs:
    if r.get("stream") == "IDLE":
        print(f"  t={r['s']:7.3f} {r['kind']}: {r.get('state') or r.get('msg')}")
if os.path.exists(GRPC_LOG):
    pat = re.compile(r"GOAWAY|too_many_pings|keepalive|ping", re.I)
    hits = [l.rstrip() for l in open(GRPC_LOG, encoding="utf-8", errors="replace") if pat.search(l)]
    print(f"  лог gRPC {GRPC_LOG}: строк о GOAWAY/keepalive/ping — {len(hits)}")
    for l in hits[:12]:
        print("   ", l[:220])
else:
    print(f"  лога gRPC {GRPC_LOG} нет")

# --- Закрытия потоков
print("\n== Закрытия потоков")
for r in recs:
    if r["kind"] == "closed" and r["code"] != "AlreadyExists":
        print(f"  t={r['s']:7.3f} {r['stream']:6s} {r['code']} {r['msg']!r}")
