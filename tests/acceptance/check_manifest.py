#!/usr/bin/env python3
"""Сверка operations манифеста с operationId контракта (ADR-004, правило 6)."""
import argparse
import json
import os
import re
import sys

import yaml

from run import ACCEPTED_STATES, _matches_name

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))


def contract_operations(path):
    with open(path, encoding="utf-8") as f:
        spec = json.load(f)
    return {m["operationId"] for item in spec["paths"].values()
            for m in item.values() if isinstance(m, dict) and "operationId" in m}


def stand_known_fail_errors(manifest):
    errors = []
    accepted_before = []
    for prototype in manifest.get("prototypes", []):
        prototype_id = prototype.get("id")
        protected = list(prototype.get("required", []))
        for earlier in accepted_before:
            protected.extend(earlier.get("required", []))
            passed_path = os.path.join(HERE, "passed-%s.txt" % earlier["id"])
            if os.path.exists(passed_path):
                with open(passed_path, encoding="utf-8") as f:
                    protected.extend(line.strip() for line in f if line.strip())
        for entry in prototype.get("stand_known_fail", []):
            if not isinstance(entry, dict):
                errors.append("прототип %s: stand_known_fail должен содержать объекты" % prototype_id)
                continue
            for field in ("test", "reason", "decision"):
                value = entry.get(field)
                if not isinstance(value, str) or not value.strip():
                    errors.append(
                        "прототип %s: stand_known_fail.%s должен быть непустой строкой"
                        % (prototype_id, field)
                    )
            if "overrides_required" in entry and not isinstance(entry["overrides_required"], bool):
                errors.append(
                    "прототип %s: stand_known_fail.overrides_required должен быть bool" % prototype_id
                )
            name = entry.get("test")
            if not isinstance(name, str) or not name.strip() or entry.get("overrides_required") is True:
                continue
            for protected_name in protected:
                if _matches_name(protected_name, name):
                    errors.append(
                        "прототип %s: stand_known_fail %r перекрывает обязательную или принятую раньше строку; "
                        "нужен overrides_required: true" % (prototype_id, name)
                    )
                    break
        if prototype.get("state") in ACCEPTED_STATES:
            accepted_before.append(prototype)
    return errors


EXTRA_RUN_NAME = re.compile(r"^[a-z0-9][a-z0-9-]*$")


def extra_runs_errors(manifest):
    """Дополнительные прогоны на своём наборе (run.py --extra-run, план 3.1, раздел 4.4)."""
    errors = []
    for prototype in manifest.get("prototypes", []):
        prototype_id = prototype.get("id")
        seen = set()
        for entry in prototype.get("extra_runs", []):
            if not isinstance(entry, dict):
                errors.append("прототип %s: extra_runs должен содержать объекты" % prototype_id)
                continue
            name = entry.get("name")
            if not isinstance(name, str) or not EXTRA_RUN_NAME.match(name):
                errors.append("прототип %s: extra_runs.name %r — нужны строчные латинские буквы, цифры и дефис"
                              % (prototype_id, name))
            elif name in seen:
                errors.append("прототип %s: extra_runs.name %r — повтор" % (prototype_id, name))
            seen.add(name)
            patch = entry.get("patch")
            if not isinstance(patch, str) or not os.path.isfile(os.path.join(ROOT, patch)):
                errors.append("прототип %s: extra_runs %r: нет файла наложения %r" % (prototype_id, name, patch))
            required = entry.get("required")
            if (not isinstance(required, list) or not required
                    or not all(isinstance(v, str) and v.strip() for v in required)):
                errors.append("прототип %s: extra_runs %r: required — непустой список строк" % (prototype_id, name))
            only = entry.get("only")
            if only is not None and (not isinstance(only, str) or not only.strip()):
                errors.append("прототип %s: extra_runs %r: only — непустая строка (имя теста или файл)" % (prototype_id, name))
    return errors


def main(argv=None):
    ap = argparse.ArgumentParser()
    ap.add_argument("--manifest", default=os.path.join(HERE, "manifest.yaml"))
    ap.add_argument("--openapi", default=os.path.join(ROOT, "api", "openapi.json"))
    args = ap.parse_args(argv)
    with open(args.manifest, encoding="utf-8") as f:
        manifest = yaml.safe_load(f)
    declared = set((manifest.get("operations") or {}).keys())
    contract = contract_operations(args.openapi)
    missing = sorted(contract - declared)
    extra = sorted(declared - contract)
    for name in missing:
        print("не учтена в манифесте: " + name)
    for name in extra:
        print("лишняя в манифесте: " + name)
    stand_errors = stand_known_fail_errors(manifest) + extra_runs_errors(manifest)
    for error in stand_errors:
        print(error)
    if missing or extra or stand_errors:
        return 1
    print("операций %d, учтено %d" % (len(contract), len(declared)))
    return 0


if __name__ == "__main__":
    sys.exit(main())
