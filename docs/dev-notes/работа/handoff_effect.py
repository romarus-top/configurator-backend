#!/usr/bin/env python3
"""Старт сессии по файлу передачи и цена /handoff: разбор по транскриптам (только чтение).

    python3 docs/dev-notes/работа/handoff_effect.py
Единицы «стоим» — токены входа по соотношению цен: вход 1, запись кэша (1 ч) 2, чтение кэша 0,1, вывод 5.
"""
import json, re, statistics as st
from pathlib import Path
import importlib.util, sys
spec = importlib.util.spec_from_file_location("hu", Path(__file__).with_name("handoff_usage.py"))
src = Path(__file__).with_name("handoff_usage.py").read_text().replace("\nmain()\n", "\n")
hu = {"__file__": str(Path(__file__).with_name("handoff_usage.py"))}; exec(compile(src, "hu", "exec"), hu)
PD, HIST = hu["PD"], hu["HIST"]

def cost(u): return u.get("input_tokens",0)+0.1*u.get("cache_read_input_tokens",0)+2*u.get("cache_creation_input_tokens",0)+5*u.get("output_tokens",0)
def ctxof(u): return u.get("input_tokens",0)+u.get("cache_read_input_tokens",0)+u.get("cache_creation_input_tokens",0)
def cat(n, i):
    s = str(i.get("file_path") or i.get("pattern") or i.get("command") or i.get("path") or i.get("skill") or "")
    if n in ("Agent","Task"): return "субагент"
    if n.startswith("mcp__ccd") or n in ("ToolSearch","Skill"): return "служебное (план, навыки)"
    code = re.search(r"internal/|tests/|cmd/|scripts/|Makefile|\.go\b|\.py\b|\.kimi/", s)
    nb = re.search(r"consolem|ngp\.axxon|server-vms", s)
    docs = re.search(r"docs/|CLAUDE\.md|memory|AGENTS|prompts/|notes/", s)
    if "передача.md" in s and not code: return "передача"
    if re.search(r"git (status|log|worktree|rev-parse|diff)|worktree list", s) and not (code or docs): return "git/состояние"
    if nb: return "соседние репо"
    if code: return "код/тесты"
    if re.search(r"docs/plans", s): return "план"
    if docs: return "заметки/ADR/правила"
    return "прочее"

def load(path):
    calls = {}; order = 0; hand_at = None; users = []
    for line in open(path):
        try: o = json.loads(line)
        except: continue
        if o.get("isSidechain"): continue
        t = o.get("type")
        if t == "assistant":
            m = o["message"]; mid = m.get("id") or o.get("uuid")
            tools = [(b["name"], b.get("input", {})) for b in m.get("content", []) if isinstance(b, dict) and b.get("type") == "tool_use"]
            if mid not in calls:
                order += 1; calls[mid] = [order, m.get("usage") or {}, tools, o.get("timestamp")]
            else:
                calls[mid][1] = m.get("usage") or calls[mid][1]; calls[mid][2] += tools
        elif t == "user" and not o.get("isMeta"):
            c = o["message"].get("content"); s = c if isinstance(c, str) else "".join(b.get("text","") for b in c if isinstance(b, dict) and b.get("type")=="text")
            if "command-name>/handoff" in s or "command-name>handoff" in s: hand_at = order
            elif s.strip() and not s.startswith("<"): users.append(s.strip())
    return sorted(calls.values(), key=lambda x: x[0]), hand_at, users

rows = []
for sid, hist in sorted(HIST.items(), key=lambda x: x[1]):
    f = PD / f"{sid}.jsonl"
    if not f.exists(): continue
    seq, hand_at, users = load(f)
    if hand_at and hand_at < 0.7 * len(seq): hand_at = None  # /handoff в середине сессии: выброс (сессия 015)
    if not seq: continue
    U = [x[1] for x in seq]; C = [ctxof(u) for u in U]; K = [cost(u) for u in U]
    fw = None
    for i, (_, _, tools, _t) in enumerate(seq):
        if any(hu["is_write"](n, i_) for n, i_ in tools): fw = i; break
    if fw is None: fw = 0
    boot_cost = sum(K[1:fw+1]) if fw else 0
    # дельта контекста по категориям на старте (результат вызова i виден в вызове i+1)
    cats = {}
    for i in range(0, fw):
        d = max(0, C[i+1] - C[i]) if i + 1 < len(C) else 0
        names = [cat(n, x) for n, x in seq[i][2]] or ["реплика/текст"]
        for nm in names: cats[nm] = cats.get(nm, 0) + d / len(names)
    hand_cost = sum(K[hand_at:]) if hand_at else 0
    hand_calls = len(seq) - hand_at if hand_at else 0
    hist_reads = sum(1 for _, _, tl, _t in seq for n, x in tl if n == "Read" and "docs/history" in str(x.get("file_path","")))
    from datetime import datetime as _dt
    rows.append(dict(hist=hist, sid=sid, n=len(seq), total=sum(K), ctx0=C[0], cfw=C[fw], fw=fw, boot=boot_cost,
                     cats=cats, hand=hand_cost, hand_calls=hand_calls, end=C[hand_at-1] if hand_at else C[-1],
                     avg=sum(C)/len(C), hist_reads=hist_reads, users=users, t0=seq[0][3], tfw=seq[fw][3], tend=seq[-1][3], thand=(seq[hand_at][3] if hand_at else None), ho=bool(hu["START_RE"].search(open(f).read(3000000)) )))

def M(x): return f"{x/1e6:.2f}"
print("== Старт и /handoff по сессиям (docs/history), единицы — млн «токенов входа»")
print(f"{'файл истории':58} {'выз':>4} {'всего':>6} {'ctx0':>5} {'ctx@пр':>6} {'до_пр':>5} {'старт':>6} {'%':>4} {'/handoff':>8} {'выз':>3} {'ctx конца':>9}")
for r in rows:
    print(f"{r['hist'][:58]:58} {r['n']:4d} {M(r['total']):>6} {r['ctx0']//1000:4d}k {r['cfw']//1000:5d}k {r['fw']:5d} {M(r['boot']):>6} {100*r['boot']/r['total']:3.0f}% {M(r['hand']):>8} {r['hand_calls']:3d} {r['end']//1000:8d}k")
ho = [r for r in rows if r["hist"] >= "002"]
print("\n== Сессии эпохи handoff (002+): n =", len(ho))
for k, nm in (("boot","старт, млн"),("hand","/handoff, млн"),("total","всего, млн")):
    v = [r[k] for r in ho]; print(f"{nm:16} сумма {sum(v)/1e6:6.2f}  медиана {st.median(v)/1e6:5.2f}  среднее {st.mean(v)/1e6:5.2f}")
print(f"доля старта в расходе: {100*sum(r['boot'] for r in ho)/sum(r['total'] for r in ho):.1f}%; /handoff: {100*sum(r['hand'] for r in ho)/sum(r['total'] for r in ho):.1f}%")
print("вызовов до первой правки: медиана", st.median(r['fw'] for r in ho), " прирост контекста на старте, тыс.: медиана", st.median((r['cfw']-r['ctx0'])/1000 for r in ho))
agg = {}
for r in ho:
    for k, v in r["cats"].items(): agg[k] = agg.get(k, 0) + v
tot = sum(agg.values())
print("\n== На что уходит прирост контекста на старте (сумма по сессиям, оценка по дельте контекста)")
for k, v in sorted(agg.items(), key=lambda x: -x[1]): print(f"  {k:26} {v/1000:7.0f}k  {100*v/tot:4.1f}%")
print("\n== Чтений docs/history в сессиях:", sum(r['hist_reads'] for r in rows))
# контрфактуал: продолжить в предыдущей сессии цепочки
print("\n== Контрфактуал: вместо новой сессии продолжить предыдущую (кэш тёплый — оценка снизу)")
print(f"{'файл':58} {'C_пред':>7} {'выз':>4} {'доп.чтение':>10} {'старт+handoff':>13} {'выигрыш':>8}")
sumg = 0; sumx = 0
for a, b in zip(rows, rows[1:]):
    if a["hist"] < "001" or b["hist"] < "002": continue
    extra = 0.1 * a["end"] * b["n"]
    own = b["boot"] + a["hand"]
    g = extra - own; sumg += g; sumx += extra
    print(f"{b['hist'][:58]:58} {a['end']//1000:6d}k {b['n']:4d} {M(extra):>10} {M(own):>13} {M(g):>8}")
print(f"итог: доп. чтение {sumx/1e6:.2f} млн против старт+handoff {(sumx-sumg)/1e6:.2f} млн; выигрыш {sumg/1e6:.2f} млн")

def mins(a, b):
    f = lambda x: _dt.fromisoformat(x.replace("Z","+00:00"))
    return (f(b) - f(a)).total_seconds() / 60
print("\n== Время (минуты, по меткам транскрипта)")
print(f"{'файл':58} {'до первой правки':>16} {'/handoff':>9}")
tb=[];th=[]
for r in ho:
    x = mins(r['t0'], r['tfw']); y = mins(r['thand'], r['tend']) if r['thand'] else None
    tb.append(x); y is not None and th.append(y)
    print(f"{r['hist'][:58]:58} {x:16.1f} {('%.1f'%y) if y is not None else '-':>9}")
print(f"медиана: до первой правки {st.median(tb):.1f} мин; /handoff {st.median(th):.1f} мин (n={len(th)})")
print("\n== Реплики пользователя после стартовой фразы (эпоха handoff)")
pat = re.compile(r"не так|ошиб|забыл|не учл|не учёл|почему ты|я же говорил|не читал|нет в передач|в передаче нет|пропущ|откуда ты|неверн", re.I)
tot = 0
for r in ho:
    us = r["users"][1:]; tot += len(us)
    hits = [u[:110].replace("\n"," ") for u in us if pat.search(u)]
    print(f"{r['hist'][:52]:52} реплик после старта: {len(us):2d}  с признаками поправки: {len(hits)}")
    for h in hits[:3]: print("     ·", h)
print("всего реплик после старта:", tot)

print("\n== Постоянная цена новой сессии и концентрация расхода")
fc = []
for r in ho:
    seq, _h, _u = load(PD / f"{r['sid']}.jsonl"); fc.append(cost(seq[0][1]))
print(f"первый вызов (системный префикс, CLAUDE.md, память): медиана {st.median(fc)/1e6:.3f} млн, сумма {sum(fc)/1e6:.2f} млн ({100*sum(fc)/sum(r['total'] for r in ho):.1f}% расхода)")
top = sorted(ho, key=lambda r: -r["boot"])[:7]
print(f"7 сессий с самым дорогим стартом: {sum(r['boot'] for r in top)/1e6:.2f} из {sum(r['boot'] for r in ho)/1e6:.2f} млн ({100*sum(r['boot'] for r in top)/sum(r['boot'] for r in ho):.0f}%)")
for r in top: print(f"   {r['hist'][:60]:60} до правки {r['fw']:2d} выз, старт {r['boot']/1e6:.2f} млн")
acc = [r for r in ho if r["hist"][:3] in ("016","017","018")]
print(f"3 длинных сессии 016–018: {sum(r['total'] for r in acc)/1e6:.2f} из {sum(r['total'] for r in ho)/1e6:.2f} млн ({100*sum(r['total'] for r in acc)/sum(r['total'] for r in ho):.0f}%), контекст в конце {[r['end']//1000 for r in acc]} тыс.")
docs_only = sum(r["cats"].get(k,0) for r in ho for k in ("передача","план","заметки/ADR/правила"))
print(f"прирост контекста от чтения документов на старте: {docs_only/len(ho)/1000:.1f} тыс. на сессию (из {sum(r['cfw']-r['ctx0'] for r in ho)/len(ho)/1000:.1f} тыс. всего)")
