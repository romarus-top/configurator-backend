import copy
import io
import json
import sys
import tempfile
import urllib.request
import threading
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest import mock

import yaml


ACCEPTANCE_DIR = Path(__file__).resolve().parent
TESTDATA = ACCEPTANCE_DIR / "testdata"
sys.path.insert(0, str(ACCEPTANCE_DIR))

import run

# Пины берутся из api/PIN и proto/ngp/PIN: смена пина не должна ронять тесты обвязки.
CONSOLEM_PIN = run._pin_commit(run.ROOT / "api" / "PIN")
NGP_PIN = run._pin_commit(run.ROOT / "proto" / "ngp" / "PIN")
_PINNED = None


def testdata_manifest():
    """Копия testdata/manifest.yaml с текущими пинами репозитория."""
    global _PINNED
    if _PINNED is None:
        manifest = yaml.safe_load((TESTDATA / "manifest.yaml").read_text(encoding="utf-8"))
        manifest["pins"] = {"consolem": CONSOLEM_PIN, "ngp": NGP_PIN}
        directory = tempfile.TemporaryDirectory()
        _PINNED = (directory, Path(directory.name) / "manifest.yaml")
        _PINNED[1].write_text(yaml.safe_dump(manifest, allow_unicode=True), encoding="utf-8")
    return _PINNED[1]


def tearDownModule():
    global _PINNED
    if _PINNED is not None:
        _PINNED[0].cleanup()
        _PINNED = None


class RunAcceptanceTests(unittest.TestCase):
    def setUp(self):
        self.manifest = yaml.safe_load((TESTDATA / "manifest.yaml").read_text(encoding="utf-8"))
        self.baseline = run.parse_report((TESTDATA / "baseline.txt").read_text(encoding="utf-8"))
        self.summary = json.loads((TESTDATA / "summary.json").read_text(encoding="utf-8"))

    def report(self, name):
        return run.parse_report((TESTDATA / name).read_text(encoding="utf-8"))

    def evaluate(self, report_name="green.txt", passed_before=()):
        return run.evaluate(
            copy.deepcopy(self.manifest),
            "0.0",
            self.report(report_name),
            self.baseline,
            passed_before,
            None,
        )

    def write_passed(self, full_report, manifest_path=None):
        manifest_path = manifest_path or testdata_manifest()
        check_stand = mock.Mock()
        check_stand.receiver.return_value = (mock.Mock(), [full_report])
        check_stand.run_page.return_value = (None, "")
        stderr = io.StringIO()
        with tempfile.TemporaryDirectory() as directory:
            acceptance_dir = Path(directory)
            with mock.patch.object(run, "consolem_commit", return_value=CONSOLEM_PIN), \
                    mock.patch.object(run.shutil, "which", return_value="/usr/bin/chromium"), \
                    mock.patch.object(run, "_load_check_stand", return_value=check_stand), \
                    mock.patch.object(run, "run_page", side_effect=lambda cs, *a: cs.run_page(*a)), \
                    mock.patch.object(run, "_fetch_capabilities", return_value={
                        "operations": ["getMe", "getReference", "stream"], "features": []
                    }), \
                    mock.patch.object(run, "ACCEPTANCE_DIR", acceptance_dir), \
                    redirect_stdout(io.StringIO()), redirect_stderr(stderr):
                code = run.main([
                    "--stand", "http://127.0.0.1:18080",
                    "--manifest", str(manifest_path),
                    "--prototype", "0.0",
                    "--write-passed",
                ])
            passed_path = acceptance_dir / "passed-0.0.txt"
            passed = passed_path.read_text(encoding="utf-8") if passed_path.exists() else None
        return code, passed, stderr.getvalue()

    def test_write_passed_matches_reference_ratchet(self):
        full_report = "\n".join([
            "PASS  Файлы тестов загрузились — 19",
            "PASS  Текущий администратор и часы сервера: me набора, время — сейчас по стенду",
            "PASS  Справочники: коды, без подписей",
            "PASS  Стенд: fixturePatch меняет набор только на этот прогон",
            "PASS  Справочник: joins — «Просмотр» и «Просмотр архива» вместе дают «Просмотр и архив»",
            "PASS  Ответы соответствуют openapi.json — 181 ответов и сообщений потока",
            "PASS  Неподдержанные операции отвечают 404 NO_ROUTE — 122",
            "PASS  Каждая объявленная операция покрыта тестами — 3 операций",
        ])
        code, passed, stderr = self.write_passed(full_report, ACCEPTANCE_DIR / "manifest.yaml")
        self.assertEqual(0, code, stderr)
        expected = (ACCEPTANCE_DIR / "passed-0.0.txt").read_text(encoding="utf-8")
        self.assertEqual(expected, passed)

    def test_write_passed_preserves_dash_inside_name(self):
        full_name = "Текущий администратор и часы сервера: me набора, время — сейчас по стенду"
        report = run.parse_report("\n".join([
            "PASS  Файлы тестов загрузились — 19",
            f"PASS  {full_name}",
        ]))
        manifest = {"prototypes": [{"required": [full_name, "Файлы тестов загрузились"]}]}
        self.assertEqual(
            sorted([full_name, "Файлы тестов загрузились"]),
            run._passed_names(report, manifest),
        )

    def test_parse_report_strips_layer(self):
        report = run.parse_report("\n".join([
            "PASS  [механизм] Дерево: верхний уровень — 3",
            "FAIL  [vms.camera/1] Определить модель — модель Axis: x",
            "SKIP  [API видео] Живое видео — система не умеет",
            "PASS  Файлы тестов загрузились — 19",
            "LAYER механизм — прошли 1, не прошли 0, пропущено 0",
        ]))
        self.assertEqual({
            "Дерево: верхний уровень — 3": "PASS",
            "Определить модель — модель Axis: x": "FAIL",
            "Живое видео — система не умеет": "SKIP",
            "Файлы тестов загрузились — 19": "PASS",
        }, report)
        self.assertEqual("PASS", run.status_of(report, "Дерево: верхний уровень"))

    def test_write_passed_warns_about_unmatched_name(self):
        full_report = (TESTDATA / "green.txt").read_text(encoding="utf-8") + \
            "PASS  Новый тест — 17\n"
        code, passed, stderr = self.write_passed(full_report)
        self.assertEqual(0, code, stderr)
        self.assertIn("Новый тест — 17\n", passed)
        self.assertIn("не удалось сопоставить", stderr)
        self.assertIn("Новый тест — 17", stderr)

    def test_required_skip_is_failure(self):
        self.manifest["prototypes"][0]["allowed_skip"] = [
            {"test": "Обязательный тест", "reason": "обязательный нельзя пропускать"}
        ]
        errors = self.evaluate("required_skip.txt")
        self.assertTrue(errors)
        self.assertTrue(any("Обязательный тест" in error for error in errors))

    def test_required_pass_accepts(self):
        self.assertEqual([], self.evaluate())

    def test_allowed_skip_is_not_failure(self):
        self.manifest["prototypes"][0]["allowed_skip"] = [
            {"test": "Раньше проходило", "reason": "функция пока не объявлена"}
        ]
        errors = self.evaluate("allowed_skip.txt", ["Раньше проходило"])
        self.assertEqual([], errors)

    def test_name_with_dash_matches(self):
        report = self.report("green.txt")
        full_name = "Текущий администратор и часы сервера: me набора, время — сейчас по стенду"
        self.assertEqual("PASS", run.status_of(report, full_name))
        self.assertEqual("PASS", run.status_of(report, "Файлы тестов загрузились"))
        self.assertIsNone(run.status_of(report, "Файлы тестов"))

    def test_forbidden_fail_present_fails(self):
        manifest = copy.deepcopy(self.manifest)
        manifest["prototypes"][0]["forbidden_fail"] = ["Тестовый стенд доступен"]
        errors = run.evaluate(
            manifest, "0.0", self.report("forbidden_fail.txt"), self.baseline, [], None
        )
        self.assertTrue(errors)
        self.assertTrue(any("Тестовый стенд доступен" in error for error in errors))

    def test_ratchet_regression_fails(self):
        errors = self.evaluate("ratchet_regression.txt", ["Раньше проходило"])
        self.assertTrue(errors)
        self.assertTrue(any("Раньше проходило" in error for error in errors))

    def test_worse_than_baseline_fails(self):
        errors = self.evaluate("worse_than_baseline.txt")
        self.assertTrue(errors)
        self.assertTrue(any(error.startswith("хуже эталона:") for error in errors))

    def test_known_fail_allowed(self):
        manifest = copy.deepcopy(self.manifest)
        manifest["prototypes"][0]["known_fail"] = [
            {"test": "Известный провал", "until": "owner", "reason": "решение владельца"}
        ]
        errors = run.evaluate(
            manifest, "0.0", self.report("known_fail.txt"), self.baseline, [], None
        )
        self.assertEqual([], errors)

    def test_stand_known_fail_allowed_only_on_stand(self):
        manifest = copy.deepcopy(self.manifest)
        manifest["prototypes"][0]["stand_known_fail"] = [
            {"test": "Известный провал", "reason": "стенд", "decision": "В-84"}
        ]
        args = (manifest, "0.0", self.report("known_fail.txt"), self.baseline, [], None)
        self.assertEqual([], run.evaluate(*args, target="stand"))
        self.assertTrue(any("хуже эталона" in error for error in run.evaluate(*args)))

    def test_stand_override_allows_required_and_ratchet_fail(self):
        manifest = copy.deepcopy(self.manifest)
        manifest["prototypes"][0]["stand_known_fail"] = [
            {"test": "Обязательный тест", "reason": "стенд", "decision": "В-84",
             "overrides_required": True},
            {"test": "Раньше проходило", "reason": "стенд", "decision": "В-84",
             "overrides_required": True},
        ]
        report = {"Обязательный тест — на стенде": "FAIL", "Раньше проходило": "FAIL"}
        errors = run.evaluate(
            manifest, "0.0", report, self.baseline, ["Раньше проходило"], None, target="stand"
        )
        self.assertEqual([], errors)

    def test_stand_known_fail_without_override_keeps_required(self):
        manifest = copy.deepcopy(self.manifest)
        manifest["prototypes"][0]["stand_known_fail"] = [
            {"test": "Обязательный тест", "reason": "стенд", "decision": "В-84"}
        ]
        errors = run.evaluate(
            manifest, "0.0", {"Обязательный тест": "FAIL"}, self.baseline, [], None, target="stand"
        )
        self.assertTrue(any("Обязательный тест" in error for error in errors))

    def test_stand_override_does_not_allow_skip_or_missing_required(self):
        manifest = copy.deepcopy(self.manifest)
        manifest["prototypes"][0]["stand_known_fail"] = [
            {"test": "Обязательный тест", "reason": "стенд", "decision": "В-84",
             "overrides_required": True}
        ]
        for report in ({}, {"Обязательный тест": "SKIP"}):
            with self.subTest(report=report):
                errors = run.evaluate(
                    manifest, "0.0", report, self.baseline, [], None, target="stand"
                )
                self.assertTrue(any("Обязательный тест" in error for error in errors))

    def stand_skip_manifest(self):
        manifest = copy.deepcopy(self.manifest)
        manifest["prototypes"][0]["stand_known_fail"] = [
            {"test": "Обязательный тест", "reason": "стенд", "decision": "В-176",
             "overrides_required": True, "stand_skip": True}
        ]
        return manifest

    def test_stand_skip_allows_skip_and_fail_on_stand(self):
        manifest = self.stand_skip_manifest()
        for status in ("SKIP", "FAIL"):
            with self.subTest(status=status):
                errors = run.evaluate(
                    manifest, "0.0", {"Обязательный тест": status}, self.baseline,
                    ["Обязательный тест"], None, target="stand"
                )
                self.assertEqual([], errors)

    def test_stand_skip_does_not_allow_missing_row_or_fake_target(self):
        manifest = self.stand_skip_manifest()
        for report, target in (({}, "stand"), ({"Обязательный тест": "SKIP"}, "fake")):
            with self.subTest(report=report, target=target):
                errors = run.evaluate(
                    manifest, "0.0", report, self.baseline, [], None, target=target
                )
                self.assertTrue(any("Обязательный тест" in error for error in errors))

    def test_stand_does_not_check_scenarios(self):
        manifest = self.scenario_manifest()
        self.assertEqual([], run.scenario_errors(manifest, "0.3", None, target="stand"))

    def test_stand_rejects_scenarios_and_write_passed(self):
        for extra in (["--scenarios", "pass"], ["--write-passed"]):
            with self.subTest(extra=extra), redirect_stderr(io.StringIO()) as stderr:
                code = run.main([
                    "--target", "stand", "--stand", "http://127.0.0.1:18080",
                    "--manifest", str(testdata_manifest()), "--prototype", "0.0",
                ] + extra)
                self.assertEqual(2, code)
                self.assertIn("недоступ", stderr.getvalue())

    def test_capabilities_shrink_fails(self):
        manifest = copy.deepcopy(self.manifest)
        manifest["prototypes"] = [
            {
                "id": "0.0",
                "state": "accepted-fake",
                "capabilities": {"operations": ["getMe", "getReference", "stream"], "features": ["assist"]},
                "required": [],
            },
            {
                "id": "0.1",
                "state": "draft",
                "capabilities": {"operations": ["getMe", "getReference"], "features": []},
                "required": ["Обязательный тест"],
                "known_fail": [],
            },
        ]
        errors = run.evaluate(manifest, "0.1", self.report("green.txt"), self.baseline, [], None)
        self.assertTrue(errors)
        self.assertTrue(any("stream" in error for error in errors))
        self.assertTrue(any("assist" in error for error in errors))

    def scenario_manifest(self, earlier_state="accepted-fake"):
        manifest = copy.deepcopy(self.manifest)
        manifest["prototypes"] = [
            {"id": "0.2", "state": earlier_state, "scenarios": ["tests/scenarios"]},
            {"id": "0.3", "state": "draft"},
            {"id": "0.4", "state": "draft", "scenarios": ["tests/other"]},
        ]
        return manifest

    def test_scenarios_of_current_and_accepted_before(self):
        manifest = self.scenario_manifest()
        self.assertEqual(["tests/scenarios"], run.required_scenarios(manifest, "0.3"))
        self.assertEqual(["tests/scenarios", "tests/other"], run.required_scenarios(manifest, "0.4"))
        self.assertEqual([], run.required_scenarios(self.scenario_manifest("draft"), "0.3"))

    def test_scenarios_result_checked(self):
        manifest = self.scenario_manifest()
        self.assertEqual([], run.scenario_errors(manifest, "0.3", "pass"))
        self.assertEqual(["сценарии tests/scenarios: FAIL"], run.scenario_errors(manifest, "0.3", "fail"))
        self.assertEqual(["сценарии tests/scenarios: не запускались (--scenarios)"],
                         run.scenario_errors(manifest, "0.3", None))
        self.assertEqual([], run.scenario_errors(self.scenario_manifest("draft"), "0.3", None))

    def test_print_scenarios(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "manifest.yaml"
            path.write_text(yaml.safe_dump(self.scenario_manifest(), allow_unicode=True), encoding="utf-8")
            out = io.StringIO()
            with redirect_stdout(out):
                code = run.main(["--manifest", str(path), "--prototype", "0.4", "--print-scenarios"])
        self.assertEqual(0, code)
        self.assertEqual("tests/scenarios\ntests/other\n", out.getvalue())

    def test_stand_missing_manifest_capability_fails(self):
        declared = {"operations": ["getMe", "putStreamWatch"], "features": []}
        stand = {"operations": ["getMe"], "features": []}
        errors = run.missing_capabilities(declared, stand)
        self.assertEqual(["стенд не объявил capabilities.operations: putStreamWatch"], errors)

    def test_stand_with_all_manifest_capabilities_passes(self):
        declared = {"operations": ["getMe"], "features": []}
        stand = {"operations": ["getMe", "stream"], "features": ["assist"]}
        self.assertEqual([], run.missing_capabilities(declared, stand))

    def test_alternator_share_below_30_fails(self):
        summary = copy.deepcopy(self.summary)
        summary["total"] = 10
        summary["byInstance"] = {"A": 8, "B": 1}
        errors = run.evaluate(
            self.manifest, "0.0", self.report("green.txt"), self.baseline, [], summary
        )
        self.assertTrue(errors)
        self.assertTrue(any("30" in error for error in errors))

    def test_alternator_no_restart_fails(self):
        summary = copy.deepcopy(self.summary)
        summary["restartAtSeq"] = None
        summary["bAfterRestart"] = 0
        errors = run.evaluate(
            self.manifest, "0.0", self.report("green.txt"), self.baseline, [], summary
        )
        self.assertTrue(errors)
        self.assertTrue(any("restartAtSeq" in error for error in errors))

    def test_alternator_restart_failed_fails(self):
        summary = copy.deepcopy(self.summary)
        summary["restartFailed"] = True
        errors = run.evaluate(
            self.manifest, "0.0", self.report("green.txt"), self.baseline, [], summary
        )
        self.assertTrue(errors)
        self.assertTrue(any("restartFailed" in error for error in errors))

    def test_alternator_slow_header_fails_on_fake(self):
        summary = copy.deepcopy(self.summary)
        summary["maxHeaderMs"] = 5001
        errors = run.evaluate(
            self.manifest, "0.0", self.report("green.txt"), self.baseline, [], summary
        )
        self.assertTrue(any("maxHeaderMs" in error for error in errors))

    def test_alternator_slow_header_allowed_on_stand(self):
        # В-1 (С-ЧТЕН, решение владельца 2026-11-24): на стенде предела времени ответа нет,
        # создание устройства ждёт настоящий драйвер.
        summary = copy.deepcopy(self.summary)
        summary["maxHeaderMs"] = 60000
        errors = run.evaluate(
            self.manifest, "0.0", self.report("green.txt"), self.baseline, [], summary,
            target="stand",
        )
        self.assertFalse(any("maxHeaderMs" in error for error in errors), errors)

    def test_stand_reports_go_to_own_folder(self):
        self.assertEqual(run.ACCEPTANCE_DIR / "reports" / "stand", run._report_path("0.0", None, "stand").parent)
        self.assertEqual(run.ACCEPTANCE_DIR / "reports", run._report_path("0.0", None, "fake").parent)
        self.assertEqual(Path("x/y.txt"), run._report_path("0.0", "x/y.txt", "stand"))

    def test_wrong_consolem_commit_refuses(self):
        with mock.patch.object(run, "consolem_commit", return_value="0000000"):
            code = run.main([
                "--stand", "http://127.0.0.1:18080",
                "--manifest", str(testdata_manifest()),
                "--prototype", "0.0",
            ])
        self.assertEqual(2, code)

    def test_reference_failure_refuses_before_browser(self):
        check_stand = mock.Mock()
        check_stand.receiver.return_value = (mock.Mock(), ["PASS  Обязательный тест"])
        check_stand.run_page.return_value = (None, "PASS  Обязательный тест")
        stderr = io.StringIO()
        with mock.patch.object(run, "consolem_commit", return_value=CONSOLEM_PIN), \
                mock.patch.object(run.shutil, "which", return_value="/usr/bin/chromium"), \
                mock.patch.object(run, "_load_check_stand", return_value=check_stand), \
                mock.patch.object(run, "run_page", side_effect=lambda cs, *a: cs.run_page(*a)), \
                mock.patch.object(run, "_fetch_capabilities", side_effect=OSError("стенд недоступен")), \
                redirect_stdout(io.StringIO()), redirect_stderr(stderr):
            code = run.main([
                "--stand", "http://127.0.0.1:18080",
                "--manifest", str(testdata_manifest()),
                "--prototype", "0.0",
            ])
        self.assertEqual(2, code, stderr.getvalue())
        self.assertIn("GET /reference", stderr.getvalue())
        check_stand.run_page.assert_not_called()

    def test_summary_created_during_run_is_used(self):
        full_report = (TESTDATA / "green.txt").read_text(encoding="utf-8")
        check_stand = mock.Mock()
        check_stand.receiver.return_value = (mock.Mock(), [full_report])
        with tempfile.TemporaryDirectory() as directory:
            summary_path = Path(directory) / "summary.json"

            def run_page(*_args):
                summary_path.write_text(json.dumps(self.summary), encoding="utf-8")
                return None, ""

            check_stand.run_page.side_effect = run_page
            stdout = io.StringIO()
            stderr = io.StringIO()
            with mock.patch.object(run, "consolem_commit", return_value=CONSOLEM_PIN), \
                    mock.patch.object(run.shutil, "which", return_value="/usr/bin/chromium"), \
                    mock.patch.object(run, "_load_check_stand", return_value=check_stand), \
                    mock.patch.object(run, "run_page", side_effect=lambda cs, *a: cs.run_page(*a)), \
                    mock.patch.object(run, "_fetch_capabilities", return_value={
                        "operations": ["getMe", "getReference", "stream"], "features": []
                    }), \
                    redirect_stdout(stdout), redirect_stderr(stderr):
                code = run.main([
                    "--stand", "http://127.0.0.1:18080",
                    "--manifest", str(testdata_manifest()),
                    "--prototype", "0.0",
                    "--alternator-summary", str(summary_path),
                    "--report-out", str(Path(directory) / "report.txt"),
                ])
            self.assertEqual(0, code, stderr.getvalue())
            self.assertIn("Чередователь:", stdout.getvalue())

    def test_summary_is_reread_until_total_stabilizes(self):
        full_report = (TESTDATA / "green.txt").read_text(encoding="utf-8")
        check_stand = mock.Mock()
        check_stand.receiver.return_value = (mock.Mock(), [full_report])
        with tempfile.TemporaryDirectory() as directory:
            summary_path = Path(directory) / "summary.json"
            stale_summary = copy.deepcopy(self.summary)
            stale_summary["total"] = 1
            stale_summary["restartAtSeq"] = None
            stale_summary["bAfterRestart"] = 0
            timer = None

            def run_page(*_args):
                nonlocal timer
                summary_path.write_text(json.dumps(stale_summary), encoding="utf-8")
                timer = threading.Timer(
                    0.05,
                    lambda: summary_path.write_text(json.dumps(self.summary), encoding="utf-8"),
                )
                timer.start()
                return None, ""

            check_stand.run_page.side_effect = run_page
            stdout = io.StringIO()
            stderr = io.StringIO()
            with mock.patch.object(run, "consolem_commit", return_value=CONSOLEM_PIN), \
                    mock.patch.object(run.shutil, "which", return_value="/usr/bin/chromium"), \
                    mock.patch.object(run, "_load_check_stand", return_value=check_stand), \
                    mock.patch.object(run, "run_page", side_effect=lambda cs, *a: cs.run_page(*a)), \
                    mock.patch.object(run, "_fetch_capabilities", return_value={
                        "operations": ["getMe", "getReference", "stream"], "features": []
                    }), \
                    redirect_stdout(stdout), redirect_stderr(stderr):
                code = run.main([
                    "--stand", "http://127.0.0.1:18080",
                    "--manifest", str(testdata_manifest()),
                    "--prototype", "0.0",
                    "--alternator-summary", str(summary_path),
                    "--report-out", str(Path(directory) / "report.txt"),
                ])
            if timer is not None:
                timer.cancel()
                timer.join()
            self.assertEqual(0, code, stderr.getvalue())
            self.assertIn("Чередователь:", stdout.getvalue())

    def test_summary_read_error_keeps_report_and_fails_acceptance(self):
        full_report = (TESTDATA / "green.txt").read_text(encoding="utf-8")
        check_stand = mock.Mock()
        check_stand.receiver.return_value = (mock.Mock(), [full_report])
        check_stand.run_page.return_value = (None, "")
        with tempfile.TemporaryDirectory() as directory:
            summary_path = Path(directory) / "missing-summary.json"
            report_path = Path(directory) / "report.txt"
            stderr = io.StringIO()
            with mock.patch.object(run, "consolem_commit", return_value=CONSOLEM_PIN), \
                    mock.patch.object(run.shutil, "which", return_value="/usr/bin/chromium"), \
                    mock.patch.object(run, "_load_check_stand", return_value=check_stand), \
                    mock.patch.object(run, "run_page", side_effect=lambda cs, *a: cs.run_page(*a)), \
                    mock.patch.object(run, "_fetch_capabilities", return_value={
                        "operations": ["getMe", "getReference", "stream"], "features": []
                    }), \
                    redirect_stdout(io.StringIO()), redirect_stderr(stderr):
                code = run.main([
                    "--stand", "http://127.0.0.1:18080",
                    "--manifest", str(testdata_manifest()),
                    "--prototype", "0.0",
                    "--alternator-summary", str(summary_path),
                    "--report-out", str(report_path),
                ])
            self.assertEqual(1, code, stderr.getvalue())
            self.assertEqual(full_report.rstrip() + "\n", report_path.read_text(encoding="utf-8"))
            self.assertIn("FAIL приёмки", stderr.getvalue())
            self.assertIn(str(summary_path), stderr.getvalue())

    def test_real_manifest_uses_prototype_baseline(self):
        # Эталон 590e3cc валит строку покрытия операций (PUT /test/kinds без тестов),
        # а с 1.3а она в required 0.0 — тест проверяет только связь с эталоном.
        full_report = (
            run.ROOT / "docs/dev-notes/работа/simulate_caps.p00.out.txt"
        ).read_text(encoding="utf-8").replace(
            "FAIL  Каждая объявленная операция покрыта тестами — без тестов: PUT /test/kinds/{kind}",
            "PASS  Каждая объявленная операция покрыта тестами — 3 операций",
        )
        check_stand = mock.Mock()
        check_stand.receiver.return_value = (mock.Mock(), [full_report])
        check_stand.run_page.return_value = (None, "")
        stderr = io.StringIO()
        with tempfile.TemporaryDirectory() as directory, \
                mock.patch.object(run, "consolem_commit", return_value=CONSOLEM_PIN), \
                mock.patch.object(run.shutil, "which", return_value="/usr/bin/chromium"), \
                mock.patch.object(run, "_load_check_stand", return_value=check_stand), \
                mock.patch.object(run, "run_page", side_effect=lambda cs, *a: cs.run_page(*a)), \
                mock.patch.object(run, "_fetch_capabilities", return_value={
                    "operations": ["getMe", "getReference", "stream"], "features": []
                }), \
                redirect_stdout(io.StringIO()), redirect_stderr(stderr):
            code = run.main([
                "--stand", "http://127.0.0.1:18080",
                "--manifest", str(ACCEPTANCE_DIR / "manifest.yaml"),
                "--prototype", "0.0",
                "--report-out", str(Path(directory) / "report.txt"),
            ])
        self.assertEqual(0, code, stderr.getvalue())

    def test_missing_baseline_names_manifest_and_key(self):
        manifest = yaml.safe_load((ACCEPTANCE_DIR / "manifest.yaml").read_text(encoding="utf-8"))
        del manifest["prototypes"][0]["baseline"]
        stderr = io.StringIO()
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "manifest.yaml"
            path.write_text(yaml.safe_dump(manifest, allow_unicode=True), encoding="utf-8")
            with mock.patch.object(run, "consolem_commit", return_value=CONSOLEM_PIN), \
                    mock.patch.object(run.shutil, "which", return_value="/usr/bin/chromium"), \
                    redirect_stderr(stderr):
                code = run.main([
                    "--stand", "http://127.0.0.1:18080",
                    "--manifest", str(path),
                    "--prototype", "0.0",
                ])
        self.assertEqual(2, code)
        self.assertIn(str(path), stderr.getvalue())
        self.assertIn("baseline", stderr.getvalue())

    def test_missing_manifest_key_names_manifest_and_key(self):
        stderr = io.StringIO()
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "manifest.yaml"
            path.write_text(f"pins: {{consolem: {CONSOLEM_PIN}, ngp: {NGP_PIN}}}\n", encoding="utf-8")
            with redirect_stderr(stderr):
                code = run.main([
                    "--stand", "http://127.0.0.1:18080",
                    "--manifest", str(path),
                    "--prototype", "0.0",
                ])
        self.assertEqual(2, code)
        self.assertIn(str(path), stderr.getvalue())
        self.assertIn("prototypes", stderr.getvalue())


if __name__ == "__main__":
    unittest.main()


class PageTests(unittest.TestCase):
    """Страница тестов consolem по HTTP-адресу на loopback (С-К4); обёртка З-3 снята в 0.11.1."""

    def make_consolem(self, root):
        tests = root / "tests"
        tests.mkdir(parents=True)
        (tests / "api.html").write_text(
            "<!doctype html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n"
            "<script src=\"harness.js\"></script>\n<script src=\"api-read.js\"></script>\n"
            "</head>\n<body></body>\n</html>\n",
            encoding="utf-8",
        )
        return root

    def test_page_keeps_consolem_scripts_without_guard(self):
        with tempfile.TemporaryDirectory() as d:
            tests = self.make_consolem(Path(d) / "consolem") / "tests"
            html = run.page_html(tests, "http://127.0.0.1:1/tests/")
            self.assertIn('<base href="http://127.0.0.1:1/tests/">', html)
            self.assertIn('<script src="harness.js"></script>', html)
            self.assertIn('<script src="api-read.js"></script>', html)
            # З-3 снята: харнесс пина закрывает потоки сам (../consolem/tests/harness.js:506-515).
            self.assertNotIn("ApiTest.subscribeForTest", html)

    # С-К4: страница и файлы consolem — с HTTP-адреса на loopback, не с диска.
    def test_page_served_from_loopback_http(self):
        with tempfile.TemporaryDirectory() as d:
            consolem = self.make_consolem(Path(d) / "consolem")
            (consolem / "api").mkdir()
            (consolem / "api" / "openapi.json").write_text("{}", encoding="utf-8")
            (consolem / "tests" / "api-read.js").write_text("// проверки", encoding="utf-8")
            server, page = run.serve_page(consolem / "tests")
            try:
                self.assertTrue(page.startswith("http://127.0.0.1:"), page)
                with urllib.request.urlopen(page, timeout=5) as response:
                    html = response.read().decode("utf-8")
                origin = page.rsplit("/", 1)[0]
                self.assertIn(f'<base href="{origin}/tests/">', html)
                with urllib.request.urlopen(origin + "/tests/api-read.js", timeout=5) as response:
                    self.assertEqual(200, response.status)
                with urllib.request.urlopen(origin + "/api/openapi.json", timeout=5) as response:
                    self.assertEqual(b"{}", response.read())
            finally:
                server.shutdown()
                server.server_close()

    def test_page_refuses_unknown_layout(self):
        with tempfile.TemporaryDirectory() as d:
            tests = Path(d) / "consolem" / "tests"
            tests.mkdir(parents=True)
            (tests / "api.html").write_text("<html><head></head></html>", encoding="utf-8")
            with self.assertRaises(run.Refusal):
                run.page_html(tests, "http://127.0.0.1:1/tests/")

    def test_check_stand_receives_custom_paths(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            api = root / "api"
            tests = root / "tests"
            api.mkdir()
            tests.mkdir()
            saved = {name: sys.modules.get(name) for name in ("check_stand", "cli_paths")}
            for name in saved:
                sys.modules.pop(name, None)
            try:
                check_stand = run._load_check_stand(str(api), str(tests))
                self.assertEqual(str(tests), check_stand.TESTS)
                self.assertEqual(str(api), check_stand.API)
            finally:
                for name, module in saved.items():
                    sys.modules.pop(name, None)
                    if module is not None:
                        sys.modules[name] = module

    def test_non_adjacent_api_and_tests_refused(self):
        with tempfile.TemporaryDirectory() as d, redirect_stderr(io.StringIO()) as stderr:
            root = Path(d)
            (root / "api").mkdir()
            (root / "elsewhere" / "tests").mkdir(parents=True)
            code = run.main([
                "--stand", "http://127.0.0.1:18080",
                "--manifest", str(testdata_manifest()), "--prototype", "0.0",
                "--api", str(root / "api"), "--tests", str(root / "elsewhere" / "tests"),
            ])
            self.assertEqual(2, code)
            self.assertIn("../api", stderr.getvalue())
