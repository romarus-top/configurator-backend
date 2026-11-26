"""С1-2: после restore у узла в здоровье Consul две записи — старый порт из снимка и новый.

Данные — stand_c1_restore.out.txt:35-39 (docs/dev-notes/работа/).
"""
import importlib.util
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SPEC = importlib.util.spec_from_file_location("stand_nodes", ROOT / "scripts/stand-nodes.py")
stand_nodes = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(stand_nodes)


def entry(node, port, *checks):
    return {
        "Service": {"Address": "192.168.1.51", "Tags": [node, f"port-nativebl={port}", "port-statistics=1"]},
        "Checks": [{"Status": s} for s in checks],
    }


def job(node, port, group="ngp/ngprunner"):
    return {
        "jobId": f"ngprunner.{node}",
        "taskGroup": group,
        "allocated": {"networkPorts": [{"Label": "NGP_BASE", "Value": 1}, {"Label": "NGP_NATIVE_BL", "Value": port}]},
    }


class AllocatedPorts(unittest.TestCase):
    def test_native_bl_port_of_ngprunner_group(self):
        jobs = [job("Node1", 11371), job("Node1", 11402, group="ngp/pgrunner"), job("Node2", 11504)]
        self.assertEqual(stand_nodes.allocated_ports(jobs), {"Node1": {"11371"}, "Node2": {"11504"}})


class NodesFromHealth(unittest.TestCase):
    ALLOC = {"Node1": {"11371"}, "Node2": {"11504"}}

    def test_single_entry_as_before(self):
        live = stand_nodes.nodes_from_health([entry("Node1", 11371, "passing", "passing")], self.ALLOC)
        self.assertEqual(live["Node1"], {"addr": "192.168.1.51:11371", "passing": True, "dup": False})

    def test_single_entry_not_passing_keeps_addr(self):
        live = stand_nodes.nodes_from_health([entry("Node1", 11371, "passing", "critical")], self.ALLOC)
        self.assertEqual(live["Node1"], {"addr": "192.168.1.51:11371", "passing": False, "dup": False})

    def test_duplicates_both_passing_pick_allocated_port(self):
        # t=185.2s: обе записи passing, старая 12950 — порт из снимка, процесса нет.
        health = [entry("Node1", 11371, "passing", "passing"), entry("Node1", 12950, "passing", "passing")]
        live = stand_nodes.nodes_from_health(health, self.ALLOC)
        self.assertEqual(live["Node1"], {"addr": "192.168.1.51:11371", "passing": True, "dup": False})
        # Порядок записей не влияет.
        live = stand_nodes.nodes_from_health(list(reversed(health)), self.ALLOC)
        self.assertEqual(live["Node1"]["addr"], "192.168.1.51:11371")

    def test_duplicates_new_entry_critical_gives_no_addr(self):
        # t=126.8s: новая запись 11371 critical, старая 12950 passing.
        health = [entry("Node1", 12950, "passing", "passing"), entry("Node1", 11371, "passing", "critical")]
        live = stand_nodes.nodes_from_health(health, self.ALLOC)
        self.assertEqual(live["Node1"], {"addr": "", "passing": False, "dup": True})

    def test_duplicates_without_allocation_gives_no_addr(self):
        health = [entry("Node3", 11572, "passing", "passing"), entry("Node3", 11977, "passing", "passing")]
        live = stand_nodes.nodes_from_health(health, {})
        self.assertEqual(live["Node3"], {"addr": "", "passing": False, "dup": True})

    def test_render_marks_duplicates(self):
        health = [entry("Node1", 11371, "passing", "passing"),
                  entry("Node2", 11207, "passing", "passing"), entry("Node2", 11504, "passing", "critical")]
        live = stand_nodes.nodes_from_health(health, self.ALLOC)
        text = stand_nodes.render(["Node1", "Node2"], live, "Node1", "/ca", "sv")
        self.assertIn("# Node2: дубли записей, подождите", text)
        self.assertIn("STAND_NODE_NODE2_ADDR=\n", text)


if __name__ == "__main__":
    unittest.main()
