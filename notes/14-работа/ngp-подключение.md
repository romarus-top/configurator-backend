# Подключение бакенда конфигуратора к NGP: что нужно разработчику с первого дня

Вопрос: что нужно знать и иметь разработчику, чтобы внешний процесс (бакенд конфигуратора) с первого дня вызывал NativeBL NGP по gRPC, и верны ли на текущем коммите ссылки разделов 3–5 документа 11.

Рабочие материалы: скрипты `ngp_proto_inventory.py`, `ngp_check_doc11_refs.py`, `ngp_audit_links.py`, реестры `ngp-proto-inventory.json`, `ngp-doc11-refs.json`, журнал `ngp-прогресс.md`, самопроверка `ngp-самопроверка.md` (все — в этом каталоге).

## 0. Краткий вывод

**Достижимо с оговорками.** Внешний процесс подключается к NativeBL без сборки ngp.axxon и без правок NGP. Клиента на любом языке генерирует обычный `protoc` из 125 proto-файлов репозитория. Проверка: все 125 файлов собрались `protoc` 3.19.4 только с двумя внешними файлами Google из того же репозитория.

Что нужно разработчику:

| Что | Значение |
|---|---|
| Адрес | `127.0.0.1:20109` на том же сервере или `<узел>:20109`; порт меняет переменная `NGP_NATIVE_BL_PORT` |
| TLS | Обязателен; клиент доверяет корневому сертификату «api.ngp Root CA» из репозитория; имя для проверки — `localhost`, `api.ngp` или имя узла |
| Токен | JWT в метаданных `auth_token` (не `Authorization: Bearer`); живёт 5 минут по умолчанию; продлевается `RenewSession2` |
| Где взять токен | `AuthenticationService.AuthenticateEx2` (логин и пароль) или JWT, который пришёл от браузера |
| Контракт | 431 RPC в 63 сервисах; публичных — 401 RPC в 54 сервисах |

Главные оговорки:

1. **HttpPlugin пока не умеет передавать запросы бакенду.** Общего обратного прокси в нём нет: единственный прокси-сервлет туннелирует RTSP. Сессионной cookie, которую требует контракт consolem, HttpPlugin тоже не выдаёт. Значит, на этапе 0 бакенд работает как самостоятельный HTTP-сервер и сам выполняет вход в NGP. Схема «за HttpPlugin» из документа 11 требует доработки HttpPlugin.
2. **Токен пользователя короткий: 300 секунд.** Всё, что бакенд делает от имени пользователя дольше 5 минут (поток SSE, длительная операция, подписка на события), требует продления токена или служебной сессии.
3. **Готовой среды для интеграционных тестов в репозитории нет.** Есть Docker-образ, но он собирается из готовых пакетов `.deb`, которых в репозитории нет. Эмулятора NativeBL или gRPC-заглушки нет. Стенд — установленный NGP.

Ссылки документа 11: из 62 ссылок разделов 3–5 содержимое 55 совпадает с утверждением. В 7 есть расхождения. Существенны два: двухфазная фиксация общего хранилища описана по чужим строкам (верные — на 50 строк выше), а ссылка на «сериализацию фиксаций на весь домен» указывает на строку журнала. Остальные пять — сдвиг на 1–5 строк. Кроме того, в документе 11 сервис подписки назван `NotificationService`. В proto такого сервиса нет: есть `DomainNotifier` и `NodeNotifier`.

Решения владельца: кто выдаёт сессию браузеру на этапе 0 (бакенд или доработанный HttpPlugin); как бакенд продлевает токен для фоновой работы; откуда брать стенд.

## 1. Источники и ревизии

| Репозиторий | Ветка | Коммит | Рабочее дерево |
|---|---|---|---|
| ngp.axxon | `task/ai-bootstrap` | `13eb1a57fb` | чистое (0 изменений) |
| consolem | `main` | `590e3cc` (12.11.2026) | чистое |

Ревизия ngp.axxon совпадает с заданием. Consolem новее, чем в документе 11 (`6e9dd58`, контракт 0.9.0): сейчас `api/openapi.json` версии **0.12.0**, 97 путей. Это влияет только на раздел 2.4.

Ссылки на NGP даны от корня этого репозитория: `../ngp.axxon/<путь>:<строка>`. Сокращение `P` = `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`.

## 2. Подключение

### 2.1. Адрес и порт

- NativeBL слушает все интерфейсы: адрес `[::]:<NativeBLPort>` (`../ngp.axxon/BL/NativeBL/Module.cpp:337`).
- Порт берётся из переменной окружения `NGP_NATIVE_BL_PORT`, по умолчанию — из таблицы портов сборки (`../ngp.axxon/Vendor/RuntimeConfig/src/Envar.cpp:578-581`, `:326`).
- Значение по умолчанию — **20109** (`../ngp.axxon/Vendor/default.config:77`). Там же HTTP-порт HttpPlugin: 8000 на Linux, 80 на Windows (`:81-82`), RTSP 20554 на Linux (`:84`), HTTPS 443 (`:86`).
- Пока узел не вошёл в домен, NativeBL отвечает на любой вызов `UNAVAILABLE` «server is currently being initialized» (`../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:105-111`). Клиент должен повторять такие вызовы с задержкой.
- Входящее сообщение ограничено 4 МиБ (`NGP_GRPC_MAX_RECEIVE_MESSAGE_LENGTH`), исходящее не ограничено (`../ngp.axxon/Vendor/RuntimeConfig/src/Envar.cpp:1062-1074`; применение — `../ngp.axxon/Primitives/GrpcHelpers/src/GrpcServer.cpp:117-118`). Большие ответы надо брать потоковыми RPC.
- Сервер разрешает ping не чаще раза в 15 с без данных (`../ngp.axxon/Primitives/GrpcHelpers/src/GrpcServer.cpp:113-115`). Keepalive клиента ставить не меньше 15 с; внутренний клиент NGP использует 60 с и таймаут 20 с (`../ngp.axxon/Primitives/GrpcHelpers/src/ConnectionManager.cpp:37-38`). Иначе сервер закроет соединение за слишком частые ping (поведение gRPC; проверить на стенде).
- Отражения gRPC (server reflection) в NativeBL нет: поиск по `BL/NativeBL` и `Primitives/GrpcHelpers` не нашёл регистрации. Поэтому `grpcurl` нужно запускать с `-import-path` и `-proto`. Документация NGP предлагает `grpcurl ... list` и заголовок `Authorization: Bearer` (`../ngp.axxon/doc/architecture/BL/17-DEBUGGING.md:224-240`) — оба совета расходятся с кодом (раздел 2.3).

### 2.2. TLS

NativeBL принимает только TLS. Сервер получает ключевую пару узла от SecurityManager и подключает её через `TlsServerCredentials` (`../ngp.axxon/BL/NativeBL/Module.cpp:56-63`, `:65-95`). Клиентский сертификат сервер не требует: в настройке TLS нет запроса сертификата клиента (`:82-93`).

Какой сертификат у узла:

| Свойство | Значение | Ссылка |
|---|---|---|
| Издатель | Встроенный корневой центр «api.ngp Root CA»; его ключи зашиты в бинарные файлы | `../ngp.axxon/CIS/SecurityManager/NodeKeys.cpp:217-223`; `../ngp.axxon/Vendor/api.ngp/README.md:3-4`; `../ngp.axxon/Vendor/api.ngp/rootCN.txt:1` |
| Имена (SAN) | `DNS:<имя узла>`, `DNS:api.ngp`, `DNS:localhost`, `IP:127.0.0.1`, `IP:::1` | `../ngp.axxon/CIS/SecurityManager/NodeKeys.cpp:36`, `:225-229` |
| Срок | 50 лет | `../ngp.axxon/CIS/SecurityManager/NodeKeys.cpp:192`, `:197` |
| Корневой сертификат для клиента | `Vendor/api.ngp/root.crt`; в поставку он входит как `api.ngp.root-ca.crt` внутри `grpc-proto-files.zip` | `../ngp.axxon/Pack/ProtoFiles/CMakeLists.txt:63-69` |
| Анонимные ключи | Устаревшая вторая пара; по умолчанию выключена (`NGP_TLS_DISABLE_ANONYMOUS_KEYS=true`) | `../ngp.axxon/BL/NativeBL/Module.cpp:73-78`; `../ngp.axxon/Vendor/RuntimeConfig/src/Envar.cpp:588-591` |

Как подключается локальный процесс самого NGP: адрес `127.0.0.1:<NativeBLPort>`, доверие — сертификату узла, имя проверки — имя узла (`../ngp.axxon/BL/LocalBLClient/src/Config.cpp:36-38`). Эти параметры NGP передаёт дочерним процессам строкой `grpc-channel` в stdin (`../ngp.axxon/BL/LocalBLClient/README.md:35-40`; схема — `../ngp.axxon/BL/LocalBLClient/docs/schema/grpc-channel.schema.json:1-28`).

Для бакенда на этапе 0 достаточно: корневой сертификат `root.crt` как trust store и имя `localhost` при подключении к `127.0.0.1`. Отключать проверку сертификата не нужно.

Замечание по безопасности. Закрытый ключ корневого центра лежит в репозитории (`../ngp.axxon/Vendor/api.ngp/root.privateKey.pem`) и одинаков для всех установок. Доверие к `root.crt` означает доверие любому узлу NGP, а не конкретному домену. Для связи по loopback это приемлемо. Для подключения к чужому узлу по сети нужна сверка отпечатка сертификата узла (открытый вопрос 6).

### 2.3. Токен пользователя

**Как NativeBL проверяет вызов.** Перехватчик `AuthMetadataProcessor` читает метаданные `auth_token` (`../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:120`; имя — `../ngp.axxon/Primitives/GrpcHelpers/src/MetaCredentials.cpp:48`). Значение — сам JWT, без префикса `Bearer`. Заголовок `Authorization` NativeBL не читает. Без токена вызов получает `UNAUTHENTICATED`.

Проверки по порядку:

| Проверка | Ответ при отказе | Строки |
|---|---|---|
| Метод в списке без входа: 6 методов `AuthenticationService`, `DomainManager.ProclaimDomain`, `NodeNotifier.Ping`, `grpc.health.v1.Health` | — | `../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:15-25` |
| Токен есть | `UNAUTHENTICATED missing auth token` | `../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:133-137` |
| Токен разбирается | `UNAUTHENTICATED invalid auth token` | `../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:141-155` |
| Срок не истёк | `UNAUTHENTICATED expired auth token` | `../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:158-162` |
| Аудитория — этот домен и, если указан, этот узел | `UNAUTHENTICATED invalid audience` | `../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:164-174`; правило — `../ngp.axxon/CIS/SecurityManagerCommon/src/JWT.cpp:548-575` |
| У пользователя есть активные роли | `PERMISSION_DENIED no active roles` | `../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:176-181` |

**Как получить токен.** Метод `AuthenticationService.AuthenticateEx2` (логин, пароль) работает без токена (`P/auth/Authentication.proto:261-266`). Ответ содержит `token_name` = `auth_token`, `token_value` = JWT, `expires_at`, `expires_in` (`../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:940-943`). Ошибки входа приходят кодом `error_code` в ответе, а не статусом gRPC: обработчик `AuthenticateEx2` переводит код входа в поле ответа (`../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:368`, `:402-408`, `:121`; комментарий — `P/auth/Authentication.proto:259-260`). Исключение — узел вне домена: `UNAVAILABLE` «domain not activated» (`../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:966-970`). Второй фактор возвращается в `auth_second_factor_info` (`../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:999-1012`).

**Аудитория — весь домен.** Сессия пользователя создаётся с аудиторией «домен, любой узел» (`../ngp.axxon/CIS/SecurityManager/SecurityManagerImpl.cpp:810`). Значит, по коду токен, выданный одним узлом, принимается любым узлом домена. Подтвердить на стенде (пункт С-5).

**Срок — 300 секунд.** Срок токена задаёт `NGP_AUTH_TOKEN_TTL_SECONDS`, по умолчанию 300 с, максимум год (`../ngp.axxon/Vendor/RuntimeConfig/src/Envar.cpp:1430-1443`). Продление — `RenewSession2` с текущим токеном; его можно вызвать на любом узле домена (`P/auth/Authentication.proto:288-322`; обработчик — `../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:755-821`). Следствие для бакенда: поток SSE, подписка на события и длительная операция под токеном пользователя переживают его срок только при продлении.

**Служебный токен.** Процессы NGP получают служебную сессию `CreateSystemSession` с неограниченной аудиторией (`../ngp.axxon/CIS/SecurityManager/SecurityManagerImpl.cpp:814-819`) через строку `authorization` в stdin (`../ngp.axxon/BL/LocalBLClient/src/Config.cpp:40-43`; `../ngp.axxon/BL/LocalBLClient/src/StdinCommandBuilder.cpp:35-47`). Внешнему процессу такую сессию никто не выдаёт: её выдаёт только родитель-процесс NGP. Документ 11 (принцип 5) запрещает бакенду служебную учётку для предметных вызовов; для подписки на события вопрос открыт (раздел 6, вопрос 2).

**Метаданные запроса.** Кроме токена, NGP понимает `accept-language`, `x-ngp-client-type` (`web`, `mobile`), `x-forwarded-for`, `x-real-ip`, `x-ngp-request-origin-address` (`../ngp.axxon/Primitives/GrpcHelpers/src/NgpMetadata.cpp:14-26`). Клиенту запрещено самому ставить служебные ключи `x-ngp-parent-request-*` (`:30-38`).

### 2.4. HttpPlugin: как он аутентифицирует и может ли передать запрос бакенду

**Цепочка перехватчиков.** HttpPlugin ставит перед сервлетами цепочку: список доверенных IP → токен ссылки → Bearer → Basic (`../ngp.axxon/mmss/HttpPlugin/Service.cpp:350-355`). После неё перехватчик прав пропускает только пользователя с `UNRESTRICTED_ACCESS_YES` или правом `FEATURE_ACCESS_WEB_UI_LOGIN`: он вызывает `SecurityService.ListUserGlobalPermissions` с токеном запроса (`../ngp.axxon/mmss/HttpPlugin/RightsInterceptor.cpp:44`, `:67`, `:74`; установка — `../ngp.axxon/mmss/HttpPlugin/Service.cpp:340-341`).

| Перехватчик | Что делает | Ссылка |
|---|---|---|
| Доверенные IP | Проверка IP закомментирована; без входа пропускает `/`, `OPTIONS` и пути, начинающиеся с `/v1/authentication/authenticate` | `../ngp.axxon/mmss/HttpPlugin/TrustedIpList.cpp:55-101` |
| Bearer | Берёт JWT из `Authorization: Bearer` или из параметра `?auth_token=`. **Подпись не проверяет:** декодирует base64 полезную нагрузку и ищет `lgn`. Пишет расшифрованную нагрузку в журнал | `../ngp.axxon/mmss/HttpPlugin/BearerAuthInterceptor.cpp:83-98`, `:105`, `:114`, `:131` |
| Basic | Логин и пароль; кэш сессий по ключу `ip:user:pass`; блокировка после неудачных попыток | `../ngp.axxon/mmss/HttpPlugin/Service.cpp:268-272`, `:427-495` |

Подпись и срок токена фактически проверяет NativeBL, когда HttpPlugin вызывает его с этим токеном: HttpPlugin кладёт строку сессии в `auth_token` (`../ngp.axxon/mmss/HttpPlugin/CommonUtility.cpp:232-242`). Для бакенда это значит: заголовок `Authorization`, пришедший от HttpPlugin, — непроверенный JWT. Доверять ему можно только после первого успешного вызова NativeBL.

**Вход для браузера.** HTTP-маршруты `/v1/authentication/authenticate_ex2` и `/v1/authentication/renew2` HttpPlugin строит из аннотаций `google.api.http` (`P/auth/Authentication.proto:261-266`, `:319-324`; установка сгенерированных маршрутов — `../ngp.axxon/mmss/HttpPlugin/Service.cpp:325`). Аннотированы 241 из 431 RPC (вывод скрипта, раздел 3.2).

**Передачи запросов бакенду нет.** HttpPlugin не содержит общего обратного прокси:

- `CreateProxyServlet` туннелирует RTSP поверх HTTP на loopback-порт RTSP-сервера (`../ngp.axxon/mmss/HttpPlugin/ProxyServlet.cpp:19-20`, `:36`, `:344-347`; установка на `RTSP_PROXY_PATH` — `../ngp.axxon/mmss/HttpPlugin/Service.cpp:333-335`);
- менеджер дочернего процесса `grpcwebproxy` закомментирован (`../ngp.axxon/mmss/HttpPlugin/Service.cpp:208`, `:392`, `:405`);
- поиск `Set-Cookie` по `CIS/HttpServer` и `mmss/HttpPlugin` ничего не нашёл: сессионных cookie HttpPlugin не выдаёт. Разбор cookie есть только для `Agent-Name` (`../ngp.axxon/CIS/HttpServer/include/HttpServer/HttpHeaders.h:19`, `:165-185`).

Контракт consolem 0.12.0 требует сессию в cookie `session` и не содержит операции входа (`../consolem/api/openapi.json`, `components.securitySchemes.session`; проверено скриптом в разделе 7). Значит, кто-то вне контракта должен выдать эту cookie. Документы 07-v2 и 09 относят это к доработкам HttpPlugin (документ 09, раздел 8.1).

**Как работать на этапе 0 без доработки HttpPlugin (предложено).** Бакенд сам принимает HTTP от браузера и сам выполняет вход: служебная форма входа вызывает `AuthenticateEx2`, бакенд кладёт JWT в cookie `session` с `HttpOnly` и `Secure`. Состояния в процессе при этом нет: токен живёт в cookie. Бакенд продлевает токен через `RenewSession2`, когда до `expires_at` остаётся меньше минуты, и выдаёт новую cookie. Цена: форма входа и выдача cookie — временный код, который уйдёт после доработки HttpPlugin.

## 3. Генерация клиента

### 3.1. Где proto и что им нужно

- Proto NativeBL: `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/` — 125 файлов, 41 пакет protobuf. Список PUBLIC и INTERNAL задаёт `../ngp.axxon/BL/bl.grpc.proto/CMakeLists.txt:10-139`.
- Внешние импорты — 2 файла Google: `google/api/annotations.proto` (с `http.proto`) и `google/rpc/status.proto`. Они лежат в `../ngp.axxon/Primitives/ExternalProto/protos/` (10 файлов). Полный googleapis не нужен.
- Остальное — 7 well-known types (`any`, `duration`, `empty`, `field_mask`, `struct`, `timestamp`, `wrappers`), которые поставляются с `protoc`.
- Неразрешённых импортов нет. Публичные файлы не импортируют внутренние: клиенту достаточно публичной части.
- `option go_package = "bitbucket.org/Axxonsoft/bl/<пакет>"` есть в 122 файлах. Нет в трёх: `layout/Layouts.Internal.proto`, `maps/Maps.Internal.proto` и публичном `primitive/StructFieldMask.proto`. Последний импортирует `settings/generic/GenericSettings.proto`, поэтому для Go нужен флаг `--go_opt=M...` на этот файл. Разных proto-пакетов с одним `go_package` нет (вывод скрипта: `go_package с несколькими proto-пакетами: {}`).
- Расположение proto описывает README: `../ngp.axxon/BL/bl.grpc.proto/protos/README.md:56-62`.

### 3.2. Количества (вывод `ngp_proto_inventory.py`)

```text
ngp.axxon task/ai-bootstrap 13eb1a57fb
all       {"files": 125, "services": 63, "rpcs": 431, "messages": 1457, "enums": 282, "rpc_kinds": {"server-stream": 80, "unary": 340, "bidi": 8, "client-stream": 3}, "http_annotated": 241}
public    {"files": 113, "services": 54, "rpcs": 401, "messages": 1436, "enums": 281, "rpc_kinds": {"server-stream": 78, "unary": 312, "bidi": 8, "client-stream": 3}, "http_annotated": 241}
internal  {"files": 12, "services": 9, "rpcs": 30, "messages": 21, "enums": 1, "rpc_kinds": {"unary": 28, "server-stream": 2}, "http_annotated": 0}
файлы вне CMake-списка: []
внешние импорты (Primitives/ExternalProto): ['google/api/annotations.proto', 'google/rpc/status.proto']
well-known types (идут с protoc): ['google/protobuf/any.proto', 'google/protobuf/duration.proto', 'google/protobuf/empty.proto', 'google/protobuf/field_mask.proto', 'google/protobuf/struct.proto', 'google/protobuf/timestamp.proto', 'google/protobuf/wrappers.proto']
неразрешённые импорты: []
публичные proto, импортирующие внутренние: []
файлов с option go_package: 122
пакетов protobuf: 41
```

Число 431 RPC совпадает с документом 11. Сообщений скрипт насчитал 1457, документ 11 — 1295: скрипт считает и вложенные сообщения.

Сервисы этапов 0–1 (тот же вывод, сокращено):

| Сервис | Файл:строка | RPC |
|---|---|---|
| `axxonsoft.bl.config.ConfigurationService` | `P/config/ConfigurationService.proto:410` | 12: `ListUnits`, `ListUnitsStream`[поток], `ListUnitsByAccessPoints`, `ListUnitsByAccessPointsStream`[поток], `ChangeConfig`, `ChangeConfigStream`[поток], `BatchGetFactories`, шаблоны, `ListSimilarUnits` |
| `axxonsoft.bl.config.SharedKVStorageService` | `P/config/SharedKeyValueStorage.proto:85` | 4: `ListRecords` и `BatchGetRecords` (устарели), `Commit`, `GetRecordsStream`[поток] |
| `axxonsoft.bl.events.DomainNotifier` | `P/events/Notification.proto:178` | 5: `PullEvents`[поток], `PullDetailedEvents`[поток], `UpdateSubscription`, `DisconnectEventChannel`, `PushDiagnosticEvents` |
| `axxonsoft.bl.events.NodeNotifier` | `P/events/Notification.proto:214` | 6: то же плюс `Ping`[поток] |
| `axxonsoft.bl.auth.AuthenticationService` | `P/auth/Authentication.proto:234` | 12 |
| `axxonsoft.bl.domain.DomainService` | `P/domain/Domain.proto:1063` | 21 |
| `axxonsoft.bl.domain.DomainManager` | `P/domain/DomainManager.proto:9` | 4 |
| `axxonsoft.bl.groups.GroupManager` | `P/groups/GroupManager.proto:78` | 4 |

Внутренний `axxonsoft.bl.config.internal.ConfigurationService.ChangeConfig` — канал между узлами (`P/config/Internal/ConfigurationService.Ancillary.proto:37-39`); бакенду он не нужен.

### 3.3. Готовые сборки и пакеты типов

- **В репозитории нет** npm-пакета, `package.json`, `buf.yaml`, `buf.gen.yaml` или скрипта генерации клиента на Go, TypeScript или Python. Поиск по `git ls-files` дал только `Pack/ProtoFiles/CMakeLists.txt`.
- **Ветки `DANV-8076-add-proto-types-lib` и `DANV-8742-fix-types-package-publish`** не содержат кода генерации. Относительно `13eb1a57fb` они меняют только `ServerSettings.proto` (и одну строку `ServerSettings.cpp`) коммитами «Add proto pipeline probe N» и «Add proto N» (`git diff --stat 13eb1a57fb...origin/<ветка>`). Это пробные изменения для внешнего конвейера CI, который реагирует на правку proto. Имя пакета, реестр и язык из репозитория не видны (открытый вопрос 1).
- **Продуктовая поставка proto — `grpc-proto-files.zip`.** Цель `PACK_ProtoFiles` копирует все публичные proto, proto из gRPC SDK и `root.crt` → `api.ngp.root-ca.crt`, затем упаковывает в zip (`../ngp.axxon/Pack/ProtoFiles/CMakeLists.txt:39-56`, `:63-69`, `:71-84`). Этот архив — готовый вход для генерации клиента, если его выдаёт сборка NGP.

### 3.4. Проверка: генерация без сборки ngp.axxon

В рабочей среде нашёлся `protoc` 3.19.4 из кэша пакета `grpc.tools` 2.47.0. Команда (из `../ngp.axxon/BL/bl.grpc.proto/protos`, вывод — во временный каталог):

```bash
protoc -I. -I../../../Primitives/ExternalProto/protos -I<include protoc> \
  --include_imports --descriptor_set_out=ngp-bl.pb $(find axxonsoft -name '*.proto' | sort)
# exit=0, ngp-bl.pb 383817 байт
protoc ... --python_out=py $(find axxonsoft -name '*.proto' | sort)
# exit=0, 125 файлов *_pb2.py
```

Все 125 файлов компилируются без сборки ngp.axxon. Рабочее дерево ngp.axxon после проверки чистое (`git status --porcelain` — 0 строк). Плагины gRPC для Go, TypeScript и Python в среде не установлены, поэтому заглушки сервисов не генерировались. Это стандартный шаг, но проверить его стоит в первый день (пункт С-1).

### 3.5. Рекомендуемый способ (предложено)

1. Взять proto из `BL/bl.grpc.proto/protos` и `Primitives/ExternalProto/protos` зафиксированного коммита ngp.axxon. Позже их можно брать из `grpc-proto-files.zip` поставки. Копию держать в репозитории бакенда вместе с хэшем коммита-источника: так видно, против какой версии NGP собран клиент.
2. Генерировать только публичные файлы: внутренние бакенду не нужны, а два из них без `go_package`.
3. Go: `buf generate` или `protoc` с `protoc-gen-go` и `protoc-gen-go-grpc`. Пути `go_package` уже заданы, нужен только флаг `M` для `StructFieldMask.proto`. Документ 06 рекомендует Go по другим причинам (раздел 7).
4. TypeScript: `@bufbuild/protobuf` с `protoc-gen-es` и `@connectrpc/connect-node` (транспорт gRPC по HTTP/2) или `@grpc/grpc-js` с `@grpc/proto-loader` без генерации. Python: `grpcio-tools`.
5. В CI бакенда — проверка, что набор proto компилируется, и сверка числа RPC скриптом `ngp_proto_inventory.py` при обновлении коммита NGP.

## 4. RPC этапов 0–1: фактическое поведение по C++

### 4.1. Дерево: `ListUnits`

- Запрос — только список `unit_uids` и маска `display_mode`; страниц, фильтров и поиска нет (`P/config/ConfigurationService.proto:134-146`). Флаги маски: свойства, диапазоны, дочерние объекты, фабрики (`:128-131`).
- Пустой список означает корень `root` (`../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:557-558`; константа — `../ngp.axxon/BL/NativeBL/UnitConfigurator.cpp:20`).
- uid вида `hosts/<узел>/...` NativeBL отправляет на узел `<узел>`; остальные обрабатывает сам (`../ngp.axxon/BL/NativeBL/ConfiguratorUtils.cpp:450-462`). Бакенд может спрашивать любой узел.
- Ответ: `units`, `unreachable_objects` (узел недоступен), `not_found_objects`, `more_data` (`P/config/ConfigurationService.proto:167-179`). Недоступный узел не роняет вызов: его объекты попадают в `unreachable_objects` (`../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:136-143`).
- Для большого дерева есть `ListUnitsStream` с порцией `portion_size`, по умолчанию 100 uid (`../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:100`, `:1760-1766`). Поток шлёт пустые ответы с `more_data=true` как keepalive (`:1787-1792`).
- В обработчике стоит «TODO: check permissions everywhere» (`:1755`). Права проверяют конфигураторы видов: каждый получает сессию пользователя (`:578-592`). Насколько полно — проверить на стенде (С-7).

### 4.2. Запись: `ChangeConfig`

- Запрос: `added`, `changed`, `removed`, `reset_units`, `force_add_units` (`P/config/ConfigurationService.proto:199-207`). Ожидаемой версии в запросе нет.
- NativeBL делит запрос по узлам по uid и рассылает части с таймаутом 60 с (`../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:177-206`, `:2062-2085`). Атомарности между узлами нет.
- На каждом узле запись идёт в цикле до 15 попыток. При конфликте версий узел перечитывает состояние и пишет снова, между попытками ждёт случайно 1–2000 мс (`:2012-2060`). Значит, конфликт версий клиенту не возвращается: последняя запись побеждает.
- Если 15 попыток исчерпаны, узел бросает `INTERNAL` «XCurrentStateChanged» (`:2050-2054`). Сбой или таймаут узла превращается в `CONFIG_ERROR_UNKNOWN` «fanout request has failed» по каждому объекту части (`:146-174`). Клиент получает ответ со статусом OK и списком `failed`; итог для этих объектов неизвестен.
- Худшее время одного вызова — до 60 с на узел (таймаут рассылки). Таймаут бакенда на `ChangeConfig` должен быть больше 60 с, повтор — только после перечитывания объекта (документ 11, раздел 5.2).

### 4.3. Версия: `config_etag`

- `UnitDescriptor.config_etag` заполняет `FillConfigInfo` версией пакета конфигурации (`../ngp.axxon/BL/NativeBL/ConfiguratorUtils.h:187-190`).
- Дочерние объекты получают ту же пару имя пакета и версия, если у них нет своей (`../ngp.axxon/BL/NativeBL/ConfiguratorUtils.cpp:295-310`). Поэтому `config_etag` — версия пакета, общая для его объектов, как и пишет документ 11.

### 4.4. Общее хранилище: `SharedKVStorageService`

| Поведение | Как в коде | Ссылка |
|---|---|---|
| Пространство ключей | Ключ хранится как `roles/<prefix>/<key>`; пустой `prefix` — весь раздел `roles/` | `../ngp.axxon/BL/NativeBL/SharedKVStorageService.cpp:23`, `:30-35` |
| `Commit` | Записи `set` идут в `changeSet.Created` с ревизией клиента, `removed` — в `Removed`; ответ — новые ревизии в `updated` | `:262-299` |
| Конфликт | `EConflict` в поле `error_code` ответа, **статус gRPC — OK**. Три источника: `XRetry`, `XInconsistentChangeSet`, `XCurrentStateChanged`. Повтора нет | `:302-313` |
| Сверка ревизий | Ревизия клиента сравнивается с текущей; пустая ревизия у существующего ключа или непустая у отсутствующего — `XCurrentStateChanged` | `../ngp.axxon/CIS/InfraServer/ConfigSnapshot.cpp:386-399` |
| `GetRecordsStream` | Без `items` и с `ESHKV_STRIPPED` — только имена; с `items` и ревизиями — только изменённые записи (`GetChangedConfig`) | `../ngp.axxon/BL/NativeBL/SharedKVStorageService.cpp:198-240`, `:103-117` |
| Порции | Значение уходит кусками `chunk_data` с `chunk_index` и `total_size_bytes`; по умолчанию 32 КиБ; клиент склеивает куски | `:243-258`; `../ngp.axxon/BL/NativeBL/GrpcHelperFunctions.h:8-42` |
| Перечисление | Без `items` сервис перебирает **все** имена общего репозитория и фильтрует по префиксу | `../ngp.axxon/BL/NativeBL/SharedKVStorageService.cpp:78-89` |
| Права | Проверок прав в файле нет; нужен только действительный токен с активной ролью | поиск `permission|checker` по файлу — пусто; `../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:131-183` |
| Устаревшие RPC | `ListRecords`, `BatchGetRecords` помечены `deprecated` | `P/config/SharedKeyValueStorage.proto:87-88` |

Для бакенда: `Commit` надо проверять по `error_code`, а не по статусу. Перечисление по префиксу стоит O(всех имён репозитория), поэтому частый опрос `GetRecordsStream` без `items` дорог; опрос с известными ревизиями дешевле.

### 4.5. События изменений: подписка

- Сервисы — `DomainNotifier` и `NodeNotifier`, метод `PullEvents(subscription_id, filters)` — поток событий; фильтры меняет `UpdateSubscription` (`P/events/Notification.proto:124-132`, `:178-212`).
- Фильтр — тип события и `subject`; флаг `current_node_events_only` (`P/events/Notification.proto:17-36`).
- `ConfigChangedEvent` (тип 44) — изменение локального пакета: имя пакета, тип, узел, действие, `etag` (`P/events/Events.proto:2067-2101`; преобразование — `../ngp.axxon/BL/NativeBL/EventTransform.cpp:1729-1749`). Через `DomainNotifier` он приходит со всего домена.
- `SharedConfigChangedEvent` (тип 80) и `MacroConfigEvent` (тип 72) — строго локальные: `DomainNotifier` не строит для них доменный фильтр (`../ngp.axxon/BL/NativeBL/DomainNotificationService.cpp:38-68`, `:102`). Имя в событии — полное имя пакета в общем репозитории (`../ngp.axxon/BL/NativeBL/EventTransform.cpp:1751-1777`).
- Поток подписки живёт под токеном пользователя. Как NativeBL ведёт себя, когда токен истекает посреди потока, по коду проверки не видно: проверка идёт на входе вызова (С-4).

## 5. Ссылки документа 11, разделы 3–5

Скрипт `ngp_check_doc11_refs.py` извлекает из разделов 3–5 все ссылки с номером строки, раскрывает сокращения (`P/`, короткие имена файлов, `:N` после предыдущего файла) и проверяет: файл есть, диапазон в пределах файла, в диапазоне есть фрагмент, который подтверждает утверждение. Вывод:

```text
ревизии: {'ngp.axxon': 'task/ai-bootstrap 13eb1a57fb', 'consolem': 'main 590e3cc'}
ссылок с номером строки в разделах 3–5: 62; итог: {'OK': 55, 'CONTENT_MISMATCH': 7}
[CONTENT_MISMATCH] док.11:86 CIS/InfraServer/ConfigSnapshot.cpp:384-393 ожидалось /XCurrentStateChanged/; найдено в строках [394, 398]
[CONTENT_MISMATCH] док.11:102 CIS/InfraServer/SharedDBOperations.cpp:241-280 ожидалось /a new head has been created/; найдено в строках [224]
[CONTENT_MISMATCH] док.11:112 CIS/InfraServer/SharedDBOperations.cpp:241-275 ожидалось /a new head has been created/; найдено в строках [224]
[CONTENT_MISMATCH] док.11:112 CIS/InfraServer/Domain.cpp:447 ожидалось /[Mm]utex|[Ll]ock|[Ss]erializ/; найдено в строках [410, 408, 386]
[CONTENT_MISMATCH] док.11:113 BL/NativeBL/SharedKVStorageService.cpp:196 ожидалось /GetRecordsStream|ListRecords|BatchGetRecords|[Pp]ermission|[Cc]heck/; найдено в строках [195, 198, 199]
[CONTENT_MISMATCH] док.11:127 BL/NativeBL/BookmarkService.cpp:1063 ожидалось /scheduleProtection/; найдено в строках [1064, 1068, 1081]
[CONTENT_MISMATCH] док.11:130 BL/NativeBL/VMDAService.cpp:301 ожидалось /ExecuteQuery/; найдено в строках [296, 307, 277]
```

Разбор семи расхождений (прочитано вручную):

| Строка док. 11 | Ссылка | Что на самом деле | Верная ссылка | Вес |
|---|---|---|---|---|
| 86, 88 | `ConfigSnapshot.cpp:384-393` | Сравнение версий — 391-393, исключение `XCurrentStateChanged` — 394 и 398 | `../ngp.axxon/CIS/InfraServer/ConfigSnapshot.cpp:386-399` | сдвиг, смысл верен |
| 102 | `SharedDBOperations.cpp:241-280` | 241-280 — `Rollback` и чтение данных. Отказ узла при второй голове репозитория («a new head has been created») — в `Prepare` | `../ngp.axxon/CIS/InfraServer/SharedDBOperations.cpp:192-231` | **неверная ссылка**, утверждение подтверждается другими строками |
| 112 | `SharedDBOperations.cpp:241-275` | То же | `../ngp.axxon/CIS/InfraServer/SharedDBOperations.cpp:192-231` | **неверная ссылка** |
| 112 | `Domain.cpp:447` | Строка журнала «Executing transaction … for N nodes». Транзакция действительно охватывает все узлы (`../ngp.axxon/CIS/InfraServer/Domain.cpp:442-499`), но доменной блокировки, которая сериализует фиксации, в этих строках нет | `../ngp.axxon/CIS/InfraServer/Domain.cpp:442-499` для «транзакция на всех узлах»; «сериализуются на весь домен» — не подтверждено | **утверждение без доказательства** |
| 113 | `SharedKVStorageService.cpp:196` | Обработчик `GetRecordsStream` начинается на 198; `Commit` — на 262 (верно). Проверок прав нет во всём файле | `../ngp.axxon/BL/NativeBL/SharedKVStorageService.cpp:198` | сдвиг |
| 127 | `BookmarkService.cpp:1063` | `//scheduleProtection();` — строка 1064, 1063 — комментарий TODO | `../ngp.axxon/BL/NativeBL/BookmarkService.cpp:1063-1064` (так в разделе 8.1) | сдвиг на 1 |
| 130 | `VMDAService.cpp:301` | Вызов `ExecuteQuery` — 296-301, обработчик RPC — 199 | `../ngp.axxon/BL/NativeBL/VMDAService.cpp:199`, `:296` | сдвиг |

Оговорки к 55 совпадениям. Скрипт проверяет наличие ожидаемого фрагмента, а не весь смысл утверждения. Например, `ConfigSnapshot.cpp` действительно сверяет ревизии, но я не прошёл путь вызова от `SharedKVStorageService::Commit` до `BuildCommitRequest` в режиме Hg (открытый вопрос 4).

Вне разделов 3–5 замечено:

- Раздел 6.2: `NotificationService.PullEvents` — такого сервиса нет; верно `DomainNotifier.PullEvents` (`P/events/Notification.proto:178-180`). Номер `:180` в документе совпадает со строкой `rpc PullEvents` в `DomainNotifier`.
- Раздел 1: контракт consolem теперь 0.12.0, а не 0.9.0.

## 6. Стенд для интеграционных тестов: что есть в репозитории

| Что | Есть ли | Ссылка |
|---|---|---|
| Docker-образ NGP | Есть `Setup/docker/next` (один узел) и `Setup/docker/raft`. Образ собирается из готовых пакетов `axxon-next-core`, `axxon-next`, `axxon-detector-pack`, `axxon-drivers-pack`, которые надо положить в `build/` | `../ngp.axxon/Setup/docker/next/README.md:21-34`; `../ngp.axxon/Setup/docker/next/build/Dockerfile:34-37` |
| Сеть контейнера | `network_mode: host`; порты не публикуются (TODO в Dockerfile). Два узла на одном хосте конфликтуют портами; домен из двух узлов — две машины или переопределение портов (проверить) | `../ngp.axxon/Setup/docker/next/docker-compose.template:34`; `../ngp.axxon/Setup/docker/next/build/Dockerfile:56-58` |
| Свежесть | Последний коммит в `Setup/docker/next` — 23.08.2024 (`git log`) | — |
| Пакеты `.deb` | В репозитории нет; их даёт сборка ngp.axxon (`Setup/debian2`) или выпуск | `../ngp.axxon/doc/architecture/DEPLOYMENT/00-DEPLOYMENT.md:99-111` |
| Эмулятор NativeBL, gRPC-заглушка | Нет | поиск `mock|fake|stub` по именам файлов |
| Модульные тесты NativeBL | Есть, 39 файлов в `BL/NativeBL/test`: C++ и заглушки CORBA (`MockConfigSnapShot.h`, `MockSecurityManager.h`, `CorbaMocks/`). Вне сборки NGP не запускаются | `../ngp.axxon/BL/NativeBL/test/MockConfigSnapShot.h` |
| Фикстуры данных конфигурации | Нет готового набора объектов для стенда | — |

Вывод: стенд — установленный NGP из пакетов выпуска на 2 машинах (или ВМ) в одном домене, как требует документ 11 (раздел 9.2). Бакенду для своих модульных тестов нужна собственная заглушка gRPC по тем же proto (предложено): генерация из того же набора даёт серверные заглушки бесплатно.

## 7. Проверить на стенде: этап 0

| # | Приоритет | Что проверить | Почему | Чем |
|---|---|---|---|---|
| С-1 | P0 | Клиент на выбранном языке собирается из публичных proto и вызывает `AuthenticateEx2` и `DomainService.ListNodes` на `127.0.0.1:20109` с `root.crt` и именем `localhost` | Без этого нет ничего | Сгенерированный клиент |
| С-2 | P0 | `ListUnits` с пустым списком отдаёт корень и узлы; формат uid `hosts/<узел>/...` | Основа индекса домена | `ListUnits(display_mode=VM_WITH_SUB_UNITS)` |
| С-3 | P0 | Фактический срок токена на стенде (`NGP_AUTH_TOKEN_TTL_SECONDS`) и работа `RenewSession2` | 300 с по умолчанию ломает длинные операции | `AuthenticateEx2` → ожидание → вызов → `RenewSession2` |
| С-4 | P0 | Что происходит с открытым `PullEvents`, когда токен истекает | Живые обновления держатся на потоке | Подписка дольше срока токена |
| С-5 | P0 | Токен, выданный узлом A, принимается узлом B | Вход на любой сервер (документ 11, раздел 11) | Вызов на B с токеном A |
| С-6 | P1 | `ConfigChangedEvent` приходит со всех узлов через `DomainNotifier`; какой `subject` у события | Обновление индекса | Правка объекта на другом узле |
| С-7 | P1 | `ListUnits` пользователем без прав видит только разрешённое | `TODO: check permissions` в обработчике | Пользователь с ограниченной ролью |
| С-8 | P1 | Время `ListUnits`/`ListUnitsStream` на всём домене | Построение индекса (документ 11, раздел 11) | Замер |
| С-9 | P1 | `SharedKVStorageService.Commit` под префиксом `configurator`: ревизии, `EConflict` при старой ревизии, «создать, если нет» с пустой ревизией | Основа версий этапа 1 | Две записи подряд с одной ревизией |
| С-10 | P2 | `SharedConfigChangedEvent` на узле-реплике и его `name` для ключа `roles/configurator/...` | Документ 11, раздел 6.2 | Запись на A, подписка на B |
| С-11 | P2 | Keepalive клиента 60 с не вызывает разрыва соединения сервером | Стабильность канала | Простой канала 10 мин |
| С-12 | P2 | Поведение NativeBL до входа узла в домен (`UNAVAILABLE`) при перезапуске NGP | Повторы при старте | Перезапуск службы |

## 8. Открытые вопросы

1. Что публикует внешний конвейер `DANV-8076`/`DANV-8742` (npm-пакет типов? имя, реестр, язык) — у владельцев NGP.
2. Как бакенд держит подписку на события и длительные операции дольше 300 с без служебной учётки: продление токена пользователя или служебная сессия только для чтения событий. Это решение владельца, оно касается принципа 5 документа 11.
3. Кто выдаёт cookie `session` на этапе 0: временный вход в бакенде (раздел 2.4) или сразу доработка HttpPlugin.
4. Проходит ли запись `SharedKVStorageService.Commit` в режиме Hg через `ConfigSnapshot::BuildCommitRequest` — путь вызова не прослежен.
5. Есть ли доменная сериализация фиксаций общего хранилища (утверждение документа 11, раздел 3.3) — ссылка его не подтверждает.
6. Как бакенд, подключаясь к другому узлу по сети, отличает узел своего домена от любого узла NGP, если корневой центр общий для всех установок.

## Приложение. Команды

```bash
python3 notes/14-работа/ngp_proto_inventory.py     # реестр proto → ngp-proto-inventory.json
python3 notes/14-работа/ngp_check_doc11_refs.py    # ссылки док. 11 → ngp-doc11-refs.json; --dump печатает диапазоны
python3 notes/14-работа/ngp_audit_links.py         # ссылки этого документа: файл есть, строки в пределах
```
