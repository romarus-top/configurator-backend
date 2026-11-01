#!/usr/bin/env python3
"""Перегенерирует SVG-схемы из исходников рядом с собой.

Источники истины (этот каталог):
- *.d2 — потоковые схемы (рендерятся D2, https://d2lang.com);
- *.mmd — диаграммы состояний и последовательности (рендерятся mermaid-cli).

Готовые SVG скрипт кладёт в каталог на уровень выше (diagrams/).
Документ ссылается на готовые SVG. Скрипт перегенерирует все схемы
или только указанные по номерам. Использование: regen.py [номер схемы ...]
"""
import re
import subprocess
import sys
import tempfile
from pathlib import Path

src = Path(__file__).resolve().parent
diagrams = src.parent
doc = diagrams.parent / "07-интеграция-бакенда-конфигуратора-в-ngp-v2.md"

names = re.findall(r"!\[[^\]]*\]\(diagrams/([0-9]+-[^)]+?)\.svg\)",
                   doc.read_text(encoding="utf-8"))
if not names:
    sys.exit(f"Не нашёл ни одной ссылки на схему в {doc.name}")

# Chrome не запускается в песочнице на этой машине, поэтому отключаем её.
puppeteer_config = tempfile.NamedTemporaryFile("w", suffix=".json", delete=False)
puppeteer_config.write(
    '{"args":["--no-sandbox","--disable-setuid-sandbox","--disable-dev-shm-usage"]}'
)
puppeteer_config.close()

failed = False


def fix_mermaid_svg(path):
    """Заменяет width="100%" на явные пиксели из viewBox.

    Иначе Битбакет растягивает SVG на всю ширину страницы.
    """
    text = path.read_text(encoding="utf-8")
    m = re.search(r'<svg[^>]*viewBox="[-\d.]+ [-\d.]+ ([\d.]+) ([\d.]+)"', text)
    if m and 'width="100%"' in text:
        w, h = m.group(1), m.group(2)
        text = text.replace('width="100%"', f'width="{w}" height="{h}"', 1)
        text = re.sub(r'style="max-width: [\d.]+px;', 'style="', text, count=1)
        path.write_text(text, encoding="utf-8")


for name in names:
    number = name.split("-", 1)[0]
    if sys.argv[1:] and number not in sys.argv[1:]:
        continue
    out = diagrams / f"{name}.svg"
    src_d2 = src / f"{name}.d2"
    src_mmd = src / f"{name}.mmd"
    if src_d2.exists():
        cmd = ["d2", str(src_d2), str(out)]
        input_text = None
    elif src_mmd.exists():
        cmd = ["npx", "-y", "@mermaid-js/mermaid-cli", "-i", str(src_mmd),
               "-o", str(out), "-p", puppeteer_config.name, "--quiet"]
        input_text = None
    else:
        failed = True
        print(f"ОШИБКА: нет исходника {name}.d2 или {name}.mmd рядом с regen.py",
              file=sys.stderr)
        continue
    result = subprocess.run(cmd, capture_output=True, text=True)
    if result.returncode == 0:
        if src_mmd.exists():
            fix_mermaid_svg(out)
        print(f"перегенерирован {out.relative_to(diagrams.parent)}")
    else:
        failed = True
        print(f"ОШИБКА {out.name}:\n{result.stderr}", file=sys.stderr)

sys.exit(1 if failed else 0)
