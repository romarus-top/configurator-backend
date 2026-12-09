# Общая часть скриптов запуска исполнителей: scripts/kimi-run.sh, scripts/codex-run.sh.
# Подключается через source; сама ничего не запускает. В скриптах остаётся только то,
# что зависит от исполнителя: роль и профиль, запуск CLI, разбор лога, сессия и кэш.
#
# Раскладка (одна на всех исполнителей):
#   worktree  ../<репозиторий>.<исполнитель>-<slug>, ветка <исполнитель>/<slug>
#   .agent-runs/<исполнитель>/            логи <slug>.jsonl, <slug>.r2.jsonl …
#   .agent-runs/<исполнитель>/sessions/   <slug>.id, .effort, .agent
#   .agent-runs/<исполнитель>/sync/<slug>/ версия памяти, перенесённая в worktree
#   .agent-runs/briefs/                   brief всех исполнителей
#   .agent-runs/stand-ports.lock          блокировка выбора сдвига портов стенда
#
# Скрипт-исполнитель вызывает agent_init <исполнитель> до всего остального.

# agent_init <исполнитель>: REPO, PARENT, NAME, EXEC, RUNS, SESSIONS, AGENT_MEMORY_FILES.
agent_init() {
  EXEC=$1
  REPO=$(git -C "$(dirname "${BASH_SOURCE[0]}")/.." rev-parse --show-toplevel)
  PARENT=$(dirname "$REPO")
  NAME=$(basename "$REPO")
  RUNS="$REPO/.agent-runs/$EXEC"
  SESSIONS="$RUNS/sessions"
  # Файлы общей памяти исполнителей: ядро, справочник и все файлы журнала (по месяцам).
  AGENT_MEMORY_FILES=(AGENTS.md .agents/справочник.md)
  local f
  for f in "$REPO"/docs/dev-notes/журнал-исполнителей/*.md; do
    [[ -f "$f" ]] && AGENT_MEMORY_FILES+=("${f#"$REPO"/}")
  done
  return 0
}

# Процессы, у которых текущий каталог внутри worktree: исполнитель (запускается через
# cd "$WT"), его инструменты, go test, чужой shell. По командной строке их не найти:
# slug в ней не стоит, а скрипт запуска со slug нашёл бы сам себя.
# Один find вместо readlink на каждый процесс: ~15 мс против ~1,5 с на 500 процессах.
agent_procs_in() {
  local c p
  find /proc -mindepth 2 -maxdepth 2 -name cwd \( -lname "$1" -o -lname "$1/*" \) 2>/dev/null |
  while read -r c; do
    p=${c%/cwd}
    printf '  %s %s\n' "${p#/proc/}" "$(tr '\0' ' ' <"$p/cmdline" 2>/dev/null | cut -c1-100)"
  done
  return 0
}

# agent_cleanup <slug>: удалить worktree, ветку, сессию, перенесённую память и профиль.
agent_cleanup() {
  local slug=$1 wt="$PARENT/$NAME.$EXEC-$1" busy
  busy=$(agent_procs_in "$wt")
  if [[ -n "$busy" ]]; then
    echo "worktree $wt занят, ничего не удалено. Процессы (pid, команда):" >&2
    echo "$busy" >&2
    echo "Дождись их или останови: kill <pid>" >&2
    return 1
  fi
  git -C "$REPO" worktree remove --force "$wt" 2>/dev/null || true
  git -C "$REPO" branch -D "$EXEC/$slug" 2>/dev/null || true
  rm -f "$SESSIONS/$slug".id "$SESSIONS/$slug".effort "$SESSIONS/$slug".agent
  rm -rf "$RUNS/sync/$slug"
  rm -f "$RUNS/agents/$slug.md"
  echo "удалены worktree $wt, ветка $EXEC/$slug и сессия"
}

# agent_args "$@": разбор [--new-session] <slug> <brief.md> [base-ref].
# Задаёт NEW_SESSION, SLUG, BRIEF (абсолютный путь), BASE.
agent_args() {
  NEW_SESSION=0
  if [[ "${1:-}" == "--new-session" ]]; then NEW_SESSION=1; shift; fi
  SLUG=${1:?"usage: $0 [--new-session] <slug> <brief.md> [base-ref]"}
  BRIEF=${2:?brief file}
  BASE=${3:-HEAD}
  [[ "$SLUG" =~ ^[a-z0-9][a-z0-9-]*$ ]] || { echo "slug: только a-z0-9-" >&2; exit 2; }
  [[ -s "$BRIEF" ]] || { echo "brief пуст или не найден: $BRIEF" >&2; exit 2; }
  BRIEF=$(readlink -f "$BRIEF")
}

# agent_worktree: создать worktree или войти в существующий. Задаёт WT, SYNC, SID_FILE.
# Новый worktree сбрасывает сессию: сессия от удалённого worktree не продолжается.
agent_worktree() {
  WT="$PARENT/$NAME.$EXEC-$SLUG"
  SYNC="$RUNS/sync/$SLUG"
  SID_FILE="$SESSIONS/$SLUG.id"
  mkdir -p "$RUNS" "$SESSIONS"
  if [[ ! -d "$WT" ]]; then
    # Папку могли удалить руками: снимаем её регистрацию, иначе add откажет.
    git -C "$REPO" worktree prune
    if git -C "$REPO" show-ref --verify --quiet "refs/heads/$EXEC/$SLUG"; then
      # Ветка пережила worktree (удалён руками или без --cleanup): берём её как есть,
      # чтобы не потерять коммиты на ней. base-ref при этом не применяется.
      git -C "$REPO" worktree add -q "$WT" "$EXEC/$SLUG"
      echo "== ветка $EXEC/$SLUG уже есть: worktree создан на ней, base-ref $BASE не применён; начать с нуля — --cleanup $SLUG" >&2
    else
      git -C "$REPO" worktree add -q -b "$EXEC/$SLUG" "$WT" "$BASE"
    fi
    rm -f "$SID_FILE"
    rm -rf "$SYNC"
  fi
  if [[ $NEW_SESSION == 1 ]]; then rm -f "$SID_FILE"; fi
}

# agent_stand_env: стенд приёмки в worktree (решение владельца 2026-12-02): исполнитель сам
# гоняет make accept. deploy/dev.env — одноразовый, со случайным паролем только поддельного
# NGP этого worktree; файл владельца не копируется. deploy/stand-ports.env — свой сдвиг портов
# стенда (scripts/stand-ports.sh), разный у всех worktree всех исполнителей. Выбор сдвига —
# под flock: два запуска одновременно иначе могли взять один сдвиг.
agent_stand_env() {
  if [[ ! -f "$WT/deploy/dev.env" ]]; then
    local dev_password
    dev_password=$(od -An -tx1 -N16 /dev/urandom | tr -d ' \n')
    (umask 077 && printf 'FAKENGP_PASSWORD=%s\nCONFIGURATOR_DEV_NGP_USER=root\nCONFIGURATOR_DEV_NGP_PASSWORD=%s\n' \
      "$dev_password" "$dev_password" >"$WT/deploy/dev.env")
  fi
  if [[ ! -f "$WT/deploy/stand-ports.env" ]]; then
    mkdir -p "$REPO/.agent-runs"
    (
      flock -w 30 9 || { echo "не дождался блокировки $REPO/.agent-runs/stand-ports.lock" >&2; exit 2; }
      local taken=" 0 " other start offset="" k candidate
      for other in "$PARENT/$NAME".*-*/deploy/stand-ports.env; do
        [[ -f "$other" && "$other" != "$WT/deploy/stand-ports.env" ]] || continue
        taken+="$(sed -n 's/^STAND_PORT_OFFSET=//p' "$other") "
      done
      # Сдвиг кратен 100, от 100 до 3000: порты 18180…21082 и 21209…24112 не пересекаются между worktree.
      start=$(( $(printf '%s' "$SLUG" | cksum | cut -d' ' -f1) % 30 ))
      for ((k = 0; k < 30; k++)); do
        candidate=$(( (start + k) % 30 * 100 + 100 ))
        if [[ "$taken" != *" $candidate "* ]]; then offset=$candidate; break; fi
      done
      [[ -n "$offset" ]] || { echo "свободного сдвига портов стенда нет" >&2; exit 2; }
      printf 'STAND_PORT_OFFSET=%s\n' "$offset" >"$WT/deploy/stand-ports.env"
    ) 9>"$REPO/.agent-runs/stand-ports.lock"
  fi
  echo "== стенд приёмки: $(cat "$WT/deploy/stand-ports.env"), одноразовый deploy/dev.env" >&2
}

# agent_sync_memory <файл …>: перенести общую память из рабочей копии основного репозитория,
# а не из base-ref: в worktree лежит закоммиченная, то есть устаревшая или отсутствующая версия.
# Файл переносится, только если исполнитель не правил его в worktree с прошлого переноса;
# иначе его правки ждут ревью и затирать их нельзя. Перенесённая версия хранится в $SYNC:
# с ней сравнивается файл в worktree. Задаёт MEM_NOTE для блока состояния.
agent_sync_memory() {
  local f untouched
  MEM_NOTE=""
  for f in "$@"; do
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
      MEM_NOTE+=" $f — перенесён из рабочей копии;"
    else
      MEM_NOTE+=" $f — НЕ перенесён: в worktree правки исполнителя, сначала ревью;"
    fi
  done
}


# agent_log_path: первый раунд — <slug>.jsonl, следующие — <slug>.r2.jsonl …; задаёт LOG.
agent_log_path() {
  LOG="$RUNS/$SLUG.jsonl"
  if [[ -e "$LOG" ]]; then   # прошлые раунды не затираем
    local n=2
    while [[ -e "$RUNS/$SLUG.r$n.jsonl" ]]; do n=$((n + 1)); done
    LOG="$RUNS/$SLUG.r$n.jsonl"
  fi
}

# agent_watch <pid> <метка> <ПРЕФИКС> <функция-описания> [файл-активности]
# Сторож вместо жёсткого таймаута. Признак жизни — рост $LOG (и файла активности, если он
# задан: у Kimi это wire.jsonl сессии). Раз в <ПРЕФИКС>_HEARTBEAT (600) с печатает «== идёт»
# с последним событием (функция-описания читает строки лога со stdin). Простой дольше
# <ПРЕФИКС>_IDLE (1200) с — раунд снимается; если в группе процесса работает дочерний
# процесс (инструмент), сторож ждёт ещё <ПРЕФИКС>_IDLE_GRACE (600). <ПРЕФИКС>_TIMEOUT
# (10800, 0 — нет) — общий предел от зацикливания. Процесс должен быть запущен через setsid:
# сторож снимает его группу целиком. Задаёт STOP_REASON и RC (124, если снял сторож).
# Вызывать под set +e.
agent_watch() {
  local pid=$1 label=$2 pfx=$3 describe=$4 extra=${5:-}
  local v
  v="${pfx}_IDLE";       local idle_limit=${!v:-1200}
  v="${pfx}_IDLE_GRACE"; local grace=${!v:-600}
  v="${pfx}_HEARTBEAT";  local beat=${!v:-600}
  v="${pfx}_TIMEOUT";    local hard=${!v:-10800}
  local t0 now last lw idle next_beat what children grace_noted=""
  t0=$(date +%s)
  next_beat=$((t0 + beat))
  STOP_REASON=""
  while kill -0 "$pid" 2>/dev/null; do
    sleep 15
    kill -0 "$pid" 2>/dev/null || break
    now=$(date +%s)
    last=$(stat -c %Y "$LOG" 2>/dev/null || echo "$t0")
    (( last < t0 )) && last=$t0
    if [[ -n "$extra" ]]; then
      lw=$(stat -c %Y "$extra" 2>/dev/null || echo 0)
      (( lw > last )) && last=$lw
    fi
    idle=$((now - last))
    if (( now >= next_beat )); then
      what=$(tail -n 20 "$LOG" 2>/dev/null | "$describe" 2>/dev/null | tail -1)
      echo "== идёт: $(( (now - t0) / 60 )) мин, без новых событий $(( idle / 60 )) мин, строк лога $(wc -l <"$LOG"), последнее: ${what:-нет}"
      next_beat=$((next_beat + beat))
    fi
    if (( hard > 0 && now - t0 >= hard )); then
      STOP_REASON="общий предел ${hard} с (${pfx}_TIMEOUT)"; break
    fi
    if (( idle >= idle_limit )); then
      children=$(pgrep -g "$pid" 2>/dev/null | grep -vx "$pid" | wc -l)
      if (( children > 0 && idle < idle_limit + grace )); then
        [[ -z "$grace_noted" ]] && echo "== простой $(( idle / 60 )) мин, но в группе $label $children дочерних процессов: жду ещё до $(( grace / 60 )) мин"
        grace_noted=1
        continue
      fi
      STOP_REASON="простой $(( idle / 60 )) мин без новых событий (${pfx}_IDLE=${idle_limit} с)"; break
    fi
    (( idle < idle_limit )) && grace_noted=""
  done
  if [[ -n "$STOP_REASON" ]]; then
    echo "== сторож снимает раунд: $STOP_REASON"
    kill -TERM -- "-$pid" 2>/dev/null
    for _ in 1 2 3 4 5 6; do kill -0 "$pid" 2>/dev/null || break; sleep 5; done
    kill -KILL -- "-$pid" 2>/dev/null
  fi
  wait "$pid"
  RC=$?
  [[ -n "$STOP_REASON" ]] && RC=124
  return 0
}

# agent_git_report: stderr исполнителя, git status и diff --stat worktree относительно base-ref.
agent_git_report() {
  [[ -s "$LOG.err" ]] && { echo "== stderr (хвост):"; tail -5 "$LOG.err"; }
  echo "== git status:"
  git -C "$WT" status --short
  echo "== diff --stat (относительно $BASE):"
  git -C "$WT" add -N . 2>/dev/null || true
  git -C "$WT" diff --stat "$BASE" || true
}
