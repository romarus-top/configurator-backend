import json
import os
import unittest
from pathlib import Path

import webui_smoke as smoke
from webui_smoke import CDPFrameParser, check_dom, console_errors


TESTDATA = Path(__file__).with_name("testdata")


def fixture(name):
    return (TESTDATA / name).read_text(encoding="utf-8")


class WebuiSmokeTest(unittest.TestCase):
    def test_parse_dom_finds_tree_node(self):
        self.assertEqual(check_dom(fixture("ready.html")), [])
        self.assertEqual(
            check_dom(fixture("no-tree-node.html")),
            ["В DOM нет узла #tree .n."],
        )

    def test_rail_sections(self):
        self.assertEqual(
            check_dom(fixture("forbidden-rail.html")),
            [
                "В .rail нет раздела «Оборудование».",
                "В .rail есть скрытые разделы: Автоматизация, Права, Журнал.",
            ],
        )

    def test_bk_warn_fails(self):
        self.assertEqual(
            check_dom(fixture("bk-warn.html")),
            ["В DOM есть плашка .bk-warn."],
        )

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

    def network_events(self, method="POST", path="/domains/x/discovery", status=404, network=True):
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
                "INFO допуск: POST /domains/x/discovery → 404 "
                "(запрос api/requests/2026-11-15-072855Z-ngp-discovery-without-can-request.md)"
            ],
        )

    def test_console_discovery_allows_request_id_match(self):
        events = self.network_events()
        events[-1]["params"]["entry"].pop("url")
        events[-1]["params"]["entry"]["networkRequestId"] = "request-1"
        self.assertEqual(self.production("console_report", events), ([], [
            "INFO допуск: POST /domains/x/discovery → 404 "
            "(запрос api/requests/2026-11-15-072855Z-ngp-discovery-without-can-request.md)"
        ]))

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
        self.assertEqual(
            self.production("check_card_dom", fixture("card-camera.html"), "camera", "camera-2"),
            [],
        )

    def test_card_dom_empty_stream_list_fails(self):
        self.assertEqual(
            self.production("check_card_dom", fixture("card-empty-streams.html"), "camera", "camera-1"),
            ["У камеры пустой список потоков (.cv-sps .cv-sp)."],
        )

    def test_card_dom_streams_not_required_off_video_tab(self):
        # Вкладка gen (сценарий К-9): списка потоков на ней нет, отказом это не считается.
        self.assertEqual(
            self.production("check_card_dom", fixture("card-empty-streams.html"), "camera", "camera-1", False),
            [],
        )

    def test_card_dom_finds_detector_window(self):
        self.assertEqual(
            self.production("check_card_dom", fixture("card-det.html"), "det", "det-1"),
            [],
        )

    def test_card_dom_readonly_codec_passes(self):
        self.assertEqual(
            self.production("check_card_dom", fixture("card-stream-readonly-codec.html"), "stream", "stream-2"),
            [],
        )

    def test_card_dom_editable_codec_fails(self):
        self.assertEqual(
            self.production("check_card_dom", fixture("card-stream-editable-codec.html"), "stream", "stream-2"),
            ["Поле codec правится."],
        )

    def test_card_dom_requires_selected_object(self):
        self.assertEqual(
            self.production("check_card_dom", fixture("card-camera.html"), "server", "server-1"),
            ["Карточка server не открылась: нет #main .cr-last[data-id] с uid объекта."],
        )


if __name__ == "__main__":
    unittest.main()
