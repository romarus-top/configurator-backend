#!/usr/bin/env bash
# Запуск Kimi Code (K3.1 Pro, effort high) на задаче реализации в отдельном git worktree.
#
#   scripts/kimi-run.sh <slug> <brief.md> [base-ref]   — создать worktree, запустить Kimi
#   scripts/kimi-run.sh --cleanup <slug>               — удалить worktree и ветку kimi/<slug>
#
# Worktree: ../configurator-backend.kimi-<slug> (та же глубина, что у репозитория,
# поэтому пути ../consolem, ../ngp.axxon, ../server-vms-course работают как есть).
# Ветка: kimi/<slug> от base-ref (по умолчанию HEAD). Kimi не коммитит.
# Лог: .kimi/<slug>.jsonl в основном репозитории (в .gitignore).
# Вывод: код возврата, последний ответ Kimi, git status и diff --stat worktree.
#
# Правила роли: .kimi-code/agents/implementer.md; проект: .kimi-code/AGENTS.md;
# шаблон brief: scripts/kimi-brief.template.md.
# Переменные: KIMI_TIMEOUT (сек, по умолчанию 600), KIMI_MODEL (kimi-code/k3.1-pro),
#             KIMI_EFFORT (high).
set -euo pipefail

REPO=$(git -C "$(dirname "$0")/.." rev-parse --show-toplevel)
PARENT=$(dirname "$REPO")
NAME=$(basename "$REPO")

if [[ "${1:-}" == "--cleanup" ]]; then
  slug=${2:?slug}
  git -C "$REPO" worktree remove --force "$PARENT/$NAME.kimi-$slug" 2>/dev/null || true
  git -C "$REPO" branch -D "kimi/$slug" 2>/dev/null || true
  echo "удалены worktree $PARENT/$NAME.kimi-$slug и ветка kimi/$slug"
  exit 0
fi

slug=${1:?"usage: $0 <slug> <brief.md> [base-ref]"}
brief=${2:?brief file}
base=${3:-HEAD}
[[ "$slug" =~ ^[a-z0-9][a-z0-9-]*$ ]] || { echo "slug: только a-z0-9-" >&2; exit 2; }
[[ -s "$brief" ]] || { echo "brief пуст или не найден: $brief" >&2; exit 2; }
brief=$(readlink -f "$brief")

WT="$PARENT/$NAME.kimi-$slug"
LOG="$REPO/.kimi/$slug.jsonl"
mkdir -p "$REPO/.kimi"

if [[ ! -d "$WT" ]]; then
  git -C "$REPO" worktree add -q -b "kimi/$slug" "$WT" "$base"
fi

add_dirs=()
for d in consolem ngp.axxon server-vms-course; do
  [[ -d "$PARENT/$d" ]] && add_dirs+=(--add-dir "$PARENT/$d")
done

# Постоянные правила роли — в профиле .kimi-code/agents/implementer.md,
# проектные — в .kimi-code/AGENTS.md (читается из worktree, нужен коммит).
# Профиль и skills берём из основного репозитория: так действует текущая версия.
# --skills-dir отключает автоподхват чужих skills (~/.claude, ~/.agents).
set +e
( cd "$WT" && KIMI_MODEL_THINKING_EFFORT="${KIMI_EFFORT:-high}" \
    timeout "${KIMI_TIMEOUT:-600}" kimi -m "${KIMI_MODEL:-kimi-code/k3.1-pro}" \
    --agent-file "$REPO/.kimi-code/agents/implementer.md" \
    --skills-dir "$REPO/.kimi-code/skills" \
    --output-format stream-json "${add_dirs[@]}" -p "$(cat "$brief")" ) >"$LOG" 2>"$LOG.err"
rc=$?
set -e

echo "== kimi rc=$rc$([[ $rc == 124 ]] && echo ' (ТАЙМАУТ)')  worktree=$WT  log=$LOG"
echo "== ответ Kimi:"
jq -rs '[.[] | select(.role=="assistant" and (.content|type)=="string" and .content!="")] | last | .content // "(нет ответа)"' "$LOG" 2>/dev/null \
  || echo "(лог не разобран; см. $LOG и $LOG.err)"
[[ -s "$LOG.err" ]] && { echo "== stderr (хвост):"; tail -5 "$LOG.err"; }
echo "== git status:"
git -C "$WT" status --short
echo "== diff --stat (относительно $base):"
git -C "$WT" add -N . 2>/dev/null || true
git -C "$WT" diff --stat "$base"
exit $rc
