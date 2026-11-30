#!/usr/bin/env python3
"""Разбор журнала пробы -z1 волны 0 этапа 1.3б: события по шагам записи.

Для каждого шага (edit_start) печатает события выбранных типов, пришедшие в потоки Z1 (Node1) и Z2 (Node2)
до следующего шага: тип, action, имя пакета, etag. Тип 80 — SharedConfigChangedEvent, 45 — членство,
44 — ConfigChangedEvent, 52 — ArchiveChangedEvent.

    python3 docs/dev-notes/работа/stand_p13b_events.py .run/z1/z1-<время>.jsonl [фильтр-метки]
"""
import json
import sys
from collections import Counter

TYPES = {"ET_SharedConfigChangedEvent", "ET_GroupMembershipChangedEvent", "ET_ConfigChangedEvent", "ET_ArchiveChangedEvent"}


def short(it):
    b = it.get("body", {})
    t = it["type"].replace("ET_", "").replace("Event", "")
    name = b.get("name") or ",".join(it.get("subjects", []))
    act = b.get("action") or b.get("change_type") or b.get("changed_type") or ""
    extra = b.get("etag", "")
    return f"{t} {act} {name} {extra}".strip()


def main():
    path = sys.argv[1]
    flt = sys.argv[2] if len(sys.argv) > 2 else ""
    steps = []  # (метка, {поток: [события]})
    cur = ("до первого шага", {"Z1": [], "Z2": []})
    for line in open(path, encoding="utf-8"):
        r = json.loads(line)
        if r.get("kind") == "edit_start":
            steps.append(cur)
            cur = (f"шаг {r['step']} [{r['node']}] {r['label']}", {"Z1": [], "Z2": []})
        elif r.get("kind") == "phase":
            steps.append(cur)
            cur = (f"фаза {r['phase']}", {"Z1": [], "Z2": []})
        elif r.get("kind") == "packet" and r.get("stream") in ("Z1", "Z2"):
            for it in r.get("items", []):
                if it["type"] in TYPES:
                    cur[1][r["stream"]].append(short(it))
    steps.append(cur)
    total = Counter()
    for label, ev in steps:
        if flt and flt not in label:
            continue
        if not ev["Z1"] and not ev["Z2"]:
            continue
        print(f"== {label}")
        for s in ("Z1", "Z2"):
            print(f"  {s}: {len(ev[s])}")
            for e in ev[s]:
                print(f"    {e}")
                total[(s, e.split()[0])] += 1
    print("== итого по типам")
    for (s, t), n in sorted(total.items()):
        print(f"  {s} {t}: {n}")


if __name__ == "__main__":
    main()
