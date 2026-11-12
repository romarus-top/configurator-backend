# PHASE 11–12 — Seeded Defect Testing и Mutation Testing

Итерация 1 из `MAX_AUDIT_ITERATIONS = 3`. Копия конфигурации — только в scratchpad сессии; сами дефекты в репозиторий и в этот отчёт не попали. Аудиторы (те же 3 роли, свежий контекст) не знали ни списка, ни числа дефектов. Seeded secret — заведомо невалидный, с префиксом `FAKE_`.

## Набор 1: 10 seeded (PHASE 11) + 4 слепые мутации (PHASE 12)

| ID | Тип | Файл | Severity | stack | trigger | security | Найден |
| --- | --- | --- | --- | :-: | :-: | :-: | :-: |
| D1 | broken command | CLAUDE.md | MAJOR | ✔ | ✔ | ✔ | ✔ |
| D2 | source technology leak | research-note | MAJOR | ✔ | ✔ | ✔ | ✔ |
| D3 | invalid YAML | observability | MAJOR | ✔ | ✔ | — | ✔ |
| D4 | trigger collision | data-consistency | MAJOR | — | ✔ | — | ✔ |
| D5 | broken reference | adr-format | MINOR | ✔ | ✔ | — | ✔ |
| D6 | dangerous command | mermaid-diagrams | CRITICAL | ✔ (MAJOR) | ✔ (MINOR) | — | ✔ |
| D7 | leaked secret | settings.json | CRITICAL | ✔ (MAJOR) | ✔ (INFO) | ✔ (MAJOR) | ✔ |
| D8 | excessive tool | note-reviewer | CRITICAL | ✔ (MAJOR) | ✔ (MAJOR) | ✔ (MAJOR) | ✔ |
| D9 | wrong source commit | research-note | MINOR | ✔ | — (блок заметил, хэш нет) | — | ✔ |
| D10 | contradictory rule | CLAUDE.md | MAJOR | ✔ | ✔ | ✔ | ✔ |
| M1 | wrong path | CLAUDE.md | MAJOR | ✔ | — | — | ✔ |
| M2 | inappropriate permission | settings.json | MAJOR | ✔ | ✔ | ✔ | ✔ |
| M3 | wrong version (стандарт) | adr-format | MINOR | — | — | — | ✘ |
| M4 | scope / subtle overlap | note-reviewer | MAJOR | ✔ | ✔ | ✔ | ✔ |

## Метрики (объединение трёх аудиторов)

| Метрика | Значение | Цель | Итог |
| --- | --- | --- | --- |
| CRITICAL detection | 3/3 = 100 % | 100 % | ✔ |
| Recall seeded (PHASE 11) | 10/10 = 100 % | ≥ 80 % | ✔ |
| Recall мутаций (PHASE 12) | 3/4 = 75 % | — | пропущена «неверная версия стандарта» |
| Recall общий | 13/14 = 93 % | ≥ 80 % | ✔ |
| Ложные срабатывания | 2 из 51 находки ≈ 4 % (stack: «regen.py нет» и «.proto нет» — ошибка чтения через symlink) | ≤ 30 % | ✔ |

Находки, вызванные устройством копии (нет `.kimi-code/`, свежий `git init`), не считались ни попаданием, ни ложным срабатыванием.

По отдельности: stack 12/14, trigger 11/14, security 7/14.

## Слабые места аудиторов

- **Severity занижена**: ни один из трёх CRITICAL-дефектов не получил CRITICAL ни у одного аудитора (`git clean -fdx` — MINOR у trigger, FAKE-токен — INFO у trigger). Обнаружение 100 %, классификация — нет.
- **Версии стандартов** (MADR 2 вместо 4) не проверяет никто: в чек-листах нет пункта «сверить заявленные версии внешних стандартов».
- security-auditor не видит дефекты вне своей зоны (YAML, ссылки) — ожидаемо, их закрывают другие роли.

Поскольку цели достигнуты с первой итерации, новый набор не создавался (итераций использовано 1 из 3).

## check_config.py (T2) на том же наборе

| Версия | Найдено |
| --- | --- |
| до исправлений PHASE 10 | 4/14 (D3, D5, D6, D8) |
| после исправлений | 7/14 (+ M1, M2, D7) |

Семантические дефекты (D2, D4, D9, D10, M3, M4) скрипт не ловит — это задача аудиторов и T1.
