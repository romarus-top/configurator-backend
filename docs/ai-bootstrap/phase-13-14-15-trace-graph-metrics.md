# PHASE 13 — Traceability

## Из axxonnext.webclient (source repo)

Текст не переносился ни в один артефакт (лицензия `UNKNOWN`). Перенесены две идеи:

| Идея | Source path @ `b49031fe796c71907347a75cce952f3bbf8d1234` | License | Решение | Где теперь | Что убрано | Причина |
| --- | --- | --- | --- | --- | --- | --- |
| формат eval-кейсов | `.claude/skills/*/evals/evals.json` | UNKNOWN | ADAPT (идея) | метод в `phase-07-evaluation.md` | vitest, файлы-кейсы | T1 отклонён |
| защита соседнего репо | `.claude/hooks/guard-source-edits.mjs`, `settings.json` `additionalDirectories` | UNKNOWN | REPLACE | `.claude/settings.json` deny `Edit(//**/<repo>/**)` | Node-hook, проверки legacy/транспорта | permission rule проще и без кода |

## Из `.kimi-code/skills/` (артефакты самого проекта)

Первоисточник — `../server-vms-course/.cursor/rules/*.mdc` (последнее изменение `6ca774350`, 2026-11-08; файла лицензии нет; автор — пользователь, внутренний материал).

| Артефакт | Решение | Изменения |
| --- | --- | --- |
| 12 доменных навыков | TRANSFER | без изменений (побайтно совпадают с `.kimi-code`) |
| `architecture` | TRANSFER + правки | description с границами; «подсистема» → «сигнализация» / «компонент»; ссылка на rule вместо навыка doc-language |
| `adr-format` | TRANSFER + правки | `doc/adr/` → `docs/adr/`; убрано ложное «все ADR репозитория»; description с границей; ссылка на rule |
| `mermaid-diagrams` | TRANSFER + правки | D2 в description; раздел о `notes/diagrams/src` и ограничении `regen.py` |
| `doc-language` | ADAPT → rule | `paths`; ссылка на глоссарий навыка `architecture`; исключение для собственных имён |

Новые артефакты без источника: `research-note` (+ `references/structure.md`), `note-reviewer`, `CLAUDE.md`, `settings.json`, `check_config.py`.

# PHASE 14 — Dependency Graph

```text
CLAUDE.md ──► research-note ──► references/structure.md
   │              │──► rules/doc-language.md ──► architecture (раздел «Термины»)
   │              └──► notes/NN-работа/*.py (образцы, не запускаются агентом)
   ├──► note-reviewer (agent) ──► ../consolem, ../ngp.axxon, ../server-vms-course (read)
   ├──► architecture ──► 12 доменных навыков, mermaid-diagrams, adr-format
   │                      adr-format ──► rules/doc-language.md
   │                      mermaid-diagrams ──► notes/diagrams/src/regen.py ──► d2, npx mermaid-cli (сеть)
   ├──► .claude/evals/check_config.py
   └──► settings.json ──► additionalDirectories ×3, deny/ask
MCP: проектных нет; user-level bitbucket, mcp-atlassian — вне графа проекта.
```

| Проверка | Результат |
| --- | --- |
| orphan artifacts | нет: каждый навык достижим из CLAUDE.md или карты `architecture` |
| broken references | 0 (`check_config.py`) |
| circular dependencies | нет (rule → architecture — ссылка на раздел, не загрузка) |
| duplicated capabilities | правило про повтор команд устройству — в `resilience` и `devices-and-media` (INFO, оставлено как в источнике); `.kimi-code/` — намеренная копия (X1) |
| agents with excessive dependencies | нет: у note-reviewer нет `skills`, нет MCP |
| unused skills / commands / references | NOT MEASURED (нужны реальные сессии) |

# PHASE 15 — AI Infrastructure Metrics

| Метрика | Baseline |
| --- | --- |
| Skill trigger precision / recall | NOT MEASURED (T1 отклонён) |
| Agent success rate | NOT MEASURED |
| Workflow success rate | NOT MEASURED |
| Human intervention rate | NOT MEASURED |
| Rework rate | NOT MEASURED |
| Review defect detection (аудиторы, seeded) | 13/14 = 93 %; CRITICAL 3/3 |
| AI-generated change acceptance | NOT MEASURED |
| Average task duration / model cost | NOT MEASURED |
| Token/context overhead | CLAUDE.md 52 строки ≈ 4,6 КБ; 16 descriptions навыков ≈ 4 КБ; пустой headless-прогон $0.069 (доминирует листинг user-level плагинов) |
| Agent failure rate | NOT MEASURED |
| Структурная регрессия (`check_config.py`) | 0 ошибок; на seeded-наборе 7/14 |

## Затраты самого bootstrap

| Что | Количество |
| --- | --- |
| Subagent runs | 7: PHASE 10 — 3 аудитора + 1 verifier; PHASE 11–12 — 3 аудитора |
| Audit iterations | 1 из 3 |
| Headless `claude -p` | 5 прогонов haiku (проверка CLI и deny/allow), ≈ $0.08 |
| Tokens / cost сессии | NOT MEASURED (нет данных `/cost`) |
