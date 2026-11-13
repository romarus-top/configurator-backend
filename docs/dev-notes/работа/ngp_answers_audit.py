#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-0.0.md.

1. Считает перечисления в NGP, на которые опирается заметка.
2. Проверяет каждую ссылку `путь:строка` заметки: файл есть, строки в пределах файла;
   печатает первую строку каждого диапазона для ручной сверки.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_audit.py > docs/dev-notes/работа/ngp_answers_audit.out.txt
Пишет только в stdout.
"""
import os
import re
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NGP = os.path.join(ROOT, "..", "ngp.axxon")
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-0.0.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
}


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as f:
        return f.read().splitlines()


def block(lines, start_re, end_re="^}"):
    out, inside = [], False
    for ln in lines:
        if not inside and re.search(start_re, ln):
            inside = True
            continue
        if inside:
            if re.search(end_re, ln):
                break
            out.append(ln)
    return out


def counts():
    print("== Перечисления ==")
    cfg = read(ABBR["P"] + "/config/ConfigurationService.proto")
    ud = [l for l in block(cfg, r"^message UnitDescriptor") if re.match(r"\s*(repeated\s+)?[\w.]+\s+\w+\s*=\s*\d+;", l)]
    print(f"UnitDescriptor: полей {len(ud)}: " + ", ".join(re.search(r"(\w+)\s*=", l).group(1) for l in ud))

    auth = read(ABBR["P"] + "/auth/Authentication.proto")
    codes = [re.search(r"(AUTHENTICATE_CODE_\w+)\s*=\s*(\d+)", l) for l in block(auth, r"enum EAuthenticateCode", r"^\s*}")]
    codes = [(m.group(1), int(m.group(2))) for m in codes if m]
    print(f"EAuthenticateCode: значений {len(codes)}: " + ", ".join(f"{n}={v}" for n, v in codes))

    svc = "\n".join(read(ABBR["NBL"] + "/AuthenticateService.cpp"))
    m = re.search(r"void processAuthError\(.*?\n        }\n", svc, re.S)
    produced = sorted(set(re.findall(r"AUTHENTICATE_CODE_\w+", m.group(0))))
    print(f"processAuthError: кодов {len(produced)}: " + ", ".join(produced))

    cl = "\n".join(read("../ngp.axxon/CIS/SecurityManager/client/src/Authenticate.cpp"))
    m = re.search(r"AuthenticateCode tryAuthenticateCommonPart\(.*?return result;", cl, re.S)
    exc = re.findall(r"catch \(const SecurityManager::(\w+)&\)\s*\{[^}]*?AuthenticateCode::(\w+)", m.group(0), re.S)
    print(f"tryAuthenticateCommonPart: исключений {len(exc)}: " + ", ".join(f"{a}->{b}" for a, b in exc))

    nodes = read(ABBR["NBL"] + "/NodesConfigurator.cpp")[158:251]
    kinds = [re.search(r"objectType == ([\w:]+)", l).group(1) for l in nodes if "objectType ==" in l]
    adds = [re.search(r"(AddStripped\w+)", l).group(1) for l in nodes if "AddStripped" in l]
    print(f"NodeConfigurator::ListUnit: сравнений типа {len(kinds)}, вызовов AddStripped* {len(adds)}, разных AddStripped* {len(set(adds))}")
    fac = [l for l in read(ABBR["NBL"] + "/NodesConfigurator.cpp")[263:285] if re.search(r"\bAdd\w*Fac\w*\(", l)]
    print(f"NodeConfigurator::ListUnit: вызовов Add*Factory {len(fac)}")

    nbl = os.path.join(NGP, "BL", "NativeBL")
    files = sorted(f for f in os.listdir(nbl) if f.endswith("Configurator.cpp") or f.endswith("Config.cpp"))
    nf = [f for f in files if "add_not_found_objects" in open(os.path.join(nbl, f), encoding="utf-8", errors="replace").read()]
    print(f"Конфигураторы с add_not_found_objects: {len(nf)}: " + ", ".join(nf))
    print()


def audit():
    print("== Ссылки заметки ==")
    text = open(NOTE, encoding="utf-8").read().splitlines()
    ref_re = re.compile(r"`([^`\s]+?\.(?:cpp|h|proto)):(\d+)(?:-(\d+))?((?:`?,\s*`:\d+(?:-\d+)?)*)`")
    total = bad = 0
    for no, ln in enumerate(text, 1):
        for m in ref_re.finditer(ln):
            path = m.group(1)
            for k, v in ABBR.items():
                if path.startswith(k + "/"):
                    path = v + path[len(k):]
            ranges = [(int(m.group(2)), int(m.group(3) or m.group(2)))]
            for a, b in re.findall(r":(\d+)(?:-(\d+))?", m.group(4) or ""):
                ranges.append((int(a), int(b or a)))
            full = os.path.join(ROOT, path)
            for a, b in ranges:
                total += 1
                if not os.path.isfile(full):
                    bad += 1
                    print(f"[нет файла] заметка:{no} {path}")
                    continue
                lines = read(path)
                if b > len(lines) or a > b:
                    bad += 1
                    print(f"[вне файла] заметка:{no} {path}:{a}-{b} (строк {len(lines)})")
                    continue
                print(f"заметка:{no} {path[13:]}:{a}{'-' + str(b) if b != a else ''} | {lines[a - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")


if __name__ == "__main__":
    counts()
    audit()
    sys.exit(0)
