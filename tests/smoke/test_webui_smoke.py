import json
import unittest
from pathlib import Path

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


if __name__ == "__main__":
    unittest.main()
