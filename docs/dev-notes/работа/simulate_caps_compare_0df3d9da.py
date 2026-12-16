#!/usr/bin/env python3
"""Т3 плана пин-0df3d9da: смены статуса в базах simulate_caps dcdb7b64 → 0df3d9da и строки
«эталон PASS, бакенд FAIL» в отчётах П0.

Прежние базы — ключи baseline манифеста (на dcdb7b64, манифест правит Т4), новая база — тот же файл
с суффиксом 0df3d9da.
Строки сравниваются по имени до « — », как в pin_0df3d9da_p0_triage.py. Для «эталон PASS, бакенд
FAIL» берётся отчёт прототипа из REPORTS (имена — полные, как в run.py) и проверяется known_fail
манифеста.

Запуск из корня репозитория: python3 docs/dev-notes/работа/simulate_caps_compare_0df3d9da.py
"""
import sys
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "tests" / "acceptance"))
from run import parse_report, _matches_name  # noqa: E402

REPORTS = {
    "4": "4-20261216T134004Z.txt",
    "3.3": "3.3-20261216T135344Z.txt",
    "3.1": "3.1-20261216T140707Z.txt",
}


def new_of(old):
    return old.replace(".dcdb7b64.", ".0df3d9da.")


def base_names(path):
    by = {}
    for name, status in parse_report((ROOT / path).read_text(encoding="utf-8")).items():
        by.setdefault(name.split(" — ")[0], set()).add(status)
    return {k: "+".join(sorted(v)) for k, v in by.items()}


def main():
    manifest = yaml.safe_load((ROOT / "tests/acceptance/manifest.yaml").read_text(encoding="utf-8"))
    seen = set()
    for item in manifest["prototypes"]:
        old = item.get("baseline")
        if not old or old in seen:
            continue
        seen.add(old)
        new = new_of(old)
        a, b = base_names(old), base_names(new)
        moves = [(n, a.get(n), b.get(n)) for n in sorted(set(a) | set(b)) if a.get(n) != b.get(n)]
        shown = [m for m in moves if not (m[1] is None and m[2] == "SKIP") and not (m[1] == "SKIP" and m[2] is None)]
        print(f"== {Path(new).name} (прототип {item['id']}): смен {len(moves)}, из них не «нет↔SKIP» {len(shown)}")
        for n, x, y in shown:
            print(f"   {x} -> {y}: {n}")
    print()
    for pid, rep in REPORTS.items():
        item = next(i for i in manifest["prototypes"] if str(i["id"]) == pid)
        base = parse_report((ROOT / new_of(item["baseline"])).read_text(encoding="utf-8"))
        known = [k["test"] if isinstance(k, dict) else k for k in item.get("known_fail", [])]
        got = parse_report((ROOT / "tests/acceptance/reports" / rep).read_text(encoding="utf-8"))
        bad = []
        for name, status in got.items():
            if status != "FAIL":
                continue
            ref = base.get(name)
            if ref is None:
                ref = next((s for n, s in base.items() if _matches_name(name, n)), None)
            if ref == "PASS":
                kf = any(_matches_name(name, k) for k in known)
                bad.append((kf, name))
        print(f"== {pid}: эталон PASS, бакенд FAIL — {len(bad)}, вне known_fail — {sum(not k for k, _ in bad)}")
        for kf, name in sorted(bad):
            print(f"   {'known_fail' if kf else 'ВНЕ known_fail'}: {name.split(' — ')[0]}")


if __name__ == "__main__":
    main()
