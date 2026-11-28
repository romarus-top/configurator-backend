#!/usr/bin/env python3
"""Разбор журнала волны Е2 (go run ./tests/stand/probe -e2): формы SharedConfigChangedEvent по ключам
пробы (П-С-35) и продления RenewCachedEvent по тегам (П-С-36).

Запуск: python3 docs/dev-notes/работа/stand_e2_analyze.py .run/e2/events-run1.jsonl <метка>
Журнал не в git: в нём полные события стенда. Вывод — docs/dev-notes/работа/stand_e2_analyze.out.txt.
"""
import collections
import json
import sys

path, tag = sys.argv[1], sys.argv[2]
recs = [json.loads(line) for line in open(path, encoding="utf-8")]
events = [r for r in recs if r.get("kind") == "event"]
opened = {}
for r in events:
    opened.setdefault(r["stream"], r["s"])
unparsed = collections.Counter(r.get("body_type") for r in events if r.get("body_err"))
print(f"== журнал {path}: событий {len(events)}, потоки {sorted(opened)}")
print(f"событий без разобранного тела (тип внутри original не описан в proto бакенда): {dict(unparsed)}")
print("продления таких тегов в разделе П-С-36 не учтены; полные числа — в выводе пробы stand_e2_events.out.txt")

# --- П-С-35: последовательности (action, etag) по ключу и потоку ---
seqs = collections.defaultdict(list)
for r in events:
    if r.get("type") != "ET_SharedConfigChangedEvent":
        continue
    b = r.get("body") or {}
    name = b.get("name", "")
    if f"%2F{tag}%2F" not in name:
        continue
    key = name.split("%2F")[-2] + "/" + name.split("%2F")[-1]  # n1/k00x
    seqs[(key, r["stream"])].append((b.get("action"), int(b.get("etag", "0").split(".")[0] or 0), r["s"]))

forms = collections.Counter()
bad = []
for (key, stream), s in sorted(seqs.items()):
    writer = "писатель" if key.startswith("n1") == (stream == "N1") else "сосед"
    acts = [a for a, _, _ in s]
    # Ожидание по Н-Р7: писатель ADDED X; CHANGED X, CHANGED Y (Y>X); REMOVED Y. Сосед: ADDED X; CHANGED Y; REMOVED Y.
    et = [e for _, e, _ in s]
    if writer == "писатель":
        ok = acts == ["ADDED", "CHANGED", "CHANGED", "REMOVED"] and et[0] == et[1] < et[2] == et[3]
    else:
        ok = acts == ["ADDED", "CHANGED", "REMOVED"] and et[0] < et[1] == et[2]
    form = " ".join(acts) + ("; ревизии как в Н-Р7" if ok else f"; ревизии {et}")
    forms[(key[:2], writer, form)] += 1
    if not ok:
        bad.append((key, stream, s))
print("\n== П-С-35: формы последовательностей по ключу (узел записи, роль подписки, форма — ключей)")
for (w, role, form), n in sorted(forms.items()):
    print(f"  {w} {role:8} {form} — {n}")
print(f"ключей с отклонением: {len(bad)}")
for key, stream, s in bad[:10]:
    print(f"  {key} {stream}: {s}")
# Задержка второго CHANGED писателя от первого.
gaps = sorted(round((s[2][2] - s[1][2]) * 1000) for (k, st), s in seqs.items()
              if (k.startswith("n1") == (st == "N1")) and len(s) == 4)
if gaps:
    print(f"писатель: второй CHANGED после первого, мс: min={gaps[0]} median={gaps[len(gaps)//2]} max={gaps[-1]}")

# --- П-С-36: продления по тегам ---
renew = collections.defaultdict(list)
for r in events:
    if r["stream"] != "N1":
        continue
    b = r.get("body") or {}
    if b.get("@type", "").endswith(".RenewCachedEvent"):
        renew[b["tag"]].append(r["s"])
cnt = collections.Counter(len(v) for v in renew.values())
print(f"\n== П-С-36: тегов с продлением на N1 {len(renew)}, продлений на тег {dict(sorted(cnt.items()))}")
for n in sorted(cnt):
    if n in (1, 6, 8):
        tags = sorted(t for t, v in renew.items() if len(v) == n)
        print(f"  {n} продлений ({len(tags)} тегов), примеры: {tags[:4]}")
        for t in tags[:2]:
            ts = renew[t]
            print(f"    {t}: время от открытия {[round(x - opened['N1'], 1) for x in ts]}")
# Группы тегов по первому продлению: теги одной волны — один поставщик.
first = collections.defaultdict(list)
for t, v in renew.items():
    first[round(v[0] - opened["N1"])].append(t)
print("волны по первому продлению (с от открытия: тегов, интервалы между продлениями первого тега, с):")
for s0 in sorted(first):
    ts = renew[first[s0][0]]
    gaps = [round(b - a, 1) for a, b in zip(ts, ts[1:])]
    prefix = collections.Counter(t.split("/")[1] if t.count("/") else t for t in first[s0])
    print(f"  {s0:4d}: {len(first[s0]):4d} тегов, {gaps}; узлы тегов {dict(prefix)}")
