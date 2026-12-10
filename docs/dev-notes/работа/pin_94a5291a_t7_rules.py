#!/usr/bin/env python3
"""Т7 плана смены пина 94a5291a: правила набора с диапазоном, «вне диапазона» или «содержит» в match.

Ищет в tests/fakengp/data/one-domain.json (из него заполняются подделка и стенд по /test/reset) и в наборе
пина consolem 94a5291a. Печатает правило, включено ли оно, место (triggers или шаг waitEvent) и вид значения.
Запуск из корня: python3 docs/dev-notes/работа/pin_94a5291a_t7_rules.py
"""
import json
import subprocess
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def is_range(v):
    return isinstance(v, dict) and v and all(k in ("min", "max", "outside") for k in v)


def is_contains(v):
    return isinstance(v, dict) and list(v) == ["contains"]


def kind(v):
    if is_contains(v):
        return "matchText"
    if is_range(v):
        return "matchOutside" if v.get("outside") is True else "matchRange"
    return None


def walk_steps(steps, path):
    for n, step in enumerate(steps or []):
        if not isinstance(step, dict):
            continue
        if step.get("control") == "waitEvent" and isinstance(step.get("event"), dict):
            yield f"{path}[{n}].event", step["event"]
        for key in ("yes", "no", "steps"):
            yield from walk_steps(step.get(key), f"{path}[{n}].{key}")


def scan(name, data):
    rules = [u for u in data.get("units", []) if u.get("kind") == "rule"] or data.get("rules", [])
    found = 0
    for rule in rules:
        props = rule.get("props") or rule
        places = [(f"triggers[{i}]", t) for i, t in enumerate(props.get("triggers") or []) if isinstance(t, dict)]
        places += list(walk_steps(props.get("steps"), "steps"))
        for where, trig in places:
            for field, value in (trig.get("match") or {}).items():
                k = kind(value)
                if k:
                    found += 1
                    print(f"{name}\t{rule.get('uid') or rule.get('id')}\tenabled={props.get('enabled')}\t{where}.match.{field}\t{k}")
    print(f"ИТОГО {name}: правил {len(rules)}, условий с признаком {found}")


scan("one-domain (снимок пина бакенда)", json.loads((ROOT / "tests/fakengp/data/one-domain.json").read_text(encoding="utf-8")))
raw = subprocess.run(["git", "-C", str(ROOT.parent / "consolem"), "show", "94a5291a:api/fixtures/one-domain.json"],
                     check=True, capture_output=True, text=True).stdout
scan("one-domain 94a5291a", json.loads(raw))
