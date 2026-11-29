#!/usr/bin/env python3
"""Разбор журнала волны Д2 (go run ./tests/stand/probe -d2): вход на Node3 по циклам фазы auth
(П-С-30) и события и закрытия потоков по циклам фазы cycles (П-С-29).

Запуск: python3 docs/dev-notes/работа/stand_d2_analyze.py .run/d2/d2-<время>.jsonl [.run/d2/logs]
Журнал не в git: в нём полные события стенда. Вывод — docs/dev-notes/работа/stand_d2_analyze.out.txt.
"""
import collections
import json
import sys

path = sys.argv[1]
recs = [json.loads(line) for line in open(path, encoding="utf-8")]
print(f"== журнал {path}: записей {len(recs)}")


def base(stream):
    return stream.split("#")[0]


# Окна циклов: запись kind=cycle открывает окно, add/drop — моменты внутри него.
cycle = None  # (phase, n)
marks = {}  # (phase, n) -> {"add": s, "drop": s, "start": s}
for r in recs:
    k = r.get("kind")
    if k == "cycle":
        cycle = (r["phase"], r["cycle"])
        marks[cycle] = {"start": r["s"]}
    elif cycle and k in ("add", "drop") and r.get("label", "").split()[0] in ("auth", "cycles"):
        marks[cycle][k] = r["s"]
        marks[cycle][k + "_status"] = r.get("status") if r.get("err") == "ok" else r.get("err")
    r["_cycle"] = cycle

# --- П-С-30: фаза auth ---
print("\n=== auth (П-С-30): первый успех и смены состояния входа на Node3")
polls = collections.defaultdict(list)
firsts = {}
for r in recs:
    if r.get("kind") == "auth_poll" and r["_cycle"] and r["_cycle"][0] == "auth":
        polls[(r["cycle"], r["label"])].append(r)
    if r.get("kind") == "auth_first_ok":
        firsts[(r["cycle"], r["label"], r["who"])] = r


def short(v):
    v = v.replace("error_code=AUTHENTICATE_CODE_", "")
    return v.replace('Unavailable "server is currently being initialized, try again later"', "UNAVAILABLE(init)")


for (n, label), ps in sorted(polls.items()):
    seq, last = [], None
    for p in ps:
        st = (p["where"], short(p["root"]), short(p["sys"]))
        if st != last:
            seq.append(f"+{p['since_ms']/1000:.1f}s {st[0]} root={st[1]} sys={st[2]}")
            last = st
    print(f"ц{n} {label}: опросов {len(ps)}")
    for s in seq:
        print("    " + s)
    for who in ("root", "sys"):
        f = firsts.get((n, label, who))
        if f:
            print(f"    первый успех {who} +{f['since_ms']/1000:.1f}s: {f['detail']}")

# Сводная таблица по циклам auth.
print("\nцикл | root ok после AddNode, с | sys ok после AddNode, с | отказ входа после ok (опросов) | UNAVAILABLE после DropNode, с (от–до) | своя база после DropNode, с")
for n in sorted({k[0] for k in polls}):
    add = polls.get((n, "после AddNode"), [])
    drop = polls.get((n, "после DropNode"), [])

    def first_ok(ps, key):
        for p in ps:
            if p[key] == "ok":
                return f"{p['since_ms']/1000:.1f}"
        return "нет"

    def relapse(ps):
        bad = 0
        for key in ("root", "sys"):
            seen = False
            for p in ps:
                if p[key] == "ok":
                    seen = True
                elif seen:
                    bad += 1
        return bad

    un = [p["since_ms"] / 1000 for p in drop if "Unavailable" in p["root"] or "Unavailable" in p["sys"]]
    back = next((p["since_ms"] / 1000 for p in drop if p["where"] == "free_nodes" and p["root"] != "ok" and p["sys"] != "ok"
                 and "Unavailable" not in p["root"] and "Unavailable" not in p["sys"]), None)
    unr = f"{min(un):.1f}–{max(un):.1f}" if un else "нет"
    print(f"  {n} | {first_ok(add, 'root')} | {first_ok(add, 'sys')} | {relapse(add)} | {unr} | {back if back is not None else 'нет'}")

# --- П-С-29: фаза cycles ---
print("\n=== cycles (П-С-29): события 18 и 50, закрытия потоков по циклам")
counts = collections.defaultdict(collections.Counter)
closes = collections.defaultdict(list)
for r in recs:
    c = r["_cycle"]
    if not c or c[0] != "cycles":
        continue
    if r.get("kind") == "packet":
        for it in r.get("items") or []:
            t = it.get("type")
            if t in ("ET_HostStatusChangedEvent", "ET_InternalHostStatus"):
                counts[c[1]][(base(r["stream"]), t.replace("ET_", ""))] += 1
    if r.get("kind") == "closed":
        m = marks[c]
        ref = "после DropNode" if "drop" in m and r["s"] >= m["drop"] else "после AddNode"
        at = r["s"] - (m["drop"] if ref == "после DropNode" else m.get("add", m["start"]))
        closes[c[1]].append(f"{r['stream']} {ref} +{at:.1f}s {r['code']} {r['msg']!r}")
keys = sorted({k for v in counts.values() for k in v})
print("цикл | AddNode | DropNode | " + " | ".join(f"{s} {t}" for s, t in keys) + " | закрытия")
for n in sorted({c[1] for c in marks if c[0] == "cycles"}):
    m = marks[("cycles", n)]
    row = [str(counts[n][k]) for k in keys]
    print(f"  {n} | {m.get('add_status')} | {m.get('drop_status')} | " + " | ".join(row) + f" | {closes[n] or '—'}")

all_closed = [r for r in recs if r.get("kind") == "closed"]
print(f"\nзакрытий потоков за весь журнал: {len(all_closed)}")
for r in all_closed:
    print(f"  t={r['s']:.1f}s {r['stream']} {r['code']} {r['msg']!r} цикл {r['_cycle']}")

# --- журналы узлов: копии .run/d2/logs/<узел>.<служба>.log (второй аргумент — каталог) ---
if len(sys.argv) > 2:
    import os
    marks_log = ["gRPC server listening", "Shutdown", "TryCancel", "Start Writer loop", "Domain name request",
                 "Initializing new SharedDatabase", "Loading SecurityManager config", "Loading configuration with revision",
                 "Detected config change", "GetSecrets failed for security/", "Vault root key is not provisioned",
                 "Domain successfully activated", "Ticket added: ADDING"]
    d = sys.argv[2]
    print(f"\n=== журналы узлов {d}: число строк с маркером (Н-Р1, Н-Р2)")
    for f in sorted(os.listdir(d)):
        text = open(os.path.join(d, f), encoding="utf-8", errors="replace").read().splitlines()
        cnt = {m: sum(m in line for line in text) for m in marks_log}
        print(f"{f}: строк {len(text)}; " + "; ".join(f"{m}={n}" for m, n in cnt.items() if n) or "маркеров нет")
