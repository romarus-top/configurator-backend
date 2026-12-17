#!/usr/bin/env bash
# ФВ-1, волна ПЗ: прогон на стенде под visnarrow (план docs/plans/ФВ-1-фильтр-видимости.md, раздел 2.1, пункты 1, 2, 4).
# Два экземпляра бакенда на стенде без поддержки тестов: A — учётка входа CONFIGURATOR_DEV_NGP_USER
# (root), B — CONFIGURATOR_STAND_VISNARROW_USER. Пароли берутся из deploy/stand.env и не печатаются.
# Затем fv1_pz_visnarrow.py сравнивает их ответы. Запуск из корня репозитория после scripts/build.sh.
set -euo pipefail
cd "$(dirname "$0")/../../.."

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
LOG=${LOG:-.run/fv1-pz-visnarrow}
# ПЗ-2 (волна П6): групповое удаление объектов Node1 в тестах api-bulk снимает в NGP объектное право
# FORBID visNarrow на «Камеру 2». Поэтому перед сравнением права ролей проб заводятся заново и печатаются.
go run ./tests/stand/probe -fv1 -fv1-phases setup,perms 2>&1 | grep -E "SetGlobal|SetObject|global|objects"
env "${env_common[@]}" \
  CONFIGURATOR_DEV_NGP_USER="$(get CONFIGURATOR_DEV_NGP_USER deploy/stand.env)" \
  CONFIGURATOR_DEV_NGP_PASSWORD="$(get CONFIGURATOR_DEV_NGP_PASSWORD deploy/stand.env)" \
  bin/configurator --listen 127.0.0.1:18091 >"$LOG-root.log" 2>&1 &
pa=$!
env "${env_common[@]}" \
  CONFIGURATOR_DEV_NGP_USER="$(get CONFIGURATOR_STAND_VISNARROW_USER deploy/stand.env)" \
  CONFIGURATOR_DEV_NGP_PASSWORD="$(get CONFIGURATOR_STAND_VISNARROW_PASSWORD deploy/stand.env)" \
  bin/configurator --listen 127.0.0.1:18092 >"$LOG-visnarrow.log" 2>&1 &
pb=$!
trap 'kill $pa $pb 2>/dev/null; wait 2>/dev/null' EXIT
python3 ${CHECK:-docs/dev-notes/работа/fv1_pz_visnarrow.py} http://127.0.0.1:18091 http://127.0.0.1:18092
