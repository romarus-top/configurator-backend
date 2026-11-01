#!/usr/bin/env python3
"""Перегенерирует SVG-схемы из Mermaid-исходников, встроенных в документ.

Источник истины — свёрнутые блоки ```mermaid в 07-интеграция-бакенда-конфигуратора-в-ngp-v2.md.
Использование: regen.py [номер схемы ...] — без аргументов перегенерирует все схемы.
"""
import re
import subprocess
import sys
import tempfile
from pathlib import Path

notes = Path(__file__).resolve().parent.parent
doc = notes / "07-интеграция-бакенда-конфигуратора-в-ngp-v2.md"

pattern = re.compile(
    r"!\[[^\]]*\]\(diagrams/([0-9]+-[^)]+?)\.(svg|png)\)\s*"
    r"<details>\s*<summary>[^<]*</summary>\s*```mermaid\n(.*?)```",
    re.DOTALL,
)

pairs = pattern.findall(doc.read_text(encoding="utf-8"))
if not pairs:
    sys.exit(f"Не нашёл ни одного mermaid-блока в {doc.name}")

# Chrome не запускается в песочнице на этой машине, поэтому отключаем её.
puppeteer_config = tempfile.NamedTemporaryFile("w", suffix=".json", delete=False)
puppeteer_config.write(
    '{"args":["--no-sandbox","--disable-setuid-sandbox","--disable-dev-shm-usage"]}'
)
puppeteer_config.close()

failed = False
for name, ext, src in pairs:
    number = name.split("-", 1)[0]
    if sys.argv[1:] and number not in sys.argv[1:]:
        continue
    out = notes / "diagrams" / f"{name}.{ext}"
    cmd = ["npx", "-y", "@mermaid-js/mermaid-cli", "-i", "-", "-o", str(out),
           "-p", puppeteer_config.name, "--quiet"]
    if ext == "png":
        cmd += ["-s", "2"]
    result = subprocess.run(
        cmd,
        input=src, text=True, capture_output=True,
    )
    if result.returncode == 0:
        print(f"перегенерирован {out.relative_to(notes.parent)}")
    else:
        failed = True
        print(f"ОШИБКА {out.name}:\n{result.stderr}", file=sys.stderr)
sys.exit(1 if failed else 0)
