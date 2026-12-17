#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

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

# shellcheck source=scripts/stand-ports.sh
source scripts/stand-ports.sh

export CONFIGURATOR_NGP_ADDR=127.0.0.1:$NGP_PORT
export CONFIGURATOR_NGP_CA_FILE=.run/ca.pem
export CONFIGURATOR_NGP_SERVER_NAME=localhost
export CONFIGURATOR_DEV_LOGIN=1
# ФВ-1 (решение 8): по умолчанию — фильтр видимости по правам NGP; CONFIGURATOR_VISIBILITY_ALL=1 — откат К-32.
export CONFIGURATOR_VISIBILITY_ALL="${CONFIGURATOR_VISIBILITY_ALL:-0}"
export CONFIGURATOR_TEST_SUPPORT=1
export CONFIGURATOR_TEST_RESET_URL=http://127.0.0.1:$NGP_CONTROL_PORT
# Сценарий падения писателя ждёт фактический deadline записи, а не фиксированную паузу.
export CONFIGURATOR_TEST_LEASE="${CONFIGURATOR_TEST_LEASE:-5s}"
export CONFIGURATOR_TEST_SKEW="${CONFIGURATOR_TEST_SKEW:-100ms}"
# Сценарии 1.2 проверяют перехват и отложенный разбор за секунды; без ключа прод-сроки не меняются.
export CONFIGURATOR_TEST_OP_LEASE="${CONFIGURATOR_TEST_OP_LEASE:-3s}"
export CONFIGURATOR_TEST_OP_SKEW="${CONFIGURATOR_TEST_OP_SKEW:-1s}"
export CONFIGURATOR_TEST_OP_RESOLVE="${CONFIGURATOR_TEST_OP_RESOLVE:-4s}"
# T-13 (план 3.4): перехват ведущего, удержание Q и сверка R исполнителя расписаний — за секунды.
export CONFIGURATOR_TEST_SCHED_LEASE="${CONFIGURATOR_TEST_SCHED_LEASE:-4s}"
export CONFIGURATOR_TEST_SCHED_SKEW="${CONFIGURATOR_TEST_SCHED_SKEW:-1s}"
export CONFIGURATOR_TEST_SCHED_POLL="${CONFIGURATOR_TEST_SCHED_POLL:-500ms}"
export CONFIGURATOR_TEST_SCHED_HOLD="${CONFIGURATOR_TEST_SCHED_HOLD:-10s}"
export CONFIGURATOR_TEST_SCHED_RECONCILE="${CONFIGURATOR_TEST_SCHED_RECONCILE:-5s}"

port_is_open() {
  (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null
}
# Порты стенда общие: занятый порт значит, что работает другой стенд или чужой
# процесс. Проверяем до установки обработчика выхода, чтобы не тронуть чужое.
ports=("$ALT_PORT" "$A_PORT" "$B_PORT" "$NGP_PORT" "$NGP_CONTROL_PORT")
if [[ "${SCENARIO_REPLICAS:-0}" == 1 ]]; then
  ports+=("$REPLICA_PORT" "$REPLICA_CONTROL_PORT")
fi
for port in "${ports[@]}"; do
  if port_is_open "$port"; then
    echo "Порт $port занят: остановите процесс на нём (ss -ltnp 'sport = :$port') и запустите стенд заново." >&2
    exit 2
  fi
done

# По умолчанию вместе со стендом поднимается сервер WebUI (scripts/webui-proxy.py) на WEBUI_PORT (8000).
# WEBUI=0 — только стенд (так запускают accept.sh и scenarios.sh).
WEBUI=${WEBUI:-1}
WEBUI_PORT=${WEBUI_PORT:-8000}
# WEBUI_ARGS — доп. аргументы сервера WebUI (scripts/webui-proxy.py --help).
WEBUI_ARGS=${WEBUI_ARGS:-}
if [[ "$WEBUI" == 1 ]] && port_is_open "$WEBUI_PORT"; then
  echo "Порт $WEBUI_PORT занят: остановите процесс на нём или задайте WEBUI_PORT." >&2
  exit 2
fi
# React-консоль — сборка пина в .run/webui/<пин> (scripts/webui-build.sh). Нет её — стоп до запуска стенда.
webui_pin=$(sed -n 's/^commit=//p' api/PIN)
if [[ "$WEBUI" == 1 && ! -f ".run/webui/$webui_pin/index.html" ]]; then
  echo "Нет сборки консоли .run/webui/$webui_pin: выполните make webui-build (или WEBUI=0)." >&2
  exit 2
fi

mkdir -p .run
rm -f .run/ca.pem .run/alternator.jsonl .run/summary.json

pids=()
names=()
stop_orphan_b() {
  local line pid exe
  local orphan_pids=()
  while IFS= read -r line; do
    if [[ "$line" =~ pid=([0-9]+) ]]; then
      orphan_pids+=("${BASH_REMATCH[1]}")
    fi
  done < <(ss -H -ltnp "sport = :$B_PORT" 2>/dev/null)
  if [[ ${#orphan_pids[@]} -eq 0 ]]; then
    echo "Порты заняты после остановки, но процесс на $B_PORT не найден." >&2
    return
  fi
  local own_pids=()
  for pid in "${orphan_pids[@]}"; do
    # Гасим только свой bin/configurator: чужой процесс на общем порту не трогаем.
    exe=$(readlink "/proc/$pid/exe" 2>/dev/null || true)
    if [[ "$exe" == "$PWD/bin/configurator" ]]; then
      own_pids+=("$pid")
    else
      echo "Порт $B_PORT занят чужим процессом (PID $pid, ${exe:-исполняемый файл неизвестен}); не останавливаю." >&2
    fi
  done
  if [[ ${#own_pids[@]} -eq 0 ]]; then
    return
  fi
  for pid in "${own_pids[@]}"; do
    echo "Останавливаю сироту Б (PID $pid) на порту $B_PORT." >&2
    kill -TERM "$pid" 2>/dev/null || true
  done
  sleep 0.2
  for pid in "${own_pids[@]}"; do
    kill -KILL "$pid" 2>/dev/null || true
  done
}
cleanup() {
  status=$?
  trap - EXIT INT TERM
  set +e
  for ((i=${#pids[@]}-1; i>=0; i--)); do
    kill -TERM "${pids[$i]}" 2>/dev/null
  done
  if [[ ${#pids[@]} -gt 0 ]]; then
    (
      sleep 10
      for pid in "${pids[@]}"; do
        kill -KILL "$pid" 2>/dev/null
      done
    ) &
    killer_pid=$!
    for pid in "${pids[@]}"; do
      wait "$pid" 2>/dev/null
    done
    kill "$killer_pid" 2>/dev/null
    wait "$killer_pid" 2>/dev/null
  fi
  ports_busy=0
  for port in "${ports[@]}"; do
    if port_is_open "$port"; then
      echo "Порт $port занят после остановки стенда." >&2
      ports_busy=1
    fi
  done
  if [[ "$ports_busy" == 1 ]]; then
    stop_orphan_b
  fi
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
    if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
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

# Свой набор (план 3.1, раздел 4.4): FAKENGP_FIXTURE_EXTRA — наложение на one-domain для обеих подделок.
fake_extra=()
if [[ -n "${FAKENGP_FIXTURE_EXTRA:-}" ]]; then
  fake_extra=(-fixture-extra "$FAKENGP_FIXTURE_EXTRA")
fi

# Сторожа сокращены только на подделке: DELETE поиска должен уложиться в 5 с чередователя (В-122).
bin/fakengp --listen "127.0.0.1:$NGP_PORT" --control "127.0.0.1:$NGP_CONTROL_PORT" --ca-out .run/ca.pem \
  --discovery-reader-linger 50ms --discovery-watchdog 100ms "${fake_extra[@]}" &
pids+=("$!")
names+=("fakengp")
wait_port "$NGP_PORT" "${pids[0]}"

b_cmd="bin/configurator --listen 127.0.0.1:$B_PORT"
if [[ "${SCENARIO_REPLICAS:-0}" == 1 ]]; then
  bin/fakengp --listen "127.0.0.1:$REPLICA_PORT" --control "127.0.0.1:$REPLICA_CONTROL_PORT" --ca-out .run/replica-ca.pem \
    --discovery-reader-linger 50ms --discovery-watchdog 100ms "${fake_extra[@]}" &
  pids+=("$!")
  names+=("fakengp replica")
  wait_port "$REPLICA_PORT" "${pids[1]}"
  curl --silent --fail --request POST --header 'Content-Type: application/json' \
    --data "{\"peer\":\"http://127.0.0.1:$REPLICA_CONTROL_PORT\",\"delayMs\":6000,\"primary\":true}" \
    "http://127.0.0.1:$NGP_CONTROL_PORT/control/replicas" >/dev/null
  curl --silent --fail --request POST --header 'Content-Type: application/json' \
    --data "{\"peer\":\"http://127.0.0.1:$NGP_CONTROL_PORT\"}" \
    "http://127.0.0.1:$REPLICA_CONTROL_PORT/control/replicas" >/dev/null
  b_cmd="env CONFIGURATOR_NGP_ADDR=127.0.0.1:$REPLICA_PORT CONFIGURATOR_NGP_CA_FILE=.run/replica-ca.pem CONFIGURATOR_TEST_RESET_URL=http://127.0.0.1:$REPLICA_CONTROL_PORT bin/configurator --listen 127.0.0.1:$B_PORT"
fi

bin/configurator --listen "127.0.0.1:$A_PORT" &
a_pid=$!
pids+=("$a_pid")
names+=("configurator A")
wait_http "http://127.0.0.1:$A_PORT/ready" "$a_pid"

# Показ WebUI: подписка потока событий попадает на чужой экземпляр (404), WebUI перечитывает кэш и затирает
# открытую карточку. Чередователь повторяет такую подписку на другом экземпляре. Приёмка (WEBUI=0) идёт без этого.
alternator_extra=()
if [[ "$WEBUI" == 1 ]]; then
  alternator_extra=(--watch-fallback)
fi

bin/alternator \
  --listen "127.0.0.1:$ALT_PORT" \
  --a "http://127.0.0.1:$A_PORT" \
  --b "http://127.0.0.1:$B_PORT" \
  --b-cmd "$b_cmd" \
  --restart-after "${RESTART_AFTER:-100}" \
  --switch reset \
  --log .run/alternator.jsonl \
  --summary .run/summary.json \
  "${alternator_extra[@]}" &
alternator_pid=$!
pids+=("$alternator_pid")
names+=("alternator")
wait_http "http://127.0.0.1:$ALT_PORT/reference" "$alternator_pid"

echo "Стенд готов: чередователь $ALT_PORT, A $A_PORT, B $B_PORT, NGP $NGP_PORT/$NGP_CONTROL_PORT."
if [[ "$WEBUI" == 1 ]]; then
  # shellcheck disable=SC2086 # WEBUI_ARGS — список аргументов
  python3 scripts/webui-proxy.py --port "$WEBUI_PORT" --backend "127.0.0.1:$ALT_PORT" $WEBUI_ARGS &
  webui_pid=$!
  pids+=("$webui_pid")
  names+=("webui")
  wait_port "$WEBUI_PORT" "$webui_pid"
fi
finished_pid=""
set +e
wait -n -p finished_pid "${pids[@]}"
child_status=$?
set -e
finished_name="неизвестный процесс"
for i in "${!pids[@]}"; do
  if [[ "${pids[$i]}" == "$finished_pid" ]]; then
    finished_name=${names[$i]}
    break
  fi
done
echo "Процесс $finished_name (PID $finished_pid) завершился с кодом $child_status; останавливаю стенд." >&2
if [[ "$child_status" == 0 ]]; then
  exit 1
fi
exit "$child_status"
