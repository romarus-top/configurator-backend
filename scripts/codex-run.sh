#!/usr/bin/env bash
# Запуск Codex (OpenAI, GPT 6.2 Sol, effort medium) в роли implementer в отдельном git worktree.
# Устроен по образцу scripts/kimi-run.sh; Kimi остаётся запасным исполнителем со своими ролями.
#
#   scripts/codex-run.sh [--new-session] <slug> <brief.md> [base-ref]
#                                          — создать worktree или продолжить в нём
#   scripts/codex-run.sh --cleanup <slug>  — удалить worktree, ветку codex/<slug> и сессию
#
# Worktree: ../configurator-backend.codex-<slug> (та же глубина, что у репозитория,
# поэтому пути ../consolem, ../ngp.axxon, ../server-vms-course работают как есть).
# Ветка: codex/<slug> от base-ref (по умолчанию HEAD). Codex не коммитит.
#
# Роль одна — implementer: правила в .agents/roles/implementer.md, общие для всех
# исполнителей (Kimi берёт то же тело роли со своей шапкой профиля). Codex роль-профилей
# не знает: скрипт кладёт текст роли и строку «исполнитель codex, slug» в начало промпта
# первого раунда; продолжённая сессия (codex exec resume) помнит их из истории.
# Проектные правила: AGENTS.md в корне
# (Codex подхватывает его сам) отсылает к общей памяти .kimi-code/AGENTS.md и журналу
# docs/dev-notes/журнал-исполнителей.md — они общие с Kimi. Skills: .agents/skills —
# ссылка на .kimi-code/skills. Шаблон brief — scripts/kimi-brief.template.md.
#
# Сессия — одна на slug. Id (thread_id) сохраняется в .codex-runs/sessions/<slug>.id.
# Повторный запуск с тем же slug продолжает сессию: brief раунда исправлений —
# только замечания и приёмка. --new-session начинает сессию заново в том же worktree.
#
# Лог: .codex-runs/<slug>.jsonl (события codex exec --json), следующие раунды —
# .r2.jsonl, .r3 … Каталог в .gitignore. Вывод: последний ответ Codex, git status
# и diff --stat worktree, в конце — блок состояния (код возврата, сессия, кэш,
# причина обрыва, перенос памяти).
#
# Переменные: CODEX_MODEL (по умолчанию gpt-6.2-sol);
#             CODEX_EFFORT — low | medium | high | xhigh, по умолчанию medium. В продолжённой
#               сессии без CODEX_EFFORT берётся effort сессии (смена effort бьёт кэш);
#             CODEX_SANDBOX — workspace-write (по умолчанию: запись в worktree, кэши Go и сеть
#               включены) | danger (без песочницы, как Kimi в режиме -p: нужен для make accept,
#               если он упирается в песочницу). В danger Codex может писать и читать что угодно:
#               секреты и прод-конфиги ему не давай, пока worktree не изолирован;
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

REPO=$(git -C "$(dirname "$0")/.." rev-parse --show-toplevel)
PARENT=$(dirname "$REPO")
NAME=$(basename "$REPO")
SESSIONS="$REPO/.codex-runs/sessions"

# Процессы с текущим каталогом внутри worktree (см. kimi-run.sh).
procs_in() {
  local c p
  find /proc -mindepth 2 -maxdepth 2 -name cwd \( -lname "$1" -o -lname "$1/*" \) 2>/dev/null |
  while read -r c; do
    p=${c%/cwd}
    printf '  %s %s\n' "${p#/proc/}" "$(tr '\0' ' ' <"$p/cmdline" 2>/dev/null | cut -c1-100)"
  done
  return 0
}

if [[ "${1:-}" == "--cleanup" ]]; then
  slug=${2:?slug}
  busy=$(procs_in "$PARENT/$NAME.codex-$slug")
  if [[ -n "$busy" ]]; then
    echo "worktree $PARENT/$NAME.codex-$slug занят, ничего не удалено. Процессы (pid, команда):" >&2
    echo "$busy" >&2
    echo "Дождись их или останови: kill <pid>" >&2
    exit 1
  fi
  git -C "$REPO" worktree remove --force "$PARENT/$NAME.codex-$slug" 2>/dev/null || true
  git -C "$REPO" branch -D "codex/$slug" 2>/dev/null || true
  rm -f "$SESSIONS/$slug.id" "$SESSIONS/$slug.effort"
  rm -rf "$REPO/.codex-runs/sync/$slug"
  echo "удалены worktree $PARENT/$NAME.codex-$slug, ветка codex/$slug и сессия"
  exit 0
fi

for c in jq setsid pgrep codex go; do
  command -v "$c" >/dev/null || { echo "нужен $c в PATH" >&2; exit 3; }
done

new_session=0
if [[ "${1:-}" == "--new-session" ]]; then
  new_session=1
  shift
fi

slug=${1:?"usage: $0 [--new-session] <slug> <brief.md> [base-ref]"}
brief=${2:?brief file}
base=${3:-HEAD}
[[ "$slug" =~ ^[a-z0-9][a-z0-9-]*$ ]] || { echo "slug: только a-z0-9-" >&2; exit 2; }
[[ -s "$brief" ]] || { echo "brief пуст или не найден: $brief" >&2; exit 2; }
brief=$(readlink -f "$brief")
ROLE="$REPO/.agents/roles/implementer.md"
[[ -s "$ROLE" ]] || { echo "нет роли $ROLE" >&2; exit 2; }

WT="$PARENT/$NAME.codex-$slug"
SID_FILE="$SESSIONS/$slug.id"
EFF_FILE="$SESSIONS/$slug.effort"
mkdir -p "$REPO/.codex-runs" "$SESSIONS"

SYNC="$REPO/.codex-runs/sync/$slug"
if [[ ! -d "$WT" ]]; then
  git -C "$REPO" worktree prune
  if git -C "$REPO" show-ref --verify --quiet "refs/heads/codex/$slug"; then
    git -C "$REPO" worktree add -q "$WT" "codex/$slug"
    echo "== ветка codex/$slug уже есть: worktree создан на ней, base-ref $base не применён; начать с нуля — --cleanup $slug" >&2
  else
    git -C "$REPO" worktree add -q -b "codex/$slug" "$WT" "$base"
  fi
  rm -f "$SID_FILE"
  rm -rf "$SYNC"
fi
[[ $new_session == 1 ]] && rm -f "$SID_FILE"

# Стенд приёмки в worktree — как у Kimi (решение владельца 2026-12-02): одноразовый
# deploy/dev.env со случайным паролем и свой сдвиг портов. Сдвиги не должны
# пересекаться ни между worktree Codex, ни с worktree Kimi.
if [[ ! -f "$WT/deploy/dev.env" ]]; then
  dev_password=$(od -An -tx1 -N16 /dev/urandom | tr -d ' \n')
  (umask 077 && printf 'FAKENGP_PASSWORD=%s\nCONFIGURATOR_DEV_NGP_USER=root\nCONFIGURATOR_DEV_NGP_PASSWORD=%s\n' \
    "$dev_password" "$dev_password" >"$WT/deploy/dev.env")
  unset dev_password
fi
if [[ ! -f "$WT/deploy/stand-ports.env" ]]; then
  taken=" 0 "
  for other in "$PARENT/$NAME".kimi-*/deploy/stand-ports.env "$PARENT/$NAME".codex-*/deploy/stand-ports.env; do
    [[ -f "$other" && "$other" != "$WT/deploy/stand-ports.env" ]] || continue
    taken+="$(sed -n 's/^STAND_PORT_OFFSET=//p' "$other") "
  done
  start=$(( $(printf '%s' "$slug" | cksum | cut -d' ' -f1) % 30 ))
  offset=""
  for ((k = 0; k < 30; k++)); do
    candidate=$(( (start + k) % 30 * 100 + 100 ))
    if [[ "$taken" != *" $candidate "* ]]; then offset=$candidate; break; fi
  done
  [[ -n "$offset" ]] || { echo "свободного сдвига портов стенда нет" >&2; exit 2; }
  printf 'STAND_PORT_OFFSET=%s\n' "$offset" >"$WT/deploy/stand-ports.env"
fi
echo "== стенд приёмки: $(cat "$WT/deploy/stand-ports.env"), одноразовый deploy/dev.env" >&2

# Файлы инструкций и память — из рабочей копии основного репозитория (в worktree лежит
# закоммиченная версия, возможно устаревшая). Копируем, только если исполнитель не правил
# файл в worktree с прошлого переноса: иначе его правки ждут ревью.
mem_note=""
# Роль сюда не входит: скрипт читает её из основного репозитория ($ROLE).
for f in AGENTS.md .kimi-code/AGENTS.md docs/dev-notes/журнал-исполнителей.md; do
  [[ -f "$REPO/$f" ]] || continue
  if cmp -s "$REPO/$f" "$WT/$f"; then
    mkdir -p "$(dirname "$SYNC/$f")"; cp "$REPO/$f" "$SYNC/$f"
    continue
  fi
  if [[ -f "$SYNC/$f" ]]; then
    untouched=$(cmp -s "$SYNC/$f" "$WT/$f" && echo 1 || true)
  elif [[ -f "$WT/$f" ]]; then
    untouched=$(git -C "$WT" show "HEAD:$f" 2>/dev/null | cmp -s - "$WT/$f" && echo 1 || true)
  else
    untouched=1
  fi
  if [[ -n "$untouched" ]]; then
    mkdir -p "$(dirname "$WT/$f")" "$(dirname "$SYNC/$f")"
    cp "$REPO/$f" "$WT/$f"; cp "$REPO/$f" "$SYNC/$f"
    mem_note+=" $f — перенесён из рабочей копии;"
  else
    mem_note+=" $f — НЕ перенесён: в worktree правки Codex, сначала ревью;"
  fi
done
# Ссылка skills для Codex: в worktree от HEAD её может ещё не быть (не закоммичена).
if [[ ! -e "$WT/.agents/skills" ]]; then
  mkdir -p "$WT/.agents" && ln -s ../.kimi-code/skills "$WT/.agents/skills"
fi

session_id=""
[[ -s "$SID_FILE" ]] && session_id=$(<"$SID_FILE")
session_effort=""
[[ -n "$session_id" && -s "$EFF_FILE" ]] && session_effort=$(<"$EFF_FILE")

effort=${CODEX_EFFORT:-${session_effort:-medium}}
[[ "$effort" =~ ^(low|medium|high|xhigh)$ ]] || { echo "CODEX_EFFORT: low, medium, high или xhigh" >&2; exit 2; }
effort_note=""
if [[ -n "$session_effort" && "$effort" != "$session_effort" ]]; then
  effort_note="  ВНИМАНИЕ: effort сменён $session_effort → $effort в продолжённой сессии, кэш истории может пропасть"
  echo "==$effort_note" >&2
fi

sandbox=${CODEX_SANDBOX:-workspace-write}
case "$sandbox" in
  workspace-write)
    # Кэши Go лежат вне worktree; сеть нужна loopback-стенду и go mod download по brief.
    gocache=$(go env GOCACHE); gomod=$(go env GOMODCACHE)
    sandbox_args=(-c 'approval_policy="never"' -c 'sandbox_mode="workspace-write"'
      -c 'sandbox_workspace_write.network_access=true'
      -c "sandbox_workspace_write.writable_roots=[\"$gocache\",\"$gomod\",\"/tmp\"]") ;;
  danger)
    sandbox_args=(--dangerously-bypass-approvals-and-sandbox) ;;
  *) echo "CODEX_SANDBOX: workspace-write или danger" >&2; exit 2 ;;
esac

LOG="$REPO/.codex-runs/$slug.jsonl"
if [[ -e "$LOG" ]]; then
  n=2
  while [[ -e "$REPO/.codex-runs/$slug.r$n.jsonl" ]]; do n=$((n + 1)); done
  LOG="$REPO/.codex-runs/$slug.r$n.jsonl"
fi

# Промпт: при создании сессии — роль + brief, при продолжении — только brief.
# --ignore-user-config: без плагинов и MCP-серверов пользователя (browser, node_repl …) —
# исполнителю они не нужны; вход (auth) берётся из CODEX_HOME как обычно.
common=(--json --skip-git-repo-check --ignore-user-config
  -m "${CODEX_MODEL:-gpt-6.2-sol}" -c "model_reasoning_effort=\"$effort\"" "${sandbox_args[@]}")
if [[ -z "$session_id" ]]; then
  prompt="$(cat "$ROLE")"$'\n\n## Этот запуск\nИсполнитель — `codex`, slug — `'"$slug"$'`: так подписывай запись журнала.\n\n---\n\n# Задача (brief)\n\n'"$(cat "$brief")"
  cmd=(codex exec "${common[@]}" -C "$WT" -)
else
  prompt="$(cat "$brief")"
  cmd=(codex exec resume "${common[@]}" "$session_id" -)
fi

start_ms=$(date +%s%3N)
set +e
# Codex — в своей группе процессов (setsid): сторож снимает её целиком вместе с инструментами.
( cd "$WT" && printf '%s' "$prompt" | exec setsid "${cmd[@]}" ) >"$LOG" 2>"$LOG.err" &
cpid=$!

idle_limit=${CODEX_IDLE:-1200}
grace=${CODEX_IDLE_GRACE:-600}
beat=${CODEX_HEARTBEAT:-600}
hard=${CODEX_TIMEOUT:-10800}
t0=$(date +%s)
next_beat=$((t0 + beat))
stop_reason=""
grace_noted=""
while kill -0 "$cpid" 2>/dev/null; do
  sleep 15
  kill -0 "$cpid" 2>/dev/null || break
  now=$(date +%s)
  last=$(stat -c %Y "$LOG" 2>/dev/null || echo "$t0")
  (( last < t0 )) && last=$t0
  idle=$((now - last))
  if (( now >= next_beat )); then
    what=$(tail -n 20 "$LOG" 2>/dev/null | jq -Rr 'fromjson? | objects |
      (.item.type // .type // "?") + (if .item.command then ": " + (.item.command | .[0:60]) else "" end)' 2>/dev/null | tail -1)
    echo "== идёт: $(( (now - t0) / 60 )) мин, без новых событий $(( idle / 60 )) мин, строк лога $(wc -l <"$LOG"), последнее: ${what:-нет}"
    next_beat=$((next_beat + beat))
  fi
  if (( hard > 0 && now - t0 >= hard )); then
    stop_reason="общий предел ${hard} с (CODEX_TIMEOUT)"; break
  fi
  if (( idle >= idle_limit )); then
    children=$(pgrep -g "$cpid" 2>/dev/null | grep -vx "$cpid" | wc -l)
    if (( children > 0 && idle < idle_limit + grace )); then
      [[ -z "$grace_noted" ]] && echo "== простой $(( idle / 60 )) мин, но в группе Codex $children дочерних процессов: жду ещё до $(( grace / 60 )) мин"
      grace_noted=1
      continue
    fi
    stop_reason="простой $(( idle / 60 )) мин без новых событий (CODEX_IDLE=${idle_limit} с)"; break
  fi
  (( idle < idle_limit )) && grace_noted=""
done
if [[ -n "$stop_reason" ]]; then
  echo "== сторож снимает раунд: $stop_reason"
  kill -TERM -- "-$cpid" 2>/dev/null
  for _ in 1 2 3 4 5 6; do kill -0 "$cpid" 2>/dev/null || break; sleep 5; done
  kill -KILL -- "-$cpid" 2>/dev/null
fi
wait "$cpid"
rc=$?
[[ -n "$stop_reason" ]] && rc=124
set -e

# Id сессии — {"type":"thread.started","thread_id":…} в начале потока.
new_id=$(jq -Rr 'fromjson? | objects | select(.type=="thread.started") | .thread_id' "$LOG" 2>/dev/null | head -1 || true)
if [[ -n "$new_id" && "$new_id" != "$session_id" ]]; then
  printf '%s\n' "$new_id" >"$SID_FILE"
fi
[[ -n "$new_id" || -n "$session_id" ]] && printf '%s\n' "$effort" >"$EFF_FILE"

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
[[ -s "$LOG.err" ]] && { echo "== stderr (хвост):"; tail -5 "$LOG.err"; }
echo "== git status:"
git -C "$WT" status --short
echo "== diff --stat (относительно $base):"
git -C "$WT" add -N . 2>/dev/null || true
git -C "$WT" diff --stat "$base" || true

echo "== codex rc=$rc$([[ -n "$stop_reason" ]] && echo " (СНЯТ СТОРОЖЕМ: $stop_reason)")  agent=implementer  model=${CODEX_MODEL:-gpt-6.2-sol}  effort=$effort  sandbox=$sandbox  worktree=$WT  log=$LOG"
echo "== сессия: ${new_id:-${session_id:-не создана}}$([[ -n "$session_id" ]] && echo ' (продолжена)')$effort_note"
echo "== кэш: $cache_line"
[[ -n "$turn_line" ]] && echo "== раунд оборван: $turn_line  (после устранения причины — тот же slug и короткий brief «продолжи с места остановки»)"
[[ -n "$mem_note" ]] && echo "== память:$mem_note"
exit $rc
}
