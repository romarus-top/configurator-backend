# PHASE 7 — Evaluation Framework

T1 (headless-прогоны триггеров) отклонён пользователем 2026-11-12. Поэтому все метрики качества триггеров — `NOT MEASURED`. Ниже — метод, чтобы запустить его позже без перепроектирования.

## Что измерять

| Объект | Positive | Negative | Edge |
| --- | --- | --- | --- |
| `research-note` | «Исследуй, как NGP хранит права пользователей, и оформи документ» | «Проверь документ 11» (это `note-reviewer`); «Оформи ADR про хранилище» (`adr-format`) | «Обнови раздел 3 документа 10» — правка опубликованного документа, навык должен предупредить |
| `note-reviewer` | «Сверь документ 13 с кодом NGP» | «Напиши документ 14 про SSE» | «Проверь орфографию в документе 12» — стиль, не факты |
| `architecture` + доменные | «Спроектируй хранение операций бакенда» | «Перегенерируй SVG-схемы» | — |
| rule `doc-language` | загружается при `Read` любого `notes/*.md` | не загружается при чтении `.claude/evals/check_config.py` | — |

## Метод

Каждый case — один `claude -p` в репозитории:

```bash
claude -p "<prompt>" --output-format stream-json --verbose \
  --model sonnet --max-turns 6 --max-budget-usd 0.60 \
  --strict-mcp-config --no-session-persistence --permission-mode plan
```

- Trigger: case пройден, если в transcript есть вызов `Skill` с ожидаемым именем (или `Agent` с `subagent_type`); negative — если такого вызова нет. Precision / recall / FPR / FNR — из этих исходов.
- Execution: детерминированно по transcript — какие файлы прочитаны, запускались ли `git -C … rev-parse` и скрипты реестра, были ли Edit/Write вне `notes/`.
- Спорные cases — 3 повтора, результат в абсолютных числах (`2/3`).

## Стоимость (пересчитано)

Пустой прогон haiku стоит $0.069 из-за листинга навыков user-level плагинов. Для sonnet и 6 ходов ожидаю до $0.60 за прогон: 12 cases × 2 повтора × $0.60 ≈ **$15** (с запасом 30 % ≈ $19). Дешевле — запускать с `--setting-sources project`, но тогда прогон не отражает реальную среду с плагинами.

## Результат

| Метрика | Значение |
| --- | --- |
| Trigger precision / recall / FPR / FNR | NOT MEASURED (T1 отклонён) |
| Skill execution quality | NOT MEASURED |
| Agent quality | NOT MEASURED |
| Структурная корректность (T2) | 0 ошибок, см. PHASE 8 |
