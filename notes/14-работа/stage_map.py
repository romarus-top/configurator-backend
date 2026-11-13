#!/usr/bin/env python3
"""Наборы tests/api-*.js → операции → этап документа 11 (раздел 9.3).

Берёт contract-inventory.json (inventory_contract.py) и tests-registry-demo.json (count_tests.mjs).
Этап набора — по таблице 9.3 документа 11 (notes/11-единый-openapi-сначала-бакенд.md:332-339); наборы,
которых там нет, получают «—». Операция относится к самому раннему этапу, чей набор её вызывает.
Печатает таблицу Markdown и операции, которые не вызывает ни один набор этапов 0–4.

Запуск из корня репозитория: python3 notes/14-работа/stage_map.py
"""
import json
from pathlib import Path

HERE = Path(__file__).resolve().parent
# Документ 11, раздел 9.3: этап → наборы (с пометкой части из таблицы)
STAGES = {
    "api-read": ("0", "целиком"),
    "api-pages": ("0", "целиком"),
    "api-units": ("0 / 1", "чтение — 0, запись — 1"),
    "api-hardware": ("1", "целиком"),
    "api-bulk": ("1", "целиком"),
    "api-devices": ("1", "целиком"),
    "api-storage": ("1", "целиком"),
    "api-journal": ("1б / 4", "без поиска и journalAudit — 1б; аудит — 4"),
    "api-view": ("2", "только live"),
    "api-export": ("2", "целиком"),
    "api-archive": ("2 / 4", "без Hold — 2; Hold — 4"),
    "api-edge": ("2", "только настройки"),
    "api-rules": ("3", "целиком"),
    "api-automation": ("3", "только настройка"),
    "api-access": ("3", "целиком"),
    "api-cluster": ("3", "целиком"),
    "api-domains": ("3", "целиком"),
}
ORDER = ["0", "0 / 1", "1", "1б / 4", "2", "2 / 4", "3"]


def main():
    inv = json.loads((HERE / "contract-inventory.json").read_text(encoding="utf-8"))
    reg = json.loads((HERE / "tests-registry-demo.json").read_text(encoding="utf-8"))
    product = {o["id"] for o in inv["operations"] if not o["test"]}
    test_ops = {o["id"] for o in inv["operations"] if o["test"]}
    rows = []
    first = {}
    for name, s in sorted(inv["suites"].items(), key=lambda kv: (ORDER.index(STAGES[kv[0]][0]) if kv[0] in STAGES else 99, kv[0])):
        stage, part = STAGES.get(name, ("—", "нет в таблице 9.3"))
        ops = [o for o in s["operations"] if o in product]
        tst = [o for o in s["operations"] if o in test_ops]
        for o in ops:
            if stage != "—" and o not in first:
                first[o] = stage
        rows.append((name, reg["byFile"][name]["tests"], stage, part, ops, tst))
    print("| Набор | Тестов | Этап док. 11 | Часть | Продуктовых операций | Служебные | Операции |")
    print("|---|---:|---|---|---:|---|---|")
    for name, n, stage, part, ops, tst in rows:
        print(f"| `{name}` | {n} | {stage} | {part} | {len(ops)} | {', '.join(tst) or '—'} | {', '.join(ops)} |")
    staged = set(first)
    print()
    print(f"Продуктовых операций: {len(product)}; вызывают наборы этапов 0–4: {len(staged)}")
    rest = sorted(product - staged)
    print(f"Не вызывает ни один набор этапов 0–4 ({len(rest)}): {', '.join(rest)}")
    by_stage = {}
    for o, st in first.items():
        by_stage.setdefault(st, []).append(o)
    for st in ORDER:
        print(f"Впервые на этапе {st}: {len(by_stage.get(st, []))}")
    (HERE / "stage-map.json").write_text(json.dumps({"firstStage": first, "notStaged": rest, "rows": [dict(zip(["suite", "tests", "stage", "part", "operations", "testSupport"], r)) for r in rows]}, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
