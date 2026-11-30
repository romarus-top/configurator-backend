# Дефект NGP: добавление камеры с привязкой к удалённому хранилищу роняет NativeBL

Решение владельца по вопросу В3 ADR-024 (2026-11-30): зарегистрировать как дефект NGP и завести задачу в Jira. Заведена задача [ACR-89595](https://support.axxonsoft.dev/jira/browse/ACR-89595) (2026-11-30, «Ошибка», приоритет «Основной», компонент «NativeBL», воспроизводимость «Stable»). Перед созданием в Jira искали похожие задачи и дубликата не нашли. Ближайшие — ACR-79513 (падение после добавления архива и смены имени домена) и ACR-65093 (падение при удалении архива); обе закрыты и описывают другие сценарии. Это карточка для команды NGP. Факты собраны пробой стенда `go run ./tests/stand/probe -z1 -z1-phases stalearch` (`tests/stand/probe/stalearch.go`).

## Кратко

`ConfigurationService.ChangeConfig` с `force_add_units=true` добавляет `DeviceIpint`, у которого `archiveBinding` указывает на хранилище, уже удалённое из конфигурации. NativeBL пишет в журнал отказ «configuration packet is not found or has not been loaded» и сразу падает с дампом. Клиент получает `UNAVAILABLE` («error reading from server: EOF»), а не отказ в `failed`. Супервизор поднимает NativeBL примерно через 2–3 с. На это время все клиенты узла теряют соединения, а прерванные запросы других клиентов теряются.

На стенде падение воспроизвелось 2 раза из 2. Оба вида значения `archiveBinding` дают одно и то же: точка доступа `<uid хранилища>/MultimediaStorage` и голый uid хранилища.

## Окружение

- Стенд: кластер NGP из трёх узлов на одном сервере, хранилища и камеры — на Node1. Сборка `5.8.0.129-e10b8d3028` (`tests/stand/PIN`, строка журнала «AxxonSoft AppHost v5.8.0.129-e10b8d3028»).
- Код для разбора: `../ngp.axxon`, ветка `task/PMD-6407_configurator_backend`, коммит `64aaee1c65`. Он новее сборки стенда, но строка отказа в журнале стенда совпадает с текстом из кода.

## Шаги воспроизведения

1. Добавить на узле хранилище `MultimediaStorage` без томов: `ChangeConfig` с `added` под `hosts/Node1`, `color = SA48`. Ответ — `added: ["hosts/Node1/MultimediaStorage.SA48"]` (`docs/dev-notes/работа/stalearch_stand.out.txt:18`).
2. Удалить это хранилище: `ChangeConfig` с `removed`. Ответ — пустой, без `failed` (`stalearch_stand.out.txt:31-32`).
3. Через 3 с добавить устройство `Virtual` под `hosts/Node1` с `force_add_units=true`, `archiveBinding = hosts/Node1/MultimediaStorage.SA48/MultimediaStorage`, `recordingMode = always`. Вызов обрывается: `code = Unavailable desc = error reading from server: EOF` (`stalearch_stand.out.txt:33-34`).
4. Повторить шаг 3 с `archiveBinding = hosts/Node1/MultimediaStorage.SA48`. Результат тот же (`stalearch_stand.out.txt:36-37`).

## Журнал NativeBL (Node1, `APP_HOST.NativeBL.log`)

```text
02:41:00.083 Request{g02DUVLUTD2}: ChangeConfig request. Added: 1 Changed: 0 Removed:0
02:41:00.088 ERROR Can't add unit. Parent: hosts/Node1, uid: , type: DeviceIpint. std::exception: configuration packet is not found or has not been loaded: MultimediaStorage.SA48
New run at 2026-11-30 02:41:02 +0500, PID=140132
02:41:03.112 Starting NativeBL.0
02:41:05.024 Request{Q65rXEK9Tga}: ChangeConfig request. Added: 1 Changed: 0 Removed:0
02:41:05.027 ERROR Can't add unit. … configuration packet is not found or has not been loaded: MultimediaStorage.SA48
New run at 2026-11-30 02:41:09 +0500, PID=140614
02:41:10.072 Starting NativeBL.0
```

Дампы лежат в `/opt/AxxonSoft/RaFT/data/Nodes/Node1/Logs/`: `APP_HOST.NativeBL.13895.652e46f7-a217-4e6b-b800fd8a-1c1ee22e.dmp` и `APP_HOST.NativeBL.140132.e763a553-320f-49f7-1a05538b-988199e8.dmp`, рядом — `*.dmp.report.tar.gz`. Стека в отчёте нет, а сам дамп доступен на чтение только пользователю `ngp`, поэтому стек падения мы не видели. Для сравнения: три других отказа `Can't add unit` в том же журнале за ночь («Operation failed», 02:07–02:15) к падению не привели.

## Причина в коде

Это вывод из кода, стек падения не подтверждён.

1. При разборе `archiveBinding` `AddIpintUnit` берёт состояние хранилища через `loader.AcquireExistingState<ArchiveConfigState>(…)` (`../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:978-1012`).
2. `BatchLoader::AcquireExistingState` сначала пишет `auto& state = m_custom[id];`. Обращение через `operator[]` вставляет в словарь пустой `unique_ptr`. Если пакет конфигурации не загружен, функция бросает `XConfigurationError` с `CONFIG_ERROR_NOT_FOUND`, и пустой элемент остаётся в `m_custom` (`../ngp.axxon/BL/NativeBL/BatchLoader.h:185-192`).
3. `scheduleAddUnits` ловит `XConfigurationError`, пишет «Can't add unit» и кладёт отказ в ответ. При `force_add_units` исключение дальше не идёт, и запрос продолжается (`../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2779-2785`).
4. Затем `ChangeConfig` вызывает `loader.FlushChangedStates` (`../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2504`). Она обходит все элементы `m_custom` и вызывает `state.second->FlushChangedState(ch)` без проверки на пустой указатель (`../ngp.axxon/BL/NativeBL/BatchLoader.cpp:527-530`). Пустой элемент из шага 2 даёт разыменование нулевого указателя.

## Без `force_add_units` падения нет

Проверено на стенде 2026-11-30 пробой `go run ./tests/stand/probe -z1 -z1-phases stalearchnf` (тот же сценарий, вызов `ChangeConfig` без `force_add_units`). Вывод — `docs/dev-notes/работа/stalearchnf_stand.out.txt`.

- Оба вида `archiveBinding` дают обычный ответ: устройство в `failed`, `failed_reason` с текстом «fanout request has failed» и кодом `CONFIG_ERROR_UNKNOWN` (код 0, в JSON не выводится; `stalearchnf_stand.out.txt:35-40`).
- NativeBL Node1 не перезапускался: в журнале нет строки «New run» после 11:37, нового дампа нет. Обе подписки на события пробы остались открытыми до конца (`stalearchnf_stand.out.txt:67`, `:90`).
- Журнал NativeBL на каждый вызов пишет две строки: «Can't add unit … configuration packet is not found or has not been loaded: MultimediaStorage.SA613» и «Can't change config. std exception: …».

Путь по коду совпадает с ответом. Без `force_add_units` обработчик снова бросает исключение (`../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2783-2785`). Оно выходит из `continuation()` раньше `FlushChangedStates` (`:2486-2494`, `:2504`), поэтому пустой элемент `m_custom` никто не разыменовывает. Общий `catch (std::exception)` превращает отказ в `INTERNAL` (`:2044-2047`). Fanout-запрос к узлу получает ошибку и подставляет ответ `on_changeconfig_error` (`:2074-2081`, `:146-155`). Исходный код `CONFIG_ERROR_NOT_FOUND` клиенту не доходит.

Значит, NativeBL падает только при `force_add_units=true`. Этот факт добавлен в ACR-89595 комментарием 6582856 (2026-11-30). Бакенд конфигуратора шлёт этот флаг при каждом добавлении (`internal/ngp/change.go:88`). Какие ещё клиенты его шлют, мы не проверяли.

## Ожидаемое поведение

Предложено, не проверено. `ChangeConfig` должен отвечать отказом `CONFIG_ERROR_NOT_FOUND` в `failed` и не падать. Варианты исправления:

- в `AcquireExistingState` убрать пустой элемент из `m_custom` перед `throw`, или проверять `find` до вставки;
- в `FlushChangedStates` пропускать пустые элементы.

## Что значит для бакенда конфигуратора

- Бакенд всегда шлёт `ForceAddUnits` при добавлении (`internal/ngp/change.go:88`). Хранилище, удалённое на другом экземпляре бакенда, может ещё лежать в индексе этого экземпляра до прихода события (ADR-024, вопрос В3). Тогда создание камеры с таким `archiveId` уронило бы NativeBL узла. Без флага NGP не упал бы, но бакенд получил бы `CONFIG_ERROR_UNKNOWN` вместо «не найдено».
- Обход с 2026-11-30: шаг создания камеры перед `AddDevice` читает хранилище из NGP через `ListUnitsStream`. Если хранилища нет, шаг отказывает `VALIDATION_FAILED /properties/archiveId` (`internal/opstep/creation.go`, `archiveRemovedInNGP`; тест `TestCreateCameraWithStorageRemovedInNGP`). Узкое окно между чтением и `AddDevice` остаётся (К-35, `docs/dev-notes/компромиссы.md`).
- Поддельный NGP в этом случае отвечает `CONFIG_ERROR_NOT_FOUND` «archive is not found» и не падает.

## Открытое

- Стек падения по дампу — за командой NGP: у нас нет прав на чтение `.dmp`.
- Без `force_add_units` NGP отвечает «fanout request has failed» с кодом `CONFIG_ERROR_UNKNOWN`: исходный `CONFIG_ERROR_NOT_FOUND` теряется. Это не падение, но клиент не узнаёт причину отказа.

## Источники и ревизии

- `../ngp.axxon`: ветка `task/PMD-6407_configurator_backend`, коммит `64aaee1c65`.
- Стенд: сборка `5.8.0.129-e10b8d3028` (`tests/stand/PIN`), прогон 2026-11-30 02:40 (`docs/dev-notes/работа/stalearch_stand.out.txt`, журнал пробы `.run/z1/z1-20261130-024047.jsonl`, не в git); прогон без `force_add_units` 2026-11-30 11:36 (`docs/dev-notes/работа/stalearchnf_stand.out.txt`, журнал `.run/z1/z1-20261130-113655.jsonl`, не в git).
