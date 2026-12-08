#!/usr/bin/env python3
"""Проверяет опоры, ссылки и списки тестов заметки о правах правил 3.3."""
import json
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parents[3]
C = ROOT.parent / "consolem"
NOTE = ROOT / "docs/dev-notes/контракт-3.3-права-правил.md"
text = NOTE.read_text(encoding="utf-8")
cache = {}
bad = 0


def lines_of(path):
    if path not in cache:
        if path.startswith("C/"):
            full = C / path[2:]
        elif path.startswith("W/"):
            full = ROOT / "docs/dev-notes/работа" / path[2:]
        else:
            full = ROOT / path
        cache[path] = full.read_text(encoding="utf-8").splitlines() if full.is_file() else None
    return cache[path]


def fail(message):
    global bad
    bad += 1
    print("ПЛОХО " + message)


def test_blocks(path):
    lines = lines_of(path)
    source = "\n".join(lines) + "\n"
    starts = list(re.finditer(r'^[ \t]*test\("([^"]+)"', source, re.M))
    out = {}
    for i, match in enumerate(starts):
        line = source.count("\n", 0, match.start()) + 1
        end = starts[i + 1].start() if i + 1 < len(starts) else len(source)
        out[line] = (match.group(1), source[match.start():end])
    return out


ANCHORS = [
    ("C/api/BACKEND.md:315", "Права при записи"),
    ("C/api/BACKEND.md:333", "Права администратора"),
    ("C/api/BACKEND.md:334", "PROGRAMMING_SETUP"),
    ("C/api/openapi.json:808", '"operationId": "listRules"'),
    ("C/api/openapi.json:846", '"operationId": "createRule"'),
    ("C/api/openapi.json:890", "Автор должен иметь право"),
    ("C/api/openapi.json:895", '"operationId": "getRule"'),
    ("C/api/openapi.json:940", '"operationId": "putRule"'),
    ("C/api/openapi.json:1013", "Автор должен иметь право"),
    ("C/api/openapi.json:1101", '"operationId": "updateRules"'),
    ("C/api/openapi.json:1142", '"operationId": "reorderRules"'),
    ("C/api/openapi.json:1244", '"operationId": "runRule"'),
    ("C/api/openapi.json:1249", "Приглушение"),
    ("C/api/openapi.json:9085", '"runAsRoleId"'),
    ("C/api/openapi.json:9091", "Автор выбирает любую роль"),
    ("C/api/rule-engine.js:430", "role.global.unr"),
    ("C/api/rule-engine.js:437", "role.kindAccess"),
    ("C/api/rule-engine.js:448", "role.global.unr"),
    ("C/api/rule-engine.js:450", "role.kindAccess"),
    ("C/api/rule-engine.js:469", "function forbidden"),
    ("C/api/rule-engine.js:956", "role.denied"),
    ("C/api/server.js:1034", "actor = reqActor"),
    ("C/api/server.js:1594", "by: myLogin()"),
    ("C/api/server.js:1609", "function myRoleIds"),
    ("C/api/server.js:1615", "function ruleRightProblem"),
    ("C/api/server.js:1617", '403, "PERMISSION_DENIED"'),
    ("C/api/server.js:1713", "VALIDATION_FAILED"),
    ("C/api/server.js:4720", 'items(db[table].map(show))'),
    ("C/api/server.js:5260", "ruleRightProblem(body)"),
    ("C/api/server.js:5265", "changedBy: myLogin()"),
    ("C/api/server.js:5462", "ruleRightProblem(body)"),
    ("C/api/server.js:5465", "createdBy: myLogin()"),
    ("C/api/server.js:5493", "by: myLogin()"),
    ("C/api/server.js:5505", '(p, q, body)'),
    ("C/api/server.js:5547", "(p) =>"),
    ("C/api/server.js:5553", 'via: "manual"'),
    ("C/api/server.js:6818", "reqActor"),
    ("C/api/fixtures/one-domain.json:26543", '"name": "Охрана"'),
    ("C/api/fixtures/one-domain.json:26552", '"unr": false'),
    ("C/api/fixtures/one-domain.json:26553", '"feat"'),
    ("C/api/fixtures/one-domain.json:26594", '"cam": "FULL"'),
    ("C/api/fixtures/one-domain.json:26601", '"cam": "FORBID"'),
    ("C/api/fixtures/one-domain.json:26608", '"macro": "FORBID"'),
    ("C/api/fixtures/one-domain.json:26960", '"login": "olga"'),
    ("C/api/fixtures/one-domain.json:26965", "80000004-0000-4000-8000-000000000000"),
    ("C/tests/api-automation.js:379", "guardRole"),
    ("C/tests/api-automation.js:394", "автор отвечает"),
    ("C/tests/api-automation.js:399", "params.target"),
    ("C/tests/api-automation.js:409", "своё право годится"),
    ("C/tests/api-automation.js:415", "201"),
    ("C/tests/api-automation.js:418", "роль запуска ограничивает"),
    ("C/tests/api-automation.js:429", "role.denied"),
    ("C/tests/api-automation.js:450", "запуск встаёт"),
    ("C/tests/api-automation.js:466", "первый ответ"),
    ("C/tests/api-automation.js:491", "ответ «нет»"),
    ("C/tests/api-automation.js:500", "чужая роль"),
    ("C/tests/api-automation.js:519", "срок вышел"),
    ("C/tests/api-automation.js:540", "шаг за шагом"),
    ("C/tests/api-automation.js:552", "Только журнал"),
    ("C/tests/api-automation.js:568", "Только журнал"),
    ("C/tests/api-automation.js:579", "роль без строк грантов"),
    ("C/tests/api-automation.js:595", "уровни по сроку"),
    ("C/tests/api-automation.js:615", "никто не квитировал"),
    ("C/tests/api-automation.js:624", "stop: reset"),
    ("C/tests/api-automation.js:645", "запуск не переживает"),
    ("C/tests/api-automation.js:684", "repeat"),
    ("C/tests/api-automation.js:1015", "Шаг check до вопроса"),
    ("C/tests/api-rules.js:25", "сохранить целиком"),
    ("C/tests/api-rules.js:30", "changedBy"),
    ("C/tests/api-rules.js:51", "создать"),
    ("C/tests/api-rules.js:64", "Правила группой"),
    ("C/tests/api-rules.js:75", "mute"),
    ("C/tests/api-rules.js:83", "Версия правила"),
    ("C/tests/api-rules.js:105", "Отменить"),
    ("C/tests/api-rules.js:149", "Запустить сейчас"),
    ("C/tests/api-rules.js:154", '"manual"'),
    ("C/tests/api-rules.js:164", "Пробный запуск"),
    ("C/tests/api-rules.js:341", "security_controller=view"),
    ("C/tests/api-rules.js:348", "params.target"),
    ("C/tests/api-rules.js:360", "Пусконаладчик"),
    ("C/tests/api-rules.js:378", "область"),
    ("C/tests/api-rules.js:393", "params.target"),
    ("C/tests/api-journal.js:167", "секреты"),
    ("C/tests/api-journal.js:179", "api.putRule"),
    ("C/tests/api-read.js:16", "каждая коллекция"),
    ("C/tests/api-read.js:47", "Чтение одной записи"),
    ("tests/acceptance/manifest.yaml:3", "consolem: 599fce7"),
]

print("ОПОРЫ")
for ref, expected in ANCHORS:
    match = re.match(r"(.+):(\d+)$", ref)
    path, number = match.group(1), int(match.group(2))
    lines = lines_of(path)
    if lines is None or number > len(lines) or expected not in lines[number - 1]:
        fail(f"{ref}: ждали {expected!r}")
    else:
        print(f"ok {ref} | {expected}")

print("\nССЫЛКИ")
total = 0
last_path = None
scan_text = re.sub(r"```.*?```", "", text, flags=re.S)
for chunk in re.findall(r"`([^`]+)`", scan_text):
    match = re.match(r"((?:C|W)/[^:\s]+|(?:docs|tests|notes|prompts|api/requests)/[^:\s]+):(.+)$", chunk)
    if match:
        path, rest = match.groups()
        last_path = path
    elif last_path and re.match(r"^:\d", chunk):
        path, rest = last_path, chunk[1:]
    else:
        continue
    lines = lines_of(path)
    for found in re.finditer(r"(\d+)(?:-(\d+))?", rest):
        first, last = int(found.group(1)), int(found.group(2) or found.group(1))
        total += 1
        if lines is None or first < 1 or last < first or last > len(lines):
            fail(f"{path}:{first}-{last} (строк: {None if lines is None else len(lines)})")
        else:
            print(f"ok {path}:{first}{'-' + str(last) if last != first else ''} | {lines[first - 1].strip()[:110]}")

spec = json.loads((C / "api/openapi.json").read_text(encoding="utf-8"))
operations = {
    "listRules": ("/rules", "get"),
    "createRule": ("/rules", "post"),
    "getRule": ("/rules/{ruleId}", "get"),
    "putRule": ("/rules/{ruleId}", "put"),
    "updateRules": ("/rules/update", "post"),
    "reorderRules": ("/rules/reorder", "post"),
    "runRule": ("/rules/{ruleId}/run", "post"),
}
explicit_403 = [name for name, (path, method) in operations.items() if "403" in spec["paths"][path][method]["responses"]]
print("\nOpenAPI_403 count=%d operations=%s" % (len(explicit_403), ",".join(explicit_403)))
if explicit_403 != ["createRule", "putRule"]:
    fail("набор операций с явным 403 изменился")

fixture = json.loads((C / "api/fixtures/one-domain.json").read_text(encoding="utf-8"))
olga = next(u for u in fixture["access"]["users"] if u["login"] == "olga")
guard = next(r for r in fixture["access"]["roles"] if r["id"] == olga["roleIds"][0])
programming = "PROGRAMMING_SETUP" in guard["global"]["feat"]
full_cameras = [uid for uid, rights in guard["objectAccess"].items() if rights.get("cam") == "FULL" and any(u["uid"] == uid and u["kind"] == "camera" for u in fixture["units"])]
print("GUARD role=%s unr=%s macro=%s cam=%s programming=%s fullCameraObjects=%d" % (
    guard["id"], guard["global"]["unr"], guard["kindAccess"]["macro"], guard["kindAccess"]["cam"], programming, len(full_cameras)))
if guard["id"] != "80000004-0000-4000-8000-000000000000" or guard["global"]["unr"] or guard["kindAccess"]["macro"] != "FORBID" or programming or len(full_cameras) != 1:
    fail("роль охранника не совпадает с выводами заметки")

automation = test_blocks("C/tests/api-automation.js")
guard_runs = []
for line, (name, block) in automation.items():
    if "envWith(" not in block or not re.search(r"\brun\((?:env|own|live)\)", block):
        continue
    if 'login: "root"' in block:
        continue
    guard_runs.append(line)
    print("GUARD_MANUAL C/tests/api-automation.js:%d | %s" % (line, name))
print("GUARD_MANUAL count=%d lines=%s" % (len(guard_runs), ",".join(map(str, guard_runs))))
expected_guard_runs = [450, 466, 491, 500, 519, 540, 552, 568, 579, 595, 615, 684, 1015]
if guard_runs != expected_guard_runs:
    fail("список ручных запусков охранником: %r" % guard_runs)

right_lines = {"C/tests/api-automation.js": [394, 409, 418], "C/tests/api-rules.js": [341, 360, 378]}
print("RIGHTS_TESTS count=%d" % sum(map(len, right_lines.values())))
for path, expected_lines in right_lines.items():
    blocks = test_blocks(path)
    for line in expected_lines:
        if line not in blocks:
            fail(f"тест не найден: {path}:{line}")
denial_lines = {"C/tests/api-automation.js": [394], "C/tests/api-rules.js": [341, 360, 378]}
for path, expected_lines in denial_lines.items():
    blocks = test_blocks(path)
    for line in expected_lines:
        if "403" not in blocks[line][1]:
            fail(f"в тесте нет 403: {path}:{line}")
print("AUTHOR_DENIAL_TESTS count=%d" % sum(map(len, denial_lines.values())))

denials = []
for path in sorted((C / "tests").glob("api-*.js")):
    for number, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
        if "assert.status" not in line or "403" not in line:
            continue
        if 'GET", "/rules' in line or 'GET", `/rules' in line or re.search(r"/rules/.*run", line):
            denials.append(f"C/tests/{path.name}:{number}")
print("DENY_READ_RUN count=%d refs=%s" % (len(denials), ",".join(denials)))
if denials:
    fail("найдены прямые запреты чтения или запуска: " + ", ".join(denials))

for phrase in ("осуществляется", "в целях", "данный", "настоящий", "в рамках", "функционал", "оптимизация"):
    found = len(re.findall(phrase, text, re.I))
    if found:
        fail(f"канцелярит {phrase!r}: {found}")
markers = re.findall(r"<!-- [A-Z_]+ -->", text)
if markers:
    fail("незаполненные маркеры: " + ", ".join(markers))

print("\nИТОГ опор=%d ссылок=%d guardManual=%d denyReadRun=%d расхождений=%d" % (
    len(ANCHORS), total, len(guard_runs), len(denials), bad))
sys.exit(1 if bad else 0)
