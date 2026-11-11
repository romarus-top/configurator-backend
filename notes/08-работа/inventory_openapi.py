#!/usr/bin/env python3
import argparse
import hashlib
import json
import re
from collections import Counter
from pathlib import Path

METHODS = ("get", "put", "post", "delete", "options", "head", "patch", "trace")


def refs(value):
    found = []

    def walk(node, pointer=""):
        if isinstance(node, dict):
            for key, child in node.items():
                child_pointer = f"{pointer}/{key.replace('~', '~0').replace('/', '~1')}"
                if key == "$ref" and isinstance(child, str):
                    found.append({"ref": child, "pointer": child_pointer})
                walk(child, child_pointer)
        elif isinstance(node, list):
            for index, child in enumerate(node):
                walk(child, f"{pointer}/{index}")

    walk(value)
    return found


def schema_features(schema):
    features = Counter()
    nested_refs = []

    def walk(node, pointer=""):
        if isinstance(node, dict):
            for key in ("oneOf", "anyOf", "allOf", "nullable", "readOnly", "writeOnly", "enum", "default"):
                if key in node:
                    features[key] += 1
            for key in ("required", "properties", "items", "additionalProperties", "not", "if", "then", "else", "contains", "prefixItems"):
                if key in node:
                    features[key] += 1
            for key, child in node.items():
                child_pointer = f"{pointer}/{key.replace('~', '~0').replace('/', '~1')}"
                if key == "$ref" and isinstance(child, str):
                    nested_refs.append({"ref": child, "pointer": child_pointer})
                walk(child, child_pointer)
        elif isinstance(node, list):
            for index, child in enumerate(node):
                walk(child, f"{pointer}/{index}")

    walk(schema)
    return dict(sorted(features.items())), nested_refs


def line_index(text, operation_ids, schema_names):
    lines = text.splitlines()
    result = {"operations": {}, "schemas": {}}
    for operation_id in operation_ids:
        needle = f'"operationId": {json.dumps(operation_id, ensure_ascii=False)}'
        result["operations"][operation_id] = next((i for i, line in enumerate(lines, 1) if needle in line), None)
    schemas_start = next(i for i, line in enumerate(lines, 1) if re.match(r'^\s*"schemas":\s*\{', line))
    for name in schema_names:
        needle = f'      {json.dumps(name, ensure_ascii=False)}: {{'
        result["schemas"][name] = next((i for i, line in enumerate(lines, 1) if i > schemas_start and line.startswith(needle)), None)
    return result


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("openapi", type=Path)
    parser.add_argument("output_dir", type=Path)
    args = parser.parse_args()
    raw = args.openapi.read_bytes()
    text = raw.decode("utf-8")
    document = json.loads(text)
    schemas = document.get("components", {}).get("schemas", {})
    operations = []
    for path, path_item in document["paths"].items():
        for method, operation in path_item.items():
            if method not in METHODS:
                continue
            operation_id = operation["operationId"]
            operations.append({
                "operationId": operation_id,
                "method": method.upper(),
                "path": path,
                "tags": operation.get("tags", []),
                "testSupport": "test-support" in operation.get("tags", []),
                "summary": operation.get("summary"),
                "description": operation.get("description"),
                "parameters": operation.get("parameters", path_item.get("parameters", [])),
                "requestBody": operation.get("requestBody"),
                "responses": operation.get("responses", {}),
                "security": operation.get("security", document.get("security")),
                "schemaRefs": refs(operation),
                "raw": operation,
            })
    operation_ids = [item["operationId"] for item in operations]
    assert len(operation_ids) == len(set(operation_ids)), "operationId must be unique"
    lines = line_index(text, operation_ids, list(schemas))
    for item in operations:
        item["line"] = lines["operations"][item["operationId"]]

    schema_items = []
    for name, schema in schemas.items():
        features, nested_refs = schema_features(schema)
        schema_items.append({
            "name": name,
            "line": lines["schemas"][name],
            "features": features,
            "refs": nested_refs,
            "raw": schema,
        })

    by_name = {item["name"]: item for item in schema_items}
    for item in operations:
        direct = {ref["ref"].removeprefix("#/components/schemas/") for ref in item["schemaRefs"] if ref["ref"].startswith("#/components/schemas/")}
        closure = set()
        pending = list(direct)
        while pending:
            name = pending.pop()
            if name in closure or name not in by_name:
                continue
            closure.add(name)
            pending.extend(ref["ref"].removeprefix("#/components/schemas/") for ref in by_name[name]["refs"] if ref["ref"].startswith("#/components/schemas/"))
        item["schemaClosure"] = sorted(closure)

    product = [item for item in operations if not item["testSupport"]]
    test = [item for item in operations if item["testSupport"]]
    assert len(product) == 122, len(product)
    assert len(test) == 5, len(test)
    assert len(schemas) == 187, len(schemas)

    output = {
        "source": str(args.openapi),
        "sha256": hashlib.sha256(raw).hexdigest(),
        "openapi": document.get("openapi"),
        "counts": {
            "operations": len(operations),
            "productOperations": len(product),
            "testSupportOperations": len(test),
            "schemas": len(schemas),
            "byMethod": dict(sorted(Counter(item["method"] for item in operations).items())),
            "byTag": dict(sorted(Counter(tag for item in operations for tag in item["tags"]).items())),
        },
        "globalParameters": document.get("components", {}).get("parameters", {}),
        "globalResponses": document.get("components", {}).get("responses", {}),
        "globalRequestBodies": document.get("components", {}).get("requestBodies", {}),
        "globalHeaders": document.get("components", {}).get("headers", {}),
        "securitySchemes": document.get("components", {}).get("securitySchemes", {}),
        "operations": operations,
        "schemas": schema_items,
    }
    args.output_dir.mkdir(parents=True, exist_ok=True)
    (args.output_dir / "openapi-inventory.json").write_text(json.dumps(output, ensure_ascii=False, indent=2) + "\n")

    md = [
        "# Программный инвентарь OpenAPI",
        "",
        f"Источник: `{args.openapi}`. SHA-256: `{output['sha256']}`.",
        "",
        f"Найдено **{len(product)} продуктовых операций**, **{len(test)} операций test-support** и **{len(schemas)} схем**. Связи схем включают транзитивные `$ref`; признаки вложенных структур собраны рекурсивно.",
        "",
        "## Операции",
        "",
        "| operationId | Метод и путь | Строка | Теги | Схемы, включая вложенные |",
        "|---|---|---:|---|---:|",
    ]
    for item in operations:
        md.append(f"| `{item['operationId']}` | `{item['method']} {item['path']}` | {item['line']} | {', '.join(item['tags'])} | {len(item['schemaClosure'])} |")
    md.extend(["", "## Схемы", "", "| Схема | Строка | Прямые и вложенные refs | Признаки |", "|---|---:|---:|---|"])
    for item in schema_items:
        md.append(f"| `{item['name']}` | {item['line']} | {len(item['refs'])} | {', '.join(item['features']) or '—'} |")
    md.extend([
        "",
        "## Контроль полноты",
        "",
        "Скрипт завершается ошибкой, если состав отличается от 122 продуктовых операций, 5 операций test-support и 187 схем. Полный машинный реестр, тела операций, ответы, параметры, заголовки и исходные схемы находятся в `openapi-inventory.json`.",
        "",
    ])
    (args.output_dir / "openapi-inventory.md").write_text("\n".join(md))
    print(json.dumps(output["counts"], ensure_ascii=False, indent=2))
    print(f"sha256={output['sha256']}")
    print(f"missing_operation_lines={sum(value is None for value in lines['operations'].values())}")
    print(f"missing_schema_lines={sum(value is None for value in lines['schemas'].values())}")


if __name__ == "__main__":
    main()
