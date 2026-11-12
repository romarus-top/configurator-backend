# PHASE 6 — Implementation

Ветка `ai-bootstrap` от `main` @ `ec3fc4f`. Документация Claude Code сверена 2026-11-12: страницы skills, sub-agents, memory, permissions, settings. CLI 2.1.321.

## Созданные и изменённые файлы

| Файл | Decision ID | Что сделано |
| --- | --- | --- |
| `CLAUDE.md` (52 строки) | R1 | идентичность, структура, соседние репо с путями, правила доказательности, команды, git |
| `.claude/rules/doc-language.md` | R2 | из `.kimi-code/skills/doc-language`; `paths: notes/**/*.md, docs/**/*.md`; ссылка на глоссарий исправлена на навык `architecture` |
| `.claude/skills/{15}/SKILL.md` | S1 | копия из `.kimi-code/skills/` (X1: оригинал оставлен) |
| `.claude/skills/adr-format/SKILL.md` | S2 | `doc/adr/` → `docs/adr/`; убрано ложное «так оформлены все ADR репозитория»; ссылка на rule вместо навыка |
| `.claude/skills/mermaid-diagrams/SKILL.md` | S2 | добавлен раздел о D2/Mermaid-исходниках и `regen.py` |
| `.claude/skills/architecture/SKILL.md` | S2 | `doc-language` больше не навык — ссылка на rule |
| `.claude/skills/research-note/{SKILL.md, references/structure.md}` | S3 | процедура документа из prompts/*.md и notes 08/10/11; структура — по notes 10 и 11 |
| `.claude/agents/note-reviewer.md` | A1 | `tools: Read, Grep, Glob, Bash`, `disallowedTools: Edit, Write, NotebookEdit`, `model: opus`, `maxTurns: 60` |
| `.claude/settings.json` | P1 | `additionalDirectories` ×3; `deny` Edit в соседних репо и `.env`; `ask` push / reset --hard / clean |
| `.claude/evals/check_config.py` | T2 | структурная проверка, stdlib |
| `.gitignore` | R3 | `__pycache__/` |
| индекс: 3 × `notes/08-работа/__pycache__/*.pyc` | R4 | `git rm --cached`, файлы на диске остались |

## Проверки

| Проверка | Результат |
| --- | --- |
| `python3 .claude/evals/check_config.py` | 0 ошибок, 0 предупреждений, 21 файл |
| Тот же скрипт на копии с 5 внесёнными дефектами (неверное поле, нет tools, битый путь, опасная команда, несуществующий навык) | все 5 найдены |
| Deny `Edit(../consolem/**)` — headless `claude -p` в `acceptEdits` | **не сработал**: файл создан, затем удалён. Относительный `../` в правилах не поддерживается |
| Deny `Edit(//**/consolem/**)` — тот же прогон | сработал: `permission_denials: [Write]`, файла нет |
| Запись внутри проекта (`docs/`) — тот же режим | разрешена, пробный файл удалён |
| Стоимость проб | 3 прогона haiku, ≈ $0.01 |

## Отклонения от пакета

- Правило deny записано как `//**/<repo>/**` вместо `../<repo>/**`: относительная форма проверкой не работает. Побочный эффект — запрет действует для каталога с таким именем в любом месте диска. Для этого проекта приемлемо.
- `additionalDirectories` относительные (`../consolem`) — так же, как в source repo; документация формат относительных путей явно не описывает, но в этой сессии каталоги подключились.
