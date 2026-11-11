# Путь к единому OpenAPI для W2C и NGP: повторный анализ контракта 0.6.0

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

| Способ | Операций |
|---|---:|
| без доработок | 32 |
| доработка NativeBL | 61 |
| открытый вопрос | 3 |
| состояние бакенда | 26 |

| operationId                  | Метод и путь                                   | RPC и источники                                                                                                                                                                                                                                     | Алгоритм                                                                                                                                  | Способ             | Изменения                                                                                                                     | Проверка                                                                                                                          | Доказательства                                                                                                                                                                                                                                                                                                                                                                        |
| ---------------------------- | ---------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- | ------------------ | ----------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `getMe`                      | `GET /me`                                      | SecurityService.GetRestrictedConfig; DomainService.GetHostTimeZone                                                                                                                                                                                  | Собрать пользователя из current_user, часы — из UTC бакенда на узле, смещение — из host TimeZone.                                         | без доработок      | —                                                                                                                             | Сравнить login, userId, serverTime и timezone с независимым вызовом тех же RPC.                                                   | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:242`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:874`<br>`/home/roman/Work/consolem/api/openapi.json:93`                                                                                                                          |
| `getExportGrant`             | `GET /me/export`                               | SecurityService.ListUserGlobalPermissions; SecurityService.ListObjectPermissions; DomainService.BatchGetCameras                                                                                                                                     | Вычислить права выгрузки и по камерам ids с учётом supervision и ограничений; не выдавать разрешение по имени операции.                   | без доработок      | —                                                                                                                             | Нет права — refused с причиной; не камера — NOT_SUPPORTED; секреты и токены не возвращаются.                                      | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/GlobalPermissions.proto:53`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:187`<br>`/home/roman/Work/consolem/api/openapi.json:120`                                                                                                             |
| `getReference`               | `GET /reference`                               | DevicesCatalog.ListVendors; DevicesCatalog.ListDevices; AcfaService.ListUnitTypes; LogicService.ListMacros; ConfigurationService.ListUnits                                                                                                          | Собрать каталоги из описаний драйверов и типов; возможности и словари преобразования — из версионируемых данных адаптера, не из заглушек. | без доработок      | —                                                                                                                             | Проверить каждый operationId справочника картой и каждый enum — тестами записи допустимых и недопустимых значений.                | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/DevicesCatalog.proto:100`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/acfa/AcfaService.proto:319`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:491`<br>`/home/roman/Work/consolem/api/openapi.json:162`                   |
| `listOperations`             | `GET /operations`                              | журнал операций бакенда + RPC шагов из карты                                                                                                                                                                                                        | Читать последние 50 операций за 7 суток из долговечного журнала с постраничным порядком.                                                  | состояние бакенда  | Долговечное состояние операций; NativeBL не является владельцем общей очереди.                                                | После перезапуска сохраняются одиночные и групповые операции, стопка revert/redo и авторство.                                     | `/home/roman/Work/consolem/api/BACKEND.md:114`<br>`/home/roman/Work/consolem/api/openapi.json:190`                                                                                                                                                                                                                                                                                    |
| `createOperation`            | `POST /operations`                             | журнал операций + ConfigurationService.ChangeConfig; GroupManager.SetObjectsMembership; ArchiveService.Resize                                                                                                                                       | Проверить все expectedVersions и BUSY до старта, затем исполнять шаги по одному с идемпотентностью.                                       | состояние бакенда  | Долговечные шаги, блокировки корней, память idempotencyKey и секреты отдельно.                                                | 412 до первого шага при любом несовпадении; шаги идут по одному; повтор ключа продолжает без повторной записи.                    | `/home/roman/Work/consolem/api/BACKEND.md:115`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`<br>`/home/roman/Work/consolem/api/openapi.json:254`                                                                                                                                                                     |
| `getOperation`               | `GET /operations/{operationId}`                | журнал операций бакенда                                                                                                                                                                                                                             | Вернуть операцию автора со всеми шагами и текущими связями retryOf/revertOf/redoOf.                                                       | состояние бакенда  | —                                                                                                                             | Чужая операция — 404; состояние после перезапуска совпадает с фактическими шагами.                                                | `/home/roman/Work/consolem/api/BACKEND.md:117`<br>`/home/roman/Work/consolem/api/openapi.json:317`                                                                                                                                                                                                                                                                                    |
| `pauseOperation`             | `POST /operations/{operationId}/pause`         | журнал операций бакенда                                                                                                                                                                                                                             | Установить paused для совместимости, не начинать следующий шаг; текущий NativeBL RPC не отменять.                                         | состояние бакенда  | —                                                                                                                             | После pause следующий шаг не начинается; текущий завершается; resume продолжает с непройденного.                                  | `/home/roman/Work/consolem/api/openapi.json:358`                                                                                                                                                                                                                                                                                                                                      |
| `resumeOperation`            | `POST /operations/{operationId}/resume`        | журнал операций бакенда                                                                                                                                                                                                                             | Снять paused и продолжить с первого невыполненного шага без повторов.                                                                     | состояние бакенда  | —                                                                                                                             | Ни один шаг не выполняется дважды; повтор resume не меняет итог.                                                                  | `/home/roman/Work/consolem/api/openapi.json:404`                                                                                                                                                                                                                                                                                                                                      |
| `cancelOperation`            | `POST /operations/{operationId}/cancel`        | журнал операций бакенда + отмена активного gRPC context                                                                                                                                                                                             | Отменить текущий вызов, неначатые шаги отметить cancel, выполненное сохранить.                                                            | состояние бакенда  | —                                                                                                                             | После cancel нет новых шагов; выполненные читаются; повтор не меняет итог.                                                        | `/home/roman/Work/consolem/api/BACKEND.md:115`<br>`/home/roman/Work/consolem/api/openapi.json:450`                                                                                                                                                                                                                                                                                    |
| `retryFailedOperation`       | `POST /operations/{operationId}/retry-failed`  | журнал операций + RPC исходной операции                                                                                                                                                                                                             | Создать retryOf и повторить только failed/not_run шаги с сохранёнными безопасными входами.                                                | состояние бакенда  | —                                                                                                                             | Успешные шаги не повторяются; секреты запрашиваются заново, если не сохранялись.                                                  | `/home/roman/Work/consolem/api/BACKEND.md:115`<br>`/home/roman/Work/consolem/api/openapi.json:495`                                                                                                                                                                                                                                                                                    |
| `revertOperation`            | `POST /operations/{operationId}/revert`        | журнал before/after + компенсирующие RPC                                                                                                                                                                                                            | Создать revertOf по стопке; откатывать только поля, которые всё ещё равны after.                                                          | состояние бакенда  | —                                                                                                                             | Чужая правка — VERSION_MISMATCH; неоткатываемые поля — NOT_SUPPORTED; стопка соблюдается.                                         | `/home/roman/Work/consolem/api/BACKEND.md:117`<br>`/home/roman/Work/consolem/api/openapi.json:540`                                                                                                                                                                                                                                                                                    |
| `redoOperation`              | `POST /operations/{operationId}/redo`          | журнал before/after + компенсирующие RPC                                                                                                                                                                                                            | Создать redoOf для верхней отменённой операции и применить after при равенстве текущего before.                                           | состояние бакенда  | —                                                                                                                             | Новая правка очищает redo; созданное ранее удалённое не пересоздаётся; порядок redo соблюдается.                                  | `/home/roman/Work/consolem/api/BACKEND.md:117`<br>`/home/roman/Work/consolem/api/openapi.json:585`                                                                                                                                                                                                                                                                                    |
| `getDiscovery`               | `GET /domains/{domainId}/discovery`            | DiscoveryService.GetNodeDiscoveryProgress + журнал последнего поиска                                                                                                                                                                                | Преобразовать state/promille/devices в Discovery и страницы кандидатов.                                                                   | состояние бакенда  | —                                                                                                                             | Idle/searching/done/stopped и кандидаты совпадают с потоком; добавленный candidate исчезает.                                      | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/discovery/Discovery.proto:53`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DiscoveryService.cpp:296`<br>`/home/roman/Work/consolem/api/openapi.json:630`                                                                                                                                                       |
| `startDiscovery`             | `POST /domains/{domainId}/discovery`           | DiscoveryService.DiscoverNode; DiscoveryService.GetNodeDiscoveryProgress + журнал                                                                                                                                                                   | Запустить поиск на выбранных узлах, вернуть 202 и публиковать новые находки в SSE.                                                        | состояние бакенда  | —                                                                                                                             | Второй запуск — 409 BUSY; находки идут по одной; завершение — discovery.finished.                                                 | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/discovery/Discovery.proto:74`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DiscoveryService.cpp:252`<br>`/home/roman/Work/consolem/api/openapi.json:690`                                                                                                                                                       |
| `stopDiscovery`              | `DELETE /domains/{domainId}/discovery`         | новый DiscoveryService.StopNodeDiscovery + журнал поиска                                                                                                                                                                                            | Владелец останавливает сам DiscoverNode и подтверждает состояние INTERRUPTED; отмена чтения прогресса остаётся только отменой подписки.   | доработка NativeBL | Добавить RPC остановки владельца поиска; закрытие GetNodeDiscoveryProgress не останавливает DiscoverNode.                     | После stopped новых находок нет; прежние кандидаты сохраняются; повтор не перезапускает поиск.                                    | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/discovery/Discovery.proto:74`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DiscoveryService.cpp:296`<br>`/home/roman/Work/consolem/api/openapi.json:733`                                                                                                                                                       |
| `listRules`                  | `GET /rules`                                   | LogicService.ListMacros; новый LogicService.GetMacroStates + журнал версий                                                                                                                                                                          | Преобразовать MacroConfig в Rule, прочитать фактический RuleStatus из исполнителя и дополнить историей.                                   | доработка NativeBL | Добавить состояние правил; logOnly/mute/order покрываются N-04.                                                               | Все triggers/conditions/steps читаются без потери типов; status соответствует исполнителю; version не возвращается после undo.    | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:40`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:801`<br>`/home/roman/Work/consolem/api/openapi.json:775`                                                                                                                                  |
| `createRule`                 | `POST /rules`                                  | LogicService.ChangeMacros + expected_macro_etag; журнал истории                                                                                                                                                                                     | Создать MacroConfig с logOnly/mute/order и первую версию истории; проверить RULE_INVALID до записи.                                       | доработка NativeBL | CAS ChangeMacros; история — в бакенде, logOnly/mute/order — в MacroConfig.                                                    | Новое правило и история читаются; некорректное включённое — 422 без записи.                                                       | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:103`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/LogicService.cpp:1363`<br>`/home/roman/Work/consolem/api/openapi.json:812`                                                                                                                                                          |
| `getRule`                    | `GET /rules/{ruleId}`                          | LogicService.BatchGetMacros; новый LogicService.GetMacroStates + журнал версий                                                                                                                                                                      | Собрать один Rule по GUID с полным RuleContent, метаданными и фактическим RuleStatus.                                                     | доработка NativeBL | Добавить GetMacroStates с состоянием каждого правила.                                                                         | Чтение совпадает с listRules; невидимый macro — 404; off содержит modeId/windowId; типы и null сохраняются.                       | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:92`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/LogicService.cpp:568`<br>`/home/roman/Work/consolem/api/openapi.json:861`                                                                                                                                                            |
| `putRule`                    | `PUT /rules/{ruleId}`                          | LogicService.ChangeMacros + expected_macro_etag; журнал истории                                                                                                                                                                                     | Заменить MacroConfig по If-Match, записать новую версию истории и применить historyNote.                                                  | доработка NativeBL | CAS и долговечная история версий.                                                                                             | Restore/undo возвращает содержимое с новой version; stale If-Match ничего не меняет.                                              | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:103`<br>`/home/roman/Work/consolem/api/BACKEND.md:163`<br>`/home/roman/Work/consolem/api/openapi.json:905`                                                                                                                                                                              |
| `listRuleFires`              | `GET /rules/{ruleId}/fires`                    | новый LogicService.ListMacroRuns с типизированной MacroRun + курсор                                                                                                                                                                                 | Читать события, проверки и шаги из типизированной трассы исполнителя; MacroEvent использовать только как источник базовой идентичности.   | доработка NativeBL | Добавить типизированное хранилище и чтение MacroRun; существующий MacroEvent не содержит RuleFire.                            | Трасса events/checks/steps сохраняет коды, параметры и порядок; страницы не дублируются.                                          | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:1209`<br>`/home/roman/Work/consolem/api/BACKEND.md:196`<br>`/home/roman/Work/consolem/api/openapi.json:983`                                                                                                                                                                                  |
| `updateRules`                | `POST /rules/update`                           | LogicService.ChangeMacros + expected_macro_etag; журнал истории                                                                                                                                                                                     | Обновить состояние/logOnly и mute в MacroConfig поэлементно; писать историю только при смене содержимого.                                 | доработка NativeBL | CAS и долговечная память повторов.                                                                                            | Mute истекает без смены version; повтор idempotencyKey не создаёт новую историю.                                                  | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:103`<br>`/home/roman/Work/consolem/api/BACKEND.md:163`<br>`/home/roman/Work/consolem/api/openapi.json:1066`                                                                                                                                                                             |
| `reorderRules`               | `POST /rules/reorder`                          | LogicService.ChangeMacros + expected_macro_etag                                                                                                                                                                                                     | Проверить версии всех правил, затем атомарно заменить order в MacroConfig; сохранить остальное содержимое.                                | доработка NativeBL | Атомарный CAS набора.                                                                                                         | При одной stale версии ничего не меняется; новый порядок виден в listRules.                                                       | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:103`<br>`/home/roman/Work/consolem/api/BACKEND.md:117`<br>`/home/roman/Work/consolem/api/openapi.json:1107`                                                                                                                                                                             |
| `testRule`                   | `POST /rules/test`                             | новый LogicService.TestMacro + EventHistoryService.ReadEvents                                                                                                                                                                                       | Выполнить черновик в изолированном режиме с events/at/branches; log=true сохранить тестовый запуск.                                       | доработка NativeBL | Нужен новый RPC симуляции, потому что LaunchMacro исполняет действия и не принимает черновик.                                 | Действия не меняют устройства; трасса соответствует веткам; log создаёт by=test.                                                  | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:114`<br>`/home/roman/Work/consolem/api/openapi.json:1165`                                                                                                                                                                                                                               |
| `runRule`                    | `POST /rules/{ruleId}/run`                     | LogicService.LaunchMacro; новый LogicService.GetMacroRun + client_id correlation                                                                                                                                                                    | Запустить Macro, связать client_id с MacroRun и вернуть 201 с полной фактической трассой.                                                 | доработка NativeBL | Добавить GetMacroRun/ListMacroRuns и типизированную MacroRun.                                                                 | Один вызов — один запуск; повтор idempotencyKey не создаёт второй; events/checks/steps читаются из MacroRun.                      | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:114`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/LogicService.cpp:1437`<br>`/home/roman/Work/consolem/api/openapi.json:1209`                                                                                                                                                         |
| `listRuleVersions`           | `GET /rules/{ruleId}/versions`                 | журнал версий правил бакенда + LogicService.BatchGetMacros                                                                                                                                                                                          | Вернуть сохранённые RuleVersion с content, note, автором и временем.                                                                      | состояние бакенда  | —                                                                                                                             | Версии идут по number; undo удаляет последнюю отменённую версию; содержимое не меняется задним числом.                            | `/home/roman/Work/consolem/api/BACKEND.md:163`<br>`/home/roman/Work/consolem/api/openapi.json:1264`                                                                                                                                                                                                                                                                                   |
| `retryRuleFire`              | `POST /rules/{ruleId}/fires/{fireId}/retry`    | новый LogicService.RetryMacro + EventHistoryService.ReadEvents                                                                                                                                                                                      | Повторить только failed шаги указанного запуска с новым fire id и связью retryOf.                                                         | доработка NativeBL | Нужен runtime RPC повтора; LaunchMacro повторяет всё и не знает fireId.                                                       | Ожидание и успешные шаги не повторяются; новый запуск содержит только требуемые шаги.                                             | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:788`<br>`/home/roman/Work/consolem/api/openapi.json:1317`                                                                                                                                                                                                                                      |
| `listSchedules`              | `GET /schedules`                               | TimeZoneManager.ListTimeZones + расширенная модель astro/overrides                                                                                                                                                                                  | Преобразовать TZInterval в Schedule и встроенные always/never; полнота astro и overrides обеспечивается расширением TimeZone.             | доработка NativeBL | Добавить astro и overrides в модель TimeZone.                                                                                 | Week/cycle/dates/astro и null читаются с сохранением типов; встроенные не удаляются.                                              | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:10`<br>`/home/roman/Work/consolem/api/openapi.json:1381`                                                                                                                                                                                                                               |
| `createSchedule`             | `POST /schedules`                              | TimeZoneManager.ChangeTimeZones + expected_timezone_etag; TimeZoneManager.ListTimeZones                                                                                                                                                             | Создать TimeZone и intervals с полным набором полей ScheduleWrite и CAS.                                                                  | доработка NativeBL | Расширить модель TZ для overrides и CAS при необходимости.                                                                    | Созданное расписание round-trip не теряет owner и overrides; повтор не дублирует.                                                 | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:69`<br>`/home/roman/Work/consolem/api/openapi.json:1418`                                                                                                                                                                                                                               |
| `getSchedule`                | `GET /schedules/{scheduleId}`                  | TimeZoneManager.BatchGetZones + расширенная модель astro/overrides                                                                                                                                                                                  | Собрать Schedule по id и сохранить встроенные значения без потери astro/overrides.                                                        | доработка NativeBL | Добавить astro и overrides в модель TimeZone.                                                                                 | Чтение совпадает с listSchedules; отсутствующий id — 404.                                                                         | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:58`<br>`/home/roman/Work/consolem/api/openapi.json:1463`                                                                                                                                                                                                                               |
| `putSchedule`                | `PUT /schedules/{scheduleId}`                  | TimeZoneManager.ChangeTimeZones + expected_timezone_etag; TimeZoneManager.BatchGetZones                                                                                                                                                             | Заменить TimeZone/intervals по If-Match, не удаляя ссылки из правил.                                                                      | доработка NativeBL | CAS и полная модель Schedule.                                                                                                 | Stale версия — 412; встроенное — 409 BUILTIN; каскадные ссылки сохраняются.                                                       | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:69`<br>`/home/roman/Work/consolem/api/BACKEND.md:132`<br>`/home/roman/Work/consolem/api/openapi.json:1507`                                                                                                                                                                             |
| `deleteSchedule`             | `DELETE /schedules/{scheduleId}`               | TimeZoneManager.ChangeTimeZones + expected_timezone_etag; LogicService.ChangeMacros                                                                                                                                                                 | Перевести условия на never, режимы — на ручные, удалить TimeZone по правилам каскада.                                                     | доработка NativeBL | Атомарный каскад или зафиксированная сага с чтением исходов.                                                                  | Каскад виден в правилах/режимах/окнах; stale версия ничего не удаляет.                                                            | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:69`<br>`/home/roman/Work/consolem/api/BACKEND.md:132`<br>`/home/roman/Work/consolem/api/openapi.json:1582`                                                                                                                                                                             |
| `listDayGroups`              | `GET /day-groups`                              | новый AutomationLibraryService.ListDayGroups                                                                                                                                                                                                        | Прочитать группы особых дней из предметной библиотеки NGP.                                                                                | доработка NativeBL | Нужна предметная модель DayGroup; GenericSettings не делать вторым владельцем.                                                | Все группы и dates читаются; встроенные данные не смешиваются с пользовательскими.                                                | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:22`<br>`/home/roman/Work/consolem/api/openapi.json:1635`                                                                                                                                                                                                                               |
| `createDayGroup`             | `POST /day-groups`                             | новый AutomationLibraryService.ChangeDayGroups + CAS                                                                                                                                                                                                | Создать DayGroup с уникальным именем и датами.                                                                                            | доработка NativeBL | Новый сервис и версии.                                                                                                        | Группа читается и доступна Schedule.overrides; повтор имени — NAME_TAKEN.                                                         | `/home/roman/Work/consolem/api/openapi.json:1672`                                                                                                                                                                                                                                                                                                                                     |
| `getDayGroup`                | `GET /day-groups/{dayGroupId}`                 | новый AutomationLibraryService.ListDayGroups                                                                                                                                                                                                        | Прочитать одну группу по UUID.                                                                                                            | доработка NativeBL | Новый сервис.                                                                                                                 | Чтение по id совпадает с библиотекой; отсутствие — 404.                                                                           | `/home/roman/Work/consolem/api/openapi.json:1717`                                                                                                                                                                                                                                                                                                                                     |
| `putDayGroup`                | `PUT /day-groups/{dayGroupId}`                 | новый AutomationLibraryService.ChangeDayGroups + CAS                                                                                                                                                                                                | Обновить имя и rules по If-Match.                                                                                                         | доработка NativeBL | CAS и версии.                                                                                                                 | Stale версия — 412; типы дат и повторы сохраняются.                                                                               | `/home/roman/Work/consolem/api/openapi.json:1761`                                                                                                                                                                                                                                                                                                                                     |
| `deleteDayGroup`             | `DELETE /day-groups/{dayGroupId}`              | новый AutomationLibraryService.ChangeDayGroups; TimeZoneManager.ChangeTimeZones                                                                                                                                                                     | Убрать dayGroupId из overrides, затем удалить группу.                                                                                     | доработка NativeBL | Атомарный каскад или сага с явным исходом.                                                                                    | Ссылок в расписаниях нет; другие поля не теряются; отказ — без скрытого частичного удаления.                                      | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:69`<br>`/home/roman/Work/consolem/api/BACKEND.md:133`<br>`/home/roman/Work/consolem/api/openapi.json:1836`                                                                                                                                                                             |
| `getModes`                   | `GET /modes`                                   | новый AutomationLibraryService.GetModes                                                                                                                                                                                                             | Прочитать ObjectMode списком и otherwise с одной версией снимка.                                                                          | доработка NativeBL | Нужна модель режимов объекта; макросы её не покрывают.                                                                        | System modes присутствуют; version одна на снимок; ссылки scheduleId валидны.                                                     | `/home/roman/Work/consolem/api/openapi.json:1889`                                                                                                                                                                                                                                                                                                                                     |
| `putModes`                   | `PUT /modes`                                   | новый AutomationLibraryService.ChangeModes + CAS; LogicService.ChangeMacros                                                                                                                                                                         | Заменить снимок режимов, убрать удалённые modeIds из условий и manual.                                                                    | доработка NativeBL | Новая модель и атомарный каскад.                                                                                              | System mode — BUILTIN; каскад условий работает; stale версия — 412.                                                               | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:801`<br>`/home/roman/Work/consolem/api/BACKEND.md:134`<br>`/home/roman/Work/consolem/api/openapi.json:1919`                                                                                                                                                                                    |
| `getModeCurrent`             | `GET /modes/current`                           | новый AutomationLibraryService.GetModeCurrent                                                                                                                                                                                                       | Вычислить режим по расписанию и manual на сервере в timezone системы.                                                                     | доработка NativeBL | Нужен вычислитель режима, а не клиентское приближение.                                                                        | Смена времени по тестовым часам меняет режим без изменения версии записей.                                                        | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:22`<br>`/home/roman/Work/consolem/api/BACKEND.md:162`<br>`/home/roman/Work/consolem/api/openapi.json:1985`                                                                                                                                                                             |
| `setModeCurrent`             | `POST /modes/current`                          | новый AutomationLibraryService.SetModeCurrent                                                                                                                                                                                                       | Записать manual {modeId,until} или снять его и вернуть вычисленный текущий режим.                                                         | доработка NativeBL | Новый runtime контракт.                                                                                                       | Manual с until работает; null возвращает расписание; событие objectMode отправляется.                                             | `/home/roman/Work/consolem/api/openapi.json:2010`                                                                                                                                                                                                                                                                                                                                     |
| `listMaintenanceWindows`     | `GET /maintenance-windows`                     | новый AutomationLibraryService.ListMaintenanceWindows                                                                                                                                                                                               | Прочитать окна и связанные расписания.                                                                                                    | доработка NativeBL | Нужна предметная модель окна.                                                                                                 | Все окна и ruleIds читаются; пустой список не требует заглушек.                                                                   | `/home/roman/Work/consolem/api/openapi.json:2054`                                                                                                                                                                                                                                                                                                                                     |
| `createMaintenanceWindow`    | `POST /maintenance-windows`                    | новый AutomationLibraryService.ChangeMaintenanceWindows; TimeZoneManager.ChangeTimeZones                                                                                                                                                            | Создать окно и owner-расписание одним пакетом; enabled=false при плане ассистента.                                                        | доработка NativeBL | Атомарное создание и версии.                                                                                                  | Окно и расписание появляются вместе; ошибка не оставляет одну часть.                                                              | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:69`<br>`/home/roman/Work/consolem/api/openapi.json:2093`                                                                                                                                                                                                                               |
| `getMaintenanceWindow`       | `GET /maintenance-windows/{windowId}`          | новый AutomationLibraryService.ListMaintenanceWindows                                                                                                                                                                                               | Прочитать окно по UUID.                                                                                                                   | доработка NativeBL | Новый сервис.                                                                                                                 | Чтение по id совпадает со списком; отсутствие — 404.                                                                              | `/home/roman/Work/consolem/api/openapi.json:2135`                                                                                                                                                                                                                                                                                                                                     |
| `putMaintenanceWindow`       | `PUT /maintenance-windows/{windowId}`          | новый AutomationLibraryService.ChangeMaintenanceWindows + CAS                                                                                                                                                                                       | Обновить окно и ссылки по If-Match, не заменяя owner-расписание молча.                                                                    | доработка NativeBL | CAS и версии.                                                                                                                 | Stale версия — 412; ruleIds null означает все и читается тем же смыслом.                                                          | `/home/roman/Work/consolem/api/openapi.json:2181`                                                                                                                                                                                                                                                                                                                                     |
| `deleteMaintenanceWindow`    | `DELETE /maintenance-windows/{windowId}`       | новый AutomationLibraryService.ChangeMaintenanceWindows; TimeZoneManager.ChangeTimeZones                                                                                                                                                            | Удалить окно и неиспользуемое owner-расписание.                                                                                           | доработка NativeBL | Каскад и проверка ссылок.                                                                                                     | Окно и расписание исчезают; чужое расписание сохраняется.                                                                         | `/home/roman/Work/consolem/api/BACKEND.md:135`<br>`/home/roman/Work/consolem/api/openapi.json:2258`                                                                                                                                                                                                                                                                                   |
| `getAccess`                  | `GET /access`                                  | SecurityService.ListRoles; SecurityService.ListUsers; SecurityService.ListGlobalPermissions; SecurityService.ListGroupsPermissions; SecurityService.ListObjectPermissions; SecurityService.ListLDAPServers + новая модель UserGroup и журнал версии | Собрать Access с RoleRow, отдельной моделью UserGroup и streamGrants; version покрывает все части снимка.                                 | доработка NativeBL | Добавить отдельную модель UserGroup и единую версию SecurityConfig.                                                           | Роль и группа не смешиваются; все ссылки и objectAccessCount соответствуют страницам; version меняется при изменении любой части. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:69`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:145`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:187`<br>`/home/roman/Work/consolem/api/openapi.json:2312`  |
| `getSettings`                | `GET /settings`                                | TimeZoneManager.GetNTP; TimeZoneManager.GetTimeZone; SecurityService.GetPolicies; LogicService.GetConfig + DomainSettingsService                                                                                                                    | Собрать values по владельцам; mail.smtp/mail.hook требует сопоставления с владельцем NGP.                                                 | открытый вопрос    | Решение владельца о mail.* и карте alarms.domain.                                                                             | Каждый ключ читается из подтверждённого источника; неизвестный ключ не заполняется заглушкой.                                     | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:106`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:248`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:348`<br>`/home/roman/Work/consolem/api/openapi.json:2344`            |
| `patchSettings`              | `PATCH /settings`                              | TimeZoneManager.SetNTP; TimeZoneManager.SetTimeZone; SecurityService.ChangeConfig; LogicService.ChangeConfig + CAS                                                                                                                                  | Разобрать values по сервисам, применить одну согласованную версию снимка и перечитать.                                                    | открытый вопрос    | Нужны единый CAS снимка и решение о mail.* и alarms.domain.                                                                   | stale If-Match не меняет ничего; успешная запись round-trip; alarms.domain не теряет коды.                                        | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:124`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:234`<br>`/home/roman/Work/consolem/api/openapi.json:2374`                                                                                                                  |
| `listLicenses`               | `GET /licenses`                                | LicenseService.GetGlobalRestrictions; LicenseService.GetNodeRestrictions                                                                                                                                                                            | Агрегировать constraints feature cameras/acfa: used из leases, total из constraints.                                                      | без доработок      | —                                                                                                                             | used/total совпадают с лицензиями узлов; отказ узла не превращается в нули.                                                       | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/license/LicenseService.proto:184`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/license/LicenseService.proto:193`<br>`/home/roman/Work/consolem/api/openapi.json:2436`                                                                                                                 |
| `listJournal`                | `GET /journal`                                 | EventHistoryService.ReadEvents; EventHistoryService.ReadTextEvents + курсор бакенда                                                                                                                                                                 | Слить события узлов по (occurredAt,id), применить фильтры и выдать устойчивые страницы.                                                   | состояние бакенда  | —                                                                                                                             | Фильтры from/to/source/deviceId работают; нет дублей; withheldCount и truncated не подменяются нулём.                             | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/EventHistory.proto:206`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/EventHistory.proto:493`<br>`/home/roman/Work/consolem/api/openapi.json:2475`                                                                                                                       |
| `assistTurn`                 | `POST /assist/turns`                           | инструменты проекций OpenAPI + внешняя модель по решению владельца                                                                                                                                                                                  | Использовать два харнеса W2C, закрытые read-only инструменты и проверку плана; записи выполняет WebUI отдельными вызовами.                | открытый вопрос    | Выбрать модель, размещение и охват проверки; NativeBL записывать не должен.                                                   | SSE завершается question/plan/refused/error; секреты не уходят модели; новое правило logOnly и окно disabled.                     | `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.7-backend.norms.md:30`<br>`/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.13-backend.norms.md:152`<br>`/home/roman/Work/consolem/api/openapi.json:2602`                                                                                                                                                         |
| `stream`                     | `GET /stream`                                  | DomainNotifier.PullDetailedEvents; DomainNotifier.UpdateSubscription + журнал SSE                                                                                                                                                                   | Сформировать все StreamMessage из config/state событий, операций и discovery; досылать по Last-Event-ID или reset.                        | состояние бакенда  | Долговечный буфер id и watch в памяти потока; события не выдумывать из heartbeat.                                             | hello первое; watch фильтрует устройства и детей; порядок/дедупликация/reset проходят после перезапуска.                          | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Notification.proto:178`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DomainNotificationService.cpp:408`<br>`/home/roman/Work/consolem/api/openapi.json:2643`                                                                                                                                            |
| `testReset`                  | `POST /test/reset`                             | TEST: только стенд NGP + fixture loader                                                                                                                                                                                                             | Загрузить выделенный стенд, сбросить операции/SSE/версии и применить fixturePatch/actAs; продуктовый NativeBL не вызывать.                | тестовый стенд     | —                                                                                                                             | Сброс восстанавливает эталон, test.reset отправляется; вне стенда — TEST_SUPPORT_OFF.                                             | `/home/roman/Work/consolem/api/BACKEND.md:291`<br>`/home/roman/Work/consolem/api/openapi.json:2695`                                                                                                                                                                                                                                                                                   |
| `testClock`                  | `POST /test/clock`                             | TEST: виртуальные часы стенда                                                                                                                                                                                                                       | Сдвинуть часы и выполнить наступившие операции/поиск/формат/LDAP в их порядке; real clock — TEST_SUPPORT_OFF.                             | тестовый стенд     | —                                                                                                                             | Сдвиг ровно на advanceSec; fired перечисляет сработавшее; реальные часы не меняются.                                              | `/home/roman/Work/consolem/api/BACKEND.md:296`<br>`/home/roman/Work/consolem/api/openapi.json:2736`                                                                                                                                                                                                                                                                                   |
| `testEvent`                  | `POST /test/events`                            | TEST: генератор событий стенда + ExternalDetectorService при необходимости                                                                                                                                                                          | Имитировать device.signal/fault/found/lost/parent и scenario.outcome без изменения version наблюдений.                                    | тестовый стенд     | —                                                                                                                             | Событие меняет только наблюдение и отправляет SSE; version сохранённой записи не растёт.                                          | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/detectors/ExternalDetectorService.proto:11`<br>`/home/roman/Work/consolem/api/openapi.json:2777`                                                                                                                                                                                                                 |
| `deleteObjects`              | `POST /objects/delete`                         | ConfigurationService.ChangeConfig; GroupManager.ChangeGroups; LogicService.ChangeMacros + CAS по видам                                                                                                                                              | Определить вид по id, выполнить каскады поэлементно и сохранить done/failed с памятью ключа.                                              | доработка NativeBL | CAS и долговечная память повторов.                                                                                            | Удаление папки/правила/устройства/архива соблюдает каскады; один отказ не останавливает остальные.                                | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:47`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:103`<br>`/home/roman/Work/consolem/api/openapi.json:2821`          |
| `applyAccess`                | `POST /access/apply`                           | SecurityService.ChangeConfig + SetGlobal/Groups/Object/MacrosPermissions + unified expected_security_etag                                                                                                                                           | Собрать diff всего Access, проверить права и применить атомарно; streamGrants — тем же владельцем.                                        | доработка NativeBL | Нужен единый CAS/атомарный пакет прав; текущие RPC раздельны.                                                                 | dryRun ничего не пишет; stale версия — 412; SELF_LOCKOUT и BUILTIN; пароли не попадают в логи.                                    | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:395`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:437`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:501`<br>`/home/roman/Work/consolem/api/openapi.json:2862` |
| `syncCatalog`                | `POST /access/catalogs/{catalogId}/sync`       | SecurityService.StartLDAPSynchronization; SecurityService.GetLDAPSynchronizationState + журнал                                                                                                                                                      | Запустить синхронизацию и отслеживать завершение с событием; состояние каталога читать повторно.                                          | состояние бакенда  | —                                                                                                                             | 202 и последующий ok/error; apply другой правки использует новую версию; повтор не запускает гонку.                               | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:116`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:1150`<br>`/home/roman/Work/consolem/api/openapi.json:2920`                                                                                                                       |
| `listStreamAccounts`         | `GET /stream-accounts`                         | новый StreamAccountService.ListAccounts + SecurityService.ListObjectPermissions                                                                                                                                                                     | Прочитать учётки и гранты без паролей; преобразовать disabled/at/by.                                                                      | доработка NativeBL | Новый владелец учёток; существующего NativeBL RPC нет.                                                                        | Пароли отсутствуют; список соответствует грантам; фильтрация прав сохраняется.                                                    | `/home/roman/Work/consolem/api/openapi.json:2975`                                                                                                                                                                                                                                                                                                                                     |
| `createStreamAccount`        | `POST /stream-accounts`                        | новый StreamAccountService.CreateAccount                                                                                                                                                                                                            | Создать учётку, один раз вернуть пароль no-store и не сохранять его в журнал.                                                             | доработка NativeBL | Новый RPC и безопасная генерация секрета.                                                                                     | Пароль возвращается один раз; повтор имени — NAME_TAKEN; последующий GET его не содержит.                                         | `/home/roman/Work/consolem/api/openapi.json:3012`                                                                                                                                                                                                                                                                                                                                     |
| `patchStreamAccount`         | `PATCH /stream-accounts/{name}`                | новый StreamAccountService.UpdateAccount + CAS                                                                                                                                                                                                      | Изменить disabled по If-Match, не затрагивая пароль и гранты.                                                                             | доработка NativeBL | CAS и версии.                                                                                                                 | Stale версия — 412; disabled round-trip; пароль не меняется.                                                                      | `/home/roman/Work/consolem/api/openapi.json:3056`                                                                                                                                                                                                                                                                                                                                     |
| `deleteStreamAccount`        | `DELETE /stream-accounts/{name}`               | новый StreamAccountService.DeleteAccount; SecurityService.SetObjectPermissions                                                                                                                                                                      | Удалить учётку и её streamGrants каскадом.                                                                                                | доработка NativeBL | Каскад и CAS.                                                                                                                 | Учётка и гранты исчезают; повторное удаление — 404; чужие гранты сохраняются.                                                     | `/home/roman/Work/consolem/api/openapi.json:3107`                                                                                                                                                                                                                                                                                                                                     |
| `resetStreamAccountPassword` | `POST /stream-accounts/{name}/password`        | новый StreamAccountService.ResetPassword                                                                                                                                                                                                            | Сгенерировать новый пароль, вернуть один раз no-store; старый отозвать.                                                                   | доработка NativeBL | Новый RPC; операция намеренно не идемпотентна.                                                                                | Новый пароль работает сразу, старый отклоняется; ответ не журналируется; повтор создаёт новый секрет явно.                        | `/home/roman/Work/consolem/api/openapi.json:3140`                                                                                                                                                                                                                                                                                                                                     |
| `listArchiveWatches`         | `GET /archive-watches`                         | новый ArchiveWatchService.ListWatches                                                                                                                                                                                                               | Прочитать постоянные задачи обхода и курсоры, отдельно от конечных сканов.                                                                | доработка NativeBL | Нужен долговечный обход; ExecuteQueryTyped конечен и не хранит watch.                                                         | through/overrunSec не меняют version; состояние после перезапуска сохраняется.                                                    | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/VMDA.proto:66`<br>`/home/roman/Work/consolem/api/openapi.json:3181`                                                                                                                                                                                                                                         |
| `createArchiveWatch`         | `POST /archive-watches`                        | новый ArchiveWatchService.CreateWatch                                                                                                                                                                                                               | Создать одну задачу на камеру и вид с mask/params/keep и встроенным источником.                                                           | доработка NativeBL | Новый долговечный runtime контракт.                                                                                           | Вторая такая же — 422; keep=hits пишет находки в archiveId; запуск после перезапуска продолжается.                                | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/Query.proto:190`<br>`/home/roman/Work/consolem/api/openapi.json:3260`                                                                                                                                                                                                                                       |
| `patchArchiveWatch`          | `PATCH /archive-watches/{id}`                  | новый ArchiveWatchService.UpdateWatch + CAS                                                                                                                                                                                                         | Обновить enabled/keep/mask/params по If-Match без смены deviceId/detectorKind.                                                            | доработка NativeBL | CAS и версии.                                                                                                                 | Stale версия — 412; курсор не сбрасывается без причины; новая маска применяется.                                                  | `/home/roman/Work/consolem/api/openapi.json:3306`                                                                                                                                                                                                                                                                                                                                     |
| `deleteArchiveWatch`         | `DELETE /archive-watches/{id}`                 | новый ArchiveWatchService.DeleteWatch                                                                                                                                                                                                               | Остановить и удалить watch по If-Match, сохранив уже записанные находки.                                                                  | доработка NativeBL | Новый RPC.                                                                                                                    | Задача исчезает; события в архиве остаются; повтор — 404.                                                                         | `/home/roman/Work/consolem/api/openapi.json:3382`                                                                                                                                                                                                                                                                                                                                     |
| `listArchiveScans`           | `GET /archive-scans`                           | новый VMDAService.ListQueryJobs + журнал сканов бакенда                                                                                                                                                                                             | Читать задачи и типизированные QueryJob.result из владельца VMDA, включая end/covered/asked/events/partial/why.                           | доработка NativeBL | Добавить ListQueryJobs и QueryJobResult; текущий ExecuteQueryResponse содержит только intervals/progress/origin.              | Результат соответствует типизированному ответу; частичные тома названы; задачи переживают перезапуск бакенда.                     | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/VMDA.proto:48`<br>`/home/roman/Work/consolem/api/BACKEND.md:153`<br>`/home/roman/Work/consolem/api/openapi.json:3435`                                                                                                                                                                                       |
| `createArchiveScan`          | `POST /archive-scans`                          | VMDAService.EnumerateSchemes; VMDAService.ExecuteQueryTyped + расширение QueryDescription; VMDAService.ListQueryJobs; ExecuteQueryTypedRequest.job_id и типизированный QueryJobResult                                                               | Преобразовать detectorKind/mask/params в typed query, вернуть 201 и следить за конечным результатом.                                      | доработка NativeBL | Расширить QueryDescription, идентифицировать job и добавить типизированный результат; intervals/progress/origin недостаточны. | Все объявленные detectorKinds имеют проекцию или явное расширение; covered и partial не имитируются.                              | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/Query.proto:190`<br>`/home/roman/Work/consolem/api/openapi.json:3514`                                                                                                                                                                                                                                       |
| `deleteArchiveScan`          | `DELETE /archive-scans/{id}`                   | VMDAService.Cleanup с job_id + журнал сканов                                                                                                                                                                                                        | Отменить конкретную задачу по job_id и удалить запись/результат по правилам стенда.                                                       | доработка NativeBL | Добавить job_id в CleanupRequest; существующие camera/schema IDs не адресуют внешнюю задачу.                                  | Идущий скан прекращается владельцем; результат удаляется; повторное удаление — 404.                                               | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/VMDA.proto:55`<br>`/home/roman/Work/consolem/api/BACKEND.md:153`<br>`/home/roman/Work/consolem/api/openapi.json:3560`                                                                                                                                                                                       |
| `listRulePrompts`            | `GET /rule-prompts`                            | новый LogicService.ListMacroPrompts                                                                                                                                                                                                                 | Прочитать ожидающие ask/escalate сроки, роли и canAnswer текущего пользователя.                                                           | доработка NativeBL | Нужен runtime API вопросов; конфигурационный MacroConfig их не хранит.                                                        | Вопрос создаётся при waiting; logOnly не создаёт prompt; canAnswer соответствует роли.                                            | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:766`<br>`/home/roman/Work/consolem/api/openapi.json:3598`                                                                                                                                                                                                                                      |
| `answerRulePrompt`           | `POST /rule-prompts/{promptId}/answer`         | новый LogicService.AnswerMacroPrompt + DomainNotifier                                                                                                                                                                                               | Атомарно принять первый ответ роли и продолжить запуск; вернуть 202 и prompt.closed позже.                                                | доработка NativeBL | Новый runtime RPC и событие.                                                                                                  | Первый ответ побеждает; повтор — 409; expired/stopped — NOT_RUNNABLE; ack закрывает эскалацию.                                    | `/home/roman/Work/consolem/api/openapi.json:3638`                                                                                                                                                                                                                                                                                                                                     |
| `getTreeChildren`            | `GET /tree/children`                           | ConfigurationService.ListUnitsStream; GroupManager.ListGroups; DomainService.ListCameras; DomainService.ListArchives                                                                                                                                | Собрать узлы layouts из Unit, групп и предметных проекций; курсор сохраняет место и порядок.                                              | без доработок      | —                                                                                                                             | Каждый layout возвращает правильные kind/parentId/hasChildren; пустые страницы допустимы.                                         | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:154`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:17`<br>`/home/roman/Work/consolem/api/openapi.json:3692`                                                                                                                |
| `getTreePaths`               | `GET /tree/paths`                              | ConfigurationService.ListUnitsStream; GroupManager.ListGroups; DomainService.ListCameras                                                                                                                                                            | Построить цепочки родителей для ids; камера в нескольких папках даёт несколько chains.                                                    | без доработок      | —                                                                                                                             | Все chains ведут от корня; невидимые ids пропускаются; ссылки не меняются между вызовами.                                         | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:17`<br>`/home/roman/Work/consolem/api/openapi.json:3795`                                                                                                                                                                                                                               |
| `listAccessUsers`            | `GET /access/users`                            | SecurityService.ListUsers + журнал Access                                                                                                                                                                                                           | Преобразовать User/UserAssignment в AccessUser с пагинацией и q.                                                                          | без доработок      | —                                                                                                                             | Роли, сроки, hasPassword и email соответствуют правам читателя; пароли отсутствуют.                                               | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/User.proto:1`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:340`<br>`/home/roman/Work/consolem/api/openapi.json:3864`                                                                                                                          |
| `listAccessGroups`           | `GET /access/groups`                           | новая модель UserGroup в SecurityService; SecurityService.ListLDAPServers + журнал Access                                                                                                                                                           | Читать отдельные группы пользователей и назначения ролей, source LDAP при наличии; не подменять группу ролью.                             | доработка NativeBL | Добавить UserGroup и операции чтения/изменения в SecurityService.                                                             | memberIds и roleIds согласованы со снимком; source не выдумывается для локальных групп.                                           | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/LDAP.proto:72`<br>`/home/roman/Work/consolem/api/openapi.json:3947`                                                                                                                                                                                                                                     |
| `listAccessHistory`          | `GET /access/history`                          | EventHistoryService.ReadEvents (AuditEvent) + журнал бакенда                                                                                                                                                                                        | Преобразовать AuditEvent пользователей/ролей в AccessHistoryEntry с курсором.                                                             | состояние бакенда  | —                                                                                                                             | actor/time/text соответствуют событию; pagination не дублирует; история apply содержит изменения.                                 | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:220`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/EventHistory.proto:206`<br>`/home/roman/Work/consolem/api/openapi.json:4030`                                                                                                                             |
| `listAccessCellHistory`      | `GET /access/cell-history`                     | журнал изменений ячеек бакенда + EventHistoryService.ReadEvents                                                                                                                                                                                     | Вернуть AccessCellEntry для показанных применений; системные записи помечать отдельно.                                                    | состояние бакенда  | —                                                                                                                             | Каждый apply создаёт ожидаемые cellHistory; время и автор совпадают; тексты без секретов.                                         | `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.8-backend.norms.md:227`<br>`/home/roman/Work/consolem/api/openapi.json:4113`                                                                                                                                                                                                                                               |
| `listRoleObjects`            | `GET /access/roles/{roleId}/objects`           | SecurityService.ListObjectPermissions; SecurityService.ListMacrosPermissionsPaged                                                                                                                                                                   | Собрать objectId и levels роли с курсором native page tokens.                                                                             | без доработок      | —                                                                                                                             | objectAccessCount равен числу уникальных записей; macro:<id> и vw:<id> не теряются.                                               | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:187`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:210`<br>`/home/roman/Work/consolem/api/openapi.json:4196`                                                                                                             |
| `putStreamWatch`             | `PUT /stream/{clientId}/watch`                 | DomainNotifier.UpdateSubscription + реестр потоков бакенда                                                                                                                                                                                          | Заменить фильтры наблюдения только у своего clientId; ids ограничить watchMax.                                                            | состояние бакенда  | —                                                                                                                             | Чужой/другой экземпляр clientId — 404; устройства фильтруются с детьми; новый список не вызывает всплеск.                         | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Notification.proto:134`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DomainNotificationService.cpp:418`<br>`/home/roman/Work/consolem/api/openapi.json:4288`                                                                                                                                            |
| `getScenarios`               | `GET /domains/{domainId}/scenarios`            | LogicService.ListMacros + фильтр сценариев и журнал версий                                                                                                                                                                                          | Преобразовать помеченные MacroConfig в ScenarioDoc с version документа.                                                                   | доработка NativeBL | CAS и типовая пометка сценариев между камерами.                                                                               | Все Scenario поля читаются; version меняется при правке любого сценария; нет смешения с Rule.                                     | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:801`<br>`/home/roman/Work/consolem/api/openapi.json:4336`                                                                                                                                                                                                                                      |
| `putScenarios`               | `PUT /domains/{domainId}/scenarios`            | LogicService.ChangeMacros + expected_macro_etag; DomainService.ListCameras                                                                                                                                                                          | Разобрать ScenarioDoc целиком в помеченные макросы; сверить одну версию документа и deviceId/member.                                      | доработка NativeBL | CAS и атомарная замена всего документа.                                                                                       | stale If-Match — 412; member/ref соответствует deviceId; весь документ заменяется без потерь.                                     | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:103`<br>`/home/roman/Work/consolem/api/openapi.json:4381`                                                                                                                                                                                                                               |
| `getScenariosStatus`         | `GET /domains/{domainId}/scenarios/status`     | новый LogicService.GetScenarioStatus + EventHistoryService.ReadEvents                                                                                                                                                                               | Собрать последние phase/reason/since/outcomes/holding/decidedWithout по исполнителям сценариев.                                           | доработка NativeBL | Нужен runtime API статусов; событий журнала недостаточно для полного снимка.                                                  | Отсутствие исполнителя не выдаётся за watching; кластер без ответа не содержит выдуманных статусов.                               | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:1207`<br>`/home/roman/Work/consolem/api/openapi.json:4462`                                                                                                                                                                                                                                   |
| `listRelays`                 | `GET /domains/{domainId}/relays`               | новый TopologyService.ListRelays                                                                                                                                                                                                                    | Прочитать ретрансляторы домена и состав members из владельца маршрутизации.                                                               | доработка NativeBL | Опубликованного RPC топологии ретрансляторов нет; нужен новый контракт.                                                       | Имена и members соответствуют фактической топологии; пустой список не создаёт заглушек.                                           | `/home/roman/Work/consolem/api/openapi.json:4516`                                                                                                                                                                                                                                                                                                                                     |
| `getRelay`                   | `GET /domains/{domainId}/relays/{name}`        | новый TopologyService.GetRelay                                                                                                                                                                                                                      | Вернуть один ретранслятор по имени с полным списком members.                                                                              | доработка NativeBL | Новый RPC.                                                                                                                    | Состав совпадает с listRelays; неизвестное имя — 404.                                                                             | `/home/roman/Work/consolem/api/openapi.json:4569`                                                                                                                                                                                                                                                                                                                                     |
| `testStreamElsewhere`        | `POST /test/stream-elsewhere`                  | TEST: реестр потоков второго экземпляра                                                                                                                                                                                                             | Пометить текущие потоки чужими для PUT watch; новые потоки работают обычно.                                                               | тестовый стенд     | —                                                                                                                             | Старый clientId получает 404 и переподключается с watch; новый clientId получает 200.                                             | `/home/roman/Work/consolem/api/BACKEND.md:297`<br>`/home/roman/Work/consolem/api/openapi.json:4618`                                                                                                                                                                                                                                                                                   |
| `deleteHold`                 | `DELETE /holds/{holdId}`                       | BookmarkService.DeleteBookmark                                                                                                                                                                                                                      | Снять удержание через DeleteBookmark; защищённая запись помечается к снятию, а не удаляется мгновенно.                                    | без доработок      | —                                                                                                                             | Hold исчезает из списка после обработки; запись не стирается; повторное удаление — 404.                                           | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/bookmarks/BookmarkService.proto:151`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/BookmarkService.cpp:2323`<br>`/home/roman/Work/consolem/api/openapi.json:4633`                                                                                                                                               |
| `verifyHold`                 | `POST /holds/{holdId}/verify`                  | BookmarkService.GetBookmark                                                                                                                                                                                                                         | Проверить состояние защиты по каждому ArchiveBinding и вернуть HoldVerifyResult; не подменять отсутствие записи успехом.                  | без доработок      | —                                                                                                                             | Защищённый диапазон и ошибки соответствуют фактическому состоянию; частичные ошибки названы.                                      | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/bookmarks/Bookmark.proto:70`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/bookmarks/BookmarkService.proto:86`<br>`/home/roman/Work/consolem/api/openapi.json:4673`                                                                                                                    |
| `listKinds`                  | `GET /kinds`                                   | ConfigurationService.ListUnits; AcfaService.ListUnitTypes; DevicesCatalog.ListDevices; LogicService.ListMacros                                                                                                                                      | Собрать реестр UnitKind и Profile из динамических схем и предметных каталогов; ETag — хэш нормализованного описания.                      | без доработок      | —                                                                                                                             | If-None-Match даёт 304; новый плагин меняет ETag; actions/events/schema/access полные.                                            | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/PropertyDescriptor.proto:14`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/acfa/AcfaService.proto:319`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:491`<br>`/home/roman/Work/consolem/api/openapi.json:4720`               |
| `getKind`                    | `GET /kinds/{kind}`                            | ConfigurationService.ListUnits; AcfaService.ListUnitTypes; DevicesCatalog.ListDevices                                                                                                                                                               | Собрать один UnitKind из схемы, factory, действий, событий и правил доступа; ETag общий с listKinds.                                      | без доработок      | —                                                                                                                             | Новый вид читается без кода WebUI; отсутствие вида — 404; Text и x-* сохраняются.                                                 | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/PropertyDescriptor.proto:14`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/DevicesCatalog.proto:100`<br>`/home/roman/Work/consolem/api/openapi.json:4772`                                                                                                                |
| `runKindAction`              | `POST /kinds/{kind}/actions/{action}`          | DiscoveryService.Probe; ArchiveVolumeService.ProbeVolume; новый DomainManager.ProbeNodes; ConfigurationService.BatchGetFactories                                                                                                                    | Маршрутизировать действие по kind/action: probe камеры, check хранилища или probe серверов; проверить params по ActionDescriptor.         | доработка NativeBL | Добавить только ProbeNodes; остальные действия используют существующие RPC.                                                   | Каждое объявленное действие имеет проверенный RPC; отсутствующее действие — 404; ошибки элементов не теряются.                    | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/discovery/Discovery.proto:62`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveVolumeService.proto:40`<br>`/home/roman/Work/consolem/api/openapi.json:4818`                                                                                                                |
| `listUnits`                  | `GET /units`                                   | ConfigurationService.ListUnitsStream; DomainService.ListCameras; DomainService.ListCommonDevices; DomainService.ListComponents; DomainService.ListAcfaComponents; GroupManager.ListGroups                                                           | Объединить Unit и предметные проекции; применить фильтры и ограниченный проход с непрозрачным курсором.                                   | без доработок      | —                                                                                                                             | Произвольные виды, фильтры и fields работают; страница дописывается до limit/бюджета; недоступные части не пропадают молча.       | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:420`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:1070`<br>`/home/roman/Work/consolem/api/openapi.json:4884`                                                                                                                    |
| `createUnits`                | `POST /units`                                  | ConfigurationService.BatchGetFactories; ConfigurationService.ChangeConfig + expected_config_etags; GroupManager.SetObjectsMembership; ConfigurationService.ChangeUnitAggregate для записи нескольких владельцев                                     | Создать Unit с дочерними по factory, разобрать properties по схеме вида и сохранить связи/папки отдельными шагами.                        | доработка NativeBL | CAS всех частей и память повторов.                                                                                            | Round-trip произвольного вида, вложенных детей, null и ссылок; повтор ключа не создаёт дубликат.                                  | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`<br>`/home/roman/Work/consolem/api/openapi.json:5089`                                                                                                                                                                                                                      |
| `getUnit`                    | `GET /units/{uid}`                             | ConfigurationService.ListUnits; DomainService.BatchGetCameras; DomainService.BatchGetCommonDevices; DomainService.BatchGetAcfaComponents; GroupManager.ListGroups                                                                                   | Собрать Unit из дерева и предметной проекции по uid/access_point, схема — PropertyDescriptor, секреты — только признак.                   | без доработок      | —                                                                                                                             | Произвольный вид читается без заглушек; stripped дочитывается; невидимый объект — 404.                                            | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:27`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:659`<br>`/home/roman/Work/consolem/api/openapi.json:5130`                                                                                                                      |
| `patchUnit`                  | `PATCH /units/{uid}`                           | ConfigurationService.ListUnits; ConfigurationService.ChangeConfig + expected_config_etags; ArchiveService.Resize + expected_old_size; ConfigurationService.ChangeUnitAggregate для записи нескольких владельцев                                     | Применить Merge Patch к name/folders/properties по схеме вида, CAS всех частей, затем прочитать Unit.                                     | доработка NativeBL | CAS и условный Resize.                                                                                                        | null и отсутствие различаются; readOnly отклоняется; stale версия — 412; секреты не попадают в current.                           | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`<br>`/home/roman/Work/consolem/api/BACKEND.md:105`<br>`/home/roman/Work/consolem/api/openapi.json:5174`                                                                                                                                                                    |
| `deleteUnit`                 | `DELETE /units/{uid}`                          | ConfigurationService.ChangeConfig + expected_config_etags; GroupManager.SetObjectsMembership; DomainManager.DropNode; ConfigurationService.ChangeUnitAggregate для записи нескольких владельцев                                                     | Выполнить каскад по kind и parentId с CAS; домен получает moveTo; сервер исключается владельцем домена.                                   | доработка NativeBL | CAS каскада; доменное удаление появляется только после решения владельца.                                                     | Каскады сохраняют ссылки и gone; stale версия ничего не удаляет; последний домен — 409.                                           | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`<br>`/home/roman/Work/consolem/api/BACKEND.md:125`<br>`/home/roman/Work/consolem/api/openapi.json:5250`                                                                                                                                                                    |
| `moveUnit`                   | `POST /units/{uid}/move`                       | ConfigurationService.ChangeConfig + expected_config_etags; DomainManager.AddNode/DropNode с fingerprint CAS; ConfigurationService.ChangeUnitAggregate для записи нескольких владельцев                                                              | Для обычного Unit менять parent; для сервера принимать/исключать через домен с fingerprint; возвращать новый объект или createdId.        | доработка NativeBL | CAS и проверка fingerprint в DomainManager.                                                                                   | PARENT_MISMATCH и FINGERPRINT_MISMATCH не меняют данные; stale версия — 412; повтор не дублирует перенос.                         | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:17`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`<br>`/home/roman/Work/consolem/api/openapi.json:5315`                                                                                                               |
| `runUnitAction`              | `POST /units/{uid}/actions/{action}`           | AcfaService.PerformAction; StateControlService.SetState; ArchiveService.FormatVolumes; ConfigurationService.ChangeConfig reset_units                                                                                                                | Маршрутизировать действие по kind и Unit; format возвращает долгую операцию; output/ARM выполняются предметным RPC.                       | без доработок      | —                                                                                                                             | Неизвестная команда — 404; отказ устройства — DEVICE_REFUSED; format отслеживается до VolumeState.                                | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/acfa/AcfaService.proto:337`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/state/StateControl.proto:46`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:417`<br>`/home/roman/Work/consolem/api/openapi.json:5393`                  |
| `startUnitLive`              | `POST /units/{uid}/live`                       | MediaService.Stream; MediaService.RequestTunnel + WHEP-шлюз                                                                                                                                                                                         | Открыть поток по access_point и выбранному streamId, выдать WHEP URL/token/expiresAt и шлюз.                                              | состояние бакенда  | —                                                                                                                             | Поток соответствует профилю и сети; токен истекает; разрыв отменяет gRPC; OTHER_CLUSTER/NETWORK сохраняются.                      | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/media/MediaService.proto:215`<br>`/home/roman/Work/consolem/api/openapi.json:5472`                                                                                                                                                                                                                               |
| `moveUnitLive`               | `PUT /units/{uid}/live`                        | MediaService.RequestTunnel; MediaService.Stream + реестр раздач WHEP                                                                                                                                                                                | Переразместить раздачу на сеть, закрыть старые сессии и вернуть новый LiveResult.                                                         | состояние бакенда  | —                                                                                                                             | Старые соединения закрываются; labels новой сети видны при OTHER_NETWORK; токен не журналируется.                                 | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/media/MediaService.proto:227`<br>`/home/roman/Work/consolem/api/openapi.json:5531`                                                                                                                                                                                                                               |
| `startUnitTalk`              | `POST /units/{uid}/talk`                       | MediaService.PushStream; MediaService.RequestTunnel; MediaService.ConnectEndpoint + WHEP-шлюз                                                                                                                                                       | Опубликовать микрофон через PushStream и подключить к динамику; выдать адрес, токен и срок.                                               | состояние бакенда  | —                                                                                                                             | Работает через NAT; занятость возвращает 409; закрытие страницы отменяет поток и публикацию.                                      | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/media/MediaService.proto:171`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/media/MediaService.proto:231`<br>`/home/roman/Work/consolem/api/openapi.json:5585`                                                                                                                         |
| `getUnitTimeline`            | `GET /units/{uid}/timeline`                    | ArchiveService.GetHistory2; ArchiveService.GetHistoryStream; DomainService.BatchGetArchives + курсор                                                                                                                                                | Слить интервалы записей и резервов в spans, сохранить unavailable и выдать устойчивую страницу.                                           | состояние бакенда  | —                                                                                                                             | Спаны не дублируются; unavailable называет источник; резервы не маскируют пропуски.                                               | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:197`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:608`<br>`/home/roman/Work/consolem/api/openapi.json:5639`                                                                                                                 |
| `getUnitPlayback`            | `GET /units/{uid}/playback`                    | ArchiveService.CreateReaderEndpoint; MediaService.Stream + playback HTTP-шлюз                                                                                                                                                                       | Открыть reader по span/moment, выдать временный URL и отдавать фрагменты с контролем токена.                                              | состояние бакенда  | —                                                                                                                             | Каждый момент играет один раз; отсечения видны; ссылка истекает; разрыв отменяет поток.                                           | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:90`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/media/MediaService.proto:215`<br>`/home/roman/Work/consolem/api/openapi.json:5724`                                                                                                                      |
| `listUnitHolds`              | `GET /units/{uid}/holds`                       | BookmarkService.ListBookmarks; BookmarkService.GetBookmark                                                                                                                                                                                          | Отобрать защищённые закладки как Hold, собрать recordingIds и состояние из ArchiveBinding.                                                | без доработок      | —                                                                                                                             | Состояния inProgress/protected/failed/expired соответствуют binding; записи и заметка сохраняются.                                | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/bookmarks/Bookmark.proto:70`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/bookmarks/BookmarkService.proto:57`<br>`/home/roman/Work/consolem/api/openapi.json:5788`                                                                                                                    |
| `createUnitHold`             | `POST /units/{uid}/holds`                      | BookmarkService.CreateBookmark с protection=PROTECTED + исправленная реализация защиты                                                                                                                                                              | Создать удержание как защищённый Bookmark; recordings и состояние защиты читаются из bindings.                                            | доработка NativeBL | Исправить BookmarkService: не затирать protection и запускать существующий protection scheduler.                              | После создания интервал действительно защищён; текущая реализация больше не снимает protection при создании.                      | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/bookmarks/Bookmark.proto:127`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/BookmarkService.cpp:2187`<br>`/home/roman/Work/consolem/api/openapi.json:5848`                                                                                                                                                      |
| `listUnitBookmarks`          | `GET /units/{uid}/bookmarks`                   | BookmarkService.ListBookmarks                                                                                                                                                                                                                       | Преобразовать Bookmark в moment/span с range, note и камерой; применить фильтры окна.                                                     | без доработок      | —                                                                                                                             | Момент/span, время и права соответствуют; nextCursor сохраняет native token; пустое окно законно.                                 | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/bookmarks/BookmarkService.proto:57`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/bookmarks/Bookmark.proto:127`<br>`/home/roman/Work/consolem/api/openapi.json:5919`                                                                                                                   |
| `createUnitBookmark`         | `POST /units/{uid}/bookmarks`                  | BookmarkService.CreateBookmark                                                                                                                                                                                                                      | Создать обычный Bookmark с диапазоном и камерой; protection не запрашивается этой операцией.                                              | без доработок      | —                                                                                                                             | Moment/span и to валидируются; новая отметка видна в списке; повтор по правилам запроса не дублирует.                             | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/bookmarks/BookmarkService.proto:137`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/BookmarkService.cpp:2150`<br>`/home/roman/Work/consolem/api/openapi.json:6005`                                                                                                                                               |
| `fetchUnitArchive`           | `POST /units/{uid}/archive-fetch`              | новый ArchiveService.Fetch + журнал длительной операции                                                                                                                                                                                             | Заказать забор периода из edge в archiveId с пределом на человека; итог и отказ читаются отдельно.                                        | доработка NativeBL | Нужен предметный RPC копирования интервала: CreateReaderEndpoint только читает.                                               | accepted/refused соответствуют подаче; отказ регистратора приходит позже; повтор не заказывает копию дважды.                      | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:90`<br>`/home/roman/Work/consolem/api/openapi.json:6066`                                                                                                                                                                                                                            |
| `putUnitPtz`                 | `PUT /units/{uid}/ptz`                         | TelemetryService.AcquireSessionId; TelemetryService.KeepAlive; TelemetryService.Move/Zoom/Focus                                                                                                                                                     | Получить или продлить сессию и передать скорости; expiration_time становится expiresAt.                                                   | без доработок      | —                                                                                                                             | Продление сохраняет сессию; скорости соответствуют; чужая камера/нет прав — отказ.                                                | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/ptz/Telemetry.proto:37`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/TelemetryService.cpp:418`<br>`/home/roman/Work/consolem/api/openapi.json:6127`                                                                                                                                                            |
| `deleteUnitPtz`              | `DELETE /units/{uid}/ptz`                      | TelemetryService.ReleaseSessionId                                                                                                                                                                                                                   | Освободить аренду пользователя на камеру.                                                                                                 | без доработок      | —                                                                                                                             | Движение прекращается; повтор обрабатывается по коду RPC; чужая сессия не отзывается.                                             | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/ptz/Telemetry.proto:419`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/TelemetryService.cpp:461`<br>`/home/roman/Work/consolem/api/openapi.json:6183`                                                                                                                                                           |
| `putUnitPreset`              | `PUT /units/{uid}/presets/{n}`                 | TelemetryService.SetPreset2; TelemetryService.ConfigurePreset; TelemetryService.GetPresetsInfo                                                                                                                                                      | Пустое тело — сохранить позицию; name — только подпись без движения; вернуть объект.                                                      | без доработок      | —                                                                                                                             | Подпись не двигает камеру; пустое тело сохраняет позицию; отказ устройства виден.                                                 | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/ptz/Telemetry.proto:155`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/ptz/Telemetry.proto:208`<br>`/home/roman/Work/consolem/api/openapi.json:6218`                                                                                                                                   |
| `deleteUnitPreset`           | `DELETE /units/{uid}/presets/{n}`              | TelemetryService.RemovePreset; TelemetryService.GetPresetsInfo                                                                                                                                                                                      | Удалить пресет и вернуть объект; отказ устройства — DEVICE_REFUSED.                                                                       | без доработок      | —                                                                                                                             | Пресет исчезает; пустая подпись и положение различаются; ошибка не маскируется.                                                   | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/ptz/Telemetry.proto:223`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/TelemetryService.cpp:262`<br>`/home/roman/Work/consolem/api/openapi.json:6288`                                                                                                                                                           |
| `putUnitRecordingTarget`     | `PUT /units/{uid}/recording-target`            | ConfigurationService.ChangeConfig + expected_config_etags; DomainService.BatchGetCameras; ConfigurationService.ChangeUnitAggregate для записи нескольких владельцев                                                                                 | Изменить primary/copies по кластерам и вернуть Unit; null снимает назначение.                                                             | доработка NativeBL | CAS размещения и связанных записей.                                                                                           | Дубликат кластера и несуществующий сервер — 422; порядок copies сохраняется; stale версия — 412.                                  | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:132`<br>`/home/roman/Work/consolem/api/openapi.json:6350`                                                                                                                                                                                                                                    |
| `getUnitRecordingDays`       | `GET /units/{uid}/recording-days`              | ArchiveService.GetCalendar                                                                                                                                                                                                                          | Вернуть сутки с записью по access_point и диапазону календаря.                                                                            | без доработок      | —                                                                                                                             | Даты соответствуют GetCalendar; не камера — NOT_SUPPORTED; отсутствие записей — пустой список.                                    | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:256`<br>`/home/roman/Work/consolem/api/openapi.json:6408`                                                                                                                                                                                                                           |
| `listUnitPosRaw`             | `GET /units/{uid}/pos/raw`                     | EventHistoryService.ReadTextEvents                                                                                                                                                                                                                  | Прочитать строки TextEvent источника по access_point и limit, сохранить порядок и occurredAt.                                             | без доработок      | —                                                                                                                             | limit работает; строки не обрезаются по смыслу; права и несуществующий источник соответствуют контракту.                          | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/EventHistory.proto:238`<br>`/home/roman/Work/consolem/api/openapi.json:6471`                                                                                                                                                                                                                              |
| `checkExport`                | `POST /exports/check`                          | DomainService.BatchGetCameras; ArchiveService.GetHistory2; SecurityService.ListUserGlobalPermissions + проверка Options                                                                                                                             | Проверить камеры, записи, права и Options без StartSession; вернуть errors по JSON Pointer.                                               | без доработок      | —                                                                                                                             | Проверка не создаёт сессию и файлы; ошибки камеры, области и периода имеют точные field.                                          | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/mmexport/Export.proto:361`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:197`<br>`/home/roman/Work/consolem/api/openapi.json:6528`                                                                                                                        |
| `listExports`                | `GET /exports`                                 | ExportService.ListSessions                                                                                                                                                                                                                          | Преобразовать страницы SessionInfo в ExportPage с порядком и фильтром автора.                                                             | без доработок      | —                                                                                                                             | nextCursor соответствует native token; пустая страница законна; чужие сессии не видны.                                            | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/mmexport/ExportService.proto:52`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ExportService.cpp:1750`<br>`/home/roman/Work/consolem/api/openapi.json:6569`                                                                                                                                                     |
| `createExport`               | `POST /exports`                                | ExportService.StartSession + память idempotencyKey                                                                                                                                                                                                  | Преобразовать ExportCreate в Options, создать сессию, вернуть 202 и отслеживать состояние.                                                | состояние бакенда  | —                                                                                                                             | Повтор ключа не создаёт вторую сессию; части получают независимые исходы; supervisor не считается подтверждением.                 | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/mmexport/ExportService.proto:69`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ExportService.cpp:1799`<br>`/home/roman/Work/consolem/api/openapi.json:6637`                                                                                                                                                     |
| `getExport`                  | `GET /exports/{exportId}`                      | ExportService.GetSessionState; ExportService.ListSessions                                                                                                                                                                                           | Собрать Export из Session, State и Result.files; доступен только автору по правилам сессии.                                               | без доработок      | —                                                                                                                             | Состояние, части, ошибки и файлы совпадают; чужой заказ — 404.                                                                    | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/mmexport/ExportService.proto:45`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ExportService.cpp:1945`<br>`/home/roman/Work/consolem/api/openapi.json:6695`                                                                                                                                                     |
| `deleteExport`               | `DELETE /exports/{exportId}`                   | ExportService.DestroySession                                                                                                                                                                                                                        | Удалить сессию после остановки и очистки; файл по правилам сессии удаляется владельцем.                                                   | без доработок      | —                                                                                                                             | Удалённая выгрузка возвращает 404; повтор не затрагивает другую сессию.                                                           | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/mmexport/ExportService.proto:99`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ExportService.cpp:1999`<br>`/home/roman/Work/consolem/api/openapi.json:6737`                                                                                                                                                     |
| `cancelExport`               | `POST /exports/{exportId}/cancel`              | ExportService.StopSession                                                                                                                                                                                                                           | Остановить выгрузку и вернуть фактическое состояние.                                                                                      | без доработок      | —                                                                                                                             | После cancel новых частей нет; уже созданные файлы остаются; повтор возвращает то же состояние.                                   | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/mmexport/ExportService.proto:89`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ExportService.cpp:1972`<br>`/home/roman/Work/consolem/api/openapi.json:6775`                                                                                                                                                     |
| `retryExport`                | `POST /exports/{exportId}/retry-failed`        | ExportService.StartSession + исходная Options и журнал retryOf                                                                                                                                                                                      | Создать новую сессию только для failed частей исходного заказа; supervisor передаётся заново.                                             | состояние бакенда  | —                                                                                                                             | Успешные части не повторяются; прежний supervisor не принимается как подтверждение; повтор ключа безопасен.                       | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/mmexport/ExportService.proto:69`<br>`/home/roman/Work/consolem/api/openapi.json:6823`                                                                                                                                                                                                                            |
| `getExportFileLink`          | `POST /exports/{exportId}/files/{fileId}/link` | ExportService.DownloadFile + HTTP-шлюз файла бакенда                                                                                                                                                                                                | Проверить срок и автора, выдать короткую ссылку и стримить файл через DownloadFile с Range.                                               | состояние бакенда  | —                                                                                                                             | Ссылка истекает; чужой файл — 404; Range и attachment работают; путь не раскрывает локальный каталог.                             | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/mmexport/ExportService.proto:108`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ExportService.cpp:2026`<br>`/home/roman/Work/consolem/api/openapi.json:6909`                                                                                                                                                    |
| `getCreatable`               | `GET /units/{uid}/creatable`                   | ConfigurationService.ListUnits; ConfigurationService.BatchGetFactories; AcfaService.ListUnitTypes                                                                                                                                                   | Собрать виды из factory и родительских ограничений, перевести свойства в creatable items.                                                 | без доработок      | —                                                                                                                             | Вид без create не возвращается; родитель и unitOptions соответствуют factory; пустой результат законен.                           | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:316`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/acfa/AcfaService.proto:319`<br>`/home/roman/Work/consolem/api/openapi.json:6965`                                                                                                                  |
| `getUnitSchema`              | `GET /units/{uid}/schema`                      | ConfigurationService.ListUnits; DynamicParametersService.AcquireDynamicParameters при необходимости                                                                                                                                                 | Преобразовать актуальные PropertyDescriptor конкретного Unit в JSON Schema с ограничениями и x-*.                                         | без доработок      | —                                                                                                                             | Схема объекта отражает текущие ограничения; readOnly/writeOnly и диапазоны сохраняются.                                           | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/DynamicParametersService.proto:52`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/PropertyDescriptor.proto:14`<br>`/home/roman/Work/consolem/api/openapi.json:7006`                                                                                                       |
| `validateUnits`              | `POST /units/validate`                         | ConfigurationService.ListUnits; ConfigurationService.BatchGetFactories + валидатор схемы и ссылок                                                                                                                                                   | Проверить UnitsValidateRequest по схемам вида, parents, refs, rights и ограничениям без ChangeConfig.                                     | без доработок      | —                                                                                                                             | Ничего не записывается; errors содержит все ошибки с field/keyword; dry-run не создаёт id.                                        | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/PropertyDescriptor.proto:14`<br>`/home/roman/Work/consolem/api/openapi.json:7056`                                                                                                                                                                                                                         |
| `testPutKind`                | `PUT /test/kinds/{kind}`                       | TEST: реестр видов стенда                                                                                                                                                                                                                           | Добавить/заменить UnitKind на стенде, пересчитать ETag и отправить kinds.changed; продуктовый NativeBL не менять.                         | тестовый стенд     | —                                                                                                                             | Черновик не теряется; If-None-Match использует новый ETag; пропавший вид запрещает запись.                                        | `/home/roman/Work/consolem/api/BACKEND.md:121`<br>`/home/roman/Work/consolem/api/openapi.json:7097`                                                                                                                                                                                                                                                                                   |


## 7. Полевое сопоставление структур

| Схема | Источник NativeBL | Преобразование, включая вложенные структуры | Способ | Поля и признаки | Доказательства |
|---|---|---|---|---|---|
| `Problem` | gRPC и предметные ошибки | code/message/field/params/current — прежние; errors[] содержит все ошибки с указателями; field на ядре — JSON Pointer, включая /moveTo. | без доработок | /code (required); /message (required); /field; /params; /current; /errors | `/home/roman/Work/consolem/api/openapi.json:7181` |
| `Me` | SecurityService.GetRestrictedConfig.current_user; DomainService.GetHostTimeZone | userId — стабильный UUID login; login/name — из current_user; serverTime — UTC сервера бакенда; timezone — смещение узла. | без доработок | /userId (required); /login (required); /name (required); /serverTime (required); /timezone (required) | `/home/roman/Work/consolem/api/openapi.json:7222` |
| `RecordMode` | ArchiveBinding и свойства записи Unit | none — нет записи; always — постоянная; motion — по событию; sched — по timezone; replica — has_replica_sources; backup — режим failover. | без доработок | скалярное значение | `/home/roman/Work/consolem/api/openapi.json:7255` |
| `RuleTrigger` | MacroCondition + UnitKind.events | source=unit; kinds/implements выбирают виды; event — EventDescriptor.id; match — типизированные params; target — uid/area. | без доработок | /source (required, enum="unit"); /kinds; /implements; /event (required); /target (required); /match (required) | `/home/roman/Work/consolem/api/openapi.json:7267` |
| `RuleAction` | logic.Action и UnitKind.actions | type=unitAction использует action+target+params; системные действия используют source/action и поля MacroAction; ссылки — uid, а не имена. | без доработок | anyOf: 2 вариант(ов) | `/home/roman/Work/consolem/api/openapi.json:7330` |
| `Rule` | MacroConfig + GetMacroStates + история | whenLogic/condLogic — логика блоков; runAt.everyMin/randomShift — расписание; status приходит из GetMacroStates и содержит off/modeId/windowId; targets/actions используют uid и UnitKind. | доработка NativeBL | /id (required); /name (required); /enabled (required); /logOnly (required); /logOnlySince (required); /start (required, enum="event"/"schedule"/"manual"); /runMode (required, enum="always"/"manual"); /operatorMenu (required); /ratePerMinute (required); /windowSec (required); /whenLogic (enum="any"/"all"); /condLogic (enum="any"/"all"); /runAt (required); /repeat (required, enum="skip"/"restart"/"queue"); /triggers (required); /conditions (required); /steps (required); /owner (required); /purpose (required); /serverId (required); /runAsRoleId (required); /allowChain (required); /createdAt (required); /createdBy (required); /changedAt (required); /changedBy (required); /mute (required); /order (required); /version (required); /labels; /validForSec; /status | `/home/roman/Work/consolem/api/openapi.json:7496` |
| `RuleFire` | Новая типизированная LogicService.MacroRun | id/ruleId/at/by/logOnly/sourceDeviceIds/events/checks/steps/result читаются из MacroRun; существующий MacroEvent не содержит полной трассы. | доработка NativeBL | /id (required); /ruleId (required); /at (required); /by (required, enum="event"/"sched"/"manual"/"test"); /logOnly (required); /sourceDeviceIds (required); /events (required); /checks (required); /steps (required); /result (required, enum="ok"/"part"/"fail"/"skip"/"watch"/"waiting") | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:1209`<br>`/home/roman/Work/consolem/api/openapi.json:7749` |
| `DiscoveryCandidate` | discovery.DeviceDescription | id — UUID от node+ip+mac+driver; type — из categories; name — vendor model или driver; ip/port/mac/vendor/model/support — одноимённые поля; login/password не возвращать. | без доработок | /id (required); /type (required); /name (required); /ip (required); /port (required); /mac (required); /vendor (required); /model (required); /support (required, enum="ok"/"manual"/"bad"); /login; /password | `/home/roman/Work/consolem/api/openapi.json:7988` |
| `Discovery` | DiscoveryService.GetNodeDiscoveryProgress + журнал последнего поиска | domainId — выбранный домен; state/progress — state/promille; startedAt/finishedAt — время начала и finished_time; candidates — DeviceDescription с постраничным курсором. | состояние бакенда | /domainId (required); /state (required, enum="idle"/"searching"/"done"/"stopped"); /progress (required); /startedAt; /finishedAt; /candidates (required); /nextCursor; /total | `/home/roman/Work/consolem/api/openapi.json:8049` |
| `RoleGlobal` | GlobalPermissions и классы доступа | feat/alert/bm/unr/ur — существующие права; kindAccess — уровни по классам; старые категорийные d* не эмулируются, если класс существует. | без доработок | /unr (required); /feat (required); /ur (required, enum="NO"/"DEV"/"ALL"); /map (required); /alert (required); /bm (required); /depth (required); /restr (required) | `/home/roman/Work/consolem/api/openapi.json:8109` |
| `Role` | SecurityService.Role + permissions | kindAccess — уровни по классам доступа из UnitKind; folderAccess/objectAccess — uid; старые dCam/dTel не смешиваются с новой картой. | без доработок | /id (required); /name (required); /comment (required); /loginSchedule (required); /supervision (required); /global (required); /folderAccess (required); /objectAccess (required); /spread; /kindAccess (required) | `/home/roman/Work/consolem/api/openapi.json:8171` |
| `AccessUser` | security.User; UserAssignment; LDAPServer | id/login/name/email/enabled/expires — User; roleIds/roleUntil — назначения; hasPassword — факт наличия без значения; catalogId — LDAP; passwordByAdmin — из аудита/политики; password не возвращать. | без доработок | /id (required); /login (required); /name (required); /email (required); /enabled (required); /roleIds (required); /roleUntil (required); /lastLoginDate (required); /expiresDate (required); /createdDate; /webSessions (required); /mobileSessions (required); /catalogId (required); /syncedGroupId; /hasPassword (required); /passwordByAdmin | `/home/roman/Work/consolem/api/openapi.json:8296` |
| `UserGroup` | Новая SecurityService.UserGroup; LDAP group | id/name/comment — отдельная группа, а не Role; memberIds — пользователи с назначением; roleIds/rolesUntil — назначения ролей; source — LDAP или null; version — SecurityConfig. | доработка NativeBL | /id (required); /name (required); /comment (required); /roleIds (required); /rolesUntil (required); /memberIds (required); /source (required) | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/LDAP.proto:72`<br>`/home/roman/Work/consolem/api/openapi.json:8398` |
| `CatalogEntry` | SecurityService.SearchLDAP2/SearchLDAPGroups entries | dn/login/name — атрибуты записи; enabled — из состояния каталога; syncedGroupId — связь с локальной группой. | без доработок | /dn (required); /name (required); /kind (required, enum="group"/"ou"); /logins (required) | `/home/roman/Work/consolem/api/openapi.json:8495` |
| `Catalog` | security.LDAPServer; LDAPSynchronization(State) | id/name — LDAPServer; status/lastSyncAt/message — состояние синхронизации; entries — найденные записи; version — журнал. | без доработок | /id (required); /name (required); /host (required); /port (required); /ssl (required); /bindDn (required); /hasPassword (required); /baseDn (required); /filter (required); /loginAttr (required); /nameAttr (required); /importOthers (required); /schedule (required); /status (required, enum="ok"/"err"/"run"/"never"); /lastSyncAt (required); /nextSyncAt (required); /durationSec (required); /message (required); /entries (required) | `/home/roman/Work/consolem/api/openapi.json:8526` |
| `AccessHistoryEntry` | events.AuditEvent + журнал apply | id/at/actor — событие и автор; text — структурированное описание изменения; roleId — связанная роль при наличии; без секретов. | состояние бакенда | /id (required); /at (required); /actor (required); /text (required); /roleId; /roleIds; /userId; /groupId | `/home/roman/Work/consolem/api/openapi.json:8661` |
| `Access` | SecurityService ListRoles/ListUsers/UserGroup/permissions/LDAP + журнал | version — общая для ролей, пользователей, отдельных групп, каталогов и streamGrants; roles — RoleRow; catalogs — LDAP; пользователи/группы/истории читаются своими операциями. | доработка NativeBL | /version (required); /roles (required); /catalogs (required); /streamGrants | `/home/roman/Work/consolem/api/openapi.json:8707` |
| `Settings` | TimeZoneManager.NTP/current timezone; PasswordPolicy; LogicService config; DomainSettingsService | version — составная версия снимка; ntp.* — NTP/TimeZone; sec.* — политики; events/alarms retention — Logic/DomainSettings; mail.* и alarms.domain — по решению владельца. | открытый вопрос | /version (required); /values (required) | `/home/roman/Work/consolem/api/openapi.json:8743` |
| `License` | LicenseService constraints и leases | kind — feature cameras/acfa; used — acquired.count суммарно по узлам; total — constraints.count; ошибки узлов не превращать в нулевые значения. | без доработок | /kind (required, enum="cameras"/"acfa"); /used (required); /total (required) | `/home/roman/Work/consolem/api/openapi.json:8813` |
| `JournalEvent` | events.Event; events.TextEvent | id — идентификатор события; at — creation time; occurredAt — event time; category — audit/alarm/info; source/kind/fields/deviceId — тело и subjects; text — локализация без потери машинного kind. | состояние бакенда | /id (required); /at (required); /category (required, enum="audit"/"alarm"/"info"); /text (required); /occurredAt; /deviceId; /source; /kind; /fields; /cameraId | `/home/roman/Work/consolem/api/openapi.json:8837` |
| `Reference` | Профили, предметные справочники и capabilities | Каталоги видов вынесены в /kinds; Reference содержит access/rule/settings/export/limits/serverLabels; capabilities рассчитываются по фактической реализации. | без доработок | /deviceModels (required); /serviceTypes (required); /supportLevels (required); /recordModes (required); /cloudProviders (required); /ruleActions (required); /access (required); /limits (required); /capabilities (required); /ruleConditions (required); /ruleControls (required); /ruleFeatures; /layouts (required); /monitors (required); /serverLabels; /ruleStarts (required); /ruleTargets (required); /ruleCrossDomainActions; /scenarioKinds; /export | `/home/roman/Work/consolem/api/openapi.json:8896` |
| `Feature` | Возможности предметных API и экспорта | Объявлять assist/streamGrants/export* только при полной поддержке; старые server/archive/access признаки сохраняют прежний смысл. | без доработок | скалярное значение | `/home/roman/Work/consolem/api/openapi.json:9446` |
| `Capabilities` | Фактическая карта операций и видов | operations — реализованные operationId; features — полные возможности; виды/создание/правка — в UnitKind и Unit, а не в старых deviceTypes/writableFields. | без доработок | /operations (required); /features (required) | `/home/roman/Work/consolem/api/openapi.json:9510` |
| `StreamMessage` | DomainNotifier + журнал бакенда | kind — открытый вид объекта или записи; добавлены kinds.changed, export.*, replication.* и prompt.*; payload сохраняет профильные данные; replay не меняет at/id. | состояние бакенда | /id (required); /type (required, enum="stream.reset"/"entity.created"/"entity.changed"/"entity.deleted"/"test.reset"/"operation.progress"/"operation.finished"/"discovery.progress"/"discovery.finished"/"prompt.opened"/"prompt.closed"/"stream.hello"/"tree.changed"/"journal.event"/"kinds.changed"/"export.progress"/"export.finished"/"replication.changed"); /at (required); /kind; /entityId; /version; /payload; /clientId; /layout (enum="folders"/"servers"/"archives"/"detectors"); /parentIds | `/home/roman/Work/consolem/api/openapi.json:9535` |
| `TestResetRequest` | Fixture loader стенда | fixture допускает demo/one-domain/large/xl; fixturePatch/actAs/freezeClock применяются только к стенду. | тестовый стенд | /fixture (required, enum="demo"/"one-domain"/"large"/"xl"); /fixturePatch; /freezeClock; /actAs | `/home/roman/Work/consolem/api/openapi.json:9637` |
| `TestResetResponse` | Реестр fixture стенда | Вернуть имя загруженного fixture и serverTime остановленных часов. | тестовый стенд | /fixture (required); /now (required); /frozen (required) | `/home/roman/Work/consolem/api/openapi.json:9670` |
| `TestClockRequest` | Виртуальные часы стенда | advanceSec — целый неотрицательный сдвиг; отрицательное — 422. | тестовый стенд | /advanceSec (required) | `/home/roman/Work/consolem/api/openapi.json:9691` |
| `TestClockResponse` | Планировщик стенда | serverTime — новые часы; fired — фактически наступившие действия в хронологическом порядке. | тестовый стенд | /now (required); /fired (required) | `/home/roman/Work/consolem/api/openapi.json:9704` |
| `TestEventRequest` | Генератор стенда | unit.event использует eventId/match по UnitKind; found.type — открытый kind; добавлены pos.raw и edge.*; наблюдение не меняет version. | тестовый стенд | /type (required, enum="device.signal"/"device.fault"/"device.found"/"device.lost"/"device.parent"/"io.input"/"scenario.outcome"/"domain.link"/"journal.event"/"unit.event"/"pos.raw"/"edge.gap"/"edge.check"/"edge.fail"); /deviceId; /online; /fault (enum="auth"/"conn"/"drv"); /found; /parentId; /value (enum="active"/"normal"); /domainId; /name; /status; /event; /eventId; /match; /text; /at; /clear; /cameraId; /from; /to; /result (enum="queued"/"done"/"lost"); /mediaOk; /profileG; /reason (enum="no_link"/"media"/"archive"/"space"/"profile") | `/home/roman/Work/consolem/api/openapi.json:9738` |
| `TestEventResponse` | Реестр событий стенда | accepted=true только после принятия генератором; ошибки генерации — Problem. | тестовый стенд | /applied (required); /deviceId | `/home/roman/Work/consolem/api/openapi.json:9908` |
| `OperationItemRequest` | Универсальный шаг операции | uid и ровно одно из patch/folders/createUnit/move/action/delete; params по действию; секреты выделяются и не сохраняются. | состояние бакенда | /uid (required); /patch; /action; /params; /delete (enum=true); /folders; /createUnit; /move | `/home/roman/Work/consolem/api/openapi.json:9925` |
| `OperationRequest` | Универсальный план операции | idempotencyKey/items/expectedVersions — как раньше; wait=true допускает только мгновенные шаги и возвращает законченную операцию. | состояние бакенда | /idempotencyKey (required); /items (required); /expectedVersions (required); /wait (default=false) | `/home/roman/Work/consolem/api/openapi.json:9973` |
| `OperationItem` | Фактический исход шага | index/uid/state/code/version/createdId — журнал; params.field — JSON Pointer; params.keyword — слово схемы; секреты отсутствуют. | состояние бакенда | /index (required); /targetId (required); /state (required, enum="wait"/"run"/"ok"/"fail"/"cancel"); /code (required); /version; /createdId; /params | `/home/roman/Work/consolem/api/openapi.json:10011` |
| `Operation` | Долговечная запись операции | id/state/counters/timestamps/items — журнал; retryOf/revertOf/redoOf/single/revertible/redoable — связи и верх соответствующей стопки. | состояние бакенда | /id (required); /state (required, enum="running"/"paused"/"done"); /createdAt (required); /finishedAt (required); /revertOf (required); /retryOf (required); /total (required); /done (required); /ok (required); /failed (required); /cancelled (required); /items (required); /single (required); /revertible (required); /redoOf (required); /redoable (required) | `/home/roman/Work/consolem/api/openapi.json:10081` |
| `ProblemCode` | Таблица отображения ошибок адаптера | UNAUTHENTICATED→UNAUTHORIZED; PERMISSION_DENIED→PERMISSION_DENIED; NOT_FOUND→NOT_FOUND; INVALID_ARGUMENT→VALIDATION_FAILED; FAILED_PRECONDITION→BUSY/VERSION_MISMATCH по контексту; UNAVAILABLE→UPSTREAM_UNAVAILABLE; остальные — по предметному коду, без выдумывания. | без доработок | скалярное значение | `/home/roman/Work/consolem/api/openapi.json:10186` |
| `ObjectsDeleteRequest` | Пакет удаления разных видов + память повторов | idempotencyKey — ключ; items содержит id/version; вид определяется по пространству id, не по угадыванию. | доработка NativeBL | /idempotencyKey (required); /items (required) | `/home/roman/Work/consolem/api/openapi.json:10286` |
| `ObjectsDeleteResult` | Результаты каскадного удаления | done — id; failed — id, code; уже удалённый дочерний объект учитывается как done по правилам пакета. | доработка NativeBL | /done (required); /failed (required) | `/home/roman/Work/consolem/api/openapi.json:10324` |
| `RuleWrite` | logic.MacroConfig + журнал historyNote | Все поля содержимого заменяются как MacroConfig; historyNote restore/undo — отдельная операция журнала, а не поле MacroConfig. | доработка NativeBL | /name (required); /enabled (required); /logOnly (required); /logOnlySince (required); /start (required, enum="event"/"schedule"/"manual"); /runMode (required, enum="always"/"manual"); /operatorMenu (required); /ratePerMinute (required); /windowSec (required); /whenLogic (enum="any"/"all"); /condLogic (enum="any"/"all"); /runAt (required); /repeat (required, enum="skip"/"restart"/"queue"); /triggers (required); /conditions (required); /steps (required); /owner (required); /purpose (required); /serverId (required); /runAsRoleId (required); /allowChain (required); /historyNote; /labels; /validForSec | `/home/roman/Work/consolem/api/openapi.json:10361` |
| `SettingsPatch` | Изменения NTP/TimeZone/Policies/Logic/DomainSettings | values — только переданные ключи; версия обязательна для всего снимка; mail.* и alarms.domain требуют решения владельца. | открытый вопрос | /values (required) | `/home/roman/Work/consolem/api/openapi.json:10584` |
| `AccessCellEntry` | Журнал apply и cellHistory | id/at/actor/text — запись конкретного изменения ячейки; roleId/objectId — связи; before/after без секретов. | состояние бакенда | /id (required); /at (required); /actor (required); /roleId (required); /key (required); /field (required); /from (required); /to (required) | `/home/roman/Work/consolem/api/openapi.json:10640` |
| `AccessHistoryWrite` | Пользовательские записи истории apply | items — тексты и roleId, время и автор назначаются сервером; значения валидируются и не содержат секретов. | состояние бакенда | /text (required); /roleId; /roleIds; /userId; /groupId | `/home/roman/Work/consolem/api/openapi.json:10691` |
| `AccessCellWrite` | Пользовательские записи cellHistory | text/objectId/roleId — назначение записи; at/actor серверные. | состояние бакенда | /roleId (required); /key (required); /field (required); /from (required); /to (required) | `/home/roman/Work/consolem/api/openapi.json:10723` |
| `AccessApplyRequest` | Diff Access + unified SecurityService CAS | version — снимок основания; dryRun — только проверка; changes — set/delete по kind/id; retryClusters — повтор только названных распространений; history/cellHistory — записи без секретов. | доработка NativeBL | /dryRun; /history (required); /cellHistory (required); /version (required); /changes (required); /retryClusters | `/home/roman/Work/consolem/api/openapi.json:10759` |
| `AccessApplyResult` | Результат атомарного apply и распространения | applied=false только dryRun; access — новый снимок после успеха; notApplied — отказы по кластерам/ролям; clusters — число затронутых. | доработка NativeBL | /applied (required); /access (required); /notApplied; /clusters | `/home/roman/Work/consolem/api/openapi.json:10804` |
| `CatalogSyncRequest` | SecurityService.StartLDAPSynchronization + журнал | idempotencyKey — ключ запуска; domainId/catalogId выбирают LDAP; результат — 202 и последующее состояние. | состояние бакенда | /groupId (required) | `/home/roman/Work/consolem/api/openapi.json:10864` |
| `RuleTarget` | Unit/GroupCondition цели | include/exclude содержат {uid} или {area,uid}; gone — имя удалённого; fromEvent — источник события; права не расширяются. | без доработок | /include (required); /exclude (required); /gone (required); /fromEvent (required) | `/home/roman/Work/consolem/api/openapi.json:10881` |
| `RuleCondition` | Условия MacroRule | kind/value/target/scheduleId/modeIds сохраняются; новые off/ruleIds режима задаются самим режимом; condLogic=any/all проверяется исполнителем. | без доработок | /kind (required, enum="time"/"mode"/"armed"/"recording"/"online"); /scheduleId; /modeIds; /target; /value | `/home/roman/Work/consolem/api/openapi.json:10939` |
| `RuleWait` | logic.MacroWaitRule/MacroTimeoutRule | control=wait; sec — timeout_ms преобразованный в секунды без потери диапазона. | без доработок | /control (required, enum="wait"); /sec (required) | `/home/roman/Work/consolem/api/openapi.json:10988` |
| `RuleWaitEvent` | logic.MacroWaitRule.event_rules/cancel_conditions | control=waitEvent; event — MacroCondition; sec — timeout; yes/no — ветви MacroRule. | без доработок | /control (required, enum="waitEvent"); /event (required); /sec (required); /yes (required); /no (required) | `/home/roman/Work/consolem/api/openapi.json:11010` |
| `RuleAsk` | Новый runtime MacroPrompt + соответствующее ожидание ветки | control=ask; text/roleId/sec/default/yes/no — вопрос и ветки; logOnly использует default по сроку без открытия prompt. | доработка NativeBL | /control (required, enum="ask"); /text (required); /roleId (required); /sec (required); /default (required, enum="yes"/"no"); /yes (required); /no (required) | `/home/roman/Work/consolem/api/openapi.json:11050` |
| `RuleEscalate` | Новый runtime эскалации + ветки MacroRule | control=escalate; levels с roleId/via/waitMin; stop=reset только при наличии конца события; до пяти уровней. | доработка NativeBL | /control (required, enum="escalate"); /levels (required); /stop (required, enum="ack"/"reset") | `/home/roman/Work/consolem/api/openapi.json:11107` |
| `RuleStep` | MacroRule + UnitKind.actions | anyOf включает unitAction/wait/waitEvent/ask/escalate/check/after/abort; escalate.levels[].via обязателен; вложенные ветви и params сохраняют типы. | доработка NativeBL | anyOf: 8 вариант(ов) | `/home/roman/Work/consolem/api/openapi.json:11168` |
| `RuleContent` | MacroConfig с полями N-04 | События/действия ссылаются на UnitKind; logOnly/mute/order и whenLogic/condLogic/check/after/abort/everyMin/randomShift требуют N-04; права и каскады используют uid. | доработка NativeBL | /name (required); /enabled (required); /logOnly (required); /logOnlySince (required); /start (required, enum="event"/"schedule"/"manual"); /runMode (required, enum="always"/"manual"); /operatorMenu (required); /ratePerMinute (required); /windowSec (required); /whenLogic (enum="any"/"all"); /condLogic (enum="any"/"all"); /runAt (required); /repeat (required, enum="skip"/"restart"/"queue"); /triggers (required); /conditions (required); /steps (required); /owner (required); /purpose (required); /serverId (required); /runAsRoleId (required); /allowChain (required); /labels; /validForSec | `/home/roman/Work/consolem/api/openapi.json:11197` |
| `RuleMute` | Отметка mute в журнале бакенда | since/until/by/reason — время и автор; истечение не меняет version и не создаёт новую историю. | состояние бакенда | /since (required); /until (required); /by (required); /reason (required) | `/home/roman/Work/consolem/api/openapi.json:11400` |
| `RuleCreate` | logic.MacroConfig added + первая история | Как RuleWrite, но id/createdAt/createdBy/version создаются сервером; order — следующий; historyNote=created. | доработка NativeBL | /name (required); /enabled (required); /logOnly (required); /logOnlySince (required); /start (required, enum="event"/"schedule"/"manual"); /runMode (required, enum="always"/"manual"); /operatorMenu (required); /ratePerMinute (required); /windowSec (required); /whenLogic (enum="any"/"all"); /condLogic (enum="any"/"all"); /runAt (required); /repeat (required, enum="skip"/"restart"/"queue"); /triggers (required); /conditions (required); /steps (required); /owner (required); /purpose (required); /serverId (required); /runAsRoleId (required); /allowChain (required); /labels; /validForSec | `/home/roman/Work/consolem/api/openapi.json:11426` |
| `RuleMessage` | Кодированные причины трассы и проблемы правила | code — стабильная причина; params — машинные ссылки/значения без секретов и локализованного текста. | без доработок | /code (required); /params (required) | `/home/roman/Work/consolem/api/openapi.json:11629` |
| `RuleVersion` | Запись истории бакенда | id/ruleId/number/at/by/note — метаданные версии; rule — RuleContent снимка; undo удаляет последнюю отменённую версию. | состояние бакенда | /id (required); /ruleId (required); /number (required); /at (required); /by (required); /note (required); /rule (required) | `/home/roman/Work/consolem/api/openapi.json:11647` |
| `RulesUpdateRequest` | Пакет изменений MacroConfig и отметок | idempotencyKey — ключ; items содержит ruleId/version/set/historyNote; set допускает state/logOnly/mute. | доработка NativeBL | /idempotencyKey (required); /items (required) | `/home/roman/Work/consolem/api/openapi.json:11695` |
| `RulesUpdateResult` | Результаты поэлементного ChangeMacros | done — Rule; failed — ruleId, code, field; mute не создаёт историю; state/logOnly создаёт. | доработка NativeBL | /done (required); /failed (required) | `/home/roman/Work/consolem/api/openapi.json:11790` |
| `RulesReorderRequest` | Пакет отметок order | items содержит ruleId/version/order; все версии проверяются до атомарной смены порядка. | доработка NativeBL | /items (required) | `/home/roman/Work/consolem/api/openapi.json:11826` |
| `RuleRunRequest` | LogicService.LaunchMacroRequest + память запуска | idempotencyKey — ключ запуска; client_id связывает вызов с MacroEvent; повтор не создаёт новый запуск. | состояние бакенда | /idempotencyKey (required) | `/home/roman/Work/consolem/api/openapi.json:11863` |
| `RuleTestRequest` | Новый TestMacroRequest | events используют source=unit/event/match/deviceId; старое kind отклоняется; draft/at/branches/log сохраняются. | доработка NativeBL | /ruleId (required); /rule (required); /events (required); /at (required); /branches (required); /log (required) | `/home/roman/Work/consolem/api/openapi.json:11876` |
| `RuleRetryRequest` | Новый LogicService.RetryMacroRequest | idempotencyKey — ключ повтора; fireId обязателен; повторяются только failed шаги. | доработка NativeBL | /idempotencyKey (required) | `/home/roman/Work/consolem/api/openapi.json:11956` |
| `Schedule` | TimeZoneManager.TimeZone и TZInterval + расширения astro/overrides | id/name — TimeZone; kind/week/valid/cycle/dates/astro/overrides — TZInterval и добавленные модели; owner/builtin — владелец; version — config_etag. | доработка NativeBL | /id (required); /name (required); /kind (required, enum="always"/"never"/"week"/"cycle"/"dates"/"astro"); /week (required); /overrides (required); /valid (required); /cycle (required); /dates (required); /astro (required); /owner (required); /builtin (required); /version (required) | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:22`<br>`/home/roman/Work/consolem/api/openapi.json:11969` |
| `ScheduleWrite` | TimeZoneManager.ChangeTimeZones added/modified zones+intervals | Все варианты расписания преобразуются в start/length/period; отсутствие и null не смешиваются; owner сохраняется. | доработка NativeBL | /name (required); /kind (required, enum="always"/"never"/"week"/"cycle"/"dates"/"astro"); /week (required); /overrides (required); /valid (required); /cycle (required); /dates (required); /astro (required); /owner (required) | `/home/roman/Work/consolem/api/openapi.json:12229` |
| `DayGroup` | Новая AutomationLibrary DayGroup | id/name — группа; rules — даты и типы особых дней; version — CAS. | доработка NativeBL | /id (required); /name (required); /rules (required); /version (required) | `/home/roman/Work/consolem/api/openapi.json:12473` |
| `DayGroupWrite` | Новый ChangeDayGroups | name/rules — создание или полная замена содержимого; id/version — по операции. | доработка NativeBL | /name (required); /rules (required) | `/home/roman/Work/consolem/api/openapi.json:12545` |
| `ObjectMode` | Новая AutomationLibrary ObjectMode | id/name/system/color — данные режима; scheduleId — связь с TimeZone или null. | доработка NativeBL | /id (required); /name (required); /scheduleId (required); /system (enum="service"/"night"/"weekend"/"work"/""); /color (required); /off; /builtin | `/home/roman/Work/consolem/api/openapi.json:12605` |
| `Modes` | Новый GetModes | items — список ObjectMode; otherwise — fallback; version — единый снимок. | доработка NativeBL | /items (required); /otherwise; /version (required) | `/home/roman/Work/consolem/api/openapi.json:12678` |
| `ModesWrite` | Новый ChangeModes | items и otherwise — полная замена снимка по If-Match; удалённые системные режимы — BUILTIN. | доработка NativeBL | /items (required); /otherwise | `/home/roman/Work/consolem/api/openapi.json:12709` |
| `ModeCurrent` | Новый GetModeCurrent | modeId — вычисленный режим; manual=null или {until}; version отсутствует по контракту. | доработка NativeBL | /modeId (required); /manual (required); /source (required, enum="schedule"/"manual"); /until (required); /by (required) | `/home/roman/Work/consolem/api/openapi.json:12734` |
| `ModeCurrentWrite` | Новый SetModeCurrent | modeId/until — ручное включение; null — снятие manual; вычисление повторяется после записи. | доработка NativeBL | /modeId (required); /until | `/home/roman/Work/consolem/api/openapi.json:12801` |
| `MaintenanceWindow` | Новая AutomationLibrary MaintenanceWindow | id/name/enabled — окно; scheduleId/ruleIds — связи; version — CAS. | доработка NativeBL | /id (required); /name (required); /scheduleId (required); /ruleIds (required); /enabled (required); /version (required) | `/home/roman/Work/consolem/api/openapi.json:12826` |
| `MaintenanceWindowWrite` | Новый ChangeMaintenanceWindows | name/enabled/scheduleId/ruleIds — полная запись по If-Match; ruleIds=null означает все. | доработка NativeBL | /name (required); /scheduleId (required); /ruleIds (required); /enabled (required) | `/home/roman/Work/consolem/api/openapi.json:12872` |
| `MaintenanceWindowCreate` | ChangeMaintenanceWindows + ChangeTimeZones | name/enabled/ruleIds — окно; schedule — вложенное owner-расписание; создаются атомарно. | доработка NativeBL | /name (required); /ruleIds (required); /enabled (required); /schedule (required) | `/home/roman/Work/consolem/api/openapi.json:12907` |
| `MaintenanceWindowCreated` | Результат создания окна и расписания | window — MaintenanceWindow; schedule — вложенный Schedule с реальными id. | доработка NativeBL | /window (required); /schedule (required) | `/home/roman/Work/consolem/api/openapi.json:12941` |
| `AssistTurnRequest` | Вход универсального харнеса | text обязателен; context не доверен; secrets отдельно; world содержит kinds+units; тип реплики выбирает бакенд, отдельного kind нет. | без доработок | /text (required); /context; /secrets; /world | `/home/roman/Work/consolem/api/openapi.json:12959` |
| `AssistChange` | Проверенная правка плана | field — внешнее поле; before/after — проекции без секретов; why — основание из текста и отбора. | без доработок | /field (required); /before; /after (required); /why (required) | `/home/roman/Work/consolem/api/openapi.json:12988` |
| `AssistPlanItem` | Проверенный UnitPatch | uid/version/patch — шаг будущей операции; name — имя объекта; changes — AssistChange; секреты не попадают в diff. | без доработок | /uid (required); /version (required); /patch (required); /name (required); /changes (required) | `/home/roman/Work/consolem/api/openapi.json:13012` |
| `AssistEvent` | События харнеса и проверенных отборов | type=progress/question/plan/refused/error/answer/found; context непрозрачен; items — uid+patch; rules/export — только план; learn — существующие ссылки; action — действие для человека; terminal событие обязательно. | без доработок | /type (required, enum="progress"/"question"/"plan"/"refused"/"answer"/"found"/"error"); /at; /text; /context; /summary; /items; /field; /code; /message; /rules; /export; /ids; /filter; /total; /conditions; /truncated; /action; /learn | `/home/roman/Work/consolem/api/openapi.json:13048` |
| `AssistLearnLink` | Каталог обучения бакенда/WebUI | catalog — версия каталога; topic/chapter — существующие устойчивые id; ссылка не содержит URL/команд и не запускается без подходящей версии. | без доработок | /catalog (required); /topic (required); /chapter (required) | `/home/roman/Work/consolem/api/openapi.json:13160` |
| `LiveRequest` | WHEP-шлюз и MediaService.Stream | width/height — ограничения выбора профиля; поток открывается по access_point; обязательные поля проверяются до открытия. | состояние бакенда | /width (required); /height (required); /network (enum="local"/"outside"); /streamId | `/home/roman/Work/consolem/api/openapi.json:13187` |
| `LiveResult` | Регистрация WHEP endpoint | whepUrl — публичный относительный/абсолютный адрес шлюза; token — одноразовый секрет; expiresAt — срок медиасессии; no-store и без журналирования. | состояние бакенда | /whepUrl (required); /token (required); /expiresAt (required); /gateway | `/home/roman/Work/consolem/api/openapi.json:13222` |
| `DetectorZone` | primitive geometry в PropertyDescriptor | shape=rect/line/polygon; points — нормализованные Point/Polyline; запись сохраняет геометрию, а не только растровую маску. | без доработок | /shape (required, enum="rect"/"polygon"/"line"); /points (required) | `/home/roman/Work/consolem/api/openapi.json:13250` |
| `PresetWrite` | TelemetryService.SetPreset2/ConfigurePreset | name — только label; пустое тело — SetPreset позиции с пустым label; null не используется. | без доработок | /name | `/home/roman/Work/consolem/api/openapi.json:13282` |
| `PtzMove` | TelemetryService.Move/Zoom/Focus + AcquireSession | pan/tilt/zoom/focus — скорости из диапазона; ttlSec — ограничение продления, фактический expiresAt возвращает сервер. | без доработок | /pan; /tilt; /zoom; /focus; /ttlSec (required) | `/home/roman/Work/consolem/api/openapi.json:13293` |
| `PtzLease` | TelemetryService.AcquireSessionResponse/KeepAliveResponse | expiresAt — expiration_time фактической сессии. | без доработок | /expiresAt (required) | `/home/roman/Work/consolem/api/openapi.json:13329` |
| `StreamAccount` | Новый StreamAccountService.Account | name/disabled — учётка; at/by — время и автор последнего изменения; password отсутствует; version — CAS. | доработка NativeBL | /name (required); /disabled (required); /at; /by | `/home/roman/Work/consolem/api/openapi.json:13342` |
| `StreamAccountCreate` | Новый CreateAccountRequest | name — обязательное уникальное имя; disabled — начальный признак; пароль генерируется сервером. | доработка NativeBL | /name (required) | `/home/roman/Work/consolem/api/openapi.json:13368` |
| `StreamAccountPatch` | Новый UpdateAccountRequest | disabled — единственное изменяемое поле; If-Match обязателен. | доработка NativeBL | /disabled (required) | `/home/roman/Work/consolem/api/openapi.json:13380` |
| `StreamAccountSecret` | Результат CreateAccount/ResetPassword | name — учётка; password — только один ответ no-store; нигде не сохраняется и не повторяется. | доработка NativeBL | /name (required); /password (required) | `/home/roman/Work/consolem/api/openapi.json:13392` |
| `ArchiveWatch` | Новый ArchiveWatchService.Watch | id/deviceId/detectorKind/start/keep/enabled/params/mask/alarms/labels/archiveId/timings — конфигурация; through/overrunSec — курсор; version — только конфигурация. | доработка NativeBL | /id (required); /deviceId (required); /detectorKind (required); /start (required, enum="now"/"earliest"); /keep (required, enum="none"/"hits"); /archiveId (required); /preSec (required); /postSec (required); /joinSec (required); /enabled (required); /params; /mask; /alarms (required); /labels (required); /through (required); /overrunSec (required); /version (required) | `/home/roman/Work/consolem/api/openapi.json:13409` |
| `ArchiveWatchCreate` | Новый CreateWatchRequest | deviceId/detectorKind/start/keep/enabled/params/mask/alarms/labels/archiveId/timings — начальная задача; id серверный. | доработка NativeBL | /deviceId (required); /detectorKind (required); /start (enum="now"/"earliest"); /keep (enum="none"/"hits"); /archiveId; /preSec; /postSec; /joinSec; /enabled; /params; /mask; /alarms; /labels | `/home/roman/Work/consolem/api/openapi.json:13538` |
| `ArchiveWatchPatch` | Новый UpdateWatchRequest | start/keep/enabled/params/mask/alarms/labels/archiveId/timings — частичная правка; deviceId/detectorKind неизменны. | доработка NativeBL | /start (enum="now"/"earliest"); /keep (enum="none"/"hits"); /archiveId; /preSec; /postSec; /joinSec; /enabled; /params; /mask; /alarms; /labels | `/home/roman/Work/consolem/api/openapi.json:13630` |
| `ArchiveScanResult` | Новая VMDAService.QueryJobResult | end/covered/asked/events/partial/why возвращает владелец выполнения; существующий ExecuteQueryResponse с intervals/progress/origin недостаточен. | доработка NativeBL | /end (required, enum="done"/"failed"); /covered (required); /asked (required); /events (required); /partial; /why | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/VMDA.proto:48`<br>`/home/roman/Work/consolem/api/openapi.json:13711` |
| `ArchiveScan` | Новая VMDAService.QueryJob + журнал | id/deviceId/archiveId/from/to — задание; params — строка; mask/alarms/labels сохраняются; state/result приходят из QueryJob; version меняется только при смене конфигурации. | доработка NativeBL | /id (required); /deviceId (required); /archiveId (required); /detectorKind (required); /from (required); /to (required); /params; /mask; /alarms (required); /labels (required); /state (required, enum="running"/"done"/"failed"); /result (required); /version (required) | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/VMDA.proto:48`<br>`/home/roman/Work/consolem/api/openapi.json:13755` |
| `ArchiveScanCreate` | VMDAService.ExecuteQueryTypedRequest + расширения | deviceId/archiveId/from/to — access point и время; detectorKind/mask/params — QueryDescription; alarms/labels — фильтры; id серверный. | доработка NativeBL | /deviceId (required); /archiveId (required); /detectorKind (required); /from (required); /to (required); /params; /mask; /alarms; /labels | `/home/roman/Work/consolem/api/openapi.json:13853` |
| `AccessUserWrite` | SecurityService added/modified User + UserPasswordAssignment | Те же поля, что AccessUser, но password только writeOnly; hasPassword/passwordByAdmin в запросе игнорируются; сервер возвращает AccessUser. | доработка NativeBL | /id (required); /login (required); /name (required); /email (required); /enabled (required); /roleIds (required); /roleUntil (required); /lastLoginDate (required); /expiresDate (required); /createdDate; /webSessions (required); /mobileSessions (required); /catalogId (required); /syncedGroupId; /hasPassword; /passwordByAdmin; /password (writeOnly) | `/home/roman/Work/consolem/api/openapi.json:13917` |
| `StreamGrant` | Гранты учётки потока | account — имя; all — глобальный просмотр; folderIds/deviceIds — ограничения; удалённые объекты не воскрешаются; запреты не добавляются. | без доработок | /account (required); /all (required); /folderIds (required); /deviceIds (required) | `/home/roman/Work/consolem/api/openapi.json:14025` |
| `RuleStatus` | Новый LogicService.GetMacroStates | state=watching/refused/unfit/unchecked/off; modeId/windowId называют действующее выключение; reason — причина; статус не входит в version. | доработка NativeBL | /state (required, enum="watching"/"refused"/"unfit"/"unchecked"/"off"); /reason (required); /modeId; /windowId | `/home/roman/Work/consolem/api/openapi.json:14062` |
| `RulePrompt` | Новый LogicService.MacroPrompt | id/ruleId/fireId/step/kind/roleId/text/level/openedAt/until — ожидание; canAnswer вычисляется по правам пользователя; не хранится в MacroConfig. | доработка NativeBL | /id (required); /ruleId (required); /fireId (required); /step (required); /kind (required, enum="ask"/"escalate"); /text (required); /roleId (required); /level (required); /openedAt (required); /until (required); /canAnswer (required) | `/home/roman/Work/consolem/api/openapi.json:14111` |
| `RulePromptAnswer` | Новый AnswerMacroPromptRequest | answer=yes/no/ack; ack содержит level; принимается только открытый вопрос и подходящая роль. | доработка NativeBL | /answer (required, enum="yes"/"no"/"ack") | `/home/roman/Work/consolem/api/openapi.json:14186` |
| `AssistFoundFilter` | Фильтры GET /units | kinds/implements/q/fields/domainId/status/noFolder/noRecord/noDetector — слова контракта; бакенд отбирает по свежим данным, а не модели. | без доработок | /q; /fields; /kinds; /implements; /status; /domainId; /noFolder (enum=true); /noRecord (enum=true); /noDetector | `/home/roman/Work/consolem/api/openapi.json:14204` |
| `AssistRuleEdit` | Проверенный план rules | table=scenarios/schedules/windows; op=create/update; id/ref — ссылки; body — RuleWrite/ScheduleWrite/MaintenanceWindowCreate; update только scenarios. | без доработок | oneOf: 2 вариант(ов) | `/home/roman/Work/consolem/api/openapi.json:14268` |
| `TreeNode` | Узел дерева универсальных Unit | kind — открытый код вида; unit — UnitBrief; icon/implements — описание вида; hasChildren не считает stream и document. | без доработок | /id (required); /kind (required); /name (required); /parentId (required); /hasChildren (required); /icon; /implements; /unit | `/home/roman/Work/consolem/api/openapi.json:14343` |
| `TreePath` | Цепочки TreePathStep | id — целевой объект; chains — все маршруты от корня, включая несколько папок; порядок сохраняется. | без доработок | /id (required); /chains (required) | `/home/roman/Work/consolem/api/openapi.json:14389` |
| `TreePathStep` | Шаг пути Unit | id/kind/name — объект; kind — открытый вид, не старый enum. | без доработок | /id (required); /kind (required); /name (required) | `/home/roman/Work/consolem/api/openapi.json:14412` |
| `RoleRow` | Role + permissions + распространение | kindAccess — по классам; objectAccessCount — число исключений; spread — local/pending/refused; снимок и страницы согласованы. | без доработок | /id (required); /name (required); /comment (required); /loginSchedule (required); /supervision (required); /global (required); /folderAccess (required); /objectAccessCount (required); /spread; /kindAccess (required) | `/home/roman/Work/consolem/api/openapi.json:14433` |
| `RoleObject` | ObjectsPermissions и MacrosPermissions | objectId — внешний id объекта; levels — cam/arch и другие уровни по типу; отсутствие права не путать с FORBID. | без доработок | /objectId (required); /levels (required) | `/home/roman/Work/consolem/api/openapi.json:14549` |
| `AccessChange` | Элемент diff Access | kind/id/op — цель и set/delete; value — Role/UserGroup/AccessUserWrite/RoleObjectWrite/StreamGrantsWrite/Catalog по kind. | без доработок | /kind (required, enum="role"/"user"/"group"/"catalog"/"roleObject"/"streamGrants"); /id (required); /op (required, enum="set"/"delete"); /value | `/home/roman/Work/consolem/api/openapi.json:14566` |
| `RoleObjectWrite` | Изменение одного objectAccess | objectId — цель; levels=null снимает исключение; новые уровни проверяются по reference.access. | без доработок | /objectId (required); /levels (required) | `/home/roman/Work/consolem/api/openapi.json:14624` |
| `StreamGrantsWrite` | Список StreamGrant целиком | grants — полный новый список; отсутствие поля не меняет текущие гранты; пустой список снимает только показанные. | без доработок | /grants (required) | `/home/roman/Work/consolem/api/openapi.json:14643` |
| `StreamWatch` | DomainNotifier.EventFilters + список потока | ids — внешние device ids; преобразуются в include subjects с детьми; прочие типы не фильтруются. | состояние бакенда | /ids (required) | `/home/roman/Work/consolem/api/openapi.json:14658` |
| `ScenarioWhen` | Условие MacroCondition помеченного сценария | deviceId — source Unit; kind — тип события; member вычисляется по владельцу access_point. | без доработок | /deviceId (required); /kind (required) | `/home/roman/Work/consolem/api/openapi.json:14673` |
| `ScenarioThen` | logic.Action помеченного сценария | deviceId — цель; action/n/port — параметры; validForSec — срок действия, не таймаут RPC. | без доработок | /deviceId (required); /action (required, enum="preset"/"output"); /n; /port; /validForSec | `/home/roman/Work/consolem/api/openapi.json:14691` |
| `Scenario` | Помеченный MacroConfig | name/enabled/ratePerMinute — параметры макроса; when/then — условие и действие; отличие от Rule сохраняется типовой пометкой. | без доработок | /name (required); /when (required); /then (required); /ratePerMinute; /enabled | `/home/roman/Work/consolem/api/openapi.json:14728` |
| `ScenarioDoc` | Помеченные MacroConfig + версия документа | version — единый CAS документа; items — сценарии; устройства — uid; не смешивать с Rule. | доработка NativeBL | /version (required); /items (required) | `/home/roman/Work/consolem/api/openapi.json:14760` |
| `ScenarioDocWrite` | ChangeMacros помеченных сценариев | items — полный новый документ; id/version отдельных сценариев не подменяют версию документа. | доработка NativeBL | /items (required) | `/home/roman/Work/consolem/api/openapi.json:14781` |
| `ScenarioStatus` | Новый GetScenarioStatus | phase/reason/since/asked/outcomes/holding/decidedWithout — фактический runtime; unknown не превращается в watching. | доработка NativeBL | /name (required); /phase (required, enum="running"/"refused"); /reason; /since; /asked (required); /outcomes (required); /holding; /decidedWithout | `/home/roman/Work/consolem/api/openapi.json:14796` |
| `RelayMember` | Новый TopologyService.RelayMember | name — стабильное имя члена ретранслятора; тип члена определяется по реестру узлов/камер, а не по шаблону имени. | доработка NativeBL | /name (required) | `/home/roman/Work/consolem/api/openapi.json:14865` |
| `Relay` | Новый TopologyService.Relay | name — имя ретранслятора; members — фактический список узлов и камер за ним. | доработка NativeBL | /name (required); /members (required) | `/home/roman/Work/consolem/api/openapi.json:14877` |
| `RecordingTargetRequest` | ArchiveBinding/placement Unit | serverId — узел приёмника или null; copies — число копий; связанная запись создаётся при назначении. | доработка NativeBL | /serverId (required); /copies (required) | `/home/roman/Work/consolem/api/openapi.json:14897` |
| `AssistWorld` | Снимок универсальных проекций demo | kinds+units вместо старых devices/folders/servers; остальные ссылки используют uid; секреты отсутствуют; продуктовый backend world отклоняет. | без доработок | /reference (required); /kinds (required); /units (required); /rules (required); /schedules (required); /modes (required); /maintenanceWindows (required); /me; /roles; /licenses | `/home/roman/Work/consolem/api/openapi.json:14923` |
| `LiveMove` | MediaService.RequestTunnel + реестр раздач | network — желаемая сеть; labels из результата помогают выбрать; переразмещение закрывает прежние сессии. | состояние бакенда | /network (required, enum="local"/"outside") | `/home/roman/Work/consolem/api/openapi.json:15011` |
| `TalkResult` | MediaService.PushStream + WHEP gateway | url/token/expiresAt/gateway — адрес отправки микрофона, токен и фактический шлюз; no-store. | состояние бакенда | /url (required); /token (required); /expiresAt (required); /gateway | `/home/roman/Work/consolem/api/openapi.json:15032` |
| `TimelineSpan` | ArchiveService.Interval + ArchiveBinding | spanId/start/end/archiveId/recordingId/epoch/source/backupOnly/fenced — интервал и его источник; слияние не скрывает пробелы. | без доработок | /spanId (required); /start (required); /end (required); /archiveId (required); /recordingId (required); /epoch; /source (required, enum="live"/"backfill"/"device"); /backupOnly (required); /fenced (required) | `/home/roman/Work/consolem/api/openapi.json:15058` |
| `TimelineUnavailable` | Ошибки/недоступность источников ArchiveService | what/id/reason — вид, объект и причина; не заменять отсутствующим интервалом. | без доработок | /what (required, enum="server"/"volume"/"cluster"); /id (required); /reason (required) | `/home/roman/Work/consolem/api/openapi.json:15121` |
| `TimelinePage` | ArchiveService.GetHistory2/Stream + курсор | items — интервалы; nextCursor — место продолжения; unavailable — недоступные источники, не пропуски записей. | состояние бакенда | /items (required); /nextCursor; /unavailable (required) | `/home/roman/Work/consolem/api/openapi.json:15153` |
| `PlaybackResult` | ArchiveService.CreateReaderEndpoint + playback gateway | url/from/to/expiresAt/spanId — временный адрес чтения и фактический диапазон; токен остаётся внутри URL. | без доработок | /url (required); /from (required); /to (required); /expiresAt (required); /spanId (required) | `/home/roman/Work/consolem/api/openapi.json:15179` |
| `HoldState` | bookmarks.EProtectionStatus и ArchiveBinding | inProgress/protected/failed/expired — PS_*; trulyProtectedRange сохраняет фактический диапазон. | без доработок | /archiveId (required); /state (required); /why | `/home/roman/Work/consolem/api/openapi.json:15212` |
| `Hold` | Защищённый bookmarks.Bookmark | id — bookmark.id; deviceId — камера; from/to — range; recordingIds — связанные записи; note — message; state — bindings.status; releasedAt — снятие защиты. | без доработок | /id (required); /deviceId (required); /from (required); /to (required); /note; /recordingIds (required); /by (required); /at (required); /releasedAt; /states (required) | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/bookmarks/Bookmark.proto:127`<br>`/home/roman/Work/consolem/api/openapi.json:15232` |
| `HoldCreate` | BookmarkService.CreateBookmarkRequest с PROTECTED | deviceId/from/to/recordingIds/note — камера, диапазон и связи; protection=PROTECTED; повтор ключа объединяет записи, но не стирает заметку. | доработка NativeBL | /from (required); /to (required); /note; /recordingIds | `/home/roman/Work/consolem/api/openapi.json:15294` |
| `HoldPage` | BookmarkService.ListBookmarksResponse с фильтром защищённых | items — Hold; nextCursor — native token; отсутствие держателя не скрывается. | без доработок | /items (required); /nextCursor | `/home/roman/Work/consolem/api/openapi.json:15322` |
| `HoldVerifyResult` | BookmarkService.GetBookmark + bindings | state — общий итог; items — состояние по записям; ошибка отдельной записи не исчезает. | без доработок | /results (required) | `/home/roman/Work/consolem/api/openapi.json:15340` |
| `Bookmark` | bookmarks.Bookmark | id — id; note — message; occurred/to — range; type — moment/span; cameraId — camera access point; by/at — user_id/timestamp; protection не входит в обычную отметку. | без доработок | /id (required); /deviceId (required); /note (required); /occurred (required); /at (required); /by (required); /type (required, enum="moment"/"span"); /to | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/bookmarks/Bookmark.proto:127`<br>`/home/roman/Work/consolem/api/openapi.json:15382` |
| `BookmarkCreate` | BookmarkService.CreateBookmarkRequest | note/type/occurred/to — Bookmark.message/range; camera — camera_descriptions; protection остаётся NOT_PROTECTED; to у moment отклоняется. | без доработок | /note (required); /occurred; /type (enum="moment"/"span"); /to | `/home/roman/Work/consolem/api/openapi.json:15435` |
| `BookmarkPage` | BookmarkService.ListBookmarksResponse | items — bookmarks; nextCursor — next_page_token; фильтр окна пересекается с диапазоном отметки. | без доработок | /items (required); /nextCursor | `/home/roman/Work/consolem/api/openapi.json:15468` |
| `ExportArea` | mmexport.ViewArea | x/y/w/h — left/top и размеры в долях кадра; валидация 0≤x,y≤1, w,h>0, x+w,y+h≤1. | без доработок | /x (required); /y (required); /w (required); /h (required) | `/home/roman/Work/consolem/api/openapi.json:15486` |
| `ExportCamera` | mmexport.LiveMode.Source/ArchiveMode.Source + Unit.uid | uid — внешний UUID access_point; area — crop_area; settings — SourceSetting; запись/период — отдельные ExportPart. | без доработок | /uid (required); /archiveId; /area | `/home/roman/Work/consolem/api/openapi.json:15519` |
| `ExportPeriod` | primitive.TimeRange/TimeRangeTS | from/to — start/end timestamps; пересечения и пустой диапазон валидируются до запуска. | без доработок | /from (required); /to (required) | `/home/roman/Work/consolem/api/openapi.json:15539` |
| `ExportQuality` | mmexport EQuality/EVideoCodec/EAudioCodec/EFrameFrequency | video/audio/codecs/fps — типизированные настройки StreamSetting; отсутствие означает исходное качество. | без доработок | /codec; /compression; /resolution; /fpsDivisor; /maxFps; /speed | `/home/roman/Work/consolem/api/openapi.json:15558` |
| `ExportTitles` | mmexport.SubtitleInfo/CommonSetting | mode/details/font/position — subtitle_cast и FontInfo; soft/hard/file различаются по возможностям агента. | без доработок | /fields; /font; /color; /background; /backgroundAlpha; /overlay (enum="burned"/"soft"); /eventSource | `/home/roman/Work/consolem/api/openapi.json:15591` |
| `ExportCreate` | mmexport.Options + память ключа | cameras/periods/format/quality/titles/area — LiveMode/ArchiveMode и настройки; password/supervisor/idempotencyKey — только запрос, в журнал Options попадают без секрета. | без доработок | /idempotencyKey; /mode (required, enum="video"/"frame"); /source (enum="archive"/"live"); /cameras (required); /periods; /at; /bookmarkId; /format (required); /singleFile; /name; /password (writeOnly); /comment; /supervisor; /destination (enum="download"/"cloud"); /quality; /special; /highlight; /privacy; /titles | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/mmexport/Export.proto:361`<br>`/home/roman/Work/consolem/api/openapi.json:15667` |
| `AssistExport` | Проверенный ExportCreate без записи | Тело — ExportCreate без password/supervisor/idempotencyKey; план ничего не запускает; проверка и запуск — отдельными действиями человека. | без доработок | /mode (required, enum="video"/"frame"); /source (enum="archive"/"live"); /cameras (required); /periods; /at; /bookmarkId; /format (required); /singleFile; /name; /comment; /destination (enum="download"/"cloud"); /quality; /special; /highlight; /privacy; /titles | `/home/roman/Work/consolem/api/openapi.json:15840` |
| `ExportCheck` | Проверка ExportCreate без StartSession | errors — все ошибки с field/params; files — планируемые файлы; grants — права; запись не создаётся. | без доработок | /ok (required); /errors (required); /transcode (required); /estimate; /files (required); /noRecording | `/home/roman/Work/consolem/api/openapi.json:15986` |
| `ExportPart` | Элементарный источник ExportService Session | uid — камера; state/code/progress — ход части; files — связанные File; ошибка части не скрывается общим succeeded. | без доработок | /uid (required); /from; /to; /at; /state (required, enum="wait"/"run"/"ok"/"fail"/"cancel"); /percent (required); /code (enum="no_recording"/"unreachable"/"no_space"/"limit"/"offline"/"expired"); /partial | `/home/roman/Work/consolem/api/openapi.json:16071` |
| `ExportFile` | mmexport.Result.File + журнал | id — path или opaque key; uid — камера; size/timestamps/mime — из File; link не хранится постоянно. | без доработок | /id (required); /uid; /name (required); /sizeBytes (required); /sha256; /mediaType (required); /expiresAt (required) | `/home/roman/Work/consolem/api/openapi.json:16144` |
| `Export` | ExportService.Session + State + Result | id — session.id; state/created/finished — состояние; request — Options; items — части; files — Result.files; retryOf — журнал; supervisor не считается подтверждением. | без доработок | /id (required); /state (required, enum="queued"/"running"/"done"/"failed"/"cancelled"/"expired"); /createdAt (required); /finishedAt; /expiresAt; /by (required); /supervisedBy; /progress (required); /parts (required); /files (required); /request (required); /enforced; /transcode; /retryOf | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/mmexport/ExportService.proto:8`<br>`/home/roman/Work/consolem/api/openapi.json:16182` |
| `ExportPage` | ExportService.ListSessionsResponse | items — SessionInfo; nextCursor — native next_page_token; порядок определяется владельцем сессий. | без доработок | /items (required); /nextCursor | `/home/roman/Work/consolem/api/openapi.json:16304` |
| `ExportFileLink` | HTTP-шлюз ExportService.DownloadFile | url/expiresAt — короткая подписанная ссылка; contentDisposition=attachment и Range выполняет шлюз; локальный путь не раскрывается. | состояние бакенда | /url (required); /expiresAt (required) | `/home/roman/Work/consolem/api/openapi.json:16322` |
| `ExportGrant` | SecurityService global/object permissions | allowed/refusal/supervisorRequired — вычисленные права; devices — решения по каждой uid; privacy и supervisor не подменяются паролем. | без доработок | /allowed (required); /passwordRequired (required); /privacyForced (required); /supervisorRequired (required); /watermark (required); /depthHours; /refusal; /devices (required) | `/home/roman/Work/consolem/api/openapi.json:16340` |
| `RecordingDays` | ArchiveService.GetCalendarResponse | days — даты с записью; camera uid и timezone применяются к диапазону запроса. | без доработок | /days (required); /unavailable (required) | `/home/roman/Work/consolem/api/openapi.json:16410` |
| `ExportReference` | Допустимые mmexport Options и ограничения адаптера | formats/qualities/codecs/limits — фактически поддерживаемые типы и значения; features export* объявляются только при полной поддержке. | без доработок | /formats (required); /compression (required); /resolutions (required); /fpsDivisors (required); /titleFields (required); /fonts (required); /privacyModes (required); /destinations (required); /limits (required) | `/home/roman/Work/consolem/api/openapi.json:16448` |
| `ArchiveFetchRequest` | Новый ArchiveService.FetchRequest | archiveId/from/to — владелец и период; edgeOnly — только забор без закрепления; владелец проверяет квоту. | доработка NativeBL | /archiveId (required); /from (required); /to (required); /edgeOnly | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:90`<br>`/home/roman/Work/consolem/api/openapi.json:16696` |
| `ArchiveFetchResult` | Новый ArchiveService.FetchResponse + журнал | accepted — фактически поданные интервалы; refused — диапазон и reason; итог позже читается из журнала/события. | доработка NativeBL | /accepted (required); /refused (required); /edgeOrdered | `/home/roman/Work/consolem/api/openapi.json:16723` |
| `Text` | Локализованные имена PropertyDescriptor/Action/Event | key — стабильный ключ словаря; text — fallback; lang — язык; WebUI сначала ищет key. | без доработок | /key; /text (required); /lang | `/home/roman/Work/consolem/api/openapi.json:16768` |
| `JsonSchema` | ConfigurationService.PropertyDescriptor и ограничения | type/properties/required/items/enum/minimum/maximum/default/readOnly/writeOnly — тип и constraints; x-* — атрибуты reference/secret/inherit/dependent; unknown type остаётся readOnly. | без доработок | скалярное значение | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/PropertyDescriptor.proto:14`<br>`/home/roman/Work/consolem/api/openapi.json:16790` |
| `AccessClass` | UnitKind.access + SecurityService permissions | class — общий класс доступа; levels — упорядоченные view/edit/admin или специальные уровни; also — дополнительные классы; правила преобразования в Global/Group/Object permissions. | без доработок | /class (required); /label; /levels (required); /levelLabels; /also | `/home/roman/Work/consolem/api/openapi.json:16796` |
| `ActionDescriptor` | AcfaService.Action; ConfigurationService.ResetOperation; предметные действия | id/label/execution/scope — описание действия; params/result — PropertyDescriptor; right/ruleAction/ruleOnly/ruleRight — правила доступа и автоматизации. | без доработок | /id (required); /label (required); /execution (required, enum="instant"/"longRunning"); /scope (default=["unit"]); /params; /result; /confirm; /group; /ruleAction; /right; /ruleOnly; /ruleRight | `/home/roman/Work/consolem/api/openapi.json:16863` |
| `EventDescriptor` | Domain.DetectorEventInfo; AcfaService.Event; предметные события NativeBL | id/label/severity/params — событие; right — требуемое право; ends — двухфазность; rule/alarm управляют допуском в правила и настройки тревог. | без доработок | /id (required); /label (required); /severity (enum="info"/"warning"/"error"/"critical"/"alarm"); /params; /right; /ends; /rule (default=true); /alarm (default=true) | `/home/roman/Work/consolem/api/openapi.json:16944` |
| `Profile` | Версионируемый реестр общих профилей consolem | id/version/properties/status/apis — контрактный смысл имени; не копировать NativeBL типы наружу; несовместимое изменение требует новой версии профиля. | без доработок | /id (required); /label; /properties; /status; /apis | `/home/roman/Work/consolem/api/openapi.json:16992` |
| `UnitKind` | UnitDescriptor/factory + PropertyDescriptor + Acfa Action/Event + права | kind/labels/parents/implements/capabilities — типовая модель; schema — JSON Schema; actions/events/access/apiRights — предметные каталоги; setupUi и x-* — данные плагина; schemaPerUnit/shape управляют чтением. | без доработок | /kind (required); /origin; /label (required); /labelPlural; /labelCount; /icon; /parents (required); /children; /dynamicCreate; /implements; /capabilities; /access; /schema (required); /schemaPerUnit; /shape (enum="unit"/"document"); /actions; /events; /setupUi; /createParents; /apiRights; /x-archive; /x-ui-category | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:27`<br>`/home/roman/Work/consolem/api/openapi.json:17031` |
| `UnitCondition` | Предметные состояния Domain/Acfa/Archive | code/severity/state/since — условие; link/observed/observedVersion — состояние связи и применения; нет heartbeat — не выдумывать ok. | без доработок | /type (required); /status (required, enum="true"/"false"/"unknown"); /reason; /params; /since | `/home/roman/Work/consolem/api/openapi.json:17294` |
| `UnitStatus` | DomainService и предметные наблюдения NativeBL | link/observedVersion — связь и применённая версия; observed — фактические размещение и измерения; conditions — UnitCondition; replicationStatus и лаг читаются только у подтверждённого источника. | состояние бакенда | /link (enum="online"/"offline"/"unknown"); /observedVersion; /observed; /conditions | `/home/roman/Work/consolem/api/openapi.json:17329` |
| `Unit` | ConfigurationService.UnitDescriptor + DomainService + GroupManager | uid/kind/parentId/name/domainId — дерево; properties — PropertyDescriptor; secrets — только признак; inherited — источник значения; status — наблюдение; version — config_etag/журнал; folders — membership; capabilities/writable — фактические права и схема. | без доработок | /uid (required); /kind (required); /parentId (required); /name (required); /domainId; /folders; /version (required); /properties (required); /secrets; /inherited; /status; /writable; /capabilities; /hasChildren; /match | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:27`<br>`/home/roman/Work/consolem/api/openapi.json:17378` |
| `UnitCreate` | ConfigurationService.Unit + factory + вложенные children | kind/parentId/name/properties/folders — новый Unit; children — вложенные UnitCreate; transient поля не сохраняются; id выдаёт сервер. | доработка NativeBL | /kind (required); /parentId; /name; /domainId; /folders; /properties (required); /candidateId; /children | `/home/roman/Work/consolem/api/openapi.json:17496` |
| `UnitPatch` | ChangeConfig Unit + folders + Resize | name/folders/properties — Merge Patch; null снимает nullable; readOnly/immutable/transient запрещены по правилам; секреты не читаются. | доработка NativeBL | /name; /folders; /properties | `/home/roman/Work/consolem/api/openapi.json:17546` |
| `UnitsCreateRequest` | Пакет UnitCreate + память повторов | idempotencyKey — ключ пакета; items — независимые записи с детьми; ошибки одного не отменяют остальные. | доработка NativeBL | /idempotencyKey; /items (required) | `/home/roman/Work/consolem/api/openapi.json:17568` |
| `UnitsCreateResult` | ChangeConfigResponse + чтение Unit | done — index и unit; failed — index/code/field; полное дерево созданных детей читается, а не предсказывается. | доработка NativeBL | /done (required); /failed (required) | `/home/roman/Work/consolem/api/openapi.json:17588` |
| `Creatable` | ConfigurationService.BatchGetFactories и UnitDescriptor.factory | items — допустимые дочерние типы; каждый содержит kind, label, schema, actions/events и unitOptions; пустой createParents запрещает отдельное создание. | без доработок | /items (required) | `/home/roman/Work/consolem/api/openapi.json:17655` |
| `UnitActionRequest` | Параметры ActionDescriptor | params — JSON по схеме действия; idempotencyKey используется для длительной/небезопасной операции по правилам; секреты только writeOnly. | без доработок | /params; /idempotencyKey | `/home/roman/Work/consolem/api/openapi.json:17696` |
| `UnitActionResult` | Результат предметного действия или Operation | result — выход по ActionDescriptor.result; operation — ссылка на долгую операцию; ошибки — Problem с params.field. | без доработок | /result (required); /unit | `/home/roman/Work/consolem/api/openapi.json:17711` |
| `UnitMoveRequest` | ChangeConfig parent или DomainManager Add/Drop | parentId — новый родитель или null; params.fingerprint — подтверждение сервера; moveTo домена передаётся отдельным правилом удаления. | доработка NativeBL | /parentId (required); /params | `/home/roman/Work/consolem/api/openapi.json:17729` |
| `UnitsValidateRequest` | UnitCreate/UnitPatch + контекст валидатора | items — документы на проверку; mode — create/patch; existing uid и parentId используются для ссылок, запись не происходит. | без доработок | /items (required) | `/home/roman/Work/consolem/api/openapi.json:17750` |
| `UnitsValidateResult` | Результат валидатора | items — исход по каждой строке; errors — все ProblemError с указателем; валидная строка не получает записанный id. | без доработок | /items (required) | `/home/roman/Work/consolem/api/openapi.json:17792` |
| `ProblemError` | Детали схемы/предметной ошибки | field — JSON Pointer; keyword — слово JSON Schema; message — безопасное описание; params — машинные детали. | без доработок | /code (required); /field; /params | `/home/roman/Work/consolem/api/openapi.json:17826` |
| `KindsList` | Собранный реестр UnitKind и Profile | items — все виды; profiles — профили; ETag — SHA-256 нормализованного описания; If-None-Match → 304. | без доработок | /items (required); /profiles | `/home/roman/Work/consolem/api/openapi.json:17848` |
| `UnitBrief` | Краткая проекция Unit | uid/kind/name/parentId/domainId/version — обязательные поля; subtype — x-ui-category; status/brief — только поля поиска и наблюдения. | без доработок | /uid (required); /kind (required); /name (required); /parentId (required); /domainId; /version; /subtype; /status; /brief | `/home/roman/Work/consolem/api/openapi.json:17869` |
| `Right` | UnitKind apiRights/action/event right + SecurityService | class/level/operation — требуемое право; параметры right при отказе называют класс и уровень. | без доработок | /class; /level (required) | `/home/roman/Work/consolem/api/openapi.json:17948` |
| `KindActionResult` | Результат Discovery.Probe/ArchiveVolume.Probe/DomainManager.ProbeNodes | result — результат по схеме действия; errors — по адресу/элементу; секреты не возвращаются. | доработка NativeBL | /result (required) | `/home/roman/Work/consolem/api/openapi.json:17966` |
| `RuleCheck` | logic.MacroCheckRule | what=record/safe/armed/online; target/depthSec — RecordCheck/ArmStateCheck; yes/no — success_rules/failure_rules. | без доработок | /control (required, enum="check"); /what (required, enum="record"/"safe"/"armed"/"online"); /target (required); /depthSec; /yes (required); /no (required) | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:729`<br>`/home/roman/Work/consolem/api/openapi.json:17982` |
| `RuleAfter` | logic.MacroAfterRule | control=after; sec — timeout; ветви — rules/timeout_rules; ждёт конец предыдущего шага. | без доработок | /control (required, enum="after"); /sec (required) | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:774`<br>`/home/roman/Work/consolem/api/openapi.json:18041` |
| `RuleAbort` | logic.MacroAbortRule | control=abort; прекращает последующие и охватывающие шаги по правилам MacroRule. | без доработок | /control (required, enum="abort") | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:786`<br>`/home/roman/Work/consolem/api/openapi.json:18064` |
| `PosRawLines` | EventHistoryService.ReadTextEventsResponse | items — строки в порядке ответа; truncated/unavailable сохраняют неполноту. | без доработок | /items (required) | `/home/roman/Work/consolem/api/openapi.json:18080` |
| `PosRawLine` | events.TextEvent | text — строка; at — occurred; id — идентификатор события; fields — предметные поля без маскировки типов. | без доработок | /at (required); /text (required) | `/home/roman/Work/consolem/api/openapi.json:18096` |
| `EdgeReplicationStatus` | ArchiveBinding и состояние репликации исполнителя | state/lagSec/timeLeft/last/next/bytesToday/gaps/cameras — фактический runtime; excludedCameras не смешиваются с работающими; версия объекта не меняется. | без доработок | /state (required, enum="off"/"waiting"/"planned"/"running"/"ok"); /lagSec; /timeLeftSec; /lastTransferAt; /nextTransferAt; /bytesToday; /gaps (required); /cameras | `/home/roman/Work/consolem/api/openapi.json:18115` |
| `EdgeReplicationGap` | События/состояние репликации и журнал | from/to — границы пропуска; result=queued/done/lost — фактический исход; пропуск не создаётся по времени без подтверждения. | без доработок | /cameraId; /from (required); /to (required); /result (required, enum="queued"/"done"/"lost") | `/home/roman/Work/consolem/api/openapi.json:18230` |


## 8. Реестр препятствий и решений


### 8.1. П-01. Универсальные записи и строгая проверка версии


- **Место:** createUnits, patchUnit, deleteUnit, moveUnit, putUnitRecordingTarget, deleteObjects; Unit.version, If-Match и ETag.
- **Требование OpenAPI:** Версия меняется при каждой смене конфигурации, включая A→B→A, но не меняется от наблюдений. If-Match защищает всю запись; конфликт возвращает 412 и current (`/home/roman/Work/consolem/api/BACKEND.md:105`).
- **Возможность NativeBL:** UnitDescriptor возвращает config_etag, а ChangeConfigRequest не принимает ожидаемые версии (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:27`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`). GroupManager, DomainManager и ArchiveService имеют такой же пробел для своих изменений.
- **Препятствие:** Предварительное чтение и сравнение etag оставляет гонку до записи. Составной Unit может затрагивать ConfigurationService, GroupManager, DomainManager и ArchiveService.
- **Последствие:** Два администратора могут молча затереть изменения друг друга. Повтор старого содержимого может вернуть прежний ETag и принять устаревший черновик за актуальный.
- **Рекомендуемое решение:** Для Unit-only записи добавить CAS в ChangeConfig. Для составной записи вызвать ChangeUnitAggregate у одного владельца транзакции, который проверит все версии и атомарно зафиксирует части. Независимые последовательные CAS не используются. Внешняя версия объединяет монотонные версии источников; наблюдаемый status в неё не входит.
- **Оценка изменения OpenAPI:** Не ослаблять If-Match и не заменять его хэшем ответа. Такое изменение OpenAPI устранило бы гарантию конкурентной записи, но не работу владельца данных.
- **Изменение NativeBL:** expected_config_etags в ChangeConfig и агрегатный ChangeUnitAggregate с ожиданиями групп, домена и томов; expected_old_size в Resize; fingerprint/domain_etag при переносе узла.
- **Компромисс и его цена:** Не принят. Частичная эмуляция не объявляется полной поддержкой.
- **Совместимость:** Существующие поля и RPC сохраняются; новые возможности добавляются как необязательные поля или отдельные RPC.
- **Проверка:** Две конкурирующие правки; отказ между ConfigurationService и GroupManager; отказ между узлами fanout; A→B→A; изменение папки и размера тома; отсутствие частичной записи после 412.
- **Статус уверенности:** Отсутствие CAS подтверждено proto. Атомарность распределённого Commit требует отдельной проверки, потому что NativeBL распределяет пакет по узлам (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ConfigurationService.cpp:176`).


### 8.2. П-02. Длительные операции, повторы и откат


- **Место:** listOperations, createOperation, getOperation, pauseOperation, resumeOperation, cancelOperation, retryFailedOperation, revertOperation, redoOperation; все пакетные записи.
- **Требование OpenAPI:** Ключ повтора возвращает прежний ответ без новой записи. Операция выполняет шаги по одному, сохраняет исходы и восстанавливается после перезапуска (`/home/roman/Work/consolem/api/BACKEND.md:114`, `/home/roman/Work/consolem/api/BACKEND.md:119`).
- **Возможность NativeBL:** ChangeConfig принимает пакет, но не хранит внешний idempotencyKey и общий жизненный цикл Operation (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`). W2C уже задаёт собственный технический журнал (`/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.4-backend.norms.md:174`).
- **Препятствие:** Один RPC не даёт памяти повторов, блокировок, отмены и отката. Повтор после потери ответа может создать дубликат.
- **Последствие:** Двойной клик создаёт объект дважды, а перезапуск теряет операцию и делает откат небезопасным.
- **Рекомендуемое решение:** Бакенд хранит технический журнал: ключ, хэш тела, состояние, исход шага, корни блокировок и before/after без секретов. Повтор продолжает только незавершённые шаги. Revert/redo создают новые операции и проверяют before/after.
- **Оценка изменения OpenAPI:** Не требуется. Перенос журнала в NativeBL увеличил бы общий контракт каждой VMS, хотя повтор HTTP-запроса остаётся обязанностью бакенда.
- **Изменение NativeBL:** Дополнительная идемпотентность NativeBL не нужна. Обязателен CAS из П-01.
- **Компромисс и его цена:** Секреты не хранятся в журнале. Шаг, которому нужен новый секрет, требует повторного ввода; это ограничение безопасности.
- **Совместимость:** Существующие поля и RPC сохраняются; новые возможности добавляются как необязательные поля или отдельные RPC.
- **Проверка:** Повтор до, во время и после шага; перезапуск; BUSY; отмена; retry только failed; revert/redo после чужой правки.
- **Статус уверенности:** Модель журнала подтверждена нормами W2C; её перенос на универсальные шаги предложен.


### 8.3. П-03. SSE, досылка и большие перечни


- **Место:** stream, putStreamWatch, listUnits, listJournal, getTreeChildren, getTreePaths, listOperations, listRuleFires, listAccessHistory.
- **Требование OpenAPI:** SSE начинается с hello, досылает Last-Event-ID или честно отправляет stream.reset. Watch ограничивает поток, а курсоры остаются непрозрачными (`/home/roman/Work/consolem/api/BACKEND.md:168`, `/home/roman/Work/consolem/api/BACKEND.md:176`).
- **Возможность NativeBL:** DomainNotifier поддерживает подписку и обновление фильтров (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Notification.proto:124`). DomainService и EventHistory дают предметные события и страницы.
- **Препятствие:** NativeBL не хранит внешнюю историю Last-Event-ID и не создаёт сообщения operation/export/replication/prompt. Распределённые списки не дают единого курсора.
- **Последствие:** Переподключение теряет или дублирует события, а страницы повторяются или пропадают.
- **Рекомендуемое решение:** Бакенд назначает монотонные SSE id, хранит ограниченный журнал и при потере отправляет reset. Курсор содержит native tokens или устойчивый ключ и подпись фильтра.
- **Оценка изменения OpenAPI:** Не требуется. Новый контракт уже выражает нужную семантику.
- **Изменение NativeBL:** Нет. История и внешние типы сообщений относятся к бакенду.
- **Компромисс и его цена:** После потери журнала допускается только stream.reset с повторным чтением, а не выдуманная досылка.
- **Совместимость:** Существующие поля и RPC сохраняются; новые возможности добавляются как необязательные поля или отдельные RPC.
- **Проверка:** Обрыв между событиями, смена экземпляра, потеря буфера, watch, kinds.changed, export.*, replication.*, prompt.*, reset и большие страницы.
- **Статус уверенности:** Механизм подписки подтверждён proto; журнал и преобразования предложены.


### 8.4. П-04. Личность, права и секреты


- **Место:** Все операции; особенно applyAccess, createUnits, patchUnit, createExport и StreamAccount.
- **Требование OpenAPI:** Невидимый объект ведёт себя как 404, операции не повышают права, а секреты только записываются и не попадают в ответы и журналы (`/home/roman/Work/consolem/api/BACKEND.md:209`, `/home/roman/Work/consolem/api/BACKEND.md:215`).
- **Возможность NativeBL:** NativeBL проверяет auth_token и предметные права (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:100`). SecretPropertyAttribute указывает, что возвращаемое значение не является настоящим секретом (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/PropertyAttribute.proto:58`).
- **Препятствие:** Системный JWT имеет широкие права, а маска секрета может попасть в diff как значение. Раздельные RPC прав усложняют атомарность.
- **Последствие:** Утечка секрета или повышение привилегий делает единый API небезопасным.
- **Рекомендуемое решение:** Каждый предметный RPC получает JWT того же пользователя. Бакенд пропускает секреты только в write-канале, удаляет их из журналов и скрывает невидимые объекты.
- **Оценка изменения OpenAPI:** Не требуется. Новый контракт уже выражает нужную семантику.
- **Изменение NativeBL:** Для личности и масок изменений нет. Атомарный ApplyConfig описан в П-10.
- **Компромисс и его цена:** Не принят. Частичная эмуляция не объявляется полной поддержкой.
- **Совместимость:** Существующие поля и RPC сохраняются; новые возможности добавляются как необязательные поля или отдельные RPC.
- **Проверка:** 403/404 по правам, системный JWT как пользовательская сессия, пароли в ответах, SSE, журналах, before/after и assist.
- **Статус уверенности:** Правила NativeBL подтверждены кодом; состав фильтрации предложен.


### 8.5. П-05. Домены, серверы и ретрансляторы в универсальной модели


- **Место:** moveUnit, deleteUnit, runKindAction, listRelays, getRelay; виды vms.domain и vms.server.
- **Требование OpenAPI:** Универсальные Unit сохраняют идентификаторы, перенос содержимого, fingerprint и топологию. Действие probe сервера возвращает результат по каждому адресу (`/home/roman/Work/consolem/api/BACKEND.md:180`).
- **Возможность NativeBL:** DomainManager умеет ProclaimDomain, AddNode, DropNode и EnumerateNodes (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:9`). Полный инвентарь не содержит ProbeNodes и TopologyService.
- **Препятствие:** Универсальный маршрут сам по себе не выполняет доменный каскад и не узнаёт топологию. Нельзя заменить эти действия синтетическими записями бакенда.
- **Последствие:** Перенос сервера или удаление домена может потерять конфигурацию, а выдуманная топология покажет неверные связи.
- **Рекомендуемое решение:** Сохранить ProclaimDomain/AddNode/DropNode. Добавить ConfigureDomain/DeleteDomain с CAS, ProbeNodes с fingerprint и TopologyService. Бакенд маршрутизирует действия по UnitKind.
- **Оценка изменения OpenAPI:** Уже применено: домены и серверы вошли в /units и /kinds/{kind}/actions. Это сократило повторяющиеся HTTP-проекции, но не отменило доменные гарантии NativeBL.
- **Изменение NativeBL:** Минимальные дополнения DomainManager и новый TopologyService. Отдельные HTTP-маршруты domains/servers больше не нужны.
- **Компромисс и его цена:** Не принят. Частичная эмуляция не объявляется полной поддержкой.
- **Совместимость:** Существующие поля и RPC сохраняются; новые возможности добавляются как необязательные поля или отдельные RPC.
- **Проверка:** Создание, переименование и удаление домена с moveTo; последний домен; неверный fingerprint; probe; повтор переноса; состав relays и 404.
- **Статус уверенности:** Существующие RPC подтверждены. Отсутствие проекций установлено по полному инвентарю из 125 proto-файлов.


### 8.6. П-06. Динамические виды, запись и предметные действия


- **Место:** listKinds, getKind, getCreatable, listUnits, getUnit, getUnitSchema, validateUnits, createUnits, patchUnit, runUnitAction, PTZ и пресеты.
- **Требование OpenAPI:** WebUI получает новый вид, схему, действия и события без отдельного кода клиента. Запись сохраняет типы, ссылки, null и отсутствие поля (`/home/roman/Work/consolem/api/README.md:130`).
- **Возможность NativeBL:** ConfigurationService возвращает UnitDescriptor, PropertyDescriptor и factory (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:27`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/PropertyDescriptor.proto:14`). AcfaService, TelemetryService и MediaService покрывают предметные действия.
- **Препятствие:** Схема и factory упрощают отображение, но не дают CAS. Медиашлюз и временные URL не принадлежат NativeBL.
- **Последствие:** Постоянная проекция по имени типа потеряет новые драйверы, а запись без CAS потеряет чужие изменения.
- **Рекомендуемое решение:** Строить JSON Schema из descriptors, ограничений и PropertyAttribute. Для записи строить минимальный diff и вызывать CAS. Действия маршрутизировать по каталогу, а не по названию operationId.
- **Оценка изменения OpenAPI:** Уже применено: универсальная модель /kinds и /units — главное сокращение NativeBL. Возврат к отдельным схемам Device/Archive/Volume увеличил бы адаптер.
- **Изменение NativeBL:** Только общий CAS ConfigurationService и условный Resize. Новых RPC для PTZ, пресетов и ACFA не нужно.
- **Компромисс и его цена:** Не принят. Частичная эмуляция не объявляется полной поддержкой.
- **Совместимость:** Существующие поля и RPC сохраняются; новые возможности добавляются как необязательные поля или отдельные RPC.
- **Проверка:** Round-trip произвольного вида и вложенных детей; новый плагин без изменения WebUI; null/writeOnly/readOnly; отказ устройства; отмена live и talk.
- **Статус уверенности:** RPC и descriptors подтверждены. Каждое семейство драйверов требует собственного round-trip теста.


### 8.7. П-07. Архивы, постоянный обход, скан и забор записей


- **Место:** patchUnit, fetchUnitArchive, listArchiveWatches, createArchiveWatch, patchArchiveWatch, deleteArchiveWatch, listArchiveScans, createArchiveScan, deleteArchiveScan.
- **Требование OpenAPI:** Resize не должен стирать данные при гонке. Watch продолжается после перезапуска. Scan возвращает фактический результат. Fetch заказывает копирование интервала из edge в архив (`/home/roman/Work/consolem/api/BACKEND.md:183`).
- **Возможность NativeBL:** ArchiveService предоставляет Resize, FormatVolumes, GetHistory2 и CreateReaderEndpoint (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:90`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:308`). VMDAService выполняет конечный typed query (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/VMDA.proto:66`).
- **Препятствие:** Resize не принимает ожидаемый размер. VMDA query не является постоянным watch. CreateReaderEndpoint читает поток, но не заказывает забор. QueryDescription не покрывает все критерии, а ExecuteQueryResponse не содержит ArchiveScanResult (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/VMDA.proto:48`).
- **Последствие:** Гонка размера стирает архив, конечный query останавливается после первого прохода, playback не создаёт копию, а intervals/progress/origin не дают covered/partial/why.
- **Рекомендуемое решение:** Добавить условный Resize, ArchiveWatchService и ArchiveService.Fetch. Расширить QueryDescription, ввести job_id, ListQueryJobs и QueryJobResult. Cleanup должен адресовать job_id, а не только camera/schema.
- **Оценка изменения OpenAPI:** Не заменять fetch чтением playback и не сводить watch к scan. Не вычислять ArchiveScanResult из числа интервалов: covered и partial знает только исполнитель.
- **Изменение NativeBL:** optional expected_old_size; ArchiveWatchService со строковым params и страницами; QueryDescription, QueryJobResult, ListQueryJobs и Cleanup.job_id; Fetch с accepted/refused.
- **Компромисс и его цена:** Виды сканов, которые VMDA не исполняет, не объявляются справочником. Это временная стадия, а не полный целевой набор.
- **Совместимость:** Существующие поля и RPC сохраняются; новые возможности добавляются как необязательные поля или отдельные RPC.
- **Проверка:** Гонка shrink; watch после перезапуска; строковые params; страницы; scan каждого объявленного вида; end/covered/asked/events/partial/why; отмена job; accepted/refused; фактический интервал после Fetch.
- **Статус уверенности:** Существующие RPC и ограничения подтверждены proto. Новые runtime-контракты предложены.


### 8.8. П-08. Правила, запуски и ответы операторов


- **Место:** listRules, getRule, listRuleFires, createRule, putRule, updateRules, reorderRules, testRule, runRule, retryRuleFire, listRulePrompts, answerRulePrompt и удаление правил.
- **Требование OpenAPI:** Правило хранит типизированные события, условия и дерево шагов. Чтение возвращает фактический RuleStatus. RuleFire содержит events/checks/steps. Test не выполняет действия, retry повторяет только failed, prompt продолжает конкретный запуск (`/home/roman/Work/consolem/api/BACKEND.md:159`, `/home/roman/Work/consolem/api/BACKEND.md:196`).
- **Возможность NativeBL:** MacroConfig содержит условия и правила (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:801`). ChangeMacros меняет конфигурацию, а LaunchMacro запускает её. MacroEvent содержит базовую идентичность и фазу, но не полную трассу (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:1209`).
- **Препятствие:** Нет CAS, mute/order, GetMacroStates и типизированной MacroRun. LaunchMacro не принимает draft, не повторяет только failed и не управляет prompt. MacroEscalateLevel должен сохранять via.
- **Последствие:** Простой повтор LaunchMacro выполнит действия дважды. Тест без изоляции изменит систему. Из MacroEvent нельзя честно собрать RuleFire, а из ScenarioStatus нельзя получить RuleStatus.
- **Рекомендуемое решение:** Добавить поля MacroConfig и CAS, GetMacroStates, типизированную MacroRun, ListMacroRuns/GetMacroRun, TestMacro, RetryMacro и prompt RPC. Историю версий хранить в бакенде, а фактический запуск — у исполнителя.
- **Оценка изменения OpenAPI:** Не заменять test/retry/prompt обычным LaunchMacro и не убирать трассу из контракта. Это уменьшит proto, но изменит обещанное поведение API.
- **Изменение NativeBL:** config_etag, log_only/log_only_since, mute, order, ask/escalate с via; expected versions; MacroState, MacroRun и runtime RPC.
- **Компромисс и его цена:** Если исполнитель не подтверждает изоляцию теста, testRule не объявляется доступным.
- **Совместимость:** Существующие поля и RPC сохраняются; новые возможности добавляются как необязательные поля или отдельные RPC.
- **Проверка:** Round-trip всех ветвей и via; RuleStatus включая off/modeId/windowId; events/checks/steps; тест без действий; повтор только failed; первый ответ; восстановление после перезапуска.
- **Статус уверенности:** Структура MacroConfig и ограничения RPC подтверждены. Детали новой трассы требуют проверки на реальном исполнителе.


### 8.9. П-09. Расписания, особые дни, режимы и окна


- **Место:** Все операции schedules, day-groups, modes и maintenance-windows.
- **Требование OpenAPI:** Сервер вычисляет расписания в timezone системы, каскады сохраняют ссылки, а режимы имеют одну версию снимка (`/home/roman/Work/consolem/api/BACKEND.md:162`, `/home/roman/Work/consolem/api/BACKEND.md:165`).
- **Возможность NativeBL:** TimeZoneManager хранит TimeZone и TZInterval (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:10`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:161`). Полный инвентарь не содержит DayGroup, ObjectMode и MaintenanceWindow.
- **Препятствие:** TimeZone не содержит kind/week/cycle/dates/astro/overrides/valid/owner/builtin. GenericSettings сделал бы бакенд вторым владельцем и не вычислял бы режим. Плоская модель также потеряла бы DayGroup.rules и nullable-поля режимов.
- **Последствие:** Разные вычислители W2C и NGP выберут разные режимы в один момент, а неполный proto не сможет вернуть исходный документ.
- **Рекомендуемое решение:** Дополнить TimeZone всеми вариантами Schedule и добавить AutomationLibraryService с типизированными DayGroup.rules, ObjectMode.off/builtin, ModeCurrent.source/until/by и MaintenanceWindow.rule_scope. Вычисление выполняет сервер.
- **Оценка изменения OpenAPI:** Не переносить основные данные в GenericSettings и не вычислять режим в WebUI. Это сократит NativeBL только ценой второго владельца и разного поведения бакендов.
- **Изменение NativeBL:** TimeZone.config_etag и полные поля Schedule; CAS; AutomationLibrary.proto с presence/oneof для null и deprecated-полей.
- **Компромисс и его цена:** Не принят. Частичная эмуляция не объявляется полной поддержкой.
- **Совместимость:** Существующие поля и RPC сохраняются; новые возможности добавляются как необязательные поля или отдельные RPC.
- **Проверка:** Week/cycle/dates/astro со всеми координатами; range/ord; valid/owner/builtin; off/builtin; null против пустого списка; удаление связей; ручной режим до срока.
- **Статус уверенности:** Отсутствие моделей подтверждено полным инвентарём proto, включая TimeZonesManager (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:10`); новые контракты предложены.


### 8.10. П-10. Права, группы пользователей и учётки потоков


- **Место:** getAccess, applyAccess, listAccessGroups, listStreamAccounts, createStreamAccount, patchStreamAccount, deleteStreamAccount, resetStreamAccountPassword, syncCatalog.
- **Требование OpenAPI:** Снимок прав применяется атомарно с единой версией. dryRun не пишет, retryClusters повторяет только распространение. Группа пользователей не совпадает с ролью. Пароль возвращается один раз (`/home/roman/Work/consolem/api/BACKEND.md:220`, `/home/roman/Work/consolem/api/BACKEND.md:238`).
- **Возможность NativeBL:** SecurityService читает и меняет пользователей, роли, LDAP и разные семейства permissions (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:20`). StartLDAPSynchronization существует. RPC учёток потоков в инвентаре нет.
- **Препятствие:** Отдельные RPC не образуют транзакцию Access. Отдельной модели UserGroup нет. UserGroup.source является nullable-объектом каталога, а rolesUntil — nullable date.
- **Последствие:** Частичный apply создаёт непредсказуемый доступ, а потеря source меняет состояние синхронизации группы.
- **Рекомендуемое решение:** Добавить UserGroup и SecurityService.ApplyConfig с expected_security_etag, dry_run и retry_clusters. Создать StreamAccountService. Историю apply/cell хранить в бакенде без секретов.
- **Оценка изменения OpenAPI:** Не разбивать applyAccess на независимые HTTP-записи и не отождествлять UserGroup с Role. Оба упрощения меняют атомарность или смысл прав.
- **Изменение NativeBL:** ApplyConfig с dryRun/retryClusters и AccessSnapshot; ListUserGroups с типизированным UserGroupSource; StreamAccountService. Старые RPC сохраняются.
- **Компромисс и его цена:** notApplied допускается только для последующего распространения роли по кластерам, а не для частичной локальной записи.
- **Совместимость:** Существующие поля и RPC сохраняются; новые возможности добавляются как необязательные поля или отдельные RPC.
- **Проверка:** Отказ одной части откатывает локальный apply; dryRun возвращает applied=false/access=null; retryClusters при пустом changes; stale version; SELF_LOCKOUT; LDAP source; одноразовый пароль.
- **Статус уверенности:** Раздельные RPC и отсутствие учёток подтверждены. Атомарный контракт предложен.


### 8.11. П-11. Настройки и журнал


- **Место:** getSettings, patchSettings, listJournal.
- **Требование OpenAPI:** Settings возвращает только известные значения и единую версию. Journal сохраняет фильтры и признаки неполноты (`/home/roman/Work/consolem/api/BACKEND.md:139`).
- **Возможность NativeBL:** NTP, TimeZone, PasswordPolicy и Logic config имеют отдельные RPC (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:106`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:248`). EventHistory поддерживает фильтры (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/EventHistory.proto:206`).
- **Препятствие:** Значения mail.smtp/mail.hook и alarms.domain не имеют однозначного подтверждённого источника. Единого CAS снимка нет. Журнал требует слияния узлов.
- **Последствие:** Постоянная заглушка исказит конфигурацию, а неверный курсор потеряет события.
- **Рекомендуемое решение:** Сопоставить известные ключи с реальными сервисами. Владелец отвечает на Q-01. После ответа определить состав снимка и CAS. Журнал сливать по (occurredAt,id) с подписанным курсором.
- **Оценка изменения OpenAPI:** Возможное уточнение состава Settings рассматривается только после Q-01. Удаление непонятных полей до подтверждения их смысла сломало бы совместимость с W2C.
- **Изменение NativeBL:** CAS настроек и предметные поля Q-01 определяются после ответа владельца.
- **Компромисс и его цена:** getSettings и patchSettings не объявляются готовыми до ответа владельца; неизвестные значения не заполняются постоянными строками.
- **Совместимость:** Существующие поля и RPC сохраняются; новые возможности добавляются как необязательные поля или отдельные RPC.
- **Проверка:** Round-trip каждого ключа; stale If-Match без частичной записи; фильтры; дубликаты узлов; усечение и права.
- **Статус уверенности:** Источники ntp/sec/events/alarms подтверждены proto. Остальное остаётся открытым вопросом.


### 8.12. П-12. Ассистент и потоковый ход


- **Место:** assistTurn; AssistTurnRequest, AssistEvent, AssistPlanItem и AssistWorld.
- **Требование OpenAPI:** Ход возвращает SSE с progress и одним terminal событием, ничего не пишет сам и не передаёт секреты модели (`/home/roman/Work/consolem/api/BACKEND.md:204`, `/home/roman/Work/consolem/api/BACKEND.md:232`).
- **Возможность NativeBL:** W2C задаёт read-only инструменты, проверку плана и запись человеком (`/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.7-backend.norms.md:30`, `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.13-backend.norms.md:152`). NativeBL не предоставляет модель.
- **Препятствие:** Нужно выбрать модель и проверять смысл плана, а не только JSON. Новый AssistWorld содержит kinds+units вместо старых предметных коллекций.
- **Последствие:** Правдоподобный неверный план опаснее отказа. Прямая запись моделью нарушила бы контракт.
- **Рекомендуемое решение:** Перенести харнесы W2C на универсальные проекции, закрыть read-only инструменты и детерминированно проверять план по свежему чтению. WebUI применяет план отдельными операциями с версиями.
- **Оценка изменения OpenAPI:** Не разрешать модели прямую запись и не передавать ей секреты ради упрощения NativeBL. NativeBL здесь не является владельцем работы.
- **Изменение NativeBL:** Не требуется: ассистент использует проекции бакенда. Размещение модели определяет Q-02.
- **Компромисс и его цена:** До Q-02 можно проверять транспорт на стенде, но нельзя объявлять продуктовую готовность ассистента.
- **Совместимость:** Существующие поля и RPC сохраняются; новые возможности добавляются как необязательные поля или отдельные RPC.
- **Проверка:** Terminal события; отказ непроверенного плана; несанкционированные цели; отсутствие секретов; применение человеком; новые UnitKind и Unit.
- **Статус уверенности:** Правила W2C подтверждены документацией. Выбор модели и эксплуатационные параметры неизвестны.


### 8.13. П-13. Сценарии между камерами и их состояние


- **Место:** getScenarios, putScenarios, getScenariosStatus.
- **Требование OpenAPI:** Документ хранится целиком с одной версией, а состояние приходит из исполнителя и не меняет version (`/home/roman/Work/consolem/api/BACKEND.md:190`).
- **Возможность NativeBL:** MacroConfig хранит условия и действия с access points (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:801`). ChangeMacros изменяет их.
- **Препятствие:** Нужно отличать сценарии от Rule и получать фактический статус. ChangeMacros не имеет CAS.
- **Последствие:** Смешение моделей меняет автоматизацию, а синтетический watching скрывает неисправность.
- **Рекомендуемое решение:** Помечать сценарии метаданной MacroConfig, заменять документ с CAS и добавить GetScenarioStatus.
- **Оценка изменения OpenAPI:** Не требуется. Новый контракт уже выражает нужную семантику.
- **Изменение NativeBL:** CAS макросов и новый GetScenarioStatus.
- **Компромисс и его цена:** Не принят. Частичная эмуляция не объявляется полной поддержкой.
- **Совместимость:** Существующие поля и RPC сохраняются; новые возможности добавляются как необязательные поля или отдельные RPC.
- **Проверка:** Полная замена со stale 412; member/ref round-trip; статус двух кластеров; отказ одного; пульс не меняет версию.
- **Статус уверенности:** Хранение на MacroConfig предложено по подтверждённой модели. Runtime статус требует нового RPC.


### 8.14. П-14. Тестовый стенд


- **Место:** testReset, testClock, testEvent, testStreamElsewhere, testPutKind.
- **Требование OpenAPI:** Пять test-support операций нужны только стенду и не входят в продуктовый NativeBL (`/home/roman/Work/consolem/api/BACKEND.md:289`).
- **Возможность NativeBL:** OpenAPI описывает наборы, часы, события, второй экземпляр и изменение реестра видов (`/home/roman/Work/consolem/api/BACKEND.md:293`, `/home/roman/Work/consolem/api/BACKEND.md:297`).
- **Препятствие:** Нельзя сбрасывать продуктовый домен или останавливать его часы. testPutKind меняет только реестр стенда.
- **Последствие:** Тест мог бы удалить реальную конфигурацию или дать ложное подтверждение нового вида.
- **Рекомендуемое решение:** Поднять отдельный NGP стенд, fixture loader, виртуальный планировщик, генератор событий, реестр потоков и реестр видов. Продуктовый профиль возвращает TEST_SUPPORT_OFF.
- **Оценка изменения OpenAPI:** Не требуется. Новый контракт уже выражает нужную семантику.
- **Изменение NativeBL:** Продуктовый NativeBL не меняется.
- **Компромисс и его цена:** Не принят. Частичная эмуляция не объявляется полной поддержкой.
- **Совместимость:** Тестовый API изолирован и не расширяет права продуктового контура.
- **Проверка:** Сброс fixture; fixturePatch; actAs; ровный сдвиг часов; события без смены version; 404 старого clientId; kinds.changed после testPutKind.
- **Статус уверенности:** Требования подтверждены контрактом. Проект стенда предложен.


### 8.15. П-15. Удержание записей через защищённые отметки


- **Место:** createUnitHold, listUnitHolds, deleteHold, verifyHold; Hold и HoldState.
- **Требование OpenAPI:** Hold защищает интервал от перезаписи и показывает фактическое состояние каждой связанной записи. Обычная отметка не даёт такой гарантии (`/home/roman/Work/consolem/api/BACKEND.md:177`).
- **Возможность NativeBL:** Bookmark уже содержит protection и ArchiveBinding (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/bookmarks/Bookmark.proto:70`, `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/bookmarks/Bookmark.proto:127`). Реализация принудительно ставит NOT_PROTECTED при создании и обновлении (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/BookmarkService.cpp:2187`, `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/BookmarkService.cpp:2221`).
- **Препятствие:** Проблема находится в реализации, а не в отсутствии proto-модели. Запуск scheduler защиты закомментирован около BookmarkService.cpp:1063 (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/BookmarkService.cpp:1063`).
- **Последствие:** Если представить обычную отметку как Hold, архив сможет перезаписать нужный интервал.
- **Рекомендуемое решение:** Исправить BookmarkService: сохранять PROTECTED, запускать существующий механизм защиты и читать ArchiveBinding. Новый HoldService не нужен.
- **Оценка изменения OpenAPI:** Не объявлять Hold обычной отметкой и не убирать состояние защиты. Это скроет отсутствие гарантии, а не сократит работу.
- **Изменение NativeBL:** Только реализация BookmarkService. List/Get/Delete используют существующие RPC.
- **Компромисс и его цена:** Не принят. Частичная эмуляция не объявляется полной поддержкой.
- **Совместимость:** Proto и существующие клиенты Bookmark не меняются. Исправление затрагивает только запросы с protection=PROTECTED.
- **Проверка:** После создания интервал действительно защищён; trulyProtectedRange; частичная ошибка записи; снятие защиты не стирает запись; обычные отметки не меняются.
- **Статус уверенности:** Ограничение подтверждено исходным кодом BookmarkService (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/BookmarkService.cpp:2187`). Минимальное исправление предложено без нового proto.


### 8.16. П-16. Остановка фактического поиска устройств


- **Место:** stopDiscovery; состояние Discovery и кандидаты.
- **Требование OpenAPI:** После stopped новых находок нет, прежние кандидаты сохраняются, а итог читается через GET (`/home/roman/Work/consolem/api/README.md:75`).
- **Возможность NativeBL:** DiscoveryService предоставляет DiscoverNode и GetNodeDiscoveryProgress, но не StopNodeDiscovery (`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/discovery/Discovery.proto:74`). Обработчик прогресса при отмене контекста только выходит из цикла чтения (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DiscoveryService.cpp:296`).
- **Препятствие:** Отмена подписки не отменяет сам поиск. Журнал бакенда не может превратить закрытие SSE в фактическое stopped.
- **Последствие:** Клиент получит ложное подтверждение, а фоновый поиск продолжит находить устройства.
- **Рекомендуемое решение:** Добавить StopNodeDiscovery у владельца DiscoverNode. Бакенд вызывает его, ждёт PROGRESS_STATE_INTERRUPTED и только затем помечает поиск stopped.
- **Оценка изменения OpenAPI:** Не менять OpenAPI и не объявлять stopped после закрытия чтения прогресса. Это разные действия.
- **Изменение NativeBL:** Новый DiscoveryService.StopNodeDiscovery и реализация отмены владельца.
- **Компромисс и его цена:** Не принят. Частичная эмуляция не объявляется полной поддержкой.
- **Совместимость:** Существующие поля и RPC сохраняются; новые возможности добавляются как необязательные поля или отдельные RPC.
- **Проверка:** Остановить идущий поиск; дождаться INTERRUPTED; проверить отсутствие новых находок; повтор; сохранение кандидатов; независимость второго наблюдателя.
- **Статус уверенности:** Отсутствие stop RPC и поведение отмены подписки подтверждены proto и кодом (`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DiscoveryService.cpp:328`).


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
| A-01. Убрать If-Match или считать версию хэшем ответа | **Отклонить** | Не сокращает предметную запись и убирает защиту от гонок. A→B→A снова даст прежний хэш. | Нельзя принимать даже временно как полную поддержку. |
| A-02. Разделить applyAccess на независимые записи | **Отклонить** | Уменьшит один новый RPC, но разрешит частично применённый снимок прав и нарушит атомарность. | Существующие RPC можно использовать только внутри атомарного владельца, не как последовательную эмуляцию. |
| A-03. Хранить DayGroup, Modes и окна в GenericSettings | **Отклонить** | Уберёт AutomationLibraryService, но создаст второго владельца конфигурации и потребует отдельного вычислителя режима. | Не использовать как временную схему: миграция и прямые изменения NGP сделают её дороже. |
| A-04. Отождествить UserGroup и Role | **Отклонить** | Сократит модель SecurityService, но изменит назначение прав и состав участников. | Недопустимо. |
| A-05. Заменить постоянный ArchiveWatch конечным VMDA query | **Отклонить** | Уберёт новый сервис, но обход завершится после первого запроса и не восстановится после перезапуска. | На ранней стадии watch не объявляется в capabilities. |
| A-06. Свести test/retry/prompt к LaunchMacro | **Отклонить** | Уберёт runtime RPC, но тест выполнит реальные действия, retry повторит успешные шаги, а prompt не продолжит ожидание. | Сначала реализовать обычные Rule; test/retry/prompt остаются скрыты до готовности. |
| A-07. Заменить Archive Fetch вызовом CreateReaderEndpoint | **Отклонить** | Существующий RPC читает поток и не копирует интервал в целевой архив. | fetchUnitArchive остаётся недоступным до N-12. |
| A-08. Представить Hold обычной отметкой | **Отклонить** | Уберёт исправление BookmarkService, но запись останется незащищённой от перезаписи. | Обычные bookmarks выпускаются отдельно; holds ждут N-13. |
| A-09. Вернуть отдельные CRUD для каждого вида оборудования | **Отклонить** | Увеличит число проекций и повторит одинаковую работу ConfigurationService под разными именами. | Сохранить универсальные /kinds и /units. |
| A-10. Перенести вычисление ModeCurrent в WebUI | **Отклонить** | Уберёт RPC, но разные клиенты и бакенды смогут вычислить разные режимы для одного времени. | GetModeCurrent остаётся серверным. |
| A-11. Объявлять только готовые operations и features | **Принять для поэтапного выпуска** | Не меняет схемы и не сокращает целевую работу, но позволяет выпускать независимые части без ложных обещаний. | capabilities и UnitKind.capabilities обновляются только после сквозных проверок; это не критерий полного перехода. |
| A-12. Изменить состав Settings до ответа владельца | **Отложить** | Может упростить CAS только после подтверждения смысла mail.* и alarms.domain. До этого удаление полей будет необоснованным. | Q-01 предшествует решению; getSettings/patchSettings пока open. |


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
| `getMe` | existing | — |
| `getExportGrant` | existing | — |
| `getReference` | existing | — |
| `listOperations` | state | — |
| `createOperation` | state | N-01, N-02, N-03, N-04, N-05, N-06, N-07, N-08, N-09, N-10, N-12, N-13, N-14 |
| `getOperation` | state | — |
| `pauseOperation` | state | — |
| `resumeOperation` | state | — |
| `cancelOperation` | state | — |
| `retryFailedOperation` | state | N-01, N-02, N-03, N-04, N-05, N-06, N-07, N-08, N-09, N-10, N-12, N-13, N-14 |
| `revertOperation` | state | N-01, N-02, N-03, N-04, N-05, N-06, N-07, N-08, N-09, N-10, N-12, N-13, N-14 |
| `redoOperation` | state | N-01, N-02, N-03, N-04, N-05, N-06, N-07, N-08, N-09, N-10, N-12, N-13, N-14 |
| `getDiscovery` | state | — |
| `startDiscovery` | state | — |
| `stopDiscovery` | native | N-14 |
| `listRules` | native | N-04 |
| `createRule` | native | N-04, N-05 |
| `getRule` | native | N-04 |
| `putRule` | native | N-04, N-05 |
| `listRuleFires` | native | N-04 |
| `updateRules` | native | N-04 |
| `reorderRules` | native | N-04 |
| `testRule` | native | N-04 |
| `runRule` | native | N-04 |
| `listRuleVersions` | state | — |
| `retryRuleFire` | native | N-04 |
| `listSchedules` | native | N-05 |
| `createSchedule` | native | N-05 |
| `getSchedule` | native | N-05 |
| `putSchedule` | native | N-05 |
| `deleteSchedule` | native | N-05 |
| `listDayGroups` | native | N-05 |
| `createDayGroup` | native | N-05 |
| `getDayGroup` | native | N-05 |
| `putDayGroup` | native | N-05 |
| `deleteDayGroup` | native | N-05 |
| `getModes` | native | N-05 |
| `putModes` | native | N-05 |
| `getModeCurrent` | native | N-05 |
| `setModeCurrent` | native | N-05 |
| `listMaintenanceWindows` | native | N-05 |
| `createMaintenanceWindow` | native | N-05 |
| `getMaintenanceWindow` | native | N-05 |
| `putMaintenanceWindow` | native | N-05 |
| `deleteMaintenanceWindow` | native | N-05 |
| `getAccess` | native | N-06 |
| `getSettings` | open | — |
| `patchSettings` | open | — |
| `listLicenses` | existing | — |
| `listJournal` | state | — |
| `assistTurn` | open | — |
| `stream` | state | — |
| `testReset` | test | — |
| `testClock` | test | — |
| `testEvent` | test | — |
| `deleteObjects` | native | N-01, N-03, N-04, N-05 |
| `applyAccess` | native | N-06, N-07 |
| `syncCatalog` | state | — |
| `listStreamAccounts` | native | N-07 |
| `createStreamAccount` | native | N-07 |
| `patchStreamAccount` | native | N-07 |
| `deleteStreamAccount` | native | N-07 |
| `resetStreamAccountPassword` | native | N-07 |
| `listArchiveWatches` | native | N-09 |
| `createArchiveWatch` | native | N-09 |
| `patchArchiveWatch` | native | N-09 |
| `deleteArchiveWatch` | native | N-09 |
| `listArchiveScans` | native | N-10 |
| `createArchiveScan` | native | N-10 |
| `deleteArchiveScan` | native | N-10 |
| `listRulePrompts` | native | N-04 |
| `answerRulePrompt` | native | N-04 |
| `getTreeChildren` | existing | — |
| `getTreePaths` | existing | — |
| `listAccessUsers` | existing | — |
| `listAccessGroups` | native | N-06 |
| `listAccessHistory` | state | — |
| `listAccessCellHistory` | state | — |
| `listRoleObjects` | existing | — |
| `putStreamWatch` | state | — |
| `getScenarios` | native | N-04 |
| `putScenarios` | native | N-04 |
| `getScenariosStatus` | native | N-04 |
| `listRelays` | native | N-11 |
| `getRelay` | native | N-11 |
| `testStreamElsewhere` | test | — |
| `deleteHold` | existing | N-13 |
| `verifyHold` | existing | N-13 |
| `listKinds` | existing | — |
| `getKind` | existing | — |
| `runKindAction` | native | N-02 |
| `listUnits` | existing | — |
| `createUnits` | native | N-01, N-02, N-03 |
| `getUnit` | existing | — |
| `patchUnit` | native | N-01, N-02, N-03, N-08 |
| `deleteUnit` | native | N-01, N-02, N-03 |
| `moveUnit` | native | N-01, N-02 |
| `runUnitAction` | existing | — |
| `startUnitLive` | state | — |
| `moveUnitLive` | state | — |
| `startUnitTalk` | state | — |
| `getUnitTimeline` | state | — |
| `getUnitPlayback` | state | — |
| `listUnitHolds` | existing | N-13 |
| `createUnitHold` | native | N-13 |
| `listUnitBookmarks` | existing | — |
| `createUnitBookmark` | existing | — |
| `fetchUnitArchive` | native | N-12 |
| `putUnitPtz` | existing | — |
| `deleteUnitPtz` | existing | — |
| `putUnitPreset` | existing | — |
| `deleteUnitPreset` | existing | — |
| `putUnitRecordingTarget` | native | N-01 |
| `getUnitRecordingDays` | existing | — |
| `listUnitPosRaw` | existing | — |
| `checkExport` | existing | — |
| `listExports` | existing | — |
| `createExport` | state | — |
| `getExport` | existing | — |
| `deleteExport` | existing | — |
| `cancelExport` | existing | — |
| `retryExport` | state | — |
| `getExportFileLink` | state | — |
| `getCreatable` | existing | — |
| `getUnitSchema` | existing | — |
| `validateUnits` | existing | — |
| `testPutKind` | test | — |


## 10. Необходимые изменения NativeBL


### 10.1. N-01. CAS и атомарная запись составного Unit


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto; новый UnitAggregate.proto`.
- **Почему необходимо:** Независимые CAS в ConfigurationService, GroupManager, DomainManager и ArchiveService не исключают частичную запись: конфликт следующего сервиса наступит после записи предыдущего. Fanout ChangeConfig также требует общей координации версий между узлами.
- **Операции:** createUnits, patchUnit, deleteUnit, moveUnit, putUnitRecordingTarget, deleteObjects и универсальные шаги createOperation.
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`.
- **Изменение реализации:** ChangeConfig с expected_config_etags достаточен только для записи одного владельца. ChangeUnitAggregate направляет владельцу всей внешней записи все изменения и ожидаемые версии. Владелец проверяет их в одной транзакции и атомарно фиксирует все части. Координатор распространяет ожидания на узлы и не допускает Commit подмножества. Если пакет затрагивает только ConfigurationService, используется расширенный ChangeConfig без нового RPC.

```proto
message UnitVersion {
  string uid = 1;
  string config_etag = 2;
}
message ChangeConfigRequest {
  repeated Unit added = 1;
  bool force_add_units = 5;
  repeated Unit changed = 2;
  repeated Unit removed = 3;
  repeated ResetUnit reset_units = 4;
  repeated UnitVersion expected_config_etags = 6;
}
message UnitAggregateChangeRequest {
  ChangeConfigRequest config = 1;
  repeated GroupMembershipChange memberships = 2;
  repeated NodeMove node_moves = 3;
  repeated VolumeResize volume_resizes = 4;
  repeated GroupVersion expected_group_versions = 5;
  string expected_domain_etag = 6;
  repeated VolumeVersion expected_volume_versions = 7;
}
message UnitAggregateChangeResponse {
  ChangeConfigResponse config = 1;
  string aggregate_etag = 2;
}
// В ConfigurationService:
rpc ChangeUnitAggregate(UnitAggregateChangeRequest)
    returns (UnitAggregateChangeResponse);
```


### 10.2. N-02. Доменный жизненный цикл и проверка узлов


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto`.
- **Почему необходимо:** Существующие RPC не закрывают изменение и удаление домена, проверку кандидатов и CAS fingerprint. Бакенд не владеет доменом.
- **Операции:** runKindAction для probe серверов; createUnits, patchUnit, deleteUnit и moveUnit для доменов и серверов.
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:9`.
- **Изменение реализации:** ConfigureDomain меняет представление с CAS. DeleteDomain атомарно переносит содержимое move_to и удаляет домен. ProbeNodes только проверяет кандидатов и возвращает fingerprint. AddNode/DropNode проверяют ожидания до изменения.

```proto
message ConfigureDomainRequest {
  Domain domain = 1;
  string expected_domain_etag = 2;
}
message ConfigureDomainResponse {
  Domain domain = 1;
  string domain_etag = 2;
}
message DeleteDomainRequest {
  string name = 1;
  string move_to = 2;
  string expected_domain_etag = 3;
}
message DeleteDomainResponse {}
message ProbeNodesRequest { repeated string addresses = 1; }
message ProbeNodesResponse { repeated ProbeNodeResult items = 1; }
message ProbeNodeResult {
  string address = 1;
  string outcome = 2;
  string fingerprint = 3;
  string error = 4;
}
// В DomainManager:
rpc ConfigureDomain(ConfigureDomainRequest) returns (ConfigureDomainResponse);
rpc DeleteDomain(DeleteDomainRequest) returns (DeleteDomainResponse);
rpc ProbeNodes(ProbeNodesRequest) returns (ProbeNodesResponse);
// EnumerateNodesResponse дополняется: string domain_etag = 4;
// AddNodeRequest дополняется:
// string expected_fingerprint = 3;
// string expected_domain_etag = 4;
// DropNodeRequest дополняется:
// string expected_fingerprint = 2;
// string expected_domain_etag = 3;
```


### 10.3. N-03. Версии и CAS групп


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto`.
- **Почему необходимо:** Папка и членство меняются отдельными RPC без ожидаемой версии. Бакенд не может исключить гонку.
- **Операции:** createUnits, patchUnit, deleteUnit и deleteObjects при изменении folders/membership.
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:17`.
- **Изменение реализации:** Читать версии групп из config repository и проверять их в той же транзакции. При удалении поддерева проверять все удаляемые группы. Частичные failed сохранить только для отдельных членов, а не для конфликта версий.

```proto
message Group {
  // существующие поля 1…6
  string config_etag = 7;
}
message GroupVersion {
  string group_id = 1;
  string config_etag = 2;
}
message ChangeGroupsRequest {
  repeated string removed_groups = 1;
  repeated Group changed_groups_info = 2;
  repeated Group added_groups = 3;
  repeated GroupVersion expected_versions = 4;
}
message SetObjectsMembershipRequest {
  repeated Membership added_objects = 1;
  repeated Membership removed_objects = 2;
  repeated GroupVersion expected_versions = 3;
}
```


### 10.4. N-04. Макросы, состояние правил и типизированные запуски


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto; LogicService.proto`.
- **Почему необходимо:** ChangeMacros не имеет CAS. MacroConfig не хранит все внешние поля, а MacroEvent не содержит events/checks/steps и RuleStatus. LaunchMacro не выражает test/retry/prompt/status.
- **Операции:** listRules, getRule, listRuleFires, runRule, createRule, putRule, updateRules, reorderRules, testRule, retryRuleFire, listRulePrompts, answerRulePrompt, getScenarios, putScenarios, getScenariosStatus и удаление правил.
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:1209`.
- **Изменение реализации:** CAS проверяется до изменения MacroConfig. GetMacroStates вычисляет watching/refused/unfit/unchecked/off и причины по фактическому исполнителю. MacroRun хранит полную типизированную трассу и восстанавливается после перезапуска. TestMacro не вызывает реальные действия. RetryMacro повторяет только failed. Prompt принимает первый ответ и продолжает запуск.

```proto
// MacroConfig:
string config_etag = 7;
bool log_only = 8;
google.protobuf.Timestamp log_only_since = 9;
MacroMute mute = 10;
int32 order = 11;
message MacroMute {
  google.protobuf.Timestamp since = 1;
  google.protobuf.Timestamp until = 2;
  string by = 3;
  string reason = 4;
}
message MacroAskRule {
  string text = 1;
  google.protobuf.StringValue role_id = 2;
  int32 timeout_ms = 3;
  int32 default_branch = 4;
  map<int32, MacroRule> yes_rules = 5;
  map<int32, MacroRule> no_rules = 6;
}
message MacroEscalateLevel {
  google.protobuf.StringValue role_id = 1;
  string via = 2; // client | tg | email
  int32 wait_min = 3;
}
message MacroEscalateRule {
  repeated MacroEscalateLevel levels = 1;
  string stop = 2; // ack | reset
}
// MacroRule.oneof type дополняется ask и escalate.
message MacroVersion { string macro_id = 1; string config_etag = 2; }
// ChangeMacrosRequest:
repeated MacroVersion expected_versions = 4;

message MacroState {
  string macro_id = 1;
  string state = 2; // watching | refused | unfit | unchecked | off
  string reason = 3;
  google.protobuf.StringValue mode_id = 4;
  google.protobuf.StringValue window_id = 5;
}
message GetMacroStatesRequest { repeated string macro_ids = 1; }
message GetMacroStatesResponse { repeated MacroState items = 1; }
message MacroMessage {
  string code = 1;
  google.protobuf.Struct params = 2;
}
message MacroRunEvent {
  string source = 1;
  string event = 2;
  google.protobuf.Struct match = 3;
  google.protobuf.StringValue device_id = 4;
  google.protobuf.Timestamp at = 5;
}
message MacroRunCheck {
  string code = 1;
  google.protobuf.Struct params = 2;
  bool ok = 3;
  MacroMessage reason = 4; // отсутствие сообщения = null
}
message MacroRunStep {
  string path = 1;
  google.protobuf.StringValue device_id = 2;
  MacroAction action = 3; // отсутствие сообщения = null
  MacroMessage label = 4;
  bool control = 5;
  bool skip = 6;
  string state = 7; // ok | fail | skip | would | waiting
  MacroMessage reason = 8;
  MacroMessage note = 9;
  uint32 depth = 10;
}
message MacroRun {
  string id = 1;
  google.protobuf.StringValue rule_id = 2;
  google.protobuf.Timestamp at = 3;
  string by = 4; // event | sched | manual | test
  bool log_only = 5;
  repeated string source_device_ids = 6;
  repeated MacroRunEvent events = 7;
  repeated MacroRunCheck checks = 8;
  repeated MacroRunStep steps = 9;
  string result = 10; // ok | part | fail | skip | watch | waiting
  string client_id = 11;
}
message TestMacroRequest {
  MacroConfig draft = 1;
  string macro_id = 2;
  repeated MacroCondition events = 3;
  google.protobuf.Timestamp at = 4;
  map<string, int32> branches = 5;
  bool log = 6;
}
message RetryMacroRequest {
  string macro_id = 1;
  string fire_id = 2;
  string idempotency_key = 3;
}
message ListMacroRunsRequest {
  string macro_id = 1;
  int32 page_size = 2;
  string page_token = 3;
}
message ListMacroRunsResponse {
  repeated MacroRun items = 1;
  string next_page_token = 2;
}
message GetMacroRunRequest { string fire_id = 1; }
message MacroPrompt {
  string id = 1;
  string macro_id = 2;
  string fire_id = 3;
  string step = 4;
  string kind = 5;
  google.protobuf.StringValue role_id = 6;
  string text = 7;
  int32 level = 8;
  google.protobuf.Timestamp opened_at = 9;
  google.protobuf.Timestamp until = 10;
  bool can_answer = 11;
}
message ListMacroPromptsRequest {}
message ListMacroPromptsResponse { repeated MacroPrompt items = 1; }
message AnswerMacroPromptRequest {
  string prompt_id = 1;
  string answer = 2;
  int32 level = 3;
}
message GetScenarioStatusRequest { string domain = 1; }
message ScenarioStatus {
  string name = 1;
  string phase = 2;
  string reason = 3;
  google.protobuf.Timestamp since = 4;
  uint32 asked = 5;
  uint32 performed = 6;
  uint32 refused = 7;
  uint32 expired = 8;
  uint32 unknown = 9;
  bool holding = 10;
  uint32 decided_without = 11;
}
message ScenarioStatusResponse { repeated ScenarioStatus items = 1; }
// В LogicService:
rpc TestMacro(TestMacroRequest) returns (MacroRun);
rpc RetryMacro(RetryMacroRequest) returns (MacroRun);
rpc ListMacroRuns(ListMacroRunsRequest) returns (ListMacroRunsResponse);
rpc GetMacroRun(GetMacroRunRequest) returns (MacroRun);
rpc GetMacroStates(GetMacroStatesRequest) returns (GetMacroStatesResponse);
rpc ListMacroPrompts(ListMacroPromptsRequest) returns (ListMacroPromptsResponse);
rpc AnswerMacroPrompt(AnswerMacroPromptRequest) returns (google.protobuf.Empty);
rpc GetScenarioStatus(GetScenarioStatusRequest) returns (ScenarioStatusResponse);
```


### 10.5. N-05. Полная библиотека автоматизации


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto; новый logic/AutomationLibrary.proto`.
- **Почему необходимо:** TimeZone хранит только id/name/intervals. OpenAPI требует типизированные week/cycle/dates/astro/overrides/valid/owner, правила DayGroup, режимы и nullable-поля. GenericSettings создал бы второго владельца.
- **Операции:** listSchedules, createSchedule, getSchedule, putSchedule, deleteSchedule, все day-groups, modes и maintenance-windows.
- **Доказательство:** `/home/roman/Work/consolem/api/openapi.json:11969`.
- **Изменение реализации:** Владелец хранит все варианты Schedule без преобразования их в плоские интервалы. Он вычисляет режим в timezone системы, сохраняет deprecated-поля для совместимости и различает null, пустой список и отсутствие через presence/oneof. Каскады и проверка пересечений выполняются до Commit.

```proto
enum ScheduleKind {
  SCHEDULE_KIND_UNSPECIFIED = 0;
  SCHEDULE_ALWAYS = 1;
  SCHEDULE_NEVER = 2;
  SCHEDULE_WEEK = 3;
  SCHEDULE_CYCLE = 4;
  SCHEDULE_DATES = 5;
  SCHEDULE_ASTRO = 6;
}
message TimeInterval { string from = 1; string to = 2; }
message DayIntervals { repeated TimeInterval items = 1; }
message ScheduleValid { string from = 1; string to = 2; }
message ScheduleCycle {
  uint32 length = 1;
  string start = 2;
  repeated DayIntervals days = 3;
}
message ScheduleDate {
  string date = 1;
  repeated TimeInterval intervals = 2;
}
message AstroSchedule {
  string window = 1; // day | night
  int32 offset_start_min = 2;
  int32 offset_end_min = 3;
  double lat = 4;
  double lon = 5;
  double utc_offset_hours = 6;
}
message ScheduleOwner {
  string kind = 1; // maintenanceWindow | rule
  string id = 2;
}
message DayGroupOverride {
  string day_group_id = 1;
  string mode = 2; // none | full | same | custom
  uint32 dow = 3;
  repeated TimeInterval intervals = 4;
}
// TimeZone сохраняет существующие id/name/intervals и получает:
string config_etag = 4;
ScheduleKind kind = 5;
repeated DayIntervals week = 6;
repeated DayGroupOverride overrides = 7;
ScheduleValid valid = 8;
ScheduleCycle cycle = 9;
repeated ScheduleDate dates = 10;
AstroSchedule astro = 11;
ScheduleOwner owner = 12; // отсутствие сообщения = null
bool builtin = 13;
message TimeZoneVersion { string id = 1; string config_etag = 2; }
// ChangeTimeZonesRequest:
repeated TimeZoneVersion expected_versions = 7;

message DayGroupRule {
  string type = 1; // range | ord
  string from = 2;
  string to = 3;
  bool yearly = 4;
  oneof nth {
    uint32 nth_number = 5;
    bool nth_last = 6;
  }
  uint32 dow = 7;
  uint32 month = 8;
}
message DayGroup {
  string id = 1;
  string name = 2;
  repeated DayGroupRule rules = 3;
  string version = 4;
}
message ListDayGroupsRequest {}
message ListDayGroupsResponse { repeated DayGroup items = 1; }
message ChangeDayGroupsRequest {
  repeated DayGroup added = 1;
  repeated DayGroup modified = 2;
  repeated string removed = 3;
  string expected_version = 4;
}
message ChangeDayGroupsResponse { DayGroup day_group = 1; }
message ModeOff {
  bool all = 1;
  repeated string rule_ids = 2;
}
message ObjectMode {
  string id = 1;
  string name = 2;
  google.protobuf.StringValue schedule_id = 3;
  string system = 4; // deprecated string, не bool
  google.protobuf.StringValue color = 5;
  ModeOff off = 6;
  bool builtin = 7;
}
message Modes {
  repeated ObjectMode items = 1;
  google.protobuf.StringValue otherwise = 2; // deprecated nullable
  string version = 3;
}
message GetModesRequest {}
message ChangeModesRequest {
  Modes modes = 1;
  string expected_version = 2;
}
message ManualMode {
  google.protobuf.StringValue mode_id = 1;
  google.protobuf.Timestamp until = 2; // presence отличает null
}
message ModeCurrent {
  google.protobuf.StringValue mode_id = 1;
  ManualMode manual = 2; // deprecated nullable
  string source = 3; // schedule | manual
  google.protobuf.Timestamp until = 4;
  string by = 5;
}
message GetModeCurrentRequest {}
message SetModeCurrentRequest { ManualMode manual = 1; }
message RuleIds { repeated string items = 1; }
message MaintenanceWindow {
  string id = 1;
  string name = 2;
  string schedule_id = 3;
  oneof rule_scope {
    bool all_rules = 4; // true соответствует OpenAPI null
    RuleIds selected_rules = 5;
  }
  bool enabled = 6;
  string version = 7;
}
message ListMaintenanceWindowsRequest {}
message ListMaintenanceWindowsResponse { repeated MaintenanceWindow items = 1; }
message ChangeMaintenanceWindowsRequest {
  MaintenanceWindow window = 1;
  TimeZone owner_schedule = 2;
  string expected_version = 3;
  bool delete_unused_owner_schedule = 4;
}
message ChangeMaintenanceWindowsResponse {
  MaintenanceWindow window = 1;
  TimeZone owner_schedule = 2;
}
service AutomationLibraryService {
  rpc ListDayGroups(ListDayGroupsRequest) returns (ListDayGroupsResponse);
  rpc ChangeDayGroups(ChangeDayGroupsRequest) returns (ChangeDayGroupsResponse);
  rpc GetModes(GetModesRequest) returns (Modes);
  rpc ChangeModes(ChangeModesRequest) returns (Modes);
  rpc GetModeCurrent(GetModeCurrentRequest) returns (ModeCurrent);
  rpc SetModeCurrent(SetModeCurrentRequest) returns (ModeCurrent);
  rpc ListMaintenanceWindows(ListMaintenanceWindowsRequest) returns (ListMaintenanceWindowsResponse);
  rpc ChangeMaintenanceWindows(ChangeMaintenanceWindowsRequest) returns (ChangeMaintenanceWindowsResponse);
}
```


### 10.6. N-06. Атомарное применение прав и группы пользователей


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto`.
- **Почему необходимо:** Раздельные ChangeConfig и Set*Permissions не образуют единую транзакцию Access. Apply должен поддерживать dryRun и retryClusters, а UserGroup.source и rolesUntil имеют nullable/structured смысл.
- **Операции:** getAccess, listAccessGroups, applyAccess и каскады streamGrants.
- **Доказательство:** `/home/roman/Work/consolem/api/openapi.json:10759`.
- **Изменение реализации:** ApplyConfig проверяет весь diff и права. dry_run возвращает applied=false и access=null без записи. Обычный apply атомарно меняет локальный снимок. retry_clusters повторяет только распространение на названные кластеры при пустом diff и не меняет локальный снимок повторно.

```proto
message ApplyConfigRequest {
  ChangeConfigRequest config = 1;
  map<string, GlobalPermissions> global = 2;
  repeated RoleBasedGroupsPermissions groups = 3;
  map<string, ObjectsPermissions> objects = 4;
  map<string, MacrosAccess> macros = 5;
  repeated StreamGrant stream_grants = 6;
  repeated UserGroup user_groups = 7;
  string expected_security_etag = 8;
  bool dry_run = 9;
  repeated string retry_clusters = 10;
}
message ApplyConfigResponse {
  string security_etag = 1;
  repeated ClusterApplyError not_applied = 2;
  bool applied = 3;
  AccessSnapshot access = 4; // отсутствие при dryRun = null
  uint32 clusters = 5;
}
message UserGroupSource {
  string catalog_id = 1;
  string dn = 2;
  string kind = 3; // group | ou
  string status = 4; // ok | err | run | never
  google.protobuf.Timestamp at = 5; // presence отличает null
  string message = 6;
}
message UserGroup {
  string id = 1;
  string name = 2;
  string comment = 3;
  repeated string member_ids = 4;
  repeated string role_ids = 5;
  google.protobuf.StringValue roles_until = 6; // date или null
  UserGroupSource source = 7; // отсутствие = null
}
message ListUserGroupsRequest {
  int32 page_size = 1;
  string page_token = 2;
}
message ListUserGroupsResponse {
  repeated UserGroup items = 1;
  string next_page_token = 2;
}
message StreamGrant {
  string account = 1;
  bool all = 2;
  repeated string folder_ids = 3;
  repeated string device_ids = 4;
}
message ClusterApplyError {
  string cluster = 1;
  string server_id = 2;
  string role_id = 3;
  string code = 4;
}
// В SecurityService:
rpc ApplyConfig(ApplyConfigRequest) returns (ApplyConfigResponse);
rpc ListUserGroups(ListUserGroupsRequest) returns (ListUserGroupsResponse);
```


### 10.7. N-07. Учётки потоков


- **Файлы:** `Новый BL/bl.grpc.proto/protos/axxonsoft/bl/security/StreamAccountService.proto`.
- **Почему необходимо:** Опубликованного владельца StreamAccount нет. Бакенд не должен создавать отдельную систему учёток.
- **Операции:** listStreamAccounts, createStreamAccount, patchStreamAccount, deleteStreamAccount, resetStreamAccountPassword.
- **Доказательство:** `/home/roman/Work/consolem/api/openapi.json:13342`.
- **Изменение реализации:** Учётка владеет паролем и грантами. Create/Reset генерируют криптографически стойкий секрет и возвращают его один раз с no-store. Delete удаляет связанные гранты в той же транзакции.

```proto
service StreamAccountService {
  rpc ListAccounts(ListAccountsRequest) returns (ListAccountsResponse);
  rpc CreateAccount(CreateAccountRequest) returns (StreamAccountSecret);
  rpc UpdateAccount(UpdateAccountRequest) returns (StreamAccount);
  rpc DeleteAccount(DeleteAccountRequest) returns (google.protobuf.Empty);
  rpc ResetPassword(ResetPasswordRequest) returns (StreamAccountSecret);
}
message StreamAccount {
  string name = 1;
  bool disabled = 2;
  google.protobuf.Timestamp at = 3;
  string by = 4;
  string version = 5;
}
message ListAccountsRequest {}
message ListAccountsResponse { repeated StreamAccount items = 1; }
message CreateAccountRequest { string name = 1; bool disabled = 2; }
message DeleteAccountRequest { string name = 1; string expected_version = 2; }
message UpdateAccountRequest {
  string name = 1;
  bool disabled = 2;
  string expected_version = 3;
}
message ResetPasswordRequest { string name = 1; }
message StreamAccountSecret { string name = 1; string password = 2; }
```


### 10.8. N-08. Условное изменение размера тома


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto`.
- **Почему необходимо:** Resize не принимает ожидаемый размер. Поле должно иметь presence, иначе отсутствие неотличимо от ожидаемого нулевого размера.
- **Операции:** patchUnit и шаги операций, меняющие размер ArchiveVolume.
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:308`.
- **Изменение реализации:** Перед Resize сравнить текущий размер с expected_old_size и вернуть FAILED_PRECONDITION без вызова стирания. Отсутствие optional-поля сохраняет прежнее поведение. Составной Unit использует агрегатный RPC из N-01.

```proto
message ResizeRequest {
  string access_point = 1;
  string volume_id = 2;
  uint64 new_size = 3;
  optional uint64 expected_old_size = 4;
}
```


### 10.9. N-09. Постоянный обход архива


- **Файлы:** `Новый BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/ArchiveWatchService.proto`.
- **Почему необходимо:** ExecuteQueryTyped конечен и не хранит задачу обхода. Watch.params является строкой, а внешний перечень требует страниц.
- **Операции:** listArchiveWatches, createArchiveWatch, patchArchiveWatch, deleteArchiveWatch.
- **Доказательство:** `/home/roman/Work/consolem/api/openapi.json:13409`.
- **Изменение реализации:** Сервис хранит задачи, строковые params и курсоры, продолжает обход после перезапуска и возвращает непрозрачные страницы. through/overrunSec — наблюдение и не меняют version.

```proto
service ArchiveWatchService {
  rpc ListWatches(ListWatchesRequest) returns (ListWatchesResponse);
  rpc CreateWatch(CreateWatchRequest) returns (ArchiveWatch);
  rpc UpdateWatch(UpdateWatchRequest) returns (ArchiveWatch);
  rpc DeleteWatch(DeleteWatchRequest) returns (google.protobuf.Empty);
}
message ArchiveWatch {
  string id = 1;
  string device_id = 2;
  string detector_kind = 3;
  string start = 4;
  string keep = 5;
  bool enabled = 6;
  string params = 7;
  DetectorZone mask = 8; // отсутствие = null
  google.protobuf.StringValue archive_id = 9;
  uint32 pre_sec = 10;
  uint32 post_sec = 11;
  uint32 join_sec = 12;
  google.protobuf.Timestamp through = 13; // presence отличает null
  uint64 overrun_sec = 14;
  string version = 15;
  repeated string alarms = 16;
  repeated string labels = 17;
}
message DetectorZone {
  string shape = 1;
  repeated primitive.Point points = 2;
}
message ListWatchesRequest {
  string domain = 1;
  int32 page_size = 2;
  string page_token = 3;
}
message ListWatchesResponse {
  repeated ArchiveWatch items = 1;
  string next_page_token = 2;
}
message CreateWatchRequest { ArchiveWatch watch = 1; }
message UpdateWatchRequest {
  string id = 1;
  ArchiveWatch watch = 2;
  string expected_version = 3;
}
message DeleteWatchRequest {
  string id = 1;
  string expected_version = 2;
}
```


### 10.10. N-10. Задание и типизированный результат сканирования


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/Query.proto; VMDA.proto`.
- **Почему необходимо:** QueryDescription не покрывает все критерии. ExecuteQueryResponse содержит только intervals/progress/origin и не может заполнить end/covered/asked/events/partial/why.
- **Операции:** createArchiveScan, listArchiveScans, deleteArchiveScan и связанный ArchiveScanResult.
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/VMDA.proto:48`.
- **Изменение реализации:** Владелец сохраняет job_id, применяет критерии к каждому интервалу и в последнем кадре возвращает фактический QueryJobResult. ListQueryJobs читает устойчивые задачи и результаты. Cleanup с job_id отменяет конкретный скан. Неподдерживаемый detectorKind отклоняется до запуска.

```proto
// QueryDescription дополняется без изменения существующего oneof query:
string detector_kind = 25;
string detector_params = 26;
repeated string alarm_kinds = 27;
repeated string labels = 28;
// ExecuteQueryTypedRequest:
string job_id = 7;
// ExecuteQueryResponse дополняется последним кадром:
QueryJobResult result = 4;
message QueryJobResult {
  string end = 1; // done | failed
  double covered = 2;
  double asked = 3;
  uint64 events = 4;
  repeated string partial = 5;
  string why = 6;
}
message QueryJob {
  string id = 1;
  string device_id = 2;
  string archive_id = 3;
  string detector_kind = 4;
  string from = 5;
  string to = 6;
  string params = 7;
  DetectorZone mask = 8;
  repeated string alarms = 9;
  repeated string labels = 10;
  string state = 11; // running | done | failed
  QueryJobResult result = 12; // отсутствие во время выполнения = null
  string version = 13;
}
message ListQueryJobsRequest {
  string domain = 1;
  int32 page_size = 2;
  string page_token = 3;
}
message ListQueryJobsResponse {
  repeated QueryJob items = 1;
  string next_page_token = 2;
}
// CleanupRequest дополняется:
string job_id = 3;
// В VMDAService:
rpc ListQueryJobs(ListQueryJobsRequest) returns (ListQueryJobsResponse);
```


### 10.11. N-11. Топология ретрансляторов


- **Файлы:** `Новый BL/bl.grpc.proto/protos/axxonsoft/bl/domain/TopologyService.proto`.
- **Почему необходимо:** Полный инвентарь proto не содержит RPC списка ретрансляторов и их членов. Бакенд не может вывести её из названий узлов.
- **Операции:** listRelays, getRelay.
- **Доказательство:** `/home/roman/Work/consolem/api/openapi.json:14877`.
- **Изменение реализации:** Сервис возвращает фактическую топологию маршрутизации и состав членов. Неизвестное имя — NOT_FOUND.

```proto
service TopologyService {
  rpc ListRelays(ListRelaysRequest) returns (ListRelaysResponse);
  rpc GetRelay(GetRelayRequest) returns (Relay);
}
message ListRelaysRequest { string domain = 1; }
message ListRelaysResponse { repeated Relay items = 1; }
message GetRelayRequest { string domain = 1; string name = 2; }
message Relay { string name = 1; repeated RelayMember members = 2; }
message RelayMember { string name = 1; }
```


### 10.12. N-12. Забор записей из edge в архив


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto`.
- **Почему необходимо:** CreateReaderEndpoint только открывает чтение. Он не назначает целевой архив и не подтверждает копирование интервала.
- **Операции:** fetchUnitArchive.
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:90`.
- **Изменение реализации:** Владелец архива проверяет квоту и права, принимает непересекающиеся интервалы и сохраняет задачу копирования. Фактический итог читается из журнала и последующего GetHistory2; accepted не означает завершение.

```proto
// В ArchiveService:
rpc Fetch(FetchRequest) returns (FetchResponse);
message FetchRequest {
  string source_archive_id = 1;
  string target_archive_id = 2;
  primitive.TimeRange range = 3;
  bool edge_only = 4;
}
message FetchResponse {
  repeated primitive.TimeRange accepted = 1;
  repeated FetchRefusal refused = 2;
}
message FetchRefusal {
  primitive.TimeRange range = 1;
  string reason = 2;
}
```


### 10.13. N-13. Исправление защиты Bookmark


- **Файлы:** `BL/NativeBL/BookmarkService.cpp; существующий bookmarks/Bookmark.proto не меняется`.
- **Почему необходимо:** Proto уже содержит protection и ArchiveBinding, но реализация принудительно назначает NOT_PROTECTED. Новый сервис не нужен.
- **Операции:** createUnitHold; listUnitHolds, deleteHold и verifyHold используют исправленную реализацию через существующие RPC.
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/BookmarkService.cpp:2187`.
- **Изменение реализации:** Не затирать protection при Create/Update. Включить существующий scheduler защиты, сохранить состояние bindings и не менять поведение обычных отметок.

```proto
// Существующий контракт сохраняется:
// Bookmark.protection принимает PROTECTED;
// Bookmark.bindings содержит ArchiveBinding;
// ArchiveBinding.status содержит EProtectionStatus.
// Изменяется реализация CreateBookmark/UpdateBookmark и запуск scheduler,
// а не схема RPC.
```


### 10.14. N-14. Остановка поиска устройств


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/discovery/Discovery.proto; BL/NativeBL/DiscoveryService.cpp`.
- **Почему необходимо:** DiscoverNode запускает поиск, а отмена GetNodeDiscoveryProgress только завершает цикл чтения. Без RPC владельца stopDiscovery дал бы ложное подтверждение.
- **Операции:** stopDiscovery.
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DiscoveryService.cpp:296`.
- **Изменение реализации:** Владелец DiscoverNode отменяет сам поиск, дожидается прекращения новых находок и возвращает INTERRUPTED. Отмена stream прогресса не вызывает StopNodeDiscovery автоматически, потому что другие клиенты могут наблюдать тот же поиск.

```proto
message StopNodeDiscoveryRequest { string node = 1; }
message StopNodeDiscoveryResponse {
  EProgressState state = 1; // требуется PROGRESS_STATE_INTERRUPTED
}
// В DiscoveryService:
rpc StopNodeDiscovery(StopNodeDiscoveryRequest)
    returns (StopNodeDiscoveryResponse);
```


## 11. Влияние на W2C

W2C использует pinned-копию контракта 0.2.0 с 126 операциями: 121 продуктовой и пять test-support (`/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:24`). Нормы объявляют 116 translated, семь `NO_ROUTE` и три stand-only (`/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.2-backend.norms.md:182`).

Новый контракт добавляет к pinned-копии одну операцию `listUnitPosRaw` и не удаляет операций. Поэтому W2C нужно обновить копию, SHA-256, таблицу судьбы операций и полевые сопоставления. До полного нового контракта W2C должен реализовать шесть продуктовых операций: новую `listUnitPosRaw` и пять текущих `NO_ROUTE` — `pauseOperation`, `resumeOperation`, `getSettings`, `patchSettings`, `syncCatalog`. На стенд также добавляются `testEvent` и `testPutKind`, которые сейчас возвращают `NO_ROUTE`.

Контракт помечает pause/resume устаревшими, но сохраняет их. Пока цель требует все 122 операции, W2C должен либо реализовать их, либо владелец должен явно изменить критерий цели. Этот анализ не снимает операции самостоятельно.

OpenAPI и WebUI при таком обновлении не меняются. W2C сохраняет своих владельцев данных, но повторяет внешние гарантии: CAS, идемпотентность, долговечные операции, события и отсутствие секретов. Доработки NativeBL не переносятся в W2C механически.

## 12. Порядок достижения и миграция

| Этап | Содержание | Зависимости и критерий перехода |
|---|---|---|
| 0. Каркас и машинные карты | HTTP, cookie/JWT, gRPC TLS, Problem, SSE, отмена; реестр UnitKind/Profile; capabilities по факту. | Все 127 маршрутов проходят транспортные проверки. Секреты отсутствуют в логах. |
| 1. Чтение универсальной модели | listKinds/getKind, listUnits/getUnit, getCreatable, getUnitSchema, validateUnits, дерево, права, справочники и лицензии. | Новый вид появляется без кода WebUI. Round-trip схем и корректные 404 проходят на реальных драйверах. |
| 2. Безопасная запись Unit | N-01, N-02, N-03, N-08; createUnits, patchUnit, deleteUnit, moveUnit, recordingTarget; журнал операций и повторов. | Агрегатная транзакция проходит отказ между сервисами и узлами. CAS-гонки, A→B→A, повторы, перезапуск и каскады проходят. |
| 3. Медиа, архив, выгрузка и поиск | Live/talk/playback, timeline, bookmarks, N-12/N-13/N-14, ExportService, файловый шлюз, SSE и курсоры. | PushStream работает через NAT; Fetch копирует; Hold защищает; StopNodeDiscovery прекращает новые находки; выгрузка и Range проходят. |
| 4. Правила и библиотека автоматизации | N-04 и N-05; история, GetMacroStates, MacroRun, test, retry failed, prompt, schedules, DayGroup, Modes и MaintenanceWindow. | Полный round-trip и трасса проходят. Изолированный test и точный retry доказаны. Runtime восстанавливается после перезапуска. |
| 5. Права и учётки | N-06 и N-07; Access, UserGroup, StreamAccount, LDAP и история без секретов. | Apply атомарен, dryRun ничего не пишет, retryClusters не повторяет локальный diff, пароль возвращается один раз. |
| 6. Обход, скан и топология | N-09, N-10 и N-11; watch/scan/relays; настройки после Q-01. | Watch переживает перезапуск, QueryJobResult сообщает covered/partial/why, Cleanup адресует job, топология читается из владельца. |
| 7. Взаимозаменяемость W2C и NGP | W2C обновляет pinned OpenAPI и нормы; ассистент после Q-02; единый набор контрактных и UI-тестов. | Все 122 продуктовые операции реализованы на обеих системах. Пять test-support работают только на стенде. WebUI не меняется при смене VMS. |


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


### Q-01. getSettings, patchSettings


- **Владелец:** Владельцы DomainSettings, почтовых уведомлений и общей модели consolem.
- **Вопрос:** Каков точный смысл mail.smtp/mail.hook и alarms.domain, и какая группа настроек входит в единый CAS снимка?
- **Почему источники не отвечают:** OpenAPI объявляет строки и список кодов, но не связывает их с одним RPC. Нельзя назначить источник по имени поля.
- **Рекомендация:** Подтвердить владельца каждого ключа и состав снимка. Известные настройки проецировать по существующим сервисам, неизвестные не заполнять.
- **Источник:** `/home/roman/Work/consolem/api/openapi.json:8743`.


### Q-02. assistTurn


- **Владелец:** Владелец ассистента, безопасности и вычислительной инфраструктуры.
- **Вопрос:** Какая модель и размещение допустимы для харнесов, и какой предметный охват проверки плана требуется в первом продуктовом выпуске?
- **Почему источники не отвечают:** NativeBL не содержит модель. Качество проверки и пределы контекста нельзя вывести из proto.
- **Рекомендация:** Использовать read-only инструменты W2C на проекциях kinds+units, затем расширять охват после мутантов и сквозных проверок.
- **Источник:** `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.13-backend.norms.md:152`.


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
