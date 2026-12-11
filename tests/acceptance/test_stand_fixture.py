import copy
import importlib.util
import io
import json
import tempfile
import threading
import unittest
from contextlib import redirect_stderr, redirect_stdout
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from unittest import mock
from urllib.parse import parse_qs, urlparse


ROOT = Path(__file__).resolve().parents[2]
SPEC = importlib.util.spec_from_file_location("stand_fixture", ROOT / "scripts/stand-fixture.py")
stand_fixture = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(stand_fixture)


OLD_DOMAIN = "10000001-0000-4000-8000-000000000000"
NEW_DOMAIN = "46fbf83c-eb6d-4913-9fa1-653b5a277358"
NEW_SERVER = "140d9fa4-0000-4000-8000-000000000001"
NEW_ARCHIVE = "240d9fa4-0000-4000-8000-000000000001"
NEW_CAMERA = "340d9fa4-0000-4000-8000-000000000001"
OLD_SERVER = "20000001-0000-4000-8000-000000000000"
OLD_ENTRY = "30000013-0000-4000-8000-000000000000"
OLD_PARKING = "30000038-0000-4000-8000-000000000000"
NEW_CAMERA_2 = "340d9fa4-0000-4000-8000-000000000002"
NEW_CAMERA_3 = "340d9fa4-0000-4000-8000-000000000003"
RULE = "70000001-0000-4000-8000-000000000000"
ROLE = "80000004-0000-4000-8000-000000000000"
OLD_USER = "90000001-0000-4000-8000-000000000000"
NEW_USER = "940d9fa4-0000-4000-8000-000000000001"


def original_fixture():
    return {
        "version": 1,
        "timezone": "Europe/Moscow",
        "kinds": [
            {"kind": "domain", "schema": {"type": "object", "properties": {}}},
            {"kind": "server", "schema": {"type": "object", "properties": {}}},
            {
                "kind": "camera",
                "schema": {
                    "type": "object",
                    "properties": {
                        "serverId": {"type": "string", "x-ref": {"kinds": ["server"]}},
                        "archiveId": {"type": "string", "x-ref": {"implements": ["vms.archive/1"]}},
                        "extraArchives": {
                            "type": "array",
                            "items": {
                                "type": "object",
                                "properties": {
                                    "archiveId": {"type": "string", "x-ref": {"implements": ["vms.archive/1"]}}
                                },
                            },
                        },
                    },
                },
            },
            {"kind": "archive.local", "schema": {"type": "object", "properties": {}}},
        ],
        "units": [
            {"uid": OLD_DOMAIN, "kind": "domain", "name": "Старый домен", "parentId": None, "version": "1", "properties": {}},
        ],
        "access": {
            "version": "1",
            "roles": [{"id": "role"}],
            "users": [
                {"id": OLD_USER, "login": "root", "name": "Старое имя", "enabled": True},
                {"id": "other", "login": "admin", "enabled": True},
            ],
        },
        "me": {"userId": OLD_USER},
        "journal": [{"id": "entry", "deviceId": "old-camera"}],
        "stand": {"deviceConfig": {"old-stream": {"fps": 15}}},
    }


def backend_units():
    return [
        {"uid": NEW_DOMAIN, "kind": "domain", "name": "Ubuntu", "parentId": None, "domainId": None, "version": "2.1", "properties": {}},
        {"uid": NEW_SERVER, "kind": "server", "name": "Node1", "parentId": None, "domainId": NEW_DOMAIN, "version": "3.1", "properties": {}},
        {"uid": NEW_ARCHIVE, "kind": "archive.local", "name": "Archive", "parentId": NEW_SERVER, "domainId": NEW_DOMAIN, "version": "4.1", "properties": {}},
        {
            "uid": NEW_CAMERA,
            "kind": "camera",
            "name": "Главный вход",
            "parentId": None,
            "domainId": NEW_DOMAIN,
            "folders": [NEW_DOMAIN],
            "version": "5.1",
            "properties": {
                "serverId": NEW_SERVER,
                "archiveId": NEW_ARCHIVE,
                "extraArchives": [{"archiveId": NEW_ARCHIVE}],
            },
        },
    ]


def me_body():
    return {
        "userId": NEW_USER,
        "login": "root",
        "name": "Администратор",
        "serverTime": "2026-11-24T06:00:00Z",
        "timezone": "Asia/Almaty",
    }


class StandFixtureTests(unittest.TestCase):
    def test_backend_uids_replace_units_and_their_links(self):
        result = stand_fixture.build_fixture(original_fixture(), backend_units(), me_body())

        self.assertEqual(backend_units(), result["units"])
        camera = result["units"][-1]
        self.assertEqual(NEW_DOMAIN, camera["domainId"])
        self.assertEqual([NEW_DOMAIN], camera["folders"])
        self.assertEqual(NEW_SERVER, camera["properties"]["serverId"])
        self.assertEqual(NEW_ARCHIVE, camera["properties"]["extraArchives"][0]["archiveId"])
        self.assertEqual("Asia/Almaty", result["timezone"])
        self.assertEqual({"userId": NEW_USER}, result["me"])
        self.assertEqual(
            {"id": NEW_USER, "login": "root", "name": "Администратор", "enabled": True},
            result["access"]["users"][0],
        )
        self.assertEqual(original_fixture()["journal"], result["journal"])
        self.assertEqual(original_fixture()["kinds"], result["kinds"])

    def test_stand_users_replace_fixture_users(self):
        """Б-2: access.users — только учётки стенда из desired.json; me — первый, actAs берёт следующего."""
        original = original_fixture()
        original["access"]["users"] = [
            {"id": OLD_USER, "login": "root", "enabled": True, "roleIds": ["admin-role"], "email": "a@b"},
            {"id": "other", "login": "admin", "enabled": True, "roleIds": ["admin-role"]},
            {"id": "op", "login": "op", "enabled": True, "roleIds": ["operator-role"]},
        ]
        stand_users = [
            {"login": "root", "role": "admin"},
            {"login": "root2", "role": "admin"},
            {"login": "u1", "role": "operator"},
        ]
        result = stand_fixture.build_fixture(original, backend_units(), me_body(), stand_users)

        users = result["access"]["users"]
        self.assertEqual(["root", "root2", "u1"], [u["login"] for u in users])
        self.assertEqual(NEW_USER, users[0]["id"])
        self.assertEqual(["admin-role"], users[1]["roleIds"])
        self.assertEqual(["operator-role"], users[2]["roleIds"])
        self.assertTrue(all(u["enabled"] for u in users))
        self.assertEqual(3, len({u["id"] for u in users}))
        other = next(u for u in users if u["id"] != result["me"]["userId"] and u["enabled"])
        self.assertEqual("root2", other["login"])

    def test_stand_users_take_id_name_email_from_backend(self):
        """ПС-7 приёмки 3.2: id, имя и почта учёток стенда — из GET /access/users, а не uuid5 и шаблон."""
        original = original_fixture()
        original["access"]["users"] = [
            {"id": OLD_USER, "login": "root", "enabled": True, "roleIds": ["admin-role"], "email": "a@b"},
            {"id": "op", "login": "op", "name": "Оператор", "enabled": True, "roleIds": ["operator-role"], "email": "op@x"},
        ]
        stand_users = [{"login": "root", "role": "admin"}, {"login": "u1", "role": "operator"}]
        backend_users = [
            {"id": NEW_USER, "login": "root", "name": "root", "email": "", "enabled": True, "roleIds": ["admin-role"]},
            {"id": "947c9c8d-d39f-43bd-8012-0b668d7d0ab6", "login": "U1", "name": "u1", "email": "", "enabled": True, "roleIds": ["operator-role"]},
        ]
        result = stand_fixture.build_fixture(original, backend_units(), me_body(), stand_users, backend_users)

        users = result["access"]["users"]
        self.assertEqual(["root", "u1", "op"], [u["login"] for u in users], "учётки стенда первыми, затем пользователи набора")
        self.assertEqual("op@x", users[2]["email"])
        self.assertEqual(NEW_USER, users[0]["id"])
        self.assertEqual(["947c9c8d-d39f-43bd-8012-0b668d7d0ab6", "u1", ""], [users[1][k] for k in ("id", "name", "email")])
        self.assertEqual("u1", users[1]["login"])
        self.assertEqual(["operator-role"], users[1]["roleIds"])

    def test_stand_user_missing_in_backend_is_refused(self):
        stand_users = [{"login": "root", "role": "admin"}, {"login": "u1", "role": "operator"}]
        original = original_fixture()
        original["access"]["users"].append({"id": "op", "login": "op", "enabled": True, "roleIds": ["operator-role"]})
        with self.assertRaises(stand_fixture.Refusal):
            stand_fixture.build_fixture(original, backend_units(), me_body(), stand_users, [{"id": NEW_USER, "login": "root"}])

    def test_role_folder_and_object_access_cleared(self):
        """ПС-8 приёмки 3.2: права ролей на папки и объекты сброс стенда не пишет — в наборе их нет."""
        original = original_fixture()
        original["access"]["roles"] = [
            {"id": "r1", "folderAccess": {OLD_DOMAIN: {"cam": "FULL"}}, "objectAccess": {"x": {"cam": "MON"}, "macro:m": {"macro": "FULL"}}},
            {"id": "r2"},
        ]
        result = stand_fixture.build_fixture(original, backend_units(), me_body())

        self.assertEqual([{}, None], [r.get("folderAccess") for r in result["access"]["roles"]])
        self.assertEqual([{}, None], [r.get("objectAccess") for r in result["access"]["roles"]])

    def test_stand_users_without_me_are_refused(self):
        with self.assertRaises(stand_fixture.Refusal):
            stand_fixture.build_fixture(original_fixture(), backend_units(), me_body(), [{"login": "root2", "role": "admin"}])

    def test_stale_original_uids_in_kept_sections_are_reported(self):
        original = original_fixture()
        result = stand_fixture.build_fixture(original, backend_units(), me_body())
        result["journal"].append({"id": "old", "deviceId": OLD_DOMAIN})
        stale = stand_fixture.stale_references(original, result)
        self.assertEqual({"journal[].deviceId": 1}, dict(stale))

    def rules_fixture(self):
        original = original_fixture()
        original["units"] += [
            {"uid": OLD_SERVER, "kind": "server", "name": "Сервер — Офис", "parentId": None, "version": "1", "properties": {}},
            {"uid": OLD_ENTRY, "kind": "camera", "name": "Главный вход", "parentId": None, "version": "1", "properties": {}},
            {"uid": OLD_PARKING, "kind": "camera", "name": "Парковка", "parentId": None, "version": "1", "properties": {}},
        ]
        target = lambda *uids: {"include": [{"uid": u} for u in uids], "exclude": [], "gone": ["Купол 1"], "fromEvent": False}
        rule = {
            "id": RULE, "name": "Охрана", "serverId": OLD_SERVER,
            "triggers": [{"source": "unit", "kinds": ["camera"], "event": "motion", "target": {"include": [{"area": "domain", "uid": OLD_DOMAIN}], "exclude": [], "gone": [], "fromEvent": False}}],
            "steps": [{"type": "unitAction", "action": "record", "target": target(OLD_ENTRY, OLD_PARKING), "params": {"minutes": 5}},
                      {"control": "ask", "roleId": ROLE, "yes": []}],
        }
        original["rules"] = [rule]
        original["ruleVersions"] = [{"ruleId": RULE, "number": 1, "rule": copy.deepcopy(rule)}]
        original["ruleFires"] = [{"ruleId": RULE, "steps": [{"target": OLD_PARKING}]}]
        return original

    def rules_units(self):
        return backend_units() + [
            {"uid": NEW_CAMERA_3, "kind": "camera", "name": "Камера 3", "parentId": None, "domainId": NEW_DOMAIN, "version": "6.1", "properties": {}},
            {"uid": NEW_CAMERA_2, "kind": "camera", "name": "Камера 2", "parentId": None, "domainId": NEW_DOMAIN, "version": "6.1", "properties": {}},
        ]

    def test_rule_uids_follow_stand_units(self):
        # ПС-2 приёмки 3.3: правила набора ссылаются на объекты стенда — тем же видом и именем,
        # иначе — свободным объектом того же вида по порядку имён.
        result = stand_fixture.build_fixture(self.rules_fixture(), self.rules_units(), me_body())

        rule = result["rules"][0]
        self.assertEqual(NEW_SERVER, rule["serverId"])
        self.assertEqual(NEW_DOMAIN, rule["triggers"][0]["target"]["include"][0]["uid"])
        self.assertEqual([NEW_CAMERA, NEW_CAMERA_2], [i["uid"] for i in rule["steps"][0]["target"]["include"]])
        self.assertEqual(["Купол 1"], rule["steps"][0]["target"]["gone"])
        self.assertEqual(ROLE, rule["steps"][1]["roleId"])
        self.assertEqual(RULE, rule["id"])
        self.assertEqual(rule, result["ruleVersions"][0]["rule"])
        self.assertEqual(NEW_CAMERA_2, result["ruleFires"][0]["steps"][0]["target"])
        self.assertEqual({}, dict(stand_fixture.stale_references(self.rules_fixture(), result)))

    def test_rule_uid_without_stand_unit_of_its_kind_is_refused(self):
        units = [u for u in self.rules_units() if u["uid"] not in (NEW_CAMERA_2, NEW_CAMERA_3)]
        with self.assertRaisesRegex(stand_fixture.Refusal, "Парковка"):
            stand_fixture.build_fixture(self.rules_fixture(), units, me_body())

    def test_dangling_unit_reference_is_refused(self):
        units = backend_units()
        units[-1]["properties"]["archiveId"] = "missing-archive"
        with self.assertRaisesRegex(stand_fixture.Refusal, "missing-archive"):
            stand_fixture.build_fixture(original_fixture(), units, me_body())

    def test_wrong_consolem_commit_is_refused_before_reset(self):
        stderr = io.StringIO()
        with mock.patch.object(stand_fixture, "consolem_commit", return_value="0000000"), \
                mock.patch.object(stand_fixture, "read_backend") as read_backend, \
                redirect_stderr(stderr):
            code = stand_fixture.main(["--backend", "http://127.0.0.1:18081", "--out", ".run/unused"])
        self.assertEqual(2, code)
        self.assertIn(stand_fixture.pinned_commit(), stderr.getvalue())
        read_backend.assert_not_called()


class StandFixtureMainTests(unittest.TestCase):
    def test_main_builds_copy_follows_pages_and_prints_summary(self):
        original = original_fixture()
        units = backend_units()
        me = me_body()
        requests = []

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *_args):
                pass

            def send_json(self, body):
                raw = json.dumps(body).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(raw)))
                self.end_headers()
                self.wfile.write(raw)

            def do_POST(self):
                body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                requests.append((self.command, self.path, body))
                self.send_json({})

            def do_GET(self):
                requests.append((self.command, self.path, None))
                if self.path == "/me":
                    self.send_json(me)
                    return
                if self.path == "/access":
                    self.send_json({"roles": [
                        {
                            "id": "80000001-0000-4000-8000-000000000000",
                            "name": "Администратор",
                            "comment": "Встроенная роль",
                            "global": {"unr": True, "feat": [], "ur": "NO"},
                            "kindAccess": {"cam": "FORBID"},
                            "objectAccessCount": 0,
                        },
                    ]})
                    return
                if self.path.startswith("/access/users"):
                    self.send_json({"items": [
                        {"id": NEW_USER, "login": "root", "name": "root", "email": ""},
                        {"id": "root2-ngp-id", "login": "root2", "name": "root2", "email": ""},
                    ]})
                    return
                query = parse_qs(urlparse(self.path).query)
                if query.get("cursor") == ["next"]:
                    self.send_json({"items": units[2:]})
                else:
                    self.send_json({"items": units[:2], "nextCursor": "next"})

        server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            with tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                consolem = root / "consolem"
                (consolem / "api/fixtures").mkdir(parents=True)
                (consolem / "tests").mkdir()
                (consolem / "api/keep.txt").write_text("keep\n", encoding="utf-8")
                (consolem / "tests/api.html").write_text("tests\n", encoding="utf-8")
                (consolem / "api/fixtures/one-domain.json").write_text(json.dumps(original), encoding="utf-8")
                (consolem / "api/fixture.js").write_text(
                    "/* наборы */\nwindow.CONSOLEM_FIXTURES="
                    + json.dumps({"demo": {"marker": 1}, "one-domain": original}, ensure_ascii=False)
                    + ";\nwindow.CONSOLEM_FIXTURE=window.CONSOLEM_FIXTURES.demo;\n",
                    encoding="utf-8",
                )
                desired = root / "desired.json"
                desired.write_text(json.dumps({"users": [
                    {"login": "root", "role": "admin"}, {"login": "root2", "role": "admin"},
                ]}), encoding="utf-8")
                out = root / "out"
                stdout = io.StringIO()
                with mock.patch.object(stand_fixture, "CONSOLEM", consolem), \
                        mock.patch.object(stand_fixture, "consolem_commit", return_value="1234567"), \
                        mock.patch.object(stand_fixture, "pinned_commit", return_value="1234567"), \
                        redirect_stdout(stdout):
                    code = stand_fixture.main([
                        "--backend", f"http://127.0.0.1:{server.server_port}", "--out", str(out),
                        "--desired", str(desired),
                    ])

                self.assertEqual(0, code)
                self.assertEqual("tests\n", (out / "tests/api.html").read_text(encoding="utf-8"))
                self.assertEqual("keep\n", (out / "api/keep.txt").read_text(encoding="utf-8"))
                generated = json.loads((out / "api/fixtures/one-domain.json").read_text(encoding="utf-8"))
                self.assertEqual(units, generated["units"])
                self.assertEqual(["root", "root2", "admin"], [u["login"] for u in generated["access"]["users"]])
                self.assertEqual("root2-ngp-id", generated["access"]["users"][1]["id"])
                script = (out / "api/fixture.js").read_text(encoding="utf-8")
                self.assertIn('"demo":{"marker":1}', script)
                self.assertIn(NEW_CAMERA, script)
                self.assertNotIn(OLD_DOMAIN, script)
                self.assertIn("units: заменено 4", stdout.getvalue())
                self.assertIn("journal: оставлено 1", stdout.getvalue())
                self.assertIn("units[].version: 4", stdout.getvalue())
        finally:
            server.shutdown()
            thread.join()
            server.server_close()

        self.assertEqual(("POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False}), requests[0])
        self.assertIn(("GET", "/me", None), requests)
        self.assertTrue(any(path == "/units?limit=1000" for method, path, _ in requests if method == "GET"))
        self.assertTrue(any(parse_qs(urlparse(path).query).get("cursor") == ["next"] for method, path, _ in requests if method == "GET"))

    def test_builtin_admin_role_synced_from_backend(self):
        original = original_fixture()
        original["access"]["roles"] = [
            {
                "id": "80000001-0000-4000-8000-000000000000",
                "name": "Администратор",
                "comment": "Встроенная роль",
                "global": {"unr": True, "feat": ["EXPORT", "COMMENT"], "ur": "ALL"},
                "kindAccess": {"cam": "FULL"},
                "folderAccess": {"f": {"cam": "FULL"}},
                "objectAccess": {"o": {"cam": "FULL"}},
            },
            {
                "id": ROLE,
                "name": "Охрана",
                "global": {"unr": False, "feat": ["EXPORT"]},
                "kindAccess": {"cam": "MON"},
            },
        ]
        backend_admin = {
            "id": "80000001-0000-4000-8000-000000000000",
            "name": "Администратор",
            "comment": "Встроенная роль",
            "global": {"unr": True, "feat": [], "ur": "NO"},
            "kindAccess": {"cam": "FORBID"},
            "objectAccessCount": 0,
        }
        result = stand_fixture.build_fixture(original, backend_units(), me_body(), backend_admin=backend_admin)
        admin = result["access"]["roles"][0]
        self.assertEqual([], admin["global"]["feat"])
        self.assertEqual("NO", admin["global"]["ur"])
        self.assertEqual({"cam": "FORBID"}, admin["kindAccess"])
        self.assertEqual({}, admin["folderAccess"])
        self.assertEqual({}, admin["objectAccess"])
        self.assertNotIn("objectAccessCount", admin)
        # Другие роли не затронуты.
        self.assertEqual(["EXPORT"], result["access"]["roles"][1]["global"]["feat"])


if __name__ == "__main__":
    unittest.main()
