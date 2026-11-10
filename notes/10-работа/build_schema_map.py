#!/usr/bin/env python3
import json
from collections import Counter
from pathlib import Path
from project_data import KIND_LABELS
from schema_data import SCHEMAS

ROOT = Path(__file__).resolve().parent
inventory = json.loads((ROOT.parent / "08-работа" / "openapi-inventory.json").read_text())
by_name = {item["name"]: item for item in inventory["schemas"]}
ids = [item["name"] for item in SCHEMAS]
assert len(ids) == 187, len(ids)
assert len(set(ids)) == 187, "duplicate schema"
assert set(ids) == set(by_name), (set(by_name) - set(ids), set(ids) - set(by_name))


def field_summary(schema):
    required = set(schema.get("required", []))
    result = []
    for name, value in schema.get("properties", {}).items():
        flags = []
        if name in required:
            flags.append("required")
        for key in ("readOnly", "writeOnly", "nullable"):
            if value.get(key):
                flags.append(key)
        if "default" in value:
            flags.append(f"default={json.dumps(value['default'], ensure_ascii=False)}")
        if "enum" in value:
            flags.append("enum=" + "/".join(json.dumps(v, ensure_ascii=False) for v in value["enum"]))
        result.append(f"/{name}" + (" (" + ", ".join(flags) + ")" if flags else ""))
    for key in ("oneOf", "anyOf", "allOf"):
        if key in schema:
            result.append(f"{key}: {len(schema[key])} вариант(ов)")
    if "items" in schema:
        result.append("items: вложенная схема")
    return "; ".join(result) or "скалярное значение"


for item in SCHEMAS:
    source = by_name[item["name"]]
    item["line"] = source["line"]
    item["fields"] = field_summary(source["raw"])
    item["refs"] = sorted({ref["ref"] for ref in source["refs"]})

counts = Counter(item["kind"] for item in SCHEMAS)
output = {"counts": dict(sorted(counts.items())), "schemas": SCHEMAS}
(ROOT / "schema-map.json").write_text(json.dumps(output, ensure_ascii=False, indent=2) + "\n")
md = [
    "# Полевое сопоставление схем нового OpenAPI → NativeBL",
    "",
    "Все 187 схем имеют источник и правило преобразования. Поля указаны JSON Pointer от корня схемы. Признаки required/readOnly/writeOnly/nullable/default/enum взяты из программного инвентаря. Общие правила: отсутствие поля не совпадает с null; writeOnly не возвращается; readOnly не записывается; неизвестные значения не заменяются постоянными заглушками.",
    "",
    "| Схема | Источник NativeBL | Преобразование, включая вложенные структуры | Способ | Поля и признаки | Доказательства |",
    "|---|---|---|---|---|---|",
]
for item in SCHEMAS:
    evidence = "<br>".join(f"`{value}`" for value in item["evidence"])
    md.append("| `{name}` | {source} | {conversion} | {kind} | {fields} | {evidence} |".format(
        name=item["name"],
        source=item["source"].replace("|", "\\|"),
        conversion=item["conversion"].replace("|", "\\|"),
        kind=KIND_LABELS[item["kind"]],
        fields=item["fields"].replace("|", "\\|"),
        evidence=evidence,
    ))
(ROOT / "schema-map.md").write_text("\n".join(md) + "\n")
print(json.dumps(output["counts"], ensure_ascii=False, indent=2))
