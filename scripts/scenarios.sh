#!/usr/bin/env bash
# Сценарии плана 0.3 (раздел 4.3) против двух экземпляров make run2.
#   scripts/scenarios.sh          — поднять стенд, прогнать, остановить;
#   SCENARIO_STAND_UP=1 scripts/scenarios.sh — стенд уже поднят (accept.sh, ручной make run2).
#   Аргументы — пакеты сценариев (по умолчанию tests/scenarios).
set -euo pipefail

cd "$(dirname "$0")/.."

# shellcheck source=scripts/stand-ports.sh
source scripts/stand-ports.sh
export SCENARIO_A=http://127.0.0.1:$A_PORT
export SCENARIO_B=http://127.0.0.1:$B_PORT
export SCENARIO_NGP_CONTROL=http://127.0.0.1:$NGP_CONTROL_PORT
export SCENARIO_ALTERNATOR=http://127.0.0.1:$ALT_PORT
if [[ "${SCENARIO_REPLICAS:-0}" == 1 ]]; then
  export SCENARIO_REPLICA_CONTROL=http://127.0.0.1:$REPLICA_CONTROL_PORT
fi

run_scenarios() {
  # B запускает чередователь: ждём его /ready (индекс построен, план «Большой домен», 3.6).
  for ((i=0; i<100; i++)); do
    if curl --silent --fail --output /dev/null "$SCENARIO_B/ready"; then
      break
    fi
    sleep 0.1
  done
  local packages=()
  for path in "${@:-tests/scenarios}"; do
    packages+=("./${path%/}/")
  done
  go test -count="${SCENARIOS_COUNT:-1}" -timeout="${SCENARIOS_TIMEOUT:-60m}" -v "${packages[@]}"
}

if [[ -n "${SCENARIO_STAND_UP:-}" ]]; then
  run_scenarios "$@"
  exit $?
fi

./scripts/build.sh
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
for ((i=0; i<300; i++)); do
  if curl --silent --fail --output /dev/null "$SCENARIO_ALTERNATOR/reference"; then
    break
  fi
  if ! kill -0 "$stand_pid" 2>/dev/null; then
    wait "$stand_pid"
    exit $?
  fi
  sleep 0.1
done
run_scenarios "$@"
