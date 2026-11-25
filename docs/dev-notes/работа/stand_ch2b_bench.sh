#!/usr/bin/env bash
# Волна Ч2б плана docs/plans/С-проверки-на-стенде.md: пороги плана 0.1 (П0-3) и время построения
# индекса (П1-16) на стенде. Только чтение NGP.
# Один экземпляр бакенда на 127.0.0.1:18083 без ключа служебных операций (как требует раздел 5
# плана 0.1), сразу после запуска — tests/perf/treebench: первый сценарий «cold» ловит построение индекса.
# Пишет .run/ch2b-backend.log, .run/ch2b-bench.json и печатает итог.
set -euo pipefail
cd "$(dirname "$0")/../../.."

./scripts/build.sh >/dev/null
python3 scripts/stand-nodes.py >/dev/null
while IFS='=' read -r key value; do
  export "$key=$value"
done < <(grep -h '^CONFIGURATOR_' deploy/stand.env deploy/stand-nodes.env)
export CONFIGURATOR_DEV_LOGIN=1 CONFIGURATOR_VISIBILITY_ALL=1
unset CONFIGURATOR_TEST_SUPPORT CONFIGURATOR_TEST_STAND

PORT=18083
if (exec 3<>"/dev/tcp/127.0.0.1/$PORT") 2>/dev/null; then
  echo "Порт $PORT занят." >&2
  exit 2
fi
mkdir -p .run
bin/configurator --listen "127.0.0.1:$PORT" > .run/ch2b-backend.log 2>&1 &
pid=$!
trap 'kill "$pid" 2>/dev/null; wait "$pid" 2>/dev/null || true' EXIT
for _ in $(seq 1 100); do
  curl -fs "http://127.0.0.1:$PORT/health" >/dev/null 2>&1 && break
  sleep 0.1
done
echo "== стенд: $(grep '^CONFIGURATOR_NGP_ADDR' deploy/stand-nodes.env); бакенд $(git rev-parse --short HEAD)"
set +e
# -control "": счётчик RPC есть только у поддельного NGP, на стенде число RPC не меряется.
go run ./tests/perf/treebench -backend "http://127.0.0.1:$PORT" -control "" -json .run/ch2b-bench.json
rc=$?
set -e
echo "== treebench: код выхода $rc"
echo "== журнал бакенда: построение индекса"
grep -E 'строю индекс домена|индекс домена готов|пакетное чтение видеоканалов|построение индекса' .run/ch2b-backend.log || true
