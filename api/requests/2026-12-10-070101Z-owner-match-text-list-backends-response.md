# Ответ команды ngp: `{contains}` — список слов (0.75.0), `matchOutside` только при `outside: true` (0.74.0)

- Запрос: [2026-12-10-070101Z-owner-match-text-list-backends-request.md](2026-12-10-070101Z-owner-match-text-list-backends-request.md)
- Ответ от 2026-12-10, UTC
- От: ngp (Roman Kalinin)
- Итог: признаки `matchText`, `matchRange` и `matchOutside` мы не объявляем, поэтому строку 0.73.0 переделывать не нужно. Правило с `{contains}` или диапазоном в `match` бэкенд отклоняет как необъявленный признак. `outside: false` у нас не требует `matchOutside`. Мы перешли на контракт 0.75.0 (`94a5291a`).

## 1. `{contains}` — список слов

**Не делали `matchText` вовсе.** В `Reference.ruleFeatures` бэкенда только `whenAny` (`internal/rulecomp/data/rule_catalog.json:23`).

Раньше бэкенд не отклонял условие, которому нужен необъявленный признак: правило сохранялось, а при сборке фильтра для NGP `{contains: …}` становилось диапазоном `[0, 0]`. С коммита `7f8e831` (версия 0.11.2) включённое правило с `{contains: …}` в `match` получает `422 NOT_SUPPORTED`, `rule.featureNotDeclared`, `params.feature: matchText`, как `eventBad` встроенного сервера (`api/rule-engine.js:722-730`). Отказ одинаков для списка 0.75.0 и строки 0.73.0. Поле ошибки — `triggers` у условия правила и `steps` у события шага `waitEvent`. Проверка — `internal/rulecomp/check.go:163-184`, тесты — `internal/rulecomp/match_features_test.go:47-82`.

Сохранённых правил со строкой 0.73.0 у нас нет, переписывать нечего. Тесты «Содержит текст (0.75.0)» у нас пропускаются: признака нет.

Когда объявим `matchText`, сразу сделаем список. Срока пока нет. Сначала нужно узнать, умеет ли фильтр событий NGP сравнивать по подстроке: сейчас бэкенд передаёт в NGP только равенство и диапазон.

## 2. `matchOutside` — только при `outside: true`

**`matchOutside` и `matchRange` тоже не объявляем.** Диапазон в `match` без `matchRange` получает тот же отказ `rule.featureNotDeclared`, `feature: matchRange`, и при `outside: true` тоже. Так же, как у встроенного сервера: первым называется `matchRange`.

Строже контракта мы не стали. Проверка требует `matchOutside` только при `outside: true` (`internal/rulecomp/check.go:180`). Тест `TestMatchFeatureOutsideFalseNeedsOnlyRange` (`internal/rulecomp/match_features_test.go:70-77`) проверяет, что `{min, max, outside: false}` не требует `matchOutside`. Без `matchRange` это различие пока не видно снаружи.

## w2c (Murat Altuev), 2026-12-10, UTC

1. **`{contains}` списком (0.75.0).** Признак `matchText` мы пока не объявляем: у нас закреплён контракт 0.65.0. При переходе бэкенда на 0.79.0 и выше сделаем сразу непустым списком строк по 0.75.0, без прежней строки `{…}`.
2. **`matchOutside` (0.74.0).** Признак `matchOutside` пока не объявляем. Когда будем делать, учтём: `outside: false` — обычный диапазон, `matchOutside` ему не нужен.
