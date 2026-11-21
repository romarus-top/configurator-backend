#!/usr/bin/env python3
"""Расход токенов по сессиям Claude Code проекта; связь с docs/history и файлом передачи.

Читает ~/.claude/projects/<проект>/*.jsonl (только чтение). Ничего не пишет в notes/.
    python3 docs/dev-notes/работа/handoff_usage.py [--json]
"""
import json, re, sys, glob, os
from pathlib import Path
from datetime import datetime

ROOT = Path(__file__).resolve().parents[3]
PD = Path.home() / ".claude/projects" / re.sub(r"[^A-Za-z0-9]", "-", str(ROOT))
HIST = {}
for p in sorted((ROOT / "docs/history").glob("*.md")):
    m = re.search(r"session: ([0-9a-f-]{36})", p.read_text(errors="ignore"))
    if m: HIST[m.group(1)] = p.name
START_RE = re.compile(r"передача\.md")
WRITE_TOOLS = {"Edit", "Write", "NotebookEdit"}

def text_of(msg):
    c = msg.get("content")
    if isinstance(c, str): return c
    return "".join(b.get("text", "") for b in c if isinstance(b, dict) and b.get("type") == "text")

def is_write(n, inp_):
    if n in WRITE_TOOLS: return True
    return n == "Bash" and bool(re.search(r"git commit|\btee |cat >|sed -i", str(inp_.get("command", ""))))

def analyze(path):
    calls = {}           # message.id -> (order, usage, tools)
    order = 0
    users = []           # (ts, text)
    first_ts = last_ts = None
    compactions = 0
    for line in open(path):
        try: o = json.loads(line)
        except Exception: continue
        ts = o.get("timestamp")
        if ts:
            first_ts = first_ts or ts; last_ts = ts
        t = o.get("type")
        if t == "assistant" and not o.get("isSidechain"):
            m = o["message"]; mid = m.get("id") or o.get("uuid")
            tools = [(b["name"], b.get("input", {})) for b in m.get("content", []) if isinstance(b, dict) and b.get("type") == "tool_use"]
            prev = calls.get(mid)
            if prev is None:
                order += 1; calls[mid] = [order, m.get("usage") or {}, tools, ts, m.get("model")]
            else:
                prev[1] = m.get("usage") or prev[1]; prev[2] += tools
        elif t == "user" and not o.get("isSidechain"):
            m = o["message"]; c = m.get("content")
            if o.get("isMeta") or o.get("isCompactSummary"):
                if o.get("isCompactSummary"): compactions += 1
                continue
            if isinstance(c, list) and any(isinstance(b, dict) and b.get("type") == "tool_result" for b in c): continue
            tx = text_of(m).strip()
            if tx and not tx.startswith("<"): users.append((ts, tx))
        elif t == "system" and o.get("subtype") == "compact_boundary":
            compactions += 1
    seq = sorted(calls.values(), key=lambda x: x[0])
    r = dict(calls=len(seq), users=len(users), compactions=compactions, first=first_ts, last=last_ts)
    inp = sum(u.get("input_tokens", 0) for _, u, *_ in seq)
    cr = sum(u.get("cache_read_input_tokens", 0) for _, u, *_ in seq)
    cw = sum(u.get("cache_creation_input_tokens", 0) for _, u, *_ in seq)
    out = sum(u.get("output_tokens", 0) for _, u, *_ in seq)
    r.update(inp=inp, cr=cr, cw=cw, out=out)
    ctx = [u.get("input_tokens", 0) + u.get("cache_read_input_tokens", 0) + u.get("cache_creation_input_tokens", 0) for _, u, *_ in seq]
    r["ctx0"] = ctx[0] if ctx else 0
    r["ctxmax"] = max(ctx) if ctx else 0
    # относительная стоимость в единицах цены входа: вход 1, чтение кэша 0.1, запись кэша (1ч) 2, вывод 5
    r["cost"] = inp + 0.1 * cr + 2 * cw + 5 * out
    r["model"] = seq[0][4] if seq else None
    # старт по фразе передачи?
    r["handoff_start"] = bool(users and START_RE.search(users[0][1]) and "Прочитай" in users[0][1])
    r["first_prompt"] = users[0][1][:120].replace("\n", " ") if users else ""
    # вызовы до первой правки и чтение до неё
    reads = []; n_before = 0; ctx_at_first_write = None
    for i, (_, u, tools, ts, _m) in enumerate(seq):
        if any(is_write(n, inp_) for n, inp_ in tools):
            n_before = i + 1; ctx_at_first_write = ctx[i]; break
        for n, inp_ in tools:
            if n in ("Read", "Grep", "Glob") or n == "Bash": reads.append((n, inp_.get("file_path") or inp_.get("pattern") or inp_.get("command", "")[:60]))
    r["calls_before_write"] = n_before
    r["ctx_first_write"] = ctx_at_first_write
    r["explore_calls"] = len(reads)
    r["reads_handoff"] = sum(1 for n, p in reads if "передача.md" in str(p))
    # первые 10 вызовов: сколько токенов контекста набрано
    r["ctx_call10"] = ctx[9] if len(ctx) > 9 else None
    return r

def main():
    rows = []
    for f in glob.glob(str(PD / "*.jsonl")):
        sid = Path(f).stem
        try: r = analyze(f)
        except Exception as e:
            print("ERR", sid, e, file=sys.stderr); continue
        if not r["calls"]: continue
        r["sid"] = sid; r["hist"] = HIST.get(sid, "")
        rows.append(r)
    rows.sort(key=lambda r: r["first"] or "")
    if "--json" in sys.argv:
        print(json.dumps(rows, ensure_ascii=False, indent=1)); return
    print(f"{'старт(UTC)':16} {'sid':8} {'вызовов':>7} {'польз':>5} {'ctx0':>6} {'ctx@1пр':>7} {'до_пр':>5} {'ctxmax':>7} {'cmp':>3} {'вход+кэшW':>9} {'кэшR':>9} {'вывод':>7} {'стоим':>8} ho  hist/первая реплика")
    for r in rows:
        print(f"{(r['first'] or '')[5:16]:16} {r['sid'][:8]} {r['calls']:7d} {r['users']:5d} {r['ctx0']//1000:5d}k {(r['ctx_first_write'] or 0)//1000:6d}k {r['calls_before_write']:5d} {r['ctxmax']//1000:6d}k {r['compactions']:3d} {(r['inp']+r['cw'])//1000:8d}k {r['cr']//1000:8d}k {r['out']//1000:6d}k {r['cost']/1e6:7.2f}M {'Y' if r['handoff_start'] else '-'}  {r['hist'][:55] or r['first_prompt'][:70]}")

main()
