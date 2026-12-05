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

# start_stand [наложение]: стенд run2.sh; с наложением поддельный NGP грузит свой набор
# (-fixture-extra, план 3.1, раздел 4.4).
start_stand() {
  FAKENGP_FIXTURE_EXTRA="${1:-}" WEBUI=0 ./scripts/run2.sh > >(tee -a "$SCENARIO_LOG") 2>&1 &
  stand_pid=$!

  local ready=0 i
  for ((i=0; i<300; i++)); do
    if curl --silent --fail --output /dev/null "http://127.0.0.1:$ALT_PORT/reference"; then
      ready=1
      break
    fi
    if ! kill -0 "$stand_pid" 2>/dev/null; then
      set +e
      wait "$stand_pid"
      local status=$?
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
}

stop_stand() {
  if [[ -n "$stand_pid" ]]; then
    kill -TERM "$stand_pid" 2>/dev/null || true
    wait "$stand_pid" 2>/dev/null || true
    stand_pid=""
  fi
}

: > "$SCENARIO_LOG"
start_stand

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

# Дополнительные прогоны на своём наборе (extra_runs манифеста): стенд перезапускается с наложением.
mapfile -t extras < <(python3 tests/acceptance/run.py \
  --manifest tests/acceptance/manifest.yaml --prototype "${PROTOTYPE:-0.1a}" --print-extra-runs)
for line in "${extras[@]}"; do
  name=${line%%$'\t'*}
  patch=${line#*$'\t'}
  stop_stand
  echo "== дополнительный прогон $name: наложение $patch"
  start_stand "$PWD/$patch"
  set +e
  python3 tests/acceptance/run.py \
    --stand "http://127.0.0.1:$ALT_PORT" \
    --manifest tests/acceptance/manifest.yaml \
    --prototype "${PROTOTYPE:-0.1a}" \
    --extra-run "$name"
  extra_status=$?
  set -e
  if [[ "$status" == 0 ]]; then
    status=$extra_status
  fi
done
exit "$status"
