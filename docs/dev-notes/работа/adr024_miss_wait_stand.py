#!/usr/bin/env python3
"""Волна В5 части С-ADR-024: ожидание индекса при промахе на настоящем NGP.

ЗАПИСЬ на стенд: папки «В5 …» в домене создаются и удаляются.
Запуск — только при поднятых A и B на стенде:
    STAND_CMD="python3 docs/dev-notes/работа/adr024_miss_wait_stand.py" scripts/accept-stand.sh

Круг: A создаёт папку, B сразу удаляет её (DELETE ждёт объект в индексе B, ADR-024); затем A создаёт
вторую папку и сам сразу удаляет её — удаление без ожидания для сравнения. Переименование папки
стенд не даёт (422 NOT_SUPPORTED /name), поэтому круг на удалении.
Ожидание B видно в журнале бакенда строкой «промах индекса на пути записи: ждали события».
"""
import json
import statistics
import sys
import time
import urllib.error
import urllib.request

A, B = "http://127.0.0.1:18081", "http://127.0.0.1:18082"
ROUNDS = int(sys.argv[1]) if len(sys.argv) > 1 else 10


def call(base, method, path, body=None, version=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(base + path, data=data, method=method)
    if body is not None:
        req.add_header("Content-Type", "application/merge-patch+json" if method == "PATCH" else "application/json")
    if version:
        req.add_header("If-Match", f'"{version}"')
    start = time.monotonic()
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:
            raw = resp.read()
            code = resp.status
    except urllib.error.HTTPError as err:
        raw, code = err.read(), err.code
    elapsed = (time.monotonic() - start) * 1000
    return code, (json.loads(raw) if raw else None), elapsed


def main():
    code, page, _ = call(A, "GET", "/units?kind=domain&limit=10")
    if code != 200 or not page["items"]:
        sys.exit(f"домен не прочитан: {code} {page}")
    domain = page["items"][0]["uid"]
    on_b, on_a, failures = [], [], []
    def folder(name):
        code, created, _ = call(A, "POST", "/units", {"items": [{"kind": "folder", "name": name, "domainId": domain, "properties": {}}]})
        if code != 200 or created.get("failed"):
            sys.exit(f"папка на A: {code} {created}")
        return created["done"][0]["units"][0]

    for i in range(ROUNDS):
        mark = f"В5 {time.strftime('%H%M%S')} {i}"
        for base, times, label in ((B, on_b, "B"), (A, on_a, "A")):
            made = folder(f"{mark} {label}")
            code, body, ms = call(base, "DELETE", f"/units/{made['uid']}", version=made["version"])
            times.append(ms)
            if code != 204:
                failures.append(f"круг {i}: DELETE на {label} {code} {body}")
                current = call(A, "GET", f"/units/{made['uid']}")
                if current[0] == 200:
                    call(A, "DELETE", f"/units/{made['uid']}", version=current[1]["version"])
            time.sleep(3)  # окно В-Г1 (2 с) закрыто: следующая запись начинается без недавней
    for label, values in (("DELETE на B сразу после создания на A", on_b), ("DELETE на A сразу после создания на A", on_a)):
        values = sorted(values)
        print(f"{label}: n={len(values)} мин={values[0]:.0f} мс медиана={statistics.median(values):.0f} мс "
              f"макс={values[-1]:.0f} мс")
    print("по кругам, мс (B / A):", ", ".join(f"{b:.0f}/{a:.0f}" for b, a in zip(on_b, on_a)))
    for line in failures:
        print("ОТКАЗ", line)
    sys.exit(1 if failures else 0)


if __name__ == "__main__":
    main()
