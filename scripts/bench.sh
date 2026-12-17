#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
./scripts/build.sh

if [[ ! -f deploy/dev.env ]]; then
  echo "Нет deploy/dev.env: скопируйте deploy/dev.env.example и задайте оба пароля." >&2
  exit 2
fi

FAKENGP_PASSWORD=""
CONFIGURATOR_DEV_NGP_USER=""
CONFIGURATOR_DEV_NGP_PASSWORD=""
line_number=0
while IFS= read -r line || [[ -n "$line" ]]; do
  line_number=$((line_number + 1))
  line=${line%$'\r'}
  if [[ "$line" =~ ^[[:space:]]*$ || "$line" =~ ^[[:space:]]*# ]]; then
    continue
  fi
  if [[ "$line" != *=* ]]; then
    echo "Ошибка в deploy/dev.env, строка $line_number: ожидается KEY=VALUE." >&2
    exit 2
  fi
  key=${line%%=*}
  value=${line#*=}
  case "$key" in
    FAKENGP_PASSWORD) FAKENGP_PASSWORD=$value ;;
    CONFIGURATOR_DEV_NGP_USER) CONFIGURATOR_DEV_NGP_USER=$value ;;
    CONFIGURATOR_DEV_NGP_PASSWORD) CONFIGURATOR_DEV_NGP_PASSWORD=$value ;;
    *)
      echo "Неизвестный ключ $key в deploy/dev.env, строка $line_number." >&2
      echo "Допустимы FAKENGP_PASSWORD, CONFIGURATOR_DEV_NGP_USER, CONFIGURATOR_DEV_NGP_PASSWORD." >&2
      exit 2
      ;;
  esac
done < deploy/dev.env
export FAKENGP_PASSWORD CONFIGURATOR_DEV_NGP_USER CONFIGURATOR_DEV_NGP_PASSWORD
if [[ -z "$FAKENGP_PASSWORD" || -z "$CONFIGURATOR_DEV_NGP_PASSWORD" ]]; then
  echo "Пустой пароль в deploy/dev.env: скопируйте deploy/dev.env.example и задайте оба пароля." >&2
  exit 2
fi
if [[ "$FAKENGP_PASSWORD" != "$CONFIGURATOR_DEV_NGP_PASSWORD" ]]; then
  echo "FAKENGP_PASSWORD и CONFIGURATOR_DEV_NGP_PASSWORD различаются: задайте одинаковые пароли." >&2
  exit 2
fi

export CONFIGURATOR_NGP_ADDR=127.0.0.1:21109
export CONFIGURATOR_NGP_CA_FILE=.run/ca.pem
export CONFIGURATOR_NGP_SERVER_NAME=localhost
export CONFIGURATOR_DEV_LOGIN=1
# ФВ-1 (решение 8): по умолчанию — фильтр видимости по правам NGP; CONFIGURATOR_VISIBILITY_ALL=1 — откат К-32.
export CONFIGURATOR_VISIBILITY_ALL="${CONFIGURATOR_VISIBILITY_ALL:-0}"
unset CONFIGURATOR_TEST_SUPPORT CONFIGURATOR_TEST_RESET_URL

port_is_open() {
  (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null
}
for port in 18081 21109 21110; do
  if port_is_open "$port"; then
    echo "Порт $port занят: остановите процесс на нём и запустите замер заново." >&2
    exit 2
  fi
done

mkdir -p .run
rm -f .run/ca.pem

pids=()
cleanup() {
  status=$?
  trap - EXIT INT TERM
  set +e
  for ((i=${#pids[@]}-1; i>=0; i--)); do
    kill -TERM "${pids[$i]}" 2>/dev/null
  done
  for pid in "${pids[@]}"; do
    wait "$pid" 2>/dev/null
  done
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

wait_port() {
  local port=$1
  local pid=$2
  for ((i=0; i<100; i++)); do
    if ! kill -0 "$pid" 2>/dev/null; then
      echo "Процесс $pid остановился до открытия порта $port." >&2
      return 1
    fi
    if port_is_open "$port"; then
      return 0
    fi
    sleep 0.1
  done
  echo "Порт $port не открылся за 10 секунд." >&2
  return 1
}

wait_http() {
  local url=$1
  local pid=$2
  for ((i=0; i<100; i++)); do
    if ! kill -0 "$pid" 2>/dev/null; then
      echo "Процесс $pid остановился до готовности $url." >&2
      return 1
    fi
    if curl --silent --fail --output /dev/null "$url"; then
      return 0
    fi
    sleep 0.1
  done
  echo "$url не стал доступен за 10 секунд." >&2
  return 1
}

delay=${BENCH_DELAY:-20ms}
if [[ "$delay" != "0" && ! "$delay" =~ ^[0-9]+([.][0-9]+)?(ns|us|µs|ms|s|m|h)$ ]]; then
  echo "BENCH_DELAY должен быть длительностью с единицей, например 20ms; получено: $delay" >&2
  exit 2
fi

run_bench() {
  local ngp_delay=$1
  local report=$2
  rm -f .run/ca.pem
  bin/fakengp --listen 127.0.0.1:21109 --control 127.0.0.1:21110 --ca-out .run/ca.pem --delay "$ngp_delay" &
  pids+=("$!")
  wait_port 21109 "${pids[-1]}"
  wait_http http://127.0.0.1:21110/control/calls "${pids[-1]}"

  bin/configurator --listen 127.0.0.1:18081 &
  pids+=("$!")
  wait_http http://127.0.0.1:18081/ready "${pids[-1]}"

  local status=0
  go run ./tests/perf/treebench --backend http://127.0.0.1:18081 --control http://127.0.0.1:21110 --json "$report" || status=$?
  for ((i=${#pids[@]}-1; i>=0; i--)); do
    kill -TERM "${pids[$i]}" 2>/dev/null || true
  done
  for pid in "${pids[@]}"; do
    wait "$pid" 2>/dev/null || true
  done
  pids=()
  return "$status"
}

run_bench 0 .run/treebench-base.json
run_bench "$delay" .run/treebench-delayed.json
go run ./tests/perf/treebench compare --base .run/treebench-base.json --delayed .run/treebench-delayed.json
