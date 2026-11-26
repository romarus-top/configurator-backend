# Волна В2 кластера В: поддельный NGP — SharedKV, Probe, состояния томов

**Цель:** поддельный NGP (`tests/fakengp/`) отвечает как стенд в четырёх находках: К1-1, К1-2 (SharedKV), З3-4 (`Probe`), Л-2 (состояния томов и окно `INVALID_ARGUMENT` после создания хранилища). Бакенд не меняется.

**Файлы:**
- Что исправить и как ведёт себя стенд — таблица `docs/plans/С-кластер-В.md:41-48`; решения — `docs/plans/С-кластер-В.md:72-74` (К1-1, К1-2, З3-4, Л-2 в подделке); тесты — `docs/plans/С-кластер-В.md:85-88`.
- Код: `tests/fakengp/sharedkv.go:68-215` (`Commit`, `commitLocal`), `tests/fakengp/discovery.go:1-48` (`Probe`), `tests/fakengp/archive.go:1-101` (`FormatVolumes`, `GetVolumesState`), `tests/fakengp/volume.go`, `tests/fakengp/server.go:51-120` (`Options`), `tests/fakengp/control.go:40-60`, `:160-170`, `:400-410` (`formatDuration`).
- Вывод стенда для Л-2: `docs/dev-notes/работа/stand_lic_volumes.out.txt:32-37`, `:102-108`.
- Ревизия `0.0.0.0.0` — константа `zeroSharedKVRevision` в `sharedkv.go`.

**Ограничения:**
- Файлы `tests/fakengp/create.go`, `tests/fakengp/change.go` параллельно правит другая волна (В1). В `create.go` разрешено только добавить по одной строке-вызову сразу после `s.store.Volumes = append(...)` (`create.go:318`) и после добавления хранилища в `addStorageLocked` (`create.go:224-257`), чтобы запомнить время создания тома и хранилища. Логику — в `archive.go` или `volume.go`. Больше ничего в `create.go` и `change.go` не трогать.
- Код бакенда (`internal/`, `cmd/`) не менять. Если тест бакенда падает из-за новой формы ответа подделки — не чинить, а описать в отчёте: тест, причина, что предлагаешь.
- `Options.StorageResolveDelay` по умолчанию 0: остальные тесты не должны замедлиться.
- Каждое правило подделки — с комментарием-ссылкой на находку и вывод стенда или код NGP (`../ngp.axxon/...:строка`).

**Подзадачи:**
1. К1-1: `Commit` с пустым значением в `set` удаляет существующий ключ (событие `REMOVED`) или ничего не делает, если ключа нет. `updated` такого ключа: `0.0.0.0.0` при создании, ревизия из запроса при перезаписи (`../ngp.axxon/CIS/InfraServer/ConfigBackendConsul.cpp:66-71`). — приёмка: тест — пустое значение не создаёт ключ (чтение — нет ключа), удаляет существующий, `updated` — как описано.
2. К1-2: `removed` существующего ключа не попадает в `updated` (сейчас `sharedkv.go:200-206` кладёт). — приёмка: тест — `removed` даёт пустой `updated`, ключ удалён, событие `REMOVED` есть.
3. З3-4: `Probe` с неизвестным brand, с пустым brand без суффикса в `connection_info` и адресом без устройства — `status.Error(codes.Internal, …)`. Известный brand с устройством — как сейчас. — приёмка: тест на три случая; `go test ./internal/opstep/` зелёный (шаг `probe` уже переводит ошибку в `probeFailed`, `internal/opstep/action.go:50-55`).
4. Л-2: новый block-том и том после `FormatVolumes` — `UNMOUNTED` с `progress=100` на время `formatDuration` (как сейчас для форматирования), затем `MOUNTED`; `FORMATTING` подделка больше не отдаёт. Новое хранилище первые `Options.StorageResolveDelay` отвечает в `GetVolumesState` `codes.InvalidArgument` с текстом `Can't resolve reference to <uid>/MultimediaStorage`. — приёмка: тесты подделки на оба окна; тесты бакенда, что ждут готовности тома после форматирования (`grep -rn FORMATTING internal/ tests/`), зелёные или описаны в отчёте.

**Приёмка:**
- Все четыре подзадачи — с тестами в `tests/fakengp/`.
- `go vet ./...` и `go test ./...` зелёные, кроме тестов, описанных в отчёте с причиной.
- Известные нестабильные тесты (`TestControlEventsBreakRefusesUntilPauseEnds`, `TestCreateStorageUnknownOutcomeFindsByColor`, `TestRetriesOnlyDialErrors`) — перезапусти отдельно, прежде чем считать падение своим.

**Проверка:** `go vet ./... && go test ./tests/fakengp/ ./internal/opstep/ ./internal/httpapi/ ./internal/ngp/ && go test ./...`
