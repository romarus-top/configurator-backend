#!/usr/bin/env python3
from collections import Counter
from pathlib import Path
from project_data import OPERATIONS, KIND_LABELS
from design_data import OBSTACLES, OPEN_QUESTIONS, NATIVE_CHANGES

ROOT = Path(__file__).resolve().parent
FINAL = ROOT.parent / "08-путь-к-единому-openapi.md"
counts = Counter(item["kind"] for item in OPERATIONS if item["kind"] != "test")
assert counts == {"existing": 22, "state": 31, "native": 66, "open": 8}, counts


def include(name, start_heading):
    text = (ROOT / name).read_text()
    start = text.index(start_heading)
    return text[start:].replace("\n## ", "\n### ")


def bullets(labels):
    return "\n".join(f"- **{label}:** {value}" for label, value in labels)


parts = []
parts.append('''# Путь к единому OpenAPI для W2C и NGP с минимальными доработками

## 0. Краткий вывод для человека, минимально знакомого с темой

**Прямой ответ: цель достижима с оговорками.** Один WebUI и одна версия OpenAPI могут работать с W2C и NGP без изменений клиента при смене бакенда. Существующие RPC NativeBL закрывают чтение и ряд действий, но полный контракт требует доработок гарантий и предметных моделей. Сокращение `capabilities` или ответ `NO_ROUTE` таким результатом не считается.

OpenAPI менять не нужно: его общей модели достаточно. Основная работа находится не в количестве HTTP-маршрутов, а в одинаковых версиях, конкурентной записи, повторах, длительных операциях, событиях, правах и исполнении автоматизации. Поэтому проект требует 11 пакетов изменений NativeBL и технического состояния бакенда. Бакенд не становится вторым владельцем основной конфигурации.

| Способ реализации | Операций |
|---|---:|
| Существующие контракты без доработок | 22 |
| Расширение OpenAPI или модели consolem | 0 |
| Состояние бакенда | 31 |
| Доработка NativeBL | 66 |
| Компромисс | 0 |
| Открытый вопрос владельца | 8 |
| **Всего продуктовых операций** | **127** |

Уже есть источники для дерева `Unit`, предметных проекций DomainService, групп, макросов, пользователей, прав, поиска, PTZ, лицензий и событий. Не хватает строгого CAS для записи, постоянных операций и истории SSE, полной библиотеки автоматизации, учёток потоков, ретрансляторов и нескольких runtime-проекций. Цена решения — совместимые добавления proto и реализации NativeBL, а не скрытые заглушки. Функциональных компромиссов в карте нет, но восемь операций ждут решений владельца о жизненном цикле доменов и серверов, настройках и модели ассистента.

Главные риски связаны с распределённой записью, исполнителем правил и эксплуатацией новых runtime-сервисов. Проверка должна идти на реальном NativeBL и одинаковом WebUI, потому что успешный unary RPC не доказывает применение настройки устройством. Практический результат — смена VMS без правок WebUI и без изменения смысла запросов, ответов и событий.

Владельцу нужно принять четыре решения: жизненный цикл доменов, регистрация серверов, значение отдельных настроек и размещение модели ассистента. Они собраны в разделе [«Открытые вопросы»](#14-открытые-вопросы). Ниже технический вывод и проверяемый проект для читателя карты операций и карточек препятствий.

## 1. Целевое состояние и критерий достижимости

Один OpenAPI 3.1.0 и один WebUI consolem работают с W2C, NGP и последующими VMS по одинаковым правилам. Бакенд конфигуратора переводит каждую операцию в вызовы соответствующей VMS и возвращает одинаковые по смыслу записи, версии, ошибки и события.

Цель достигнута, когда выполняются все условия:

- все 127 продуктовых операций имеют реализацию или обоснованный открытый вопрос, а четыре test-support операции работают только на стенде;
- чтение после записи возвращает тот же смысл каждого поля, включая вложенные структуры, `null`, отсутствие значения, порядок и ссылки;
- `ETag`, `If-Match`, `428`, `412`, идемпотентность, частичный успех, длительные операции и откат ведут себя одинаково;
- одинаковые внешние действия дают эквивалентные исходы и сообщения SSE;
- невидимый объект остаётся `404 NOT_FOUND`, системная сессия не повышает права, секреты не раскрываются;
- один и тот же набор контрактных и UI-тестов проходит на W2C и NGP без изменения клиента.

`404 NO_ROUTE` и усечение `capabilities` описывают частичную поддержку. Они допустимы только как временная стадия миграции, а не как целевое состояние.

## 2. Краткий вывод

Рекомендуется отдельный сервис бакенда конфигуратора с закрытым OpenAPI наружу и прямым gRPC к NativeBL внутри. HTTP-плагин NGP передаёт ему запросы без предметной логики. Бакенд собирает проекции из `ConfigurationService`, DomainService и предметных сервисов, передаёт JWT пользователя и владеет только техническим состоянием: операциями, повторами, версиями, SSE, поиском, медиасессиями и вспомогательной историей.

Распределение операций: 22 без доработок, 31 через состояние бакенда, 66 через доработку NativeBL и 8 через решение владельца. OpenAPI и общая объектная модель consolem не требуют расширения. Компромиссы с потерей данных не предлагаются.

Главные изменения NativeBL: CAS конфигурации и макросов, атомарный ApplyConfig прав, условный Resize тома, доменный жизненный цикл, библиотека автоматизации, runtime вопросов и статусов, учётки потоков, постоянный обход архива, расширенные критерии сканирования и топология ретрансляторов. Каждое изменение имеет совместимый дифф в разделе 10.

## 3. Источники и ревизии

| Источник | Зафиксированное состояние | Проверка |
|---|---|---|
| consolem | `6a398efed14d34e291d76d64ef6eb9b35c5d7c25` | Совпадает с заданием; дерево чистое |
| `api/openapi.json` | SHA-256 `44acc1d7ce1d8ed1471f70814e79513c998c65398a10d7d3c426679fb5a75e33` | Совпадает с заданием |
| NGP | `7e2f656224de2ddb768d63fee76107ad12a3c822` | Совпадает с заданием; дерево чистое |
| server-vms-course | `94e4617bf59fe8b6bf2202701d8f9cd6a7447c87` | Совпадает; `VMS/11-backend` чист, посторонние изменения вне каталога не использовались |
| W2C `consolem.openapi.json` | Тот же SHA-256 | Копии совпадают байт в байт |

Анализ использует только эти ревизии. Предыдущие заметки 04–07 послужили гипотезами; важные выводы проверены повторно по текущим proto и исходному коду. Старое число операций из заметок не использовалось.

## 4. Метод и полнота проверки

Скрипт `notes/08-работа/inventory_openapi.py` разобрал нормативный JSON, а не перечислил операции вручную. Он сохранил операции, параметры, тела, ответы, заголовки, ошибки, схемы и все вложенные `$ref`. Отдельный проход собрал `oneOf`, `anyOf`, `allOf`, `nullable`, `readOnly`, `writeOnly`, `required`, `enum` и `default`.

Контрольный вывод: **127 продуктовых операций, 4 test-support, 168 схем**. Распределение по методам: 49 GET, 47 POST, 10 PUT, 10 PATCH, 15 DELETE. Для каждой операции и схемы определена исходная строка `openapi.json`. Второй скрипт разобрал 122 proto-файла и нашёл 422 RPC, 1273 сообщения и 99 перечислений.

Карта `operation-map.json` содержит все 131 операции с конкретными RPC, алгоритмом, способом, изменениями и проверкой. `schema-map.json` содержит все 168 схем, включая вложенные структуры и признаки полей. Проверки `build_maps.py` и `build_schema_map.py` подтвердили отсутствие пропусков и ссылок на несуществующие существующие RPC.

Отдельно учтены `ETag`, `If-Match`, `Last-Event-ID`, `Accept-Language`, `Retry-After`, CORS, query-параметры, `application/problem+json`, `StreamMessage` и `AssistEvent` (`/home/roman/Work/consolem/api/BACKEND.md:105`, `/home/roman/Work/consolem/api/BACKEND.md:120`, `/home/roman/Work/consolem/api/BACKEND.md:310`). Утверждения имеют статусы: «подтверждено» по локальным контрактам или коду, «предложено» как проект, «открытый вопрос» как решение владельца.

## 5. Рекомендуемый проект взаимодействия

### 5.1. Компоненты и транспорт

WebUI обращается к `/backend/api` через HttpPlugin. Плагин проверяет cookie-сессию, получает JWT из своего защищённого хранилища и проксирует запрос в сервис бакенда по loopback. Сервис вызывает NativeBL напрямую по gRPC over TLS с `auth_token`, `accept-language`, `x-ngp-client-type: web` и адресом источника.

Транспорт должен поддержать `PATCH`, статусы `409`, `412`, `422`, `428`, потоковые ответы, backpressure и отмену при разрыве. JWT не попадает в браузер, query и журналы. Плагин не повторяет запись автоматически. Эти решения продолжают проект из заметки 07, но карта ниже проверяет предметные вызовы заново.

### 5.2. Идентификаторы и владельцы данных

Внешний UUID вычисляется детерминированно по пространству бакенда и стабильному ключу `<kind>:<target>/<uid>`. Для Unit используется полный `uid`, для предметной проекции — её `access_point`. Переименование и перемещение не меняют внешний id; пересоздание с новым `uid` создаёт новый объект. `access_point` хранится как связь для чтения, а не как замена `uid`.

NGP остаётся владельцем конфигурации, прав, секретов и предметных проверок. Бакенд владеет только техническими данными с явным сроком жизни:

| Состояние | Владелец и время жизни | Синхронизация с прямыми изменениями NGP |
|---|---|---|
| Назначение версий | Бакенд; пока существует объект и его tombstone | ConfigChanged и повторное чтение создают новую версию при смене смысла |
| Операции и idempotencyKey | Бакенд; повторы не менее 10 минут, операции — по правилам истории | Фактические исходы RPC и повторное чтение, не повтор записи вслепую |
| SSE и Last-Event-ID | Бакенд; ограниченный буфер, затем reset | DomainNotifier и факты операций бакенда |
| Discovery и форматирование | Бакенд как координатор; до завершения и срока истории | Progress и VolumeState NativeBL |
| История правил и Access | Бакенд как история внешних проекций | MacroConfig/SecurityConfig остаются основой, история не подменяет их |
| Медиасессии | Бакенд; до expiresAt | Отмена при разрыве, фактический медиапоток NativeBL |
| Курсоры страниц | Бакенд; круг одного представления | Native page tokens или ключ события и подпись фильтра |
| Тестовый стенд | Отдельный контур; срок прогона | Никакой записи в продуктовый NativeBL |

### 5.3. Чтение и обратное преобразование

Чтение сначала получает полный `UnitDescriptor`, дочитывает `stripped`, затем объединяет предметные проекции по `access_point`. Ошибки `unreachable_objects` и `not_found_objects` не превращаются в пустые значения. Для записи адаптер строит минимальный diff по `PropertyDescriptor`, проверяет readOnly, типы и ограничения, вызывает CAS и повторно читает результат.

Обратная проверка обязательна для каждого типа: тип устройства, числовая точность, UUID, ссылки, порядок списков, `null`, пустая строка, пустой список и отсутствие поля различаются. Секреты имеют только writeOnly вход и признак наличия в ответе. Неизвестное поле NativeBL не удаляется молча из проекции, если оно влияет на смысл внешней записи; такой случай становится препятствием.

### 5.4. Версии и запись

CAS выполняет владелец данных. Если запись состоит из нескольких Unit и сервисов, ожидаемые версии включают все видимые части. Возврат содержимого A→B→A создаёт новую версию. Наблюдаемые online, fault, нагрузка и пульс не меняют версию.

При 412 бакенд перечитывает и возвращает `current`. При 428 запись не начинается. При неизвестном исходе сначала читаются журнал и объект. Повтор группового запроса использует сохранённый итог и не выполняет завершённые шаги.

### 5.5. Ошибки, права и секреты

gRPC-статусы и прикладные ошибки преобразуются в `Problem`: UNAUTHENTICATED→401, PERMISSION_DENIED→403, NOT_FOUND→404, INVALID_ARGUMENT→422, FAILED_PRECONDITION→409/412 по контексту, UNAVAILABLE→503 `UPSTREAM_UNAVAILABLE`. `failed` и `failed_reason` связываются с внешним объектом, полем и `params`, а не теряются в общем 200.

Все предметные RPC получают JWT пользователя. Невидимые записи исключаются из списков и возвращают 404 при чтении по id. Секреты не попадают в Problem, `current`, SSE, курсоры, историю, before/after, отладочные логи и модель ассистента.

### 5.6. События и страницы

DomainNotifier даёт факты изменений, а бакенд формирует внешние типы StreamMessage. Версия события соответствует версии записи после принятия изменения, а не наблюдаемому миганию. `stream.reset` означает только реальную потерю истории или смену наблюдаемого контура.

Курсор содержит native page token или устойчивый ключ сортировки и подпись фильтра. Пустая страница с живым nextCursor законна. `total` возвращается только как оценка без фильтра. Дерево строится из реальных Unit, Group, DomainService и не получает постоянных узлов-заглушек.

## 6. Карта всех операций
''')
parts.append(include("operation-map.md", "## Контрольные количества"))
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
    ("Минимальная доработка OpenAPI", "openapi"),
    ("Неизбежная доработка NativeBL", "native"),
    ("Компромисс и его цена", "compromise"),
    ("Совместимость", "compatibility"),
    ("Проверка", "verification"),
    ("Статус уверенности", "confidence"),
]
for index, card in enumerate(OBSTACLES, 1):
    parts.append(f"\n### 8.{index}. {card['id']}. {card['title']}\n\n")
    parts.append(bullets(labels) + "\n")
parts.append('''
## 9. Сводный проект изменений

### 9.1. OpenAPI и consolem

Изменений не требуется. Единая модель уже выражает все операции и схемы. Справочники `Reference` и `capabilities` заполняются фактически реализованными проекциями, а не сокращением целевого контракта. Если Q-03 выявит разный смысл поля, владелец сначала уточняет общую модель с миграцией W2C, но постоянная заглушка недопустима.

### 9.2. Состояние бакенда

Бакенд получает журнал версий, операции и повторы, буфер SSE, discovery/format, медиасессии, историю RuleVersion/Access, курсоры и тестовый контур. Эти данные не являются второй основной конфигурацией: по ним можно восстановить внешнее поведение из NGP, а потеря буфера приводит к честному reset или повторному чтению.

### 9.3. NativeBL

Изменения разделены по владельцам данных. Старые RPC и поля сохраняются; новые поля необязательны, новые сервисы добавляются отдельными proto. Другие клиенты NativeBL могут продолжать старое поведение, пока не перейдут на CAS.

| Пакет | Назначение | Затронутые области |
|---|---|---|
| N-01 | CAS Unit | Оборудование, хранилища, папки, связи |
| N-02 | Домен и регистрация | Домены, серверы, fingerprint |
| N-03 | CAS Group | Папки и членство |
| N-04 | Макросы и runtime | Правила, запуски, prompt, сценарии |
| N-05 | AutomationLibrary | Расписания, особые дни, режимы, окна |
| N-06 | ApplyConfig | Атомарные права |
| N-07 | StreamAccountService | Учётки и секреты потоков |
| N-08 | Resize CAS | Размер тома |
| N-09 | ArchiveWatchService | Постоянный обход |
| N-10 | QueryDescription | Полный скан |
| N-11 | TopologyService | Ретрансляторы |

## 10. Неизбежные изменения NativeBL
''')
for index, change in enumerate(NATIVE_CHANGES, 1):
    parts.append(f"\n### 10.{index}. {change['id']}. {change['title']}\n\n")
    parts.append(f"- **Файлы:** `{change['files']}`.\n- **Почему неизбежно:** {change['reason']}\n- **Операции:** {change['operations']}.\n- **Доказательство:** `{change['evidence']}`.\n- **Изменение реализации:** {change['implementation']}\n\n```proto\n{change['diff']}\n```\n")
parts.append('''
## 11. Влияние на W2C

Текущие нормы W2C объявляют 113 продуктовых операций и 15 `NO_ROUTE`, включая testEvent (`/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:178`). Для единого целевого контракта W2C должен реализовать 14 оставшихся продуктовых операций: createDomain, patchDomain, deleteDomain, createServer, probeServers, checkArchive, createVolume, deleteVolume, formatVolume, pauseOperation, resumeOperation, getSettings, patchSettings и syncCatalog. Четвёртая test-support операция testEvent добавляется только на стенд.

OpenAPI и WebUI не меняются. Нужно обновить `mapping.tsv` и нормы W2C для всех новых предметных проекций, добавить проверки и согласовать уже известные ограничения версий. В частности, W2C фиксирует возможный возврат версии при пересоздании частей (`/home/roman/Work/server-vms-course/VMS/11-backend/README.md:218`). Такое поведение нельзя принять за единый результат: потребуется монотонная история версий и новые тесты A→B→A.

Доработки NativeBL не переносятся в W2C механически. W2C сохраняет свои владельцы данных, но повторяет те же внешные гарантии: CAS, идемпотентность, долговечные операции, события и отсутствие секретов. Новые runtime-контракты NGP скрыты за тем же OpenAPI, поэтому клиент не различает их.

## 12. Порядок достижения и миграция

| Этап | Содержание | Зависимости и критерий перехода |
|---|---|---|
| 0. Контрактный каркас | HTTP-методы, статусы, cookie, SSE, отмена, gRPC TLS | Все 131 маршрут проходят транспортные проверки; секреты отсутствуют в логах |
| 1. Чтение и справочники | 25 существующих операций и базовые проекции | Round-trip схем, реальные права, корректные 404 и неполные данные |
| 2. Версии и операции | N-01, N-03, N-08; журналы операций и повторов | CAS-гонки, A→B→A, 10-минутные повторы, перезапуск |
| 3. События и длительные действия | SSE, discovery, format, live, журналы и курсоры | Last-Event-ID, reset, watch, cancel/retry/revert/redo |
| 4. Автоматизация | N-04 и N-05, история и runtime | Изолированный test, failed retry, prompt, библиотека и каскады |
| 5. Права и учётки | N-06 и N-07, история и LDAP | Атомарный apply, отсутствие повышения и утечек |
| 6. Остальные предметные области | N-02, N-09, N-10, N-11 | Watch/scan, ретрансляторы, домены и серверы после Q-01/Q-02 |
| 7. Взаимозаменяемость | W2C закрывает 14 операций и testEvent на стенде | Одинаковый API и WebUI-тесты проходят на обеих системах |

Каждый этап увеличивает `capabilities` только после прохождения соответствующих тестов. Переход не объявляется завершённым, пока остаются открытые Q-01…Q-04 или операции без полной проекции.

## 13. План проверки

### 13.1. Общий принцип

Один набор запросов выполняется сначала против W2C, затем против NGP с одинаковыми исходными fixture. Ответы валидируются по OpenAPI и сравниваются по смыслу, а не по внутреннему идентификатору версии. Запись проверяется повторным чтением и второй вкладкой WebUI.

### 13.2. Сквозные проверки

- схемы и вложенные `$ref`: все 168, включая oneOf/anyOf/allOf, nullable, readOnly/writeOnly и обязательные поля;
- стабильность id при переименовании, перемещении и пересоздании;
- ETag/If-Match/428/412, A→B→A и конкурентные изменения любой части;
- повтор idempotencyKey в начале, середине и после завершения без второй записи;
- частичный успех, Problem с code/field/params/current и связь ошибки с внешним объектом;
- pause/resume/cancel/retry/revert/redo, восстановление после перезапуска и запрет повторной записи;
- SSE hello/watch/tree/prompt/operation/discovery/reset, Last-Event-ID, дедупликация и исходное `at`;
- права, невидимые объекты, отсутствие системного повышения, отзыв сессии и закрытие SSE;
- секреты отсутствуют в ответах, журналах, diff, SSE, before/after и модели;
- страницы, пустые items, непрозрачные курсоры, total, ids и стабильный порядок на больших наборах;
- live/PTZ/presets/ACFA, отмена потока и фактические отказы устройств;
- один и тот же WebUI selftest и набор API-тестов без изменения клиента.

### 13.3. Проверки изменений NativeBL

N-01/N-03/N-08 проверяются гонкой записи и отсутствием частичного результата. N-02 проверяет каскад moveTo и fingerprint. N-04 проверяет изоляцию test, только failed retry и атомарность первого ответа. N-05 проверяет вычисление режима и каскады. N-06 проверяет откат всего apply при ошибке. N-07 проверяет одноразовый секрет и каскад грантов. N-09 проверяет восстановление watch. N-10 проверяет фактический covered/partial. N-11 проверяет состав топологии и 404.

### 13.4. Test-support

`testReset` восстанавливает fixture, применяет fixturePatch и actAs, отправляет test.reset. `testClock` сдвигает ровно advanceSec и исполняет наступившие действия по времени. `testEvent` меняет только наблюдение и не меняет version. `testStreamElsewhere` делает старый clientId чужим для PUT, а новый принимает watch. Продуктовый контур возвращает TEST_SUPPORT_OFF; при невозможности остановить часы используется разрешённый real-clock профиль.

## 14. Открытые вопросы
''')
for question in OPEN_QUESTIONS:
    parts.append(f"\n### {question['id']}. {question['operations']}\n\n")
    parts.append(f"- **Владелец:** {question['owner']}.\n- **Вопрос:** {question['question']}\n- **Почему источники не отвечают:** {question['why']}\n- **Рекомендация:** {question['recommendation']}\n- **Источник:** `{question['evidence']}`.\n")
parts.append('''
## 15. Список источников

### OpenAPI и WebUI

- `/home/roman/Work/consolem/api/openapi.json` — операции и схемы; строки указаны в картах разделов 6–7.
- `/home/roman/Work/consolem/api/README.md:74` — договорённости и модель данных.
- `/home/roman/Work/consolem/api/BACKEND.md:105` — версии, операции, идемпотентность, каскады, автоматизация, страницы и поток.
- `/home/roman/Work/consolem/api/ACCEPTANCE.md:15` — пользовательские критерии.
- `/home/roman/Work/consolem/api/client.js:81` — HTTP, заголовки, SSE и повторное подключение.

### NativeBL proto

- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:27` — Unit, UnitDescriptor, ChangeConfig и версии.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:15` — потоки, камеры, архивы, устройства и DomainService.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:9` — домен и узлы.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:17` — группы и членство.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:801` — MacroConfig; `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:489` — операции LogicService.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:20` — пользователи, роли, LDAP и права.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:10` — TimeZone и расписания.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:308` — Resize, состояние и форматирование; `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveVolumeService.proto:9` — проверка тома.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/discovery/Discovery.proto:32` — поиск и probe.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/ptz/Telemetry.proto:37` — сессии, движение и пресеты.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/acfa/AcfaService.proto:337` — действия единиц.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Notification.proto:124` — подписка; `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/EventHistory.proto:206` — история.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/Query.proto:190` — критерии сканирования.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/license/LicenseService.proto:160` — ограничения и leases.
- `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/PropertyAttribute.proto:58` — секреты.

### Реализация NativeBL

- `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ConfigurationService.cpp:176` — fanout; `:2456` — ChangeConfig и Commit.
- `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DomainService.cpp:167` — списки и batch-проекции.
- `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/GroupManager.cpp:334` — членство; `:376` — изменение групп.
- `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/LogicService.cpp:1363` — ChangeMacros; `:1437` — LaunchMacro.
- `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/SecurityService.cpp:4392` — объектные права.
- `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DomainNotificationService.cpp:408` — подписка и обновление.
- `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DiscoveryService.cpp:252` — запуск и прогресс поиска.
- `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/TelemetryService.cpp:262` — права и сессии PTZ.
- `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ArchiveSupport.cpp:1017` — состояние и форматирование томов.
- `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:100` — проверка токена.

### W2C

- `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:36` — судьба всех операций.
- `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.3-backend.norms.md:24` — полевое сопоставление.
- `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.4-backend.norms.md:40` — версии, записи, повторы и операции.
- `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.5-backend.norms.md:41` — SSE и досылка.
- `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.6-backend.norms.md:23` — стенд и профиль.
- `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.7-backend.norms.md:30` — ассистент; `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.8-backend.norms.md:34` — права.
- `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.9-backend.norms.md:22` — цикл ассистента; `11.10`–`11.13` — инструменты, проверка, применение и правила текстом.
- `/home/roman/Work/server-vms-course/VMS/11-backend/data/mapping.tsv:1` — машинное полевое сопоставление W2C.

### Промежуточные артефакты исследования

- `notes/08-работа/inventory_openapi.py` и `inventory_nativebl.py` — воспроизводимый разбор.
- `notes/08-работа/openapi-inventory.json` и `nativebl-inventory.json` — исходные машинные реестры.
- `notes/08-работа/operation-map.json` и `schema-map.json` — проверенные карты.
- `notes/08-работа/прогресс.md` — краткий контекст этапов и результатов.

## Приложение A. Отчёт самопроверки критика-рецензента

После сборки документ проверен отдельно от проектирования по четырём рискам: пропущенные RPC, неподтверждённые утверждения, противоречия карты и скрытые заглушки.

| Проверка | Результат |
|---|---|
| Продуктовые операции с явным RPC или требованием стенда | 127/127; test-support 4/4 |
| Схемы с источником и правилом преобразования | 168/168 |
| Ссылки на существующие RPC, отсутствующие в инвентаре | 0; 89 уникальных имени проверено |
| Операции без доработок без конкретного RPC | 0 |
| Расширения OpenAPI/consolem | 0; общей модели достаточно |
| Компромиссы, выданные за полную проекцию | 0; открытые вопросы вынесены явно |
| Операции по способам | 22 существующие + 31 состояние + 66 NativeBL + 8 открытые = 127 |
| Изменения NativeBL без обоснования и диффа | 0; 11 пакетов имеют причину, реализацию и proto diff |
| Постоянные значения-заглушки | Не применяются; отсутствующие данные становятся препятствием или открытым вопросом |
| NO_ROUTE как целевое решение | Не используется |

Критические замечания устранены: runtime test/retry/prompt больше не подменяется LaunchMacro; постоянный watch не подменяется конечным VMDA query; mail.* и жизненный цикл не заполняются догадками; CAS не заменяется предварительным чтением. Оставшиеся неопределённости находятся только в Q-01…Q-04 и не помечены как подтверждённые решения.
''')

FINAL.write_text("\n".join(parts))
print(FINAL)
print(f"bytes={FINAL.stat().st_size}")
