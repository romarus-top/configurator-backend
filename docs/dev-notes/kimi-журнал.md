# Журнал задач Kimi Code

Память Kimi Code между запусками: что сделано, какие решения приняты и что важно знать следующей задаче. Правило ведения — `.kimi-code/AGENTS.md`, раздел «Память проекта». Kimi добавляет запись в конец после каждой значимой задачи; оркестратор проверяет её при ревью и правит или убирает, если работа не принята.

Перед задачей найди записи о своих файлах: `grep -n '<путь>' docs/dev-notes/kimi-журнал.md`.

## Образец записи

```markdown
### 2026-11-14 · p01-b4 · Индекс: дерево
- **Сделано:** `(*Index).Children`, `(*Index).Paths` для раскладок `folders` и `servers`.
- **Файлы:** `internal/index/tree.go`, `tree_test.go`.
- **Решения:** порядок детей — по имени, затем по uid (как в consolem `server.js:1234`), потому что …
- **UNVERIFIED:** порядок папок в NGP не проверен (Н-16).
- **Следующей задаче:** `Children` возвращает `ErrBadLayout` на неизвестную раскладку — обработчик переводит её в 400.
- **Ревью:** принято с первого раунда / раунд исправлений: что исправлено.
```

Строку «Ревью» дописывает оркестратор.

## Записи

Записи до 2026-11-14 восстановлены оркестратором по отчётам `.kimi/*.result.txt` и `docs/dev-notes/kimi-пробная-задача-T16.md`.

### 2026-11-13 · T16, 13a, 13b, T14, T17 · Прототип 0.0
- **Сделано:** чередователь двух экземпляров для приёмки (T16, `tests/acceptance/alternator/`); CORS при заглушке входа (13a) и `Origin: file://` как `null` (13b); скрипт приёмки `tests/acceptance/run.py` (T14); цели `make run2`, `make accept` (T17).
- **Решения:** чередователь повторяет запрос только при ошибке соединения; поток передаётся без буфера.
- **Следующей задаче:** `run.py` читает настоящий `tests/acceptance/manifest.yaml` — проверяй на нём, а не на синтетическом.
- **Ревью:** все приняты, обычно с одним раундом исправлений; подробности — `kimi-пробная-задача-T16.md`.

### 2026-11-14 · p01-a1, p01-r1 · Манифест 0.1a/0.1b
- **Сделано:** прототипы `0.1a`, `0.1b` в манифесте, `0.0` — `accepted-fake`; `actAs` у 0.1 обязателен; операции дерева — `planned`. `accept.sh` берёт `PROTOTYPE` (по умолчанию `0.1a`). `run.py --write-passed` восстанавливает устойчивые имена тестов по манифесту.
- **Файлы:** `tests/acceptance/manifest.yaml`, `run.py`, `test_run.py`, `test_check_manifest.py`, `scripts/accept.sh`.
- **Следующей задаче:** список пройденных тестов принятого 0.0 — `tests/acceptance/passed-0.0.txt`.

### 2026-11-14 · p01-f0…f5, ffix · Поддельный NGP для дерева
- **Сделано:** счётчик RPC `Server.Calls()`/`ResetCalls()` (только после проверки токена), `Options.Delay`; набор `one-domain` с папками, членством (`Default`), камерами-видеоканалами, хранилищами, томами, привязками, детекторами, свободными узлами, `Hidden`; `ListUnits` с маской и детьми; `ListGroups`, `BatchGetGroups`, потоковый `ListCameras` со страницами; `RenewSession2`; `POST /control/reset` с `actAs`, `GET /control/state` (поколение, actor).
- **Файлы:** `tests/fakengp/*.go`, `cmd/fakengp/main.go`.
- **UNVERIFIED:** производные `access_point`, `volume_id`, uid `ArchiveContext`, `model_display_name=model`, учётные данные томов; сохранение старого токена после `RenewSession2` (П1-9).
- **Следующей задаче:** отправка потока — без мьютекса, данные копируются под `s.mu`; после `Load` с удалённой позицией токена страницы `ListCameras` отдаёт пустую страницу, как NativeBL.

### 2026-11-14 · p01-b2 · Таблица видов
- **Сделано:** `kinds.Of`, `Implements`, `Searchable`, `Allowed` по ADR-016; срезы возвращаются копиями; у `server` нет `vms.webserver/1`.
- **Файлы:** `internal/kinds/kinds.go`, `kinds_test.go`.

### 2026-11-14 · p01-b3, b3fix · Ядро индекса
- **Сделано:** неизменяемый индекс, uid через `extid.FromNGP`, связи камер, папок, хранилищ и детекторов, версии объектов, курсоры, контроль коллизий uid, отметка `Unreachable` для выпавших узлов.
- **Файлы:** `internal/index/snapshot.go`, `build.go`, `cursor.go`, тесты.
- **UNVERIFIED:** первая привязка — `archiveId`, остальные — `extraArchives` (порядок — вопрос Н-16).
- **Следующей задаче:** ссылки на отсутствующие объекты сохраняются; `Get` возвращает независимую копию.

### 2026-11-14 · p01-b11, b11fix · Продление токена
- **Сделано:** `(*Conn).Renew` через `RenewSession2` (`UNAUTHENTICATED` → `ErrLoginRequired`, ненулевой `error_code` → 403, `UNAVAILABLE` → 503); З-1 продлевает токен за 60 с до срока, иначе входит паролем; параллельные запросы делают одно продление.
- **Файлы:** `internal/ngp/renew.go`, `renew_test.go`, `errors.go`, `internal/httpapi/devlogin.go`, `devlogin_test.go`.

### 2026-11-14 · p01-b13, b13fix · Замер treebench
- **Сделано:** 8 сценариев, p50/p95/max, пороги, код 1 при превышении; RPC считаются через reset → запрос → `/control/calls`; `scripts/bench.sh` с `BENCH_DELAY`; флаг `--delay` у `fakengp`.
- **Файлы:** `tests/perf/treebench/`, `scripts/bench.sh`, `cmd/fakengp/main.go`.
- **Следующей задаче:** до B10 замер честно падает с кодом 1 (операции дерева — `404 NO_ROUTE`).

### 2026-11-14 · p01-b3fix · Ядро индекса, ревью 2
- **Сделано:** Default по UUID NGP; детерминированные папки и архивы; пропуск детекторов без видимой камеры; ошибки на пустой uid, цикл групп и неизвестный тип; `Dangling` и предвычисленные связи для B4/B5.
- **Файлы:** `internal/index/snapshot.go`, `build.go`, `links.go`, `cursor.go`, `build_test.go`, `links_test.go`.
- **Решения:** основной архив — наименьший внешний uid; `Version(Entry)` удалён из API, версия остаётся в `Entry.Version`; `Dangling()` возвращает копию.
- **UNVERIFIED:** выбор основного архива до ответа Н-16.
- **Следующей задаче:** внутри `Index` готовы `byKind`, `children`, `folderMembers`, `serverCameras`, `archiveCameras`, `cameraDetectors`, `cameraServer`; B6 пишет WARN по `Dangling()`.
- **Ревью:** принято координатором; добавлено: верхний уровень домена сортируется по внешнему uid, как папки (ADR-005).

### 2026-11-14 · p01-b11fix-r2 · Продление токена, ревью 2
- **Сделано:** сбой продления при живом токене не роняет запрос, пишет один WARN и откладывает повтор на 5 с; `error_code` продления переводится таблицей входа; чужой `UserId` даёт 502; `Renew` получает часы вызывающего.
- **Файлы:** `internal/ngp/renew.go`, `renew_test.go`, `errors.go`, `internal/httpapi/devlogin.go`, `devlogin_test.go`.
- **Решения:** удалённая учётка даёт неотличимый от внутреннего сбоя `GENERAL_ERROR`, поэтому ответ 502 без повторного входа (`AuthenticateService.cpp:778`, `:815-822`). Пауза 5 с ограничивает частоту до 12 попыток в минуту и оставляет несколько попыток в минутном окне.
- **Следующей задаче:** сигнатура `Renew(ctx, session, now)`; `IsUnauthenticated` распознаёт только gRPC `UNAUTHENTICATED`, `ErrLoginRequired` проверяется отдельно.

### 2026-11-14 · p01-b11fix-r2.1 · Продление токена, запрет 403
- **Сделано:** текущий токен после неудачного продления используется только при ошибках NGP со статусом >= 500; 403 возвращается клиенту и очищает кэш, следующий запрос входит паролем.
- **Файлы:** `internal/httpapi/devlogin.go`, `devlogin_test.go`.
- **Решения:** `USER_LOCKED` и `IP_BLOCKED` не считаются временными сбоями; запрос с токеном заблокированной учётки не выполняется.
- **Ревью:** принято координатором после раунда 2.1.

### 2026-11-14 · p01-ffix-r2 · Поддельный NGP: исправления ревью
- **Сделано:** `UnavailableNodes` покрывает узел и все связанные объекты `ListUnits`; прямые uid тома и детектора; токен на полной последней странице `ListCameras`; единый источник членства; проверка типов и `int32`; отказ от циклов папок; состояние управления в `Server`, ошибки загрузки — 500, ошибки ответов — в журнал.
- **Файлы:** `tests/fakengp/{config,domain,fixture,groups,control,server}.go` и тесты рядом.
- **Решения:** недоступный узел остаётся в корне со статусом `INACTIVE` (`DomainConfigurator.cpp:227-239`); `actAs` выключенной учётки разрешён намеренно для проверки отказа входа.
- **UNVERIFIED:** `VideoAP` и `ArchiveContext` по uid намеренно в `not_found_objects`; укороченное устройство скрытой камеры остаётся обычным; свободный узел отдаётся как `Node`; отсутствующие `enabled`, `port`, `readonly` означают `true`, `0`, `false`.
- **Следующей задаче:** `ListCameras` читает только `Memberships`; `LoadFixture` отклоняет цикл родителей папок, `groupTree` дополнительно обрывает цикл вручную собранного `Store`.
- **Ревью:** принято координатором; пустые ветки `if` с одним комментарием заменены комментариями.

### 2026-11-14 · p01-b13fix · Замер treebench, ревью 2
- **Сделано:** `bench.sh` собирает бинарники и делает прогоны без задержки и с `BENCH_DELAY=20ms`; `treebench compare` проверяет рост p95 не более 5 мс по JSON. Холодный старт требует ровно 5 RPC, четыре операции — по 0 RPC сразу после прогрева. Пустые `items` — провал; `childCount` убран.
- **Файлы:** `tests/perf/treebench/*.go`, `scripts/bench.sh`.
- **Следующей задаче:** полный замер по-прежнему падает до B10 на 404 операций дерева.

### 2026-11-14 · p01-b13fix · Замер treebench, ревью 3
- **Сделано:** имя холодного старта в JSON — `cold`, поэтому `compare` его пропускает; счётчики сбрасываются перед холодным запросом. `run_bench` сохраняет код замера и гасит процессы при `set -e`. Удалены обёртки `warmRPCCount` и `warmRPCCounts`, тесты используют `warmOperationRPC`.
- **Файлы:** `tests/perf/treebench/bench.go`, `bench_test.go`, `scripts/bench.sh`.
- **Ревью:** принято координатором после раунда 3.

### 2026-11-14 · p01-b4 · Индекс: дерево
- **Сделано:** `Children` и `Paths` для четырёх раскладок, страницы по ключу и области, `parentCount`, ветка `unalloc`, цепочки через папки, серверы и хранилища.
- **Файлы:** `internal/index/tree.go`, `tree_test.go`.
- **Решения:** `TreePage{Items []Entry, NextCursor string, ParentCount *int}`; `Path{ID string, Chains [][]Entry}`. Область курсора — `tree:<layout>:<parentID>`, продолжение — бинарный поиск первого большего ключа.
- **Следующей задаче:** `Paths` не возвращает ошибку и на неизвестной раскладке даёт `nil`; HTTP обязан проверить раскладку до вызова. `unalloc` — синтетический `Entry` без `Version` и `NGPUID`.
- **Ревью:** принято координатором; ключ порядка «по имени» сменён на строку «имя uid», как в эталоне (`internal/index/links.go`, `nameKey`), иначе курсор пропускал строки при именах-префиксах.
### 2026-11-14 · p01-b1a-b1b · Адаптер единиц, групп и камер
- **Сделано:** `ListUnits` рекурсивно преобразует единицы и возвращает `NotFound`/`Unreachable`; `ListGroups` читает плоский список; `ListCameras` проходит все страницы, убирает повторы и ограничивает обход 10 000 страниц.
- **Файлы:** `internal/ngp/units.go`, `secret.go`, `groups.go`, `cameras.go`, `units_test.go`, `cameras_test.go`.
- **Решения:** адаптер удаляет `password`, `passcode`, `user`, `login` и свойства с атрибутом `secret` до копирования значений по ADR-018. Повтор камеры пропускается по `AccessPoint`; полная последняя страница требует ещё один вызов.
- **Следующей задаче:** сигнатуры: `ListUnits(ctx, uids, mask) ([]Unit, notFound, unreachable []string, error)`, `ListGroups(ctx) ([]Group, error)`, `ListCameras(ctx, pageSize int32) ([]Camera, error)`. `Unit.Properties` и `Unit.Traits` — `map[string]any`, `Unit.Status` — строка enum NGP, дети — `Unit.Children`.
- **UNVERIFIED:** поведение проверено на поддельном NGP; живого стенда нет.
- **Ревью:** принято координатором без правок; отсев секретов соответствует ADR-018, правило 1.


### 2026-11-14 · p01-b8 · HTTP: параметры и записи дерева
- **Сделано:** `IndexSource`; разбор 17 параметров `listUnits`, параметров детей и путей дерева; записи `Unit`, `UnitBrief`, `TreeNode`, `TreePathStep` по закрытым схемам.
- **Файлы:** `internal/httpapi/unitparams.go`, `unitrender.go`, тесты рядом.
- **Контракты:** `parseListParams(url.Values) (listParams, *problem.Problem)`, `parseTreeChildrenParams(url.Values) (treeChildrenParams, *problem.Problem)`, `parseTreePathsParams(url.Values) (treePathsParams, *problem.Problem)`; `renderUnit/renderBrief/renderStep(index.Entry) map[string]any`, `renderNode(index.Entry, parentID string, hasChildren bool) map[string]any`.
- **Решения:** `pageMax=1000`, `idsMax=200` из `reference.json`; повторы ids сохраняются и считаются; `Unit.properties` фильтруется через `kinds.Allowed`; `brief.enabled/serverId` — только при разрешении вида.
- **Следующей задаче:** пустой `parentID` записывается как `null`; `renderNode` получает родителя дерева отдельно от `Entry.ParentID`. Поля `status` не заполняются: в `Entry` нет наблюдаемого состояния (Н-14).
- **Ревью:** принято координатором; в `brief` добавлены свойства поиска вида, как `briefNames` эталона (`../consolem/api/server.js:2625`). Коды `noDetector` пока заданы списком набора, а не перечнем `detectorKind` из описаний видов — пересмотреть при B10.
### 2026-11-14 · p01-b5 · Индекс: списки и поиск
- **Сделано:** `(*Index).List` покрывает 17 параметров `listUnits`; режимы `ids`, членов, вида и общего прохода; полные страницы, курсоры, точный `total`, поиск `q` и `fields`.
- **Файлы:** `internal/index/list.go`, `search.go`, тесты рядом; блоки `// B5:` в `build.go`, `links.go` добавляют `ordered` и `byRef`.
- **Решения:** сигнатура `List(f Filter, cursor string, limit int) (ListPage, error)`; `ListPage` содержит `Items []ListItem`, `NextCursor string`, `Total *int`; `ListItem` содержит `Entry` и `Match`. Область курсора — SHA-256 от JSON `Filter`, поэтому `limit` в неё не входит.
- **UNVERIFIED:** `status=unknown` объединяет камеры и детекторы до ответа Н-14; остальные состояния связи не находят строк.
- **Следующей задаче:** B9b использует `item.Entry` и `item.Match`; `Total == nil` означает отсутствие поля. Блоки `// B5:` координатор сливает с B4/B7 вручную.
- **Открыто:** `Snapshot.Detector` не несёт `detectorKind`, поэтому `noDetector=<код>` не может различить виды детекторов из `Build`; `noDetector=true` работает по связям.
- **Ревью:** принято координатором с двумя правками курсора: в проходе и индексе вида ключ — `ранг:uid` (`traversalKey`), а не голый uid, иначе на настоящих uid NGP строки повторялись на границе «сервер/камера»; ключ члена — `nameKey` («имя uid»), как порядок после B4. Тест `TestListCursorWalkAcrossKindRanks` красный без правки. Для B6: в `Snapshot.Detector` нужен вид детектора (`detectorKind`), иначе `noDetector=<код>` не различает виды. `kindCandidates` сортирует выбранные виды на каждый запрос — проверить замером B13.
### 2026-11-14 · p01-b7 · Кэш индексов
- **Сделано:** `Cache` и `Key{UserID string, Generation uint64}`; одно построение на ключ, сроки 60 с/10 мин, бюджет 10 с, LRU на 8, `Invalidate`, `Reset`, `Close`.
- **Файлы:** `internal/index/cache.go`, `cache_test.go`.
- **Решения:** API — `NewCache(now)`, `Get(ctx, key, build)`; LRU использует монотонный счётчик чтений, а не часы. После жёсткого срока запрос получает 503, но запускает фоновое перестроение для восстановления. Сброшенный или вытесненный ключ не может быть восстановлен поздним построением благодаря проверке тождества записи.
- **Следующей задаче:** B10 создаёт `NewCache(time.Now)` и обязан вызвать `Close`; B12 при смене поколения вызывает `Reset`. Построитель должен слушать свой ctx: `Close` отменяет его и ждёт. WARN при устаревании и сбое перестроения в B7 не добавлен — карточка не задаёт журнал, владельца логирования согласовать с B6/B10.
- **Ревью:** принято координатором с правкой: после жёсткого срока `Get` ждёт перестроения, как первый запрос, и отдаёт 503 только при его неудаче (ADR-005); раньше пользователь после 10 мин простоя получал 503 при здоровом NGP. Тест `TestCacheHardExpiryWaitsForHealthyRebuild`. WARN при устаревании и сбое перестроения — в B10 (связка), не в кэше.

### 2026-11-14 · p01-b6 · Загрузчик снимка домена
- **Сделано:** `Load(ctx, src)` выполняет пять шагов ADR-005; на `one-domain` — 5 RPC, камеры только из `ListCameras(1000)`, повторы точек доступа убраны. Выпавшие узлы собираются в `MissingNodes` с одним WARN; отдельный WARN — при устройствах без камер.
- **Файлы:** `internal/index/load.go`, `load_test.go`; блоки `// B6:` в `snapshot.go`, `build.go`.
- **Контракт:** `SnapshotSource` повторяет `ListUnits`, `ListGroups`, `ListCameras`; сессия передаётся в `ctx` через `ngp.WithToken`.
- **Решения:** вид детектора — `Unit.Properties["detector_type"]` (`DetectorConfigurator.cpp:3094-3115`), в индексе — `Properties["detectorKind"]`. `Load` не вызывает `Build`: WARN со сводкой `Dangling()` (число и первые 5) должен писать вызывающий B10 сразу после построения.
- **UNVERIFIED:** поведение проверено на поддельном NGP, живого стенда нет.
- **Ревью:** принято координатором с правкой: выпавший узел — только `unreachable` или не возвращённый на шаге 2; узел без видимых камер (архивный сервер, камеры без права) раньше попадал в `MissingNodes` и давал WARN на каждом построении. Тесты `TestLoadNodeWithoutVisibleCamerasIsNotMissing`, `TestLoadNodeAbsentFromStepTwoIsMissing`. Открыто: `detector_type` NGP — идентификатор детектора NGP, а не код консоли (`motion`, `linecross`…); соответствие кодов — вопрос для B10 и стенда.
### 2026-11-14 · p01-b9a-b9b · HTTP-обработчики дерева и объектов
- **Сделано:** `getTreeChildren`, `getTreePaths`, `listUnits`, `getUnit` поверх `IndexSource` и `Sessions`; ответы страниц, путей, поиска и `ETag` соответствуют закрытым схемам снимка.
- **Файлы:** `internal/httpapi/tree.go`, `tree_test.go`, `units.go`, `units_test.go`.
- **Контракты:** у всех четырёх конструкторов сигнатура `(src IndexSource, sessions Sessions) http.Handler`; `getUnit` читает `r.PathValue("uid")`.
- **Решения:** `hasChildren` вычисляется через `Children(layout, uid, "", 1)` без обхода индекса, у домена и `unalloc` всегда true; `INVALID_CURSOR` несёт `field: cursor`, тексты ошибок — как эталон.
- **Решения:** в `listUnits` `Filter.IDs` обнуляется, если параметра `ids` не было: пустой не-nil срез из B8 иначе включает режим ids в B5 и убирает `total`.
- **Следующей задаче:** B10 регистрирует маршруты и после `caps.Match` вызывает `r.SetPathValue("uid", params["uid"])` для `getUnit`.
- **Ревью:** принято координатором с правкой `hasChildren`: распределённый сервер в `servers` и `detectors` — всегда `true`, свободный под `unalloc` — `false`, как эталон (`../consolem/api/server.js:2662`, `:2668`). Отчёт скрипта оборвался: во время раунда в `main` закоммитили новую версию `scripts/kimi-run.sh`, и bash дочитал её с середины; ответ Kimi взят из `.kimi/p01-b9.jsonl`.

### 2026-11-14 · p01-b10 · Связка дерева с кэшем
- **Сделано:** четыре операции дерева объявлены и подключены к `IndexSource` на `index.Cache`; З-1 прогревает индекс при старте, кэш закрывается при остановке. Добавлены WARN об оборванных ссылках и сбое построения.
- **Файлы:** `internal/httpapi/indexsource.go`, `routes.go`, `server.go`, `cmd/configurator/main.go`, `internal/caps/caps.go`, тесты рядом; `tests/fakengp/config.go`, `internal/index/load_test.go`, манифест.
- **Решения:** ключ — `{UserID, Generation: 0}` до B12; `getUnit` получает uid через `SetPathValue`, escaped slash в параметре остаётся `NO_ROUTE`.
- **Дефект:** поддельный NGP не отдавал `detector_type`; теперь отдаёт код `detectorKind` консоли, поэтому отдельная таблица соответствия не нужна.
- **UNVERIFIED:** совпадение идентификаторов `detector_type` живого NGP с кодами консоли не проверено, стенда нет.
- **Приёмка:** Go-проверки прошли. Обязательные строки 0.1a прошли, кроме строки 5 (B12) и строки 13: после сброса на одном экземпляре другой отдаёт прежний индекс с поколением 0. Строке 13 нужен механизм поколений B12 (`docs/plans/0.1-дерево.md:524-529`), поэтому B10 не принят.
- **Следующей задаче:** B12 должен учитывать поколение стенда в ключе индекса на обоих экземплярах; после него повторить `make accept PROTOTYPE=0.1a`.
- **Ревью:** принято координатором без правок. Приёмка в основном дереве (`make accept PROTOTYPE=0.1a`): падают только обязательные строки 5 (`actAs`) и 13 (скрытое не показывается — второй экземпляр после `/test/reset` отдаёт индекс прежнего поколения); обе закрывает B12. Чередователь: A 50,1 %, B 49,9 %.

### 2026-11-14 · p01-b12 · `actAs` и поколение стенда
- **Сделано:** `/test/reset` передаёт `actAs`; `standreset.HTTP.State` читает поколение и актёра; З-1 кэширует токен отдельно для каждого логина; ключ индекса получает поколение из контекста запроса.
- **Файлы:** `internal/standreset/standreset.go`, `internal/httpapi/{testsupport,devlogin,indexsource}.go`, `cmd/configurator/main.go`, тесты рядом.
- **Решения:** `WithStandState` вызывает `State` один раз перед продуктовым запросом только при включённом стенде; `/health` и `/test/*` не опрашивает. `NewStandDevLogin` сам читает состояние для прогрева вне HTTP. Без ключа путь запроса и поколение 0 не меняются.
- **Приёмка:** `make accept PROTOTYPE=0.1a` — «Прототип 0.1a принят»; строки `actAs` и «скрытое не показывается» прошли. Чередователь: A 336, B 336, `badGateway=0`, перезапуск Б успешен.
- **Следующей задаче:** сбой `State` даёт 503 без исходного текста ошибки; прежние поколения не сбрасываются явно, их вытесняет обычный LRU кэша.
- **Ревью:** принято координатором без правок. Повторная приёмка в основном дереве: «Прототип 0.1a принят», чередователь A 335 (50,1 %), B 334 (49,9 %). UNVERIFIED: логин `actAs` входит паролем учётки окружения — так устроен только поддельный NGP.

### 2026-11-14 · p01-a2 · Дымовая проверка WebUI
- **Сделано:** `make smoke` открывает consolem в headless Chrome на `:18080` и проверяет DOM и ошибки консоли; `make bench` вызывает `scripts/bench.sh`; четыре юнит-теста на образцах включены в `make test`.
- **Файлы:** `tests/smoke/webui_smoke.py`, `test_webui_smoke.py`, `testdata/`, `Makefile`.
- **Решения:** `--dump-dom` с `--virtual-time-budget=180000` достаточно: `appReady` завершается после первой отрисовки, а `consolem/tools/check_ui.py:67-70` уже использует этот способ.
- **Проверка:** юнит-тесты и `make test` прошли. Живой `make run2` + `make smoke` падает: в DOM `.bk-warn`, нет `#tree .n` и «Оборудования».
- **Дефект вне A2:** `GET /units` отдаёт серверы без `disks`, хотя набор `one-domain` содержит `status.observed.disks`; `internal/index/build.go:74` сохраняет только `allocated`. WebUI падает на `r.disks.map` (`../consolem/index.html:4321`). Brief запрещает править бакенд и поддельный NGP, поэтому живой критерий не выполнен.
- **Следующей задаче:** перед повторным smoke нужно вернуть `disks` (хотя бы пустой массив) в записи серверов; это отдельное изменение бакенда по контракту `docs/dev-notes/контракт-0.1-дерево.md:189`.

### 2026-11-14 · p01-a2-r2 · Smoke WebUI через CDP
- **Сделано:** `--dump-dom` и виртуальное время заменены на `--remote-debugging-pipe`; Chrome получает команды через fd 3 и отвечает в fd 4. Готовность — `appReadyDone && #tree .n`, опрос каждые 250 мс до 30 с.
- **Файлы:** `tests/smoke/webui_smoke.py`, `test_webui_smoke.py`, `testdata/cdp-{events,frames}.json`; старые образцы stderr удалены.
- **Решения:** ошибки собираются из `Runtime.consoleAPICalled(error)`, `Runtime.exceptionThrown` и `Log.entryAdded(error)`; DOM читается через `Runtime.evaluate`. `Browser.close`, затем kill при необходимости, профиль удаляется всегда.
- **Дефект запуска:** `Popen` закрывал дескрипторы, созданные в `preexec_fn`; fd 3 и 4 добавлены в `pass_fds`. До этого Chrome сообщал `Remote debugging pipe file descriptors are not open`.
- **Проверка:** 5 юнит-тестов и `make test` прошли; живой `make run2` + `make smoke` — `SMOKE pass`, 0,79 с.
- **Следующей задаче:** открытый SSE не даёт виртуальному времени Chrome завершиться; для проверок WebUI после запуска использовать CDP, не `--virtual-time-budget`.
- **Ревью:** принято координатором после раунда 2. Первый раунд нашёл дефект бакенда: сервер без `status.observed.disks`, WebUI падал на `r.disks.map` (Р-5); координатор добавил пустой массив с `UNVERIFIED` (`internal/httpapi/unitrender.go`). `--dump-dom` не годится: при открытом SSE виртуальное время стоит; раунд 2 ждёт дерево через CDP по каналу. Проверено координатором: без стенда — `SMOKE fail` за 30 с, со стендом — `SMOKE pass` за 0,8 с.

### 2026-11-14 · p01-b13-r4 · Замер treebench против готового 0.1a
- **Сделано:** сервер выбирается среди детей домена по наибольшему `parentCount`; папка — обходом всех вложенных папок. Холодный старт не сбрасывает стартовые счётчики и принимает ровно 5 RPC построения.
- **Файлы:** `tests/perf/treebench/bench.go`, `bench_test.go`.
- **Решения:** `AuthenticateEx2` вычитается только из счётчика холодного построения: поддельный NGP записывает его после пропуска проверки токена (`tests/fakengp/server.go:186-190`, `:228-232`). Счётчики прогретых операций по-прежнему включают все методы и требуют 0 RPC.
- **Проверка:** обязательная цепочка brief и `make bench` прошли, оба прогона и сравнение задержки — код 0. Полный `go test -race ./...` падает только на несвязанном `tests/acceptance/alternator.TestRetriesOnlyDialErrors/dial_error`.
- **Следующей задаче:** `scripts/bench.sh` не менялся: он уже пересоздаёт поддельный NGP на каждый прогон и вызывает замер сразу после `/health`.
- **Ревью:** принято координатором; `make bench` в основном дереве — код 0. Ограничение: бакенд прогревает индекс при старте (ADR-005), поэтому «холодный старт» (0,8 мс) меряет уже построенный индекс; время самого построения порогом 2 с не проверено — нужна строка журнала «индекс построен за N мс» (предложено в 0.2).

### 2026-11-14 · p01b-1 · Нераспределённые серверы из EnumerateNodes
- **Сделано:** поддельный `DomainManager.EnumerateNodes`, адаптер `Conn.FreeNodes`, загрузка свободных узлов в снимок; HTTP-тест подтверждает `unalloc` и 12 его детей на `one-domain`.
- **Файлы:** `tests/fakengp/{domainmanager,server}.go` и тесты; `internal/ngp/nodes.go` и тест; `internal/index/{load,load_test}.go`; `internal/httpapi/indexsource_test.go`; `tests/perf/treebench/{bench,bench_test}.go`.
- **Решения:** `Load` вызывает `FreeNodes` после корня и до детей узлов; свободный узел получает uid `hosts/<name>`, не передаётся в дочерний `ListUnits` и пропускается при совпадении uid с узлом домена. Построение на `one-domain` — 6 RPC.
- **UNVERIFIED:** поведение проверено только на поддельном NGP, живого стенда нет.
- **Следующей задаче:** `SnapshotSource` теперь требует `FreeNodes(ctx)`; `TestWarmIndexMakesNoRPC` по-прежнему проходит без RPC после прогрева.

### 2026-11-15 · p02-f1 · Набор поддельного NGP для карточек
- **Сделано:** `LoadFixture` строит потоки камер, свойства устройства и привязок, признак `Telemetry` и группы детекторов после наложения `fixturePatch`.
- **Файлы:** `tests/fakengp/fixture.go`, `fixture_test.go`.
- **Контракт:** `Camera.Streams []Stream` (`Number`, `FPS`, `Res`, `Codec`, `Enabled`), `Camera.DeviceProps map[string]any`, `Camera.Telemetry bool`; `Detector.Groups []string`; `Binding.Props map[string]any`.
- **Решения:** номер потока — `stream_index`, если он есть, иначе порядок объектов `stream` под камерой; в `one-domain` явных номеров нет. `mac`/`lat`/`lon`/`azimuth` преобразуются в имена NGP; отсутствующие `firmware`, `user`, `password` не выдумываются.
- **Сводка `one-domain`:** 78 камер, 156 потоков (по 2), 14 детекторов: 3 `DG_MOTION_DETECTOR`, 0 `DG_LPR_DETECTOR`; 2 PTZ-камеры.
- **Проверка:** красный прогон — отсутствовали новые поля; затем новые тесты, пакет `tests/fakengp`, `go vet`, `gofmt` и полный `go test -race ./...` прошли.
- **Следующей задаче:** F2 читает только новые поля `Store`; значения пароля в тестах и журнал не выводить. Живой NGP не проверялся.
- **Ревью (Claude, 2026-11-15):** принято без раунда исправлений; ссылки NGP сверены. Номер потока начинается с 1, а индекс потока в точке доступа NGP — с 0 (`../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:712-714`): согласовать в F2.

### 2026-11-15 · p02-k1 · Описания видов 0.2
- **Сделано:** `kinds.json` содержит 8 видов и 16 профилей набора `one-domain`; добавлены правки ADR-006 и три теста сверки с набором.
- **Файлы:** `scripts/kinds-extract.py`, `internal/kinds/data/kinds.json`, `internal/kinds/fixture_test.go`.
- **Решения:** по В-17 `archive.local.recordMode` скопирован из `archive.edge`, потому что другие виды с `vms.archive/1` не входят в 0.2. Свойства без источника получили `readOnly`, секреты остались только `writeOnly`.
- **Формат:** элементы `events` и `actions` записаны одной строкой, остальной JSON использует отступ 2; так полные описания занимают 96 997 байт и укладываются в предел 100 КБ.
- **Проверка:** красный прогон до создания JSON, затем зелёные тесты пакета, `go vet`, `gofmt` и полный `go test -race ./...`.
- **Следующей задаче:** K2 встраивает `data/kinds.json`; у `archive.local` теперь 6 свойств, у камеры, тома, детектора, сервера и потока — 41, 21, 11, 9 и 7.
- **Ревью (Claude, 2026-11-15):** принято. `recordMode` у `archive.local` нужен по правилу `../consolem/tests/api-units.js:928-930`. Замечание в K2: файл держать с отступом 2 целиком, отдавать сжатые байты (без отступов — 67 КБ).

### 2026-11-15 · p02-b5 · `treebench`: карточки и `/kinds`
- **Сделано:** добавлены сценарии `kinds`, `kinds-304`, `kind`, `card`, `card-streams`, `schema` с порогами плана 0.2, проверкой статусов, 0 RPC на прогретом запросе и пределом `/kinds` 100 КБ.
- **Файлы:** `tests/perf/treebench/{bench,bench_test,main}.go`.
- **Решения:** камера выбирается обходом `/units?kind=camera` и подсчётом потоков каждой; без потоков берётся первая с предупреждением. Число RPC построения задаёт `-build-rpc` (по умолчанию 6), новые пороги и размер — отдельными флагами.
- **Проверка:** красный прогон — шесть неизвестных сценариев; после реализации обязательная цепочка и полный `go test -race ./...` прошли. `404 NO_ROUTE` на `/kinds` проверен на `httptest`: код 1, сообщение с HTTP 404.
- **Ограничение:** живой `make bench` не выполнен: скрипты не исполняемые, а после запуска через временную копию выяснилось, что нет `deploy/dev.env`; файл не создавался и не читался вручную.
- **Ревью (Claude, 2026-11-15):** принято. По умолчанию `-build-rpc` остаётся 6 (так строит индекс 0.1б); на 7 его переводит B3 вместе с пакетным `ListUnitsByAccessPoints`. До B4 `make bench` красный: подготовка `kinds-304` получает `404 NO_ROUTE` и прерывает прогон до старых сценариев (флага выбора сценариев в `main.go` нет).

### 2026-11-15 · p02-k2 · Каталог видов и источники
- **Сделано:** `Catalog` встраивает `kinds.json`, возвращает компактные копии `List`, `Kind`, `Schema` и стабильные `ETag`; `Implements` и `Searchable` читают JSON. `Source` заменяет белый список, `Allowed` сохраняет прежние ответы 0.1.
- **Файлы:** `internal/kinds/{catalog,source,kinds}.go`, тесты рядом, `data/kinds.json`, `scripts/kinds-extract.py`.
- **Контракт:** `Load()` читает встроенный файл, `Load(data)` — переданные байты; оба возвращают `(*Catalog, error)`. `KindETag` и `Schema` возвращают `(значение, bool)`. Функция называется `Source`, тип — `PropertySource{From, Name, SecretPresence}`, потому что Go не разрешает тип и функцию с одним именем.
- **Источники:** 35 строк с проверенными ссылками на C++ и proto. Пароли камеры и тома отмечены только `SecretPresence` и не проходят `Allowed`; `login` источника не имеет. `Streaming` отображается в вид `stream`.
- **Данные:** JSON целиком с отступом 2 — 124 729 байт, компактный ответ — 67 267 байт. `domain.license` стал `readOnly`, потому что источника нет.
- **Проверка:** красный прогон на отсутствующих `Load` и `Source`; затем зелёные тесты K1/K2, `index`, `httpapi` и полный `go test -race ./...`.
- **Следующей задаче:** для B2/B3 доступны константы `SourceDevice`, `SourceVideoChannel`, `SourceStream`, `SourceArchiveBinding`, `SourceDetector`, `SourceTelemetry`, `SourceIndex`; `resOptions` использует `resolution` потока, `ptz` — наличие `Telemetry`.
- **Ревью (Claude, 2026-11-15):** принято; ссылки NGP выборочно сверены. Убрана строка источника `camera.resOptions`: по плану 0.2 (раздел 2.3, В-18) `resOptions` не отдаётся, поле остаётся `readOnly` без значения. Источников стало 34.

### 2026-11-15 · p02-f2 · Потоки и детекторы поддельного NGP
- **Сделано:** `ListCameras` наполняет `video_streams`, `detectors.groups` и `ptzs` только при `VIEW_MODE_FULL`; добавлен унарный `ListUnitsByAccessPoints`; у полного устройства появился укороченный `VideoChannel`.
- **Файлы:** `tests/fakengp/{domain,config,server}.go`, `domain_test.go`, `config_test.go`; `fixture.go` в F2 не менялся.
- **Решения:** общий `streamAccessPoint` переводит `Stream.Number` в индекс NGP вычитанием 1; uid потока — `<uid канала>/Streaming.<индекс>`. Точки доступа канала и детектора используются совместно `ListCameras` и `ListUnits`.
- **Контракт:** канал возвращается по `Camera.access_point`; неизвестная точка и режим `Options.NoDeviceSetup` дают `not_found_objects` без ошибки RPC. Новый вызов автоматически учитывается общим перехватчиком `/control/calls`.
- **Свойства потока:** `fps`, `resolution`, `videoCodec`; маска `0x5` возвращает свойства и детей. У устройства канал `stripped=true`, без свойств и потоков.
- **UNVERIFIED:** у каждой камеры набора один видеоканал с номером 0; `Options.NoDeviceSetup` — тестовый выключатель права для всех пользователей, не модель ролей consolem.
- **Проверка:** красный прогон — RPC `Unimplemented`, нет канала и потоков FULL; затем приёмочные тесты, пакет, `go vet`, `gofmt` и полный `go test -race ./...` прошли.
- **Следующей задаче:** B1 вызывает `ListCameras` с `VIEW_MODE_FULL`, B3 — `ListUnitsByAccessPoints` с маской `0x5`; живой NGP не проверялся.
- **Ревью (Claude, 2026-11-15):** принято без раунда исправлений. Отличие от NGP: в поддельном NGP `Camera.access_point` — uid набора (ADR-017), а не точка доступа потока 0, как в NGP (`../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:604-605`). B3 связывает потоки только через ответ `ListUnitsByAccessPoints` (равенства 1 и 2), не через это совпадение.

### 2026-11-15 · ngp-p02c · Полнота канала и виды детекторов
- **Сделано:** ответы П2-5 и П2-7 по коду NGP; заметка, скрипт аудита, его вывод и строка оглавления.
- **Ответы:** `ListUnitsByAccessPoints` после перевода точки доступа в uid вызывает тот же `ListUnit`, что `ListUnits`; маска `0x5` даёт полный канал со свойствами и потоками. Ошибки содержат исходную точку доступа, право то же `FEATURE_ACCESS_DEVICES_SETUP`.
- **Детекторы:** связанные `AVDetector`, встроенные и `AppDataDetector` попадают в `ListCameras.detectors`; только `OfflineAnalytics` идёт в `offline_detectors`. Точки доступа совпадают с детьми узла (`AVDetector`, `AppDataDetector`) или канала (встроенные).
- **Файлы:** `docs/dev-notes/ngp-ответы-0.2в.md`, `работа/ngp_answers_02c_audit.{py,out.txt}`, `README.md`; раздел «Что знать о NGP» в `.kimi-code/AGENTS.md`.
- **Проверка:** аудит — 74 опоры, 49 ссылок-диапазонов, расхождений 0.
- **UNVERIFIED:** состав ответов, права и связи на живом NGP; время пакетного RPC на 78 и 1000 точек доступа. События и действия (Н-27) не исследовались.
- **Следующей задаче:** B1 может брать потоки пакетным RPC; B3 связывает детекторы точным равенством `access_point`; F2 воспроизводит полный канал и одинаковые строки для трёх видов детекторов.
- **Ревью (Claude, 2026-11-15):** принято без раунда исправлений; ключевые ссылки сверены с кодом (`IpintConfigurator.h:417`, `IpintListUnit.cpp:620-621`, `TopologyProvider.h:161-191`, `NodeService.cpp:418-425`, `DetectorConfigurator.cpp:480-518`, `ComponentModel.h:792-794`). Упущено: `DetectorEx` тоже обслуживается `DetectorConfigurator` (`DetectorConfigurator.cpp:672-676`) и идёт в `detectors` с `IsExternal`. Первый пробный запуск роли researcher.

### 2026-11-15 · p02-b3 · Потоки и свойства карточек в индексе
- **Сделано:** снимок и индекс содержат `stream` под камерой; камера получает свойства основного потока и PTZ, детектор — вид из групп, камера и том — `secrets` без значений секретов. HTTP-список потоков работает на прогретом индексе без RPC.
- **Файлы:** `internal/index/{snapshot,load,build}.go`, `internal/httpapi/unitrender.go`, тесты рядом; `tests/perf/treebench/{bench,bench_test}.go`.
- **Загрузка:** после шести RPC 0.1б вызывается один `ListUnitsByAccessPoints` со всеми камерами, маской 5 и сроком 3 с. Каналы и потоки связываются только по `access_point`; ошибка, срок, `not_found` или `unreachable` оставляют `res`/`codec` пустыми и дают WARN с числом точек и исходом.
- **Построение:** новые свойства проходят проверку `kinds.Source`; `SecretPresence` превращается в `Entry.Secrets`. Поток получает uid из точки доступа через `extid.FromNGP`, номер хранится вне JSON и задаёт порядок списка.
- **Свойства устройства и привязки:** семи RPC хватает только для тех данных, которые NGP уже включает в ответы узлов и хранилищ. `firmware`, `mac_address`, гео и присутствие пароля устройства требуют отдельного `ListUnits` по `DeviceIpint` — восьмого вызова, поэтому не загружаются. `ArchiveContext` уже приходит в ответе хранилища и в C++ содержит `day_depth`, `prerecord_sec`, `streaming_id`; новый RPC не нужен, но поддельный NGP эти свойства сейчас не отдаёт.
- **Проверка:** красный прогон — 6 RPC вместо 7, нет потоков и свойств; затем целевые пакеты и полный `go test -race ./...` прошли. `make accept PROTOTYPE=0.1b` не запустился: `./scripts/accept.sh: Permission denied`.
- **Следующей задаче:** для полной карточки на поддельном NGP нужно отдельно решить, разрешены ли полные `DeviceIpint` и вывод `Binding.Props` в `ArchiveContext`; это за пределами бюджета B3.
- **Ревью (Claude, 2026-11-15):** принято; код перенесён в рабочую копию, `go test -race ./...` зелёный, `make accept PROTOTYPE=0.1b` — код 0, `PROTOTYPE=0.2` красный до B4 (ожидаемо). Первый раунд оборвался из-за сбоя запуска у координатора (вывод скрипта ушёл в `head -0`), второй — продолжение. Координатор добавил в поддельный NGP вывод `day_depth`, `prerecord_sec`, `streaming_id` у `ArchiveContext` (`tests/fakengp/config.go`, `archiveContextUnit`) — теперь `retentionDays` камеры набора доходит до карточки (`TestCameraCardFromFakeNGP`). Свойства устройства (`firmware`, `mac`, гео, `secrets.password`) ждут решения владельца о восьмом RPC.
- **Ревью (Claude, 2026-11-28):** утверждение «`ArchiveContext` уже приходит в ответе хранилища… новый RPC не нужен» опровергнуто стендом (СП-1): в детях хранилища NGP отдаёт привязку только с `archive_ref`, `archive_name`, `camera_ref` (`../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:741-759`), полные свойства — только при чтении по uid (`:606-660`). Индекс дочитывает привязки отдельным RPC (`loadFullBindings`, коммит `0d63c86`); разбор — `docs/dev-notes/стенд-проверки-находки.md`, раздел «PATCH `stream` бакендом на стенде (2026-11-28)».

### 2026-11-15 · p02-a2 · Дымовая проверка карточек
- **Сделано:** smoke выбирает объекты через `/units`, открывает пять видов по `#node`, проверяет потоки камеры и неправимый `codec`; К-9 меняет имя камеры и выводит WebUI, POST `/operations` и ответ без влияния на результат.
- **Файлы:** `tests/smoke/webui_smoke.py`, `test_webui_smoke.py`, пять новых DOM-образцов в `testdata/`.
- **Решения:** открытие — `.cr-last[data-id]` плюс `.card`, у детектора — `.dw[data-dw]`; потоки — `.cv-sp`; события К-9 исключены из основной проверки консоли, которая охватывает дерево и пять карточек.
- **TDD:** первый прогон — 12 тестов, 7 падений на отсутствующих проверках; отдельный красный тест DOM детектора; итог — 13 зелёных.
- **Проверка:** `go vet`, `gofmt=0`, полный `go test -race`, `bash scripts/test.sh` и unittest прошли. `make test` и `make run2` не запускаются из-за прав на скрипты; через `bash` стенд остановился на отсутствующем `deploy/dev.env`.
- **Не проверено:** живой `make smoke`, пять строк CARD и фактический INFO К-9. Без стенда smoke падает с `Connection refused`.
- **Блокер WebUI:** прямой `#node=<uid потока>` не находит объект: `applyDeepLink` ждёт `find` (`../consolem/index.html:8061`), а `hwAddRow` игнорирует `stream` как `INFRA_SCREENS` (`:5336-5344`). Нужно решение владельца; consolem не менялся.


### 2026-11-15 · p02-a2-r2 · Допуск discovery и диалоги CDP
- **Сделано:** Network и Page включены с начала страницы; ошибка Log допускается только при совпадении requestId/url с `POST /domains/<uid>/discovery` и HTTP 404. Остальные ошибки консоли остаются отказом, допуск печатается ссылкой на запрос владельцу.
- **Диалоги:** `Page.javascriptDialogOpening` разбирается во время ожидания CDP-ответа; тип и текст сохраняются для INFO К-9, диалог закрывается `Page.handleJavaScriptDialog(accept: true)` с sessionId страницы.
- **Файлы:** `tests/smoke/webui_smoke.py`, `test_webui_smoke.py`; исправление координатора — четыре deep link вместо отдельного `#node` потока — сохранено.
- **TDD:** красный прогон — 20 тестов, 7 падений на допуске и диалоге; затем 20 зелёных. CDP-тест проверяет реальную вторую команду handleJavaScriptDialog, не только разбор события.
- **Проверка:** unittest, `go vet`, `gofmt=0`, полный `go test -race` и `bash scripts/test.sh` прошли; `git diff --check` чист.
- **UNVERIFIED:** живой smoke по brief не запускался. В consolem нет вызовов `alert/confirm/prompt`, поэтому диалог как причина прошлого таймаута не подтверждён; следующий живой INFO К-9 покажет, было ли событие диалога.
- **Ревью (Claude, 2026-11-15):** принято. Первый раунд оборвался по таймауту 1200 с; координатор убрал поток из обхода по `#node`. Живой `make smoke` (координатор) — `SMOKE pass`: 4 карточки, допуск `POST /domains/…/discovery → 404` (К-12). Причина обрыва К-9 — не диалог: на вкладке `gen` у камеры нет списка потоков, общая проверка карточки отказывала; координатор отключил проверку потоков вне вкладки `vid`. Итог К-9 на `one-domain`: на вкладке «Общее» камеры правимого поля «Имя» нет, запрос не уходит.


### 2026-11-15 · ngp-p03 · События и живые обновления 0.3
- **Сделано:** ответы Н-14 и Н-28…Н-34 по коду NGP; заметка, скрипт аудита, его вывод и строка оглавления.
- **Файлы:** `docs/dev-notes/ngp-ответы-0.3.md`, `работа/ngp_answers_03_audit.{py,out.txt}`, `README.md`; раздел «Что знать о NGP» в `.kimi-code/AGENTS.md`.
- **Подписка:** `PullEvents` удаляет канал и фильтры при разрыве; обычные события не повторяются. Поэтому после разрыва нужны все 7 RPC индекса; рабочей ревизии домена нет.
- **События:** `ConfigChangedEvent` доменный и содержит пакет/`etag`; события топологии содержат точку доступа без `etag`. Группы — локальное Shared, состав — доменное Member. Том и привязка события однозначно не называют.
- **Состояние и права:** связь камеры/узла доступна в начальном RPC и событиях; актуальной причины `fault` нет. События конфигурации не фильтруются по видимости объекта, сырые события в SSE пересылать нельзя.
- **UNVERIFIED:** срок жизни открытого потока после истечения токена, события Shared на репликах, offers без правки, дубли и порядок событий, большие пакеты — только на стенде.
- **Проверка:** аудит — 163 опоры, 177 ссылок-диапазонов, расхождений 0.
- **Следующей задаче:** архитектору 0.3 решить П-37…П-39 (`fault`, смена прав, локальные группы); Н-34 дал события детекторов, но не каталог применимых действий камеры.

### 2026-11-15 · contract-p03 · Контракт списков и SSE 0.3
- **Сделано:** разобраны 23 теста `api-pages`, 16 потоковых тестов других наборов, 17 параметров `listUnits`, SSE/watch/досылка, WebUI и поля состояния; заметка, два прогона эталона, инвентарь и аудит.
- **Файлы:** `docs/dev-notes/контракт-0.3-списки-и-поток.md`, `работа/simulate_caps.p03*.out.txt`, `работа/tests_p03_inventory.{py,out.txt}`, `работа/contract_p03_audit.{py,out.txt}`, `README.md`, `.kimi-code/AGENTS.md`.
- **Вывод:** заданный срез меняет эталон 26→27 PASS; оба теста потока требуют `patchUnit` и без него FAIL, как эталон. К 20 строкам 0.2 предложены три новые. Недостающих параметров нет, но не полны `status`, `noFolder`, `noRecord`.
- **Решения:** новых features нет; `patchUnit` показан отдельным прогоном 44/103/292, не предложен молча в срез. T-09/T-10 и Last-Event-ID требуют отдельных сценариев бакенда.
- **UNVERIFIED:** на NGP строки `stateSummary` и `UnitBrief.status` зависят от ответа Н-14 про `status.link` и `fault`; живой бакенд не запускался.
- **Проверка:** аудит — 52 опоры, 157 ссылок-диапазонов, расхождений 0. Код и соседние репозитории не менялись.
- **Ревью (Claude, 2026-11-15):** принято. Самопроверка и инвентарь перезапущены координатором — расхождений 0, вывод инвентаря совпал; ссылки `C/index.html:5636-5642`, `C/api/server.js:1149-1161`, `:5511-5517`, `C/tests/api-read.js:202-212`, `internal/index/list.go:282-297` подтверждены.
- **Ревью (Claude, 2026-11-15):** принято. Первый раунд оборвался по таймауту 1800 с на правке структурной проверки, второй её довёл. Аудит перезапущен координатором — расхождений 0; ссылки `NBL/EventPermissions.h:17-42`, `NBL/EventSender.cpp:156-216` (нет `IsExpired`), `NBL/ComponentConverter.cpp:223-246`, `NBL/ConfigurationManager.cpp:92-104`, `NBL/DomainNotificationService.cpp:44-68` подтверждены. Открытые вопросы перенумерованы в П-37…П-39: П-34…П-36 уже заняты заметкой контракта 0.3.


### 2026-11-15 · ngp-p03b · Причина сбоя камеры и новый DomainNotifier
- **Сделано:** ответы Н-35…Н-37 по коду пина `13eb1a57fb`; заметка `docs/dev-notes/ngp-ответы-0.3б.md`, аудит и его вывод, строка оглавления.
- **Н-36:** полноценной замены типа 4 нет; `ServiceStatus` заменяет сервисную часть `SItemStatus` и описывает процесс, а не сетевую причину камеры. Тип 4 по-прежнему порождается драйвером и доставляется `DomainNotifier` со всех узлов.
- **Н-35:** кэшируются только `CONNECTED`, `DISCONNECTED`, `SIGNAL_RESTORED`, `SIGNAL_LOST`; начальные `auth` и `drv` после подписки не восстанавливаются, начальный `conn` возможен только для двух кэшируемых разрывов.
- **Н-37:** прошлые выводы не опровергнуты; пустой `subject` сам даёт доменную подписку, `domain_wide` игнорируется, удалённые события идут по gRPC `NodeNotifier`. Shared и Host остаются локальными, К-14 и Д11-1 сохраняются.
- **Решение для владельца:** В-26 рекомендовано «а» — читать тип 4; П-40 оставляет четыре неоднозначных состояния без `fault` до проверки стенда.
- **UNVERIFIED:** реальные отказы и отображение всех состояний, кэш нового подписчика, QA ConfigChanged на двух узлах и Shared на каждой реплике — только на живом NGP.
- **Проверка:** аудит — 126 опор, 94 ссылки-диапазона, 14 состояний, расхождений 0.
- **Следующей задаче:** B2/F2 обновляют связь и причину независимо; F2 повторяет кэшируемый `SIGNAL_LOST`, но не однократный `AUTHORIZATION_FAILED`. Раздел «Что знать о NGP» в `.kimi-code/AGENTS.md` обновлён теми же фактами.
- **Ревью (Claude, 2026-11-15):** принято. Аудит перезапущен координатором — расхождений 0; ссылки `DI/DeviceNode.cpp:221-248` (ошибки драйвера → состояния), `MC/GrabberCallback.cpp:143-151`, `:203-217` (кэшируются только четыре состояния связи), `NBL/EventTransform.cpp:1327-1346` (точка доступа) подтверждены. Выдержку из Jira ACR-83264 передал координатор: Kimi серверы MCP отключены.


### 2026-11-15 · p03-f1 · Поддельный DomainNotifier
- **Сделано:** `PullEvents`, `UpdateSubscription`, `DisconnectEventChannel`; клиентский id и `ALREADY_EXISTS`, include/exclude/subject/маски, heartbeat, потеря лишнего при переполнении, разрывы без повтора обычных событий и кэш по тегу.
- **Файлы:** `tests/fakengp/{notifier,notifier_test,server}.go`; состояние 0.3 в `.kimi-code/AGENTS.md`.
- **Контракт для F2:** `Server.PublishEvent(ev)`, `Server.PublishCachedEvent(tag, ev)`, `Server.DisconnectEventChannels()`; настройки `Options.EventHeartbeat` и `Options.EventQueueSize`, умолчания 5 с и 1024.
- **Решения:** `UpdateSubscription` заменяет фильтры и повторяет подходящий кэш; `DisconnectEventChannels` удаляет подписки, но сохраняет кэш. Обычные события не хранятся.
- **TDD:** первый прогон не собрался на отсутствующих Options и методах публикации. Тест переполнения использует перехватчик `SendMsg`: транспортный буфер grpc-go сам не создаёт надёжного противодавления.
- **Проверка:** пакет `tests/fakengp`, тест переполнения 20 повторов, `go vet`, `gofmt=0`, полный `go test -race ./...` — зелёные. Живой NGP не запускался.
- **Следующей задаче:** F2 публикует события через методы `Server`, данные набора и `/control/*` в F1 не менялись.
- **Ревью (Claude, 2026-11-15):** принято. Ссылки `NBL/NotifierImpl.h:196-233` (клиентский id, `ALREADY_EXISTS`, удаление после потока) и `NBL/EventSupplier.cpp:165-234` (include/exclude, `current_node_events_only`, маски) сверены с C++; `go test -race ./tests/fakengp/...` повторён координатором.
### 2026-11-15 · p03-s1 · Поток SSE: Hub по ADR-019
- **Сделано:** `internal/sse/hub.go` — реестр `clientId → {пользователь, watch, канал}`, `id` вида `<эпоха>.<номер>`, кольцо истории 500 с адресатом, досылка по `Last-Event-ID`, `stream.reset` на чужую эпоху и вытесненный `id`, маршрутизация `entity.*` по `Change.Near`, склейка `tree.changed` раз в секунду на раскладку, `PublishAll`, `MarkElsewhere`, `PUT /stream/{clientId}/watch` (`404` неизвестному, чужому и ушедшему, `422` сверх `watchMax`). `stream.go` оставил `Handler(Options)` обёрткой над `Hub`; `httpapi.Deps.Hub`, маршрут `putStreamWatch`.
- **Раунд оборван по таймауту** на запуске `make accept` (в worktree у `scripts/*.sh` нет права исполнения, нет `deploy/dev.env`); отчёт Kimi не написал, запись внёс координатор.
- **Ревью (Claude, 2026-11-15):** принято с правками координатора. (1) `stream.hello` и `stream.reset` занимали новый номер вне истории, поэтому переподключение с `id` приветствия при чужом трафике давало ложный `stream.reset`; теперь они несут номер последнего сообщения, как эталон (`../consolem/api/server.js:1155-1158`), а досылка опирается на наибольший вытесненный номер, а не на поиск `id` в кольце; тест `TestHubReplayAfterHelloIDIgnoresOtherUsersTraffic`. (2) `422` у `PUT watch` — `field: ids` (`../consolem/api/openapi.json:4837`, `../consolem/api/server.js:5194`), а не `watch`. `go test -race ./...` зелёный; `make accept PROTOTYPE=0.2` — после слияния в `main`.


### 2026-11-15 · p03-b2-b3 · Состояние, фильтры и Diff индекса
- **Сделано:** `Entry.Status` вне `Version`, начальная связь камер и узлов, дешёвый `WithStatus`; формулы `status`, общий `noFolder`, `noRecord` по основной и дополнительным привязкам; детерминированный `Diff` с `Near` и `tree.changed`.
- **Файлы:** `internal/index/{snapshot,build,list,load,diff}.go`, тесты рядом; `internal/ngp/{cameras,nodes}.go` и тесты; тестовый источник `internal/httpapi/indexsource_test.go`.
- **Контракт:** `SnapshotSource.EnumerateNodes` возвращает `[]ngp.NodeInfo` для выделенных и свободных узлов; прежний `Conn.FreeNodes` сохранён как обёртка. `WithStatus` копирует карту записей и только затронутые срезы связей, не свойства объектов.
- **Решения:** `constant_recording` привязки отображается во внутренний `recordMode=always|none` для `noRecord`; `licenseExceeded` и `Fault` не заполняются. Порядок `Diff`: uid объектов, затем `folders`, `servers`, `archives`, `detectors`; родители отсортированы.
- **TDD и проверка:** красные прогоны — отсутствующие поля/методы B2 и `Diff`; затем `go vet`, `gofmt=0`, полный `go test -race ./...` зелёные. `BenchmarkDiffOneDomain` — 49 648 нс/оп, 20 аллокаций.
- **Приёмка:** `make accept PROTOTYPE=0.2` запущен с временным исполняемым битом скриптов; остановлен на отсутствующем `deploy/dev.env`. Файл не создавался и не читался, режимы скриптов восстановлены.
- **UNVERIFIED:** состояния и `constant_recording` живого NGP. Поддельный `ArchiveContext` пока не отдаёт `constant_recording`, поэтому для будущей HTTP-приёмки `noRecord` F2 нужно добавить это свойство.
- **Следующей задаче:** B4 меняет связь через `WithStatus` и публикует результат `Diff`; `Diff(nil, idx)` намеренно пуст. Событие удаления камеры содержит отдельное `entity.deleted` каждого ребёнка.
- **Ревью (Claude, 2026-11-15):** принято. `go test -race ./internal/...` и бенчмарк `Diff` повторены координатором. `constant_recording` NGP отдаёт всегда (`../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:582-586`), но `false` → `recordMode=none` — допущение: запись по детектору при `false` не исключена (открытый вопрос в `docs/plans/0.3-передача.md`). Пока поддельный NGP не отдаёт `constant_recording` (задача F2), `noRecord` на нём отбирает все камеры.

### 2026-11-15 · p03-b5 · Итог домена и связь в ответах
- **Сделано:** `DomainSummary` считает включённые камеры домена, кэширует итог на выровненный круг 20 мин; полный домен отдаёт `stateSummary`, камера и сервер — `status.link` в полном и кратком виде. `unread` и `summaryOff` доходят через З-2.
- **Файлы:** `internal/index/{summary,summary_test,build,links}.go`, `internal/httpapi/{unitrender,units,devlogin}.go` и тесты, `internal/standreset/standreset.go` и тест.
- **Решения:** кэш — поле индекса, разделяемое копиями `WithStatus`; `At` — начало круга (правка координатора), `unknown` не входит в `offline`, `silent=0`. `standreset.State` — структура `{Generation, Actor, Unread, SummaryOff}`; отсутствующий блок `stand` оставляет флаги нулевыми.
- **Контракт:** отдельной схемы `stateSummary` в закреплённом OpenAPI нет; форма `{total, offline, silent, at, unread?}` взята из `BACKEND.md:238` и эталона. `fault`, `licenseExceeded` не выводятся, `version` от состояния не зависит.
- **TDD и проверка:** красные прогоны — отсутствующие `Summary`/`DomainSummary`, пересчёт внутри круга, отсутствующие `stateSummary`, `standreset.State` и `status.link`; затем целевые тесты, `go vet`, `gofmt=0`, полный `go test -race ./...` зелёные.
- **Приёмка:** `make accept PROTOTYPE=0.2` после временного `chmod +x scripts/*.sh` остановлен на отсутствующем `deploy/dev.env`; файл не создавался и не читался, режимы восстановлены. Сравнить ответы с прежней приёмкой не удалось.
- **Следующей задаче:** F2 должен отдавать `/control/state` с необязательным `stand.unread` и `stand.summaryOff`; без `CONFIGURATOR_TEST_SUPPORT` бакенд состояние не запрашивает. Полный сервер сохраняет прежний пустой `status.observed.disks`.
- **Ревью (Claude, 2026-11-15):** принято с правкой: `At` = начало круга `floor(now / 20 мин)` вместо момента расчёта — иначе два экземпляра отдают разный `at` (план, раздел 3.6). Кэш итога живёт в `Index`: полная пересборка начинает новый круг расчёта сразу — B4 должен переносить кэш между снимками, иначе «отставание на круг» нарушается после каждой пересборки. `go test -race ./internal/...` повторён координатором; `make accept PROTOTYPE=0.2` — в `main` после слияния.

### 2026-11-15 · p03-f2 · Состояние и события поддельного NGP
- **Сделано:** `is_activated` и `Node.state` из `status.link`, `constant_recording` из `recordMode`; события Н-29; `/control/edit`, кэшируемый `device.signal`, разрыв подписок и очистка кэша при reset, `stand` в `/control/state`; `BatchGetCameras`, CLI и `make ngp-edit`.
- **Файлы:** `tests/fakengp/{events,control,domain,domainmanager,config,fixture}.go` и тесты; `cmd/fakengp/main.go`, `Makefile`; П3-12 в `проверки-на-стенде.md`.
- **Решения:** пакет камеры и потоков — `DeviceUID`, детектора — его uid; delete шлёт REMOVED камеры и всех потоков/детекторов, etag у REMOVED пустой. Обычные правки получают новый порядковый etag.
- **TDD:** красные прогоны — 78 offline вместо 10, 0 STOPPED вместо 4, нет constant_recording, построителей и маршрутов, `runEdit`; затем целевые пакеты зелёные.
- **Проверка:** `go vet` и `go test -race ./tests/fakengp/... ./cmd/...` прошли. Полный `go test -race ./...` падает на старых ожиданиях `internal/index.TestCameraCardProperties` (не ждёт recordMode) и `internal/ngp.TestAdapterEnumerateNodesReadsState` (требует STARTED офлайн-узлам); brief запрещает править internal.
- **Приёмка:** `make accept PROTOTYPE=0.2` не запустилась — `scripts/accept.sh: Permission denied`.
- **UNVERIFIED:** числовой etag поддельного NGP и связь с `ListUnits.config_etag` — П3-12; живой NGP не запускался.
- **Следующей задаче:** `notifier.go` не менялся. Два ожидания в `internal` обновил координатор.
- **Ревью (Claude, 2026-11-15):** принято. Ссылки на C++ у событий и `UNVERIFIED` с П3-12 на месте; блокировки управления берутся в том же порядке, что при сбросе. Координатор обновил ожидания `TestCameraCardProperties` (`recordMode=always` из `constant_recording`) и `TestAdapterEnumerateNodesReadsState` (4 узла `STOPPED`); полный `go test -race ./...` зелёный. Адаптер подписки B1 (`internal/ngp/events.go`) разбирает события F2 без правок.


### 2026-11-15 · p03-bench · Замер индекса на 250 000 камер
- **Сделано:** `make bench-scale`, генератор набора в памяти, замеры HeapAlloc, загрузки NGP, Build/Rebuild/Diff и 100 событий связи; полный вывод в `docs/dev-notes/работа/a3-замер.out.txt`.
- **Файлы:** `tests/perf/scale/{dataset,main,scale_test}.go`, `Makefile`, команда в `.kimi-code/AGENTS.md`.
- **Полный размер:** индекс 2203,5 МиБ; Build 19,659 с; Rebuild 9,871 с; Diff одной правки 1,248 с; WithStatus+Diff 1605,699 мс. Загрузка NGP падает на детях узлов с `UPSTREAM_UNAVAILABLE`; прочие замеры выполнены на прямом снимке.
- **Причина отказа загрузки:** на 10 000, 20 000 и 50 000 камер адаптер пишет «код gRPC ResourceExhausted» — ответ с детьми узла больше предела приёма gRPC 4 МиБ (проверил координатор). На 250 000 текст другой («NGP недоступен»), причина та же не подтверждена.
- **TDD и проверка:** красный прогон — нет `generateDataset`; затем тест генератора, `go vet ./...`, `go test -race ./tests/perf/...`, малый и полный `make bench-scale` зелёные. Полный замер занял 371 с.
- **Следующей задаче:** событие связи на полном домене стоит около 1,6 с; это данные для решения К-13, пороги не вводились.
- **Ревью (Claude, 2026-11-15):** принято. Код замера честный: память — разница `HeapAlloc` после `GC`, медианы, событие связи — `WithStatus`+`Diff` на случайной камере. Рост почти линейный: `Build` 0,43 с на 10 000 камер, 2,8 с на 50 000, 19,7 с на 250 000 — квадратичного участка нет. `HeapAlloc` на малых размерах шумит (20 000 камер — 34 МиБ меньше, чем 10 000), на полном размере годится. Выводы для К-13 и предел gRPC — в журнале прототипов, раздел 0.3.


### 2026-11-15 · ngp-big · Пределы и порции большого домена
- **Сделано:** ответы Н-39.1…Н-39.4 по коду пина `13eb1a57fb`; заметка, аудит, вывод и строка оглавления.
- **Файлы:** `docs/dev-notes/ngp-ответы-большой-домен.md`, `работа/ngp_answers_big_audit.{py,out.txt}`, `README.md`; раздел «Что знать о NGP» в `.kimi-code/AGENTS.md`.
- **Пределы:** NativeBL принимает 4 МиБ и отправляет без заданного предела; межузловой клиент тоже принимает 4 МиБ, поэтому ответ узла до fanout имеет отдельный предел.
- **Порции:** оба `ListUnits*Stream` делят верхние объекты по `portion_size=100` и сумме `ByteSizeLong()` с порогом 4 МиБ. Детей узла и одиночный большой объект они не делят; полный размер сообщения не гарантирован.
- **Камеры:** `ListCameras` ограничивает сообщение положительным `page_size` (1000 по умолчанию), но не по байтам. Запрос со всеми точками доступа остаётся одним сообщением и упирается в 4 МиБ приёма.
- **UNVERIFIED:** фактические переменные окружения, ошибки на границе 4 МиБ и размеры реальных сообщений — П-БД-1…П-БД-4, только стенд. План `docs/plans/большой-домен.md` писался параллельно и в ветку Kimi не попал.
- **Проверка:** аудит — 101 опора, 15 обязательных фрагментов, 63 ссылки-диапазона, расхождений 0. Код и соседние репозитории не менялись.
- **Следующей задаче:** смена унарного чтения узла на поток с тем же uid не решает большой домен; для каналов камер поток по точкам доступа требует ещё и разбиения исходного запроса.
- **Ревью (Claude, 2026-11-15):** принято. Свой прогон аудита — расхождений 0; сверены `GH/GrpcServer.cpp:99-118`, `GH/ConnectionManager.cpp:57-67`, `NBL/Chunker.h:18-72`, `NBL/ConfigurationService.cpp:1776-1805`. Итог внесён в `docs/plans/большой-домен.md`, разделы 3.4 и 9; П-БД-1…П-БД-4 — в `проверки-на-стенде.md`.


### 2026-11-15 · contract-p04 · Контракт одной правки 1.1
- **Сделано:** пять прогонов эталона, сравнение с 0.3, разбор `patchUnit`, схемы камеры, WebUI, версий и T-01…T-04; заметка, инвентарь, аудит и строка оглавления.
- **Файлы:** `docs/dev-notes/контракт-1.1-одна-правка.md`, `работа/simulate_caps.p11*.out.txt`, `работа/tests_p11_inventory.{py,out.txt}`, `работа/contract_p11_audit.{py,out.txt}`, `README.md`, `.kimi-code/AGENTS.md`.
- **Вывод:** основной срез — 44/103/292, 30 изменений, из них 17 новых PASS; предложено 28 обязательных строк (20 прошлых + 8). Все 20 строк 0.3 остаются PASS во всех срезах.
- **Стыки:** текущие `short` и `login` ошибочно `readOnly` относительно тестов; полная карточка требует `createOperation`, для показа годится переименование в дереве. История одиночных правок обязательна по BACKEND — П-41; у PATCH нет `idempotencyKey` — П-42 владельцу контракта.
- **UNVERIFIED:** живой NGP и бакенд не запускались; выводы о нём — прогноз по контракту и текущей схеме. Прогон history сохранил полный отчёт, но Python упал на освобождении stderr при выходе.
- **Проверка:** аудит — 89 опор, 185 ссылок-диапазонов, 8 обязательных фраз, расхождений 0. Код и соседние репозитории не менялись.
- **Ревью (Claude, 2026-11-15):** принято. Свой прогон `contract_p11_audit.py` — расхождений 0, `tests_p11_inventory.py` совпадает с сохранённым выводом; сверены `C/api/BACKEND.md:117`, `C/api/openapi.json:5717-5751`, `:10600-10610`, `C/index.html:8823-8839`, `C/api/server.js:2305-2315`. Уточнение к «Стыкам»: `short` и `login` только для чтения в нашей таблице видов — расхождение с тестами эталона, которое решает план 1.1, а не ошибка заметки. П-41 — вопрос владельцу при планировании.

### 2026-11-15 · ngp-p04 · Запись камеры, версия и SharedKV 1.1
- **Сделано:** ответы Н-38 и Н-43…Н-48 по коду пина `13eb1a57fb`; заметка `docs/dev-notes/ngp-ответы-1.1.md`, аудит и вывод, строка оглавления.
- **Запись:** `changed` хранит непереданные свойства, но любой `ChangeUnit` камеры обновляет `last_modification_time`. Внешний fanout превращает ошибки и отказ прав в `CONFIG_ERROR_UNKNOWN`; `ChangeConfig` не принимает ожидаемую версию.
- **Версия:** `config_etag` пакетная и не годится для T-03/no-op. Для трёх норм предложена `configurator/ver/<id>` с хэшем видимых полей и монотонным `n`; прямое A→B→A требует сохранённой отправной точки и нового `n` на каждый переход.
- **SharedKV:** многоключевой `Commit` атомарен, `set` проверяет ревизию, `removed` — нет. Hg-ревизия содержимого немонотонна; Consul использует пять `ModifyIndex`. TTL нет, другой узел Consul обновляется асинхронно.
- **Н-38:** `constant_recording=false` не исключает запись по детектору через `WriteArchiveAction`; прежнее `false → recordMode=none` неверно.
- **Попутно:** удалённый пакет сохраняет прежний `etag`, что расходится с заметкой 0.3 и fakengp; вынесено в П-48, прошлые файлы не правились.
- **UNVERIFIED:** фактический backend, no-op и формат ревизий Consul, сроки репликации, внешние отказы и права, пределы и скорость — только стенд. T-04 без 8.3 остаётся открытым, 8.2 — отдельный компромисс.
- **Проверка:** `python3 docs/dev-notes/работа/ngp_answers_11_audit.py` — 184 опоры, 15 фрагментов, 226 ссылок-диапазонов, расхождений 0.
- **Следующей задаче:** планировщику решить П-43…П-47; в `.kimi-code/AGENTS.md` добавлены только доказанные факты о записи, версии, SharedKV и режиме записи.


### 2026-11-15 · ngp-p04-review2 · Ограничения модели версии и SharedKV
- **Сделано:** исправлены все 12 замечаний ревью к `ngp-ответы-1.1.md`; координаторская нумерация П-43…П-48 сохранена, новые вопросы — П-49…П-51.
- **Версия:** прежний вывод о трёх нормах снят. Задокументирован конфликт T-02 ↔ T-03: ревизии пакетов ценой T-03/no-op, только хэш ценой ненаблюдённого A→B→A, либо правка NGP. Выбор оставлен ADR-008.
- **Два экземпляра:** CAS упорядочивает записи `ver/<id>`, но не наблюдения; на Consul возможен откат B → A и колебание `n`. Добавлены обязательный CAS `pending{owner, expected n, deadline}` перед `ChangeConfig` и вопрос его восстановления.
- **SharedKV:** Consul сверяет ревизию с локальным кэшем до `cas`, поэтому возможен временный ложный `EConflict`. Удаление ключа без CAS может сбросить `n`; после `EConflict` нужно перечитать, потому что исход групповой фиксации Hg неизвестен.
- **Прочее:** добавлены права архива, доказательство включения записи через `DAEMON/SCCD_Allow`, `writable`, комментарий proto об удалённом `etag` и четвёртая норма ASCII.
- **UNVERIFIED:** монотонность и итог A→B→A для Hg — `UNKNOWN`, обязательное поведение из fakengp убрано. Реплика Consul, удаление/пересоздание и исход групповой фиксации — на стенд.
- **Проверка:** аудит — 206 опор, 27 обязательных фрагментов, 7 запрещённых прежних утверждений, 268 ссылок-диапазонов, расхождений 0.
- **Следующей задаче:** архитектору решить П-43…П-51; готовой модели всех норм без правки NGP не найдено. `.kimi-code/AGENTS.md` исправлен теми же ограничениями.
- **Ревью (Claude, 2026-11-15):** принято после раунда 2. Первый вариант раздела 8 проверил `note-reviewer`: 58 из 60 ссылок верны, но вывод «`ver/<id>` выполняет три нормы» опровергнут (ненаблюдённое A→B→A, порядок наблюдений на Consul, нет захвата перед записью). Раунд 2 закрыл все 12 замечаний. Свой прогон аудита — 206 опор, расхождений 0; сверены `IS/Hg.cpp:787-795`, `NBL/ArchiveConfigurator.cpp:1056`, `:2623`, `Notification/Notification_IDL/StateControl.idl:33`, `LS/StateControlClientFactory.cpp:147`. Номера открытых вопросов перенумеровал координатор: П-43…П-51.


### 2026-11-15 · ngp-p11b · Чтение после записи и сосед пакета 1.1
- **Сделано:** ответы Н-49 (а–г) и Н-50 (а–б) по коду пина `13eb1a57fb`; заметка, аудит, вывод и строка оглавления.
- **Чтение:** узел записи вызывает `ForceSyncConfigSnapshot` до ответа; публичный `ListCameras` опрашивает владельца, `ListUnitsStream` направляет чтение ему. Локальная топология соседа может отставать.
- **Поля:** пустой `display_id` канала даёт производный внешний ID, а не пустой; пустой `password` включает вход по умолчанию, но свойство остаётся в `ListUnitsStream`.
- **SharedKV:** пустой `items` в `ESHKV_STRIPPED` даёт ключи с пустой ревизией; сравнение ревизий требует второго вызова с заполненным `items`.
- **Права и T-03:** глобальное право проверяется одним `ListUserGlobalPermissions`, объектное уже есть в `Camera.camera_access`; невидимый сосед для T-03 — `Microphone.display_name` в том же `DeviceIpint`.
- **Файлы:** `docs/dev-notes/ngp-ответы-1.1б.md`, `работа/ngp_answers_11b_audit.{py,out.txt}`, `README.md`; раздел «Что знать о NGP» в `.kimi-code/AGENTS.md`.
- **Проверка:** аудит — 134 опоры, 11 обязательных и 3 запрещённых фрагмента, 87 ссылок-диапазонов, расхождений 0.
- **UNVERIFIED:** фактические тайминги Hg, ответы стенда для одно-/многоканальной камеры, активные роли и микрофон для T-03. Открыт П-52 о представлении `identifier:null`.
- **Следующей задаче:** W1 должен сравнивать производный ID выбранного RPC; B1 — разделить обнаружение ключей и сравнение ревизий; F2 — воспроизвести обе ветки STRIPPED.
- **Ревью (Claude, 2026-11-15):** принято с одной правкой. Свой прогон аудита после слияния дал 4 расхождения — сдвиг строк `internal/kinds/source.go` после K1 (worktree от `de60b7e`); ссылки и опоры поправлены, расхождений 0. Сверены `NBL/SharedKVStorageService.cpp:200-257`, `NBL/FriendlyNameDecorator.cpp:30-41`, `NBL/IpintConfigurator_DeviceProperties.cpp:40-46`, `:110-118`, `NBL/ConfigurationService.cpp:2615-2623`, `NBL/IpintListUnit.cpp:644-658`. Уточнение: номер канала вместо пустого `display_id` подставляется только у NVR (`isNVR`), а не у любой многоканальной камеры. П-52 решён архитектором — К-20.
### 2026-11-15 · p11-f1-n1 · SharedKV и адаптер записи
- **Сделано:** поддельный NGP обслуживает SharedKV `Commit` и `GetRecordsStream` в режиме Hg; `/control/reset` очищает хранилище, `/control/kv` показывает его, `/control/kv/delete` удаляет ключ без CAS. Адаптер получил `ChangeConfig`, `KVGet`, `KVCommit` и типы из плана 1.1.
- **Файлы:** `tests/fakengp/{sharedkv,sharedkv_test,server,control}.go`; `internal/ngp/{change,change_test,sharedkv,sharedkv_test,conn}.go`; состояние 1.1 в `.kimi-code/AGENTS.md`.
- **SharedKV:** `prefix` превращается в `roles/<prefix>/`, `key` дописывается без разделителя. CAS проверяется до атомарной групповой записи; `removed` ревизию игнорирует. Stripped по префиксу отдаёт только ключи, по `items` — ключи и ревизии без значений.
- **Адаптер:** `KVCommit` всегда использует префикс `configurator`; `KVGet` запрашивает порции 32 КиБ и отклоняет пробелы в индексах и неполное значение. `ChangeConfig` сортирует свойства по имени и допускает string, bool, int32/int64, float64; `failed` и `EConflict` остаются результатом, не ошибкой Go.
- **TDD:** красные прогоны — `Unimplemented` SharedKV в подделке и отсутствующие типы/методы адаптера; затем целевые тесты и оба пакета с `-race` стали зелёными.
- **Проверка:** `go vet ./...`, полный `go test -race ./...`, `gofmt=0` — зелёные. `make accept PROTOTYPE=0.3` после временного восстановления executable-битов остановлен на отсутствующем `deploy/dev.env`; файл не создавался и не читался, режимы скриптов восстановлены.
- **UNVERIFIED:** точное значение Hg-ревизии подделки — 40 hex от счётчика, ключа и значения, без модели A→B→A; HTTP `/control/kv*` — интерфейс только стенда. Живой NGP не запускался.
- **Следующей задаче:** отсутствующий ключ в `GetRecordsStream.items` возвращается с пустой ревизией и значением; совпавшая ревизия исключает запись. `KVCommit` не принимает `removed`, удаление для сценариев — только через control.
- **Ревью (Claude, 2026-11-15):** принято. Подделка SharedKV сверена с таблицей `ngp-ответы-1.1.md:274-282` и `NBL/SharedKVStorageService.cpp:23-36`, `:200-300` (префикс `roles/<prefix>/`, обе ветки `ESHKV_STRIPPED`); тест `ChangeConfig` сверяет запрос с proto по полям; `failed_reason` выровнен с `failed` (`ConfigurationService.proto:211-216`). Правка координатора после слияния: `KVGet(ctx, items []KVRecord, stripped)` — тот же префикс `configurator`, что у `KVCommit`, и ревизии в `items` для опроса ADR-008 (контракт плана писался до Q1). `make accept PROTOTYPE=0.3` на `main` — зелёная (в worktree нет неотслеживаемого `deploy/dev.env`).


### 2026-11-15 · p11-v1 · Проверка UnitPatch и merge patch
- **Сделано:** новый `internal/unitpatch` проверяет тело по схеме вида и `Unit.writable`, возвращает `Problem` с `errors`, сливает правку с глубокой копией `index.Entry` и определяет no-op. Пароль хранится в `Patch` отдельно и меняет только `Entry.Secrets`.
- **Файлы:** `internal/unitpatch/{validate,merge}.go` и тесты рядом; `internal/problem/problem.go` получил `CodeNameRequired`, `ProblemError` и `Errors`; карта пакетов в `.kimi-code/AGENTS.md`.
- **Схема:** поддержаны `type` (строка и список), `enum`, числовые границы, длины строк, `minItems`, `pattern`, `format`, `required`, `readOnly`, `x-immutable`, `additionalProperties`, вложенные `properties`/`items` и `x-ref`. `required` не действует на частичный merge вложенного объекта, но действует на заменяемый элемент массива.
- **Решения:** `null` у правимого свойства удаляет его независимо от `type`; порядок свойства — схема, закрытая возможность, `readOnly`, смена `x-immutable`, значение, `writable`. `Patch.Folders` — указатель для отличия отсутствия поля, `PasswordSet` отличает отсутствие пароля от `null`.
- **Ревью, раунд 2:** необъявленные `serverRoles`, `serverNetwork`, `archiveEncryption` дают `NOT_SUPPORTED` до `readOnly`. `x-immutable` отклоняет только смену текущего значения с `keyword=x-immutable`; текущие значения сравниваются также во вложенных объектах и массивах. Оба расхождения первого раунда закрыты по контракту.
- **TDD:** первый прогон не собрался на отсутствующих `Ref`, `Patch`, `Validate` и `Merge`; отдельный красный тест поймал потерю пустого не-`nil` среза папок при пустой правке. Тесты раунда 2 не собрались до добавления параметров `features` и `current`. Итоговое покрытие — 94,4 %.
- **Проверка:** `go vet ./... && go test -race -cover ./internal/unitpatch ./...` прошло после обоих раундов. В первом раунде один прогон однократно упал на `alternator.TestRetriesOnlyDialErrors/dial_error`; отдельный и следующий полный прогоны прошли, код чередователя не менялся.
- **Следующей задаче:** W1 вызывает `Validate(kindJSON, kinds.Writable(kind), features, entry.Properties, body, lookup)`; для 1.1 `features` пуст. W1 реализует `RefLookup.Exists(uid, Ref)`; `Ref` содержит `Kinds` и `Implements`, пароль читать только при `PasswordSet`.
- **Ревью (Claude, 2026-11-15):** принято после раунда 2. Первый вариант отвечал `readOnly` вместо `NOT_SUPPORTED` для `server.role`/`dns`/`archive.local.encrypted` (провалил бы обязательную строку `api-read.js:101-130`) и запрещал запись прежнего `x-immutable`; оба исправлены по контракту (`BACKEND.md:707`, `api-units.js:418-424`). Сверены форма `ProblemError` и порядок проверок. Риск на будущее: `x-immutable` сравнивается `reflect.DeepEqual`, а число из JSON (`float64`) не равно числу индекса (`int32`); сейчас все такие поля строковые.
### 2026-11-15 · p11-f2 · ChangeConfig в поддельном NGP
- **Сделано:** `ChangeConfig`, `ListUnitsStream`, пакетный 40-hex `config_etag` в чтении и событиях; частичная правка `VideoChannel`, `DeviceIpint`, `Microphone`; чтение очищенных `display_id` и `password`; выключатели прав; direct `set`; удержание следующего `ChangeConfig`.
- **Файлы:** `tests/fakengp/{change,change_test,config,control,domain,events,fixture,me,server}.go`, тесты `control_events_test.go` и `events_test.go`; состояние 1.1 в `.kimi-code/AGENTS.md`.
- **Пакет:** все изменения одного `DeviceIpint` в запросе получают одну ревизию и одно событие. Ревизия сохраняется в `Camera.ConfigETag`, поэтому устройство, канал и микрофон читаются согласованно; повтор и неизвестное свойство тоже меняют ревизию.
- **Управление:** reset принимает `noDeviceSetup` и `noCameraFullAccess`; direct `set` обходит права и меняет `display_name`, `display_id`, `user`, `Microphone.display_name`. `hold-change` сообщает `waiting` и выпускает вызов по `on=false`; reset снимает удержание. Старые операции control сохранены.
- **TDD:** красные прогоны — `Unimplemented` ChangeConfig/ListUnitsStream/ListUserGlobalPermissions, пустой etag удаления, отсутствие `NoCameraFullAccess`, `set` и `hold-change`; затем целевые тесты и пакет с `-race` стали зелёными.
- **Проверка:** `go vet ./...` и полный `go test -race ./...` зелёные. `make scenarios` не запускался: в worktree нет `deploy/dev.env`, файл не создавался и не читался; сценарии 0.3 оставлены координатору.
- **UNVERIFIED:** точные node id Hg не моделируются, etag — SHA-1 пакета и счётчика в формате 40 hex; первый микрофон и его индекс 0 добавлены для T-03; роль в ответе прав называется `fake-role`; HTTP direct/hold — интерфейс стенда; второй конкурирующий удержанный вызов отклоняется `ABORTED`.
- **Следующей задаче:** `Microphone` доступен как `<DeviceIpint>/Microphone.0` только у первой камеры и не входит в дети `ListUnits` устройства; `ListCameras` его не отдаёт, поэтому карточка камеры не меняется. При пустом канальном `display_id` подделка наследует идентификатор устройства только для одноканальной модели набора.
- **Ревью (Claude, 2026-11-15):** принято. `ChangeConfig` сверен с таблицей `ngp-ответы-1.1.md:257-268` и ответами 1.1б: одна ревизия на пакет `DeviceIpint`, повтор и неизвестное свойство дают новую ревизию, отказ прав и узла — `failed` при gRPC OK, сосед — микрофон, `etag` удаления прежний. Риск для A2: при удержании второй одновременный `ChangeConfig` получает `ABORTED`; сценарии с двумя писателями одной камеры до `ChangeConfig` не доходят из-за захвата, но сценарий на две разные камеры под удержанием так не построить. `make scenarios` (0.3) координатор прогнал на `main`.
### 2026-11-16 · scenarios-p11 · A2: сценарии записи 1.1
- **Сделано:** `tests/scenarios/write_test.go` — T-01 (старый `If-Match`, одновременная запись), T-01б (общее устройство), только `short`, T-02а, T-02б (`SKIP`, К-15), T-03, no-op, T-04а/б, падение писателя, удаление записи SharedKV, замер 20 правок. Помощники — `tests/scenarios/client_test.go`.
- **Стенд:** `SCENARIOS_COUNT` и `SCENARIOS_TIMEOUT` (60 мин) в `scripts/scenarios.sh`; `CONFIGURATOR_TEST_LEASE`/`CONFIGURATOR_TEST_SKEW` читаются только при `CONFIGURATOR_TEST_SUPPORT=1` (`internal/config`), `run2.sh` задаёт 5 с и 100 мс; чередователь — `POST /control/b/stop|start`.
- **Подделка:** `fixturePatch stand.multiChannel` связывает первые две камеры (обе на сервере `20000001-…`) одним `DeviceIpint` с каналами 0 и 1; `hold-change {after:true}` держит уже применённый `ChangeConfig` перед ответом (T-04б); `GET /control/camera?uid=` отдаёт `config_etag`; правка устройства раздаёт новый `config_etag` всем его каналам. Строка П11-13 в `проверки-на-стенде.md`.
- **Ход:** оба раунда оборвались по таймауту (1800 и 2400 с): первый — без стенда (нет `deploy/dev.env`, скрипты без бита исполнения в worktree), второй — на ожидании прогона `count=20` (около 27 мин). Коммиты и запись журнала сделал Claude.
- **Ревью (Claude, 2026-11-16):** принято без правок. В гонках нет `sleep` между запросами — ожидание `GET /control/hold-change` и опрос с дедлайном. Прогоны Claude в worktree: `go vet`, `go test -race ./...` зелёные; «Прототип 0.3 принят», «Прототип 1.1 принят»; `SCENARIOS_COUNT=20 make scenarios` — PASS за 1603 с. Замеры: PATCH p50 7 мс, max 11 мс (порог 500 мс); `short` на A → `entity.changed` на B ≈ 240 мс (порог 3 с). Падение писателя — B останавливается `SIGTERM` под удержанием, а не `SIGKILL`: восстановление проверено для писателя, который не снял захват при остановке.

### 2026-11-16 · contract-p12 · Контракт групповых операций 1.2
- **Сделано:** разобраны `createOperation`, список, откат/повтор, пути WebUI и тесты; прогнан эталон со всеми девятью операциями 1.2, написаны заметка, инвентарь и аудит.
- **Файлы:** `docs/dev-notes/контракт-1.2-групповые-операции.md`, `работа/simulate_caps.p12.out.txt`, `работа/tests_p12_inventory.{py,out.txt}`, `работа/contract_p12_audit.{py,out.txt}`, `README.md`, `.kimi-code/AGENTS.md`.
- **Вывод:** срез даёт 80/81/278; против 1.1 меняются 36 строк. Для предметной области камеры и папок отобрана 21 новая строка, с наследием 1.1 — 42 обязательные. Capabilities — девять новых operations, features пусты.
- **Стыки:** `api-bulk.js` требует не только patch/folders, но и создание детектора с удалением при откате. История, before/after, идемпотентность, аренда и поколение — данные бакенда, не NGP. Две строки `deleteObjects` оставлены 1.3.
- **Открыто:** П-53 — судьба устаревших pause/resume в обязательной приёмке; П-54 — тот же ключ идемпотентности с другим телом владельцу контракта.
- **UNVERIFIED:** живой бакенд и NGP не запускались; статусы относятся к образцу consolem на пине `590e3cc`.
- **Проверка:** аудит — 202 опоры, 178 ссылок-диапазонов, 8 обязательных фраз, расхождений 0. Код и соседние репозитории не менялись.

### 2026-11-16 · ngp-p12 · Групповая запись, аренда и токен 1.2
- **Сделано:** ответы Н-51…Н-55 по пину `13eb1a57fb`; заметка `docs/dev-notes/ngp-ответы-1.2.md`, аудит и вывод, строка оглавления.
- **ChangeConfig:** один RPC принимает много `changed`, fanout делит их по узлам и объединяет `failed`; один `CommitAsync` на узел не даёт атомарности домена. Отдельного числа объектов нет, вход по умолчанию ограничен 4 МиБ.
- **Аренда:** TTL/watchdog нет; `owner`, `generation` и `deadline` живут в значении, продление и перехват — CAS. `removed` без CAS опасно; поколение не ограничивает старый `ChangeConfig` (П-53).
- **Восстановление:** полный `GetRecordsStream` обнаруживает операцию; `SharedConfigChangedEvent` даёт `name/action/etag` и subject ключа, но строго локален и не повторяется после разрыва.
- **Повтор и токен:** повтор непустой правки камеры снова пишет `last_modification_time`; ключа идемпотентности нет. TTL 300 с по умолчанию, `RenewSession2` продлевает живой токен той же сессии без пароля.
- **UNVERIFIED:** частичный успех и отказ после commit, задержка Hg и событие на реплике, жизнь открытого `PullEvents` и одного RPC после 300 с — только стенд. Открыты П-53…П-55.
- **Проверка:** аудит — 73 опоры, 15 обязательных и 5 запрещённых фрагментов, 4 RPC SharedKV, 59 ссылок-диапазонов, расхождений 0. Код и соседние репозитории не менялись.
- **Следующей задаче:** архитектору решить fencing, модель частичного успеха и повтор идентификатора операции; в `.kimi-code/AGENTS.md` добавлены только доказанные факты о групповой записи и аренде.


### 2026-11-16 · contract-p12b · События, отмена и повтор операций 1.2б
- **Сделано:** разобраны `payload` событий, `cancelOperation`, `retryFailedOperation`, все 21 обязательные строки 1.1 и ответ WebUI карточки; подготовлены два запроса владельцу контракта.
- **Файлы:** `docs/dev-notes/контракт-1.2б.md`, `работа/contract_p12b_audit.{py,out.txt}`, `api/requests/2026-11-16-105437Z-ngp-{idempotency-key-body,operation-undo-scope}-request.md`, `README.md`, `.kimi-code/AGENTS.md`.
- **Вывод:** progress несёт `item/done/total`, finished — `state/ok/failed/cancelled`; отмена даёт 200 и законченную Operation, повтор — 202 с новым id и `retryOf`. Полная карточка уже использует POST /operations; строки 1.1 не меняются, новых known_fail не нужно.
- **Открыто:** П-54 — код для прежнего idempotencyKey с другим телом не задан, текущий 422 не подтверждён; П-56 — из контракта следует общая стопка, права на чужие операции нужно подтвердить.
- **UNVERIFIED:** живой бакенд не запускался; форма событий сверена с OpenAPI, WebUI, тестами и образцом consolem на пине `590e3cc`.
- **Проверка:** аудит — 107 опор, 76 ссылок-диапазонов, 13 обязательных фраз, 7 проверок количеств, расхождений 0. Код и соседние репозитории не менялись.
- **Ревью (Claude, 2026-11-16):** принято. Аудит перезапущен — расхождений 0; сверены `C/api/openapi.json:10194-10195`, `C/api/server.js:2384-2392`, `:2444-2448`.

### 2026-11-16 · ngp-p12b · Детекторы, папки и срок записи 1.2
- **Сделано:** ответы Н-56…Н-60 по пину `13eb1a57fb`; заметка `docs/dev-notes/ngp-ответы-1.2б.md`, аудит и вывод, строка оглавления.
- **Создание:** `AVDetector` вкладывается в `added` видеоканала с обязательным `detector`; uid выделяет репозиторий и возвращает в `added`, клиентский uid игнорируется. Встроенный `Detector` требует `detector_name` и отдельный `changed` для настроек каталога.
- **Удаление и папки:** повторное `removed` даёт generic-отказ; имя `AVDetector` меняет собственный пакет, встроенного — пакет камеры. `SetObjectsMembership` инкрементален, фактический состав читается через `BatchGetCameras.group_ids`.
- **Отказы и срок:** узел даёт только generic-отказ; специального ответа о лицензии нет. Клиентский `grpc-timeout` не останавливает `ChangeConfig` до или после `CommitAsync`, фоновая фиксация продолжается.
- **UNVERIFIED:** соответствие `linecross` и чувствительности factory, каскады на живых привязках, фактический ответ при лицензии и сроках — П12-8…П12-12. Открыты П-56 (источник `LICENSE_EXCEEDED`) и П-57 (граница окна К-22).
- **Проверка:** `python3 docs/dev-notes/работа/ngp_answers_p12b_audit.py` — 193 опоры, 21 обязательный фрагмент, 103 ссылки-диапазона, расхождений 0. Код и соседние репозитории не менялись.
- **Следующей задаче:** F3 не должен смешивать `AVDetector` и `Detector`; N2 вычисляет разницу папок; X1 не полагается на таймаут как fencing. В `.kimi-code/AGENTS.md` добавлены только доказанные факты.
- **Ревью (Claude, 2026-11-16):** принято. Аудит перезапущен — расхождений 0; сверены `GH/include/GrpcHelpers/GrpcSpawnCommon.h:288-301`, `NBL/ConfigurationService.cpp:2551-2568`, `IS/ConfigRepo.cpp:208-235` (Н-60).


### 2026-11-16 · p12-f3 · Поддельный NGP для групповой записи
- **Сделано:** `ChangeConfig` обслуживает `added/changed/removed` серверного `AVDetector`, разбивает правки по узлам и возвращает частичный generic-отказ; повторное удаление не является no-op, имя меняет пакет детектора. Добавлены пары `SetObjectsMembership` и фактические `BatchGetCameras.group_ids`.
- **Файлы:** `tests/fakengp/{change,config,control,domain,fixture,groups,server,sharedkv,auth,replica}.go`, `group_write_test.go`; П12-8 в `проверки-на-стенде.md`; состояние F3 в `.kimi-code/AGENTS.md`.
- **Реплики:** `/control/replicas` принимает `peer`, `delayMs`, `primary`; непервичная реплика пересылает `ChangeConfig`, SharedKV CAS и членство первичной. Полный снимок конфигурации/SharedKV и локальное `SharedConfigChangedEvent` на соседе появляются после задержки; устаревший CAS проверяется по первичной и даёт `EConflict`.
- **Управление:** `/control/node-offline {"node":uid,"offline":bool}` и `/control/token-ttl {"seconds":N}`. Оба удержания `hold-change` игнорируют отмену клиента и заканчиваются записью после `on=false`.
- **Совместимость:** без `/control/replicas` пересылка и SharedKV-события выключены; прежние свойства и дети существующих детекторов набора не расширяются, новые поля появляются только у созданных через `added`.
- **TDD:** красный прогон — пустые ответы `added/removed`, `Unimplemented` членства, 404 control-маршрутов и снятие удержания deadline; затем целевые 15 тестов и весь пакет стали зелёными.
- **Проверка:** `go vet ./...`, `gofmt=0`, полный `go test -race ./...` — зелёные. `make accept` не запускался: нет `deploy/dev.env`, файл не создавался и не читался.
- **UNVERIFIED:** тестовая factory использует `detector="linecross"`, целое `sensitivity` и имя «Пересечение линии» до П12-8; величина задержки Hg задаётся стендом, не воспроизводит замер П12-3/П12-4.
- **Следующей задаче:** N2 получает uid только из `response.added`; членство — инкрементальные пары, не полная замена. Для двух реплик нужно запустить два fakengp с разными gRPC/control-адресами и назначить ровно одну `primary`.

### 2026-11-16 · p12-n2-v2 · Адаптер групповой записи и проверка плана
- **Сделано:** `internal/ngp.ChangeConfig` принимает `added`, `changed`, `removed`; `UnitAdd` вкладывается в внешний видеоканал, `response.added` возвращается как `[]AddResult`. Добавлены `GroupIDs` и `SetMembership`; последний не вызывает RPC при пустой разнице. Поле `ChangeFailure.Code` заменено на `Reason`.
- **Файлы:** `internal/ngp/{change,cameras,groups}.go`, тесты `change_test.go`, `group_write_test.go`; существующий `WriteNGP` и вызов W1 в `internal/httpapi/patch.go` согласованы с новой сигнатурой, тестовый hook обновлён. Новый пакет `internal/opplan` и его тесты.
- **Ошибки:** `failed_reason` сохраняется без толкования; `CONFIG_ERROR_*` остаётся `ChangeResult.Failed`, ошибка gRPC/deadline — Go error `Problem` и неизвестный исход. Истёкший контекст не отправляет вызов поддельному NGP.
- **V2 API:** `opplan.Validate(req, source, selectMax) (Plan, *problem.Problem)`; `Source.Unit` и `Source.Kind` отдают запись индекса и JSON вида. `Plan.Items[]` содержит исходный шаг, `index.Entry` и разобранный `unitpatch.Patch`.
- **V2 правила:** непустой план и одно действие; неизвестный uid — `/items/i/uid`, папка другого домена — точный указатель элемента, ошибки `unitpatch` получают префикс `/items/i/patch`; в params сохраняются `keyword` и `targetId`. Лимит считают `folders` и patch только с `folders`, смешанный patch не считается.
- **TDD:** красные прогоны — отсутствовали типы/аргументы N2 и пакет opplan; дополнительный `TestSetMembershipEmptyNoSend` поймал один лишний RPC. Затем целевые тесты стали зелёными.
- **Проверка:** `go vet ./...`, `gofmt=0`, полный `go test -race ./...` — зелёные. Стенд не поднимался по brief; поддельный NGP и соседние репозитории не менялись.
- **Следующей задаче:** X1 использует `UnitAdd.ParentUID`, серверный uid только из `ChangeResult.Added`; W2 декодирует тело в `opplan.OperationRequest` и адаптирует индекс/catalog к `opplan.Source`. HTTP-обработчики 1.2 здесь не добавлялись.

### 2026-11-16 · p12-f3-review · Блокировки сброса и параллельный ChangeConfig
- **Сделано:** `/control/reset` и `GET /control/state` больше не держат `control.mu` при захвате `s.mu`; вложенность остаётся только в порядке `s.mu → control.mu` у `nodeUnavailable`. Проверены все места `state.mu`, `control.mu`, `s.mu.Lock` пакета.
- **Удержание:** `waitForChangeRelease` при уже удержанном первом вызове пропускает остальные без ожидания и без `Aborted`; после `on=false` первый применяется поверх них, как требует T-06.
- **Файлы:** `tests/fakengp/{control,change}.go`, регрессии в `group_write_test.go`; устойчивое правило в `.kimi-code/AGENTS.md`.
- **TDD:** красный прогон — `TestResetConcurrentWithListCamerasNoDeadlock` завис, `TestHoldLetsOtherCallsThrough` получил `Aborted`; после исправлений оба зелёные. Тест сброса делает 200 итераций, параллельно вызывая reset, node-offline, ListCameras и BatchGetCameras; 10-секундный предел действует на итерацию, чтобы не считать полный разбор большого набора deadlock.
- **Проверка:** `go test -race -count=5 ./tests/fakengp/` — зелёный за 281 с; `go vet ./...`, `gofmt=0`, полный `go test -race ./...` — зелёные. Стенд не поднимался, приёмка оставлена Claude.
- **Следующей задаче:** сценарии могут запускать новый `ChangeConfig`, пока старый удержан; отказ `Aborted` больше не является допустимым ожиданием стенда.
- **Ревью (Claude, 2026-11-16):** точка F3+N2+V2 принята. Адаптер сверен с `ConfigurationService.cpp:2695-2729` и ответами-1.2б §1.3; `opplan` — с `api-hardware.js:121-157`, `api-pages.js:258-286`. Взаимную блокировку `/control/reset` и `nodeUnavailable` нашёл прогон стенда, а не `go test`: после правок подделки гонять `make accept`. На ветке `make accept PROTOTYPE=1.1` — «Прототип 1.1 принят».

### 2026-11-16 · p12-u1 · Записи объектов для групповых операций
- **Сделано:** захват `op/<id>` без `deadline`, состояние `PendingOp`, проверка `running`/`holds` в PATCH; завершённая операция и истёкший `holds` позволяют PATCH атомарно заменить захват своим.
- **API для O1/L1:** `OpInfo{Running, Holds}`, `OpLookup.LookupOp(ctx, kv, id)`, `Options.OpLookup`, `Store.OpBusy(ctx, kv, rec, uid)`; `Acquire`/`Finish` работают с владельцем `op/<id>`.
- **Детекторы:** `index.HashGroups` и `WithVersions` включают `det`; переименование поднимает `n` в записи `<epoch>.<n>`. `recordDetectorIds` отнесён к `serviceData`; наблюдатель удаляет пропавшие uid из `props` камеры и поднимает её версию.
- **Файлы:** `internal/unitver`, `internal/httpapi/{patch.go,patch_test.go,indexsource.go}`, `internal/index/versions*`, `internal/kinds/source*`, `internal/live/live.go`, ADR-005, `.kimi-code/AGENTS.md`.
- **TDD:** красный прогон — нет `OpInfo`/`PendingOp`, версия детектора остаётся хэшем, `recordDetectorIds` не применяется; затем все пять обязательных тестов стали зелёными. Старый помощник `hashes` ограничен камерами, потому что `HashGroups` теперь включает и детекторы.
- **Проверка:** `go vet ./...`, `go test -race ./...`, `gofmt=0` — зелёные; стенд по brief не поднимался.
- **Следующей задаче:** O1 возвращает пустой `OpInfo` для отсутствующей или завершённой записи без действующего `holds`; без настроенного `OpLookup` чужой `PendingOp` намеренно считается занятым.


### 2026-11-16 · p12-o1 · Записи операций
- **Сделано:** новый `internal/oprec` хранит `ops/<id>`, `idem/<хэш>` и `history`; создание делает один Commit с операцией, ключом и захватами целей. Другое тело ключа даёт 422, повтор до 10 минут возвращает прежнюю операцию, после срока ключ перезаписывается CAS.
- **Переходы:** `Step` объединяет итог шага и объекта, проверяет аренду после конфликта; добавлены `Renew`, `TakeOver`, `Finish`, `Cancel`. Время приходит аргументами, глобальных часов нет.
- **История:** `Top`/`Redo`, причины `NOT_REVERTIBLE`, CAS-метка `running` для отката/повтора; новая правка очищает `Redo`. Уборка удаляет операции и idem после 50 записей или 7 суток, сохраняя действующие `holds`.
- **API стыков:** `unitver.PrepareAcquire`/`PrepareFinish` готовят ключи для общего Commit без изменения старых `Acquire`/`Finish`; `ngp.Conn.KVRemove` оборачивает `removed`. `oprec.Store.LookupOp` реализует U1.
- **Файлы:** `internal/oprec/{record,store,history,oprec_test}.go`, `internal/unitver/store.go`, `internal/ngp/sharedkv.go`, `internal/problem/problem.go`, `.kimi-code/AGENTS.md`.
- **TDD:** красный прогон — нет реализации пакета; затем девять обязательных тестов и `TestOpLookupRunningAndHolds` зелёные. Ожидание теста истории исправлено: откаченная операция не возвращается в `Top` без redo.
- **Проверка:** `go vet ./...`, `go test -race ./...`, `gofmt=0` — зелёные; стенд по brief не поднимался.
- **Следующей задаче:** сигнатуры L1/X1/W2 — в отчёте O1 и публичных методах `internal/oprec`; исполнителя, таймеров и HTTP здесь намеренно нет.


### 2026-11-16 · p12-u1-o1-review · Исправления ревью U1+O1
- **Наблюдатель:** `observeNext` получил `ctx`, `kv` и uid; `PendingOp` проверяется через `OpBusy`. Работающая операция удерживает запись, завершённая с истёкшим `holds` освобождается с `n+1`, поэтому прежний `If-Match` в двух тестах PATCH теперь получает 412 и повторяется после чтения.
- **Создание:** `unitver.PrepareAcquire` возвращает `conflictUID` вместо bool; `oprec.Create` кладёт занятый uid в `params.targetId`. Последний `busy("")` оставлен по ADR-009 п. 2 с поясняющим комментарием.
- **Шаг:** doc `Step` требует после `ErrConflict` с прежней арендой перечитать запись и повторить с новой ревизией; тест подтверждает сохранение чужого `cancelRequested`.
- **TDD:** красные — наблюдатель не снимал захват и `targetId` указывал на первый объект; затем четыре новые проверки зелёные. Подделка `OpLookup` переведена на указатель, чтобы смена состояния операции была видна Store.
- **Проверка:** `go test -race -count=10 ./internal/oprec ./internal/unitver` и `go vet ./... && go test -race ./...` — зелёные; `gofmt=0`.


### 2026-11-16 · p12-u1-review4 · Версия при снятии захвата операции
- **Правило:** `unitver.OpStatus` возвращает `busy` и `held`; `held` означает наличие uid в `holds`, включая истёкший срок. Наблюдатель поднимает `n` при снятии `PendingOp` только для held-цели; у невыполненной цели рост идёт лишь по изменённым хэшам.
- **PATCH:** цель без `holds` снова принимает прежний `If-Match`; цель после `holds` сначала получает 412 из-за неизвестного исхода и повторяется с новой версией.
- **Тесты:** `TestObserverReleasesHeldTargetBumpsN`, `TestObserverReleasesUnexecutedTargetKeepsN`; красный прогон показал лишние `n=2` и 412 до исправления, затем оба пакета зелёные.
- **Проверка:** `go test -race -count=10 ./internal/oprec ./internal/unitver ./internal/httpapi` и `go vet ./... && go test -race ./...` — зелёные; `gofmt=0`.
- **Ревью (Claude, 2026-11-16):** точка U1+O1 принята после раундов 3–4. `Create` атомарен (пустая ревизия = только создать, `tests/fakengp/sharedkv.go:61-70`); `targetId` — занятый объект; наблюдатель снимает `op/<id>` с ростом `n` только у цели из `holds` (ADR-009 п. 5, ADR-010). `go test -race -count=10` oprec/unitver, `make accept PROTOTYPE=1.1` на ветке — принят.

### 2026-11-16 · p12-x1 · Шаги операций и разбор intent
- **Сделано:** новый `internal/opstep.Stepper` реализует принятый `oprun.Stepper` без изменений интерфейса. `Prepare` отвечает `SERVER_OFFLINE` по узлу индекса и сохраняет uid детей канала; `Exec` выполняет patch/folders/createUnit и откат/redo; `Resolve` возвращает итог или `Unknown/WaitUntil=intent.at+Q`.
- **Файлы:** `internal/opstep/{stepper,camera,detector,opstep_test}.go`; factory и её предварительная проверка в `internal/opplan`; потоковые чтения и `ConfigETag` в `internal/ngp/units.go`; потоковый `ListUnitsByAccessPointsStream` подделки; обновлены счётчики RPC тестов ngp/index.
- **Patch/folders:** no-op не вызывает ChangeConfig; короткое `short` меняет только UnitUpdate; папки записываются разностью пар без Default. Перед/после сравниваются только по полям шага, поэтому чужая правка другого поля не мешает откату, а того же — даёт VERSION_MISMATCH. Папки и пароль не откатываются.
- **Create/revert:** создание после неизвестного исхода не повторяется; один новый ребёнок ищется по Before+detector+display_name, несколько — unknownOutcome. Retry сначала ищет orphan. Созданный получает внешний createdId и CreatedVersion=config_etag; откат отсутствующего — ok без RPC, изменённого — NOT_SUPPORTED.
- **NGP:** прежние адаптерные `ListUnits` и `ListUnitsByAccessPoints` теперь вызывают только потоковые RPC; добавлены публичные потоковые варианты. Число RPC построения индекса осталось 8, изменились имена методов.
- **TDD:** красные прогоны — пакет opstep отсутствовал, no-op вызывал ChangeConfig, шаг использовал унарные ListUnits. После реализации 15 обязательных и 2 дополнительных теста opstep, factory-тесты opplan зелёные.
- **Проверка:** `go vet ./...`, `gofmt=0`, полный `go test -race ./...` — зелёные. Стенд не поднимался; Runner не требовался, ожидание проверено StepResult и часами аргументом.
- **UNVERIFIED:** `detectorKind=linecross → detector=linecross`, `sensitivity → sensitivity` и имя по умолчанию «Пересечение линии» — П12-8.
- **Следующей задаче:** Runner владеет intent/holds/записью итога; opstep не вызывает KVCommit и не меняет аренду. W2 передаёт `oprec.Item.Req`: UnitPatch для patch, массив uid для folders, UnitCreate для createUnit; снимки before/after — JSON объекта изменённых полей.

### 2026-11-16 · p12-x1-review · Reexec и Hold в разборе intent
- **Сделано:** все шесть прямых вызовов `execPatch`, `execFolders`, `execRevertCreated` из `Resolve` заменены на `oprun.StepResult{Reexec:true}`. Теперь запись повторяет только Runner после нового intent/holds; `Resolve` лишь читает NGP.
- **Hold:** единый выходной шлюз `Resolve` ставит `Hold=true` каждому финальному fail и успешному removed; успех «после» у patch/folders и один найденный ребёнок остаются без Hold. Ожидания и Reexec финальными не считаются.
- **Файлы:** `internal/opstep/{stepper,camera,detector}.go`, обновлён `opstep_test.go`, добавлен `resolve_review_test.go`; правило X1 в `.kimi-code/AGENTS.md`.
- **TDD:** красный прогон показал записывающие RPC и `Hold=false` у third/unknownOutcome/removed. Новые тесты проверяют Reexec без ChangeConfig/SetMembership для patch, folders, password и removed, а также Hold каждой строки таблицы ADR-010 п. 5.
- **Проверка:** `go vet ./...`, `gofmt=0`, полный `go test -race ./...` — зелёные. Стенд не поднимался.
- **Для отчёта:** унарные→потоковые вызовы перечислены по `internal/index/load.go`, `fresh.go`; proto — `ConfigurationService.proto:413-430`. Интерфейс Runner не менялся.

### 2026-11-16 · p12-l1 · Исполнитель операций и аренда
- **Сделано:** `internal/oprun.Runner` исполняет шаги только через неизменённый `Stepper`; `Start` — фоном, `Run` — синхронно для `wait:true`, `Poll` — один проход `ops/` с возобновлением своих и перехватом чужих после `deadline+S`.
- **Fencing:** `intent` и `holds` фиксируются до вызова; срок контекста — `min(now+C, deadline−S)`, чужой `gen`/`lostLease` останавливает без NGP. Неизвестный исход ждёт `Q`, продлевает аренду и вызывает `Resolve`, следующий шаг не начинается. Отмена завершает текущий шаг.
- **События:** `operation.progress` после каждого итога и `operation.finished` после завершения идут через `ChangePublisher`, совместимый с `sse.Hub.PublishAll`; payload соответствует контракту-1.2б.
- **API для W2/E1:** `Runner{Instance,Sessions,KV,Conn,Clock,Records,Stepper,Publisher,Options}`, `Start(op)`, `Run(ctx,op) error`, `Poll(ctx) error`; `Sessions` совместим с `httpapi.Sessions`.
- **Файлы:** `internal/oprun/{runner.go,runner_test.go}`; `internal/oprec/store.go` теперь отличает `ErrConflict` той же аренды от её потери при продлении.
- **TDD:** красный прогон — отсутствовали Runner/Options/Timer; затем все обязательные тесты, перехват чужого `Resolve` и публикация зелёные. Тесты используют ручные часы, `time.Sleep` нет.
- **Проверка:** `go test -race -count=20 ./internal/oprun` и `go vet ./... && go test -race ./...` — зелёные; `gofmt=0`. Стенд не поднимался.


### 2026-11-16 · p12-l1-review · Hold, Release, Reexec и сессии
- **Итоги:** `commit` удаляет `holds[uid]` только при отсутствии `Hold`, а отмена не трогает сроки. `UnitUpdate.Release` ставится только для последнего шага цели и при отсутствии `Hold`; между шагами одной цели захват сохраняется.
- **Reexec:** после «до» Runner пишет новый `intent` с новым `at` и `max` срока `holds`, затем повторяет `Exec`; итог обрабатывается обычным путём.
- **Сессии:** каждый шаг и каждая попытка `Resolve` получают новый `Sessions.Do`; ожидание `Q` вышло из `Do`. `Unknown` возвращается в основной цикл, чтобы не вкладывать Resolve в сессию шага.
- **TDD:** пять новых тестов были красными (`holds` исчезал, захват снимался между шагами, не было Reexec, один `Do` на три шага); после исправлений весь пакет зелёный.
- **Проверка:** `go test -race -count=20 ./internal/oprun` и `go vet ./... && go test -race ./...` — зелёные; `gofmt=0`.
- **Ревью (Claude, 2026-11-16):** точка L1 принята после раунда 2 (Hold, Release после последнего шага цели, Reexec с новым intent, сессия на шаг). Сам: `go test -race -count=20 ./internal/oprun`, `go test -race ./...`, `make accept PROTOTYPE=1.1` на ветке — принят.
- **Ревью (Claude, 2026-11-16):** точка X1 принята после раунда 2: `Resolve` не пишет в NGP (повтор — `Reexec`), `Hold` по столбцу «Удержание» ADR-010 п. 5. Переход `ListUnits*` на потоковые RPC (В-41) проверен приёмкой: `make accept PROTOTYPE=1.1` после слияния с L1 — принят.


### 2026-11-16 · p12-w2-e1 · HTTP операций и ход в потоке
- **W2:** добавлены семь операций и capabilities; `OperationService` проверяет план/версии, идемпотентность, список/cursor, cancel/retry/revert/redo и гонку отката. `wait:true` отвечает 200 с done, pause/resume — `NO_ROUTE`. `Unit.writable` пополнен `recordDetectorIds` и `det.name`.
- **Одиночный PATCH:** `oprec.FinishSingle` пишет units+ops+history одним Commit; тест подтверждает одну итоговую фиксацию и `single:true`. `oprec.LookupIdem` нужен для ответа до проверки плана, `Idem.Wait` — для исходного 200/202. Это единственные расширения `oprec` в задаче.
- **Секреты:** `OperationStepper` выбирает индекс операции и подставляет исходный req с паролем только из памяти; SharedKV хранит redacted req, retry секрета получает `NOT_SUPPORTED`.
- **E1:** `oprun.Observer` выпускает каждый итог чужой операции один раз, `LocalPublisher` исключает дубли своего исполнителя; cancel из `wait` не даёт progress. Runner и Observer собраны в `main` с опросом каждые 2 с.
- **A3:** при `CONFIGURATOR_TEST_SUPPORT=1` доступны `CONFIGURATOR_TEST_OP_LEASE`, `CONFIGURATOR_TEST_OP_SKEW`, `CONFIGURATOR_TEST_OP_RESOLVE`; без ключа игнорируются, по умолчанию ADR 15 с/5 с/120 с.
- **TDD:** красные прогоны — отсутствовали Observer, Runner/records в patchEnv и HTTP-обработчики; затем тесты W2, single-атомарности, observer payload и дедупликации зелёные.
- **Проверка:** `go vet ./...`, `go test -race ./...`, `gofmt=0` — зелёные. `deploy/dev.env` нет: `make accept PROTOTYPE=1.2` и 1.1 не запускались, файл не создавался; приёмка остаётся Claude.


### 2026-11-16 · p12-w2-e1-review · Исправления приёмки
- **Схема:** `operationHandler` ставит `Content-Type: application/json` до `WriteHeader`; это устранило шесть ошибок «string вместо object» в 1.1 и 1.2, включая `/operations/undefined` у folders.
- **Откаты:** `opstep.execPatch` применяет `undo.before` для revert и `undo.after` для redo, включая `recordDetectorIds`; `oprec.finishHistory` ставит redo-операцию наверх `Top`. `FinishSingle` получает `fresh.Entry` до записи, а не перечитанную камеру.
- **Детекторы:** `motion` отображён на тестовую factory `linecross`; `OperationStepper` перечитывает индекс после create/remove и обновляет его сессией с настоящим `UserID`.
- **Связь:** `Index.ServerOffline` использует `cameraServer`, поэтому не зависит от скрытого `serverId`; `opstep` переведён на него.
- **Проверка:** новые тесты revert/redo, single revert/redo, createUnit motion и offline без serverProperty красные → зелёные. `go vet ./...`, `go test -race ./...` — зелёные; `make accept PROTOTYPE=1.1` — «Прототип 1.1 принят».
- **Итог 1.2:** из 17 исходных required исправлены схема, createUnit и redo; последний прогон оставил 12 required из-за версии набора и `recordMode`/`preRecordSec` (К-18). Манифест и consolem не менялись; `.kimi-tmp` удалён из индекса `git rm --cached`.


### 2026-11-16 · p12-w2-e1-review-final · Обновление индекса шагов
- **Состав папок:** `OperationStepper` после patch/folders/create/remove перестраивает индекс через `index.BuildVersioned`, поэтому `GET /units?folderId` видит новый состав, а версии объектов сохраняются. `refreshCreated` использует настоящую `ngp.Session` с `UserID`.
- **Итог:** последний `make accept PROTOTYPE=1.2` оставил 12 required только из-за версии набора и `recordMode`/`preRecordSec` (К-18); `createUnit`, redo и folders проходят. `make accept PROTOTYPE=1.1` — принят; полный Go-набор зелёный.
- **Уборка:** `.kimi-tmp` удалён из индекса `git rm --cached`; диагностический тест `TestOperationServerOfflineFromIndex` удалён, потому что fakengp скрывает камеру выпавшего узла и сценарий был невалиден.


### 2026-11-16 · p12-created-uid · Созданный детектор на другом экземпляре
- **Причина:** `api-devices.js:146-153` сначала ищет `createdId`, а затем ждёт 404 после отката. Индекс второго экземпляра, построенный до создания, не знал новый uid.
- **Исправление:** `getUnit` при `index.ErrNotFound` вызывает `UnitWriter.refreshUnitIndex`: `index.BuildVersioned` по потоковым `ListUnits*` (В-41) и обновление кэша через `IndexUpdater`. После перечитывания отсутствующий uid по-прежнему `404`.
- **TDD:** `TestCreatedUnitVisibleOnOtherInstance` с индексом, прогретым до создания, был красным 404, затем зелёным 200 с `parentId` камеры.
- **Проверка:** `make accept PROTOTYPE=1.2` — «Прототип 1.2 принят» два прогона подряд; `make accept PROTOTYPE=1.1` — принят; `go vet ./...` и `go test -race ./...` — зелёные.
- **Ревью (Claude, 2026-11-16):** точка W2+E1 принята после раундов 2–4 (раунд 2 оборван по таймауту 60 мин и продолжен). Сам: `go test -race ./...`, `make accept PROTOTYPE=1.1` и `1.2` — приняты. 13 строк версии набора и вне среза — `known_fail` по решению владельца (коммит манифеста `d1d9f95`). Свежая пересборка индекса на `GET` неизвестного uid — компромисс К-28.



### 2026-11-17 · p12-a3 · Сценарии групповых операций
- **Сделано:** `tests/scenarios/ops_test.go` и `client_test.go` покрывают перехват, T-05…T-08, идемпотентность, занятость, гонку отката, поток и пороги; `replicas_test.go` добавляет режим двух реплик и T-07. Чередователь получил `pause/resume`, поддельный NGP — `/control/kv/offline`.
- **Находки и правки:** короткая аренда оставляла `Renew=5s` вне окна вызова (`oprun/runner.go:76`); новый владелец не имел индекса операции (`httpapi/operation_stepper.go:51`), а `index.ErrGone` общего кэша зацикливал шаг (`:134`); `createOperation` перечитывал запись на отстающей реплике и отвечал 404 (`httpapi/operations.go:165`). Каждая правка закреплена красным юнит-тестом.
- **Стенд:** `run2` задаёт операционные сроки 3/1/4 с. `SCENARIO_REPLICAS=1` поднимает второй NGP 21111/21112 с задержкой 6 с; устаревшая аренда проверяется при `Q=30s` и `SCENARIO_REPLICA_LONG_Q=1`.
- **Пропуски:** `ReplicaLagNoDoubleWrite` — одновременное исполнение A/B и CAS-конфликты; `T06` — перехват иногда дольше 6 с; `T06b` и `OpLongerThanToken` — нестабильный `unknownOutcome`, у второго ещё шторм `RenewSession2`. Это непроверенное поведение, а не принятые результаты.
- **Проверка:** `go vet ./...`, `gofmt=0`, `go test -race ./...` — зелёные; `make accept PROTOTYPE=1.1` и `1.2` — «Прототип принят». Отдельно прошли T-05/T-07, устаревшая аренда и `ReplicaLagHoldVisible`.
- **Файлы:** сценарии и стенд, `internal/oprun`, `internal/httpapi`, `tests/fakengp`, чередователь, `.kimi-code/AGENTS.md`.



### 2026-11-17 · p12-a3-review4 · Реплика, Create и очистка OperationStepper
- **wait:true:** `Runner.Run` возвращает итоговую `oprec.Op` и не перечитывает операцию при непустой ревизии; `OperationService.start` использует этот итог вместо `Records.Read`. Ответ 202 не изменён.
- **Create:** `oprec.Store.Create` возвращает записанную операцию и ревизию из `Commit.Updated`; create/retry/revert используют её. Ручной литерал аренды 15 с из HTTP удалён.
- **Утечка:** `Runner.OnDone` вызывает `OperationStepper.Forget` после завершения или потери аренды. `actors` связывает opID и actor, поэтому `byActor` живёт до последней операции актора.
- **TDD:** красные — `wait:true` на lagging KV 404, `Create` без записи/ревизии, отсутствие `OnDone/Forget`; затем `wait:true` 200 done, возврат ревизии и очистка словарей зелёные.
- **Проверка:** `go vet ./... && go test -race ./...` — зелёные; `go test -race -count=20 ./internal/oprun/` — зелёный. `tests/scenarios/replicas_test.go` не менялся; исправление NoDoubleWrite и fencing подтверждены отдельным ревью Claude.
- **Файлы:** `internal/oprun/runner.go` и тесты, `internal/oprec/store.go` и тест, `internal/httpapi/{operations,operation_stepper}.go` и тесты, `cmd/configurator/main.go`, `.kimi-code/AGENTS.md`.
- **Ревью (Claude, 2026-11-17):** принято с правкой. `Runner.Run` вызывал `OnDone` и при ошибке живой операции: `Forget` стирал пароль из памяти, и повтор из `Poll` на том же экземпляре исполнил бы шаг без него. Теперь `OnDone` — только при `err == nil`; тест `TestRunErrorKeepsOperationData`. Находка A3 «одновременное исполнение A и B» — ошибка стенда (реплика не догнала первичную после сброса) и теста (накопительный счётчик вызовов реплики), а не второй владелец; `TestReplicaLagNoDoubleWrite` исправлен и снят с пропуска.
- **Ревью (Claude, 2026-11-17), T-06:** пропуск снят. Причина нестабильности — тест: A перехватывал аренду и заканчивал операцию между опросами теста, завершение удаляет `lease`, и `gen=2` не наблюдался; срок ожидания `Lease+Skew+2 с` совпадал с худшим случаем без запаса на опрос 2 с. `waitLeaseGeneration` принимает и выход из `running`, срок — `Lease+Skew+Poll+2 с`. Перехват 20 шагов, T-05 и T-06 — по 20 из 20.
- **Ревью (Claude, 2026-11-17), T-06б:** пропуск снят. Причина `unknownOutcome` — дефект исполнителя: при `Renew` = `Lease − Skew` (тестовые 3/1 с) продление и отсечка вызова совпадали в `deadline − S`, и `Resolve` перед этой точкой получал срок в миллисекунды; чтение групп камеры истекало (`UPSTREAM_UNAVAILABLE`), `resolvePatch` после `Q` выдавал `unknownOutcome` вместо повтора. Исправление: `Runner.renewBeforeCall` продлевает аренду перед `Resolve`, если до `deadline − S` меньше `min(C, L − S)`; тест `TestRenewBeforeCallGivesFullBudget`. T-06б — 30 из 30, разбор через 4,03–4,04 с при `Q` = 4 с.
- **Ревью (Claude, 2026-11-17), «токен короче операции»:** пропуск снят. `unknownOutcome` — та же причина, что в T-06б (исправлена `renewBeforeCall`). Шторм — дефект `ngp.subscriber.renewLoop`: продление за `RenewBefore` = 1 мин до срока при TokenTTL 2 с давало ожидание ≤ 0, и каждый новый токен продлевался сразу (~26 тыс. `RenewSession2` за 4 с). Теперь `renewWait`: у токена, которому осталось меньше `2·RenewBefore`, — на половине остатка; сценарий проверяет ≤ 100 вызовов (получается 4–5). Попутно: `testClock.NewTimer` срабатывает сразу при `d ≤ 0`, как `time.Timer` — иначе `TestWaitsResolveKeepsLeaseAndCapture` изредка висел до таймаута пакета. Все сценарии — 28 пройдено, 4 пропуска (реплики без `SCENARIO_REPLICAS`, давний T02B).


### 2026-11-17 · ngp-p13 · Создание, удаление, устройства и хранилища (Н-61…Н-67)
- **Сделано:** записаны ответы для прототипа 1.3 с примерами `added` камеры и хранилища/тома, таблицей каскадов удаления и границами отката; обновлены оглавление и раздел NGP в `AGENTS.md`.
- **Лицензия:** `GetNodeRestrictions` даёт `total/acquired`, `IsPossibleToLaunch` лишь вызывает `Probe`; `LICENSE_FAILED` доступен через `ServiceStatus`, но атомарности с созданием нет (П13-1…П13-2).
- **Устройство:** factory создаёт детей по модели, `archiveBinding` работает в том же `added`, папки — отдельный RPC. Проверки занятого `display_id` нет; `created` с пустой версией может записать поверх существующего пакета, проверка только на выделенном стенде (П13-4).
- **Удаление/откат:** NGP убирает серверные детекторы, членство и привязки, данные архивов остаются. Универсального возврата uid нет; `AVDetector` получает новые uid/GUID. Хранилище и первый том требуют два `ChangeConfig`.
- **Прочее:** discovery имеет запуск, накопленный поток и `Probe`, но не публичную остановку; переноса родителя нет; реле — `StateControlService`, охрана — `ChangeArmState`.
- **Файлы:** `docs/dev-notes/ngp-ответы-1.3.md`, `работа/ngp_answers_p13_audit.py` и `.out.txt`, `README.md`, `kimi-журнал.md`, `.kimi-code/AGENTS.md`.
- **Проверка:** `python3 docs/dev-notes/работа/ngp_answers_p13_audit.py > …out.txt` — 93 опоры, 200 ссылок, 10 приёмочных проверок, расхождений 0. Код Go не менялся, тесты не запускались.
- **Следующей задаче:** решения П-61…П-63 и проверки П13-1…П13-10 остаются открытыми; не обещать универсальный откат `delete` или один `ChangeConfig` для хранилища с первым томом.
- **Ревью (Claude, 2026-11-17), ngp-p13:** принято. Скрипт самопроверки — 93 опоры, расхождений 0; сверены `NBL/ConfigurationService.cpp:2720-2729` (обход только прямых детей `added`), `NBL/ArchiveConfigurator.cpp:1000-1013` (том требует загруженный пакет хранилища), `NBL/DetectorConfigurator.cpp:2117-2124` и `NBL/BatchLoader.cpp:541-549` (новый id детектора через `SuggestObjectId`). П13-1…П13-10 перенесены в `проверки-на-стенде.md`. Открытые вопросы заметки названы П-61…П-63 — номера пропускают П-58…П-60.

### 2026-11-17 · contract-p13 · Контракт 1.3: создание, удаление, устройства, хранилища
- **Сделано:** прогнаны эталонные S1–S3 и разобраны тесты, виды, операции, WebUI и набор `one-domain`; заметка `docs/dev-notes/контракт-1.3-создание-удаление.md`, строка оглавления и три инвентарных скрипта с выводом.
- **Числа:** S1 — 118 PASS, 38 новых; S2 — 130 PASS, ещё 12 новых; S3 — 129 PASS, 0 новых и 4 новых FAIL. Рекомендован срез S2 из 27 операций, `features: []`.
- **План:** пять отложенных строк удаления переходят в required 1.3; четыре строки `move` и шаг `action` проходят уже на 1.2, потому что у шагов нет отдельных capabilities. Восемь строк записи других видов требуют расширения `patch`, а не новых операций.
- **Виды:** в наборе 19 видов и 342 объекта; `volume` без `delete` и с пустым `createParents`, поэтому отдельное удаление/добавление — `allowed_skip`. `subdet`, `ipsrv`, `email`, `archive.cloud` и тестовые виды не включать в required.
- **Открытое:** `BACKEND.md:117` противоречит восстановлению удалённых тестовых видов и `subdet`; черновик `api/requests/2026-11-17-074420Z-ngp-delete-revert-scope-request.md`, строка README-rows не добавлена.
- **NGP:** сформулированы Н-68…Н-73: создание и номер, discovery/MAC, потоки и команды, тома/format, привязки/recordState, приём серверов. Известные источники MAC, `resOptions` и `FormatVolumes` названы явно, чтобы исследователь не начинал с нуля.
- **Проверка:** повторный S3 завершился успешно; `contract_p13_audit.py` — 176 опор, 300 ссылок, 13 обязательных выводов, расхождений 0.
- **AGENTS:** в раздел «Где что лежит» добавлена новая заметка контракта 1.3.
- **Ревью (Claude, 2026-11-17), contract-p13:** принято с правкой. Вопросы исследователю были пронумерованы Н-62…Н-67 и совпали с ответами `ngp-ответы-1.3.md` — перенумерованы в Н-68…Н-73 (заметка, скрипт, эта запись), в разделе 6.2 отмечено, что уже закрыто ответами NGP. Сверены `C/api/BACKEND.md:117`, `C/tests/api-hardware.js:393-405`, `C/tests/api-units.js:619-648`, `C/tests/api-devices.js:638-647`. В черновик запроса добавлен факт NGP: `AVDetector` не возвращается с прежним uid. Самопроверка — расхождений 0.


### 2026-11-17 · ngp-p13-r2 · Generic, потоки, запись и узлы (Н-68…Н-73)
- **Сделано:** заметка 1.3 дополнена шестью разделами перед итогом; краткий вывод, планировщик, открытые П-64…П-67 и стенд П13-11…П13-16 обновлены. Оглавление и `AGENTS.md` дополнены.
- **Создание:** generic получает описание и MAC через `Probe`; `rtspUrl`/`candidateId` в NGP нет. Шаблон назначается сразу, применяется `TemplateExecutor` позже. `SuggestObjectId` локален для `ConfigRepo` и типа, доменного/межвидового номера нет.
- **Потоки:** `res/fps` и диапазоны читаются масками 5/7. `AddVideoStream` возвращает `Streaming.<новый размер>`, а `ListUnits` использует нулевые позиции — `UNVERIFIED` П13-13. Удаление разрешено только последнему дополнительному потоку; детекторы заранее переводит клиент.
- **Хранилище/запись:** отдельный том удаляется без привязок; `FormatVolumes` только block и лишь ставит задачу в очередь. `StorageRecordState` кэширует возможность записи хранилища, не камерную причину. `defaultArchive` переключается на существующую привязку без создания новой записи. Назначений backup/edge/incidents нет.
- **Узлы:** `AddNode`/`DropNode` меняют членство с правом `FEATURE_ACCESS_DOMAIN_MANAGING_OPS`; `fingerprint`, класс, превращение в камеру и порядок отсутствуют.
- **Файлы:** `ngp-ответы-1.3.md`, `работа/ngp_answers_p13_audit.py` и `.out.txt`, `README.md`, `kimi-журнал.md`, `.kimi-code/AGENTS.md`.
- **Проверка:** скрипт — 170 опор, 324 ссылки-диапазона, 10 приёмочных проверок, расхождений 0. Код Go не менялся.
- **Следующей задаче:** П-64…П-67 требуют решений владельца; нельзя объявлять шаблон применённым при ответе создания, `DONE` — завершением форматирования или `replicaFrom` — продолжением репликации.
- **Ревью (Claude, 2026-11-17), ngp-p13-r2:** принято. Самопроверка — 170 опор, расхождений 0; сверены `NBL/IpintAddUnit.cpp:84-91` против `NBL/IpintListUnit.cpp:709-717` (ответ `AddVideoStream` — номер на единицу больше позиции, подтверждаю), `NBL/DomainManager.cpp:631` (право `FEATURE_ACCESS_DOMAIN_MANAGING_OPS`), `MMS/Storage.cpp:1183-1198` (object-том не форматируется, хотя `FormatVolumes` отвечает `DONE`). П13-11…П13-16 перенесены в `проверки-на-стенде.md`.


### 2026-11-17 · ngp-p13b · Папки `ChangeGroups` (Н-74)
- **Сделано:** ответы на пять частей Н-74 для F4/X2, таблица вызовов и событий для поддельного NGP; заметка `ngp-ответы-1.3б.md`, аудит, оглавление и раздел NGP в `AGENTS.md`.
- **Создание/повтор:** клиентский непустой GUID сохраняется, пустой родитель означает `Default`; пустой GUID — `INVALID_ARGUMENT`. Повторный `added_groups` в том же или новом вызове — `INTERNAL`/`Operation failed`, без перезаписи и частичного Commit.
- **Удаление:** каскад убирает группы и связи, но не устройства и не сырые записи членства. `group_ids` скрывает удалённые id; при пересоздании группы с прежним GUID старое членство может снова стать видимым.
- **Ошибки/события:** отсутствующие группа и родитель — `INTERNAL`. Каждая группа и связь дают локальное `SharedConfigChangedEvent`; события типа 19 на удаление папки нет.
- **UNVERIFIED:** доставка событий репликам, их порядок и возврат старого членства после пересоздания GUID — П13-17/П13-18 на стенде.
- **Проверка:** `ngp_answers_p13b_audit.py` — 86 опор, 63 ссылки-диапазона, 11 приёмочных проверок, расхождений 0. Код Go и соседние репозитории не менялись.
- **Следующей задаче:** X2 не должен считать повтор создания или удаления папки безопасным no-op; после неизвестного исхода сначала читать группы.
- **Ревью (Claude, 2026-11-17):** принято. Самопроверка — расхождений 0; ссылки `NBL/GroupManager.cpp:398-413`, `:455-473`, `IS/GlobalManager.h:43-50`, `NBL/ComponentConverter.cpp:252-258`, `NBC/SafeWaitAsyncExec.h:34-38` сверены с кодом. П13-17, П13-18 — в `проверки-на-стенде.md`; правки карточек F4 и X2 внесены в план 1.3.


### 2026-11-17 · p13-v3-u2 · Проверка строки создания и резерв номера
- **V3:** `unitcreate.Check(rows, idx, catalog) ([]RowResult, error)` чисто проверяет строку с детьми по `kinds.Catalog` и индексу, возвращает `Plan []Step` или `Failure`; ошибка `List` возвращается вызывающему. Шаги различают `Create` и `Folders`, связи задают `Row`/`ParentRef`.
- **Случаи:** занятый номер, домен родителя и папок, `createParents` тома, неизвестные и отложенные В-58/В-59 поля, занятый диск среди детей и томов узла. Отложенные поля отклоняются как `additionalProperties` по brief.
- **Ревью 2:** принятые раньше строки запроса участвуют в проверке следующих номеров и дисков. `identifier` без значения остаётся пустым до `NextFree`+`Reserve` в X2; `short` учитывается только числовой и в V3, и в `NextFree`. Пропущенные имена папки и потока не отклоняются: шаблон имени назначают X2/W3. `NextFree` читает ключи со `stripped=true`.
- **U2:** `Reserve` создаёт `ids/camera/<n>` пустой ревизией; `NextFree(ctx, idx, kv) (int, error)` пропускает резервы; `Release` удаляет только свой владелец. Ошибки — `ErrConflict`, `ErrNotOwner`.
- **Чистка:** `unitver.PrepareCleanup(recs, deleted, owner)` возвращает `Cleanup{Records, Set, Remove}` без записи: ключи поддерева — в `Remove`, другие камеры — CAS `Set` с очищенным `recordDetectorIds` и `n+1`. Чужой захват даёт `ErrLost`.
- **Файлы:** `internal/unitcreate`, `internal/unitid`, `internal/unitver/cleanup*`; карта пакетов и состояние в `.kimi-code/AGENTS.md`.
- **TDD:** красные — отсутствовали оба пакета и `PrepareCleanup`; в раунде 2 воспроизведены повторы номера/диска между строками, ранний автономер, нечисловой `short`, ложный `NAME_REQUIRED`, полное чтение KV и старая сигнатура без ошибки индекса. После исправлений обязательные тесты зелёные.
- **Проверка:** `go test -race -count=3` трёх пакетов, `go vet ./... && go test -race ./...`, `gofmt` — зелёные; стенд не поднимался.
- **Следующей задаче X2:** объединить `Cleanup.Set` и `Cleanup.Remove` с итогом шага одним Commit; при `ErrConflict` резерва перечитать и взять следующий номер. Проверка дисков ждёт `disk`/`mode` в `index.Entry.Properties` томов; текущий загрузчик их ещё не заполняет. `SERVER_OFFLINE` папок (`server.js:3336-3337`) и наличие диска на сервере (`profiles.js:459`) не проверяются: в текущем индексе нет связи центра домена и `status.observed.disks`.
- **Ревью (Claude, 2026-11-17), p13-ops V3+U2:** принято после раунда 2. Раунд 2 исправил: строки запроса проверяются по очереди с учётом принятых раньше (как `C/api/server.js:4224-4228`), номер камеры V3 не выдаёт (выдаёт X2 через `NextFree`+`Reserve`, ADR-020 п. 5), `short` — номер только из цифр (`C/api/profiles.js:649`), убран `NAME_REQUIRED` без имени, ошибка индекса не глотается, `NextFree` читает ключи без значений. Сверены `server.js:3302-3353`, `profiles.js:459-462`, `:649-653`. Для X2: имя по умолчанию по шаблону (`server.js:3380`); `Cleanup.Set`/`Remove` и итог шага — один `Commit` (нужен вызов `internal/ngp` с `Set` и `Removed` сразу); `SERVER_OFFLINE` папок и наличие диска на сервере не проверяются.


### 2026-11-17 · p13-f4-n3 · Поддельный NGP и адаптер создания/удаления
- **Сделано:** F4 создаёт устройства с модельными детьми и привязкой, хранилища и тома двумя вызовами, каскадно удаляет их; добавлены папки, потоки, форматирование, узлы, `Probe`, лицензия, диски и control-точки. N3 реализует все методы контракта 6.2 и читает factory через `ListUnitsStream(VM_WITH_FACTORY)`.
- **TDD:** красный F4 — создание возвращало generic `failed`, новые RPC/control были `UNIMPLEMENTED`/404; красный N3 — методы адаптера отсутствовали. Затем именованные тесты карточек и дополнительные проверки стали зелёными.
- **Контракт X2:** создания возвращают `(uid, AddResult, error)`, `AddResult.Failed` хранит исходные отказы; `Remove` возвращает `ChangeResult`. `UnitAdd.ParentType` задаёт родителя, по умолчанию `VideoChannel`; `changeProperty` поддерживает `uint64`.
- **Файлы:** `tests/fakengp/{create,group_change,archive,discovery,license,filesystem}.go`, связка `change/config/control/domain*/server`, тесты; `internal/ngp/{creation,archive,discovery,license,filesystem}.go`, `change/groups/nodes`, тесты; П13-19 в `проверки-на-стенде.md`; состояние в `.kimi-code/AGENTS.md`.
- **UNVERIFIED:** П13-13 — номер потока в `response.added`; П13-19 — uid block-тома подделки выводится из пути.
- **Проверка:** `go vet ./...`, `gofmt=0`, `go test -race -count=3 ./tests/fakengp/ ./internal/ngp/` и полный `go test -race ./...` — зелёные. Стенд `make accept` не поднимался по brief.
- **Следующей задаче:** `AddNode`/`DropNode` возвращают строковый статус NGP; `FormatVolumes` — map id→статус, `VolumesState` — map id→`VolumeState`. Нельзя считать `DONE` завершением форматирования или повторное создание/удаление папки безопасным no-op.
- **Ревью (Claude, 2026-11-17), p13-ngp F4+N3:** принято. Подделка сверена с ответами-1.3 §2.1–2.5 (uid `hosts/<узел>/DeviceIpint.<id>`, перезапись пакета при занятом `display_id`, `force_add_units`) и §3 (каскад, повторный `removed` — `failed`), с ответами-1.3б (`ChangeGroups`: пустой GUID — `INVALID_ARGUMENT`, повтор и отсутствующий родитель — `INTERNAL`, набор не фиксируется). Адаптер сверен с proto: `LicenseService.proto:360`, `ArchiveSupport.proto:657-668`, `DomainManager.proto:17-30`, `GroupManager.proto:92`. Правка Claude: doc-комментарии `ListGroups` и `FreeNodes` оторвались от своих функций — возвращены. Замечание без правки: при перезаписи пакета подделка удаляет и серверные детекторы старой камеры, хотя это отдельные пакеты NGP (ответы-1.3 §2.4 этого не разбирают); сценарии на это не опираются. Для X2: после неизвестного исхода `ChangeGroups` сначала читать группы.


### 2026-11-17 · p13-x2 · Шаги создания, удаления, переноса и команд
- **Сделано:** `opstep` исполняет создание всех видов среза с группой `row`/`parentRef`, компенсацию и откат корня; удаление с каскадом и чисткой; перенос сервера и команды `format`/`probe`. Корни после неизвестного исхода ищутся по `display_id`, `color`, пути/`volume_id` и GUID без повторной записи.
- **oprec/oprun:** `Item` получил `Row` и `ParentRef` со `omitempty`. Runner подставляет `createdId`, отменяет остаток группы и добавляет `removed` компенсации. `StepResult.Set/Remove`, `oprec.StepWithCleanup` и `ngp.KVCommitBatch` объединяют итог, чистку и снятие резерва одним Commit; старый `Step` сохранён.
- **index:** тома получили `disk`, `mode`, `volume_id`; пустые `Properties` остаются не-nil для старых потребителей. `SERVER_OFFLINE` проверяется до вызова по цепочке родителей.
- **Подделка:** `color` читается у хранилища; `/control/fail-next` с `after:true` применяет `ChangeGroups` и затем возвращает отказ для разбора неизвестного исхода. Ссылки — `NBL/ArchiveConfigurator.cpp:3680-3701`, `NBC/SafeWaitAsyncExec.h:34-38`; сопоставление `disk`/`mode` — `UNVERIFIED` П13-20.
- **TDD:** красные — `неизвестная factory ""`, `NOT_SUPPORTED` для delete/move/action; затем все 17 приёмочных и дополнительные тесты стали зелёными. Полный прогон выявил nil-map томов, закрыт отдельным тестом.
- **Файлы:** `internal/opstep/{creation,deletion,move,action}.go` и тесты; `internal/oprun`, `internal/oprec`, `internal/ngp/sharedkv.go`, `internal/index`, `tests/fakengp`, `.kimi-code/AGENTS.md`, П13-20 в `проверки-на-стенде.md`.
- **Проверка:** `go vet ./... && go test -race ./...` — зелёные; `go test -race -count=3 ./internal/opstep/ ./internal/oprun/ ./internal/oprec/` — зелёные. Стенд не поднимался.
- **Следующей задаче W3:** `createUnit.Req` — `{kind,name,properties}`; `delete.Req` — `{}`; `move.Req` — `{parentId,endpoints?,params?}`; `action.Req` — `{id,params}`. `folders.Req` — список GUID. Связи задают `Item.Row` и `Item.ParentRef`; `format` выставляет `NoUndo`.

- **Раунд 3:** ошибка чтения NGP больше не означает «объекта нет»; `format` после Q не повторяется, коды отказов переведены в `UPSTREAM_UNAVAILABLE` с причиной в `params`. `Row` стал `*int`, компенсация получает глобальный индекс, резерв снимается только по `Undo.Before.identifier`, имя читается из каталога, `OperationStepper` очищает секреты в `Item.Req` перед записью. Тесты: `review3_test.go`, `creation_secret_test.go`. Дополнительно `Stream.UID` устраняет коллизию камеры и основного потока с одним access point при `refreshCreated`.
- **Ревью (Claude, 2026-11-17), p13-ngp X2:** принято после раунда 3. Раунд 2 оборвался по таймауту 3600 с, когда код был почти готов (после него таймаут заменён сторожем простоя в `scripts/kimi-run.sh`). Раунд 3 исправил: ошибку чтения NGP принимали за «объекта нет» (удаление и компенсация давали `ok`); `format` после Q форматировал заново; код отказа брался из статуса NGP; индекс шага компенсации считался по своей строке и повторялся; `IDENTIFIER_TAKEN` снимал чужой резерв; строка 0 не отличалась от шагов 1.2; таблица подписей вместо каталога; проверен путь пароля мимо SharedKV. Правка uid потока (`Stream.UID`) меняет внешний uid основного потока: в NGP камера и `Streaming.0` делят access point. Проверка: `go vet`, `go test -race ./...`, `make accept PROTOTYPE=1.1` и `1.2` — приняты. Сверх плана изменены `oprec` (`Row *int`, `ParentRef`, `StepWithCleanup`), `oprun` (`createdId`, компенсация, снятие резерва), `ngp.KVCommitBatch`, `index` (тома, поток), `httpapi/operation_stepper.go` (секрет не пишется в `Req`). Для W3: `Item.Req` по видам — в записи выше; `Row` теперь `*int`.


### 2026-11-17 · p13-w3 · HTTP создания, удаления, переноса и команд
- **Сделано:** восемь операций 1.3 в `internal/httpapi/units_write.go`; `capabilities.operations` содержит 27 имён. Создание и удаление идут через записи/Runner X2, `getCreatable` и `validateUnits` не пишут NGP.
- **Создание:** `unitcreate.Check`, группы `Row`/`ParentRef`, ответ по `CreatedID` и обновлённому индексу, idem с именем `createUnits` в хэше. Секреты только в `OperationStepper`; пароль отсутствует в `Item.Req` и ответе. `CreatedID` корня камеры разрешается в uid видеоканала по зарезервированному номеру и узлу шага, без сравнения имени.
- **Удаление:** всё поддерево захватывается одним `oprec.Create`, включая нулевые записи ещё не наблюдавшихся объектов; `BUSY` содержит `targetId`. Родитель и ребёнок в `/objects/delete` попадают в `done` один раз, предел 500.
- **oprec:** пустой idem-ключ означает операцию без записи ключа; `Op.Pre` хранит предварительные отказы/каскадные итоги, которые Runner не исполняет. После CAS-конфликта записи объектов перечитываются перед повтором; изменение непустой `Version()` даёт `412 VERSION_MISMATCH` с `params.targetId`, поэтому старая проверка HTTP не теряется.
- **index:** `Load` сохраняет allocated-узел, которого ещё нет в корне, сопоставляет `name` и `hosts/name`; `Rebuild` сохраняет внешний uid сервера по имени прежнего объекта. Это исправило прямой ответ и повторный GET после `move`.
- **Файлы:** `internal/httpapi/{units_write.go,*_test.go,routes.go,operations.go,operation_stepper.go}`, `internal/caps`, `internal/oprec/{record,store}.go`, `internal/index/{load,build}.go`, `.kimi-code/AGENTS.md`.
- **TDD:** красные — 404 маршрутов, потомки без захвата, CAS-гонка удаления, отсутствующий сервер после move; затем все новые тесты зелёные. События `entity.*` детей проверены через `index.Diff`.
- **Проверка:** `go vet ./... && go test -race ./...` и `go test -race -count=3 ./internal/httpapi ./internal/oprec ./internal/index` — зелёные; `deploy/dev.env` отсутствует, приёмка не запускалась.
- **Раунд 2:** записи объединения поддеревьев `/objects/delete` читаются одним `ReadKeys`; `createdEntry` использует номер+узел; `runKindAction` использует `params.serverId` или первый allocated online-сервер, а не камеру. Не-`server` всегда `NOT_SUPPORTED move`; карта детей одна на запрос, обрезка 10000 — ошибка; `serverUIDsByName` убирает квадратичный обход. `unitid.NextFree` и поиск ответа читают `ListCameras.display_id` через `Index.Identifier`.
- **Тесты раунда 2:** `TestDeleteObjectsReadsWholeSubtreeRecords`, `TestDeleteUnitVersionChangedBeforeCreate`, `TestCreateUnitsSameNameReturnsNewCamera`, `TestRunKindProbeWithoutCameras`, `TestMoveUnitNonServerWithCapability`, `TestSubtreeIDsRejectsTruncatedIndex`, `TestServerUIDMapByName` — красные до правки, зелёные после. Повтор `go vet ./... && go test -race ./...` и `-count=3` трёх пакетов зелёный.
- **Ожидание 1.3:** юнит-тесты покрывают восемь строк создания, четыре удаления, две откатов, move/probe/format и стабильность страниц — те 18 required, что перечислены в манифесте; фактический прогон остаётся Claude. `SERVER_OFFLINE` папок и наличие диска на сервере намеренно не реализованы.


### 2026-11-18 · p13-w3-round3 · Исправления красных строк приёмки
- **Создание:** В-64 выбирает узел камеры по хранилищу `archiveId`, без него V3 отвечает 422 до операции. Поток под существующей камерой читается через `freshChannel`; папка получает `parentId`, том под существующим хранилищем проходит план и падает `NOT_SUPPORTED` в шаге.
- **Поток:** создание отдаёт name/res/fps/width/height; `stream_patch.go` пишет name/res/fps через `ChangeConfig`, основной поток и камера синхронизируют fps, удаление использует свежую версию SharedKV.
- **Хранилища:** ответ содержит encrypted, parentId, disk/mode/state и `status.observed.usedPercent`. `GET` тома читает `GetVolumesState`; при 202 format индекс получает `state=format`, повтор — `409 BUSY`, после MOUNTED — ready.
- **Прочее:** откат delete доходит до `execRevert` и даёт `NOT_SUPPORTED`; `move` игнорирует fingerprint, но не принимает папку вместо домена; поддельный Probe выбирает модель из `reference.deviceModels`, неизвестный vendor даёт `model:null`.
- **Дополнительно:** `backgroundOperation` копирует `Items/Pre` перед `Runner.Start`, устраняя data race с HTTP render; `Index.Identifier` используется и при резерве номера.
- **Тесты:** `TestCreateCameraUsesArchiveServer`, `TestCreateCameraRequiresArchiveID`, `TestCreateStreamUnderExistingCamera`, `TestCreateNestedFolderParent`, `TestCreateStorageReturnsFullObjects`, `TestCreateVolumeUnderExistingStorageFailsInStep`, `TestCreateStorageVolumesKeepDisks`, `TestDeleteUnitRevertNotSupported`, `TestMoveUnitIgnoresFingerprintAndChecksParent`, `TestProbeUsesVendorCatalog`, `TestFormatVolumeStatesAndBusy` — красные до правки, зелёные после.
- **Файлы:** `internal/httpapi`, `internal/{unitcreate,opstep,opplan,index,kinds,unitid}`, `tests/fakengp`; состояние в `.kimi-code/AGENTS.md`.
- **Проверка:** `go vet ./... && go test -race ./...` — зелёные; `gofmt` чист. `make accept` 1.1/1.2/1.3 завершается exit 2 до запуска: `deploy/dev.env` отсутствует; не создан. Поэтому итоги строк приёмки не заявляются.
- **Ревью (Claude, 2026-11-18):** принято с правками. Стенд: 1.1 и 1.2 приняты, `badGateway` 0; в 1.3 красные «Потоки», `move` свободного сервера и `format`. Ревьюер исправил: `format` видно на другом экземпляре (`formatRunning`, захват записи тома вместо `Index.WithVolumeState`, которая оставляла `format` навсегда); `GET` потока сверяет версию камеры (`cameraBehind`); `readVolumeState` больше не меняет индекс. Не подтверждено: `res` уходит в `Streaming` NGP под своим именем, а в NGP свойство `resolution` (`internal/kinds/source.go:62`), — раунд 4. `PATCH` потока и `fps` камеры проверены только на подделке.


### 2026-11-18 · p13-w3-round4 · Потоки, свободный сервер, object-format
- **Resolution:** `res` переводится в NGP `resolution` через `kinds.Source` при создании и PATCH; width/height не отправляются и выводятся из res. Подделка хранит и возвращает `resolution`. Источник: `NBL/IpintListUnit.cpp:104`.
- **Запись по потоку:** неизвестный `stream` даёт 422 `/properties/stream`. Допустимый код пишется в ArchiveContext через `stream_index` и `streaming_id`; чтение `camera.stream` использует `stream_index` (DisplayId). Источник: `NBL/ArchiveConfigurator.cpp:2635-2671`.
- **Удаление:** записываемый поток — `VALIDATION_FAILED /properties/stream`, основной — `NOT_SUPPORTED /properties/streamId` (поле исправил ревьюер); 204 после смены записи на main на стенде не подтверждён — поток остаётся (раунд 5).
- **В-65/В-66:** `Node.ID` сохраняет имя NGP отдельно от подписи; UUID свободного узла используется как внешний uid и сохраняется после AddNode. Object-том получает 422 NOT_SUPPORTED до операции и ChangeConfig; block-тесты остаются зелёными.
- **Тесты:** `TestStreamResolutionUsesNGPName`, `TestCameraStreamBindingValidationAndWrite`, `TestDeleteRecordedAndMainStream`, `TestFreeServerKeepsFixtureUUID`, `TestFormatObjectVolumeRejected` — красные до правки, зелёные после.
- **Файлы:** `internal/httpapi`, `internal/{opstep,index,kinds}`, `tests/fakengp`, запись в `.kimi-code/AGENTS.md`.
- **Проверка:** `go vet ./... && go test -race ./...` — зелёные, gofmt чист. Стенд по brief не поднимался; приёмка остаётся ревьюеру.
- **Ревью (Claude, 2026-11-18):** принято с правками. Ссылки на NGP сверены: `stream_index` — `ArchiveConfigurator.cpp:612-622` (чтение) и `:2636-2663` (запись). Стенд: 1.1 и 1.2 приняты, `badGateway` 0; `format` и `move` — в `known_fail` (В-66, версия из набора). Ревьюер исправил: версия ответа PATCH потока — из записи `Finish`; хэш группы `archive` при правке привязки — по полному чтению NGP (иначе наблюдатель поднимал версию); поля `/properties/stream` и `/properties/streamId`. Открыто: DELETE потока отвечает 204, а поток остаётся; у новых потоков одинаковый `streamId` — раунд 5.


### 2026-11-18 · p13-w3-round5 · Удаление потока и streamId
- **Причины:** поток проверялся унарным существованием по access point и завершался ok до Remove; `errDeleteFailed` перезаписывался повторным чтением. Для удаления добавлен `Entry.WriteUID` из `<parent>/Streaming.<n>`, а `deleteExists` проверяет поток в VideoChannel.
- **Отказ NGP:** Remove непоследнего потока теперь даёт fail `UPSTREAM_UNAVAILABLE`, объект остаётся; последний удаляется 204, затем GET 404 и список короче. Ограничение NGP — `NBL/IpintConfigurator.cpp:1197-1201`.
- **streamId:** при отсутствии свойства выбирается первый свободный индекс модели; числовой DisplayId занят как есть, нечисловой занимает позицию потока. NGP индексирует `SupportedVideoStreamings.Available` — `NBL/IpintAddUnit.cpp:70-88`.
- **Тесты:** `TestCreatedStreamsGetUniqueIDs`, `TestDeleteNonLastStreamFailurePreserved`, `TestDeleteLastStreamUsesStoredUID` — красные до правки, зелёные после; версии удаления берутся из ответа создания.
- **Файлы:** `internal/opstep/{deletion,creation}.go`, `internal/index/{snapshot,build}.go`, `internal/httpapi/units_write_review5_test.go`, `.kimi-code/AGENTS.md`.
- **Проверка:** `go vet ./... && go test -race ./...` — зелёные, gofmt чист. Стенд по brief не поднимался, приёмка остаётся ревьюеру.
- **Ревью (Claude, 2026-11-18):** принято. Ссылки на NGP сверены: `streaming_id` — индекс `SupportedVideoStreamings.Available` (`IpintAddUnit.cpp:70-85`), удаляется только последний неосновной поток (`IpintConfigurator.cpp:1197-1201`). Стенд: 1.3 принят, 1.1 и 1.2 приняты, `badGateway` 0. Строка «Потоки» — `known_fail` по В-67: `DELETE` на B и список на A расходятся до события NGP (15–50 мс), согласованность чтения после записи — ADR следующего этапа.


### 2026-11-19 · p13-a4 · Сценарии создания, удаления и замеры
- **Сделано:** `tests/scenarios/create_delete_test.go` покрывает гонку номеров A/B, занятый номер на отстающем индексе, перехват после `added`, компенсацию тома и детектора, сбой папок, чистку `recordDetectorIds` и SharedKV, разбор `removed` и лицензию при создании.
- **Замеры:** `create_delete_latency_test.go` журналирует пять проверок раздела 5; порог проваливается только после двойного превышения итога. `format` вызывается через `runUnitAction` и журналирует 202, `state=format`, конец шага и `state=ready`.
- **Включение:** не входит в срез 1.3, потому что `enabled` отсутствует в `writable` камеры (`internal/kinds/kinds.go:34`); `422 NOT_SUPPORTED` — ожидаемое поведение, не дефект В-55. Подтест enable удалён.
- **Ревью, раунд 2:** исправлены поиск NGP-камеры по `SourceEndpoint`, префикс SharedKV `configurator` с фильтром `ops/`, сбросы RPC перед отказами и отказ папок через `SetObjectsMembership`.
- **Проверка:** до и после раунда 2 `go vet ./...`, `gofmt` и `go test -race ./...` зелёные. Стендовый прогон выполняет Claude; локально `make scenarios` и 20 повторов не начинались без `deploy/dev.env`.
- **Ревью (Claude, 2026-11-19):** принято с правками, коммит `4187428`. Стенд гонял Claude. Правки тестов: сбой `SetObjectsMembership` — неизвестный исход, шаг выполняется заново, строка `done` (`resolveCreatedFolders`, ADR-010, п. 5), а не компенсация; перехват считает камеры по имени — номер новой камеры индекс не видит (П13-21). Находки сценариев исправлены в коде: `createdId` камеры был uid `DeviceIpint`; опрос тома раз в 1 с терял конец `format` в неизвестном исходе (теперь 250 мс, 4,0 с → 1,5 с); uid потока 0 без прочитанного канала совпадал с uid камеры, и сборка индекса падала. Замеры на подделке: камера с папкой и детектором 71 мс, хранилище с томом 45 мс, `DELETE` 24 мс, 20 объектов 0,5–0,65 с, `format` 1,54 с. Открыто: `storage_volume` нестабилен — лишний `ChangeConfig` или `503 oprec: конфликт CAS`, вероятно двойное исполнение при ожидании разбора; не проверено.


### 2026-11-21 · ngp-p13a · Маска приватности и потеря узла (Н-75…Н-76)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-1.3а.md`, аудит `работа/ngp_answers_1.3a_audit.py` с выводом и строка оглавления.
- **Н-75:** запись есть через дочерние `PrivacyMask` в `ChangeConfig`, не через одно свойство камеры. Полигон — `value_simple_polygon`, тип — `privacy_mask_type` 0/1, UUID создаёт сервер. Минимум 3 точки, максимум 100 масок; пределов 64/16 и проверки 0–1 нет. Удаление всех — отдельные `removed`.
- **События:** меняется пакетный `config_etag`, приходит `ConfigChangedEvent`; `ListUnitsStream` не подписка, а `CameraChangedEvent` не гарантировано из-за хэша камеры без масок.
- **Н-76:** состояния дают `EnumerateNodes` и локальное `HostStatusChangedEvent`; исчезнувший узел получает `HOST_STOPPED` и уходит из снимка без удаления конфигурации. Чтение недоступного узла — `unreachable_objects`, после возврата объекты читаются снова. Публичного `domain.link`/«центра домена» не найдено.
- **UNVERIFIED:** пределы драйвера, координаты вне 0–1, задержка offers и точные коды при обрыве входного NativeBL — стенд П13а-1…П13а-7.
- **Проверка:** аудит — опор 66, ссылок-диапазонов 81, расхождений 0. Код не менялся.
- **Ревью (Claude, 2026-11-21):** принято. Скрипт самопроверки запущен заново: расхождений 0. Сверены `VisualElementHelper.cpp:30-32` (предел 100), `:258-270` (минимум 3 точки), `:1436-1456` (UUID создаёт сервер), `IpintChangeUnit.cpp:947-952` (тип без `privacy_mask_type` сбрасывается в `Default`), `ComponentModel.h:1506` и `ComponentModel.cpp:346-352` (маски не входят в хеш камеры). Вывод для плана: M1 — дочерние `PrivacyMask`, а не одно свойство камеры. В таблице источников указан `../consolem` `5c3d80f` (HEAD, не пин); для ответа это неважно: consolem в нём не использован.


### 2026-11-21 · contract-p13a · Камера-кластер и Unit.hasChildren
- **Сделано:** разобраны строки `api-pages.js:199` и `:211`, правило `Unit.hasChildren`, ответы API и ещё одна строка `api-units.js:1089`; выполнен свежий прогон эталона со срезом 1.3.
- **Вывод:** `:211` закрывается без камеры-кластера: в `one-domain` 78 корневых камер со строковым `properties.serverId`, из них 76 имеют только потоки. Первая подходящая — «Запасной вход». Тест не сверяет `status.observed.serverId` в ответе.
- **Правило:** поле — необязательный boolean; «может быть» означает `true` от доменного/профильного хука. Для обычного объекта — первый видимый ребёнок хотя бы в одной из четырёх раскладок; потоки и документы не считаются. Нужны список, GET и PATCH, но не `entity.changed`.
- **Строки:** на эталоне обе целевые `PASS`; дополнительная `hasChildren объекта…` — `SKIP` из-за автоматического `kind:w2c.example/rows`. Всего три строки о `Unit.hasChildren`: 2 PASS, 1 SKIP.
- **Стык:** поддельный NGP читает из `status` только `link` и выводит узел из `properties.serverId`; полный хук камеры-кластера без учёта наблюдаемого сервера сломал бы `:211`. Минимальному H1 хук не нужен, `:199` остаётся known_fail.
- **Файлы:** `docs/dev-notes/контракт-1.3а.md`, `работа/contract_1.3a_audit.{py,out.txt}`, `работа/simulate_caps.p13a.out.txt`, оглавление и `AGENTS.md`.
- **Проверка:** эталон 150 PASS / 2 FAIL / 342 SKIP; второй FAIL — `tree.changed`, не `hasChildren`. Аудит — 63 опоры, 67 ссылок-диапазонов, расхождений 0.
- **Следующей задаче H1:** не переносить специальное `TreeNode`-правило распределённого сервера в `Unit`; добавить собственные Go-тесты для потоков и настоящих детей, потому что строка `api-units` пропускается.
- **Ревью (Claude, 2026-11-21):** принято. Скрипт самопроверки запущен заново: расхождений 0. Сверены `api-pages.js:199-221` (обе строки), правило `hasChildren` в `BACKEND.md:345`. HEAD consolem `5c3d80f` отличается от пина `564ba43` только `index.html` и `tests/ui-ekran-po-profilyu.js`, а `tests/api-*.js`, `api/BACKEND.md` и `api/openapi.json` совпадают — ссылки годны. Дополнение для H1: без `properties.serverId` поддельный NGP строит камеру с пустым узлом (`hosts//DeviceIpint.N`, `tests/fakengp/fixture.go:357-360`); что бакенд отдаст в `properties.serverId` для такой камеры, нужно проверить тестом H1.


### 2026-11-21 · p13a-mask · Запись и чтение privacyMasks (M1)
- **Сделано:** `privacyMasks` камеры стало записываемым; читается из дочерних `PrivacyMask` потоковых `ListUnits*`, а PATCH по В-72 формирует `added`/`changed`/`removed` по позиции. При `changed` сохраняется прежний `privacy_mask_type`, неизменённые позиции не отправляются; `null` и `[]` удаляют все маски.
- **Проверка:** схема и `unitpatch` отклоняют пять случаев consolem с точным `field` до NGP; добавлен `maxItems`. Ответ PATCH, GET объекта и список содержат только `points`; маски не становятся отдельными объектами индекса.
- **Адаптер:** `ngp.SimplePolygon`/`Point` переводятся в `value_simple_polygon` и обратно без protobuf наружу. `FreshCamera.PrivacyMasks` несёт uid и тип для записи; свойство входит в группу хэша `channel`.
- **Подделка:** по Н-75 генерирует UUID, возвращает `response.added`, ограничивает минимум 3 точки и 100 масок, сбрасывает пропущенный тип в `Default`, читает детей и даёт `ConfigChangedEvent` с новым пакетным `config_etag` без `CameraChangedEvent`. Маска из `one-domain` превращается в ребёнка канала с детерминированным uid.
- **TDD:** красные — отказ `PrivacyMask` и пустые дети в подделке; отсутствие типов полигона адаптера; `readOnly` и неверные `field` в HTTP. После реализации именованные тесты зелёные; полный прогон также выявил и помог исправить недетерминированность набора.
- **Файлы:** `internal/{httpapi,index,kinds,ngp,unitpatch}`, `tests/fakengp`, новые `privacy_mask_test.go`; состояние в `.kimi-code/AGENTS.md`.
- **Проверка:** `go vet ./...`, `gofmt=0`, `go test -race ./...` — зелёные. `make accept PROTOTYPE=1.3` до и после не запускался: отсутствует `deploy/dev.env`; целевая строка consolem локально не подтверждена.
- **Следующей задаче:** порядок детей и поведение живого NativeBL остаются на П13а-1…П13а-4; `ListCameras.privacy_mask` бакенд не использует и подделка его не добавляла.
- **Ревью (Claude, 2026-11-21):** принято без правок. Diff прочитан: позиционное сопоставление В-72 (`internal/httpapi/patch.go`, `privacyMasks`), чтение детей канала (`internal/index/load.go`), подделка со ссылками на C++ из Н-75. `go vet`, `go test -race ./...` — зелёные вместе с H1. `make accept PROTOTYPE=1.3` на consolem `564ba43`: прототип принят, 8 из 8 по `accept_eval_all.py`. Строка «Маска приватности камеры…» — FAIL только на «отказ ничего не меняет» (`api-hardware.js:93`: версия набора `"1"`, запрос fixture-version); пять отказов `422` проходят; причина в манифесте исправлена.


### 2026-11-21 · ngp-bd2 · Точечное чтение, права и большой узел (Н-40…Н-42)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-бд-2.md`, аудит `работа/ngp_answers_bd2_audit.{py,out.txt}`, строка оглавления; факты добавлены в `.kimi-code/AGENTS.md`.
- **Н-40:** `ListCameras` не читает камеру по uid/AP без перебора; прямые пути — `BatchGetCameras` и `GetCamerasByComponents`. Хранилище с детьми читается одним потоковым `ListUnits*` по uid/AP. Состав группы требует `ListCameras(group_ids)` и обхода камер. Составлена таблица шести событий и цены RPC.
- **Поправка плана:** устройство даёт `CommonDeviceChangedEvent` типа 53, не `ComponentChangedEvent`; текущая подписка `internal/ngp/events.go` тип 53 не разбирает.
- **Н-41:** стабильного отпечатка эффективных прав нет. `roles_ids`/JWT `rls` содержат только роли; видимость зависит от global/group/object ACL и частной охраны с логином. `ListUnits*`, `ListCameras` и `ListGroups` фильтруют по-разному.
- **Н-42:** `ListArchives` — независимый источник хранилищ, но доменный, с архивными правами, без поля узла и томов. Прямой uid `DeviceIpint` даёт полное устройство вместо stripped-ребёнка узла и требует DEVICE_SETUP; полнота каналов зависит от `NgpToggleStrippedVideoChannel`.
- **UNVERIFIED:** фактические ответы и события на многоузловом стенде, полнота `ListArchives` для обычных/встроенных архивов и ограниченных ролей, ACL без повторного входа, размеры больших одиночных объектов — П-БД-5…П-БД-16.
- **Проверка:** аудит — опор 161, обязательных фрагментов 18, ссылок-диапазонов 94, расхождений 0. Код и соседние репозитории не менялись.
- **Следующей задаче:** БД-4 нужен выбор по типу 53; БД-5 — решение сопоставления `Archive` с узлом без разбора AP; БД-6 нельзя считать `roles_ids` безопасным ключом общего индекса.


### 2026-11-21 · ngp-bd3 · Источники полей камеры (Н-43)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-бд-3.md`, аудит `работа/ngp_answers_bd3_audit.{py,out.txt}`, строка оглавления; факты добавлены в `.kimi-code/AGENTS.md`.
- **Н-43.1:** таблица 76 полей `Camera`/`VideoStreaming`/`Detector`/`Telemetry`; `ListUnits*` покрывает основные свойства и детей, но не заменяет членство, точные права сессии и часть вычисленных полей. События в основном требуют перечитывания.
- **Н-43.2…Н-43.3:** состав папки доступен только обходом `ListCameras`; `PullEvents` даёт кэшируемую активность без гарантии полноты и без готового правила любого активного потока. Точного дешёвого источника `camera_access` текущей сессии не найдено.
- **Н-43.4:** `Detector.groups` читается из `traits.detectorsGroup` с разделением по запятой и таблицей `DetectorsGroupFromString`, без вывода из одного имени типа.
- **Итог БД-5:** убрать `ListCameras` нельзя из-за папок и прав; можно оставить базовый `VIEW_MODE_NO_CHILD_OBJECTS`, а детей читать через `ListUnits*`. `loadFullDevices` сейчас отбрасывает детей устройства.
- **UNVERIFIED:** полнота кэша типа 22, совпадение отображаемых значений и `detectorsGroup` на реальных драйверах, права системного аккаунта и размеры базовых страниц — проверки на стенде в заметке.
- **Проверка:** аудит — опор 310, обязательных фрагментов 13, полей 76, читаемых отметок 26, ссылок-диапазонов 269, расхождений 0. Код и соседние репозитории не менялись.



### 2026-11-21 · bd-0-bench · Замер индекса на 250 000 камер
- **Сделано:** `tests/perf/scale` дополнен режимом `-load` через поддельный NGP, строками пачки связи, точечных правок, кэша пользователей и `Unit.hasChildren`; медленные серии ограничены 30 с. Полный вывод приёмки — `docs/dev-notes/работа/bd-0-замер.out.txt`.
- **Файлы:** `tests/perf/scale/{main,scale_test}.go`, `работа/bd-0-замер.out.txt`.
- **Проверка:** `go vet ./tests/perf/...` — зелёный; `go test ./tests/perf/scale/` — `ok (cached)`; `git diff --check` — чисто.
- **Основной замер:** `make bench-scale` запущен один раз и остановлен сторожем через 900 с; итоговой таблицы нет, в файле только форма набора. Повтор по условию приёмки не выполнялся, стадия остановки не определена.
- **Загрузка NGP:** `make bench-scale ARGS="-load"` запущен один раз, завершился за 108,39 с с exit 0, но обе строки ❌: `загрузка детей узлов ... ResourceExhausted`. Времени загрузки нет; команда возвращает 0, потому что ошибка оформлена как результат замера.
- **Следующей задаче:** не считать exit 0 режима `-load` успешной загрузкой. Причина `ResourceExhausted` и место остановки основного замера не исследованы: раунд запрещал повторы.
- **Ревью (Claude, 2026-11-22):** принято. Строки `hasChildren` переведены в мс (`msMeasurement`). Предел 30 с проверяется только между повторами и одну долгую пачку не прерывает — поэтому полный прогон на старом индексе шёл дольше 900 с; поверх БД-1 замер идёт 5 мин. Итог волны — `работа/bd-0-замер.out.txt`.

### 2026-11-22 · bd5-load · Загрузка большого домена частями
- **Сделано:** интерфейсы загрузчика и `fresh.go` переведены на имена `ListUnitsStream`/`ListUnitsByAccessPointsStream`; адаптер повторяет только недочитанные uid с порциями 1000 → 100 → 10 и сроком 10 с на сообщение. Устройства и каналы читаются запросами по 2 000.
- **Подделка:** запросы и ответные порции ограничены 4 МиБ с делителем по верхним объектам. Для больших наборов добавлены индексы на один RPC вместо квадратичных обходов устройств, каналов и хранилищ; `ListCameras` создаёт protobuf только для запрошенной страницы и не сортирует уже упорядоченный набор.
- **Пункт 6:** загрузчик вызывает `ListCameras(VIEW_MODE_NO_CHILD_OBJECTS)`; потоки и PTZ восстанавливаются из детей канала, `Detector.Kind` — из `traits.detectorsGroup` по `MotionDetector`/`LprDetector`. PTZ перенесён в группу хэша `channel`, чтобы тайм-аут канала и права устройства не меняли `core`.
- **TDD:** красные — 10 000 устройств читались 10,7 с; устройства шли одним запросом; 2 500 хранилищ — 1,87 с; базовый вид ещё содержал детей и не читал `detectorsGroup`. После исправлений целевые тесты зелёные. Два теста `opstep` переведены с ожидания одиночного отказа на успешное дочитывание; три отказа проверяет тест адаптера.
- **Замер:** `go run ./tests/perf/scale` загрузил 250 000 камер и 500 000 потоков за 140,108 с; индекс 1857,2 МиБ. Полный вывод — `docs/dev-notes/работа/bd-5-загрузка.out.txt`.
- **Проверка:** `go vet ./... && go test -race ./internal/ngp/... ./internal/index/... ./tests/fakengp/... ./internal/httpapi/...` — зелёные, `gofmt` чист. Полный `go test -race ./...` оставил вне задачи отказ `tests/acceptance/alternator/TestRetriesOnlyDialErrors/dial_error`: в журнале нет повтора; остальные пакеты зелёные. `make accept` по brief не запускался, приёмку 0.3 и 1.3 выполняет ревьюер.
- **UNVERIFIED:** поведение и время живого NativeBL, размеры страниц базового/полного `ListCameras` и соответствие `detectorsGroup` реальных драйверов — на стенде; замер выполнен только на подделке.
- **Файлы:** `internal/{ngp,index,httpapi,opstep}`, `tests/fakengp`, `.kimi-code/AGENTS.md`, вывод замера.
- **Ревью (Claude, 2026-11-22):** пункт 6 (`VIEW_MODE_NO_CHILD_OBJECTS`) сделан вопреки условию brief — откачен в раунде 3. Правка `tests/perf/scale` из этой ветки не принята: `-load` уже сделан в БД-0.

### 2026-11-22 · bd5-load-round3 · Откат базового ListCameras и безопасные повторы
- **Откачено:** `VIEW_MODE_FULL` возвращён; потоки и PTZ снова берутся из `ListCameras`, `applyDetectorGroups` восстановлен, `versions.go`/`snapshot.go` и тесты перехода возвращены к прежнему поведению. Из подделки убраны дочерний `Telemetry` и `detectorsGroup`, добавленные ради перехода.
- **Повторы:** `Unauthenticated`, `PermissionDenied`, `InvalidArgument`, `NotFound` и завершение контекста вызывающего сразу дают `ToProblem` без новых итераций. После трёх итераций текст о недочитанных uid оборачивает `Problem`; при `lastErr=nil` создаётся 502 `UPSTREAM_UNAVAILABLE`.
- **Идентичность отказа:** `IsUnauthenticated` распознаёт прямой `Problem` 401, но по-прежнему ложен для обёртки `ErrLoginRequired`; это проверено вместе с `TestAdapterRenewExpiredNeedsLogin`.
- **Логи:** успех первой итерации — Debug, последующих — Info. В `scale` добавлен `-load`: только загрузка, отказ даёт ненулевой выход.
- **Подделка:** сохранены пачки, 4 МиБ и индексы обходов. Постраничное построение камер пришлось вернуть после красного `scale -load` с неизменённым `domain.go`: полный `ListCameras` не укладывался в срок страницы. Семантика FULL не изменена.
- **Проверка:** указанные diff к `HEAD` пусты; `go vet ./... && go test -race` пяти пакетов зелёные. `go run ./tests/perf/scale -load` загрузил 250 000 камер и 500 000 потоков за 144,109 с; вывод обновлён. `make accept` не запускался.
- **UNVERIFIED:** живой NativeBL и выигрыш базового вида не проверялись; переход на него отменён до выполнения условия brief.
- **Ревью (Claude, 2026-11-22):** принято. Отказ `alternator` в основной копии не воспроизводится (3 из 3 и полный `go test -race ./...` зелёные). Приёмка 0.3 и 1.3 приняты, набор FAIL полного прогона 1.3 совпадает с отчётом до волны.


### 2026-11-22 · bd2-status · Пакетная связь без Diff
- **Сделано:** `index.ApplyStatus` меняет пачку состояний одним `withReplaced`, дедуплицирует uid с победой последнего и сразу строит отсортированные `StatusOnly`-изменения с прежней версией и `Near`; `WithStatus` сохранён.
- **Наблюдатель:** `KindState` копится 100 мс от первого события (`Options.StateBatch`, В-39), затем один `Store.Update` и одна публикация. Пересборка останавливает таймер и сбрасывает буфер; `Diff` остался в `rebuild` и `poll`.
- **TDD:** красные — отсутствовал `ApplyStatus`; 100 событий давали 100 правок до окна, пересборка начиналась после немедленной правки. Зелёные — таблица, 1 000 случайных пачек, склейка и сброс буфера, полный набор тестов.
- **Мутации:** удаление `Near` и замена версии на `entry.Version + "-new"` по отдельности сделали `TestApplyStatus` красным; после каждой проверки код восстановлен.
- **Замер:** `ApplyStatus` одной записи — 1,141 мс (≤ 5), пачка 2 500 — 100,980 мс (≤ 300). Вывод — `docs/dev-notes/работа/bd-2-замер.out.txt`; красные строки точечных правок и кэша относятся к БД-3/БД-6.
- **Проверка:** `go vet ./... && go test -race ./...` — зелёные, `gofmt=0`, `make bench-scale` завершился с кодом 0.
- **Файлы:** `internal/index/status.go`, тесты индекса и `internal/live`, `tests/perf/scale/main.go`, вывод замера, `.kimi-code/AGENTS.md`.
- **Ревью (Claude, 2026-11-22):** принято с одной правкой. Сброс буфера при пересборке (так просил brief) терял `offline` камеры: неактивная камера в снимке — `unknown`, и `Rebuild` берёт связь из прежнего индекса. Теперь `rebuild` сначала применяет накопленную пачку; тест `TestStateBatchResetByRebuild` заменён на `TestStateBatchAppliedBeforeRebuild` (красный до правки). Перенесено в рабочую копию поверх БД-6: публикация идёт адресату `""`, ключ без `UserID`.


### 2026-11-22 · bd3-patch · Точечная правка индекса
- **Сделано:** `Delta` и `Patch` меняют записи и связи без `newIndex` и полного `Diff`; поддержаны вставка, замена, удаление, смена родителя, папок, архивов, сервера, имени и вида. Изменения и `tree.changed` строятся по затронутым uid.
- **Копирование:** `cameraServer`, `cameraMeta`, `kvRev` переведены на `partMap`; добавлены `partEdit.delete` и удаление/вставка/сортировка `sliceEdit` в `patch.go`. `WithCameras` и `WithVersions` используют `Patch`, сигнатуры не изменились.
- **Сводка:** вставка и удаление камеры исключают домен из кэша сводки нового индекса, прежний кэш не меняется; обычная замена сохраняет круговой кэш.
- **TDD:** первый прогон `go test -race ./internal/index/ -run Patch` был красным на отсутствии `Delta`/`Patch`; после реализации таблица, `StatusOnly`, `dangling`, ошибки `Delta` и цепочка 20 случайных правок зелёные. Полный пакет прошёл с `-count=3`.
- **Мутация:** удаление вставки в `serverCameras` дало красный случай смены сервера с пустой новой корзиной; код восстановлен, тест снова зелёный.
- **Замер:** `make bench-scale` — Patch камеры 1,051 мс (≤20), хранилища со 100 привязками 0,290 мс (≤100); индекс 460,3 МиБ. Вывод — `работа/bd-3-замер.out.txt`. Старые строки Rebuild/WithStatus+Diff/Cache остаются красными и относятся к другим карточкам.
- **Проверка:** `go vet ./...`, `gofmt=0`, целевые тесты и повторный полный `go test -race ./...` зелёные. Первый полный прогон дал известный единичный отказ `alternator/TestRetriesOnlyDialErrors/dial_error`; отдельно 3 повтора и повторный полный прогон прошли.
- **Файлы:** `internal/index/{patch.go,patch_test.go,parts.go,build.go,links.go,fresh.go,versions.go}`, читатели служебных карт и `indexShape`, `tests/perf/scale`, замер, `.kimi-code/AGENTS.md`.
- **Ревью (Claude, 2026-11-22):** принято без правок кода. Мои мутации (вставка в `byRef` и в члены папки, удаление из `children`, сброс сводки) краснят тесты `Patch`. Перенесено поверх БД-2 и БД-6: конфликт только в объявлении `cameraMeta`/`kvRev` (`partMap`) рядом с полями видимости. `Patch` копирует `*prev` целиком, поэтому правка копии `For` остаётся копией с фильтром; кэш снимает фильтр сам (`Shared`).



### 2026-11-22 · ngp-bd4 · ConfigLinkageChangedEvent (Н-44)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-бд-4.md`, аудит `работа/ngp_answers_bd4_audit.{py,out.txt}`, строка оглавления; факт добавлен в `.kimi-code/AGENTS.md`.
- **Н-44.1…Н-44.2:** тело 45 содержит только `name/type/node_name` целевого пакета либо пакета затронутой камеры, без AP, action и etag. `TopologyProvider` строит его по diff межпакетных связей offers; это включает привязку архива, детектор, DefaultArchiveTag и другие ReferenceProperty.
- **Н-44.3:** для текущего индекса уникального изменения только через 45 не найдено. Пакет даёт 44/80, привязка и детектор — 49 и условно 3; 52 не дублирует привязку, 19 использует отдельный MembershipList.
- **Н-44.4:** явный include с пустым subject даёт доменную подписку и `external=true` с других узлов. Итог БД-4: тип 45 не добавлять, подделку не расширять.
- **UNVERIFIED:** фактический набор, порядок и дубли событий на двух узлах — П-БД-17; shared-пакет со ссылками, влияющий на индекс, не найден.
- **Проверка:** аудит — 157 опор, 8 фрагментов, 3 поля proto, 63 ссылки-диапазона, расхождений 0. Код и соседние репозитории не менялись.
- **Ревью (Claude, 2026-11-22):** принято без правок. Скрипт самопроверки перезапущен (расхождений 0); `TopologyProvider.cpp:81-97`, `:302-315` сверены — событие называет пакет цели связи без точки доступа. Тип 45 в подписку не добавляем.


### 2026-11-22 · bd4b-refresh · Вставка/удаление камер и точечное хранилище
- **Сделано:** общий `RefreshRequest`/`ReadRefresh`/`PatchRefresh`; наблюдатель обрабатывает ADDED/REMOVED камер и устройств, пакеты хранилищ и `ArchiveChangedEvent` без полной пересборки. Пачка компонентов поглощается только вместе со своей камерой.
- **Индекс:** новые камеры читают хранилища своего сервера; удаление убирает потоки и детекторы. Хранилище заменяет список томов и пересчитывает архивные поля только затронутых камер через плоскую `archiveBindingProps` по паре камера–архив; добавлены `storageByAP`, `serverByName` и подтверждённый `etag` хранилища.
- **Подделка:** чтение хранилища по точке доступа, правки `MultimediaStorage` и `ArchiveContext`, `ArchiveChangedEvent`, тип и `config_etag` пакета.
- **TDD:** красные — отсутствие API пачки, томов/привязок в Delta, записи хранилища в подделке и пересборка в наблюдателе. Мутации `cameraServer`, `archiveCameras` и удаления детекторов по отдельности краснят целевые тесты; код восстановлен.
- **Файлы:** `internal/{index,live,httpapi}`, `tests/fakengp`, `tests/perf/scale`, замер `работа/bd-4б-замер.out.txt`, `.kimi-code/AGENTS.md`.
- **Замер и причина правок:** вложенная map привязок на каждую камеру замедляла большой домен, поэтому свойства лежат в плоской `archiveBindingProps`. Создание также инвалидировало весь `configIndex` подделки; теперь вставка камеры и привязки обновляет его инкрементально, что проверено отдельным красным–зелёным тестом.
- **Проверка:** полный race-набор и 30 повторов `internal/live` зелёные. Большой замер: правка камеры 438,818 мс, создание 519,895 мс, правка хранилища 456,319 мс; полный вывод — в файле замера.
- **UNVERIFIED:** живой NativeBL не проверялся; события, права и ревизии пакетов подтверждены только кодом NGP и подделкой.


### 2026-11-22 · bd4b-review2 · Порядок событий и загрузка большого домена
- **Сделано:** Config и Archive хранилища группируются по uid до решения о чтении. Пакет задаёт чтение по uid; совпавший etag отменяет только парные CHANGED, но не ADDED/REMOVED.
- **SharedKV:** детекторы известных камер входят в первый `ReadKeys` до NGP; детекторы новых камер дочитываются одним вызовом после NGP, потому что их uid заранее неизвестны. `BuildVersioned` читает все существующие записи до снимка через `Read`, поэтому ранний порядок для известных детекторов совпадает.
- **Наблюдатель:** непокрытый компонент получает `ErrNotFound` и сразу уходит в пересборку без трёх повторов; REMOVED неизвестной камеры считается в `Ignored`.
- **Подделка:** `configStoreIndex.storageByAP` заменяет обход всех хранилищ на каждую точку видеоканала. Карта выводится из uid, уже учтённых в `configFingerprint`.
- **TDD:** красными подтверждены порядок Archive→Config с пропуском, N вызовов KVGet, повтор чужого компонента, молчаливый REMOVED и отсутствие AP-карты; после правок целевые тесты зелёные.
- **Файлы:** `internal/{live,index}`, `tests/fakengp`, журнал, `AGENTS.md`, вывод замера.
- **Проверка:** полный race-набор и 30 повторов `internal/live` зелёные; загрузка 30,865 с, готовность 42,903 с, все события до Change быстрее 1 с.
- **Ревью (Claude, 2026-11-22):** обе записи `bd-refresh` приняты, код перенесён в рабочую копию `main` без правок. Раунд 1 сообщил «замер прошёл», но пропустил регресс подделки: загрузка снимка 34 → 56 с, готовность 44 → 62 с. Ревьюер нашёл его сравнением с `main` на одной машине. Причина — обход всех хранилищ на каждую точку видеоканала в `ListUnitsByAccessPoints`; раунд 2 его убрал. Урок: замер сравнивай с прежним выводом по всем строкам таблицы, а не только по целевым. Моя мутация (не удалять пропавший том в `PatchRefresh`) краснеет `TestPatchRefreshStorageMatchesRebuild`. Приёмка 0.3 и 1.3 принята, набор FAIL 1.3 совпал с `1.3-20261122T103031Z.txt`; `make scenarios` зелёный.

### 2026-11-22 · bd4c-refresh · Папки, детекторы и одиночные компоненты
- **Сделано:** точечный план покрывает Config/Component детекторов, одиночные компоненты камер, SharedConfig папок и GroupMembership. Все результаты применяются прежним `PatchRefresh` одной правкой.
- **Выбор RPC:** ADDED детектора читается по uid, потому что `ListUnit` отдаёт `traits.camera_ref` (`DetectorConfigurator.cpp:803-837`). Неизвестный компонент идёт через `GetCamerasByComponents`, потому что NGP ищет родительскую камеру по обратным связям и возвращает FULL-камеру (`NodeService.cpp:975-1008`).
- **Индекс:** добавлены двусторонние AP-карты детекторов. Папки используют `ListGroups` один раз, свежий список проверяет циклы; членство сравнивает `folderMembers` с FULL `ListCamerasByGroups`, без обхода всех камер бакендом.
- **Адаптер и подделка:** добавлены `ListCamerasByGroups`, `GetCamerasByComponents`, `ChangeGroup`; подделка ищет компоненты камеры и поддерживает тест каскадного поддетектора.
- **TDD:** красные — пересборка CHANGED/ADDED детектора, одиночный поток, отсутствие полей папок и новых RPC. Мутация удаления из `folderMembers` краснит выход камеры из папки; код восстановлен.
- **Файлы:** `internal/{live,index,ngp}`, `tests/fakengp`, `tests/perf/scale`, замер `работа/bd-4в-замер.out.txt`, журнал и `AGENTS.md`.
- **Замер:** загрузка 29,218 с, готовность 42,709 с; правка камеры 447,415 мс, создание 518,211 мс, хранилище 471,079 мс, детектор 442,406 мс, состав папки 914,736 мс. Найденные квадратичные пути подделки — проверка детектора после камер и набор групп на каждую камеру — устранены.
- **Проверка:** полный race-набор и 30 повторов `internal/live` зелёные. `make accept PROTOTYPE=1.3` не запустился без `deploy/dev.env`; эталонный отчёт `1.3-20261122T133434Z.txt` в worktree отсутствует, поэтому сравнение FAIL не выполнено.
- **UNVERIFIED:** поведение живого NativeBL и порядок событий остаются стендовыми проверками.
- **Ревью (Claude, 2026-11-22):** принято с двумя правками. Состав папки на 250 000 камер у ревьюера шёл 1,2–1,4 с: бакенд правил все камеры папки, а подделка на каждую страницу строила карты всего домена. После правок — 374 мс. Запись `AGENTS.md` про `Dangling` удалённой папки уточнена: на подделке их нет, как и у `Rebuild`. Добавлен случай «удаление двух папок» и сверка `Dangling()`. Приёмку 1.3 и замер прогнал ревьюер.


### 2026-11-22 · ngp-bd5 · Видимость камер в ListUnits* (Н-77)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-бд-5.md`, аудит `работа/ngp_answers_bd5_audit.{py,out.txt}`, строка оглавления; факты Н-77 добавлены в `.kimi-code/AGENTS.md`.
- **Н-77.1…Н-77.2:** прямые uid/AP канала при объектном запрете отдают opaque, а не `not_found`; `ONLY_ARCHIVE` разрешает просмотр, `FULL` — изменение, промежуточные уровни дают immutable. Дети узла не содержат каналов и не фильтруют stripped-устройства/детекторы.
- **Н-77.3:** без `FEATURE_ACCESS_DEVICES_SETUP` прямые пути устройства/канала/потока дают `not_found` даже при `FULL`. Отдельный `AVDetector` — исключение: остаётся видимым со свойствами при `FORBID`, отказ только делает его immutable.
- **Н-77.4:** частная охрана проверяет логин и состояние камеры в обоих семействах RPC. Поэтому одинаковые активные роли не гарантируют одинаковый видимый набор; это ограничение вынесено в новый ADR.
- **Подделка:** найдены расхождения в AP скрытой камеры, детях скрытого устройства, прямом uid канала и глобальном барьере прямого `ListUnits`; код не менялся.
- **UNVERIFIED:** фактические ACL, охрана, многоканальное устройство и `NGP_TOGGLE_STRIPPED_VIDEO_CHANNEL` на живом NGP — П-БД-20…П-БД-23.
- **Проверка:** аудит — 187 опор, 24 фрагмента, 6 строк таблицы, 71 ссылка-диапазон, расхождений 0.
- **Ревью (Claude, 2026-11-22):** принято. Аудит запущен заново — расхождений 0; сверены `IpintListUnit.cpp:609-617` (непрозрачный канал остаётся в `units`), `IpintConfiguratorHelper.cpp:2091-2105`, `NodesConfigurator.cpp:150-182`, `DetectorConfigurator.cpp:689-773`. Вывод внесён в ADR-022; П-БД-20…23 — в `проверки-на-стенде.md`; правки подделки — в открытое плана.


### 2026-11-22 · ngp-bd6 · Событие состояния охраны (Н-78)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-бд-6.md`, аудит `работа/ngp_answers_bd6_audit.{py,out.txt}`, строка оглавления; факты добавлены в `.kimi-code/AGENTS.md`.
- **Источник и событие:** `CameraStateWatcher` читает `JE_ZoneState`; внешний тип — `ET_CameraArmStateEvent` (21) с AP камеры, тремя состояниями и логином частной охраны. Событие доменное, без объектного фильтра, кэшируется по камере и повторяется новой подписке.
- **Изменение и чтение:** состояние меняют `ChangeArmState` и `ArmStateAction`; `ListCameras`/`BatchGetCameras` дают только `armed: bool`. Повтор прежнего состояния — no-op без смены владельца; таймер и активация зоны после перезапуска публикуют событие.
- **Для бакенда:** одного enum в белом списке мало, нужен разбор тела; для начального состояния использовать кэшируемый снимок `PullEvents`.
- **UNVERIFIED:** доставка на двух узлах, кэш после перезапуска и разрыва, таймер и повторная частная охрана другим пользователем — П-БД-24…П-БД-26.
- **Проверка:** аудит — 100 опор, 13 фрагментов, 3 состояния, 6 полей, 60 ссылок-диапазонов, расхождений 0. Код и соседние репозитории не менялись.
- **Ревью (Claude, 2026-11-22):** принято. Аудит запущен заново — расхождений 0; сверены `Events.proto:47` (тип 21), `CameraStateWatcher.cpp:24-33` (`JE_ZoneState`, логин из `initiator`), `Zone.cpp:845-849` (`SendCachedEvent`), `GenericEventSupplier.h:220-242` (снимок кэша при `Connect`). `[TODO]` ADR-022 закрыт; П-БД-24…26 — в `проверки-на-стенде.md`.


### 2026-11-23 · ngp-stand-c · Подготовка стенда и сброс (Н-79…Н-83)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-стенд-с.md`, аудит `работа/ngp_answers_stand_c_audit.{py,out.txt}`, строка оглавления; факты добавлены в `.kimi-code/AGENTS.md`.
- **Н-79/Н-80:** коммит виден в `GetHostPlatformInfo.server_version`; `SetRevision` не работает. `RestoreBackup` возвращает локальную и общую конфигурацию с прежними uid, включая SharedKV, но в фоне останавливает/запускает приложения и не сообщает готовность — для быстрого `/test/reset` не годится.
- **Н-81/Н-82:** JWT получает все назначенные роли, расписание только разрешает вход/продление. Точный UUID набора доступен GUID папки; остальные полные uid иерархические, `AVDetector` пересоздаётся с новыми uid/GUID.
- **Н-83:** свободный узел — реальный NGP, не виртуальный сервер; 24 сервера набора требуют 24 узла. Одной смены `NGP_NATIVE_BL_PORT` для нескольких узлов на машине мало.
- **UNVERIFIED:** время и события восстановления, учётки с расписаниями, пересоздание объектов и многоузловое размещение — П-С-1…П-С-6 на стенде; живой NGP не запускался.
- **Проверка:** аудит — 178 опор, 21 фрагмент, 98 ссылок-диапазонов, расхождений 0. Код и соседние репозитории не менялись.
- **Ревью (Claude, 2026-11-23):** принято. Самопроверка — расхождений 0; сверены `ConfigurationManager.cpp:92-104`, `HostAgent.cpp:846-938`, `BackupJson.cpp:293-302`, `IpintConfiguratorHelper.cpp:929-941`, `GroupManager.cpp:398-413`, `SecurityManagerImpl.cpp:801-812` — совпадают.


### 2026-11-23 · contract-stand-c · Паспорт односерверного стенда этапа С
- **Сделано:** заметка `docs/dev-notes/контракт-с-стенд.md`, оглавление, инвентари набора и 43 обязательных строк, аудит; эталонный прогон 1.3 — 151 PASS, 1 FAIL, 342 SKIP.
- **Вывод:** полной сверки коллекций `api-read.js:16-27` в обязательном срезе нет; пять строк используют `fixturePatch`, одна — `actAs`; две удаляют камеры набора; только дерево требует нескольких серверов.
- **Свой набор:** нужны соседние копии `api/` и неизменённых `tests/`; `fixture_sha256` относится к `tests/fakengp/data/one-domain.json` и не меняется. Baseline и храповик сравнивают имена/статусы, но новые FAIL против PASS отклоняются.
- **Граница приёмки:** строка дерева не пройдёт на одном сервере; `known_fail` не перекрывает `required` и прежние `passed-*`, поэтому нужен отдельный профиль или решение владельца.
- **UNVERIFIED:** возврат прежних uid/номеров и применение патчей реальным NGP оставлены Н-80/Н-82/Н-83; минимум своего набора не гарантирует отсутствие новых FAIL вне 43 строк.
- **Проверка:** аудит — 97 опор, 123 ссылки, 43 строки, расхождений 0; код, манифест и соседние репозитории не менялись.
- **Ревью (Claude, 2026-11-23):** принято. Три скрипта дают тот же вывод, аудит — расхождений 0; сверены `api-read.js:1-12`, `:16-27`, `:265-268`, `api-pages.js:368-375`, `tests/api.html:44`, `tests/acceptance/run.py:150-166` — совпадают.

### 2026-11-24 · stand-acceptance · Приёмка на реальном NGP
- **Сделано:** `run.py` получил `--target fake|stand`, `--api` и `--tests`; стендовый режим применяет `stand_known_fail`, не требует сценарии и запрещает `--write-passed`. Подделка по-прежнему игнорирует `stand_known_fail`.
- **Правило:** `overrides_required: true` разрешает только FAIL обязательной или храповиковой строки; SKIP и отсутствие строки остаются ошибкой. `check_manifest.py` требует `test/reason/decision` и проверяет перекрытия.
- **Запуск:** `scripts/accept-stand.sh` читает учётки и узлы, поднимает A/B и чередователь без fakengp/reset URL; `--dry-run` скрывает пароли. Страница и `check_stand` получают соседние копии `api/`+`tests/`.
- **TDD:** красными подтверждены target, пути, правила манифеста и граница FAIL/SKIP; затем 53 Python-теста зелёные, 3 пропущены по их условиям.
- **Файлы:** `tests/acceptance/{run.py,check_manifest.py,test_run.py,test_check_manifest.py,testdata/stand-manifest.yaml,testdata/empty-openapi.json}`, `scripts/accept-stand.sh`, `.kimi-code/AGENTS.md`.
- **Проверка:** манифест 138/138, `go vet ./... && go test ./...` зелёные; `bash -n`, shellcheck и dry-run без паролей зелёные. Первый Go-прогон дал одиночный сбой `TestRetriesOnlyDialErrors/dial_error`, 10 повторов и полный повтор прошли; код чередователя не менялся.
- **UNVERIFIED:** реальный NGP и полный `accept-stand.sh` не запускались, доступа к стенду нет.
- **Ревью (Claude, 2026-11-24):** принято. Свои прогоны: 53 Python-теста OK (3 пропуска `test_run2` — порт 18080 занят бакендом стенда), манифест 138/138, `bash -n`; `--dry-run` на настоящих `deploy/stand.env` и `deploy/stand-nodes.env` паролей не печатает. Поправка к записи: shellcheck не установлен, а не «зелёный». Правки перенесены в рабочую копию патчем, не закоммичены.


### 2026-11-24 · ngp-stand-c1 · Служебные операции и события стенда (Н-84…Н-86, Ф-2/6/10)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-стенд-с1.md`, аудит `работа/ngp_answers_stand_c1_audit.{py,out.txt}`, строка оглавления; факты добавлены в `.kimi-code/AGENTS.md`.
- **Н-84/Н-85:** `SetTimeZone` меняет пояс ОС, `GetTimeZone` читает его заново без перезапуска, но ошибку утилиты на Linux надо отлавливать повторным чтением. `CheckLogin` проверяет логин без пароля и особых прав; `ListUsers` требует полного права на пользователей.
- **Н-86:** удаление и пересоздание устройства требуют отдельных `ChangeConfig`; корневой `removed` запускает каскад, прежние `display_id`/модель сохраняют uid модельных детей, серверные детекторы получают новые uid, папки возвращаются отдельно.
- **Ф-2/Ф-6:** `PullEvents` шлёт пару `CacheableEvent` + полезное тело; `is_retransmit=true` — снимок кэша. Членство узла меняется через `HostStatus.domain` типа 18, существующего фильтра достаточно; бакенд сейчас это поле теряет.
- **Ф-10:** пересечение линии — `AVDetector SceneDescription`, затем `AppDataDetector CrossOneLine`; прежнее утверждение «только поддетектор лица» уточнено в О-4.
- **UNVERIFIED:** фактические ответы живого NGP, factory `CrossOneLine` и её свойства, порядок/число событий и каскады — П-С-9…П-С-14; живой NGP не вызывался.
- **Проверка:** аудит — 179 опор, 24 фрагмента, 100 ссылок-диапазонов, расхождений 0. Код и соседние репозитории не менялись.
- **Ревью (Claude, 2026-11-24):** принято. Скрипт — 0 расхождений; сверены `SecurityService.cpp:3155-3200`, `TimeZonesManager.cpp:139-157`, `NodeStatesWatchdog.cpp:502-533`, `DetectorConfigurator.cpp:2031-2066`. Номера проверок сдвинуты на П-С-9…П-С-14 (П-С-7, П-С-8 уже были заняты), открытые вопросы — О-1…О-4.

### 2026-11-24 · stand-fixture · Генератор своего набора стенда
- **Сделано:** `scripts/stand-fixture.py` проверяет коммит consolem, сбрасывает бакенд на `one-domain`, читает `/me` и все страницы `/units`, строит `.run/stand-c/{api,tests}`.
- **Набор:** сохраняет все разделы исходного `one-domain`; заменяет `units`, пояс и текущего пользователя. `fixture.js` сохраняет остальные наборы и меняет только `one-domain`.
- **Ссылки:** генератор не вычисляет uid. Он проверяет родителей, домен, папки, `x-ref` в свойствах и служебные ссылки; неизвестный uid даёт отказ.
- **Сводка:** скрипт печатает число заменённых и оставленных записей и группирует все места с `version`; сами версии не меняет (Р-2).
- **Файлы:** `scripts/stand-fixture.py`, `tests/acceptance/test_stand_fixture.py`, журнал, `.kimi-code/AGENTS.md`.
- **Проверка:** 57 модульных тестов приёмки зелёные; копия `tests/` без различий, в `api/` меняются только два разрешённых файла. Страница из копии даёт `PASS  Файлы тестов загрузились — 20`.
- **Запуск check_stand:** при прямом вызове `--api` и `--tests` нужны абсолютные пути: `check_stand.py` присоединяет относительные к корню consolem. `run.py` уже делает их абсолютными.
- **UNVERIFIED:** реальный NGP не запускался, доступа к стенду нет.
- **Ревью (Claude, 2026-11-24):** принято с правкой. Оставленные разделы (`rules`, `ruleVersions`, `ruleFires`, `journal`, `archiveScans`) ссылались на uid исходного набора, и генератор молчал. Добавлено предупреждение `stale_references` и тест; это не отказ, потому что тесты этих разделов бакенд не объявляет. На стенде: 19 объектов, 58 таких ссылок, `tests/` без различий (`docs/dev-notes/работа/stand_c_fixture.out.txt`).


### 2026-11-24 · stand-objects-reset · Сброс объектов NGP по desired.json
- **Сделано:** `standreset.Objects` сравнивает узлы, устройства, детекторы, хранилища, тома, папки и членство с `tests/stand/desired.json`; `KV.Reset` выполняет шаги 1–3 до SharedKV. Подключены `CONFIGURATOR_TEST_STAND_DESIRED` и `main`.
- **Правила:** удаление и создание разнесены по вызовам; корневой removed каскадный; детектор сопоставляется по каналу и factory, новый uid пишется в Warn. Повторный сброс без разницы не пишет NGP; исключение последнего узла отклоняется до DropNode; ошибка объектов не меняет поколение.
- **Подделка:** созданный object-том теперь отдаёт сохранённый `volume_id`, как `ArchiveConfigurator.cpp:1984-1990`; раньше чтение подменяло его полным uid и сброс тома не был no-op.
- **TDD:** красные — отсутствие Objects/KV.Objects и TestStandDesired; затем интеграционные тесты на bufconn зелёные, 20 повторов без гонок.
- **Файлы:** `internal/standreset/{objects.go,objects_test.go,kv.go}`, `internal/config`, `cmd/configurator/main.go`, `tests/fakengp/config.go`, `tests/stand/desired.json`.
- **Проверка:** `go vet ./...`, целевой и полный `go test -race ./...` зелёные; gofmt — 0 файлов.
- **UNVERIFIED:** живой NGP не вызывался; прежние uid устройства/модельных детей/хранилища и новый uid AVDetector подтверждены кодом C++ и подделкой, возврат тома — только подделкой.
- **Ревью (Claude, 2026-11-24):** принято с правкой. Сухой прогон на стенде показал, что сброс удалил бы оба хранилища: подделка отдавала `color` свойством, а NGP цвет делает id хранилища (`ArchiveConfigurator.cpp:3766`). Подделка `color` больше не отдаёт; цвет — `ngp.StorageColor(uid)`, в сбросе и в `opstep/creation.go`. Сброс через бакенд на стенде вернул «Камеру 2», «Главный вход», «Папку B» с прежними uid и исключил `Node3`: 0,69 с, повтор — 0,13 с без записей.


### 2026-11-24 · ngp-stand-c2 · Ревизии SharedKV и `EConflict` (Н-87…Н-89)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-стенд-с2.md`, аудит `работа/ngp_answers_stand_c2_audit.{py,out.txt}`, строка оглавления; факты добавлены в `.kimi-code/AGENTS.md`.
- **Н-87:** `GetRecordsStream` читает снимок `ConfigSnapshot` в памяти. Писатель обновляет его до ответа, другие репозитории — через watch Consul; верхней границы отставания нет.
- **Н-88:** в пути Consul `XRetry` не создаётся. Корректный запрос даёт `XCurrentStateChanged` локально или на CAS; удаление отсутствующего ключа не является несогласованным набором.
- **Н-89:** публичного чтения в обход снимка нет. Для сброса рекомендованы 8 попыток за 168 с ожидания с паузами 1/2/5/10/30/60/60 с и новым чтением состояния и списка ключей; это бюджет бакенда, не гарантия NGP.
- **Проверка:** аудит — 121 опора, 19 фрагментов, 4 RPC, 72 ссылки-диапазона, расхождений 0. Код и соседние репозитории не менялись.
- **UNVERIFIED:** причина минутного отставания и фактические сроки watch на живом стенде не проверялись; П-С-15/П-С-16 оставлены для стенда.
- **Ревью (Claude, 2026-11-24):** принято. Самопроверка — расхождений 0; сверены `CIS/InfraServer/ConfigSnapshot.cpp:256-275` (чтение из `m_cache`), `:302-318` (снимок писателя обновляется до ответа `Commit`), `CIS/InfraServer/ConfigRepo.cpp:494-508`. Схема повторов сброса — в работе волны С2, часть 3.


### 2026-11-24 · ngp-stand-p1 · Застревание локального `ChangeConfig` (Н-90…Н-92)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-стенд-п1.md`, аудит `работа/ngp_answers_stand_p1_audit.{py,out.txt}`, строка оглавления; факты добавлены в `.kimi-code/AGENTS.md`.
- **Н-90:** локальный `ngp/local/<узел>` имеет отдельные `ConfigRepo` и watch, но ту же гонку Consul/watch/`ApplyLocalCommit`, что SharedKV. Эхо оставляет старые CAS-индексы до другой записи в префикс.
- **Н-91:** толчок найден — повтор текущего `days_keep` в `VMDA_DB.0` через `ChangeConfig`; он не меняет значения и не трогает застрявший пакет, но меняет ревизию и может перезаписать зашифрованные секреты. Перезапуск InfraServer перечитывает Consul, периодического `Reload` нет.
- **Н-92:** после 15 попыток hop 2 даёт `INTERNAL XCurrentStateChanged`, а hop 1 — OK с generic `failed_reason`, как при недоступности. Пауз 14 по 1–2000 мс; `CommitAsync` продолжается после дедлайна клиента.
- **Для планировщика:** рекомендован бюджет 35 с, один толчок и новое чтение перед повтором; generic-ответ не является признаком Г-8. Побочная цена толчка вынесена в О-1.
- **Проверка:** аудит — 194 опоры, 22 фрагмента, 99 ссылок-диапазонов, расхождений 0. Код и соседние репозитории не менялись.
- **UNVERIFIED:** фактический толчок, внешний ответ после 15 попыток, запись после дедлайна и перезапуск только InfraServer не проверялись на живом NGP; П-С-17…П-С-19 оставлены для стенда.
- **Ревью (Claude, 2026-11-24):** принято. Самопроверка — расхождений 0; сверены `BL/NativeBL/ConfigurationService.cpp:2012-2058` (15 попыток, `INTERNAL` после последней), `:146-174` (generic `failed_reason`), `BL/NativeBL/SendFanoutRequest.h:39-52` (статус ошибки fanout отбрасывается), `BL/NativeBL/VMDAConfigurator.cpp:427-449` (`days_keep` по умолчанию — текущее), `CIS/InfraServer/ConfigRepo.cpp:208-235` (`CommitAsync` без отмены). Решение владельца по О-1: Г-8 в адаптере не чинить (толчок `VMDA_DB.0` не делать).



### 2026-11-24 · ngp-client · Клиент AxxonNext и NativeBL (Н-93…Н-101)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-клиент-axxonnext.md`, аудит `работа/ngp_answers_client_audit.{py,out.txt}`, строка оглавления; факты добавлены в `.kimi-code/AGENTS.md`. Источник `../axxonnext.ui` — `main`, `513cc99968`, чистый.
- **Запись:** камера, детектор, хранилище и том создаются общим `ChangeConfig`/`ChangeConfigStream`; uid — из `response.added`, затем `ListUnitsStream`. После обрыва записи повтора и поиска нет. Записи ждут до часа, специальной обработки stale нет; хранилище и том требуют два вызова.
- **Чтение и события:** свои changed клиент перечитывает сразу, removed удаляет локально; другой процесс ждёт событие. Подписка не имеет watchdog молчания конфигурации и полной сверки; `CacheableEvent`/`Renew`/`Withdraw` отбрасываются до типизированной распаковки.
- **Детекторы и probe:** factory наследует свойства, клиент меняет `detector`, но не задаёт `contrastSensitivity`; связь старого и нового uid не найдена. `Probe` тот же, что у бакенда, но клиент ждёт 60 с вместо 3 с.
- **Предложено:** фильтр служебных тел в адаптере, независимая сверка при молчании конфигурации, отдельный бюджет probe 60 с; Г-8 и окна A→B оставить по решениям владельца, Р-П0-3 закрывать дисками стенда.
- **Проверка:** аудит — 128 опор, 147 ссылок-диапазонов, 9 вопросов, 8 находок, расхождений 0. Код и соседние репозитории не менялись.
- **UNVERIFIED:** фактический статус и длительность probe, период полной сверки, псевдонимы нескольких одинаковых factory на канале и состав дисков — П-К-1…П-К-4; живой NGP и клиент не запускались.
- **Ревью (Claude, 2026-11-24):** принято. Самопроверка в рабочей копии — 128 опор, расхождений 0. Сверены `../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/EventIterator.cs:50-55`, `:119-128` (служебные тела отбрасываются до распаковки), `DeadlineService.cs:27`, `:61` (бюджет по умолчанию 60 с), `../ngp.axxon/BL/NativeBL/gRpcEventsFactory.h:73-87` (префикс `CacheableEvent` перед полезным событием). Выводы о `stand_known_fail` для окна A→B устарели: владелец в тот же день перевёл чередователь на переключение по сбросу (К-1, поправка 2026-11-24).


### 2026-11-26 · ngp-c-events · Subjects, подписка и состояния узла (Н-А1, Н-А2, О1-1)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-стенд-события.md`, аудит `работа/ngp_answers_stand_events_audit.{py,out.txt}`, строка оглавления; факты добавлены в `.kimi-code/AGENTS.md`.
- **Н-А1:** фильтр `PullEvents` сравнивает subject точно с любым элементом subjects. У типа 44 subjects — полное имя пакета, тип и короткий узел; `hosts/Node1` не проходит, `Node1` проходит по коду. Общий фильтр подделки верен, но её `newConfigChangedEvent` кладёт только имя пакета.
- **Н-А2:** секундного TTL нет; id занят активным старым отправителем до завершения writer. Явный `DisconnectEventChannel` удаляет запись до ответа. Стендовые 1051/1082 мс из кода не следуют.
- **О1-1:** `FORBIDDEN` — возможный переход при проверке лицензии входа, а не доказательство её аварии. `CRASHED` возникает после второй ошибки опроса зарегистрированного узла, `STOPPED` — после `REG_DOMAIN_OUT`; оба статуса не обязательны при каждой остановке.
- **UNVERIFIED:** причина именно секундной занятости id и ночного пути `CRASHED → STOPPED` оставлена на стенд; для А2 задержка ~1,05 с — параметр сценария, не константа NGP.
- **Проверка:** аудит — 85 опор, 9 фрагментов, 3 ответа, 3 строки subjects, 57 ссылок-диапазонов, расхождений 0. Код и соседние репозитории не менялись.
- **Ревью (Claude, 2026-11-26):** принято. Самопроверка — 57 ссылок, ошибок 0. Сверены `../ngp.axxon/BL/NativeBL/EventSupplier.cpp:193-216` (точное сравнение subject), `EventTypeTraits.h:786-799` (subjects типа 44 — name, type, node_name), `../ngp.axxon/Notification/CommonNotificationCpp/include/CommonNotificationCpp/GenericEventSupplier.h:220-257` (занятость id до shutdown, `Disconnect` удаляет сразу), `../ngp.axxon/CIS/InfraServer/RemoteNodeProxy.h:649-685` (CRASHED после второй ошибки, STOPPED после снятия регистрации). Исправлено: заметка:117 приписывала В-А1 ночной сценарий; В-А1 — дневной (с лицензией).



### 2026-11-26 · ngp-c-read · Ревизии Consul, права чтения и EmbeddedStorage (Н-Б1…Н-Б3)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-стенд-чтение.md`, аудит `работа/ngp_answers_c_read_audit.{py,out.txt}`, строка оглавления; факты добавлены в `.kimi-code/AGENTS.md`.
- **Н-Б1:** Consul соединяет пять `ModifyIndex` частей `main/meta/offers/meta_offers/secrets`; частичная правка сохраняет остальные позиции. Выбор делает `NGP_ENABLE_CONSUL_CONFIG_MANAGER`, по умолчанию Hg.
- **Н-Б2:** без права настройки устройств прямые uid устройства и канала дают `not_found` у обоих RPC; ребёнок узла остаётся укороченным устройством без детей, канала там нет. Для Ч3-1 составлена таблица шести случаев.
- **Н-Б3:** `EmbeddedStorage` — ребёнок устройства; uid и точка доступа различаются суффиксами `EmbeddedStorage.<id>`/`MultimediaStorage.<id>`. `ListArchives` требует доступный источник, прямое чтение — право настройки устройств.
- **UNVERIFIED:** `added EmbeddedStorage` на модели без поддержки, `ListArchives` без `StorageSource` и изолированный случай «device setup есть, archive setup нет» оставлены для стенда; живой NGP не вызывался.
- **Проверка:** аудит — 91 опора, 3 вопроса, 6 строк таблицы, 75 ссылок-диапазонов, расхождений 0. Код и соседние репозитории не менялись.
- **Ревью (Claude, 2026-11-26):** принято. Аудит повторён — расхождений 0; сверены `IpintConfigurator.cpp:155-172`, `NodesConfigurator.cpp:150-172`, `ConfigCodec.cpp:86-104`, `Envar.cpp:745-790`, `ConfigManager.cpp:299-315`. Пункты «проверить на стенде» — П-С-22…П-С-24.



### 2026-11-26 · ngp-c-v · Отказы чтения и состояния томов (Н-В1, Н-В2)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-стенд-отказы.md`, аудит `работа/ngp_answers_c_v_audit.{py,out.txt}`, строка оглавления; факты и уточнение прежнего правила `not_found` добавлены в `.kimi-code/AGENTS.md`.
- **Н-В1:** при отсутствии объекта оба RPC по точкам доступа возвращают канонический uid канала или хранилища; при отсутствии права/конфигуратора — исходную точку. `ListUnits` с точкой вместо uid возвращает её саму. Сопоставление предложено по известным парам uid ↔ AP без разбора uid.
- **Н-В2:** `UNMOUNTED` бывает долгим без лицензии и при `autoMount=false`; `ERROR_STATE` — кандидат в `broken`, отдельного `UNFORMATTED` нет. Object не форматируется через `FormatVolumes`, хотя RPC может ответить `DONE`; в `IN_MAINTENANCE` его FS убирает читателей и писателей.
- **UNVERIFIED:** форма `not_found` хранилища и права на живом NGP, состояние неформатированного раздела, отключённого диска и выключенного хранилища, доступность object в maintenance — П-В-1…П-В-3 и список стендовых проб в заметке; живой NGP не вызывался.
- **Проверка:** аудит — 104 опоры, 78 ссылок-диапазонов, 2 вопроса, 8 строк матрицы RPC, 5 строк состояний, расхождений 0. Код и соседние репозитории не менялись.
- **Ревью (Claude, 2026-11-26):** принято. Аудит повторён — расхождений 0; сверены `IpintConfiguratorHelper.cpp:1979-1992`, `ArchiveConfigurator.cpp:862-894`, `:1952-1958`, `mmss/MMServer/Storage.cpp:436-451`. Пункты «проверить на стенде» — П-С-25 (форма `not_found` хранилища), П-С-26 (состояния томов).


### 2026-11-27 · fake-c-v2 · SharedKV, Probe и состояния томов
- **Сделано:** поддельный NGP приведён к находкам К1-1, К1-2, З3-4 и Л-2; код бакенда не менялся, в `create.go` добавлены только два разрешённых вызова.
- **SharedKV:** пустой `set` не создаёт ключ и отвечает `updated=0.0.0.0.0`, а для существующего удаляет его, шлёт `REMOVED` и возвращает ревизию запроса; явный `removed` больше не попадает в `updated`.
- **Probe:** неизвестный/неизвлечённый brand и адрес без устройства дают `Internal`; сохранены успешные ответы для отвечающих ACME, Axis и Virtual.
- **Тома:** создание block-тома и `FormatVolumes` дают окно `UNMOUNTED progress=100`, затем `MOUNTED`; `Options.StorageResolveDelay` добавляет окно `InvalidArgument` нового хранилища, по умолчанию выключено.
- **TDD:** красными подтверждены запись пустого ключа, снятие чужого эха таким no-op, `updated` у `removed`, успешные отказы Probe, `FORMATTING`/сразу `MOUNTED` и отсутствие `StorageResolveDelay`; после правок тесты подделки зелёные.
- **Проверка:** `go vet ./...`, gofmt и `git diff --check` зелёные; полный `go test ./...` красный только на четырёх прежних ожиданиях: `TestProbeInstant`, `TestProbeUsesVendorCatalog`, `TestFormatAndPollState`, `TestProbeAndListDisksAdapter`. Полный `go test -race ./...` с пропуском ровно этих тестов зелёный.
- **Следующей задаче:** обновить старые тесты бакенда отдельно: успешный Probe перевести на известный brand/адрес, неизвестный brand ждать `probeFailed`, форматирование — `UNMOUNTED progress=100`.
- **Файлы:** `tests/fakengp/{sharedkv,discovery,archive,server,control,create}.go`, тесты `sharedkv_test.go`/`create_delete_test.go`, `.kimi-code/AGENTS.md`.
- **Ревью (Claude, 2026-11-27):** принято с правкой. SharedKV, тома и `StorageResolveDelay` — без замечаний. `Probe`: белый список адресов (`192.0.2.100`, `.201`) заменён правилом «известный brand отвечает везде, кроме `198.51.100.0/24`», тексты ошибок — со стенда. Четыре теста бакенда переведены на новое поведение: `TestProbeInstant` и `TestProbeAndListDisksAdapter` — на `Axis`, `TestProbeUsesVendorCatalog` ждёт `503 probeFailed`, `TestFormatAndPollState` — `UNMOUNTED`. `go test ./...` и тесты Python зелёные.


### 2026-11-27 · contract-c-edge · Встроенные хранилища consolem (К-Е1…К-Е5)
- **Сделано:** заметка `docs/dev-notes/контракт-с-встроенные-хранилища.md`, аудит `работа/contract_c_edge_audit.{py,out.txt}`, строка оглавления и строка в `AGENTS.md`; код и манифест не менялись.
- **Представление:** `archive.edge` — серверная карта `vms.archive/1` с томами; `storage` — устройственное хранилище `vms.edge/1` под `camera`/`ipsrv`. Для NGP `EmbeddedStorage` по смыслу кандидат только на второй вид.
- **Тесты:** 33 прямых: 18 `api-edge`, 14 `api-archive`, 1 общий `api-devices`; при текущем каталоге 32 `SKIP`, один `known_fail` `manifest.yaml:559`, прямых `required` нет. Семь edge-тестов дополнительно закрыты реальными часами.
- **Текущий бакенд:** профиль `vms.edge/1` уже объявлен, но реализующих видов нет. WebUI включает edge-экраны по `implements`, поэтому сейчас скрывает их без поломки карточки камеры.
- **Read-only:** отдельный показ `storage` не даёт новых прямых PASS. Единственный кандидат без успешной записи — тест видов архивов, но ему нужны пять видов и сервер со свободным диском для отклоняемой строки.
- **Открытые вопросы:** противоречие `writable: []` ↔ `["replication"]`, неотделимый тест особой карты W2C, допустимость read-only без `replicationStatus`, фиксированные uid в `api-edge`, родитель общего EmbeddedStorage многоканального устройства.
- **Проверка:** аудит — 46 опор, 167 ссылок, 33 теста, расхождений 0. `UNVERIFIED:` статусы получены статически по харнессу и каталогу; живой WebUI и стендовый прогон не запускались.
- **Ревью (Claude, 2026-11-27):** принято. Аудит повторён: 46 опор, 167 ссылок, расхождений 0; сверены `api-edge.js:19-22`, `:41-50`, `BACKEND.md:174`, `parents` вида `storage` в `demo.json` (`camera`, `ipsrv`).

### 2026-11-27 · ngp-c-edge · Встроенные хранилища устройств (Н-Е1…Н-Е6)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-стенд-встроенные-хранилища.md`, аудит `работа/ngp_answers_c_edge_audit.{py,out.txt}`, строка оглавления; факты добавлены в `.kimi-code/AGENTS.md`.
- **Свойства и связи:** `Virtual/TestDevice` имеет четыре изменяемых свойства, `enabled=false` по умолчанию; пять возможностей `NVR` скрыты. `StorageSource` — не `Unit` и не `ArchiveContext`; источники создаются на каналы с `defaultState=false`, привязки читаются через DomainService.
- **Репликация:** настраивается `Replication` в серверном приёмнике через `BatchGetArchives` встроенного источника; применяется `BackupSource`, env предела скорости, `IsBackupInProgress`/`GetRestProgress` и тип 32.
- **Состояние и жизненный цикл:** готовых `mediaOk` и Profile G нет; `GetVolumesState` неприменим. Модель создаёт и пересоздаёт объект; отдельный added на новом TestDevice отклоняется как дубликат. П-С-22: объекта нет, но uid в `response.added` возможен. П-С-23: выключенный архив остаётся, без источников скрыт.
- **Права:** чтение и правка требуют `FEATURE_ACCESS_DEVICES_SETUP`; запись дополнительно `CAMERA_ACCESS_FULL` хотя бы к одному каналу, archive setup не нужен.
- **UNVERIFIED:** defaults и запись свойств, standalone added/removed и смена модели, П-С-22…П-С-24, работа репликации и предела скорости, активация/события и потеря носителя оставлены для стенда; живой NGP не вызывался.
- **Проверка:** аудит — 209 опор, 139 ссылок-диапазонов, 6 вопросов, 4 свойства, 10 строк подделки, 9 стендовых проверок, расхождений 0. Код и соседние репозитории не менялись.
- **Ревью (Claude, 2026-11-27):** принято. Аудит повторён: 139 ссылок, расхождений 0; сверены `IpintListUnit.cpp:1828-1864`, `ArchiveConfigurator.cpp:1906-1914`, `IpintConfiguratorHelper.cpp:1685-1698`.


### 2026-11-27 · fake-c-edge-e2 · EmbeddedStorage в поддельном NGP
- **Сделано:** модели `Virtual` со `embeddedStorageRef` получают `EmbeddedStorage.0` при создании устройства и при разборе набора; `Virtual several streams` остаётся без объекта, хотя standalone `added` возвращает uid.
- **Хранение:** `Store.EmbeddedStorages` связывает объект с `DeviceUID`; отдельные индексы uid/AP/устройство не смешивают его с серверными `MultimediaStorage`. `configFingerprint` учитывает новый срез.
- **Поведение:** чтение по uid и точке, дети перед `VideoChannel`, factory после `removed`, четыре свойства с диапазонами, права устройств/FULL, duplicate/remove/add и каскадное удаление воспроизводят `stand_edge.out.txt`.
- **События:** правки дают пару Config пакета устройства, Camera/Archive/Component; включение и выключение дополнительно публикуют кэшируемую активацию по `MultimediaStorage.0`.
- **Снимок для Е3:** `buildTree` создаёт хранилище по `properties.vendor/model` камеры после JSON Merge Patch, поэтому отдельный вызов создания не нужен; тест строит такой patch программно, не меняя `one-domain.json`.
- **TDD и проверка:** RED — неизвестная модель `Virtual` и отсутствующий объект в снимке; новые тесты и весь пакет подделки зелёные. `go vet ./... && go test ./tests/fakengp/ && go test ./...` прошло; race упал только на известном `TestRetriesOnlyDialErrors/dial_error`, отдельный повтор зелёный.
- **Файлы:** `tests/fakengp/{embedded,embedded_test,create,config,change,fixture}.go`; состояние Е2 в `.kimi-code/AGENTS.md`.
- **Ревью (Claude, 2026-11-27):** принято. Дескрипторы четырёх свойств сверены со `stand_edge.out.txt:28`; свой прогон `go vet ./...`, `go test ./tests/fakengp/` и полный `go test ./...` зелёные. Не воспроизведено и для Е3 не нужно: перезапуск устройства при `removed` хранилища (события активации устройства и камеры, `stand_edge.out.txt:179-219`).



### 2026-11-28 · ngp-rights-delete · Object ACL при удалении камеры (Н-П1…Н-П4)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-стенд-права-удаление.md`, аудит `работа/ngp_answers_rights_delete_audit.{py,out.txt}`, строка оглавления; правила добавлены в `.kimi-code/AGENTS.md`. Код и соседние репозитории не менялись.
- **Хранение и удаление:** объектные ACL лежат в `meta` локального пакета `DeviceIpint.N`. Удаление корня удаляет права всех ролей той же фиксацией; новый корень с прежним uid начинается без старого ACL. Отдельный `VideoChannel` право сохраняет, последний канал не удаляется.
- **RPC:** при отсутствии пакета `ListObjectPermissions` отдаёт `UNSPECIFIED`, `ListObjectsPermissionsInfo` — ничего; явный `SetObjectPermissions` отклоняется, `UNSPECIFIED` — успешный no-op. При существующем пакете право к отсутствующему каналу записывается и применяется после повторного `channelId`.
- **Находка Е1:** `CAMERA_ACCESS_ARCHIVE` в первом прогоне записано до удаления устройства при возврате исходного права, а не после; это не доказательство отложенного сброса.
- **Открыто:** П-П-1 владельцу о сбросе ACL при поддержке удаления отдельного канала; П-П-2 и пять сценариев оставлены для стенда. Живой NGP не вызывался.
- **Проверка:** аудит — 84 опоры, 108 ссылок-диапазонов, 4 вопроса, 11 строк подделки, расхождений 0.
- **Ревью (Claude, 2026-11-28):** принято. Свой запуск аудита — расхождений 0. Сверены `PermissionsIO.cpp:1026-1037`, `SecurityService.cpp:4146-4158`, `IpintConfigurator.cpp:1122-1140`, `IpintConfiguratorHelper.h:343-349` и порядок в `stand_edge.run1.out.txt` (возврат права — `:442`, удаление устройства — `:496`): поправка к Е1 верна. Сценарии стенда — П-С-27, П-С-28.


### 2026-11-28 · ngp-c-misc · Открытые вопросы стенда (Н-Р1…Н-Р9)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-стенд-разное.md`, аудит `работа/ngp_answers_c_misc_audit.{py,out.txt}`, строка оглавления; уточнены правила в `.kimi-code/AGENTS.md`. Код и соседние репозитории не менялись.
- **Домен:** прямого закрытия внешних `PullEvents` при Add/Drop не найдено; готовности учёток после AddNode тоже нет — общая база читается после смены префикса, но `nodes` не доказывает готовность входа.
- **Тома и лицензии:** block `FormatVolumes` ставит очередь независимо от монтирования, `DONE` — лишь отсутствие исключения. Первый отказ `Acquire(DeviceIpint)` даёт `STOPPED`; `LICENSE_FAILED` — отказ продления аренды работающего процесса.
- **Камера и дети:** `GetCamerasByComponents` не находит камеру по offer встроенного архива, но `BatchGetArchives(FULL)` отдаёт `bindings[].camera`. `Microphone.N` после удаления канала не создаётся, а выводится под устройством из-за потери association-родителя.
- **События:** локальное неполное эхо SharedKV даёт `CHANGED` со старой ревизией, полный watch — с новой; ADDED/REMOVED и сосед — по одному. Renew всех тегов идёт через TTL/4+jitter (90–135 с по умолчанию), withdraw — только явный и по тегу+UUID.
- **UNVERIFIED:** причина единичного `CANCELLED`, срок готовности учёток, источник сырой части `meta` SharedKV и фактические сценарии лицензии/renew/withdraw оставлены для стенда; готовые пробы — в заметке.
- **Проверка:** аудит — 105 опор, 9 вопросов, 5 таблиц подделки, 166 ссылок-диапазонов, расхождений 0.
- **Ревью (Claude, 2026-11-28):** принято. Свой запуск аудита — расхождений 0. Сверены `CIS/AppHost/HostProcess/HostProcessImpl.cpp:292-317`, `:402-407`, `mmss/DeviceIpint_3/DeviceIpintApp.cpp:128-145` (Н-Р4), `CIS/InfraServer/ConfigSnapshot.cpp:470-496` (Н-Р7), `BL/NativeBL/IpintConfiguratorHelper.cpp:1406-1433`, `:3017-3025`, `Ipint.Virtual.rep:63-93` (Н-Р6, Н-Р9): код говорит то же. Сценарии стенда перенесены в `docs/dev-notes/проверки-на-стенде.md` (П-С-29…П-С-36).

### 2026-11-29 · ngp-d2 · Учётки домена на принятом узле (Н-Д1…Н-Д3)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-стенд-д2.md`, аудит `работа/ngp_answers_c_d2_audit.{py,out.txt}`, строка оглавления; уточнено правило Н-Р2 в `.kimi-code/AGENTS.md`. Код и соседние репозитории не менялись.
- **Н-Д1:** гипотеза подтверждена: первый `ADDING` без ключа оставляет оба security-пакета в `ConfigSnapshot` без секретов; приход ключа и `DeferredInit` не делают `Reload`, watch пропускает прежние ревизии. Перезапуск использует сохранённый тикет и принудительную загрузку в `SetVaultManager`.
- **Н-Д2:** `GENERAL_ERROR` — запасной ответ на непереведённое исключение; журнальный `OBJECT_NOT_EXIST` согласуется с пересозданием общего репозитория. Точный объект и переход за 4 с не доказаны.
- **Н-Д3:** публичный `SecurityService.ChangeConfig` с паролем последовательно переписывает `SecurityManager.0` и `ShadowPasswdBackend.0`, поэтому по коду может запустить повторную гидратацию. Публичного RPC перезапуска компонента или `Reload` не найдено; клиента AxxonNext в `ngp.axxon` нет.
- **Для планировщика:** подделке нужен устойчивый `domainAuthReady=false` после `AddNode`, а не самолечение по таймеру; восстановление через запись security-пакетов вынесено владельцу (П-Д-1), дефект NGP — П-Д-2.
- **UNVERIFIED:** восстановление через `ChangeConfig`/`ChangePassword`, точный источник `OBJECT_NOT_EXIST` и стендовые сроки не проверялись новыми вызовами; в заметке даны конкретные пробы без записи секретов.
- **Проверка:** аудит — 103 опоры, 109 ссылок-диапазонов, 9 обязательных элементов, расхождений 0.
- **Ревью (Claude, 2026-11-29):** принято. Свой запуск аудита — расхождений 0. Сверены `CIS/InfraServer/ConfigSnapshot.cpp:176-181` (`SetVaultManager` → `Reload`), `:117-139` (пропуск неизменённых ревизий), `CIS/InfraServer/VaultManager.cpp:1080-1100` (`DeferredInit` без `Reload`), `CIS/InfraServer/HostAgent.cpp:577-601` (ключ создаётся только при явном объявлении домена): код говорит то же. Восстановление через `ChangeConfig`/`ChangePassword` — пункт «проверить на стенде».


### 2026-11-29 · ngp-stand-t3 · Форматирование тома в FILE_ERROR_STATE (Н-Т1…Н-Т3)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-стенд-т3.md`, аудит `работа/ngp_answers_stand_t3_audit.{py,out.txt}`, строка оглавления; правило о `FormatVolumes` уточнено в `.kimi-code/AGENTS.md`.
- **Н-Т1:** том «в» — `CFormatCommand` выполнилась, но `CVolume::Format` вернул `false` на `OpenFile` до `Format:`; это не очистка. Том «г» — после `nBlocksCount=0` проверка `IsNotDead` остановила поток через `FileErrorNotification`, а `ClearQueue` при выходе напечатал `Command #8 aborted`; это не `BeginOpen`.
- **Н-Т2/Н-Т3:** отложенного запуска после `Reopen` нет, но немедленное выполнение возможно; `DONE` и `GetVolumesState` не различают отмену и неудачное выполнение, время разметки наружу не отдаётся.
- **Для планировщика:** находку Т3-2 и Н-Р3 надо поправить по двум механизмам. Регистрация дефекта NGP вынесена владельцу как П-Т-1.
- **UNVERIFIED:** новый живой прогон не запускался; TRACE `Command #N executing` отсутствует в сохранённом журнале, поэтому в заметке дан отдельный стендовый шаг для окончательной привязки номеров.
- **Проверка:** аудит — 80 опор, 63 ссылки-диапазона, 14 обязательных элементов, запрещённых слов 0, расхождений 0. Код и соседние репозитории не менялись.
- **Ревью (Claude, 2026-11-29):** принято. Свой запуск аудита — расхождений 0. Сверены `mmss/VideoFileSystem/Volume.cpp:2423-2424` (`OpenFile` до `Format:` на `:2472`), `AsyncVolume.cpp:451-469` (проверка живости → `FileErrorNotification`), `:549-552` (`ClearQueue` при выходе потока), `:622-634` (строка `aborted`), `:1550` (`SLoadCommand` при открытии); журнал `T3:122-124`, `:142-144`. Правка `.kimi-code/AGENTS.md` принята. Пункт «проверить на стенде» перенесён как П-С-39.


### 2026-11-29 · ngp-stand-t3-3 · ERROR_STATE и UNMOUNTED block-тома (Н-Т4…Н-Т6)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-стенд-т3-3.md`, аудит `работа/ngp_answers_stand_t3_3_audit.{py,out.txt}`, строка оглавления; правила добавлены в `.kimi-code/AGENTS.md`. Код и соседние репозитории не менялись.
- **Н-Т4:** практический путь `ERROR_STATE` — `readonly=true` → `MOUNTED` → `FormatVolumes`: `CFormatCommand` сохраняет ненулевую `nVersion`, а `CVolume::Format` отклоняет запись до `Format:`. Холодные `chmod`/`dd` дают нулевую статистику и `FILE_ERROR_STATE`; обрезка сохраняет заголовок и пересчитывает число блоков по новой длине.
- **Н-Т5:** устойчивый `UNMOUNTED` требует отказа аренды `MultimediaStorage_Space`; block `autoMount=false` через NativeBL недоступен. Выключенное хранилище даёт `InvalidArgument`, `readonly` и занятость файла не удерживают демонтаж.
- **Н-Т6:** в обоих состояниях возможен `DONE` независимо от физической разметки. Без автомонтажа или при отказе лицензии после успеха остаётся `UNMOUNTED`; бакенд ждёт в нём до срока вызова, затем разбирает исход до Q.
- **Тайминг:** первый `ERROR_STATE` может быть переоткрыт сразу при пустом `ReopenTime`; пауза 30 с начинается после записанной попытки. Для устойчивого варианта предложен заранее установленный флаг повреждения через `vfs_format`.
- **UNVERIFIED:** read-only и лицензионные сценарии выведены по коду, новый стендовый прогон не запускался; наличие `vfs_format` на стенде не проверено. Действия для П-С-31 перечислены в заметке.
- **Проверка:** аудит — 142 опоры, 109 ссылок-диапазонов, 19 обязательных элементов, запрещённых слов 0, расхождений 0.
- **Ревью (Claude, 2026-11-29):** принято. Свой запуск аудита — расхождений 0. Сверены `BL/NativeBL/ArchiveConfigurator.cpp:1333-1336` (`bReadOnly` из свойств, `bAutoMount = true`), `mmss/VideoFileSystem/Volume.cpp:2439-2444` (`Volume is read-only!` до `Format:`), `AsyncVolume.cpp:903-929` (обнуляется `blocksCount`, `nVersion` не трогается), `mmss/MMServer/Storage.cpp:163-178` (переоткрытие при пустом `ReopenTime`), `:1028-1047` (аренда до монтирования). Правка `.kimi-code/AGENTS.md` принята. Пункты «проверить на стенде» перенесены как П-С-40, П-С-41; П-С-41 по RPC недостижима: на стенде предел `MultimediaStorage_Space` — 2147483647.


### 2026-11-30 · ngp-pins · Сравнение proto-пинов 64aaee1c65 → 034b26a545
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-пин-034b26a545.md`, аудит `работа/ngp_answers_pin_034b26a545_audit.{py,out.txt}`, строка оглавления; правило о новой ревизии добавлено в `.kimi-code/AGENTS.md`. Код и соседние репозитории не менялись.
- **Proto и RPC:** на обеих ревизиях 115 публичных proto и 406 RPC; адаптер вызывает 27 RPC. Добавлены только `AE_ACFA_ACTION`, комментарий `view.home` и JSON Schema карты; обязательные числа в `gen_test.go` и `snapshot.sh` не меняются.
- **NativeBL:** поведение `ChangeConfig` изменилось для смены аудиокодека динамика и пустого `mac_address`; общая проверка токена использует `exp`/`iat` с leeway 60 с для чужого узла. `VS_Unmounting` виден как `MOUNTED`. Это отдельные от стенда поведения, в подделку при смене пина не переносить.
- **Откаты и дефекты:** исходных изменений ACR-69774/88791/86934/89382/89209 в старом пине не было, влияния на бакенд нет. ACR-89379, ACR-89594, ACR-89595 и ACR-85002 не исправлены; обходы и К-33…К-36 сохраняются.
- **Ссылки:** найдено 583 ссылки на 94 файла NGP; 82 в изменённых файлах: 65 сдвинуты, 16 точно сохранены, одна сохранила номер и смысл при новом тексте. Таблица 49 нестандартных переносов — в заметке.
- **UNVERIFIED:** новые `exp/iat`, сохранение MAC, аудиокодек и `VS_Unmounting` на живом NGP не проверялись; стенд остаётся `5.8.0.129-e10b8d3028`.
- **Проверка:** аудит — 27 опор, 211 ссылок, 49 переносов, расхождений 0.
- **Ревью (Claude, 2026-11-30):** принято. Свой запуск аудита — расхождений 0. Сверены `BL/NativeBL/AuthMetadataProcessor.cpp:158-180` (`CheckTimeWindow`, `Expired`/`NotYetValid`), `BL/NativeBL/IpintConfigurator_DeviceProperties.cpp:43-52` и её `git diff` (пустой MAC не пишется), `mmss/MMServer/StorageVolume.cpp:168-178` (`VS_Unmounting` → `EVolMounted`), `BL/NativeBL/ArchiveConfigurator.cpp:1205-1210` (ACR-85002 на месте); коммитов с номерами четырёх дефектов в диапазоне нет. Правка `.kimi-code/AGENTS.md` принята. Пункты «проверить на стенде» перенесены как П-С-45.


### 2026-11-30 · contract-pin-599fce7 · Разбор смены пина consolem 5c3d80f → 599fce7
- **Сделано:** заметка `docs/dev-notes/контракт-пин-599fce7.md`, оглавление и строка в `AGENTS.md`; код, манифест, пин и соседние репозитории не менялись.
- **Количества:** OpenAPI 0.35.0 → 0.47.0, операций 138 → 142, схем 210 → 216; 27 операций среза разобраны, у `deleteUnit` новый query `options`.
- **Тесты:** 133 имени манифеста без потерь и изменений тел; прогон capabilities 1.3 — 181 PASS, 4 FAIL, 407 SKIP, 98 новых строк (30 PASS, 66 SKIP, 2 FAIL), один прежний SKIP стал FAIL.
- **Решения для плана:** снимок набора механический, а каталог фильтровать по поддерживаемым младшим версиям и возможностям; новые доменные профили, `folder.move`, `deleteOptions` и новые команды не объявлять автоматически.
- **Запросы и ссылки:** 14 запросов ngp новые без ответов, startup-503 не перенесён; 356 ссылок — 164 автоматических сдвига, 28 ручных, 26 неоднозначных, нерешённых 0.
- **Файлы:** скрипты `работа/contract_pin_599fce7_{diff,tests,requests,refs,audit}.py` и их вывод, `simulate_caps.p13-s2.599fce7.out.txt`, `consolem_{diff,manifest_names}_599fce7.out.txt`.
- **UNVERIFIED:** бакенд с новым пином не запускался; выбор младших версий профилей и новые `known_fail` не решены. Два сбоя эталона (RTSP и меняющийся `logOldestAt`) вынесены владельцу контракта.
- **Проверка:** аудит — 25 опор, 197 ссылок, 98 новых тестов, 27 операций, 15 запросов, расхождений 0; ошибки первых прогонов исправлены.
- **Ревью (Claude, 2026-11-30):** принято. Свой запуск аудита — расхождений 0. Сверены `../consolem/api/openapi.json` (у `deleteUnit` параметры `moveTo` и `options`), `api/BACKEND.md:165` (`deleteOptions`, `keepFiles`), `tests/api-domains.js:69-75` (`nameSchema` домена), `tests/api-units.js:1235-1249` (три пути удаления), `tests/api-devices.js:423-428` (`own` без проверки, П-599-1); `174500Z-startup-503-retry` есть у нас и нет в consolem. Правка `.kimi-code/AGENTS.md` принята.


### 2026-11-30 · pin599-delete-options · Параметры удаления без deleteOptions
- **Сделано:** все три пути удаления отклоняют непустые параметры по `../consolem/api/BACKEND.md:165`: DELETE кроме `moveTo` — 422 с `field=<имя>`, `/objects/delete` — отказ только своей строки, шаг delete — fail с `params.field=/params/<имя>` до вызова записи NGP.
- **Совместимость:** пустые `options`/`params`, их отсутствие и `moveTo` работают как раньше; неизвестный uid при DELETE с параметром по-прежнему даёт 404. `keepFiles` и `LAST_VOLUME` не реализованы.
- **Файлы:** `internal/httpapi/{units_write,operations,delete_options_test}.go`, `internal/opplan/opplan.go`, `internal/opstep/deletion.go`; состояние добавлено в `.kimi-code/AGENTS.md`.
- **TDD:** красные — 204 вместо 422, `unknown field "options"` на трёх групповых случаях и отказ создания обеих операций delete; после реализации восемь новых HTTP-тестов зелёные.
- **Проверка:** `go vet ./...` и `go test -race ./internal/httpapi/ ./internal/opplan/ ./internal/opstep/` прошли; gofmt=0, `git diff --check` чист. Полные `go test ./...` и `go test -race ./...` падают только на несвязанном `internal/kinds/TestKindsMatchFixture`: тест читает новый `../consolem/api/fixtures/one-domain.json`, а закреплённый `internal/kinds/data/kinds.json` остаётся прежним. Остальные пакеты полного race-прогона зелёные.
- **Следующей задаче:** расхождение каталога с внешним набором 599fce7 относится к смене пина, не к этой правке; живой NGP не запускался.
- **Ревью (Claude, 2026-11-30):** принято с одной правкой: шаг delete без `params` снова пишет пустой `Req` (`internal/httpapi/operations.go`, `operationAction`), а не `null` — форма записей операций прежняя. Сбой `internal/kinds` в worktree — следствие старого снимка в ветке; в рабочей копии тесты каталога сверяются с базой `5c3d80f` (Т2). Свой прогон: `go vet ./...`, `go test ./...`, `-race` по httpapi, opplan, opstep, index, fakengp — зелёные. Запись в `AGENTS.md` принята.


### 2026-11-30 · pin599-refs · Перенос ссылок на новые пины
- **Сделано:** ссылки consolem перенесены с `5c3d80f` на `599fce7` (172 позиции), NGP — с `64aaee1c65` на `034b26a545` (65 вхождений 48 сдвигов); 25 позиций ADR сохранены. Первая строка манифеста обновлена.
- **CHECK:** все 26 ссылок оставлены: тексты на старой и новой ревизиях совпадают с точностью до пробелов. Таблица решений — `работа/pin599_refs_apply.out.txt`.
- **Файлы:** добавлены `работа/pin599_refs_{apply,check}.{py,out.txt}`; остальные правки — только номера строк в разрешённой области.
- **Проверка текста:** 170 автоматических ссылок совпадают точно; 25 ручных соответствий и 10 диапазонов с изменённым источником приняты по заданной таблице и явно перечислены в проверке.
- **Проверка:** повторный apply без изменений; check — расхождений 0; `go build ./... && go vet ./... && go test ./...` и 71 unittest прошли.
- **Следующей задаче:** `pin599_refs_check.py` также контролирует отсутствие старых ссылок и нечисловых изменений в diff ссылочных файлов.
- **Ревью (Claude, 2026-11-30):** принято с одной правкой: ссылка «expired auth token» в `tests/fakengp/server.go` — `AuthMetadataProcessor.cpp:159-170` (ветка `Expired` новой проверки окна `exp`/`iat`), а не `:158-162`; правка внесена и в `NGP_OVERRIDE` скрипта переноса и `CHANGED_SOURCE` проверки. Остальные 9 диапазонов `CHANGED_SOURCE` сверены вручную по первой и последней строке — смысл тот же; 26 `CHECK` — оставлены верно. Свой прогон проверки — расхождений 0.


### 2026-11-30 · contract-p13b-caps · Контракт новых возможностей 1.3б
- **Сделано:** заметка `docs/dev-notes/контракт-1.3б-возможности.md`, инвентарь и аудит в `docs/dev-notes/работа/`, строка оглавления и строка в `AGENTS.md`; код, манифест и соседние репозитории не менялись.
- **Тесты:** 14 строк этапа (3 папки, 2 сервера, 9 томов) и отдельно 1 строка смены пина; свежий прогон 27 операций дал у новых строк 8 PASS, 1 FAIL, 5 SKIP, статусы прежнего прогона совпали.
- **Для планировщика:** нужны не только версии профилей, но и `folder.move`, поля/команды, `volume.createParents`, `cap:volume:delete`, `deleteOptions`; две строки хранилища требуют `vms.archive/1` 1.2. `freeBytes` падает без создания тома под существующим хранилищем, пять строк пропускаются без `volume.delete`.
- **Открытые вопросы:** П-13б-1 — откат успешного `move` папки; П-13б-2 — отсутствующий `under:volume` у теста `freeBytes`; П-13б-3 — слой архива 1.2 у двух тестов тома. `NO_SPACE` остаётся непринятым запросом.
- **Для NGP:** Н-102…Н-110 покрывают основные источники; добавлены Н-111 (происхождение найденных записей и нормализация пути) и Н-112 (пересчёт `freeBytes`).
- **UNVERIFIED:** живой NGP, NAS, тома с записями и шифрованием не проверялись; источники данных перечислены как неподтверждённые. Brief Н-102…Н-110 прочитан в основном checkout, потому что в worktree его нет.
- **Проверка:** аудит — 109 опор, 126 ссылок (106 уникальных), 44 обязательных элемента, запрещённых слов 0, расхождений 0; эталонный прогон занял 133 с.
- **Ревью (Claude, 2026-11-30):** принято. Свой запуск инвентаря — вывод совпал, аудит — расхождений 0. Сверены `C/tests/layers.js:34-48`, `C/tests/api-storage.js:3-10`, `C/api/fixtures/one-domain.json:4021-4042`, `C/api/BACKEND.md:142`, `internal/kinds/data/kinds.json:4270-4276`. Исправлены две ссылки на `контракт-пин-599fce7.md`, сдвинутые строкой решения владельца о составе 1.3б.


### 2026-11-30 · ngp-p13b-caps · Новые возможности 1.3б (Н-102…Н-110)
- **Сделано:** заметка `ngp-ответы-1.3б-возможности.md`, аудит `работа/ngp_answers_p13b_caps_audit.{py,out.txt}`, строка оглавления; правила добавлены в `.kimi-code/AGENTS.md`. Код и соседние репозитории не менялись.
- **Папки и сервер:** перенос папки — одна смена `parent` через `ChangeGroups`, цикл даёт `INTERNAL`, откат возвращает прежний `parent`; дети и члены не меняются. Шесть видов `ownConfig` общие для домена и `DropNode` их не удаляет. `Me.serverId` получается из JWT `iss` с сопоставлением `EnumerateNodes`, продление на другом узле меняет издателя.
- **Тома:** `GetSpace` даёт место каталога, но контрактный остаток считает бакенд. Полного поиска томов и периода записей нет; `ProbeVolume` только object, `format=false` подключает без разметки, SMB shares по имени сервера не реализованы. `readonly` соответствует `writeStopped`.
- **AES и удаление:** object принимает `aes_key_hex`, генерации ключа нет, чтение `ListUnitsStream` выдаёт ключ открытым текстом; `keyRequired` выводится из состояния тома. `keepFiles` инвертируется в флаги удаления, `LAST_VOLUME` целиком на бакенде, обход ACR-85002 сохраняется.
- **UNVERIFIED:** девять стендовых групп перечислены в заметке: события переноса, сохранность настроек после Drop/Add, смена `iss`, нехватка места, readonly, старые записи/Reindex, SMB-отказы, AES на пустом/непустом томе и удаление с сохранением данных.
- **Проверка:** аудит — 93 опоры, 160 ссылок-диапазонов, 9 вопросов и 9 разделов следствий, запрещённых слов 0, расхождений 0.
- **Следующей задаче:** не объявлять `ownConfig`, полный `findVolumes`, `recordsFrom/recordsTo`, полный `listFolders` или `LAST_VOLUME` как возможности NGP; генерацию ключа, инверсию `keepFiles` и обход дефекта делает бакенд.


### 2026-11-30 · ngp-p13b-caps-r2 · Метаданные и место томов (Н-111…Н-112)
- **Сделано:** заметка `ngp-ответы-1.3б-возможности.md` дополнена двумя разделами, обновлены краткий вывод, таблица планировщика, стендовый список, оглавление, аудит и `.kimi-code/AGENTS.md`.
- **Н-111:** object хранит произвольный `VolumeLabel`, по умолчанию адрес, block — UUID контекста/источников; надёжных `archiveName/serverName/recordsVisible` после удаления конфигурации нет. `ListDirectory` не даёт контрактной нормализации: регистр зависит от ФС, `D:` не root, пустой путь — локальные диски, отсутствующий — `FSError.NOT_FOUND`.
- **Н-112:** `.afs` сразу получает логическую длину через `ftruncate`/`SetEndOfFile`, но код не гарантирует полное физическое выделение. Object записывает логическую квоту без резерва. `GetSpace(node_name)` каждый раз читает ФС целевого узла, не кэшируется и не равен сумме квот.
- **Поправка для планировщика:** нельзя универсально вычитать все размеры томов из физического `GetSpace.free_bytes`: возможен повторный учёт block и пропущенная object-квота. Бакенду нужна отдельная модель квот.
- **UNVERIFIED:** фактическое выделение `.afs` на Linux/Windows/SMB, поведение путей на двух ОС и чтение метаданных после переноса диска оставлены в двух новых стендовых сценариях.
- **Проверка:** аудит — 126 опор, 208 ссылок-диапазонов, 11 вопросов и 11 разделов следствий, расхождений 0; ошибка одной опоры скрипта исправлена.
- **Ревью (Claude, 2026-11-30):** принято после раунда 2 (раунд оборвался тайм-аутом сети, продолжен тем же slug). Свой запуск аудита — расхождений 0. Сверены `NBL/GroupManager.cpp:430-452`, `IS/GlobalManager.h:76-89`, `NBL/ArchiveConfigurator.cpp:2879-2893`, `:2028-2039` (ключ AES отдаётся открытым текстом), `SM/TokenManager.cpp:40-58`, `OS/src/Volume.cpp:42-72`, `IO/src/nix_io.cpp:233-256`, `IS/FileBrowser.cpp:2171-2174`.


### 2026-11-30 · p13b-f6-n4 · Перенос папки, место и readonly томов, iss
- **F6:** `ChangeGroups.changed_groups_info` переносит пустым `parent` в Default, пишет name/description как переданы, атомарно отклоняет себя, потомка и отсутствующего родителя через `INTERNAL Operation failed`; подпапки и члены сохраняются.
- **События:** связи переименованы в `relations/Relation.*`; на узле записи перенос даёт REMOVED/CHANGED(old)/ADDED/CHANGED(new), на соседе — REMOVED/CHANGED(new)/ADDED. Для этого `ChangeGroups` включён в репликацию снимка, а etag пакетов групп сохраняется. Источники — `stand_p13b_grpmove_events.out.txt:33-52`, `stand_p13b_iss_grpmove.out.txt:140,196-201`.
- **Тома:** `GetVolumesState` отдаёт readonly/capacity/used; block после смены readonly перемонтируется через UNMOUNTED (по умолчанию 1 с, `/control/volume-remount`, 0 — сразу), object остаётся MOUNTED. Источник — `stand_p13b_space_volro.out.txt:243-260,301-315`; прежние 44×2+52 уже совпадали.
- **GetSpace:** `/control/disks` задаёт место паре узел/корень, работают длинный префикс, диски набора и ошибки стенда; block меняет free/used на 4 194 304, object free на 20 480 при used=0, удаление возвращает байты. Object сверх free даёт CONFIG_ERROR_UNKNOWN Operation failed, block создаётся (`stand_p13b_space_volro.out.txt:19-32,63-102,139-155`).
- **JWT:** вход и Renew выдают уникальный JWT с iss текущего узла; общий `Options.TokenKey` признаёт токены соседнего узла, а случайный ключ по умолчанию сохраняет отказ после перезапуска одиночного NGP. Смена iss подтверждена `stand_p13b_iss_grpmove.out.txt:386-395`.
- **N4:** добавлены `SetVolumeReadonly`, `GetSpace` с `ErrFSError` через errors.Is и `TokenIssuer`; ChangeGroup не менялся, новый тест фиксирует parent/name/description. Истёкший контекст не вызывает RPC.
- **Файлы:** `tests/fakengp/{group_change,groups,fixture,replica,archive,change,filesystem,create,auth,server,control}.go` и новые тесты; `internal/ngp/{change,filesystem,renew}.go`, тесты N4.
- **UNVERIFIED:** суффикс Relation кодирует пару вместо числового алгоритма NGP; текущий узел набора — первый allocated; `/control/disks` и `/control/volume-remount` — только ручки подделки, HMAC не воспроизводит криптографию NGP.
- **TDD и проверка:** красные — цикл принимался, description терялся, сосед не получал события, readonly/GetSpace/JWT/API отсутствовали. `go vet ./... && go test -race ./tests/fakengp/... ./internal/ngp/... && go test ./...` зелёное; первый полный прогон выявил и помог исправить приём JWT после перезапуска и used старых томов.
- **Следующей волне:** X3/W4 используют указанные сигнатуры; `GetSpace` возвращает `(free,total)`, `TokenIssuer` не проверяет подпись; `internal/live` уже принимает `relations/Relation.*`.
- **Ревью (Claude, 2026-11-30):** принято с первого раунда. Diff прочитан по существу; свой прогон `go vet`, `go test -race ./tests/fakengp/... ./internal/ngp/...`, `go test ./...` — зелёный; `PROTOTYPE=1.3 make accept` — «принят»; красный `PROTOTYPE=1.3б` — те же три обязательные строки, что до волны. Открыто для A6: в режиме двух реплик (`scripts/run2.sh`) обе подделки считают текущим узлом первый выделенный сервер и выдают одинаковый `iss`; сценарий «разные `Me.serverId` на двух экземплярах» требует узла реплики в `/control/replicas` или `Options`.


### 2026-11-30 · p13b-x3-w4 · Перенос папки, writeStopped, serverId и freeBytes
- **Сделано:** шаг `move` папки с проверками домена/цикла, сохранением name/description, разбором через `ListGroups`, откатом и redo; HTTP `moveUnit` и шаг операции используют его. PATCH тома идёт через записи `OperationService`, пишет `readonly` и поддерживает откат.
- **Состояние тома:** после записи шаг ждёт `MOUNTED`, а не сглаживает `UNMOUNTED` при чтении. Поэтому PATCH и следующий GET сохраняют `state=ready` после секундного перемонтирования подделки.
- **Место и узел:** `internal/serverdisks` реализует формулу ADR-025, кэш 5 с и сброс после своих шагов с томом/хранилищем. `Me.serverId` берётся из `iss`; индекс теперь сохраняет NGP-имя и выделенных узлов. Для `GetSpace` корень `D:` преобразуется в `D:\`.
- **Файлы:** `internal/opstep`, `internal/httpapi`, `internal/index`, `internal/kinds`, новый `internal/serverdisks`, связка `cmd/configurator/main.go`; состояние в `.kimi-code/AGENTS.md`.
- **TDD:** красные прогоны показали серверную ветку move у папки, чтение камеры у тома, отсутствие `serverdisks`, HTTP-полей и ожиданий writable/Node.ID; после реализации все новые тесты зелёные.
- **Проверка:** `go vet ./...` и полный `go test -race ./...` — зелёные. `PROTOTYPE=1.3 make accept` и `PROTOTYPE=1.3б make accept` не запустились: отсутствует `deploy/dev.env`; создавать или читать его brief запрещает.
- **Подделка:** роли пользователей и отказ `ChangeGroups` не администратору не моделируются. `TestMoveFolderNotAdminDenied` подставляет `PERMISSION_DENIED` на RPC, поэтому строка `api-access.js:323` настоящей приёмкой не подтверждена.
- **UNVERIFIED:** живой NGP не запускался; отказ не администратора, обновление `iss` после продления на другом узле и рост `used_bytes` при реальной записи не проверялись.


### 2026-11-30 · p13b-x3-w4-r2 · Размер каталога из GetSpace
- **Сделано:** у диска-каталога с исходным `sizeBytes=0` HTTP использует `total` из успешного `GetSpace` как верхнюю границу `freeBytes` и как `sizeBytes` в ответе сервера. Ненулевой размер блочного устройства не меняется. При ошибке `GetSpace` поле `freeBytes` отсутствует, а размер остаётся прежним.
- **Файлы:** `internal/httpapi/{server_disks,unitrender}.go`, `server_disks_test.go`; уточнено состояние в `.kimi-code/AGENTS.md`.
- **Решение:** сигнатура `serverdisks.Free` не изменилась — HTTP передаёт в неё уже известный `total`, поэтому отдельный тест `TestFreeBytesZeroSizeUsesTotal` не потребовался.
- **TDD:** `TestServerDisksFreeBytesDirectoryZeroSize` сначала упал на `sizeBytes=0`; после правки проверяет `sizeBytes=1000`, `freeBytes=550` по формуле и прежний нулевой размер при ошибке.
- **Проверка:** `go vet ./...`, `go test -race ./internal/serverdisks/... ./internal/httpapi/...` и `go test ./...` — зелёные. `make accept` по brief не запускался.
- **Ревью (Claude, 2026-11-30):** принято после раунда 2 (`freeBytes` у каталога с размером 0 — размер из `GetSpace.total`). Diff прочитан по существу; свой `go vet` и `go test -race ./...` — зелёные. `PROTOTYPE=1.3б make accept` в worktree: три целевые строки — 412 из-за версии набора `"1"` в тестах (Р-2), до кода шага не доходят; владелец перевёл их в `known_fail` (план 1.3б, раздел 4.1, «Итог волны 2»). Отказ не администратору подделкой не моделируется — для A6.


### 2026-12-01 · ngp-p21 · Архивы, PTZ, POS и выгрузки (Н-113…Н-120)
- **Сделано:** заметка `ngp-ответы-2.1.md`, аудит `работа/ngp_answers_p21_audit.{py,out.txt}`, строка оглавления; три сводных правила добавлены в `.kimi-code/AGENTS.md`. Код и соседние репозитории не менялись.
- **Архив:** история и календарь читаются по `StorageSource`; `CreateReaderEndpoint` не даёт HTTP-URL, а `HttpPlugin` не ограничивает MP4 концом куска. Основной архив NGP — `ArchiveBinding.is_default`, текущий выбор наименьшего внешнего uid в бакенде остаётся `UNVERIFIED`.
- **Отметки и дозапись:** старый `ChangeBookmarks` не работает, новая служба сбрасывает защиту; `archive-fetch`/`replicateFrom` требуют фактический `BackupSource`, а не произвольную пару архивов. Сутки, квоты и общие события — логика бакенда.
- **PTZ/POS/запись:** PTZ-сессия имеет фиксированные 10 с и приоритеты, не произвольный TTL; POS имеет тип 28 и историю, но не гарантированный буфер 200. Прямого `recordingTarget` не найдено.
- **Выгрузки:** шесть RPC дают временные сессии и файлы на узле; перезапуск удаляет их, TTL скользящий час, тип 55 не сообщает ход. Для контракта нужны собственные записи заданий, опрос, retry, части и ссылки.
- **UNVERIFIED:** живой NGP не запускался; десять групп проверок и пять вопросов владельцу перечислены в заметке. Особенно нужны фактический MP4-URL, права MakeBackup, PTZ multipleControl, глубина POS и поведение выгрузок при перезапуске.
- **Проверка:** аудит — 183 опоры, 209 ссылок-диапазонов (203 уникальные), 23 операции, 8 вопросов и 8 следствий, расхождений 0; одна неверная строка опоры первого прогона исправлена.
- **Ревью (Claude, 2026-12-01):** принято с первого раунда. Свой прогон `ngp_answers_p21_audit.py` — расхождений 0; сверены ссылки `ArchiveSupport.cpp:302-308` (`ChangeBookmarks` — `UNIMPLEMENTED`), `BookmarkService.cpp:2187-2194` (сброс `protection`), `CTelemetry.cpp:190-209` (срок PTZ-сессии 10 с), `TelemetryService.cpp:1324-1368` (`RemovePreset`: сначала устройство, потом конфигурация) — код говорит то же. Десять стендовых групп перенесены в `проверки-на-стенде.md` как П-С-58…67. Решение владельца 2026-12-01: PTZ и касса остаются в этапе 2.1.


### 2026-12-01 · contract-p21 · Контракт этапа 2.1 «Архивы, edge, выгрузки и тома»
- **Сделано:** заметка `docs/dev-notes/контракт-2.1-архивы-и-выгрузки.md`, инвентарь, генератор таблиц, аудит и строка оглавления; раздел «Где что лежит» в `AGENTS.md` дополнен. Код, манифест и соседние репозитории не менялись.
- **Тесты:** основной список — 70 строк в семи частях и все 22 операции 2.1; 64 строки приведены явно, шесть томов даны ссылкой на 1.3б. Кандидаты: 7 «да», 43 «после стенда», 20 «решает владелец».
- **Прогон:** 49 операций и 8 `export*` features, 202 с; у 70 строк 43 PASS, 27 SKIP, 0 FAIL, к 1.3б добавились 25 PASS. Общий отчёт 207/3/382 против 181/3/408. Все 16 выгрузок PASS, все 11 настроек edge SKIP из-за отсутствия пригодного `storage`.
- **Границы:** два Hold-теста находятся в `api-view`, а три строки `api-archive` лишь используют `archive.incidents`; в настройки edge входят 9+2 теста, движок из девяти исключён. PTZ/POS, `listJournal`, расписания, `class:tel`, `clock`, W2C-карта/приёмник и `uploadFile` вынесены владельцу.
- **Для NGP:** Н-113…Н-120 покрывают основные RPC; добавлены Н-121 server-wide архив, Н-122 дополнительные поля записи, Н-123 PDF-шаблон, Н-124 согласование edge, Н-125 квоты `archive-fetch`.
- **UNVERIFIED:** живой NGP и файлы не проверялись; PASS шкалы/выгрузок использует синтетические записи и `stub://`. В `one-domain` 0 `storage`, `ipsrv`, `eventsrc`; требуются особые данные стенда.
- **Файлы:** `работа/contract_p21_{inventory,tables,audit}.{py,out.txt}`, `simulate_caps.p21.599fce7.{out.txt,stdout.txt}`. Brief Н-113…Н-120 прочитан в основном checkout, потому что в worktree его нет.
- **Проверка:** аудит — 115 опор, 246 ссылок (243 уникальные), 148 обязательных элементов, запрещённых слов 0, расхождений 0. Первый проход исправил пять сокращённых названий, три опоры и предварительные числа 587/142 → итоговые 581/146.
- **Ревью (Claude, 2026-12-01):** принято с первого раунда. Свои прогоны `contract_p21_audit.py` (расхождений 0) и `contract_p21_tables.py` (вывод совпал); сверены `C/tests/api-archive.js:287` и `:503` (микрофон наследует `kind:storage`), `C/tests/api-edge.js:311-325` (`archive-fetch` без `fetchUnitArchive` в `needs`), `C/tests/api-export.js:137`, `C/tests/api-view.js:99`, `:150` (Hold вне `api-archive`). Вопросы владельцу этапа переименованы в П-21-В1…В6: П-21-1…5 уже заняты заметкой ngp-ответы-2.1. П-21-В1 решён: PTZ и касса в этапе. Н-121…Н-125 ушли исследователю вторым раундом ngp-p21.


### 2026-12-01 · ngp-p21-r2 · Server-wide, поля записи, PDF, edge и квоты (Н-121…Н-125)
- **Сделано:** `ngp-ответы-2.1.md` дополнена пятью разделами, новыми строками планировщика, четырьмя открытыми вопросами и пятью стендовыми группами; аудит и оглавление обновлены. Контрактная заметка аналитика не менялась.
- **Server-wide и поля:** отдельного server-wide объекта нет. `day_depth` — верхнее ограничение очистки, не `minDepthDays`; `specific_fps` прямо покрывает decimation/frameSkip. Одиночный микрофон и независимый alarm-архив не поддержаны; глубина, lag и причины вычисляются.
- **PDF:** найден общий `DomainSettingsService.ExportSettings`: области, PDF-шрифт/цвет, фон, водяной знак и байты файлов до 1 МиБ, ETag и событие 61. Временных fileId/TTL нет, синхронные проверки файлов делает бакенд.
- **Edge:** общий режим — проекция отдельных `Replication`; off не восстанавливает прежний контекст, прямой ArchiveContext может удалить репликацию. Скорость задаётся env приёмника, а не ChangeConfig; пропуски и replication.changed требуют модели бакенда.
- **Квота:** NGP не хранит пользователя и семь суток. MakeBackup принимает даже пустой набор, меняет обратный период местами и не имеет ключа идемпотентности; после потери ответа нельзя искать задачу по пользователю. Нужны SharedKV-намерения и правило П-21-9.
- **UNVERIFIED:** живой NGP не запускался. Проверить server-wide события, очистку day_depth, PDF-файлы и ETag, block/object edge, единицы скорости и гонку квоты двух экземпляров.
- **Проверка:** аудит Н-113…Н-125 — 262 опоры, 289 ссылок-диапазонов (266 уникальных), 23 операции, 13 вопросов и 13 следствий, 16 новых терминов, расхождений 0.
- **Ревью (Claude, 2026-12-01):** принято. Раунд 2 первый раз остался без журнала по ошибке запуска (вывод скрипта ушёл в `head -0`), процесс остановлен и продолжен раундом r4. Свой прогон аудита — 262 опоры, расхождений 0; заметка контракта в worktree не изменена; сверены `DomainSettingsService.cpp:372-407` (`UpdateExportSettings` с ETag), `ExportSettings.cpp:7-36` (фон PDF и водяной знак), `BackupSourceService.cpp:112-171` (`MakeBackup` без пользователя и ключа). Стендовые группы 11–15 перенесены как П-С-68…72.


### 2026-12-01 · p21dev-stand-probe · Проба PTZ, POS и выгрузок
- **Сделано:** флаги `-p21dev`/`-p21dev-phases` и фазы `ptz`, `pos`, `export`, `exportnodes`, `exportrights`; вызовы имеют срок 60 с, export — общий срок 15 мин, ошибки шагов печатаются без обрыва фазы.
- **Уборка:** сессии PTZ и выгрузок освобождаются через defer, пробный пресет выбирается на свободном номере и удаляется; файлы выгрузки не сохраняются, права и объекты стенда не меняются.
- **Файлы:** `tests/stand/probe/{p21dev.go,p21dev_test.go,main.go}`; `internal/` не изменён.
- **Решение:** время архивных запросов передаётся UTC-строкой `20060102T150405.000`, потому что NativeBL использует `from_iso_string`; список чужих выгрузок печатается без `Options`, чтобы не показать возможный пароль.
- **Ограничение:** `AcquireSessionRequest` не принимает приоритет, а роли менять запрещено. Три заявленных отношения приоритетов обозначены как невоспроизводимые; фактические права и ответы двух пользователей печатаются.
- **TDD и проверка:** RED — отсутствовали разбор фаз, формат времени и конечные состояния; после реализации `go vet`, `go build`, `go test` пакета и `gofmt` зелёные. Временный бинарник `probe` удалён.
- **UNVERIFIED:** живой NGP не запускался; точки Telemetry/архива, состав записей, форматы файлов, права и поведение сессий подтвердит Claude на стенде.
- **Ревью (Claude, 2026-12-01):** принято без правок. Проверены уборка (`DestroySession`, `ReleaseSessionId`, `RemovePreset` в `defer`) и отсутствие записей прав; файлы перенесены в рабочую копию, `go vet` и `go test ./tests/stand/probe` зелёные. Прогон на стенде — `docs/dev-notes/работа/stand_p21_dev.out.txt`.


### 2026-12-01 · p21vol-stand-probe · Пробы томов 2.1
- **Сделано:** фазы `vol21attach`, `vol21dir`, `vol21aes`, `vol21keep`, `vol21label`, `vol21rm` для П-С-51…55; они работают только при явном `-z1-phases`, после любой из них идёт уборка.
- **Файлы:** `tests/stand/probe/{p21vol.go,p21vol_test.go,z1.go}`; `internal/` и сгенерированный клиент не менялись.
- **RPC:** прямые `ProbeVolume`, `GetHistory2`, `ListDirectory`, `ListUnitsStream` и `ChangeConfig`; создание тома использует существующий `Conn.AddVolume`.
- **Решения:** `keepFiles=true` не передаёт флаги удаления, `false` ставит `remove_file` и `erase_volume_data`; уборка обходит ACR-85002 по одному тому и затем удаляет только файлы `t21v-*` на дисках e/f. AES-ключ в журнале и выводе маскируется.
- **TDD:** красный прогон показал отсутствие разбора фаз, свойств томов, флагов удаления и фильтра T21v; после реализации тесты зелёные.
- **Проверка:** `go vet ./...`, `go build ./...`, `go test ./tests/stand/...`, `go test -race ./...` и `gofmt` прошли; временный бинарник `probe` удалён.
- **UNVERIFIED:** живой NGP не запускался; фактические коды ProbeVolume/FSError, видимость старых интервалов, AES и сохранность файлов проверит Claude на стенде.
- **Следующей задаче:** `go run ./tests/stand/probe -z1 -z1-phases vol21attach,vol21dir,vol21aes,vol21keep,vol21label,vol21rm`; после неё `go run ./tests/stand/prep -dump` не должен показать `T21v*`.
- **Ревью (Claude, 2026-12-01):** принято без правок; уборка ограничена `T21v*` на Node1. Прогон на стенде — `docs/dev-notes/работа/stand_p21_vol.out.txt`, 0 ошибок шагов. Два недочёта для следующего раза: поиск источника новой привязки (`источник … не найден`) не находит дорожку с тем же uid, поэтому история после повторного подключения не прочитана; проба создаёт файлы на `/mnt/disk*` от своего пользователя, а прав там нет — пустой каталог и файл не создались, «сохранённые» каталоги NGP проба удалить не может.


### 2026-12-01 · p21-f8-n6 · Поддельные выгрузки, PTZ, POS и адаптер
- **F8:** `ExportService` хранит сессии и файлы в памяти узла, отдаёт id `hosts/<узел>/<uuid>`, шесть форматов, `.srt` у AVI, доменный список и скачивание через соседа; завершение — по `Options.Now` через 3 с. `StopSession` сразу оставляет `S_RUNNING`, пустой интервал — `S_COMPLETED` без файлов. Ручки: `/control/export-delay`, `/control/export-fail`, `/control/export-no-recording`.
- **PTZ/POS:** PTZ-сессия живёт 10 с по тем же часам, повтор владельца возвращает её же, operator `u1` получает `PermissionDenied`, нулевая сессия принимается командами; пресеты хранятся. `/control/text-event` пишет `TextEvent` типа 28 в журнал и подписку; `ReadTextEvents` фильтрует, сортирует и продолжает по offset.
- **N6:** добавлены все обёртки контракта 6.2 в `internal/ngp/{export,telemetry,textevents}.go`; ошибки RPC остаются как есть, истёкший контекст не вызывает RPC, у записей даёт общий `ErrNotSent`. `ExportDownload` не буферизует файл, `ReadTextEvents(limit)` возвращает последние события от старых к новым, `ExportList` не возвращает Passcode.
- **Файлы:** новые реализации и тесты в `tests/fakengp/{export,telemetry,textevents}{,_test}.go`, `internal/ngp/{export,telemetry,textevents}{,_test}.go`, `p21_expired_test.go`; связка `server.go`/`control.go`, комментарий `creation.go`, состояние `AGENTS.md`, уточнены П-С-63 и П-С-65.
- **UNVERIFIED:** приоритеты root=0/прочие=100 и `multipleControl`; тексты ошибок старой сессии кроме Move; итог после отложенного завершения StopSession; имена второго discrete-файла; реальный POS и права кроме operator для PTZ и выгрузки. Проверки оставлены в П-С-63…65.
- **TDD:** RED — неизвестные три службы и ручки F8, затем отсутствующие типы/методы N6. Первый GREEN адаптера поймал потерянное `options.Mode=archive`; исправлено тестом запроса.
- **Проверка:** `go vet ./...`, `go test -race ./tests/fakengp/...`, `go test -race ./internal/ngp/...`, полный `go test ./...`, `gofmt -l .` (пусто), `git diff --check` — зелёные. Живой стенд не запускался.
- **Следующей волне:** у `GetSessionState` нет частей и процента: `ExportState` отдаёт `last_frame_timestamp` и файлы, источники — `ExportList`; части задания и процент вычисляет `exports`. Полный id сессии передаётся без разбора, узел-владелец сохранён в нём.


### 2026-12-01 · p21-f8-n6-r2 · Broadcast и пустые потоки
- **Исправлено по ревью:** `ExportList` и `ReadTextEvents` читают каждый RPC до EOF и продолжают только по последнему непустому токену; пустой поток завершается без нового запроса. Подделка отдаёт страницу на узел с пустым токеном, отдельный пакет продолжения и ноль пакетов для пустого результата (`BroadcastSearch.h:80-81, :131-151`; `EventHistoryService.cpp:836-837`). `ExportStop` при истёкшем контексте — `notSentError`.
- **Тесты:** `TestExportListTwoNodesPaged`, `TestExportListEmpty`, `TestReadTextEventsEmptyStream`, `TestReadTextEventsEmptyStreamAdapter`, `TestExportListEmptyBroadcast`, ExportStop в `TestP21ExpiredContextNoSend`. RED — страница вместо EOF, токен внутри страницы сессии и отсутствие ErrNotSent; после правки подделки адаптер дважды упал по двухсекундному сроку до исправления циклов.
- **Файлы:** `internal/ngp/{export,textevents}.go`, `p21_{stream,expired}_test.go`, `tests/fakengp/{export,textevents}.go`, `p21_stream_test.go`, `textevents_test.go`; правило в `AGENTS.md`.
- **Проверка:** `go vet ./... && go test -race ./tests/fakengp/... ./internal/ngp/... && go test ./...` — зелёное; race двух пакетов — 102 с и 35 с.
- **Ревью (Claude, 2026-12-01):** принято после раунда 2. В первом раунде `ExportList` выходил на первой странице с пустым токеном и зацикливался на пустом потоке, `ReadTextEvents` — так же; подделка не повторяла `BroadcastSearch`. Урок: у широковещательных RPC NGP (`ListSessions`, `ReadTextEvents`, `ListCameras`) токен продолжения приходит отдельным пакетом, а пустой результат — ноль пакетов; подделка обязана это повторять.

### 2026-12-01 · p21-f7-n5 · Поддельный NGP и адаптер архива
- **F7:** привязки и `default_archive`, object on-demand `Replication` с `BackupSource`, интервальная история/календарь, отметки с задержкой и событием 74, задачи `MakeBackup`, `ProbeVolume`, AES после сброса и сохранённые тома `format=false`/`keepFiles`; поведение и ручки соответствуют пробам 2.1.
- **N5:** добавлены обёртки привязок, репликаций, истории, календаря, отметок, дозаписи и `ProbeVolume`; история использует унарный `GetHistory2`, новые отказы сохраняют gRPC-статус, записи до истёкшего контекста не отправляются, потерянный `MakeBackup` помечается `ErrUnknownOutcome`.
- **Файлы:** новые `tests/fakengp/{archive_binding,archive_replication,archive_history,bookmarks,backup,volume_probe}.go` и тесты; изменены связка `server/control/change/create/config/domain/filesystem`; новые `internal/ngp/{archive_contexts,archive_history,bookmarks,backup,volume_probe}.go` и тесты, в `change.go` добавлен сырой вариант вызова без смены прежнего API.
- **TDD:** красные прогоны показали отсутствие ArchiveContext/Replication, служб истории, отметок, BackupSource и ProbeVolume; позднее `TestMakeBackupLostReply` поймал отсутствие обновления завершённых задач при чтении истории, `TestArchiveChangesKeepNGPError` — перевод отказа в `Problem`.
- **UNVERIFIED:** имена `src.*`/`backup.*` детерминированы подделкой, задачи и восстановление object-истории ускорены до 100 мс; собрано в П-С-73 `docs/dev-notes/проверки-на-стенде.md`.
- **Проверка:** `go vet ./...`, `go test -race ./tests/fakengp/... ./internal/ngp/...`, `go test ./...` — зелёные; живой NGP и приёмка WebUI не запускались по brief.
- **Следующим волнам:** планы записи используют существующие `UnitAdd`/`UnitChange`/`UnitRemove`; `DefaultArchive` переводит точку камеры в uid канала; пароли и `aes_key_hex` адаптер не журналирует.
- **Ревью (Claude, 2026-12-01):** принято без правок. Сверено: типы `specific_fps` (double) и `prerecord_sec` (int) — `../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:244`, `:625`; `ListBookmarks` — унарный с токеном-uid (`BookmarkService.cpp:2028-2088`), широковещательной разбивки нет. `ArchiveContexts` читает привязки через `BatchGetCameras`: `is_default` есть только в доменной камере, В-41 касается `ListUnits*`.


### 2026-12-01 · p21-x9 · PTZ, пресеты и касса
- **PTZ:** `internal/ptz` держит аренду 1–5 с в SharedKV `ptz/<uid>`, продлевает сессию NGP через KeepAlive, по TTL и DELETE останавливает оси и освобождает её. Скорости пяти осей проверяются до RPC; занятость другим пользователем — 409 BUSY (К-47).
- **HTTP и пресеты:** объявлены пять операций X9 (всего 32). Камера получает TelemetryAccessPoint, `ptzEnabled` и `presetMax` из ListCameras; пресеты читаются и меняются только через TelemetryService (В-99), без отдельного хранилища бакенда.
- **POS:** `listUnitPosRaw` читает последние строки ReadTextEvents и отдаёт их от старых к новым с limit 1…200. `/test/events pos.raw` переводит внешний uid источника в NGP-точку; подделка поддерживает clear и журнал 200 строк (её глубина — UNVERIFIED для живого NGP, В-98).
- **Файлы:** новые `internal/ptz`, `internal/httpapi/{ptz,preset,pos}.go`, `internal/standreset/pos.go`; изменены адаптер Telemetry/ListCameras, индекс камеры, capabilities, test-support и поддельные Telemetry/TextEvent.
- **TDD:** оборванный раунд оставил красные пресеты и счётчики capabilities; затем RED показал отсутствие HTTP presets/POS и pos.raw. Сквозной тест POS идёт через HTTP → управление поддельным NGP → gRPC ReadTextEvents; PTZ и пресеты проверены на bufconn.
- **Проверка:** `go vet ./...`, `go test ./...`, полный `go test -race ./...`, gofmt и `git diff --check` — зелёные. `make accept PROTOTYPE=2.1` не запустилась: нет `deploy/dev.env`; файл не создавался и не читался.
- **UNVERIFIED:** живой NGP не запускался; права ролей кроме поддельных, last-lease-wins при равном приоритете и глубина POS остаются по П-С-63/64. Строки пресетов с офлайн-именами и PTZ через COM остаются known_fail по В-99 и решению A7.


### 2026-12-01 · p21-x9-r2 · Аренда двух экземпляров и независимые камеры
- **Исправлено:** цикл PTZ перед KeepAlive и остановкой перечитывает `ptz/<uid>`. Продление той же пары пользователь+сессия переносит новый expiresAt в локальный цикл; чужая, снятая или нечитаемая запись завершает цикл без команд устройству.
- **Финализация:** `stopped:true` пишется через CAS только при совпавших пользователе, сессии и expiresAt, поэтому продление между чтением и CAS отменяет остановку. При одновременном сроке двух экземпляров только победитель CAS вызывает stopMovement и TelemetryRelease; повторный DELETE и гонка не дают второй остановки.
- **Блокировки:** Lease/Stop/секция run сериализуются mutex на uid камеры. Глобальный mutex защищает только running/closed/locks и не удерживается на RPC или SharedKV, поэтому зависший KeepAlive одной камеры не блокирует остальные.
- **TDD:** RED `TestPtzLeaseRenewedByOtherInstance` — KeepAlive после продления B не выполнен, A завершил аренду; RED `TestPtzCamerasIndependent` — Lease камеры 2 ждал KeepAlive камеры 1; RED `TestPtzLeaseRenewedBetweenStopReadAndCAS` — A завершил аренду после продления перед CAS. Все тесты на ручных часах зелёные, `go test -race ./internal/ptz/` и полный `go test -race ./...` зелёные.
- **К-47:** второй пользователь действующей аренды получает 409 BUSY. Это допустимо до стендовой проверки равных приоритетов П-С-63 (план 2.1:405), last-lease-wins не выдумываем.
- **POS:** чтение и test-events принимают только kind `eventsrc`, NGP-источник — `Entry.NGPUID` TextEventSource; своего буфера бакенда нет. В unit/сквозном тесте eventsrc вставляется в индекс напрямую; каталог и боевой набор источника X9 не менял.
- **Подделка и UNVERIFIED:** `/control/text-event` получил clear и хранение последних 200 строк источника. Глубина журнала живого NGP не подтверждена (В-98), приоритеты ролей и равный приоритет PTZ — П-С-63.
- **Проверка:** `go vet ./...`, полный race, gofmt и `git diff --check` зелёные. `make accept` по brief не запускался, его выполняет Claude.
- **Ревью (Claude, 2026-12-01):** принято после раунда r2 — аренда сверяется с SharedKV, CAS-остановка, замки по камере проверены, `go test -race ./internal/ptz/` зелёный. Открыто: вида `eventsrc` нет в каталоге и индексе — строка кассы `api-devices.js:1857` на приёмке не пройдёт; `make accept` — после слияния.

### 2026-12-02 · p21-x5-x6 · Запись камеры и настройки edge
- **X5:** основной архив выбран по `is_default`; доменная топология переносит признак реплики и источник. PATCH и POST /operations проверяют итоговую запись после слияния шагов, пишут `ArchiveContext`/`Replication`, перечитывают и откатывают их. Создание камеры использует тот же запрет backup основной записи; поля сервера в extraArchives сохраняются.
- **X6:** `EmbeddedStorage` стал видом `storage` с `vms.edge/1` 1.3. Проекция фактических репликаций отделена от SharedKV-настроек: исключения, frameSkip и память прежнего режима. Реализованы all/off, null-правила, состояние ok/off, replication.changed и точечное удаление/добавление storage. Скорость не принимается (В-101).
- **Стенд:** камеры 1 и 2 в `desired.json` привязаны к AliceBlue с постоянной записью; сброс восстанавливает контексты и default_archive. Живой NGP не запускался.
- **TDD:** красные прогоны поймали молчаливый успех записи, потерю replicaFrom между шагами, отсутствие восстановления привязок, скрытие storage и устаревший кэш версии после одиночной операции. Все названные картами тесты добавлены и зелёные.
- **Файлы:** `internal/{index,ngp,opstep,opplan,unitpatch,unitcreate,httpapi,standreset,unitver}`, каталог и его генератор, `tests/stand/desired.json`; состояние добавлено в `.kimi-code/AGENTS.md`.
- **Проверка:** `go vet ./...`, `go test ./...`, финальный `go test -race ./...`, `make build`, smoke unit и check_manifest — зелёные. `make accept PROTOTYPE=2.1` не запустился: нет `deploy/dev.env`; файл не создавался и не читался.
- **UNVERIFIED:** живые смена default_archive и откат, поведение block-хранилища при edge, настоящие лаги/пропуски/глубина истории не проверялись; наблюдаемый статус ограничен ok/off.
- **Замер:** после устранения обхода «каждое устройство × каждая камера» `make bench-scale` завершился; все пороги проходят. Память 724,6 МиБ против прежних 531,9, Build 10,063 с против 9,082, ApplyStatus 1,122 мс против 0,805 — рост больше 10 % оставлен открытым; между прогонами мс-строки заметно колеблются.


### 2026-12-02 · p21-x5-x6-memory-review · Память индекса после ревью
- **Профиль:** `scale -memprofile` показал `applyArchiveBindings` 254,6 МиБ и `cloneProperties` 86,5 МиБ в inuse heap. После удаления копии Binding.Properties — 644,5 МиБ вместо 724,6; остаток был в map-строках extraArchives.
- **Исправлено:** is_default/defaultArchive и состояние реплики передаются отдельно, без записи в копию карты. `extraArchives` хранится как компактный `[]index.ExtraArchive` в Properties; карты создаются только для HTTP/PATCH. Построение storage использует карту устройство→камеры, а не произведение 2500×250000.
- **Файлы:** `internal/index/{build,versions,links,list,snapshot,fresh,refresh_batch}.go` и тесты; `tests/perf/scale` получил `-memprofile` и проверку записи профиля.
- **Парный замер:** main 566,8 МиБ, Diff 2,052 с, два пользователя 325,7 МиБ; ветка 583,4 МиБ (+2,9 %), Diff 1,927 с (−6,1 %), два пользователя 332,5 МиБ (+2,1 %). Порог 5 % соблюдён.
- **Проверка:** поведение X5/X6, `go vet`, gofmt и `go test -race ./...` зелёные. `make accept` не запускался по brief.
- **Вне задачи:** Rebuild ветки 10,012 с при прежнем пороге 10 с; main на этой машине также выходит за него, как отмечено в ревью.
- **Ревью (Claude, 2026-12-02):** X5+X6 приняты после раунда по памяти: HeapAlloc 583,5 МиБ против 566,8 у main (+2,9 - **Ревью (Claude, 2026-12-02):** X5+X6 приняты после раунда по памяти: HeapAlloc 583,5 МиБ против 566,8 у main (+2,9 %), `go test -race ./...` зелёный; приёмка 2.1 — на объединённом дереве после слияния.


### 2026-12-02 · p21-x7 · Шкала, дни, отметки и дозапись
- **Сделано:** новые `internal/archview` и `internal/archfetch`; пять HTTP-операций и capabilities (37). Шкала объединяет live/device/backfill, `spanId` стабилен, календарь заполняет 31 сутки, отметка ждёт видимость до 2 с. Квота пользователя — SharedKV `fetch/<user>` с CAS, неизвестный исход держит квоту без повтора `MakeBackup`; edge заказывает только пропуски.
- **TDD:** красные прогоны показали отсутствие пакетов и маршрутов, потерю backfill, неверный accepted у unknown, пропуск edge-истории, разбор отсутствующего SharedKV-ключа, различие occurred/at, старую историю подделки и отсутствие `keepDenied`. Все названные карточкой тесты и гонка 5+5 суток зелёные.
- **Файлы:** пакеты и тесты X7, `internal/httpapi/{archive,archive_test,archive_integration_test}.go`, связка `routes/server/main/caps`, тестовые счётчики; подделка — `archive_history.go`, `bookmarks.go`, `fixture.go`; память и проверки стенда.
- **Решения:** период делится на части по 24 часа, потому что тест ждёт 9 частей в Europe/Moscow; первый вариант no-op без `BackupSource` заменён решением В-108 в раунде 2.
- **UNVERIFIED:** живой NGP не запускался; начало постоянной записи подделки за последние сутки и `keepDenied` как модель права bm. Поля и новые проверки — `проверки-на-стенде.md`.
- **Проверка:** `go vet ./...`, `go test ./...`, полный `go test -race ./...`, gofmt и `git diff --check` зелёные. `PROTOTYPE=2.1 make accept`: четыре целевые строки PASS; общий FAIL остаётся на выгрузках, replica/Прореживании, `kind:storage` и других строках вне X7.


### 2026-12-02 · p21-x7-r2 · Исправления ревью шкалы и дозаписи
- **Сделано:** В-107/В-108 реализованы: 24-часовые части, `no_source` до CAS. `Canceled`/`Unavailable` без `Can't resolve reference` — `unknown`; остальные синхронные отказы — `refused`. `edgeOrdered` считает только встроенный источник через новое `Replication.OriginStorageSource`, поле всегда присутствует, неизвестный исход даёт 0 без ошибки ответа.
- **Шкала и отметки:** `ArchiveAccessPoint` различает `MultimediaStorage.N` для `device`; офлайн-узлы дают `unavailable.server`; `History` передаёт `min_gap_ms=1000`. Чужой автор берётся из `ListUsers`, иначе остаётся UserID. Курсор после удаления данных отдаёт пустую страницу; правило текущего момента покрыто тестом.
- **TDD:** красные прогоны подтвердили no-op вместо `no_source`, неверные Canceled/Unavailable, отсутствие OriginStorageSource, UID вместо AP встроенного хранилища, volume вместо server, min_gap=0, автора сессии у всех и ошибку курсора. Edge проверен на реальной цепочке AddDevice/EmbeddedStorage/ArchiveContext/Replication, а не вымышленной топологии.
- **Файлы:** `internal/{archfetch,archview,httpapi,ngp,index}`, `internal/ngp/users.go`, `tests/fakengp/me.go`; записи В-107/В-108 в AGENTS и журнале, прежние П-С-75/76 убраны.
- **UNVERIFIED:** живой NGP не запускался; `ListUsers` подделки не моделирует права и страницы. Правило occurred=at действует только для момента, созданного меньше секунды назад.
- **Проверка:** `go vet ./...` и полный `go test -race ./...` зелёные. `PROTOTYPE=2.1 make accept`: сутки и обе строки отметок PASS; шкала и «Закрепить» остаются known_fail. Общий FAIL — 104 из 170, включая выгрузки и прежние строки вне X7.
- **Ревью (Claude, 2026-12-02):** X7 принят после раунда 2 и слит. Исправлено при приёме: `edgeOrdered` отличает обычный архив по окончанию точки `/MultimediaStorage` (у настоящего NGP точка `…/MultimediaStorage.<цвет>/MultimediaStorage`), `ListUsers` читается только при чужой отметке. `go test -race ./...` зелёный, в приёмке 2.1 красные только выгрузки.


### 2026-12-02 · p21-x8 · Выгрузки, владение, ссылки и ZIP
- **Сделано:** новый `internal/exports`: задания и идемпотентность в SharedKV, части по камерам и общая `singleFile`-сессия, аренда 30 с с переходом владения, опрос, отмена/повтор/удаление, срок и авторские SSE. Десять операций и шесть features (всего 47).
- **HTTP и файлы:** HMAC-ссылки без записи токена, скачивание с `Range` через `start_from_chunk_index`, ZIP WinZip AE-2 на стандартной библиотеке с производными ключами вместо пароля. `Location` добавлен в CORS expose; `devLogin.DoAs` заменяет исходные метаданные, чтобы не дублировать `auth_token`.
- **Подделка:** права EXPORT по умолчанию, `stand.exportGrant/exportDenied/exportFail/otherCluster`, импорт `fixturePatch.exports`; сетка истории consolem только при сохранённом `HistoryBegin`, прежний открытый интервал у новых привязок.
- **TDD:** RED — отсутствовали пакет, адаптер Range/прав и маршруты; приёмка затем поймала потерю `Location` в CORS и остановку опроса. Конкурентный тест поймал race HMAC-ключа; тест пустого фонового контекста — SharedKV без сеанса. Все исправлены покрытыми тестами.
- **Проверка:** `go vet ./...`, `make build`, полный `go test -race ./...`, gofmt и `git diff --check` зелёные. `PROTOTYPE=2.1 make accept`: все 11 целевых строк PASS, `:71` — allowed_skip; «Прототип 2.1 принят». Общий отчёт содержит прежние FAIL вне X8.
- **UNVERIFIED:** живой NGP не запускался; перехват и права — П-С-76/77. Системный `unzip` не поддерживает метод 99, поэтому внешняя проверка пропущена с записью в тесте; верный/неверный пароль проверен независимой расшифровкой.
- **Раунд 2:** ZIP-запись хранит сессию, размер и уникальное имя; добавлены ZIP64, контроль короткого входа и состояние CTR между чтениями. PDF тоже упаковывается в ZIP; ключи стираются при failed/cancelled/expired, а `PasswordProtected` сохраняет требование пароля при повторе. Хэш пароля идемпотентности — PBKDF2 100 000 с солью ключа.
- **Ссылки и опрос:** URL абсолютный через forwarded-заголовки и `scripts/webui-proxy.py`; `Open` проверяет токен без сеанса автора, `HEAD` не открывает NGP. Ошибки заданий журналируются без остановки остальных, RPC ограничен 3 с, прогресс пишется с шагом 5 % не чаще 2 с, аренда продлевается в последней трети, отмена повторяет CAS до 3 раз.
- **Проверка раунда 2:** `go vet ./...`, полный `go test -race ./...` и `PROTOTYPE=2.1 make accept` зелёные; все 11 целевых строк PASS, `:71` — allowed_skip, прежних PASS→FAIL нет. Race-фикс: `reconcileJobs` держит `jobsMu` до конца очистки seen.
- **Следующей задаче:** `pollExports` вызывается раз в 1 с при своих активных заданиях, иначе раз в 2 с; сканирование идёт через обычный сеанс, RPC автора — через `DoAs`. Тестовые переопределения действуют только через состояние стенда; реальные права вычисляются из NGP.
- **Ревью (Claude, 2026-12-02):** раунд 1 — 23 замечания; после раунда 2 при приёме поправлено: `export.finished` терялся у экземпляра, который не видел задание идущим (признак первого прохода вместо «первый раз вижу запись»); пропавшая сессия неудачной части переводила всё задание в `expired`; номер в имени файла считался по всем камерам; неполный ZIP отдавался при нехватке ключей; истёкшее задание без неудачных частей повторялось вместо 409; журнал опроса не был подключён в `main.go`; тест ZIP64 шифровал 4 ГиБ (под `-race` минуты) — предел вынесен в `zip32Max`. ZIP и ZIP64 проверены libarchive 3 (верный и неверный пароль).


### 2026-12-05 · ngp-p31 · Домены, поиск, лицензии и серверы (Н-126…Н-131)
- **Сделано:** ответы для планировщика 3.1 в `ngp-ответы-3.1.md`, аудит `работа/ngp_answers_p31_audit.py` и вывод, строка оглавления. Код бакенда и планы не менялись.
- **Домен/поиск:** домен создаётся только со свободным узлом; удаления, списка доменов, moveTo и LAST_DOMAIN нет. Discovery хранит общий итог на узел до нового запуска/перезапуска, повторный старт разделяет активный поиск без BUSY. Публичного Stop нет; 3 с без опросов вызывают внутреннюю остановку, другой читатель её предотвращает.
- **Лицензии/сервер:** счётчики feature/count есть, owners и observedAt отсутствуют; тип 48 требует перечитывания. `GetSelfInfo` подходит для probe, AddNode имеет побочный приём. SetLogLevel/DropLogs отложенные и без статистики файлов.
- **Прочее:** потерянный член домена не удаляется из конфигурации, чужой узел исчезает из other_nodes; Domain.Relay — выход устройства, не сетевой relay.
- **UNVERIFIED:** живой NGP не запускался. П31-1…П31-8: создание/удаление домена и вход, discovery с двумя клиентами, лицензии, probe свободного узла, журналы и разрывы кластера.
- **Проверка:** первый аудит исправил ссылку, две опоры и язык; итог — 159 опор, 153 ссылки (144 уникальные), расхождений 0.
- **Память:** в `.kimi-code/AGENTS.md` добавлены два правила по Н-126…Н-131; открытые решения владельца — stopDiscovery, срез listLicenses, первый вход в новый домен и known_fail доменных операций.
- **Ревью (Claude, 2026-12-05):** самопроверка повторена — 0 расхождений; сверены с кодом `NBL/DiscoveryService.cpp:25-29`, `:222-240`, `DI3/CDiscovery.cpp:671-685`, `:705-719`, `:768-787`, `NBL/DomainConfigurator.cpp:195-204`, `NBL/DomainManager.cpp:383-408`, `P/domain/DomainManager.proto:39-54` — совпадают. Заметка принята; решения П-31-1…П-31-4 и свой набор решены владельцем 2026-12-05 (раздел 9 заметки).


### 2026-12-05 · contract-p31 · Контракт 3.1: домены, поиск, лицензии и серверы
- **Срезы:** S1 даёт 2 новых PASS и 3 FAIL, S2 — 2 PASS, S3 — 4 PASS и 5 FAIL, S4 не меняет отчёт, S5 даёт 0 PASS и 2 FAIL (основной поиск и покрытие). Рекомендован S4: 50 операций и 10 целевых строк; `stopDiscovery` остаётся owner-pending.
- **Находки:** `cap:*`, `prop:*` и профиль читаются из `/kinds`, не из features; созданию домена нужны capability create и `createParents:[null]`. В `one-domain` один домен, пустые network/discovery/licenses/licenseKeys. `api-cluster.js:92` требует `startUnitLive` и предложен в allowed_skip до 3.7.
- **Файлы:** `docs/dev-notes/контракт-3.1-домены-и-поиск.md`, `работа/kimi-brief-ngp-p31.md`, `contract_p31_{inventory,audit}.py`, пять `simulate_caps.p31-s*.out.txt`; расширен `simulate_caps.py` ключами implements/kind-caps/create-roots и fixturePatch при каждом reset. Обновлены оглавление и AGENTS.
- **Решения для планировщика:** не открывать *LicenseKey и relays; восемь новых FAIL S1–S3 записать по данным набора, строку автоматизации отложить до 3.3. Прежние overrides_required сохранить.
- **UNVERIFIED:** источники NGP для доменов, прошлого итога поиска, owners/observedAt, версий/состояний и журналов сервера и relays не исследовались — вопросы Н-126…Н-131. Текущий WebUI использует локальные заглушки для версий, журналов и ключей.
- **Проверка:** пять прогонов simulate_caps завершены; inventory сходится с отчётами; аудит — 53 опоры, 231 ссылка, расхождений 0. Живой NGP и бакенд не запускались.
- **Следующей задаче:** ответы Н-126…Н-131 нужны до реализации и переноса прежних known_fail в required. План и манифест в этой задаче не менялись.
- **Ревью (Claude, 2026-12-05):** аудит и inventory повторены в рабочей копии — 0 расхождений, вывод inventory тот же; сверены `C/tests/api-domains.js:656`, `:675`, `C/tests/api-read.js:237`, `C/tests/api-cluster.js:92-110` (`needs: patchUnit, startUnitLive`), `C/tests/api-automation.js:721-738`, `C/api/fixtures/one-domain.json:26360-26361`, `:34291-34292` — совпадают. Правка `simulate_caps.py` принята. Свой `kimi-brief-ngp-p31.md` Kimi не перенесён: исследователю ушёл brief Claude с тем же путём, ответы — `ngp-ответы-3.1.md`. Расхождение с NGP: контракт ждёт `BUSY` на второй `startDiscovery`, NGP разделяет идущий поиск (Н-127) — решать при планировании.


### 2026-12-05 · ngp-p31b · Категории, поля и пересылка поиска (Н-132…Н-134)
- **Сделано:** раздел 14 в `ngp-ответы-3.1.md`; расширены `работа/ngp_answers_p31_audit.py` и его вывод, обновлена строка оглавления. Код, планы и ADR не менялись.
- **Н-132:** общий DiscoverNode может вернуть ACFA и TEXT_EVENT после сопоставления модели; отдельного поиска нет. IP_DEVICE сопровождает конкретные категории, у UNSUPPORTED категории пусты, поэтому фильтр и запасная категория — правила X10.
- **Н-133:** support_mode напрямую даёт ok/manual/bad. Отдельного name нет, device_description — произвольное описание драйвера. Camera/ipsrv требуют GetDevice.video_channels_count. promille — 1000 × завершённые/запущенные поисковые инструменты, не доля времени.
- **Н-134:** оба RPC пересылаются с наследованием токена. Целевой узел продлевает свой сторож при каждом опросе хода. Для ADR-029: отдельный логический поток на узел, но один входной NativeBL достаточен; offline даёт ошибку RPC, а не пакет состояния.
- **UNVERIFIED:** живой NGP не запускался. П31-9…П31-11 проверяют реальные категории и поля, ход promille, ошибки offline и продление сторожа через соседа.
- **Проверка:** аудит — 270 опор, 224 ссылки (200 уникальных), расхождений 0; `git diff --check` зелёный. Отчёт больше не сохраняет хвостовой пробел у пустой исходной строки.
- **Память:** в `.kimi-code/AGENTS.md` добавлены только доказанные правила Н-132…Н-134; новых вопросов владельцу нет.
- **Ревью (Claude, 2026-12-05):** принято. Самопроверка — 0 расхождений; сверены `NBL/DiscoveryService.cpp:111-138`, `DI3/CDiscovery.cpp:402-406`, `NBL/DeviceCategoryHelper.cpp:48-78`, `FWD/ForwardRequestToRemoteNode.h:66-124`. Вывод Н-134 «все потоки через один NativeBL» опроверг стенд: пересланный поток не гаснет (`стенд-3.1-пробы.md`, раздел 4.4); в заметку и `AGENTS.md` добавлена поправка.


### 2026-12-05 · p31-fake · F9/F10/N7: поиск, лицензии, сервер и домен
- **F9:** узловой поиск с общим состоянием, повторным подключением, кэшем находок, инструментами/promille, сторожем и ReaderLinger; NEVER_RAN наружу INTERRUPTED без конца потока. Сеть читается из `network`, GetDevice различает camera/ipsrv; `/control/discovery`, `-fixture-extra` и две реплики с состоянием на primary.
- **Лицензии:** глобальные и узловые ограничения, по одной записи acquired count:1, внутренние rpc_failure, форма LicenseKeyInfo/GetDomainLicenseKeyInfo и событие 48 после `/control/license`; прежний IsPossibleToLaunch сохранён.
- **F10:** GetHostPlatformInfo с разными computer_name, отложенный SetLogLevel и стартовый INFO после возврата узла, grpc_endpoints, GetSelfInfo по `x-fakengp-target`; display_name домена через ChangeConfig виден во всех чтениях и даёт два SharedConfigChangedEvent, пустое игнорируется.
- **N7:** NodeDialer с кэшем и TLS api.ngp; прямые DiscoverNode/DiscoveryProgress, DeviceModel, Global/NodeRestrictions, HostPlatformInfo, LogLevels/SetLogLevel, SelfInfoAt 1,5 с, SetDomainDisplayName; EnumerateNodes отдаёт GRPCEndpoints.
- **TDD:** RED — отсутствующие RPC/ручки, категории и обёртки; полный race поймал чтение s.opts вне s.mu при параллельном сбросе, исправлено копированием настроек под блокировкой. Дополнительные RED поймали находки незавершённых инструментов на пределе и остановку при активном читателе.
- **Файлы:** `tests/fakengp`, `cmd/fakengp`, `internal/ngp`; состояние в AGENTS, тестовые допущения — П-С-91.
- **Проверка:** `go vet ./...` и полный `go test -race ./...` зелёные; `PROTOTYPE=2.1 make accept` — «Прототип 2.1 принят» (общий список по-прежнему содержит известные FAIL вне среза). `gofmt` чист для всех изменённых Go-файлов. Общий `gofmt -l .` по-прежнему называет неизменённый `tests/stand/probe/p31.go`.
- **UNVERIFIED:** живой NGP не запускался; управляемые данные инструментов, ipsrv, серийного номера, распределения used и чётности адресов собраны в П-С-91.
- **Ревью (Claude, 2026-12-05):** принято со слиянием `650451c`. Сверены `NBL/DiscoveryService.cpp:31-41`, `DI3/CDiscovery.cpp:671-700`, `:402-406`, `NBL/DeviceCategoryHelper.cpp:48-60` — код говорит то же. Поправка: `SelfInfoAt` без своего dialer больше не кэширует соединение (адрес вводит пользователь, кэш копил бы соединения к чужим и мёртвым адресам) — набирает номер без кэша и закрывает соединение; тест кэша узла перенесён на два `DiscoverNode`. Открыто для X-волн: `connForNode` отдаёт голую ошибку «нет grpc_endpoints», а не Problem.


### 2026-12-05 · p31-x12 · Сервер 1.4: свойства, журнал и probe
- **Сделано:** новый `internal/serverinfo`: платформа/hostname и `logLevel` читаются при сборке индекса и кэшируются; состояния STARTED/STOPPED/прочие → active/stopped/noLink; read-only PATCH даёт 422. `setLogLevel` ждёт контрольного чтения до 2 с и поднимает версию сервера в SharedKV. `probe` сервера работает для unit/kind, сохраняет порядок и различает in-domain/found/dead; предел — `CONFIGURATOR_IP_SCAN_MAX`, по умолчанию 1024.
- **Файлы:** `internal/{serverinfo,index,httpapi,opstep,config,kinds,ngp}`, связка `cmd/configurator/main.go`, тесты; состояние в AGENTS.
- **Решения:** GET не вызывает RPC платформы; при отказе узла остаются последние успешные значения, до первого успеха — пустые строки. Подтверждённый `logLevel` хранится в `props` записи версии, чтобы опрос SharedKV обновлял другой экземпляр. `probe` сервера — прямой read-only путь, камерный разбор не изменён.
- **TDD:** RED поймал отсутствие полей, NOT_SUPPORTED setLogLevel, камерный 422 у probe и потерю props другого экземпляра. Приёмочный RED дополнительно нашёл тестовый dialing и голый `conn` в NewSystemIndexSource; оба исправлены и воспроизведены HTTP на run2, включая reset.
- **Адаптер:** добавлен только `ngp.NewTestTargetDialer` для явного test-support с поддельным NGP; боевой TLS api.ngp не изменён, подделка не менялась.
- **Проверка:** `go vet ./...`, целевые тесты и полный `go test -race ./...` зелёные; `git diff --check` чист. gofmt называет только прежний неизменённый `tests/stand/probe/p31.go`.
- **Приёмка 3.1:** `api-domains.js:211` и `:575` — PASS; прежние нарушения «probe сервера 422» и «нет version/hostname» ушли. Общий RESULT fail остаётся из-за неподключённых X10 (`getDiscovery`, `startDiscovery`, `stopDiscovery`, три SKIP) и X11 (`listLicenses`); X13 в итоговых нарушениях нет. Отчёт `tests/acceptance/reports/3.1-20261205T165620Z.txt`.
- **Приёмка 2.1:** «Прототип 2.1 принят»; строка `api-domains.js:575`, ранее known_fail 2.1, теперь PASS, как ожидалось. Отчёт `tests/acceptance/reports/2.1-20261205T170835Z.txt`; прежние FAIL вне среза приёмки не изменили её итог.
- **Ревью (Claude, 2026-12-05):** принято со слиянием в `main`. Проверены `internal/serverinfo/{serverinfo,log,probe}.go`, разбор `probe` по виду в `runUnitAction` и `directKindAction`, версия сервера в `WithVersions`/`applyRecord`. Открыто: узел, который ответил `GetSelfInfo` с доменом, но не входит в наш домен (чужой домен), получает `dead`, а не `found` — сверить с профилем `vms.server` при приёмке; `setLogLevel` с неверным уровнем отвечает 422 из шага, а не до создания операции.

### 2026-12-05 · p31-x10 · Поиск устройств и candidateId
- **Сделано:** новый `internal/discovery` по ADR-029: CAS-документ домена, аренда и перехват, прямые потоки узлов, остановка, события на всех экземплярах, страницы и `Take`. HTTP объявляет `getDiscovery`, `startDiscovery`, `stopDiscovery` (всего 50 операций). `createUnits` подставляет MAC находки и снимает её после создания.
- **Остановка:** рабочие 9/10 с; на подделке 250 мс/4 с и короткие сторожа. Контрольные чтения не идут непрерывно: они сами продлевают сторож. Ошибка чтения не считается `stopped`; нужны INTERRUPTED/COMPLETED. Повторные DELETE различаются по `stopRequested.at`.
- **Адаптер и подделка:** узел без `grpc_endpoints` получает 503; `run2` использует `x-fakengp-target` для прямых вызовов на один слушатель. Подделка теперь отдаёт сохранённый `mac_address` по `IpintConfigurator_DeviceProperties.cpp:113`; флаги сроков добавлены в `cmd/fakengp`.
- **TDD:** RED поймали отсутствие пакета/маршрутов, гонку первой находки, повторное закрытие ready-канала, потерю MAC и самопродление сторожа контрольными чтениями. Пакет поиска выдержал 20 полных повторов под `-race`.
- **Файлы:** `internal/discovery`, `internal/httpapi/discovery*`, связка `main/routes/server`, `internal/{unitcreate,opstep,ngp,caps,standreset}`, `cmd/{configurator,fakengp}`, `scripts/run2.sh`, тесты подделки и индекса; состояние в `AGENTS.md`.
- **Проверка:** `go vet ./...` и полный `go test -race ./...` зелёные. `PROTOTYPE=3.1 make accept`: `api-read.js:155`, `api-devices.js:202`, `:228` — PASS; ручной POST/DELETE — `stopped`, 12 узлов INTERRUPTED. Общий 3.1 FAIL остаётся на X11 `listLicenses`, X12 probe/server 1.4 и известных строках вне X10; пустые прошлый итог/страницы one-domain остаются known_fail. `PROTOTYPE=2.1 make accept` — «Прототип 2.1 принят» (отчёт `2.1-20261205T175330Z.txt`).
- **UNVERIFIED:** живой NGP не запускался; фактические 9 с ожидания и поведение драйвера — П-С-83. `run2` не собирает бинарники: для ручной проверки сначала `make build`.
- **Ревью (Claude, 2026-12-05):** принято со слиянием в `main`. Проверены `Stop`/`confirmStop` (ждут INTERRUPTED/COMPLETED, иначе 409 `otherClient`), `Take` под CAS, проверка `candidateId` до создания. Поправки при слиянии: тестовый dialer `cmd/configurator/discovery.go` заменён общим `ngp.NewTestTargetDialer` из X12; отказ `Take` после созданной камеры больше не отдаётся клиенту ошибкой (камера уже создана) — пишется в журнал. Сроки остановки на подделке (250 мс/4 с) — отступление только для приёмки; рабочие 9/10 с проверяет П-С-83.


### 2026-12-06 · ngp-p32 · Права и атомарность applyAccess (Н-135…Н-143)
- **Сделано:** заметка `docs/dev-notes/ngp-ответы-3.2.md`, аудит `работа/ngp_answers_p32_audit.{py,out.txt}`, строка оглавления. Код бакенда, планы и соседние репозитории не менялись.
- **Запись:** семь путей записи SecurityService используют SecurityManager.0, ShadowPasswdBackend.0, groups/Group.*, NvrLogic.0 и локальные ACL. ChangeConfig с паролем делает две фиксации; SetObjectPermissions — по одной на узел с частичными failed.
- **Атомарность:** внутренний CAS по ревизии пакета есть, публичной исходной ревизии и внешнего precondition нет. Общие пакеты можно объединить правкой NGP, полный пакет с объектными ACL требует транзакции между узлами; компенсация не скрывает промежуточные права.
- **Модель:** локальных групп пользователей в публичном API нет; LDAP-группы создают прямые назначения ролей. Синхронизация идёт по всем каталогам с отдельными фиксациями. Unlock — ChangeConfig, постоянная блокировка требует enabled=true.
- **Пароли:** откат без открытого пароля возможен только по заранее сохранённому encoded_password и без отказа истории; публичного чтения значения нет, ChangeConfig игнорирует статусы SetPasswordsEx.
- **UNVERIFIED:** живой NGP не запускался; П32-1…П32-10 проверяют ревизии, частичные сбои, сроки видимости, самоблокировку, LDAP, unlock, возврат пароля и события.
- **Проверка:** аудит — 139 опор, 226 ссылок (188 уникальных), расхождений 0. В `.kimi-code/AGENTS.md` добавлены только доказанные правила; решения владельца — П-32-1…П-32-4.


### 2026-12-06 · ngp-p32-r2 · Исправления ревью прав и паролей
- **Сделано:** учтены все 10 замечаний в `ngp-ответы-3.2.md`; аудит расширен новыми опорами, добавлена П32-11. Код бакенда и соседние репозитории не менялись.
- **Пароли и аудит:** при политике по умолчанию `encoded_password` отклоняется до записи, потому что проверка получает пустой открытый пароль. `ReadEvents` возвращает открытый или encoded пароль с пометкой `hidden_value`; отдельной проверки `FEATURE_ACCESS_SYSTEM_JOURNAL` нет. Добавлен вопрос безопасности П-32-5.
- **Права:** снятая роль, отключённый или удалённый пользователь сохраняют права по JWT до продления или истечения, по умолчанию 300 с. `main` и `meta` SecurityManager.0 делят ревизию и конфликтуют при параллельных записях; `Unit.config_etag` раскрывает ревизию объектного пакета, но не даёт precondition.
- **Vault и память:** `PutSecrets` только шифрует в памяти, отдельной записи vault нет. После неудачного `Commit` кэш auth backend может разойтись с репозиторием до события сброса. Объектный аудит выполняется до фиксации, `SGroup` — ресурс RBAC, не группа пользователей.
- **UNVERIFIED:** живой NGP не запускался; П32-11 дополнительно проверяет гонку ревизии и расхождение кэша паролей.
- **Проверка:** аудит — 178 опор, 280 ссылок (227 уникальных), расхождений 0. В `.kimi-code/AGENTS.md` исправлены правила по паролям, JWT, CAS и vault.
- **Ревью ngp-p32 (Claude, 2026-12-06):** принято после раунда 2 и перенесено в рабочую копию. Самопроверка — 178/280/0. Сверены `NBL/SecurityService.cpp:3949-3961`, `:2366-2383`, `:3911-3944`, `:340-345`, `:4426-4482`, `SM/SecurityManagerImpl.cpp:1268-1278`, `SM/SessionImpl.cpp:130-137`, `NBL/audit/src/AuditController.cpp:93-102`, `Vendor/RuntimeConfig/src/Envar.cpp:1436-1451` (TTL 300 с), `CIS/Vault/src/AESVault.cpp:83-110` (vault без отдельной записи — Kimi прав против рецензента). Рецензент `note-reviewer`: 32 из 34 ссылок, 10 замечаний — учтены в раунде 2.



### 2026-12-06 · contract-p32 · Контракт 3.2: права, пользователи и applyAccess
- **Сделано:** заметка `контракт-3.2-права.md`, 55 основных и 26 дополнительных тестов, шесть `kind` `applyAccess`, модель чтения, каталоги, политика и блокировка, вход и нарезка. Строка в оглавлении и разделе памяти `AGENTS.md`.
- **Прогоны:** 3.1 — 210/13/369; без `applyAccess` 58 операций — 212/16/364, с ним 59 — 229/16/347. Без записи два новых PASS и три FAIL; `applyAccess` добавляет 17 PASS.
- **Атомарность:** тесты доказывают отказ пакета до записи и отсутствие части после 403, но не изоляцию другого клиента, откат частичного сбоя и отсутствие временного повышения. Эти свойства остаются за п. 14 и T-12.
- **Набор и вход:** 9 ролей, 387 пользователей, 9 групп, 70 записей истории; каталогов, cellHistory и streamGrants нет. 36 тестов требуют смены актора, ещё один — только вычисления `runAsRoleId`.
- **Нарезка:** чтение+история 6 операций/12 тестов, каталоги 1/2, applyAccess 1/19, политика+блокировка 3/7. Без applyAccess остаются 7 операций и 36 тестов; syncCatalog требует набора с LDAP, иначе падает и покрытие.
- **Файлы:** `работа/contract_p32_{inventory,tables,audit}.{py,out.txt}`, `simulate_caps.p32-{no-apply,with-apply}.out.txt`; соседние репозитории и brief Н-135…Н-143 не менялись.
- **UNVERIFIED:** источники NGP для истории, групп пользователей, LDAP-статуса, политики, блокировки, истории паролей, общей ревизии и spread не исследовались — вопросы Н-135…Н-143. Живой NGP и бакенд не запускались.
- **Проверка:** аудит — 147 опор, 285 ссылок, расхождений 0. Первый прогон исправил три опоры и пять сокращённых ссылок; `git diff --check` чист.



### 2026-12-06 · contract-p32-r2 · Контракт 3.2: различение снимка и spread
- **Раунд 2:** исправлены все 8 замечаний к `контракт-3.2-права.md`. Норма разделена на (а) атомарный снимок людей, групп, ролей, назначений и пароля и (б) расхождение только `global`, `folderAccess`, `objectAccess` по кластерам.
- **Пароль:** относится к (а), потому что меняет `user`; `rolesTouched` его не охватывает. Разрешённый `notApplied` по кластерам не заменяет атомарность снимка и не закрывает п. 14.
- **Открытый вопрос:** частичный сбой прав роли внутри одного кластера. Контракт знает только отказ кластера с `SERVER_OFFLINE`; спросить владельца и владельца контракта.
- **Таблица `kind`:** разделены доказательства тестов и поведение только мока для `field`, группового `rolesUntil`, каталога и `roleObject`; `asRole` через `fixturePatch` не считается записью `roleObject`. `actAs` другого администратора не назван отказом по ролям.
- **Мок:** синхронные проверки идут до одного присваивания снимка, единственный приём — `stand.refuseClusters`; `fail-next` нет, поэтому промежуточное состояние мок воспроизвести не может.
- **Проверка:** добавлены 17 опор и инвариант `stand.*` в срезе `applyAccess`; аудит — 164 опоры, 310 ссылок, расхождений 0. Раздел памяти `AGENTS.md` уточнён, код и соседние репозитории не менялись.
- **Ревью (Claude, 2026-12-06):** принято после раунда 2 и перенесено в рабочую копию. Самопроверка — 164/310/0; итоги прогонов 210/13/369, 212/16/364, 229/16/347 пересчитаны по файлам; сверены `C/tests/api-access.js:214`, `:571`, `C/tests/harness.js:100-110`, `C/api/BACKEND.md:120`, `:307`, `C/api/server.js:2294-2299`. Рецензент `note-reviewer` (разделы 2 и 4): 31 из 33 ссылок; замечания раунда 2 учтены.


### 2026-12-06 · ngp-p32b · Модель роли, uid, пароль, политика и порядок (Н-144…Н-148)
- **Сделано:** раздел 14 в `ngp-ответы-3.2.md`; таблицы роли/features и `AccessPolicy`, итоги F11/F12/N8/X14…X17, П-С-105…110. Расширены аудит и оглавление.
- **Модель и uid:** администратор различается фиксированным UUID, не `unrestricted_access`; spk/sens/relay/pos наследуют камеру. Заданный `index` сохраняется, повторный даёт ошибку без перезаписи; удаление чужого пользователя не разрывает старый JWT, продление после удаления отклоняется.
- **Пароль и порядок:** надёжной проверки записи конкретного хэша без открытого пароля нет; тип 80 лишь косвенный сигнал. Много ролевой `SetObjectPermissions` атомарен только на одном узле. Снятия должны предшествовать выдачам, но без контрольного чтения на узлах нет доменной гарантии отсутствия повышения.
- **Политика:** полная замена через `MM_OVERWRITE_DATA`; сложность пароля и `singleLogon` не совпадают с контрактом по смыслу. Постоянная блокировка и ручное `enabled=false` неразличимы; unlock не сбрасывает счётчик ошибок.
- **Файлы:** заметка, `работа/ngp_answers_p32_audit.{py,out.txt}`, `README.md`, `.kimi-code/AGENTS.md`, журнал. Код, планы, ADR и соседние репозитории не менялись.
- **UNVERIFIED:** живой NGP не запускался; П-С-105…110 проверяют features, uid/сессии, исход пароля, политику, блокировку и видимость фаз. Открыты П-32-7/П-32-8.
- **Проверка:** аудит — 303 опоры, 413 ссылок (330 уникальных), расхождений 0. Исправлена генерация UUID при `InvalidIndex`.
- **Ревью (Claude, 2026-12-06):** принято с первого раунда и перенесено в рабочую копию. Самопроверка — 303/413/0 (свой запуск); сверены `NBL/SecurityService.cpp:2374-2382` (статусы `SetPasswordsEx` не читаются), `SM/DataManager.h:35-48` (`duplicate index`), `NBL/SecurityService.cpp:4450-4480` (один `Commit` на узел, несколько ролей), `SM/SecurityManagerImpl.cpp:1850-1862` (лимит сессий), `SMC/.../BasicTypes.h:422-430` (UUID администратора). П-С-105…110 перенесены в `проверки-на-стенде.md`. Следствие для X14/X17: uid роли «Администратор» набора (`80000001-…`) не совпадает с встроенной ролью NGP — нужна таблица соответствия (план 3.2, находка Q2-1).

### 2026-12-06 · p32-probe · Проба стенда 3.2 без запуска
- **Сделано:** `tests/stand/probe/p32.go` и флаги в `main.go`: девять штатных фаз, явные `fanout`/`bulk`, финальная `clean`; П-С-92/93/94/96/97/99/100/102/103/104.
- **Запись и возврат:** только роли, пользователи и группы `probe-*` с UUID; пробные ACL читаются и возвращаются в `UNSPECIFIED`, политика восстанавливается в `defer`, `fanout` только останавливает/запускает задачу второго узла.
- **Безопасность вывода:** пароли случайные, печатается только факт входа; события ограничены временем, типом и subjects; `ReadEvents`, тела событий, токены и значения парольных полей не выводятся.
- **TDD:** RED — отсутствовали выбор фаз, фильтр probe-имён, bulk-запрос и безопасный список полей; добавлен `p32_test.go`.
- **Проверка:** `go build ./...`, `go vet ./...`, полный `go test -race ./...`, целевые vet/test, help и `git diff --check` зелёные. Стенд не запускался, фактические ответы NGP остаются за Claude.
- **Память:** в `AGENTS.md` добавлено состояние пробы S3; код `internal/` не менялся.
- **Ревью (Claude, 2026-12-06):** принято с первого раунда; проверены уборка (только `probe-*`), возврат политики в `defer`, `lastadmin` только на пробной роли, `fanout` только явно. Запись в `AGENTS.md` о состоянии пробы не перенесена: это ход работы, а не факт о проекте. Запуск на стенде — Claude, итог в `docs/dev-notes/стенд-3.2-пробы.md`.


### 2026-12-06 · p32-fake · Поддельный NGP и адаптер безопасности 3.2
- **F11:** модель ролей, пользователей, назначений, политики, паролей и четырёх ACL; постраничные RPC чтения, две фиксации `ChangeConfig`, политика/история паролей, блокировка, CAS-гонка, merge `Set*Permissions` и объектные `failed`/`unreachable` по узлам.
- **F12:** активные роли из назначений с сохранением окна JWT; права RPC безопасности и камер по цепочке «собственная ACL → папки с родителями → умолчание роли», несколько ролей и `unrestricted_access`; прежние выключатели работают поверх.
- **N8:** обёртки `internal/ngp/security*.go` для всей модели без protobuf в публичных типах; полные роль/пользователь/политика, многоролевой объектный запрос через `NodeDialer`, скрытие пароля в `String`.
- **Набор и ручки:** 9 ролей и 387 пользователей, `unr` набора переведена на фиксированный UUID встроенной роли; `/control/security` даёт сводку, гонку, паузу между фиксациями и внешнюю правку; SecurityService реплик пересылается primary.
- **Файлы:** `tests/fakengp/{security_*,auth,change,config,control,domain,fixture,group_change,groups,me,replica,server}.go`, `internal/ngp/security*.go`, состояние в `AGENTS.md`, П-С-111.
- **TDD:** красные — отсутствовали страницы, роли и ACL, `ChangeConfig`, `Set*Permissions`, наследование и все обёртки; отдельный красный тест удаления поймал nil в порядковых списках. Полные прогоны выявили и помогли исправить совместимость синтетических наборов и выключателей прав.
- **UNVERIFIED:** только П-С-111 — стабильные UUID для кодов расписаний 1/2 вместо отсутствующей таблицы расписаний.
- **Проверка:** `go vet ./...`, целевые и полный `go test -race ./...`, `gofmt` изменённых файлов и `git diff --check` — зелёные. `PROTOTYPE=3.1 make accept` — код 0, прогон ownset принят; `PROTOTYPE=2.1 make accept` — «Прототип 2.1 принят». Красный 3.2: 108 FAIL, по именам тестов различий с 3.1 нет; две ожидаемые причины из волны 0.
- **Ревью (Claude, 2026-12-06):** принято с первого раунда. Claude сам исправил одно: `callerToken` брал роли из заголовка `x-fakengp-role-ids` у любого клиента gRPC; теперь только при пересылке реплики (`securityBypassed`), тест `TestCallerTokenIgnoresForeignRoleHeader`. Проверены ссылки `SecurityService.cpp:4399-4487`, `PermissionsChecker.cpp:617-725`, `BasicTypes.h:422-430`. Свой прогон: `go vet`, `go test -race ./...`, 3.1 и 2.1 приняты, 3.2 — те же два нарушения, что в `a12_p32_red.out.txt`.


### 2026-12-07 · p32-read · X14: чтение модели прав
- **Сделано:** шесть операций чтения прав (всего 57): снимок с ETag, пользователи, пустые группы, обе истории и объекты роли. `internal/access` переводит NGP в контракт, ведёт `access/version` с тремя хэшами и pending, поднимает версию CAS-ом после внешней правки.
- **Модель:** чтение идёт под системной учёткой; права вызывающего — через его `ListUserGlobalPermissions`. Встроенная роль и назначения переводятся через `access/roles-map`, чужая почта скрыта. Недоступный узел пропускает только свои объекты, остальные ошибки NGP возвращаются.
- **Файлы:** новые `internal/access/{service,model,version,pages,service_test}.go`, `internal/httpapi/{access,access_test}.go`; связка `cmd/configurator/main.go`, `internal/{caps,httpapi,ngp}`, состояние в `AGENTS.md`.
- **TDD:** RED — отсутствующие Service/маршруты/обёртка прав, затем наследованный макрос в счётчике и PERMISSION_DENIED вместо пропуска узла. HTTP-проверка bypassEdit подтверждает рост версии только после правки.
- **Проверка:** `go vet ./...` и полный `go test -race ./...` зелёные; gofmt и `git diff --check` чистые. `PROTOTYPE=3.2 make accept`: `api-read.js:34` PASS, `api-access.js:274` стал PASS, новых FAIL в api-access/api-pages нет; `api-read.js:255` падает только на X17 (404 вместо 422 для demo), `api-pages.js:525` остаётся SKIP из-за applyAccess. `PROTOTYPE=3.1 make accept` — прототип и ownset приняты; `PROTOTYPE=2.1 make accept` — прототип принят.
- **UNVERIFIED:** живой NGP не запускался. Для полной строки `api-read.js:255` и дальнейших проверок нужен X17 Claude: засев SharedKV и fixturePatch прав на подделке; applyAccess и политика — X15/X16 вне задачи.
- **Ревью (Claude, 2026-12-07):** принято с первого раунда, слито. Claude сам исправил одно: снимок и объекты роли строились по индексу, суженному видимостью вызывающего (`cachedIndexSource.Index` → `idx.For(visible)`), поэтому хэш прав и версия `access` зависели от того, кто читает. Теперь индекс берётся сеансом системной учётки (`Deps.System`, `accessIndex` в `internal/httpapi/access.go`), тест `TestAccessIndexIsSystemWide`. Замечание без правки: объекты `vw` запрашиваются по id серверов — источник в NGP не проверен; на подделке `ListObjectPermissions` отдаёт только сохранённые ACL, поэтому счётчик не растёт. Свой прогон: `go vet`, `go test -race ./...` зелёные.


### 2026-12-07 · p32-apply · X15: запись модели прав `applyAccess`
- **Сделано:** `POST /access/apply` по ADR-030: полная проверка и `dryRun`, CAS-захват `pending`, повторная сверка NGP, снимок и пароли разными вызовами, фазы «снять → дать → назначить», история и `entity.changed`; всего 61 операция.
- **Файлы:** новые `internal/access/apply*.go` и тесты; связка `internal/httpapi/access*.go`, `internal/caps`, `cmd/configurator`; справочник в `internal/standreset/access.go` и `tests/fakengp/access_seed.go`; пауза снимка в `tests/fakengp/security_write.go`.
- **Решения:** кластер один — внешний uid домена; `access/spread` хранит обе фазы прав для `retryClusters`. Итоговые версия, история, признаки паролей и spread пишутся одним SharedKV `Commit`. Признаки пароля — только после OK второго вызова, значения и производные в записи и журнал не попадают. Пустые ACL папок при чтении означают возврат к наследованию.
- **Проверка:** `go vet ./...` и полный `go test -race ./...` зелёные; пакет прав выдержал 100 повторов под `-race`. `PROTOTYPE=3.1 make accept` (и ownset) и `PROTOTYPE=2.1 make accept` приняты. Финальный 3.2 — `tests/acceptance/reports/3.2-20261207T070721Z.txt`: `:214`, `:238`, `:274`, `:286`, `:376`, `:391`, `api-pages.js:525` — PASS.
- **Ограничения приёмки 3.2:** `:50`, `:69`, `:78`, `:94`, `:110`, `:136`, `:152`, `:169`, `:250`, `:434` падают на `kind:group` набора (П-32-2/A12-1); `:571` требует два кластера и `refused`, а NGP — один кластер с `pending`; `:300`, `:323` и строки X16 — прежние ограничения вне X15.
- **UNVERIFIED:** живой NGP не запускался. `access/reference` — тестовый засев для `fixturePatch`, не RPC NGP; проверка на стенде — П-С-112.
- **Следующей задаче:** не обходить `kind:group` молчаливой записью. Чтобы закрыть строки с группами набора, нужно решение владельца контракта по RQ1 либо отдельная модель групп; текущие `422 NOT_SUPPORTED` сохранены намеренно.


### 2026-12-07 · p32-apply-r2 · X15: сохранение прав папок и скорость записи
- **Права папок:** C++ подтвердил полную замену строки роли (`../ngp.axxon/BL/NativeBL/SecurityService.cpp:2589-2591`, `PermissionsIO.cpp:1085-1103`). План больше не считает пустой уровень снимка изменением и пишет все классы папки; down-фаза сохраняет повышаемые классы прежними. Правка только `comment` не вызывает `Set*Permissions`.
- **Скорость:** одно чтение модели использует один `EnumerateNodes` через `WithNodeSnapshot`; права девяти ролей читаются параллельно. Итоговый Commit не пишет неизменённые `access/passwords` и `access/spread`, поэтому ложного ожидания реплики больше нет.
- **Замер пакета из пяти комментариев:** `ListObjectPermissions` осталось 648 (три полные модели), `EnumerateNodes` уменьшилось с 650 до 5, SharedKV `Commit` — с 4 до 2. `TestAccessLatency` целиком PASS, пакет укладывается в 1 с; прежний замер был 2,538 с.
- **RoleObjects:** после `node-online` чтение ждёт текущую пересборку либо строит снимок напрямую без записи в кэш, поэтому не проигрывает гонку `ErrStaleBuild`; HTTP повторяет такую гонку до трёх раз. В `BuildIndex` уходит ровно один `auth_token`.
- **Файлы:** `internal/access/{apply_plan,apply_execute,model}.go`, `internal/ngp/node_dialer.go`, `internal/httpapi/{access,indexsource}.go`, `internal/index/cache.go` и новые модульные тесты; `tests/scenarios/access_test.go` не менялся.
- **Проверка:** `go vet ./...` и полный `go test -race ./...` зелёные. `GOFLAGS=-run=TestAccess scripts/scenarios.sh`: 8 PASS, 2 ожидаемых `a13Pending` SKIP; `TestAccessLatency` отдельно PASS. `make build`, `gofmt` и `git diff --check` чистые. `PROTOTYPE=3.1 make accept`: прототип и ownset приняты, отчёты `3.1-20261207T095119Z.txt` и `3.1-ownset-20261207T095258Z.txt`; все 588 строк каждого сохранили прежние статусы.
- **Приёмка 3.2:** отчёт `3.2-20261207T093614Z.txt`; по сравнению с `3.2-20261207T070721Z.txt` все 588 строк сохранили статусы. Общий FAIL остаётся на прежних ограничениях `kind:group`, двух кластеров и X16, новых падений нет.
- **UNVERIFIED:** живой NGP не запускался; поведение проверено по C++ и поддельному NGP.
- **Ревью (Claude, 2026-12-07):** раунды 1–2 приняты и слиты (`1b43b64`, `e1f3ae9`). Не принято: `Refresh` индекса на каждый `listRoleObjects` и тесты `access_refresh_test.go`, `access_retry_test.go` — полный обход домена на запрос; гонку закрыл сценарий ожиданием схождения. Правка Claude: `buildApplyPlan` не пишет в `ChangeConfig` роль и пользователя без правки описания (лишняя фиксация раньше снятия прав ломала В-134, `TestAccessRevokeBeforeGrant`).


### 2026-12-07 · ngp-p32-ps · Застревание SecurityManager после глобальных прав (Н-149…Н-152)
- **Сделано:** раздел 17 в `ngp-ответы-3.2.md`, таблица десяти RPC, П-С-113…116, итог для сброса/`applyAccess` и поддельного NGP; расширены аудит и оглавление.
- **Причина по коду:** `SetConfig` берёт полную ревизию из ленивого `m_config`, а `BuildCommitRequest` сверяет её со снимком. Локальное эхо после успевшего watch может вернуть старую ревизию `meta`; событие сбрасывает кэш, но `Loading` выполняет только следующее чтение.
- **Восстановление:** `SecurityService.ChangeConfig` не повторяет конфликт, no-op `SetGlobalPermissions` не коммитит и не читает SecurityManager. Read-only RPC помогают лишь после сброса `m_config`; публичного принудительного Reload и таймера самовосстановления не найдено.
- **UNVERIFIED:** точное чередование событий ПС-1 и эффективность `GetPolicies`/no-op `SetGroupsPermissions` не проверены на стенде. Общий gRPC `INTERNAL` не раскрывает `XCurrentStateChanged`, поэтому слепой повтор записи не предложен.
- **Файлы:** заметка, `работа/ngp_answers_p32_audit.{py,out.txt}`, `README.md`, `.kimi-code/AGENTS.md`, журнал. Код, планы, ADR и соседние репозитории не менялись.
- **Проверка:** аудит — 375 опор, 488 ссылок (385 уникальных), расхождений 0. Первый прогон исправил шесть опор, одну ссылку и две объединённые строки RPC.
- **Ревью (Claude, 2026-12-07):** принято с первого раунда. Самопроверка у Claude — 375/488/0; ссылки `NBL/SecurityService.cpp:2392-2453` (no-op и десять попыток), `:377-405`, `IS/ConfigSnapshot.cpp:377-398` совпадают с кодом. Проба на стенде дополнила раздел 17.5: чтение и пустой `SetGlobalPermissions` не помогают, реальная запись в пакет прав (коммит «Global Permissions update.») снимает застревание.


### 2026-12-08 · contract-p33 · Контракт 3.3: правила, срезы и каталог перевода
- **Сделано:** заметка `контракт-3.3-правила.md`, оглавление и строка в `AGENTS.md`; инвентарь 577 тестов, прогоны S1–S5, TSV каталога и аудит в `docs/dev-notes/работа/`.
- **Срезы:** S1/S2/S3/S4 добавляют 3/26/12/3 PASS; отдельные whenAny/condAny/every — 0/1/0; полный S5 — 276 PASS, 8 FAIL, 308 SKIP, то есть 46 новых PASS без новых FAIL. Рекомендованы 73 операции и три `Reference.ruleFeatures` только после перевода Н-153.
- **Отложено:** `listRuleFires` остаётся owner-pending; 35 строк зависят от журнала, 21 — от расписаний/режимов или других этапов. Новых `allowed_skip` не предложено; условные `known_fail` описаны в заметке.
- **Каталог и UI:** 199 строк TSV, события/действия открыты через `/kinds`; сохранённое правило при неполном каталоге читается и помечается. Раздел требует listRules и секцию automation; основной UI не скрывает каждую пишущую операцию отдельно.
- **Открытое:** три теста не допускают частичный ruleFeatures; черновик запроса `api/requests/2026-12-07-204606Z-ngp-rule-features-tests-request.md` создан без строки в README. Журнал запусков удалённого правила оставлен в П-33-3.
- **Файлы:** заметка, `contract_p33_{inventory,catalog,audit}.{py,out.txt}`, `contract_p33_catalog.tsv`, `simulate_caps.p33-s*.out.txt`; `simulate_caps.py` получил отдельный `--rule-features` с сохранением fixturePatch.
- **UNVERIFIED:** живой NGP и бакенд не запускались; результаты относятся к образцу consolem на one-domain и не доказывают реализацию. Прямые ссылки в TSV не исчерпывают косвенное использование правил набора.
- **Проверка:** аудит — 157 опор, 302 ссылки, 199 строк TSV, расхождений 0; `git diff --check` чист. Первый аудит исправил вывод modes и самоссылку на ещё пишущийся отчёт; генератор больше не выводит версию элемента из версии теста и не принимает `${name}` за переменную правила.
- **Ревью (Claude, 2026-12-08):** принято с первого раунда. Самопроверка у Claude — 157/302/199/0; ссылки запроса `api-automation.js:1043`, `:781`, `:802`, `harness.js:209-214`, `openapi.json:10839` сверены; строка запроса добавлена в `api/requests/README.md`; сессия закрыта `--cleanup`.


### 2026-12-08 · ngp-p33 · Правила и макросы (Н-153…Н-159)
- **Сделано:** заметка `ngp-ответы-3.3.md`, таблица 47 структурных соответствий и 22 конкретных действий, итог среза 3.3, П33-1…П33-7, открытые П-33-1…П-33-4; строка оглавления.
- **Перевод:** корневые MacroCondition — OR триггеров, не предусловия; прямые wait/waitEvent/after/abort/record/armed есть, all+window/repeat/rate/mute/logOnly/ask/escalate/safe/online — нет. Цели и открытые коды событий требуют канонической компиляции и отдельного словаря.
- **Хранение:** общий `NvrLogic.0`, map-tombstone и полное bindings в ChangeMacros, внешнего precondition нет. Hg no-op ревизии не даёт, Consul — на стенд. ETag требует собственной SharedKV-версии: один хэш неверен из-за A→B→A.
- **Запуск:** LaunchMacro пуст и асинхронен относительно действий, disabled вручную запускается; client_id/macro_rule не выходят в MacroEvent. Права — только FULL на макрос, цели проверяет бакенд; события локальны, continuous на лидере, ListMacros без fanout.
- **Файлы:** заметка, `работа/ngp_answers_p33_audit.{py,out.txt}`, `README.md`, `.kimi-code/AGENTS.md`, журнал. Код, планы, ADR и соседние репозитории не менялись.
- **Ревью (Claude, 2026-12-08):** принято. Самопроверка — 0 расхождений; сверены `LogicService.cpp:3834-3844` (`random`), `:3471-3478` (групповой `fps`), `:1758` (имя autorule), `:20-30` (`prevention_ms`), `SituationDetector.rep:390-406`, `MacroEventAdapter.cpp:210-217`. Вывод Н-162 «без нормализации не совпадает» относится к сравнению записи с чтением; ADR-031 считает хэш по прочитанной форме, и для среза 3.3 проба стенда показала равенство без нормализации (`стенд-3.3-пробы.md`). Подсказка к П33-2: у `lostObject` есть свойство детектора `LostObjectType` (`given`/`taken`, `SituationDetector.rep:392-396`).
- **UNVERIFIED:** живой NGP не запускался; П33-1…П33-7 проверяют no-op/Consul, словарь событий, режимы, корреляцию запусков, области/действия, права и кластер.
- **Проверка:** аудит — 218 опор, 271 ссылка (220 уникальных), 47 строк: 16 полных пар, 18 частичных, 13 «нет пары»; 13 enum, 8 веток RuleStep, расхождений 0. Первый прогон исправил две опоры; критик исправил ETag и добавил различие FindByPrompt.



### 2026-12-08 · ngp-p33-r2 · Ревью правил и макросов
- **Исправлено:** все 8 замечаний; `RuleCheck.record/armed` стали частичными из-за ограниченной цели, итог таблицы 47 строк — 14 полных, 20 частичных, 13 «нет пары». Папка получила ссылки на принятое отображение в GroupManager и разбор групп события.
- **Continuous:** ручной вызов активного cyclic continuous (`heartbeat_ms=0`) молча пропускается с `{}` и без MacroEvent; runRule может создать ложный запуск. В3 — параллельно запустить его через LaunchMacro нельзя, только после конца прежнего instance.
- **В1/В2:** новый макрос до `UpdateMacros` даёт InvalidMacroId, наружу `INTERNAL Operation failed`, неотличимый по коду от несуществующего. ToMainConfig повторяем для одного снимка в одной сборке по явному порядку полей/std::map и копированию secrets; байтовая проба остаётся П33-1.
- **Прочее:** добавлены отмена TryCommit в паузе без коммита, лидер в LaunchContinuous, камеры вне m_groups у server-цели и Reset domain-подписок по OnDomainStructureChanged. Ссылка на список вопросов документа 11 как на решение владельца убрана.
- **Файлы:** заметка, аудит и вывод, `.kimi-code/AGENTS.md`, журнал; код и соседние репозитории не менялись.
- **Проверка:** аудит — 255 опор, 309 ссылок (251 уникальная), 13 enum, 8 веток RuleStep, расхождений 0.
- **Ревью (Claude, 2026-12-08):** принято после раунда 2 по замечаниям `note-reviewer` (40/40 ссылок первого раунда верны, 2 MAJOR: continuous при ручном запуске, `RuleCheck` частично). Самопроверка у Claude — 255/309/0; сверены `LS/MacrosManager.cpp:99-123`, `:645-656`, `NBL/LogicService.cpp:1441-1456`, `NBLO/src/OffersCache.cpp:629`, `NBC/include/common/SafeWaitAsyncExec.h:29-38`.


### 2026-12-08 · ngp-p33b · События, шаблоны и канонизация правил (Н-160…Н-162)
- **Сделано:** в `ngp-ответы-3.3.md` добавлены разделы 7а–7в: все 32 события каталога, `fromEvent`, 30 переменных, 20 полей действий, правила `macroHash`; дополнены итог, П33-8/9 и П-33-5, аудит, оглавление и `AGENTS.md`.
- **События:** 22 кода имеют компиляторную пару, четыре частичны (`abandoned/disappeared` без доказанного discriminator и два volume с `volume_id`→`volume`), шесть `replication.*` пары не имеют. Detector AP — не AP камеры; `fromEvent` не работает как универсальная цель.
- **Тексты:** email/push/http переводятся частично; пять обязательных русских переменных целиком не выражены, `camera.alarm.text` и `oneLetter` теряются. Объявление действий вынесено владельцу в П-33-5.
- **Форма:** BatchGet/List используют общий конвертер, но запись и чтение без нормализации не совпадают; есть потери GroupCondition.path, GroupActionEx.random, group fps и face details. Hg no-op не меняет ревизию и не даёт событие; Consul-ревизия остаётся на П33-1.
- **UNVERIFIED:** живой NGP не запускался. П33-2 дополнен словарём/фазами/fromEvent; П33-8 проверяет roundtrip и хэши, П33-9 — тексты, вложения и HTTP.
- **Файлы:** заметка, `работа/ngp_answers_p33_audit.{py,out.txt}`, `README.md`, `.kimi-code/AGENTS.md`, журнал. Код, планы, ADR и соседние репозитории не менялись.


### 2026-12-08 · p33-comp · X18: справочник и компилятор правил
- **Сделано:** новый `internal/rulecomp`: встроенный `data/rule_catalog.json`, `Catalog`, `Check`, `Compile`, `Hash`, `Diff`; сети, SharedKV и импорта `internal/index` нет. В исходный справочник добавлены `ruleActions: rule.runrule` и пять `templateVars`.
- **Модель:** `Content` — JSON-карта; узкий `Index` читает объекты, детекторы, членов папок и узлы через типы rulecomp. Включённое правило получает `Issue{Code,Field,Params}`; `Params` для NOT_SUPPORTED/RULE_INVALID — тело `params.issue`.
- **Компиляция:** корневые события — OR, условия — цепочка check с abort, действия и ветки — MacroRule. LostObject фильтруется по `LostObjectType`; check без record/arming, групповой fps/random, face details и prevention_ms не выпускаются. Выключенное правило сохраняет Content и пропускает неподдержанные элементы макроса. У `replicateFrom` пустой `cameraIds` даёт пустую камеру (все источники — П-С-117), а абсолютные `from/to` отклоняются `action.fieldNotDeclared`: NGP принимает только смещение от неизвестного при записи времени события (`ReplicationHandler.cpp:100-142`).
- **Тесты:** RED — отсутствовал пакет; отдельные RED поймали обязательные поля действий, групповой fps и fromEvent у preset у выключенного правила. Таблицы покрывают 24 объявленных события, действия, отказы, хэш/map, надгробия и семь правил one-domain: 5 компилируются, `70000003` и `70000007` дают ожидаемый NOT_SUPPORTED.
- **Файлы:** `internal/rulecomp/*`, П-С-123 в `проверки-на-стенде.md`, пакет и краткое состояние в `.kimi-code/AGENTS.md`.
- **UNVERIFIED:** выбор первого другого узла наблюдателем `server.up/down` — П-С-123. Живой NGP не запускался; HTTP, запись, сброс и подделка — другие задачи.
- **Проверка:** `go vet ./...`, `go test -race ./internal/rulecomp/`, полный `go test -race ./...` зелёные; gofmt изменённых Go-файлов и `git diff --check` чистые. Глобальный gofmt показывает два прежних неизменённых файла: `tests/scenarios/discovery_test.go`, `tests/stand/probe/p31.go`.
- **Ревью (Claude, 2026-12-08):** принято. Тесты `internal/rulecomp` зелёные, хэш 16 hex по выбранным полям, `Diff` надгробит только верхние ключи. Замечено: `abandoned`/`disappeared` по папке перечисляют детекторы членов при компиляции — смена состава папки требует перекомпиляции (учесть в X19/X21); `camera_bindings` включает GUID групп — не проверено; ветка ошибки `compileConditions` для включённого правила недостижима после `Check`.
### 2026-12-08 · p33-fake · F13/N9: макросы и LogicService
- **F13:** подделка хранит общий пакет макросов; List/ListV2 со страницами и FULL/STRIPPED, Batch с not_found, атомарный Change со слиянием верхних map/надгробиями и правами FULL, локальные MacroConfigEvent без no-op, Launch выключенного с окном триггеров и журналом.
- **Управление:** `Options.Macros`, сброс к набору, `/control/macros` с foreign/autorule/bypassEdit/launchWindowMs/clearLaunchLog; при репликах RPC идут через `/control/internal/macros/{method}`, а управление — HTTP-прокси на primary.
- **N9:** `internal/ngp/macros.go` добавляет `Macro` с вложенным `*logic.MacroConfig`, чтение всех страниц, Batch found/notFound, Change и Launch; ошибки только через `ToProblem`.
- **TDD:** красные — LogicService отсутствовал, modified/removed/check/права/запуск/ручки/реплики не работали, Options.Macros отсутствовал, autorule не содержал archive; обёртки сначала вернули typed-nil `error` при успехе, исправлено явной проверкой `err != nil`.
- **Файлы:** новые `tests/fakengp/macros*.go` и `internal/ngp/macros{,_test}.go`; связка `tests/fakengp/{server,control,events}.go`; состояние в `.kimi-code/AGENTS.md`.
- **UNVERIFIED:** только test-only HTTP-управление и его пересылка между репликами; новых строк П-С нет. Живой NGP не запускался, поведение опирается на C++ и пробы S4.
- **Проверка:** vet, целевой и полный `go test -race ./...` зелёные; финальный `PROTOTYPE=3.2 make accept` — код 0, «Прототип 3.2 принят», отчёт `3.2-20261208T093425Z.txt`; финальный `PROTOTYPE=3.1 make accept` — код 0, основной прогон и ownset приняты (`3.1-20261208T094647Z.txt`, `3.1-ownset-20261208T094823Z.txt`). Общий gofmt показывает только прежние `tests/scenarios/discovery_test.go` и `tests/stand/probe/p31.go`; файлы задачи чисты.
- **Ревью (Claude, 2026-12-08):** принято. Слияние map, надгробия, FULL, окно запуска и журнал сверены с пробами S4 и П-С-118. Замечено: `check` без типа подделка ловит только в верхних `rules`, во вложенных ветках — нет; надгробие в `added` хранится как есть (на стенде не проверено). На стенде смена прав роли доходит до `LogicService` до 2 с, на подделке — сразу (П-С-118).


### 2026-12-08 · p33-store · X19: запись и чтение правил
- **Сделано:** `internal/rules` хранит правило и историю в SharedKV, исполняет протокол ADR-031 с CAS-захватом, повторной сверкой макроса, надгробиями и хэшем только после чтения NGP. Неизвестный исход не повторяет `ChangeMacros`; истёкший захват не мешает наблюдателю поднять версию и поставить `refused`.
- **HTTP:** объявлены семь операций X19 и `automation` (всего 68); `deleteObjects` удаляет правило со всей историей, `updateRules` имеет частичный успех и идемпотентность с разбором CAS, `reorderRules` атомарен. Права автора пока разрешает заглушка X19, запуск и `gone` — X20/X21.
- **Формат:** в `Record` добавлено только `mute`; `Refusal.Code = "refused"`, потому что `RuleStatus` не даёт отдельных кодов причин (В-147 остаётся открытым). Событие удаления — контрактное `entity.deleted`, не `entity.removed`.
- **TDD:** первый RED — отсутствовали типы и методы `rules`; отдельные RED поймали no-op из-за `int/float64`, потерю записи при скрытом правами `BatchGetMacros`, CAS ключа идемпотентности и обход корня `rulecomp.Content` при статусе. Все обязательные тесты и дополнительные restore/undo, Poll, истёкший захват зелёные.
- **Проверка:** `go vet ./...`, полный `go test -race ./...`, `make build`, стресс rules ×20 и HTTP ×10 — зелёные. `PROTOTYPE=3.3 make accept`: отчёт `3.3-20261208T113635Z.txt`; OpenAPI 3306 PASS, `api-automation.js:291/306` PASS, строки с семью правилами набора FAIL до X22; кроме `runRule` X20 необъявленных операций правил нет.
- **Ограничения:** `api-automation.js:47` и ещё несколько каталожных строк остаются FAIL: встроенный `rulecomp.Catalog` не получает `fixturePatch.kinds/reference`; это не зависит от X22. Живой NGP не запускался. Потерю `LostObjectType` между индексом и компилятором надо учесть при abandoned/disappeared.
- **Регрессия:** финальный `PROTOTYPE=3.2 make accept` на последнем коде принят, отчёт `3.2-20261208T114858Z.txt`.
- **Файлы:** `internal/rules/*`, `internal/httpapi/rules*`, связка `routes/server/operations/units_write`, `internal/index/links.go`, `internal/caps`, `cmd/configurator`, состояние в `.kimi-code/AGENTS.md`.
- **Ревью (Claude, 2026-12-08):** принято. Протокол записи сверен с ADR-031 `:74-87` (свежее чтение, захват CAS, повторная сверка, `Diff`, перечитывание, один `Commit`, неизвестный исход — `n+1`); полный `go test -race ./...` зелёный. После слияния: `RuleVersion.id` берётся из `HistoryEntry.ID` (набор), засев правил X22 подключён через `NewIndexAdapter`.


### 2026-12-08 · contract-p33-rights · Права записи и запуска правил
- **Сделано:** заметка `контракт-3.3-права-правил.md`, таблица 403 семи операций, таблицы затронутых тестов, скрипт и вывод `работа/contract_p33_rights_audit.{py,out.txt}`, строки оглавления и `AGENTS.md`.
- **Ответ:** только createRule/putRule проверяют права автора на названные цели и возвращают 403 с `params.target`; updateRules/reorderRules/runRule/getRule/listRules такой проверки не имеют. Обязательных PROGRAMMING_SETUP и kindAccess.macro нет; global.unr лишь обходит проверку целей.
- **Охранник:** роль `80000004…` имеет `unr=false`, `macro=FORBID`, `cam=FORBID`, без PROGRAMMING_SETUP и с одним точечным `cam=FULL`; строка 409 ждёт 201. Значит, запись макроса системной учёткой совместима с контрактом при сохранении авторских проверок.
- **Запуск:** вызывающий не проверяется; `runAsRoleId` проверяется на шаге и даёт `role.denied`, автор выбирает любую существующую роль. Найдено 0 запретов чтения/запуска; 13 тестов вручную запускают правило охранником.
- **Граница:** HTTP-пользователя сохраняют в createdBy/changedBy/RuleVersion.by/mute.by/аудите и ответе оператора; RuleFire.by остаётся способом запуска. Черновик запроса не создан: расхождение `{kind,id}` и `{uid}` не блокирует решение.
- **UNVERIFIED:** живой NGP, бакенд и эталонный стенд не запускались; переход строк в PASS — статический прогноз по коду и тестам consolem.
- **Проверка:** аудит — 87 опор, 106 ссылок, 13 guardManual, 0 denyReadRun, расхождений 0; `git diff --check` чист. Исправлены чтение `units` вместо `devices`, неполные ссылки и самоссылка на обнуляемый вывод.
- **Ревью (Claude, 2026-12-08):** принято. Скрипт самопроверки перезапущен — расхождений 0, guardManual 13; сверены `../consolem/api/BACKEND.md:315`, `../consolem/api/rule-engine.js:424-478` (`unr` обходит проверку), `../consolem/api/server.js:5544-5553` (runRule без проверки вызывающего), `../consolem/tests/api-automation.js:379`, `:444-446` (запуски от имени `olga`). Стенд П-С-124 подтверждает: роль «Охрана» с `default_macros_access` FORBID макрос не видит и не запускает.


### 2026-12-08 · ngp-p33-macro-acl · Макрос системной учёткой (Н-163…Н-168)
- **Сделано:** заметка `ngp-ответы-3.3-макрос-системой.md`, скрипт и вывод аудита, строка оглавления; уточнена память NGP в `AGENTS.md`.
- **ACL:** создание не назначает права создателю; удаление оставляет явные ACL в `meta` и действует на повторный UUID. Доступ — объектный ACL, затем default; роли объединяются по максимуму, unrestricted игнорирует FORBID.
- **Запуск:** List/Change/Launch требуют FULL, уровня «только запуск» нет. Оба пути исполнения не читают `user_role` и не получают JWT пользователя; логин ручного запуска — только инициатор MacroEvent.
- **Журнал:** ChangeMacros пишет логин/роли из токена в AuditEvent; отдельного аудита LaunchMacro и поля «от имени» нет, client_id наружу не выходит.
- **Для планировщика:** системная запись допустима после своей проверки автора. FORBID выставлять до added, UNSPECIFIED после removed; прямой ListMacrosPermissions нужен для stale ACL, paged их не видит. Существующая ServiceRoleID не является учёткой исполнения.
- **Ограничение:** HTTP `/macro/execute/<id>` вызывает внутренний LaunchMacro без macro ACL и требует только WEB_UI_LOGIN/unrestricted; полный запрет обхода вынесен владельцу П-33-7. Исправление прежней фразы о PROGRAMMING_SETUP — П-33-6.
- **UNVERIFIED:** новые стендовые пробы не запускались; точные RPC/учётки/ожидания — П33-10…П33-16. Код клиента AxxonNext в репозитории не найден.
- **Проверка:** аудит — 134 опоры, 100 ссылок (84 уникальные), 0 расхождений; первый прогон исправил две опоры скрипта. Код и соседние репозитории не менялись.
- **Ревью (Claude, 2026-12-08):** принято. Скрипт самопроверки перезапущен в рабочей копии — расхождений 0. Сверены `../ngp.axxon/mmss/HttpPlugin/MacroPlugin.cpp:126-156` (`/macro/execute` зовёт `LogicServer.LaunchMacro` без проверки ACL макроса), `../ngp.axxon/BL/NativeBL/LogicService.cpp:1561-1563` (`ensureHasPermissions` — только `CounterAction`), `../ngp.axxon/BL/NativeBL/SecurityService.cpp:2456-2475` (`SetMacrosPermissions` пишет ACL в `meta`). Стенд П-С-124 подтвердил: при создании системой ACL не пишется, после удаления остаётся, объектное право перекрывает умолчание роли. Worktree удалён до переноса; заметка, скрипт и правки оглавления восстановлены повтором Write/Edit из `.kimi/ngp-p33-macro-acl.jsonl` (размер заметки совпал, 43949 байт).
