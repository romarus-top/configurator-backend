# 3.1, волна 2: поиск устройств — `internal/discovery`, три операции HTTP, `candidateId` в `createUnits`, сброс (X10)

**Цель:** бакенд реализует ADR-029 целиком: документ поиска домена в SharedKV, аренда владельца хода, чтение хода узлов прямым соединением, остановка с ожиданием `INTERRUPTED`, перехват после пропажи владельца, события `discovery.progress`/`discovery.finished` ровно один раз на всех экземплярах. Операции `getDiscovery`, `startDiscovery`, `stopDiscovery` объявлены в `capabilities` и работают; `createUnits` принимает `candidateId` и снимает находку; `/test/reset` удаляет документы поиска.

**Файлы — что читать (диапазонами):**
- План: правила и контракты `docs/plans/3.1-домены-и-поиск.md:204-213`, архитектура поиска `:101-112`, карточка X10 — `:289-294`. Сокращения `NBL`, `DI3` — `:13`.
- ADR-029: `docs/adr/029-device-discovery/029-device-discovery.md:61-137` (документ, запуск, ход, события, остановка, пропажа владельца, находки, перезапуск, подтверждение). Предел ответа `DELETE` — 10 с (В-122).
- Решения владельца по поиску: `docs/plans/передача.md:100` (П-31-1), `:108` (В-121).
- Контракт операций: `docs/dev-notes/контракт-3.1-домены-и-поиск.md:136-177` (getDiscovery, startDiscovery, stopDiscovery), WebUI — `:229-236`; категории и поля находки — `docs/dev-notes/ngp-ответы-3.1.md:422-522`. Схемы — `../consolem/api/openapi.json` (операции `getDiscovery`, `startDiscovery`, `stopDiscovery`, `createUnits`, события `discovery.*`); поведение мок-сервера — `grep -n discovery ../consolem/api/server.js`; тесты — `../consolem/tests/api-read.js:155`, `../consolem/tests/api-devices.js:202`, `:228`.
- Стенд (почему прямое соединение и ожидание): `docs/dev-notes/стенд-3.1-пробы.md:37-64`.
- Адаптер (готов, N7): `internal/ngp/discovery.go:28-140` (`DiscoverNode`, `DiscoveryProgress`, `DeviceModel`), `internal/ngp/node_dialer.go:15-110` (`connForNode`, кэш соединений), `internal/ngp/nodes.go` (`EnumerateNodes`, `grpc_endpoints`).
- Поддельный NGP (готов, F9): `tests/fakengp/discovery_progress.go`, `tests/fakengp/discovery_replica.go`, ручка `/control/discovery` (`grep -n 'control/discovery' tests/fakengp/control.go`).
- Образец SharedKV-документа с владельцем и событиями по разнице документа: `internal/exports/store.go`, `internal/exports/poll.go`, `internal/exports/service.go`; публикация в поток — `internal/sse/hub.go:113-160`; подключение сервиса — `internal/httpapi/export.go:18-60`, `cmd/configurator/main.go:80-100`, `internal/httpapi/server.go:50-90`, `internal/httpapi/routes.go:20-62`.
- `createUnits`: `internal/unitcreate/check.go:15-25`, `:220-232` (сейчас `candidateId` отклоняется), создание — `internal/opstep/creation.go`.
- Сброс: `internal/standreset/kv.go:116-206` (что чистится под `configurator/`), `:244-300` (разбор наложения).
- Пространство UUID v5 (ADR-015): `grep -rn 'uuid.NewSHA1\|NewSHA1' internal/unitid internal/extid`.

**Ограничения:**
- Новый пакет `internal/discovery` с интерфейсом по плану `:211` (`Get`, `Start`, `Stop`, `Take`, `CandidateID`); HTTP — в новом файле `internal/httpapi/discovery.go`. В общих файлах (`internal/httpapi/routes.go`, `internal/httpapi/server.go`, `cmd/configurator/main.go`) — только минимальные строки подключения одним блоком: параллельно другая сессия Kimi (X12) правит те же файлы, конфликты слияния разрешает Claude.
- `internal/ngp` правь только при необходимости и опиши в отчёте. Открытый вопрос передачи: `connForNode` (`internal/ngp/node_dialer.go:66`) при узле без `grpc_endpoints` отдаёт голую ошибку — реши здесь (Problem `UPSTREAM_UNAVAILABLE` или эквивалент через `ToProblem`), с тестом.
- Поддельный NGP не меняй без нужды; если нужно — правило со ссылкой на код NGP или стенд, иначе `UNVERIFIED` и строка в `docs/dev-notes/проверки-на-стенде.md`.
- Ход читает только владелец аренды; `GET` отвечает из документа и NGP не трогает. `409 BUSY` при `state: searching` выдаёт бакенд. Находку `id` — UUID v5 от узла и MAC (без MAC — узел, IP, порт).
- Категории, `support`, `name`, `type`, процент — карточка X10 плана `:291`.
- Тайминги (аренда 10 с, пауза перед контрольным потоком ~3,5 с, предел `DELETE` 10 с, свой предел зависшего поиска 45 с) — в `Options` с тестовыми значениями; тесты не должны замедлить `go test ./...` больше чем на ~3 с.
- Не меняй манифест приёмки и каталог видов (`internal/kinds/data/kinds.json`), если не нужно для объявления `capabilities` — нужно, опиши в отчёте.

**Подзадачи:**
1. **Документ и аренда.** Тип документа, ключ `configurator/discovery/<uid домена>`, CAS-запись, аренда `{holder, gen, expires}`, флаг `stopRequested`, находки упорядочены, снятые находки отмечены. — приёмка: `TestStartBusyWhileSearching`, `TestCandidateIDStable`.
2. **Владелец хода.** Потоки `DiscoveryProgress` по узлам области, слияние находок, `done` по концу всех узлов, свой предел 45 с; продление и перехват аренды; новый владелец после пропажи прежнего — `stopped`. — приёмка: `TestHolderLostStopped`.
3. **Остановка.** `DELETE` ставит `stopRequested`, владелец закрывает потоки, через ~3,5 с контрольный поток: `INTERRUPTED` → `stopped`, 200 и `discovery.finished`; `RUNNING` до 10 с → `409 BUSY`, `params.reason: "otherClient"`; 404 без документа, 422 без профиля. — приёмка: `TestStopWaitsInterrupted`, `TestStopOtherClient409` (ручка подделки «другой читатель»).
4. **События.** `discovery.progress` на новую находку и одно `discovery.finished` на каждом экземпляре, остальные экземпляры — по разнице документа (образец `internal/exports/poll.go`). — приёмка: `TestEventsOnceAcrossInstances`.
5. **HTTP.** `getDiscovery` (страницы, `INVALID_CURSOR`, `limit` 1–1000), `startDiscovery` (тело, `serverId`, `category`, 202 с находками до ответа), `stopDiscovery`; объявление операций и `vms.discovery/1` в `capabilities` (сейчас их нет — красный прогон A9). — приёмка: тесты обработчиков на коды ответа из контракта.
6. **`candidateId` в `createUnits`.** Принимать, проверять существование находки (неизвестная — отказ строки по контракту), снять находку в документе после успешного создания, MAC из находки в свойства камеры. — приёмка: `TestTakeCandidateRemovesAndSetsMAC`.
7. **Сброс.** `/test/reset` удаляет документы поиска (проверь, что очистка `configurator/` их уже покрывает; иначе добавь), состояние владельца на экземплярах сбрасывается. — приёмка: тест сброса.

**Приёмка:**
- Тесты подзадач (имена можно уточнить, смысл — нет); `go vet ./...` и `go test -race ./...` зелёные. Известные нестабильные тесты (`TestControlEventsBreakRefusesUntilPauseEnds`, `TestCreateStorageUnknownOutcomeFindsByColor`, `TestRetriesOnlyDialErrors`) перезапусти отдельно, прежде чем считать падение своим.
- `PROTOTYPE=3.1 make accept`: строки `api-read.js:155`, `api-devices.js:202`, `:228` — PASS; нарушения «нет операций поиска в `capabilities`» ушли. Прочие нарушения 3.1 (X11, X12, X13) — не твои, перечисли в отчёте.
- `PROTOTYPE=2.1 make accept` — «принят».
- В отчёте: где отступил от ADR-029 и почему; таблица «правило → ссылка на ADR/план/код NGP»; что осталось открытым.

**Проверка:** `go vet ./... && go test -race ./internal/discovery/ ./internal/httpapi/ ./internal/unitcreate/ && go test -race ./... && PROTOTYPE=3.1 make accept; PROTOTYPE=2.1 make accept`
