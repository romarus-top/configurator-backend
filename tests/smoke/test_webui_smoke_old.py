"""Разбор DOM старой консоли (webui_smoke_old.py, make smoke ARGS=--old) — до её удаления в день переключения."""
import unittest
from pathlib import Path

from webui_smoke_old import check_card_dom, check_dom


TESTDATA = Path(__file__).with_name("testdata") / "old"


def fixture(name):
    return (TESTDATA / name).read_text(encoding="utf-8")


class OldDomTest(unittest.TestCase):
    def test_parse_dom_finds_tree_node(self):
        self.assertEqual(check_dom(fixture("ready.html")), [])
        self.assertEqual(check_dom(fixture("no-tree-node.html")), ["В DOM нет узла #tree .n."])

    def test_rail_sections(self):
        self.assertEqual(
            check_dom(fixture("no-hardware-rail.html")),
            ["В .rail нет раздела «Оборудование»."],
        )

    def test_rail_needs_declared_sections(self):
        problems = check_dom(fixture("no-access-rail.html"))
        self.assertIn("В .rail нет раздела «Права».", problems)
        self.assertIn("В .rail нет раздела «Автоматизация».", problems)
        self.assertIn("В .rail нет раздела «Журнал».", problems)

    def test_bk_warn_fails(self):
        self.assertEqual(check_dom(fixture("bk-warn.html")), ["В DOM есть плашка .bk-warn."])


class OldCardTest(unittest.TestCase):
    def test_camera_card_and_streams(self):
        self.assertEqual(check_card_dom(fixture("card-camera.html"), "camera", "camera-2"), [])

    def test_empty_stream_list_fails(self):
        self.assertEqual(
            check_card_dom(fixture("card-empty-streams.html"), "camera", "camera-1"),
            ["У камеры пустой список потоков (.cv-sps .cv-sp)."],
        )
        self.assertEqual(check_card_dom(fixture("card-empty-streams.html"), "camera", "camera-1", False), [])

    def test_detector_window(self):
        self.assertEqual(check_card_dom(fixture("card-det.html"), "det", "det-1"), [])

    def test_codec(self):
        self.assertEqual(check_card_dom(fixture("card-stream-readonly-codec.html"), "stream", "stream-2"), [])
        self.assertEqual(
            check_card_dom(fixture("card-stream-editable-codec.html"), "stream", "stream-2"),
            ["Поле codec правится."],
        )

    def test_requires_selected_object(self):
        self.assertEqual(
            check_card_dom(fixture("card-camera.html"), "server", "server-1"),
            ["Карточка server не открылась: нет #main .cr-last[data-id] с uid объекта."],
        )


if __name__ == "__main__":
    unittest.main()
