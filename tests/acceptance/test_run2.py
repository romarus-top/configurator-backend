"""Проверки scripts/run2.sh на общих портах стенда."""

import os
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path


REPO = Path(__file__).resolve().parents[2]
RUN2 = REPO / "scripts" / "run2.sh"
PORTS = (18080, 18081, 18082, 21109, 21110)

# Слушатель на порту: «чужой» процесс, который занял порт стенда.
LISTENER = """
import socket, sys, time
s = socket.socket()
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(("127.0.0.1", int(sys.argv[1])))
s.listen()
print("ready", flush=True)
time.sleep(60)
"""


def port_free(port):
    with socket.socket() as s:
        try:
            s.bind(("127.0.0.1", port))
        except OSError:
            return False
    return True


def start_listener(port, exe=sys.executable, cwd=None):
    proc = subprocess.Popen(
        [exe, "-c", LISTENER, str(port)],
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
        cwd=cwd,
        text=True,
    )
    if proc.stdout.readline().strip() != "ready":
        stop(proc)
        raise unittest.SkipTest(f"слушатель на {port} не запустился")
    return proc


def stop(proc):
    if proc.poll() is None:
        proc.kill()
    proc.wait()
    proc.stdout.close()


class Run2PortsTests(unittest.TestCase):
    def setUp(self):
        busy = [p for p in PORTS if not port_free(p)]
        if busy:
            self.skipTest(f"порты стенда уже заняты: {busy}")
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp, True)
        (self.tmp / "scripts").mkdir()
        shutil.copy(RUN2, self.tmp / "scripts" / "run2.sh")
        shutil.copy(REPO / "scripts" / "stand-ports.sh", self.tmp / "scripts" / "stand-ports.sh")
        (self.tmp / "deploy").mkdir()
        # Тестовые значения: стенд в этом тесте не стартует.
        (self.tmp / "deploy" / "dev.env").write_text(
            "FAKENGP_PASSWORD=test-only\n"
            "CONFIGURATOR_DEV_NGP_USER=root\n"
            "CONFIGURATOR_DEV_NGP_PASSWORD=test-only\n",
            encoding="utf-8",
        )

    def test_busy_port_exits_2_and_names_it(self):
        for port in PORTS:
            with self.subTest(port=port):
                listener = start_listener(port)
                try:
                    res = subprocess.run(
                        ["bash", str(self.tmp / "scripts" / "run2.sh")],
                        capture_output=True,
                        text=True,
                        timeout=30,
                    )
                    self.assertEqual(res.returncode, 2, res.stderr)
                    self.assertIn(str(port), res.stderr)
                    self.assertIsNone(listener.poll(), "чужой процесс на порту остановлен")
                finally:
                    stop(listener)

    def test_port_offset_shifts_every_port(self):
        """STAND_PORT_OFFSET и deploy/stand-ports.env сдвигают порты стенда (scripts/stand-ports.sh)."""
        listener = start_listener(18580)
        try:
            env = dict(os.environ, STAND_PORT_OFFSET="500")
            res = subprocess.run(["bash", str(self.tmp / "scripts" / "run2.sh")],
                                 capture_output=True, text=True, timeout=30, env=env)
            self.assertEqual(res.returncode, 2, res.stderr)
            self.assertIn("18580", res.stderr)
            (self.tmp / "deploy" / "stand-ports.env").write_text("STAND_PORT_OFFSET=500\n", encoding="utf-8")
            env.pop("STAND_PORT_OFFSET")
            res = subprocess.run(["bash", str(self.tmp / "scripts" / "run2.sh")],
                                 capture_output=True, text=True, timeout=30, env=env)
            self.assertEqual(res.returncode, 2, res.stderr)
            self.assertIn("18580", res.stderr)
        finally:
            stop(listener)
        res = subprocess.run(["bash", str(self.tmp / "scripts" / "run2.sh")], capture_output=True, text=True,
                             timeout=30, env=dict(os.environ, STAND_PORT_OFFSET="abc"))
        self.assertEqual(res.returncode, 2, res.stderr)

    def stop_orphan_b(self):
        """Вызывает функцию stop_orphan_b из run2.sh в каталоге self.tmp."""
        script = (
            "set -euo pipefail\n"
            "B_PORT=18082\n"
            f"source <(sed -n '/^stop_orphan_b() {{/,/^}}/p' {RUN2})\n"
            "stop_orphan_b\n"
        )
        return subprocess.run(
            ["bash", "-c", script], cwd=self.tmp, capture_output=True, text=True, timeout=30
        )

    def test_stop_orphan_b_spares_foreign_process(self):
        listener = start_listener(18082)
        try:
            res = self.stop_orphan_b()
            time.sleep(0.5)
            self.assertIsNone(listener.poll(), "чужой процесс на 18082 остановлен")
            self.assertIn(str(listener.pid), res.stderr)
        finally:
            stop(listener)

    def test_stop_orphan_b_stops_own_configurator(self):
        # Копия интерпретатора под именем bin/configurator: /proc/<pid>/exe указывает на неё.
        (self.tmp / "bin").mkdir()
        exe = self.tmp / "bin" / "configurator"
        shutil.copy(os.path.realpath(sys.executable), exe)
        listener = start_listener(18082, exe=str(exe), cwd=self.tmp)
        try:
            self.assertEqual(os.readlink(f"/proc/{listener.pid}/exe"), str(exe))
            self.stop_orphan_b()
            listener.wait(timeout=5)
        finally:
            stop(listener)


if __name__ == "__main__":
    unittest.main()
