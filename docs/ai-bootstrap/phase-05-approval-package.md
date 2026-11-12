# Пакет на одобрение (после PHASE 5)

Детали — в отчётах фаз: [0](phase-00-discovery.md) · [1](phase-01-ai-audit.md) · [2](phase-02-target-architecture.md) · [3](phase-03-context.md) · [4](phase-04-source-inventory.md) · [5](phase-05-migration.md).

## 1–6. Сводка

1. **Repository Profile.** Исследовательский репозиторий на русском: 13 аналитических документов о бакенде конфигуратора (consolem OpenAPI поверх W2C/NGP), Python-скрипты анализа, диаграммы D2/Mermaid. Кода продукта, тестов, CI нет. Ветка `main`, HEAD `ec3fc4f`, remotes `github` и `bitbucket`.
2. **AI Audit.** `.claude/` нет. 16 навыков лежат в `.kimi-code/` — Claude Code их не видит. Две мёртвые ссылки (`architecture.mdc`, `doc/adr/`).
3. **Target Architecture.** CLAUDE.md + 1 rule + 15 перенесённых skills + 1 новый skill + 1 agent + `settings.json`. Hooks и проектный MCP не нужны. Инфраструктура для кода бакенда — отдельным циклом, когда появится стек.
4. **Context.** CLAUDE.md ≤ 80 строк; `doc-language` — path-scoped rule; глоссарий — в одном месте.
5. **Source Inventory.** axxonnext.webclient @ `b49031fe`: 20 skills под React/TS. Лицензия `UNKNOWN` (ISC только в package.json, файла лицензии нет).
6. **Migration Matrix.** Из источника ничего не переносится текстом. Берутся две идеи: формат evals.json (T1) и защита соседнего репо (P1, через deny вместо hook).

## Decision IDs

| ID | Action | Artifact / path | Justification (Change Governance) | Risk | Depends on |
| --- | --- | --- | --- | --- | --- |
| R1 | create | `CLAUDE.md` (≤ 80 строк) | Problem: каждая сессия заново ищет источники и правила; prompts повторяют их вручную. Existing: нет. Benefit: меньше ходов и ошибок путей. | низкий | — |
| R2 | create | `.claude/rules/doc-language.md` (`paths: notes/**/*.md, docs/**/*.md`) из `.kimi-code/skills/doc-language` с исправленной ссылкой на глоссарий | правило нужно при каждой правке документа, а не по триггеру | низкий | S1 |
| S1 | create (перенос) | `.claude/skills/{architecture, adr-format, mermaid-diagrams, 12 доменных}/SKILL.md` | Claude их не видит; содержание уже ваше и проверено | низкий | — |
| S2 | edit | в перенесённых: `adr-format` — убрать «все ADR репозитория», каталог ADR = `docs/adr/NNN-slug/` (X3); `mermaid-diagrams` — добавить D2 и `regen.py`; `architecture` — убрать `doc-language` из карты навыков (стал rule) | dead refs, неверный факт | низкий | S1, X3 |
| S3 | create | `.claude/skills/research-note/SKILL.md` + `references/structure.md` | Problem: канон документа (ревизии, инвентарь скриптом, краткий вывод, `путь:строка`, самопроверка) живёт в разрозненных prompts. Evidence: prompt.md, pr2.md, pr3.md, 08/10-работа. Complexity: 1 навык ~150 строк. | средний: может не срабатывать — проверит T1 | R1 |
| A1 | create | `.claude/agents/note-reviewer.md` | Problem: независимая проверка делается вручную другой моделью (07-review, 12, 13). Agent даёт свежий контекст и read-only tools. | средний: стоимость opus; Bash не ограничен жёстко | — |
| P1 | create | `.claude/settings.json`: `additionalDirectories` = `../consolem`, `../ngp.axxon`, `../server-vms-course`; `deny`: `Edit/Write` в этих каталогах, `Read(**/.env*)`; `ask`: `git push *`, `git reset --hard*`, `git clean *`, `git push --force*` | соседние репо — источники фактов, их случайная правка портит доказательства | низкий; `ask` на push добавит подтверждение вам | — |
| R3 | create | `.gitignore`: `__pycache__/` | `.pyc` попадают в git | нет | — |
| R4 | git rm --cached | 3 файла `notes/08-работа/__pycache__/*.pyc` | мусор в истории | нет (файлы остаются на диске) | R3 |
| T1 | create + run | `.claude/evals/triggers.json` (12 cases) и прогон | измерить precision/recall триггеров S3 и A1 | стоимость, см. п. 20; **нужен рабочий `claude` CLI — сейчас нет в PATH** | S3, A1 |
| T2 | create | `.claude/evals/check_config.py` (stdlib): frontmatter, dead refs, существование путей из CLAUDE.md и skills | дешёвая регрессия для правок правил | низкий; в CI не подключается (CI нет) | S1, R1 |
| X1 | decision | `.kimi-code/`: **a)** удалить после переноса (нет дубля) **b)** оставить для Kimi Code | дубль правил в двух местах расходится | — | S1 |
| X2 | decision | коммитить ли `prompts/` и `docs/ai-bootstrap/` | U4 | — | — |
| X3 | decision | каталог ADR: `notes/adr/NNN-slug/` (предлагаю) или другой | U3 | — | — |
| X0 | decision | лицензия axxonnext.webclient — нужна только если позже понадобится перенос текста | — | — | — |

## 7–13. Предлагаемые артефакты

- **Skills:** S1 (15 перенос), S3 `research-note`.
- **Agents:** A1 `note-reviewer` — tools `Read, Grep, Glob, Bash`, `disallowedTools: Edit, Write, NotebookEdit`, `model: opus`, `maxTurns: 60`.
- **Commands / Hooks / MCP:** нет.
- **Model Strategy, Permission Matrix:** [phase-05-migration.md](phase-05-migration.md) §5.6–5.7.

## 14. Gaps

Critical: Claude не видит правил проекта. High: нет CLAUDE.md; канон документа не оформлен. Medium: ручная независимая проверка; соседние репо не защищены. Подробно — phase-05 §5.1.

## 15. Risks

- `deny` на `Edit/Write` не мешает Bash-командам (`sed -i`, `>`) менять соседние репо. Гарантию даёт только sandbox — могу предложить отдельно.
- Ограничение `note-reviewer` на «только чтение» в Bash держится на инструкции.
- user-level: MCP bitbucket и atlassian с write-инструментами; superpowers раздувает контекст. Не меняю, рекомендую вам проверить.
- 457 ссылок `/home/roman/Work/Ngp` в заметках устарели — `note-reviewer` будет их помечать. Правка заметок вне scope bootstrap.
- Headless-прогоны (T1) невозможны без `claude` CLI в PATH.

## 16. Proposed file structure

```text
CLAUDE.md                                  R1
.gitignore                                 R3
.claude/
├── settings.json                          P1
├── rules/doc-language.md                  R2
├── skills/
│   ├── architecture/SKILL.md … (15)       S1, S2
│   └── research-note/{SKILL.md, references/structure.md}   S3
├── agents/note-reviewer.md                A1
└── evals/{triggers.json, check_config.py} T1, T2
```

## 17. Что изменится

Только файлы из п. 16, `.kimi-code/` по X1 и индекс git для 3 `.pyc` (R4).

## 18. Что НЕ изменится

`notes/**` (кроме удаления `.pyc` из индекса), `prompts/**`, соседние репозитории, user-level `~/.claude*`, MCP.

## 19. Branch

`ai-bootstrap` от `main` @ `ec3fc4f`. Untracked `prompts/` перенесутся в ветку как untracked — они не смешиваются с коммитами, пока не решён X2.

## 20. Eval run plan (PHASE 7)

- 12 cases: `research-note` 4 позитивных + 3 негативных, `note-reviewer` 3 + 2; × 2 повтора = 24 прогона.
- `claude -p … --model sonnet --max-turns 6 --max-budget-usd 0.40 --strict-mcp-config --no-session-persistence --permission-mode plan`.
- Ожидаемый максимум: 24 × $0.40 = $9.60, с запасом 30 % ≈ **$13**.
- Условие: рабочий `claude` CLI. Без него T1 — `NOT MEASURED`.

## Как ответить

`OK` — всё, с выбором для X1–X3. Или частично: `OK кроме A1`, `только R1–R3, S1–S2`.
