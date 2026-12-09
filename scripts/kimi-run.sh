#!/usr/bin/env bash
# Запуск Kimi Code (K3.1 Pro) на задаче реализации или исследования в отдельном git worktree.
#
#   scripts/kimi-run.sh [--new-session] <slug> <brief.md> [base-ref]
#                                         — создать worktree или продолжить в нём
#   scripts/kimi-run.sh --cleanup <slug>  — удалить worktree, ветку kimi/<slug> и сессию
#
# Worktree: ../configurator-backend.kimi-<slug> (та же глубина, что у репозитория,
# поэтому пути ../consolem, ../ngp.axxon, ../server-vms-course работают как есть).
# Ветка: kimi/<slug> от base-ref (по умолчанию HEAD). Kimi не коммитит.
#
# Общая часть с scripts/codex-run.sh — scripts/agent-run-lib.sh: worktree, стенд приёмки
# (сдвиг портов под flock), перенос общей памяти, сторож, отчёт git. Brief кладутся
# в .agent-runs/briefs/.
#
# Сессия — одна на slug (фичу). Первый запуск создаёт сессию и сохраняет её id
# в .agent-runs/kimi/sessions/<slug>.id. Повторный запуск с тем же slug (раунд исправлений,
# следующая задача фичи) продолжает эту сессию: Kimi видит всю прошлую историю,
# профиль агента восстанавливается сам. --new-session начинает сессию заново
# в том же worktree. --cleanup сбрасывает сессию вместе с веткой.
#
# Лог: .agent-runs/kimi/<slug>.jsonl, следующие раунды — .agent-runs/kimi/<slug>.r2.jsonl, .r3 …
# Вывод: последний ответ Kimi, git status и diff --stat worktree, в конце — блок
# состояния: код возврата, сессия, кэш, причина обрыва, перенос памяти.
#
# Роль — KIMI_AGENT: implementer (по умолчанию, реализация), researcher
# (исследователь NGP) или contract-analyst (аналитик контракта consolem).
# Правила роли: .kimi-code/agents/<роль>.md — профиль Kimi. Если есть общее для всех
# исполнителей тело роли .agents/roles/<роль>.md, профиль — только шапка, и скрипт
# склеивает шапку, тело и строку «исполнитель kimi, slug» в .agent-runs/kimi/agents/<slug>.md.
# Проект: AGENTS.md в корне (ядро общей памяти, Kimi загружает его сам);
# шаблон brief: scripts/agent-brief.template.md, для исследователя —
# scripts/agent-brief-research.template.md, для аналитика контракта —
# scripts/agent-brief-contract.template.md. Роль задаётся при
# создании сессии и хранится в .agent-runs/kimi/sessions/<slug>.agent; продолжённая сессия
# сохраняет свою роль, другой KIMI_AGENT для неё — ошибка (нужен новый slug).
# Общая память (AGENTS.md, .agents/справочник.md, docs/dev-notes/журнал-исполнителей/) перед
# запуском копируется в worktree из рабочей копии репозитория, если Kimi её
# там не правил. Поэтому в diff --stat эти файлы видны и без правок Kimi.
#
# Effort сессии хранится в .agent-runs/kimi/sessions/<slug>.effort. В продолжённой сессии
# без KIMI_EFFORT берётся effort сессии, а не high: смена effort сбрасывает
# кэш целиком, кроме общего системного префикса (~11 тыс. токенов). Скрипт
# предупреждает о смене и печатает долю входных токенов из кэша.
# Без смены effort продолжение берёт историю из кэша (Kimi 2.6.2, замер
# 2026-11-16). В 2.6.1 первый запрос продолжения шёл без кэша: не откатывайся.
#
# Если раунд оборвался (лимит квоты, таймаут), скрипт печатает причину в строке
# «== раунд оборван». Продолжай тот же slug коротким brief «продолжи с места
# остановки», а не повтором исходного: исходный уже лежит в истории.
#
# Переменные: KIMI_AGENT — implementer | researcher | contract-analyst, по умолчанию implementer;
#             KIMI_EFFORT — low | high | max, по умолчанию high (выбор — CLAUDE.md);
#             KIMI_IDLE (сек, по умолчанию 1200) — простой без новых событий в логе, после
#               которого сторож снимает раунд; KIMI_IDLE_GRACE (600) — ещё столько ждать,
#               если в группе Kimi работает инструмент; KIMI_HEARTBEAT (600) — как часто
#               печатать «== идёт»; KIMI_TIMEOUT (10800, 0 — нет) — общий предел раунда;
#             KIMI_MODEL (kimi-code/k3.1-pro);
#             KIMI_ADD_DIRS — соседние репозитории для чтения, по умолчанию ADD_DIRS ниже.
#
# Блок состояния (== kimi rc, сессия, кэш, раунд оборван, память) скрипт печатает
# в конце: вызов обычно идёт через «| tail -N», и начало вывода теряется.
#
# Всё тело скрипта — одна группа { … }: bash читает её целиком до запуска.
# Иначе коммит новой версии во время раунда (он длится до 20 мин) bash дочитывает
# с середины, и отчёт обрывается (раунд p01-b9, 2026-11-14).
{
set -euo pipefail

. "$(dirname "$0")/agent-run-lib.sh"
agent_init kimi

# Соседние репозитории рядом с этим (../<имя>), которые Kimi может читать (--add-dir).
# Совпадает с таблицей «Источники фактов» в CLAUDE.md; новый источник добавляй в обе.
ADD_DIRS="consolem ngp.axxon server-vms-course"

if [[ "${1:-}" == "--cleanup" ]]; then
  agent_cleanup "${2:?slug}"
  exit $?
fi

for c in jq setsid pgrep flock kimi; do   # без них запуск падает дальше без внятного сообщения
  command -v "$c" >/dev/null || { echo "нужен $c в PATH" >&2; exit 3; }
done

agent_args "$@"
slug=$SLUG brief=$BRIEF base=$BASE

agent_worktree
EFF_FILE="$SESSIONS/$slug.effort"
AGENT_FILE="$SESSIONS/$slug.agent"
agent_stand_env
agent_sync_memory "${AGENT_MEMORY_FILES[@]}"

session_id=""
[[ -s "$SID_FILE" ]] && session_id=$(<"$SID_FILE")
session_effort=""
[[ -n "$session_id" && -s "$EFF_FILE" ]] && session_effort=$(<"$EFF_FILE")

# Роль сессии. Сессии до появления ролей без файла .agent — implementer.
session_agent=""
[[ -n "$session_id" ]] && session_agent=$( [[ -s "$AGENT_FILE" ]] && cat "$AGENT_FILE" || echo implementer )
agent=${KIMI_AGENT:-${session_agent:-implementer}}
[[ "$agent" =~ ^[a-z][a-z-]*$ && -f "$REPO/.kimi-code/agents/$agent.md" ]] || { echo "KIMI_AGENT: нет профиля .kimi-code/agents/$agent.md" >&2; exit 2; }
if [[ -n "$session_agent" && "$agent" != "$session_agent" ]]; then
  echo "KIMI_AGENT=$agent, а сессия $slug создана с ролью $session_agent: роль продолжённой сессии не меняется. Дай задаче свой slug или --new-session" >&2
  exit 2
fi

effort=${KIMI_EFFORT:-${session_effort:-high}}
[[ "$effort" =~ ^(low|high|max)$ ]] || { echo "KIMI_EFFORT: low, high или max (у k3.1-pro нет medium)" >&2; exit 2; }
effort_note=""
if [[ -n "$session_effort" && "$effort" != "$session_effort" ]]; then
  effort_note="  ВНИМАНИЕ: effort сменён $session_effort → $effort в продолжённой сессии, первый запрос пойдёт без кэша истории"
  echo "==$effort_note" >&2
fi

# Журнал сессии Kimi: в нём usage каждого запроса (inputCacheRead, inputOther).
# Всегда код 0: под set -e -o pipefail неудачный поиск не должен убивать скрипт.
wire_of() {
  local f
  [[ -n "${1:-}" ]] || return 0
  for f in "$HOME"/.kimi-code/sessions/*/"$1"/agents/main/wire.jsonl; do
    [[ -f "$f" ]] && { printf '%s\n' "$f"; break; }
  done
  return 0
}
wire_before=0
if [[ -n "$session_id" ]]; then
  w=$(wire_of "$session_id")
  [[ -n "$w" ]] && wire_before=$(wc -l <"$w")
fi

agent_log_path

if [[ -z "$session_id" ]]; then
  # Профиль агента задаётся только при создании сессии; при продолжении
  # Kimi восстанавливает его сам и запрещает --agent-file вместе с --session.
  # Профиль и skills берём из основного репозитория: так действует текущая версия.
  profile="$REPO/.kimi-code/agents/$agent.md"
  if [[ -s "$REPO/.agents/roles/$agent.md" ]]; then
    mkdir -p "$REPO/.agent-runs/kimi/agents"
    { cat "$profile"; printf '\n'; cat "$REPO/.agents/roles/$agent.md"
      printf '\n## Этот запуск\nИсполнитель — `kimi`, slug — `%s`: так подписывай запись журнала.\n' "$slug"
    } >"$REPO/.agent-runs/kimi/agents/$slug.md"
    profile="$REPO/.agent-runs/kimi/agents/$slug.md"
  fi
  session_args=(--agent-file "$profile")
else
  session_args=(--session "$session_id")
fi

# Серверы MCP пользователя (github, jira …) исполнителю не нужны, а в режиме -p
# Kimi сам одобряет их вызовы. К тому же при продолжении сессии Kimi 2.6.1
# кладёт все их инструменты в запрос (152 вместо 26), и кэш истории пропадает.
# Проектный <cwd>/.kimi-code/mcp.json заменяет записи с теми же именами целиком,
# поэтому отключаем каждый сервер полной записью с enabled: false.
# Проектный mcp.json Kimi читает только в доверенной папке, поэтому запуск идёт
# с KIMI_CODE_TRUST_WORKSPACE=1. Доверие открывает ещё проектные правила
# разрешений и каталоги из локального конфига; в worktree их нет, а в режиме -p
# Kimi и так одобряет всё сам.
mcp_off=$(cat "${KIMI_CODE_HOME:-$HOME/.kimi-code}/mcp.json" "$WT/.mcp.json" 2>/dev/null |
  jq -s '{mcpServers: ([.[] | objects | .mcpServers // {} | keys[]] | unique |
          map({key: ., value: {command: "true", enabled: false}}) | from_entries)}' 2>/dev/null || true)
[[ -n "$mcp_off" ]] && printf '%s\n' "$mcp_off" >"$WT/.kimi-code/mcp.json"

add_dirs=()
for d in ${KIMI_ADD_DIRS-$ADD_DIRS}; do
  if [[ -d "$PARENT/$d" ]]; then
    add_dirs+=(--add-dir "$PARENT/$d")
  else
    echo "== нет каталога $PARENT/$d: Kimi его не увидит" >&2
  fi
done

# Проектные правила — AGENTS.md worktree, перенесённый выше.
# --skills-dir отключает автоподхват чужих skills (~/.claude, ~/.agents).
start_ms=$(date +%s%3N)
set +e
# Kimi — в своей группе процессов (setsid): сторож снимает её целиком, вместе с
# инструментами (go test …), а не только сам kimi.
( cd "$WT" && KIMI_MODEL_THINKING_EFFORT="$effort" KIMI_CODE_TRUST_WORKSPACE=1 \
    exec setsid kimi -m "${KIMI_MODEL:-kimi-code/k3.1-pro}" \
    "${session_args[@]}" \
    --skills-dir "$REPO/.agents/skills" \
    --output-format stream-json "${add_dirs[@]}" -p "$(cat "$brief")" ) >"$LOG" 2>"$LOG.err" &
kpid=$!

# Последнее событие лога для строки «== идёт».
kimi_describe() {
  jq -Rr 'fromjson? | objects |
    if .tool_calls then "инструмент " + (.tool_calls[-1].function.name // "?")
    elif .role == "tool" then "ответ инструмента" else (.role // .type // "?") end'
}
# Сторож — agent_watch (scripts/agent-run-lib.sh): признак жизни — рост лога stream-json
# и журнала сессии wire.jsonl; KIMI_IDLE, KIMI_IDLE_GRACE, KIMI_HEARTBEAT, KIMI_TIMEOUT.
agent_watch "$kpid" Kimi KIMI kimi_describe "$(wire_of "$session_id")"
set -e

# id сессии Kimi пишет в конце потока: {"type":"session.resume_hint","session_id":…}
# Строки разбираем по одной: после таймаута последняя строка лога бывает оборвана.
new_id=$(jq -Rr 'fromjson? | select(.type=="session.resume_hint") | .session_id' "$LOG" 2>/dev/null | tail -1 || true)
# При таймауте (SIGTERM) или падении resume_hint в лог не попадает, а сессия
# на диске уже есть. Без её id следующий раунд начал бы новую сессию и потерял
# историю. Ищем новую сессию по state.json: тот же cwd, создана после старта.
id_note=""
if [[ -z "$new_id" && -z "$session_id" ]]; then
  new_id=$(for st in "$HOME"/.kimi-code/sessions/wd_*/session_*/state.json; do
      [[ -f "$st" ]] && jq -c '{id, cwd, c: (.createdAt // 0), u: (.updatedAt // .createdAt // 0)}' "$st" 2>/dev/null
    done | jq -rs --arg cwd "$WT" --argjson t "$start_ms" \
      '[.[] | select(.cwd == $cwd and .c >= $t - 1000)] | sort_by(.u) | last | .id // empty' 2>/dev/null || true)
  [[ -n "$new_id" ]] && id_note=" (id найден по state.json: resume_hint не пришёл)"
fi
if [[ -n "$new_id" ]]; then
  printf '%s\n' "$new_id" >"$SID_FILE"
  printf '%s\n' "$effort" >"$EFF_FILE"
  printf '%s\n' "$agent" >"$AGENT_FILE"
fi

# Кэш этого запуска: первый запрос показывает, взялась ли из кэша прошлая история.
cache_line="нет данных"
turn_line=""
w=$(wire_of "${new_id:-$session_id}")
if [[ -n "$w" ]]; then
  # Один запрос — одна строка {"type":"usage.record","usage":{…}}; тот же usage
  # повторяется в step.end (.event.usage), его не берём. Строки разбираем по
  # одной: после таймаута последняя бывает оборвана.
  cache_line=$(tail -n +"$((wire_before + 1))" "$w" | jq -Rrs '
    [split("\n")[] | fromjson? | objects | select(.type == "usage.record") | .usage | objects] |
    if length == 0 then "нет данных" else
      (map(.inputCacheRead // 0) | add) as $r | (map(.inputOther // 0) | add) as $o |
      "запросов \(length), из кэша \(if $r + $o > 0 then ($r * 100 / ($r + $o) | floor) else 0 end)% входа; первый запрос: кэш \(.[0].inputCacheRead // 0), без кэша \(.[0].inputOther // 0)"
    end' 2>/dev/null || true)
  [[ -n "$cache_line" ]] || cache_line="нет данных"
  # Причина обрыва: {"type":"turn.ended","reason":"failed"|"cancelled","error":{"message":…}}.
  # Лимит квоты Kimi возвращает так, и по коду возврата его не отличить.
  turn_line=$(tail -n +"$((wire_before + 1))" "$w" | jq -Rrs '
    [split("\n")[] | fromjson? | objects | select(.type == "turn.ended")] | last |
    if . == null or .reason == "completed" then empty
    else "\(.reason): \(.error.message // "без сообщения" | .[0:160])" end' 2>/dev/null || true)
fi

echo "== ответ Kimi:"
jq -Rrs '[split("\n")[] | fromjson? | objects | select(.role=="assistant" and (.content|type)=="string" and .content!="")] | last | .content // "(нет ответа)"' "$LOG" 2>/dev/null \
  || echo "(лог не разобран; см. $LOG и $LOG.err)"
agent_git_report

# Блок состояния — последним: см. шапку.
echo "== kimi rc=$RC$([[ -n "$STOP_REASON" ]] && echo " (СНЯТ СТОРОЖЕМ: $STOP_REASON)")  agent=$agent  effort=$effort  worktree=$WT  log=$LOG"
echo "== сессия: ${new_id:-${session_id:-не создана}}$([[ -n "$session_id" ]] && echo ' (продолжена)')$id_note$effort_note"
echo "== кэш: $cache_line"
if [[ -n "$turn_line" ]]; then
  echo "== раунд оборван: $turn_line"
  [[ "$turn_line" == *"usage limit"* ]] &&
    echo "  лимит квоты: другие сессии до сброса не запускай; затем продолжи этот slug коротким brief «продолжи с места остановки»"
fi
[[ -n "$MEM_NOTE" ]] && echo "== память:$MEM_NOTE"
exit $RC
}
