#!/usr/bin/env python3
"""Оценка одного отчёта приёмки по всем прототипам манифеста (смена пина, ADR-001).

Бакенд объявляет одни и те же операции при любом PROTOTYPE, поэтому страница тестов даёт один
отчёт; прототипы различаются только оценкой (required, known_fail, baseline, passed-*.txt).
Скрипт берёт отчёт `scripts/accept.sh` (PROTOTYPE=1.3) и сводку чередователя этого прогона и
вызывает tests/acceptance/run.py:evaluate для каждого прототипа, как его вызвал бы run.py.

Запуск из корня configurator-backend:
  python3 docs/dev-notes/работа/accept_eval_all.py <отчёт> [<summary.json>] [--scenarios pass|fail]
"""
import copy
import json
import re
import sys
from pathlib import Path

sys.path.insert(0, "tests/acceptance")
import run  # noqa: E402


def declared():
    """capabilities бакенда: операции Declared и необязательные возможности Features (internal/caps/caps.go)."""
    src = Path("internal/caps/caps.go").read_text(encoding="utf-8")
    operations = re.search(r"var Declared = \[\]string\{(.*?)\n\}", src, re.S).group(1)
    features = re.search(r"var Features = \[\]string\{(.*?)\}", src, re.S).group(1)
    return {"operations": re.findall(r'"([A-Za-z]+)"', operations),
            "features": re.findall(r'"([A-Za-z]+)"', features)}


def main():
    args = [a for a in sys.argv[1:] if not a.startswith("--")]
    scenarios = None
    if "--scenarios" in sys.argv:
        scenarios = sys.argv[sys.argv.index("--scenarios") + 1]
        args = [a for a in args if a != scenarios]
    report = run.parse_report(Path(args[0]).read_text(encoding="utf-8"))
    summary = json.loads(Path(args[1]).read_text(encoding="utf-8")) if len(args) > 1 else None
    manifest_path = run.ACCEPTANCE_DIR / "manifest.yaml"
    manifest = run._load_manifest(manifest_path)
    failed = 0
    for item in manifest["prototypes"]:
        proto = str(item["id"])
        baseline = run.parse_report(run._baseline_path(manifest, item, manifest_path).read_text(encoding="utf-8"))
        passed_before = []
        for before in run._accepted_before(manifest, proto):
            path = run.ACCEPTANCE_DIR / f"passed-{before['id']}.txt"
            passed_before.extend(x for x in path.read_text(encoding="utf-8").splitlines() if x)
        # Как run.py:main — пропавшие возможности, затем оценка с capabilities стенда
        caps = declared()
        evaluation = copy.deepcopy(manifest)
        current = evaluation["prototypes"][run._prototype_index(evaluation, proto)]
        errors = run.missing_capabilities(current.get("capabilities"), caps)
        current["capabilities"] = caps
        errors += run.evaluate(evaluation, proto, report, baseline, passed_before, summary)
        if scenarios is not None:
            errors.extend(run.scenario_errors(manifest, proto, scenarios))
        print(f"== {proto}: {'принят' if not errors else f'ошибок {len(errors)}'}")
        for e in errors:
            print(f"   - {e}")
        failed += bool(errors)
    print(f"== прототипов с ошибками: {failed} из {len(manifest['prototypes'])}")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
