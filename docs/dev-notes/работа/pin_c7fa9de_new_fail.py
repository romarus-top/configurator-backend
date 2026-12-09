#!/usr/bin/env python3
"""Т2 доводки 0.11.1: отчёт бакенда против баз simulate_caps пина c7fa9de и прежних баз.

Для каждого прототипа манифеста берёт новую базу (ключ baseline) и прежнюю (тот же файл без
.c7fa9de, с суффиксом .599fce7 или без него) и печатает три списка, объединённые по тестам:
  А. новая база PASS, бакенд FAIL — храповик (run.py:evaluate, «хуже эталона»); отмечено, закрывает
     ли строку known_fail прототипа (тогда приёмка её пропускает);
  Б. бакенд FAIL, новая база FAIL или SKIP, а в прежней базе теста нет — новые тесты, которые падают
     и у эталона;
  В. прежняя база PASS, новая — не PASS: эталон сам перестал проходить.
Сопоставление названий — run._matches_name, как у храповика.

Запуск из корня репозитория:
  python3 docs/dev-notes/работа/pin_c7fa9de_new_fail.py <отчёт>
"""
import sys
from collections import defaultdict
from pathlib import Path

sys.path.insert(0, "tests/acceptance")
import run  # noqa: E402


def old_path(new):
    name = new.name.replace(".c7fa9de.out.txt", ".out.txt")
    for candidate in (new.with_name(name.replace(".out.txt", ".599fce7.out.txt")), new.with_name(name)):
        if candidate.exists():
            return candidate
    raise SystemExit(f"нет прежней базы для {new}")


def find(report, name):
    for other, status in report.items():
        if run._matches_name(other, name) or run._matches_name(name, other):
            return status
    return None


def main():
    report = run.parse_report(Path(sys.argv[1]).read_text(encoding="utf-8"))
    manifest_path = run.ACCEPTANCE_DIR / "manifest.yaml"
    manifest = run._load_manifest(manifest_path)
    lists = {key: defaultdict(list) for key in "АБВ"}
    for item in manifest["prototypes"]:
        proto = str(item["id"])
        new = run._baseline_path(manifest, item, manifest_path)
        if ".c7fa9de." not in new.name:
            raise SystemExit(f"{proto}: база {new.name} не пересъёмка c7fa9de")
        base = run.parse_report(new.read_text(encoding="utf-8"))
        old = run.parse_report(old_path(new).read_text(encoding="utf-8"))
        known = [run._test_name(v) for v in item.get("known_fail", [])]
        for name, status in report.items():
            if status != "FAIL":
                continue
            ref = run._baseline_status(base, name)
            covered = any(run._matches_name(name, k) for k in known)
            if ref == "PASS":
                lists["А"][(name, covered)].append(proto)
            elif find(old, name) is None:
                lists["Б"][(name, ref)].append(proto)
        for name, status in old.items():
            if status == "PASS" and find(base, name) != "PASS":
                lists["В"][(name, find(base, name))].append(proto)

    titles = {
        "А": "новая база PASS, бакенд FAIL (храповик)",
        "Б": "новый тест: бакенд FAIL, база FAIL/SKIP, в прежней базы нет",
        "В": "прежняя база PASS, новая — не PASS",
    }
    for key in "АБВ":
        rows = lists[key]
        print(f"\n== {key}. {titles[key]}: тестов {len(rows)}")
        for (name, extra), protos in sorted(rows.items()):
            note = {True: "known_fail", False: "РЕГРЕССИЯ"}.get(extra, extra or "нет") if key == "А" else (extra or "нет")
            print(f"  [{note}] {name}  <- {', '.join(protos)}")


if __name__ == "__main__":
    main()
