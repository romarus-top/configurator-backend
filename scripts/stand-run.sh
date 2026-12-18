#!/usr/bin/env bash
# Запуск двух экземпляров бакенда (A 18081, B 18082), чередователя (18080) и WebUI (8000) на реальном стенде NGP.
# Учётки — в deploy/stand.env, адреса узлов — в deploy/stand-nodes.env (обновляется через scripts/stand-nodes.py).
# Остановка — Ctrl+C. Пишет логи в .run/stand-{a,b,alternator,webui}.log.
set -euo pipefail

cd "$(dirname "$0")/.."

ALT_PORT=${ALT_PORT:-18080}
A_PORT=${A_PORT:-18081}
B_PORT=${B_PORT:-18082}
WEBUI=${WEBUI:-1}
WEBUI_PORT=${WEBUI_PORT:-8000}

if [[ ! -f deploy/stand.env ]]; then
  echo "Нет deploy/stand.env: задайте учётки стенда." >&2
  exit 2
fi

for bin in configurator alternator; do
  if [[ ! -x "bin/$bin" ]]; then
    echo "Нет bin/$bin: выполните make build." >&2
    exit 2
  fi
done

if [[ "$WEBUI" == 1 ]]; then
  webui_pin=$(grep -m1 '^commit=' api/PIN | cut -d= -f2)
  if [[ ! -f ".run/webui/$webui_pin/index.html" ]]; then
    echo "Нет сборки консоли .run/webui/$webui_pin: выполните make webui-build (или WEBUI=0)." >&2
    exit 2
  fi
fi

python3 scripts/stand-nodes.py

while IFS= read -r line || [[ -n "$line" ]]; do
  line=${line%$'\r'}
  [[ -z "$line" || "$line" == \#* ]] && continue
  key=${line%%=*}
  value=${line#*=}
  if [[ "$key" == CONFIGURATOR_* ]]; then
    export "$key=$value"
  fi
done < <(cat deploy/stand.env deploy/stand-nodes.env)

export CONFIGURATOR_DEV_LOGIN=1
export CONFIGURATOR_TEST_SUPPORT=1
export CONFIGURATOR_TEST_STAND=ngp
export CONFIGURATOR_VISIBILITY_ALL=${CONFIGURATOR_VISIBILITY_ALL:-0}

ports=("$ALT_PORT" "$A_PORT" "$B_PORT")
if [[ "$WEBUI" == 1 ]]; then
  ports+=("$WEBUI_PORT")
fi
for port in "${ports[@]}"; do
  if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
    echo "Порт $port занят." >&2
    exit 2
  fi
done

mkdir -p .run
pids=()
cleanup() {
  local p
  for p in "${pids[@]:-}"; do
    kill "$p" 2>/dev/null || true
  done
  wait 2>/dev/null || true
}
trap cleanup EXIT INT TERM

bin/configurator --listen "127.0.0.1:$A_PORT" > .run/stand-a.log 2>&1 &
pids+=($!)
bin/configurator --listen "127.0.0.1:$B_PORT" > .run/stand-b.log 2>&1 &
pids+=($!)

for url in "http://127.0.0.1:$A_PORT/ready" "http://127.0.0.1:$B_PORT/ready"; do
  ready=0
  for ((i = 0; i < 300; i++)); do
    if curl -sf -o /dev/null "$url"; then
      ready=1
      break
    fi
    sleep 1
  done
  if [[ "$ready" -ne 1 ]]; then
    echo "$url не готов за 300 с" >&2
    exit 1
  fi
done

alternator_extra=()
if [[ "$WEBUI" == 1 ]]; then
  alternator_extra+=(--watch-fallback)
fi

bin/alternator \
  --listen "127.0.0.1:$ALT_PORT" \
  --a "http://127.0.0.1:$A_PORT" \
  --b "http://127.0.0.1:$B_PORT" \
  --no-header-timeout \
  --switch "${ALT_SWITCH:-request}" \
  "${alternator_extra[@]}" > .run/stand-alternator.log 2>&1 &
pids+=($!)

for ((i = 0; i < 30; i++)); do
  if curl -sf -o /dev/null "http://127.0.0.1:$ALT_PORT/reference"; then
    break
  fi
  sleep 0.5
done

echo "Стенд готов: чередователь $ALT_PORT, A $A_PORT, B $B_PORT, NGP ${CONFIGURATOR_NGP_SERVER_NAME:-stand}."
if [[ "$WEBUI" == 1 ]]; then
  python3 scripts/webui-proxy.py --port "$WEBUI_PORT" --backend "127.0.0.1:$ALT_PORT" > .run/stand-webui.log 2>&1 &
  pids+=($!)
  echo "WebUI: http://127.0.0.1:$WEBUI_PORT"
fi

wait
