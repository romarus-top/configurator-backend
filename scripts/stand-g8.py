#!/usr/bin/env python3
"""Находит застревание Г-8 на узлах стенда и восстанавливает узел перезапуском задачи.

Г-8 — дефект NGP: watch локальной конфигурации узла загрузил снимок раньше, чем закончился
коммит, и у пакета остались старые индексы Consul. После этого каждая запись пакета получает
«index is stale», пока в `ngp/local/<узел>` не запишет кто-то другой
(docs/dev-notes/приёмка-С-находки.md, раздел «Г-8»; docs/dev-notes/ngp-ответы-стенд-п1.md, Н-90).
По решению владельца В-П1-1 бакенд это не лечит; стенд восстанавливают перезапуском задачи узла.

Признак — строки журнала InfraServer узла
`ContainerCommon: Commit conflict ... "ngp/local/<узел>/..." index is stale`. Вне Г-8 таких строк
на стенде нет: за 28–29.11 их 0, а одно застрявшее `ChangeConfig` даёт 15 строк (NativeBL повторяет
запись 15 раз, ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2017-2058). Строки SharedKV
(`ngp/shared/...`) — другая гонка, её бакенд снимает сам (internal/ngp/sharedkv.go:258); их скрипт
не считает.

    python3 scripts/stand-g8.py check --since <unix-время>             # 0 — найдено, 1 — нет
    python3 scripts/stand-g8.py watch --since <t> --pgid <группа> --out <файл>
    python3 scripts/stand-g8.py recover Node1                           # ЗАПИСЬ: перезапуск задачи узла

`recover` вызывает супервизор: DELETE и PUT `/v1/tasks/ngp/<узел>/jobs`
(docs/dev-notes/стенд-супервизор-команды.md, раздел 4.2). Описание узла и членство в домене
не меняются.
"""
import argparse
import json
import os
import re
import signal
import socket
import sys
import time
import urllib.error
import urllib.request
from datetime import datetime
from pathlib import Path

NODES_DIR = Path(os.environ.get("STAND_NODES_DIR", "/opt/AxxonSoft/RaFT/data/Nodes"))
LOG_NAME = "APP_HOST.InfraServer.log"
DEFAULT_SV = "http://127.0.0.1:4000/v1"
SERVICE = "axxon-next-node"
# Две застрявшие записи подряд (2 × 15 строк): вне Г-8 строк нет вовсе, порог — от случайного совпадения.
DEFAULT_THRESHOLD = 30

LINE_RE = re.compile(r"^~\[\d+\]; (\d{4}-\d{2}-\d{2}); (\d{2}:\d{2}:\d{2}\.\d{3}); ")
STALE_RE = re.compile(r'ContainerCommon: Commit conflict: .*?ngp/local/([^/\\"]+)/[^"\\]*\\?".*index is stale')


def log(msg: str) -> None:
    print(f"[stand-g8 {time.strftime('%H:%M:%S')}] {msg}", flush=True)


def line_time(line: str):
    """Местное время строки журнала NGP («~[tid]; 2026-11-29; 14:31:58.030; …») в секундах Unix."""
    m = LINE_RE.match(line)
    if not m:
        return None
    return datetime.strptime(f"{m.group(1)} {m.group(2)}", "%Y-%m-%d %H:%M:%S.%f").timestamp()


def scan(since: float, nodes_dir: Path = NODES_DIR) -> dict:
    """Узел → (число строк «index is stale» в ngp/local/<узел> не раньше since, время первой)."""
    found = {}
    for path in sorted(nodes_dir.glob(f"*/Logs/{LOG_NAME}")):
        try:
            with path.open(encoding="utf-8", errors="replace") as f:
                for line in f:
                    if "index is stale" not in line:
                        continue
                    m = STALE_RE.search(line)
                    if not m:
                        continue
                    t = line_time(line)
                    if t is None or t < since:
                        continue
                    count, first = found.get(m.group(1), (0, t))
                    found[m.group(1)] = (count + 1, min(first, t))
        except OSError as e:
            log(f"не прочитан {path}: {e}")
    return found


def stuck_node(found: dict, threshold: int):
    over = [(n, c) for n, (c, _) in found.items() if c >= threshold]
    if not over:
        return None
    return max(over, key=lambda x: x[1])[0]


def describe(found: dict) -> str:
    if not found:
        return "строк «index is stale» в ngp/local нет"
    return ", ".join(
        f"{n}: {c} с {datetime.fromtimestamp(t).strftime('%H:%M:%S')}" for n, (c, t) in sorted(found.items()))


def cmd_check(a) -> int:
    found = scan(a.since)
    node = stuck_node(found, a.threshold)
    log(f"проверка с {datetime.fromtimestamp(a.since).strftime('%H:%M:%S')}: {describe(found)}")
    if node is None:
        return 1
    log(f"Г-8 на {node}")
    if a.out:
        Path(a.out).write_text(node + "\n", encoding="utf-8")
    return 0


def group_alive(pgid: int) -> bool:
    try:
        os.killpg(pgid, 0)
        return True
    except ProcessLookupError:
        return False
    except PermissionError:
        return True


def cmd_watch(a) -> int:
    """Пока группа прогона жива, раз в interval секунд ищет Г-8; нашёл — пишет узел и снимает группу."""
    while group_alive(a.pgid):
        found = scan(a.since)
        node = stuck_node(found, a.threshold)
        if node is not None:
            log(f"Г-8 на {node} ({describe(found)}): прогон обрывается, сбросы стенда дальше отвечали бы 503")
            Path(a.out).write_text(node + "\n", encoding="utf-8")
            try:
                os.killpg(a.pgid, signal.SIGTERM)
            except ProcessLookupError:
                pass
            return 0
        time.sleep(a.interval)
    return 1


def http(method: str, url: str, timeout: float = 15):
    req = urllib.request.Request(url, method=method, data=b"" if method == "PUT" else None)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            body = resp.read()
            return resp.status, (json.loads(body) if body.strip() else None)
    except urllib.error.HTTPError as e:
        return e.code, None


def job_state(sv: str, node: str):
    code, body = http("GET", f"{sv}/tasks/ngp/{node}/jobs")
    if code == 404 or not body or node not in body:
        return None
    j = body[node]
    return j.get("desired"), j.get("status")


def live_port(sv: str, node: str, exclude: str = ""):
    """Адрес и порт NativeBL узла, если у записи службы все проверки passing (и порт не exclude)."""
    _, entries = http("GET", f"{sv}/health/service/{SERVICE}")
    out = []
    for e in entries or []:
        tags = e["Service"].get("Tags") or []
        if not tags or tags[0] != node:
            continue
        port = next((t.split("=", 1)[1] for t in tags if t.startswith("port-nativebl=")), "")
        if port and port != exclude and all(c.get("Status") == "passing" for c in e.get("Checks") or []):
            out.append((e["Service"].get("Address") or "127.0.0.1", port))
    return out[0] if len(out) == 1 else None


def port_open(addr: str, port: str) -> bool:
    try:
        with socket.create_connection((addr, int(port)), timeout=2):
            return True
    except OSError:
        return False


def wait_for(what: str, fn, timeout: float, step: float = 3):
    deadline = time.time() + timeout
    while time.time() < deadline:
        v = fn()
        if v:
            return v
        time.sleep(step)
    raise TimeoutError(f"{what}: не дождались за {timeout:.0f} с")


def cmd_recover(a) -> int:
    sv, node = a.supervisor, a.node
    started = time.time()
    before = live_port(sv, node)
    old_port = before[1] if before else ""
    log(f"перезапуск задачи {node} (порт NativeBL до — {old_port or 'нет'})")
    code, _ = http("DELETE", f"{sv}/tasks/ngp/{node}/jobs")
    if code != 200:
        log(f"DELETE задачи {node}: код {code}")
        return 1
    try:
        wait_for(f"остановка задачи {node}",
                 lambda: (s := job_state(sv, node)) is None or s[1] in ("complete", "dead"), a.timeout)
        log(f"задача {node} остановлена за {time.time() - started:.0f} с")
        code, _ = http("PUT", f"{sv}/tasks/ngp/{node}/jobs")
        if code not in (200, 201):
            log(f"PUT задачи {node}: код {code}")
            return 1
        addr, port = wait_for(f"проверки passing у {node}", lambda: live_port(sv, node, exclude=old_port), a.timeout)
        # После passing NativeBL ещё до ~1,5 мин не слушает порт (блокировка .keypass в Consul,
        # docs/dev-notes/приёмка-С-находки.md, «Восстановление стенда»).
        wait_for(f"порт NativeBL {addr}:{port}", lambda: port_open(addr, port), a.timeout)
    except TimeoutError as e:
        log(str(e))
        return 1
    log(f"NativeBL {node} слушает {addr}:{port}; ждём {a.settle:.0f} с, пока поднимутся службы узла")
    time.sleep(a.settle)
    log(f"узел {node} восстановлен за {time.time() - started:.0f} с")
    return 0


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    sub = ap.add_subparsers(dest="cmd", required=True)
    for name in ("check", "watch"):
        p = sub.add_parser(name)
        p.add_argument("--since", type=float, required=True, help="unix-время начала прогона")
        p.add_argument("--threshold", type=int, default=int(os.environ.get("G8_THRESHOLD", DEFAULT_THRESHOLD)))
        p.add_argument("--out", required=(name == "watch"), help="файл, куда записать имя застрявшего узла")
    sub.choices["watch"].add_argument("--pgid", type=int, required=True, help="группа процессов прогона")
    sub.choices["watch"].add_argument("--interval", type=float, default=10)
    p = sub.add_parser("recover")
    p.add_argument("node")
    p.add_argument("--supervisor", default=os.environ.get("STAND_SUPERVISOR", DEFAULT_SV))
    p.add_argument("--timeout", type=float, default=300)
    # 90 с, а не 20: после перезапуска Node1 сброс стенда ещё ~1,5 мин отвечал 503 «чтение объектов NGP неполное:
    # unreachable=1» (ПП-3 пина 0df3d9d, docs/dev-notes/приёмка-пин-0df3d9da-находки.md, раздел 5е).
    p.add_argument("--settle", type=float, default=float(os.environ.get("G8_SETTLE", 90)))
    a = ap.parse_args(argv)
    return {"check": cmd_check, "watch": cmd_watch, "recover": cmd_recover}[a.cmd](a)


if __name__ == "__main__":
    sys.exit(main())
