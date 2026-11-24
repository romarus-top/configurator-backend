#!/usr/bin/env python3
"""Разбор отчёта приёмки на стенде для П0 приёмки этапа С (прототипы 0.0–1.3).

Оценивает отчёт по прототипам 0.0–1.3 тем же run.evaluate, что run.py --target stand,
и печатает уникальные ошибки: с какого прототипа строка обязательна и причину из отчёта.
Дополнительно сравнивает FAIL стенда с отчётом поддельного NGP (если дан).

Запуск из корня configurator-backend:
  python3 docs/dev-notes/работа/stand_c_read_triage.py <отчёт стенда> <summary.json> [<отчёт поддельного NGP>]
"""
import copy
import json
import re
import sys
from pathlib import Path

sys.path.insert(0, "tests/acceptance")
import run  # noqa: E402

PROTOS = ["0.0", "0.1a", "0.1b", "0.2", "0.3", "1.1", "1.2", "1.3"]


def declared():
    src = Path("internal/caps/caps.go").read_text(encoding="utf-8")
    block = re.search(r"var Declared = \[\]string\{(.*?)\n\}", src, re.S).group(1)
    return {"operations": re.findall(r'"([A-Za-z]+)"', block), "features": []}


def reasons(text):
    out = {}
    for line in text.splitlines():
        m = re.match(r"^FAIL\s+(?:\[[^\]]+\]\s+)?(.*)$", line)
        if m:
            out[m.group(1)] = m.group(1)
    return out


def main():
    report_text = Path(sys.argv[1]).read_text(encoding="utf-8")
    report = run.parse_report(report_text)
    summary = json.loads(Path(sys.argv[2]).read_text(encoding="utf-8"))
    fake = run.parse_report(Path(sys.argv[3]).read_text(encoding="utf-8")) if len(sys.argv) > 3 else None
    manifest_path = run.ACCEPTANCE_DIR / "manifest.yaml"
    manifest = run._load_manifest(manifest_path)
    fail_lines = reasons(report_text)
    first_seen = {}
    for proto in PROTOS:
        item = manifest["prototypes"][run._prototype_index(manifest, proto)]
        baseline = run.parse_report(run._baseline_path(manifest, item, manifest_path).read_text(encoding="utf-8"))
        passed_before = []
        for before in run._accepted_before(manifest, proto):
            path = run.ACCEPTANCE_DIR / f"passed-{before['id']}.txt"
            passed_before.extend(x for x in path.read_text(encoding="utf-8").splitlines() if x)
        evaluation = copy.deepcopy(manifest)
        current = evaluation["prototypes"][run._prototype_index(evaluation, proto)]
        errors = run.missing_capabilities(current.get("capabilities"), declared())
        current["capabilities"] = declared()
        errors += run.evaluate(evaluation, proto, report, baseline, passed_before, summary, target="stand")
        print(f"== {proto}: ошибок {len(errors)}")
        for e in errors:
            m = re.match(r"обязательный или принятый раньше тест '(.*)': FAIL", e)
            key = m.group(1) if m else e[:160]
            first_seen.setdefault(key, proto)
    print()
    print(f"== уникальных ошибок 0.0–1.3: {len(first_seen)}")
    for key, proto in first_seen.items():
        detail = next((v for k, v in fail_lines.items() if k.startswith(key)), "")
        detail = detail[len(key):].strip(" —")[:300] if detail else ""
        fake_status = ""
        if fake is not None and not key.startswith(("хуже эталона", "чередователь")):
            fake_status = f" [поддельный NGP: {run.status_of(fake, key)}]"
        print(f"- с {proto}: {key}{fake_status}")
        if detail:
            print(f"    причина: {detail}")
    stand_fail = {k for k, v in report.items() if v == "FAIL"}
    print()
    print(f"== FAIL в отчёте стенда всего: {len(stand_fail)}")
    if fake is not None:
        fake_fail = {k for k, v in fake.items() if v == "FAIL"}
        print(f"== FAIL на поддельном NGP: {len(fake_fail)}; только на стенде: {len(stand_fail - fake_fail)}; "
              f"только на поддельном: {len(fake_fail - stand_fail)}")


if __name__ == "__main__":
    main()
