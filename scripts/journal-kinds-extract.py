#!/usr/bin/env python3
"""Собирает дополнение каталога журнала по В-169 из закреплённого набора."""

import argparse
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
CATALOG = ROOT / "internal/kinds/data/kinds.json"
FIXTURE = ROOT / "tests/fakengp/data/one-domain.json"
OUTPUT = ROOT / "internal/journal/data/fixture-kinds.json"


def descriptors(kinds):
    for kind in kinds:
        yield from kind.get("events", [])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="сверить файл без записи")
    args = parser.parse_args()

    catalog_codes = {
        event["id"]
        for event in descriptors(json.loads(CATALOG.read_bytes())["items"])
    }
    fixture_events = {}
    for event in descriptors(json.loads(FIXTURE.read_bytes())["kinds"]):
        # У нескольких видов бывает общий код. Сохраняем первую подпись, как consolem.
        fixture_events.setdefault(event["id"], event)
    missing = [
        {"id": code, "label": fixture_events[code]["label"]}
        for code in sorted(fixture_events.keys() - catalog_codes)
    ]
    for event in missing:
        if not event["label"]["text"]:
            parser.error(f"у кода {event['id']} в наборе нет подписи")
    content = (json.dumps(missing, ensure_ascii=False, indent=2) + "\n").encode("utf-8")
    print(f"Каталог бакенда — {len(catalog_codes)} кодов, FX.kinds — "
          f"{len(fixture_events)}, недостаёт — {len(missing)}.", flush=True)
    path = OUTPUT.relative_to(ROOT)
    if OUTPUT.is_file() and OUTPUT.read_bytes() == content:
        print(f"{path} совпадает с результатом генерации.")
        return 0
    if args.check:
        parser.exit(1, f"{path} отличается от результата генерации.\n")
    OUTPUT.write_bytes(content)
    print(f"Построен {path}.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
