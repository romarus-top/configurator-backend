#!/usr/bin/env python3
"""Разбор волны К1 (docs/plans/С-проверки-на-стенде.md): SharedKV на стенде с хранилищем Consul.

Журналы снимает проба (ЗАПИСЬ: ключи configurator/probe/k1/…, проба их удаляет):
    go run ./tests/stand/probe -kv-k1 table  > .run/k1/table.txt      # П11-1, П11-7
    go run ./tests/stand/probe -kv-k1 series -kv-k1-n 200 -kv-k1-kb 1  # Д11-2
    go run ./tests/stand/probe -kv-k1 repl -kv-k1-n 30                 # П-С-15, П12-3
Скрипт печатает таблицу исходов Commit и ответы STRIPPED из .run/k1/table.txt, перцентили времени
записи из .run/k1/series.jsonl и задержки «Commit → Consul → свой узел → другой узел» из
.run/k1/repl.jsonl.

Два экземпляра бакенда (П12-13, П-С-16) — docs/dev-notes/работа/stand_k1_two.sh: журналы
.run/k1/two-A.log, two-B.log, two-load.jsonl. EConflict журнала делятся по фазам нагрузки по времени.

    python3 docs/dev-notes/работа/stand_k1_kv.py [каталог журналов, по умолчанию .run/k1]
"""
import collections
import json
import os
import re
import sys

DIR = sys.argv[1] if len(sys.argv) > 1 else ".run/k1"


def load(name):
    return [json.loads(line) for line in open(os.path.join(DIR, name), encoding="utf-8")]


def q(values, p):
    v = sorted(values)
    return v[min(len(v) - 1, int(p * len(v)))]


def stats(values):
    if not values:
        return "нет данных"
    return f"p50={q(values, .5):.1f} p95={q(values, .95):.1f} max={max(values):.1f} мс (n={len(values)})"


def table():
    print("== П11-1, П11-7: исходы Commit и STRIPPED (вывод -kv-k1 table, без строк входа)")
    for line in open(os.path.join(DIR, "table.txt"), encoding="utf-8"):
        line = line.rstrip()
        if line.startswith(("  claim", "error_code=AUTH", "== вход")):
            continue
        print(line)
    noop = [r for r in load("table.jsonl") if r.get("step") == "noop"][0]
    print(f"no-op: ревизия {noop['rev_before']} → {noop['rev_after']}, ModifyIndex {noop['idx_before']} → "
          f"{noop['idx_after']}, updated={noop['updated']}")


def series():
    print("\n== Д11-2: время записи под серией (series.jsonl)")
    rs = load("series.jsonl")
    s = [r for r in rs if r.get("kind") == "series"]
    ok = [r for r in s if r.get("code") == "EOK"]
    print(f"перезаписей одного ключа (1 КиБ): {len(s)}, EConflict {len(s) - len(ok)}, эхо ревизии запроса в updated "
          f"{sum(r['echo'] for r in ok)} из {len(ok)}")
    for i in range(0, len(ok), 50):
        b = ok[i:i + 50]
        print(f"  записи {i}–{i + len(b) - 1}: Commit {stats([r['commit_ms'] for r in b])}; "
              f"до настоящей ревизии {stats([r['settle_ms'] for r in b if r['echo']])}")
    for r in rs:
        if r.get("kind") == "batch":
            print(f"  партия {r['b']}: Commit 50 новых ключей {r['commit_ms']} мс; затем ключей пробы {r['keys']}, "
                  f"STRIPPED всех {r['list_ms']} мс, FULL всех {r['full_ms']} мс; ключей в Consul {r['consul_keys']}")
    after = [r for r in rs if r.get("kind") == "series_after"][0]["commit_ms"]
    print(f"  перезапись при 200 соседях: Commit {stats(after)}")


def repl():
    print("\n== П-С-15, П12-3: Commit на узле → Consul → свой узел → другой узел (repl.jsonl)")
    rs = [r for r in load("repl.jsonl") if r.get("kind") == "repl"]
    bad = [r for r in rs if r.get("code") != "EOK"]
    for w in ("Node1", "Node2"):
        for mode, title in (("paced", "пауза 1 с"), ("burst", "подряд")):
            g = [r for r in rs if r["w"] == w and r["mode"] == mode and r.get("code") == "EOK"]
            if not g:
                continue
            miss = [r for r in g if r["reader_ms"] < 0 or r["writer_ms"] < 0]
            echo = sum(1 for r in g if r["writer_first"] != r["consul_rev"])
            echo_upd = sum(1 for r in g if r["updated"] != r["consul_rev"])
            print(f"{w} → {g[0]['r']}, {title}, записей {len(g)}:")
            print(f"  Commit {stats([r['commit_ms'] for r in g])}")
            print(f"  Consul сменил ModifyIndex {stats([r['consul_ms'] for r in g if r['consul_ms'] >= 0])}")
            print(f"  свой узел вернул ревизию Consul {stats([r['writer_ms'] for r in g if r['writer_ms'] >= 0])}")
            print(f"  другой узел вернул ревизию Consul {stats([r['reader_ms'] for r in g if r['reader_ms'] >= 0])}")
            print(f"  первое чтение своего узла сразу после Commit — не ревизия Consul: {echo} из {len(g)}; "
                  f"updated не равен ревизии Consul: {echo_upd} из {len(g)}; не догнал за 30 с: {len(miss)}")
    print(f"EConflict и ошибки: {len(bad)}")
    for r in bad:
        print(f"  {r}")


def two():
    print("\n== П12-13, П-С-16: два экземпляра (A — Node1, root; B — Node2, root2), two-load.jsonl и журналы")
    load_recs = load("two-load.jsonl")
    begins = [(r["wall"], r["phase"]) for r in load_recs if r.get("op") == "begin"]
    names = {}
    for r in load_recs:
        if r.get("phase") == "start":
            names = {u: n for n, u in r["cameras"]}

    def phase_of(wall):
        cur = "начало"
        for w, ph in begins:
            if wall >= w:
                cur = ph
        return cur

    patches = [r for r in load_recs if r.get("op") == "patch"]
    ok = collections.Counter()
    for ph in ("cas1", "cas2"):
        for who in ("A", "B"):
            g = [r for r in patches if r["phase"] == ph and r["who"] == who]
            codes = collections.Counter(r["code"] for r in g)
            ok[(ph, who)] = codes.get(200, 0)
            print(f"{ph} {who}: PATCH {len(g)}, коды {dict(sorted(codes.items()))}, "
                  f"время 200 {stats([r['ms'] for r in g if r['code'] == 200])}")
    conf = collections.Counter()
    lost = []
    reset_lines = []
    for who in ("A", "B"):
        for line in open(os.path.join(DIR, f"two-{who}.log"), encoding="utf-8"):
            m = re.match(r"\d{4}/\d\d/\d\d (\d\d:\d\d:\d\d) ", line)
            if not m:
                continue
            ph = phase_of(m.group(1) + ".999")
            if "SharedKV: EConflict" in line:
                kind = "history" if "history@" in line else "test/stand" if "test/stand" in line else "units@ (индекс)"
                conf[(ph, who, kind)] += 1
            elif "итог записи камеры не записан" in line:
                uid = re.search(r"uid=(\S+)", line).group(1)
                lost.append(f"{m.group(1)} {who} {names.get(uid, uid)}")
            elif "сброс стенда:" in line:
                reset_lines.append(f"{who} " + line.strip()[11:])
    for ph in ("cas1", "cas2"):
        for who in ("A", "B"):
            h = conf[(ph, who, "history")]
            print(f"{ph} {who}: EConflict Commit с history {h}; доля конфликтных попыток "
                  f"{h}/{h + ok[(ph, who)]} = {h / max(1, h + ok[(ph, who)]):.1%}")
    print("FinishSingle проиграл CAS трижды (502, затем 409 BUSY):", lost or "нет")
    busy = [r for r in patches if r["code"] in (409, 412, 502)]
    if busy:
        first = {}
        for r in busy:
            first.setdefault((r["who"], r["uid"]), []).append(r)
        for (who, uid), rs in first.items():
            codes = collections.Counter(r["code"] for r in rs)
            print(f"  {who} {names.get(uid, uid)}: с t={rs[0]['t']:.1f} по t={rs[-1]['t']:.1f} с — {dict(codes)}")
    print("Прочие EConflict:", {f"{ph} {who} {kind}": n for (ph, who, kind), n in sorted(conf.items()) if kind != "history"})
    resets = [r for r in load_recs if r.get("op") == "reset"]
    for ph in ("reset-seq", "reset-pair"):
        g = [r for r in resets if r["phase"] == ph]
        print(f"{ph}: сбросов {len(g)}, коды {dict(collections.Counter(r['code'] for r in g))}, "
              f"время {[round(r['ms'] / 1000, 1) for r in g]} с")
    print("Журнал сброса:")
    for line in reset_lines:
        print("  " + line)


table()
series()
repl()
two()
