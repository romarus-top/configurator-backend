# 3.1, волна 2: сервер 1.4 — `internal/serverinfo`: свойства, `setLogLevel`, `probe` сервера (X12)

**Цель:** карточка и строка индекса сервера (`vms.server/1` 1.4) отдают `version`, `clientVersion`, `driversPackVersion`, `detectorPackVersion`, `hostname`, `state`, `stateText`, `logLevel` из NGP; команда `setLogLevel` меняет уровень журнала узла с контрольным чтением; команда `probe` сервера (unit и kind) проверяет список адресов через `GetSelfInfo` и отдаёт статусы `in-domain`/`found`/`dead`. Сейчас `probe` сервера разбирается как `probe` камеры (422 «Нужны ip, port и vendor») — красный прогон A9.

**Файлы — что читать (диапазонами):**
- План: правила и контракты `docs/plans/3.1-домены-и-поиск.md:204-213` (контракт `serverinfo` — `:212`), сервер 1.4 — `:122-128`, карточка X12 — `:301-305`. Решения владельца В-118…В-120 — `docs/plans/передача.md:105-107`.
- Контракт: `docs/dev-notes/контракт-3.1-домены-и-поиск.md:207-218`, WebUI — `:237-244`. Каталог видов (уже 1.4, править не нужно): `internal/kinds/data/kinds.json:260-400` (свойства и команды сервера). Профиль — `../consolem/api/profiles/vms.server.json`; тесты — `../consolem/tests/api-domains.js:211-235`, `:560-600`.
- Поведение NGP: `docs/dev-notes/ngp-ответы-3.1.md:216-267`; стенд — `docs/dev-notes/стенд-3.1-пробы.md:75-98`.
- Адаптер (готов, N7): `internal/ngp/server_p31.go:18-66` (`HostPlatformInfo`, `LogLevels`, `SetLogLevel`), `internal/ngp/node_dialer.go:15-110` (`NodeDialer`, `SelfInfoAt` с пределом 1,5 с; тестовый набор номера — цель в `x-fakengp-target`), `internal/ngp/nodes.go` (`EnumerateNodes`, `free_nodes`, `grpc_endpoints`).
- Поддельный NGP (готов, F10): `GetHostPlatformInfo`, `Get/SetLogLevel` с задержкой применения, `GetSelfInfo` по цели (`grep -n 'x-fakengp-target\|GetHostPlatformInfo\|LogLevel' tests/fakengp/*.go`).
- Отображение и индекс сервера: `internal/httpapi/unitrender.go:30-75`, `internal/index/build.go:60-100`; правка свойств — `internal/httpapi/patch.go`, `internal/unitpatch/`.
- Команды: `internal/httpapi/units_write.go:1100-1300` (`runUnitAction`, `runKindAction`, `probeNode`, `actionOperation`, `probeParams` — сейчас всё для камеры), шаг команды — `internal/opstep/action.go:30-170`.
- Настройки бакенда — `internal/config/`.

**Ограничения:**
- Новый пакет `internal/serverinfo` с интерфейсом плана `:212` (`Props`, `SetLogLevel`, `Probe`). В общих файлах (`internal/httpapi/routes.go`, `internal/httpapi/server.go`, `cmd/configurator/main.go`) — только минимальные строки подключения одним блоком: параллельно другая сессия Kimi (X10) правит те же файлы, конфликты слияния разрешает Claude.
- `probe` камеры не ломать: разбор по виду объекта (`server` против `camera`), тесты камеры остаются зелёными.
- `clientVersion` = `version` (В-118); из журналов только `logLevel` и `setLogLevel` (В-119); `create` сервера по адресу не делать (В-120). `state`: `STARTED` → `active`, `STOPPED` → `stopped`, прочее → `noLink`; `starting` не выдавать. `logLevel` `ERR`/`WARNING` → `ERROR`/`WARN`.
- Платформу узла кэшировать: у узла без связи — последние прочитанные значения, у ни разу не прочитанного — пустые строки. Чтение платформы не должно задерживать `GET /units` на каждом запросе — читай при сборке/обновлении индекса или в фоне; решение и причину опиши в отчёте.
- `PATCH` свойств 1.4 (все только для чтения) — 422 с `field` `/properties/<поле>`. `setLogLevel` с неверным уровнем — 422 на `/params/level`; контрольное чтение до 2 с; новая версия объекта — по ADR-008 (`docs/adr/008-*`).
- `probe`: адреса параллельно (до 64), предел 1,5 с на адрес; больше `ipScanMax` (настройка, по умолчанию 1024) — `422 IP_RANGE_TOO_LARGE`; домен совпал — `in-domain` и uid сервера; свободный узел (на стенде отвечает `invalid auth token`, П-С-85) — `found` и uid из `free_nodes` при совпадении адреса; ошибка соединения — `dead`. Форму ответа сверь с профилем и тестом `api-domains.js:211-227`.
- `internal/ngp` правь только при необходимости и опиши в отчёте. Поддельный NGP — не меняй без нужды; правило — со ссылкой на код NGP или стенд, иначе `UNVERIFIED` и строка в `docs/dev-notes/проверки-на-стенде.md`.
- Манифест приёмки не меняй.

**Подзадачи:**
1. **Свойства 1.4.** Кэш платформы узла, `state`, `stateText`, `logLevel` в индексе и карточке; 422 на правку. — приёмка: `TestServerPropsFromPlatform`, `TestServerStateMapping`, тест 422 на `PATCH`.
2. **`setLogLevel`.** Вызов `SetLogLevel`, контрольное чтение, новая версия, 422 на уровень. — приёмка: `TestSetLogLevelControlRead`.
3. **`probe` сервера** для `runUnitAction` и `runKindAction`. — приёмка: `TestProbeStatuses` (все три статуса), `TestProbeTooMany422`, тест камеры `probe` не сломан.

**Приёмка:**
- Тесты подзадач (имена можно уточнить, смысл — нет); `go vet ./...` и `go test -race ./...` зелёные. Известные нестабильные тесты (`TestControlEventsBreakRefusesUntilPauseEnds`, `TestCreateStorageUnknownOutcomeFindsByColor`, `TestRetriesOnlyDialErrors`) перезапусти отдельно, прежде чем считать падение своим.
- `PROTOTYPE=3.1 make accept`: строки `api-domains.js:211`, `:575` — PASS; нарушения «`probe` сервера 422» и «нет `version` сервера» ушли. Прочие нарушения 3.1 (X10, X11, X13) — не твои, перечисли в отчёте.
- `PROTOTYPE=2.1 make accept` — «принят» или в отчёте: какие строки 2.1 открылись/упали и почему (строка `api-domains.js:575` записана в `known_fail` 2.1 до 3.1 — её PASS ожидаем).
- В отчёте: таблица «поле/правило → ссылка на план, ответы NGP или стенд»; что осталось открытым.

**Проверка:** `go vet ./... && go test -race ./internal/serverinfo/ ./internal/httpapi/ ./internal/opstep/ && go test -race ./... && PROTOTYPE=3.1 make accept; PROTOTYPE=2.1 make accept`
