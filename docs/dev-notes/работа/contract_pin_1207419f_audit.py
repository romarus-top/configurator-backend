#!/usr/bin/env python3
"""Сравнивает два пина consolem, прогнозирует допуск тестов и сверяет заметку."""
import argparse
import ast
from collections import Counter
from dataclasses import dataclass
from functools import cache
import json
from pathlib import Path
import re
import subprocess

ROOT = Path(__file__).resolve().parents[3]
CONSOLEM = ROOT.parent / "consolem"
OLD, NEW = "0df3d9da", "1207419f"
NOTE = "docs/dev-notes/контракт-пин-1207419f.md"
MANIFEST = "tests/acceptance/manifest.yaml"
PROTOTYPES = ("2.1", "3.1", "3.2", "3.3", "3.4", "4")
TEST = re.compile(r'^  (?P<call>test|posTest)\("(?P<name>(?:[^"\\]|\\.)*)",', re.M)
END = re.compile(r'^  \}(?:, (?P<options>[^\n]*))?\);$', re.M)
LINK = re.compile(r'(?<![\w./-])((?:C|B)/[^\s`<>|]+?\.[\w]+):(\d+)(?:[-–](\d+))?')
QUOTED = re.compile(r'"(?:[^"\\]|\\.)*"')


def git(*args):
    return subprocess.check_output(["git", "-C", str(CONSOLEM), *args], text=True, encoding="utf-8")


@cache
def source(path, revision=NEW):
    prefix, relative = path.split("/", 1)
    if prefix == "C":
        return git("show", f"{revision}:{relative}")
    if prefix == "B":
        return (ROOT / relative).read_text(encoding="utf-8")
    raise ValueError(path)


def quoted(text):
    return [json.loads(item.group()) for item in QUOTED.finditer(text)]


def line_number(text, position):
    return text.count("\n", 0, position) + 1


@dataclass(frozen=True)
class Test:
    path: str
    line: int
    name: str
    call: str
    body: str
    options: str

    @property
    def ref(self):
        return f"C/{self.path}:{self.line}"


def tests(path, revision=NEW):
    text = source(f"C/{path}", revision)
    starts = list(TEST.finditer(text))
    found = {}
    for index, start in enumerate(starts):
        boundary = starts[index + 1].start() if index + 1 < len(starts) else len(text)
        # У последнего теста файла после тела может находиться закрытие IIFE.
        end = END.search(text, start.end(), boundary)
        name = json.loads('"' + start["name"] + '"')
        if not end or name in found:
            raise ValueError(f"{path}: не разобрано уникальное объявление {name}")
        found[name] = Test(path, line_number(text, start.start()), name, start["call"],
                           text[start.start():end.end()], end["options"] or "")
    return found


def registration(test, revision=NEW):
    text = source(f"C/{test.path}", revision)

    def expand_needs(expr):
        names = []
        for part in re.split(r',\s*(?=(?:[^"]*"[^"]*")*[^"]*$)', expr.strip()):
            part = part.strip()
            if not part:
                continue
            if QUOTED.fullmatch(part):
                names.append(json.loads(part))
            elif re.fullmatch(r"\.\.\.\w+\.needs", part):
                names.extend(options_of(part[3:-6])[0])
            else:
                raise ValueError(f"{test.ref}: неизвестное условие {part}")
        return names

    def options_of(expression):
        if not expression:
            return [], None, None
        if re.fullmatch(r"\w+", expression):
            expression = re.search(rf"^  const {expression} = (.*);$", text, re.M)[1]
        inherited = re.match(r"\{\s*\.\.\.(\w+),", expression)
        needs, layer, since = options_of(inherited[1]) if inherited else ([], None, None)
        array = re.search(r"\bneeds: \[([^\]]*)\]", expression)
        concat = re.search(r"\bneeds: (\w+)\.needs\.concat\(\[([^\]]*)\]\)", expression)
        if array:
            needs = expand_needs(array[1])
        elif concat:
            needs = options_of(concat[1])[0] + expand_needs(concat[2])
        elif "needs:" in expression and not inherited:
            raise ValueError(f"{test.ref}: неизвестные параметры {expression}")
        explicit = re.search(r'layer: "([^"]+)"', expression)
        version = re.search(r'since: "([^"]+)"', expression)
        return needs, explicit[1] if explicit else layer, version[1] if version else since

    if test.call == "posTest":
        wrapper = re.search(r'const posTest = .*needs: \[([^\]]*)\]', text)
        args = re.fullmatch(r'(.*), "([\d.]+)"', test.options)
        extra = args[1] if args else test.options
        if extra and not extra.startswith("["):
            extra = re.search(rf"const {extra} = (\[[^\]]*\]);", text)[1]
        needs = expand_needs(wrapper[1]) + expand_needs(extra[1:-1])
        layer, since = ("profile:vms.pos/1", args[2]) if args else (None, None)
    else:
        needs, layer, since = options_of(test.options)
    prefixes = re.search(r"ApiTest.prefixLayers\(\[(.*?)\]\);", text, re.S)
    if not layer and prefixes:
        layer = next((value for prefix, value in re.findall(r'\["([^"]+)", "([^"]+)"\]', prefixes[1])
                      if test.name.startswith(prefix)), None)
    if not layer:
        layer = re.search(r'ApiTest.fileLayer\("([^"]+)"\)', text)[1]
    if layer.startswith("profile:"):
        condition = f"{layer}@{since}" if since else layer
        if condition not in needs:
            needs.append(condition)
    return layer, needs


def capabilities():
    manifest = source(f"B/{MANIFEST}")
    sections = re.split(r'^  - id: "([^"]+)"\s*$', manifest, flags=re.M)
    result = {}
    for proto, section in zip(sections[1::2], sections[2::2]):
        if proto not in PROTOTYPES:
            continue
        baseline = re.search(r"^    baseline: (\S+)$", section, re.M)[1]
        first, second = source(f"B/{baseline}").splitlines()[:2]
        # Те же литералы шапки, что читает args_of.
        pick = lambda key: re.search(rf"\b{key}=(\[.*?\]|[^;]+)", first)[1].strip()
        ops, features = (set(ast.literal_eval(pick(key))) for key in ("ops", "features"))
        declared = re.search(r"^    capabilities: \{operations: \[([^\]]*)\], features: \[([^\]]*)\]\}",
                             section, re.M)
        manifest_caps = tuple(set(filter(None, (v.strip() for v in part.split(",")))) for part in declared.groups())
        field = lambda key: ast.literal_eval(re.search(rf"{key}=(\[.*?\])(?:;|$)", second)[1])
        result[proto] = (ops, features, baseline, manifest_caps, pick("fixture"),
                         field("implements"), field("capabilities"), pick("clock"))
        if f"rev={OLD};" not in first:
            raise ValueError(f"{baseline}: исходная ревизия не {OLD}")
    return result


@cache
def spec(revision=NEW):
    return json.loads(source("C/api/openapi.json", revision))


def operations(revision):
    return {operation["operationId"]: (method, route, operation)
            for route, path in spec(revision)["paths"].items()
            for method, operation in path.items()
            if isinstance(operation, dict) and "operationId" in operation}


def groups():
    text = source("C/api/BACKEND.md")
    rows = re.search(r"^\| Группа \|[^\n]*\n[^\n]*\n((?:\|[^\n]*\n)+)", text, re.M)[1]
    doc = {}
    for row in rows.splitlines():
        _, title, required, extra, _ = row.split("|")
        name = title.strip().split(" (", 1)[0]
        name = name if name == "2FA" else name.lower()
        codes = lambda value: set(re.findall(r"`([^`]+)`", value)) - {"features"}
        doc[name] = (codes(required), codes(extra))
    code = source("C/tests/api-read.js")
    block = re.search(r"const CAPABILITY_GROUPS = \{(.*?)^  \};", code, re.S | re.M)[1]
    harness = {}
    for hit in re.finditer(r'"([^"]+)":\s*\{\s*whole: \[([^\]]*)\],\s*own: \[([^\]]*)\],\s*extra: \[([^\]]*)\]', block):
        name, *parts = hit.groups()
        harness[name] = tuple(set(quoted(part)) for part in parts)
    harness["ассистент"] = ({"assist", "assistTurn"}, {"assist", "assistTurn"}, set())
    return doc, harness


def group_states(group_rules, ops, features):
    states = {"полные": [], "отсутствуют": [], "неполные": []}
    for name, (whole, own, extra) in group_rules.items():
        have = ops | features if name == "ассистент" else ops
        missing = whole - have
        if not missing:
            states["полные"].append(name)
        elif have & (own | extra):
            states["неполные"].append(f"{name} (нет {', '.join(sorted(missing))})")
        else:
            states["отсутствуют"].append(name)
    return states


@cache
def kind_data(fixture, profile_additions, cap_additions):
    data = json.loads(source("B/internal/kinds/data/kinds.json"))
    fx = json.loads(source(f"C/api/fixtures/{fixture}.json"))
    kinds = {item["kind"]: item for item in data["items"]}
    for kind, profile in profile_additions:
        if profile not in kinds[kind].setdefault("implements", []):
            kinds[kind]["implements"].append(profile)
    for kind, cap in cap_additions:
        kinds[kind].setdefault("capabilities", []).append(cap)
    existing = {item["kind"] for item in fx["units"]}
    usable = {name for name, row in kinds.items() if name in existing or "create" in row.get("capabilities", [])}
    profiles = {row["id"]: row["version"] for row in data["profiles"]
                if any(row["id"] in kinds[name].get("implements", []) for name in usable)}
    return kinds, usable, profiles


def lacks(needs, prototype, policy_fields, rule_fields, service_ops):
    ops, features, _, _, fixture, implements, caps, clock = prototype
    kinds, usable, profiles = kind_data(fixture, tuple(map(tuple, implements)), tuple(map(tuple, caps)))
    missing = []
    for need in needs:
        category, sep, argument = need.partition(":")
        if not sep:
            present = clock != "real" if need == "clock" else need in ops or need in service_ops
        elif category in {"kind", "type"}:
            present = argument in usable
        elif category == "feature":
            present = argument in features
        elif category == "ruleField":
            present = argument in rule_fields
        elif category == "policyField":
            present = argument in policy_fields
        elif category == "prop":
            kind, prop = argument.split(".", 1)
            present = kind in usable and prop in kinds[kind].get("schema", {}).get("properties", {})
        elif category == "action":
            kind, action = argument.split("/", 1)
            present = any(row["id"] == action for row in kinds.get(kind, {}).get("actions", []))
        elif category == "implements":
            present = any(argument in kinds[kind].get("implements", []) for kind in usable)
        elif category == "profile":
            profile, _, minimum = argument.partition("@")
            found = profiles.get(profile)
            parts = lambda version: tuple(int(v) for v in version.split("."))
            present = found is not None and (not minimum or parts(found) >= parts(minimum))
        else:
            raise ValueError(f"Не разобрано условие {need}")
        if not present:
            missing.append(need)
    return missing


def forecast(test, needs, proto, prototype, states, policy_fields, rule_fields, service_ops):
    missing = lacks(needs, prototype, policy_fields, rule_fields, service_ops)
    if missing:
        return "SKIP", ", ".join(missing)
    ops = prototype[0]
    body = test.body
    if "CAPABILITY_GROUPS" in body:
        return ("FAIL", ", ".join(states["неполные"])) if states["неполные"] else ("PASS", "группы полные или отсутствуют")
    if "система прав вошедшего не называет" in body:
        return "SKIP", "защита в теле: /me без rights"
    if test.path.endswith("api-access.js") and test.name.startswith("Права на объект,"):
        if "refuseObjects" in body:
            if "getAccess" not in ops:
                return "УСЛОВНО", "при принятом reset — SKIP по getAccess, при отклонённой подмене — FAIL"
            return "FAIL", "живой стенд отвергает refuseObjects при reset, подделка не создаёт failedObjects"
        if "getAccess" not in ops:
            return "SKIP", "выход при отсутствии подходящей пары камер или вызове необъявленного getAccess"
        return "УСЛОВНО", "SKIP без камер на online и offline серверах, иначе FAIL на failedObjects"
    if "scheduleId: week.id" in body or test.name.startswith("Требования к логину без"):
        return "PASS", "проверки полей и сохранение запроса без неисполняемых значений"
    if "journalIsLive" in body:
        if "listJournal" not in ops:
            return "SKIP", "вызов необъявленного listJournal"
        if "lastLoginDate" in body:
            return "FAIL", "в проекции пользователя нет даты входа"
        return "PASS", "при полном чтении живой истории без записей FX.journal, подтвердить на стенде"
    return "П0", f"needs выполнены на {proto}, результат зависит от ответов и служб стенда"


def manifest_rows():
    proto = zone = ""
    for number, line in enumerate(source(f"B/{MANIFEST}").splitlines(), 1):
        stage = re.match(r'^  - id: "([^"]+)"', line)
        section = re.match(r"^    ([a-z_]+):", line)
        if stage:
            proto, zone = stage[1], ""
        elif section:
            zone = section[1]
        item = re.match(r'^      - (?:\{test: )?("(?:[^"\\]|\\.)*")', line)
        if proto in PROTOTYPES and zone in {"required", "known_fail", "stand_known_fail"} and item:
            yield proto, zone, number, json.loads(item[1])


def schema_delta(errors):
    before_ops, after_ops = operations(OLD), operations(NEW)
    before, after = (spec(rev)["components"]["schemas"] for rev in (OLD, NEW))
    for rev, ops, schemas in ((OLD, before_ops, before), (NEW, after_ops, after)):
        print(f"{rev} {spec(rev)['info']['version']}: операций {len(ops)}, схем {len(schemas)}")
    print("Новые операции:")
    for name in sorted(after_ops.keys() - before_ops.keys()):
        method, route, _ = after_ops[name]
        print(f"  {name} {method.upper()} {route}")
    print("Новые схемы: " + ", ".join(sorted(after.keys() - before.keys())))
    if before.keys() - after.keys() or before_ops.keys() - after_ops.keys():
        errors.append("Из пина удалены операции или схемы")
    required = {name: sorted(set(after[name].get("required", [])) - set(before[name].get("required", [])))
                for name in before.keys() & after.keys()}
    added_required = {name: fields for name, fields in required.items() if fields}
    print(f"Новых полей required в существующих схемах: {sum(map(len, added_required.values()))}; {added_required}")
    for name in sorted(before.keys() & after.keys()):
        added = after[name].get("properties", {}).keys() - before[name].get("properties", {}).keys()
        if added:
            print(f"  {name}: + {', '.join(sorted(added))}")
    codes = set(after["ProblemCode"]["enum"]) - set(before["ProblemCode"]["enum"])
    print(f"Новых ProblemCode: {len(codes)}; {', '.join(sorted(codes)) or '∅'}")
    for name in sorted(before_ops.keys() & after_ops.keys()):
        added = after_ops[name][2]["responses"].keys() - before_ops[name][2]["responses"].keys()
        if added:
            print(f"  {name}: новые ответы {', '.join(sorted(added))}")
    return {name for name, (_, _, data) in after_ops.items() if "test-support" in data.get("tags", [])}


def audit_note(note, matrix, errors):
    for row in matrix:
        if row not in note:
            errors.append(f"Нет строки таблицы заметки: {row}")
    for path, line, expected in ANCHORS:
        rows = source(path).splitlines()
        if int(line) > len(rows) or expected not in rows[int(line) - 1]:
            errors.append(f"Опора {path}:{line}: ожидалось {expected!r}")
    refs = list(dict.fromkeys(LINK.findall(note)))
    for path, first, last in refs:
        try:
            rows = source(path).splitlines()
            if not 1 <= int(first) <= int(last or first) <= len(rows):
                errors.append(f"Строки вне файла: {path}:{first}-{last}")
                continue
            end = f"-{last}" if last else ""
            print(f"{path}:{first}{end} {rows[int(first) - 1].strip()[:170]}".rstrip())
        except (OSError, subprocess.CalledProcessError) as error:
            errors.append(f"Ссылка {path}:{first}: {error}")
    for error in errors:
        print(f"РАСХОЖДЕНИЕ: {error}")
    print(f"Самопроверка: опор {len(ANCHORS)}, уникальных ссылок {len(refs)}, расхождений {len(errors)}")


ANCHORS = (
    ("C/api/BACKEND.md", 563, "`getUnitTimeline`"),
    ("C/api/BACKEND.md", 565, "disableTwoFactor"),
    ("C/api/BACKEND.md", 569, "Всё остальное необязательно"),
    ("C/api/BACKEND.md", 625, "Есть только часть записей набора"),
    ("C/api/openapi.json", 4056, '"testCatalog"'),
    ("C/api/openapi.json", 4161, '"listCatalogUsers"'),
    ("C/api/openapi.json", 4285, '"stopCatalogSync"'),
    ("C/api/openapi.json", 10381, "Нет поля"),
    ("C/api/openapi.json", 11753, "Нет поля — обычный пользователь"),
    ("C/api/openapi.json", 12384, "Необязательно"),
    ("C/api/openapi.json", 14722, "403 PERMISSION_DENIED"),
    ("C/api/openapi.json", 22541, "Смена прав версию объекта не меняет"),
    ("C/tests/harness.js", 300, 'n.startsWith("ruleField:")'),
    ("C/tests/harness.js", 302, 'n.startsWith("policyField:")'),
    ("C/tests/harness.js", 534, "SKIP"),
    ("C/tests/api-access.js", 951, "const week"),
    ("C/tests/api-access.js", 1275, "ApiTest.skip"),
    ("C/tests/api-access.js", 1313, "refuseObjects"),
    ("C/tests/api-access.js", 1497, 'fields.includes("pwdHistory")'),
    ("C/tests/api-access.js", 1979, "система прав вошедшего не называет"),
    ("C/tests/api-read.js", 19, "lost.length === FX.journal.length"),
    ("C/tests/api-read.js", 180, "дата последнего входа"),
    ("C/tests/api-pages.js", 24, "++guard < 2000"),
    ("C/tests/api-pages.js", 34, "path, 3"),
    ("B/internal/access/pages.go", 106, "LastLoginDate: nil"),
    ("B/internal/access/apply_validate.go", 325, "role.ScheduleID"),
    ("B/internal/access/apply_types.go", 25, "RetryClusters"),
    ("B/internal/caps/reference.go", 103, "var PolicyFields"),
    ("B/internal/rulecomp/data/rule_catalog.json", 27, '"ruleFields": ["operatorMenu"]'),
    ("B/internal/journal/reader.go", 126, "seesAllCameras"),
    ("B/tests/acceptance/manifest.yaml", 2082, "ПЗ-1"),
)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--inventory", action="store_true", help="выводит инвентарь до сверки заметки")
    args = parser.parse_args()
    errors = []
    service_ops = schema_delta(errors)
    profile_files = git("diff", "--name-only", OLD, NEW, "--", "api/profiles/").splitlines()
    profiles = [path for path in profile_files if path.endswith(".json")]
    advertised = {profile["id"]: profile["version"]
                  for profile in json.loads(source("B/internal/kinds/data/kinds.json"))["profiles"]}
    print(f"Изменённых профилей: {len(profiles)}")
    for path in profiles:
        old, new = (json.loads(source(f"C/{path}", revision)) for revision in (OLD, NEW))
        print(f"  {new['id']}: {old['version']} → {new['version']}; бакенд {advertised.get(new['id'], '∅')}")
    files = git("diff", "--name-only", OLD, NEW, "--", "tests/").splitlines()
    changed = []
    for path in files:
        if not path.startswith("tests/api-"):
            continue
        before, after = (tests(path, revision) for revision in (OLD, NEW))
        for test in after.values():
            old = before.get(test.name)
            group_changed = "CAPABILITY_GROUPS" in test.body and all(
                "const CAPABILITY_GROUPS" in source(f"C/{path}", revision) for revision in (OLD, NEW))
            if group_changed:
                table = re.compile(r"const CAPABILITY_GROUPS = \{(.*?)^  \};", re.S | re.M)
                group_changed = table.search(source(f"C/{path}", OLD))[1] != table.search(source(f"C/{path}"))[1]
            if not old or old.body != test.body or group_changed:
                changed.append((test, "изменён" if old else "новый"))
        for name in before.keys() - after.keys():
            errors.append(f"Название исчезло из {path}: {name}")
    counts = Counter(status for _, status in changed)
    print(f"Файлов tests/: {len(files)}; новых тестов {counts['новый']}, изменённых {counts['изменён']}")
    policy_fields = set(quoted(re.search(r"var PolicyFields = \[\]string\{([^}]*)\}", source("B/internal/caps/reference.go"))[1]))
    rule_fields = set(json.loads(source("B/internal/rulecomp/data/rule_catalog.json"))["reference"]["ruleFields"])
    print(f"policyFields ({len(policy_fields)}): {', '.join(sorted(policy_fields))}; ruleFields ({len(rule_fields)}): {', '.join(sorted(rule_fields))}")
    caps = capabilities()
    if tuple(caps) != PROTOTYPES:
        errors.append(f"Не разобраны срезы манифеста: {list(caps)}")
    doc_groups, test_groups = groups()
    if doc_groups != {name: (whole, extra) for name, (whole, _, extra) in test_groups.items()}:
        errors.append("Таблица BACKEND.md расходится с api-read.js")
    print(f"Групп: {len(doc_groups)}; прототипов: {len(caps)}")
    states = {}
    matrix = []
    for proto, data in caps.items():
        ops, features, baseline, declared, *_ = data
        states[proto] = group_states(test_groups, ops, features)
        print(f"{proto}: операций {len(ops)}, features {len(features)}; {Path(baseline).name}")
        if (ops, features) != declared:
            print(f"  дельта базы и манифеста: операции {sorted(ops ^ declared[0])}; features {sorted(features ^ declared[1])}")
            if states[proto] != group_states(test_groups, *declared):
                errors.append(f"{proto}: группы базы и манифеста различаются")
        for label, group in states[proto].items():
            print(f"  {label} ({len(group)}): {', '.join(group) or '∅'}")
        matrix.append("| " + " | ".join([proto, *(str(len(group)) for group in states[proto].values())]) + " |")
    backend = source("B/internal/caps/caps.go")
    for variable, expected in zip(("Declared", "Features"), caps["4"][3]):
        values = re.search(rf"var {variable} = \[\]string\{{(.*?)\}}", backend, re.S)[1]
        if set(quoted(values)) != expected:
            errors.append(f"Срез 4 манифеста расходится с caps.{variable}")
    print("Матрица тестов:")
    gate_counts = Counter()
    targets = {}
    predictions = Counter()
    for test, change in changed:
        layer, needs = registration(test)
        statuses = []
        if any(need.startswith("ruleField:") for need in needs):
            gate_counts["ruleField"] += 1
        if any(need.startswith("policyField:") for need in needs):
            gate_counts["policyField"] += 1
        for proto, data in caps.items():
            status, reason = forecast(test, needs, proto, data, states[proto], policy_fields, rule_fields, service_ops)
            statuses.append((status, reason))
            predictions[status] += 1
            declared = (*data[3], *data[2:])
            declared_result = forecast(test, needs, proto, declared, states[proto], policy_fields, rule_fields, service_ops)
            if status != declared_result[0]:
                print(f"  Дельта прогноза манифеста {test.ref}, {proto}: {status} → {declared_result[0]}")
        targets[test.name] = (test.ref, dict(zip(PROTOTYPES, statuses)))
        print(f"{test.ref} [{change}] {test.name}")
        print(f"  {layer}; needs: {', '.join(needs) or '∅'}")
        print("  " + " | ".join(f"{p} {s}: {why}" for p, (s, why) in zip(PROTOTYPES, statuses)))
        row = f"| `{test.ref}` | {change} | {layer} | " + ("<br>".join(f"`{n}`" for n in needs) or "∅")
        matrix.append(row + " | " + " | ".join(s for s, _ in statuses) + " |")
    print("Условия полей: " + ", ".join(f"{k} {v}" for k, v in sorted(gate_counts.items())))
    print("Прогнозы: " + ", ".join(f"{k} {v}" for k, v in sorted(predictions.items())))
    matches = Counter()
    print("Сопоставление с манифестом:")
    for proto, zone, number, name in manifest_rows():
        if name not in targets:
            continue
        ref, statuses = targets[name]
        status = statuses[proto][0]
        print(f"  B/{MANIFEST}:{number} {proto} {zone} {ref} {status}")
        matches[zone, status] += 1
    print("Строки манифеста: " + ", ".join(f"{zone} {status} {n}" for (zone, status), n in sorted(matches.items())))
    print("Дополнительные строки живого журнала:")
    for path, prefix in (
        ("tests/api-journal.js", "Журнал: q — слова"),
        ("tests/api-pages.js", "Страницы: каждый перечень"),
        ("tests/api-devices.js", "События детектора в наборе"),
        ("tests/api-archive.js", "replica в наборе"),
    ):
        test = next(test for name, test in tests(path).items() if name.startswith(prefix))
        layer, needs = registration(test)
        missing = lacks(needs, caps["4"], policy_fields, rule_fields, service_ops)
        rows = [f"{proto} {zone}:{number}" for proto, zone, number, name in manifest_rows() if name == test.name]
        print(f"  {test.ref} {layer}; needs: {', '.join(needs) or '∅'}; "
              f"4: {('SKIP ' + ', '.join(missing)) if missing else 'допущен'}; "
              f"манифест: {', '.join(rows) or '∅'}")
    report = ROOT / "docs/dev-notes/работа/simulate_caps.p4-model.1207419f.out.txt"
    if report.exists():
        lines = report.read_text(encoding="utf-8").splitlines()
        if f"rev={NEW};" not in lines[0]:
            errors.append("В отчёте образца другой пин")
        print(f"Образец 4: {lines[2]}")
        for test, _ in changed:
            hit = next((line for line in lines if line.startswith(("PASS ", "FAIL ", "SKIP "))
                        and test.name in line), None)
            if hit:
                print(f"  {test.ref} {hit[:4]} {test.name}")
    if args.inventory:
        print("\n".join(matrix))
        for error in errors:
            print(f"РАСХОЖДЕНИЕ: {error}")
    else:
        audit_note(source(f"B/{NOTE}"), matrix, errors)
    return bool(errors)


if __name__ == "__main__":
    raise SystemExit(main())
