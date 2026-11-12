# PHASE 10 — Multi-Agent Audit

Аудиторы — временные subagents (тип Plan, read-only tools, sonnet, свежий контекст, без рассуждений автора). Файлов в `.claude/agents/` для них не создавалось. Verifier — отдельный subagent того же типа, получил 12 утверждений без доводов аудиторов.

| Аудитор | CRITICAL | MAJOR | MINOR | INFO | Всего |
| --- | --: | --: | --: | --: | --: |
| stack-auditor | 0 | 3 | 5 | 3 | 11 |
| trigger-auditor | 0 | 7 | 10 | 3 | 20 |
| security-auditor | 0 | 5 | 6 | 3 | 14 |
| verifier (12 утверждений) | CONFIRMED 8 | REFUTED 2 | PARTIAL 2 | UNVERIFIABLE 0 | |

Опровергнуто verifier'ом: `Bash(git reset --hard *)` ловит и голую команду (документация: завершающий ` *` совпадает с командой без аргументов); навыки из `permissions.additionalDirectories` **не** загружаются (только доступ к файлам; загружаются при `--add-dir` / `/add-dir`).

## Находки и решения

| # | Находка | Severity | Verifier | Решение |
| --- | --- | --- | --- | --- |
| F1 | Bash не ограничен для соседних репо (`sed -i`, `git -C ../x …`); ask не ловит `git -C . push` | MAJOR | CONFIRMED (V5) | **принят риск**; предложен P3 (sandbox) |
| F2 | note-reviewer мог запускать скрипты `notes/NN-работа/*.py` — все пишут файлы | MAJOR | PARTIAL (V6) | **исправлено** (A1): запуск скриптов запрещён, проверка по JSON-реестрам |
| F3 | Нет deny на чтение `~/.claude.json` (токены MCP) | MAJOR | CONFIRMED (V12) | предложен P2 — новый ID, нужна ваша санкция; Bash `cat` всё равно обходит |
| F4 | User MCP bitbucket/atlassian с write-инструментами без ask | MAJOR | — | вне scope; рекомендация в итоговом отчёте |
| F5 | `regen.py` молча пропускает схемы 12, 13 | MAJOR | CONFIRMED (V1) | **исправлено** в CLAUDE.md и mermaid-diagrams (описано ограничение; скрипт не трогали — код notes вне scope) |
| F6 | `.kimi-code/` названа «копией», хотя расходится намеренно | MINOR | — | **исправлено** (R1): описано, что именно расходится |
| F7 | Формула пути `Ngp` неверна | MINOR | CONFIRMED (V2) | **исправлено** в CLAUDE.md и note-reviewer |
| F8 | `structure.md` «обобщено из 10 и 11» — в 11 нет обязательных разделов | MINOR | CONFIRMED (V3) | **исправлено**: «целевая структура», ближе всего документ 10 |
| F9 | Пересечения триггеров architecture / research-note / adr-format | MAJOR | — (суждение) | **исправлено**: встречные «не для …» в architecture, adr-format, research-note, note-reviewer. Доменные навыки не меняли — остаточный риск срабатывания на анализ кода |
| F10 | mermaid-diagrams: description без D2 | MAJOR | CONFIRMED (V10) | **исправлено** |
| F11 | architecture использует «подсистема»; разные правила про «модуль» | MAJOR | CONFIRMED (V8) | **исправлено**: слова заменены; в rule добавлено исключение для собственных имён анализируемой системы |
| F12 | doc-language грузится на отчёты и рабочие файлы; research-note не ссылается на rule | MAJOR | PARTIAL (V11) | **исправлено**: `paths: notes/*.md, docs/adr/**/*.md`; research-note велит прочитать rule до начала |
| F13 | note-reviewer «после research-note» vs «предложи пользователю» | MINOR | CONFIRMED (V9) | **исправлено**: агент — только по просьбе пользователя |
| F14 | Нумерация: «следующий номер» vs практика `-v2` | MINOR | — | **исправлено** в CLAUDE.md и research-note |
| F15 | `.gitignore` без `.env*`, `settings.local.json` | MINOR | — | **исправлено** (R3) |
| F16 | Навыки соседних репо через additionalDirectories | MINOR | REFUTED (V7) | не дефект |
| F17 | `check_config.py` не видит env, allow push, пути внутри соседних репо | MINOR | — | **исправлено** (T2) |
| F18 | Внутренний хост компании → личный GitHub | MINOR | — | решение пользователя |
| F19 | `regen.py`: `npx -y` без версии mermaid-cli | MINOR | — | вне scope (код notes), в итоговом отчёте |
| F20 | Скрипты `notes/NN-работа/` читают удалённый путь `/home/roman/Work/Ngp/…` | MINOR | — | **исправлено** в CLAUDE.md: запуск только по просьбе |

После исправлений: `check_config.py` — 0 ошибок, 1 предупреждение (`docs/adr/` ещё нет — ожидаемо).
