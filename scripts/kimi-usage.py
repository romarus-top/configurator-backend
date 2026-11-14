#!/usr/bin/env python3
"""Расход Kimi Code по раундам сессий, запущенных через scripts/kimi-run.sh.

    python3 scripts/kimi-usage.py [slug-или-маска ...]   # например p01-b1 'p01-*fix'

Читает ~/.kimi-code/sessions/wd_*/session_*/ (state.json и agents/main/wire.jsonl)
и берёт только сессии в worktree <репозиторий>.kimi-<slug>. Ничего не пишет.

Столбцы:
  раунд    — один запуск kimi-run.sh; ход, начатый уведомлением <notification>,
             входит в раунд, который он продолжает;
  вход-0   — inputOther первого запроса раунда: при продолжении сессии показывает,
             сколько истории ушло без кэша;
  кэш-0    — inputCacheRead первого запроса раунда;
  без кэша, из кэша, выход — суммы по всем запросам раунда;
  контекст — наибольший вход одного запроса;
  итог     — completed, либо причина обрыва (лимит квоты, cancelled по таймауту).

Квоту Kimi считает по своим весам, их здесь нет: это токены, а не доля квоты.
"""
import fnmatch
import glob
import json
import os
import sys

REPO = os.path.basename(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
PREFIX = REPO + ".kimi-"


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


def main():
    filters = sys.argv[1:]
    rows = []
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
            rows.append((r["time"], slug, n, len(q), q[0].get("inputOther", 0),
                         q[0].get("inputCacheRead", 0), g("inputOther"), g("inputCacheRead"),
                         g("output"), max(x.get("inputOther", 0) + x.get("inputCacheRead", 0) for x in q),
                         r["end"]))
    rows.sort()
    head = ("slug", "раунд", "запросов", "вход-0", "кэш-0", "без кэша", "из кэша", "выход", "контекст", "итог")
    print("\t".join(head))
    tot = [0, 0, 0, 0]
    for r in rows:
        print("\t".join(str(x) for x in r[1:]))
        tot[0] += r[3]; tot[1] += r[6]; tot[2] += r[7]; tot[3] += r[8]
    share = tot[2] * 100 // (tot[1] + tot[2]) if tot[1] + tot[2] else 0
    print(f"ИТОГО: раундов {len(rows)}, запросов {tot[0]}, без кэша {tot[1]}, "
          f"из кэша {tot[2]} ({share}% входа), выход {tot[3]}")


if __name__ == "__main__":
    main()
