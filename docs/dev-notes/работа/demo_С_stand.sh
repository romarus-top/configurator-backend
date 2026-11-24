#!/usr/bin/env bash
# Показ этапа С: два экземпляра бакенда на стенде NGP и WebUI на экземпляре А.
# А — 127.0.0.1:18081, Б — 127.0.0.1:18082, WebUI — http://127.0.0.1:8000 (прокси на А).
# Окружение — как у scripts/accept-stand.sh: учётки deploy/stand.env, узлы deploy/stand-nodes.env.
# Остановка — Ctrl+C. Пишет только .run/demo-С-{a,b,webui}.log.
set -euo pipefail
cd "$(dirname "$0")/../../.."

./scripts/build.sh
python3 scripts/stand-nodes.py
# Только ключи бакенда: в stand-nodes.env строка STAND_NODES без кавычек и не годится для «.».
while IFS='=' read -r key value; do
  export "$key=$value"
done < <(grep -h '^CONFIGURATOR_' deploy/stand.env deploy/stand-nodes.env)
export CONFIGURATOR_DEV_LOGIN=1 CONFIGURATOR_VISIBILITY_ALL=1 CONFIGURATOR_TEST_SUPPORT=1 CONFIGURATOR_TEST_STAND=ngp

for port in 18081 18082 8000; do
  if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
    echo "Порт $port занят." >&2
    exit 2
  fi
done

mkdir -p .run
pids=()
trap 'kill "${pids[@]}" 2>/dev/null; wait' EXIT
bin/configurator --listen 127.0.0.1:18081 > .run/demo-С-a.log 2>&1 & pids+=($!)
bin/configurator --listen 127.0.0.1:18082 > .run/demo-С-b.log 2>&1 & pids+=($!)
python3 scripts/webui-proxy.py --backend 127.0.0.1:18081 > .run/demo-С-webui.log 2>&1 & pids+=($!)

for url in http://127.0.0.1:18081/ready http://127.0.0.1:18082/ready; do
  for ((i = 0; i < 300; i++)); do
    curl -sf -o /dev/null "$url" && break
    sleep 1
  done
  curl -sf -o /dev/null "$url" || { echo "$url не готов за 300 с" >&2; exit 1; }
done
echo "А: http://127.0.0.1:18081 (pid ${pids[0]}), Б: http://127.0.0.1:18082 (pid ${pids[1]}), WebUI: http://127.0.0.1:8000"
wait
