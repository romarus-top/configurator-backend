#!/usr/bin/env python3
"""Сверка карты операций документа 10 (notes/10-работа/operation-map.json) с текущим контрактом consolem.

Отвечает на вопрос: покрывает ли уже существующий аналог mapping.tsv «операция → RPC NGP» все операции
нынешнего api/openapi.json. Только чтение, только stdlib.

  python3 notes/14-работа/compare_operation_map10.py
"""
import json
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent.parent
CONSOLEM = (ROOT / "../consolem/api/openapi.json").resolve()
MAP10 = ROOT / "notes/10-работа/operation-map.json"
METHODS = {"get", "post", "put", "patch", "delete"}

spec = json.loads(CONSOLEM.read_text())
current = {op["operationId"]: f"{m.upper()} {p}"
           for p, item in spec["paths"].items() for m, op in item.items() if m in METHODS}
m10 = json.loads(MAP10.read_text())
rows = m10["operations"]
ids10 = {r.get("operationId") for r in rows}
print("keys of operation-map.json:", list(m10))
print("counts in operation-map.json:", m10.get("counts"))
print("rows in map10:", len(rows), "current operations:", len(current))
print("row fields:", sorted(rows[0]))
missing = sorted(set(current) - ids10)
extra = sorted(ids10 - set(current))
print("in current contract, absent in map10:", len(missing), [f"{i} ({current[i]})" for i in missing])
print("in map10, absent in current contract:", len(extra), extra)
