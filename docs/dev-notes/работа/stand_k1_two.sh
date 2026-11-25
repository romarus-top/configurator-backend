#!/usr/bin/env bash
# Волна К1 плана docs/plans/С-проверки-на-стенде.md, шаг 2: два экземпляра бакенда на стенде.
# ПИШЕТ в стенд: SharedKV configurator/ (история, операции, версии), поле short камер (без ChangeConfig),
# серия POST /test/reset. В конце — сброс к tests/stand/desired.json.
#   A — 127.0.0.1:18093, узел Node1, учётка CONFIGURATOR_DEV_NGP_USER (root);
#   B — 127.0.0.1:18094, узел Node2, учётка CONFIGURATOR_TEST_ACTAS_USER (root2).
# П12-13: оба правят short своих камер одновременно — доля EConflict на configurator/history.
# П-С-16: сбросы подряд через A и B по очереди, затем одновременно — схема повторов kvResetBackoff.
# Журналы: .run/k1/two-A.log, two-B.log, two-load.jsonl; разбор — stand_k1_kv.py (раздел «два экземпляра»).
set -euo pipefail
cd "$(dirname "$0")/../../.."

N=${K1_N:-60}
RESETS=${K1_RESETS:-6}
./scripts/build.sh >/dev/null
python3 scripts/stand-nodes.py >/dev/null
while IFS='=' read -r key value; do
  export "$key=$value"
done < <(grep -h '^CONFIGURATOR_\|^STAND_NODE_NODE[12]_ADDR' deploy/stand.env deploy/stand-nodes.env)
export CONFIGURATOR_DEV_LOGIN=1 CONFIGURATOR_VISIBILITY_ALL=1 CONFIGURATOR_TEST_SUPPORT=1 CONFIGURATOR_TEST_STAND=ngp
for port in 18093 18094; do
  if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
    echo "Порт $port занят." >&2
    exit 2
  fi
done
mkdir -p .run/k1
CONFIGURATOR_NGP_ADDR=$STAND_NODE_NODE1_ADDR CONFIGURATOR_NGP_SERVER_NAME=Node1 \
  bin/configurator --listen 127.0.0.1:18093 > .run/k1/two-A.log 2>&1 &
pa=$!
CONFIGURATOR_NGP_ADDR=$STAND_NODE_NODE2_ADDR CONFIGURATOR_NGP_SERVER_NAME=Node2 \
  CONFIGURATOR_DEV_NGP_USER=$CONFIGURATOR_TEST_ACTAS_USER CONFIGURATOR_DEV_NGP_PASSWORD=$CONFIGURATOR_TEST_ACTAS_PASSWORD \
  bin/configurator --listen 127.0.0.1:18094 > .run/k1/two-B.log 2>&1 &
pb=$!
trap 'kill $pa $pb 2>/dev/null; wait $pa $pb 2>/dev/null || true' EXIT
for port in 18093 18094; do
  for _ in $(seq 1 300); do
    curl -fs -o /dev/null "http://127.0.0.1:$port/ready" && break
    sleep 1
  done
done
echo "== экземпляры готовы; бакенд $(git rev-parse --short HEAD); стенд $(cat tests/stand/PIN 2>/dev/null | head -1)"
python3 docs/dev-notes/работа/stand_k1_load.py --a http://127.0.0.1:18093 --b http://127.0.0.1:18094 \
  --n "$N" --resets "$RESETS" --out .run/k1/two-load.jsonl
echo "== журнал A: EConflict на history и сброс"
grep -c 'SharedKV: EConflict' .run/k1/two-A.log || true
echo "== журнал B: EConflict на history и сброс"
grep -c 'SharedKV: EConflict' .run/k1/two-B.log || true
