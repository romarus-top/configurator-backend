#!/usr/bin/env python3
"""Строит deploy/stand-nodes.env — адреса узлов стенда — из HTTP API супервизора.

Узлы и порты NativeBL на стенде динамические: супервизор заводит и удаляет узлы,
а Nomad выдаёт порт при каждом запуске задачи (docs/dev-notes/стенд-супервизор-команды.md,
разделы 3, 4.1). Поэтому файл узлов не хранится в git и строится перед запуском бакенда.
Секретов в нём нет: учётки и пароли лежат в deploy/stand.env.

Скрипт только читает супервизор (GET /v1/tasks/ngp, GET /v1/health/service/axxon-next-node).

    python3 scripts/stand-nodes.py                 # бакенд — на первый живой узел
    python3 scripts/stand-nodes.py --node Node2    # бакенд — на Node2
    python3 scripts/stand-nodes.py --stdout        # напечатать, не записывая файл
"""
import argparse
import json
import os
import sys
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "deploy" / "stand-nodes.env"
DEFAULT_SV = "http://127.0.0.1:4000/v1"
DEFAULT_CA = "/opt/AxxonSoft/AxxonNext/root.crt"
SERVICE = "axxon-next-node"


def get(url: str):
    with urllib.request.urlopen(url, timeout=10) as resp:
        return json.load(resp)


def nodes_from_health(entries) -> dict:
    """Имя узла → адрес, порт NativeBL и живость по записям службы axxon-next-node.

    Первый тег службы — имя узла, тег port-nativebl=<порт> — порт NativeBL
    (../supervisor2/svisor/tasks/ngp_job.go, вывод GET /v1/health/service 2026-11-24).
    """
    out = {}
    for e in entries:
        svc = e.get("Service") or {}
        tags = svc.get("Tags") or []
        if not tags:
            continue
        port = next((t.split("=", 1)[1] for t in tags if t.startswith("port-nativebl=")), "")
        if not port.isdigit():
            continue
        checks = [c.get("Status") for c in e.get("Checks") or []]
        out[tags[0]] = {
            "addr": f"{svc.get('Address')}:{port}",
            "passing": bool(checks) and all(s == "passing" for s in checks),
        }
    return out


def render(defined: list, live: dict, node: str, ca: str, sv: str) -> str:
    def key(name: str) -> str:
        return "".join(ch if ch.isalnum() else "_" for ch in name).upper()

    lines = [
        "# Узлы стенда — строит scripts/stand-nodes.py из API супервизора; git файл не отслеживает.",
        f"# Супервизор: {sv}. Учётки и пароли — в deploy/stand.env.",
        f"STAND_NODES={' '.join(defined)}",
    ]
    for name in defined:
        info = live.get(name)
        state = "passing" if info and info["passing"] else ("не passing" if info else "не запущен")
        lines.append(f"# {name}: {state}")
        lines.append(f"STAND_NODE_{key(name)}_ADDR={info['addr'] if info else ''}")
    # Бакенд подключается к одному узлу (internal/config/config.go:65-67).
    # Имя TLS — имя узла: сертификат NativeBL несёт DNS:<узел> (проверено openssl 2026-11-24).
    lines += [
        f"STAND_NODE={node}",
        f"CONFIGURATOR_NGP_ADDR={live[node]['addr']}",
        f"CONFIGURATOR_NGP_SERVER_NAME={node}",
        f"CONFIGURATOR_NGP_CA_FILE={ca}",
    ]
    return "\n".join(lines) + "\n"


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--supervisor", default=os.environ.get("STAND_SUPERVISOR", DEFAULT_SV))
    ap.add_argument("--node", help="узел для бакенда; по умолчанию — первый живой по имени")
    ap.add_argument("--ca", default=DEFAULT_CA)
    ap.add_argument("--stdout", action="store_true")
    args = ap.parse_args(argv)

    sv = args.supervisor.rstrip("/")
    try:
        defined = sorted(get(f"{sv}/tasks/ngp"))
        live = nodes_from_health(get(f"{sv}/health/service/{SERVICE}"))
    except OSError as err:
        print(f"Супервизор {sv} недоступен: {err}", file=sys.stderr)
        return 1
    if not defined:
        print("У супервизора нет узлов NGP (GET /v1/tasks/ngp пуст).", file=sys.stderr)
        return 1
    node = args.node or next((n for n in defined if live.get(n, {}).get("passing")), None)
    if node is None:
        print("Ни один узел не passing: запустите узлы (раздел 4.2 документа команд).", file=sys.stderr)
        return 1
    if node not in live:
        print(f"Узел {node} не запущен или не найден: узлы {', '.join(defined)}.", file=sys.stderr)
        return 1
    if not live[node]["passing"]:
        print(f"Предупреждение: узел {node} не passing.", file=sys.stderr)
    if not Path(args.ca).is_file():
        print(f"Предупреждение: нет корневого сертификата {args.ca}.", file=sys.stderr)

    text = render(defined, live, node, args.ca, sv)
    if args.stdout:
        sys.stdout.write(text)
    else:
        OUT.write_text(text, encoding="utf-8")
        print(f"Записан {OUT.relative_to(ROOT)}: бакенд → {node} {live[node]['addr']}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
