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
            ["git", "-C", str(CONSOLEM), "rev-parse", "--short", "HEAD"],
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


def build_fixture(original, units, me):
    result = copy.deepcopy(original)
    validate_unit_links(units, original)
    result["units"] = copy.deepcopy(units)
    result["timezone"] = me["timezone"]
    result["me"] = {"userId": me["userId"]}

    users = result["access"]["users"]
    current = {
        "id": me["userId"],
        "login": me["login"],
        "name": me["name"],
        "enabled": True,
    }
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

    Разделы rules, journal и другие генератор не пересчитывает: соответствия исходных uid
    и uid стенда нет. Их тесты бакенд сейчас не объявляет, поэтому это предупреждение, а не отказ.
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
    kept = sum(user.get("id") != current for user in fixture["access"]["users"])
    print(f"access.users: текущий пользователь заменён, оставлено {kept}; остальной access оставлен")
    for name, value in original.items():
        if name in ("units", "me", "timezone", "access"):
            continue
        if isinstance(value, list):
            print(f"{name}: оставлено {len(value)}")
        elif isinstance(value, dict):
            print(f"{name}: оставлен как в исходном наборе ({len(value)} ключей)")
        else:
            print(f"{name}: оставлен как в исходном наборе")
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
    args = parser.parse_args(argv)
    try:
        expected = pinned_commit()
        actual = consolem_commit()
        if actual != expected:
            raise Refusal(f"consolem на коммите {actual}, а api/PIN требует {expected}")
        original = json.loads((CONSOLEM / "api/fixtures/one-domain.json").read_text(encoding="utf-8"))
        units, me = read_backend(args.backend)
        fixture = build_fixture(original, units, me)
        write_output(Path(args.out), fixture)
        print_summary(original, fixture)
        return 0
    except (Refusal, KeyError, TypeError, json.JSONDecodeError) as exc:
        print(f"stand-fixture: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
