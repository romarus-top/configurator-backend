#!/usr/bin/env python3
"""Инвентарь обязательных строк этапа С; только читает manifest, ratchet и consolem."""
from pathlib import Path
import json
import re

ROOT = Path(__file__).resolve().parents[3]
C = ROOT.parent / "consolem"
manifest = (ROOT / "tests/acceptance/manifest.yaml").read_text(encoding="utf-8")
passed = (ROOT / "tests/acceptance/passed-1.3.txt").read_text(encoding="utf-8").splitlines()

# В манифесте required наследуются от accepted-fake; храповик 1.3 содержит итоговый набор.
required = []
for line in manifest.splitlines():
    m = re.match(r'\s+- "(.*)"$', line)
    if m:
        required.append(m.group(1))
required_set = set(required)
print(f"храповик 1.3: {len(passed)} строк; прямо перечислены в required: {sum(n in required_set for n in passed)}; остальные приняты через passed-* ранее: {sum(n not in required_set for n in passed)}")

sources = {}
for path in sorted((C / "tests").glob("*.js")):
    lines = path.read_text(encoding="utf-8").splitlines()
    starts = []
    for i, line in enumerate(lines):
        m = re.search(r'\btest\("((?:[^"\\]|\\.)*)"', line)
        if m:
            starts.append((i, json.loads('"' + m.group(1) + '"')))
    for n, (start, name) in enumerate(starts):
        end = starts[n + 1][0] if n + 1 < len(starts) else len(lines)
        sources.setdefault(name, []).append((path, start + 1, end, lines[start:end]))

special = {
    "Файлы тестов загрузились": (C / "tests/harness.js", 0),
    "Ответы соответствуют openapi.json": (C / "tests/harness.js", 0),
    "Неподдержанные операции отвечают 404 NO_ROUTE": (C / "tests/harness.js", 0),
    "Каждая объявленная операция покрыта тестами": (C / "tests/harness.js", 0),
}
for number, name in enumerate(passed, 1):
    found = sources.get(name, [])
    if not found:
        found = next((v for n, v in sources.items() if name.startswith(n + " — ")), [])
    if found:
        path, start, end, body = found[0]
        text = "\n".join(body)
        fx = sorted(set(re.findall(r"FX\.([A-Za-z][A-Za-z0-9_]*)", text)))
        test_ops = sorted(set(re.findall(r"(/test/[a-z-]+|fixturePatch|actAs|stand\.[A-Za-z]+)", text)))
        mutations = sorted(set(re.findall(r'env\.call\("(POST|PUT|PATCH|DELETE)"|\b(?:put|del|remove|create|move|probe|format)\(', text)))
        print(f"{number:02d}\t{path.relative_to(C)}:{start}-{end}\tFX={','.join(fx) or '-'}\tstand={','.join(test_ops) or '-'}\tmutation={','.join(mutations) or '-'}\t{name}")
    elif name in special:
        print(f"{number:02d}\ttests/harness.js\tFX=-\tstand=-\tmutation=-\t{name}")
    else:
        print(f"{number:02d}\tНЕ НАЙДЕНО\t{name}")
print(f"разрешено тел тестов: {len(sources)}; не найдено обязательных: {sum(n not in sources and n not in special and not any(n.startswith(k + ' — ') for k in sources) for n in passed)}")
