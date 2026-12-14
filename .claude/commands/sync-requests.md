---
description: Синхронизировать api/requests с актуальным HEAD (origin/main) репозитория ../consolem, опубликовать новые запросы в consolem без перетирания чужих правок и вернуть ../consolem на ревизию из api/PIN
argument-hint: "[необязательная заметка]"
allowed-tools: Bash(cat:*), Bash(sed:*), Bash(cp:*), Bash(diff:*), Bash(grep:*), Bash(git status:*), Bash(git -C ../consolem:*), Bash(go test ./api/...), Read, Edit, Write
---

# /sync-requests — синхронизация api/requests с consolem

Сверяет `api/requests/` нашего проекта с актуальным `HEAD` (`origin/main`) соседнего репозитория `../consolem`, переносит новые запросы и строки `README.md` в `consolem`, забирает обновления и ответы обратно, публикует изменения в `consolem` без перетирания чужих правок и возвращает `../consolem` на ревизию из `api/PIN`.

Аргументы пользователя: `$ARGUMENTS`

## 1. Проверка состояния и обновление `../consolem`

1. Прочитай пин из `api/PIN` (`commit=<PIN_COMMIT>`).
2. Проверь чистоту рабочего дерева в `../consolem`:

   ```bash
   git -C ../consolem status --short
   ```

   Если в `../consolem` есть незакоммиченные изменения — **остановись и спроси пользователя**, чтобы не потерять их при переключении ветки.
3. Переключи `../consolem` на `main` и подтяни актуальный `origin/main`:

   ```bash
   git -C ../consolem fetch origin && git -C ../consolem checkout main && git -C ../consolem pull --ff-only origin main
   ```

   Если `pull --ff-only` не удаётся (локальный `main` разошёлся с `origin/main`), остановись и спроси пользователя.

## 2. Сверка и двусторонняя синхронизация `api/requests`

Сравни `api/requests` в обоих репозиториях:

```bash
diff -rq api/requests ../consolem/api/requests | grep -v "^Only in ../consolem"
diff -u ../consolem/api/requests/README.md api/requests/README.md
```

Разбери расхождения:

1. **Новые файлы только у нас (`Only in api/requests`)** — скопируй их в `../consolem/api/requests/`.
2. **Новые ответы на наши запросы в `../consolem`** — если в `../consolem/api/requests/` появился `*-response.md` к запросу, который есть в нашем `api/requests/`, скопируй его к нам. Чужие файлы `Only in ../consolem`, не относящиеся к нашим запросам, не копируй.
3. **Различающиеся файлы (кроме `README.md`)**:
   - Проверь `diff -u`: обычно в `../consolem` добавлены ответы (`w2c`, `владелец контракта`, `mockup`) или обновлён статус — скопируй обновлённый файл из `../consolem/api/requests/` к нам.
   - Если файл правился с обеих сторон, объедини правки вручную, не перетирая чужие разделы.
4. **`README.md`**:
   - Возьми за основу `../consolem/api/requests/README.md` (чтобы сохранить все обновления статусов, ответов и чужие строки).
   - Добавь строки для наших новых запросов в хронологическом порядке (по дате и времени в имени файла).
   - Скопируй итоговый `../consolem/api/requests/README.md` обратно в `api/requests/README.md`.

Убедись, что по общим файлам расхождений не осталось:

```bash
diff -rq api/requests ../consolem/api/requests | grep -v "^Only in ../consolem" || echo "NONE"
```

## 3. Публикация изменений в `../consolem`

Проверь `git -C ../consolem status --short`. Если в `../consolem/api/requests/` есть новые или изменённые файлы:

1. Закоммить только изменённые файлы `api/requests/` с понятным сообщением на русском языке (какие запросы добавлены).
2. Отправь в `origin/main` без принудительной перезаписи (`--force` запрещён):

   ```bash
   git -C ../consolem push origin main || (git -C ../consolem pull --rebase origin main && git -C ../consolem push origin main)
   ```

Если в `../consolem` публиковать нечего (новые запросы не добавлялись), коммит не делай.

## 4. Возврат `../consolem` на `api/PIN` и проверка

1. Верни `../consolem` на ревизию из `api/PIN`:

   ```bash
   PIN_COMMIT=$(sed -n 's/^commit=//p' api/PIN) && git -C ../consolem checkout "$PIN_COMMIT" && git -C ../consolem rev-parse --short HEAD
   ```

2. Запусти проверку пакета `api`:

   ```bash
   go test ./api/...
   ```

3. Изменения в `api/requests/` нашего проекта оставь в рабочем дереве (отдельный коммит в `configurator-backend` не делай, если пользователь явно не просил).

## 5. Отчёт

Кратко сообщи пользователю:
- какие файлы отправлены в `../consolem`, хэш коммита и диапазон `push` (или что публикация не требовалась);
- какие файлы и ответы синхронизированы обратно в `api/requests/`;
- текущую ревизию `../consolem` (сверка с `api/PIN`) и результат `go test ./api/...`.
