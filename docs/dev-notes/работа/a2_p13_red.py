#!/usr/bin/env python3
"""A2 (план 1.3): разбор красного прогона make accept PROTOTYPE=1.3.

Новые строки 1.3 — PASS в эталоне S2 (simulate_caps.p13-s2) и не PASS в эталоне 1.2.
Для каждой печатает статус в отчёте и признак known_fail в манифесте 1.2.
Отдельно — строки, которые PASS в эталоне 1.2 и не PASS в отчёте (регресс правки видов).
Запуск: python3 docs/dev-notes/работа/a2_p13_red.py [отчёт]  (по умолчанию — последний reports/1.3-*.txt)
"""
import sys
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "tests" / "acceptance"))
import run  # noqa: E402

W = ROOT / "docs" / "dev-notes" / "работа"


def load(path):
    return run.parse_report(Path(path).read_text(encoding="utf-8"))


def main():
    reports = sorted((ROOT / "tests" / "acceptance" / "reports").glob("1.3-*.txt"))
    report_path = Path(sys.argv[1]) if len(sys.argv) > 1 else reports[-1]
    report = load(report_path)
    s2 = load(W / "simulate_caps.p13-s2.out.txt")
    p12 = load(W / "simulate_caps.p12.no-pause.out.txt")
    manifest = yaml.safe_load((ROOT / "tests" / "acceptance" / "manifest.yaml").read_text(encoding="utf-8"))
    m12 = next(p for p in manifest["prototypes"] if p["id"] == "1.2")
    kf12 = [run._test_name(v) for v in m12.get("known_fail", [])]
    passed12 = [l for l in (ROOT / "tests/acceptance/passed-1.2.txt").read_text(encoding="utf-8").splitlines() if l]

    print(f"отчёт: {report_path.relative_to(ROOT)}")
    counts = {}
    for st in report.values():
        counts[st] = counts.get(st, 0) + 1
    print("строк в отчёте:", " ".join(f"{k}={v}" for k, v in sorted(counts.items())))

    new = [n for n, st in s2.items() if st == "PASS" and run._baseline_status(p12, n) != "PASS"]
    print(f"\nНовые PASS эталона S2 относительно 1.2: {len(new)}")
    by = {}
    for n in new:
        st = run.status_of(report, n) or "нет строки"
        kf = any(run._matches_name(n, k) for k in kf12)
        by.setdefault(st, []).append((n, kf))
    for st in sorted(by):
        print(f"\n== {st}: {len(by[st])}")
        for n, kf in by[st]:
            print(f"  {'[kf1.2] ' if kf else ''}{n}")

    reg = [n for n in passed12 if run.status_of(report, n) != "PASS"]
    print(f"\nПринятые в 1.2 (passed-1.2.txt) не PASS в отчёте: {len(reg)}")
    for n in reg:
        print(f"  {run.status_of(report, n)}  {n}")

    worse = [n for n, st in report.items() if st == "FAIL" and run._baseline_status(s2, n) == "PASS"]
    print(f"\nFAIL при PASS в эталоне S2 (нужен required или known_fail): {len(worse)}")
    total_new = len(new)
    print(f"\nИТОГ: новых строк {total_new}; " + "; ".join(f"{k} {len(v)}" for k, v in sorted(by.items()))
          + f"; регресс 1.2: {len(reg)}")


if __name__ == "__main__":
    main()
