# Образец W2C: что переносимо на бакенд конфигуратора поверх NGP

Рабочая заметка к документу 14. Вопрос: что из работы курса над бакендом W2C (`VMS/11-backend/`) можно взять в бакенд, который подключает WebUI consolem к NGP (NativeBL, C++/gRPC), а что привязано к платформе W2C.

## 0. Краткий вывод

- **Кода бакенда W2C нет.** Урок `VMS/11-backend/` — это нормы (спецификация), данные соответствия, приёмочные сценарии в виде текста и данные ассистента. Бакенд по этим нормам курс собирается сгенерировать позже, «с нуля» по готовому уроку. Стек не выбран: структуру кода нормы отдают реализации.
- **Контракт устарел.** Урок закреплён на consolem 0.2.0 (126 операций), текущий consolem — 0.12.0 (130 операций). Разница по путям невелика: добавлены четыре операции, удалённых нет. Но байты разные, и W2C-таблицы профиля и судьбы операций придётся сверять заново.
- **Приёмку без изменений взять нельзя.** Переносимо ядро: тесты самого consolem (`tests/api-*.js`), которые бьют в любой адрес бакенда, и приём «профиль возможностей» — таблица, где каждая проверка помечена `in` / `skip` / `out` с причиной. Собственные сценарии W2C (1419 шагов) переносимы только как перечень случаев, которые тесты consolem не видят. Их шаги на четверть состоят из дверей и директив стенда W2C.
- **`mapping.tsv` — не карта «операция → вызов».** Это карта «поле записи consolem → место хранения в W2C» (610 строк, 6 колонок). Карта «операция → куда идёт» у W2C — отдельная таблица в нормах главы V/11.2 (126 строк). Для NGP аналог второй таблицы уже есть — карта операций документа 10. Её нужно дополнить тремя операциями журнала. Аналог первой стоит завести: «поле Unit → поле protobuf NGP, направление».
- **Повторить стоит** форму отказа (`Problem` без своих кодов, `NO_ROUTE` до разбора запроса), объявление возможностей в `GET /reference`, версию записи как непрозрачную строку из версий частей, долговечную память `idempotencyKey`, правило «после 5xx исход узнают чтением», таблицу перевода ленты изменений в SSE и порядок проверок записи. Специфичны для W2C: билет обратного вызова через консоль, пакетная запись B9 с `cas`, индексы хранилища как версии, длинный опрос `/changes`, UUID v5 по месту строки, заголовок `X-W2C-Loopback`.
- **Правил TDD в курсе нет.** Есть формат задания на реализацию, пригодный для нас: глава норм N0–N5, затем «Implementation decides» и «Readiness checklist» с меткой способа проверки, плюс «Pitfalls» и «Done when» в инструкции реализации. Порядок работы курса тоже пригоден: спецификация → проба чтением → генерация → один зачётный прогон; ревью двумя разными моделями.

## 1. Источники и ревизии

| Репозиторий | Ветка | Коммит | Рабочее дерево |
| --- | --- | --- | --- |
| `../server-vms-course` | `main` | `81244832f` | 2034 изменённых файла вне `VMS/11-backend/`; `git diff --stat` даёт равное число вставок и удалений (382311/382311): вероятно, переводы строк. Каталог урока чист. |
| `../consolem` | `main` | `590e3cc` | чисто |
| `../ngp.axxon` | `task/ai-bootstrap` | `13eb1a57fb` | чисто; в этой заметке только поиск по proto |

Ревизия курса совпадает с заданием (`81244832f`). Реестр собирает скрипт `notes/14-работа/inventory_w2c.py` (вывод — в `w2c-inventory.json`). Сверку с картой документа 10 делает `notes/14-работа/compare_operation_map10.py`.

Вывод `inventory_w2c.py` (сокращён):

```text
lesson files: 96 {'.md': 67, '.json': 18, '.tsv': 8, '.sha256': 1, '.html': 1, '.yaml': 1}
Source files with NO_ROUTE: []
sha256 W2C copy: 200d203d…f7124 pinned file: 200d203d…f7124
sha256 consolem HEAD 590e3cc : f429813b…f821 same: False
sha256 consolem @cb728a4 blob: 200d203d…f7124
info.version W2C / consolem: 0.2.0 / 0.12.0
operations W2C / consolem: 126 / 130 schemas: 179 / 194
only in W2C: 0 []
only in consolem: 4 ['GET /journal/export', 'GET /journal/facets', 'GET /journal/kinds', 'GET /units/{uid}/pos/raw']
consolem tests/api-*.js HEAD / @cb728a4: 19 / 16
ProblemCode W2C / consolem: 45 / 50 new: ['CERTIFICATE_EXPIRED', 'CERTIFICATE_INVALID', 'KEY_MISMATCH', 'PORT_TAKEN', 'SCHEDULE_OVERLAP'] gone: []
mapping.tsv header: ['kind', 'field', 'vms', 'vms_field', 'way', 'note'] rows: 610 comments: 1 widths: {6: 433, 5: 177}
mapping way: {'read': 309, 'both': 187, 'const': 50, 'write': 37, 'none': 27}
mapping vms target: {'cam': 145, 'console door': 130, 'auto': 101, '—': 90, 'rec': 63, 'other': 27, 'det': 19, 'detjob': 13, 'detedge': 11, 'backend': 6, 'live': 2, 'exp': 2, 'domain': 1}
fate table V/11.2 N1.2: {'rows': 126, 'first_line': 55, 'last_line': 180, 'fates': {'translated': 116, 'NO_ROUTE': 7, 'stand': 3}}
profiles: {'profile_rows': 126, 'profile': {'in': 116, 'out': 7, 'stand': 3}, 'profile_tests_rows': 361, 'profile_tests': {'in': 68, 'out': 206, 'skip': 87}, 'profile_tests_files': 17}
acceptance/4: {'scenarios': 45, 'steps': 1177, 'step_kinds': {'contract API (console2 /api/)': 740, 'W2C doors (store/holder/console, not /api/)': 210, 'stand directive (@...)': 159, '@manual': 66, 'other': 2}}
acceptance/8: {'scenarios': 12, 'steps': 242, 'step_kinds': {'contract API (console2 /api/)': 144, 'W2C doors (store/holder/console, not /api/)': 62, 'stand directive (@...)': 33, '@manual': 3}}
vectors: export-repeat-digest 16, plan-check 134, rules-neutral 24, rules-words 168, turn 19, zone-mask 6
harness tools: list_subsystems, get_manifest, get_schema, find_units, field_values, list_table, propose_plan, ask_admin, refuse
```

Вывод `compare_operation_map10.py`:

```text
rows in map10: 127 current operations: 130
in current contract, absent in map10: 3 ['exportJournal (GET /journal/export)', 'listJournalFacets (GET /journal/facets)', 'listJournalKinds (GET /journal/kinds)']
in map10, absent in current contract: 0 []
```

## 2. Что лежит в `VMS/11-backend/`

### 2.1. Состав: нормы и данные, кода нет

Урок описывает подсистему `backend` платформы W2C. Она отдаёт WebUI контракт consolem и переводит каждый вызов в двери (HTTP-маршруты) консоли платформы (`../server-vms-course/VMS/11-backend/README.md:13`). Состав урока по реестру — 96 файлов: 67 Markdown, 18 JSON, 8 TSV, один YAML-манифест, одна HTML-оболочка, один файл SHA-256. Исполняемого кода в уроке нет.

| Часть | Что это | Ссылка |
| --- | --- | --- |
| `spec/11.K-backend.norms.md`, K = 1…20 | Нормы по главам: единица и манифест, контракт, соответствие видов, чтение и запись, поток, стенд, ассистент, права, экспорт | `../server-vms-course/VMS/11-backend/README.md:21` |
| `spec/11-backend.README.md` | Инструкция для реализации: входы и приоритет, что создать по главам, порядок, «Pitfalls», «Done when» | `../server-vms-course/VMS/11-backend/spec/11-backend.README.md:1` |
| `backend.subsystem.yaml` | Манифест подсистемы для платформы W2C: исполняемый файл `/usr/lib/backend/worker`, таблицы, двери | `../server-vms-course/VMS/11-backend/backend.subsystem.yaml:23` |
| `consolem.openapi.json` + `.sha256` | Закреплённая копия контракта consolem | `../server-vms-course/VMS/11-backend/README.md:46` |
| `backend.shell.html` | `index.html` сборки consolem байт в байт; WebUI отдаёт консоль W2C, а не бакенд | `../server-vms-course/VMS/11-backend/README.md:50` |
| `data/` | `mapping.tsv`, `kinds.json`, `profile.tsv`, `profile-tests.tsv`, `refusal-words.tsv`, `rule-catalog.json` | `../server-vms-course/VMS/11-backend/spec/11-backend.README.md:15` |
| `acceptance/4`, `acceptance/8` | Сценарии приёмки текстом (TSV на языке директив стенда) | `../server-vms-course/VMS/11-backend/acceptance/4/README.md:9` |
| `harness/` | Данные **LLM-ассистента** конфигурации: системный текст и девять инструментов модели. Это не обвязка тестов | `../server-vms-course/VMS/11-backend/README.md:132` |
| `vectors/` | Векторы (таблицы вход → ожидаемый выход) для ассистента, растра зоны и дайджеста повтора экспорта | `../server-vms-course/VMS/11-backend/README.md:223` |
| `ru/` | Русские переводы и лекция; не входят в выгрузку | `../server-vms-course/VMS/11-backend/README.md:3` |

Кода бакенда нет и вне урока. В `Source/` нет ни одного файла со словом `NO_ROUTE` (вывод реестра: `Source files with NO_ROUTE: []`). `Source/` — замороженный свидетель прежних реализаций, а новые реализации курс генерирует по спецификации с нуля (`../server-vms-course/CLAUDE.md:32`, `../server-vms-course/CLAUDE.md:33`). Приёмка W2C прямо говорит, что первый прогон будет с первой генерацией V/11, а до неё сценарии — текст нормы (`../server-vms-course/VMS/11-backend/acceptance/4/README.md:9`).

### 2.2. Стек, структура, запуск

- **Стек не задан.** «The structure of the code is left to the implementation within the canon» (`../server-vms-course/VMS/11-backend/spec/11-backend.README.md:21`). Манифест называет только путь исполняемого файла (`../server-vms-course/VMS/11-backend/backend.subsystem.yaml:23`). Генерация курса идёт линиями Go и Python; линия Python приостановлена (`../server-vms-course/ПРАВИЛА-РАБОТЫ.md:34`).
- **Запуск — только на платформе W2C.** Бакенд — рабочий процесс подсистемы. Консоль передаёт ему запрос вместе с билетом (ticket) на этот один запрос, и процесс вызывает двери консоли обратно по билету, только из закрытого списка (`../server-vms-course/VMS/11-backend/README.md:15`). Своих прав и своего состояния у процесса нет (`../server-vms-course/VMS/11-backend/spec/11.1-backend.norms.md:82`). API живёт под `/backend/api/` консоли (`../server-vms-course/VMS/11-backend/README.md:17`).
- **Порядок.** Сначала платформа с нормами B (билет, лента, пакетная запись), потом `backend` (`../server-vms-course/VMS/11-backend/spec/11-backend.README.md:54`). Для NGP этот порядок означает: бакенд W2C нельзя «поднять» отдельно и посмотреть, как он работает.

### 2.3. Версия контракта

Урок закрепил `api/openapi.json` форка consolem на коммите `cb728a42cf…`, версия 0.2.0, 126 операций (`../server-vms-course/VMS/11-backend/README.md:47`, `../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:24`). SHA-256 копии в уроке равен файлу `.sha256` и блобу `api/openapi.json` на коммите `cb728a4` в локальном consolem: `200d203d…f7124`. Текущий `../consolem/api/openapi.json` на `590e3cc` даёт `f429813b…f821` — байты другие.

| Признак | W2C (`cb728a4`) | consolem `590e3cc` |
| --- | --- | --- |
| `info.version` | 0.2.0 | 0.12.0 |
| Операций | 126 | 130 |
| Схем | 179 | 194 |
| Кодов `ProblemCode` | 45 | 50 |

Новые операции: `GET /journal/export`, `GET /journal/facets`, `GET /journal/kinds`, `GET /units/{uid}/pos/raw`. Удалённых нет. Новые коды: `CERTIFICATE_EXPIRED`, `CERTIFICATE_INVALID`, `KEY_MISMATCH`, `PORT_TAKEN`, `SCHEDULE_OVERLAP`. Изменения тел операций и схем реестр не сравнивал: это открытый вопрос (раздел 7).

Правило W2C на смену контракта переносимо дословно: новая правка контракта — новая сверка (коммит, копия, SHA-256, таблица судеб), а до неё действует закреплённый коммит (`../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:31`). Реализация читает контракт из выгрузки, а не из репозитория форка (`../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:29`).

## 3. Обвязка приёмки

### 3.1. Три слоя проверок W2C

1. **Тесты API самого consolem** (`tests/api-*.js` на закреплённом коммите) против стенда в профиле возможностей — основа приёмки (`../server-vms-course/VMS/11-backend/README.md:220`).
2. **Собственные сценарии** `acceptance/4` (45 сценариев, 1177 шагов) и `acceptance/8` (12 сценариев, 242 шага) — только то, что тесты consolem не видят. Колонка «What the consolem test does not see» обязательна (`../server-vms-course/VMS/11-backend/acceptance/4/README.md:8`, `../server-vms-course/VMS/11-backend/acceptance/4/README.md:79`, `../server-vms-course/VMS/11-backend/acceptance/8/README.md:43`).
3. **Векторы** ассистента и чистых функций, которые исполняет «драйвер `backend`» (`../server-vms-course/VMS/11-backend/README.md:223`).

`harness/` к приёмке API не относится: это системный текст и девять инструментов модели ассистента (`../server-vms-course/VMS/11-backend/README.md:134`, `../server-vms-course/VMS/11-backend/README.md:135`).

### 3.2. Как тесты consolem запускаются против бакенда

Страница `tests/api.html` consolem умеет бить в любой адрес. `tests/api.html?api=https://адрес` — тестовый стенд бакенда; нужны служебные операции `/test/…` и CORS (`../consolem/tests/harness.js:10`). Клиент создаётся с `baseUrl` из параметра (`../consolem/tests/harness.js:46`). Перед тестом страница вызывает `POST /test/reset` и падает, если ответ не 200 (`../consolem/tests/harness.js:91`, `../consolem/tests/harness.js:92`). Время двигает `POST /test/clock` (`../consolem/tests/harness.js:148`). Что система умеет, страница берёт из `GET /reference` → `capabilities` и пропускает неподдержанное (`../consolem/tests/harness.js:6`, `../consolem/tests/harness.js:275`).

Это и есть переносимое ядро: бакенд NGP проверяется тем же набором тестов consolem без правки тестов. Цена — бакенду NGP нужны `POST /test/reset` (сброс к эталонному набору) и, по желанию, `POST /test/clock`.

W2C добавляет к этому три приёма, все переносимы:

- **Профиль операций** `data/profile.tsv`: строка на каждую операцию контракта, `in` / `out` (`404 NO_ROUTE`) / `stand` (`/test/*`); 116 / 7 / 3 из 126. Строки `in` совпадают со списком `capabilities.operations`, расхождение — правка таблицы, а не тихая подмена (`../server-vms-course/VMS/11-backend/spec/11.6-backend.norms.md:43`).
- **Таблица тестов** `data/profile-tests.tsv`: строка на каждую проверку страницы, `in` / `skip` / `out` с причиной; 68 / 87 / 206 из 361 (`../server-vms-course/VMS/11-backend/data/profile-tests.tsv:1`). Судит драйвер стенда: один полный прогон, затем сверка отчёта с таблицей. Строка `in` — только PASS, `skip` — только SKIP, `out` не судится, имя без строки — провал (`../server-vms-course/VMS/11-backend/spec/11.6-backend.norms.md:50`).
- **Правило переноса строки.** Строка уходит из `in` в `out` только с нормой в качестве причины; провал без такой причины — ошибка бакенда, а не правка таблицы (`../server-vms-course/VMS/11-backend/spec/11.6-backend.norms.md:53`).

Драйвера стенда в курсе нет: генераторы `tools/normgen/` строят тесты для уроков платформы (P/01), а не для VMS/11 (`../server-vms-course/tools/normgen/gen_tests.py:1`). Значит, «драйвер, который сверяет отчёт страницы с таблицей», для NGP пишется заново. Это небольшой скрипт: разобрать отчёт страницы и сравнить с TSV.

### 3.3. Можно ли использовать без изменений

| Часть | Без изменений? | Почему |
| --- | --- | --- |
| Тесты consolem `tests/api-*.js` | Да, если бакенд NGP реализует `/test/reset` | Страница берёт адрес из параметра и пропускает неподдержанное по `capabilities` (`../consolem/tests/harness.js:6`) |
| `profile.tsv`, `profile-tests.tsv` | Нет, только форма | Привязаны к `cb728a4` (361 проверка, 16 файлов тестов); файлов `tests/api-*.js` в consolem сейчас 19, на `cb728a4` было 16 (вывод реестра, раздел 1); причины `out` — нормы W2C |
| `acceptance/*/scenarios.tsv` | Нет | 740 + 144 шага бьют в контракт, но 210 + 62 шага идут в двери W2C (`member m1 store`, `holder …`, консоль без `/api/`), ещё 159 + 33 — директивы стенда W2C (`@domain`, `@start worker`, `@sigkill`) (вывод реестра). Стенд — домен `m1` с манифестами подсистем W2C (`../server-vms-course/VMS/11-backend/acceptance/4/README.md:13`) |
| Перечень случаев из колонки «What the consolem test does not see» | Да, как список | Случаи заданы словами контракта: второй человек с меньшими правами, повтор `idempotencyKey` после перезапуска, `Last-Event-ID` после перезапуска, 428/412 (`../server-vms-course/VMS/11-backend/acceptance/4/README.md:27`, `../server-vms-course/VMS/11-backend/acceptance/4/README.md:30`, `../server-vms-course/VMS/11-backend/acceptance/4/README.md:35`) |
| Векторы `plan-check`, `turn`, `rules-*` | Нет | Мир векторов — консоль W2C (`stand3.console.json`, `vms.console.json`) и инструменты ассистента по манифестам W2C |
| Векторы `zone-mask`, `export-repeat-digest` | Возможно | Это чистые функции над полями контракта (`DetectorZone`, тело `createExport`) (`../server-vms-course/VMS/11-backend/vectors/zone-mask/README.md:5`, `../server-vms-course/VMS/11-backend/vectors/export-repeat-digest/README.md:5`); переносимы, если NGP примет те же правила растра и дайджеста — решение владельца |

Отдельный урок W2C для эталонного набора стенда: набор продукта невыразим целиком, поэтому стенд даёт свой набор под именем `one-domain`, а после каждого сброса заглушка обновляет `version` в объектах `FX` на месте (`../server-vms-course/VMS/11-backend/spec/11.6-backend.norms.md:93`, `../server-vms-course/VMS/11-backend/spec/11.6-backend.norms.md:101`). Для NGP та же задача возникнет: версии NGP после сброса тоже будут новыми.

## 4. `data/mapping.tsv`

### 4.1. Структура

- Первая строка — комментарий с описанием формата, вторая — заголовок `kind  field  vms  vms_field  way  note` (`../server-vms-course/VMS/11-backend/data/mapping.tsv:1`, `../server-vms-course/VMS/11-backend/data/mapping.tsv:2`).
- Данных — 610 строк (скрипт): 433 с примечанием, 177 без него.
- `kind` — код вида из `GET /kinds` или схема контракта вне ядра (`Rule`, `Reference`); 112 различных значений. Больше всего строк у `camera` (70), `Rule` (32), `volume` (24).
- `field` — путь в записи `Unit` (`uid`, `properties.<имя>`, `status.observed.<имя>`, …), `—` — вид целиком.
- `vms` — место в W2C: таблица подсистемы (`cam` 145, `auto` 101, `rec` 63, …) или дверь консоли (130), `—` у констант (90).
- `way` — направление: `read` 309, `both` 187, `const` 50, `write` 37, `none` 27.
- Полнота: каждая колонка ответов и тел записи переведённых операций (`../server-vms-course/VMS/11-backend/data/mapping.tsv:1`). Реализация обязана читать таблицу, а не зашивать её в код (`../server-vms-course/VMS/11-backend/spec/11-backend.README.md:74`).

Пример строки: вид `domain`, поле `uid`, источник `GET /session`, правило `UUID domain:<domain.root>`, `read` (`../server-vms-course/VMS/11-backend/data/mapping.tsv:4`).

### 4.2. Карта «операция → вызов» у W2C — другая таблица

`mapping.tsv` отвечает на вопрос «из какого места VMS собрано поле записи». На вопрос «куда идёт операция» отвечает таблица N1.2 главы V/11.2: номер, операция, судьба (`translated` / `404 NO_ROUTE` / стенд), куда идёт (`../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:53`). В ней 126 строк, строки 55–180; итог — 116 / 7 / 3, сверено скриптом с `profile.tsv` (`../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:182`).

### 4.3. Можно ли сделать такой же файл для NGP

Да, и половина уже сделана.

- **«Операция → RPC NGP».** Аналог таблицы N1.2 есть: `notes/10-работа/operation-map.json` — 127 строк с полями `operationId`, `method`, `path`, `rpc`, `algorithm`, `kind`, `changes`, `verification`, `evidence`. Против текущего контракта (130 операций) в ней не хватает трёх операций журнала: `exportJournal`, `listJournalFacets`, `listJournalKinds` (вывод `compare_operation_map10.py`). Предложено: дополнить карту этими строками и добавить колонку судьбы для `capabilities` (`translated` / `NO_ROUTE` / `stand`), чтобы из неё строился `profile.tsv`.
- **«Поле → поле NGP».** Аналога `mapping.tsv` нет. Предложено: TSV `kind  field  ngp  ngp_field  way  note`, где `ngp` — RPC и сообщение protobuf, `ngp_field` — путь в сообщении или правило. Колонку `way` с закрытым словарём из пяти значений стоит взять как есть: она сразу говорит, где запись невозможна (`none` → `422 NOT_SUPPORTED`). Бакенд читает таблицу как данные, как требует W2C. Причина — так сверку с новой версией контракта делает скрипт, а не чтение кода.

## 5. Паттерны: что повторить, что специфично для W2C

### 5.1. Повторить

| Паттерн | Что делает W2C | Ссылка | Для NGP |
| --- | --- | --- | --- |
| Отказ — только `Problem` контракта | Свои коды запрещены; 4xx, не выводимый однозначно, — `VALIDATION_FAILED` без `field` | `../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:189` | Повторить. Сделать таблицу «gRPC-статус и причина NativeBL → `code`», как N4 главы V/11.4 (`../server-vms-course/VMS/11-backend/spec/11.4-backend.norms.md:678`) |
| 5xx инфраструктуры | 502/503/504 с `UPSTREAM_UNAVAILABLE`; запись после 5xx могла пройти, исход — чтением | `../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:197` | Повторить для `UNAVAILABLE` и `DEADLINE_EXCEEDED` gRPC |
| `NO_ROUTE` до разбора | Порядок: операции нет в контракте или она не объявлена → 404 до разбора адреса и тела, без вызовов вниз | `../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:237` | Повторить. Само правило задаёт контракт (`../consolem/api/openapi.json:6`), W2C его лишь исполняет |
| Объявление возможностей | `capabilities.operations` = строки `in` профиля; объявленное работает целиком | `../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:217` | Повторить: строить список из карты операций, а не руками |
| `/test/*` только на стенде | Ключ окружения `TEST_SUPPORT=1` и признак петли, иначе `404 TEST_SUPPORT_OFF` | `../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:239` | Повторить ключ окружения; признак петли заменить своим (у NGP нет консоли W2C) |
| Версия записи | `ETag` — непрозрачная строка из версий частей (`"c17.r21-30.d44.h9.i.s.a"`), `If-Match` сравнивается на равенство строк | `../server-vms-course/VMS/11-backend/spec/11.4-backend.norms.md:83`, `../server-vms-course/VMS/11-backend/spec/11-backend.README.md:75` | Повторить приём: камера NGP тоже собирается из нескольких объектов. Части — версии/etag объектов NGP, если они есть (открытый вопрос, раздел 7) |
| Порядок проверок записи | Без `If-Match` → 428; схема тела → 422; цель → 404; схема вида → 422; версия → 412 с `current` | `../server-vms-course/VMS/11-backend/spec/11.4-backend.norms.md:174` | Повторить порядок; курс советует задавать порядок таблицей, а не прозой (`../server-vms-course/skills/lesson-spec/SKILL.md:147`) |
| Память `idempotencyKey` | Всегда, в своей таблице, общей для экземпляров; ключ — SHA-256 от `user`, нулевого байта и ключа; строка «started» пишется до снимка | `../server-vms-course/VMS/11-backend/spec/11.4-backend.norms.md:192`, `../server-vms-course/VMS/11-backend/spec/11.4-backend.norms.md:196` | Повторить: хранилище бакенда (документ 10 относит операции к «состоянию бакенда», `notes/10-работа/operation-map.md:10`) |
| Занятые объекты операции | Пока операция не закончена, другие запросы не меняют её объекты: 409 `BUSY` с `params.targetId` | `../server-vms-course/VMS/11-backend/spec/11.4-backend.norms.md:357` | Повторить; механизм охраны в NGP — свой |
| SSE из ленты изменений | `text/event-stream`, строки `id:` и `data:`; первым идёт `stream.hello`; `Last-Event-ID` → продолжение с позиции; таблица «событие источника → `StreamMessage`» | `../server-vms-course/VMS/11-backend/spec/11.5-backend.norms.md:49`, `../server-vms-course/VMS/11-backend/spec/11.5-backend.norms.md:50`, `../server-vms-course/VMS/11-backend/spec/11.5-backend.norms.md:113` | Повторить форму и таблицу перевода; источник событий NGP — открытый вопрос |
| Не подделывать поток опросом | Источник сообщений — только лента; поток опросом строк запрещён | `../server-vms-course/VMS/11-backend/spec/11.5-backend.norms.md:147` | Взять как правило, если у NGP найдётся лента изменений; иначе — решение владельца |

### 5.2. Специфично для W2C

| Что | Ссылка | Почему не переносится |
| --- | --- | --- |
| Билет второго рода и обратный вызов дверей консоли из закрытого списка | `../server-vms-course/VMS/11-backend/README.md:15` | В схеме документов 05–06 у NGP нет консоли-посредника: бакенд сам вызывает NativeBL по gRPC |
| WebUI отдаёт консоль W2C, оболочка `backend.shell.html` под CSP консоли | `../server-vms-course/VMS/11-backend/README.md:50` | Способ раздачи WebUI в NGP решается отдельно (документы 07, 09) |
| Пакетная запись B9 с `cas` и охранами, версия — индексы хранилища | `../server-vms-course/VMS/11-backend/spec/11.4-backend.norms.md:181` | Свойство хранилища W2C. Документ 10 ведёт запись через `ConfigurationService.ChangeConfig` (`notes/10-работа/operation-map.md:18`); атомарна ли запись камеры из нескольких объектов — открытый вопрос |
| Длинный опрос `GET /changes?after=&wait=` как источник потока | `../server-vms-course/VMS/11-backend/spec/11.5-backend.norms.md:46` | Дверь платформы W2C |
| `uid` как UUID v5 от места строки, `BACKEND_NS` | `../server-vms-course/VMS/11-backend/spec/11.4-backend.norms.md:289` | Приём (стабильный uid из естественного ключа) переносим, место строки — нет |
| `X-W2C-Loopback`, `TEST_SUPPORT` в файле подсистемы | `../server-vms-course/VMS/11-backend/spec/11.6-backend.norms.md:64` | Признак консоли W2C |
| Строки «консоль/хранилище» в `mapping.tsv` (`cam/…`, `rec/…`, `auto/…`) | `../server-vms-course/VMS/11-backend/data/mapping.tsv:4` | Места хранения W2C |
| Ассистент: `harness/`, `vectors/plan-check`, `turn`, `rules-*` | `../server-vms-course/VMS/11-backend/README.md:128` | Привязан к манифестам W2C и модели пилота |

## 6. Правила разработки агентами в курсе

### 6.1. Что есть

- **Порядок работы.** Спецификация → проба (лёгкий проход без кода, модель читает урок как исполнитель) → заморозка → чистая генерация с нуля → один полный зачёт (`../server-vms-course/ПРАВИЛА-РАБОТЫ.md:46`). У пробы есть стандарт: таблица «шаг × сбой», второй читатель, инварианты (`../server-vms-course/ПРАВИЛА-РАБОТЫ.md:49`).
- **Роли моделей.** Ведущая линии ставит задачи и принимает работу, исполнитель пишет код, ревьюверы — другие модели (`../server-vms-course/ПРАВИЛА-РАБОТЫ.md:17`).
- **Ревью.** Каждый ADR — двум ревьюверам; код с распределённым состоянием — отдельное ревью свойств модели, не только слов нормы (`../server-vms-course/ПРАВИЛА-РАБОТЫ.md:60`, `../server-vms-course/ПРАВИЛА-РАБОТЫ.md:61`). Сценарии `@manual` нужно переводить в автоматические (`../server-vms-course/ПРАВИЛА-РАБОТЫ.md:63`).
- **Задача до результата.** Исполнитель получает одну законченную задачу: правки, среду, целевые проверки, исправление дефектов по норме; один координатор проверяет полноту один раз (`../server-vms-course/ПРАВИЛА-РАБОТЫ.md:86`, `../server-vms-course/ПРАВИЛА-РАБОТЫ.md:88`).
- **Своя проверка перед заморозкой** — скриптом в окружении драйвера (`../server-vms-course/ПРАВИЛА-РАБОТЫ.md:53`).

### 6.2. Формат задания на реализацию

Глава норм W2C — готовый шаблон задания:

| Раздел | Что в нём | Пример |
| --- | --- | --- |
| N0 Vocabulary | Слова главы | `../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:16` |
| N1 Form | Нормы по пунктам N1.1… | `../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:20` |
| N2 Doors | Какие входы есть | `../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:229` |
| N3 Pass | Порядок обработки запроса нумерованным списком | `../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:233` |
| N4 Refusals | Таблица «причина → статус → `code` → что делает вызывающий» | `../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:243` |
| N5 Acceptance | Чем проверяется | `../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:253` |
| Implementation decides | Что оставлено реализации | `../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:260` |
| Readiness checklist | Пункты с id и способом проверки («by reading», «API tests») | `../server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:266` |

Инструкция реализации добавляет «Inputs and their priority», «What to create — the result by chapter» с колонкой «Check», «Pitfalls» (норма → возможная ошибка → как сохранить поведение), «Done when» и «On a divergence» (`../server-vms-course/VMS/11-backend/spec/11-backend.README.md:8`, `../server-vms-course/VMS/11-backend/spec/11-backend.README.md:25`, `../server-vms-course/VMS/11-backend/spec/11-backend.README.md:57`, `../server-vms-course/VMS/11-backend/spec/11-backend.README.md:82`, `../server-vms-course/VMS/11-backend/spec/11-backend.README.md:88`). Таблица «Pitfalls» особенно полезна агенту: она называет ошибку заранее.

Навык курса `lesson-spec` требует метку способа проверки у каждого пункта: `[test]`, `[reading]`, `[stand]` (`../server-vms-course/skills/lesson-spec/SKILL.md:134`), и отдельную метку «Scope: production» для требований боевой приёмки (`../server-vms-course/skills/lesson-spec/SKILL.md:127`).

### 6.3. Чего нет

Правила TDD (сначала падающий тест, потом код) в курсе нет: поиск по `*.md` вне истории решений нашёл только упоминание «сначала тест линий на P/01» в ADR-0121 (`../server-vms-course/decisions/0121-источник-спецификации-английский-русский-для-человека.md:147`) — это порядок прогона, а не TDD. Курс опирается на другое: тесты и векторы пишутся до кода как часть спецификации, а генерация затем судится ими. Для нашего задания TDD пришлось бы добавить своим правилом.

## 7. Открытые вопросы

1. **Изменения тел операций 0.2.0 → 0.12.0.** Реестр сравнил пути, `operationId` и `ProblemCode`, но не схемы тел. Нужна отдельная сверка (образец — `notes/08-работа/inventory_openapi.py`).
2. **Источник потока событий в NGP.** В proto есть `PullEvents` с потоковым ответом (`../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Notification.proto:180`). Несёт ли он изменения конфигурации с позицией для `Last-Event-ID`, по реализации не проверено.
3. **Версии частей записи в NGP.** Для составного `ETag` нужны версии или etag объектов NativeBL. Здесь не проверено; документ 10 предлагает `expected_macro_etag` для правил (`notes/10-работа/operation-map.md:30`), для камер вопрос открыт.
4. **Эталонный набор для `/test/reset` на NGP.** Набор consolem невыразим в NGP целиком? Ответ требует сверки `api/fixture.js` с моделью NGP.
5. **Драйвер сверки отчёта страницы с таблицей.** В курсе его нет; объём и формат отчёта страницы `tests/api.html` не изучены.

## 8. Что взять в задание на разработку

1. Закрепить контракт: коммит, копия, SHA-256, правило сверки при смене версии.
2. Карту операций документа 10 дополнить тремя операциями журнала и колонкой судьбы; из неё строить `capabilities.operations` и `profile.tsv`.
3. Завести `mapping.tsv` для NGP с колонками W2C (`ngp` вместо `vms`) и тем же словарём `way`.
4. Приёмка: тесты consolem против бакенда NGP через `tests/api.html?api=…`, таблица `profile-tests.tsv` с причинами, драйвер сверки; свои сценарии — по перечню «что тесты consolem не видят».
5. Нормы задания писать в форме главы W2C: N0–N5, «Implementation decides», «Readiness checklist» с метками `[test]` / `[reading]` / `[stand]`, «Pitfalls».
6. TDD и ревью двумя моделями записать своим правилом: в курсе есть второе, первого нет.
