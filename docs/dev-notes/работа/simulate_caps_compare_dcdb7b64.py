#!/usr/bin/env python3
"""Т3 плана пин-dcdb7b64: смены статуса в базах simulate_caps 5f6ebe4c → dcdb7b64 и строки
«эталон PASS, бакенд FAIL» в отчётах П0.

Базы — ключи baseline манифеста (уже на dcdb7b64), прежняя база — тот же файл с суффиксом 5f6ebe4c.
Строки сравниваются по имени до « — », как в pin_dcdb7b64_p0_triage.py. Для «эталон PASS, бакенд
FAIL» берётся отчёт прототипа из REPORTS (имена — полные, как в run.py) и проверяется known_fail
манифеста.

Запуск из корня репозитория: python3 docs/dev-notes/работа/simulate_caps_compare_dcdb7b64.py
"""
import sys
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "tests" / "acceptance"))
from run import parse_report, _matches_name  # noqa: E402

REPORTS = {
    "4": "4-20261216T113345Z.txt",
    "3.3": "3.3-20261216T114732Z.txt",
    "3.1": "3.1-20261216T120058Z.txt",
}


def base_names(path):
    by = {}
    for name, status in parse_report((ROOT / path).read_text(encoding="utf-8")).items():
        by.setdefault(name.split(" — ")[0], set()).add(status)
    return {k: "+".join(sorted(v)) for k, v in by.items()}


def main():
    manifest = yaml.safe_load((ROOT / "tests/acceptance/manifest.yaml").read_text(encoding="utf-8"))
    seen = set()
    for item in manifest["prototypes"]:
        new = item.get("baseline")
        if not new or new in seen:
            continue
        seen.add(new)
        old = new.replace(".dcdb7b64.", ".5f6ebe4c.")
        a, b = base_names(old), base_names(new)
        moves = [(n, a.get(n), b.get(n)) for n in sorted(set(a) | set(b)) if a.get(n) != b.get(n)]
        shown = [m for m in moves if not (m[1] is None and m[2] == "SKIP") and not (m[1] == "SKIP" and m[2] is None)]
        print(f"== {Path(new).name} (прототип {item['id']}): смен {len(moves)}, из них не «нет↔SKIP» {len(shown)}")
        for n, x, y in shown:
            print(f"   {x} -> {y}: {n}")
    print()
    for pid, rep in REPORTS.items():
        item = next(i for i in manifest["prototypes"] if str(i["id"]) == pid)
        base = parse_report((ROOT / item["baseline"]).read_text(encoding="utf-8"))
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
