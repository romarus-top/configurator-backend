"""Гоняет отдельные тесты страницы consolem против запущенного стенда и печатает отказы и медленные запросы.

Стенд — `WEBUI=0 setsid scripts/run2.sh &` (чередователь на 127.0.0.1:18080). Страница — та же копия с
обёрткой З-3, что у `make accept` (`.run/api-stream-guard.html`, её пишет tests/acceptance/run.py при
первом прогоне). Аргументы — имена тестов или файлы без `.js` (`api-devices`): фильтр `only`
харнеса, ../consolem/tests/harness.js:293. Медленный запрос — дольше 1,5 с по журналу чередователя:
предел ответа чередователя 4 с, сверх него — 502 (docs/dev-notes/зависание-приёмки.md, случай 3).

    python3 docs/dev-notes/работа/accept_only.py "Потоки: добавить, изменить, удалить; основной — это res и fps камеры; запись ссылается на код потока"
"""
import json
import os
import sys
import time
import urllib.parse

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))))
CONSOLEM = os.path.join(os.path.dirname(ROOT), "consolem")
ALT = os.path.join(ROOT, ".run", "alternator.jsonl")
PAGE = os.path.join(ROOT, ".run", "api-stream-guard.html") + "?fixture=one-domain&clock=real&only="
STAND = "http://127.0.0.1:18080"

sys.path.insert(0, os.path.join(CONSOLEM, "tools"))
os.chdir(CONSOLEM)
import check_stand  # noqa: E402


def lines():
    with open(ALT, encoding="utf-8") as f:
        return f.readlines()


def main():
    if not os.path.exists(PAGE.split("?")[0]):
        sys.exit("нет .run/api-stream-guard.html: один раз прогоните make accept")
    report = check_stand.receiver()
    try:
        for only in sys.argv[1:]:
            start = len(lines())
            began = time.time()
            _, text = check_stand.run_page(PAGE + urllib.parse.quote(only), STAND, report)
            slow = []
            for raw in lines()[start:]:
                row = json.loads(raw)
                if (row.get("headerMs") or 0) > 1500 or row.get("status") == 502:
                    slow.append(f"{row['method']} {row['path']} {row['status']} {row['headerMs']} мс")
            print(f"== {only} ({time.time() - began:.1f} с)")
            for line in text.splitlines():
                if line.startswith(("PASS", "FAIL", "SKIP")) and "Тестовый стенд" not in line and "Файлы тестов" not in line:
                    print(line)
            if slow:
                print("медленные запросы:", "; ".join(slow))
    finally:
        report[0].shutdown()


if __name__ == "__main__":
    main()
