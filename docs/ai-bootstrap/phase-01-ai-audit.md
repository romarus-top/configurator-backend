# PHASE 1 — Existing AI Infrastructure Audit

Дата: 2026-11-12. `/doctor prompt-audit` и `claude doctor` не запускались (CLI недоступен в PATH) — предлагаю запустить их вам, вывод добавлю как источник.

## Проектные артефакты

Все 16 навыков лежат в `.kimi-code/skills/`. **Claude Code их не загружает**: он ищет навыки только в `.claude/skills/`. Для Claude они фактически отсутствуют.

| Artifact | Purpose | Trigger | Dependencies | Scope | Owner | Problems | Status |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `architecture` | точка входа: класс системы, порядок работы, глоссарий, карта навыков | любое проектирование | 14 навыков ниже | all | Roman Kalinin | не виден Claude | UNDERUSED |
| `doc-language` | простой русский, активный залог, термины, без канцелярита | написание документации | глоссарий | all | Roman Kalinin | ссылается на `architecture.mdc` (`doc-language/SKILL.md:11`) — файла нет, глоссарий живёт в навыке `architecture` | BROKEN (dead ref) |
| `adr-format` | MADR 4, достоверность данных | ADR | `doc-language` | all | Roman Kalinin | `doc/adr/` нет; утверждение «так оформлены все ADR репозитория» (`adr-format/SKILL.md:14`) ложно для этого репо — перенесено из server-vms-course | BROKEN (dead ref) |
| `mermaid-diagrams` | компонентная + sequence диаграммы | диаграммы | — | all | Roman Kalinin | в репо фактически используются D2 + Mermaid через `regen.py`, навык о D2 молчит | ACTIVE (неполный) |
| 12 доменных: `service-boundaries`, `messaging-contracts`, `data-consistency`, `consensus-and-leadership`, `control-and-data-plane`, `sharding-and-backpressure`, `devices-and-media`, `events-and-alarms`, `recording-and-retention`, `plugins-extensibility`, `resilience`, `observability` | архитектурные правила по областям | по описанию | `architecture` | all | Roman Kalinin | не видны Claude; дублируют `server-vms-course/.cursor/rules` (копия, источник вне репо) | UNDERUSED |
| `prompts/*.md` | задания агентам (исследование, ревью, настройка MCP) | ручной запуск | соседние репо | — | Roman Kalinin | untracked; повторяющиеся требования (ссылки `путь:строка`, самопроверка, краткий вывод) не оформлены как навык | UNDERUSED |
| `notes/diagrams/src/regen.py` | перегенерация SVG | вручную | `d2`, `npx` mermaid-cli | — | — | привязан только к документу 07-v2 | ACTIVE |
| `notes/*-работа/audit_document.py` | механическая самопроверка документа | вручную | данные документа | один документ | — | одноразовый, не переиспользуется | ACTIVE |

## Специальные проверки

| Проверка | Результат |
| --- | --- |
| duplicated instructions | правила 12 доменных навыков и глоссарий скопированы из server-vms-course; внутри репо дублей нет |
| oversized CLAUDE.md | CLAUDE.md нет — каждая сессия заново изучает репозиторий |
| skills that should be rules | `doc-language` применяется ко всем `notes/*.md` — кандидат в path-scoped rule (`paths: notes/**/*.md`) |
| rules that should be skills | — |
| agents / commands / hooks / MCP проекта | нет |
| `CLAUDE.md` + `AGENTS.md` одновременно | нет ни того, ни другого |
| agents без `tools` | нет agents |
| неизвестные поля frontmatter | у всех 16 только `name`, `description` — валидно |
| dead references | `architecture.mdc`, `doc/adr/`; в заметках 457 ссылок на `/home/roman/Work/Ngp` (каталог переименован в `ngp.axxon`) — это не AI-артефакты, не правлю |

## User-level влияние

| Artifact | Наблюдение | Риск |
| --- | --- | --- |
| superpowers (SessionStart hook) | в каждую сессию инжектирует большой текст using-superpowers, требует вызывать навыки «при 1% вероятности» | расход контекста, конфликт с компактными проектными правилами |
| 6 плагинов + встроенные навыки | ~70 описаний навыков в листинге каждой сессии | расход контекста; проектные навыки конкурируют за триггер |
| MCP `bitbucket` | write-инструменты (`merge_pull_request`, `delete_branch`, …) включены, `BITBUCKET_READ_ONLY` не задан | ошибочное действие агента в Bitbucket |
| MCP `mcp-atlassian` | есть `jira_delete_issue`, `jira_create_issue` и др. | то же для Jira |

User-level конфигурацию я не меняю; рекомендации — в пакете PHASE 5 (раздел Risks).
