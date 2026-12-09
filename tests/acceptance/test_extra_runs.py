"""Дополнительные прогоны манифеста на своём наборе (план 3.1, раздел 4.4; задача A10)."""
import io
import json
import sys
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path

ACCEPTANCE_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(ACCEPTANCE_DIR))

import check_manifest
import run


FIXTURE_JS = (
    "/* шапка */\n"
    'window.CONSOLEM_FIXTURES={"demo":{"a":1},"one-domain":{"network":[],"keep":{"x":1}}};\n'
    'window.CONSOLEM_FIXTURE=window.CONSOLEM_FIXTURES.demo;\n'
)


def make_consolem(root):
    api = root / "api"
    tests = root / "tests"
    (api / "fixtures").mkdir(parents=True)
    tests.mkdir()
    (api / "fixture.js").write_text(FIXTURE_JS, encoding="utf-8")
    (api / "openapi.json").write_text('{"openapi":"3.1.0"}', encoding="utf-8")
    (api / "fixtures" / "one-domain.json").write_text(
        json.dumps({"network": [], "keep": {"x": 1}, "drop": 5}), encoding="utf-8")
    (tests / "api.html").write_bytes(b"<html><head></head>\xd0\xb0</html>")
    (tests / "sub").mkdir()
    (tests / "sub" / "api-read.js").write_bytes(b"test('x')\n")
    return api, tests


class MergePatchTests(unittest.TestCase):
    def test_rfc7396(self):
        target = {"a": 1, "b": {"c": 2, "d": 3}, "e": [1]}
        patch = {"a": None, "b": {"c": 9}, "e": [2], "f": {"g": None, "h": 1}}
        self.assertEqual({"b": {"c": 9, "d": 3}, "e": [2], "f": {"h": 1}}, run.merge_patch(target, patch))
        self.assertEqual({"a": 1, "b": {"c": 2, "d": 3}, "e": [1]}, target, "исходник не меняется")

    def test_non_object_patch_replaces(self):
        self.assertEqual([1], run.merge_patch({"a": 1}, [1]))


class BuildCopyTests(unittest.TestCase):
    def test_copy_replaces_one_domain_and_keeps_tests_bytes(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            api, tests = make_consolem(root / "consolem")
            patch = root / "p.json"
            patch.write_text(json.dumps({"network": [{"id": "n1"}], "drop": None}), encoding="utf-8")
            out_api, out_tests = run.build_extra_copy(api, tests, patch, root / "out" / "ownset")

            self.assertEqual(out_api.parent, out_tests.parent, "api и tests — соседи, как требует run.py")
            self.assertEqual((tests / "api.html").read_bytes(), (out_tests / "api.html").read_bytes())
            self.assertEqual((tests / "sub" / "api-read.js").read_bytes(),
                             (out_tests / "sub" / "api-read.js").read_bytes())
            self.assertEqual((api / "openapi.json").read_bytes(), (out_api / "openapi.json").read_bytes())

            expected = {"network": [{"id": "n1"}], "keep": {"x": 1}}
            fixture = json.loads((out_api / "fixtures" / "one-domain.json").read_text(encoding="utf-8"))
            self.assertEqual(expected, fixture)
            script = (out_api / "fixture.js").read_text(encoding="utf-8")
            self.assertTrue(script.startswith(FIXTURE_JS), "собранный файл consolem не правится, только дописывается")
            prefix = 'window.CONSOLEM_FIXTURES["one-domain"]='
            last = script.rstrip("\n").splitlines()[-1]
            self.assertTrue(last.startswith(prefix) and last.endswith(";"))
            self.assertEqual(expected, json.loads(last[len(prefix):-1]))
            self.assertEqual(FIXTURE_JS, (api / "fixture.js").read_text(encoding="utf-8"), "исходник цел")

    def test_rebuild_removes_stale_files(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            api, tests = make_consolem(root / "consolem")
            patch = root / "p.json"
            patch.write_text("{}", encoding="utf-8")
            out = root / "out" / "ownset"
            run.build_extra_copy(api, tests, patch, out)
            (out / "tests" / "stale.js").write_text("x", encoding="utf-8")
            run.build_extra_copy(api, tests, patch, out)
            self.assertFalse((out / "tests" / "stale.js").exists())


class ExtraRunManifestTests(unittest.TestCase):
    manifest = {
        "prototypes": [
            {"id": "0.0", "state": "accepted-fake"},
            {"id": "3.1", "extra_runs": [
                {"name": "ownset", "patch": "tests/acceptance/ownset/p31.json",
                 "required": ["Поиск: страницы", "Лицензии: сумма"]},
            ]},
        ],
    }

    def test_extra_runs_of_prototype(self):
        self.assertEqual(["ownset"], [e["name"] for e in run.extra_runs(self.manifest, "3.1")])
        self.assertEqual([], run.extra_runs(self.manifest, "0.0"))

    def test_extra_run_by_name(self):
        self.assertEqual("ownset", run.extra_run(self.manifest, "3.1", "ownset")["name"])
        with self.assertRaises(run.Refusal):
            run.extra_run(self.manifest, "3.1", "нет")

    def test_extra_errors_require_pass(self):
        extra = run.extra_run(self.manifest, "3.1", "ownset")
        report = {"Поиск: страницы": "PASS", "Лицензии: сумма": "SKIP"}
        self.assertEqual(["ownset: обязательный тест 'Лицензии: сумма': SKIP"], run.extra_errors(extra, report))
        report["Лицензии: сумма"] = "PASS"
        self.assertEqual([], run.extra_errors(extra, report))
        self.assertEqual(["ownset: обязательный тест 'Поиск: страницы': нет строки"],
                         run.extra_errors(extra, {"Лицензии: сумма": "PASS"}))

    def test_print_extra_runs(self):
        with tempfile.TemporaryDirectory() as d:
            path = Path(d) / "m.yaml"
            path.write_text(json.dumps(self.manifest), encoding="utf-8")
            out = io.StringIO()
            with redirect_stdout(out):
                code = run.main(["--manifest", str(path), "--prototype", "3.1", "--print-extra-runs"])
            self.assertEqual(0, code)
            self.assertEqual("ownset\ttests/acceptance/ownset/p31.json\n", out.getvalue())

    def test_report_path_names_extra_run(self):
        path = run._report_path("3.1", None, extra="ownset")
        self.assertTrue(path.name.startswith("3.1-ownset-"), path.name)


class CheckManifestExtraRunsTests(unittest.TestCase):
    def errors(self, extra_runs):
        return check_manifest.extra_runs_errors({"prototypes": [{"id": "3.1", "extra_runs": extra_runs}]})

    def test_valid(self):
        self.assertEqual([], self.errors([
            {"name": "ownset", "patch": "tests/acceptance/manifest.yaml", "required": ["a"]}]))

    def test_invalid(self):
        errors = self.errors([
            {"name": "Own Set", "patch": "нет/такого.json", "required": "a"},
            {"name": "ownset", "patch": "tests/acceptance/manifest.yaml", "required": []},
            {"name": "ownset", "patch": "tests/acceptance/manifest.yaml", "required": ["a"]},
        ])
        text = "\n".join(errors)
        self.assertIn("name", text)
        self.assertIn("нет/такого.json", text)
        self.assertIn("required", text)
        self.assertIn("повтор", text)

    def test_only(self):
        self.assertEqual([], self.errors([
            {"name": "one", "patch": "tests/acceptance/manifest.yaml", "required": ["a"], "only": "a"}]))
        self.assertIn("only", "\n".join(self.errors([
            {"name": "one", "patch": "tests/acceptance/manifest.yaml", "required": ["a"], "only": ""}])))


if __name__ == "__main__":
    unittest.main()
