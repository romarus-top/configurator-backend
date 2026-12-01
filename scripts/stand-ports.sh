# shellcheck shell=bash
# Порты стенда поддельного NGP (run2.sh, accept.sh, scenarios.sh). Подключается через source из корня репозитория.
#
# Сдвиг STAND_PORT_OFFSET прибавляется к каждому порту: так у каждого worktree Kimi свой стенд и
# приёмки не мешают друг другу (решение владельца 2026-12-02). Источник сдвига — переменная окружения,
# иначе deploy/stand-ports.env (его пишет scripts/kimi-run.sh в worktree), иначе 0 — прежние порты.
if [[ -z "${STAND_PORT_OFFSET:-}" && -f deploy/stand-ports.env ]]; then
  while IFS= read -r stand_ports_line || [[ -n "$stand_ports_line" ]]; do
    stand_ports_line=${stand_ports_line%$'\r'}
    case "$stand_ports_line" in
      STAND_PORT_OFFSET=*) STAND_PORT_OFFSET=${stand_ports_line#STAND_PORT_OFFSET=} ;;
      "" | \#*) ;;
      *)
        echo "Неизвестная строка в deploy/stand-ports.env: $stand_ports_line" >&2
        exit 2
        ;;
    esac
  done < deploy/stand-ports.env
fi
STAND_PORT_OFFSET=${STAND_PORT_OFFSET:-0}
if ! [[ "$STAND_PORT_OFFSET" =~ ^[0-9]+$ ]] || (( STAND_PORT_OFFSET > 9000 )); then
  echo "STAND_PORT_OFFSET=$STAND_PORT_OFFSET: нужно целое от 0 до 9000." >&2
  exit 2
fi
export STAND_PORT_OFFSET
export ALT_PORT=$((18080 + STAND_PORT_OFFSET))
export A_PORT=$((18081 + STAND_PORT_OFFSET))
export B_PORT=$((18082 + STAND_PORT_OFFSET))
export NGP_PORT=$((21109 + STAND_PORT_OFFSET))
export NGP_CONTROL_PORT=$((21110 + STAND_PORT_OFFSET))
export REPLICA_PORT=$((21111 + STAND_PORT_OFFSET))
export REPLICA_CONTROL_PORT=$((21112 + STAND_PORT_OFFSET))
