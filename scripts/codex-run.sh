#!/usr/bin/env bash
# Запуск Codex (OpenAI, GPT 6.2 Sol, effort medium) в роли implementer в отдельном git worktree.
# Общая часть с scripts/kimi-run.sh — scripts/agent-run-lib.sh (worktree, стенд, память, сторож).
#
#   scripts/codex-run.sh [--new-session] <slug> <brief.md> [base-ref]
#                                          — создать worktree или продолжить в нём
#   scripts/codex-run.sh --cleanup <slug>  — удалить worktree, ветку codex/<slug> и сессию
#
# Worktree: ../configurator-backend.codex-<slug> (та же глубина, что у репозитория,
# поэтому пути ../consolem, ../ngp.axxon, ../server-vms-course работают как есть).
# Ветка: codex/<slug> от base-ref (по умолчанию HEAD). Codex не коммитит.
#
# Роль — CODEX_AGENT: implementer (по умолчанию), researcher, contract-analyst; правила —
# в .agents/roles/<роль>.md, общие для всех исполнителей (Kimi берёт то же тело роли со
# своей шапкой профиля). Роль задаётся при создании сессии (файл <slug>.agent), другая
# роль для продолженной сессии — ошибка. Codex роль-профилей
# не знает: скрипт кладёт текст роли и строку «исполнитель codex, slug» в начало промпта
# первого раунда; продолжённая сессия (codex exec resume) помнит их из истории.
# Проектные правила: AGENTS.md в корне — ядро общей памяти исполнителей (Codex
# подхватывает его сам, не больше 32 КиБ), справочник .agents/справочник.md и журнал
# docs/dev-notes/журнал-исполнителей/ — они общие с Kimi. Skills: .agents/skills
# (Codex находит их сам; .kimi-code/skills — ссылка на них). Шаблон brief —
# scripts/agent-brief.template.md, brief кладутся в .agent-runs/briefs/.
#
# Сессия — одна на slug. Id (thread_id) сохраняется в .agent-runs/codex/sessions/<slug>.id.
# Повторный запуск с тем же slug продолжает сессию: brief раунда исправлений —
# только замечания и приёмка. --new-session начинает сессию заново в том же worktree.
#
# Лог: .agent-runs/codex/<slug>.jsonl (события codex exec --json), следующие раунды —
# .r2.jsonl, .r3 … Каталог в .gitignore. Вывод: последний ответ Codex, git status
# и diff --stat worktree, в конце — блок состояния (код возврата, сессия, кэш,
# причина обрыва, перенос памяти).
#
# Переменные: CODEX_MODEL (по умолчанию gpt-6.2-sol);
#             CODEX_EFFORT — low | medium | high | xhigh, по умолчанию medium. В продолжённой
#               сессии без CODEX_EFFORT берётся effort сессии (смена effort бьёт кэш);
#             CODEX_SANDBOX — danger (по умолчанию: unattended-исполнителю не нужны ручные
#               подтверждения) | workspace-write (запись в worktree, кэши Go и сеть включены,
#               команды за пределами разрешённых корней требуют подтверждения). В danger Codex
#               может писать и читать что угодно: секреты и прод-конфиги ему не давай, пока
#               worktree не изолирован;
#             CODEX_IDLE (1200 с) — простой без событий в логе, после которого сторож
#               снимает раунд; CODEX_IDLE_GRACE (600) — ещё столько ждать, если в группе
#               Codex работает инструмент; CODEX_HEARTBEAT (600) — как часто печатать «== идёт»;
#             CODEX_TIMEOUT (10800, 0 — нет) — общий предел раунда.
# Лимит одновременных сессий — как у Kimi (CLAUDE.md): не больше 2–3 на оба исполнителя вместе.
#
# Всё тело скрипта — одна группа { … }: bash читает её целиком до запуска
# (иначе коммит новой версии во время раунда ломает чтение, см. kimi-run.sh).
{
set -euo pipefail
. "$(dirname "$0")/agent-run-lib.sh"
agent_init codex

if [[ "${1:-}" == "--cleanup" ]]; then
  agent_cleanup "${2:?slug}"
  exit $?
fi

for c in jq setsid pgrep flock codex go; do
  command -v "$c" >/dev/null || { echo "нужен $c в PATH" >&2; exit 3; }
done

agent_args "$@"
agent_worktree
EFF_FILE="$SESSIONS/$SLUG.effort"
AGENT_FILE="$SESSIONS/$SLUG.agent"
agent_stand_env
# Роль сюда не входит: скрипт читает её из основного репозитория ($ROLE).
agent_sync_memory "${AGENT_MEMORY_FILES[@]}"

session_id=""
[[ -s "$SID_FILE" ]] && session_id=$(<"$SID_FILE")
session_effort=""
[[ -n "$session_id" && -s "$EFF_FILE" ]] && session_effort=$(<"$EFF_FILE")

# Роль сессии. Сессии до появления ролей без файла .agent — implementer.
session_agent=""
[[ -n "$session_id" ]] && session_agent=$( [[ -s "$AGENT_FILE" ]] && cat "$AGENT_FILE" || echo implementer )
agent=${CODEX_AGENT:-${session_agent:-implementer}}
ROLE="$REPO/.agents/roles/$agent.md"
[[ "$agent" =~ ^[a-z][a-z-]*$ && -s "$ROLE" ]] || { echo "CODEX_AGENT: нет роли $ROLE" >&2; exit 2; }
if [[ -n "$session_agent" && "$agent" != "$session_agent" ]]; then
  echo "CODEX_AGENT=$agent, а сессия $SLUG создана с ролью $session_agent: роль продолженной сессии не меняется. Дай задаче свой slug или --new-session" >&2
  exit 2
fi

effort=${CODEX_EFFORT:-${session_effort:-medium}}
[[ "$effort" =~ ^(low|medium|high|xhigh)$ ]] || { echo "CODEX_EFFORT: low, medium, high или xhigh" >&2; exit 2; }
effort_note=""
if [[ -n "$session_effort" && "$effort" != "$session_effort" ]]; then
  effort_note="  ВНИМАНИЕ: effort сменён $session_effort → $effort в продолжённой сессии, кэш истории может пропасть"
  echo "==$effort_note" >&2
fi

sandbox=${CODEX_SANDBOX:-danger}
case "$sandbox" in
  workspace-write)
    # Кэши Go лежат вне worktree; сеть нужна loopback-стенду и go mod download по brief.
    gocache=$(go env GOCACHE); gomod=$(go env GOMODCACHE)
    # В текущем Codex CLI approval_policy="never" несовместим с workspace-write.
    # on-request не требует подтверждения для операций внутри разрешённых корней,
    # а сетевой доступ и кэши явно разрешены ниже.
    sandbox_args=(-c 'approval_policy="on-request"' -c 'sandbox_mode="workspace-write"'
      -c 'sandbox_workspace_write.network_access=true'
      -c "sandbox_workspace_write.writable_roots=[\"$gocache\",\"$gomod\",\"/tmp\"]") ;;
  danger)
    sandbox_args=(--dangerously-bypass-approvals-and-sandbox) ;;
  *) echo "CODEX_SANDBOX: workspace-write или danger" >&2; exit 2 ;;
esac

agent_log_path

# Промпт: при создании сессии — роль, строка «Этот запуск» и brief, при продолжении — только brief.
# --ignore-user-config: без плагинов и MCP-серверов пользователя (browser, node_repl …) —
# исполнителю они не нужны; вход (auth) берётся из CODEX_HOME как обычно.
common=(--json --skip-git-repo-check --ignore-user-config
  -m "${CODEX_MODEL:-gpt-6.2-sol}" -c "model_reasoning_effort=\"$effort\"" "${sandbox_args[@]}")
if [[ -z "$session_id" ]]; then
  prompt="$(cat "$ROLE")"$'\n\n## Этот запуск\nИсполнитель — `codex`, slug — `'"$SLUG"$'`: так подписывай запись журнала.\n\n---\n\n# Задача (brief)\n\n'"$(cat "$BRIEF")"
  cmd=(codex exec "${common[@]}" -C "$WT" -)
else
  prompt="$(cat "$BRIEF")"
  cmd=(codex exec resume "${common[@]}" "$session_id" -)
fi

# Последнее событие лога для строки «== идёт».
codex_describe() {
  jq -Rr 'fromjson? | objects |
    (.item.type // .type // "?") + (if .item.command then ": " + (.item.command | .[0:60]) else "" end)'
}

set +e
# Codex — в своей группе процессов (setsid): сторож снимает её целиком вместе с инструментами.
( cd "$WT" && printf '%s' "$prompt" | exec setsid "${cmd[@]}" ) >"$LOG" 2>"$LOG.err" &
agent_watch $! Codex CODEX codex_describe
set -e

# Id сессии — {"type":"thread.started","thread_id":…} в начале потока.
new_id=$(jq -Rr 'fromjson? | objects | select(.type=="thread.started") | .thread_id' "$LOG" 2>/dev/null | head -1 || true)
if [[ -n "$new_id" && "$new_id" != "$session_id" ]]; then
  printf '%s\n' "$new_id" >"$SID_FILE"
fi
[[ -n "$new_id" || -n "$session_id" ]] && { printf '%s\n' "$effort" >"$EFF_FILE"; printf '%s\n' "$agent" >"$AGENT_FILE"; }

# Кэш и обрыв: turn.completed.usage {input_tokens, cached_input_tokens, …}; turn.failed / error.
cache_line=$(jq -Rrs '
  [split("\n")[] | fromjson? | objects | select(.type == "turn.completed") | .usage | objects] |
  if length == 0 then "нет данных" else
    (map(.input_tokens // 0) | add) as $i | (map(.cached_input_tokens // 0) | add) as $c |
    "ходов \(length), из кэша \(if $i > 0 then ($c * 100 / $i | floor) else 0 end)% входа (\($c) из \($i)), вывод \(map(.output_tokens // 0) | add)"
  end' "$LOG" 2>/dev/null || true)
[[ -n "$cache_line" ]] || cache_line="нет данных"
turn_line=$(jq -Rrs '
  [split("\n")[] | fromjson? | objects | select(.type == "turn.failed" or .type == "error")] | last |
  if . == null then empty
  else "\(.type): \(.error.message // .message // "без сообщения" | .[0:200])" end' "$LOG" 2>/dev/null || true)
# «error» с Reconnecting — промежуточные; обрывом считаем, только если ход не завершился.
if jq -Rrs '[split("\n")[] | fromjson? | objects | select(.type == "turn.completed")] | length > 0' "$LOG" 2>/dev/null | grep -qx true; then
  turn_line=""
fi

echo "== ответ Codex:"
jq -Rrs '[split("\n")[] | fromjson? | objects | select(.type=="item.completed" and .item.type=="agent_message" and (.item.text // "") != "")] | last | .item.text // "(нет ответа)"' "$LOG" 2>/dev/null \
  || echo "(лог не разобран; см. $LOG и $LOG.err)"
agent_git_report

echo "== codex rc=$RC$([[ -n "$STOP_REASON" ]] && echo " (СНЯТ СТОРОЖЕМ: $STOP_REASON)")  agent=$agent  model=${CODEX_MODEL:-gpt-6.2-sol}  effort=$effort  sandbox=$sandbox  worktree=$WT  log=$LOG"
echo "== сессия: ${new_id:-${session_id:-не создана}}$([[ -n "$session_id" ]] && echo ' (продолжена)')$effort_note"
echo "== кэш: $cache_line"
[[ -n "$turn_line" ]] && echo "== раунд оборван: $turn_line  (после устранения причины — тот же slug и короткий brief «продолжи с места остановки»)"
[[ -n "$MEM_NOTE" ]] && echo "== память:$MEM_NOTE"
exit $RC
}
