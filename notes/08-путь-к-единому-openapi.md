# Путь к единому OpenAPI для W2C и NGP с минимальными доработками

## 0. Краткий вывод 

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

## Контрольные количества

| Способ | Операций |
|---|---:|
| без доработок | 22 |
| доработка NativeBL | 66 |
| открытый вопрос | 8 |
| состояние бакенда | 31 |

### Операции

| operationId | Метод и путь | RPC и источники | Алгоритм | Способ | Изменения | Проверка | Доказательства |
|---|---|---|---|---|---|---|---|
| `getMe` | `GET /me` | SecurityService.GetRestrictedConfig; DomainService.GetHostTimeZone | Собрать пользователя из current_user, часы — из UTC бакенда на узле, смещение — из host TimeZone. | без доработок | — | Сравнить login, userId, serverTime и timezone с независимым вызовом тех же RPC. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:242`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:874` |
| `getReference` | `GET /reference` | DevicesCatalog.ListVendors; DevicesCatalog.ListDevices; AcfaService.ListUnitTypes; LogicService.ListMacros; ConfigurationService.ListUnits | Собрать каталоги из описаний драйверов и типов; возможности и словари преобразования — из версионируемых данных адаптера, не из заглушек. | без доработок | — | Проверить каждый operationId справочника картой и каждый enum — тестами записи допустимых и недопустимых значений. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/DevicesCatalog.proto:100`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/acfa/AcfaService.proto:319`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:491` |
| `listDomains` | `GET /domains` | DomainManager.EnumerateNodes; DomainService.ListCameras; LicenseService.GetGlobalRestrictions | Собрать Domain и сводку состояния; журнал версий бакенда выдаёт новую версию при смене видимых полей. | состояние бакенда | — | Два изменения имени туда и обратно дают разные version; потеря связи меняет online, но не version. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:81`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:611`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/license/LicenseService.proto:332` |
| `createDomain` | `POST /domains` | DomainManager.ProclaimDomain + новый DomainManager.ConfigureDomain | ProclaimDomain создаёт домен; состав и владельца лицензии согласовать с владельцем NGP. | открытый вопрос | Решение владельца о жизненном цикле домена; для CAS — domain_etag. | Создать второй домен, прочитать его, проверить отсутствие изменений в текущем домене. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:31`<br>`/home/roman/Work/consolem/api/openapi.json:177` |
| `getDomain` | `GET /domains/{domainId}` | DomainManager.EnumerateNodes; DomainService.ListCameras; LicenseService.GetGlobalRestrictions | Та же сборка, что listDomains, по стабильному domain UUID. | состояние бакенда | — | Проверить идентичность проекции listDomains и чтение по id после переименования. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:85`<br>`/home/roman/Work/consolem/api/openapi.json:225` |
| `patchDomain` | `PATCH /domains/{domainId}` | DomainManager.EnumerateNodes + новый DomainManager.ConfigureDomain | Обновить display_name и лицензионные поля с domain_etag из If-Match. | открытый вопрос | Нужен новый RPC и подтверждение допустимости правки домена из конфигуратора. | Правка с stale If-Match возвращает 412 и current; успешная правка читается с новым смыслом. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:39`<br>`/home/roman/Work/consolem/api/openapi.json:269` |
| `deleteDomain` | `DELETE /domains/{domainId}` | DomainManager.EnumerateNodes; DomainManager.DropNode + новый DomainManager.DeleteDomain | Проверить moveTo и LAST_DOMAIN; перенести записи, затем удалить домен каскадом владельца. | открытый вопрос | Нужны доменная каскадная операция и решение владельца о допустимости удаления. | Непустой домен без moveTo — 422; перенос сохраняет id и ссылки; последний домен — 409. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:24`<br>`/home/roman/Work/consolem/api/openapi.json:345` |
| `listServers` | `GET /servers` | DomainManager.EnumerateNodes; DomainService.ListNodes; ConfigurationService.ListUnits; ArchiveService.GetVolumesState | Собрать узлы, нераспределённые и стучащиеся серверы, их настройки и состояние дисков. | без доработок | — | Сверить состав, class, online, disks и version с RPC; отсутствие узла не превращать в пустой список. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:85`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:1129`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:395` |
| `createServer` | `POST /servers` | DomainManager.AddNode + новый NodeProvisioningService.ProbeAndRegister | Проверить адрес кандидата и зарегистрировать узел; владелец определяет допустимость установки из консоли. | открытый вопрос | Нужен продуктовый сценарий регистрации узла, а не синтетическая запись. | Новый узел появляется с allocated false и читается по id; ошибка адреса не создаёт запись. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:17`<br>`/home/roman/Work/consolem/api/openapi.json:449` |
| `probeServers` | `POST /servers/probe` | новый NodeProvisioningService.Probe | Опросить адреса кандидатов параллельно и вернуть found/already/error по каждому адресу. | открытый вопрос | Опубликованного RPC опроса узлов нет; нужен новый контракт и решение владельца. | Адрес существующего узла — already; недоступный — error; новый — found с fingerprint. | `/home/roman/Work/consolem/api/openapi.json:500` |
| `assignServers` | `POST /servers/assign` | DomainManager.AddNode; DomainManager.DropNode; DomainManager.EnumerateNodes + domain_etag/fingerprint CAS | Сверить version и fingerprint каждого элемента, затем принять или исключить узлы поэлементно; память ключа — в бакенде. | доработка NativeBL | Добавить ожидаемые fingerprint и domain_etag в AddNode/DropNode. | Чужой fingerprint — FINGERPRINT_MISMATCH; повтор ключа не вызывает AddNode/DropNode повторно. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:17`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:24` |
| `getServer` | `GET /servers/{serverId}` | DomainManager.EnumerateNodes; DomainService.ListNodes; ConfigurationService.ListUnits; ArchiveService.GetVolumesState | Собрать один узел по UUID name; не возвращать недоступные данные как нулевые. | без доработок | — | Сравнить всю запись с listServers и проверить 404 для невидимого узла. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:85`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:656` |
| `patchServer` | `PATCH /servers/{serverId}` | ConfigurationService.ListUnits; ConfigurationService.ChangeConfig + expected_config_etags | Разобрать ServerPatch в свойства host; применить только объявленные поля с CAS и перечитать. | доработка NativeBL | Добавить expected_config_etags в ChangeConfigRequest. | Изменение labels меняет ETag; stale If-Match — 412 без записи; неподдержанное поле — 422. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2542` |
| `listDevices` | `GET /devices` | ConfigurationService.ListUnitsStream; DomainService.ListCameras; DomainService.ListCommonDevices; DomainService.ListComponents; DomainService.ListAcfaComponents; GroupManager.ListGroups | Объединить дерево Unit и предметные проекции по access_point; выдать DeviceRow и непрозрачный курсор из native page tokens. | без доработок | — | Проверить фильтры, пустые страницы, стабильный порядок и недоступные части без подмены их пустыми значениями. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:420`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:1070`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:80` |
| `createDevices` | `POST /devices` | ConfigurationService.BatchGetFactories; ConfigurationService.ChangeConfig + expected_config_etags/idempotency; GroupManager.SetObjectsMembership | Создать Unit с дочерними по factory, записи и детекторы одним пакетом; членство — следующим фиксируемым шагом. | доработка NativeBL | CAS в ChangeConfig и долговечная память повторов в бакенде. | Чтение после создания сохраняет тип, ссылки и null; повтор idempotencyKey не создаёт дубликат. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:468`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199` |
| `updateDevices` | `POST /devices/update` | ConfigurationService.ListUnits; ConfigurationService.ChangeConfig + expected_config_etags; GroupManager.SetObjectsMembership | Разобрать каждый DevicePatch в Unit и связанные проекции, выполнить поэлементно с итогами done/failed. | доработка NativeBL | CAS всех частей составной записи и память повторов. | Ошибка одного элемента не откатывает другие; stale версия элемента — failed VERSION_MISMATCH. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ConfigurationService.cpp:176` |
| `probeDevice` | `POST /devices/probe` | DiscoveryService.Probe | Передать connection_info, brand и node; преобразовать DeviceDescription в model/null без вывода свойств из имени RPC. | без доработок | — | Известная модель возвращается; неизвестная — null; ошибки соединения — Problem. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/discovery/Discovery.proto:62`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DiscoveryService.cpp:348` |
| `getDevice` | `GET /devices/{deviceId}` | ConfigurationService.ListUnits; DomainService.BatchGetCameras; DomainService.BatchGetCommonDevices; DomainService.ListComponents; DomainService.BatchGetAcfaComponents; GroupManager.ListGroups | Собрать полную Device по uid/access_point, детям, архивам, папкам и наблюдениям. | без доработок | — | Round-trip всех полей Device; stripped Unit дочитывается; inaccessible object — 404. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:27`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:318`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:917` |
| `patchDevice` | `PATCH /devices/{deviceId}` | ConfigurationService.ListUnits; ConfigurationService.ChangeConfig + expected_config_etags; DomainService.BatchGetCameras | Разобрать DevicePatch по Unit и связанным сущностям; CAS всей видимой записи и чтение результата. | доработка NativeBL | Добавить expected_config_etags; секреты — только в защищённый канал записи. | Конкурентная правка любой части даёт 412; online/fault не меняют version; пароль не попадает в diff. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`<br>`/home/roman/Work/consolem/api/BACKEND.md:105` |
| `deleteDevice` | `DELETE /devices/{deviceId}` | ConfigurationService.ChangeConfig + expected_config_etags; GroupManager.SetObjectsMembership; LogicService.ChangeMacros | Удалить Unit с детьми, членство и ссылки записи; цели правил перевести в gone последующим зафиксированным шагом. | доработка NativeBL | CAS и каскадная операция; правки макросов — с их версией. | Удаление с If-Match удаляет детей и ссылки, сохраняет правила с gone; повтор не удаляет другой объект. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:103` |
| `startLive` | `POST /devices/{deviceId}/live` | MediaService.Stream; MediaService.RequestConnection + WHEP-шлюз бакенда | Открыть медиапоток по access_point, опубликовать WHEP endpoint и выдать одноразовый токен с expiresAt. | состояние бакенда | Состояние медиасессии и WHEP-шлюз; NativeBL менять не нужно. | WHEP проигрывает выбранный размер; токен не попадает в журнал и истекает; разрыв отменяет gRPC stream. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/media/MediaService.proto:171` |
| `createStream` | `POST /devices/{deviceId}/streams` | ConfigurationService.BatchGetFactories; ConfigurationService.ChangeConfig + expected_config_etags | Создать VideoStreaming дочерним Unit и вернуть камеру целиком. | доработка NativeBL | CAS камеры и всех её частей. | Новый поток читается в порядке streams; дубликат адреса — 422; повтор не создаёт второй поток. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:15`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199` |
| `patchStream` | `PATCH /devices/{deviceId}/streams/{streamId}` | ConfigurationService.ChangeConfig + expected_config_etags; DomainService.BatchGetCameras | Обновить разрешение/fps/name профиля с сохранением прочих свойств и вернуть камеру. | доработка NativeBL | CAS составной камеры. | Основной поток меняет Device.res/fps; остальные поля и потоки не теряются. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:15`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199` |
| `deleteStream` | `DELETE /devices/{deviceId}/streams/{streamId}` | ConfigurationService.ChangeConfig + expected_config_etags; DomainService.BatchGetCameras | Запретить удаление основного и занятого потока; удалить дочерний Unit и вернуть камеру. | доработка NativeBL | CAS камеры и связанных записей. | Основной и поток с записью/детектором — 422; свободный удаляется, ссылки сохраняются. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:15`<br>`/home/roman/Work/consolem/api/BACKEND.md:155` |
| `putPreset` | `PUT /devices/{deviceId}/presets/{n}` | TelemetryService.SetPreset2; TelemetryService.ConfigurePreset; TelemetryService.GetPresetsInfo | Пустое тело — сохранить позицию SetPreset2; name — только ConfigurePreset без движения; вернуть Device. | без доработок | — | Проверить, что name не двигает камеру, пустое имя сохраняет пресет, отказ устройства — DEVICE_REFUSED. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/ptz/Telemetry.proto:155`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/ptz/Telemetry.proto:208`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/TelemetryService.cpp:262` |
| `deletePreset` | `DELETE /devices/{deviceId}/presets/{n}` | TelemetryService.RemovePreset; TelemetryService.GetPresetsInfo | Удалить пресет RemovePreset и вернуть камеру; отсутствие поддержки/связи — Problem. | без доработок | — | Запись исчезает из presets; отказ устройства не маскируется успехом. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/ptz/Telemetry.proto:223`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/TelemetryService.cpp:262` |
| `putPtz` | `PUT /devices/{deviceId}/ptz` | TelemetryService.AcquireSessionId; TelemetryService.KeepAlive; TelemetryService.Move; TelemetryService.Zoom; TelemetryService.Focus | Получить/продлить сессию пользователя, передать скорости и вернуть expiration_time. | без доработок | — | Скорости и ttl соответствуют ответу; повтор продлевает ту же сессию; нет прав — 403. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/ptz/Telemetry.proto:37`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/ptz/Telemetry.proto:67`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/TelemetryService.cpp:418` |
| `deletePtz` | `DELETE /devices/{deviceId}/ptz` | TelemetryService.ReleaseSessionId | Освободить сессию пользователя и подтвердить остановку движения. | без доработок | — | DELETE прекращает аренду; повторное освобождение обрабатывается по коду RPC. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/ptz/Telemetry.proto:419`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/TelemetryService.cpp:461` |
| `runDeviceOperation` | `POST /devices/{deviceId}/operations/{operation}` | AcfaService.ListUnitsActions; AcfaService.PerformAction | Найти action по uid и operation, передать параметры и вернуть done только при пустой ошибке. | без доработок | — | Команда из каталога выполняется; ошибка устройства — DEVICE_REFUSED с reason. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/acfa/AcfaService.proto:337`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/acfa/AcfaService.proto:368` |
| `listFolders` | `GET /folders` | GroupManager.ListGroups; DomainService.ListCameras | Преобразовать дерево Group в страницы Folder; версию поставляет журнал бакенда. | состояние бакенда | — | Дерево, parentId, domainId и страницы совпадают; version не повторяется после двух правок туда-обратно. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:17`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/GroupManager.cpp:489` |
| `createFolder` | `POST /folders` | GroupManager.ChangeGroups + expected_group_etag; GroupManager.ListGroups | Создать Group с UUID клиента запроса/серверным UUID, родителем и именем; перечитать. | доработка NativeBL | Добавить group config_etag и CAS в ChangeGroups. | Папка появляется с заданным parentId; дубликат имени — NAME_TAKEN; повтор не создаёт ветку. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:47`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/GroupManager.cpp:376` |
| `getFolder` | `GET /folders/{folderId}` | GroupManager.BatchGetGroups; DomainService.ListCameras | Собрать Folder по group_id и проверить видимость. | состояние бакенда | — | Чтение по id совпадает с listFolders; невидимая папка — 404. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:66`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/GroupManager.cpp:518` |
| `patchFolder` | `PATCH /folders/{folderId}` | GroupManager.ChangeGroups + expected_group_etag; GroupManager.BatchGetGroups | Обновить name с CAS; сохранить parent и скрытые члены. | доработка NativeBL | CAS и версия группы. | Stale If-Match — 412; имя меняется без потери дерева и членства. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:47`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/GroupManager.cpp:376` |
| `deleteFolder` | `DELETE /folders/{folderId}` | GroupManager.ChangeGroups + expected_group_etag | Удалить поддерево Group, не удаляя устройства и их членство в других папках. | доработка NativeBL | CAS всего удаляемого поддерева. | Папки нет, устройства остаются; stale If-Match ничего не удаляет. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:47`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/GroupManager.cpp:455` |
| `listArchives` | `GET /archives` | DomainService.ListArchives; ConfigurationService.ListUnitsStream; ArchiveService.GetVolumesState | Собрать Archive из предметной проекции, Unit и состояния томов; применить фильтры и страницы. | без доработок | — | Поля kind, owner, retention, recordMode и ссылки совпадают; incomplete дочитывается BatchGetArchives. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:170`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:395` |
| `createArchive` | `POST /archives` | ConfigurationService.BatchGetFactories; ConfigurationService.ChangeConfig + expected_config_etags | Создать MultimediaStorage и первый ArchiveVolume одним добавлением; вернуть ArchiveCreated. | доработка NativeBL | CAS и идемпотентность создания. | Хранилище и первый том читаются со связанными id; ошибка не оставляет половину записи. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:170`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199` |
| `checkArchive` | `POST /archives/check` | ArchiveVolumeService.ProbeVolume | Преобразовать параметры подключения в ProbeVolumeRequest; секреты не журналировать; вернуть status и details. | без доработок | — | NAS/bucket отказы соответствуют ProbeResultCode; секрет отсутствует в логах. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveVolumeService.proto:9`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveVolumeService.proto:40` |
| `getArchive` | `GET /archives/{archiveId}` | DomainService.BatchGetArchives; ConfigurationService.ListUnits; ArchiveService.GetVolumesState | Собрать Archive по access_point с полной структурой и состоянием. | без доработок | — | Чтение совпадает с listArchives; неполная проекция не выдаётся за полную. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:687`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:656` |
| `patchArchive` | `PATCH /archives/{archiveId}` | ConfigurationService.ChangeConfig + expected_config_etags; DomainService.BatchGetArchives | Обновить настройки Archive без замены остальных полей; репликация записей — отдельными связанными изменениями. | доработка NativeBL | CAS хранилища и зависимых записей. | retentionDays и admits сохраняются; stale версия — 412; recordMode null различается от отсутствия. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:170`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199` |
| `deleteArchive` | `DELETE /archives/{archiveId}` | ConfigurationService.ChangeConfig + expected_config_etags; DomainService.ListCameras | Перевести камеры на следующий архив или none, удалить тома и Archive одним владельцем каскада. | доработка NativeBL | CAS каскада и чтение всех затронутых камер. | Ни одна камера не ссылается на удалённый архив; частичный отказ сообщается явно. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:147`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199` |
| `createVolume` | `POST /archives/{archiveId}/volumes` | ConfigurationService.BatchGetFactories; ConfigurationService.ChangeConfig + expected_config_etags | Добавить ArchiveVolume в существующий MultimediaStorage и вернуть Volume. | доработка NativeBL | CAS хранилища. | Новый том связан с archiveId; DISK_TAKEN не создаёт запись; повтор ключа безопасен. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:343`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199` |
| `listVolumes` | `GET /volumes` | ConfigurationService.ListUnitsStream; ArchiveService.GetVolumesState; DomainService.ListArchives | Развернуть ArchiveVolume в Volume, добавить usedPercent, state, online и shrinkPendingBytes. | без доработок | — | Состояние formatting/off/ready и проценты вычисляются из VolumeState; фильтр archiveId работает. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:343`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:405` |
| `getVolume` | `GET /volumes/{volumeId}` | ConfigurationService.ListUnits; ArchiveService.GetVolumesState | Собрать один том с состоянием и секретами только как hasSecret. | без доработок | — | hasSecret не раскрывает значение; отсутствующий volume_id — 404. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:343`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/PropertyAttribute.proto:58` |
| `patchVolume` | `PATCH /volumes/{volumeId}` | ConfigurationService.ChangeConfig + expected_config_etags; ArchiveService.Resize + expected_size | Обновить настройки Unit; изменение размера — Resize после CAS текущего размера и подтверждения shrink. | доработка NativeBL | Добавить условную версию в Resize и CAS в ChangeConfig. | Shrink без confirm — 422; stale размер — 412; секрет не читается и не журналируется. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:308`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ArchiveSupport.cpp:899` |
| `deleteVolume` | `DELETE /volumes/{volumeId}` | ConfigurationService.ChangeConfig + expected_config_etags; ArchiveService.GetVolumesState | Проверить отсутствие записей, удалить том каскадом владельца и вернуть 204. | доработка NativeBL | CAS и проверка ссылок перед удалением. | Удаление только при отсутствии записей; stale версия не удаляет; последующее чтение — 404. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:395` |
| `formatVolume` | `POST /volumes/{volumeId}/format` | ArchiveService.FormatVolumes; ArchiveService.GetVolumesState + журнал длительной операции | Запустить FormatVolumes, вернуть 202 и отслеживать FORMATTING→MOUNTED в Operation и SSE. | состояние бакенда | Долговечный журнал длительной операции; NativeBL уже возвращает состояние. | 202 возвращается сразу; событие finished приходит после состояния; повтор после неизвестного исхода сначала читает state. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:417`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/ArchiveSupport.cpp:1103` |
| `listOperations` | `GET /operations` | журнал операций бакенда + RPC шагов из карты | Читать последние 50 операций за 7 суток из долговечного журнала с постраничным порядком. | состояние бакенда | Долговечное состояние операций; NativeBL не является владельцем общей очереди. | После перезапуска сохраняются одиночные и групповые операции, стопка revert/redo и авторство. | `/home/roman/Work/consolem/api/BACKEND.md:114` |
| `createOperation` | `POST /operations` | журнал операций + ConfigurationService.ChangeConfig; GroupManager.SetObjectsMembership; ArchiveService.Resize | Проверить все expectedVersions и BUSY до старта, затем исполнять шаги по одному с идемпотентностью. | состояние бакенда | Долговечные шаги, блокировки корней, память idempotencyKey и секреты отдельно. | 412 до первого шага при любом несовпадении; шаги идут по одному; повтор ключа продолжает без повторной записи. | `/home/roman/Work/consolem/api/BACKEND.md:115`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199` |
| `getOperation` | `GET /operations/{operationId}` | журнал операций бакенда | Вернуть операцию автора со всеми шагами и текущими связями retryOf/revertOf/redoOf. | состояние бакенда | — | Чужая операция — 404; состояние после перезапуска совпадает с фактическими шагами. | `/home/roman/Work/consolem/api/BACKEND.md:117` |
| `pauseOperation` | `POST /operations/{operationId}/pause` | журнал операций бакенда | Установить paused для совместимости, не начинать следующий шаг; текущий NativeBL RPC не отменять. | состояние бакенда | — | После pause следующий шаг не начинается; текущий завершается; resume продолжает с непройденного. | `/home/roman/Work/consolem/api/openapi.json:2958` |
| `resumeOperation` | `POST /operations/{operationId}/resume` | журнал операций бакенда | Снять paused и продолжить с первого невыполненного шага без повторов. | состояние бакенда | — | Ни один шаг не выполняется дважды; повтор resume не меняет итог. | `/home/roman/Work/consolem/api/openapi.json:3004` |
| `cancelOperation` | `POST /operations/{operationId}/cancel` | журнал операций бакенда + отмена активного gRPC context | Отменить текущий вызов, неначатые шаги отметить cancel, выполненное сохранить. | состояние бакенда | — | После cancel нет новых шагов; выполненные читаются; повтор не меняет итог. | `/home/roman/Work/consolem/api/BACKEND.md:115` |
| `retryFailedOperation` | `POST /operations/{operationId}/retry-failed` | журнал операций + RPC исходной операции | Создать retryOf и повторить только failed/not_run шаги с сохранёнными безопасными входами. | состояние бакенда | — | Успешные шаги не повторяются; секреты запрашиваются заново, если не сохранялись. | `/home/roman/Work/consolem/api/BACKEND.md:115` |
| `revertOperation` | `POST /operations/{operationId}/revert` | журнал before/after + компенсирующие RPC | Создать revertOf по стопке; откатывать только поля, которые всё ещё равны after. | состояние бакенда | — | Чужая правка — VERSION_MISMATCH; неоткатываемые поля — NOT_SUPPORTED; стопка соблюдается. | `/home/roman/Work/consolem/api/BACKEND.md:117` |
| `redoOperation` | `POST /operations/{operationId}/redo` | журнал before/after + компенсирующие RPC | Создать redoOf для верхней отменённой операции и применить after при равенстве текущего before. | состояние бакенда | — | Новая правка очищает redo; созданное ранее удалённое не пересоздаётся; порядок redo соблюдается. | `/home/roman/Work/consolem/api/BACKEND.md:117` |
| `getDiscovery` | `GET /domains/{domainId}/discovery` | DiscoveryService.GetNodeDiscoveryProgress + журнал последнего поиска | Преобразовать state/promille/devices в Discovery и страницы кандидатов. | состояние бакенда | — | Idle/searching/done/stopped и кандидаты совпадают с потоком; добавленный candidate исчезает. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/discovery/Discovery.proto:53`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DiscoveryService.cpp:296` |
| `startDiscovery` | `POST /domains/{domainId}/discovery` | DiscoveryService.DiscoverNode; DiscoveryService.GetNodeDiscoveryProgress + журнал | Запустить поиск на выбранных узлах, вернуть 202 и публиковать новые находки в SSE. | состояние бакенда | — | Второй запуск — 409 BUSY; находки идут по одной; завершение — discovery.finished. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/discovery/Discovery.proto:74`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DiscoveryService.cpp:252` |
| `stopDiscovery` | `DELETE /domains/{domainId}/discovery` | журнал поиска + отмена GetNodeDiscoveryProgress context | Прекратить чтение прогресса и отметить stopped; не выдавать остановку подписки за остановку устройства без подтверждения. | состояние бакенда | Если требуется остановка самого поиска, владелец подтверждает поведение DiscoverNode cancellation. | После stopped новых находок нет; прежние кандидаты сохраняются; итог читается GET. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/discovery/Discovery.proto:80`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DiscoveryService.cpp:325` |
| `listRules` | `GET /rules` | LogicService.ListMacros + журнал версий | Преобразовать MacroConfig в Rule, включая mute/order, дополнить историей; страницы native page tokens. | состояние бакенда | — | Все triggers/conditions/steps читаются без потери типов; version не возвращается после undo. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:40`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:801` |
| `createRule` | `POST /rules` | LogicService.ChangeMacros + expected_macro_etag; журнал истории | Создать MacroConfig с logOnly/mute/order и первую версию истории; проверить RULE_INVALID до записи. | доработка NativeBL | CAS ChangeMacros; история — в бакенде, logOnly/mute/order — в MacroConfig. | Новое правило и история читаются; некорректное включённое — 422 без записи. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:103`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/LogicService.cpp:1363` |
| `getRule` | `GET /rules/{ruleId}` | LogicService.BatchGetMacros + журнал версий и отметок | Собрать один Rule по GUID с полным RuleContent и метаданными. | состояние бакенда | — | Чтение совпадает с listRules; невидимый macro — 404; type и null не теряются. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:92`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/LogicService.cpp:568` |
| `putRule` | `PUT /rules/{ruleId}` | LogicService.ChangeMacros + expected_macro_etag; журнал истории | Заменить MacroConfig по If-Match, записать новую версию истории и применить historyNote. | доработка NativeBL | CAS и долговечная история версий. | Restore/undo возвращает содержимое с новой version; stale If-Match ничего не меняет. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:103`<br>`/home/roman/Work/consolem/api/BACKEND.md:163` |
| `listRuleFires` | `GET /rules/{ruleId}/fires` | EventHistoryService.ReadEvents (ET_MacroEvent) | Преобразовать MacroEvent и связанные события шагов в RuleFire с курсором (time,event id). | состояние бакенда | — | Трасса событий/проверок/шагов сохраняет коды и порядок; страницы не дублируются. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/EventHistory.proto:511`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:1207` |
| `updateRules` | `POST /rules/update` | LogicService.ChangeMacros + expected_macro_etag; журнал истории | Обновить состояние/logOnly и mute в MacroConfig поэлементно; писать историю только при смене содержимого. | доработка NativeBL | CAS и долговечная память повторов. | Mute истекает без смены version; повтор idempotencyKey не создаёт новую историю. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:103`<br>`/home/roman/Work/consolem/api/BACKEND.md:163` |
| `reorderRules` | `POST /rules/reorder` | LogicService.ChangeMacros + expected_macro_etag | Проверить версии всех правил, затем атомарно заменить order в MacroConfig; сохранить остальное содержимое. | доработка NativeBL | Атомарный CAS набора. | При одной stale версии ничего не меняется; новый порядок виден в listRules. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:103`<br>`/home/roman/Work/consolem/api/BACKEND.md:117` |
| `testRule` | `POST /rules/test` | новый LogicService.TestMacro + EventHistoryService.ReadEvents | Выполнить черновик в изолированном режиме с events/at/branches; log=true сохранить тестовый запуск. | доработка NativeBL | Нужен новый RPC симуляции, потому что LaunchMacro исполняет действия и не принимает черновик. | Действия не меняют устройства; трасса соответствует веткам; log создаёт by=test. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:114`<br>`/home/roman/Work/consolem/api/openapi.json:3765` |
| `runRule` | `POST /rules/{ruleId}/run` | LogicService.LaunchMacro; EventHistoryService.ReadEvents + client_id correlation | Запустить Macro, по client_id найти созданный MacroEvent и вернуть 201 RuleFire. | состояние бакенда | — | Один вызов — один запуск; повтор idempotencyKey не создаёт второй; трасса читается. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:114`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/LogicService.cpp:1437` |
| `listRuleVersions` | `GET /rules/{ruleId}/versions` | журнал версий правил бакенда + LogicService.BatchGetMacros | Вернуть сохранённые RuleVersion с content, note, автором и временем. | состояние бакенда | — | Версии идут по number; undo удаляет последнюю отменённую версию; содержимое не меняется задним числом. | `/home/roman/Work/consolem/api/BACKEND.md:163` |
| `retryRuleFire` | `POST /rules/{ruleId}/fires/{fireId}/retry` | новый LogicService.RetryMacro + EventHistoryService.ReadEvents | Повторить только failed шаги указанного запуска с новым fire id и связью retryOf. | доработка NativeBL | Нужен runtime RPC повтора; LaunchMacro повторяет всё и не знает fireId. | Ожидание и успешные шаги не повторяются; новый запуск содержит только требуемые шаги. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:788`<br>`/home/roman/Work/consolem/api/openapi.json:3917` |
| `listSchedules` | `GET /schedules` | TimeZoneManager.ListTimeZones + расширенная модель astro/overrides | Преобразовать TZInterval в Schedule и встроенные always/never; полнота astro и overrides обеспечивается расширением TimeZone. | доработка NativeBL | Добавить astro и overrides в модель TimeZone. | Week/cycle/dates/astro и null читаются с сохранением типов; встроенные не удаляются. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:10`<br>`/home/roman/Work/consolem/api/openapi.json:15192` |
| `createSchedule` | `POST /schedules` | TimeZoneManager.ChangeTimeZones + expected_timezone_etag; TimeZoneManager.ListTimeZones | Создать TimeZone и intervals с полным набором полей ScheduleWrite и CAS. | доработка NativeBL | Расширить модель TZ для overrides и CAS при необходимости. | Созданное расписание round-trip не теряет owner и overrides; повтор не дублирует. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:69`<br>`/home/roman/Work/consolem/api/openapi.json:15452` |
| `getSchedule` | `GET /schedules/{scheduleId}` | TimeZoneManager.BatchGetZones + расширенная модель astro/overrides | Собрать Schedule по id и сохранить встроенные значения без потери astro/overrides. | доработка NativeBL | Добавить astro и overrides в модель TimeZone. | Чтение совпадает с listSchedules; отсутствующий id — 404. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:58`<br>`/home/roman/Work/consolem/api/openapi.json:15192` |
| `putSchedule` | `PUT /schedules/{scheduleId}` | TimeZoneManager.ChangeTimeZones + expected_timezone_etag; TimeZoneManager.BatchGetZones | Заменить TimeZone/intervals по If-Match, не удаляя ссылки из правил. | доработка NativeBL | CAS и полная модель Schedule. | Stale версия — 412; встроенное — 409 BUILTIN; каскадные ссылки сохраняются. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:69`<br>`/home/roman/Work/consolem/api/BACKEND.md:132` |
| `deleteSchedule` | `DELETE /schedules/{scheduleId}` | TimeZoneManager.ChangeTimeZones + expected_timezone_etag; LogicService.ChangeMacros | Перевести условия на never, режимы — на ручные, удалить TimeZone по правилам каскада. | доработка NativeBL | Атомарный каскад или зафиксированная сага с чтением исходов. | Каскад виден в правилах/режимах/окнах; stale версия ничего не удаляет. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:69`<br>`/home/roman/Work/consolem/api/BACKEND.md:132` |
| `listDayGroups` | `GET /day-groups` | новый AutomationLibraryService.ListDayGroups | Прочитать группы особых дней из предметной библиотеки NGP. | доработка NativeBL | Нужна предметная модель DayGroup; GenericSettings не делать вторым владельцем. | Все группы и dates читаются; встроенные данные не смешиваются с пользовательскими. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:22`<br>`/home/roman/Work/consolem/api/openapi.json:15696` |
| `createDayGroup` | `POST /day-groups` | новый AutomationLibraryService.ChangeDayGroups + CAS | Создать DayGroup с уникальным именем и датами. | доработка NativeBL | Новый сервис и версии. | Группа читается и доступна Schedule.overrides; повтор имени — NAME_TAKEN. | `/home/roman/Work/consolem/api/openapi.json:15768` |
| `getDayGroup` | `GET /day-groups/{dayGroupId}` | новый AutomationLibraryService.ListDayGroups | Прочитать одну группу по UUID. | доработка NativeBL | Новый сервис. | Чтение по id совпадает с библиотекой; отсутствие — 404. | `/home/roman/Work/consolem/api/openapi.json:15696` |
| `putDayGroup` | `PUT /day-groups/{dayGroupId}` | новый AutomationLibraryService.ChangeDayGroups + CAS | Обновить имя и rules по If-Match. | доработка NativeBL | CAS и версии. | Stale версия — 412; типы дат и повторы сохраняются. | `/home/roman/Work/consolem/api/openapi.json:15768` |
| `deleteDayGroup` | `DELETE /day-groups/{dayGroupId}` | новый AutomationLibraryService.ChangeDayGroups; TimeZoneManager.ChangeTimeZones | Убрать dayGroupId из overrides, затем удалить группу. | доработка NativeBL | Атомарный каскад или сага с явным исходом. | Ссылок в расписаниях нет; другие поля не теряются; отказ — без скрытого частичного удаления. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:69`<br>`/home/roman/Work/consolem/api/BACKEND.md:133` |
| `getModes` | `GET /modes` | новый AutomationLibraryService.GetModes | Прочитать ObjectMode списком и otherwise с одной версией снимка. | доработка NativeBL | Нужна модель режимов объекта; макросы её не покрывают. | System modes присутствуют; version одна на снимок; ссылки scheduleId валидны. | `/home/roman/Work/consolem/api/openapi.json:15828` |
| `putModes` | `PUT /modes` | новый AutomationLibraryService.ChangeModes + CAS; LogicService.ChangeMacros | Заменить снимок режимов, убрать удалённые modeIds из условий и manual. | доработка NativeBL | Новая модель и атомарный каскад. | System mode — BUILTIN; каскад условий работает; stale версия — 412. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:801`<br>`/home/roman/Work/consolem/api/BACKEND.md:134` |
| `getModeCurrent` | `GET /modes/current` | новый AutomationLibraryService.GetModeCurrent | Вычислить режим по расписанию и manual на сервере в timezone системы. | доработка NativeBL | Нужен вычислитель режима, а не клиентское приближение. | Смена времени по тестовым часам меняет режим без изменения версии записей. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:22`<br>`/home/roman/Work/consolem/api/BACKEND.md:162` |
| `setModeCurrent` | `POST /modes/current` | новый AutomationLibraryService.SetModeCurrent | Записать manual {modeId,until} или снять его и вернуть вычисленный текущий режим. | доработка NativeBL | Новый runtime контракт. | Manual с until работает; null возвращает расписание; событие objectMode отправляется. | `/home/roman/Work/consolem/api/openapi.json:15959` |
| `listMaintenanceWindows` | `GET /maintenance-windows` | новый AutomationLibraryService.ListMaintenanceWindows | Прочитать окна и связанные расписания. | доработка NativeBL | Нужна предметная модель окна. | Все окна и ruleIds читаются; пустой список не требует заглушек. | `/home/roman/Work/consolem/api/openapi.json:15984` |
| `createMaintenanceWindow` | `POST /maintenance-windows` | новый AutomationLibraryService.ChangeMaintenanceWindows; TimeZoneManager.ChangeTimeZones | Создать окно и owner-расписание одним пакетом; enabled=false при плане ассистента. | доработка NativeBL | Атомарное создание и версии. | Окно и расписание появляются вместе; ошибка не оставляет одну часть. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:69`<br>`/home/roman/Work/consolem/api/openapi.json:16062` |
| `getMaintenanceWindow` | `GET /maintenance-windows/{windowId}` | новый AutomationLibraryService.ListMaintenanceWindows | Прочитать окно по UUID. | доработка NativeBL | Новый сервис. | Чтение по id совпадает со списком; отсутствие — 404. | `/home/roman/Work/consolem/api/openapi.json:15984` |
| `putMaintenanceWindow` | `PUT /maintenance-windows/{windowId}` | новый AutomationLibraryService.ChangeMaintenanceWindows + CAS | Обновить окно и ссылки по If-Match, не заменяя owner-расписание молча. | доработка NativeBL | CAS и версии. | Stale версия — 412; ruleIds null означает все и читается тем же смыслом. | `/home/roman/Work/consolem/api/openapi.json:16029` |
| `deleteMaintenanceWindow` | `DELETE /maintenance-windows/{windowId}` | новый AutomationLibraryService.ChangeMaintenanceWindows; TimeZoneManager.ChangeTimeZones | Удалить окно и неиспользуемое owner-расписание. | доработка NativeBL | Каскад и проверка ссылок. | Окно и расписание исчезают; чужое расписание сохраняется. | `/home/roman/Work/consolem/api/BACKEND.md:135` |
| `getAccess` | `GET /access` | SecurityService.ListRoles; SecurityService.ListUsers; SecurityService.ListGlobalPermissions; SecurityService.ListGroupsPermissions; SecurityService.ListObjectPermissions; SecurityService.ListLDAPServers + новая модель UserGroup и журнал версии | Собрать Access с RoleRow, отдельной моделью UserGroup и streamGrants; version покрывает все части снимка. | доработка NativeBL | Добавить отдельную модель UserGroup и единую версию SecurityConfig. | Роль и группа не смешиваются; все ссылки и objectAccessCount соответствуют страницам; version меняется при изменении любой части. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:69`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:145`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:187` |
| `getSettings` | `GET /settings` | TimeZoneManager.GetNTP; TimeZoneManager.GetTimeZone; SecurityService.GetPolicies; LogicService.GetConfig + DomainSettingsService | Собрать values по владельцам; mail.smtp/mail.hook требует сопоставления с владельцем NGP. | открытый вопрос | Решение владельца о mail.* и карте alarms.domain. | Каждый ключ читается из подтверждённого источника; неизвестный ключ не заполняется заглушкой. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:106`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:248`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:348`<br>`/home/roman/Work/consolem/api/openapi.json:9994` |
| `patchSettings` | `PATCH /settings` | TimeZoneManager.SetNTP; TimeZoneManager.SetTimeZone; SecurityService.ChangeConfig; LogicService.ChangeConfig + CAS | Разобрать values по сервисам, применить одну согласованную версию снимка и перечитать. | открытый вопрос | Нужны единый CAS снимка и решение о mail.* и alarms.domain. | stale If-Match не меняет ничего; успешная запись round-trip; alarms.domain не теряет коды. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:124`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:234`<br>`/home/roman/Work/consolem/api/openapi.json:9994` |
| `listLicenses` | `GET /licenses` | LicenseService.GetGlobalRestrictions; LicenseService.GetNodeRestrictions | Агрегировать constraints feature cameras/acfa: used из leases, total из constraints. | без доработок | — | used/total совпадают с лицензиями узлов; отказ узла не превращается в нули. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/license/LicenseService.proto:184`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/license/LicenseService.proto:193` |
| `listJournal` | `GET /journal` | EventHistoryService.ReadEvents; EventHistoryService.ReadTextEvents + курсор бакенда | Слить события узлов по (occurredAt,id), применить фильтры и выдать устойчивые страницы. | состояние бакенда | — | Фильтры from/to/source/deviceId работают; нет дублей; withheldCount и truncated не подменяются нулём. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/EventHistory.proto:206`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/EventHistory.proto:493` |
| `assistTurn` | `POST /assist/turns` | инструменты проекций OpenAPI + внешняя модель по решению владельца | Использовать два харнеса W2C, закрытые read-only инструменты и проверку плана; записи выполняет WebUI отдельными вызовами. | открытый вопрос | Выбрать модель, размещение и охват проверки; NativeBL записывать не должен. | SSE завершается question/plan/refused/error; секреты не уходят модели; новое правило logOnly и окно disabled. | `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.7-backend.norms.md:30`<br>`/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.13-backend.norms.md:152` |
| `stream` | `GET /stream` | DomainNotifier.PullDetailedEvents; DomainNotifier.UpdateSubscription + журнал SSE | Сформировать все StreamMessage из config/state событий, операций и discovery; досылать по Last-Event-ID или reset. | состояние бакенда | Долговечный буфер id и watch в памяти потока; события не выдумывать из heartbeat. | hello первое; watch фильтрует устройства и детей; порядок/дедупликация/reset проходят после перезапуска. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Notification.proto:178`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DomainNotificationService.cpp:408` |
| `deleteObjects` | `POST /objects/delete` | ConfigurationService.ChangeConfig; GroupManager.ChangeGroups; LogicService.ChangeMacros + CAS по видам | Определить вид по id, выполнить каскады поэлементно и сохранить done/failed с памятью ключа. | доработка NativeBL | CAS и долговечная память повторов. | Удаление папки/правила/устройства/архива соблюдает каскады; один отказ не останавливает остальные. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:47`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:103` |
| `applyAccess` | `POST /access/apply` | SecurityService.ChangeConfig + SetGlobal/Groups/Object/MacrosPermissions + unified expected_security_etag | Собрать diff всего Access, проверить права и применить атомарно; streamGrants — тем же владельцем. | доработка NativeBL | Нужен единый CAS/атомарный пакет прав; текущие RPC раздельны. | dryRun ничего не пишет; stale версия — 412; SELF_LOCKOUT и BUILTIN; пароли не попадают в логи. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:395`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:437`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:501` |
| `syncCatalog` | `POST /access/catalogs/{catalogId}/sync` | SecurityService.StartLDAPSynchronization; SecurityService.GetLDAPSynchronizationState + журнал | Запустить синхронизацию и отслеживать завершение с событием; состояние каталога читать повторно. | состояние бакенда | — | 202 и последующий ok/error; apply другой правки использует новую версию; повтор не запускает гонку. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:116`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:1150` |
| `listStreamAccounts` | `GET /stream-accounts` | новый StreamAccountService.ListAccounts + SecurityService.ListObjectPermissions | Прочитать учётки и гранты без паролей; преобразовать disabled/at/by. | доработка NativeBL | Новый владелец учёток; существующего NativeBL RPC нет. | Пароли отсутствуют; список соответствует грантам; фильтрация прав сохраняется. | `/home/roman/Work/consolem/api/openapi.json:16621` |
| `createStreamAccount` | `POST /stream-accounts` | новый StreamAccountService.CreateAccount | Создать учётку, один раз вернуть пароль no-store и не сохранять его в журнал. | доработка NativeBL | Новый RPC и безопасная генерация секрета. | Пароль возвращается один раз; повтор имени — NAME_TAKEN; последующий GET его не содержит. | `/home/roman/Work/consolem/api/openapi.json:16671` |
| `patchStreamAccount` | `PATCH /stream-accounts/{name}` | новый StreamAccountService.UpdateAccount + CAS | Изменить disabled по If-Match, не затрагивая пароль и гранты. | доработка NativeBL | CAS и версии. | Stale версия — 412; disabled round-trip; пароль не меняется. | `/home/roman/Work/consolem/api/openapi.json:16659` |
| `deleteStreamAccount` | `DELETE /stream-accounts/{name}` | новый StreamAccountService.DeleteAccount; SecurityService.SetObjectPermissions | Удалить учётку и её streamGrants каскадом. | доработка NativeBL | Каскад и CAS. | Учётка и гранты исчезают; повторное удаление — 404; чужие гранты сохраняются. | `/home/roman/Work/consolem/api/openapi.json:16621` |
| `resetStreamAccountPassword` | `POST /stream-accounts/{name}/password` | новый StreamAccountService.ResetPassword | Сгенерировать новый пароль, вернуть один раз no-store; старый отозвать. | доработка NativeBL | Новый RPC; операция намеренно не идемпотентна. | Новый пароль работает сразу, старый отклоняется; ответ не журналируется; повтор создаёт новый секрет явно. | `/home/roman/Work/consolem/api/openapi.json:16671` |
| `listArchiveWatches` | `GET /archive-watches` | новый ArchiveWatchService.ListWatches | Прочитать постоянные задачи обхода и курсоры, отдельно от конечных сканов. | доработка NativeBL | Нужен долговечный обход; ExecuteQueryTyped конечен и не хранит watch. | through/overrunSec не меняют version; состояние после перезапуска сохраняется. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/VMDA.proto:66`<br>`/home/roman/Work/consolem/api/openapi.json:16770` |
| `createArchiveWatch` | `POST /archive-watches` | новый ArchiveWatchService.CreateWatch | Создать одну задачу на камеру и вид с mask/params/keep и встроенным источником. | доработка NativeBL | Новый долговечный runtime контракт. | Вторая такая же — 422; keep=hits пишет находки в archiveId; запуск после перезапуска продолжается. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/Query.proto:190`<br>`/home/roman/Work/consolem/api/openapi.json:16899` |
| `patchArchiveWatch` | `PATCH /archive-watches/{id}` | новый ArchiveWatchService.UpdateWatch + CAS | Обновить enabled/keep/mask/params по If-Match без смены deviceId/detectorKind. | доработка NativeBL | CAS и версии. | Stale версия — 412; курсор не сбрасывается без причины; новая маска применяется. | `/home/roman/Work/consolem/api/openapi.json:16991` |
| `deleteArchiveWatch` | `DELETE /archive-watches/{id}` | новый ArchiveWatchService.DeleteWatch | Остановить и удалить watch по If-Match, сохранив уже записанные находки. | доработка NativeBL | Новый RPC. | Задача исчезает; события в архиве остаются; повтор — 404. | `/home/roman/Work/consolem/api/openapi.json:16770` |
| `listArchiveScans` | `GET /archive-scans` | VMDAService.ExecuteQueryTyped + журнал сканов бакенда | Читать задачи и результаты ExecuteQueryResponse: intervals, progress, origin и ошибки. | состояние бакенда | — | result end/covered/asked/events/partial соответствуют ответу; задачи переживают перезапуск бакенда. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/VMDA.proto:37`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/VMDA.proto:48` |
| `createArchiveScan` | `POST /archive-scans` | VMDAService.EnumerateSchemes; VMDAService.ExecuteQueryTyped + расширение QueryDescription | Преобразовать detectorKind/mask/params в typed query, вернуть 201 и следить за конечным результатом. | доработка NativeBL | Расширить QueryDescription для необъявленных видов и критериев alarms/labels/params. | Все объявленные detectorKinds имеют проекцию или явное расширение; covered и partial не имитируются. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/Query.proto:190`<br>`/home/roman/Work/consolem/api/openapi.json:17214` |
| `deleteArchiveScan` | `DELETE /archive-scans/{id}` | VMDAService.Cleanup + журнал сканов | Отменить выполнение Cleanup и удалить запись/результат по правилам стенда. | состояние бакенда | — | Идущий скан прекращается; результат удаляется; повторное удаление — 404. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/VMDA.proto:55`<br>`/home/roman/Work/consolem/api/openapi.json:17116` |
| `listRulePrompts` | `GET /rule-prompts` | новый LogicService.ListMacroPrompts | Прочитать ожидающие ask/escalate сроки, роли и canAnswer текущего пользователя. | доработка NativeBL | Нужен runtime API вопросов; конфигурационный MacroConfig их не хранит. | Вопрос создаётся при waiting; logOnly не создаёт prompt; canAnswer соответствует роли. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:766`<br>`/home/roman/Work/consolem/api/openapi.json:17453` |
| `answerRulePrompt` | `POST /rule-prompts/{promptId}/answer` | новый LogicService.AnswerMacroPrompt + DomainNotifier | Атомарно принять первый ответ роли и продолжить запуск; вернуть 202 и prompt.closed позже. | доработка NativeBL | Новый runtime RPC и событие. | Первый ответ побеждает; повтор — 409; expired/stopped — NOT_RUNNABLE; ack закрывает эскалацию. | `/home/roman/Work/consolem/api/openapi.json:17528` |
| `getTreeChildren` | `GET /tree/children` | ConfigurationService.ListUnitsStream; GroupManager.ListGroups; DomainService.ListCameras; DomainService.ListArchives | Собрать узлы layouts из Unit, групп и предметных проекций; курсор сохраняет место и порядок. | без доработок | — | Каждый layout возвращает правильные kind/parentId/hasChildren; пустые страницы допустимы. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:154`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:17`<br>`/home/roman/Work/consolem/api/openapi.json:17697` |
| `getTreePaths` | `GET /tree/paths` | ConfigurationService.ListUnitsStream; GroupManager.ListGroups; DomainService.ListCameras | Построить цепочки родителей для ids; камера в нескольких папках даёт несколько chains. | без доработок | — | Все chains ведут от корня; невидимые ids пропускаются; ссылки не меняются между вызовами. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:17`<br>`/home/roman/Work/consolem/api/openapi.json:17742` |
| `setFolderDevices` | `POST /folders/{folderId}/devices` | GroupManager.SetObjectsMembership + expected_group_etag | Применить add/remove поэлементно с сохранением скрытых членов и вернуть Folder. | доработка NativeBL | CAS и атомарность набора изменений; текущий RPC возвращает failed по элементам. | Состав меняется без потери скрытых; ошибка элемента сообщается; повтор не дублирует членство. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:34`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/GroupManager.cpp:334` |
| `listAccessUsers` | `GET /access/users` | SecurityService.ListUsers + журнал Access | Преобразовать User/UserAssignment в AccessUser с пагинацией и q. | без доработок | — | Роли, сроки, hasPassword и email соответствуют правам читателя; пароли отсутствуют. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/User.proto:1`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:340` |
| `listAccessGroups` | `GET /access/groups` | новая модель UserGroup в SecurityService; SecurityService.ListLDAPServers + журнал Access | Читать отдельные группы пользователей и назначения ролей, source LDAP при наличии; не подменять группу ролью. | доработка NativeBL | Добавить UserGroup и операции чтения/изменения в SecurityService. | memberIds и roleIds согласованы со снимком; source не выдумывается для локальных групп. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/LDAP.proto:72`<br>`/home/roman/Work/consolem/api/openapi.json:9641` |
| `listAccessHistory` | `GET /access/history` | EventHistoryService.ReadEvents (AuditEvent) + журнал бакенда | Преобразовать AuditEvent пользователей/ролей в AccessHistoryEntry с курсором. | состояние бакенда | — | actor/time/text соответствуют событию; pagination не дублирует; история apply содержит изменения. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:220`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/EventHistory.proto:206` |
| `listAccessCellHistory` | `GET /access/cell-history` | журнал изменений ячеек бакенда + EventHistoryService.ReadEvents | Вернуть AccessCellEntry для показанных применений; системные записи помечать отдельно. | состояние бакенда | — | Каждый apply создаёт ожидаемые cellHistory; время и автор совпадают; тексты без секретов. | `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.8-backend.norms.md:227` |
| `listRoleObjects` | `GET /access/roles/{roleId}/objects` | SecurityService.ListObjectPermissions; SecurityService.ListMacrosPermissionsPaged | Собрать objectId и levels роли с курсором native page tokens. | без доработок | — | objectAccessCount равен числу уникальных записей; macro:<id> и vw:<id> не теряются. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:187`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:210` |
| `putStreamWatch` | `PUT /stream/{clientId}/watch` | DomainNotifier.UpdateSubscription + реестр потоков бакенда | Заменить фильтры наблюдения только у своего clientId; ids ограничить watchMax. | состояние бакенда | — | Чужой/другой экземпляр clientId — 404; устройства фильтруются с детьми; новый список не вызывает всплеск. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Notification.proto:134`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/NativeBL/DomainNotificationService.cpp:418` |
| `getScenarios` | `GET /domains/{domainId}/scenarios` | LogicService.ListMacros + фильтр сценариев и журнал версий | Преобразовать помеченные MacroConfig в ScenarioDoc с version документа. | доработка NativeBL | CAS и типовая пометка сценариев между камерами. | Все Scenario поля читаются; version меняется при правке любого сценария; нет смешения с Rule. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto:801`<br>`/home/roman/Work/consolem/api/openapi.json:18136` |
| `putScenarios` | `PUT /domains/{domainId}/scenarios` | LogicService.ChangeMacros + expected_macro_etag; DomainService.ListCameras | Разобрать ScenarioDoc целиком в помеченные макросы; сверить одну версию документа и deviceId/member. | доработка NativeBL | CAS и атомарная замена всего документа. | stale If-Match — 412; member/ref соответствует deviceId; весь документ заменяется без потерь. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:103`<br>`/home/roman/Work/consolem/api/openapi.json:18157` |
| `getScenariosStatus` | `GET /domains/{domainId}/scenarios/status` | новый LogicService.GetScenarioStatus + EventHistoryService.ReadEvents | Собрать последние phase/reason/since/outcomes/holding/decidedWithout по исполнителям сценариев. | доработка NativeBL | Нужен runtime API статусов; событий журнала недостаточно для полного снимка. | Отсутствие исполнителя не выдаётся за watching; кластер без ответа не содержит выдуманных статусов. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:1207`<br>`/home/roman/Work/consolem/api/openapi.json:18172` |
| `listRelays` | `GET /domains/{domainId}/relays` | новый TopologyService.ListRelays | Прочитать ретрансляторы домена и состав members из владельца маршрутизации. | доработка NativeBL | Опубликованного RPC топологии ретрансляторов нет; нужен новый контракт. | Имена и members соответствуют фактической топологии; пустой список не создаёт заглушек. | `/home/roman/Work/consolem/api/openapi.json:18241` |
| `getRelay` | `GET /domains/{domainId}/relays/{name}` | новый TopologyService.GetRelay | Вернуть один ретранслятор по имени с полным списком members. | доработка NativeBL | Новый RPC. | Состав совпадает с listRelays; неизвестное имя — 404. | `/home/roman/Work/consolem/api/openapi.json:18253` |
| `putRecordingTarget` | `PUT /devices/{deviceId}/recording-target` | ConfigurationService.ChangeConfig + expected_config_etags; DomainService.BatchGetCameras | Изменить archive/placement binding камеры и copies; null снимает назначение; вернуть Device. | доработка NativeBL | CAS размещения и связанной записи. | Приёмник и copies читаются тем же смыслом; stale версия — 412; ссылки не теряются. | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:132`<br>`/home/roman/Work/consolem/api/openapi.json:18273` |
| `testReset` | `POST /test/reset` | TEST: только стенд NGP + fixture loader | Загрузить выделенный стенд, сбросить операции/SSE/версии и применить fixturePatch/actAs; продуктовый NativeBL не вызывать. | тестовый стенд | — | Сброс восстанавливает эталон, test.reset отправляется; вне стенда — TEST_SUPPORT_OFF. | `/home/roman/Work/consolem/api/openapi.json:5285`<br>`/home/roman/Work/consolem/api/BACKEND.md:291` |
| `testClock` | `POST /test/clock` | TEST: виртуальные часы стенда | Сдвинуть часы и выполнить наступившие операции/поиск/формат/LDAP в их порядке; real clock — TEST_SUPPORT_OFF. | тестовый стенд | — | Сдвиг ровно на advanceSec; fired перечисляет сработавшее; реальные часы не меняются. | `/home/roman/Work/consolem/api/openapi.json:5326`<br>`/home/roman/Work/consolem/api/BACKEND.md:296` |
| `testEvent` | `POST /test/events` | TEST: генератор событий стенда + ExternalDetectorService при необходимости | Имитировать device.signal/fault/found/lost/parent и scenario.outcome без изменения version наблюдений. | тестовый стенд | — | Событие меняет только наблюдение и отправляет SSE; version сохранённой записи не растёт. | `/home/roman/Work/consolem/api/openapi.json:5367`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/detectors/ExternalDetectorService.proto:11` |
| `testStreamElsewhere` | `POST /test/stream-elsewhere` | TEST: реестр потоков второго экземпляра | Пометить текущие потоки чужими для PUT watch; новые потоки работают обычно. | тестовый стенд | — | Старый clientId получает 404 и переподключается с watch; новый clientId получает 200. | `/home/roman/Work/consolem/api/openapi.json:7332`<br>`/home/roman/Work/consolem/api/BACKEND.md:297` |


## 7. Полевое сопоставление структур

| Схема | Источник NativeBL | Преобразование, включая вложенные структуры | Способ | Поля и признаки | Доказательства |
|---|---|---|---|---|---|
| `Problem` | gRPC Status; config.DetailedConfigurationError; failed отдельных RPC | code выбирать по статусу и предметной ошибке; message без секретов; field — JSON Pointer внешней схемы; params — машинные детали; current — полная запись при 412. | без доработок | /code (required); /message (required); /field; /params; /current | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/Errors.proto:15`<br>`/home/roman/Work/consolem/api/openapi.json:7376` |
| `Me` | SecurityService.GetRestrictedConfig.current_user; DomainService.GetHostTimeZone | userId — стабильный UUID login; login/name — из current_user; serverTime — UTC сервера бакенда; timezone — смещение узла. | без доработок | /userId (required); /login (required); /name (required); /serverTime (required); /timezone (required) |  |
| `Domain` | DomainManager.Domain; DomainService.ListCameras; журнал версий | id — UUID domain.name; name/display_name — из Domain; online — связь с доменом; stateSummary — по видимым камерам; version — из журнала. | состояние бакенда | /id (required); /name (required); /license (required); /online (required); /version (required); /stateSummary |  |
| `ServerTelemetry` | DomainService.GetHostPlatformInfo.additional_info; UnitDescriptor.traits | Заполнять только подтверждённые CPU/memory/network метрики; при отсутствии метрики поле отсутствует, а не равно нулю. | без доработок | /cpu; /ram; /net; /disk |  |
| `Gpu` | UnitDescriptor.traits; DomainService.GetHostPlatformInfo.additional_info | model/count брать из описания GPU узла; отсутствие GPU означает null/пустой список по родительской схеме. | без доработок | /model (required); /memoryBytes (required); /load (required) |  |
| `ServerDisk` | ConfigurationService.UnitDescriptor; ArchiveService.VolumeState | disk — путь/идентификатор тома; sizeBytes — capacity_bytes; system — признак системного раздела из свойств Unit. | без доработок | /disk (required); /sizeBytes (required); /system (required) |  |
| `Server` | DomainManager.Node; events.HostStatus; ConfigurationService.UnitDescriptor | id — UUID node.name; class по членству; online из HostStatus; domainId — домен узла; labels/network/disks — из Unit и VolumeState; version — config_etag и журнал. | без доработок | /id (required); /name (required); /ip (required); /port (required); /role (required, enum="primary"/"node"/"standby"); /domainId (required); /allocated (required); /online (required); /telemetry (required); /gpu (required); /disks (required); /version (required); /netmask; /gateway; /dns; /labels; /class (readOnly, enum="server"/"camera"); /fingerprint |  |
| `ExtraArchive` | domain.ArchiveBinding; domain.StorageSource; свойства записи Unit | archiveId — archive binding; recordMode — permanent/replica/backup по binding и конфигурации; stream — media_source; replicaFrom — origin_storage; observed lag/state/reason — из состояния binding; readOnly — serverWide. | без доработок | /archiveId (required); /recordMode; /stream; /labels; /state; /reason; /readOnly; /replicaFrom; /replicaLagSec; /retentionDays; /minDepthDays |  |
| `RecordMode` | ArchiveBinding и свойства записи Unit | none — нет записи; always — постоянная; motion — по событию; sched — по timezone; replica — has_replica_sources; backup — режим failover. | без доработок | скалярное значение |  |
| `EventWord` | Domain.TextSource; Domain.OverlayTextSettings | word/color — из исходного текстового источника; порядок слов сохранять; пустой список не заменять null. | без доработок | /msg (required); /color; /bg |  |
| `Device` | ConfigurationService.UnitDescriptor; Domain.Camera/CommonDevice/Component/AcfaComponent; GroupManager.Membership | type — по Unit.type и предметному варианту; id — UUID uid; parent/domain/server/archive/streams/detectors — по access_point и Unit tree; config — properties; online/fault — is_activated/enabled и события; version — config_etag всех частей; folderIds — membership; writeOnly password не возвращать. | без доработок | /id (required); /type (required); /subtype (enum="nvr"/"io"/"sip"/"mic"); /parentId (required); /domainId (required); /serverId; /name (required); /short; /identifier; /ip; /port; /mac; /vendor; /model; /login; /hasPassword; /online (required); /enabled (required); /fault (enum="auth"/"conn"/"drv"); /licenseExceeded; /archiveId; /recordMode; /stream; /extraArchives; /recordDetectorIds; /preRecordSec; /videoChannel; /channel; /lat; /lon; /azimuth; /detectorKind (enum="motion"/"linecross"/"abandoned"/"disappeared"/"crowd"/"lpr"/"other"); /sensitivity; /builtin; /sizeBytes; /cameraId; /words; /mode (enum="axxonnet"/"smtp"); /smtp; /ssl; /from; /to; /gateway; /path; /format; /firmware; /codec; /res; /fps; /norm (enum="open"/"closed"); /version (required); /rtspUrl; /disabledByRuleId; /disabledByRuleAt; /armed; /overlayDelayMs; /overlayDurationSec; /derived; /streams; /resOptions; /detectorOptions; /template; /zone; /params; /ptz; /presets; /faultText; /unitOptions; /operations; /properties; /labels; /alarmKinds; /recordState; /recordReason; /replicaFrom; /replicaLagSec; /writableFields; /retentionDays; /minDepthDays; /recordScheduleId; /audioDeviceId; /presetMax; /archiveJobs (readOnly); /folderIds; /recordingTarget; /direct | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:318`<br>`/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:27` |
| `Folder` | GroupManager.Group; Membership | id — group_id; name/description/parent — одноимённые поля; domainId — домен группы; deviceIds в этой схеме отсутствуют и читаются отдельной операцией; version — из журнала. | состояние бакенда | /id (required); /name (required); /domainId (required); /parentId (required); /version (required) |  |
| `Archive` | Domain.Archive; ConfigurationService.UnitDescriptor; ArchiveService.VolumeState | id — access_point; kind/storage/provider/serverId — тип и владелец Unit; retentionDays/recordMode/encrypted/admits — свойства; firstVolume только при создании; version — config_etag и зависимые записи. | без доработок | /id (required); /name (required); /kind (required); /storage (required, enum="block"/"object"); /encrypted (required); /retentionDays (required); /provider (required); /serverId (required); /domainId (required); /version (required); /recordMode (enum="always"/"backup"); /admits (required) |  |
| `Volume` | ConfigurationService.UnitDescriptor ArchiveVolume; ArchiveService.VolumeState | id/archiveId — uid и родитель; disk/sizeBytes — путь и capacity; usedPercent — used/capacity с защитой от нуля; enabled/state/shrinkPending/online — VolumeState и Unit; keyId/secret — только hasSecret; version — config_etag. | без доработок | /id (required); /archiveId (required); /name (required); /disk (required); /sizeBytes (required); /usedPercent (required); /state (required, enum="ready"/"format"/"open"/"off"/"maint"/"broken"/"unfmt"/"error"); /online (required); /mode (enum="part"/"file"/"dir"); /dir; /file; /login; /hasPassword; /bucket; /region; /path; /keyId; /hasSecret; /host; /port; /proto (enum="http"/"https"); /endpoint; /style (enum="path"/"vhost"); /account; /version (required); /enabled; /shrinkPendingBytes |  |
| `RuleTrigger` | logic.MacroCondition | source/kind/target/match — из типизированного condition; Unit/GroupCondition сохраняет include/exclude/fromEvent; допустимые match кодируются по типу события, а не строкой. | без доработок | /source (required); /kind (required); /target (required); /match (required) |  |
| `RuleAction` | logic.Action; logic.MacroActionRule | source/action/target и параметры — из oneof Action; задержки/ветви — из MacroActionRule и MacroWaitRule; неизвестный внешний тип не сериализовать молча. | без доработок | /source (required, enum="vms"/"rec"/"det"/"alarm"/"client"/"ntf"/"net"/"rule"); /action (required); /target; /preset; /duration (enum="min"/"event"); /minutes; /afterSec; /archive; /priority (enum="normal"/"high"); /text; /layoutId; /roleId; /monitorId; /to; /subject; /body; /chat; /port; /state; /pulseMs; /method (enum="GET"/"POST"); /url; /ruleId; /operation; /beforeSec; /detectorKind; /params |  |
| `Rule` | logic.MacroConfig + журнал истории и отметок | id/name/enabled — MacroConfig; start/mode — MacroMode; triggers — conditions; steps — rules; runAsRoleId — user_role; serverId/labels/mute/order — отметки; created/changed — журнал; version — новая при каждой правке. | состояние бакенда | /id (required); /name (required); /enabled (required); /logOnly (required); /logOnlySince (required); /start (required, enum="event"/"schedule"/"manual"); /runMode (required, enum="always"/"manual"); /operatorMenu (required); /ratePerMinute (required); /windowSec (required); /runAt (required); /repeat (required, enum="skip"/"restart"/"queue"); /triggers (required); /conditions (required); /steps (required); /owner (required); /purpose (required); /serverId (required); /runAsRoleId (required); /allowChain (required); /createdAt (required); /createdBy (required); /changedAt (required); /changedBy (required); /mute (required); /order (required); /version (required); /labels; /validForSec; /status |  |
| `RuleFire` | events.MacroEvent и связанные события истории | id/ruleId/at/by/result/logOnly — из MacroEvent; sourceDeviceIds/events/checks/steps — из деталей запуска; waiting — по открытому prompt; correlation client_id — при ручном запуске. | состояние бакенда | /id (required); /ruleId (required); /at (required); /by (required, enum="event"/"sched"/"manual"/"test"); /logOnly (required); /sourceDeviceIds (required); /events (required); /checks (required); /steps (required); /result (required, enum="ok"/"part"/"fail"/"skip"/"watch"/"waiting") |  |
| `DiscoveryCandidate` | discovery.DeviceDescription | id — UUID от node+ip+mac+driver; type — из categories; name — vendor model или driver; ip/port/mac/vendor/model/support — одноимённые поля; login/password не возвращать. | без доработок | /id (required); /type (required); /name (required); /ip (required); /port (required); /mac (required); /vendor (required); /model (required); /support (required, enum="ok"/"manual"/"bad"); /login; /password |  |
| `Discovery` | DiscoveryService.GetNodeDiscoveryProgress + журнал последнего поиска | domainId — выбранный домен; state/progress — state/promille; startedAt/finishedAt — время начала и finished_time; candidates — DeviceDescription с постраничным курсором. | состояние бакенда | /domainId (required); /state (required, enum="idle"/"searching"/"done"/"stopped"); /progress (required); /startedAt; /finishedAt; /candidates (required); /nextCursor; /total |  |
| `RoleGlobal` | security.GlobalPermissions; GroupsPermissions; ObjectsPermissions | feat/dCam/dArch/ur — из разрешённых feature и уровней; unr — unrestricted_access; специальные карты/ограничения — только при наличии соответствующего права; неослаблять вычисленный доступ. | без доработок | /unr (required); /feat (required); /ur (required, enum="NO"/"DEV"/"ALL"); /map (required); /alert (required); /bm (required); /depth (required); /restr (required); /dCam; /dTel; /dArch; /dMic; /dSpk; /dSens; /dRelay; /dPos; /dMacro; /dAcfa; /dVw; /dPlug |  |
| `Role` | security.Role + все семейства permissions | id/name/comment — Role; global — GlobalPermissions; folderAccess — GroupsPermissions; objectAccess — ObjectsPermissions и Macros; loginSchedule/supervision — Policies при наличии. | без доработок | /id (required); /name (required); /comment (required); /loginSchedule (required); /supervision (required); /global (required); /folderAccess (required); /objectAccess (required); /spread |  |
| `AccessUser` | security.User; UserAssignment; LDAPServer | id/login/name/email/enabled/expires — User; roleIds/roleUntil — назначения; hasPassword — факт наличия без значения; catalogId — LDAP; passwordByAdmin — из аудита/политики; password не возвращать. | без доработок | /id (required); /login (required); /name (required); /email (required); /enabled (required); /roleIds (required); /roleUntil (required); /lastLoginDate (required); /expiresDate (required); /createdDate; /webSessions (required); /mobileSessions (required); /catalogId (required); /syncedGroupId; /hasPassword (required); /passwordByAdmin |  |
| `UserGroup` | Новая SecurityService.UserGroup; LDAP group | id/name/comment — отдельная группа, а не Role; memberIds — пользователи с назначением; roleIds/rolesUntil — назначения ролей; source — LDAP или null; version — SecurityConfig. | доработка NativeBL | /id (required); /name (required); /comment (required); /roleIds (required); /rolesUntil (required); /memberIds (required); /source (required) | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/LDAP.proto:72`<br>`/home/roman/Work/consolem/api/openapi.json:9641` |
| `CatalogEntry` | SecurityService.SearchLDAP2/SearchLDAPGroups entries | dn/login/name — атрибуты записи; enabled — из состояния каталога; syncedGroupId — связь с локальной группой. | без доработок | /dn (required); /name (required); /kind (required, enum="group"/"ou"); /logins (required) |  |
| `Catalog` | security.LDAPServer; LDAPSynchronization(State) | id/name — LDAPServer; status/lastSyncAt/message — состояние синхронизации; entries — найденные записи; version — журнал. | без доработок | /id (required); /name (required); /host (required); /port (required); /ssl (required); /bindDn (required); /hasPassword (required); /baseDn (required); /filter (required); /loginAttr (required); /nameAttr (required); /importOthers (required); /schedule (required); /status (required, enum="ok"/"err"/"run"/"never"); /lastSyncAt (required); /nextSyncAt (required); /durationSec (required); /message (required); /entries (required) |  |
| `AccessHistoryEntry` | events.AuditEvent + журнал apply | id/at/actor — событие и автор; text — структурированное описание изменения; roleId — связанная роль при наличии; без секретов. | состояние бакенда | /id (required); /at (required); /actor (required); /text (required); /roleId; /roleIds; /userId; /groupId |  |
| `Access` | SecurityService ListRoles/ListUsers/UserGroup/permissions/LDAP + журнал | version — общая для ролей, пользователей, отдельных групп, каталогов и streamGrants; roles — RoleRow; catalogs — LDAP; пользователи/группы/истории читаются своими операциями. | доработка NativeBL | /version (required); /roles (required); /catalogs (required); /streamGrants |  |
| `Settings` | TimeZoneManager.NTP/current timezone; PasswordPolicy; LogicService config; DomainSettingsService | version — составная версия снимка; ntp.* — NTP/TimeZone; sec.* — политики; events/alarms retention — Logic/DomainSettings; mail.* и alarms.domain — по решению владельца. | открытый вопрос | /version (required); /values (required) | `/home/roman/Work/consolem/api/openapi.json:9986` |
| `License` | LicenseService constraints и leases | kind — feature cameras/acfa; used — acquired.count суммарно по узлам; total — constraints.count; ошибки узлов не превращать в нулевые значения. | без доработок | /kind (required, enum="cameras"/"acfa"); /used (required); /total (required) |  |
| `JournalEvent` | events.Event; events.TextEvent | id — идентификатор события; at — creation time; occurredAt — event time; category — audit/alarm/info; source/kind/fields/deviceId — тело и subjects; text — локализация без потери машинного kind. | состояние бакенда | /id (required); /at (required); /category (required, enum="audit"/"alarm"/"info"); /text (required); /occurredAt; /deviceId; /source; /kind; /fields |  |
| `Reference` | DevicesCatalog; AcfaService.ListUnitTypes; LogicService; статические и версионируемые таблицы адаптера | Все каталоги собрать из драйверов, типов Unit и проверенных таблиц преобразования; capabilities рассчитать по фактической карте операций и поддерживаемым полям. | без доработок | /deviceModels (required); /deviceKinds (required); /ipServerSubtypes (required); /serviceTypes (required); /supportLevels (required); /detectorKinds (required); /recordModes (required); /archiveKinds (required); /storageTypes (required); /cloudProviders (required); /volumeStates (required); /deviceParams (required); /ruleTriggers (required); /ruleActions (required); /access (required); /limits (required); /capabilities (required); /ruleConditions (required); /ruleControls (required); /layouts (required); /monitors (required); /serverLabels; /eventKinds; /ruleStarts (required); /ruleTargets (required); /ruleCrossDomainActions; /scenarioKinds | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/DevicesCatalog.proto:100`<br>`/home/roman/Work/consolem/api/openapi.json:10134` |
| `DeviceType` | ConfigurationService.Unit.type и предметные варианты | camera/ipsrv/det/... — известные типы Unit; acfa* — AcfaComponent.object_type; export/email/sms только при наличии реализации; неизвестный тип не отображать молча на camera. | без доработок | скалярное значение |  |
| `Feature` | Вычисленные возможности проекций | serverRoles/serverNetwork/archiveEncryption/assist/streamGrants и access* объявлять только при полной поддержке полей и поведения. | без доработок | скалярное значение |  |
| `Capabilities` | Карта операций и полей проекта | operations — все реализованные operationId; deviceTypes/found/unitTypes — фактические Unit types; writableFields — фактически обратимые DevicePatch поля; features — только полностью поддержанные. | без доработок | /operations (required); /deviceTypes (required); /features (required); /foundDeviceTypes; /unitTypes; /writableFields |  |
| `StreamMessage` | DomainNotifier events + журнал операций/discovery/SSE | id — монотонный внешний курсор; type — entity/operation/discovery/prompt/tree/stream; at — время источника; kind/entityId/version/payload — по проекции; replay сохраняет исходные at/id. | состояние бакенда | /id (required); /type (required, enum="stream.reset"/"entity.created"/"entity.changed"/"entity.deleted"/"test.reset"/"operation.progress"/"operation.finished"/"discovery.progress"/"discovery.finished"/"prompt.opened"/"prompt.closed"/"stream.hello"/"tree.changed"); /at (required); /kind (enum="domain"/"server"/"device"/"folder"/"archive"/"volume"/"rule"/"access"/"settings"/"operation"/"discovery"/"ruleFire"/"schedule"/"dayGroup"/"modes"/"objectMode"/"maintenanceWindow"/"streamAccounts"/"archiveWatch"/"archiveScan"/"rulePrompt"/"scenarios"); /entityId; /version; /payload; /clientId; /layout (enum="folders"/"servers"/"archives"/"detectors"); /parentIds |  |
| `TestResetRequest` | Тестовый fixture loader | fixture/fixturePatch/freezeClock/actAs применяются только к выделенному стенду. | тестовый стенд | /fixture (required, enum="demo"/"one-domain"); /fixturePatch; /freezeClock; /actAs |  |
| `TestResetResponse` | Реестр fixture стенда | Вернуть имя загруженного fixture и serverTime остановленных часов. | тестовый стенд | /fixture (required); /now (required); /frozen (required) |  |
| `TestClockRequest` | Виртуальные часы стенда | advanceSec — целый неотрицательный сдвиг; отрицательное — 422. | тестовый стенд | /advanceSec (required) |  |
| `TestClockResponse` | Планировщик стенда | serverTime — новые часы; fired — фактически наступившие действия в хронологическом порядке. | тестовый стенд | /now (required); /fired (required) |  |
| `TestEventRequest` | Генератор событий стенда | type определяет вариант device/scenario; поля проецируются на наблюдение, не на сохранённую конфигурацию. | тестовый стенд | /type (required, enum="device.signal"/"device.fault"/"device.found"/"device.lost"/"device.parent"/"io.input"/"scenario.outcome"/"domain.link"); /deviceId; /online; /fault (enum="auth"/"conn"/"drv"); /found; /parentId; /value (enum="active"/"normal"); /domainId; /name; /status |  |
| `TestEventResponse` | Реестр событий стенда | accepted=true только после принятия генератором; ошибки генерации — Problem. | тестовый стенд | /applied (required); /deviceId |  |
| `DevicePatch` | ConfigurationService.Unit.properties + связанные сущности | Разбирать только явно переданные поля; null снимает nullable свойство; отсутствие не меняет значение; readOnly отклоняется; password/secret — writeOnly; итог читается Device. | доработка NativeBL | /archiveId; /azimuth; /builtin; /cameraId; /channel; /codec; /configMode; /detectorKind; /enabled; /extraArchives; /firmware; /format; /fps; /from; /gateway; /identifier; /ip; /lat; /login; /lon; /mac; /mode; /model; /name; /norm; /password; /path; /port; /preRecordSec; /recordDetectorIds; /recordMode; /res; /rtspUrl; /sensitivity; /serverId; /short; /smtp; /ssl; /stream; /subtype; /templateId; /to; /vendor; /videoChannel; /words; /overlayDelayMs; /overlayDurationSec; /zone; /params; /properties; /labels; /alarmKinds; /replicaFrom; /sizeBytes; /retentionDays; /minDepthDays; /recordScheduleId; /audioDeviceId; /confirmShrinkBytes |  |
| `OperationItemRequest` | План шага бакенда | targetId связывает с объектом; set/folderIds/create — ровно один вариант; секреты выделяются отдельно и не сохраняются в теле шага. | состояние бакенда | /targetId (required); /set; /folderIds; /create |  |
| `OperationRequest` | Долговечный план операции | idempotencyKey — ключ пользователя+операции+тела; items — упорядоченные шаги; expectedVersions сверяются до первого изменения. | состояние бакенда | /idempotencyKey (required); /items (required); /expectedVersions (required) |  |
| `OperationItem` | Запись шага в журнале | index/targetId/state/code/version/createdId/params — фактический исход; version выдаётся только последнему ok корня. | состояние бакенда | /index (required); /targetId (required); /state (required, enum="wait"/"run"/"ok"/"fail"/"cancel"); /code (required); /version; /createdId; /params |  |
| `Operation` | Долговечная запись операции | id/state/counters/timestamps/items — журнал; retryOf/revertOf/redoOf/single/revertible/redoable — связи и верх соответствующей стопки. | состояние бакенда | /id (required); /state (required, enum="running"/"paused"/"done"); /createdAt (required); /finishedAt (required); /revertOf (required); /retryOf (required); /total (required); /done (required); /ok (required); /failed (required); /cancelled (required); /items (required); /single (required); /revertible (required); /redoOf (required); /redoable (required) |  |
| `ProblemCode` | Таблица отображения ошибок адаптера | UNAUTHENTICATED→UNAUTHORIZED; PERMISSION_DENIED→PERMISSION_DENIED; NOT_FOUND→NOT_FOUND; INVALID_ARGUMENT→VALIDATION_FAILED; FAILED_PRECONDITION→BUSY/VERSION_MISMATCH по контексту; UNAVAILABLE→UPSTREAM_UNAVAILABLE; остальные — по предметному коду, без выдумывания. | без доработок | скалярное значение |  |
| `ServerPatch` | ConfigurationService.Unit.properties | name/labels и сетевые поля — частичная правка host; null только для nullable; version проверяется If-Match. | доработка NativeBL | /name; /ip; /port; /role (enum="primary"/"node"/"standby"); /netmask; /gateway; /dns; /labels |  |
| `DomainPatch` | Новый DomainManager.ConfigureDomain | name и лицензионные поля — частичная правка Domain; неизвестные поля запрещены; CAS. | открытый вопрос | /name; /license |  |
| `DomainCreate` | DomainManager.ProclaimDomain + ConfigureDomain | name обязателен; license — начальные параметры домена; идентификатор возвращает владелец. | открытый вопрос | /name (required) |  |
| `FolderPatch` | GroupManager.ChangeGroups.changed_groups_info | Только name; parent/deviceIds здесь не меняются; CAS. | доработка NativeBL | /name |  |
| `FolderCreate` | GroupManager.ChangeGroups.added_groups | name/domainId/parentId — новая Group и relation; UUID выдаёт сервер; CAS родителя. | доработка NativeBL | /name (required); /domainId (required); /parentId (required) |  |
| `ServerCreate` | Новый NodeProvisioningService.ProbeAndRegister | name/ip/port — адрес кандидата; остальные поля — начальные свойства host; fingerprint возвращает владелец. | открытый вопрос | /ip (required); /port (required); /domainId (required) |  |
| `ProbeRequest` | Новый NodeProvisioningService.Probe | items — список адресов и необязательных credentials; секреты только по TLS и не журналируются. | открытый вопрос | /targets (required) |  |
| `ProbeResult` | Результат NodeProvisioningService.Probe | items по одному на адрес: found/already/error, fingerprint и сведения узла; ошибка одного адреса не отменяет остальные. | открытый вопрос | /ip (required); /port (required); /status (required, enum="in-domain"/"found"/"dead"); /serverId (required); /domainId (required) |  |
| `AssignRequest` | DomainManager.AddNode/DropNode + журнал повторов | idempotencyKey — общий ключ пакета; items содержит id/version/allocated/fingerprint; порядок элементов сохраняется. | доработка NativeBL | /idempotencyKey (required); /items (required) |  |
| `AssignResult` | Результаты AddNode/DropNode и чтение узлов | done — Server после операции; failed — id, code, field; повтор возвращает тот же исходный смысл без повторного RPC. | доработка NativeBL | /done (required); /failed (required) |  |
| `VolumeCreate` | ConfigurationService.Unit added ArchiveVolume | disk/sizeBytes/address/enabled/keyId/secret — начальные свойства; name относится к Unit; секрет только записывается. | доработка NativeBL | /name (required); /disk (required); /sizeBytes (required); /mode (enum="part"/"file"/"dir"); /dir; /file; /login; /bucket; /region; /path; /keyId; /host; /port; /proto (enum="http"/"https"); /endpoint; /style (enum="path"/"vhost"); /account; /password; /secret |  |
| `VolumePatch` | ConfigurationService.Unit changed + ArchiveService.Resize | enabled/address/keyId/secret — свойства Unit; sizeBytes — Resize; confirmShrinkBytes обязателен при уменьшении и не сохраняется. | доработка NativeBL | /name; /disk; /sizeBytes; /mode; /dir; /file; /login; /bucket; /region; /path; /keyId; /host; /port; /proto; /endpoint; /style; /account; /password; /secret; /enabled; /confirmShrinkBytes |  |
| `ArchivePatch` | ConfigurationService.Unit changed MultimediaStorage | retentionDays/admits/recordMode/encrypted — свойства; null снимает recordMode; имя и kind не меняются без специального сценария. | доработка NativeBL | /name; /retentionDays; /encrypted; /storage (enum="block"/"object"); /recordMode; /admits |  |
| `ArchiveCreate` | ConfigurationService.Unit added MultimediaStorage + первый Volume | name/kind/serverId/retention/recordMode/encrypted/admits — Archive; firstVolume — вложенный ArchiveVolume; owner ровно один. | доработка NativeBL | /name (required); /kind (required); /storage (required, enum="block"/"object"); /encrypted (required); /retentionDays (required); /provider (required); /serverId (required); /domainId (required); /firstVolume (required); /recordMode (enum="always"/"backup"); /admits |  |
| `ArchiveCreated` | ChangeConfigResponse.added + повторное чтение | archive — собранный Archive; volumes — все созданные тома с реальными uid; никаких предсказанных id. | доработка NativeBL | /archive (required); /volumes (required) |  |
| `ArchiveCheckRequest` | ArchiveVolumeService.ProbeVolumeRequest | kind/address/keyId/secret/serverId — connection_params и node_name; secret только в защищённом теле. | без доработок | /kind (required); /provider (required); /volume (required) |  |
| `ArchiveCheckResult` | ArchiveVolumeService.ProbeVolumeResponse | ok — status_code OK; error — код и error_details; label/createTime/capacity/used/details — только при успешном чтении. | без доработок | /ok (required); /code (required) |  |
| `DeviceCreate` | ConfigurationService.BatchGetFactories + Unit added | Все свойства создания разбираются по factory; parentId/folderId/candidateId — связи; children — вложенные Unit; configMode/template — разовые правила; password writeOnly. | доработка NativeBL | /archiveId; /azimuth; /builtin; /cameraId; /channel; /children; /codec; /configMode (enum="current"/"default"/"template"); /detectorKind (enum="motion"/"linecross"/"abandoned"/"disappeared"/"crowd"/"lpr"/"other"); /enabled; /extraArchives; /firmware; /format; /fps; /from; /gateway; /identifier; /ip; /lat; /login; /lon; /mac; /mode (enum="axxonnet"/"smtp"); /model; /name (required); /norm (enum="open"/"closed"); /password; /path; /port; /preRecordSec; /recordDetectorIds; /recordMode; /res; /rtspUrl; /sensitivity; /serverId; /short; /sizeBytes; /smtp; /ssl; /stream; /subtype (enum="nvr"/"io"/"sip"/"mic"); /templateId; /to; /type (required); /vendor; /videoChannel; /words; /overlayDelayMs; /overlayDurationSec; /template; /zone; /params; /properties; /labels; /alarmKinds; /replicaFrom; /retentionDays; /minDepthDays; /recordScheduleId; /audioDeviceId |  |
| `DevicesCreateRequest` | Пакет создания устройств + память повторов | idempotencyKey — ключ пакета; items независимы по исходам, но порядок и ссылки между ними сохраняются. | доработка NativeBL | /idempotencyKey (required); /items (required) |  |
| `DevicesCreateResult` | Результаты ChangeConfig/GroupManager и повторное чтение | done — index, devices с дочерними, folders; failed — index, code, field; нет подмены отсутствующего устройства пустым объектом. | доработка NativeBL | /done (required); /failed (required) |  |
| `DevicesUpdateRequest` | Пакет DevicePatch + память повторов | idempotencyKey — ключ; каждый item содержит deviceId/version/set; expected version соответствует всей составной записи. | доработка NativeBL | /idempotencyKey (required); /items (required) |  |
| `DevicesUpdateResult` | Результаты поэлементной записи | done — Device; failed — deviceId, code, field; ошибка одного элемента не останавливает остальные. | доработка NativeBL | /done (required); /failed (required) |  |
| `DeviceProbeRequest` | DiscoveryService.ProbeRequest | ip/port/vendor — connection_info/brand; login/password не передавать в журнал; node выбирается по домену. | без доработок | /ip (required); /port (required); /vendor (required); /login; /password |  |
| `DeviceProbeResult` | DiscoveryService.ProbeResponse | model — model подходящего DeviceDescription или null, если модель не определена. | без доработок | /model (required) |  |
| `ObjectsDeleteRequest` | Пакет удаления разных видов + память повторов | idempotencyKey — ключ; items содержит id/version; вид определяется по пространству id, не по угадыванию. | доработка NativeBL | /idempotencyKey (required); /items (required) |  |
| `ObjectsDeleteResult` | Результаты каскадного удаления | done — id; failed — id, code; уже удалённый дочерний объект учитывается как done по правилам пакета. | доработка NativeBL | /done (required); /failed (required) |  |
| `RuleWrite` | logic.MacroConfig + журнал historyNote | Все поля содержимого заменяются как MacroConfig; historyNote restore/undo — отдельная операция журнала, а не поле MacroConfig. | доработка NativeBL | /name (required); /enabled (required); /logOnly (required); /logOnlySince (required); /start (required, enum="event"/"schedule"/"manual"); /runMode (required, enum="always"/"manual"); /operatorMenu (required); /ratePerMinute (required); /windowSec (required); /runAt (required); /repeat (required, enum="skip"/"restart"/"queue"); /triggers (required); /conditions (required); /steps (required); /owner (required); /purpose (required); /serverId (required); /runAsRoleId (required); /allowChain (required); /historyNote; /labels; /validForSec |  |
| `SettingsPatch` | Изменения NTP/TimeZone/Policies/Logic/DomainSettings | values — только переданные ключи; версия обязательна для всего снимка; mail.* и alarms.domain требуют решения владельца. | открытый вопрос | /values (required) |  |
| `AccessCellEntry` | Журнал apply и cellHistory | id/at/actor/text — запись конкретного изменения ячейки; roleId/objectId — связи; before/after без секретов. | состояние бакенда | /id (required); /at (required); /actor (required); /roleId (required); /key (required); /field (required); /from (required); /to (required) |  |
| `AccessHistoryWrite` | Пользовательские записи истории apply | items — тексты и roleId, время и автор назначаются сервером; значения валидируются и не содержат секретов. | состояние бакенда | /text (required); /roleId; /roleIds; /userId; /groupId |  |
| `AccessCellWrite` | Пользовательские записи cellHistory | text/objectId/roleId — назначение записи; at/actor серверные. | состояние бакенда | /roleId (required); /key (required); /field (required); /from (required); /to (required) |  |
| `AccessApplyRequest` | Diff Access + unified SecurityService CAS | version — снимок основания; dryRun — только проверка; changes — set/delete по kind/id; retryClusters — повтор только названных распространений; history/cellHistory — записи без секретов. | доработка NativeBL | /dryRun; /history (required); /cellHistory (required); /version (required); /changes (required); /retryClusters |  |
| `AccessApplyResult` | Результат атомарного apply и распространения | applied=false только dryRun; access — новый снимок после успеха; notApplied — отказы по кластерам/ролям; clusters — число затронутых. | доработка NativeBL | /applied (required); /access (required); /notApplied; /clusters |  |
| `CatalogSyncRequest` | SecurityService.StartLDAPSynchronization + журнал | idempotencyKey — ключ запуска; domainId/catalogId выбирают LDAP; результат — 202 и последующее состояние. | состояние бакенда | /groupId (required) |  |
| `RuleTarget` | logic.GroupCondition или одиночный target | include/exclude/gone/fromEvent — списки ссылок на Unit/Group/Node/Domain; удалённое сохраняется именем в gone, не живым id. | без доработок | /include (required); /exclude (required); /gone (required); /fromEvent (required) |  |
| `RuleCondition` | Дополнительные проверки ветвления logic.MacroRule | kind/value/target/scheduleId/modeIds — проверки состояния и timezone; условия не расширяют права автора. | без доработок | /kind (required, enum="time"/"mode"/"armed"/"recording"/"online"); /scheduleId; /modeIds; /target; /value |  |
| `RuleWait` | logic.MacroWaitRule/MacroTimeoutRule | control=wait; sec — timeout_ms преобразованный в секунды без потери диапазона. | без доработок | /control (required, enum="wait"); /sec (required) |  |
| `RuleWaitEvent` | logic.MacroWaitRule.event_rules/cancel_conditions | control=waitEvent; event — MacroCondition; sec — timeout; yes/no — ветви MacroRule. | без доработок | /control (required, enum="waitEvent"); /event (required); /sec (required); /yes (required); /no (required) |  |
| `RuleAsk` | Новый runtime MacroPrompt + соответствующее ожидание ветки | control=ask; text/roleId/sec/default/yes/no — вопрос и ветки; logOnly использует default по сроку без открытия prompt. | доработка NativeBL | /control (required, enum="ask"); /text (required); /roleId (required); /sec (required); /default (required, enum="yes"/"no"); /yes (required); /no (required) |  |
| `RuleEscalate` | Новый runtime эскалации + ветки MacroRule | control=escalate; levels с roleId/via/waitMin; stop=reset только при наличии конца события; до пяти уровней. | доработка NativeBL | /control (required, enum="escalate"); /levels (required); /stop (required, enum="ack"/"reset") |  |
| `RuleStep` | logic.MacroRule и action | anyOf выбирается по дискриминатору: action — RuleAction, wait — MacroWaitRule, waitEvent — event_rules, ask/escalate — runtime ожидание; вложенные yes/no сохраняют дерево. | доработка NativeBL | anyOf: 5 вариант(ов) |  |
| `RuleContent` | Содержимое logic.MacroConfig без служебных отметок | start/triggers/conditions/steps/runMode/operatorMenu/rate/window/runAt/repeat/allowChain/validForSec/serverId/labels/runAsRoleId — прямая типизированная проекция. | без доработок | /name (required); /enabled (required); /logOnly (required); /logOnlySince (required); /start (required, enum="event"/"schedule"/"manual"); /runMode (required, enum="always"/"manual"); /operatorMenu (required); /ratePerMinute (required); /windowSec (required); /runAt (required); /repeat (required, enum="skip"/"restart"/"queue"); /triggers (required); /conditions (required); /steps (required); /owner (required); /purpose (required); /serverId (required); /runAsRoleId (required); /allowChain (required); /labels; /validForSec |  |
| `RuleMute` | Отметка mute в журнале бакенда | since/until/by/reason — время и автор; истечение не меняет version и не создаёт новую историю. | состояние бакенда | /since (required); /until (required); /by (required); /reason (required) |  |
| `RuleCreate` | logic.MacroConfig added + первая история | Как RuleWrite, но id/createdAt/createdBy/version создаются сервером; order — следующий; historyNote=created. | доработка NativeBL | /name (required); /enabled (required); /logOnly (required); /logOnlySince (required); /start (required, enum="event"/"schedule"/"manual"); /runMode (required, enum="always"/"manual"); /operatorMenu (required); /ratePerMinute (required); /windowSec (required); /runAt (required); /repeat (required, enum="skip"/"restart"/"queue"); /triggers (required); /conditions (required); /steps (required); /owner (required); /purpose (required); /serverId (required); /runAsRoleId (required); /allowChain (required); /labels; /validForSec |  |
| `RuleMessage` | Кодированные причины трассы и проблемы правила | code — стабильная причина; params — машинные ссылки/значения без секретов и локализованного текста. | без доработок | /code (required); /params (required) |  |
| `RuleVersion` | Запись истории бакенда | id/ruleId/number/at/by/note — метаданные версии; rule — RuleContent снимка; undo удаляет последнюю отменённую версию. | состояние бакенда | /id (required); /ruleId (required); /number (required); /at (required); /by (required); /note (required); /rule (required) |  |
| `RulesUpdateRequest` | Пакет изменений MacroConfig и отметок | idempotencyKey — ключ; items содержит ruleId/version/set/historyNote; set допускает state/logOnly/mute. | доработка NativeBL | /idempotencyKey (required); /items (required) |  |
| `RulesUpdateResult` | Результаты поэлементного ChangeMacros | done — Rule; failed — ruleId, code, field; mute не создаёт историю; state/logOnly создаёт. | доработка NativeBL | /done (required); /failed (required) |  |
| `RulesReorderRequest` | Пакет отметок order | items содержит ruleId/version/order; все версии проверяются до атомарной смены порядка. | доработка NativeBL | /items (required) |  |
| `RuleRunRequest` | LogicService.LaunchMacroRequest + память запуска | idempotencyKey — ключ запуска; client_id связывает вызов с MacroEvent; повтор не создаёт новый запуск. | состояние бакенда | /idempotencyKey (required) |  |
| `RuleTestRequest` | Новый LogicService.TestMacroRequest | ruleId или draft, events/at/branches/log — вход симуляции; draft не сохраняется; log=true создаёт тестовую историю. | доработка NativeBL | /ruleId (required); /rule (required); /events (required); /at (required); /branches (required); /log (required) |  |
| `RuleRetryRequest` | Новый LogicService.RetryMacroRequest | idempotencyKey — ключ повтора; fireId обязателен; повторяются только failed шаги. | доработка NativeBL | /idempotencyKey (required) |  |
| `Schedule` | TimeZoneManager.TimeZone и TZInterval + расширения astro/overrides | id/name — TimeZone; kind/week/valid/cycle/dates/astro/overrides — TZInterval и добавленные модели; owner/builtin — владелец; version — config_etag. | доработка NativeBL | /id (required); /name (required); /kind (required, enum="always"/"never"/"week"/"cycle"/"dates"/"astro"); /week (required); /overrides (required); /valid (required); /cycle (required); /dates (required); /astro (required); /owner (required); /builtin (required); /version (required) | `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:22`<br>`/home/roman/Work/consolem/api/openapi.json:15192` |
| `ScheduleWrite` | TimeZoneManager.ChangeTimeZones added/modified zones+intervals | Все варианты расписания преобразуются в start/length/period; отсутствие и null не смешиваются; owner сохраняется. | доработка NativeBL | /name (required); /kind (required, enum="always"/"never"/"week"/"cycle"/"dates"/"astro"); /week (required); /overrides (required); /valid (required); /cycle (required); /dates (required); /astro (required); /owner (required) |  |
| `DayGroup` | Новая AutomationLibrary DayGroup | id/name — группа; rules — даты и типы особых дней; version — CAS. | доработка NativeBL | /id (required); /name (required); /rules (required); /version (required) |  |
| `DayGroupWrite` | Новый ChangeDayGroups | name/rules — создание или полная замена содержимого; id/version — по операции. | доработка NativeBL | /name (required); /rules (required) |  |
| `ObjectMode` | Новая AutomationLibrary ObjectMode | id/name/system/color — данные режима; scheduleId — связь с TimeZone или null. | доработка NativeBL | /id (required); /name (required); /scheduleId (required); /system (required, enum="service"/"night"/"weekend"/"work"/""); /color (required) |  |
| `Modes` | Новый GetModes | items — список ObjectMode; otherwise — fallback; version — единый снимок. | доработка NativeBL | /items (required); /otherwise (required); /version (required) |  |
| `ModesWrite` | Новый ChangeModes | items и otherwise — полная замена снимка по If-Match; удалённые системные режимы — BUILTIN. | доработка NativeBL | /items (required); /otherwise (required) |  |
| `ModeCurrent` | Новый GetModeCurrent | modeId — вычисленный режим; manual=null или {until}; version отсутствует по контракту. | доработка NativeBL | /modeId (required); /manual (required) |  |
| `ModeCurrentWrite` | Новый SetModeCurrent | modeId/until — ручное включение; null — снятие manual; вычисление повторяется после записи. | доработка NativeBL | /modeId (required); /until (required) |  |
| `MaintenanceWindow` | Новая AutomationLibrary MaintenanceWindow | id/name/enabled — окно; scheduleId/ruleIds — связи; version — CAS. | доработка NativeBL | /id (required); /name (required); /scheduleId (required); /ruleIds (required); /enabled (required); /version (required) |  |
| `MaintenanceWindowWrite` | Новый ChangeMaintenanceWindows | name/enabled/scheduleId/ruleIds — полная запись по If-Match; ruleIds=null означает все. | доработка NativeBL | /name (required); /scheduleId (required); /ruleIds (required); /enabled (required) |  |
| `MaintenanceWindowCreate` | ChangeMaintenanceWindows + ChangeTimeZones | name/enabled/ruleIds — окно; schedule — вложенное owner-расписание; создаются атомарно. | доработка NativeBL | /name (required); /ruleIds (required); /enabled (required); /schedule (required) |  |
| `MaintenanceWindowCreated` | Результат создания окна и расписания | window — MaintenanceWindow; schedule — вложенный Schedule с реальными id. | доработка NativeBL | /window (required); /schedule (required) |  |
| `AssistTurnRequest` | Вход харнеса ассистента | text обязателен; context непрозрачен и не доверен; secrets отдельно и никогда в модель; kind выбирает config/rules; world только demo service и отклоняется продуктовым бакендом. | без доработок | /text (required); /context; /secrets; /kind (enum="config"/"rules"); /world |  |
| `AssistChange` | Проверенная правка плана | field — внешнее поле; before/after — проекции без секретов; why — основание из текста и отбора. | без доработок | /field (required); /before; /after (required); /why (required) |  |
| `AssistPlanItem` | Проверенный DevicePatch для apply | deviceId/version/set — как updateDevices; name — имя цели; changes — AssistChange; запись отдельным действием пользователя. | без доработок | /deviceId (required); /version (required); /set (required); /name (required); /changes (required) |  |
| `AssistEvent` | События харнеса | type=progress/question/plan/refused/error; at — время генерации; context — подписанный/проверяемый непрозрачный контекст; items/rules — только проверенный план; code/message — ProblemCode при error. | без доработок | /type (required, enum="progress"/"question"/"plan"/"refused"/"error"); /at; /text; /context; /summary; /items; /field; /code; /message; /rules |  |
| `DeviceStream` | Domain.VideoStreaming + свойства Unit | id — stream access point; name — display_name/profile; res/fps/width/height/codec — свойства и наблюдение; online — is_activated; resOptions — ограничения Unit. | без доработок | /id (required); /name (required); /res; /fps; /codec; /width; /height; /online; /resOptions |  |
| `StreamCreate` | ConfigurationService.Unit added VideoStreaming | name/res/fps — начальный профиль; остальные свойства — factory/default; адрес создаётся по родительской камере. | доработка NativeBL | /name (required); /res; /fps |  |
| `StreamPatch` | ConfigurationService.Unit changed VideoStreaming | name/res/fps — частичная правка; прочие поля сохраняются; камера возвращается целиком. | доработка NativeBL | /name; /res; /fps |  |
| `LiveRequest` | WHEP-шлюз и MediaService.Stream | width/height — ограничения выбора профиля; поток открывается по access_point; обязательные поля проверяются до открытия. | состояние бакенда | /width (required); /height (required) |  |
| `LiveResult` | Регистрация WHEP endpoint | whepUrl — публичный относительный/абсолютный адрес шлюза; token — одноразовый секрет; expiresAt — срок медиасессии; no-store и без журналирования. | состояние бакенда | /whepUrl (required); /token (required); /expiresAt (required) |  |
| `DetectorOption` | ConfigurationService factory/properties и DevicesCatalog | template/name/kind — тип детектора; sensitivityMin/Max — RangeConstraint; conflicts — ограничения совместимости. | без доработок | /template (required); /name (required); /kind (required, enum="motion"/"linecross"/"abandoned"/"disappeared"/"crowd"/"lpr"/"other"); /sensitivityMin; /sensitivityMax; /conflicts |  |
| `DetectorZone` | primitive geometry в PropertyDescriptor | shape=rect/line/polygon; points — нормализованные Point/Polyline; запись сохраняет геометрию, а не только растровую маску. | без доработок | /shape (required, enum="rect"/"polygon"/"line"); /points (required) |  |
| `DevicePreset` | TelemetryService.PresetInfo/Preset | n — position; name — label; отсутствие подписи — пустая строка, а не имя по умолчанию. | без доработок | /n (required); /name (required) |  |
| `PresetWrite` | TelemetryService.SetPreset2/ConfigurePreset | name — только label; пустое тело — SetPreset позиции с пустым label; null не используется. | без доработок | /name |  |
| `PtzMove` | TelemetryService.Move/Zoom/Focus + AcquireSession | pan/tilt/zoom/focus — скорости из диапазона; ttlSec — ограничение продления, фактический expiresAt возвращает сервер. | без доработок | /pan; /tilt; /zoom; /focus; /ttlSec (required) |  |
| `PtzLease` | TelemetryService.AcquireSessionResponse/KeepAliveResponse | expiresAt — expiration_time фактической сессии. | без доработок | /expiresAt (required) |  |
| `UnitProperty` | AcfaService.PropertyDescriptor | key — id; value — типизированное oneof; default отсутствует в ответе, если свойства нет; null не заменять пустой строкой. | без доработок | /key (required); /options; /default |  |
| `UnitOption` | AcfaService.Action/Event и ConfigurationService factory | model/name/type — шаблон единицы; events/operations — каталоги действий; properties — описания входов, а не текущие значения. | без доработок | /model (required); /name (required); /type (required); /properties; /events; /operations |  |
| `StreamAccount` | Новый StreamAccountService.Account | name/disabled — учётка; at/by — время и автор последнего изменения; password отсутствует; version — CAS. | доработка NativeBL | /name (required); /disabled (required); /at; /by |  |
| `StreamAccountCreate` | Новый CreateAccountRequest | name — обязательное уникальное имя; disabled — начальный признак; пароль генерируется сервером. | доработка NativeBL | /name (required) |  |
| `StreamAccountPatch` | Новый UpdateAccountRequest | disabled — единственное изменяемое поле; If-Match обязателен. | доработка NativeBL | /disabled (required) |  |
| `StreamAccountSecret` | Результат CreateAccount/ResetPassword | name — учётка; password — только один ответ no-store; нигде не сохраняется и не повторяется. | доработка NativeBL | /name (required); /password (required) |  |
| `ArchiveKind` | Таблица поддерживаемых MultimediaStorage типов | kind/serverRequired/encryption/check/address/recordModes/replicaSource/serverWide/archiveModes/default/admits — вычисленные возможности драйвера хранилища, а не постоянные значения для всех NGP. | без доработок | /kind (required); /serverRequired (required); /encryption (required); /check (required); /address (required, enum="disk"/"nas"/"bucket"); /recordModes (required); /replicaSource (required); /serverWide (required); /archiveModes (required); /admits (required); /archiveModeDefault (enum="always"/"backup") |  |
| `ArchiveWatch` | Новый ArchiveWatchService.Watch | id/deviceId/detectorKind/start/keep/enabled/params/mask/alarms/labels/archiveId/timings — конфигурация; through/overrunSec — курсор; version — только конфигурация. | доработка NativeBL | /id (required); /deviceId (required); /detectorKind (required); /start (required, enum="now"/"earliest"); /keep (required, enum="none"/"hits"); /archiveId (required); /preSec (required); /postSec (required); /joinSec (required); /enabled (required); /params; /mask; /alarms (required); /labels (required); /through (required); /overrunSec (required); /version (required) |  |
| `ArchiveWatchCreate` | Новый CreateWatchRequest | deviceId/detectorKind/start/keep/enabled/params/mask/alarms/labels/archiveId/timings — начальная задача; id серверный. | доработка NativeBL | /deviceId (required); /detectorKind (required); /start (enum="now"/"earliest"); /keep (enum="none"/"hits"); /archiveId; /preSec; /postSec; /joinSec; /enabled; /params; /mask; /alarms; /labels |  |
| `ArchiveWatchPatch` | Новый UpdateWatchRequest | start/keep/enabled/params/mask/alarms/labels/archiveId/timings — частичная правка; deviceId/detectorKind неизменны. | доработка NativeBL | /start (enum="now"/"earliest"); /keep (enum="none"/"hits"); /archiveId; /preSec; /postSec; /joinSec; /enabled; /params; /mask; /alarms; /labels |  |
| `ArchiveScanResult` | VMDAService.ExecuteQueryResponse + итог задачи | end/covered/asked/events/partial/why — фактическое завершение и покрытие; не вычислять события по длине отрезка. | состояние бакенда | /end (required, enum="done"/"failed"); /covered (required); /asked (required); /events (required); /partial; /why |  |
| `ArchiveScan` | Задача VMDA и журнал | id/deviceId/archiveId/detectorKind/from/to/params/mask/alarms/labels — запрос; state/result — ход и ответ; version — версия конфигурации задачи и done. | состояние бакенда | /id (required); /deviceId (required); /archiveId (required); /detectorKind (required); /from (required); /to (required); /params; /mask; /alarms (required); /labels (required); /state (required, enum="running"/"done"/"failed"); /result (required); /version (required) |  |
| `ArchiveScanCreate` | VMDAService.ExecuteQueryTypedRequest + расширения | deviceId/archiveId/from/to — access point и время; detectorKind/mask/params — QueryDescription; alarms/labels — фильтры; id серверный. | доработка NativeBL | /deviceId (required); /archiveId (required); /detectorKind (required); /from (required); /to (required); /params; /mask; /alarms; /labels |  |
| `AccessUserWrite` | SecurityService added/modified User + UserPasswordAssignment | Те же поля, что AccessUser, но password только writeOnly; hasPassword/passwordByAdmin в запросе игнорируются; сервер возвращает AccessUser. | доработка NativeBL | /id (required); /login (required); /name (required); /email (required); /enabled (required); /roleIds (required); /roleUntil (required); /lastLoginDate (required); /expiresDate (required); /createdDate; /webSessions (required); /mobileSessions (required); /catalogId (required); /syncedGroupId; /hasPassword; /passwordByAdmin; /password (writeOnly) |  |
| `StreamGrant` | Гранты учётки потока | account — имя; all — глобальный просмотр; folderIds/deviceIds — ограничения; удалённые объекты не воскрешаются; запреты не добавляются. | без доработок | /account (required); /all (required); /folderIds (required); /deviceIds (required) |  |
| `RuleStatus` | Новый runtime статус MacroConfig | state=watching/refused/unfit/unchecked; reason — машинная причина исполнителя; только чтение и не входит в version. | доработка NativeBL | /state (required, enum="watching"/"refused"/"unfit"/"unchecked"); /reason (required) |  |
| `RulePrompt` | Новый LogicService.MacroPrompt | id/ruleId/fireId/step/kind/roleId/text/level/openedAt/until — ожидание; canAnswer вычисляется по правам пользователя; не хранится в MacroConfig. | доработка NativeBL | /id (required); /ruleId (required); /fireId (required); /step (required); /kind (required, enum="ask"/"escalate"); /text (required); /roleId (required); /level (required); /openedAt (required); /until (required); /canAnswer (required) |  |
| `RulePromptAnswer` | Новый AnswerMacroPromptRequest | answer=yes/no/ack; ack содержит level; принимается только открытый вопрос и подходящая роль. | доработка NativeBL | /answer (required, enum="yes"/"no"/"ack") |  |
| `AssistRuleEdit` | Проверенный план rules | table=scenarios/schedules/windows; op=create/update; id/ref — ссылки; body — RuleWrite/ScheduleWrite/MaintenanceWindowCreate; update только scenarios. | без доработок | oneOf: 2 вариант(ов) |  |
| `DeviceRow` | Укороченная проекция Device | id/type/domainId/name/enabled/subtype/online/license/fault/version — из Device; parentId/serverId/hasChildren — из дерева; не содержит folderIds и тяжёлых деталей. | без доработок | /id (required); /type (required); /domainId (required); /name (required); /online (required); /enabled (required); /fault (required); /licenseExceeded (required); /version (required); /subtype; /parentId; /serverId; /hasChildren |  |
| `TreeNode` | Проекция узла дерева | id/kind/name/parentId — из выбранного layout; hasChildren — фактическая возможность раскрыть; row — DeviceRow только kind=device. | без доработок | /id (required); /kind (required, enum="domain"/"folder"/"server"/"device"/"archive"/"volume"/"unalloc"); /name (required); /parentId (required); /hasChildren (required); /row |  |
| `TreePath` | Цепочки TreePathStep | id — целевой объект; chains — все маршруты от корня, включая несколько папок; порядок сохраняется. | без доработок | /id (required); /chains (required) |  |
| `TreePathStep` | Шаг цепочки | id/kind/name — узел от корня до цели; без синтетических промежуточных узлов, кроме unalloc. | без доработок | /id (required); /kind (required, enum="domain"/"folder"/"server"/"device"/"archive"/"volume"/"unalloc"); /name (required) |  |
| `FolderDevicesRequest` | GroupManager.SetObjectsMembershipRequest | add/remove — списки Membership; суммарно до selectMax; скрытые члены не перезаписываются. | доработка NativeBL | /add (required); /remove (required) |  |
| `RoleRow` | security.Role + permissions и распространение | id/name/comment/global/folderAccess/objectAccessCount — снимок; spread — локальные/pending/refused расхождения; полного objectAccess здесь нет. | без доработок | /id (required); /name (required); /comment (required); /loginSchedule (required); /supervision (required); /global (required); /folderAccess (required); /objectAccessCount (required); /spread |  |
| `RoleObject` | ObjectsPermissions и MacrosPermissions | objectId — внешний id объекта; levels — cam/arch и другие уровни по типу; отсутствие права не путать с FORBID. | без доработок | /objectId (required); /levels (required) |  |
| `AccessChange` | Элемент diff Access | kind/id/op — цель и set/delete; value — Role/UserGroup/AccessUserWrite/RoleObjectWrite/StreamGrantsWrite/Catalog по kind. | без доработок | /kind (required, enum="role"/"user"/"group"/"catalog"/"roleObject"/"streamGrants"); /id (required); /op (required, enum="set"/"delete"); /value |  |
| `RoleObjectWrite` | Изменение одного objectAccess | objectId — цель; levels=null снимает исключение; новые уровни проверяются по reference.access. | без доработок | /objectId (required); /levels (required) |  |
| `StreamGrantsWrite` | Список StreamGrant целиком | grants — полный новый список; отсутствие поля не меняет текущие гранты; пустой список снимает только показанные. | без доработок | /grants (required) |  |
| `StreamWatch` | DomainNotifier.EventFilters + список потока | ids — внешние device ids; преобразуются в include subjects с детьми; прочие типы не фильтруются. | состояние бакенда | /ids (required) |  |
| `ScenarioWhen` | Условие MacroCondition помеченного сценария | deviceId — source Unit; kind — тип события; member вычисляется по владельцу access_point. | без доработок | /deviceId (required); /kind (required) |  |
| `ScenarioThen` | logic.Action помеченного сценария | deviceId — цель; action/n/port — параметры; validForSec — срок действия, не таймаут RPC. | без доработок | /deviceId (required); /action (required, enum="preset"/"output"); /n; /port; /validForSec |  |
| `Scenario` | Помеченный MacroConfig | name/enabled/ratePerMinute — параметры макроса; when/then — условие и действие; отличие от Rule сохраняется типовой пометкой. | без доработок | /name (required); /when (required); /then (required); /ratePerMinute; /enabled |  |
| `ScenarioDoc` | Набор помеченных MacroConfig + журнал версии | version — общая версия документа; items — все Scenario в стабильном порядке; полная замена по If-Match. | доработка NativeBL | /version (required); /items (required) |  |
| `ScenarioDocWrite` | ChangeMacros помеченных сценариев | items — полный новый документ; id/version отдельных сценариев не подменяют версию документа. | доработка NativeBL | /items (required) |  |
| `ScenarioStatus` | Новый LogicService.GetScenarioStatus | name/phase/reason/since/asked/outcomes/holding/decidedWithout — фактическое состояние исполнителя; без значений по умолчанию для неизвестного. | доработка NativeBL | /name (required); /phase (required, enum="running"/"refused"); /reason; /since; /asked (required); /outcomes (required); /holding; /decidedWithout |  |
| `RelayMember` | Новый TopologyService.RelayMember | name — стабильное имя члена ретранслятора; тип члена определяется по реестру узлов/камер, а не по шаблону имени. | доработка NativeBL | /name (required) |  |
| `Relay` | Новый TopologyService.Relay | name — имя ретранслятора; members — фактический список узлов и камер за ним. | доработка NativeBL | /name (required); /members (required) |  |
| `RecordingTargetRequest` | ArchiveBinding/placement Unit | serverId — узел приёмника или null; copies — число копий; связанная запись создаётся при назначении. | доработка NativeBL | /serverId (required); /copies (required) |  |
| `AssistWorld` | Снимок проекций только для demo assist service | domains/servers/devices/folders/archives/volumes/rules/schedules/dayGroups/modes/windows/access/settings/journal/discovery/reference — те же схемы; secrets отсутствуют; продуктовый backend поле не принимает. | без доработок | /reference (required); /devices (required); /folders (required); /rules (required); /schedules (required); /modes (required); /maintenanceWindows (required); /me |  |


## 8. Реестр препятствий и решений


### 8.1. П-01. Составные записи и строгая проверка версии


- **Место:** place
- **Требование OpenAPI:** requirement
- **Возможность NativeBL:** capability
- **Препятствие:** problem
- **Последствие:** consequence
- **Рекомендуемое решение:** solution
- **Минимальная доработка OpenAPI:** openapi
- **Неизбежная доработка NativeBL:** native
- **Компромисс и его цена:** compromise
- **Совместимость:** compatibility
- **Проверка:** verification
- **Статус уверенности:** confidence


### 8.2. П-02. Длительные операции, повторы и откат


- **Место:** place
- **Требование OpenAPI:** requirement
- **Возможность NativeBL:** capability
- **Препятствие:** problem
- **Последствие:** consequence
- **Рекомендуемое решение:** solution
- **Минимальная доработка OpenAPI:** openapi
- **Неизбежная доработка NativeBL:** native
- **Компромисс и его цена:** compromise
- **Совместимость:** compatibility
- **Проверка:** verification
- **Статус уверенности:** confidence


### 8.3. П-03. SSE, досылка и большие перечни


- **Место:** place
- **Требование OpenAPI:** requirement
- **Возможность NativeBL:** capability
- **Препятствие:** problem
- **Последствие:** consequence
- **Рекомендуемое решение:** solution
- **Минимальная доработка OpenAPI:** openapi
- **Неизбежная доработка NativeBL:** native
- **Компромисс и его цена:** compromise
- **Совместимость:** compatibility
- **Проверка:** verification
- **Статус уверенности:** confidence


### 8.4. П-04. Личность, права и секреты


- **Место:** place
- **Требование OpenAPI:** requirement
- **Возможность NativeBL:** capability
- **Препятствие:** problem
- **Последствие:** consequence
- **Рекомендуемое решение:** solution
- **Минимальная доработка OpenAPI:** openapi
- **Неизбежная доработка NativeBL:** native
- **Компромисс и его цена:** compromise
- **Совместимость:** compatibility
- **Проверка:** verification
- **Статус уверенности:** confidence


### 8.5. П-05. Домены, серверы и ретрансляторы


- **Место:** place
- **Требование OpenAPI:** requirement
- **Возможность NativeBL:** capability
- **Препятствие:** problem
- **Последствие:** consequence
- **Рекомендуемое решение:** solution
- **Минимальная доработка OpenAPI:** openapi
- **Неизбежная доработка NativeBL:** native
- **Компромисс и его цена:** compromise
- **Совместимость:** compatibility
- **Проверка:** verification
- **Статус уверенности:** confidence


### 8.6. П-06. Устройства, live и PTZ


- **Место:** place
- **Требование OpenAPI:** requirement
- **Возможность NativeBL:** capability
- **Препятствие:** problem
- **Последствие:** consequence
- **Рекомендуемое решение:** solution
- **Минимальная доработка OpenAPI:** openapi
- **Неизбежная доработка NativeBL:** native
- **Компромисс и его цена:** compromise
- **Совместимость:** compatibility
- **Проверка:** verification
- **Статус уверенности:** confidence


### 8.7. П-07. Хранилища, тома, обход и скан


- **Место:** place
- **Требование OpenAPI:** requirement
- **Возможность NativeBL:** capability
- **Препятствие:** problem
- **Последствие:** consequence
- **Рекомендуемое решение:** solution
- **Минимальная доработка OpenAPI:** openapi
- **Неизбежная доработка NativeBL:** native
- **Компромисс и его цена:** compromise
- **Совместимость:** compatibility
- **Проверка:** verification
- **Статус уверенности:** confidence


### 8.8. П-08. Правила, запуски и ответы операторов


- **Место:** place
- **Требование OpenAPI:** requirement
- **Возможность NativeBL:** capability
- **Препятствие:** problem
- **Последствие:** consequence
- **Рекомендуемое решение:** solution
- **Минимальная доработка OpenAPI:** openapi
- **Неизбежная доработка NativeBL:** native
- **Компромисс и его цена:** compromise
- **Совместимость:** compatibility
- **Проверка:** verification
- **Статус уверенности:** confidence


### 8.9. П-09. Расписания, особые дни, режимы и окна


- **Место:** place
- **Требование OpenAPI:** requirement
- **Возможность NativeBL:** capability
- **Препятствие:** problem
- **Последствие:** consequence
- **Рекомендуемое решение:** solution
- **Минимальная доработка OpenAPI:** openapi
- **Неизбежная доработка NativeBL:** native
- **Компромисс и его цена:** compromise
- **Совместимость:** compatibility
- **Проверка:** verification
- **Статус уверенности:** confidence


### 8.10. П-10. Права, каталоги и учётки потоков


- **Место:** place
- **Требование OpenAPI:** requirement
- **Возможность NativeBL:** capability
- **Препятствие:** problem
- **Последствие:** consequence
- **Рекомендуемое решение:** solution
- **Минимальная доработка OpenAPI:** openapi
- **Неизбежная доработка NativeBL:** native
- **Компромисс и его цена:** compromise
- **Совместимость:** compatibility
- **Проверка:** verification
- **Статус уверенности:** confidence


### 8.11. П-11. Настройки и журнал


- **Место:** place
- **Требование OpenAPI:** requirement
- **Возможность NativeBL:** capability
- **Препятствие:** problem
- **Последствие:** consequence
- **Рекомендуемое решение:** solution
- **Минимальная доработка OpenAPI:** openapi
- **Неизбежная доработка NativeBL:** native
- **Компромисс и его цена:** compromise
- **Совместимость:** compatibility
- **Проверка:** verification
- **Статус уверенности:** confidence


### 8.12. П-12. Ассистент и потоковый ход


- **Место:** place
- **Требование OpenAPI:** requirement
- **Возможность NativeBL:** capability
- **Препятствие:** problem
- **Последствие:** consequence
- **Рекомендуемое решение:** solution
- **Минимальная доработка OpenAPI:** openapi
- **Неизбежная доработка NativeBL:** native
- **Компромисс и его цена:** compromise
- **Совместимость:** compatibility
- **Проверка:** verification
- **Статус уверенности:** confidence


### 8.13. П-13. Сценарии между камерами и их состояние


- **Место:** place
- **Требование OpenAPI:** requirement
- **Возможность NativeBL:** capability
- **Препятствие:** problem
- **Последствие:** consequence
- **Рекомендуемое решение:** solution
- **Минимальная доработка OpenAPI:** openapi
- **Неизбежная доработка NativeBL:** native
- **Компромисс и его цена:** compromise
- **Совместимость:** compatibility
- **Проверка:** verification
- **Статус уверенности:** confidence


### 8.14. П-14. Тестовый стенд


- **Место:** place
- **Требование OpenAPI:** requirement
- **Возможность NativeBL:** capability
- **Препятствие:** problem
- **Последствие:** consequence
- **Рекомендуемое решение:** solution
- **Минимальная доработка OpenAPI:** openapi
- **Неизбежная доработка NativeBL:** native
- **Компромисс и его цена:** compromise
- **Совместимость:** compatibility
- **Проверка:** verification
- **Статус уверенности:** confidence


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


### 10.1. N-01. CAS ConfigurationService


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto`.
- **Почему неизбежно:** If-Match нельзя гарантировать предварительным чтением: до Commit остаётся гонка. OpenAPI и бакенд не могут стать владельцем этой проверки.
- **Операции:** Все записи ConfigurationService: patchServer, createDevices, updateDevices, patchDevice, deleteDevice, streams, archives, volumes, recordingTarget и связанные каскады..
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`.
- **Изменение реализации:** Перед Commit сопоставить ожидания со всеми существующими Unit из одного снимка. При любом расхождении не формировать changeSet и вернуть FAILED_PRECONDITION. Пустой список сохраняет старое поведение.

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
```


### 10.2. N-02. Доменный жизненный цикл и регистрация узлов


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto; новый BL/bl.grpc.proto/protos/axxonsoft/bl/domain/NodeProvisioning.proto`.
- **Почему неизбежно:** Существующие RPC не закрывают patch/delete, probe и подтверждение fingerprint. Бакенд не владеет доменом.
- **Операции:** createDomain, patchDomain, deleteDomain, createServer, probeServers, assignServers..
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:9`.
- **Изменение реализации:** ConfigureDomain меняет display_name с CAS. DeleteDomain атомарно переносит содержимое move_to и удаляет домен. AddNode/DropNode проверяют fingerprint и версию до изменения. NodeProvisioningService.Probe только возвращает сведения кандидата и fingerprint, не регистрирует его.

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
// В DomainManager:
rpc ConfigureDomain(ConfigureDomainRequest) returns (ConfigureDomainResponse);
rpc DeleteDomain(DeleteDomainRequest) returns (DeleteDomainResponse);
// EnumerateNodesResponse дополняется: string domain_etag = 4;
// AddNodeRequest дополняется:
// string expected_fingerprint = 3;
// string expected_domain_etag = 4;
// DropNodeRequest дополняется:
// string expected_fingerprint = 2;
// string expected_domain_etag = 3;

// NodeProvisioning.proto:
service NodeProvisioningService {
  rpc Probe(ProbeNodesRequest) returns (ProbeNodesResponse);
  rpc ProbeAndRegister(ProbeAndRegisterRequest) returns (ProbeAndRegisterResponse);
}
message ProbeNodesRequest { repeated string addresses = 1; }
message ProbeNodesResponse { repeated ProbeNodeResult items = 1; }
message ProbeNodeResult {
  string address = 1;
  string outcome = 2; // found | already | error
  string fingerprint = 3;
  string error = 4;
}
message ProbeAndRegisterRequest { string address = 1; string fingerprint = 2; }
message ProbeAndRegisterResponse { Node node = 1; }
```


### 10.3. N-03. Версии и CAS групп


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto`.
- **Почему неизбежно:** Папка и членство меняются отдельными RPC без ожидаемой версии. Бакенд не может исключить гонку.
- **Операции:** createFolder, patchFolder, deleteFolder, setFolderDevices и каскады папок..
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


### 10.4. N-04. Версии макросов и runtime автоматизации


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/logic/Macro.proto; BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto`.
- **Почему неизбежно:** ChangeMacros не имеет CAS. LaunchMacro не выражает test/retry/prompt/status и не должен имитировать их.
- **Операции:** createRule, putRule, updateRules, reorderRules, testRule, retryRuleFire, listRulePrompts, answerRulePrompt, getScenarios, putScenarios, getScenariosStatus и удаление правил..
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:103`.
- **Изменение реализации:** CAS проверяется до изменения MacroConfig. TestMacro не вызывает реальные действия. RetryMacro повторяет только failed. Prompt принимает первый ответ и продолжает запуск. ScenarioStatus возвращает фактический runtime snapshot, а не событие по имени.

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
  string role_id = 2;
  int32 timeout_ms = 3;
  int32 default_branch = 4;
  map<int32, MacroRule> yes_rules = 5;
  map<int32, MacroRule> no_rules = 6;
}
message MacroEscalateLevel {
  string role_id = 1;
  int32 wait_min = 2;
}
message MacroEscalateRule {
  repeated MacroEscalateLevel levels = 1;
  string stop = 2;
}
// MacroRule.oneof type дополняется:
// MacroAskRule ask = 10;
// MacroEscalateRule escalate = 11;
message MacroVersion {
  string macro_id = 1;
  string config_etag = 2;
}
// ChangeMacrosRequest:
repeated MacroVersion expected_versions = 4;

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
message MacroPrompt {
  string id = 1;
  string macro_id = 2;
  string fire_id = 3;
  string step = 4;
  string kind = 5;
  string role_id = 6;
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
  string phase = 2; // running | refused
  string reason = 3;
  google.protobuf.Timestamp since = 4;
  uint32 asked = 5;
  message Outcomes {
    uint32 performed = 1;
    uint32 refused = 2;
    uint32 expired = 3;
    uint32 unknown = 4;
  }
  Outcomes outcomes = 6;
  bool holding = 7;
  uint32 decided_without = 8;
}
message ScenarioStatusResponse { repeated ScenarioStatus items = 1; }
// В LogicService:
rpc TestMacro(TestMacroRequest) returns (MacroEvent);
rpc RetryMacro(RetryMacroRequest) returns (MacroEvent);
rpc ListMacroPrompts(ListMacroPromptsRequest) returns (ListMacroPromptsResponse);
rpc AnswerMacroPrompt(AnswerMacroPromptRequest) returns (google.protobuf.Empty);
rpc GetScenarioStatus(GetScenarioStatusRequest) returns (ScenarioStatusResponse);
```


### 10.5. N-05. Библиотека автоматизации


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto; новый BL/bl.grpc.proto/protos/axxonsoft/bl/logic/AutomationLibrary.proto`.
- **Почему неизбежно:** TimeZone не содержит DayGroup, ObjectMode и MaintenanceWindow. GenericSettings сделал бы второго владельца и не вычислял бы режим.
- **Операции:** createSchedule, putSchedule, deleteSchedule, все day-groups, getModes, putModes, getModeCurrent, setModeCurrent и все maintenance-windows..
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/tz/TimeZonesManager.proto:69`.
- **Изменение реализации:** Сервер хранит типизированные DayGroup/Modes/Window и вычисляет текущий режим в timezone системы. Каскады ссылок выполняются в одной транзакции или явной саге с исходами. Встроенные режимы защищены.

```proto
// TimeZone:
string config_etag = 4;
repeated DayGroupOverride overrides = 5;
// TZInterval дополняется: AstroSchedule astro = 4;
message AstroSchedule {
  int32 offset_start_min = 1;
  int32 offset_end_min = 2;
  int32 utc_offset_hours = 3;
}
message DayGroupOverride {
  string day_group_id = 1;
  TimeZone schedule = 2;
}
message TimeZoneVersion { string id = 1; string config_etag = 2; }
// ChangeTimeZonesRequest:
repeated TimeZoneVersion expected_versions = 7;

// AutomationLibrary.proto (также импортируются timestamp.proto и TimeZonesManager.proto):
message DayGroup {
  string id = 1;
  string name = 2;
  repeated string dates = 3;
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
message ObjectMode {
  string id = 1;
  string name = 2;
  bool system = 3;
  string color = 4;
  string schedule_id = 5;
}
message Modes {
  repeated ObjectMode items = 1;
  string otherwise = 2;
  string version = 3;
}
message GetModesRequest {}
message ChangeModesRequest {
  Modes modes = 1;
  string expected_version = 2;
}
message ManualMode {
  string mode_id = 1;
  google.protobuf.Timestamp until = 2;
}
message ModeCurrent {
  string mode_id = 1;
  ManualMode manual = 2;
}
message GetModeCurrentRequest {}
message SetModeCurrentRequest { ManualMode manual = 1; }
message MaintenanceWindow {
  string id = 1;
  string name = 2;
  bool enabled = 3;
  string schedule_id = 4;
  repeated string rule_ids = 5;
  string version = 6;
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
// Все Change*Request содержат expected_version.
// ChangeMaintenanceWindowsRequest дополнительно содержит
// TimeZone owner_schedule и delete_unused_owner_schedule.
```


### 10.6. N-06. Атомарное применение прав


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto`.
- **Почему неизбежно:** Раздельные ChangeConfig и Set*Permissions не образуют единую транзакцию Access и не принимают версию всего снимка.
- **Операции:** getAccess, listAccessGroups, applyAccess и каскады streamGrants..
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:395`.
- **Изменение реализации:** Проверить весь diff и права, применить локальный снимок атомарно и выдать новую версию. Только последующее распространение по кластерам может иметь notApplied. Пароли передаются по защищённому каналу и не журналируются.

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
}
message ApplyConfigResponse {
  string security_etag = 1;
  repeated ClusterApplyError not_applied = 2;
}
message UserGroup {
  string id = 1;
  string name = 2;
  string comment = 3;
  repeated string member_ids = 4;
  repeated string role_ids = 5;
  google.protobuf.Timestamp roles_until = 6;
  string source = 7;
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
- **Почему неизбежно:** Опубликованного владельца StreamAccount нет. Бакенд не должен создавать отдельную систему учёток.
- **Операции:** listStreamAccounts, createStreamAccount, patchStreamAccount, deleteStreamAccount, resetStreamAccountPassword..
- **Доказательство:** `/home/roman/Work/consolem/api/openapi.json:16621`.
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
- **Почему неизбежно:** Resize подтверждает операцию по текущему состоянию, но не по ожидаемому размеру; гонка может стереть архив.
- **Операции:** patchVolume и шаги операций, меняющие sizeBytes..
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:308`.
- **Изменение реализации:** Перед Resize сравнить текущий размер с expected_old_size и вернуть FAILED_PRECONDITION без вызова стирания. Отсутствие поля сохраняет прежнее поведение.

```proto
message ResizeRequest {
  string access_point = 1;
  string volume_id = 2;
  uint64 new_size = 3;
  uint64 expected_old_size = 4;
}
```


### 10.9. N-09. Постоянный обход архива


- **Файлы:** `Новый BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/ArchiveWatchService.proto`.
- **Почему неизбежно:** ExecuteQueryTyped конечен и не хранит задачу обхода и её курсор. Бакенд не должен становиться вторым владельцем watch.
- **Операции:** listArchiveWatches, createArchiveWatch, patchArchiveWatch, deleteArchiveWatch..
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/VMDA.proto:66`.
- **Изменение реализации:** Сервис хранит задачи, параметры и курсоры, продолжает обход после перезапуска и меняет version только при изменении конфигурации. through/overrunSec — наблюдение.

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
  google.protobuf.Struct params = 7;
  DetectorZone mask = 8;
  string archive_id = 9;
  uint32 pre_sec = 10;
  uint32 post_sec = 11;
  uint32 join_sec = 12;
  google.protobuf.Timestamp through = 13;
  uint64 overrun_sec = 14;
  string version = 15;
  repeated string alarms = 16;
  repeated string labels = 17;
}
message DetectorZone {
  string shape = 1;
  repeated primitive.Point points = 2;
}
message ListWatchesRequest { string domain = 1; }
message ListWatchesResponse { repeated ArchiveWatch items = 1; }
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


### 10.10. N-10. Полные критерии сканирования


- **Файлы:** `BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/Query.proto`.
- **Почему неизбежно:** Существующий QueryDescription не покрывает все внешние detectorKind, alarms, labels и произвольные params.
- **Операции:** createArchiveScan и связанный result..
- **Доказательство:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/vmda/Query.proto:190`.
- **Изменение реализации:** Исполнитель применяет дополнительные критерии к каждому интервалу и возвращает covered/asked/events/partial честно. Неподдерживаемый detectorKind отклоняется до запуска и не объявляется справочником.

```proto
// QueryDescription дополняется без изменения существующего oneof query:
string detector_kind = 25;
google.protobuf.Struct detector_params = 26;
repeated string alarm_kinds = 27;
repeated string labels = 28;
```


### 10.11. N-11. Топология ретрансляторов


- **Файлы:** `Новый BL/bl.grpc.proto/protos/axxonsoft/bl/domain/TopologyService.proto`.
- **Почему неизбежно:** Полный инвентарь proto не содержит RPC списка ретрансляторов и их членов. Бакенд не может вывести её из названий узлов.
- **Операции:** listRelays, getRelay..
- **Доказательство:** `/home/roman/Work/consolem/api/openapi.json:18241`.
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


### Q-01. createDomain, patchDomain, deleteDomain


- **Владелец:** Владелец доменной модели NGP и владелец продукта.
- **Вопрос:** Разрешено ли конфигуратору создавать, переименовывать и удалять домены, и какой каскад moveTo должен выполнить владелец при переносе конфигурации?
- **Почему источники не отвечают:** ProclaimDomain существует, но ConfigureDomain/DeleteDomain отсутствует. Нельзя безопасно имитировать жизненный цикл вторым хранилищем.
- **Рекомендация:** Разрешить через новые ConfigureDomain/DeleteDomain с domain_etag и каскадом; до решения не объявлять операции.
- **Источник:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:9`.


### Q-02. createServer, probeServers


- **Владелец:** Владелец установки и регистрации узлов NGP.
- **Вопрос:** Какой процесс проверки адреса, аутентификации и регистрации нового узла разрешён из конфигуратора, и где формируется fingerprint?
- **Почему источники не отвечают:** AddNode принимает существующий известный узел, но не выполняет полный сценарий поиска и регистрации по IP.
- **Рекомендация:** Создать NodeProvisioningService с Probe/ProbeAndRegister и возвращать fingerprint; не создавать запись сервера как обычный Unit.
- **Источник:** `/home/roman/Work/Ngp/ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:17`.


### Q-03. getSettings, patchSettings


- **Владелец:** Владельцы DomainSettings, почтовых уведомлений и общей модели consolem.
- **Вопрос:** Каков точный смысл mail.smtp/mail.hook и alarms.domain, и какая группа настроек должна входить в единый CAS снимка?
- **Почему источники не отвечают:** OpenAPI объявляет строки и список кодов, но не связывает их с одним RPC. Нельзя назначить источник по имени поля.
- **Рекомендация:** Подтвердить владельца каждого ключа и состав снимка. ntp/sec/events/alarms проецировать по существующим сервисам, неизвестные не заполнять.
- **Источник:** `/home/roman/Work/consolem/api/openapi.json:9994`.


### Q-04. assistTurn


- **Владелец:** Владелец ассистента, безопасности и вычислительной инфраструктуры.
- **Вопрос:** Какая модель и размещение допустимы для двух харнесов, и какой предметный охват проверки плана требуется в первом продуктовом выпуске?
- **Почему источники не отвечают:** NativeBL не содержит модель. Качество проверки и пределы окна нельзя вывести из proto.
- **Рекомендация:** Использовать харнесы W2C и read-only инструменты, затем расширять охват только после набора мутантов и сквозных проверок.
- **Источник:** `/home/roman/Work/server-vms-course/VMS/11-backend/spec/11.13-backend.norms.md:152`.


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
