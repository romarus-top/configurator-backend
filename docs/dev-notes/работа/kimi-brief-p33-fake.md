# 3.3, волна 1: поддельный NGP (макросы, `LogicService`) и обёртки адаптера — F13 → N9

**Цель:** поддельный NGP (`tests/fakengp/`, `cmd/fakengp/`) хранит пакет макросов NGP и отвечает на RPC `LogicService` (`ListMacros`, `ListMacrosV2`, `BatchGetMacros`, `ChangeMacros`, `LaunchMacro`) так, как NGP на стенде: слияние по ключам, надгробия, окно запуска, права `MACROS_ACCESS_FULL`. Адаптер `internal/ngp` получает обёртки этих RPC. Бакенд вне `internal/ngp` не меняется: компилятор (X18), `internal/rules` (X19) и сброс (X22) делают другие задачи.

**Файлы — что читать (диапазонами):**
- План: контракты между задачами `docs/plans/3.3-правила.md:241-246`, карточка F13 — `:298-304`, архитектура (хранение, видимость, сброс) — `:108-158`.
- Поведение стенда (важнее кода, где расходятся): `docs/dev-notes/стенд-3.3-пробы.md:34-54` (результаты проб и «что значит для F13»); выводы проб — `docs/dev-notes/работа/stand_p33_*.out.txt`; код пробы — `tests/stand/probe/p33.go`.
- Поведение NGP по коду: `docs/dev-notes/ngp-ответы-3.3.md:143-218` (пакет, ревизия, no-op, `MacroConfigEvent`), `:219-262` (выключенный макрос, ручной запуск), `:263-338` (`LaunchMacro`, `MacroEvent`), `:359-398` (права FULL по каждому RPC), `:399-445` (автоправила записи по движению, узлы, `ListMacros` при недоступном узле), `:588-638` (канонизация чтения, no-op). Сокращения (`NBL`, `LS`, `P`) — `docs/dev-notes/ngp-ответы-3.3.md:1-10`.
- Протокол записи, ради которого всё это (что подделка должна дать проверить): `docs/adr/031-rules-as-ngp-macros/031-rules-as-ngp-macros.md:65-86`.
- Proto: `gen/ngp/axxonsoft/bl/logic/LogicService.pb.go`, `LogicService_grpc.pb.go`; исходник — `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:519-524`, `Macro.proto:801-812`.
- Код подделки: `tests/fakengp/server.go:405-435` (регистрация служб), `tests/fakengp/security_permissions.go:340-370` (права макросов `SetMacrosPermissions`, `role.Macros`, `DefaultMacrosAccess`), `tests/fakengp/security_effective.go` (вычисление прав вызывающего — образец для FULL), `tests/fakengp/control.go:75-140`, `:395-445` (ручки и пересылка `primary` при `/control/replicas`), `tests/fakengp/security_replica.go` (как состояние безопасности живёт у `primary`), `tests/fakengp/fixture.go` (загрузка набора), `tests/fakengp/events.go` (события).
- Код адаптера (образцы обёрток): `internal/ngp/permissions.go`, `internal/ngp/groups.go`, `internal/ngp/errors.go` (`ToProblem`).

**Ограничения:**
- Каждое правило подделки — с комментарием-ссылкой на код NGP (`../ngp.axxon/...:строка`) или вывод стенда (`docs/dev-notes/стенд-3.3-пробы.md:строка`, `docs/dev-notes/работа/stand_p33_*.out.txt:строка`). Где нет ни того, ни другого — `UNVERIFIED` и строка в `docs/dev-notes/проверки-на-стенде.md` (последняя сейчас П-С-122, `:313`).
- Контрактные проверки (права автора на цели, справочник, `RULE_INVALID`) подделка **не** делает: NGP их не делает (`ngp-ответы-3.3.md:378-394`). Макрос с FULL проходит даже при запрете на его камеры.
- Ревизию пакета наружу не отдавать: в ответах NGP её нет.
- Пакет макросов — общий для узлов подделки и для двух экземпляров: при `/control/replicas` он живёт у `primary`, вторая подделка пересылает чтение и запись через `/control/internal/...`, как безопасность.
- Обёртки адаптера не переводят ошибки NGP в коды контракта: отказ — как есть через `ToProblem`; `Macro` — обёртка `logic.MacroConfig` без перевода полей.
- Прежнее поведение не ломать. Код бакенда вне `internal/ngp` не трогать. Падает тест бакенда из-за подделки — не чинить, описать в отчёте: тест, причина, предложение.

**Подзадачи:**

1. **F13а. Пакет и чтение.** Хранилище `MacroConfig` по `guid`; `ListMacros` (страницы `page_size`/`page_token`, вид `STRIPPED`/`FULL` как в proto) и `ListMacrosV2` (поток) без fanout по узлам; `BatchGetMacros` — отсутствующий или без FULL — в `not_found_macros`, а не отказ на весь запрос. Чтение возвращает детерминированную форму: два чтения подряд дают побайтно одинаковый `proto.MarshalOptions{Deterministic: true}` (на стенде прочитанная форма стабильна, П-С-113). — приёмка: `TestListMacrosPaged`, `TestBatchGetNotFoundAndNoAccess`, `TestReadFormStable`.

2. **F13б. `ChangeMacros`.** По `стенд-3.3-пробы.md:51` и `ngp-ответы-3.3.md:143-190`:
   - `modified` сливает верхние map `rules` и `conditions` по ключам: ключ без нового значения остаётся, пустая map ничего не удаляет, значение ключа заменяется целиком вместе с вложенными map; надгробие (`MacroRule{}` / `MacroCondition{}` без типа) удаляет ключ; `camera_bindings` заменяется целиком; остальные поля (`name`, `mode` …) — заменяются;
   - `modified` несуществующего — создаёт; `added` существующего — заменяет; `removed` несуществующего — `InvalidArgument` на весь запрос, ничего не записано; макрос без `mode` — `Internal`; шаг `MacroCheckRule` без `record` и без `arming` — `Internal "Operation failed"` (на стенде — падение NativeBL, П-С-120; подделка не падает);
   - права по `ngp-ответы-3.3.md:365-376`: `modified`/`removed` без FULL — `NOT_FOUND`, `added` без FULL на новый UUID — `PERMISSION_DENIED` (объектное право UUID, иначе `default_macros_access`; unrestricted — FULL);
   - событие о смене пакета — как подделка шлёт события смены конфигурации сейчас; если `MacroConfigEvent` не моделируется, — `UNVERIFIED` и причина в отчёте.
   — приёмка: `TestChangeMacrosMapKeys`, `TestChangeMacrosRemoveKey`, `TestChangeMacrosEmptyMapKeepsKeys`, `TestChangeMacrosRemovedUnknownInvalidArgument`, `TestChangeMacrosCheckWithoutTypeInternal`, `TestMacrosAccessFull`.

3. **F13в. `LaunchMacro`.** Ответ `{}`; запуск пишется в журнал подделки (`guid`, логин инициатора, время) — для проверки в тестах бакенда; выключенный макрос запускается (П-С-115); несуществующий — `Internal "Operation failed"`; новый или изменённый макрос до «появления в триггерах» — тоже `Internal "Operation failed"`: окно задаётся ручкой, по умолчанию 0 (на стенде 26–29 мс, П-С-116); без FULL — `PERMISSION_DENIED`. — приёмка: `TestLaunchDisabledMacro`, `TestLaunchBeforeTriggersInternal`, `TestLaunchUnknownInternal`, `TestLaunchNoAccessDenied`.

4. **F13г. Ручки и загрузка.** `/control/macros`: `GET` — макросы пакета (полные, для проверки) и журнал запусков; `POST` — `{bypassEdit?: {guid, macro}}` (правка мимо бакенда, как внешний клиент — с событием), `{foreign?: macro}` (чужой макрос — без метаданных бакенда), `{autorule?: {cameraRef}}` (автоправило записи по движению — форма по `ngp-ответы-3.3.md:405-420`), `{launchWindowMs?: N}`, `{clearLaunchLog?: true}`. Загрузка макросов набора — Go-вход (`Options.Macros []*logic.MacroConfig` или метод `LoadMacros`), который заполнит X22 компилятором; `/control/reset` возвращает пакет к загруженному набору, чужие и автоправила, заведённые ручкой, сбрасывает. — приёмка: `TestControlMacrosForeignAndAutorule`, `TestControlMacrosBypassEdit`, `TestResetRestoresLoadedMacros`, тест на двух экземплярах подделки (`ChangeMacros` на одном виден `BatchGetMacros` на другом).

5. **N9. Адаптер.** В `internal/ngp` по `docs/plans/3.3-правила.md:243`: `ListMacros(ctx) ([]Macro, error)` — все страницы, `BatchGetMacros(ctx, ids) (found []Macro, notFound []string, error)`, `ChangeMacros(ctx, added, modified []Macro, removed []string) error`, `LaunchMacro(ctx, id) error`; `Macro` — обёртка `*logic.MacroConfig`. Вызов от имени сессии пользователя и от учётки бакенда — как у существующих обёрток. — приёмка: по тесту на каждую обёртку против подделки F13; тест страниц `ListMacros`; тест `notFound` у `BatchGetMacros`.

**Приёмка:**
- Все подзадачи — с тестами, названными выше (имена можно уточнить, смысл — нет).
- `go vet ./...` и `go test -race ./...` зелёные, кроме тестов, описанных в отчёте с причиной. Известные нестабильные тесты (`TestControlEventsBreakRefusesUntilPauseEnds`, `TestCreateStorageUnknownOutcomeFindsByColor`, `TestRetriesOnlyDialErrors`, `TestFinishSingleOutlastsRivalHistoryWrites`, `TestHolderLostStopped`, `TestWaitsResolveKeepsLeaseAndCapture`) — перезапусти отдельно, прежде чем считать падение своим.
- `PROTOTYPE=3.2 make accept` — «Прототип 3.2 принят»; `PROTOTYPE=3.1 make accept` — «Прототип 3.1 принят».
- В отчёте — таблица «правило подделки → ссылка на код NGP или стенд / `UNVERIFIED`» и список добавленных строк П-С.

**Проверка:** `go vet ./... && go test -race ./tests/fakengp/ ./internal/ngp/ ./cmd/fakengp/ && go test -race ./... && PROTOTYPE=3.2 make accept && PROTOTYPE=3.1 make accept`
