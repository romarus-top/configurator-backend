"""Тесты проверки полноты манифеста (ADR-004, правило 6)."""
import json
import os
import re
import subprocess
import sys
import tempfile
import unittest

import yaml

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))
SCRIPT = os.path.join(HERE, "check_manifest.py")
MANIFEST = os.path.join(HERE, "manifest.yaml")
OPENAPI = os.path.join(ROOT, "api", "openapi.json")
CONSOLEM_TESTS = os.path.join(ROOT, "..", "consolem", "tests")


def run(manifest_path, openapi_path=OPENAPI):
    return subprocess.run(
        [sys.executable, SCRIPT, "--manifest", manifest_path, "--openapi", openapi_path],
        capture_output=True, text=True,
    )


def load():
    with open(MANIFEST, encoding="utf-8") as f:
        return yaml.safe_load(f)


def write_tmp(data):
    fd, path = tempfile.mkstemp(suffix=".yaml")
    with os.fdopen(fd, "w", encoding="utf-8") as f:
        yaml.safe_dump(data, f, allow_unicode=True)
    return path


def read_corpus(directory, only=None):
    out = ""
    for name in sorted(os.listdir(directory)):
        if name.endswith(".js") and (only is None or name in only):
            with open(os.path.join(directory, name), encoding="utf-8") as f:
                out += f.read()
    return out


def defined_as_test(name, directory):
    # вызов test("<имя>" или обёртки posTest("<имя>" (../consolem/tests/api-devices.js:1768) в начале
    # строки: имя в комментарии не считается
    pattern = re.compile(r'^\s*(?:test|posTest)\(\s*"' + re.escape(name) + '"', re.M)
    return bool(pattern.search(read_corpus(directory)))


class CheckManifestTest(unittest.TestCase):
    def test_missing_operation_fails(self):
        data = load()
        del data["operations"]["getMe"]
        path = write_tmp(data)
        self.addCleanup(os.remove, path)
        r = run(path)
        self.assertEqual(r.returncode, 1, r.stdout + r.stderr)
        self.assertIn("getMe", r.stdout + r.stderr)

    def test_extra_operation_fails(self):
        data = load()
        data["operations"]["noSuchOperation"] = {"status": "planned", "prototype": "9.9"}
        path = write_tmp(data)
        self.addCleanup(os.remove, path)
        r = run(path)
        self.assertEqual(r.returncode, 1, r.stdout + r.stderr)
        self.assertIn("noSuchOperation", r.stdout + r.stderr)

    def test_real_manifest_complete(self):
        r = run(MANIFEST)
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
        with open(OPENAPI, encoding="utf-8") as f:
            spec = json.load(f)
        n = sum(1 for item in spec["paths"].values() for m in item.values()
                if isinstance(m, dict) and "operationId" in m)
        self.assertGreater(n, 0)
        self.assertIn(f"операций {n}, учтено {n}", r.stdout)

    def test_prototypes_and_default_acceptance_target(self):
        prototypes = load()["prototypes"]
        self.assertEqual(["0.0", "0.1a", "0.1b", "0.2", "0.3", "1.1", "1.2", "1.3", "1.3б", "2.1", "3.1", "3.2", "3.3", "3.4", "4"], [p["id"] for p in prototypes])
        self.assertEqual("accepted-fake", prototypes[0]["state"])
        self.assertEqual("accepted-fake", prototypes[3]["state"])
        with open(os.path.join(ROOT, "scripts", "accept.sh"), encoding="utf-8") as f:
            self.assertIn('--prototype "${PROTOTYPE:-0.1a}"', f.read())

    def test_name_only_in_comment_not_counted(self):
        with tempfile.TemporaryDirectory() as d:
            with open(os.path.join(d, "x.js"), "w", encoding="utf-8") as f:
                f.write('// test("Имя в комментарии", async () => {})\n'
                        'test("Настоящий тест", async () => {});\n')
            self.assertFalse(defined_as_test("Имя в комментарии", d))
            self.assertTrue(defined_as_test("Настоящий тест", d))

    def stand_manifest(self, entry):
        with open(os.path.join(HERE, "testdata", "stand-manifest.yaml"), encoding="utf-8") as f:
            data = yaml.safe_load(f)
        data["prototypes"][1]["stand_known_fail"] = [entry]
        path = write_tmp(data)
        self.addCleanup(os.remove, path)
        return path

    def check_stand_entry(self, entry):
        return run(
            self.stand_manifest(entry),
            os.path.join(HERE, "testdata", "empty-openapi.json"),
        )

    def test_stand_known_fail_requires_nonempty_fields(self):
        for field in ("test", "reason", "decision"):
            for value in (None, ""):
                with self.subTest(field=field, value=value):
                    entry = {"test": "Стендовый сбой", "reason": "причина", "decision": "В-84"}
                    if value is None:
                        del entry[field]
                    else:
                        entry[field] = value
                    r = self.check_stand_entry(entry)
                    self.assertEqual(1, r.returncode, r.stdout + r.stderr)
                    self.assertIn(field, r.stdout + r.stderr)

    def test_stand_known_fail_overrides_required_must_be_bool(self):
        r = self.check_stand_entry({
            "test": "Стендовый сбой", "reason": "причина", "decision": "В-84",
            "overrides_required": "yes",
        })
        self.assertEqual(1, r.returncode, r.stdout + r.stderr)
        self.assertIn("overrides_required", r.stdout + r.stderr)

    def test_stand_known_fail_stand_skip_must_be_bool(self):
        r = self.check_stand_entry({
            "test": "Стендовый сбой", "reason": "причина", "decision": "В-176",
            "stand_skip": "yes",
        })
        self.assertEqual(1, r.returncode, r.stdout + r.stderr)
        self.assertIn("stand_skip", r.stdout + r.stderr)

    def test_stand_known_fail_cannot_hide_required_without_override(self):
        for name in ("Текущая обязательная", "Ранняя обязательная"):
            with self.subTest(name=name):
                r = self.check_stand_entry({"test": name, "reason": "причина", "decision": "В-84"})
                self.assertEqual(1, r.returncode, r.stdout + r.stderr)
                self.assertIn(name, r.stdout + r.stderr)

    def test_stand_known_fail_cannot_hide_previous_ratchet_without_override(self):
        with open(os.path.join(HERE, "passed-0.0.txt"), encoding="utf-8") as f:
            name = f.readline().strip()
        r = self.check_stand_entry({"test": name, "reason": "причина", "decision": "В-84"})
        self.assertEqual(1, r.returncode, r.stdout + r.stderr)
        self.assertIn(name, r.stdout + r.stderr)

    def test_stand_known_fail_override_allows_required(self):
        r = self.check_stand_entry({
            "test": "Текущая обязательная", "reason": "причина", "decision": "В-84",
            "overrides_required": True,
        })
        self.assertEqual(0, r.returncode, r.stdout + r.stderr)

    @unittest.skipUnless(os.path.isdir(CONSOLEM_TESTS),
                         "нет каталога ../consolem/tests: соседний репозиторий не найден")
    def test_known_fail_names_exist(self):
        harness = read_corpus(CONSOLEM_TESTS, ["harness.js"])
        for proto in load()["prototypes"]:
            with self.subTest(prototype=proto["id"]):
                for n in proto["required"] + proto.get("forbidden_fail", []):
                    if n in harness:
                        continue
                    self.assertTrue(defined_as_test(n, CONSOLEM_TESTS), "нет в consolem: " + n)
                for k in proto["known_fail"]:
                    n = k["test"]
                    if n in harness:
                        continue
                    self.assertTrue(defined_as_test(n, CONSOLEM_TESTS), "нет в consolem: " + n)


if __name__ == "__main__":
    unittest.main()
