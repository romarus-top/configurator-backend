# PHASE 8 — AI Regression Suite

Одобрен только T2: `.claude/evals/check_config.py` (stdlib, только чтение). В репозитории нет test runner и CI, поэтому скрипт никто не подхватывает автоматически — запуск вручную, команда записана в `CLAUDE.md`.

## Покрытие требований PHASE 8

| Требование | Как проверяется |
| --- | --- |
| broken references | пути в обратных кавычках (`notes/`, `docs/`, `.claude/`, `prompts/`, `../repo`) и markdown-ссылки |
| invalid YAML | разбор frontmatter: незакрытый блок, неразобранные строки, повтор поля |
| duplicate skills | совпадение `name`, совпадение `description` |
| trigger conflicts | только дубли description; семантическое пересечение — NOT MEASURED (нужен T1) |
| nonexistent commands | пути к скриптам в командах проверяются как пути |
| nonexistent paths | см. broken references; `../` — предупреждение, если соседнего репо нет на машине |
| invalid agent references | `skills:` агента; упоминания «навык `x`» / «агент `x`» в тексте |
| permission violations | агент без `tools`; рецензент с Write/Edit; широкое `allow`; `defaultMode` в проектных настройках |
| unknown frontmatter fields | списки полей по документации 2026-11-12 |
| source leakage | не проверяется скриптом: из source repo текст не переносился (см. PHASE 13) |
| dangerous commands | `rm -rf`, force push, `reset --hard`, `clean -f`, `curl | sh`, `bypassPermissions` |
| secrets | GitHub/Anthropic/AWS токены, приватные ключи, `password=…` |
| contradictory rules | NOT MEASURED скриптом — проверяется аудиторами (PHASE 10) |

## Прогоны

| Набор | Ожидание | Результат |
| --- | --- | --- |
| текущая конфигурация | 0 ошибок | 0 ошибок, 0 предупреждений |
| копия с 5 дефектами (PHASE 6) | 5 найдено | 5/5 |
