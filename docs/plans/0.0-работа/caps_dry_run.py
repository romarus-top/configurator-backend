#!/usr/bin/env python3
"""Сухой прогон отбора тестов consolem для набора capabilities прототипа.

Читает реестр тестов notes/14-работа/tests-registry-one-domain.json (needs каждого теста) и
../consolem/api/openapi.json. Повторяет правило пропуска tests/harness.js:201-228 для clock=real:
- clock -> SKIP; operationId вне capabilities -> SKIP; feature: вне features -> SKIP;
- kind:/type:/implements:/cap:/under:/class:/action: -> SKIP, если listKinds не объявлен (KINDS = null).
Это приближение: тесты, которые идут, сами решают через ApiTest.can(), что вызвать.
Печатает: сколько тестов идёт и сколько пропускается по файлам; сколько продуктовых операций
не описывают ответ 404 (тогда 404 NO_ROUTE на них ломает сверку схем, contract.js:185-186).

Запуск из корня: python3 docs/plans/0.0-работа/caps_dry_run.py [операция ...]
По умолчанию capabilities прототипа 0.0: getMe getReference stream.
"""
import json, os, sys
from collections import Counter

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))))
REG = os.path.join(ROOT, "notes/14-работа/tests-registry-one-domain.json")
SPEC = os.path.join(ROOT, "../consolem/api/openapi.json")

caps = set(sys.argv[1:] or ["getMe", "getReference", "stream"])
features = set()
kinds_known = "listKinds" in caps

reg = json.load(open(REG, encoding="utf-8"))
spec = json.load(open(SPEC, encoding="utf-8"))

def lacking(needs):
    out = []
    for n in needs:
        if n == "clock":
            out.append(n)
        elif n.startswith("feature:"):
            if n[8:] not in features:
                out.append(n)
        elif n.split(":")[0] in ("kind", "type", "implements", "cap", "under", "class", "action"):
            if not kinds_known:
                out.append(n)
        elif n not in caps:
            out.append(n)
    return out

run, skip = Counter(), Counter()
running_names = []
for t in reg["tests"]:
    if lacking(t["needs"]):
        skip[t["file"]] += 1
    else:
        run[t["file"]] += 1
        running_names.append((t["file"], t["name"]))

print(f"capabilities: {sorted(caps)}; features: {sorted(features)}; listKinds: {kinds_known}")
print(f"тестов всего {reg['total']}; идут {sum(run.values())}; SKIP {sum(skip.values())}")
for f in reg["byFile"]:
    print(f"  {f}: идут {run[f]}, SKIP {skip[f]}")

ops = []
for path, item in spec["paths"].items():
    for m, o in item.items():
        if m in ("get", "post", "put", "patch", "delete"):
            ops.append((o["operationId"], "test-support" in (o.get("tags") or []), o.get("responses", {})))
prod = [o for o in ops if not o[1]]
no404 = [o[0] for o in prod if "404" not in o[2] and "default" not in o[2]]
print(f"продуктовых операций {len(prod)}, служебных {len(ops) - len(prod)}")
print(f"продуктовых без ответа 404 и default: {len(no404)}: {', '.join(sorted(no404))}")
undeclared = [o[0] for o in prod if o[0] not in caps]
print(f"необъявленных продуктовых (их проверяет сквозная проверка NO_ROUTE, harness.js:322-331): {len(undeclared)}")
if "--names" in os.environ.get("DRY_FLAGS", ""):
    for f, n in running_names:
        print(f"RUN {f} | {n}")
