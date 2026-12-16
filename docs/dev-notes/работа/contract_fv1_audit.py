#!/usr/bin/env python3
"""Сверяет инвентаризацию смены учётки и ссылки заметки ФВ-0."""

from collections import Counter
from functools import cache
import json
from pathlib import Path
import re
import subprocess


ROOT = Path(__file__).resolve().parents[3]
CONSOLE = ROOT.parent / "consolem"
PIN = "0df3d9da"
NOTE = "docs/dev-notes/контракт-фв1.md"
MANIFEST = "tests/acceptance/manifest.yaml"
PASSED = "tests/acceptance/passed-4.txt"
FIXTURE = "tests/fakengp/data/one-domain.json"
BASELINE = "docs/dev-notes/работа/simulate_caps.p4-plan.0df3d9da.out.txt"
EXPECTED = {
    "access": 8, "archive": 1, "automation": 6, "cluster": 1, "hardware": 12,
    "pages": 1, "read": 3, "rules": 4, "units": 2,
}
ACTIONS = ("ничего", "known_fail 142012Z", "правка набора")
TEST = re.compile(r'^\s+test\(("(?:[^"\\]|\\.)*")')
MANIFEST_ROW = re.compile(r'^      - (?:\{test: )?("(?:[^"\\]|\\.)*")')
REF = re.compile(
    r"(?<![\w./-])((?:C/|tests/|internal/|docs/|scripts/|api/|cmd/)"
    r"[\w./-]+):(\d+)(?:[–-](\d+))?"
)
HELPERS = {
    "access": ("managerEnv", "asRole"),
    "archive": ("lowEnv",),
    "automation": ("envWith",),
    "hardware": ("actAs",),
    "units": ("asView",),
}
ANCHORS = {
    "C/tests/harness.js:122": "opts.actAs",
    "C/tests/harness.js:136": '"/test/reset"',
    "C/api/BACKEND.md:511": "hiddenIds",
    "C/api/BACKEND.md:609": "дальнейшие запросы идут от имени",
    "C/tests/api-access.js:321": "g.deviceIds[0]",
    "C/tests/api-access.js:330": "папки объекта на месте",
    "C/tests/api-access.js:530": "actAs: user.login",
    "C/tests/api-access.js:693": '"/test/act-as"',
    "C/tests/api-archive.js:843": '"/test/act-as"',
    "C/tests/api-automation.js:454": 'cam === "FULL"',
    "C/tests/api-automation.js:491": "(who || guard).login",
    "C/tests/api-hardware.js:653": "!canSetup(u)",
    "C/tests/api-hardware.js:700": '403, "PERMISSION_DENIED"',
    "C/tests/api-hardware.js:709": '403, "PERMISSION_DENIED"',
    "C/tests/api-pages.js:183": "hidden.deviceIds.slice(0, 2)",
    "C/tests/api-pages.js:194": "hidden.deviceIds.length - 2",
    "C/tests/api-read.js:130": "данные стенда те же",
    "internal/httpapi/devlogin.go:243": "login = state.actor",
    "internal/httpapi/operations.go:70": "CanSetupDevices(ctx)",
    "internal/httpapi/rules.go:34": "accessIndex(ctx, source, system, session)",
    "internal/httpapi/access.go:130": "source.Index(sctx, sys)",
    "internal/httpapi/units.go:70": "filter.IDs == nil",
    "internal/index/list.go:73": "i.sees(uid)",
    "internal/index/list.go:252": "return 0",
    "tests/fakengp/access_seed.go:53": 'role["objectAccess"]',
    "tests/fakengp/fixture.go:449": "u.RoleIDs",
    "tests/fakengp/fixture.go:702": "VideoAP: u.UID",
    "tests/fakengp/fixture.go:849": "cameraByAP[uid]",
    "tests/fakengp/security_model.go:113": "sec.addAssignment",
    "tests/fakengp/security_effective.go:48": "CAMERA_ACCESS_FORBID",
    "tests/fakengp/security_effective.go:59": "role.Objects[camera.VideoAP]",
    "tests/fakengp/security_effective.go:63": "folderCameraAccessLocked",
    "tests/fakengp/config.go:241": "CAMERA_ACCESS_MONITORING",
    "docs/plans/ФВ-1-фильтр-видимости.md:74": "Устройство видно",
    "docs/plans/ФВ-1-фильтр-видимости.md:257": "К-65",
}


def git(*args):
    return subprocess.check_output(["git", "-C", str(CONSOLE), *args])


@cache
def lines(path):
    if path.startswith("C/"):
        source = git("show", f"{PIN}:{path[2:]}").decode()
    else:
        source = (ROOT / path).read_text(encoding="utf-8")
    return source.splitlines()


def inventory():
    files = git("ls-tree", "-r", "--name-only", PIN, "tests").decode().splitlines()
    counts, tests, direct, helpers, root_only = Counter(), {}, [], [], []
    api_files = [path for path in files if re.fullmatch(r"tests/api-[^/]+\.js", path)]
    for path in api_files:
        name = Path(path).stem.removeprefix("api-")
        title = None
        calls = "|".join(re.escape(helper) for helper in HELPERS.get(name, ())) or r"(?!)"
        for number, line in enumerate(lines(f"C/{path}"), 1):
            if "actAs" in line:
                counts[name] += 1
            if start := TEST.match(line):
                title = (number, json.loads(start[1]))
            if line.startswith("  }"):
                title = None
            if line.lstrip().startswith("//"):
                continue
            uses_route = bool(re.search(r'\b(?:ok|call)\("POST", "/test/act-as"', line))
            if uses_route:
                direct.append(f"C/{path}:{number}")
            if not title or number == title[0]:
                continue
            use_helper = bool(re.search(rf"\b(?:{calls})\(", line))
            if use_helper:
                helpers.append(f"C/{path}:{number}")
            if use_helper or uses_route or re.search(r"\bactAs\s*:", line):
                key = f"C/{path}:{title[0]}"
                if use_helper and re.search(r'\{ login: "root" \}', line):
                    root_only.append(f"C/{path}:{number}")
                    continue
                tests.setdefault(key, (title[1], []))[1].append(number)
    return counts, tests, direct, helpers, root_only


def manifest_rows():
    rows = []
    prototype = field = None
    for number, line in enumerate(lines(MANIFEST), 1):
        if line == "prototypes:":
            prototype = ""
        if prototype is None:
            continue
        if match := re.match(r'^  - id: "([^"]+)"', line):
            prototype, field = match[1], None
        elif match := re.match(r"^    ([a-z_]+):", line):
            field = match[1]
        elif match := MANIFEST_ROW.match(line):
            rows.append((number, prototype, field, json.loads(match[1])))
    return rows


def matches(title, row):
    return title == row or title.startswith(row + " — ")


def baseline_rows():
    rows = []
    for number, line in enumerate(lines(BASELINE), 1):
        if match := re.match(r"^(PASS|FAIL|SKIP)  (?:\[[^]]+\] )?(.*)$", line):
            rows.append((number, match[1], match[2]))
    return rows


def fixture_facts(check):
    fake = (ROOT / FIXTURE).read_bytes()
    check(fake == git("show", f"{PIN}:api/fixtures/one-domain.json"), "копии one-domain различаются")
    fixture = json.loads(fake)
    access = fixture["access"]
    roles = {role["id"]: role for role in access["roles"]}
    by_login = {user["login"]: user for user in access["users"]}
    users = access["users"]

    def browser_roles(user):
        group_roles = [
            role_id for group in access["groups"] if user["id"] in group["memberIds"]
            for role_id in group["roleIds"]
        ]
        return [roles[role_id] for role_id in user["roleIds"] + group_roles]

    def direct_roles(user):
        return [roles[role_id] for role_id in user["roleIds"]]

    def has(user, feature):
        return any(role["global"]["unr"] or feature in role["global"]["feat"] for role in browser_roles(user))

    me = fixture["me"]["userId"]
    admin = next(role for role in roles.values() if role["global"]["unr"])
    base = next(role for role in roles.values() if not role["global"]["unr"] and not role["folderAccess"])
    plain = next(user for user in users if user["enabled"] and not any(r["global"]["unr"] for r in browser_roles(user)))
    other = next(user for user in users if user["enabled"] and user["id"] != me and has(user, "DEVICES_SETUP") and any(r["global"]["unr"] for r in browser_roles(user)))
    low = next(user for user in users if user["enabled"] and not has(user, "DEVICES_SETUP"))
    no_setup = next(user for user in users if user["enabled"] and browser_roles(user) and not has(user, "DEVICES_SETUP"))
    key_user = next(user for user in users if user["id"] != me and user["enabled"] and not user["catalogId"] and not user["expiresDate"] and not any(r["global"]["unr"] for r in browser_roles(user)))
    key_reader = next(
        user for user in users if user["id"] not in (me, plain["id"], key_user["id"])
        and user["enabled"] and not user["catalogId"] and not user["expiresDate"]
        and not any(r == admin for r in browser_roles(user))
        and not any("USERS_RIGHTS_SETUP" in r["global"]["feat"] for r in direct_roles(user))
    )
    selectors = {
        "обычный пользователь и управляющий": (plain["login"], "commissioning"),
        "другой администратор": (other["login"], "admin"),
        "читатель архива": (low["login"], "ivan"),
        "без DEVICES_SETUP для операций": (no_setup["login"], "ivan"),
        "получатель ключа": (key_user["login"], "commissioning"),
        "читатель ключа": (key_reader["login"], "installer2"),
        "роль для синтетических учёток": (base["name"], "Пусконаладчик"),
    }
    for label, (actual, expected) in selectors.items():
        check(actual == expected, f"{label}: {actual!r} вместо {expected!r}")
        print(f"Набор: {label} → {actual}")
    for login in ("root", "admin", "commissioning", "installer2", "ivan", "olga", "elena", "auditor"):
        user = by_login[login]
        direct = [role["name"] for role in direct_roles(user)]
        browser = [role["name"] for role in browser_roles(user)]
        print(f"Роли {login}: подделка={', '.join(direct) or '∅'}; выбор consolem={', '.join(browser) or '∅'}")
    check(not direct_roles(low) and not direct_roles(no_setup), "у узкой учётки появились прямые роли")
    check(base["kindAccess"]["cam"] == "FULL" and not base["objectAccess"], "права Пусконаладчика изменились")
    check({"DEVICES_SETUP", "ARCHIVES_SETUP"} <= set(base["global"]["feat"]), "функции Пусконаладчика изменились")
    check(by_login["olga"]["roleUntil"] and len(direct_roles(by_login["olga"])) == 1, "изменилось назначение Ольги")
    check(by_login["installer2"]["roleUntil"] and len(direct_roles(by_login["installer2"])) == 1, "изменилось назначение монтажника")

    device_types = {
        "camera", "ipsrv", "channel", "mic", "spk", "sensor", "relay", "storage",
        "det", "eventsrc", "acfa", "acfa_sensor", "acfa_lock", "acfa_fence", "export", "email", "sms",
    }
    units = fixture["units"]
    devices = [unit for unit in units if unit["kind"] in device_types]
    folders = [unit for unit in units if unit["kind"] == "folder"]
    members = [(folder, [unit for unit in devices if folder["uid"] in unit.get("folders", [])]) for folder in folders]
    populated, first = next((folder, items[0]) for folder, items in members if items)
    hidden, members_hidden = next((folder, items) for folder, items in members if len(items) > 2)
    masked = [unit["uid"] for unit in members_hidden[:2]]
    explicit = [unit["uid"] for unit in devices[:3]]
    check((populated["name"], first["name"]) == ("Входная группа", "Главный вход"), "изменилась цель проверки папок")
    check(hidden["name"] == "Помещения", "изменилась папка проверки hiddenIds")
    check([unit["name"] for unit in members_hidden[:2]] == ["Парковка", "Переговорная"], "изменились stand.hiddenIds")
    check(not set(masked) & set(explicit), "stand.hiddenIds пересеклись с ids= в тесте")
    check(not fixture.get("stand", {}).get("hiddenIds"), "исходный набор задаёт stand.hiddenIds")
    check(not fixture["archiveWatches"], "в наборе появились обходы")
    absent_kinds = {"spk", "security_controller/CONTROLLER", "security_controller/SENSOR", "eventsrc", "relay", "sensor"}
    check(not absent_kinds & {unit["kind"] for unit in units},
          "появился целевой вид для сценариев вне среза")
    guard = direct_roles(by_login["olga"])[0]
    check(not {"DEVICES_SETUP", "ARCHIVES_SETUP"} & set(guard["global"]["feat"]), "изменились функции Охраны")
    check(guard["objectAccess"].get(masked[0], {}).get("cam") == "FULL", "у Охраны изменился допуск к Парковке")
    check(fixture["archiveScans"][0]["deviceId"] == first["uid"], "изменилась камера первого скана")
    print(f"Набор: первый член {populated['name']} → {first['name']} ({first['uid']})")
    print(f"Набор: {hidden['name']}, stand.hiddenIds={', '.join(masked)}; ids= из теста: {', '.join(explicit)}")


def main():
    errors = []

    def check(condition, message):
        if not condition:
            errors.append(message)

    note = lines(NOTE)
    counts, tests, direct, helpers, root_only = inventory()
    check(dict(counts) == EXPECTED, f"распределение строк actAs: {dict(counts)}")
    print("Строки с буквальным actAs:")
    for name, count in sorted(counts.items()):
        print(f"  api-{name}.js: {count}")
    print(f"Всего actAs: {sum(counts.values())}")
    print(f'Места вызова POST /test/act-as, включая тело помощника: {len(direct)} ({", ".join(direct)})')
    print(f"Вызовы помощников в теле тестов: {len(helpers)}, из них только root в отдельном тесте: {len(root_only)}")
    hidden_test = "C/tests/api-pages.js:181"
    tests[hidden_test] = ("Объекты: один член — порядок по имени; ids — до idsMax; папка — постоянная цена, скрытое не показывается", [183])
    fixture_facts(check)
    records = {}
    for line in note:
        match = re.match(r"^\| `(C/tests/api-[\w-]+\.js:\d+)`[^|]*\|", line)
        if not match:
            continue
        parts = [cell.strip() for cell in line.strip("|").split("|")]
        check(len(parts) == 7, f"{match[1]}: ожидаются 7 ячеек")
        check(match[1] not in records, f"повтор строки {match[1]}")
        records[match[1]] = parts
    check(set(records) == set(tests), f"таблица: пропуски {sorted(tests.keys() - records.keys())}, лишние {sorted(records.keys() - tests.keys())}")
    rows = manifest_rows()
    baseline = baseline_rows()
    passed = lines(PASSED)
    totals, manifest_counts, actor_manifest_counts = Counter(), Counter(), Counter()
    for key, (title, uses) in tests.items():
        manifest = [(num, proto, field) for num, proto, field, row in rows if matches(title, row)]
        ratchet = [number for number, row in enumerate(passed, 1) if matches(title, row)]
        listed = {
            "есть в YAML": bool(manifest),
            "required": any(field == "required" for _, _, field in manifest),
            "храповик": bool(ratchet),
        }
        manifest_counts.update(listed)
        if key != hidden_test:
            actor_manifest_counts.update(listed)
        refs = ", ".join(f"{num} ({proto}/{field})" for num, proto, field in manifest) or "—"
        sample = [(num, status) for num, status, report_title in baseline if matches(report_title, title)]
        print(f"{key} → {title} [вызовы {','.join(map(str, uses))}]. "
              f"YAML: {refs}. Храповик: {ratchet or '—'}. Образец: {sample or '—'}")
        if key not in records or len(records[key]) != 7:
            continue
        row = records[key]
        action = row[-1].replace("`", "").split(" — ", 1)[0]
        totals[action] += 1
        check(action in ACTIONS, f"{key}: неизвестное действие {action!r}")
        yaml_refs = [int(ref) for ref in re.findall(rf"{re.escape(MANIFEST)}:(\d+)", row[1])]
        passed_refs = [int(ref) for ref in re.findall(rf"{re.escape(PASSED)}:(\d+)", row[1])]
        check(yaml_refs == [num for num, _, _ in manifest], f"{key}: неверные ссылки YAML {yaml_refs}")
        check(passed_refs == ratchet, f"{key}: неверная ссылка на храповик {passed_refs}")
        check("tests/fakengp/" in row[2], f"{key}: нет опоры об учётке")
    print(f"Тесты со сменой учётки: {len(tests) - 1}; отдельная строка hiddenIds: 1")
    for key in ("есть в YAML", "required", "храповик"):
        print(f"Из всей таблицы {key}: {manifest_counts[key]}; из тестов со сменой учётки: {actor_manifest_counts[key]}")
    for action in ACTIONS:
        print(f"Действие «{action}»: {totals[action]}")

    for ref, expected in ANCHORS.items():
        path, number = ref.rsplit(":", 1)
        source = lines(path)
        check(int(number) <= len(source) and expected in source[int(number) - 1], f"{ref}: нет {expected!r}")
    references = sorted(set(REF.findall("\n".join(note))))
    for path, start, end in references:
        try:
            source = lines(path)
        except (OSError, subprocess.CalledProcessError):
            check(False, f"{path}: файл отсутствует")
            continue
        first, last = int(start), int(end or start)
        if 1 <= first <= last <= len(source):
            print(f"{path}:{start}{'-' + end if end else ''} → {source[first - 1].strip()}")
        else:
            check(False, f"{path}:{first}-{last}: за пределами файла")
    print(f"Опор: {len(ANCHORS)}, уникальных ссылок: {len(references)}, расхождений: {len(errors)}")
    for error in errors:
        print(f"  {error}")
    return bool(errors)


if __name__ == "__main__":
    raise SystemExit(main())
