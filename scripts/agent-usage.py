#!/usr/bin/env python3
"""Расход исполнителей по раундам сессий: Kimi (scripts/kimi-run.sh) и Codex (scripts/codex-run.sh).

    python3 scripts/agent-usage.py [slug-или-маска ...]   # например p01-b1 'p01-*fix'

Kimi: читает ~/.kimi-code/sessions/wd_*/session_*/ (state.json и agents/main/wire.jsonl)
и берёт только сессии в worktree <репозиторий>.kimi-<slug>.
Codex: читает логи .agent-runs/codex/<slug>.jsonl, <slug>.r2.jsonl … — один файл на раунд;
usage берётся из событий turn.completed (input_tokens включает cached_input_tokens).
Codex не отдаёт расход по отдельным запросам: «запросов» у него — число ходов,
«контекст» — наибольший вход одного хода. Ничего не пишет.

Столбцы:
  раунд    — один запуск скрипта исполнителя; ход, начатый уведомлением <notification>,
             входит в раунд, который он продолжает;
  вход-0   — inputOther первого запроса раунда: при продолжении сессии показывает,
             сколько истории ушло без кэша;
  кэш-0    — inputCacheRead первого запроса раунда;
  без кэша, из кэша, выход — суммы по всем запросам раунда;
  контекст — наибольший вход одного запроса;
  итог     — completed, либо причина обрыва (лимит квоты, cancelled по таймауту).

Квоту исполнители считают по своим весам, их здесь нет: это токены, а не доля квоты.
"""
import fnmatch
import re
import glob
import json
import os
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
REPO = os.path.basename(ROOT)
PREFIX = REPO + ".kimi-"
CODEX_RUNS = os.path.join(ROOT, ".agent-runs", "codex")
CODEX_LOG = re.compile(r"^(?P<slug>[a-z0-9][a-z0-9-]*?)(?:\.r(?P<n>\d+))?\.jsonl$")


def is_notification(e):
    """Ход, начатый уведомлением Kimi (например, о фоновом процессе), а не brief.

    Kimi завершает текущий ход, когда приходит уведомление, и продолжает ту же
    работу в новом ходе с текстом <notification …>. Это тот же раунд kimi-run.sh.
    """
    for part in e.get("input") or []:
        if isinstance(part, dict) and part.get("type") == "text":
            return part.get("text", "").lstrip().startswith("<notification")
    return False


def rounds(wire):
    """Раунды сессии: список словарей с запросами и итогом."""
    out, cur = [], None
    with open(wire, encoding="utf-8") as f:
        for line in f:
            try:
                e = json.loads(line)
            except ValueError:
                continue  # после таймаута последняя строка бывает оборвана
            t = e.get("type")
            if t == "turn.prompt":
                if cur is not None and is_notification(e):
                    continue  # продолжение того же раунда, см. is_notification
                cur = {"time": e.get("time", 0), "req": [], "end": "оборван без записи"}
                out.append(cur)
            elif cur is None:
                continue
            elif t == "usage.record" and e.get("usageScope", "turn") == "turn":
                cur["req"].append(e.get("usage") or {})
            elif t == "turn.ended":
                r = e.get("reason", "?")
                msg = (e.get("error") or {}).get("message", "")
                if "usage limit" in msg:
                    r += ": лимит квоты"
                elif msg:
                    r += ": " + msg[:60]
                cur["end"] = r
    return out


def seconds(t):
    """Время события в секундах: Kimi пишет его то в секундах, то в миллисекундах."""
    t = float(t or 0)
    return t / 1000 if t > 1e12 else t


def codex_rows(filters):
    """Строки таблицы по логам Codex: один файл — один раунд."""
    rows = []
    for path in glob.glob(os.path.join(CODEX_RUNS, "*.jsonl")):
        m = CODEX_LOG.match(os.path.basename(path))
        if not m:
            continue
        slug, n = m.group("slug"), int(m.group("n") or 1)
        if filters and not any(fnmatch.fnmatchcase(slug, x) for x in filters):
            continue
        turns, end = [], "оборван без записи"
        with open(path, encoding="utf-8") as f:
            for line in f:
                try:
                    e = json.loads(line)
                except ValueError:
                    continue
                if not isinstance(e, dict):
                    continue
                if e.get("type") == "turn.completed":
                    turns.append(e.get("usage") or {})
                    end = "completed"
                elif e.get("type") in ("turn.failed", "error") and end != "completed":
                    msg = (e.get("error") or {}).get("message") or e.get("message") or ""
                    end = (e["type"] + ": " + msg[:60]).rstrip(": ")
        if not turns:
            rows.append((os.path.getmtime(path), "codex", slug, n, 0, 0, 0, 0, 0, 0, 0, end))
            continue
        cached = [u.get("cached_input_tokens", 0) for u in turns]
        fresh = [u.get("input_tokens", 0) - c for u, c in zip(turns, cached)]
        rows.append((os.path.getmtime(path), "codex", slug, n, len(turns), fresh[0], cached[0],
                     sum(fresh), sum(cached), sum(u.get("output_tokens", 0) for u in turns),
                     max(u.get("input_tokens", 0) for u in turns), end))
    return rows


def main():
    filters = sys.argv[1:]
    rows = codex_rows(filters)
    pattern = os.path.expanduser("~/.kimi-code/sessions/wd_*/session_*/state.json")
    for st in glob.glob(pattern):
        try:
            with open(st, encoding="utf-8") as f:
                cwd = json.load(f).get("cwd", "")
        except (OSError, ValueError):
            continue
        base = os.path.basename(cwd)
        if not base.startswith(PREFIX):
            continue
        slug = base[len(PREFIX):]
        if filters and not any(fnmatch.fnmatchcase(slug, x) for x in filters):
            continue
        wire = os.path.join(os.path.dirname(st), "agents", "main", "wire.jsonl")
        if not os.path.exists(wire):
            continue
        for n, r in enumerate(rounds(wire), 1):
            q = r["req"]
            if not q:
                continue
            g = lambda k: sum(x.get(k, 0) for x in q)
            rows.append((seconds(r["time"]), "kimi", slug, n, len(q), q[0].get("inputOther", 0),
                         q[0].get("inputCacheRead", 0), g("inputOther"), g("inputCacheRead"),
                         g("output"), max(x.get("inputOther", 0) + x.get("inputCacheRead", 0) for x in q),
                         r["end"]))
    rows.sort()
    head = ("исполнитель", "slug", "раунд", "запросов", "вход-0", "кэш-0", "без кэша", "из кэша", "выход", "контекст", "итог")
    print("\t".join(head))
    tot = [0, 0, 0, 0]
    for r in rows:
        print("\t".join(str(x) for x in r[1:]))
        tot[0] += r[4]; tot[1] += r[7]; tot[2] += r[8]; tot[3] += r[9]
    share = tot[2] * 100 // (tot[1] + tot[2]) if tot[1] + tot[2] else 0
    print(f"ИТОГО: раундов {len(rows)}, запросов {tot[0]}, без кэша {tot[1]}, "
          f"из кэша {tot[2]} ({share}% входа), выход {tot[3]}")


if __name__ == "__main__":
    main()
