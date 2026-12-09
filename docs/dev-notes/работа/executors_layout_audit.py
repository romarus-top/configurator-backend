#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/исполнители-общая-раскладка.md.

    python3 docs/dev-notes/работа/executors_layout_audit.py > docs/dev-notes/работа/executors_layout_audit.out.txt

Считает контрольные количества раскладки исполнителей, проверяет опоры заметки
(файл:строка → ожидаемый текст) и ищет старые пути в живых файлах. Ничего не пишет.
Код возврата 1, если есть расхождения.
"""
import glob
import os
import re
import subprocess
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))))
os.chdir(ROOT)
bad = 0


def git(*a):
    return subprocess.run(["git", *a], capture_output=True, text=True, check=True).stdout


def lines(path):
    with open(path, encoding="utf-8") as f:
        return f.read().split("\n")


print("== ревизия:", git("rev-parse", "--short", "HEAD").strip(), git("branch", "--show-current").strip(),
      "| незакоммиченных файлов:", len(git("status", "--porcelain").splitlines()))

# 1. Количества
print("\n== количества")
size = lambda p: os.path.getsize(p)
print(f"AGENTS.md (ядро): {size('AGENTS.md')} байт, предел Codex 32768 — {'в пределе' if size('AGENTS.md') <= 32768 else 'ПРЕВЫШЕН'}")
print(f".agents/справочник.md: {size('.agents/справочник.md')} байт")
old_mem = git("show", "e049ba8:.kimi-code/AGENTS.md")
print(f"прежняя память .kimi-code/AGENTS.md на e049ba8: {len(old_mem.encode())} байт")
print("разделы ядра:", sum(1 for l in lines("AGENTS.md") if l.startswith("## ")),
      "| разделы справочника:", sum(1 for l in lines(".agents/справочник.md") if l.startswith("## ")))
J = "docs/dev-notes/журнал-исполнителей"
tot = 0
for f in sorted(glob.glob(J + "/20*.md")):
    heads = [l for l in lines(f) if l.startswith("### ")]
    with_exec = sum(1 for h in heads if re.match(r"### \S+ · (codex|kimi) · ", h))
    tot += len(heads)
    print(f"журнал {os.path.basename(f)}: записей {len(heads)}, с полем исполнителя {with_exec}, байт {size(f)}")
old_j = git("show", "81954b6~1:docs/dev-notes/kimi-журнал.md")
old_n = sum(1 for i, l in enumerate(old_j.split("\n")) if i > 20 and l.startswith("### "))  # строки до 21 — образец
print(f"записей в журнале всего: {tot}; в kimi-журнал.md на e049ba8: {old_n}")
print("skills в .agents/skills:", len(glob.glob(".agents/skills/*/SKILL.md")),
      "| .kimi-code/skills — ссылка на:", os.readlink(".kimi-code/skills") if os.path.islink(".kimi-code/skills") else "НЕ ссылка")
print("тела ролей .agents/roles:", sorted(os.path.basename(p) for p in glob.glob(".agents/roles/*.md")),
      "| профили Kimi .kimi-code/agents:", sorted(os.path.basename(p) for p in glob.glob(".kimi-code/agents/*.md")))
print("строк в шапке профиля Kimi implementer:", len([l for l in lines(".kimi-code/agents/implementer.md") if l]))
for rev, label in (("e049ba8", "до"), ("HEAD", "после")):
    n = {}
    for s in ("kimi-run.sh", "codex-run.sh", "agent-run-lib.sh"):
        try:
            n[s] = len(git("show", f"{rev}:scripts/{s}").splitlines())
        except subprocess.CalledProcessError:
            n[s] = 0
    print(f"строк скриптов {label} ({rev}): " + ", ".join(f"{k} {v}" for k, v in n.items()) + f"; всего {sum(n.values())}")

# 2. Опоры заметки: файл:строка → подстрока
ANCHORS = [
    ("AGENTS.md", 3, "Этот файл исполнитель получает автоматически"),
    ("AGENTS.md", 12, "Этот файл уже у тебя в контексте"),
    (".agents/справочник.md", 5, "## Заметки, важные для кода"),
    (".agents/справочник.md", 31, "## Что знать о NGP"),
    (".agents/справочник.md", 112, "## Состояние разработки"),
    (".agents/roles/implementer.md", 6, "`<исполнитель>/<задача>`"),
    (".agents/roles/implementer.md", 12, "кто бы их ни писал"),
    (".kimi-code/agents/implementer.md", 6, "${base_prompt}"),
    ("scripts/kimi-run.sh", 141, 'if [[ -s "$REPO/.agents/roles/$agent.md" ]]'),
    ("scripts/kimi-run.sh", 144, "## Этот запуск"),
    ("scripts/kimi-run.sh", 185, '--skills-dir "$REPO/.agents/skills"'),
    ("scripts/codex-run.sh", 63, 'ROLE="$REPO/.agents/roles/implementer.md"'),
    ("scripts/codex-run.sh", 108, "## Этот запуск"),
    ("scripts/codex-run.sh", 124, "agent_watch $! Codex CODEX codex_describe"),
    ("scripts/kimi-run.sh", 70, '. "$(dirname "$0")/agent-run-lib.sh"'),
    ("scripts/codex-run.sh", 50, '. "$(dirname "$0")/agent-run-lib.sh"'),
    ("scripts/agent-run-lib.sh", 16, "agent_init() {"),
    ("scripts/agent-run-lib.sh", 24, "AGENT_MEMORY_FILES=(AGENTS.md .agents/справочник.md)"),
    ("scripts/agent-run-lib.sh", 47, "agent_cleanup() {"),
    ("scripts/agent-run-lib.sh", 106, "agent_stand_env() {"),
    ("scripts/agent-run-lib.sh", 116, "flock -w 30 9"),
    ("scripts/agent-run-lib.sh", 140, "agent_sync_memory() {"),
    ("scripts/agent-run-lib.sh", 186, "agent_watch() {"),
    ("scripts/agent-run-lib.sh", 240, "agent_git_report() {"),
    ("scripts/agent-usage.py", 87, "def codex_rows(filters):"),
    (".claude/evals/check_config.py", 153, "32 * 1024"),
    ("CLAUDE.md", 63, "## Исполнители: Codex и Kimi"),
    ("CLAUDE.md", 69, "| `implementer` — реализация по карточке плана"),
    ("CLAUDE.md", 73, "### Общие правила для всех исполнителей"),
    ("CLAUDE.md", 96, "`xhigh` — сложный баг"),
    (J + "/README.md", 7, "Записи лежат по месяцам"),
    (J + "/README.md", 21, "Второе поле заголовка — исполнитель"),
    (".gitignore", 6, ".agent-runs/"),
    ("docs/dev-notes/ngp-ответы-3.3.md", 207, "`AGENTS.md:63`"),
    ("AGENTS.md", 63, "**Без состояния.**"),
    ("CLAUDE.md", 98, "Skills находит в `.agents/skills/`"),
    ("CLAUDE.md", 97, "`danger` по умолчанию"),
    ("scripts/codex-run.sh", 84, "sandbox=${CODEX_SANDBOX:-danger}"),
    ("scripts/agent-run-lib.sh", 26, 'for f in "$REPO"/docs/dev-notes/журнал-исполнителей/*.md'),
    ("scripts/agent-run-lib.sh", 98, 'if [[ $NEW_SESSION == 1 ]]; then rm -f "$SID_FILE"; fi'),
    ("scripts/agent-run-lib.sh", 115, "("),
    ("scripts/agent-run-lib.sh", 118, '"$PARENT/$NAME".*-*/deploy/stand-ports.env'),
    ("scripts/codex-run.sh", 20, "Codex находит их сам"),
    ("scripts/codex-run.sh", 107, 'if [[ -z "$session_id" ]]; then'),
    ("scripts/kimi-run.sh", 136, 'if [[ -z "$session_id" ]]; then'),
    (J + "/2026-11.md", 245, "**Свойства устройства и привязки:**"),
    (J + "/2026-11.md", 355, "**Полный размер:**"),
    (J + "/2026-11.md", 358, "**Следующей задаче:**"),
    (J + "/2026-11.md", 1110, "`tests/fakengp/{sharedkv,discovery,archive,server,control"),
    (J + "/2026-11.md", 1294, "роли пользователей"),
    ("docs/dev-notes/работа/executors_review_2026-12-09.md", 1, "# Ревью подключения Codex: 24 замечания"),
]
print("\n== опоры")
for path, n, want in ANCHORS:
    got = lines(path)[n - 1] if os.path.exists(path) and n <= len(lines(path)) else None
    ok = got is not None and want in got
    bad += not ok
    print(f"[{'ok' if ok else 'НЕТ'}] {path}:{n} ← {want}" + ("" if ok else f" | есть: {(got or '')[:80]}"))

# 3. Старые пути в живых файлах
OLD = r"kimi-журнал|\.kimi-code/AGENTS|\.codex-agents|\.codex-runs|kimi-usage\.py|kimi-brief(-research|-contract)?\.template|(?<![\w-])\.kimi/"
# Исторические файлы: архив диалогов, отчёты настройки, записи журнала, ADR и планы прошлых этапов.
HIST = ("docs/history/", "notes/", "docs/ai-bootstrap/", J + "/20", "docs/adr/", "docs/plans/1.3а-",
        "docs/dev-notes/ngp-ответы-1.3б.md", "docs/dev-notes/работа/", "docs/dev-notes/исполнители-общая-раскладка.md")
files = git("-c", "core.quotepath=off", "ls-files").splitlines()
live, hist = {}, 0
for f in files:
    if not os.path.isfile(f) or os.path.islink(f):
        continue
    try:
        s = open(f, encoding="utf-8").read()
    except (UnicodeDecodeError, OSError):
        continue
    k = len(re.findall(OLD, s))
    if not k:
        continue
    if f.startswith(HIST):
        hist += k
    else:
        live[f] = k
print("\n== старые пути")
print(f"в исторических файлах: {hist} упоминаний (не правились намеренно)")
print(f"в живых файлах: {sum(live.values())}" + "".join(f"\n  {f}: {k}" for f, k in sorted(live.items())))
# README журнала называет прежние имена журнала и памяти в исторических пояснениях (строки 7 и 25):
# ожидается ровно 3 упоминания. Любое другое живое упоминание — расхождение.
expected_live = {J + "/README.md": 3}
bad += sum(1 for f, k in live.items() if expected_live.get(f) != k)

print(f"\nИТОГ: опор {len(ANCHORS)}, расхождений {bad}")
sys.exit(1 if bad else 0)
