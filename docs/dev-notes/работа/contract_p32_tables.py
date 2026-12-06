#!/usr/bin/env python3
"""Строит markdown-таблицы по инвентарю 3.2, не изменяя исходные тесты."""
import contextlib
import importlib.util
import io
import json
import pathlib

ROOT = pathlib.Path(__file__).resolve().parents[3]
path = ROOT / "docs/dev-notes/работа/contract_p32_inventory.py"
spec = importlib.util.spec_from_file_location("contract_p32_inventory", path)
module = importlib.util.module_from_spec(spec)
with contextlib.redirect_stdout(io.StringIO()):
    spec.loader.exec_module(module)


def rows(items):
    print("| Группа | Тест | `путь:строка` | `needs` | Слой; `since` | Без / с `applyAccess` | Данные и приёмы | Вход | Кандидат |")
    print("|---|---|---|---|---|---|---|---|---|")
    for item in items:
        states = {key: module.status_of(rows_[0], item["name"]) for key, rows_ in module.reports.items()}
        needs = list(item["needs"])
        if item["source"] == "api-automation.js" and item["line"] in {450, 466, 491, 500, 519, 540, 552, 568, 579, 595, 615, 624, 645, 684, 1015}:
            needs = ["listRulePrompts", "answerRulePrompt"] + needs
        if item["source"] == "api-pages.js" and item["line"] == 600:
            needs = ["getScenarios", "putScenarios", "implements:vms.scenarios/1", "profile:vms.scenarios/1"]
        needs_text = ", ".join(f"`{x}`" for x in needs) or "—"
        layer = f"{item['layer'] or '—'}; {item['since'] or '—'}"
        state = f"{states['no'][0]} / {states['yes'][0]}"
        data = module.data_of(item).replace("fixturePatch", "FP")
        login = "да" if module.needs_login(item) else "нет"
        candidate = module.candidate(item, states)
        name = item["name"].replace("|", "\\|")
        print(f"| {module.GROUP_NAMES[module.group_of(item)]} | {name} | `C/tests/{item['source']}:{item['line']}` | {needs_text} | {layer} | {state} | {data} | {login} | {candidate} |")


print("## MAIN_TABLE")
rows(module.main)
print("\n## ROLE_TABLE")
rows(module.roles)
print("\n## COUNTS")
print(json.dumps({
    "main": len(module.main),
    "roles": len(module.roles),
    "mainLogin": sum(module.needs_login(x) for x in module.main),
    "rolesLogin": sum(module.needs_login(x) for x in module.roles),
    "groups": dict(__import__('collections').Counter(module.group_of(x) for x in module.main)),
}, ensure_ascii=False))
