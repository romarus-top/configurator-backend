#!/usr/bin/env python3
"""Сверяет изменения тестов, срезы возможностей и ссылки заметки. Только чтение."""
import ast
from collections import Counter
from functools import cache
import json
from pathlib import Path
import re
import subprocess

ROOT = Path(__file__).resolve().parents[3]
CONSOLEM = ROOT.parent / "consolem"
OLD, NEW, RELEASE = "dcdb7b64", "0df3d9da", "22f1e102"
NOTE = "docs/dev-notes/контракт-пин-0df3d9da.md"
MANIFEST = "tests/acceptance/manifest.yaml"
PROTOTYPES = ("2.1", "3.1", "3.2", "3.3", "3.4", "4")
TEST = re.compile(r'^  test\("(?P<title>(?:[^"\\]|\\.)*)",', re.M)
END = re.compile(r'^  \},\s*(?P<opts>\{[^\n]*\})?\s*\);|^  \}\);', re.M)
LINK = re.compile(r'(?<![\w./-])((?:C|B|N)/[^\s`<>|]+?\.[\w]+):(\d+)(?:[-–](\d+))?')
POLICY = {
    "исполняется": ("pwdMinLength", "pwdComplexity", "pwdage", "lockAfterFails",
                    "lockMinutes", "clientIpAllow"),
    "частичное поведение или хранение": ("pwdHistory", "singleLogon", "rememberMe", "twoFactor"),
    "отказ кроме умолчания": ("loginMinLength", "loginMinDigits", "loginNotRoleName"),
}
RULES = {
    "исполняется": ("operatorMenu",),
    "хранится": ("labels",),
    "отказ кроме умолчания": ("logOnly", "mute", "validForSec", "runAsRoleId"),
}
ANCHORS = [
    ("C/api/BACKEND.md", 290, "Запуск вручную"),
    ("C/api/BACKEND.md", 531, "Неполную группу"),
    ("C/api/BACKEND.md", 542, "getUnitPlayback"),
    ("C/api/BACKEND.md", 545, "RuleStatus.state: off"),
    ("C/api/BACKEND.md", 548, "Нет списка — исполняется всё"),
    ("C/api/openapi.json", 11109, "Непустое — по возможности accessRoleSchedule"),
    ("C/api/openapi.json", 12132, "PATCH с другим значением"),
    ("C/api/openapi.json", 12309, "labels — метки серверов"),
    ("C/api/openapi.json", 12538, "prevCursor и offset"),
    ("C/tests/api-rules.js", 38, 'ruleFields: ["operatorMenu"]'),
    ("C/tests/api-access.js", 460, "feature:accessRoleSchedule"),
    ("C/tests/api-access.js", 482, "if (!env.builtin) return"),
    ("C/tests/api-access.js", 769, 'policyFields: ["pwdMinLength"]'),
    ("C/tests/api-journal.js", 245, 'e.kind === "jexport"'),
    ("C/tests/api-journal.js", 247, '["listJournal", "exportJournal"]'),
    ("B/internal/rulecomp/compile.go", 23, "IsAddToMenu"),
    ("B/internal/rules/read.go", 330, '"labels"'),
    ("B/internal/rules/read.go", 368, 'unsupportedField("validForSec")'),
    ("B/internal/rules/read.go", 375, 'unsupportedField("logOnly")'),
    ("B/internal/rules/read.go", 381, 'unsupportedField("runAsRoleId")'),
    ("B/internal/rules/read.go", 241, 'State:  "off"'),
    ("B/internal/rules/update.go", 132, 'unsupportedField("mute")'),
    ("B/internal/rules/run.go", 118, "s.launch(ctx, id)"),
    ("B/internal/rules/run.go", 132, "fire.LogOnly = true"),
    ("B/internal/schedule/gate.go", 51, "mode.Off.All"),
    ("B/internal/schedexec/executor.go", 359, "e.TZ.ChangeTimeZones"),
    ("B/internal/schedules/service.go", 71, "ещё не применил запись"),
    ("N/BL/LogicServer/MacrosManager.cpp", 666, "ORM::MIT_Manual"),
    ("B/internal/access/policy.go", 47, "без проверки второго фактора"),
    ("B/internal/access/policy.go", 88, "NGP отклоняет новый вход"),
    ("B/internal/access/policy.go", 264, 'notSupportedField("loginMinLength")'),
    ("B/internal/access/policy.go", 288, "MaximumFailedLogonAttempts"),
    ("B/internal/access/policy.go", 298, "AllowRememberMe"),
    ("B/internal/access/write.go", 200, "ChangeSecurityConfig"),
    ("B/internal/access/apply_validate.go", 81, "json.Unmarshal(change.Value, &role)"),
    ("B/internal/standreset/kv.go", 439, 'inner != "capabilities"'),
    ("B/internal/httpapi/testsupport.go", 342, "fixturePatch отклонён стендом"),
    ("B/internal/journal/project.go", 71, '"система"'),
    ("B/internal/journal/reader.go", 50, "NextCursor"),
    ("B/internal/httpapi/journal_export.go", 227, "journalAudit"),
]


def git(*args):
    return subprocess.check_output(["git", "-C", str(CONSOLEM), *args], text=True, encoding="utf-8")


@cache
def source(path, rev=NEW):
    prefix, relative = path.split("/", 1)
    if prefix == "C":
        return git("show", f"{rev}:{relative}")
    base = {"B": ROOT, "N": ROOT.parent / "ngp.axxon"}[prefix]
    return (base / relative).read_text(encoding="utf-8")


def quoted(text):
    return [json.loads(value.group()) for value in re.finditer(r'"(?:[^"\\]|\\.)*"', text)]


def tests(path, revision):
    text = source(f"C/{path}", revision)
    starts = list(TEST.finditer(text))
    layer = re.search(r'ApiTest.fileLayer\("([^"]+)"\)', text).group(1)
    prefixes = re.search(r"ApiTest.prefixLayers\(\[(.*?)\]\);", text, re.S)
    prefixes = re.findall(r'\["([^"]+)", "([^"]+)"\]', prefixes.group(1)) if prefixes else []
    found = {}
    for index, start in enumerate(starts):
        boundary = starts[index + 1].start() if index + 1 < len(starts) else len(text)
        end = END.search(text, start.end(), boundary)
        if not end:
            raise ValueError(f"Не найдены параметры теста {path}: {start.group('title')}")
        body = text[start.start():end.end()]
        name = json.loads('"' + start.group("title") + '"')
        opts = end.group("opts") or ""
        needs = re.search(r"needs:\s*\[([^\]]*)\]", opts)
        explicit = re.search(r'layer:\s*"([^"]+)"', opts)
        found[name] = {
            "body": body,
            "path": path,
            "line": text.count("\n", 0, start.start()) + 1,
            "layer": explicit.group(1) if explicit else next(
                (label for prefix, label in prefixes if name.startswith(prefix)), layer),
            "needs": quoted(needs.group(1)) if needs else [],
        }
        if "REFERENCE_KEYS" in body:
            entry = re.search(r"const REFERENCE_KEYS = \[[^\]]+\]", text).group()
            found[name]["body"] += entry
    return found


def manifest_caps():
    # Те же литералы шапки, что читает args_of в simulate_caps_rebaseline_dcdb7b64.py.
    text = source(f"B/{MANIFEST}")
    sections = re.split(r'^  - id: "([^"]+)"\s*$', text, flags=re.M)
    result = {}
    for proto, section in zip(sections[1::2], sections[2::2]):
        if proto not in PROTOTYPES:
            continue
        baseline = re.search(r"^    baseline: (\S+)$", section, re.M).group(1)
        header = source(f"B/{baseline}").splitlines()[0]

        def read_header(key):
            match = re.search(rf"\b{key}=(\[.*?\]|[^;]+)", header)
            return match.group(1).strip()

        ops, features = (set(ast.literal_eval(read_header(key))) for key in ("ops", "features"))
        keyline = re.search(r"^    capabilities: \{operations: \[([^\]]*)\], features: \[([^\]]*)\]\}", section, re.M)
        declared = tuple({x.strip() for x in group.split(",") if x.strip()} for group in keyline.groups())
        fixture = read_header("fixture")
        raw = json.loads(source(f"C/api/fixtures/{fixture}.json"))
        existing = {row["kind"] for row in raw.get("units", [])}
        kinds = {row["kind"] for row in raw["kinds"]
                 if row["kind"] in existing or "create" in row.get("capabilities", [])}
        result[proto] = ops, features, kinds, baseline, declared
    return result


def groups_from_contract():
    blocks = {}
    doc = source("C/api/BACKEND.md").splitlines()
    for line in doc[534:543]:
        _, title, whole, extra, _ = line.split("|")
        name = re.sub(r" \(с .+\)", "", title.strip()).lower()
        required = set(quoted_ticks(whole)) - {"features"}
        blocks[name] = required, set(quoted_ticks(extra))
    return blocks


def quoted_ticks(text):
    return re.findall(r"`([^`]+)`", text)


def classify_groups(groups, test_groups, ops, features):
    results = {"полные": [], "отсутствуют": [], "неполные": []}
    for group, (whole, extra) in groups.items():
        if group == "ассистент":
            available = ops | features
            probe = whole
        else:
            available = ops
            # listRules и listAccessUsers могут работать за пределами группы.
            probe = test_groups[group][1] | extra
        missing = whole - available
        if not missing:
            results["полные"].append(group)
        elif probe & available:
            results["неполные"].append(f"{group} (нет {', '.join(sorted(missing))})")
        else:
            results["отсутствуют"].append(group)
    return results


def forecast(test, ops, features, kinds, group_result):
    missing = []
    for need in test["needs"]:
        if need.startswith("feature:"):
            present = need[8:] in features
        elif need.startswith("kind:"):
            present = need[5:] in kinds
        elif ":" not in need:
            present = need in ops
        else:
            raise ValueError(f"Неизвестное условие {need}")
        if not present:
            missing.append(need)
    if missing:
        return "SKIP", ", ".join(missing)
    body = test["body"]
    if "CAPABILITY_GROUPS" in body:
        if group_result["неполные"]:
            return "FAIL", ", ".join(group_result["неполные"])
        return "PASS", "группы полные или отсутствуют"
    if re.search(r"fixturePatch:.*(?:ruleFields|policyFields)", body):
        return "FAIL", "подмена не доходит до проверки записи"
    if "REFERENCE_KEYS" in body:
        return "PASS", "добавлен разрешённый ключ"
    return "ТРЕБУЕТ ПРОГОНА", "условия выполнены"


def main():
    errors = []
    print(f"Пины: {OLD} → {NEW}; релиз схемы {RELEASE}")
    schemas = []
    for rev in (OLD, RELEASE, NEW):
        spec = json.loads(source("C/api/openapi.json", rev))
        paths = spec["paths"]
        schemas.append(spec["components"]["schemas"])
        print(f"{rev} {spec['info']['version']}: путей {len(paths)}, операций "
              f"{sum('operationId' in value for path in paths.values() for value in path.values() if isinstance(value, dict))}, "
              f"схем {len(schemas[-1])}")
    if schemas[-1] != schemas[-2]:
        errors.append("схемы изменились после релиза")

    files = git("diff", "--name-only", OLD, NEW, "--", "tests/").splitlines()
    changed = []
    for path in files:
        before, after = (tests(path, rev) for rev in (OLD, NEW))
        for name in before.keys() - after.keys():
            errors.append(f"Удалённый тест: {path}: {name}")
        for name, current in after.items():
            if name not in before or current["body"] != before[name]["body"]:
                changed.append((name, current, "изменён" if name in before else "новый"))
    counts = Counter(change for _, _, change in changed)
    print(f"Файлов tests/: {len(files)}, новые тесты: {counts['новый']}, изменённые: {counts['изменён']}")
    role_tests = [test for _, test, _ in changed if "feature:accessRoleSchedule" in test["needs"]]
    journal = tests("tests/api-journal.js", NEW)
    audit_tests = [test for test in journal.values() if "feature:journalAudit" in test["needs"]]
    print(f"Строк расписания входа: {len(role_tests)}. Строк с journalAudit: {len(audit_tests)}")
    if any("feature:journalSearch" not in test["needs"] for test in audit_tests):
        errors.append("Есть строка journalAudit, которая не требует journalSearch")

    groups = groups_from_contract()
    group_test = source("C/tests/api-read.js")
    test_groups = {}
    entries = re.search(r"const CAPABILITY_GROUPS = \{(.*?)^  \};", group_test, re.S | re.M).group(1)
    for hit in re.finditer(r'"([^"]+)":\s*\{\s*whole: \[([^\]]*)\],\s*own: \[([^\]]*)\],\s*extra: \[([^\]]*)\]', entries):
        name, *parts = hit.groups()
        test_groups[name] = tuple(set(quoted(part)) for part in parts)
    if set(test_groups) | {"ассистент"} != groups.keys():
        errors.append("Состав групп BACKEND.md и api-read.js расходится")
    for name, (whole, own, extra) in test_groups.items():
        if (whole, extra) != groups.get(name) or not own <= whole:
            errors.append(f"Состав операций группы {name} расходится")

    caps = manifest_caps()
    if tuple(caps) != PROTOTYPES:
        errors.append("Срезы манифеста отсутствуют или изменили порядок")
    print(f"Прототипов: {len(caps)}, групп: {len(groups)}")
    group_results = {}
    for proto, (ops, features, kinds, baseline, declared) in caps.items():
        group_results[proto] = classify_groups(groups, test_groups, ops, features)
        print(f"{proto}: {len(ops)} операций, {len(features)} features; {Path(baseline).name}")
        manifest_ops, manifest_features = declared
        for title, difference in (
            ("только в базе", (ops - manifest_ops) | (features - manifest_features)),
            ("только в манифесте", (manifest_ops - ops) | (manifest_features - features)),
        ):
            if difference:
                print(f"  {title}: {', '.join(sorted(difference))}")
        if group_results[proto] != classify_groups(groups, test_groups, *declared):
            errors.append(f"{proto}: база и манифест дают разные группы")
        for label, values in group_results[proto].items():
            print(f"  {label} ({len(values)}): {', '.join(values) or '∅'}")
    backend = source("B/internal/caps/caps.go")
    for key, have in zip(("Declared", "Features"), caps["4"][-1]):
        listed = re.search(rf"var {key} = \[\]string\{{(.*?)\}}", backend, re.S).group(1)
        if set(quoted(listed)) != have:
            errors.append(f"Прототип 4 расходится с caps.{key}")

    print("Статусы прогноза и отсутствующие условия:")
    note = source(f"B/{NOTE}")
    predicted = Counter()
    for name, test, change in changed:
        where = f"C/{test['path']}:{test['line']}"
        print(f"{where} [{change}] {name}")
        print(f"  {test['layer']}; needs: {', '.join(test['needs'])}")
        statuses = []
        for proto, (ops, features, kinds, _, declared) in caps.items():
            status, why = forecast(test, ops, features, kinds, group_results[proto])
            if (status, why) != forecast(test, *declared, kinds, group_results[proto]):
                errors.append(f"{proto}: база и манифест дают разный прогноз {where}")
            statuses.append(status)
            predicted[status] += 1
            print(f"  {proto}: {status} — {why}")
        expected = "| " + f"`{where}` | " + " | ".join(statuses) + " |"
        if expected not in note:
            errors.append(f"В таблице заметки нет строки прогноза {where}")
    for proto, result in group_results.items():
        sizes = [str(len(values)) for values in result.values()]
        if "| " + proto + " | " + " | ".join(sizes) + " |" not in note:
            errors.append(f"В таблице заметки нет чисел групп {proto}")
    print("Итог прогнозов: " + ", ".join(f"{status} {amount}" for status, amount in sorted(predicted.items())))

    rule_description = schemas[-1]["Reference"]["properties"]["ruleFields"]["description"]
    rule_names = set(re.findall(r"(\w+) —", rule_description.split("Чего нет")[0]))
    policy_names = set(schemas[-1]["AccessPolicy"]["properties"]) - {"version"}
    for label, names, classification in (("ruleFields", rule_names, RULES), ("policyFields", policy_names, POLICY)):
        flat = [field for fields in classification.values() for field in fields]
        if names != set(flat) or len(flat) != len(set(flat)):
            errors.append(f"Разбор полей {label} расходится со схемой: {sorted(names ^ set(flat))}")
        print(f"{label}: {len(names)} полей")
        for reason, fields in classification.items():
            print(f"  {reason} ({len(fields)}): {', '.join(fields)}")
        expected = ", ".join(f"`{field}`" for field in classification["исполняется"])
        if expected not in note:
            errors.append(f"В итогах заметки нет списка к объявлению {label}")

    for path, line, expected in ANCHORS:
        rows = source(path).splitlines()
        if line > len(rows) or expected not in rows[line - 1]:
            errors.append(f"Опора {path}:{line}: ожидалось {expected!r}")
    refs = list(dict.fromkeys(LINK.findall(note)))
    for path, start, stop in refs:
        try:
            rows = source(path).splitlines()
            end = int(stop or start)
            if not 1 <= int(start) <= end <= len(rows):
                errors.append(f"Строки вне файла: {path}:{start}-{end}")
                continue
            location = f"{path}:{start}{'-' + stop if stop else ''}"
            excerpt = rows[int(start) - 1].strip()[:180].rstrip()
            print(f"{location} {excerpt}".rstrip())
        except (OSError, subprocess.CalledProcessError) as error:
            errors.append(f"Ссылка {path}:{start}: {error}")
    for error in errors:
        print(f"РАСХОЖДЕНИЕ: {error}")
    print(f"Самопроверка: опор {len(ANCHORS)}, уникальных ссылок {len(refs)}, расхождений {len(errors)}")
    return bool(errors)


if __name__ == "__main__":
    raise SystemExit(main())
