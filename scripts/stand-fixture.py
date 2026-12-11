#!/usr/bin/env python3
"""Собрать копию api и tests consolem с набором, который отдаёт бакенд."""

import argparse
import copy
import json
import shutil
import subprocess
import sys
import urllib.error
import urllib.parse
import urllib.request
import uuid
from collections import Counter
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
CONSOLEM = ROOT.parent / "consolem"


class Refusal(Exception):
    pass


def pinned_commit():
    pins = {}
    for line in (ROOT / "api/PIN").read_text(encoding="utf-8").splitlines():
        if "=" in line:
            key, value = line.split("=", 1)
            pins[key] = value
    try:
        return pins["commit"]
    except KeyError as exc:
        raise Refusal("В api/PIN нет commit") from exc


def consolem_commit():
    try:
        return subprocess.run(
            ["git", "-C", str(CONSOLEM), "rev-parse", "--short=7", "HEAD"],
            check=True, capture_output=True, text=True,
        ).stdout.strip()
    except (OSError, subprocess.CalledProcessError) as exc:
        raise Refusal(f"Не удалось прочитать коммит consolem: {exc}") from exc


def request_json(backend, method, path, body=None):
    data = None if body is None else json.dumps(body, ensure_ascii=False).encode("utf-8")
    request = urllib.request.Request(
        backend.rstrip("/") + path,
        data=data,
        method=method,
        headers={"Content-Type": "application/json"},
    )
    try:
        with urllib.request.urlopen(request, timeout=120) as response:
            return json.load(response)
    except urllib.error.HTTPError as exc:
        detail = exc.read(65536).decode("utf-8", errors="replace")
        raise Refusal(f"{method} {path}: HTTP {exc.code}: {detail}") from exc
    except (urllib.error.URLError, TimeoutError, json.JSONDecodeError) as exc:
        raise Refusal(f"{method} {path}: {exc}") from exc


def read_pages(backend, path, query=None):
    items, cursor, seen = [], None, set()
    while True:
        params = dict(query or {})
        if cursor is not None:
            params["cursor"] = cursor
        page = request_json(backend, "GET", path + "?" + urllib.parse.urlencode(params))
        if not isinstance(page.get("items"), list):
            raise Refusal(f"GET {path}: в ответе нет списка items")
        items.extend(page["items"])
        cursor = page.get("nextCursor")
        if not cursor:
            return items
        if cursor in seen:
            raise Refusal(f"GET {path}: повторился nextCursor {cursor}")
        seen.add(cursor)


def read_access_users(backend):
    """Пользователи NGP по GET /access/users (3.2); None — бакенд операцию не объявил (404)."""
    try:
        return read_pages(backend, "/access/users", {"limit": "1000"})
    except Refusal as exc:
        if "HTTP 404" in str(exc):
            return None
        raise


def read_access_builtin_admin(backend):
    """Встроенная роль администратора (global.unr == True) по GET /access; None — 404 или не найдена."""
    try:
        body = request_json(backend, "GET", "/access")
    except Refusal as exc:
        if "HTTP 404" in str(exc):
            return None
        raise
    roles = body.get("roles")
    if not isinstance(roles, list):
        return None
    for role in roles:
        if (role.get("global") or {}).get("unr") is True:
            return role
    return None


def read_backend(backend):
    request_json(backend, "POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False})
    me = request_json(backend, "GET", "/me")
    units = []
    cursor = None
    seen_cursors = set()
    while True:
        query = {"limit": "1000"}
        if cursor is not None:
            query["cursor"] = cursor
        page = request_json(backend, "GET", "/units?" + urllib.parse.urlencode(query))
        if not isinstance(page.get("items"), list):
            raise Refusal("GET /units: в ответе нет списка items")
        units.extend(page["items"])
        cursor = page.get("nextCursor")
        if not cursor:
            return units, me
        if cursor in seen_cursors:
            raise Refusal(f"GET /units: повторился nextCursor {cursor}")
        seen_cursors.add(cursor)


def property_references(schema, value, path):
    if schema is None or value is None:
        return
    if schema.get("x-ref") and isinstance(value, str):
        yield path, value
        return
    if isinstance(value, list):
        for index, item in enumerate(value):
            yield from property_references(schema.get("items"), item, f"{path}[{index}]")
        return
    if isinstance(value, dict):
        properties = schema.get("properties", {})
        for key, item in value.items():
            yield from property_references(properties.get(key), item, f"{path}/{key}")


def validate_unit_links(units, original):
    known = set()
    for unit in units:
        uid = unit.get("uid")
        if not isinstance(uid, str) or not uid:
            raise Refusal("Бакенд отдал объект без непустого uid")
        if uid in known:
            raise Refusal(f"Бакенд отдал повторный uid {uid}")
        known.add(uid)

    schemas = {kind.get("kind"): kind.get("schema", {}) for kind in original.get("kinds", [])}
    for unit in units:
        uid = unit["uid"]

        def check(value, path):
            if value is not None and value not in known:
                raise Refusal(f"Объект {uid}: висячая ссылка {path} → {value}")

        for field in ("parentId", "domainId", "serverId", "archiveId"):
            check(unit.get(field), f"/{field}")
        for index, folder in enumerate(unit.get("folders") or []):
            check(folder, f"/folders[{index}]")

        schema = schemas.get(unit.get("kind"), {})
        for name, property_schema in schema.get("properties", {}).items():
            if name not in unit.get("properties", {}):
                continue
            for path, target in property_references(property_schema, unit["properties"][name], f"/properties/{name}"):
                check(target, path)

        observed = unit.get("status", {}).get("observed", {})
        if isinstance(observed, dict):
            check(observed.get("serverId"), "/status/observed/serverId")
        inherited = unit.get("inherited", {})
        if isinstance(inherited, dict):
            for name, value in inherited.items():
                if isinstance(value, dict):
                    check(value.get("uid"), f"/inherited/{name}/uid")


# Пространство имён uuid5 для id учёток стенда, если бакенд не отдаёт GET /access/users (до 3.2).
STAND_USER_NS = uuid.UUID("5e7a2c1d-0000-4000-8000-00000000c0de")


def stand_access_users(original_users, current, stand_users, backend_users=None):
    """Учётки стенда вместо пользователей one-domain (план С, 3.5; находка Б-2).

    Текущая учётка (/me) — первой, остальные — в порядке desired.json: тест actAs берёт
    первую включённую не-me (../consolem/tests/api-read.js:264). Поля, кроме login, name
    и id, копируются из учётки one-domain той же роли: admin — из учётки me, остальные —
    из первой учётки с другими ролями.
    """
    if not any(user.get("login") == current["login"] for user in stand_users):
        raise Refusal(f"desired.json: нет учётки текущего входа {current['login']}")
    admin = next((u for u in original_users if u.get("login") == current["login"]), original_users[0])
    narrow = next((u for u in original_users if u.get("roleIds") != admin.get("roleIds")), None)
    by_login = {u["login"].lower(): u for u in backend_users or [] if u.get("login")}
    result = []
    for wanted in stand_users:
        if wanted["login"] == current["login"]:
            template, fields = admin, current
        else:
            template = admin if wanted.get("role") == "admin" else narrow
            if template is None:
                raise Refusal(f"в one-domain нет учётки с ролью не admin для {wanted['login']}")
            fields = {
                "id": str(uuid.uuid5(STAND_USER_NS, wanted["login"])),
                "login": wanted["login"],
                "name": wanted["login"],
                "enabled": True,
            }
        if backend_users is not None and wanted["login"] != current["login"]:
            # ПС-7 приёмки 3.2: тест под actAs ищет себя в снимке по id набора; id, имя и почта —
            # как у учётки в NGP (GET /access/users), а не uuid5 и шаблон one-domain.
            backend = by_login.get(wanted["login"].lower())
            if backend is None:
                raise Refusal(f"GET /access/users: нет учётки стенда {wanted['login']}")
            fields = {"id": backend["id"], "login": wanted["login"], "name": backend.get("name", wanted["login"]),
                      "email": backend.get("email", ""), "enabled": True}
        user = copy.deepcopy(template)
        user.update(fields)
        result.append(user)
    if backend_users is not None:
        # ПС-7 приёмки 3.2: с 3.2 сброс заводит в NGP пользователей one-domain с их id, кроме учёток
        # стенда (internal/standreset/access.go, PlanAccess) — в наборе они идут после учёток стенда.
        taken = {user["login"].lower() for user in result} | {current["login"].lower()}
        result.extend(copy.deepcopy(u) for u in original_users if u.get("login", "").lower() not in taken)
    return result


def clear_role_rights(roles):
    """ПС-8 приёмки 3.2: права ролей на папки и объекты сброс стенда в NGP не пишет
    (internal/standreset/access_ngp.go, NGPAccess) — в наборе стенда их нет, иначе тест ждёт
    объекты роли, которых у стенда нет."""
    for role in roles:
        for name in ("folderAccess", "objectAccess"):
            if name in role:
                role[name] = {}


BUILTIN_ADMIN_SYNC_FIELDS = ("name", "comment", "loginSchedule", "supervision", "global", "kindAccess")


def sync_builtin_admin_role(roles, backend_admin):
    """Подставляет поля встроенной роли администратора из GET /access стенда (ПЗ 0.11.3).

    На реальном NGP у встроенной роли admin global.unr=true и пустые feat/FORBID в kindAccess,
    а в one-domain.json — полные права; без синхронизации apply(draft()) падает с 409 BUILTIN."""
    if not backend_admin:
        return
    for role in roles:
        if (role.get("global") or {}).get("unr") is True:
            for field in BUILTIN_ADMIN_SYNC_FIELDS:
                if field in backend_admin:
                    role[field] = copy.deepcopy(backend_admin[field])
            break


# Разделы набора, uid объектов в которых генератор переводит на объекты стенда (ПС-2 приёмки 3.3).
RULE_SECTIONS = ("rules", "ruleVersions", "ruleFires")


def string_values(value):
    if isinstance(value, dict):
        for item in value.values():
            yield from string_values(item)
    elif isinstance(value, list):
        for item in value:
            yield from string_values(item)
    elif isinstance(value, str):
        yield value


def replace_strings(value, mapping):
    if isinstance(value, dict):
        return {key: replace_strings(item, mapping) for key, item in value.items()}
    if isinstance(value, list):
        return [replace_strings(item, mapping) for item in value]
    if isinstance(value, str):
        return mapping.get(value, value)
    return value


def rule_unit_mapping(original, units):
    """uid объектов исходного набора, на которые ссылаются правила, → uid объектов стенда.

    Сначала — объект стенда того же вида и с тем же именем; остальным — свободный объект
    того же вида по порядку имён. Без свободного объекта — отказ: иначе тесты правил шли бы
    на целях, которых у стенда нет (rule.targetGone).
    """
    original_units = {unit["uid"]: unit for unit in original.get("units", [])}
    referenced = []
    for name in RULE_SECTIONS:
        for value in string_values(original.get(name, [])):
            if value in original_units and value not in referenced:
                referenced.append(value)
    by_name = {}
    for unit in units:
        by_name.setdefault((unit.get("kind"), unit.get("name")), unit["uid"])
    taken = set()
    for unit in original_units.values():
        uid = by_name.get((unit.get("kind"), unit.get("name")))
        if uid is not None:
            taken.add(uid)
    free = sorted((unit for unit in units if unit["uid"] not in taken),
                  key=lambda unit: (unit.get("name") or "", unit["uid"]))
    mapping = {}
    for old in referenced:
        unit = original_units[old]
        new = by_name.get((unit.get("kind"), unit.get("name")))
        if new is None:
            new = next((u["uid"] for u in free if u.get("kind") == unit.get("kind") and u["uid"] not in taken), None)
            if new is None:
                raise Refusal(f"правила ссылаются на {unit.get('kind')} «{unit.get('name')}» ({old}), "
                              f"а у стенда нет такого объекта и нет свободного объекта этого вида")
            taken.add(new)
        mapping[old] = new
    return mapping


def build_fixture(original, units, me, stand_users=None, backend_users=None, backend_admin=None):
    result = copy.deepcopy(original)
    validate_unit_links(units, original)
    result["units"] = copy.deepcopy(units)
    result["timezone"] = me["timezone"]
    result["me"] = {"userId": me["userId"]}
    mapping = rule_unit_mapping(original, units)
    for name in RULE_SECTIONS:
        if name in result:
            result[name] = replace_strings(result[name], mapping)

    roles = result["access"].get("roles", [])
    sync_builtin_admin_role(roles, backend_admin)
    clear_role_rights(roles)
    users = result["access"]["users"]
    current = {
        "id": me["userId"],
        "login": me["login"],
        "name": me["name"],
        "enabled": True,
    }
    if stand_users is not None:
        result["access"]["users"] = stand_access_users(users, current, stand_users, backend_users)
        return result
    for index, user in enumerate(users):
        if user.get("login") == me["login"]:
            replacement = copy.deepcopy(user)
            replacement.update(current)
            users[index] = replacement
            break
    else:
        users.append(current)
    return result


def write_output(out, fixture):
    out_api = out / "api"
    out_tests = out / "tests"
    for target in (out_api, out_tests):
        if target.exists():
            shutil.rmtree(target)
    out.mkdir(parents=True, exist_ok=True)
    shutil.copytree(CONSOLEM / "api", out_api)
    shutil.copytree(CONSOLEM / "tests", out_tests)

    (out_api / "fixtures/one-domain.json").write_text(
        json.dumps(fixture, ensure_ascii=False, indent=1) + "\n", encoding="utf-8",
    )
    fixture_js = CONSOLEM / "api/fixture.js"
    lines = fixture_js.read_text(encoding="utf-8").splitlines(keepends=True)
    prefix = "window.CONSOLEM_FIXTURES="
    for index, line in enumerate(lines):
        if line.startswith(prefix):
            assignments = json.loads(line[len(prefix):].strip().removesuffix(";"))
            assignments["one-domain"] = fixture
            lines[index] = prefix + json.dumps(assignments, ensure_ascii=False, separators=(",", ":")) + ";\n"
            break
    else:
        raise Refusal(f"В {fixture_js} нет {prefix.strip()}")
    (out_api / "fixture.js").write_text("".join(lines), encoding="utf-8")


def version_locations(value, path=()):
    counts = Counter()
    if isinstance(value, dict):
        for key, item in value.items():
            if key == "version":
                counts[".".join(path + ("version",)).replace(".[]", "[]")] += 1
            else:
                counts.update(version_locations(item, path + (key,)))
    elif isinstance(value, list):
        for item in value:
            counts.update(version_locations(item, path + ("[]",)))
    return counts


def stale_references(original, fixture):
    """Пути в оставленных разделах, где стоит uid исходного набора, которого нет у бакенда.

    Разделы RULE_SECTIONS генератор пересчитывает (rule_unit_mapping); journal и другие — нет:
    соответствия исходных uid и uid стенда для них нет. Их тесты бакенд сейчас не объявляет,
    поэтому это предупреждение, а не отказ.
    """
    stale = {unit["uid"] for unit in original.get("units", [])} - {unit["uid"] for unit in fixture["units"]}
    counts = Counter()

    def walk(value, path):
        if isinstance(value, dict):
            for key, item in value.items():
                walk(item, f"{path}.{key}")
        elif isinstance(value, list):
            for item in value:
                walk(item, f"{path}[]")
        elif isinstance(value, str) and value in stale:
            counts[path] += 1

    for name, value in fixture.items():
        if name not in ("units", "me", "timezone"):
            walk(value, name)
    return counts


def print_summary(original, fixture):
    print(f"units: заменено {len(fixture['units'])} (в исходном наборе {len(original['units'])})")
    print("me: заменён по GET /me; timezone: заменён по GET /me")
    current = fixture["me"]["userId"]
    logins = ", ".join(user["login"] for user in fixture["access"]["users"])
    print(f"access.users: учётки стенда из desired.json ({logins}); у ролей folderAccess и objectAccess очищены; остальной access оставлен")
    for name, value in original.items():
        if name in ("units", "me", "timezone", "access"):
            continue
        if isinstance(value, list):
            print(f"{name}: оставлено {len(value)}")
        elif isinstance(value, dict):
            print(f"{name}: оставлен как в исходном наборе ({len(value)} ключей)")
        else:
            print(f"{name}: оставлен как в исходном наборе")
    names = {unit["uid"]: unit.get("name") for unit in original.get("units", []) + fixture["units"]}
    for old, new in rule_unit_mapping(original, fixture["units"]).items():
        print(f"правила: «{names.get(old)}» {old} → «{names.get(new)}» {new}")
    stale = stale_references(original, fixture)
    if stale:
        print(f"ПРЕДУПРЕЖДЕНИЕ: в оставленных разделах {sum(stale.values())} ссылок на uid исходного набора, которых нет у бакенда:")
        for path, count in sorted(stale.items()):
            print(f"  {path}: {count}")
    print("Версии не пересчитываются (риск Р-2); поля version в наборе:")
    for path, count in version_locations(fixture).items():
        print(f"  {path}: {count}")


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--backend", required=True, help="адрес бакенда, например http://127.0.0.1:18081")
    parser.add_argument("--out", default=".run/stand-c", help="каталог результата")
    parser.add_argument("--desired", default=str(ROOT / "tests/stand/desired.json"),
                        help="желаемое состояние стенда: учётки access.users (раздел users)")
    args = parser.parse_args(argv)
    try:
        expected = pinned_commit()
        actual = consolem_commit()
        if actual != expected:
            raise Refusal(f"consolem на коммите {actual}, а api/PIN требует {expected}")
        original = json.loads((CONSOLEM / "api/fixtures/one-domain.json").read_text(encoding="utf-8"))
        stand_users = json.loads(Path(args.desired).read_text(encoding="utf-8"))["users"]
        units, me = read_backend(args.backend)
        backend_users = read_access_users(args.backend)
        backend_admin = read_access_builtin_admin(args.backend)
        fixture = build_fixture(original, units, me, stand_users, backend_users, backend_admin)
        write_output(Path(args.out), fixture)
        print_summary(original, fixture)
        return 0
    except (Refusal, KeyError, TypeError, json.JSONDecodeError) as exc:
        print(f"stand-fixture: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
