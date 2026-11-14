"""Точные имена обязательных тестов 0.1 из ../consolem/tests (только чтение), вывод в stdout.
Строки — из docs/dev-notes/контракт-0.1-дерево.md, раздел 1.2.
Запуск: python3 docs/dev-notes/работа/plan_p01_test_names.py
"""
import pathlib, re
C = pathlib.Path(__file__).resolve().parents[4] / "consolem" / "tests"
rows = [
    (2, "api-read.js", 50), (3, "api-read.js", 74), (4, "api-read.js", 176), (5, "api-read.js", 183),
    (6, "api-access.js", 158), (7, "api-pages.js", 66), (8, "api-pages.js", 100), (9, "api-pages.js", 117),
    (10, "api-pages.js", 140), (11, "api-pages.js", 157), (12, "api-pages.js", 173), (13, "api-pages.js", 180),
    (14, "api-pages.js", 198), (15, "api-pages.js", 221), (16, "api-pages.js", 245), (17, "api-pages.js", 289),
    (18, "api-units.js", 229), (19, "api-units.js", 946),
]
for n, f, line in rows:
    text = (C / f).read_text().splitlines()[line - 1]
    m = re.search(r'test\("((?:[^"\\]|\\.)*)"', text)
    print(f"{n:>2} tests/{f}:{line}: {m.group(1) if m else 'НЕ НАЙДЕНО: ' + text.strip()[:80]}")
