#!/usr/bin/env bash
# Пробный прогон тестов API consolem текущего ../consolem против бакенда (поддельный NGP, два экземпляра).
# Без проверки пина: это разведка перед сменой пина (ADR-001), а не приёмка. Манифест не применяется.
# Страница — та же копия tests/api.html с обёрткой З-3, что у tests/acceptance/run.py.
# Отчёт: docs/dev-notes/работа/consolem_<коммит>_trial.report.txt
set -euo pipefail
cd "$(dirname "$0")/../../.."
COMMIT=$(git -C ../consolem rev-parse --short HEAD)
OUT="docs/dev-notes/работа/consolem_${COMMIT}_trial.report.txt"

./scripts/build.sh
WEBUI=0 ./scripts/run2.sh &
stand_pid=$!
trap 'kill -TERM "$stand_pid" 2>/dev/null; wait "$stand_pid" 2>/dev/null || true' EXIT
for ((i=0; i<300; i++)); do
  curl --silent --fail --output /dev/null http://127.0.0.1:18080/reference && break
  sleep 0.1
done

python3 - "$OUT" <<'PY'
import sys
from pathlib import Path
sys.path.insert(0, "tests/acceptance")
import run
check_stand = run._load_check_stand()
page = run.stream_guard_page(run.CONSOLEM, run.ROOT / ".run", run.PAGE_QUERY)
receiver = check_stand.receiver()
_, short = check_stand.run_page(page, "http://127.0.0.1:18080", receiver)
full = receiver[1][-1].rstrip() if receiver[1] else short
Path(sys.argv[1]).write_text(full + "\n", encoding="utf-8")
print(full[-3000:])
PY
