# Архитектура HttpServer и внешнего HTTP API NGP

Статус: анализ исходного кода NGP для проектирования адаптера конфигуратора. Рассматриваются HTTP API и настройки системы. Видео, архивное воспроизведение, PTZ и поиск анализируются только для обозначения границ.

## 1. Основные выводы

1. **HttpServer не содержит предметной логики.** Библиотека принимает HTTP, выбирает обработчик и запускает перехватчики. `HttpPlugin` преобразует JSON и параметры запроса в protobuf и вызывает локальные сервисы NGP через gRPC.
2. **Внешний API имеет два входа.** Типизированные маршруты `/v1/...` генерирует `ProtoProcessor`. Универсальный `POST /grpc` вызывает RPC по полному имени метода, включая методы без HTTP-аннотации.
3. **Центральный API настройки оборудования — `ConfigurationService`.** Он возвращает иерархию единиц конфигурации, описания их свойств и принимает пакет добавлений, изменений, удалений и сбросов.
4. **NGP разделяет конфигурацию и наблюдаемое представление.** `ConfigurationService` описывает настройки, а `DomainService` возвращает камеры, архивы, узлы и их эксплуатационные признаки. Конфигуратору нужны обе проекции.
5. **HTTP 2xx не всегда означает успех всей операции.** Многие ответы содержат списки `failed`, `failed_reason`, `not_found_objects`, `unreachable_objects` или прикладной статус. Адаптер обязан разбирать тело ответа.
6. **Единых правил версий и повторов нет.** Часть объектов использует `etag` или `revision`, а `ChangeConfigRequest` не принимает ожидаемый `config_etag` и ключ идемпотентности. Адаптер не должен обещать строгую атомарную правку и безопасный автоматический повтор там, где NGP их не поддерживает.

## 2. Компоненты и путь запроса

```text
HTTP-клиент
    │
    ▼
CIS/HttpServer
    │ выбор обработчика по самому длинному префиксу пути
    │ перехватчики аутентификации и общая проверка доступа к Web UI
    ▼
mmss/HttpPlugin
    │ типизированный обработчик /v1/... или универсальный /grpc
    │ JSON и query → protobuf
    │ JWT пользователя и метаданные вызова
    ▼
Локальный gRPC-канал NativeBL
    │
    ▼
Сервисы NGP: ConfigurationService, DomainService, SecurityService и другие
    │
    ▼
Хранилище конфигурации, узлы домена и предметные сервисы
```

Такое разделение позволяет NGP использовать одни protobuf-контракты для HTTP и gRPC-клиентов. За проверку предметных правил и прав отвечают сервисы NGP, а не HTTP-шлюз.

### 2.1. Библиотека HttpServer

`CIS/HttpServer` — статическая библиотека на `cpp-netlib` и Boost. Она предоставляет:

- HTTP и HTTPS-прослушиватели;
- перенаправление HTTP на HTTPS в защищённом режиме;
- статический контент;
- обработчики `GET`, `HEAD`, `POST`, `PUT`, `DELETE`, `OPTIONS`, `TRACE`;
- цепочку перехватчиков;
- общий интерфейс проверки доступа;
- настраиваемый URL-префикс.

Сервер выбирает обработчик по самому длинному совпадающему префиксу пути. Поэтому регистрация `/v1/configurator/list` не создаёт полноценный REST-роутер с переменными пути: сгенерированные адреса являются статическими префиксами.

Источники: `ngp.axxon/CIS/HttpServer/CMakeLists.txt:4`, `ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:636`, `ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:875`, `ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:910`.

Транспорт ограничивает декларированный `Content-Length` десятью мебибайтами. Основной сервер использует пул потоков, а ответы и gRPC-вызовы выполняются асинхронно. Эти свойства важны для длительных потоков, но не меняют предметный контракт конфигуратора.

Источники: `ngp.axxon/CIS/HttpServer/src/HttpServerImpl.h:19`, `ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:557`.

### 2.2. Приложение HttpPlugin

`mmss/HttpPlugin/Service.cpp` создаёт HTTP-сервер, gRPC-менеджер, проверку прав и обработчики. Он регистрирует:

- статический фронтенд NGP;
- написанные вручную обработчики медиа, поиска, WebSocket и других операций;
- сгенерированные обработчики proto;
- универсальный `POST /grpc`;
- перехватчики аутентификации и проверки права входа в Web UI.

`HttpPlugin` обращается к локальному NativeBL через `NNativeBL::Client::GetLocalBL`. Сервис NGP выбирается сгенерированным регистратором по полному protobuf-имени, например `axxonsoft.bl.config.ConfigurationService`.

Источники: `ngp.axxon/mmss/HttpPlugin/Service.cpp:248`, `ngp.axxon/mmss/HttpPlugin/Service.cpp:321`, `ngp.axxon/mmss/HttpPlugin/GrpcHelpers.cpp:67`, `ngp.axxon/mmss/HttpPlugin/GrpcHelpers.cpp:94`.

## 3. Два способа вызвать RPC через HTTP

### 3.1. Типизированные маршруты `/v1/...`

`ngp_add_proto_http_sources` получает список proto-файлов в `mmss/HttpPlugin/CMakeLists.txt`. `ProtoProcessor` создаёт для каждого RPC:

- регистрацию gRPC-метода;
- HTTP-обработчик, если RPC имеет поддерживаемую аннотацию `google.api.http`;
- преобразование query-параметров для `GET`;
- преобразование JSON-тела для `POST`;
- регистрацию обработчика в HttpServer.

Источники: `ngp.axxon/mmss/HttpPlugin/CMakeLists.txt:147`, `ngp.axxon/Build/cmake/TargetConfigurationNative.cmake:942`, `ngp.axxon/mmss/ProtoProcessorLib/src/Application.cpp:777`.

По исходным proto найдено 237 HTTP-аннотаций в 31 файле: 94 `GET`, 142 `POST` и один `PUT`. Генератор поддерживает только `get` и `post`, поэтому фактически создаёт 236 типизированных маршрутов.

`PUT /v1/logic_service/config` для `LogicService.ChangeConfig` описан в proto, но не получает типизированный обработчик. Метод остаётся доступен через `/grpc` или прямой gRPC. Это ограничение генератора, а не отсутствие RPC.

Источник ограничения: `ngp.axxon/mmss/ProtoProcessorLib/src/Application.cpp:201` — разбираются только строки `get` и `post`.

Дополнительные свойства генератора:

- `GET` поддерживает скалярные и enum-параметры, включая повторяемые; вложенные сообщения раскрываются в имена вида `query.text`;
- повторяемые сообщения в query пропускаются;
- `POST` сначала строго разбирает JSON, а затем повторяет разбор с игнорированием неизвестных полей;
- ответы содержат proto-имена полей (`snake_case`) и primitive-поля со значениями по умолчанию;
- unary RPC возвращает один JSON-документ;
- server-streaming RPC возвращает `text/event-stream` с событиями `stream-data`, `end-of-stream` и `grpc-error`.

Источники: `ngp.axxon/mmss/ProtoProcessorLib/src/Application.cpp:610`, `ngp.axxon/mmss/ProtoProcessorLib/src/Application.cpp:650`, `ngp.axxon/mmss/HttpPlugin/ProtoHelper.h:53`, `ngp.axxon/mmss/HttpPlugin/ProtoHelper.h:134`.

Игнорирование неизвестных полей помогает совместимости, но может скрыть ошибку адаптера. Адаптер должен проверять собственные запросы по схеме и не полагаться на то, что NGP отклонит опечатку в имени поля.

### 3.2. Универсальный `POST /grpc`

Обработчик принимает:

```json
{
  "method": "axxonsoft.bl.config.ConfigurationService.ChangeConfig",
  "data": {
    "added": [],
    "changed": [],
    "removed": []
  }
}
```

Он находит метод в `DescriptorPool`, преобразует `data` в protobuf и вызывает зарегистрированный сервис. Для server-streaming RPC применяется тот же SSE-формат, что и для типизированных маршрутов.

Источник: `ngp.axxon/mmss/HttpPlugin/GrpcPlugin.cpp:31`.

`/grpc` расширяет внешнюю поверхность за пределы `/v1/...`:

- RPC без `google.api.http` доступны, если их proto включён в список генерации;
- unary и server-streaming RPC доступны;
- client-streaming RPC генератор не регистрирует;
- вызывающая сторона должна знать полное имя метода и protobuf-схему.

Поэтому нельзя считать отсутствие маршрута `/v1/...` отсутствием внешней возможности. Например, `DomainSettingsService` не имеет HTTP-аннотаций, но его unary RPC регистрируются и доступны через `/grpc`.

Универсальный вход полезен адаптеру как технический канал, но фронтенд конфигуратора не должен получить произвольный прокси к нему. Адаптер должен открыть только явно разрешённые операции.

## 4. Аутентификация, права и метаданные

### 4.1. Передача личности

Основная цепочка поддерживает Bearer JWT, Basic Authentication и служебные токены. При Bearer-аутентификации HTTP-перехватчик извлекает пользователя из JWT и сохраняет токен в сессии запроса. Перед gRPC-вызовом `HttpPlugin` передаёт токен в credentials.

Сервис `AuthenticationService` выдаёт `token_name`, `token_value`, срок действия и сведения о пользователе. `RenewSession2` обновляет токен и права. Следовательно, отдельный адаптер может действовать от имени пользователя, если получает и продлевает его NGP-токен.

Источники: `ngp.axxon/mmss/HttpPlugin/BearerAuthInterceptor.cpp:78`, `ngp.axxon/mmss/HttpPlugin/CommonUtility.cpp:232`, `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/auth/Authentication.proto:55`, `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/auth/Authentication.proto:288`.

HTTP-шлюз дополнительно передаёт в gRPC:

- исходный IP в `x-ngp-request-origin-address`;
- `Accept-Language`;
- тип клиента.

Прямой gRPC-адаптер должен воспроизвести нужные метаданные, иначе изменятся локализация, аудит или ограничения по типу клиента.

Источник: `ngp.axxon/mmss/HttpPlugin/GrpcReader.h:216`.

### 4.2. Два уровня проверки прав

Общий перехватчик проверяет у пользователя неограниченный доступ или `FEATURE_ACCESS_WEB_UI_LOGIN`. Это допуск к HTTP API, а не подтверждение права на конкретную настройку.

Предметный сервис проверяет права при выполнении RPC. Для интерфейса можно читать `ListUserGlobalPermissions`, объектные права и признаки доступа в проекциях `DomainService`, но скрытие кнопки не заменяет серверную проверку.

Источники: `ngp.axxon/mmss/HttpPlugin/RightsInterceptor.cpp:31`, `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/GlobalPermissions.proto:55`.

Служебный token-режим может создавать системную gRPC-сессию. Адаптер конфигуратора не должен использовать этот обход прав для обычных пользовательских операций.

Источник: `ngp.axxon/mmss/HttpPlugin/CommonUtility.cpp:232`.

## 5. Ошибки и исход запроса

### 5.1. Транспортные ошибки

Для unary RPC шлюз возвращает JSON:

```json
{
  "grpcErrorCode": 3,
  "errorMessage": "..."
}
```

Основное отображение:

| gRPC | HTTP |
|---|---|
| `INVALID_ARGUMENT`, `ALREADY_EXISTS`, `OUT_OF_RANGE`, `FAILED_PRECONDITION` | 400 |
| `NOT_FOUND` | 404 |
| `PERMISSION_DENIED` | 403 |
| `UNAUTHENTICATED` | 401 |
| `UNAVAILABLE`, `RESOURCE_EXHAUSTED` | 503 |
| `UNIMPLEMENTED` | 501 |
| Остальные ошибки | 500 |

Источник: `ngp.axxon/mmss/HttpPlugin/CommonUtility.cpp:27`, `ngp.axxon/mmss/HttpPlugin/CommonUtility.cpp:504`.

SSE сообщает ошибку событием `grpc-error` после начала потока. Клиент не может полагаться только на HTTP-статус первого ответа.

### 5.2. Прикладные и частичные ошибки

Многие методы завершаются успешным gRPC-вызовом, но сообщают отказ в теле:

- `ChangeConfigResponse.failed` и `failed_reason`;
- `ListUnitsResponse.unreachable_objects` и `not_found_objects`;
- `SetTemplateAssignmentsResponse.failed`;
- `SetObjectsMembershipResponse.failed_*`;
- `SaveSettingsResponse.result = MODIFICATION_RESULT_CONFLICT`;
- статусы `DONE`, `IN_PROGRESS`, `FAILED` у динамических параметров и других операций.

Адаптер должен нормализовать три уровня результата: HTTP/gRPC-отказ, прикладной отказ всей операции и результат отдельного элемента пакета.

## 6. Модель конфигурации NGP

### 6.1. Единица конфигурации

`ConfigurationService` работает с деревом `Unit`. Полный `uid` включает родителей через `/`. Единица имеет `type`, свойства, дочерние единицы, непрозрачные пользовательские параметры и назначенные шаблоны.

`UnitDescriptor` описывает текущее состояние и форму редактирования:

- `uid`, `display_id`, `type`, `display_name`;
- `access_point` для связи с предметными проекциями;
- `properties` с текущими значениями и ограничениями;
- `traits`, доступные только для чтения;
- дочерние единицы и `factory` для создания новых;
- `reset_operations`;
- `status`, `config_name`, `config_etag`;
- признак неполного описания `stripped`.

Источник: `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:27`, `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:101`.

`access_point` связывает единицу с камерой, архивом или другим объектом `DomainService`. Для внешнего идентификатора конфигурации лучше сохранять `uid`, потому что он адресует положение в иерархии настроек. Для чтения наблюдений нужно дополнительно хранить `access_point`.

### 6.2. Динамическая схема свойств

`PropertyDescriptor` задаёт идентификатор, название, категорию, тип, признаки `readonly` и `internal`, значение и ограничения. Поддерживаются диапазоны, перечисления, зависимые свойства, группы, геометрические значения и другие предметные типы.

`PropertyAttribute` отмечает:

- секрет;
- путь к файлу или каталогу;
- внешнее перечисление;
- множественные значения;
- ключ шифрования;
- JSON-представление protobuf;
- ссылку на другой объект с ограничениями.

Источники: `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/PropertyDescriptor.proto:14`, `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/PropertyAttribute.proto:6`.

Это аналог манифеста для формы, но не манифест w2c. Адаптер должен преобразовать `UnitDescriptor` в общую схему формы и не создавать второй ручной список свойств камеры.

Для секретного свойства NGP возвращает не настоящее значение. Адаптер обязан исключать такие значения из diff, журналов, кеша и сохранённых планов.

### 6.3. Пакет изменений

`ChangeConfigRequest` содержит:

- `added` — родительские единицы с новыми дочерними единицами;
- `changed` — изменяемые единицы;
- `removed` — удаляемые единицы;
- `reset_units` — предметные операции сброса;
- `force_add_units` — режим, в котором сервис пытается добавить как можно больше единиц и возвращает ошибки по элементам.

Ответ возвращает новые `uid`, неуспешные единицы и подробные ошибки с кодом, описанием и свойствами. Реализация распределяет пакет по узлам по `uid`, объединяет ответы и фиксирует изменения в хранилище конфигурации. После этого она запускает перезагрузку или перезапуск сервисов и ждёт синхронизацию репозитория, но это не подтверждение успешной работы каждого устройства.

Источники: `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:199`, `ngp.axxon/BL/NativeBL/ConfigurationService.cpp:176`, `ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2456`, `ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2542`.

Пакет не следует считать распределённой транзакцией всего домена. Ответы по узлам объединяются, а режим `force_add_units` прямо допускает частичный результат.

### 6.4. Версии

Механизмы версий зависят от объекта:

- `UnitDescriptor.config_etag` показывает версию пакета конфигурации, но `ChangeConfigRequest` не содержит поле ожидаемой версии;
- шаблоны принимают `TaggedTemplate.etag`;
- карты, раскладки и большинство `DomainSettings` принимают `etag`;
- `GenericSettingsService` использует `SettingsInfo.revision` и возвращает явный конфликт;
- `LogicService`, `SecurityService.ChangeConfig` и группы не показывают единый compare-and-set контракт.

Поэтому адаптер может сравнить базовую версию с текущей перед записью, но не может создать строгую атомарную проверку для `ConfigurationService` без изменения NGP. Для объектов с `etag` нужно передавать базовую версию и сохранять конфликт как отдельный исход.

## 7. Какое API относится к настройкам

Ниже перечислены настройки и вспомогательные операции конфигуратора. Операция считается конфигурационной, если она читает или изменяет сохраняемую модель системы, описание формы, состав оборудования, права или параметры эксплуатации.

### 7.1. Ядро настройки оборудования и шаблонов

| Назначение | HTTP | RPC |
|---|---|---|
| Дерево и карточки единиц | `GET /v1/configurator/list` | `ListUnits` |
| Единицы по `access_point` | `GET /v1/configurator/get` | `ListUnitsByAccessPoints` |
| Пакет изменений | `POST /v1/configurator:change` | `ChangeConfig` |
| Шаблоны | `GET /v1/configurator/templates` | `ListTemplates` |
| Изменение шаблонов | `POST /v1/configurator/templates:change` | `ChangeTemplates` |
| Назначение шаблонов | `POST /v1/configurator/assignments` | `SetTemplateAssignments` |
| Чтение выбранных шаблонов | `POST /v1/configurator/templates:batchGet` | `BatchGetTemplates` |
| Описания создаваемых единиц | `POST /v1/configurator/factories:batchGet` | `BatchGetFactories` |
| Похожие единицы | `POST /v1/configurator/units:listSimilar` | `ListSimilarUnits` |

`ListUnitsStream`, `ListUnitsByAccessPointsStream` и `ChangeConfigStream` доступны через `/grpc`. Они полезны для больших деревьев и длительных пакетов.

Источник: `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:410`.

### 7.2. Наблюдаемые проекции и топология

| Область | Маршруты | Роль в конфигураторе |
|---|---|---|
| Камеры | `GET /v1/domain/cameras`, `POST /v1/domain/cameras:batchGet`, `POST /v1/domain/cameras:getByComponents` | Имя, адрес, потоки, детекторы, `enabled`, `is_activated`, связи с архивами |
| Архивы | `GET /v1/domain/archives`, `POST /v1/domain/archives:batchGet` | Наблюдаемые архивы и привязки |
| Узлы | `GET /v1/domain/nodes`, `GET /v1/domain/nodes:enumerate` | Состояние и состав домена |
| Текущий узел | `GET /v1/node/selfInfo` | Сведения об узле и домене |
| Состав домена | `POST /v1/domain/nodes:add`, `POST /v1/domain/nodes:drop`, `POST /v1/domain:proclaim` | Административная настройка домена |

`DomainService` также содержит RPC для общих устройств, компонентов, панелей, ACFA и плагинов без отдельных `/v1`-маршрутов. Они доступны через `/grpc`.

Источники: `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:1061`, `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:9`.

### 7.3. Каталог устройств, обнаружение и динамические параметры

| Область | API |
|---|---|
| Производители и модели | `GET /v1/configurator/devices_catalog/vendors`, `/devices`, `/device` |
| Динамические свойства | `GET /v1/configurator/dynamic-parameters:acquire`, `GET /v1/configurator/device-additional-data:acquire` |
| Обнаружение | `/camera/discovery` — ручной обработчик; `DiscoveryService` через `/grpc` |
| Проверка подключения | `DiscoveryService.Probe` через `/grpc` |
| Файлы и место для хранилищ | `GET /v1/fs/list`, `/v1/fs/file`, `/v1/fs/space` |
| Проверка тома | `POST /v1/archive/volumes:probe` |

`DiscoveryService` различает найденные устройства и уже созданные единицы конфигурации. Прогресс возвращает server-streaming RPC. Адаптер должен представить кандидатов отдельно от настроенного дерева.

Источники: `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/discovery/Discovery.proto:74`, `ngp.axxon/mmss/HttpPlugin/DiscoverCamerasPlugin.cpp:36`.

### 7.4. Группы и папки

`GroupManager` предоставляет:

- `GET /v1/groups/list`;
- `GET /v1/groups:batchGet`;
- `POST /v1/groups:change`;
- `POST /v1/groups/membership`.

Группа имеет идентификатор, имя, описание, родителя и вложенные группы. Членство связывает `group_id` и объект. Это отдельная модель, а не поле `folders` как в w2c.

Источник: `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/groups/GroupManager.proto:17`.

### 7.5. Пользователи, роли и права

`SecurityService` относится к конфигурированию в следующих частях:

- чтение ролей, пользователей, LDAP и политик;
- `POST /v1/security/config:change` для пользователей, ролей, назначений, LDAP, парольной политики, IP-фильтров и связанных настроек;
- чтение и обновление глобальных, групповых, объектных и macro-прав;
- проверка логина и пароля, смена логина и пароля;
- проверка LDAP и управление синхронизацией.

Основные семейства маршрутов:

```text
/v1/security/roles
/v1/security/users
/v1/security/config:change
/v1/security/permissions/global[:update]
/v1/security/permissions/groups[:update]
/v1/security/permissions/objects[:update]
/v1/security/permissions/macros[:update]
/v1/security/ldapservers
/v1/security/policies
```

Источник: `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/SecurityService.proto:20`.

Пароли и секреты LDAP требуют той же защиты, что секретные свойства оборудования. Проверки `CheckLogin`, `CheckPassword` и `TestLDAPConnection` помогают форме, но не заменяют окончательную проверку при записи.

### 7.6. Автоматизация

`LogicService` относится к настройкам в следующих операциях:

- чтение и изменение макросов: `/v1/logic_service/macros`, `/macros:change`;
- чтение и изменение счётчиков: `/v1/logic_service/counters`, `/counters:change`;
- чтение общих настроек: `GET /v1/logic_service/config`;
- изменение общих настроек: `LogicService.ChangeConfig` через `/grpc`, поскольку генератор не поддерживает объявленный `PUT`;
- чтение пользовательских сценариев: `GET /v1/logic_service/user_scripts`.

Запуск макроса, изменение arm state и обработка активных тревог — эксплуатационные действия, а не редактирование конфигурации.

Источник: `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/logic/LogicService.proto:491`.

### 7.7. Карты, раскладки и видеостены

| Область | Настроечные операции |
|---|---|
| Карты | `/v1/maps/list`, `/v1/maps:batchGet`, `/v1/maps:change`, `/v1/maps/markers`, `/v1/maps/markers:update` |
| Провайдеры карт | `GET` и `POST /v1/maps/providers`, `/v1/maps/provider`, `/v1/maps/defaultProviders` |
| Раскладки | `GET /v1/layouts`, `POST /v1/layouts:batchGet`, `POST /v1/layouts:update` |
| Видеостены | `VideowallService` через `/grpc`, потому что HTTP-аннотаций нет |

Карты и раскладки используют `etag`. Их изменение лучше согласуется с планом «базовая версия → изменения → конфликт», чем изменение единиц `ConfigurationService`.

### 7.8. Доменные и пользовательские настройки

`GenericSettingsService` хранит произвольный `google.protobuf.Struct` по UUID `context` в глобальной области или области текущего пользователя:

- `POST /v1/genericSettings/get`;
- `POST /v1/genericSettings/save`;
- `POST /v1/genericSettings/remove`.

Сервис поддерживает частичную правку, слияние или замену структур и списков, а также `revision` с конфликтом. Это хранилище подходит для настроек клиента с известным владельцем схемы. Его не следует использовать как универсальную базу конфигурации оборудования, потому что NGP не проверяет смысл произвольного JSON.

Источник: `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/settings/generic/GenericSettings.proto:13`.

`DomainSettingsService` управляет типизированными настройками:

- хранения данных;
- экспорта;
- экспериментальными параметрами;
- GDPR;
- закладками;
- резервным копированием.

У RPC нет HTTP-аннотаций. Их нужно вызывать через `/grpc` либо через прямой gRPC. Большинство операций обновления принимает field mask и `etag`.

Источник: `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/settings/DomainSettingsService.proto:15`.

### 7.9. Прочие настройки системы

| Область | API |
|---|---|
| Время | `/v1/time_zones`, `/v1/time_zones:change`, `/v1/time_zone`, `/v1/time_zone:set`, `/v1/time_sync/ntp_server[:update]` |
| Лицензии | чтение `/v1/license*`; изменение `/v1/license:distribute`, `/v1/license:drop` |
| Облачная привязка | `/v1/cloud/config`, `/v1/cloud/config:change`, `/v1/cloud/bind`, `/v1/cloud/unbind` |
| Водяные знаки | `/v1/watermarks/active_preset`, `/v1/watermarks/active_preset:set` |
| Журналирование узлов | `/v1/log:getLevel`, `/v1/log:setLevel`, `/v1/log:drop` |
| Обслуживание томов | `/v1/archive/volumes/state`, `/format`, `/reindex`, `/cancel_reindex` |

Резервное копирование и откат ревизий описаны в `ConfigurationManager`, но отдельных HTTP-маршрутов нет. Unary и server-streaming RPC доступны через `/grpc`; client-streaming восстановление через этот шлюз недоступно.

## 8. Что не относится к API настройки

Следующие семейства не нужно включать в адаптер конфигурации без отдельного требования:

- live video, снимки, RTSP, HLS и WebSocket;
- чтение и экспорт архива, навигация по записи;
- PTZ и Tag&Track, кроме отдельного сценария редактирования предустановок;
- активные тревоги и их обработка;
- закладки как пользовательский контент;
- поиск и heatmap;
- отправка email/SMS и внешние события детекторов;
- аудит и история событий, кроме экрана журнала конфигуратора;
- статистика и диагностика, кроме наблюдаемого состояния объектов на карточках.

Настройки email, GSM, детекторов и других сервисов всё же могут находиться в дереве `ConfigurationService`. Само действие «отправить уведомление» или «вызвать событие» не является настройкой.

## 9. События и подтверждение применения

`DomainNotifier` и `NodeNotifier` предоставляют подписки через SSE:

- `POST /v1/notifier/subscriptions`;
- `POST /v1/notifier/subscriptions:pull`;
- `POST /v1/notifier/subscriptions:update`;
- `POST /v1/notifier/subscriptions:disconnect`;
- аналогичные маршруты `/v1/node-notifier/...`.

Среди событий есть `ConfigChangedEvent` и `SharedConfigChangedEvent` с именем пакета, действием, новым `etag` и временем. Эти события подтверждают изменение пакета конфигурации, а не успешную инициализацию устройства.

Источники: `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Notification.proto:124`, `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:2065`.

Для карточки конфигуратора нужны два результата:

1. NGP принял и сохранил изменение.
2. Наблюдаемая проекция показала активность, доступность или ошибку объекта.

Второй результат следует читать через `DomainService` и предметные события. Его нельзя выводить только из ответа `ChangeConfig`.

## 10. Требования к интеграции, следующие из HTTP API

Адаптер NGP должен:

- использовать закрытый список RPC и не открывать фронтенду универсальный `/grpc`;
- передавать токен пользователя и продлевать его;
- собирать карточку из `UnitDescriptor`, `DomainService` и прав;
- строить форму по `PropertyDescriptor`, включая секреты, ссылки и зависимые свойства;
- сохранять `uid`, `access_point`, домен и базовую версию отдельно;
- разбирать частичные ошибки каждого элемента пакета;
- поддерживать SSE для больших ответов, обнаружения и событий;
- отличать принятие конфигурации от наблюдаемой работы;
- не вводить общий автоматический повтор записывающих операций;
- передавать `etag` и `revision` там, где конкретный RPC поддерживает конфликты;
- считать предварительную проверку `config_etag` только защитой от части гонок, а не compare-and-set;
- учитывать префикс HTTP-сервера и тайм-ауты: обычный RPC имеет 10 секунд, а `ConfigurationService` — 60 секунд.

Источник тайм-аутов: `ngp.axxon/mmss/HttpPlugin/GrpcHelpers.cpp:123`, `ngp.axxon/mmss/HttpPlugin/GrpcReader.h:20`.

Архитектура адаптера и варианты его размещения рассматриваются в следующем документе [05-адаптер-ngp.md](05-адаптер-ngp.md).
