#!/usr/bin/env bash
# Возврат стенда к tests/stand/desired.json после волны с записью (docs/plans/С-проверки-на-стенде.md,
# раздел 2): экземпляр бакенда с CONFIGURATOR_TEST_STAND=ngp, POST /test/reset (ADR-023), остановка.
# ПИШЕТ в стенд. Журнал бакенда — .run/stand-reset.log.
set -euo pipefail
cd "$(dirname "$0")/../../.."

./scripts/build.sh >/dev/null
python3 scripts/stand-nodes.py >/dev/null
while IFS='=' read -r key value; do
  export "$key=$value"
done < <(grep -h '^CONFIGURATOR_' deploy/stand.env deploy/stand-nodes.env)
export CONFIGURATOR_DEV_LOGIN=1 CONFIGURATOR_VISIBILITY_ALL=1 CONFIGURATOR_TEST_SUPPORT=1 CONFIGURATOR_TEST_STAND=ngp

PORT=18091
if (exec 3<>"/dev/tcp/127.0.0.1/$PORT") 2>/dev/null; then
  echo "Порт $PORT занят." >&2
  exit 2
fi
mkdir -p .run
bin/configurator --listen "127.0.0.1:$PORT" > .run/stand-reset.log 2>&1 &
pid=$!
trap 'kill "$pid" 2>/dev/null; wait "$pid" 2>/dev/null || true' EXIT
for _ in $(seq 1 300); do
  curl -fs -o /dev/null "http://127.0.0.1:$PORT/ready" && break
  sleep 1
done
echo "== POST /test/reset"
curl -s -w '\nкод %{http_code} за %{time_total} с\n' -X POST -H 'Content-Type: application/json' \
  -d '{"fixture":"one-domain","freezeClock":false}' "http://127.0.0.1:$PORT/test/reset"
