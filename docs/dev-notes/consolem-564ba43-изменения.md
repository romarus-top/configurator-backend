# consolem `564ba43` (контракт 0.35.0): запросы ngp и влияние на реализованное

2026-11-20 · исследование после обновления `../consolem` с `590e3cc` (0.12.0) до `564ba43` (0.35.0) · для архитектора и планировщика смены пина

**Статус:** исследование закончено; пин контракта бакенда не менялся (`api/PIN`, `tests/acceptance/manifest.yaml:2` — по-прежнему `590e3cc`).

## Итог для человека

- Рабочее дерево `../consolem` обновлено до `main` `564ba43` (2026-11-20 14:17 UTC): 467 коммитов, контракт 0.12.0 → 0.35.0. Пин бакенда остался `590e3cc`, потому что ADR-001 требует для смены пина отдельный коммит с полным прогоном манифеста (`docs/adr/001-contract-and-proto-pins/001-contract-and-proto-pins.md:76`, `:60`).
- **Следствие: приёмка сейчас не запускается.** `tests/acceptance/run.py:380` сверяет `HEAD` consolem с пином и отказывает при расхождении. Вернуть приёмку можно двумя путями: сменить пин (раздел 5) или вернуть `../consolem` на `590e3cc`.
- **Запросы `api/requests/`.** Все 14 актуальны, ни один не исправлен: в consolem они ещё не перенесены (`../consolem/api/requests/README.md` строк ngp не содержит), а нужный код и тексты не изменились. Ссылки `путь:строка` в запросах устарели: файлы сдвинулись. У запроса о поиске в сети сменился путь операции: `/domains/{id}/discovery` → `/units/{uid}/discovery`.
- **Реализованное задето.** Пробный прогон тестов `564ba43` против бакенда 1.3 на поддельном NGP: 38 прошли, 91 не прошли, 365 пропущены. Из 10 обязательных строк прототипа 1.3 три не проходят. Ломается и строка 0.0 «Ответы соответствуют openapi.json». Главные причины — обязательные с 0.32.0 `Capabilities.sections`, `KindsList.layouts`, `Reference.ruleChecks`, снятые ключи `Reference` и замена профилей `vms.domain/1`, `vms.folder/1` на `core.domain/1`, `core.folder/1`.
- **Наш разбор отчёта сломается.** Строки отчёта теперь несут слой: `PASS  [механизм] имя`. `parse_report` (`tests/acceptance/run.py:62-70`) берёт имя вместе с префиксом и не найдёт ни одной строки манифеста.

## Источники и ревизии

| Репозиторий | Ветка | Коммит | Что читали |
|---|---|---|---|
| `configurator-backend` | `main` | `fbb4d5f` | `api/requests/*.md`, `internal/`, `tests/acceptance/` |
| `../consolem` | `main` | `564ba43` (было `590e3cc`) | `api/openapi.json`, `api/BACKEND.md`, `api/README.md`, `api/profiles/README.md`, `tests/*.js`, `index.html`, `api/fixtures/one-domain.json` |

NGP в этом исследовании не читали.

Скрипты и вывод — `docs/dev-notes/работа/`:

| Скрипт | Вывод | Что считает |
|---|---|---|
| `consolem_diff_564ba43.py` | `consolem_diff_564ba43.out.txt` | разница `openapi.json` и набора `one-domain` двух ревизий; изменения у 27 операций, которые объявляет бакенд |
| `consolem_manifest_names_564ba43.py` | `consolem_manifest_names_564ba43.out.txt` | имена тестов манифеста приёмки против тестов двух ревизий |
| `consolem_564ba43_trial.sh` | `consolem_564ba43_trial.report.txt` | пробный прогон тестов `../consolem` против бакенда без проверки пина |
| `consolem_564ba43_compare.py` | `consolem_564ba43_compare.out.txt` | сравнение пробного отчёта с принятым отчётом 1.3 (`tests/acceptance/reports/1.3-20261119T082853Z.txt`) |
| `stream_stop_audit.py` (прежний) | в чате, ниже | проверки с `subscribeForTest` без `finally` |

## 1. Запросы `api/requests/`

Все запросы написаны по `590e3cc` и имеют статус «новый». В `../consolem/api/requests/` файлов ngp нет: пользователь их ещё не переносил. Поэтому ответов нет, и проверка ниже — только «исправил ли consolem дефект попутно».

| Запрос | Исправлено в `564ba43` | Новые ссылки | Замечание |
|---|---|---|---|
| `220640Z-ngp-stream-elsewhere-responses` | нет | `api/openapi.json`: у `testStreamElsewhere` по-прежнему только `204` (вывод `consolem_diff_564ba43.out.txt`, раздел «служебные операции»); стенд — `api/server.js:6427` | — |
| `220641Z-ngp-file-origin` | нет | `api/BACKEND.md:513-515` — текст про `Origin: null` тот же; `tools/check_stand.py:90` | — |
| `193101Z-ngp-partial-profile` | нет | тест `tests/api-units.js:1074-1087` — тот же; `api/BACKEND.md:411` — та же фраза | Связано новое правило версий профиля (`api/profiles/README.md:29-42`): сервер может прислать младшую версию ниже, и экран не покажет поля, которых в ней нет (правило 2). Неполный профиль это не решает: у полей `vms.camera/1` версия 1.0 |
| `195811Z-ngp-writable-without-patch` | нет | `canWrite` — `index.html:4419-4423`, проверки `patchUnit` нет | — |
| `234408Z-ngp-stream-stop-in-finally` | нет | `subscribeForTest` — `tests/harness.js:512-517`, сам поток не закрывает; ограничения времени теста нет | Проверок с потоком стало 30 (было 27), в `finally` поток не закрывает ни одна (вывод `stream_stop_audit.py`) |
| `072855Z-ngp-discovery-without-can` | нет | `lanEnsure` — `index.html:15036-15050`, `lanSearch` — `:15055-15059`, `discStart` — `:13647-13652` | Путь сменился: `POST /units/{uid}/discovery` (0.29.0–0.32.0, `api/README.md:338`). Допуск нашей дымовой проверки на `POST /domains/{id}/discovery` устарел |
| `204822Z-ngp-fixture-version` | нет | п. 1, 4: версии из `FX` — `tests/api-hardware.js:19`, `:76`, `:93`, `:148`, `:206`, `:275`; п. 2: `tests/api-units.js:521-526`; п. 3: `tests/harness.js:515` | — |
| `105437Z-ngp-idempotency-key-body` | нет | `api/BACKEND.md:121` — строка та же, что `590e3cc:api/BACKEND.md:119` | — |
| `105437Z-ngp-operation-undo-scope` | нет | `Operation` без автора, `GET /operations` — только `limit`, `cursor` (`api/openapi.json`); `api/BACKEND.md:119` — строка та же | — |
| `074420Z-ngp-delete-revert-scope` | нет | «удаление … `fail NOT_SUPPORTED`» — `api/BACKEND.md:119`; тест ядра требует отката удаления — `tests/api-units.js:785-801`; `unitRestore` — `api/server.js:3872` | Противоречие осталось |
| `100935Z-ngp-undo-toast-race` | нет | `opFollow` — `index.html:39551-39556`; `opOnEvent` — `:41986-41991`; «Отменить» в уведомлении — `:42070-42078`; раздел «Журнал» по `listJournal` — `:8187` | — |
| `111531Z-ngp-format-result` | нет | `formatVolume` — `index.html:35865-35873`; «Том отформатирован» — `:6323` | — |
| `111532Z-ngp-rename-without-writable` | частично | пункт меню — `index.html:13340-13341`, `writable` не проверяет; отказ `commitTreeRename` — `index.html:10878`, ветка `catch` | Новое: при отказе с `params.kept` поле закрывается (`problemKept`, `index.html:6459`). Для `NOT_SUPPORTED` без `kept` поле по-прежнему остаётся открытым |
| `134154Z-ngp-card-draft-hides-rename` | нет | `cardFldVal` — `index.html:9265`; «Было» из `from` черновика — `:9334` | — |

**Запросы обновлены 2026-11-20.** Шапка всех 14 файлов называет `564ba43` (0.35.0) и первую редакцию `590e3cc`. Ссылки `путь:строка` пересчитал скрипт `requests_refs_564ba43.py` по тексту строк (вывод — `requests_refs_564ba43.out.txt`; 9 ссылок найдены вручную, они перечислены в словаре `MANUAL` скрипта). Текст поправлен там, где изменилась суть: путь поиска в сети (`072855Z`), число проверок с потоком 27 → 30 (`234408Z`), закрытие поля при `params.kept` (`111532Z`). Статус запросов прежний — «новый»; переносит их в consolem пользователь.

## 2. Изменения контракта, которые задевают реализованное

Вывод скрипта `consolem_diff_564ba43.py`: операций 130 → 138, схем 194 → 210; снятых операций нет; 8 операций сменили путь; из 27 объявленных бакендом операций изменения задели 25 (определение или достижимые схемы). Ниже — то, что требует работы. Разделы контракта о ломающих правках — `../consolem/api/README.md:285-370` (0.35.0, 0.32.0) и `:392-457`, `:490-495`; сводка по слоям — `../consolem/docs/contract-layers/versions-by-layer.md:15-47`.

| № | Изменение контракта | Где у нас | Что сделать |
|---|---|---|---|
| И-1 | `Capabilities.sections` обязательно с 0.32.0; рельс WebUI строится только из него. Раздел объявляют, только если система выполняет его операции: `objects` — `listKinds`, `listUnits`, `getTreeChildren` (описание поля в `openapi.json`) | `internal/caps/reference.json` — снимок `reference` набора `590e3cc`, `sections` нет | отдавать `sections: [{id: "objects"}]`. WebUI без поля пока работает по-старому (`index.html:8180`), но тест «Разделы: capabilities.sections» и проверка схем падают |
| И-2 | `Reference`: сняты `cloudProviders`, `deviceModels`, `export`, `layouts`, `monitors`, `recordModes`, `scenarioKinds`, `serverLabels`, `serviceTypes`, `supportLevels`, ключи `limits.ipScanMax`, `defaultServerPort`, `scenariosMax`; обязателен `ruleChecks` (`api/README.md:340-350`) | тот же `reference.json` | взять `reference` нового набора (`scripts/snapshot.sh`). Лишние ключи сейчас дают расхождения проверки схем |
| И-3 | `KindsList.layouts` обязательно с 0.32.0; кнопки срезов — только из `layouts` (`api/README.md:356`). Параметр `layout` — открытая строка, код не из своих `layouts` — `422 VALIDATION_FAILED`, `field: layout` (0.26.0, `api/README.md:490-494`) | `internal/kinds/catalog.go` отдаёт только `items` и `profiles`; раскладки зашиты: `internal/index/tree.go:87`, `internal/httpapi/unitparams.go:22` | отдать `layouts` для `folders`, `servers`, `archives`, `detectors` (образец — раздел `layouts` нового `one-domain.json`). WebUI без поля строит срезы по-старому (`index.html:4169-4172`, `:4185-4186`), но тесты раскладок пропускают дерево: «Дерево: верхний уровень…» и «Дерево: цепочки от корня…» из PASS стали SKIP (`needs: layout:*`) |
| И-4 | `TreeNode.group: true` — виртуальный узел группы; `id` — `<id группы>:<uid области>`, `kind` — код группы (`TreeLayout.groups`) | узел нераспределённых: `internal/index/tree.go:192-193` — `unalloc:<domain>` и `kind: unalloc` | формат `id` совпадает; добавить `group: true` и группу `unalloc` в раскладку `servers` |
| И-5 | Профили `vms.domain/1`, `vms.folder/1` сняты в 0.32.0, вместо них `core.domain/1`, `core.folder/1` (`api/README.md:339`); харнесс узнаёт область и папку только по `core.*` (`tests/harness.js:519-520`) | `internal/kinds/data/kinds.json` (`implements`, `profiles`); `internal/unitcreate/check.go:195` | перегенерировать `kinds.json` (`scripts/kinds-extract.py`) и заменить проверку `vms.domain/1` на `core.domain/1`. Сейчас обязательная строка 1.3 «Папка: создать корневую и вложенную…» уходит в SKIP: `implements:core.folder/1` |
| И-6 | `Profile.version`, `Profile.uses` (0.25.0); состав профилей изменился: `vms.acs/1` 1.1 без `login`, `password`, `port`; `vms.camera/1` + `privacyMasks`; `vms.edge/1` 1.1 и `vms.pos/1` 1.1 с новыми полями; новые `vms.discovery/1`, `vms.scenarios/1`, `vms.relays/1` | раздел `profiles` в `kinds.json` | взять профили нового набора. Тесты профиля с `since` новее объявленной версии пропускаются (`api/profiles/README.md:39`) |
| И-7 | Модели производителя — `examples` у `vendor` и `allOf` `if {vendor} → then {model: {examples}}` в схеме вида (0.30.0, 0.32.0) | схема `camera` в `kinds.json` | взять схемы видов нового набора. Обязательная строка 1.3 «Определить модель…» падает: «модель Axis: generic» (`tests/api-devices.js:134`) |
| И-8 | `Vary: Accept-Language` в ответах `GET /kinds`, `GET /kinds/{kind}` (200 и 304); у `getKind` появились `If-None-Match` и `304` | `internal/httpapi` — `Vary` ставит только CORS (`internal/httpapi/cors.go:19`) | добавить `Vary` и условный `GET /kinds/{kind}` |
| И-9 | Свойство `license` домена снято (0.32.0): `PATCH` с ним — `422 VALIDATION_FAILED` | схема `domain` в `kinds.json` | убрать из схемы вместе с перегенерацией (И-5) |
| И-10 | Новые необязательные поля: `UnitCondition.fields`, `message`; `UnitKind.statusSchema`; `StreamMessage.type` + `license.changed` | — | ничего не делать: поля необязательны, событие относится к лицензиям |
| И-11 | `x-bridge` у 40 операций (0.34.0): «от бэкенда `x-bridge` ничего не требует» (`api/BACKEND.md:13`) | — | ничего |
| И-12 | Пути `/domains/{domainId}/{discovery,scenarios,relays}` → `/units/{uid}/…` (0.29.0, сняты в 0.32.0) | операции не объявлены; в манифесте — `getDiscovery`, `startDiscovery` с прототипом 3.1 | учесть при планировании 3.1; поправить допуск дымовой проверки (запрос `072855Z`) |

## 3. Пробный прогон тестов `564ba43`

Бакенд — `fbb4d5f` (прототип 1.3), два экземпляра на поддельном NGP, набор поддельного NGP — снимок `590e3cc`. Страница — копия `tests/api.html` с обёрткой З-3, как у приёмки. Проверка пина обойдена скриптом `consolem_564ba43_trial.sh`: это разведка, а не приёмка.

Итог отчёта (`consolem_564ba43_trial.report.txt`):

```text
LAYER механизм — прошли 29, не прошли 46, пропущено 238
LAYER vms.archive/1 — прошли 2, не прошли 8, пропущено 8
LAYER vms.camera/1 — прошли 2, не прошли 16, пропущено 18
LAYER vms.detector/1 — прошли 1, не прошли 4, пропущено 8
LAYER vms.server/1 — прошли 0, не прошли 9, пропущено 3
LAYER vms.stream/1 — прошли 0, не прошли 2, пропущено 0
LAYER vms.volume/1 — прошли 0, не прошли 5, пропущено 3
Тесты API: 91 из 129 не прошли, пропущено 365 — система этого не умеет
```

Принятый прогон 1.3 на `590e3cc`: 42 прошли, 161 не прошли, 236 пропущены (`tests/acceptance/reports/1.3-20261119T082853Z.txt`). Отказов меньше, потому что новый харнесс пропускает тест, который вызвал необъявленную операцию и не назвал её в `needs` (`tests/harness.js:421-433`): 83 строки перешли из FAIL в SKIP.

Переходы, которые важны для принятых прототипов (вывод `consolem_564ba43_compare.py`):

| Строка | Было → стало | Причина | Пункт |
|---|---|---|---|
| Ответы соответствуют openapi.json (обязательна с 0.0) | PASS → FAIL | 45 расхождений; в отчёте видны первые 12, все — `GET /reference` | И-1, И-2 |
| Папка: создать корневую и вложенную… (обязательна в 1.3) | PASS → SKIP | `implements:core.folder/1` | И-5 |
| Определить модель: команда probe… (обязательна в 1.3) | FAIL в новом прогоне | «модель Axis: generic» | И-7 |
| Том только с новым хранилищем… (обязательна в 1.3) | PASS → FAIL | `VALIDATION_FAILED /parentId` вместо `NOT_SUPPORTED /kind`; тело теста не менялось | открытый вопрос О-2 |
| Дерево: верхний уровень… ; Дерево: цепочки от корня… ; UnitBrief.subtype… | PASS → SKIP | `needs: layout:*` | И-3 |
| Папка: состав — шаги folders… | PASS → FAIL | «добавлено и убрано» | открытый вопрос О-2 |
| Поток: PUT не тому экземпляру… | PASS → FAIL | «204 вместо 404» — порядок экземпляров, запрос `204822Z`, п. 3 | известный отказ |

## 4. Инструменты приёмки

- **Разбор отчёта.** Новая строка — `PASS  [<слой>] <имя>` (`tests/harness.js:401`, `layerTitle` — `tests/layers.js:16-20`). `parse_report` (`tests/acceptance/run.py:62-70`) должен снимать префикс `[…] `, иначе `status_of` не находит ни одной строки манифеста. Скрипт `consolem_564ba43_compare.py` уже делает так.
- **Новые строки `LAYER …`** идут в отчёт перед итогом (`tests/harness.js:449-453`). `tools/check_stand.py` печатает их вместе с FAIL. На разбор `PASS/FAIL/SKIP` они не влияют.
- **Имена тестов манифеста.** Из 128 разных имён пропали 2 (вывод `consolem_manifest_names_564ba43.out.txt`): «Домен: переименовать и задать лицензию…» стала «Домен: переименовать — PATCH с версией…» (`tests/api-domains.js:80`), «Метки сервера: PATCH, попадают в reference.serverLabels…» стала «Метки сервера: PATCH; детектор просит метку…» (`tests/api-domains.js:319`). Обе — в `known_fail` (`tests/acceptance/manifest.yaml:343`, `:389`, `:471`, `:538`).
- **Обёртка З-3.** Метка `<script src="harness.js"></script>` и `<head>` в новом `tests/api.html` есть по одному разу: `stream_guard_page` (`tests/acceptance/run.py:286-300`) работает.
- **Базовые отчёты `simulate_caps.p*.out.txt`** сняты на `590e3cc`. При смене пина их надо снять заново: новый харнесс по-другому пропускает тесты.

## 5. Итог для планировщика

Смена пина на `564ba43` — отдельная работа по ADR-001 (`docs/adr/001-contract-and-proto-pins/001-contract-and-proto-pins.md:72-80`). Предлагаемый порядок:

1. Инструменты: `parse_report` со снятием префикса слоя; имена двух тестов в манифесте; новые базовые отчёты `simulate_caps`.
2. Снимок: `scripts/snapshot.sh` с `CONSOLEM_COMMIT=564ba43` — `api/openapi.json`, набор, `reference.json` (И-2); `scripts/kinds-extract.py` — `kinds.json` (И-5, И-6, И-7, И-9).
3. Код: `sections` (И-1), `layouts` и узел группы (И-3, И-4), `core.domain/1` в `internal/unitcreate/check.go:195` (И-5), `Vary` и условный `GET /kinds/{kind}` (И-8).
4. Полный прогон манифеста 0.0–1.3; разбор О-2.
5. Запросы `api/requests/` обновлены под `564ba43` (раздел 1); после смены пина сверить ссылки снова, если consolem уйдёт дальше.

Пока пин не сменён, приёмку можно запускать, только вернув `../consolem` на `590e3cc`.

## Открытые вопросы

- **О-1.** Проверка схем нашла 45 расхождений, а отчёт показывает первые 12 (все — `GET /reference`). Остальные 33 станут видны после И-1 и И-2. Вероятно, это `GET /kinds` без `layouts` и схема домена с `license`, но это вывод, а не проверка.
- **О-2.** «Том только с новым хранилищем…» и «Папка: состав…» падают, хотя тела тестов не менялись. Причина пока не найдена: другой набор у харнесса (`FX` — `564ba43`, поддельный NGP — `590e3cc`), новые правила `needs` или порядок экземпляров. Разобрать после шага 2 раздела 5, когда наборы совпадут.
- **О-3.** Пробный прогон был один. Строки, которые зависят от порядка экземпляров (запрос `204822Z`, п. 3), между прогонами могут менять статус.
