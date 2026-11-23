#!/usr/bin/env python3
"""Исходные количества для этапа С: проверки на стенде, приёмы поддельного NGP, ссылки на «С».

Запуск из корня репозитория: python3 docs/dev-notes/работа/stand_c_inventory.py
Только читает файлы.
"""
import collections
import pathlib
import re

ROOT = pathlib.Path(__file__).resolve().parents[3]


def checks():
    path = ROOT / "docs/dev-notes/проверки-на-стенде.md"
    rows = []
    section = ""
    for n, line in enumerate(path.read_text().splitlines(), 1):
        if line.startswith("## "):
            section = line[3:]
        if not line.startswith("| ") or line.startswith("| №") or line.startswith("|---"):
            continue
        cells = [c.strip() for c in line.strip().strip("|").split("|")]
        rows.append((n, section, cells[0], cells[-2], cells[-1]))
    print(f"== проверки на стенде: {len(rows)} строк")
    status = collections.Counter(r[4] if r[4] in ("не проверено", "подтверждено", "опровергнуто") else "иное" for r in rows)
    print("статусы:", dict(status))
    need = collections.Counter()
    for r in rows:
        key = r[3]
        if key.startswith("С"):
            key = "С"
        elif "большой домен" in key:
            key = "большой домен"
        elif "несколькими узлами" in key:
            key = "несколько узлов"
        need[key] += 1
    print("«нужно к»:", dict(need.most_common()))
    only_c = [r[2] for r in rows if r[3].startswith("С")]
    print(f"нужно к С ({len(only_c)}):", " ".join(only_c))
    multi = [r[2] for r in rows if "несколькими узлами" in r[3]]
    print(f"нужно к нескольким узлам ({len(multi)}):", " ".join(multi))


MULTI_NODE = re.compile(
    r"узел Б|узла А|узлом Б|узле Б|двух узл|реплик|другом узле|втор(?:ой|ого|ом) узл"
    r"|нескольк\w* узл|недоступн\w* втор|всех узлов|Домен из двух|разных узлах|несколькими узлами"
)


def multi_node_candidates():
    """Строки, в тексте которых есть второй узел или реплика: кандидаты «отложить до двух серверов».

    Отбор по словам; полностью или частично строка многоузловая — решает чтение строки.
    """
    path = ROOT / "docs/dev-notes/проверки-на-стенде.md"
    found = []
    for n, line in enumerate(path.read_text().splitlines(), 1):
        if line.startswith("| ") and MULTI_NODE.search(line):
            found.append(f"{line.strip('|').split('|')[0].strip()}:{n}")
    print(f"== кандидаты «нужно несколько узлов»: {len(found)}")
    print(" ", " ".join(found))


def fakengp_control():
    hits = []
    for p in sorted((ROOT / "tests/fakengp").glob("*.go")):
        if p.name.endswith("_test.go"):
            continue
        for n, line in enumerate(p.read_text().splitlines(), 1):
            for m in re.finditer(r'"(?:[A-Z]+ )?(/control/[a-z/{}-]*)"', line):
                hits.append((m.group(1), f"{p.relative_to(ROOT)}:{n}"))
    paths = sorted(set(h[0] for h in hits))
    print(f"== служебные ручки поддельного NGP: {len(paths)}")
    for path in paths:
        print(" ", path, next(h[1] for h in hits if h[0] == path))


def backend_uses_control():
    hits = []
    for p in sorted((ROOT / "internal").rglob("*.go")):
        if p.name.endswith("_test.go"):
            continue
        for n, line in enumerate(p.read_text().splitlines(), 1):
            if "/control/" in line:
                hits.append(f"{p.relative_to(ROOT)}:{n}")
    print(f"== обращения бакенда к /control/ поддельного NGP: {len(hits)}")
    for h in hits:
        print(" ", h)


def scenarios_use_control():
    uses = collections.Counter()
    for d in ("tests/scenarios", "tests/acceptance", "scripts"):
        for p in sorted((ROOT / d).rglob("*")):
            if p.is_file() and p.suffix in (".go", ".py", ".sh"):
                for m in re.finditer(r"/control/[a-z/-]+", p.read_text(errors="ignore")):
                    uses[m.group(0)] += 1
    print(f"== служебные ручки в сценариях, приёмке и скриптах: {len(uses)} разных, {sum(uses.values())} обращений")
    for k, v in uses.most_common():
        print(f"  {v:3} {k}")


def manifest():
    text = (ROOT / "tests/acceptance/manifest.yaml").read_text()
    protos = re.findall(r'^  - id: "([^"]+)"\n    state: ([a-z-]+)', text, re.M)
    print(f"== прототипы манифеста: {len(protos)}")
    print(" ", ", ".join(f"{i} ({s})" for i, s in protos))
    kf = re.findall(r'until: "?С"?', text)
    print("known_fail с until: С —", len(kf))


def stubs_and_compromises():
    for name in ("заглушки.md", "компромиссы.md"):
        text = (ROOT / "docs/dev-notes" / name).read_text()
        n = len(re.findall(r"прототип[а-я]* С\b|стенд[а-я]* С\b|до С\b|к С\b", text))
        print(f"== упоминаний прототипа С в {name}: {n}")


if __name__ == "__main__":
    checks()
    multi_node_candidates()
    fakengp_control()
    backend_uses_control()
    scenarios_use_control()
    manifest()
    stubs_and_compromises()
