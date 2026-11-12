# PHASE 5 — Migration / Adaptation Analysis

## Migration Matrix (source: axxonnext.webclient @ b49031fe)

| Source artifact | Verdict | Обоснование |
| --- | --- | --- |
| 17 UI/код skills (adding-*, creating-*, fixing-bugs, refactoring, migrating-to-fsd, checking-oem, declining-e2e, recording-demo-videos, auditing-security) | DO NOT TRANSFER | capability отсутствует: в репо нет кода, стек бакенда неизвестен |
| reviewing-changes / -architecture / -performance, review-waves workflow, review hooks | DO NOT TRANSFER | нет кода и PR-процесса |
| auditing-rules | DO NOT TRANSFER сейчас | идея цикла улучшения правил переходит в раздел Continuous Improvement CLAUDE.md одной строкой; полный навык — когда накопится история ревью |
| writing-tasks | DO NOT TRANSFER сейчас | вернуться при старте разработки бакенда (проект Jira `UNKNOWN`) |
| `evals/evals.json` формат | ADAPT → T1 | Jest/vitest → headless `claude -p`; текст не копируется, только структура полей |
| guard-source-edits (идея) | REPLACE | `permissions.deny` для Edit/Write в соседних репо — проще и без кода |
| `additionalDirectories` (идея) | ADAPT → P1 | `../ngp.axxon` → три соседних репо |

Текст source artifacts не копируется ни в одном ID — лицензия `UNKNOWN` (X0 только на будущее).

## Миграция `.kimi-code/skills` (существующие артефакты проекта)

| Skill | Verdict | Что меняется |
| --- | --- | --- |
| architecture, adr-format, mermaid-diagrams, 12 доменных | TRANSFER в `.claude/skills/` | исправить dead refs (`adr-format`: каталог ADR; `mermaid-diagrams`: упомянуть D2 + `regen.py`) |
| doc-language | ADAPT → rule `.claude/rules/doc-language.md` | `architecture.mdc` → ссылка на навык `architecture`; `paths: notes/**/*.md, docs/**/*.md` |

## 5.1 Gaps

| Priority | Gap | Evidence |
| --- | --- | --- |
| Critical | Claude Code не видит ни одного проектного правила | `.claude/` нет, навыки в `.kimi-code/` |
| High | Нет CLAUDE.md: источники, их пути и ревизии, правила доказательности | каждый prompt в `prompts/` повторяет их вручную |
| High | Процедура аналитического документа не оформлена | prompt.md, pr2.md, pr3.md; `08-работа/прогресс.md`, `самопроверка.md` |
| Medium | Независимая проверка документа делается вручную другой моделью | notes 07-review-glm-5.3, 12, 13 |
| Medium | Соседние репо не защищены от правок | нет settings |
| Low | `.pyc` в git, нет `.gitignore` | `git ls-files` |
| Low | 457 устаревших путей `/home/roman/Work/Ngp` в заметках | grep; не AI-артефакт — только отмечаю |

## 5.2 Agents

**note-reviewer**

| Поле | Значение |
| --- | --- |
| Purpose | независимая проверка аналитического документа: факты, полнота, противоречия |
| Trigger | «проверь документ NN», после `research-note`, перед отправкой документа людям |
| Responsibilities | сверить каждое «подтверждено» с `путь:строка` в соседних репо; найти противоречия между разделами; найти выводы из названий вместо кода; проверить контрольные количества запуском скриптов из `notes/NN-работа/` только на чтение |
| Non-responsibilities | не правит документ; не пишет новый; не оценивает стиль (это rule doc-language) |
| Skills | нет предзагрузки |
| Tools | `Read, Grep, Glob` + `Bash` (git log/show в соседних репо, `python3` read-only скрипты) |
| Model | `opus` — нужна точность на больших C++/proto кодовых базах; fallback `sonnet` |
| Permissions | read-only; `disallowedTools: Edit, Write, NotebookEdit`; `permissionMode: default`; `maxTurns: 60` |
| Output | таблица findings: раздел, утверждение, severity, evidence `путь:строка`, вердикт (подтверждено / опровергнуто / нет доказательства) |

## 5.3 Commands

Отдельных нет. `research-note` вызывается и моделью, и вручную `/research-note`.

## 5.4 Hooks

Не предлагаю. Всё нужное — permission rules (детерминированно, без кода и overhead).

## 5.5 MCP

| MCP | Purpose | Data | Read/Write | Credentials | Agents allowed | Risk | Предложение |
| --- | --- | --- | --- | --- | --- | --- | --- |
| bitbucket (user) | PR, код NGP | Bitbucket AxxonSoft | **RW** | token в `~/.claude.json` | основная сессия | merge/delete по ошибке | вне scope; рекомендую вам `BITBUCKET_READ_ONLY=true` или `ask` на write-инструменты |
| mcp-atlassian (user) | Jira | Jira AxxonSoft | RW | PAT | основная сессия | create/delete задач | вне scope; рекомендую `ask` для `jira_delete_issue` |
| проектный `.mcp.json` | — | — | — | — | — | — | не нужен |

## 5.6 Model Strategy

| Task | Model | Reason | Fallback | Cost sensitivity |
| --- | --- | --- | --- | --- |
| основная сессия, написание документов | выбор пользователя | — | — | — |
| note-reviewer | opus | проверка фактов в больших репо, ложное «подтверждено» дорого | sonnet | средняя |
| eval-прогоны T1 | sonnet | проверяется триггер, не глубина | haiku | высокая |

## 5.7 Permission Matrix

| Agent | Read | Write | Bash | Git | Network | MCP | Secrets | Механизм |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| основная сессия | репо + 3 соседних | только этот репо | да | push/reset --hard/clean/force — ask | как сейчас | user-level | deny `Read(**/.env*)` | `settings.json` deny/ask, `additionalDirectories` |
| note-reviewer | репо + 3 соседних | нет | read-only команды (инструкция) | log/show/diff | нет | нет | нет | frontmatter `tools`, `disallowedTools`; Bash ограничен инструкцией — **не enforcement**, см. Risks |
