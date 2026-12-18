#!/usr/bin/env bash
# Показ ФВ-1 на стенде (план docs/plans/ФВ-1-фильтр-видимости.md, раздел 2.1; сценарий tests/demo/ФВ-1.md).
# Два экземпляра бакенда без поддержки тестов: A (18091) входит под root, B (18092) — под visnarrow.
# Вход разработчика (З-1) держит одного пользователя на экземпляр, поэтому пользователей два — и экземпляров два.
# Пароли берутся из deploy/stand.env и не печатаются. Запуск из корня репозитория после make build.
#   demo_fv1.sh http   — пункты 1, 2, 4 (fv1_pz_visnarrow.py) и пункт 3 (demo_fv1_live.py); по умолчанию
#   demo_fv1.sh webui  — экземпляры и две консоли: root — :8000, visnarrow — :8001; Ctrl+C — остановка
set -euo pipefail
cd "$(dirname "$0")/../../.."
mode=${1:-http}

get() { grep -m1 "^$1=" "$2" | cut -d= -f2-; }
env_common=(
  CONFIGURATOR_NGP_ADDR="$(get CONFIGURATOR_NGP_ADDR deploy/stand-nodes.env)"
  CONFIGURATOR_NGP_SERVER_NAME="$(get CONFIGURATOR_NGP_SERVER_NAME deploy/stand-nodes.env)"
  CONFIGURATOR_NGP_CA_FILE="$(get CONFIGURATOR_NGP_CA_FILE deploy/stand-nodes.env)"
  CONFIGURATOR_SYSTEM_NGP_USER="$(get CONFIGURATOR_SYSTEM_NGP_USER deploy/stand.env)"
  CONFIGURATOR_SYSTEM_NGP_PASSWORD="$(get CONFIGURATOR_SYSTEM_NGP_PASSWORD deploy/stand.env)"
  CONFIGURATOR_DEV_LOGIN=1
  CONFIGURATOR_VISIBILITY_ALL=0
)
LOG=${LOG:-.run/demo-fv1}
mkdir -p .run
go build -o .run/probe ./tests/stand/probe
# Права проб — заново перед показом: FORBID visNarrow — на «Камере 5» (П-С-183: «Камеру 2» тест api-bulk удаляет).
.run/probe -fv1 -fv1-phases setup,perms 2>&1 | grep -E "SetObject|objects"

env "${env_common[@]}" \
  CONFIGURATOR_DEV_NGP_USER="$(get CONFIGURATOR_DEV_NGP_USER deploy/stand.env)" \
  CONFIGURATOR_DEV_NGP_PASSWORD="$(get CONFIGURATOR_DEV_NGP_PASSWORD deploy/stand.env)" \
  bin/configurator --listen 127.0.0.1:18091 >"$LOG-root.log" 2>&1 &
pids=($!)
env "${env_common[@]}" \
  CONFIGURATOR_DEV_NGP_USER="$(get CONFIGURATOR_STAND_VISNARROW_USER deploy/stand.env)" \
  CONFIGURATOR_DEV_NGP_PASSWORD="$(get CONFIGURATOR_STAND_VISNARROW_PASSWORD deploy/stand.env)" \
  bin/configurator --listen 127.0.0.1:18092 >"$LOG-visnarrow.log" 2>&1 &
pids+=($!)
trap 'kill "${pids[@]}" 2>/dev/null; wait 2>/dev/null' EXIT

case "$mode" in
  http)
    python3 docs/dev-notes/работа/fv1_pz_visnarrow.py http://127.0.0.1:18091 http://127.0.0.1:18092
    python3 docs/dev-notes/работа/demo_fv1_live.py http://127.0.0.1:18091 http://127.0.0.1:18092 .run/probe
    ;;
  webui)
    python3 scripts/webui-proxy.py --backend 127.0.0.1:18091 --port 8000 >"$LOG-webui-root.log" 2>&1 &
    pids+=($!)
    python3 scripts/webui-proxy.py --backend 127.0.0.1:18092 --port 8001 >"$LOG-webui-visnarrow.log" 2>&1 &
    pids+=($!)
    echo "root — http://127.0.0.1:8000, visnarrow — http://127.0.0.1:8001; Ctrl+C — остановка"
    wait
    ;;
  *) echo "режим: http или webui" >&2; exit 2 ;;
esac
