# 3.3, волна 1: `internal/rulecomp` — справочник среза, проверка правила, компиляция в макрос NGP, хэш — X18

**Цель:** новый пакет `internal/rulecomp` без сети и SharedKV. Он отдаёт справочник правил среза 3.3 одним источником для `/reference`, `/kinds` и проверки, проверяет `RuleContent` с кодами контракта, компилирует правило в `logic.MacroConfig` по таблице перевода и считает хэш макроса. Подключение к `/reference` и `/kinds` (X23), запись (X19) и сброс (X22) делают другие задачи — их не трогать.

**Файлы — что читать (диапазонами):**
- План: таблица перевода и поля без пары — `docs/plans/3.3-правила.md:61-96`; архитектура и хранение — `:108-133`; контракт пакета — `:244`; карточка X18 — `:305-310`.
- Справочник среза (источник истины для `Catalog()`): `docs/dev-notes/работа/p33_rule_catalog.json` (ключи `reference`, `kinds`). Скопируй его в пакет (`internal/rulecomp/data/`, `embed`); если в нём нет элемента из таблицы плана `:61-81` (например `ruleActions` с `rule.runrule` или `templateVars` с пятью переменными) — допиши в копию и отметь в отчёте.
- Коды ответов: `docs/dev-notes/контракт-3.3-правила.md:295-309` (`RULE_INVALID` против `NOT_SUPPORTED`), схемы элементов — `:321-336`.
- Перевод в NGP: `docs/dev-notes/ngp-ответы-3.3.md:38-132` (общая таблица, конкретные действия, обратное чтение), `:446-515` (коды событий Н-160, `fromEvent`), `:588-638` (канонизация, поля, которые нельзя выпускать). Сокращения — `:1-10`.
- Стенд: `docs/dev-notes/стенд-3.3-пробы.md:34-54` (П-С-113 надгробия, П-С-114, П-С-120).
- Хэш и протокол записи: `docs/adr/031-rules-as-ngp-macros/031-rules-as-ngp-macros.md:65-86`.
- Proto макроса: `gen/ngp/axxonsoft/bl/logic/LogicService.pb.go` (`MacroConfig`, `MacroMode`, `MacroCondition`, `MacroRule`, `MacroCheckRule` …); исходник `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto`.
- Правила набора для тестов: `../consolem/api/fixtures/one-domain.json:24615-25070` (`rules`, семь правил); схема `RuleContent` — `../consolem/api/openapi.json` (найди `"RuleContent"` через `grep -n`).
- Индекс бакенда (что есть для `idx`): `internal/index/build.go:640-710` (`ByNGP`, `StreamByAP`, `Get`), `internal/index/fresh.go:65` (`DeviceCameras`); как индекс хранит детекторы и папки — найди сам, но в пакет индекс не импортируй.

**Ограничения:**
- Контракт пакета: `Catalog()`, `Check(content, enabled, idx) []Issue`, `Compile(ruleID, content, idx) (*logic.MacroConfig, error)`, `Hash(*logic.MacroConfig) string`, `Diff(old, new *logic.MacroConfig) *logic.MacroConfig` (полный новый макрос плюс надгробия ключей прежнего). `idx` — интерфейс, объяви его в пакете: AP камеры и устройства, AP детекторов камеры с их типом и `LostObjectType`, GUID группы папки и её члены, узлы домена. Тесты — на поддельном `idx`.
- `Issue` несёт `Code` (`NOT_SUPPORTED`, `RULE_INVALID`, `VALIDATION_FAILED`), `Field` и `Params` (`issue.code` по контракту — `trigger.notDeclared`, `rule.featureNotDeclared`, `rule.noAction`, `control.sec` …). Включённое правило вне справочника — `NOT_SUPPORTED`; выключенное хранится целиком: `Check` не даёт `NOT_SUPPORTED`/`RULE_INVALID`, `Compile` даёт выключенный макрос без условий и шагов вне справочника.
- Поля без пары (план `:84-96`): `validForSec` ≠ 30, `logOnly`/`mute` не `false`/`null`, `runAsRoleId` не `null`, `whenLogic: all`, `windowSec > 0`, непустой `exclude` у включённого — `NOT_SUPPORTED`; `ratePerMinute`, `repeat`, `order`, `allowChain` в макрос не идут.
- Компилятор никогда не выпускает `MacroCheckRule` без `record` и без `arming` (П-С-120 роняет NativeBL) и поля, которые NGP пишет, но не читает (`ngp-ответы-3.3.md:602-623`).
- `Hash` — первые 16 hex SHA-256 от `proto.MarshalOptions{Deterministic: true}` полей `mode`, `conditions`, `rules`, `camera_bindings`, `name` (ADR-031 `:67`); без нормализации.
- Каждое правило перевода — с комментарием-ссылкой (`../ngp.axxon/...:строка`, `docs/dev-notes/ngp-ответы-3.3.md:строка` или `стенд-3.3-пробы.md:строка`); где опоры нет — `UNVERIFIED` и строка в `docs/dev-notes/проверки-на-стенде.md` (последняя сейчас П-С-122, `:313`).
- Код вне `internal/rulecomp` не трогать.

**Приёмка:**
- По тесту на каждую строку «да» таблицы плана `:65-80` (компиляция даёт ожидаемую ветку `MacroCondition`/`MacroRule`) и на каждую строку «нет» (`NOT_SUPPORTED` с `Field` и `params.issue`).
- Таблица событий Н-160 (`ngp-ответы-3.3.md:462-500`) — табличный тест на каждую объявленную строку.
- `TestHashStableMapOrder`, `TestDisabledOutOfCatalogKeepsContent`, `TestNoCheckWithoutType`, `TestDiffTombstones` (ключ прежнего макроса, которого нет в новом, — надгробие `MacroRule{}`/`MacroCondition{}`; вложенные map не надгробятся), `TestLostObjectByType` (`abandoned`/`disappeared` только у детекторов `given`/`taken`, детектор `any` не попадает, В-151), `TestRuleInvalidCodes` (по строке на код `:299-307`, только для объявленных элементов), `TestFixtureRulesCompile` (каждое из семи правил набора: компилируется или даёт ожидаемый `NOT_SUPPORTED`; итог — таблица в отчёте).
- `go vet ./...` и `go test -race ./internal/rulecomp/` зелёные; `go test -race ./...` не хуже, чем до задачи.
- В отчёте — таблица «элемент справочника → ветка NGP → ссылка / `UNVERIFIED`» и итог по семи правилам набора.

**Проверка:** `go vet ./... && go test -race ./internal/rulecomp/ && go test -race ./...`
