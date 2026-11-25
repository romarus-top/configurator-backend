#!/usr/bin/env python3
"""Разбор волны Е1, шаг 2 (docs/plans/С-проверки-на-стенде.md): события на правки Node1.

Журнал снимает проба (ЗАПИСЬ в стенд, затем docs/dev-notes/работа/stand_reset.sh):
    go run ./tests/stand/probe -node Node1 -events-write main
    go run ./tests/stand/probe -node Node1 -events-write flood -flood-n 1500
Скрипт делит события потока A на окна правок (от начала правки до начала следующей) и печатает
для каждой правки: события (тип, тело ConfigChangedEvent и др.), etag событий против config_etag
из ListUnitsStream, затем разрыв B, отказ камеры, срок токена A и серию flood.

    python3 docs/dev-notes/работа/stand_e1_write.py [журнал main.jsonl] [журнал flood.jsonl]
"""
import collections
import glob
import json
import os
import sys


def latest(pattern):
    files = sorted(glob.glob(pattern), key=os.path.getmtime)
    return files[-1] if files else None


MAIN = sys.argv[1] if len(sys.argv) > 1 else latest(".run/e1/events-write-main-*.jsonl")
FLOOD = sys.argv[2] if len(sys.argv) > 2 else latest(".run/e1/events-write-flood-*.jsonl")


def load(path):
    return [json.loads(line) for line in open(path, encoding="utf-8")]


def short(name):
    return (name or "").replace("axxonsoft.bl.events.", "")


def describe(it):
    b = it.get("body") or {}
    n = short(it["name"])
    ext = " external" if it.get("external") else ""
    if n == "ConfigChangedEvent":
        return (f"44 Config name={b.get('name')} type={b.get('type')} action={b.get('action')} "
                f"node={b.get('node_name')} etag={b.get('etag')!r}{ext}")
    if n in ("CameraChangedEvent", "ComponentChangedEvent", "ArchiveChangedEvent"):
        return f"{it['type']} id={b.get('id')} action={b.get('action')}{ext}"
    if n == "IpDeviceStateChangedEvent":
        return f"4 IpDeviceState {b.get('object_id_ext', {}).get('access_point')} state={b.get('state', 'IPDS_CONNECTED')} extra={b.get('extra')}{ext}"
    if n == "ObjectActivatedEvent":
        return f"22 Activated {b.get('object_id_ext', {}).get('access_point')} is_activated={b.get('is_activated', False)}{ext}"
    if n == "CacheableEvent":
        return f"{it['type']} Cacheable retransmit={b.get('is_retransmit', False)} tag={b.get('tag')}{ext}"
    if n == "GroupMembershipChangedEvent":
        return f"19 Membership group={b.get('group_id')}{ext}"
    return f"{it['type']} {n}{ext}"


def stream_events(recs, stream):
    for r in recs:
        if r.get("stream") == stream and r["kind"] == "packet":
            for it in r.get("items", []):
                yield r["s"], it


def main_report(path):
    recs = load(path)
    print(f"журнал {path}; начало {recs[0]['t']}")
    edits = [r for r in recs if r["kind"] == "edit_start"]
    done = {r["step"]: r for r in recs if r["kind"] == "edit_done"}
    etag = {r["step"]: r["etags"] for r in recs if r["kind"] == "etag"}
    evs = [(s, it) for s, it in stream_events(recs, "A") if short(it["name"]) != "RenewCachedEvent"]
    bounds = [e["s"] for e in edits] + [1e9]
    for i, e in enumerate(edits):
        lo, hi = bounds[i], bounds[i + 1]
        win = [(s, it) for s, it in evs if lo <= s < hi]
        d = done.get(e["step"], {})
        print(f"\n== шаг {e['step']} t={e['s']:.1f}: {e['label']}")
        for k in ("added", "failed", "err"):
            if d.get(k):
                print(f"   {k}: {d[k]}")
        if e["step"] in etag:
            print(f"   config_etag после правки: {etag[e['step']]}")
        ev_etags = []
        for s, it in win:
            print(f"   +{(s - lo) * 1000:6.0f} мс  {describe(it)}")
            b = it.get("body") or {}
            if short(it["name"]) == "ConfigChangedEvent":
                ev_etags.append((b.get("name"), b.get("etag")))
        if not win:
            print("   событий нет")
        if e["step"] in etag and ev_etags:
            et = etag[e["step"]]
            for name, tag in ev_etags:
                match = [u for u, v in et.items() if v == tag]
                print(f"   etag события {name}: совпадает с config_etag {match or 'ни одного'}")

    print("\n== Разрыв B (П3-1)")
    for r in recs:
        if r.get("stream") in ("B1", "B3") and r["kind"] in ("note", "open", "closed"):
            print(f"  t={r['s']:7.3f} {r['stream']} {r['kind']} {r.get('msg') or r.get('code', '')}")
    b3 = [(s, it) for s, it in stream_events(recs, "B3")]
    cfg = [describe(it) for s, it in b3 if short(it["name"]) == "ConfigChangedEvent"]
    print(f"  B3 после переоткрытия: событий {len(b3)}, из них ConfigChangedEvent {len(cfg)}")
    for c in cfg:
        print("   ", c)

    print("\n== С-4: поток A открыт токеном без продления")
    for r in recs:
        if r.get("stream") == "A" and r["kind"] in ("note", "closed"):
            print(f"  t={r['s']:7.1f} {r['kind']} {r.get('msg') or r.get('code')}")
    print("\n== итоговая строка")
    for r in recs:
        if r["kind"] == "note" and r.get("stream") == "-":
            print("  " + r["msg"])


def flood_report(path):
    recs = load(path)
    print(f"\n\n######## flood: журнал {path}")
    notes = [r for r in recs if r["kind"] == "note"]
    for i, r in enumerate(notes):
        # Из отметок серии печатаются первая и последняя.
        mid = r["msg"].startswith("серия: ") and not r["msg"].startswith("серия: всего") and \
            0 < i < len(notes) - 1 and notes[i - 1]["msg"].startswith("серия: ") and notes[i + 1]["msg"].startswith("серия: ")
        if not mid:
            print(f"  {r['t'][11:23]} t={r['s']:7.1f} {r['stream']:2s} {r['msg']}")
        if r["kind"] == "flood_q":
            print(f"  Q: {r}")
    a = [it for s, it in stream_events(recs, "A") if short(it["name"]) == "ConfigChangedEvent"]
    tags = {(it.get("body") or {}).get("etag") for it in a}
    print(f"  A (читается): ConfigChangedEvent {len(a)}, разных etag {len(tags)}")
    print(f"  A: виды {dict(collections.Counter(short(it['name']) for s, it in stream_events(recs, 'A')))}")
    pk = [r for r in recs if r.get("stream") == "A" and r["kind"] == "packet"]
    sizes = [len(r.get("items", [])) for r in pk if r.get("items")]
    if sizes:
        print(f"  A: пакетов с событиями {len(sizes)}, событий в пакете max {max(sizes)}")


if MAIN and os.path.getsize(MAIN):
    main_report(MAIN)
if FLOOD and os.path.getsize(FLOOD):
    flood_report(FLOOD)
