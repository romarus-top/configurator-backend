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

# Г-8 (дефект NGP, решение В-П1-1): узел застревает на «index is stale», и сбросы стенда до конца
# прогона отвечают 503. Внешний цикл перезапускает задачу застрявшего узла (scripts/stand-g8.py recover)
# и повторяет прогон — не больше G8_RETRIES раз. Сам прогон идёт во вложенном вызове скрипта:
# после перезапуска у узла новый порт NativeBL, и бакенды надо поднять заново. Код 75 вложенного вызова —
# прогон оборван или провален на Г-8, 76 — прогон прошёл, но узел застрял к концу.
# G8_RETRIES=0 — не восстанавливать (прогон, оборванный на Г-8, завершится кодом 1).
G8_RETRIES=${G8_RETRIES:-1}
if [[ "$DRY_RUN" == 0 && -z "${STAND_CMD:-}" && -z "${ACCEPT_STAND_INNER:-}" ]]; then
  attempt=0
  while :; do
    rm -f .run/g8-node
    set +e
    ACCEPT_STAND_INNER=1 "$PWD/scripts/accept-stand.sh"
    status=$?
    set -e
    if [[ $status -ne 75 && $status -ne 76 ]]; then
      exit "$status"
    fi
    node=$(cat .run/g8-node)
    if [[ $status -eq 75 ]] && (( attempt >= G8_RETRIES )); then
      echo "Г-8 на $node: повторы исчерпаны (G8_RETRIES=$G8_RETRIES). Восстановление: python3 scripts/stand-g8.py recover $node" >&2
      exit 1
    fi
    echo "Г-8 на $node: перезапуск задачи узла (docs/dev-notes/приёмка-С-находки.md, Г-8)." >&2
    python3 scripts/stand-g8.py recover "$node"
    if [[ $status -eq 76 ]]; then
      echo "Прогон прошёл до Г-8; узел $node восстановлен, повтор не нужен." >&2
      exit 0
    fi
    attempt=$((attempt + 1))
    echo "Повтор прогона после Г-8: $attempt из $G8_RETRIES." >&2
  done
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
CONFIGURATOR_TEST_ACTAS_USER=""
CONFIGURATOR_STAND_NARROW_NGP_USER=""
CONFIGURATOR_STAND_NARROW_NGP_PASSWORD=""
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
    # Пары логин/пароль actAs (Б-3): бакенд входит под логином actAs с паролем его пары.
    CONFIGURATOR_TEST_ACTAS_USER) CONFIGURATOR_TEST_ACTAS_USER=$value ;;
    CONFIGURATOR_STAND_NARROW_NGP_USER) CONFIGURATOR_STAND_NARROW_NGP_USER=$value ;;
    CONFIGURATOR_STAND_NARROW_NGP_PASSWORD) CONFIGURATOR_STAND_NARROW_NGP_PASSWORD=$value ;;
    # Учётки проб ФВ-1 (В-183, П-С-179): их читает только tests/stand/probe/fv1.go, бакенду они не нужны.
    CONFIGURATOR_STAND_VISINDEX_USER | CONFIGURATOR_STAND_VISINDEX_PASSWORD) ;;
    CONFIGURATOR_STAND_VISNARROW_USER | CONFIGURATOR_STAND_VISNARROW_PASSWORD) ;;
    *)
      echo "Неизвестный ключ $key в deploy/stand.env, строка $line_number." >&2
      echo "Допустимы CONFIGURATOR_DEV_NGP_USER, CONFIGURATOR_DEV_NGP_PASSWORD, CONFIGURATOR_SYSTEM_NGP_USER, CONFIGURATOR_SYSTEM_NGP_PASSWORD, CONFIGURATOR_TEST_ACTAS_USER, CONFIGURATOR_TEST_ACTAS_PASSWORD, CONFIGURATOR_STAND_NARROW_NGP_USER, CONFIGURATOR_STAND_NARROW_NGP_PASSWORD, CONFIGURATOR_STAND_VISINDEX_USER, CONFIGURATOR_STAND_VISINDEX_PASSWORD, CONFIGURATOR_STAND_VISNARROW_USER, CONFIGURATOR_STAND_VISNARROW_PASSWORD." >&2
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
for var in CONFIGURATOR_TEST_ACTAS_USER CONFIGURATOR_STAND_NARROW_NGP_USER CONFIGURATOR_STAND_NARROW_NGP_PASSWORD; do
  if [[ -n "${!var}" ]]; then
    export "${var?}"
  fi
done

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
# ФВ-1 (решение 8): по умолчанию — фильтр видимости по правам NGP; CONFIGURATOR_VISIBILITY_ALL=1 — откат К-32.
export CONFIGURATOR_VISIBILITY_ALL="${CONFIGURATOR_VISIBILITY_ALL:-0}"
export CONFIGURATOR_TEST_SUPPORT=1
export CONFIGURATOR_TEST_STAND=ngp
# ПС-2 приёмки 3.3: правила набора сброс пишет из набора стенда — цели в нём пересчитаны на объекты стенда
# (scripts/stand-fixture.py, rule_unit_mapping); тесты берут правила оттуда же.
export CONFIGURATOR_TEST_STAND_RULES="$STAND_API/fixtures/one-domain.json"

if [[ "$DRY_RUN" == 1 ]]; then
  echo "Окружение бакенда:"
  echo "  CONFIGURATOR_DEV_NGP_USER=$CONFIGURATOR_DEV_NGP_USER"
  echo "  CONFIGURATOR_DEV_NGP_PASSWORD=<скрыто>"
  echo "  CONFIGURATOR_SYSTEM_NGP_USER=$CONFIGURATOR_SYSTEM_NGP_USER"
  echo "  CONFIGURATOR_SYSTEM_NGP_PASSWORD=<скрыто>"
  echo "  CONFIGURATOR_TEST_ACTAS_PASSWORD=${CONFIGURATOR_TEST_ACTAS_PASSWORD:+<скрыто>}"
  echo "  CONFIGURATOR_TEST_ACTAS_USER=$CONFIGURATOR_TEST_ACTAS_USER"
  echo "  CONFIGURATOR_STAND_NARROW_NGP_USER=$CONFIGURATOR_STAND_NARROW_NGP_USER"
  echo "  CONFIGURATOR_STAND_NARROW_NGP_PASSWORD=${CONFIGURATOR_STAND_NARROW_NGP_PASSWORD:+<скрыто>}"
  echo "  CONFIGURATOR_NGP_ADDR=$CONFIGURATOR_NGP_ADDR"
  echo "  CONFIGURATOR_NGP_SERVER_NAME=$CONFIGURATOR_NGP_SERVER_NAME"
  echo "  CONFIGURATOR_NGP_CA_FILE=$CONFIGURATOR_NGP_CA_FILE"
  echo "  CONFIGURATOR_DEV_LOGIN=1"
  echo "  CONFIGURATOR_VISIBILITY_ALL=$CONFIGURATOR_VISIBILITY_ALL"
  echo "  CONFIGURATOR_TEST_SUPPORT=1"
  echo "  CONFIGURATOR_TEST_STAND=ngp"
  echo "  CONFIGURATOR_TEST_STAND_RULES=$CONFIGURATOR_TEST_STAND_RULES"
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
# Начало прогона для поиска Г-8 в журналах узлов: строки раньше — от прошлых прогонов.
g8_since=$(date +%s)
pids=()
run_groups=()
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
  for pgid in "${run_groups[@]}"; do
    kill -TERM -- "-$pgid" 2>/dev/null
  done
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

# Прогон — в своей группе процессов (setsid): при Г-8 наблюдатель снимает её целиком, вместе с Chrome.
setsid python3 tests/acceptance/run.py \
  --target stand \
  --stand http://127.0.0.1:18080 \
  --manifest tests/acceptance/manifest.yaml \
  --prototype "${PROTOTYPE:-0.1a}" \
  --api "$STAND_API" \
  --tests "$STAND_TESTS" \
  --alternator-summary .run/summary.json &
run_pid=$!
run_groups+=("$run_pid")
# setsid не ответвляется, только если оболочка не лидер группы (скрипт без управления заданиями);
# иначе $! — не группа прогона, и наблюдатель снимал бы не то.
# Сразу после fork группа ещё родительская: setsid вызывается после exec, поэтому ждём до 2 с.
run_pgid=""
for ((i=0; i<20; i++)); do
  run_pgid=$(ps -o pgid= -p "$run_pid" | tr -d ' ' || true)
  [[ -z "$run_pgid" || "$run_pgid" == "$run_pid" ]] && break
  sleep 0.1
done
if [[ -n "$run_pgid" && "$run_pgid" != "$run_pid" ]]; then
  echo "Прогон $run_pid не в своей группе процессов: наблюдение за Г-8 невозможно. Запускайте скрипт без set -m." >&2
  exit 2
fi
rm -f .run/g8-node
python3 scripts/stand-g8.py watch --since "$g8_since" --pgid "$run_pid" --out .run/g8-node &
pids+=("$!")
set +e
wait "$run_pid"
status=$?
set -e
if [[ -s .run/g8-node ]]; then
  echo "Прогон оборван на Г-8 ($(cat .run/g8-node)); отчёт этого прогона не оценивается." >&2
  exit 75
fi
if python3 scripts/stand-g8.py check --since "$g8_since" --out .run/g8-node; then
  if [[ $status -eq 0 ]]; then
    exit 76
  fi
  exit 75
fi
rm -f .run/g8-node
exit "$status"
