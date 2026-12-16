import json
import os
import unittest
import unittest.mock
from pathlib import Path

import webui_smoke as smoke
from webui_smoke import CDPFrameParser, check_dom, console_errors


TESTDATA = Path(__file__).with_name("testdata")


def fixture(name):
    return (TESTDATA / name).read_text(encoding="utf-8")


class WebuiSmokeTest(unittest.TestCase):
    # Разметка React-консоли: testdata/*.html сняты с консоли пина 94a5291 и урезаны (2026-12-10).
    def test_parse_dom_finds_tree_node(self):
        self.assertEqual(check_dom(fixture("ready.html")), [])
        self.assertEqual(check_dom(fixture("no-tree-node.html")), ["В DOM нет узла #tree [role=treeitem]."])

    def test_rail_sections(self):
        self.assertEqual(
            check_dom(fixture("no-hardware-rail.html")),
            ["В .rail-tabs нет раздела «Оборудование»."],
        )

    def test_rail_needs_declared_sections(self):
        # С 3.2 бакенд объявляет getAccess («Права»), с 3.3 — операции правил («Автоматизация»),
        # с 4 — listJournal («Журнал»).
        self.assertEqual(
            check_dom(fixture("no-access-rail.html")),
            ["В .rail-tabs нет раздела «Права».", "В .rail-tabs нет раздела «Автоматизация».",
             "В .rail-tabs нет раздела «Журнал»."],
        )

    def test_bk_warn_fails(self):
        self.assertEqual(check_dom(fixture("bk-warn.html")), ["В DOM есть плашка .bk-warn."])

    def test_console_error_fails(self):
        events = json.loads(fixture("cdp-events.json"))
        self.assertEqual(
            console_errors(events),
            [
                "Failed to load resource: connection refused",
                "ReferenceError: broken is not defined",
                "Network request failed",
            ],
        )

    def network_events(self, method="POST", path="/units/x/discovery", status=404, network=True):
        url = "http://127.0.0.1:18080" + path
        log = {
            "method": "Log.entryAdded",
            "params": {
                "entry": {
                    "level": "error",
                    "text": "Failed to load resource: the server responded with a status of 404 ()",
                    "url": url,
                }
            },
        }
        if not network:
            return [log]
        return [
            {
                "method": "Network.requestWillBeSent",
                "params": {
                    "requestId": "request-1",
                    "request": {"method": method, "url": url},
                },
            },
            {
                "method": "Network.responseReceived",
                "params": {
                    "requestId": "request-1",
                    "response": {"status": status, "url": url},
                },
            },
            log,
        ]

    def test_console_discovery_post_404_is_allowed(self):
        errors, allowed = self.production("console_report", self.network_events())
        self.assertEqual(errors, [])
        self.assertEqual(
            allowed,
            [
                "INFO допуск: POST /units/x/discovery → 404 "
                "(запрос api/requests/2026-11-15-072855Z-ngp-discovery-without-can-request.md)"
            ],
        )

    def test_console_rule_post_422_is_allowed(self):
        # ПП-2 приёмки 3.3: мастер камеры создаёт правило записи с afterSec вне схемы record.
        errors, allowed = self.production("console_report", self.network_events("POST", "/rules", 422))
        self.assertEqual(errors, [])
        self.assertEqual(
            allowed,
            [
                "INFO допуск: POST /rules → 422 — правило записи по движению из мастера камеры "
                "(запрос api/requests/2026-12-08-191729Z-ngp-webui-rules-undeclared-request.md)"
            ],
        )

    def test_console_rule_put_422_is_error(self):
        errors, allowed = self.production("console_report", self.network_events("PUT", "/rules/x", 422))
        self.assertEqual(allowed, [])
        self.assertEqual(len(errors), 1)

    def test_console_discovery_allows_request_id_match(self):
        events = self.network_events()
        events[-1]["params"]["entry"].pop("url")
        events[-1]["params"]["entry"]["networkRequestId"] = "request-1"
        self.assertEqual(self.production("console_report", events), ([], [
            "INFO допуск: POST /units/x/discovery → 404 "
            "(запрос api/requests/2026-11-15-072855Z-ngp-discovery-without-can-request.md)"
        ]))

    def test_console_foreign_watch_put_404_is_allowed(self):
        errors, allowed = self.production(
            "console_report", self.network_events(method="PUT", path="/stream/abc123/watch")
        )
        self.assertEqual(errors, [])
        self.assertEqual(
            allowed,
            ["INFO допуск: PUT /stream/{clientId}/watch → 404 — поток на другом экземпляре "
             "(../consolem/api/BACKEND.md:288, ADR-019)"],
        )

    def test_console_proxy_prefix_is_stripped(self):
        # React-консоль ходит к API через прокси показа: /backend/stream/{id}/watch — тот же допуск.
        errors, allowed = self.production(
            "console_report", self.network_events(method="PUT", path="/backend/stream/abc123/watch")
        )
        self.assertEqual(errors, [])
        self.assertEqual(len(allowed), 1)

    def test_console_favicon_404_is_allowed(self):
        errors, allowed = self.production("console_report", self.network_events(method="GET", path="/favicon.ico"))
        self.assertEqual(errors, [])
        self.assertEqual(allowed, ["INFO допуск: GET /favicon.ico → 404 — запрос браузера, значка в сборке консоли нет"])

    def test_console_error_names_url(self):
        errors, _ = self.production("console_report", self.network_events(path="/units/missing"))
        self.assertTrue(errors[0].endswith(" — http://127.0.0.1:18080/units/missing"), errors)

    def test_console_watch_get_404_fails(self):
        errors, _ = self.production("console_report", self.network_events(method="GET", path="/stream/abc/watch"))
        self.assertEqual(len(errors), 1)

    def test_console_discovery_get_404_fails(self):
        errors, allowed = self.production("console_report", self.network_events(method="GET"))
        self.assertEqual(len(errors), 1)
        self.assertEqual(allowed, [])

    def test_console_other_path_404_fails(self):
        errors, allowed = self.production("console_report", self.network_events(path="/units/missing"))
        self.assertEqual(len(errors), 1)
        self.assertEqual(allowed, [])

    def test_console_error_without_network_event_fails(self):
        errors, allowed = self.production("console_report", self.network_events(network=False))
        self.assertEqual(len(errors), 1)
        self.assertEqual(allowed, [])

    def test_dialog_event_details(self):
        event = {
            "method": "Page.javascriptDialogOpening",
            "params": {"type": "confirm", "message": "Сохранить изменения?"},
        }
        self.assertEqual(
            self.production("dialog_details", event),
            {"type": "confirm", "text": "Сохранить изменения?"},
        )
        self.assertIsNone(self.production("dialog_details", {"method": "Page.enable"}))

    def test_cdp_dialog_is_accepted_while_call_waits(self):
        command_read, command_write = os.pipe()
        response_read, response_write = os.pipe()
        cdp = smoke.CDP(response_read, command_write)
        try:
            cdp.messages = [
                {
                    "method": "Page.javascriptDialogOpening",
                    "sessionId": "page",
                    "params": {"type": "confirm", "message": "Сохранить изменения?"},
                },
                {"id": 2, "result": {}},
                {"id": 1, "result": {"result": {"value": 42}}},
            ]
            result = cdp.call("Runtime.evaluate", session_id="ignored")
            commands = [json.loads(part) for part in os.read(command_read, 65536).split(b"\0") if part]
            self.assertEqual(result, {"result": {"value": 42}})
            self.assertEqual(
                getattr(cdp, "dialogs", None),
                [{"type": "confirm", "text": "Сохранить изменения?"}],
            )
            self.assertEqual(
                [command["method"] for command in commands],
                ["Runtime.evaluate", "Page.handleJavaScriptDialog"],
            )
            self.assertEqual(commands[1]["params"], {"accept": True})
            self.assertEqual(commands[1]["sessionId"], "page")
        finally:
            cdp.close()
            os.close(command_read)
            os.close(response_write)

    def test_cdp_frame_parser_split_and_coalesced(self):
        chunks = json.loads(fixture("cdp-frames.json"))
        parser = CDPFrameParser()
        messages = []
        for chunk in chunks:
            messages.extend(parser.feed(chunk.encode("utf-8")))
        self.assertEqual(
            messages,
            [
                {"id": 1, "result": {}},
                {"method": "Runtime.consoleAPICalled", "params": {"type": "log"}},
                {"id": 2, "result": {"targetId": "page"}},
            ],
        )

    def production(self, name, *args):
        function = getattr(smoke, name, None)
        self.assertIsNotNone(function, f"Нет проверки {name}")
        return function(*args)

    def test_select_cards_skips_camera_without_streams(self):
        units = {
            "camera": [{"uid": "camera-1"}, {"uid": "camera-2"}],
            "det": [{"uid": "det-1"}],
            "server": [{"uid": "server-1"}],
            "archive.local": [{"uid": "archive-1"}],
        }

        def list_units(query):
            if "parentId" in query:
                if query["parentId"] == "camera-2":
                    self.assertEqual(query["implements"], "vms.stream/1")
                    return [{"uid": "stream-2"}, {"uid": "stream-1"}]
                return []
            return units[query["kind"]]

        cards = self.production("select_cards", list_units)
        self.assertEqual(
            {kind: unit["uid"] for kind, unit in cards.items()},
            {
                "camera": "camera-2",
                "stream": "stream-2",
                "det": "det-1",
                "server": "server-1",
                "archive.local": "archive-1",
            },
        )

    def test_select_cards_requires_camera_with_streams(self):
        def list_units(query):
            if query.get("kind") == "camera":
                return [{"uid": "camera-1"}]
            return []

        with self.assertRaisesRegex(RuntimeError, "камеры с потоками"):
            self.production("select_cards", list_units)

    def test_card_dom_finds_open_card_and_streams(self):
        self.assertEqual(self.production("check_card_dom", fixture("card-camera.html"), "camera", "camera-2"), [])

    def test_card_dom_empty_stream_list_fails(self):
        self.assertEqual(
            self.production("check_card_dom", fixture("card-empty-streams.html"), "camera", "camera-1"),
            ["У камеры пустой список потоков (#main «Параметры потоков» .cv-col)."],
        )

    def test_card_dom_streams_not_required_off_video_tab(self):
        # Вкладка gen (сценарий К-9): списка потоков на ней нет, отказом это не считается.
        self.assertEqual(
            self.production("check_card_dom", fixture("card-empty-streams.html"), "camera", "camera-1", False), []
        )

    def test_card_dom_finds_detector_window(self):
        self.assertEqual(self.production("check_card_dom", fixture("card-det.html"), "det", "det-1"), [])
        self.assertEqual(
            self.production("check_card_dom", fixture("card-camera.html").replace("camera-2", "det-1"), "det", "det-1"),
            ["Карточка det открылась без #main .dw."],
        )

    def test_card_dom_codec(self):
        self.assertEqual(self.production("check_card_dom", fixture("card-codec-disabled.html"), "camera", "camera-2"), [])
        self.assertEqual(
            self.production("check_card_dom", fixture("card-codec-editable.html"), "camera", "camera-2"),
            ["Поле «Кодек» правится вне режима правки."],
        )

    def test_card_dom_requires_selected_object(self):
        expected = ["Карточка server не открылась: нет выбранного #tree [role=treeitem] с uid объекта и #main .cr-last."]
        self.assertEqual(self.production("check_card_dom", fixture("card-camera.html"), "server", "server-1"), expected)
        self.assertEqual(
            self.production("check_card_dom", fixture("card-not-selected.html"), "server", "camera-2"),
            [expected[0]],
        )


if __name__ == "__main__":
    unittest.main()


class LiveRenameTest(unittest.TestCase):
    """A4 (план 0.3): правка в поддельном NGP видна в дереве WebUI за 3 с без перезагрузки."""

    def run_rename(self, answers, clock_step=0.5):
        posted = []
        calls = []
        now = [0.0]

        def fake_evaluate(cdp, session_id, expression, timeout=5):
            calls.append(expression)
            if "__smokeLive=" in expression:
                return None
            if "body.textContent" in expression:
                return {"tree": False, "page": False}
            return answers.pop(0) if answers else {"shown": False, "live": True}

        def fake_post(url, body):
            posted.append((url, body))

        def fake_sleep(seconds):
            now[0] += clock_step

        with unittest.mock.patch.object(smoke, "evaluate", fake_evaluate), \
                unittest.mock.patch.object(smoke, "post_json", fake_post), \
                unittest.mock.patch.object(smoke.time, "monotonic", lambda: now[0]), \
                unittest.mock.patch.object(smoke.time, "sleep", fake_sleep):
            problems, elapsed = smoke.live_rename(None, "s", "http://ngp", "cam-1", "Новое имя")
        return problems, elapsed, posted, calls

    def test_name_shown_in_time(self):
        problems, elapsed, posted, calls = self.run_rename(
            [{"shown": False, "live": True}, {"shown": True, "live": True}]
        )
        self.assertEqual([], problems)
        self.assertEqual(
            [("http://ngp/control/edit", {"op": "rename", "uid": "cam-1", "name": "Новое имя"})],
            posted,
        )
        self.assertIn('"Новое имя"', calls[-1])
        self.assertLessEqual(elapsed, 3)

    def test_name_not_shown_fails(self):
        problems, _, _, _ = self.run_rename([])
        self.assertEqual(["За 3 с новое имя «Новое имя» не появилось в дереве WebUI. Не появилось и за 13 с."], problems)

    def test_page_reload_fails(self):
        problems, _, _, _ = self.run_rename([{"shown": True, "live": False}])
        self.assertEqual(["WebUI перезагрузил страницу, а не применил событие потока."], problems)


class StreamSettledTest(unittest.TestCase):
    def request(self, path):
        return {"method": "Network.requestWillBeSent",
                "params": {"request": {"method": "GET", "url": "http://127.0.0.1:18080" + path}}}

    def test_waits_for_quiet_after_last_stream_request(self):
        now = [0.0]
        cdp = unittest.mock.Mock()
        cdp.events = []
        batches = [[self.request("/stream")], [self.request("/units")], [], [], [], [], [], []]

        def drain():
            cdp.events.extend(batches.pop(0) if batches else [])

        cdp.drain = drain

        def sleep(seconds):
            now[0] += seconds

        with unittest.mock.patch.object(smoke.time, "monotonic", lambda: now[0]), \
                unittest.mock.patch.object(smoke.time, "sleep", sleep):
            self.assertTrue(smoke.wait_stream_settled(cdp, quiet=1.0, timeout=10))
        self.assertGreaterEqual(now[0], 1.0)

    def test_gives_up_when_stream_keeps_reopening(self):
        now = [0.0]
        cdp = unittest.mock.Mock()
        cdp.events = []
        cdp.drain = lambda: cdp.events.append(self.request("/stream/x/watch"))
        with unittest.mock.patch.object(smoke.time, "monotonic", lambda: now[0]), \
                unittest.mock.patch.object(smoke.time, "sleep", lambda s: now.__setitem__(0, now[0] + s)):
            self.assertFalse(smoke.wait_stream_settled(cdp, quiet=1.0, timeout=3))


class StandTargetsTest(unittest.TestCase):
    """П0-2 (0.11.2): выбор папки и камер с бакенда и SKIP при недоступном /control."""

    def test_select_targets_keeps_fake_defaults(self):
        units = {
            "folder": [{"uid": smoke.MOVE_FOLDER_UID, "parentId": "dom"}],
            "camera": [{"uid": uid} for uid in smoke.EXPORT_CAMERAS],
        }
        got = smoke.select_targets(lambda q: units[q["kind"]], {"camera": {"uid": "other"}})
        self.assertEqual(got["move_folder"], smoke.MOVE_FOLDER_UID)
        self.assertEqual(got["export_cameras"], smoke.EXPORT_CAMERAS)

    def test_select_targets_picks_from_stand(self):
        units = {
            "folder": [
                {"uid": "f-1", "parentId": "dom"},
                {"uid": "f-2", "parentId": "dom"},
            ],
            "camera": [
                {"uid": "cam-a"},
                {"uid": "cam-b"},
                {"uid": "cam-c"},
            ],
        }
        got = smoke.select_targets(lambda q: units[q["kind"]], {"camera": {"uid": "cam-b"}})
        self.assertEqual(got["move_folder"], "f-1")
        self.assertEqual(got["export_cameras"], ("cam-b", "cam-a"))

    def test_select_targets_prefers_cameras_with_archive(self):
        units = {
            "folder": [{"uid": "f-1", "parentId": "dom"}],
            "camera": [
                {"uid": "cam-no-arch", "properties": {"archiveId": None}},
                {"uid": "cam-rec-1", "properties": {"archiveId": "arc-1"}},
                {"uid": "cam-rec-2", "properties": {"archiveId": "arc-1"}},
            ],
        }
        got = smoke.select_targets(lambda q: units[q["kind"]], {"camera": {"uid": "cam-no-arch"}})
        self.assertEqual(got["export_cameras"], ("cam-rec-1", "cam-rec-2"))

    def test_discovery_409_is_allowed_console_entry(self):
        url = "http://127.0.0.1:8000/backend/units/dom-1/discovery"
        events = [
            {"method": "Network.requestWillBeSent", "params": {"requestId": "1", "request": {"method": "POST", "url": url}}},
            {"method": "Network.responseReceived", "params": {"requestId": "1", "response": {"status": 409, "url": url}}},
            {"method": "Log.entryAdded", "params": {"entry": {"level": "error", "text": "Failed to load resource: 409", "url": url}}},
        ]
        errors, allowed = smoke.console_report(events)
        self.assertEqual(errors, [])
        self.assertEqual(len(allowed), 1)
        self.assertIn("П-С-83", allowed[0])

    def test_select_targets_skips_nested_only_folders(self):
        units = {
            "folder": [
                {"uid": "f-parent", "parentId": "dom"},
                {"uid": "f-child", "parentId": "f-parent"},
            ],
            "camera": [{"uid": "cam-1"}],
        }
        got = smoke.select_targets(lambda q: units[q["kind"]], {"camera": {"uid": "cam-1"}})
        self.assertIsNone(got["move_folder"])
        self.assertEqual(got["export_cameras"], ("cam-1",))

    def test_control_available_handles_empty_and_unreachable(self):
        self.assertFalse(smoke.control_available(""))
        self.assertFalse(smoke.control_available("http://127.0.0.1:1", timeout=0.2))

    def test_live_step_skips_when_control_unavailable(self):
        cards = {
            "camera": {"uid": "cam-1"},
            "det": {"uid": "det-1"},
            "server": {"uid": "srv-1"},
            "archive.local": {"uid": "arc-1"},
        }
        with unittest.mock.patch.object(smoke, "control_available", return_value=False), \
                unittest.mock.patch.object(smoke, "live_rename") as rename_mock:
            step_list = smoke.steps(None, "s", cards, "http://127.0.0.1:1")
            live_step = step_list[3]
            self.assertEqual(live_step(), [])
            rename_mock.assert_not_called()

    def test_check_folder_move_skips_without_folder(self):
        self.assertEqual(smoke.check_folder_move(None, "s", folder_uid=None), [])


class RecordingDaysDeclaredTest(unittest.TestCase):
    # ПП-2 пина 0df3d9d: консоль снимает getUnitRecordingDays вместе с неполной группой архива
    # (../consolem/webui/src/core/kinds/declared.ts:12, :35, :44-46), и календарь выгрузки дней не спрашивает.
    def test_whole_archive_group(self):
        self.assertTrue(smoke.recording_days_declared(
            ["getUnitTimeline", "getUnitPlayback", "getUnitRecordingDays"]))

    def test_group_without_playback(self):
        self.assertFalse(smoke.recording_days_declared(["getUnitTimeline", "getUnitRecordingDays"]))

    def test_no_recording_days(self):
        self.assertFalse(smoke.recording_days_declared(["getUnitTimeline", "getUnitPlayback"]))
