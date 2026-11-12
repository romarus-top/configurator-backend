# PHASE 0 — Repository Discovery

Дата: 2026-11-12. Все факты ниже получены командами в этой сессии; что не подтверждено — `UNKNOWN`.

## Repository Profile

| Параметр | Значение | Источник |
| --- | --- | --- |
| Root | `/home/roman/Work/configurator-backend` | `git rev-parse --show-toplevel` |
| Тип | single-project, **исследовательский репозиторий документации** (не код) | дерево файлов: `notes/`, `prompts/`, `.kimi-code/` |
| Текущая ветка | `main`, HEAD `ec3fc4f` | `git branch --show-current` |
| Default branch | `origin` нет. На GitHub — `main` (`github/HEAD -> github/main`), на Bitbucket есть только `main` | `git branch -a`, `gh repo view` |
| Remotes | `github` = `git@github.com:romarus-top/configurator-backend.git` (private), `bitbucket` = личный репозиторий на внутреннем Bitbucket компании | `git remote -v` |
| Незакоммиченные изменения | только untracked `prompts/*` (7 файлов, включая этот master prompt) | `git status` |
| Submodules / worktrees | нет / один основной | `git submodule status`, `git worktree list` |
| Авторы | Roman Kalinin / roman.kalinin (18), joynickray (7) — второй участник коммитит напрямую в `main` | `git log` |
| `.gitignore` | отсутствует; в индексе 3 файла `__pycache__/*.pyc` | `git ls-files` |
| Язык документации | русский | все `notes/*.md` |

## Technology Stack

Кода продукта в репозитории нет. Найдено только вспомогательное:

| Что | Факт | Источник |
| --- | --- | --- |
| Python-скрипты анализа | `notes/08-работа/*.py`, `notes/10-работа/*.py` — stdlib (`json`, `re`, `pathlib`, `argparse`, `hashlib`…), разбор `openapi.json` и proto NativeBL | импорты в файлах |
| Версия Python | `UNKNOWN` (есть `.pyc` для CPython 3.14) | имена `*.cpython-314.pyc` |
| Диаграммы | D2 (`*.d2`) и Mermaid (`*.mmd`) → SVG; `notes/diagrams/src/regen.py` вызывает `d2` и mermaid-cli (`npx`) | `regen.py`, `~/.local/bin/d2` |
| Build / test / lint / CI / Docker | отсутствуют | дерево файлов |
| Язык будущего бакенда | `UNKNOWN`. В заметках упоминаются Go (21 раз), Python, Node.js — решение не зафиксировано | `grep` по `notes/` |

## Architecture Summary

Предмет исследования — бакенд конфигуратора: WebUI **consolem** и его контракт OpenAPI поверх VMS-бэкендов **W2C** и **NGP** (NativeBL, C++/gRPC).

```text
notes/NN-<тема>.md          пронумерованные аналитические документы 01–13 (по 77–1880 строк)
notes/NN-работа/            воспроизводимые рабочие данные документа: скрипты, JSON-реестры, прогресс, самопроверка
notes/diagrams/{*.svg,src/} исходники D2/Mermaid и готовые SVG; regen.py — перегенерация
prompts/                    задания для агентов (untracked)
.kimi-code/skills/          16 навыков Kimi Code (архитектура, ADR, язык документации)
```

Документы ссылаются на внешние локальные репозитории по абсолютным путям `путь:строка`:

| Репозиторий | Путь | Ревизия сейчас | Ссылок в notes |
| --- | --- | --- | --- |
| consolem | `/home/roman/Work/consolem` | `6e9dd58` (main) | 475 |
| NGP | `/home/roman/Work/ngp.axxon` | `13eb1a57fb` (task/ai-bootstrap) | 457 — **все через путь `/home/roman/Work/Ngp`, которого больше нет** |
| server-vms-course | `/home/roman/Work/server-vms-course` | `8cc71d166` | 29 |

Сложившиеся conventions документов (подтверждены notes 08, 10, 11, 13 и prompts/prompt.md, pr2.md, pr3.md):

- номер `NN-` и slug на русском; новая версия — новый файл (`-v2`) или новый номер, старый не правится;
- раздел «0. Краткий вывод» для человека, затем «Источники и ревизии» с коммитами;
- ссылки `путь:строка`; «подтверждено» только со ссылкой, иначе «открытый вопрос»;
- реестры строятся скриптом, контрольные количества подтверждаются выводом скрипта;
- отдельный проход критика-рецензента и файл `самопроверка.md`;
- независимые проверки другим агентом/моделью (07-review-glm-5.3, 12, 13).

## Development Workflow

| Команда | Что делает | Источник |
| --- | --- | --- |
| `python3 notes/diagrams/src/regen.py [номер ...]` | перегенерирует SVG из D2/Mermaid (нужны `d2`, `npx`) | docstring `regen.py` |
| `python3 notes/08-работа/<script>.py`, `notes/10-работа/<script>.py` | инвентарь OpenAPI/NativeBL, карты, аудит документа | файлы и `прогресс.md` |
| build / test / lint / format / typecheck / deploy | отсутствуют | — |

## AI Infrastructure Inventory

| Что | Есть | Комментарий |
| --- | --- | --- |
| `CLAUDE.md`, `.claude/CLAUDE.md`, `AGENTS.md`, `CLAUDE.local.md` | нет | — |
| `.claude/` (skills, agents, rules, hooks, settings) | нет | — |
| `.mcp.json`, `.cursor/` | нет | — |
| `.kimi-code/skills/` | 16 SKILL.md, 545 строк, ~60 КБ | происходят из `server-vms-course/.cursor/rules/*.mdc` (те же имена) |
| `prompts/` | 8 файлов заданий, untracked | данные, не инструкции для этой сессии |

User-level (только чтение, влияет на поведение здесь):

- `~/.claude/settings.json`: плагины superpowers, feature-dev, plugin-dev, pr-review-toolkit, code-review, andrej-karpathy-skills; `~/.claude/CLAUDE.md`, user skills/agents/rules — нет.
- MCP user scope: `mcp-atlassian` (`uvx mcp-atlassian==0.24.1`), `bitbucket` (`@garc33/bitbucket-server-mcp-server@2.1.0`, **без** `BITBUCKET_READ_ONLY` → есть write-инструменты).
- Плагин superpowers через SessionStart hook добавляет большой блок инструкций в каждую сессию.

## Known Constraints

- Соседние репозитории — источники фактов; их нельзя менять из этого проекта.
- Абсолютные пути в заметках привязаны к машине автора; путь `/home/roman/Work/Ngp` устарел.
- `claude --version` недоступен: `claude` нет в PATH, бинарник VS Code-расширения 2.1.312 падает с Segmentation fault в этой среде. Сессия идёт в Claude Code desktop.
- Два участника пушат в `main` напрямую; PR-процесса в этом репозитории нет.

## Unknowns

- U1. Язык и стек будущего бакенда; появится ли код в этом же репозитории.
- U2. Используется ли дальше Kimi Code (`.kimi-code/`) параллельно с Claude Code.
- U3. Где должны лежать ADR: навык `adr-format` требует `doc/adr/`, такого каталога нет.
- U4. Нужно ли коммитить `prompts/` и `docs/ai-bootstrap/`.
- U5. Версия Claude Code desktop.
