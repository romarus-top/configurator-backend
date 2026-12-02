#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
./scripts/build.sh
# shellcheck source=scripts/stand-ports.sh
source scripts/stand-ports.sh

stand_pid=""
cleanup() {
  status=$?
  trap - EXIT INT TERM
  set +e
  if [[ -n "$stand_pid" ]]; then
    kill -TERM "$stand_pid" 2>/dev/null
    wait "$stand_pid" 2>/dev/null
  fi
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Журнал экземпляров A и B — файл: сценарий A8 ищет в нём пароль выгрузки.
mkdir -p .run
export SCENARIO_LOG=$PWD/.run/stand.log
WEBUI=0 ./scripts/run2.sh > >(tee "$SCENARIO_LOG") 2>&1 &
stand_pid=$!

ready=0
for ((i=0; i<300; i++)); do
  if curl --silent --fail --output /dev/null "http://127.0.0.1:$ALT_PORT/reference"; then
    ready=1
    break
  fi
  if ! kill -0 "$stand_pid" 2>/dev/null; then
    set +e
    wait "$stand_pid"
    status=$?
    set -e
    stand_pid=""
    exit "$status"
  fi
  sleep 0.1
done
if [[ "$ready" != 1 ]]; then
  echo "Чередователь не стал готов за 30 секунд." >&2
  exit 1
fi

# Сценарии вне consolem (make scenarios) — до приёмки, пока стенд свежий; итог решает run.py.
mapfile -t scenarios < <(python3 tests/acceptance/run.py \
  --manifest tests/acceptance/manifest.yaml --prototype "${PROTOTYPE:-0.1a}" --print-scenarios)
scenario_args=()
if [[ ${#scenarios[@]} -gt 0 ]]; then
  if SCENARIO_STAND_UP=1 ./scripts/scenarios.sh "${scenarios[@]}"; then
    scenario_args=(--scenarios pass)
  else
    scenario_args=(--scenarios fail)
  fi
fi

set +e
python3 tests/acceptance/run.py \
  --stand "http://127.0.0.1:$ALT_PORT" \
  --manifest tests/acceptance/manifest.yaml \
  --prototype "${PROTOTYPE:-0.1a}" \
  --alternator-summary .run/summary.json \
  ${WRITE_PASSED:+--write-passed} \
  "${scenario_args[@]}"
status=$?
set -e
exit "$status"
