#!/usr/bin/env python3
"""Разбор журнала волны М1 (go run ./tests/stand/probe -m1): события двух узлов по шагам правок.

Читает последний .run/m1/m1-*.jsonl (или путь из аргумента) и печатает:
С-5 (токен на чужом узле), события каждого шага по потокам с задержкой от конца правки,
видимость правки через оба узла (П11-4), страницы малой группы (П-БД-8), группы (П13-17, П13-18),
охрану (П-БД-24, П-БД-26), кэш новых подписчиков (П3-11) и итоги потоков.
Вывод без токенов и паролей: журнал их не содержит.
Запуск: python3 docs/dev-notes/работа/stand_m1_events.py [журнал] > docs/dev-notes/работа/stand_m1_events.out.txt
"""
import glob
import json
import sys
from collections import Counter, defaultdict

path = sys.argv[1] if len(sys.argv) > 1 else sorted(glob.glob(".run/m1/m1-*.jsonl"))[-1]
rows = [json.loads(l) for l in open(path, encoding="utf-8")]
print("# python3 docs/dev-notes/работа/stand_m1_events.py", path)


def ts(r):
    return r["s"]  # секунды от старта пробы, точность 1 мс


def short(s):
    return (s or "").replace("hosts/", "").replace("/SourceEndpoint.video:0:0", "/AP")


def body_brief(it):
    b = it.get("body") or {}
    t = it["type"]
    bt = (b.get("@type") or "").rsplit(".", 1)[-1]
    if bt and bt != t.replace("ET_", ""):
        # обёртки кэша подписки (CacheableEvent, RenewCachedEvent, WithdrawCachedEvent) — Е1-1
        return "<%s> %s" % (bt, short(json.dumps({k: v for k, v in b.items() if k not in ("@type", "id")}, ensure_ascii=False))[:120])
    if t == "ET_ConfigChangedEvent":
        return "%s %s etag=%s" % (b.get("action", "?"), short(b.get("name") or b.get("uid") or ""), b.get("etag", ""))
    if t == "ET_SharedConfigChangedEvent":
        return json.dumps({k: v for k, v in b.items() if k != "@type"}, ensure_ascii=False)[:160]
    if t == "ET_CameraArmStateEvent":
        cam = (b.get("camera") or {}).get("access_point", "")
        node = (b.get("node_info") or {}).get("name", "")
        return "state=%s initiator=%r camera=%s node=%s" % (b.get("state", "CS_Disarm"), b.get("initiator", ""), short(cam), node)
    if t == "ET_IpDeviceStateChangedEvent":
        return "state=%s %s" % (b.get("state", "IPDS_CONNECTED"), short(b.get("object_id") or b.get("device") or ""))
    keys = {k: v for k, v in b.items() if k not in ("@type", "guid", "timestamp")}
    return short(json.dumps(keys, ensure_ascii=False))[:140]


def sig_noext(it):
    subj = ",".join(short(s) for s in it.get("subjects") or [])
    return "%s [%s] %s" % (it["type"].replace("ET_", ""), subj, body_brief(it))


def sig(it):
    subj = ",".join(short(s) for s in it.get("subjects") or [])
    return "%s [%s]%s %s" % (it["type"].replace("ET_", ""), subj, " ext" if it.get("external") else "", body_brief(it))


# --- С-5
print("\n## С-5: токен узла на другом узле")
for r in rows:
    if r["kind"] == "cross_token":
        print("  токен %s на %s: GetRestrictedConfig %s %r; PullEvents %s" % (
            r["from"], r["to"], r["unary_code"], r["unary_msg"],
            "ошибка " + r["pull_err"] if r.get("pull_err") else "открыт, пакетов %s" % r.get("pull_packets")))

# --- окна шагов
packets = [r for r in rows if r["kind"] == "packet" and r.get("items")]
starts = [r for r in rows if r["kind"] in ("edit_start", "phase")]
dones = {r["step"]: r for r in rows if r["kind"] == "edit_done"}
print("\n## События по шагам (окно — от начала шага до начала следующего; задержка — от конца правки)")
bounds = []
for i, r in enumerate(starts):
    end = ts(starts[i + 1]) if i + 1 < len(starts) else ts(rows[-1])
    bounds.append((r, ts(r), end))
for r, t0, t1 in bounds:
    if r["kind"] == "phase":
        print("\n### фаза", r["phase"])
        continue
    d = dones.get(r["step"], {})
    td = ts(d) if d else t0
    print("\nшаг %d [%s] %s — %s мс%s" % (r["step"], r["node"], r["label"], d.get("took_ms"),
                                         ("; ОШИБКА " + d["err"][:200]) if d.get("err") else ""))
    per = defaultdict(lambda: defaultdict(list))  # сигнатура → поток → [задержки]
    oa = Counter()
    for p in packets:
        tp = ts(p)
        if t0 <= tp < t1 and not p["stream"].startswith("X"):
            for it in p["items"]:
                if (it.get("body") or {}).get("is_retransmit"):
                    continue  # маркер повтора кэша
                if it["type"] == "ET_ObjectActivatedEvent":
                    oa[p["stream"]] += 1  # пульс активации — только счётчик
                    continue
                per[sig_noext(it)][p["stream"] + ("·ext" if it.get("external") else "")].append((tp - td) * 1000)
    for sg in sorted(per, key=lambda k: min(min(v) for v in per[k].values())):
        cols = per[sg]
        first = min(min(v) for v in cols.values())
        print("    %+7.0f мс %s\n              %s" % (first, sg, "  ".join(
            "%s×%d" % (k, len(v)) for k, v in sorted(cols.items()))))
    if oa:
        print("    ObjectActivatedEvent: %s" % "  ".join("%s×%d" % kv for kv in sorted(oa.items())))


# --- П11-4
print("\n## П11-4: видимость правки через оба узла (опрос 20 мс)")
for r in rows:
    if r["kind"] == "visible":
        print("  шаг %d %s через %s: %s мс, попыток %d, последнее %r" % (r["step"], r["how"], r["node"], r["ms"], r["tries"], r["last"]))

# --- П-БД-8
print("\n## П-БД-8: ListCameras(group_ids=[S]) по страницам")
for r in rows:
    if r["kind"] == "pages":
        pk = "; ".join("стр%d:%s%s" % (p["page"], ",".join(short(a) for a in p.get("items", [])) or "пусто",
                                       "+next" if p.get("next") else "") if "err" not in p else "стр%d:ОШИБКА %s" % (p["page"], p["err"])
                       for p in r["packets"])
        print("  %s через %s (size %d): %s" % (r["label"], r["node"], r["size"], pk))

# --- П13-17, П13-18
print("\n## П13-17, П13-18: группы")
for r in rows:
    if r["kind"] == "group_wait":
        print("  шаг %d %s через %s: группа %s… %s за %s мс" % (r["step"], short(r["ap"]), r["node"], r["group"][:8],
                                                            "появилась" if r["want"] else "исчезла", r["ms"]))
    elif r["kind"] == "group_ids":
        print("  шаг %d group_ids %s через %s: %s%s" % (r["step"], short(r["ap"]), r["node"],
                                                      [g[:8] for g in r.get("groups") or []], " ОШИБКА " + r["err"] if r.get("err") else ""))
    elif r["kind"] == "groups_left":
        print("  шаг %d после удаления P остались: %s" % (r["step"], r["left"]))

# --- П-БД-17
print("\n## П-БД-17: дети хранилища AntiqueWhite до привязки")
for r in rows:
    if r["kind"] == "storage_child":
        print("  %s %s %s" % (r["type"], short(r["uid"]), json.dumps(r.get("props"), ensure_ascii=False)[:200]))

# --- охрана
print("\n## П-БД-26: чтение охраны камеры 1")
for r in rows:
    if r["kind"] == "arm_read":
        print("  %-18s %s: armed=%s props=%s" % (r["label"], r["node"], r.get("armed"), r.get("unit_arm_props")))

# --- П3-11
print("\n## П3-11: кэш состояний (типы 4 и 21) в первых 3 с новых подписчиков, без маркеров кэша")
for name in ("N1", "N2", "N1late", "N2late"):
    c = Counter()
    for p in rows:
        if p["kind"] == "packet" and p["stream"] == name and p["since_open_ms"] < 3000:
            for it in p.get("items") or []:
                if it["type"] in ("ET_IpDeviceStateChangedEvent", "ET_CameraArmStateEvent") and \
                        "Cacheable" not in (it.get("body") or {}).get("@type", ""):
                    c[sig(it)] += 1
    if c:
        print("  %s:" % name)
        for sg, n in sorted(c.items()):
            print("    ×%d %s" % (n, sg))

# --- итоги
print("\n## Итоги потоков")
tot = defaultdict(Counter)
for p in packets:
    for it in p["items"]:
        tot[p["stream"]][it["type"].replace("ET_", "") + (" ext" if it.get("external") else "")] += 1
for s in sorted(tot):
    print("  %s: %s" % (s, dict(sorted(tot[s].items()))))
for r in rows:
    if r["kind"] == "closed":
        print("  поток %s закрыт: %s %s" % (r["stream"], r["code"], r["msg"]))
for r in rows:
    if r["kind"] == "note" and r["stream"] in ("-", "R"):
        print("  заметка:", r["msg"])
