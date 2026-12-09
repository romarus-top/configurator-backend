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
# Сессия — одна на slug (фичу). Первый запуск создаёт сессию и сохраняет её id
# в .kimi/sessions/<slug>.id. Повторный запуск с тем же slug (раунд исправлений,
# следующая задача фичи) продолжает эту сессию: Kimi видит всю прошлую историю,
# профиль агента восстанавливается сам. --new-session начинает сессию заново
# в том же worktree. --cleanup сбрасывает сессию вместе с веткой.
#
# Лог: .kimi/<slug>.jsonl, следующие раунды — .kimi/<slug>.r2.jsonl, .r3 …
# Вывод: последний ответ Kimi, git status и diff --stat worktree, в конце — блок
# состояния: код возврата, сессия, кэш, причина обрыва, перенос памяти.
#
# Роль — KIMI_AGENT: implementer (по умолчанию, реализация), researcher
# (исследователь NGP) или contract-analyst (аналитик контракта consolem).
# Правила роли: .kimi-code/agents/<роль>.md — профиль Kimi. Если есть общее для всех
# исполнителей тело роли .agents/roles/<роль>.md, профиль — только шапка, и скрипт
# склеивает шапку, тело и строку «исполнитель kimi, slug» в .kimi/agents/<slug>.md.
# Проект: .kimi-code/AGENTS.md;
# шаблон brief: scripts/kimi-brief.template.md, для исследователя —
# scripts/kimi-brief-research.template.md, для аналитика контракта —
# scripts/kimi-brief-contract.template.md. Роль задаётся при
# создании сессии и хранится в .kimi/sessions/<slug>.agent; продолжённая сессия
# сохраняет свою роль, другой KIMI_AGENT для неё — ошибка (нужен новый slug).
# Память Kimi (.kimi-code/AGENTS.md, docs/dev-notes/журнал-исполнителей.md) перед
# запуском копируется в worktree из рабочей копии репозитория, если Kimi её
# там не правил. Поэтому в diff --stat эти файлы видны и без правок Kimi.
#
# Effort сессии хранится в .kimi/sessions/<slug>.effort. В продолжённой сессии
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

REPO=$(git -C "$(dirname "$0")/.." rev-parse --show-toplevel)
PARENT=$(dirname "$REPO")
NAME=$(basename "$REPO")
SESSIONS="$REPO/.kimi/sessions"

# Соседние репозитории рядом с этим (../<имя>), которые Kimi может читать (--add-dir).
# Совпадает с таблицей «Источники фактов» в CLAUDE.md; новый источник добавляй в обе.
ADD_DIRS="consolem ngp.axxon server-vms-course"

# Процессы, у которых текущий каталог внутри worktree: kimi (запускается через
# cd "$WT"), его инструменты, go test, чужой shell. По командной строке их не найти:
# slug в ней не стоит, а kimi-run.sh со slug нашёл бы сам себя.
# Один find вместо readlink на каждый процесс: ~15 мс против ~1,5 с на 500 процессах.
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
  busy=$(procs_in "$PARENT/$NAME.kimi-$slug")
  if [[ -n "$busy" ]]; then
    echo "worktree $PARENT/$NAME.kimi-$slug занят, ничего не удалено. Процессы (pid, команда):" >&2
    echo "$busy" >&2
    echo "Дождись их или останови: kill <pid>" >&2
    exit 1
  fi
  git -C "$REPO" worktree remove --force "$PARENT/$NAME.kimi-$slug" 2>/dev/null || true
  git -C "$REPO" branch -D "kimi/$slug" 2>/dev/null || true
  rm -f "$SESSIONS/$slug.id" "$SESSIONS/$slug.effort" "$SESSIONS/$slug.agent"
  rm -rf "$REPO/.kimi/sync/$slug"
  rm -f "$REPO/.kimi/agents/$slug.md"
  echo "удалены worktree $PARENT/$NAME.kimi-$slug, ветка kimi/$slug и сессия"
  exit 0
fi

for c in jq setsid pgrep kimi; do   # без них запуск падает дальше без внятного сообщения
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

WT="$PARENT/$NAME.kimi-$slug"
SID_FILE="$SESSIONS/$slug.id"
EFF_FILE="$SESSIONS/$slug.effort"
AGENT_FILE="$SESSIONS/$slug.agent"
mkdir -p "$REPO/.kimi" "$SESSIONS"

SYNC="$REPO/.kimi/sync/$slug"
if [[ ! -d "$WT" ]]; then
  # Папку могли удалить руками: снимаем её регистрацию, иначе add откажет.
  git -C "$REPO" worktree prune
  if git -C "$REPO" show-ref --verify --quiet "refs/heads/kimi/$slug"; then
    # Ветка пережила worktree (удалён руками или без --cleanup): берём её как есть,
    # чтобы не потерять коммиты на ней. base-ref при этом не применяется.
    git -C "$REPO" worktree add -q "$WT" "kimi/$slug"
    echo "== ветка kimi/$slug уже есть: worktree создан на ней, base-ref $base не применён; начать с нуля — --cleanup $slug" >&2
  else
    git -C "$REPO" worktree add -q -b "kimi/$slug" "$WT" "$base"
  fi
  rm -f "$SID_FILE"   # сессия от удалённого worktree не продолжается
  rm -rf "$SYNC"
fi
[[ $new_session == 1 ]] && rm -f "$SID_FILE"

# Стенд приёмки в worktree (решение владельца 2026-12-02): Kimi сам гоняет make accept.
# deploy/dev.env — одноразовый, со случайным паролем: это пароль только поддельного NGP этого
# worktree, файл владельца не копируется. deploy/stand-ports.env — свой сдвиг портов стенда
# (scripts/stand-ports.sh): приёмки разных worktree и основной копии не мешают друг другу.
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
  # Сдвиг кратен 100, от 100 до 3000: порты 18180…21082 и 21209…24112 не пересекаются между worktree.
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

# Память Kimi — из рабочей копии основного репозитория, а не из base-ref:
# в worktree лежит закоммиченная, то есть устаревшая или отсутствующая версия.
# Копию переносим, только если Kimi не правил файл в worktree с прошлого переноса;
# иначе его правки ждут ревью и затирать их нельзя. Перенесённая версия
# хранится в .kimi/sync/<slug>/: с ней сравнивается файл в worktree.
mem_note=""
for f in .kimi-code/AGENTS.md docs/dev-notes/журнал-исполнителей.md; do
  [[ -f "$REPO/$f" ]] || continue
  if cmp -s "$REPO/$f" "$WT/$f"; then    # уже совпадает: это новая точка отсчёта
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
    mem_note+=" $f — НЕ перенесён: в worktree правки Kimi, сначала ревью;"
  fi
done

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

LOG="$REPO/.kimi/$slug.jsonl"
if [[ -e "$LOG" ]]; then   # прошлые раунды не затираем
  n=2
  while [[ -e "$REPO/.kimi/$slug.r$n.jsonl" ]]; do n=$((n + 1)); done
  LOG="$REPO/.kimi/$slug.r$n.jsonl"
fi

if [[ -z "$session_id" ]]; then
  # Профиль агента задаётся только при создании сессии; при продолжении
  # Kimi восстанавливает его сам и запрещает --agent-file вместе с --session.
  # Профиль и skills берём из основного репозитория: так действует текущая версия.
  profile="$REPO/.kimi-code/agents/$agent.md"
  if [[ -s "$REPO/.agents/roles/$agent.md" ]]; then
    mkdir -p "$REPO/.kimi/agents"
    { cat "$profile"; printf '\n'; cat "$REPO/.agents/roles/$agent.md"
      printf '\n## Этот запуск\nИсполнитель — `kimi`, slug — `%s`: так подписывай запись журнала.\n' "$slug"
    } >"$REPO/.kimi/agents/$slug.md"
    profile="$REPO/.kimi/agents/$slug.md"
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

# Проектные правила — .kimi-code/AGENTS.md worktree, перенесённый выше.
# --skills-dir отключает автоподхват чужих skills (~/.claude, ~/.agents).
start_ms=$(date +%s%3N)
set +e
# Kimi — в своей группе процессов (setsid): сторож снимает её целиком, вместе с
# инструментами (go test …), а не только сам kimi.
( cd "$WT" && KIMI_MODEL_THINKING_EFFORT="$effort" KIMI_CODE_TRUST_WORKSPACE=1 \
    exec setsid kimi -m "${KIMI_MODEL:-kimi-code/k3.1-pro}" \
    "${session_args[@]}" \
    --skills-dir "$REPO/.kimi-code/skills" \
    --output-format stream-json "${add_dirs[@]}" -p "$(cat "$brief")" ) >"$LOG" 2>"$LOG.err" &
kpid=$!

# Сторож вместо жёсткого таймаута. Признак жизни — рост лога stream-json (строка на
# каждое сообщение и вызов инструмента) и журнала сессии wire.jsonl. Раз в
# KIMI_HEARTBEAT секунд сторож печатает строку «== идёт». Простой дольше KIMI_IDLE —
# раунд снимается; если в группе Kimi ещё работает дочерний процесс (инструмент),
# сторож ждёт ещё KIMI_IDLE_GRACE. KIMI_TIMEOUT — общий предел от зацикливания (0 — нет).
idle_limit=${KIMI_IDLE:-1200}
grace=${KIMI_IDLE_GRACE:-600}
beat=${KIMI_HEARTBEAT:-600}
hard=${KIMI_TIMEOUT:-10800}
t0=$(date +%s)
next_beat=$((t0 + beat))
stop_reason=""
grace_noted=""
wire_live=$(wire_of "$session_id")
while kill -0 "$kpid" 2>/dev/null; do
  sleep 15
  kill -0 "$kpid" 2>/dev/null || break
  now=$(date +%s)
  last=$(stat -c %Y "$LOG" 2>/dev/null || echo "$t0")
  (( last < t0 )) && last=$t0
  if [[ -n "$wire_live" ]]; then
    lw=$(stat -c %Y "$wire_live" 2>/dev/null || echo 0)
    (( lw > last )) && last=$lw
  fi
  idle=$((now - last))
  if (( now >= next_beat )); then
    what=$(tail -n 20 "$LOG" 2>/dev/null | jq -Rr 'fromjson? | objects |
      if .tool_calls then "инструмент " + (.tool_calls[-1].function.name // "?")
      elif .role == "tool" then "ответ инструмента" else (.role // .type // "?") end' 2>/dev/null | tail -1)
    echo "== идёт: $(( (now - t0) / 60 )) мин, без новых событий $(( idle / 60 )) мин, строк лога $(wc -l <"$LOG"), последнее: ${what:-нет}"
    next_beat=$((next_beat + beat))
  fi
  if (( hard > 0 && now - t0 >= hard )); then
    stop_reason="общий предел ${hard} с (KIMI_TIMEOUT)"; break
  fi
  if (( idle >= idle_limit )); then
    children=$(pgrep -g "$kpid" 2>/dev/null | grep -vx "$kpid" | wc -l)
    if (( children > 0 && idle < idle_limit + grace )); then
      [[ -z "$grace_noted" ]] && echo "== простой $(( idle / 60 )) мин, но в группе Kimi $children дочерних процессов: жду ещё до $(( grace / 60 )) мин"
      grace_noted=1
      continue
    fi
    stop_reason="простой $(( idle / 60 )) мин без новых событий (KIMI_IDLE=${idle_limit} с)"; break
  fi
  (( idle < idle_limit )) && grace_noted=""
done
if [[ -n "$stop_reason" ]]; then
  echo "== сторож снимает раунд: $stop_reason"
  kill -TERM -- "-$kpid" 2>/dev/null
  for _ in 1 2 3 4 5 6; do kill -0 "$kpid" 2>/dev/null || break; sleep 5; done
  kill -KILL -- "-$kpid" 2>/dev/null
fi
wait "$kpid"
rc=$?
[[ -n "$stop_reason" ]] && rc=124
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
[[ -s "$LOG.err" ]] && { echo "== stderr (хвост):"; tail -5 "$LOG.err"; }
echo "== git status:"
git -C "$WT" status --short
echo "== diff --stat (относительно $base):"
git -C "$WT" add -N . 2>/dev/null || true
git -C "$WT" diff --stat "$base" || true

# Блок состояния — последним: см. шапку.
echo "== kimi rc=$rc$([[ -n "$stop_reason" ]] && echo " (СНЯТ СТОРОЖЕМ: $stop_reason)")  agent=$agent  effort=$effort  worktree=$WT  log=$LOG"
echo "== сессия: ${new_id:-${session_id:-не создана}}$([[ -n "$session_id" ]] && echo ' (продолжена)')$id_note$effort_note"
echo "== кэш: $cache_line"
if [[ -n "$turn_line" ]]; then
  echo "== раунд оборван: $turn_line"
  [[ "$turn_line" == *"usage limit"* ]] &&
    echo "  лимит квоты: другие сессии до сброса не запускай; затем продолжи этот slug коротким brief «продолжи с места остановки»"
fi
[[ -n "$mem_note" ]] && echo "== память:$mem_note"
exit $rc
}
