#!/usr/bin/env python3
from collections import Counter
from pathlib import Path
from project_data import OPERATIONS
from design_data import OBSTACLES, OPEN_QUESTIONS, NATIVE_CHANGES, OPENAPI_ALTERNATIVES, STAGES, OPERATION_PACKAGES

ROOT = Path(__file__).resolve().parent
FINAL = ROOT.parent / "10-путь-к-единому-openapi-v2.md"
counts = Counter(item["kind"] for item in OPERATIONS if item["kind"] != "test")
assert counts == {"existing": 32, "state": 26, "native": 61, "open": 3}, counts


def include(name, start_heading):
    text = (ROOT / name).read_text()
    start = text.index(start_heading)
    return text[start:]


def bullets(labels):
    return "\n".join(f"- **{label}:** {value}" for label, value in labels)


parts = []
parts.append('''# Путь к единому OpenAPI для W2C и NGP: повторный анализ контракта 0.6.0

## 0. Краткий вывод

**Один WebUI и один OpenAPI могут работать с W2C и NGP без изменений клиента при смене бакенда.** Новый контракт уже сокращает доработки NativeBL за счёт универсальных `/kinds` и `/units`. Полная цель всё ещё требует гарантий записи, предметных runtime-операций и технического состояния бакенда. Ответ `NO_ROUTE` или скрытие возможности описывает промежуточную стадию, а не завершённый переход.

Дополнительно менять OpenAPI не требуется. Анализ рассмотрел 12 варианта таких изменений. Один пригоден для поэтапного выпуска: публиковать только проверенные `capabilities`. Остальные варианты либо меняют смысл API, либо переносят предметную работу в бакенд и создают второго владельца данных. Поэтому рекомендуемый проект сохраняет контракт 0.6.0 и сокращает NativeBL через уже принятую универсальную модель.

| Основная категория реализации | Операций |
|---|---:|
| Существующие контракты без нового предметного RPC | 32 |
| Дополнительное изменение OpenAPI или модели consolem | 0 |
| Состояние бакенда | 26 |
| Доработка NativeBL | 61 |
| Компромисс с потерей смысла | 0 |
| Открытый вопрос владельца | 3 |
| **Всего продуктовых операций** | **122** |
| Test-support только для стенда | 5 |

Категория показывает основной способ реализации, а не все зависимости. Некоторые операции категорий state и existing тоже требуют пакетов NativeBL; полная матрица приведена в разделе 9.5.

Первичный diff дал 54 native-операции вместо 66 в документе 08. Независимая рецензия выявила ещё семь операций со скрытыми зависимыми: `stopDiscovery`, `listRules`, `getRule`, `listRuleFires`, `runRule`, `listArchiveScans`, `deleteArchiveScan`. Итоговая основная категория NativeBL содержит 61 операцию, то есть на пять меньше прежних 66. Проект включает 14 пакетов NativeBL. Число пакетов не измеряет трудоёмкость: Hold требует только исправления реализации, а универсальные `/units` по-прежнему устраняют повторяющиеся проекции.

Главное сокращение даёт чтение и запись через `UnitDescriptor`, `PropertyDescriptor`, `factory` и `ChangeConfig`. ExportService покрывает выгрузки, BookmarkService — отметки и основу Hold, ArchiveService — шкалу и playback, MediaService — live и разговор. Новый `MediaService.PushStream` закрывает публикацию микрофона через NAT. Эти возможности не требуют новых предметных HTTP-схем для каждого драйвера.

Остаются три открытые операции: `getSettings`, `patchSettings` и `assistTurn`. Владельцам нужно решить два вопроса: смысл отдельных настроек и размещение модели ассистента. Домены и серверы больше не образуют отдельные открытые HTTP-операции, но их универсальные действия всё равно требуют предметных RPC NativeBL.

## 1. Целевое состояние и критерий достижимости

Один OpenAPI 3.1.0 и один WebUI consolem работают с W2C, NGP и последующими VMS по одинаковым правилам. Бакенд конфигуратора переводит каждую операцию в вызовы конкретной VMS и возвращает одинаковые по смыслу записи, версии, ошибки и события.

Цель достигнута, когда выполняются все условия:

- все 122 продуктовые операции имеют реализацию, а пять test-support операций работают только на стенде;
- чтение после записи сохраняет смысл каждого поля, включая вложенные структуры, `null`, отсутствие значения, порядок и ссылки;
- новый вид объекта появляется в WebUI через `/kinds` без отдельного кода клиента;
- `ETag`, `If-Match`, `428`, `412`, идемпотентность, частичный успех, длительные операции и откат ведут себя одинаково;
- одинаковые внешние действия дают эквивалентные исходы и сообщения SSE;
- невидимый объект остаётся `404 NOT_FOUND`, системная сессия не повышает права, секреты не раскрываются;
- один набор контрактных и UI-тестов проходит на W2C и NGP без изменения клиента.

`404 NO_ROUTE` и неполные `capabilities` допустимы во время миграции. Они не считаются достижением полного целевого контракта.

## 2. Рекомендуемое решение

Отдельный сервис бакенда конфигуратора принимает закрытый OpenAPI снаружи и вызывает NativeBL напрямую по gRPC внутри. HTTP-плагин NGP передаёт запросы без предметной логики. Бакенд собирает проекции из ConfigurationService, DomainService и предметных сервисов, передаёт JWT пользователя и владеет только техническим состоянием: операциями, повторами, SSE, курсорами, медиасессиями и вспомогательной историей.

OpenAPI-first анализ не нашёл безопасной замены оставшимся изменениям NativeBL. Нельзя ослабить CAS, разбить атомарный apply прав, заменить постоянный watch конечным запросом, отождествить группу пользователей с ролью или подменить test/retry/prompt обычным LaunchMacro. Эти варианты уменьшают proto только ценой другого поведения.

Поэтапный выпуск сокращает риск, а не целевой объём. Сначала бакенд реализует чтение универсальной модели и существующие действия. Затем NativeBL добавляет CAS и безопасную запись. После этого независимо идут медиа и выгрузка, автоматизация, права, обход архива и топология. Каждая стадия объявляет только проверенные операции и возможности.

## 3. Источники и ревизии

| Источник | Зафиксированное состояние | Проверка |
|---|---|---|
| consolem | `31d60c94b296a0a202454799783e3448a25bc859` | Анализируемая ревизия |
| `api/openapi.json` | Версия 0.6.0; SHA-256 `b1ea4293ee9d5d7562590d852609c55a8029e799faeffffed81d7651c5310391` | Анализируемый нормативный JSON |
| NGP | `0e87279afd877a0967a9fdc89fd179bf3e3e8979` | Дерево чистое при фиксации |
| server-vms-course | `f6465c8cff70c226fe6a7a41d8635a150840a3f7` | `VMS/11-backend` чист при фиксации |
| W2C `consolem.openapi.json` | Версия 0.2.0; SHA-256 `200d203d4197776892e66a32126998bc8cf0b79a9986ef7ac144c6af230f7124` | Более старая pinned-копия, не совпадает с новым контрактом |

Анализ использует эти ревизии. Документ 08 и прежние сопоставления служат базой сравнения, а не доказательством новых возможностей. Изменения NativeBL проверены по актуальному инвентарю proto и исходному коду.

## 4. Метод и полнота проверки

Актуальный программный инвентарь уже находился в `notes/08-работа/openapi-inventory.json`. Этот анализ использовал его без повторной генерации. Инвентарь разобрал нормативный JSON и сохранил операции, параметры, тела, ответы, заголовки, ошибки, схемы и вложенные `$ref`. Отдельно учтены `oneOf`, `anyOf`, `allOf`, `nullable`, `readOnly`, `writeOnly`, `required`, `enum` и `default`.

Контрольный вывод: **122 продуктовые операции, 5 test-support, 187 схем**. Распределение по методам: 52 GET, 47 POST, 12 PUT, 4 PATCH и 12 DELETE. Для каждой операции и схемы сохранена исходная строка `openapi.json`.

Новый инвентарь NativeBL разобрал **125 proto-файлов** и нашёл **431 RPC, 1295 сообщений и 100 перечислений**. Diff против прежнего инвентаря содержит 9 новых RPC и не содержит удалённых. Это доказывает изменение доступных контрактов, но не доказывает поведение их реализации.

`notes/10-работа/operation-map.json` содержит все 127 операций с RPC, алгоритмом, основной категорией, изменениями и проверкой. `schema-map.json` содержит все 187 схем с полями и признаками. Сборка проверила 77 уникальных имён существующих RPC и отдельно 31 имя предлагаемых RPC. Ссылок на неизвестные существующие RPC нет.

Утверждения имеют три статуса. Слово о подтверждении означает вывод из локального контракта или исходного кода. «Предложено» означает проект, который требует реализации и проверки. «Открытый вопрос» означает решение владельца. Статический аудит не заменяет исполнение реального NativeBL.

## 5. Рекомендуемый проект взаимодействия

### 5.1. Компоненты и транспорт

WebUI обращается к `/backend/api` через HttpPlugin. Плагин проверяет cookie-сессию, получает JWT из защищённого хранилища и проксирует запрос в сервис бакенда по loopback. Сервис вызывает NativeBL по gRPC over TLS с `auth_token`, `accept-language`, `x-ngp-client-type: web` и адресом источника.

Транспорт поддерживает `PATCH`, статусы `409`, `412`, `422`, `428`, потоковые ответы, backpressure и отмену при разрыве. JWT не попадает в браузер, query и журналы. Плагин не повторяет запись автоматически, потому что исход первого запроса мог уже наступить.

### 5.2. Идентификаторы и владельцы данных

Внешний UUID вычисляется детерминированно по пространству бакенда и стабильному ключу `<kind>:<target>/<uid>`. Для Unit используется полный `uid`, для предметной проекции — её `access_point`. Переименование и перемещение не меняют внешний id; пересоздание с новым `uid` создаёт новый объект.

NGP остаётся владельцем конфигурации, прав, секретов и предметных проверок. Бакенд владеет только техническими данными с явным сроком жизни:

| Состояние | Владелец и время жизни | Синхронизация с прямыми изменениями NGP |
|---|---|---|
| Назначение внешних версий | Бакенд; пока существует объект и его tombstone | ConfigChanged и повторное чтение создают новую версию при смене смысла |
| Операции и idempotencyKey | Бакенд; повторы не менее 10 минут, операции — по правилам истории | Фактические исходы RPC и повторное чтение |
| SSE и Last-Event-ID | Бакенд; ограниченный буфер, затем reset | DomainNotifier и факты операций бакенда |
| Discovery, format и fetch | Бакенд координирует; NativeBL владеет предметным выполнением | Progress, VolumeState, accepted/refused и журнал |
| История правил и Access | Бакенд хранит историю внешних проекций | MacroConfig и SecurityConfig остаются основой |
| Медиа и файловые сессии | Бакенд; до expiresAt | Отмена при разрыве; поток и файл принадлежат NativeBL |
| Курсоры страниц | Бакенд; круг одного представления | Native page tokens или ключ события и подпись фильтра |
| Тестовый стенд | Отдельный контур; срок прогона | Никакой записи в продуктовый NativeBL |

### 5.3. Динамические виды и чтение

Бакенд строит `UnitKind` из UnitDescriptor, factory, PropertyDescriptor, PropertyAttribute и предметных каталогов. JSON Schema сохраняет типы, ограничения, обязательность, readOnly/writeOnly и `x-*`. `getCreatable` использует BatchGetFactories и родительские ограничения. `getUnitSchema` при необходимости дочитывает динамические параметры конкретного объекта.

Чтение Unit объединяет дерево ConfigurationService с проекциями DomainService по `access_point` и членством GroupManager. Ошибки `unreachable_objects` и `not_found_objects` не превращаются в пустые значения. Наблюдаемый `status` читается из предметного источника и не меняет `version`.

Обратная проверка обязательна для каждого семейства: числовая точность, UUID, ссылки, порядок списков, `null`, пустая строка, пустой список и отсутствие поля различаются. Неизвестный тип остаётся доступным только для чтения. Секреты имеют writeOnly вход и признак наличия в ответе.

### 5.4. Версии и запись

CAS (сравнение и запись при совпадающей версии) выполняет владелец данных. Запись одного источника использует его CAS. Составной Unit вызывает ChangeUnitAggregate: один владелец проверяет ожидаемые версии всех частей и атомарно фиксирует их в одной транзакции. Независимые последовательные CAS не считаются атомарным PATCH. Возврат содержимого A→B→A создаёт новую версию. Наблюдаемые online, fault, нагрузка и пульс не меняют версию.

При 412 бакенд перечитывает и возвращает `current`. При 428 запись не начинается. При неизвестном исходе бакенд сначала читает журнал и объект. Повтор группового запроса использует сохранённый итог и не выполняет завершённые шаги.

### 5.5. Ошибки, права и секреты

gRPC-статусы и прикладные ошибки преобразуются в `Problem`: UNAUTHENTICATED→401, PERMISSION_DENIED→403, NOT_FOUND→404, INVALID_ARGUMENT→422, FAILED_PRECONDITION→409/412 по контексту, UNAVAILABLE→503 `UPSTREAM_UNAVAILABLE`. `failed` и `failed_reason` связываются с внешним объектом, JSON Pointer и `params`.

Все предметные RPC получают JWT пользователя. Невидимые записи исключаются из списков и возвращают 404 при чтении по id. Секреты не попадают в Problem, `current`, SSE, курсоры, историю, before/after, отладочные логи и модель ассистента.

### 5.6. События, медиа и файлы

DomainNotifier даёт факты изменений, а бакенд формирует внешние StreamMessage. Версия события соответствует версии записи после принятия изменения. `stream.reset` означает реальную потерю истории или смену наблюдаемого контура.

Live и talk используют MediaService и WHEP-шлюз бакенда. Playback использует ArchiveService.CreateReaderEndpoint и временный URL. Выгрузка использует ExportService; файловый шлюз поддерживает Range и `Content-Disposition: attachment`. Токены и локальные пути не попадают в журналы и постоянные проекции.

Курсор содержит native page token или устойчивый ключ сортировки и подпись фильтра. Пустая страница с живым nextCursor законна. `total` возвращается только как оценка без фильтра. Дерево строится из реальных Unit и Group без постоянных узлов-заглушек.

## 6. Карта всех операций
''')
parts.append(include("operation-map.md", "| Способ |"))
parts.append('''
## 7. Полевое сопоставление структур
''')
parts.append(include("schema-map.md", "| Схема |"))
parts.append('''
## 8. Реестр препятствий и решений
''')
labels = [
    ("Место", "place"),
    ("Требование OpenAPI", "requirement"),
    ("Возможность NativeBL", "capability"),
    ("Препятствие", "problem"),
    ("Последствие", "consequence"),
    ("Рекомендуемое решение", "solution"),
    ("Оценка изменения OpenAPI", "openapi"),
    ("Изменение NativeBL", "native"),
    ("Компромисс и его цена", "compromise"),
    ("Совместимость", "compatibility"),
    ("Проверка", "verification"),
    ("Статус уверенности", "confidence"),
]
for index, card in enumerate(OBSTACLES, 1):
    parts.append(f"\n### 8.{index}. {card['id']}. {card['title']}\n\n")
    parts.append(bullets((label, card[key]) for label, key in labels) + "\n")
parts.append('''
## 9. Что менять: OpenAPI, бакенд или NativeBL

### 9.1. Сравнение с прежним анализом

Новый контракт сам оказался главным OpenAPI-first изменением. Универсальные виды и объекты заменили повторяющиеся маршруты, а ExportService, MediaService.PushStream и BookmarkService закрыли часть новых предметных потребностей.

| Изменение относительно документа 08 | Количество | Последствие |
|---|---:|---|
| Старые native-операции, которых нет в новом контракте | 20 | Их отдельные проекции больше не нужны |
| Общие операции, которые сменили категорию native в первичном diff | 0 | Оставшиеся предметные пробелы сохранились |
| Новые native-операции | 8 | Универсальная запись, probe, Hold и Fetch получили явные строки |
| Сокращение в первичном diff | 12 | 66 → 54 |
| Переклассифицировано после рецензии зависимостей | 7 | state → native; итог 61 |
| Итоговое сокращение против документа 08 | 5 | 66 → 61 |
| Дополнительные изменения OpenAPI после версии 0.6.0 | 0 | Контракт сохраняется |

Двадцать удалённых native-операций: `assignServers`, `createArchive`, `createDevices`, `createFolder`, `createStream`, `createVolume`, `deleteArchive`, `deleteDevice`, `deleteFolder`, `deleteStream`, `deleteVolume`, `patchArchive`, `patchDevice`, `patchFolder`, `patchServer`, `patchStream`, `patchVolume`, `putRecordingTarget`, `setFolderDevices`, `updateDevices`. Восемь новых native-операций: `createUnitHold`, `createUnits`, `deleteUnit`, `fetchUnitArchive`, `moveUnit`, `patchUnit`, `putUnitRecordingTarget`, `runKindAction`.

Семь переклассифицированных операций не отменяют арифметику первичного diff. Они показывают, что чтение Rule, трасса MacroRun, результат ArchiveScan и остановка Discovery тоже требуют новых контрактов NativeBL.

### 9.2. Проверенные альтернативы OpenAPI

Таблица отвечает на вопрос, можно ли перенести работу в контракт. «Отклонить» означает, что изменение нарушает концепцию API или только скрывает работу. «Принять для поэтапного выпуска» не сокращает целевой объём и не считается полным переходом.

| Вариант | Решение | Эффект | Как учитывать в этапах |
|---|---|---|---|
''')
for alt in OPENAPI_ALTERNATIVES:
    parts.append(f"| {alt['id']}. {alt['title']} | **{alt['decision']}** | {alt['effect']} | {alt['stage']} |")
parts.append('''

### 9.3. Состояние бакенда

Бакенд получает журнал версий, операции и повторы, буфер SSE, discovery/format/fetch, медиасессии, файловые ссылки, историю RuleVersion/Access, курсоры и тестовый контур. Эти данные не образуют вторую основную конфигурацию: NGP остаётся источником предметного состояния, а потеря буфера приводит к честному reset или повторному чтению.

### 9.4. NativeBL

Изменения разделены по владельцам данных. Старые RPC и поля сохраняются; новые поля необязательны, новые сервисы добавляются отдельными proto. Другие клиенты NativeBL могут продолжать старое поведение, пока не перейдут на CAS. Для составного Unit одним владельцем агрегатной транзакции является ConfigurationService; последовательные вызовы независимых CAS не заменяют её.

| Пакет | Назначение | Затронутые области |
|---|---|---|
| N-01 | CAS и ChangeUnitAggregate | Атомарные универсальные записи и каскады |
| N-02 | Домен и проверка узлов | Домены, серверы, fingerprint |
| N-03 | CAS Group | Папки и членство |
| N-04 | Макросы, MacroState и MacroRun | Чтение и запись правил, трасса, prompt, сценарии |
| N-05 | AutomationLibrary | Полные расписания, DayGroup, режимы, окна |
| N-06 | ApplyConfig | Атомарные права, dryRun, retryClusters, UserGroup |
| N-07 | StreamAccountService | Учётки и секреты потоков |
| N-08 | Resize CAS | Размер тома с presence ожидания |
| N-09 | ArchiveWatchService | Постоянный обход, строковые params и страницы |
| N-10 | QueryDescription и QueryJob | Полный скан, результат и отмена job |
| N-11 | TopologyService | Ретрансляторы |
| N-12 | ArchiveService.Fetch | Забор интервалов из edge |
| N-13 | Реализация Bookmark protection | Hold без нового proto |
| N-14 | StopNodeDiscovery | Фактическая остановка поиска |

### 9.5. Матрица зависимостей операций от NativeBL

В таблице перечислены все пакеты, которые могут понадобиться операции по её вариантам и типу объекта. Пустая строка означает отсутствие нового пакета, а не отсутствие существующих RPC. Для универсального `createOperation` и откатов набор зависит от фактических шагов, поэтому перечислены все возможные пакеты.

| operationId | Основная категория | Необходимые пакеты NativeBL |
|---|---|---|
''')
for item in OPERATIONS:
    packages = ", ".join(OPERATION_PACKAGES[item["operationId"]]) or "—"
    parts.append(f"| `{item['operationId']}` | {item['kind']} | {packages} |")
parts.append('''

## 10. Необходимые изменения NativeBL
''')
for index, change in enumerate(NATIVE_CHANGES, 1):
    parts.append(f"\n### 10.{index}. {change['id']}. {change['title']}\n\n")
    parts.append(f"- **Файлы:** `{change['files']}`.\n- **Почему необходимо:** {change['reason']}\n- **Операции:** {change['operations'].rstrip('.')}.\n- **Доказательство:** `{change['evidence']}`.\n- **Изменение реализации:** {change['implementation']}\n\n```proto\n{change['diff']}\n```\n")
parts.append('''
## 11. Влияние на W2C

W2C использует pinned-копию контракта 0.2.0 с 126 операциями: 121 продуктовой и пять test-support (`/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:24`). Нормы объявляют 116 translated, семь `NO_ROUTE` и три stand-only (`/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:182`).

Новый контракт добавляет к pinned-копии одну операцию `listUnitPosRaw` и не удаляет операций. Поэтому W2C нужно обновить копию, SHA-256, таблицу судьбы операций и полевые сопоставления. До полного нового контракта W2C должен реализовать шесть продуктовых операций: новую `listUnitPosRaw` и пять текущих `NO_ROUTE` — `pauseOperation`, `resumeOperation`, `getSettings`, `patchSettings`, `syncCatalog`. На стенд также добавляются `testEvent` и `testPutKind`, которые сейчас возвращают `NO_ROUTE`.

Контракт помечает pause/resume устаревшими, но сохраняет их. Пока цель требует все 122 операции, W2C должен либо реализовать их, либо владелец должен явно изменить критерий цели. Этот анализ не снимает операции самостоятельно.

OpenAPI и WebUI при таком обновлении не меняются. W2C сохраняет своих владельцев данных, но повторяет внешние гарантии: CAS, идемпотентность, долговечные операции, события и отсутствие секретов. Доработки NativeBL не переносятся в W2C механически.

## 12. Порядок достижения и миграция

| Этап | Содержание | Зависимости и критерий перехода |
|---|---|---|
''')
for stage in STAGES:
    parts.append(f"| {stage['id']}. {stage['title']} | {stage['content']} | {stage['depends']} |")
parts.append('''

Каждый этап увеличивает `capabilities` и `UnitKind.capabilities` только после сквозных проверок. Переход не объявляется завершённым, пока остаются Q-01/Q-02 или продуктовые операции без полной проекции. Удаление временного ограничения требует реализации соответствующего пакета, а не изменения объявления.

## 13. План проверки

### 13.1. Общий принцип

Один набор запросов выполняется сначала против W2C, затем против NGP с одинаковыми исходными fixture. Ответы валидируются по OpenAPI и сравниваются по смыслу, а не по внутреннему идентификатору версии. Запись проверяется повторным чтением и второй вкладкой WebUI.

### 13.2. Сквозные проверки

- все 187 схем и вложенные `$ref`, включая oneOf/anyOf/allOf, nullable, readOnly/writeOnly и обязательные поля;
- динамический новый вид без правки WebUI, `kinds.changed`, ETag и 304;
- стабильность id при переименовании, перемещении и пересоздании;
- ETag/If-Match/428/412, A→B→A и конкурентные изменения любой части;
- повтор idempotencyKey в начале, середине и после завершения без второй записи;
- частичный успех, Problem с code/field/params/current и связь ошибки с внешним объектом;
- pause/resume/cancel/retry/revert/redo, восстановление после перезапуска и запрет повторной записи;
- SSE hello/watch/tree/kinds/prompt/operation/discovery/export/replication/reset, Last-Event-ID и исходное `at`;
- права, невидимые объекты, отсутствие системного повышения, отзыв сессии и закрытие SSE;
- секреты отсутствуют в ответах, журналах, diff, SSE, before/after и модели;
- страницы, пустые items, непрозрачные курсоры, total, ids и стабильный порядок на больших наборах;
- live/talk/playback, PTZ/presets/ACFA, отмена потока и фактические отказы устройств;
- Export: check без записи, части, cancel/retry, supervisor заново, файл со сроком, Range и attachment;
- Hold: действующая защита, trulyProtectedRange, частичная ошибка и снятие без удаления записи;
- Fetch: accepted/refused, лимит, отложенный отказ и фактическое появление интервала;
- один и тот же WebUI selftest и набор API-тестов без изменения клиента.

### 13.3. Проверки изменений NativeBL

N-01/N-02/N-03/N-08 проверяются гонкой записи, отказом между двумя сервисами и между узлами без частичного результата. N-04 проверяет RuleStatus, полную MacroRun, изоляцию test, только failed retry и атомарность первого ответа. N-05 проверяет round-trip каждого варианта Schedule/DayGroup/Mode/Window, null и deprecated-поля. N-06 проверяет откат локального apply, dryRun и retryClusters. N-07 проверяет одноразовый секрет и каскад грантов. N-09 проверяет восстановление watch, строковые params и страницы. N-10 проверяет фактический end/covered/asked/events/partial/why и отмену job_id. N-11 проверяет топологию и 404. N-12 проверяет копирование, а не только чтение. N-13 проверяет фактическую защиту Bookmark. N-14 проверяет прекращение новых находок после INTERRUPTED.

### 13.4. Test-support

`testReset` восстанавливает fixture, применяет fixturePatch и actAs. `testClock` сдвигает ровно advanceSec и исполняет наступившие действия по времени. `testEvent` меняет только наблюдение и не меняет version. `testStreamElsewhere` делает старый clientId чужим для PUT. `testPutKind` меняет реестр стенда, ETag и отправляет kinds.changed. Продуктовый контур возвращает TEST_SUPPORT_OFF.

## 14. Открытые вопросы
''')
for question in OPEN_QUESTIONS:
    parts.append(f"\n### {question['id']}. {question['operations']}\n\n")
    parts.append(f"- **Владелец:** {question['owner']}.\n- **Вопрос:** {question['question']}\n- **Почему источники не отвечают:** {question['why']}\n- **Рекомендация:** {question['recommendation']}\n- **Источник:** `{question['evidence']}`.\n")
parts.append('''
## 15. Список источников

### OpenAPI и WebUI

- `/home/roman/Work/consolem/api/openapi.json` — 127 операций и 187 схем; строки указаны в картах разделов 6–7.
- `/home/roman/Work/consolem/api/README.md:62` — карта 122 продуктовых и пяти test-support операций.
- `/home/roman/Work/consolem/api/README.md:130` — модель UnitKind, Unit и профили.
- `/home/roman/Work/consolem/api/README.md:258` — ломающие изменения относительно старого макета.
- `/home/roman/Work/consolem/api/BACKEND.md:105` — версии, операции, идемпотентность и каскады.
- `/home/roman/Work/consolem/api/BACKEND.md:183` — выгрузка.
- `/home/roman/Work/consolem/api/BACKEND.md:312` — универсальное ядро.
- `/home/roman/Work/consolem/api/BACKEND.md:343` — стандартные профили.

### NativeBL proto

- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:27` — Unit, UnitDescriptor, ChangeConfig и версии.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/PropertyDescriptor.proto:14` — схемы свойств; `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/PropertyAttribute.proto:58` — секреты.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:659` — предметные проекции DomainService.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:9` — домен и узлы.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:17` — группы и членство.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:801` — MacroConfig; `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:491` — операции LogicService.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:20` — пользователи, роли, LDAP и права.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:10` — TimeZone и расписания.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:90` — reader; `:197` — история; `:308` — Resize.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/bookmarks/Bookmark.proto:127` — Bookmark, protection и bindings.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/mmexport/ExportService.proto:8` — выгрузки и файлы.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/media/MediaService.proto:171` — PushStream; `:215` — потоки и туннели.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/EventHistory.proto:238` — TextEvent; `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Notification.proto:124` — подписка.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/Query.proto:190` — критерии сканирования.

### Реализация NativeBL

- `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ConfigurationService.cpp:176` — fanout; `:2542` — Commit.
- `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/LogicService.cpp:1363` — ChangeMacros; `:1437` — LaunchMacro.
- `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DomainNotificationService.cpp:408` — подписка и обновление.
- `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:100` — проверка токена.
- `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/BookmarkService.cpp:2187` — принудительный NOT_PROTECTED при создании; `:2221` — при обновлении; `:1063` — закомментированный scheduler.

### W2C

- `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:24` — pinned-контракт и его версия.
- `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:53` — судьба всех операций.
- `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:182` — 116 translated, семь NO_ROUTE и три stand-only.
- `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.4-backend.norms.md:174` — версии, записи, повторы и операции.
- `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.13-backend.norms.md:152` — проверка и применение плана ассистента.

### Промежуточные артефакты исследования

- `notes/08-работа/openapi-inventory.json` — актуальный машинный реестр нового OpenAPI.
- `notes/08-работа/openapi-diff-operations.json` и `openapi-diff-schemas.json` — diff нового контракта против прежнего.
- `notes/10-работа/nativebl-inventory.json` и `nativebl-diff.json` — актуальный NativeBL и его изменения.
- `notes/10-работа/operation-map.json` и `schema-map.json` — проверенные карты.
- `notes/10-работа/design_data.py` — препятствия, альтернативы, изменения и этапы.
- `notes/10-работа/прогресс.md` — краткий контекст этапов и результатов.
- `notes/10-работа/самопроверка.md` — результат машинного аудита итогового документа.

## Приложение A. Отчёт самопроверки

Документ проверен отдельно от проектирования по пяти рискам: пропущенные операции и схемы, несуществующие RPC, неверные ссылки, непокрытые препятствия и скрытые заглушки. Машинный результат сохранён в `notes/10-работа/самопроверка.md`.

| Проверка | Ожидаемый и проверяемый результат |
|---|---|
| Продуктовые операции с явным RPC или проектируемым новым RPC | 122/122; test-support 5/5 |
| Схемы с источником и правилом преобразования | 187/187 |
| Ссылки на неизвестные существующие RPC | 0; 77 существующих и 31 предлагаемое имя проверены раздельно |
| Операции по основным категориям | 32 существующие + 26 состояние + 61 NativeBL + 3 открытые = 122 |
| Дополнительные изменения OpenAPI | 0; альтернативы A-01…A-12 оценены явно |
| Изменения NativeBL без причины и диффа | 0; 14 пакетов имеют причину, реализацию и proto diff или указание на изменение C++ |
| Постоянные значения-заглушки | Не предлагаются; неизвестные данные становятся препятствием или открытым вопросом |
| NO_ROUTE как целевое решение | Не используется |
| Динамические проверки реального NativeBL | Не выполнялись; документ содержит проект и план таких проверок |

Критические подмены исключены: составной Unit не записывается независимыми CAS; runtime test/retry/prompt не заменяется LaunchMacro; RuleFire не собирается из неполного MacroEvent; ArchiveScanResult не вычисляется из intervals; постоянный watch не заменяется конечным VMDA query; Fetch не заменяется playback; Hold не объявляется обычной отметкой; stopped не выставляется после закрытия подписки; настройки и ассистент не заполняются догадками.
''')

FINAL.write_text("\n".join(parts))
print(FINAL)
print(f"bytes={FINAL.stat().st_size}")
