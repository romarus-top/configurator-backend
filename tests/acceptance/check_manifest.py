#!/usr/bin/env python3
"""Сверка operations манифеста с operationId контракта (ADR-004, правило 6)."""
import argparse
import json
import os
import sys

import yaml

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))


def contract_operations(path):
    with open(path, encoding="utf-8") as f:
        spec = json.load(f)
    return {m["operationId"] for item in spec["paths"].values()
            for m in item.values() if isinstance(m, dict) and "operationId" in m}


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
    if missing or extra:
        return 1
    print("операций %d, учтено %d" % (len(contract), len(declared)))
    return 0


if __name__ == "__main__":
    sys.exit(main())
