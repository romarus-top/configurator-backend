#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

DRY_RUN=0
if [[ $# -gt 0 ]]; then
  if [[ $# -eq 1 && "$1" == "--dry-run" ]]; then
    DRY_RUN=1
  else
    echo "Использование: $0 [--dry-run]" >&2
    exit 2
  fi
fi

STAND_API=${STAND_API:-.run/stand-c/api}
STAND_TESTS=${STAND_TESTS:-.run/stand-c/tests}
if [[ ! -d "$STAND_API" || ! -d "$STAND_TESTS" ]]; then
  echo "Нет каталога набора $STAND_API или $STAND_TESTS: каталог строит генератор набора (С-НАБОР)." >&2
  exit 2
fi
if [[ "$DRY_RUN" == 0 ]]; then
  ./scripts/build.sh
  python3 scripts/stand-nodes.py
else
  echo "./scripts/build.sh"
  echo "python3 scripts/stand-nodes.py"
fi

if [[ ! -f deploy/stand.env ]]; then
  echo "Нет deploy/stand.env: задайте учётки стенда." >&2
  exit 2
fi

CONFIGURATOR_DEV_NGP_USER=""
CONFIGURATOR_DEV_NGP_PASSWORD=""
CONFIGURATOR_SYSTEM_NGP_USER=""
CONFIGURATOR_SYSTEM_NGP_PASSWORD=""
CONFIGURATOR_TEST_ACTAS_PASSWORD=""
line_number=0
while IFS= read -r line || [[ -n "$line" ]]; do
  line_number=$((line_number + 1))
  line=${line%$'\r'}
  if [[ "$line" =~ ^[[:space:]]*$ || "$line" =~ ^[[:space:]]*# ]]; then
    continue
  fi
  if [[ "$line" != *=* ]]; then
    echo "Ошибка в deploy/stand.env, строка $line_number: ожидается KEY=VALUE." >&2
    exit 2
  fi
  key=${line%%=*}
  value=${line#*=}
  case "$key" in
    CONFIGURATOR_DEV_NGP_USER) CONFIGURATOR_DEV_NGP_USER=$value ;;
    CONFIGURATOR_DEV_NGP_PASSWORD) CONFIGURATOR_DEV_NGP_PASSWORD=$value ;;
    CONFIGURATOR_SYSTEM_NGP_USER) CONFIGURATOR_SYSTEM_NGP_USER=$value ;;
    CONFIGURATOR_SYSTEM_NGP_PASSWORD) CONFIGURATOR_SYSTEM_NGP_PASSWORD=$value ;;
    # Пароль actAs (В-82): бакенд входит под логином actAs с ним; пусто — пароль З-1.
    CONFIGURATOR_TEST_ACTAS_PASSWORD) CONFIGURATOR_TEST_ACTAS_PASSWORD=$value ;;
    # Логины для проб стенда; бакенд их не читает.
    CONFIGURATOR_TEST_ACTAS_USER|CONFIGURATOR_STAND_NARROW_NGP_USER|CONFIGURATOR_STAND_NARROW_NGP_PASSWORD) ;;
    *)
      echo "Неизвестный ключ $key в deploy/stand.env, строка $line_number." >&2
      echo "Допустимы CONFIGURATOR_DEV_NGP_USER, CONFIGURATOR_DEV_NGP_PASSWORD, CONFIGURATOR_SYSTEM_NGP_USER, CONFIGURATOR_SYSTEM_NGP_PASSWORD, CONFIGURATOR_TEST_ACTAS_USER, CONFIGURATOR_TEST_ACTAS_PASSWORD, CONFIGURATOR_STAND_NARROW_NGP_USER, CONFIGURATOR_STAND_NARROW_NGP_PASSWORD." >&2
      exit 2
      ;;
  esac
done < deploy/stand.env
if [[ -z "$CONFIGURATOR_DEV_NGP_PASSWORD" || -z "$CONFIGURATOR_SYSTEM_NGP_PASSWORD" ]]; then
  echo "Пустой пароль в deploy/stand.env: задайте оба пароля." >&2
  exit 2
fi
export CONFIGURATOR_DEV_NGP_USER CONFIGURATOR_DEV_NGP_PASSWORD
export CONFIGURATOR_SYSTEM_NGP_USER CONFIGURATOR_SYSTEM_NGP_PASSWORD
if [[ -n "$CONFIGURATOR_TEST_ACTAS_PASSWORD" ]]; then
  export CONFIGURATOR_TEST_ACTAS_PASSWORD
fi

if [[ ! -f deploy/stand-nodes.env ]]; then
  echo "Нет deploy/stand-nodes.env: его пишет scripts/stand-nodes.py." >&2
  exit 2
fi
CONFIGURATOR_NGP_ADDR=""
CONFIGURATOR_NGP_SERVER_NAME=""
CONFIGURATOR_NGP_CA_FILE=""
line_number=0
while IFS= read -r line || [[ -n "$line" ]]; do
  line_number=$((line_number + 1))
  line=${line%$'\r'}
  if [[ "$line" =~ ^[[:space:]]*$ || "$line" =~ ^[[:space:]]*# ]]; then
    continue
  fi
  if [[ "$line" != *=* ]]; then
    echo "Ошибка в deploy/stand-nodes.env, строка $line_number: ожидается KEY=VALUE." >&2
    exit 2
  fi
  key=${line%%=*}
  value=${line#*=}
  case "$key" in
    CONFIGURATOR_NGP_ADDR) CONFIGURATOR_NGP_ADDR=$value ;;
    CONFIGURATOR_NGP_SERVER_NAME) CONFIGURATOR_NGP_SERVER_NAME=$value ;;
    CONFIGURATOR_NGP_CA_FILE) CONFIGURATOR_NGP_CA_FILE=$value ;;
  esac
done < deploy/stand-nodes.env
if [[ -z "$CONFIGURATOR_NGP_ADDR" || -z "$CONFIGURATOR_NGP_SERVER_NAME" || -z "$CONFIGURATOR_NGP_CA_FILE" ]]; then
  echo "В deploy/stand-nodes.env нужны CONFIGURATOR_NGP_ADDR, CONFIGURATOR_NGP_SERVER_NAME и CONFIGURATOR_NGP_CA_FILE." >&2
  exit 2
fi
export CONFIGURATOR_NGP_ADDR CONFIGURATOR_NGP_SERVER_NAME CONFIGURATOR_NGP_CA_FILE
export CONFIGURATOR_DEV_LOGIN=1
export CONFIGURATOR_VISIBILITY_ALL=1
export CONFIGURATOR_TEST_SUPPORT=1
export CONFIGURATOR_TEST_STAND=ngp

if [[ "$DRY_RUN" == 1 ]]; then
  echo "Окружение бакенда:"
  echo "  CONFIGURATOR_DEV_NGP_USER=$CONFIGURATOR_DEV_NGP_USER"
  echo "  CONFIGURATOR_DEV_NGP_PASSWORD=<скрыто>"
  echo "  CONFIGURATOR_SYSTEM_NGP_USER=$CONFIGURATOR_SYSTEM_NGP_USER"
  echo "  CONFIGURATOR_SYSTEM_NGP_PASSWORD=<скрыто>"
  echo "  CONFIGURATOR_TEST_ACTAS_PASSWORD=${CONFIGURATOR_TEST_ACTAS_PASSWORD:+<скрыто>}"
  echo "  CONFIGURATOR_NGP_ADDR=$CONFIGURATOR_NGP_ADDR"
  echo "  CONFIGURATOR_NGP_SERVER_NAME=$CONFIGURATOR_NGP_SERVER_NAME"
  echo "  CONFIGURATOR_NGP_CA_FILE=$CONFIGURATOR_NGP_CA_FILE"
  echo "  CONFIGURATOR_DEV_LOGIN=1"
  echo "  CONFIGURATOR_VISIBILITY_ALL=1"
  echo "  CONFIGURATOR_TEST_SUPPORT=1"
  echo "  CONFIGURATOR_TEST_STAND=ngp"
  echo "bin/configurator --listen 127.0.0.1:18081"
  echo "bin/configurator --listen 127.0.0.1:18082 (через --b-cmd чередователя)"
  echo "bin/alternator --listen 127.0.0.1:18080 --a http://127.0.0.1:18081 --b http://127.0.0.1:18082 --restart-after ${RESTART_AFTER:-100} --no-header-timeout --switch reset"
  echo "python3 tests/acceptance/run.py --target stand --stand http://127.0.0.1:18080 --manifest tests/acceptance/manifest.yaml --prototype ${PROTOTYPE:-0.1a} --api $STAND_API --tests $STAND_TESTS --alternator-summary .run/summary.json"
  exit 0
fi

port_is_open() {
  (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null
}
ports=(18080 18081 18082)
for port in "${ports[@]}"; do
  if port_is_open "$port"; then
    echo "Порт $port занят: остановите процесс на нём (ss -ltnp 'sport = :$port') и запустите приёмку заново." >&2
    exit 2
  fi
done

mkdir -p .run
rm -f .run/alternator.jsonl .run/summary.json
pids=()
stop_orphan_b() {
  local line pid exe
  local orphan_pids=()
  while IFS= read -r line; do
    if [[ "$line" =~ pid=([0-9]+) ]]; then
      orphan_pids+=("${BASH_REMATCH[1]}")
    fi
  done < <(ss -H -ltnp 'sport = :18082' 2>/dev/null)
  for pid in "${orphan_pids[@]}"; do
    exe=$(readlink "/proc/$pid/exe" 2>/dev/null || true)
    if [[ "$exe" == "$PWD/bin/configurator" ]]; then
      kill -TERM "$pid" 2>/dev/null || true
    fi
  done
}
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
  stop_orphan_b
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

wait_http() {
  local url=$1
  local pid=$2
  for ((i=0; i<300; i++)); do
    if ! kill -0 "$pid" 2>/dev/null; then
      echo "Процесс $pid остановился до готовности $url." >&2
      return 1
    fi
    if curl --silent --fail --output /dev/null "$url"; then
      return 0
    fi
    sleep 0.1
  done
  echo "$url не стал доступен за 30 секунд." >&2
  return 1
}

bin/configurator --listen 127.0.0.1:18081 &
a_pid=$!
pids+=("$a_pid")
wait_http http://127.0.0.1:18081/ready "$a_pid"

bin/alternator \
  --listen 127.0.0.1:18080 \
  --a http://127.0.0.1:18081 \
  --b http://127.0.0.1:18082 \
  --b-cmd "bin/configurator --listen 127.0.0.1:18082" \
  --restart-after "${RESTART_AFTER:-100}" \
  --no-header-timeout \
  --switch reset \
  --log .run/alternator.jsonl \
  --summary .run/summary.json &
alternator_pid=$!
pids+=("$alternator_pid")
wait_http http://127.0.0.1:18080/reference "$alternator_pid"

# STAND_CMD — вместо приёмки выполнить команду при поднятых A (18081), B (18082) и чередователе
# (замеры на стенде, например docs/dev-notes/работа/adr024_miss_wait_stand.py).
if [[ -n "${STAND_CMD:-}" ]]; then
  set +e
  bash -c "$STAND_CMD"
  status=$?
  set -e
  exit "$status"
fi

set +e
python3 tests/acceptance/run.py \
  --target stand \
  --stand http://127.0.0.1:18080 \
  --manifest tests/acceptance/manifest.yaml \
  --prototype "${PROTOTYPE:-0.1a}" \
  --api "$STAND_API" \
  --tests "$STAND_TESTS" \
  --alternator-summary .run/summary.json
status=$?
set -e
exit "$status"
