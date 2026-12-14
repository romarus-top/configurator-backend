#!/usr/bin/env python3
"""Пересъёмка баз simulate_caps 13 файлов под пин consolem e14a3f17 (план 0.13.2, задача Т4).

Базы — ключи baseline в tests/acceptance/manifest.yaml. Параметры каждой (ops, features, ruleCatalog,
дополнения /kinds) берутся из шапки прежней базы, как в simulate_caps_rebaseline.sh. Новый файл —
simulate_caps.<имя>.e14a3f17.out.txt рядом с прежним (суффикс пина из имени снимается); прежние
файлы остаются для сравнения. Пин проверяется: ../consolem должен стоять на коммите api/PIN без
локальных правок. Успех — новая шапка с rev=<пин>, а не код возврата (simulate_caps.py иногда падает
при выходе интерпретатора уже после записи отчёта).

Запуск из корня репозитория: python3 docs/dev-notes/работа/simulate_caps_rebaseline_e14a3f17.py [-j 3] [имя ...]
"""
import argparse
import ast
import concurrent.futures
import re
import subprocess
import sys
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parents[3]
WORK = ROOT / "docs/dev-notes/работа"
DONE = {"p4-plan"}  # база этапа 4 снята исследованием 0.13.2; переснять — назвать имя аргументом


def pin():
    for line in (ROOT / "api/PIN").read_text(encoding="utf-8").splitlines():
        m = re.match(r"\s*(?:commit|consolem)\s*[:=]\s*([0-9a-f]{7,40})", line)
        if m:
            return m.group(1)[:7]
    raise SystemExit("в api/PIN нет коммита")


def baselines():
    manifest = yaml.safe_load((ROOT / "tests/acceptance/manifest.yaml").read_text(encoding="utf-8"))
    seen = {}
    for item in manifest["prototypes"]:
        if "baseline" in item:
            seen.setdefault(item["baseline"], []).append(item["id"])
    return seen


def new_name(old):
    name = Path(old).name
    assert name.startswith("simulate_caps.") and name.endswith(".out.txt"), name
    core = name[len("simulate_caps."):-len(".out.txt")]
    core = re.sub(r"\.(c698371e|e14a3f17)$", "", core)
    return core, WORK / f"simulate_caps.{core}.e14a3f17.out.txt"


def args_of(old):
    head = (ROOT / old).read_text(encoding="utf-8").splitlines()[:2]
    first = head[0]
    pick = lambda key: re.search(key + r"=(\[.*?\]|None|[^;]+)", first)
    ops = ast.literal_eval(pick("ops").group(1))
    features = ast.literal_eval(pick("features").group(1))
    cmd = ["--ops", ",".join(ops), "--features", ",".join(features),
           "--fixture", pick("fixture").group(1).strip(), "--clock", pick("clock").group(1).strip()]
    for key, flag in (("ruleFeatures", "--rule-features"), ("ruleCatalog", "--rule-catalog")):
        m = pick(key)
        if m and m.group(1).strip() != "None":
            value = m.group(1).strip()
            cmd += [flag, ",".join(ast.literal_eval(value)) if value.startswith("[") else value]
    if len(head) > 1 and head[1].startswith("# дополнения /kinds:"):
        m = re.search(r"implements=(\[.*?\]\]|\[\]); capabilities=(\[.*?\]\]|\[\]); createRoots=(\[.*\])", head[1])
        implements, caps, roots = (ast.literal_eval(g) for g in m.groups())
        if implements:
            cmd += ["--implements", ",".join(f"{k}:{v}" for k, v in implements)]
        if caps:
            cmd += ["--kind-caps", ",".join(f"{k}:{v}" for k, v in caps)]
        if roots:
            cmd += ["--create-roots", ",".join(roots)]
    return cmd


def run(old, rev):
    core, out = new_name(old)
    cmd = [sys.executable, str(WORK / "simulate_caps.py"), *args_of(old), "--out", str(out.relative_to(ROOT))]
    proc = subprocess.run(cmd, cwd=ROOT, capture_output=True, text=True)
    lines = out.read_text(encoding="utf-8").splitlines() if out.exists() else []
    ok = bool(lines) and f"rev={rev}" in lines[0]
    counts = next((l for l in lines if l.startswith("# строк")), "нет отчёта")
    return core, out, ok, proc.returncode, counts


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("-j", type=int, default=3)
    ap.add_argument("names", nargs="*")
    a = ap.parse_args()
    rev = pin()
    head = subprocess.run(["git", "-C", str(ROOT.parent / "consolem"), "rev-parse", "--short=7", "HEAD"],
                          capture_output=True, text=True, check=True).stdout.strip()
    dirty = subprocess.run(["git", "-C", str(ROOT.parent / "consolem"), "status", "--porcelain"],
                           capture_output=True, text=True, check=True).stdout.strip()
    if head != rev or dirty:
        raise SystemExit(f"../consolem на {head}{' с правками' if dirty else ''}, а пин {rev}")
    todo = [old for old in baselines() if (new_name(old)[0] in a.names if a.names else new_name(old)[0] not in DONE)]
    with concurrent.futures.ThreadPoolExecutor(a.j) as pool:
        for core, out, ok, code, counts in pool.map(lambda old: run(old, rev), todo):
            print(f"{'OK ' if ok else 'ОТКАЗ'} {core}: {out.name}; {counts.lstrip('# ')} (код {code})")


if __name__ == "__main__":
    main()
