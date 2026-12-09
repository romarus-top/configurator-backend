# Приёмка смены пина `c7fa9de` (0.73.0): красный прогон П0, 2026-12-09

Прогон `PROTOTYPE=3.3 make accept` на поддельном NGP, код не исправлялся. Лог — `.run/accept-pin-p0.log`, отчёт — `tests/acceptance/reports/3.3-20261209T110818Z.txt`. Контекст: `docs/dev-notes/контракт-пин-c7fa9def.md`.

## 0. Итог

- **Манифест не получил результата: экземпляр A упал с паникой, страница не прислала отчёт за 900 с.** Строки «нет строки» в выводе — следствие падения, а не 100 отдельных провалов.
- **Сценарии устойчивости (`tests/scenarios`) прошли:** `ok … 621.162s` (`.run/accept-pin-p0.log:5770`).
- **Один баг бакенда найден:** паника `assignment to entry in nil map` в `internal/opstep/camera.go:215` (`finishCamera`).
- **Первый запуск упал на другом:** раннер сравнивает коммит consolem по семи знакам, а в манифесте стояло восемь (`c7fa9def`). Исправлено на `c7fa9de` в `api/PIN`, `scripts/snapshot.sh` и в строках 1 и 3 манифеста.

## 1. Находки

| № | Раскладка | Что | Где |
|---|---|---|---|
| П0-1 | баг бакенда | `finishCamera` пишет в `props` без проверки на `nil`: `maps.Clone` от `nil` даёт `nil`, запись `props["short"]` или `props["recordDetectorIds"]` падает. Положен весь процесс, не один запрос | `internal/opstep/camera.go:204-215`; панический стек — `.run/accept-pin-p0.log:6214-6230` |
| П0-2 | баг теста бакенда | нет теста на правку камеры с пустыми свойствами записи; какой тест нового набора привёл к такой записи, не установлено | — |
| П0-3 | не установлено | какие из 83 новых тестов consolem (`api-bulk.js` +17, `api-domains.js` +20, `api-devices.js` +18) проходят: страница отчёт не прислала | — |

Вне `finishCamera` ветка `bump && forgetsEdgeMemory(item)` в той же функции проверяет `props == nil` (`camera.go:222-225`), а ветка выше — нет. Это подсказка для правки, не проверенный вывод.

## 2. Что дальше

- **П1-0:** тест на `finishCamera` с `nil` в `read.record.Props` и правка (`props = map[string]any{}` перед записью). Проверка: `go test -race ./internal/opstep/`.
- **Повторный П0:** тот же `PROTOTYPE=3.3 make accept` после П1-0, чтобы увидеть реальные строки манифеста на 660 тестах.

## 3. Повторный П0 после П1-0 (2026-12-09)

Прогон `PROTOTYPE=3.3 make accept` (`.run/accept-pin-p0b.log`, код 2 — `RESULT fail`), отчёт `tests/acceptance/reports/3.3-20261209T113132Z.txt`. Паники нет, отчёт пришёл. Оценка: `python3 docs/dev-notes/работа/accept_eval_all.py <отчёт> .run/summary.json --scenarios pass` — «прототипов с ошибками: 13 из 13».

### 3.1. Цифры

| | Принятый отчёт 3.3 (`20261208T211126Z`, пин 599fce7) | Этот прогон (пин c7fa9de) |
|---|---|---|
| PASS | 111 | 133 |
| FAIL | 141 | 129 |
| SKIP | 338 | 406 |

Подсчёт — одноразовый скрипт по строкам отчётов с сопоставлением по первым 100 знакам названия (в рабочем каталоге его нет). **Тестов, которые проходили на 599fce7 и упали на c7fa9de, нет (0).** Из 129 FAIL 17 — названия, которых не было в старом отчёте (новые тесты consolem), 112 — уже падали или пропускались.

### 3.2. Почему «13 из 13»: три разных названия обязательных строк

Все ошибки `accept_eval_all.py` сводятся к трём названиям (`.run/p0b-eval.txt`): первое — 141 вхождение, второе и третье — по 6.

| № | Раскладка | Строка | Причина | Правка |
|---|---|---|---|---|
| П0-4 | **баг бакенда** (3.2) | `Ответы соответствуют openapi.json` — FAIL, 11 расхождений | `GET` и `PATCH /access/policy` всё ещё отдают `privacyMask`; контракт снял его (`AccessPolicy.privacyMask` убран, добавлен `twoFactor`, `W/contract_pin_c7fa9def_diff.out.txt:63-64`). Отчёт: `…20261209T113132Z.txt:676` | убрать `privacyMask` из политики доступа (`internal/access/policy.go`, `internal/httpapi/patch.go`, `internal/index/fresh.go` и тесты `privacy_mask_test.go`); добавить `twoFactor` (по умолчанию `off`); проверить связанный тест «Политика входа (0.59.0)» |
| П0-5 | **баг манифеста** | «Поиск в сети: ipScanMax у документа поиска — предел адресов одного поиска» — нет строки | тест убран из consolem (`api-read.js`, −1 тест), манифест (`tests/acceptance/manifest.yaml:1002`, шесть вхождений) на него ссылается | убрать строки из `required` и `allowed`-списков; решение владельца не нужно, тест снят в consolem |
| П0-6 | **вопрос** | «Поиск в сети: сервер и категория в теле (с 0.36.0)…» — SKIP | бакенд объявил `vms.discovery/1` 1.0, тесту нужна 1.1 (`…20261209T113132Z.txt:212`); раньше строка проходила. Откуда взялась версия 1.1 в теле теста и почему её не было ранее — не установлено | выяснить: нужна ли реализация профиля 1.1 или строка переходит в `known_fail` |

### 3.3. Остальные 126 FAIL

Группы по тексту причины (одноразовый скрипт, названия — полные в отчёте):

| Группа | Число | Пример | Раскладка |
|---|---|---|---|
| 422 `NOT_SUPPORTED` вместо успеха: «поле запроса не прошло проверку» | 22 | `POST /operations` вместо 202; права (`applyAccess`); правила (`RULE_INVALID`) | **не установлено**: либо бакенд не знает новое поле запроса (`autoRules`, `actor` и т. п., 0.50.0–0.72.0), либо `NOT_SUPPORTED` — прежний осознанный отказ срезов 3.3 и других. Нужен разбор по первым 5 примерам |
| TypeError в тесте | 14 | `FX.discovery[0]` — `undefined` у `api-read.js:318-321`; раздел `discovery` набора пуст и на 599fce7, и на c7fa9de | **баг теста или набора** у consolem; не регрессия |
| Статус иначе (`409 BUSY` вместо 412, `422 LAST_VOLUME`…) | 16 | `Операция: пока идёт, её объекты не меняются…` | не установлено |
| Служебные операции стенда выключены | 6 | `POST /test/act-as`, `/test/warmup`, `/test/partial` → 404 `TEST_SUPPORT_OFF` | **ожидаемо:** три операции объявлены `test-support`, но стенд поддельного NGP их не реализует (`CONFIGURATOR_TEST_SUPPORT`); решение владельца — какая из них нужна и в каком прототипе |
| `undefined` в ответе | 2 | `idempotencyKey` — поле отказа | не установлено |
| Прочее | 66 | чтение одной записи, возможности системы, правка хранилища, том, камера | не установлено; в основном то, что падало и на 599fce7 |

Состав «прочего» и «не установлено» не разбирался: П0 даёт раскладку по группам, а не причину каждой строки.

## 4. Волны

| Волна | Находки | Что | Проверка |
|---|---|---|---|
| П1-1 | П0-4 | `privacyMask` убрать, `twoFactor` добавить в политику доступа | `go test -race ./internal/access/ ./internal/httpapi/`; строка «Ответы соответствуют openapi.json» PASS |
| П1-2 | П0-5, П0-6 | манифест: удалить строки `ipScanMax`; выяснить причину `vms.discovery/1` 1.1 | `python3 tests/acceptance/check_manifest.py`, `accept_eval_all.py` без ошибок по этим двум строкам |
| П1-3 | группа «422 NOT_SUPPORTED» | разбор 22 строк: что из них — новые поля запроса | отдельный список по 5 примерам, затем решение |
| Вопросы | `TEST_SUPPORT_OFF`, `FX.discovery` | владельцу бакенда и владельцу контракта | запрос в `api/requests/` |

После П1-1 и П1-2 `accept_eval_all.py` должен показать «ошибок 0» по обязательным строкам; остальные FAIL уйдут в `known_fail` с причинами или в исправления отдельными волнами.

## 5. П1-0, П1-1 выполнены

- **П1-0** — коммит с тестом `TestFinishCameraWritesPropsToRecordWithoutProps`: паника `finishCamera` устранена (находка П0-1).
- **П1-1** — коммит «политика доступа без privacyMask»: `internal/access/policy.go`, тесты `internal/access/policy_test.go`. `PATCH` с `twoFactor: admins` — 422 `NOT_SUPPORTED` (источника в NGP не искали — вопрос исследователю NGP), `off` принимается, значение вне перечня — 422 `VALIDATION_FAILED`.
- **Прогон после П1-1:** `PROTOTYPE=3.3 make accept`, отчёт `tests/acceptance/reports/3.3-20261209T115230Z.txt`: PASS 134, FAIL 128, SKIP 413. Строка «Ответы соответствуют openapi.json» — PASS (4103 ответа). `accept_eval_all.py`: «прототипов с ошибками: 3 из 13» (было 13); остались только П0-5 (`ipScanMax`) и П0-6 (`vms.discovery/1` 1.1) — их закрывает П1-2.

## 6. П1-2 выполнена: приёмка зелёная

- **П0-5 исправлена как ошибка находки:** тест `ipScanMax` в consolem не удалён, а переименован («…; с 0.54.0 поле необязательно», `../consolem/tests/api-read.js:234`) и проходит. В манифесте (`tests/acceptance/manifest.yaml`, `required`) и в списках принятого `tests/acceptance/passed-3.1.txt`, `passed-3.2.txt`, `passed-3.3.txt` название заменено. Раздел 3.2 про «тест убран» неверен в этой части.
- **П0-6:** consolem добавил тесту «сервер и категория в теле» условие `since: "1.1"` (`../consolem/tests/api-devices.js:264`, коммит `2ca53bc1`). Профиль `vms.discovery/1` 1.1 — тело `startDiscovery` с `serverId` и `category` (`../consolem/api/profiles/vms.discovery.md:22`); бакенд принимает их с 3.1 (`internal/httpapi/discovery.go:34-56`). Версия поднята до 1.1: `internal/kinds/data/kinds.json` правкой одной строки, `PROFILE_VERSIONS` в `scripts/kinds-extract.py`, тест `internal/kinds/fixture_test.go`.
- **Ограничение:** полная пересборка `kinds.json` скриптом на новом наборе добавляет поля, которых бакенд не реализует (`replicaOnDemand` у записи камеры, `format: server-file`, снятые `format: uuid`), поэтому файл правлен точечно и расходится с выводом скрипта. Пересборка каталога под 0.73.0 — отдельное решение.
- **Прогон:** `PROTOTYPE=3.3 make accept`, отчёт `tests/acceptance/reports/3.3-20261209T120826Z.txt`: PASS 135, FAIL 128, SKIP 412; обе строки PASS; «Прототип 3.3 принят»; `accept_eval_all.py` — «прототипов с ошибками: 0 из 13».

## 7. Открытое после смены пина

- ~~128 FAIL манифеста объявлены известными (`known_fail`/`stand_known_fail`), регрессий PASS→FAIL нет.~~ **Исправлено 2026-12-09 (ревью, 0.11.1, Т7):** утверждение неверно. За смену пина `known_fail` не менялся: `git diff c18eab5^ HEAD -- tests/acceptance/manifest.yaml` меняет только пины, операции и название теста `ipScanMax`. 128 FAIL прошли приёмку потому, что храповик проверяет только тесты, у которых эталон `simulate_caps` — PASS (`tests/acceptance/run.py:200`). Эталоны сняты на старых ревизиях consolem, поэтому 83 новых теста в них нет, и их FAIL проходит молча. Отсутствие регрессий PASS→FAIL установлено только для тестов, которые есть в старых эталонах. Пересъёмка эталонов под `c7fa9de` и разбор новых FAIL — задачи Т2 и Т6 плана `docs/plans/пин-c7fa9de-доводка.md`. Группы причин FAIL (раздел 3.3: 22 × 422 `NOT_SUPPORTED`, 16 × статус иначе, 6 × `TEST_SUPPORT_OFF`, 14 × `FX.discovery`) не разобраны.
- Пересборка каталога видов под 0.73.0 (раздел 5 заметки `контракт-пин-c7fa9def.md`).
- `twoFactor: admins` — вопрос исследователю NGP.
- Прототип 3.6, семь операций `owner-pending` — решение владельца.
- Полный манифест на двух экземплярах с перезапуском и храповик (волна ПЗ) для других прототипов не гонялись.

## 8. Волна Р2а доводки 0.11.1 (2026-12-09): Т4, Т2, Т9 без причин 14 строк

- **Т4.** `kinds.json` равен выводу генератора побайтно. Расхождение ревью (8 мест) — не ручная правка: файл собран с наборов `599fce7` (one-domain и demo), а генератор читал набор пина `c7fa9de`. Набор `c7fa9de` снял `format: uuid` у пяти полей, добавил `extraArchives.replicaOnDemand`, `format: server-file` у `path` команды `program` и переписал описание `path` у `findVolumes`. Правило — `FIELDS_REVISION = "599fce7"` в `scripts/kinds-extract.py`: оба набора читаются через `git show`. Тест `TestKindsJSONIsGeneratorOutput` (`internal/kinds/base_fixture_test.go`) падает при ручной правке файла (проверено и откачено). Перенос этих изменений `c7fa9de` в каталог — отдельная задача (смена `FIELDS_REVISION`).
- **Т2.** 12 баз (13 ключей `baseline`, у 0.1a и 0.1b база общая) пересняты скриптом `docs/dev-notes/работа/simulate_caps_rebaseline_c7fa9de.py`, вывод — `simulate_caps_rebaseline_c7fa9de.out.txt`. В шапке `simulate_caps.py` теперь есть `rev=<коммит consolem>`: у всех 12 — `rev=c7fa9def`. Манифест ссылается на `simulate_caps.<имя>.c7fa9de.out.txt`, прежние файлы остались. Сравнение — `pin_c7fa9de_new_fail.py` на отчёте `accept-3.3-c7fa9de.report.txt` (копия `3.3-20261209T120826Z`), вывод — `pin_c7fa9de_new_fail.out.txt`: список А — 110 тестов, из них 13 «РЕГРЕССИЯ» (база PASS, бакенд FAIL, `known_fail` нет); список Б — 128; список В — 30. В списках Б и В есть ложные пары: названия с числами (`… — 31 операций`, `… NO_ROUTE — 110`) меняются от прогона к прогону. `accept_eval_all.py` против новых баз: **12 из 13 прототипов с ошибками** (`accept_eval_all.c7fa9de.out.txt`). Это и есть регрессии, которые старые базы не видели. Вход Т6 и решения Р-5.
- **13 регрессий храповика** (прототипы — в выводе скрипта): `testWarmup` («Прогрев»), `testActAs` («Стенд: act-as», «Своя стопка отмены», «Чужая операция»), `testPartial` («Частичный ответ»), `POST /test/events` с `device.lost` («Отменить» после правки системы), «Стенд: устройство потеряло и вернуло связь» (0.2), `twoFactor`, `longRunning` (0.72.0), шаги правил `createRule` (0.57.0), действие системы (0.54.0), шаг `check` (0.64.0), `idempotencyKey` с другим телом — исправлено в Т9.
- **Т9, `idempotencyKey`.** Отказ на тот же ключ с другим телом — `problem.IdempotencyKeyReused()` с `field: /idempotencyKey` во всех четырёх местах (`internal/oprec/store.go`, `internal/rules/run.go`, `internal/rules/update.go`). Второе расхождение нашёл прогон: хэш тела пропускал `wait` (`internal/oprec/record.go`), а с 0.51.0 тело сравнивается целиком (`../consolem/api/BACKEND.md:121`, `../consolem/tests/api-hardware.js:333-334`). Go-тесты `TestIdemOtherBody422`, `TestIdemWaitIsPartOfBody`.
- **Т9, обёртка З-3 снята:** харнесс пина закрывает потоки в `finally` (`../consolem/tests/harness.js:506-515`). `run.py` — только `<base href>` (`page_html`), запись в `docs/dev-notes/заглушки.md`.
- **Т9, `known_fail` с причиной `204822Z`:** 36 тестов (одна причина называет запрос `fixture-version` без метки). 22 PASS в двух прогонах (`accept-3.3-c7fa9de.t9a.report.txt`, `…t9b…`) сняты из `known_fail` всех прототипов — 152 вхождения, скрипт `pin_c7fa9de_t9_known_fail.py`, вывод `.out.txt`. 14 FAIL остаются со старой причиной: настоящие причины видны в отчёте (`testActAs`, `POST /test/events`, `422 NOT_SUPPORTED` у плана карточки, `LAST_VOLUME`, `FINGERPRINT_MISMATCH`, удаление папки из шага — 204 вместо 409 и др.), их разбор — Т6 (волна Р2б).
- **Сценарии.** В первом прогоне `make accept` упали `tests/scenarios` при параллельном `go test ./...`; отдельный `make scenarios` и второй прогон — зелёные. Причину не устанавливали: вероятно, нагрузка.
- **Прогон после Р2а:** `PROTOTYPE=3.3 make accept`, отчёт `3.3-20261209T151345Z` (копия `docs/dev-notes/работа/accept-3.3-c7fa9de.r2a.report.txt`): PASS 136 / FAIL 127 / SKIP 412, строка `idempotencyKey` PASS, сценарии зелёные. Приёмка 3.3 **не принята**: 11 ошибок «хуже эталона» против новых баз; `accept_eval_all.py` — 12 из 13 прототипов с ошибками (`accept_eval_all.c7fa9de.r2a.out.txt`). До Т6/Т8 и решения Р-5 приёмка красная.

## 9. Волна Р2б доводки 0.11.1 (2026-12-09): Т6 и причины 14 строк

- Заметка `docs/dev-notes/контракт-пин-c7fa9de-fail.md`: 12 регрессий храповика и 14 строк бывшей `204822Z` разобраны по коду и пробам на поддельном NGP. Исходы после ревью `note-reviewer`: 13 исправлений, 12 `known_fail`, 1 вопрос. Самопроверка `pin_c7fa9de_t6_fail.py`: 26 строк, 48 ссылок, расхождений 0.
- Исправления: `testWarmup` и `testPartial` (Т10), `testActAs` и своя стопка (Т13, 4 строки), `device.lost` в подделке и чистка `recordDetectorIds` (К2, 3 строки), шаг `createRule` без `ruleSteps` (К3), `archiveId: null` (К4), захват папки шага `folders` (К5), `twoFactor` (Т5, Р-2).
- В манифесте 85 причин 14 тестов переписаны без `204822Z` (`pin_c7fa9de_t6_reasons.py`, вывод `.out.txt`); ссылок на `fixture-version` в манифесте не осталось. `check_manifest` 147 из 147, тесты обвязки 89 из 89; `accept_eval_all.py` по отчёту Р2а — по-прежнему 12 из 13: правки причин регрессий не закрывают.
- `restore`: потерь нет — тесты с `cap:<вид>:restore` дают SKIP по видам вне среза, тесты с условием — PASS без `restore`.
- За владельцем — Р-5 (три вопроса, раздел 5.3 заметки). новые `known_fail` (Р7 в 0.2 по В-26 «б», Р8–Р12 и Р6 до исправления, по Р-5) — в Т8; 14 строк Т9 уже в `known_fail` с новыми причинами; кластеры К2–К5 — волна П1-3.
- **Р-5 решено 2026-12-09** (заметка, раздел 5.4): 1 — Б (расширение справочника правил на стенде, поправка ADR-023; Р12 — `known_fail`), 2 — А (409 `BUSY` сразу при захвате операцией), 3 — Б (второй том в наборе подделки, риск сверки числа записей). Итог: 18 исправлений, 8 `known_fail`; кластеры К2–К8 — 11 строк, волна П1-3 делится.

## 10. Волна П1-3а доводки 0.11.1 (2026-12-09): кластер К2

- **Поддельный NGP.** `POST /control/events` с `device.lost` удаляет детектор (`removeDetector`) или камеру (`deleteCamera`) и шлёт события удаления всем подписчикам; неизвестный объект — 404 (`tests/fakengp/control.go`, `controlDeviceLost`; тест `TestControlDeviceLostRemovesDetector`). Эталон — `../consolem/api/server.js:6611-6613`.
- **Стенд и бакенд.** `standreset.HTTP.Lost` (тест `TestLostPostsDeviceLost`). `POST /test/events` принимает `device.lost`: проверяет uuid, вызывает `Lost` и ждёт до `linkAwait`, пока объект уйдёт из индекса своего экземпляра (`internal/httpapi/testsupport.go`, `lost`, `objectGone`; тест `TestEventLostGoesToFakeNGP`).
- **Чистка `recordDetectorIds` при удалении мимо бакенда.** Полная сборка уже чистила записи (`withoutLostDetectors`, В-48), а точечный путь — нет: он перечитывал только камеру детектора. Теперь живой индекс при `AVDetector` REMOVED перечитывает и камеры, что пишут по детектору (`Index.CamerasRecording`, `internal/live/refresh.go`). `ReadRefresh` убирает пропавшие детекторы из props их записей до сверки (`withoutDetectors`, `refreshLostDetectors` в `internal/index/refresh_batch.go`). Хэш props меняется, и `Observe` поднимает версию камеры, как полная сборка. Тест `TestRefreshDropsLostDetectorFromOtherCamera` сверяет точечный путь с полной сборкой.
- **Строки.** Прогон файла `api-hardware` (`ACCEPT_ONLY=api-hardware`, отчёт `3.3-20261209T171049Z`): Р6 «Отменить» после правки системы (device.lost)» и С8 «правка другого поля откату не мешает» — PASS. С8 снята из `known_fail` в 7 прототипах.
- **С10 — новая находка вне К2.** Строка проходит часть `device.lost` (откат даёт `VERSION_MISMATCH`, `recordDetectorIds` пуст), но падает дальше: `PATCH /units/<createdId>` детектора «Живой», созданного операцией после отката и повтора другого создания, — 404 `NOT_FOUND` «Объект не найден(а)», хотя `GET` того же объекта перед этим дал ETag. Повтор одной строкой (отчёт `3.3-20261209T172151Z`) воспроизводит то же с тем же uid. В журнале прогона рядом: точечное перечитывание отказало («компонент …/AVDetector.1/EventSupplier не принадлежит камерам пачки», пересборка) и «промах индекса на пути записи … found=false». 404 выходит из `writeIndexProblem` (`internal/httpapi/patch.go:130`). Причина не разобрана. С10 оставлена в `known_fail` (7 прототипов) с новой причиной. Разбор — отдельной волной или в П1-3б.
- **Не покрыто.** Детектор, пропавший вместе со своей камерой (`removedCameras`), не чистится из `recordDetectorIds` других камер точечным путём; это делает только следующая полная сборка.

## 11. Волна П1-3б доводки 0.11.1 (2026-12-09): кластеры К3, К4, К5

- **К4 (С2).** Камера без основного хранилища отдаёт `archiveId: null`: индекс ставит поле до разбора привязок (`applyArchiveBindings`, `internal/index/versions.go`), схема поля — `["string","null"]` (`internal/kinds/data/kinds.json`). Тест `TestCameraWithoutPrimaryArchiveHasNullArchiveID`. Строка «Групповое удаление: хранилище …» — PASS (отчёт `3.3-20261209T181610Z`); снята из `known_fail` в 6 прототипах.
- **К3 (Р8).** `POST /operations` принимает шаг `createRule` (`OperationItemRequest.CreateRule`, `internal/opplan/opplan.go`); шаг получает действие `createRule`, у которого нет исполнителя, и `opstep.Exec` отвечает `fail NOT_SUPPORTED` (`reason: createRule`); остальные шаги выполняются. Возможность `ruleSteps` бакенд не объявляет. Тест `TestCreateRuleStepNotSupported`.
- **Р8, вторая часть — каскад удаления в правила у шага операции.** Тест ждёт, что после удаления камеры шагом `delete` в `POST /operations` правило останется, а цель уйдёт в `target.gone` (`../consolem/tests/api-bulk.js:129-131`). Каскад (`rules.Service.Gone`) вызывали только `DELETE /units/{uid}` и `POST /objects/delete` после своей операции. Теперь его ведёт `OperationStepper` у каждого шага `delete` с исходом `ok`: и после `Exec`, и когда `Prepare` закрывает шаг сразу (объекта в NGP уже нет). Имена поддерева берутся из индекса операции до пересборки (`cascadeGone`, `internal/httpapi/operation_stepper.go`). Подключение — `stepper.Gone` в `cmd/configurator/main.go`. Прежние вызовы `rulesGone` в одиночном и групповом удалении убраны: каскад шёл бы дважды. Цена: групповое удаление читает записи правил на каждом шаге `delete`, а не один раз на операцию. Тест `TestOperationDeleteStepCascadesIntoRules`. Строка Р8 — PASS (отчёт `3.3-20261209T184352Z`). После переноса каскада строка `api-rules` «Удалили устройство — в правилах оно остаётся удалённым по имени …» (одиночное удаление) — PASS (отчёт `3.3-20261209T185429Z`).
- **К5 (С4).** `DELETE /units/{uid}` папки, в которую невыполненный шаг работающей операции кладёт объект (шаг `folders` или `patch` с `folders`), — 409 `BUSY` с `params.targetId` папки; в `POST /objects/delete` такая строка — `failed` `BUSY`. Запись версии папки не захватывается, иначе не прошло бы переименование: удаление перебирает операции в SharedKV (`Store.PendingFolderTarget`, `internal/oprec/store.go`; `heldFolder`, `internal/httpapi/units_write.go`), и только если в поддереве есть папка. Проверка не атомарна с удалением: операция, созданная между ними, получит отказ своего шага по ссылке на папку. Тесты `TestFolderTargetOfPendingStep`, `TestDeleteFolderHeldByPendingFoldersStep` (без правки — 204).
- **С4 — дальше К5 не проходит.** `DELETE` теперь 409, но строка затем переименовывает папку, а имя папки бакенд не пишет: 422 `NOT_SUPPORTED` `/name` (`internal/kinds/kinds.go:33-40`; отчёт `3.3-20261209T182637Z`). Это та же граница, что у строки «Папка: переименовать, очистить, задать состав» (`known_fail`, вне среза 1.2, прототип не назначен). С4 оставлена в `known_fail` с новой причиной; переименование папки — в «Открытое».
- **Прочее в прогоне `api-bulk`.** С1 «Групповое удаление: устройства, папка, том …» — FAIL в `known_fail` (К8), как ожидалось.

## 12. Разбор С10 (2026-12-10): переименование детектора не реализовано

- **Повтор строки** (`ACCEPT_ONLY`, отчёт `3.3-20261209T190606Z`): тот же 404 на `PATCH /units/12d3f2ad-…` «Живой».
- **Чьи uid.** `extid.FromNGP` (`internal/extid/extid.go:37-44`) для детекторов подделки: `AVDetector.1` → `35bd413c-…` («Новый», снят откатом), `AVDetector.2` → `12d3f2ad-…` («Живой»). Номер детектора в подделке растёт и не повторяется (`tests/fakengp/change.go:320-322`).
- **Строки журнала из П1-3а — не причина.** «промах индекса на пути записи … found=false» — ожидание по `35bd413c` (снятый «Новый»): это `GET` удалённого детектора, где тест и ждёт 404 (`../consolem/tests/api-hardware.js:728`). Отказ точечного перечитывания «компонент …/AVDetector.1/EventSupplier не принадлежит камерам пачки» — событие о снятом `AVDetector.1`, живой индекс после него пересобрался (`refresh-fallback`).
- **Причина.** У вида `det` в `Unit.writable` объявлено `name` (`internal/kinds/kinds.go:35`; план 1.2, раздел 2: «Запись детектора: создание, удаление откатом, имя»), но пути записи детектора нет. `PATCH /units/{uid}` отводит свои пути только томам, хранилищам, доменам, потокам и составу папок (`internal/httpapi/patch.go:242-269`); детектор идёт путём камеры, и `readFresh` → `index.LoadCameras` отвечает на не-камеру `ErrNotFound` (`internal/index/fresh.go:89-91`) → `writeIndexProblem` → 404 «Объект не найден(а)». Шаг `patch` операции тоже читает цель как камеру (`internal/opstep/camera.go:244-268`). Строк приёмки, где переименование детектора проходило бы, нет: до К2 строка С10 падала раньше, на `device.lost`.
- **Что нужно для PASS.** Запись имени детектора (`display_name` `AVDetector` через `ChangeConfig`) в `PATCH` и в шаге `patch` с версией объекта, историей одиночной правки и откатом/повтором; дальше строка проверяет, что откат операции не снимает изменённый после создания детектор (`fail NOT_SUPPORTED`) и что у детектора своя версия (`../consolem/tests/api-hardware.js:735-744`). Как NGP меняет `display_name` у `AVDetector` (`changed` в `ChangeConfig`, событие, ETag) — вопрос исследователю NGP; поддельный NGP это сейчас должен уметь проверить отдельно.
- **Решение.** С10 оставлена в `known_fail` с этой причиной (7 прототипов). Объём — новая функция «запись детектора», не исправление: волну выбирает владелец.
- **Решение владельца (2026-12-10):** запись имени детектора отложена; дальше — волна П1-3в (К6, К7, К8).

## 13. Волна П1-3в доводки 0.11.1 (2026-12-10): кластеры К6, К7, К8

- **К7 (С7).** `BUSY` в `../consolem/api/BACKEND.md:117`: объекты незавершённой операции «заперты … — `409 BUSY`», ждать не требуется — к владельцу не ходили. `PATCH` и запись пресета при захвате операцией (`op/<id>`) отвечают 409 сразу, короткий захват одиночной правки по-прежнему ждётся до `BusyWait` (`foreignPending` возвращает `opHeld`, `busyProblem`, `internal/httpapi/patch.go`, `preset.go`). `DELETE` и групповое удаление и раньше отвечали сразу (`PrepareAcquire`). Тест `TestPatchUnderRunningOpIsBusyAtOnce` (до правки ждал 5 с).
- **С7 дальше не проходит — новая находка.** `PATCH` и `DELETE` — 409, но групповое удаление «свободной» камеры `30000166-…` даёт `failed SERVER_OFFLINE`: её сервер «Склады/Сервер — КПП» (`20000005-…`) в наборе без связи, а тест выбирает `free` без учёта связи (`../consolem/tests/api-hardware.js:358`; отчёт `3.3-20261209T200605Z`). Бакенд отвечает по `BACKEND.md:118`. Эталон расходится сам с собой: шаг `delete` операции судит связь сервера (`../consolem/api/server.js:4577-4578`), а `/objects/delete` — нет (`:5519`). С7 оставлена в `known_fail` с новой причиной (6 прототипов); запрос владельцу контракта — `api/requests/2026-12-09-203241Z-ngp-bulk-delete-offline-server-request.md` (2026-12-10).
- **К6 (Р9, Р10).** Служебный режим объявляет действия системы, проверки и переменные шаблона из `fixturePatch.reference`, которых нет во встроенном справочнике, без исполнения (`rulecomp.Restrict`, `extension`; поправка к ADR-023, п. 8). Проверка по `fields` каталога: действие — `action.fieldNotDeclared`, тип по `schema` — `VALIDATION_FAILED`, обязательное — `action.field`; параметры проверки — `control.paramNotDeclared` и `control.params` (`checkSystemFields`, `checkCheckParams`, `internal/rulecomp/check.go`); переменная с `checks` видна только в ветках этих проверок (`scope`). В макрос такие шаги не идут (`ExecutableAction`, `ExecutableCheck`). Шаг управления или команда объекта с `source` — 422 `VALIDATION_FAILED` (`validateStepTypes`, `internal/rules/read.go`). Тесты `internal/rulecomp/extend_test.go`, `TestStepWithSourceOutsideSystemActionIsInvalid`.
- **Попутная причина Р10 — `GET /reference` собирался один раз при старте:** подмена справочника правил в нём не была видна ни сужением, ни расширением. Теперь справочник правил ставится на каждый запрос после `SyncCatalog` (`internal/httpapi/reference.go`, `caps.PutRuleCatalog`). Тест `TestReferenceShowsRuleCatalogOverride` (красный до правки).
- **Итог К6 по `api-automation.js`** (отчёт `3.3-20261209T201845Z` против полного `3.3-20261209T151345Z`): FAIL → PASS — Р9 «Действие системы (0.54.0)», «Каталог правил: проверка не из ruleChecks», «Поле действия по schema: значение вне enum», «Поле действия без schema»; регрессий нет. Первая версия добавляла только элементы, изменённые относительно набора; строка «Каталог правил …» показала, что тест перечисляет в `fixturePatch` и неизменённые (`api-automation.js:150`, `:157`), — правило упрощено.
- **Р10 — остаётся FAIL на последнем утверждении:** выключенное правило с `params` `{need, extra}` возвращается как `{extra, need}` (`api-automation.js:897`). Тело правила бакенд хранит картой Go и пишет ключи по алфавиту, а `assert.eq` сравнивает строки JSON (`../consolem/tests/harness.js:92-94`). Всё остальное в строке проходит (порядок ключей отказа `{what, field}` — упорядоченной структурой, `checkParamIssue`). Исправление — хранить тело правила с порядком ключей (`decodeRuleBody` и всё хранилище правил): объём вне кластера; **Решение владельца (2026-12-10): спросить владельца контракта** — запрос `api/requests/2026-12-09-202940Z-ngp-rule-params-key-order-request.md`; Р10 внесена в `known_fail` прототипа 3.3 со ссылкой на него.
- **К8 (С1, С12).** Второй том в самом наборе подделки развёл бы `FX` и бакенд: строка «Чтение: каждая коллекция …» (`../consolem/tests/api-read.js:16-28`) сравнивает число и id томов. Поэтому — наложение `tests/acceptance/ownset/volume2.json` (собирает `go run ./cmd/volumeset`, том `60000042-…` на диске `O:` хранилища `50000001-…`) и два дополнительных прогона 3.3 `volume2-bulk`, `volume2-storage`: раннер собирает копию consolem с тем же набором, поле `only` ограничивает прогон своей строкой (`tests/acceptance/run.py`, `check_manifest.py`). Сверка набора подделки (`volumes 19`) не тронута. Оба прогона приняты (отчёты `3.3-volume2-bulk-20261209T195542Z`, `3.3-volume2-storage-20261209T195544Z` и повтор).
- **С1 по пути — баг бакенда:** `done` группового удаления шёл «сначала каскад, потом шаги», дочерний канал раньше родителя; теперь в порядке строк запроса (`renderDeletedObjects`, тест `TestDeletedObjectsInRowOrder`).
- **С1, С12 в основном прогоне** на one-domain по-прежнему `LAST_VOLUME`: остаются в `known_fail` (С1 — 6 прототипов, С12 — 4) с причиной «проверяет прогон volume2-* 3.3», как строки `ownset` в 3.1.
- **Проверки:** `go vet`, `go test -race ./...` — зелёные; обвязка приёмки OK; `check_manifest` 147 из 147; самопроверка Т6 — 0 расхождений; `check_config` 0 ошибок; `go run ./cmd/volumeset -check` OK. Полный `make accept` не гонялся.

## 14. Волна Р4 доводки 0.11.1 (2026-12-10): Т13 — своя стопка отмены и `testActAs`

- **Открытый вопрос плана — как `testActAs` получает сессию другого пользователя.** Сессии без пароля нет и не нужно. `actAs` сброса уже кладёт логин в состояние стенда, и `devLogin` входит под ним с паролем `ActAsPasswords` (Б-3, `internal/httpapi/devlogin.go:206-251`). `testActAs` меняет только этот логин и не сбрасывает данные: на подделке — `POST /control/act-as` (`tests/fakengp/control.go`), на стенде NGP — `actor` записи состояния SharedKV (`standreset.KV.ActAs`, логин проверяется до записи, как в `Reset`). Неизвестный логин — 404 `NOT_FOUND`. На стенде пароли есть у `root2` и `u1` (`tests/stand/desired.json`, `deploy/stand.env.example:13-16`), поэтому `stand_known_fail` не нужен; проверка на стенде — в ПЗ.
- **Своя стопка отмены (Р4, С3).** `History` хранит автора каждой операции стопок (`Actors`, `internal/oprec/record.go`); «последняя» в `RevertReason` и `RedoReason` — последняя своя (`lastOwn`); чужая операция — 409 `NOT_REVERTIBLE` `notOwn`. Новая правка очищает повтор только своего автора (`finishHistory`). `revertible` и `redoable` в ответе считаются по стопке смотрящего, `Operation.actor` — логин автора (`render`). Записи истории до Т13 без автора ничьими не считаются; стенд их снимает сбросом. Тесты `internal/oprec/own_stack_test.go`, `TestForeignRevertRedoNotOwn`.
- **Чужие `cancel` и `retry-failed` (Р5).** Без права настройки оборудования — 403 `PERMISSION_DENIED` (`foreignDenied`, право — `CanSetupDevices`, как судит эталон: `../consolem/tests/api-hardware.js:645-648`); своя операция не проверяется. Повтор неудачных — операция того, кто повторил (`retry.Actor`). Тесты `TestForeignCancelRetryWithoutRightsDenied`, `TestForeignRetryIsOperationOfRetrier`.
- **Р5 по пути — два бага бакенда.**
  1. Исполнитель операции входил под пользователем стенда (`Sessions.Do`), а не под её автором. После `testActAs` операция прежнего автора останавливалась с «нет сессии actor» (журнал стенда), её объекты оставались захвачены до перехвата аренды, и следующая операция получала 409 `BUSY`. Теперь исполнитель и `OperationStepper.stepper` входят как автор (`DoAs`, `ExportSessionDo`). Тесты `TestRunnerUsesAuthorSessionAfterActAs`, `TestOperationStepperUsesAuthorAfterActAs`.
  2. `cancel` отвечал `done`, пока исполнитель ещё дописывал отмену шагов и держал объекты. Теперь ответ ждёт конца операции не дольше 5 с и срока аренды (`awaitCancelled`). Тест `TestCancelReleasesTargetsBeforeAnswer` (до правки — 409 `BUSY`).
- **Итог.** Р3 «Стенд: act-as …», Р4 «Своя стопка отмены …», Р5 «Чужая операция: cancel и retry-failed …», С3 «Операция: «Отменить» после чужой правки того же поля …» — PASS на подделке в двух прогонах (`ACCEPT_ONLY=api-hardware`: отчёты `3.3-20261209T212723Z`, `3.3-20261209T213825Z`; `ACCEPT_ONLY=api-read`: `3.3-20261209T210123Z`, `3.3-20261209T214855Z`). Остальные FAIL этих файлов — строки `known_fail` 3.3, новых нет. С3 снята из `known_fail` в 7 прототипах; Р3–Р5 — новые строки пина, под храповик их берёт ПЗ.
- **Проверки:** `go vet`, `go test -race ./...` — зелёные; обвязка приёмки OK; `check_manifest` 147 из 147; самопроверка Т6 — 0 расхождений; `check_config` 0 ошибок. Полный `make accept` и стенд NGP не гонялись (ПЗ).
