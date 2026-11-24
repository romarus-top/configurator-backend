#!/usr/bin/env bash
set -euo pipefail
cd /home/roman/Work/configurator-backend
S=${1:?каталог для ca.pem и журналов}
while IFS='=' read -r k v; do [[ "$k" =~ ^[A-Z_]+$ ]] && export "$k=$v"; done < <(grep -v '^\s*#' deploy/dev.env)
export CONFIGURATOR_NGP_ADDR=127.0.0.1:21209 CONFIGURATOR_NGP_CA_FILE=$S/ca.pem CONFIGURATOR_NGP_SERVER_NAME=localhost
export CONFIGURATOR_DEV_LOGIN=1 CONFIGURATOR_VISIBILITY_ALL=1 CONFIGURATOR_TEST_SUPPORT=1 CONFIGURATOR_TEST_RESET_URL=http://127.0.0.1:21210
bin/fakengp --listen 127.0.0.1:21209 --control 127.0.0.1:21210 --ca-out $S/ca.pem > $S/fake.log 2>&1 & f=$!
sleep 1
bin/configurator --listen 127.0.0.1:18190 > $S/backend.log 2>&1 & c=$!
trap 'kill $c $f; wait' EXIT
for i in $(seq 100); do curl -sf -o /dev/null http://127.0.0.1:18190/ready && break; sleep 0.2; done
python3 docs/dev-notes/работа/stand_k4_page_origin.py file http://127.0.0.1:18190 ../consolem/tests
python3 docs/dev-notes/работа/stand_k4_page_origin.py http http://127.0.0.1:18190 ../consolem/tests
