#!/usr/bin/env python3
"""A7 (план 2.1): 70 строк контракт-2.1 — категория плана (раздел 4), статус в эталоне 2.1,
в последнем отчёте 1.3б и в списках манифеста 1.3б.

Запуск из корня репозитория: python3 docs/dev-notes/работа/a7_p21_rows.py [отчёт ...]
Без аргументов берёт последний отчёт 1.3б из tests/acceptance/reports. Ничего не пишет.
"""
import importlib.util
import sys
from collections import Counter
from pathlib import Path

import yaml

W = Path("docs/dev-notes/работа")
spec = importlib.util.spec_from_file_location("inv", W / "contract_p21_inventory.py")
inv = importlib.util.module_from_spec(spec)
spec.loader.exec_module(inv)

# Номера контракт-2.1 — порядок таблиц разделов 1.2–1.8 (контракт-2.1:26-125); тома 1.3–1.6 без номера.
NUMBERED = [
    ("api-storage.js", 400), ("api-storage.js", 430), ("api-storage.js", 502),
] + [("api-archive.js", n) for n in (51, 66, 93, 109, 121, 128, 138, 289, 301, 317, 334, 359, 429, 445, 460, 475, 503, 583, 602, 621, 395, 410)] + [
    ("api-edge.js", n) for n in (41, 73, 105, 124, 349, 368, 383, 444, 463, 311)
] + [("api-export.js", 57), ("api-export.js", 205)] + [("api-view.js", n) for n in (64, 83, 125, 139)] + [
    ("api-domains.js", 775), ("api-domains.js", 798)
] + [("api-export.js", n) for n in (32, 49, 71, 100, 139, 164, 188, 235, 247, 259, 272, 299, 312, 322)] + [
    ("api-access.js", 513), ("api-cluster.js", 74)
] + [("api-devices.js", n) for n in (1435, 1475, 1488, 1505, 1857)]
NUMBER = {key: i + 1 for i, key in enumerate(NUMBERED)}
VOLUMES = [("api-archive.js", 179), ("api-archive.js", 220), ("api-archive.js", 238),
           ("api-storage.js", 371), ("api-storage.js", 454), ("api-storage.js", 486)]

# План 2.1, раздел 4.1 (docs/plans/2.1-архивы-и-выгрузки.md:153-167) и 4.2 (:177-192).
REQUIRED_NOW = {8, 9, 18, 45}
AFTER_PROBE = {11, 12, 13, 15, 19, 26, 27, 28, 29, 31, 32, 33, 34, 36, 37, 38, 40, 41,
               44, 46, 47, 48, 49, 50, 51, 52, 53, 56, 57, 60, 61, 62, 64, 1, 2}
PARTIAL = {29: "предел скорости", 60: "переименование пресета без связи (В-99)", 62: "COM-порт сервера"}
EXCLUDED = {
    4: "В-90", 7: "В-90", 10: "В-90", 3: "В-91", 14: "В-91", 16: "В-91", 35: "В-91", 58: "В-91",
    63: "В-91", 21: "В-92", 24: "В-92", 25: "В-92", 59: "В-92", 39: "В-94", 42: "В-95", 43: "В-95",
    54: "В-96", 55: "В-96", 5: "В-100", 6: "В-100", 30: "В-101", 17: "В-102", 20: "В-102",
    22: "В-102", 23: "В-102",
}


def category(key):
    if key in VOLUMES:
        return "после П-С-51…55"
    n = NUMBER[key]
    if n in EXCLUDED:
        return "исключена " + EXCLUDED[n]
    if n in REQUIRED_NOW:
        return "обязательна сразу"
    if n in (1, 2):
        return "после П-С-51…55"
    if n in PARTIAL:
        return "known_fail: " + PARTIAL[n]
    if n in AFTER_PROBE:
        return "после пробы S1"
    return "НЕ РАЗЛОЖЕНА"


def manifest_lists(prototype):
    m = yaml.safe_load(open("tests/acceptance/manifest.yaml", encoding="utf-8"))
    p = next(x for x in m["prototypes"] if x["id"] == prototype)
    out = {}
    for field in ("required", "known_fail", "allowed_skip", "stand_known_fail"):
        for value in p.get(field, []):
            out.setdefault(value["test"] if isinstance(value, dict) else value, []).append(field)
    return out


def main():
    reports = [Path(a) for a in sys.argv[1:]] or [
        sorted(Path("tests/acceptance/reports").glob("1.3б-*.txt"))[-1]]
    all_tests = inv.tests()
    by_key = {(t["file"], t["line"]): t for t in all_tests}
    base = inv.report_map(W / "simulate_caps.p21-caps.599fce7.out.txt", all_tests)
    runs = [(r.name, inv.report_map(r, all_tests)) for r in reports]
    lists = manifest_lists("1.3б")
    rows = NUMBERED + VOLUMES
    print(f"ROWS {len(rows)} numbered={len(NUMBERED)} volumes={len(VOLUMES)} reports={[n for n, _ in runs]}")
    counts = Counter()
    for key in rows:
        t = by_key[key]
        cat = category(key)
        counts[cat.split(":")[0].split(" В-")[0]] += 1
        st_base = base.get(key, {}).get("status", "—")
        st_runs = " ".join(r.get(key, {}).get("status", "—") for _, r in runs)
        in13 = ",".join(f for name, fields in lists.items() if inv.report_map and t["title"].startswith(name[:60]) for f in fields)
        print(f"{NUMBER.get(key, '—'):>3} {key[0]}:{key[1]:<5} | {cat:<32} | эталон {st_base:<4} | 1.3б {st_runs:<4} | {in13 or '-'} | {t['title'][:70]}")
    print("COUNTS " + str(dict(counts)))


if __name__ == "__main__":
    main()
