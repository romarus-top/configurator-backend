# PHASE 4 — Source Skills Inventory

## 4.1 Source Profile

| Параметр | Значение |
| --- | --- |
| Repository | `axxonnext.webclient`, проект `PROJ` на внутреннем Bitbucket компании (из `SOURCE_REPO_URL`) |
| Commit | `b49031fe796c71907347a75cce952f3bbf8d1234` (2026-11-12, PR #1792) |
| Клон | shallow, в scratchpad; submodules не тянулись, скрипты не запускались |
| Стек | React + TypeScript, Redux Toolkit, redux-saga, MUI, Vite, Vitest, FSD; VMS веб-клиент |
| AI-инфраструктура | `CLAUDE.md` (`@AGENTS.md`), `AGENTS.md` 177 строк, 20 skills с `evals/evals.json`, `.claude/review/*` 6 чек-листов, 3 path-scoped rules, 5 hooks (Node), workflow `review-waves.js` 1617 строк, `settings.json` |
| Лицензия | `package.json`: `"license": "ISC"`. Файлов `LICENSE`, `COPYING`, `NOTICE` нет; у skills поля `license` нет. Фактически внутренний репозиторий AxxonSoft. **Статус: UNKNOWN** — ISC в package.json обычно дефолт npm, а не осознанная лицензия. Решение — за вами (X0). Юридического заключения не даю. |

## 4.3 Inventory Table

Все skills написаны под стек webclient. Size — строк в SKILL.md.

| Skill | Purpose | Source Technologies | Size | Value для configurator-backend |
| --- | --- | --- | --- | --- |
| adding-api-requests | endpoint в httpApi.ts + saga | TS, redux-saga | 149 | нет |
| adding-search-conditions | форма поиска по архиву | React, MUI | 229 | нет |
| adding-translations | strings.json, formatMessage | React-intl | 143 | нет |
| auditing-rules | аудит набора правил по итогам ревью, классы missing/misplaced/weak/ignored/taste | Bitbucket, vitest-тест правил | 128 | **идея** — процесс улучшения правил; пока рано (нет ревью-потока) |
| auditing-security | токены, права, injection в клиенте | TS | 110 | нет |
| checking-oem | партнёрские сборки | Vite, OEM | 203 | нет |
| creating-entity-slices / -forms / -sagas / -screens / -tables / -video-overlays | UI-слои | React, RTK, MUI | 122–284 | нет |
| declining-e2e | отказ от Playwright | — | 70 | нет |
| fixing-bugs | индекс симптом→причина | TS | 140 | нет |
| migrating-to-fsd / refactoring | FSD | TS | 118–128 | нет |
| recording-demo-videos | видео для PR (Edge, `demo.mjs`) | Node, Edge | 135 | нет |
| reviewing-architecture / -changes / -performance | ревью кода волнами, worktrees | TS, Bitbucket | 76–199 | нет (кода нет) |
| writing-tasks | задача в Jira WEBUI, сравнение с толстым клиентом | Jira | 147 | **идея** — когда начнётся разработка бакенда; проект Jira `UNKNOWN` |

| Прочее | Value |
| --- | --- |
| `evals/evals.json` у каждого skill (prompt + files + expected_behavior) | **формат** пригоден для T1 |
| hook `require-ai-signature.mjs` (подпись `_AI-generated_` к записям в Bitbucket) | нет: здесь нет PR-процесса |
| hook `guard-source-edits.mjs` (запрет правок `../ngp.axxon` и legacy) | **идея**: защита соседних репо. Здесь решается permission deny без кода |
| hooks `require-review-waves`, `require-reviewed-pr`, `review-worktrees`, workflow `review-waves.js` | нет |
| `settings.json`: `additionalDirectories: ["../ngp.axxon"]` | **идея** совпадает с P1 |
| `.claude/review/*.md`, `rules/*.md` | нет |
