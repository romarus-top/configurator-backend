#!/usr/bin/env python3
"""Разбор журнала волны З1 (go run ./tests/stand/probe -z1): факты пробы и события двух узлов по шагам.

Читает журналы .run/z1/z1-*.jsonl из аргументов (или последний) и печатает по каждому:
факты (записи kind=fact) в порядке фаз, шаги записи с ответом ChangeConfig и события потоков
Z1 (Node1) и Z2 (Node2) в окне шага. Журнал паролей не содержит: проба их маскирует.
Запуск: python3 docs/dev-notes/работа/stand_z1.py [журнал ...] > docs/dev-notes/работа/stand_z1.out.txt
"""
import glob
import json
import sys
from collections import Counter, defaultdict

paths = sys.argv[1:] or sorted(glob.glob(".run/z1/z1-*.jsonl"))[-1:]


def short(s):
    return (s or "").replace("hosts/", "").replace("/SourceEndpoint.video:0:0", "/AP")


def brief(it):
    b = it.get("body") or {}
    t = it["type"]
    bt = (b.get("@type") or "").rsplit(".", 1)[-1]
    if bt and bt != t.replace("ET_", ""):
        return "<%s>" % bt
    if t == "ET_ConfigChangedEvent":
        return "%s %s etag=%s" % (b.get("action", "?"), short(b.get("name") or b.get("uid") or ""), b.get("etag", ""))
    keys = {k: v for k, v in b.items() if k not in ("@type", "guid", "timestamp", "id")}
    return short(json.dumps(keys, ensure_ascii=False))[:150]


def sig(it):
    subj = ",".join(short(s) for s in it.get("subjects") or [])
    return "%s [%s]%s %s" % (it["type"].replace("ET_", ""), subj, " ext" if it.get("external") else "", brief(it))


for path in paths:
    rows = [json.loads(l) for l in open(path, encoding="utf-8")]
    start = rows[0]
    print("# python3 docs/dev-notes/работа/stand_z1.py", path)
    print("# проба: %s, фазы %s" % (start.get("probe"), start.get("phases")))
    packets = [r for r in rows if r["kind"] == "packet" and r.get("items")]
    marks = [r for r in rows if r["kind"] in ("edit_start", "phase", "fact")]
    dones = {r["step"]: r for r in rows if r["kind"] == "edit_done"}
    resp = {r["step"]: r for r in rows if r["kind"] == "change_resp"}
    steps = [r for r in rows if r["kind"] in ("edit_start", "phase")]
    # Факт принадлежит последнему шагу или фазе перед ним в порядке журнала: при равном времени
    # факт и следующая фаза по одному "s" не различить (З4: последний факт перед cleanup терялся).
    owner, cur = defaultdict(list), -1
    for r in rows:
        if r["kind"] in ("edit_start", "phase"):
            cur += 1
        elif r["kind"] == "fact" and cur >= 0:
            owner[cur].append(r)
    for i, r in enumerate(steps):
        t0 = r["s"]
        t1 = steps[i + 1]["s"] if i + 1 < len(steps) else rows[-1]["s"]
        if r["kind"] == "phase":
            print("\n## фаза", r["phase"])
            continue
        d = dones.get(r["step"], {})
        print("\nшаг %d [%s] %s — %s мс%s" % (r["step"], r["node"], r["label"], d.get("took_ms"),
                                             ("; ОШИБКА " + d["err"][:300]) if d.get("err") else ""))
        if r["step"] in resp:
            print("  ответ:", short(json.dumps(resp[r["step"]]["resp"], ensure_ascii=False))[:700])
        for f in owner[i]:
            print("  ФАКТ", f["text"][:700])
        td = d.get("s", t0)
        per = defaultdict(lambda: defaultdict(list))
        noise = Counter()
        for p in packets:
            if t0 <= p["s"] < t1:
                for it in p["items"]:
                    if it["type"] == "ET_ObjectActivatedEvent" or brief(it).startswith("<"):
                        noise[(p["stream"], it["type"].replace("ET_", ""))] += 1
                        continue
                    per[sig(it)][p["stream"]].append(round((p["s"] - td) * 1000))
        keys = sorted(per)
        for s in keys[:12]:
            print("  событие", s[:180], "|", "; ".join("%s: %d шт., %s…%s мс" % (k, len(v), min(v), max(v)) for k, v in sorted(per[s].items())))
        if len(keys) > 12:
            print("  … ещё сигнатур событий: %d" % (len(keys) - 12))
        if noise:
            print("  ObjectActivatedEvent и обёртки кэша:", ", ".join("%s %s: %d" % (k[0], k[1], v) for k, v in sorted(noise.items())))
    # Факты вне шагов (до первого шага фазы).
    first = steps[0]["s"] if steps else 0
    for f in marks:
        if f["kind"] == "fact" and f["s"] < first:
            print("ФАКТ (до шагов)", f["text"][:700])
    tot = Counter()
    for p in packets:
        for it in p["items"]:
            tot[(p["stream"], it["type"])] += 1
    print("\n## итог потоков (поток, тип: число событий)")
    for k in sorted(tot):
        print("  %s %s: %d" % (k[0], k[1], tot[k]))
    for r in rows:
        if r["kind"] in ("closed", "note") and r.get("stream") in ("Z1", "Z2", "-"):
            print("  %s %s: %s" % (r["kind"], r.get("stream"), str(r.get("text") or r.get("end") or r)[:200]))
    print()
