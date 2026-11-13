#!/usr/bin/env python3
"""Реестр контракта consolem на HEAD и сравнение с ревизией документа 11.

Что делает:
  1. Считает операции (продуктовые и test-support), схемы, версию, SHA-256 api/openapi.json на HEAD.
  2. Берёт api/openapi.json на базовой ревизии (по умолчанию 6e9dd58) через `git show` и сравнивает:
     добавленные, удалённые и изменённые операции и схемы.
  3. Считает тесты в tests/api-*.js (вызовы test(...) верхнего уровня) и операции, которые набор
     вызывает по адресам (методы env.ok/env.call/raw/stream/pages/list/etag с литеральным путём).
Пишет contract-inventory.json и печатает сводку. Только stdlib, соседний репозиторий только читает.

Запуск из корня репозитория:
  python3 notes/14-работа/inventory_contract.py [../consolem] [6e9dd58]
"""
import hashlib
import json
import re
import subprocess
import sys
from collections import Counter
from pathlib import Path

METHODS = ("get", "put", "post", "delete", "patch")
HERE = Path(__file__).resolve().parent


def git(repo, *args):
    return subprocess.run(["git", "-C", str(repo), *args], capture_output=True, check=True).stdout


def ops_of(doc):
    out = {}
    for path, item in doc["paths"].items():
        for m, op in item.items():
            if m in METHODS:
                out[op["operationId"]] = {
                    "method": m.upper(),
                    "path": path,
                    "tags": op.get("tags", []),
                    "test": "test-support" in op.get("tags", []),
                    "x": sorted(k for k in op if k.startswith("x-")),
                    "raw": op,
                }
    return out


def counts(doc, ops):
    schemas = doc.get("components", {}).get("schemas", {})
    return {
        "version": doc.get("info", {}).get("version"),
        "openapi": doc.get("openapi"),
        "operations": len(ops),
        "productOperations": sum(not o["test"] for o in ops.values()),
        "testSupportOperations": sum(o["test"] for o in ops.values()),
        "schemas": len(schemas),
        "paths": len(doc["paths"]),
        "byMethod": dict(sorted(Counter(o["method"] for o in ops.values()).items())),
    }


def line_of(lines, needle, start=0):
    return next((i + 1 for i, l in enumerate(lines) if i >= start and needle in l), None)


def path_to_regex(template):
    return re.compile("^" + re.sub(r"\\\{\w+\\\}", r"[^/?]+", re.escape(template)) + r"(\?.*)?$")


# Вызовы с методом и литеральным путём: env.ok("GET", `/units/${id}`), env.call("POST", "/operations", …), raw(...)
CALL = re.compile(r"""\b(?:ok|call|raw)\(\s*["'](GET|POST|PUT|PATCH|DELETE)["']\s*,\s*([`"'])(/[^`"']*)\2""")
# Без метода: env.stream (POST), env.pages/list/etag (GET)
CALL_GET = re.compile(r"""\b(?:pages|list|etag)\(\s*([`"'])(/[^`"']*)\1""")
CALL_STREAM = re.compile(r"""\bstream\(\s*([`"'])(/[^`"']*)\1""")
TEST = re.compile(r"""^\s*test\(\s*[`"']""", re.M)


# Путь через помощника: `${U(id)}/live` (U = uid → /units/uid) и q("/tree/paths", {...})
CALL_U = re.compile(r"""\b(?:ok|call|raw)\(\s*["'](GET|POST|PUT|PATCH|DELETE)["']\s*,\s*`\$\{U\([^)]*\)\}(/[^`]*)?`""")
CALL_Q = re.compile(r"""\b(?:ok|call|raw)\(\s*["'](GET|POST|PUT|PATCH|DELETE)["']\s*,\s*q\(\s*["'](/[^"']*)["']""")
# Перечни строками в массиве для общего правила страницы: ["/access/users"], ...
LIST_LIT = re.compile(r"""\[\s*["'](/(?:access|units|tree|journal|operations|rules|archive-watches|archive-scans|exports|stream-accounts|domains)[^"']*)["']\s*[,\]]""")


def suite_ops(text, ops):
    calls = [(m, p) for m, _, p in CALL.findall(text)]
    calls += [(m, "/units/X" + (p or "")) for m, p in CALL_U.findall(text)]
    calls += [(m, p) for m, p in CALL_Q.findall(text)]
    calls += [("GET", p) for p in LIST_LIT.findall(text)]
    calls += [("GET", p) for _, p in CALL_GET.findall(text)]
    calls += [("POST", p) for _, p in CALL_STREAM.findall(text)]
    found = set()
    # Шаблонные вставки ${...} считаем одним сегментом пути
    table = [(oid, o["method"], path_to_regex(o["path"]), o["path"].count("{")) for oid, o in ops.items()]
    for method, p in calls:
        p = re.sub(r"\$\{[^}]*\}", "X", p)
        p = p.split("?")[0]
        # Самый конкретный шаблон: меньше параметров — точнее
        best = sorted((n, oid) for oid, m, rx, n in table if m == method and rx.match(p))
        if best:
            found.add(best[0][1])
    return sorted(found)


def needs_of(text):
    return sorted(set(re.findall(r"""needs:\s*\[([^\]]*)\]""", text) and
                      sum((re.findall(r"""["']([^"']+)["']""", n) for n in re.findall(r"""needs:\s*\[([^\]]*)\]""", text)), [])))


def main():
    repo = Path(sys.argv[1] if len(sys.argv) > 1 else "../consolem").resolve()
    base_rev = sys.argv[2] if len(sys.argv) > 2 else "6e9dd58"
    head_raw = (repo / "api/openapi.json").read_bytes()
    head = json.loads(head_raw)
    base_raw = git(repo, "show", f"{base_rev}:api/openapi.json")
    base = json.loads(base_raw)
    h_ops, b_ops = ops_of(head), ops_of(base)
    h_sch = head["components"]["schemas"]
    b_sch = base["components"]["schemas"]
    lines = head_raw.decode("utf-8").splitlines()

    added_ops = sorted(set(h_ops) - set(b_ops))
    removed_ops = sorted(set(b_ops) - set(h_ops))
    changed_ops = sorted(k for k in set(h_ops) & set(b_ops) if h_ops[k]["raw"] != b_ops[k]["raw"])
    added_sch = sorted(set(h_sch) - set(b_sch))
    removed_sch = sorted(set(b_sch) - set(h_sch))
    changed_sch = sorted(k for k in set(h_sch) & set(b_sch) if h_sch[k] != b_sch[k])

    def schema_line(name):
        start = line_of(lines, '"schemas": {')
        return line_of(lines, f'      "{name}": {{', start or 0)

    suites = {}
    for f in sorted((repo / "tests").glob("api-*.js")):
        text = f.read_text(encoding="utf-8")
        suites[f.stem] = {
            "file": f"tests/{f.name}",
            "tests": len(TEST.findall(text)),
            "operations": suite_ops(text, h_ops),
            "needs": needs_of(text),
        }
    covered = set().union(*(set(s["operations"]) for s in suites.values()))
    product = {k for k, o in h_ops.items() if not o["test"]}

    out = {
        "repo": str(repo),
        "head": git(repo, "rev-parse", "--short", "HEAD").decode().strip(),
        "base": base_rev,
        "sha256Head": hashlib.sha256(head_raw).hexdigest(),
        "sha256Base": hashlib.sha256(base_raw).hexdigest(),
        "countsHead": counts(head, h_ops),
        "countsBase": counts(base, b_ops),
        "diff": {
            "addedOperations": [{"id": k, "method": h_ops[k]["method"], "path": h_ops[k]["path"], "line": line_of(lines, f'"operationId": "{k}"')} for k in added_ops],
            "removedOperations": removed_ops,
            "changedOperations": [{"id": k, "method": h_ops[k]["method"], "path": h_ops[k]["path"], "line": line_of(lines, f'"operationId": "{k}"')} for k in changed_ops],
            "addedSchemas": [{"name": k, "line": schema_line(k)} for k in added_sch],
            "removedSchemas": removed_sch,
            "changedSchemas": [{"name": k, "line": schema_line(k)} for k in changed_sch],
        },
        "testSupport": [{"id": k, "method": o["method"], "path": o["path"], "line": line_of(lines, f'"operationId": "{k}"')} for k, o in h_ops.items() if o["test"]],
        "operations": [{"id": k, "method": o["method"], "path": o["path"], "tags": o["tags"], "test": o["test"], "line": line_of(lines, f'"operationId": "{k}"')} for k, o in h_ops.items()],
        "suites": suites,
        "productOpsNotFoundInSuites": sorted(product - covered),
    }
    (HERE / "contract-inventory.json").write_text(json.dumps(out, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")

    print(f"consolem HEAD {out['head']}, база {base_rev}")
    print(f"sha256 HEAD {out['sha256Head']}")
    print(f"sha256 база {out['sha256Base']}")
    for label, c in (("HEAD", out["countsHead"]), ("база", out["countsBase"])):
        print(f"{label}: версия {c['version']}, продуктовых {c['productOperations']}, служебных {c['testSupportOperations']}, схем {c['schemas']}, путей {c['paths']}, по методам {c['byMethod']}")
    d = out["diff"]
    print(f"операции: +{len(d['addedOperations'])} -{len(d['removedOperations'])} изменено {len(d['changedOperations'])}")
    for o in d["addedOperations"]:
        print(f"  + {o['id']} {o['method']} {o['path']} (строка {o['line']})")
    for o in d["changedOperations"]:
        print(f"  ~ {o['id']} {o['method']} {o['path']} (строка {o['line']})")
    print(f"схемы: +{len(d['addedSchemas'])} -{len(d['removedSchemas'])} изменено {len(d['changedSchemas'])}")
    for s in d["addedSchemas"]:
        print(f"  + {s['name']} (строка {s['line']})")
    for s in d["changedSchemas"]:
        print(f"  ~ {s['name']} (строка {s['line']})")
    print("служебные:", ", ".join(f"{t['id']} {t['method']} {t['path']}" for t in out["testSupport"]))
    print("наборы tests/api-*.js:")
    total = 0
    for name, s in suites.items():
        total += s["tests"]
        print(f"  {name}: вызовов test( в тексте {s['tests']}, операций по адресам {len(s['operations'])}")
    print(f"  вызовов test( в тексте {total} (точное число тестов — count_tests.mjs), наборов {len(suites)}")
    print(f"продуктовые операции, не найденные статически в наборах: {len(out['productOpsNotFoundInSuites'])}: {', '.join(out['productOpsNotFoundInSuites'])}")


if __name__ == "__main__":
    main()
