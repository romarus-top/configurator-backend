# Интеграция бакенда конфигуратора в NGP (v2)

Статус: проект для обсуждения с владельцами NGP, WebUI и бакенда конфигуратора. Исследование проверяет исходную схему по коду NGP и не предполагает, что доработки уже сделаны.

Документ продолжает [04-архитектура-http-api-ngp.md](04-архитектура-http-api-ngp.md), [05-адаптер-ngp.md](05-адаптер-ngp.md) и [06-grpc-подключение-адаптера-ngp.md](06-grpc-подключение-адаптера-ngp.md). Здесь рассматриваются новые вопросы: обязательный плагин HttpServer, переадресация всего контракта WebUI и управление отдельным процессом.

**Изменения относительно первой версии.** Управление жизненным циклом сервиса бакенда больше не считается заданным через `plugins-support`: раздел 6 описывает три равноправных сценария (A — `plugins-support`, B — системный менеджер служб systemd / Windows Service, C — дочерний процесс под управлением HttpPlugin через `ChildProcess`) с их сравнением и рекомендацией. Все схемы встроены как SVG-изображения из каталога `diagrams/`; их Mermaid-исходники продублированы свёрнутыми блоками под каждой схемой и являются источником истины — правьте диаграмму прямо в этом файле, а SVG перегенерируйте скриптом `diagrams/regen.py`. Сравнительное ревью выбора механизма — в [07-интеграция-бакенда-конфигуратора-в-ngp-review-glm-5.3.md](07-интеграция-бакенда-конфигуратора-в-ngp-review-glm-5.3.md).

## 1. Краткий вывод и рекомендуемая архитектура

### 1.1. Решение

Исходная схема реализуема, но текущий NGP не пропускает весь контракт без изменений. Проект предлагает сохранить два компонента и добавить точечные доработки:

1. Зарегистрировать в HttpPlugin обработчик `/backend/api`. Плагин HttpServer будет только проверять входной запрос и пересылать его одному фиксированному сервису бакенда.
2. Расширить `CIS/HttpServer`: добавить `PATCH`, нужные HTTP-статусы, потоковую отмену и формирование ошибок `application/problem+json` на границе аутентификации.
3. Написать новый асинхронный HTTP-прокси с потоковым ответом. Существующие клиенты NGP не сохраняют одновременно статусы, заголовки, SSE и отмену.
4. Запустить сервис бакенда по одному из трёх сценариев жизненного цикла (раздел 6): A — `plugins-support`, B — системный менеджер служб (systemd / Windows Service), C — дочерний процесс HttpPlugin через `ChildProcess`. Для первого среза в составе пакета NGP рекомендуется сценарий A; сценарии B и C проработаны как альтернативы. Способ публикации адреса HTTP-сервера зависит от сценария (раздел 5.1).
5. Добавить серверные cookie-сессии. Плагин HttpServer будет хранить JWT на узле NGP, а WebUI получит только непрозрачную cookie `session`.

Между плагином HttpServer и сервисом бакенда рекомендуется **HTTP/1.1 по TCP loopback без TLS** для локального режима. Этот канал сохраняет внешний контракт без второго RPC-протокола и естественно передаёт SSE. Loopback закрывает доступ из сети. TLS здесь не заменяет ограничение адреса и требует отдельной выдачи сертификатов, поэтому первый срез он не оправдывает.

Сервис бакенда подключается к NativeBL напрямую по gRPC over TLS и передаёт `auth_token` пользователя. NGP не имеет анонимного доверенного локального канала. Системный токен, который процесс получает от механизма жизненного цикла (в сценарии A — от `plugins-support`), нельзя использовать для пользовательских операций: системная роль получает неограниченные права (`ngp.axxon/BL/NativeBL/PermissionsIO.cpp:716`). JWT остаётся на сервере и не попадает в WebUI.

![Общая архитектура: WebUI, плагин HttpServer, сервис бакенда, NativeBL и механизм жизненного цикла](diagrams/01-overall-architecture.svg)

<details>
<summary>Mermaid-исходник схемы</summary>

```mermaid
flowchart LR
    UI[WebUI конфигуратора] -->|"HTTP или HTTPS<br/>cookie session"| Plugin[Плагин HttpServer]
    Plugin -->|"HTTP/1.1 по TCP loopback<br/>JWT внутри узла"| Backend[Сервис бакенда]
    Backend -->|"gRPC over TLS<br/>auth_token пользователя"| NativeBL[NativeBL NGP]
    Lifecycle["Механизм жизненного цикла — раздел 6<br/>A: PluginsLauncher / Watchdog<br/>B: systemd / Windows Service<br/>C: HttpPlugin через ChildProcess"] -->|"Запуск и перезапуск,<br/>доставка конфигурации"| Backend
    Backend -.->|"Адрес HTTP-сервера:<br/>A: LocalServiceCatalog<br/>B: конфигурация NGP (фиксированный порт)<br/>C: handshake через stdout"| Plugin
```

</details>

### 1.2. Что подтверждено, предложено и неизвестно

| Категория | Выводы |
|---|---|
| Код подтверждает | HttpServer выбирает обработчик по самому длинному префиксу, запускает перехватчики и умеет асинхронно писать ответ. `plugins-support` запускает исполняемый файл, перезапускает его и передаёт адрес, TLS-конфигурацию и системный токен. `ChildProcess` умеет порождать процесс, перенаправлять его вывод в журнал и завершать его. NativeBL требует `auth_token` для предметных RPC. |
| Проект предлагает | Локальный HTTP-прокси, публикацию адреса и жизненный цикл по одному из трёх сценариев раздела 6, адаптер жизненного цикла в сервисе бакенда, серверные cookie-сессии и перечисленные доработки NGP. |
| Осталось неизвестным | Выбор сценария жизненного цикла для первого среза (рекомендация — в 6.4), способ доставки TLS-конфигурации NativeBL в сценариях B и C, точное место выдачи cookie при существующем входе NGP, необходимость сохранять cookie-сессии при перезапуске HttpServer, допустимость предварительной проверки версии вместо строгого compare-and-set, долговечность журнала операций и объём контракта, который каждая версия NGP сможет объявить. |

Текущий `client.js` уже использует cookie `session` для обычных запросов и SSE. Проект сохраняет его без изменений: сервер выдаёт cookie при входе, а новый перехватчик HttpServer заменяет её на JWT из серверного хранилища. Bearer JWT и `auth_token` в query не нужны WebUI (`consolem/api/client.js:20`, `consolem/api/client.js:44`).

## 2. Требования и ограничения

### 2.1. Весь контракт влияет на транспорт

`openapi.json` содержит 86 продуктовых операций и 3 операции тестового стенда. Разбор файла даёт 33 `GET`, 35 `POST`, 5 `PUT`, 7 `PATCH` и 9 `DELETE`. Транспорт должен поддерживать весь набор, даже если первый срез объявит только чтение камер (`consolem/api/README.md:46`).

| Требование | Источник и следствие |
|---|---|
| JSON и `application/problem+json` | Клиент отправляет JSON и разбирает JSON-ответы. Ошибки содержат машинный `code`, поэтому пустой ответ NGP при отказе аутентификации не соответствует контракту (`consolem/api/client.js:20`, `consolem/api/openapi.json:8425`). |
| `ETag` и `If-Match` | Изменение требует `If-Match`; ответ возвращает непрозрачную версию в `ETag`. Прокси не должен вычислять или менять значения (`consolem/api/BACKEND.md:105`). |
| Статусы `409`, `412`, `422`, `428` | Контракт использует их для занятости, конфликта версии, проверки тела и отсутствия условия. Их нельзя заменить общими `400` или `500` (`consolem/api/openapi.json:319`, `consolem/api/openapi.json:8425`). |
| Длительные операции | Запрос возвращает `202`, а ход приходит через SSE. Групповые запросы содержат `idempotencyKey`, поэтому разрыв не разрешает автоматический повтор записи (`consolem/api/BACKEND.md:114`). |
| SSE с досылкой | `GET /stream` принимает `Last-Event-ID`; сервер досылает пропущенное или отправляет `stream.reset`. Сообщения содержат `id:` и `data:`, но не `event:` (`consolem/api/openapi.json:4035`). |
| Cookie и язык | Нормативная схема безопасности использует cookie `session`. Клиент вызывает `fetch` и `EventSource` с credentials. `Accept-Language` нужен NativeBL для локализации (`consolem/api/openapi.json:4364`, `ngp.axxon/mmss/HttpPlugin/GrpcReader.h:216`). |
| Частичные возможности | `GET /reference` объявляет поддержанные операции. Неподдержанная операция отвечает `404 NO_ROUTE`; объявленная операция обязана соблюдать контракт целиком (`consolem/api/BACKEND.md:179`). |

Три маршрута `/test/*` нужны только тестовому стенду. Плагин HttpServer может физически передавать их стенду по тому же префиксу, но продуктовый сервис должен отключать их и возвращать `404 TEST_SUPPORT_OFF` (`consolem/api/openapi.json:8448`).

### 2.2. URL-префикс

OpenAPI задаёт переменную `baseUrl`, а не фиксированный абсолютный адрес (`consolem/api/openapi.json:12`). Сборка WebUI размещает страницу под `/backend/` и записывает относительный адрес `api` в `<meta name="consolem-api">`. Браузер разрешает его относительно страницы и получает `/backend/api` (`consolem/index.html:2093`, `consolem/api/client.js:17`).

Поэтому проект выбирает:

- `/backend/` — размещение статических файлов WebUI;
- `/backend/api` — единственный префикс API конфигуратора;
- `<HttpServer Prefix>/backend/api` — внешний адрес, если NGP задаёт общий `HttpServerConfig.Prefix`;
- `/devices/{id}?...` — путь и query, которые плагин передаёт сервису бакенда без `/backend/api`.

`IHttpServer.Install` добавляет обработчик в контекст общего префикса, а `SetPrefix` сохраняет его в сервере (`ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:636`, `ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:669`). Плагин должен зарегистрировать `/backend/api` с `registerWithoutPrefix = false`, чтобы не открыть второй адрес вне правил NGP.

### 2.3. Границы решения

WebUI реализует экран и черновики. Плагин HttpServer не содержит предметной логики и не открывает `/grpc` или произвольные внутренние адреса. Сервис бакенда реализует контракт, собирает проекции и управляет операциями. NativeBL хранит основную конфигурацию, проверяет права и обрабатывает секреты.

Локальный режим обязателен. Центральный режим должен сохранить тот же внешний API, но первый срез не добавляет удалённый кластерный реестр, mTLS между центральными компонентами или федерацию удостоверений.

## 3. Подтверждённые механизмы NGP

### 3.1. Регистрация обработчика и перехватчики

`FindServlet` сравнивает префиксы и выбирает самое длинное совпадение (`ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:910`). Регистрация `/backend/api` поэтому накроет все маршруты контракта и не потребует 89 отдельных обработчиков. Новый обработчик должен дополнительно проверить границу префикса: после `/backend/api` допустимы только конец пути или `/`. Сам `FindServlet` такой границы для обработчика не проверяет.

HttpPlugin создаёт сервер на `0.0.0.0`, регистрирует обработчики и затем устанавливает общий префикс (`ngp.axxon/mmss/HttpPlugin/Service.cpp:248`, `ngp.axxon/mmss/HttpPlugin/Service.cpp:338`). Для API конфигуратора потребуется новый C++-обработчик в составе HttpPlugin или связанной с ним библиотеки. `plugins-support` не внедряет обработчик в чужой процесс.

До обычного запроса к плагину выполняются:

1. RTSP-прокси как перехватчик, но он пропускает чужой путь;
2. перехватчик доверенного IP, затем специальная подписанная ссылка, Bearer и Basic;
3. статистический перехватчик;
4. общая проверка `UNRESTRICTED_ACCESS` или `FEATURE_ACCESS_WEB_UI_LOGIN` через NativeBL.

Порядок виден в регистрации (`ngp.axxon/mmss/HttpPlugin/Service.cpp:331`, `ngp.axxon/mmss/HttpPlugin/Service.cpp:340`). Проверки IP-фильтра в перехватчике сейчас закомментированы, поэтому он только вызывает следующий перехватчик (`ngp.axxon/mmss/HttpPlugin/TrustedIpList.cpp:50`). Проверка права входа не заменяет предметные права (`ngp.axxon/mmss/HttpPlugin/RightsInterceptor.cpp:31`). Плагин HttpServer должен принимать только `LOGIN_PASSWORD_AUTH_SESSION_ID` с непустым пользователем и JWT. Подписанная медиа-ссылка создаёт `TOKEN_AUTH_SESSION_ID`, а общая проверка пропускает её без прав; такой режим нельзя превращать в вызов конфигуратора (`ngp.axxon/mmss/HttpPlugin/UrlBuilder.cpp:222`, `ngp.axxon/mmss/HttpPlugin/RightsInterceptor.cpp:33`).

При включённом CORS сервер отвечает на `OPTIONS` до перехватчиков. Он возвращает `Access-Control-Allow-Origin: *` вместе с `Access-Control-Allow-Credentials: true`; браузер не принимает такое сочетание для запроса с credentials. Код также проверяет ошибочное имя `Header Access-Control-Request-Method` (`ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:765`). Размещение WebUI и API на одном origin устраняет preflight. Для тестового стенда с другим origin потребуется отдельная корректная CORS-настройка, а не текущий общий режим NGP.

### 3.2. Что HttpServer сохраняет, а что блокирует

| Свойство | Подтверждённое поведение | Вывод |
|---|---|---|
| Путь и query | `IRequest` возвращает `GetPathInfo`, декодированную query через `GetQuery`, исходный адрес через `GetDestination`, заголовки и тело (`ngp.axxon/CIS/HttpServer/include/HttpServer/HttpRequest.h:34`, `ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:189`). | Прокси должен извлечь исходную query из `GetDestination`. Повторная сборка из multimap или `GetQuery` может изменить кодирование. |
| `GET`, `POST`, `PUT`, `DELETE`, `OPTIONS` | `DemuxMethod` вызывает соответствующие методы обработчика (`ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:328`). | Нужна только регистрация обработчика. |
| `PATCH` | `IServlet` не объявляет `Patch`, а `DemuxMethod` возвращает `400` для неизвестного метода (`ngp.axxon/CIS/HttpServer/include/HttpServer/IServlet.h:18`, `ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:328`). | Требуется доработка интерфейса и диспетчера. |
| JSON-тело | Сервер читает тело в `std::vector<uint8_t>` до вызова обработчика. | Тело JSON сохраняется, но потоковой загрузки нет. Контракту она не нужна. |
| Размер запроса | Декларированный `Content-Length` ограничен 10 МиБ (`ngp.axxon/CIS/HttpServer/src/HttpServerImpl.h:19`, `ngp.axxon/CIS/HttpServer/src/HttpServerImpl.h:97`). | Нужно проверить реальные пакеты прав. |
| Тело без `Content-Length` | При нулевом или отсутствующем `Content-Length` сервер сразу вызывает обработчик с пустым телом (`ngp.axxon/CIS/HttpServer/src/HttpServerImpl.h:80`). | Chunked-тело требует доработки, если проверка покажет такой способ отправки. |
| Заголовки запроса | Сервер копирует все заголовки в контейнер без учёта регистра имён (`ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:200`, `ngp.axxon/CIS/HttpServer/include/HttpServer/HttpHeaders.h:43`). | `If-Match`, `Last-Event-ID`, `Accept-Language` и cookies доступны плагину. |
| Заголовки ответа | `IResponse` поддерживает множественные заголовки и их запись до тела (`ngp.axxon/CIS/HttpServer/include/HttpServer/HttpResponse.h:48`). | `ETag`, `Content-Type` и другие end-to-end заголовки можно сохранить. Hop-by-hop заголовки надо отфильтровать. |
| HTTP-статусы | `SetStatus` принимает закрытый enum; отображение не содержит `409`, `412`, `422`, `428` (`ngp.axxon/CIS/HttpServer/include/HttpServer/HttpResponse.h:18`, `ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:45`). | Требуется расширить статусный интерфейс и отображение. |
| Ошибки аутентификации | Basic возвращает пустой `401`, общий отказ прав — пустой `403` (`ngp.axxon/CIS/HttpServer/src/BasicAuthInterceptor.cpp:68`, `ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:816`). | Для префикса конфигуратора нужен `application/problem+json` с согласованным кодом. |
| Длительный ответ | `AsyncWrite` пишет буферы последовательно; `FlushHeaders` отправляет заголовки заранее (`ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:403`, `ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:458`). | Потоковый ответ возможен. Общего тайм-аута ответа в интерфейсе нет. |
| Backpressure | Пока идёт запись, сервер ставит новые буферы в очередь без ограничения (`ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:423`, `ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:514`). | Прокси должен читать следующий фрагмент только после завершения предыдущей записи. |

### 3.3. SSE и отмена

HttpPlugin уже формирует SSE для server-streaming RPC: он отправляет `text/event-stream`, `Cache-Control: no-cache`, `Connection: keep-alive` и пишет каждое событие отдельным `AsyncWrite` (`ngp.axxon/mmss/HttpPlugin/ProtoHelper.h:135`). Это подтверждает возможность потоковой отдачи без буферизации всего потока, но не даёт готового HTTP-прокси.

`IRequest` и `IResponse` не предоставляют сигнал отключения клиента. Ошибка `AsyncWrite` появится только при записи. Следовательно, длительный unary-запрос без ответных байтов нельзя гарантированно отменить при закрытии браузером соединения. Для контракта нужен новый callback разрыва в `HttpServer`, который прокси свяжет с отменой upstream-запроса и gRPC-контекста. SSE также нужен heartbeat: он обнаруживает разрыв при следующей записи и не даёт инфраструктуре считать соединение бездействующим.

### 3.4. Аутентификация и метаданные

Bearer-перехватчик извлекает JWT из `Authorization` или query `auth_token`, сохраняет токен в `AuthSession` и получает пользователя из полезной нагрузки (`ngp.axxon/mmss/HttpPlugin/BearerAuthInterceptor.cpp:78`). Общая проверка прав затем вызывает NativeBL с этим токеном. Cookie `Agent-Name` влияет только на определение веб-клиента; cookie `session` пока не участвует в аутентификации (`ngp.axxon/CIS/HttpServer/include/HttpServer/HttpHeaders.h:173`).

Передавать JWT в query не следует. HttpServer формирует журнальную строку с полным `req.destination`, включая query (`ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:32`, `ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:820`). Поэтому проект добавляет серверную cookie-сессию вместо Bearer JWT в браузере. Существующие `fetch(..., credentials: "include")` и `EventSource(..., { withCredentials: true })` продолжат отправлять cookie без изменений WebUI (`consolem/api/client.js:20`, `consolem/api/client.js:44`). Подробный механизм описан в разделе 7.4.

### 3.5. Готового HTTP-прокси в NGP нет

`ProxyServlet` вручную пересылает RTSP на `127.0.0.1` и умеет читать поток, но не разбирает HTTP-ответ, его статус и заголовки (`ngp.axxon/mmss/HttpPlugin/ProxyServlet.cpp:344`). `Primitives/HttpClient` использует cpp-netlib и возвращает готовое тело (`ngp.axxon/Primitives/HttpClient/include/HttpClient/HttpClient.h:16`). Curl-клиент вызывает синхронный `curl_easy_perform`; в режиме callback он подменяет обработчик заголовков и не предоставляет отмену (`ngp.axxon/Primitives/CloudUtils/HttpClient.cpp:62`, `ngp.axxon/Primitives/CloudUtils/HttpClient.cpp:121`). Его журнал также выводит тело и заголовки запроса, что недопустимо для JWT и секретов (`ngp.axxon/Primitives/CloudUtils/HttpClient.cpp:134`).

Boost.Beast уже применяется в `ConsulUtils`, но там ответ читается целиком в `string_body` (`ngp.axxon/Primitives/ConsulUtils/src/AsyncConsulRequest.cpp:93`, `ngp.axxon/Primitives/ConsulUtils/src/AsyncConsulRequest.cpp:248`). Проект может использовать Beast как библиотеку, но не этот обработчик как готовый прокси.

## 4. Варианты межсервисного взаимодействия

| Критерий | Локальный HTTP | gRPC между компонентами | Вызов внутри процесса NGP | CORBA, stdin/stdout, каталог |
|---|---|---|---|---|
| Внешние методы, статусы, заголовки | Сохраняются напрямую после доработки HttpServer | Нужен второй контракт с эквивалентной семантикой | Сохраняются без IPC | Потребуют отдельного HTTP-подобного протокола |
| SSE и досылка | Потоковый HTTP естественно передаёт сообщения | Поддерживает streaming, но `Last-Event-ID` и SSE придётся моделировать отдельно | Возможны напрямую | Не подходят как основной канал |
| Сложность | Нужен один прокси | Нужны proto, два gRPC-сервера/клиента и преобразование 86 операций | Меньше компонентов, но сильная связанность | Нужны новые соглашения |
| Личность и метаданные | JWT и HTTP-заголовки передаются явно | Нужны metadata и новый контракт | Доступен `AuthSession` | Нужен отдельный безопасный формат |
| Изоляция от NGP | Сервис видит только OpenAPI и публичные proto | Сервис зависит от нового внутреннего proto | Сервис исчезает как отдельный процесс | Сервис зависит от внутренних механизмов NGP |
| Отмена и разрывы | HTTP close и отмена upstream | gRPC deadline/cancellation | Нет сетевого разрыва между компонентами | Требуют отдельной реализации |
| Локальная безопасность | Loopback; JWT остаётся обязательным | Нужны credentials и защита канала | Общий процесс и общие права | Сложно ограничить и аудировать |
| Центральное развитие | HTTPS без смены внешнего API | Возможно, но внешний API всё равно нужен | Потребует выделения процесса | Потребует новой сетевой архитектуры |

**Вывод:** локальный HTTP требует меньше новых соглашений и лучше изолирует сервис бакенда. gRPC оправдан между сервисом и NativeBL, где уже есть публичные proto. Переносить внешний HTTP-контракт в специальный gRPC-протокол между плагином и сервисом не следует.

Способ запуска процесса (раздел 6) — отдельное решение, не влияющее на выбор транспорта. `PluginsProvider` решает только управление процессом, `LocalServiceCatalog` — обнаружение адреса (оба — механизм сценария A). Их не нужно превращать в канал предметных запросов.

## 5. Оценка локального HTTP-сервера

### 5.1. Явная рекомендация

Сервис бакенда должен сам поднять HTTP-сервер на `127.0.0.1:0` в сценариях A и C: операционная система выберет свободный порт в момент bind, поэтому не появится отдельная гонка выбора порта. Публикация адреса зависит от сценария:

| Сценарий | Выбор порта | Публикация адреса |
|---|---|---|
| A — `plugins-support` | Динамический: bind `127.0.0.1:0` | Регистрация `ServiceInfo` с типом `HTTP`, стабильным идентификатором и меткой `configurator-backend` через `ServiceDiscovery` (`ngp.axxon/mmss/plugins-support/PluginsRepLoader/protos/plugins/plugins-support/v1/ServiceDiscovery.proto:6`). `PluginsRPCService` регистрирует сервисы из `ListServices` и удаляет их при завершении (`ngp.axxon/mmss/plugins-support/PluginsLauncher/PluginsService.cpp:295`, `ngp.axxon/mmss/plugins-support/PluginsLauncher/PluginsService.cpp:641`). |
| B — systemd / Windows Service | Фиксированный порт из конфигурации NGP (или сокет юнита при socket activation) | Адрес известен заранее и читается плагином из конфигурации NGP; каталог сервисов не участвует. Требуется небольшая доработка: поле адреса в конфигурационной единице или `HttpServerConfig`. |
| C — ChildProcess в HttpPlugin | Динамический: bind `127.0.0.1:0` | Строка handshake в stdout процесса (например, `CONFIGURATOR_BACKEND_READY {"address":"127.0.0.1:47512"}`); плагин разбирает её и кэширует адрес. Каталог сервисов не участвует. |

`LocalServiceCatalog` уже имеет тип `HTTP`, фильтры по типу, идентификатору и тегам, а также подписку на изменения (`ngp.axxon/CIS/InfraServer_IDL/LocalServiceCatalog.h:21`, `ngp.axxon/CIS/InfraServer_IDL/LocalServiceCatalog.h:173`) — это готовая инфраструктура для сценария A. В сценариях B и C она не нужна: адрес либо статичен (B), либо передаётся напрямую (C).

Во всех сценариях плагин HttpServer должен принимать только ожидаемый адрес: запись каталога с типом `HTTP`, идентификатором и меткой `configurator-backend` и loopback-адресом (A), адрес из конфигурации с обязательной проверкой loopback (B) или адрес из handshake с проверкой loopback (C).

TCP loopback предпочтительнее Unix domain socket для первого среза: клиентские библиотеки NGP уже работают с TCP, а язык сервиса можно выбрать без платформенных ограничений. UDS упростил бы права через файловую систему и убрал порт, но в сценарии A потребовал бы нового адресного формата в каталоге, а в сценарии C — отдельной поддержки в плагине. Сценарий B — единственный, где UDS практически бесплатен: `ListenStream=` юнита systemd передаёт готовый сокет без формата каталога. UDS можно рассмотреть позже как усиление, а не как необходимость.

### 5.2. TLS и доступ в обход плагина

Внешняя сеть не увидит сокет `127.0.0.1`. Поэтому извне обойти плагин HttpServer нельзя. Локальный процесс всё же может обратиться к сервису напрямую, но каждый предметный вызов продолжит требовать действительный JWT и пройдёт права NativeBL.

Первый срез не требует отдельной service-to-service аутентификации: компоненты входят в одну границу доверия узла NGP, а новая общая системная сессия только увеличила бы права. Если модель угроз включает непривилегированные процессы на том же узле, следующий этап должен добавить одноразовый секрет запуска или UDS с правами файла. Это решение нужно принять до промышленного выпуска, а не скрывать за формальным наличием TLS. Сценарий B дополнительно даёт стандартные механизмы изоляции (выделенная учётная запись, `NoNewPrivileges`, лимиты юнита), недоступные в A и C без доработок.

### 5.3. Правила проксирования

Плагин HttpServer должен:

1. Принять только разрешённые методы и путь под `/backend/api`.
2. Удалить входные служебные заголовки `x-ngp-*`, чтобы браузер не подменил личность или адрес.
3. Взять JWT только из проверенной `AuthSession`, а не из заявленного `X-User`.
4. Передать `Authorization: Bearer <JWT>`, метод, `GetPathInfo`, исходную query из `GetDestination` и тело.
5. Сохранить `Content-Type`, `Accept`, `If-Match`, `Last-Event-ID`, `Accept-Language` и необходимые cookies тестового режима.
6. Передать вычисленный `GetForwardedIp` во внутреннем заголовке исходного адреса. Сервис бакенда превратит его в `x-ngp-request-origin-address` для gRPC.
7. Задать `x-ngp-client-type: web` при вызове NativeBL, чтобы сохранить семантику веб-клиента (`ngp.axxon/Primitives/GrpcHelpers/src/NgpMetadata.cpp:168`).
8. Вернуть числовой статус, `Content-Type`, `ETag` и остальные end-to-end заголовки без изменения.
9. Удалить `Connection`, `Keep-Alive`, `TE`, `Trailer`, `Transfer-Encoding`, `Upgrade` и proxy-заголовки. Прокси сам решит, как передать длину или поток.
10. Применять короткий connect timeout, предметный deadline обычных вызовов и бесконечный общий timeout для SSE с heartbeat. Наследовать 10-секундный тайм-аут HttpPlugin для всего контракта нельзя (`ngp.axxon/mmss/HttpPlugin/GrpcHelpers.cpp:123`).

Плагин не должен нормализовать JSON, менять SSE-сообщения или повторять запись после ошибки соединения. Потеря ответа после возможной записи означает неизвестный исход. Сервис бакенда выяснит его чтением состояния и журналом `idempotencyKey`.

### 5.4. Недоступность и перезапуск

| Событие | Поведение |
|---|---|
| Сервис ещё не готов | Плагин возвращает `503 application/problem+json`, не ставит запрос в собственную очередь и не переключается на другой адрес. |
| Сервис упал до ответа | Плагин закрывает ответ с ошибкой. Для записи исход неизвестен; автоматический повтор запрещён. |
| Сервис упал во время SSE | Плагин закрывает downstream-поток. WebUI переподключается с последним `Last-Event-ID`. |
| Сервис перезапустился | A: регистрируется новый HTTP-адрес, плагин получает обновление каталога и направляет новые запросы туда. B: адрес не меняется; плагин видит неготовность через локальную проверку `/health` и возобновляет передачу после готовности. C: плагин сам перезапускает процесс, читает новый handshake и направляет запросы на новый адрес. |
| Старый идентификатор SSE потерян | Сервис отправляет `stream.reset`; WebUI перечитывает снимки по контракту. |

Код `CONNECTION_FAILED` уже есть в контракте, но описание ограничивает его NAS и бакетом (`consolem/api/openapi.json:8452`). Владельцам контракта нужно разрешить применение этого кода к недоступности локального сервиса и NativeBL либо добавить отдельный код до реализации прокси.

## 6. Сценарии жизненного цикла сервиса бакенда

### 6.0. Общие требования любого сценария

Независимо от выбранного механизма, контракт процесса сервиса одинаков — это позволяет сохранить ядро сервиса NGP-агностичным и запускать один и тот же бинарник в любом сценарии, а также напрямую в dev/CI:

- **готовность** объявляется только после bind HTTP-сервера, чтения TLS-конфигурации и первичной проверки NativeBL — до этого сервис не считается готовым ни для плагина, ни для механизма надзора;
- **graceful stop**: по сигналу остановки сервис быстро закрывает новые запросы, отменяет gRPC-вызовы, завершает SSE и сохраняет технический журнал;
- **секреты** не передаются через аргументы командной строки (их видно в `ps`), не пишутся в журнал и стираются из памяти после создания канала;
- **журналы** — структурированные события без тел запросов, cookies, JWT и значений секретных свойств;
- запуск должен выдерживать **временную недоступность NativeBL** на старте (деградация вместо падения);
- падение NativeBL не должно само по себе перезапускать сервис бакенда.

### 6.1. Сценарий A: `plugins-support`

#### Что механизм умеет

`PluginsLauncher` создаёт `PluginWatchdog` и `PluginsRPCService` для каждой настроенной единицы плагина (`ngp.axxon/mmss/plugins-support/PluginsLauncher/PluginsApp.cpp:268`). Watchdog запускает программу по имени из каталога пакета, передаёт `--ip` и `--port`, затем отправляет в stdin команды `grpc-channel`, `authorization`, `encrypted-data` и PostgreSQL (`ngp.axxon/mmss/plugins-support/PluginsLauncher/PluginWatchdog.cpp:147`).

Манифест `PluginSettings` объявляет типы `common` и `grpc`, имя, аргументы и свойства (`ngp.axxon/mmss/plugins-support/PluginsRepLoader/protos/plugins/serialization/v1/plugin_settings.proto:109`). Текущий запуск всё равно ожидает gRPC-протокол `PluginsProvider`, поэтому произвольный исполняемый файл без адаптера не подходит. Язык может отличаться от C++: контракт имеет `go_package`, а канал не требует C++ ABI (`ngp.axxon/mmss/plugins-support/PluginsRepLoader/protos/plugins/plugins-support/v1/PluginsProvider.proto:1`). В репозитории нет полноценной реализации внешнего процесса на другом языке; тест содержит только пустой C++-каркас (`ngp.axxon/mmss/plugins-support/PluginsLauncher/test/utPluginsService.h:15`).

Реальный потребитель `NativeBL/PluginConfigurator` показывает связь с конфигурацией узла. Он сохраняет `PluginSettings`, преобразует признак активности в `STARTUP_TYPE_AUTO` или `STARTUP_TYPE_DISABLED` и публикует имя и тип внешнего процесса в offers (`ngp.axxon/BL/NativeBL/PluginConfigurator.cpp:82`, `ngp.axxon/BL/NativeBL/PluginConfigurator.cpp:92`). Изменения свойств он передаёт через `ChangeUnit` (`ngp.axxon/BL/NativeBL/PluginConfigurator.cpp:264`). Жизненный цикл сервиса бакенда связывается с его конфигурационной единицей и узлом NGP.

![Сценарий A: запуск сервиса через plugins-support и обнаружение адреса через LocalServiceCatalog](diagrams/02-scenario-a-plugins-support.svg)

<details>
<summary>Mermaid-исходник схемы</summary>

```mermaid
flowchart TB
    Launcher["PluginsLauncher / Watchdog<br/>(процессы NGP)"]
    Backend["Сервис бакенда<br/>отдельный процесс<br/>адаптер PluginsProvider<br/>HTTP-сервер 127.0.0.1:0"]
    Catalog["LocalServiceCatalog<br/>(InfraServer, узел NGP)"]
    Plugin["Плагин HttpServer<br/>(процесс NGP)"]

    Launcher -->|"запуск и перезапуск;<br/>--ip/--port управляющего канала;<br/>stdin: grpc-channel, authorization, ..."| Backend
    Backend -->|"управляющий gRPC-канал PluginsProvider:<br/>InitializeProvider, TerminateProvider, ChangeUnit"| Launcher
    Backend -->|"ServiceDiscovery.ListServices:<br/>ServiceInfo типа HTTP, тег configurator-backend"| Catalog
    Plugin -->|"подписка: адрес и состояние сервиса"| Catalog
    Plugin -->|"HTTP/1.1 по loopback к текущему адресу"| Backend
```

</details>

#### Адаптер жизненного цикла

Сервис бакенда должен реализовать:

- `PluginsProvider.InitializeProvider` как долгоживущий server-streaming контрольный канал;
- `TerminateProvider`, `ChangeUnit` и `AcquireDynamicParameters` с явными ответами о неподдержке, если возможность не нужна;
- `ServiceDiscovery.ListServices` с записью о локальном HTTP-сервере;
- чтение аргументов и stdin-команд;
- сигналы состояния и обработку `logrotate`.

Эти функции образуют небольшой адаптер жизненного цикла внутри сервиса бакенда. Отдельная обёртка на C++ не нужна.

#### Порты и конфигурация

`plugins-support` выбирает свободный TCP-порт для управляющего gRPC-канала через временный bind и закрытие сокета (`ngp.axxon/mmss/plugins-support/PluginsRepLoader/src/PluginsHelpers.cpp:218`, `ngp.axxon/Primitives/Utils/src/NetworkUtils.cpp:9`). Между выбором и запуском процесса остаётся гонка. Watchdog перезапустит процесс при неудаче, но сервис должен сообщать ошибку bind и завершаться, а не выбирать молча другой управляющий порт.

HTTP-порт не нужно брать из манифеста: bind `127.0.0.1:0` и последующая регистрация устраняют ручное выделение и конфликты конфигураций. TLS-конфигурация NativeBL приходит в `grpc-channel`: endpoint, PEM и ожидаемое имя узла (`ngp.axxon/BL/LocalBLClient/docs/schema/grpc-channel.schema.json:1`). Секреты приходят через stdin, а не через аргументы командной строки.

Пакет размещается в каталоге `PluginPack/<имя>`. Загрузчик читает `settings.json`, но сам файл описывает только `max-instance-count` (`ngp.axxon/mmss/plugins-support/PluginsRepLoader/src/Loader.cpp:20`, `ngp.axxon/mmss/plugins-support/PluginsRepLoader/docs/schema/plugin-settings.schema.json:1`). Основные настройки процесса принадлежат конфигурационной единице NGP. Порядок запуска относительно других сервисов и отдельные зависимости в манифесте не описаны.

#### Запуск, остановка и перезапуск

Watchdog проверяет процесс каждые 10 секунд и перезапускает его после завершения (`ngp.axxon/mmss/plugins-support/PluginsLauncher/PluginWatchdog.cpp:105`). При обрыве управляющего gRPC-потока `PluginsRPCService` повторно инициализирует соединение, но не обязательно перезапускает живой процесс (`ngp.axxon/mmss/plugins-support/PluginsLauncher/PluginsService.cpp:550`, `ngp.axxon/mmss/plugins-support/PluginsLauncher/ModuleObserver.cpp:20`).

Первое сообщение `ProviderMessage` переводит процесс в `CONNECTED` и запускает регистрацию сервисов (`ngp.axxon/mmss/plugins-support/PluginsLauncher/PluginsService.cpp:474`). Поэтому сервис бакенда должен отправить его только после bind HTTP, чтения TLS-конфигурации и первичной проверки NativeBL — иначе каталог покажет готовность раньше времени.

При остановке `CPlugin` сначала вызывает `TerminateProvider`, затем Watchdog вызывает `Terminate` процесса (`ngp.axxon/mmss/plugins-support/PluginsLauncher/PluginsApp.cpp:311`, `ngp.axxon/mmss/plugins-support/PluginsLauncher/PluginWatchdog.cpp:75`). `ChildProcess.Terminate` завершает процесс и ждёт его (`ngp.axxon/Primitives/CorbaHelpers/src/ChildProcess.cpp:411`). Отдельного длительного grace-period нет.

![Сценарий A: состояния жизненного цикла сервиса](diagrams/03-scenario-a-lifecycle.svg)

<details>
<summary>Mermaid-исходник схемы</summary>

```mermaid
stateDiagram-v2
    [*] --> Starting: NGP активирует единицу плагина
    Starting --> ControlReady: Watchdog запустил процесс<br/>и передал конфигурацию
    ControlReady --> Ready: HTTP bind успешен, NativeBL проверен,<br/>ProviderMessage отправлено
    Ready --> Registered: ListServices зарегистрировал HTTP-адрес
    Registered --> Ready: Изменение состояния
    Ready --> Degraded: NativeBL или HTTP недоступны
    Degraded --> Ready: Проверка восстановилась
    Ready --> Restarting: Процесс завершился<br/>или запрошен перезапуск
    Degraded --> Restarting: Процесс завершился
    Restarting --> Starting: Watchdog ждёт до 10 с<br/>и запускает новый процесс
    Ready --> Stopping: TerminateProvider
    Degraded --> Stopping: Остановка узла или единицы
    Stopping --> [*]: Отмена RPC и SSE,<br/>затем Terminate процесса
```

</details>

#### Журналы, состояние и обновление

`ChildProcess` перенаправляет stdout в журнал с уровнем info, stderr — с уровнем error и добавляет PID (`ngp.axxon/Primitives/CorbaHelpers/src/ChildProcess.cpp:132`, `ngp.axxon/Primitives/CorbaHelpers/src/ChildProcess.cpp:341`).

Контроль состояния разделяется: Watchdog видит, жив ли процесс; `PluginsProvider` показывает, жив ли управляющий канал; HTTP readiness сервиса показывает, можно ли передавать запросы; NativeBL health показывает, можно ли выполнять предметные операции.

Существующая регистрация передаёт `nullptr` вместо healthcheck (`ngp.axxon/mmss/plugins-support/PluginsLauncher/PluginsService.cpp:331`). Поэтому плагин HttpServer должен кэшировать адрес, но проверять готовность коротким локальным запросом либо получать состояние через расширенную регистрацию.

Загрузчик пакета не показывает независимую горячую замену исполняемого файла. Первый срез должен обновлять сервис вместе с пакетом NGP и перезапускать его единицу. Для независимого rolling update понадобятся правила совместимости proto, миграции журнала и защита от одновременной работы двух экземпляров.

#### Оценка пригодности

| Оценка | Возможности |
|---|---|
| Использовать без изменений | Запуск не-C++ исполняемого файла через gRPC-контракт, перезапуск, stdout/stderr, конфигурация TLS, динамический управляющий порт, регистрация в каталоге. |
| Добавить адаптер в сервис | `PluginsProvider`, stdin-протокол, `ServiceDiscovery`, graceful stop, health-сообщения, игнорирование ненужной PostgreSQL-конфигурации. |
| Доработать NGP | Потребитель HTTP-записи каталога в HttpPlugin, проверка готовности и своевременное обновление адреса. Для независимых обновлений — отдельная политика пакета. |
| Не использовать | Системный JWT для пользовательских вызовов, управляющий gRPC-канал как транспорт внешнего API, PostgreSQL как второе хранилище основной конфигурации. |

### 6.2. Сценарий B: системный менеджер служб (systemd / Windows Service)

#### Идея

Жизненным циклом владеет операционная система — отраслевой стандарт для серверного on-prem-ПО (так поставляются PostgreSQL, nginx и практически весь серверный софт). NGP-инсталлятор ставит юнит или службу; механизм активации NGP при необходимости останавливает и запускает её через мостик. Сервис остаётся обычным процессом с фиксированным адресом и не требует ни адаптера `PluginsProvider`, ни каталога сервисов.

![Сценарий B: сервис под управлением systemd / Windows Service](diagrams/04-scenario-b-systemd-service.svg)

<details>
<summary>Mermaid-исходник схемы</summary>

```mermaid
flowchart TB
    OS["systemd (Linux) / Service Control Manager (Windows)<br/>юнит configurator-backend.service /<br/>служба ConfiguratorBackend"]
    Secrets["Конфигурация и секреты:<br/>EnvironmentFile 0600 / LoadCredential,<br/>реестр с ACL или DPAPI —<br/>endpoint NativeBL, TLS, фиксированный порт"]
    Backend["Сервис бакенда<br/>отдельный процесс,<br/>выделенная непривилегированная учётная запись"]
    Plugin["Плагин HttpServer<br/>(процесс NGP)"]

    OS -->|"запуск при старте ОС или мостиком<br/>от конфигурационной единицы NGP;<br/>рестарт с backoff"| Backend
    Secrets -->|"чтение при старте"| Backend
    Backend -->|"bind фиксированный порт (или сокет юнита),<br/>проверка NativeBL, затем sd_notify READY=1 /<br/>SERVICE_RUNNING; периодический WATCHDOG=1"| OS
    Plugin -->|"адрес фиксирован конфигурацией NGP,<br/>каталог сервисов не используется"| Backend
    Plugin -->|"HTTP/1.1 по loopback к фиксированному адресу;<br/>готовность — по /health"| Backend
```

</details>

#### Linux: systemd

Пример целевого юнита (имя юнита NGP условно — согласуется с дистрибутивом):

```ini
# /etc/systemd/system/configurator-backend.service
[Unit]
Description=Configurator backend (NGP)
After=network-online.target ngp.service
PartOf=ngp.service

[Service]
Type=notify
ExecStart=/opt/ngp/plugins/PluginPack/configurator-backend/configurator-backend
EnvironmentFile=/etc/ngp/configurator-backend.env
WatchdogSec=30
Restart=on-failure
RestartSec=5
StartLimitIntervalSec=60
StartLimitBurst=5
User=ngp-backend
KillSignal=SIGTERM
TimeoutStopSec=30
NoNewPrivileges=true
```

Что это закрывает по сравнению со сценарием A:

- **readiness**: `Type=notify` + `sd_notify("READY=1")` — сервис объявляет готовность ровно тогда, когда сам решит (после bind и проверки NativeBL), а не при появлении процесса;
- **liveness**: `WatchdogSec` — сервис периодически подтверждает живость изнутри (`sd_notify("WATCHDOG=1")`), что честнее и быстрее опроса раз в 10 секунд;
- **graceful stop**: `SIGTERM` + `TimeoutStopSec` — управляемый drain с реальным grace period, которого нет у Watchdog сценария A;
- **backoff**: `Restart=on-failure`, `RestartSec`, `StartLimitBurst` — рестарты замедляются и после серии отказов переходят в `failed`, требующий вмешательства, вместо бесконечного цикла перезапусков;
- **упорядочивание**: `After=ngp.service` задаёт порядок старта; `PartOf=ngp.service` останавливает бакенд при остановке NGP;
- **изоляция**: выделенная непривилегированная учётная запись, лимиты ресурсов и sandboxing-опции юнита.

Плагин HttpServer в этом сценарии не подписывается на каталог: адрес фиксирован конфигурацией NGP, а готовность проверяется коротким локальным запросом `/health` (до готовности — `503 application/problem+json`).

#### Windows: служба через SCM

Эквивалент на Windows — служба операционной системы:

- регистрация инсталлятором: `sc create ConfiguratorBackend type= own start= delayed-auto binPath= ...`;
- автоматический перезапуск при отказе: `sc failure ConfiguratorBackend reset= 86400 actions= restart/5000/restart/5000/restart/60000`;
- зависимость от NGP: `sc config ConfiguratorBackend depend= <служба NGP>` — служба останавливается вместе с NGP;
- graceful stop через обработчик `SERVICE_ACCEPT_STOP`; тайм-аут ожидания задаёт SCM;
- секреты — реестр с ACL для учётной записи службы или DPAPI; файлы конфигурации — с правами только для этой записи;
- журналы — Event Log и/или собственные файлы с ротацией; readiness для плагина — тот же `/health`, потому что `SERVICE_RUNNING` не подтверждает готовность предметно.

Если бинарник не реализует протокол службы напрямую, применяются обёртки NSSM или win-sw; для Go есть библиотеки вроде kardianos/service. Это деталь реализации команды бакенда.

#### Конфигурация, секреты и адрес

Это главный открытый вопрос сценария B. TLS-конфигурация NativeBL (endpoint, PEM, имя узла) принадлежит SecurityManager узла NGP, а systemd/SCM ничего о ней не знают. Возможны варианты, требующие решения владельцев NGP:

1. NGP экспортирует документированный файл конфигурации/каталог credentials с правами чтения только для учётной записи сервиса (аналог stdin-команды `grpc-channel` сценария A);
2. оператор настраивает endpoint и CA вручную в `EnvironmentFile`/реестре (допустимо для тестового стенда, спорно для продукта);
3. небольшой NGP-компонент (мостик) выгружает конфигурацию при активации единицы.

Системный токен процесса в сценарии B не выдаётся автоматически; первый срез может обойтись без него (см. 7.2).

Адрес: фиксированный порт из конфигурации NGP. Конфликт порта обнаруживается при bind — служба не становится готовой и перезапускается по политике с backoff. Альтернатива — socket activation (`ListenStream=127.0.0.1:<порт>` в отдельном юните): порт выделяется systemd, а сокет передаётся сервису; это же открывает бесплатный путь к UDS.

#### Жизненный цикл

![Сценарий B: состояния жизненного цикла (systemd)](diagrams/05-scenario-b-lifecycle.svg)

<details>
<summary>Mermaid-исходник схемы</summary>

```mermaid
stateDiagram-v2
    state "activating (Type=notify)" as Act
    state "active (running)" as Run
    state "failed" as Fail
    state "failed (final)" as FailFinal
    state "deactivating" as Deact
    state "inactive" as Inact

    [*] --> Act: systemctl start / автозапуск ОС /<br/>мостик от конфигурационной единицы NGP
    Act --> Run: bind, чтение конфигурации, проверка NativeBL,<br/>затем sd_notify READY=1
    Run --> Run: sd_notify WATCHDOG=1 по WatchdogSec —<br/>плагин видит готовность по /health
    Run --> Fail: сбой процесса<br/>или пропущен пульс
    Fail --> Act: Restart=on-failure,<br/>RestartSec, StartLimitBurst
    Fail --> FailFinal: исчерпан лимит рестартов
    FailFinal --> Act: вмешательство оператора<br/>или мостик NGP
    Run --> Deact: systemctl stop /<br/>остановка узла NGP (PartOf)
    Deact --> Inact: SIGTERM, drain до TimeoutStopSec,<br/>затем SIGKILL
    Inact --> [*]
```

</details>

#### Обновления и эксплуатация

Сервис обновляется независимо от пакета NGP: собственный цикл версионирования, `systemctl restart` (или переустановка службы) для обновления, собственный CI/CD. Ограничения: один экземпляр на узел (rolling update без координации портов невозможен), совместимость proto с NativeBL должна проверяться при старте (сервис обязан явно отвергать несовместимую версию, а не работать частично), и администратор NGP получает вторую поверхность управления (юнит/служба вне конфигурационной единицы NGP).

#### Оценка пригодности

| Оценка | Возможности |
|---|---|
| Использовать без изменений | Запуск, перезапуск с backoff, readiness/liveness-протокол, graceful stop, лимиты и изоляция, журналирование (journald / Event Log). |
| Добавить в сервис | Интеграцию sd_notify/SCM, чтение env-файла/реестра, `/health`, обработку SIGTERM, проверку совместимости proto со NativeBL. |
| Доработать NGP | Поле адреса и мостик активации от конфигурационной единицы; решение по экспорту TLS-конфигурации NativeBL. |
| Не использовать | Каталог `LocalServiceCatalog` (не нужен), адаптер `PluginsProvider` (не нужен). |

### 6.3. Сценарий C: дочерний процесс HttpPlugin через `ChildProcess`

#### Идея

Плагин HttpServer сам порождает сервис бакенда существующей утилитой `ChildProcess` и владеет его жизненным циклом — паттерн «родитель владеет воркером» (postmaster/children PostgreSQL, рендерер-процессы браузеров). Ни `plugins-support`, ни ОС-механизмы не участвуют; адрес передаётся напрямую через handshake в stdout.

![Сценарий C: дочерний процесс HttpPlugin через ChildProcess](diagrams/06-scenario-c-childprocess.svg)

<details>
<summary>Mermaid-исходник схемы</summary>

```mermaid
flowchart TB
    Plugin["Плагин HttpServer<br/>(внутри процесса NGP)"]
    Backend["Сервис бакенда<br/>дочерний процесс<br/>HTTP-сервер 127.0.0.1:0"]

    Plugin -->|"ChildProcess spawn исполняемого файла из каталога пакета;<br/>stdin: TLS-конфигурация NativeBL и системный токен<br/>(получены внутри процесса NGP)"| Backend
    Backend -->|"stdout: handshake CONFIGURATOR_BACKEND_READY<br/>с фактическим адресом;<br/>журнальные строки — в журнал NGP с PID"| Plugin
    Plugin -->|"надзор: перезапуск с backoff, /health;<br/>остановка: drain, затем ChildProcess.Terminate"| Backend
    Plugin -->|"HTTP/1.1 по loopback к адресу из handshake"| Backend
```

</details>

#### Механика

- **Запуск.** Плагин вызывает `ChildProcess` для исполняемого файла из каталога своего пакета (`ngp.axxon/Primitives/CorbaHelpers/src/ChildProcess.cpp:290`). stdout и stderr ребёнка автоматически идут в журнал NGP с уровнем info/error и PID (`ngp.axxon/Primitives/CorbaHelpers/src/ChildProcess.cpp:132`, `ngp.axxon/Primitives/CorbaHelpers/src/ChildProcess.cpp:341` — перенаправление вывода реализовано самой утилитой), поэтому журналирование достаётся бесплатно.
- **Handshake.** Плагин резервирует префикс строк handshake (например, `CONFIGURATOR_BACKEND_READY`), остальные строки stdout трактуются как журнал. Секреты никогда не печатаются в stdout.
- **Конфигурация.** Ключевое преимущество сценария: плагин выполняется в процессе NGP, поэтому может получить локальную TLS-конфигурацию NativeBL теми же механизмами, что и другие компоненты NGP (C++-версия `LocalBLClient` требует `IContainer` и SecurityManager — в процессе NGP они доступны), и передать её ребёнку через stdin. Формат — тот же `grpc-channel`, что и в сценарии A (`ngp.axxon/BL/LocalBLClient/docs/schema/grpc-channel.schema.json:1`). Возможность плагина получить эту конфигурацию подлежит подтверждению владельцами HttpPlugin (см. раздел 11).
- **Надзор.** Плагин сам реализует watchdog-семантику: callback завершения процесса, перезапуск с backoff, readiness = получен handshake с адресом, liveness = короткий `/health`. Плагин не должен объявлять `/backend/api` готовым до handshake.
- **Остановка.** При остановке плагин сначала инициирует drain (stdin-команда или локальный shutdown-запрос), затем вызывает `ChildProcess.Terminate`, который завершает процесс и ждёт его (`ngp.axxon/Primitives/CorbaHelpers/src/ChildProcess.cpp:411`). Grace period плагин обеспечивает сам — у `Terminate` его нет.

#### Жизненный цикл

![Сценарий C: состояния жизненного цикла](diagrams/07-scenario-c-lifecycle.svg)

<details>
<summary>Mermaid-исходник схемы</summary>

```mermaid
stateDiagram-v2
    [*] --> Spawning: инициализация плагина HttpServer<br/>(запуск NGP или регистрация обработчика)
    Spawning --> Spawned: ChildProcess запустил процесс<br/>и передал stdin-конфигурацию
    Spawned --> Ready: bind 127.0.0.1:0, чтение stdin,<br/>проверка NativeBL, handshake с адресом
    Ready --> Restart: процесс завершился
    Restart --> Spawning: плагин перезапускает процесс с backoff<br/>и ждёт новый handshake
    Restart --> Degraded: серия отказов — префикс /backend/api<br/>отвечает 503 problem+json
    Degraded --> Spawning: повторная попытка по политике плагина
    Ready --> Draining: остановка плагина<br/>или завершение процесса NGP
    Draining --> [*]: отмена SSE и gRPC,<br/>затем ChildProcess.Terminate
```

</details>

#### Оценка пригодности

| Оценка | Возможности |
|---|---|
| Использовать без изменений | `ChildProcess`: spawn, terminate, stdout/stderr в журнал NGP с PID; динамический порт без каталога; доставка stdin-конфигурации из процесса NGP. |
| Добавить в плагин | Handshake-протокол stdout, собственный надзор (callback завершения, backoff, `/health`), drain перед Terminate, проверка loopback-адреса. |
| Доработить NGP | Только уже запланированный обработчик `/backend/api`; отдельная доработка `plugins-support` не нужна. |
| Ограничения и риски | Доступность бакенда связана с HttpPlugin: рестарт плагина (включая обновление NGP) убивает сервис и все SSE; надзор и backoff пишутся вручную; нет лимитов ресурсов и изоляции юнита; проблема двух владельцев, если сервис понадобится ещё одному компоненту NGP; масштабирование — один экземпляр на плагин. |

### 6.4. Сравнение сценариев и рекомендация

| Критерий | A: `plugins-support` | B: systemd / Windows Service | C: `ChildProcess` в HttpPlugin |
|---|---|---|---|
| Readiness-сигнал | Первое `ProviderMessage` после bind и проверки NativeBL; каталог не знает предметной готовности (`nullptr` healthcheck) | `sd_notify("READY=1")` / `SERVICE_RUNNING` + `/health` для плагина | Handshake-строка с адресом после bind и проверки NativeBL |
| Liveness | Опрос процесса раз в 10 с | `WatchdogSec`-пульс + рестарт-политика | Собственный надзор плагина (callback завершения + `/health`) |
| Graceful stop | Нет grace period: `TerminateProvider`, затем `Terminate` | `SIGTERM` + `TimeoutStopSec` | Drain по команде плагина, затем `Terminate` |
| Backoff рестартов | Нет (перезапуск после завершения) | `RestartSec`, `StartLimitBurst` | Реализуется плагином вручную |
| Доставка TLS и секретов | Готово: stdin `grpc-channel`, `authorization` | Требует решения: экспорт из NGP, EnvironmentFile/LoadCredential, реестр/DPAPI | stdin от плагина; конфигурация получается в процессе NGP (требует подтверждения) |
| Адрес сервиса | Динамический порт + `LocalServiceCatalog` | Фиксированный порт или сокет юнита из конфигурации NGP | Динамический порт + handshake через stdout |
| Привязка к конфигурационной единице NGP | Есть (`PluginConfigurator`) | Нет без мостика | Привязка к плагину и узлу |
| Независимые обновления | Нет (пакет NGP) | Да (собственный юнит и CI/CD) | Нет (каталог пакета плагина) |
| Изоляция и лимиты | Отдельный процесс | Отдельный процесс + учётная запись, cgroup-лимиты, sandboxing | Дочерний процесс; доступность связана с HttpPlugin |
| Доработки NGP | Потребитель каталога в HttpPlugin | Поле адреса, мостик активации, экспорт TLS | Spawn/handshake/надзор в HttpPlugin |
| Цена входа для dev/CI | Тестовый `PluginsProvider` | Прямой запуск бинарника | Запуск под плагином |
| Отраслевой статус | Вендорский механизм NGP | Отраслевой стандарт on-prem | Паттерн «родитель владеет воркером» |

**Рекомендация.**

1. **Первый срез в составе пакета NGP — сценарий A.** Он не требует новых соглашений о конфигурации, секретах и активации: всё уже работает, административно сервис неотличим от остальных плагинов NGP, а каталог решает адресацию. Слабые места (грубый надзор, отсутствие grace period) компенсируются протоколом самого сервиса: `/health`, drain по `TerminateProvider`, деградация вместо падения.
2. **Сценарий B — целевой для автономных и центральных инсталляций.** Естественный механизм центрального режима (раздел 8.7), лучший надзор из трёх и единственный сценарий с независимым циклом обновлений. Обязательные условия: решение по доставке TLS-конфигурации, мостик активации от NGP и проверка совместимости proto при старте.
3. **Сценарий C — быстрый прототип, не продуктовый путь.** Минимальная цена входа (нет ни адаптера, ни юнита) делает его удобным для вертикального среза и отладки транспорта, но связывание доступности API с рестартами HttpPlugin и ручной надзор делают его слабым продуктовым выбором.
4. **Архитектурное условие для всех сценариев:** ядро сервиса не знает о сценарии. Адаптер жизненного цикла — тонкая оболочка (stdin/env + readiness-протокол + обработка остановки); остальное — обычный NGP-агностичный процесс. Это паттерн 12-factor: один бинарник запускается под `plugins-support`, под systemd и напрямую в dev/CI без изменений.

## 7. Подключение к NativeBL и модель аутентификации

### 7.1. Локальный канал не отменяет аутентификацию

NativeBL слушает `[::]:NativeBLPort` с `TlsServerCredentials` и собственным `AuthMetadataProcessor` (`ngp.axxon/BL/NativeBL/Module.cpp:64`, `ngp.axxon/BL/NativeBL/Module.cpp:334`). Список исключений содержит вход, второй фактор, `ProclaimDomain`, `Ping` и health RPC. Остальные методы без действительного `auth_token` получают `UNAUTHENTICATED` (`ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:15`, `ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:131`). Отдельного исключения для loopback нет.

`GetLocalBL` не открывает анонимный канал. Он получает `127.0.0.1:NativeBLPort`, сертификат, TLS-имя и создаёт системный JWT через `NLocalBL.GetClientConfig` (`ngp.axxon/BL/NativeBLClient/src/NativeBLClient.cpp:48`, `ngp.axxon/BL/LocalBLClient/src/Config.cpp:25`). C++-версия требует `IContainer` и SecurityManager, поэтому Go- или другой внешний процесс не может вызвать её как обычную библиотеку. Способ получения той же конфигурации зависит от сценария: A — stdin `grpc-channel` от `plugins-support`; C — stdin от плагина, который получает конфигурацию внутри процесса NGP; B — экспорт из NGP или ручная настройка (открытый вопрос, разделы 6.2 и 11).

| Свойство | Локальное подключение | Удалённое подключение |
|---|---|---|
| Endpoint | `127.0.0.1:NativeBLPort` | Адрес узла `NativeBLPort` |
| TLS | Обязателен | Обязателен |
| Обязательный клиентский сертификат | Код сервера не задаёт его | Аналогично |
| `auth_token` | Обязателен для предметных RPC | Обязателен |
| Источник конфигурации | Scenario-dependent: stdin (A, C) / экспорт или настройка (B) | Конфигурация target-системы |
| Права | Определяются ролью в токене | Определяются ролью в токене |

### 7.2. Два разных вопроса безопасности

**Доказательство доверенного процесса.** Сервис бакенда не обязан получать новый сертификат или логин только потому, что он отдельный процесс. Он использует TLS-конфигурацию от NGP и JWT пользователя. Анонимного доверенного режима проект не вводит.

**Личность и права пользователя.** Каждый обычный RPC содержит JWT того же пользователя, который прошёл HttpServer. NativeBL проверяет срок, audience и активные роли, а предметный сервис проверяет права операции. Сервис бакенда не подменяет пользователя общей системной сессией.

Системный токен содержит роль `system` (`ngp.axxon/CIS/SecurityManager/TokenManager.cpp:60`), а NativeBL назначает ей `UNRESTRICTED_PERMISSIONS` (`ngp.axxon/BL/NativeBL/PermissionsIO.cpp:716`). Поэтому системный токен (выдаваемый механизмом сценария A; в B и C — по конфигурации сценария) следует использовать только для служебных вызовов, которые отдельно одобрит владелец NGP. Первый срез может не использовать его вообще.

### 7.3. Метаданные и журналирование

Сервис бакенда добавляет к каждому RPC:

- `auth_token` — JWT пользователя (`ngp.axxon/Primitives/GrpcHelpers/src/MetaCredentials.cpp:48`);
- `accept-language` — язык запроса;
- `x-ngp-client-type: web` — тип клиента;
- `x-ngp-request-origin-address` — исходный адрес, вычисленный плагином;
- correlation ID в собственные журналы, без передачи секретов в URL.

Канал можно разделять между пользователями, потому что токен относится к отдельному RPC. Нельзя хранить JWT в глобальном stub или общих credentials канала. Плагин и сервис не пишут токены, cookies, тела с секретами и `Authorization` в журнал.

### 7.4. Cookie-сессия WebUI без Bearer JWT в браузере

Проект сохраняет нормативную cookie-аутентификацию WebUI. Браузер получает только непрозрачный идентификатор сессии, а плагин HttpServer хранит соответствующий JWT на узле NGP. Изменять `client.js`, переводить SSE на `fetch` или добавлять `auth_token` в URL не требуется.

NativeBL всё равно получает JWT в `auth_token`: cookie-решение меняет только способ доставки личности между WebUI и сервером и не отменяет проверки прав.

#### Выдача cookie при входе

`AuthenticationService` возвращает `token_name`, `token_value` и срок действия токена (`ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/auth/Authentication.proto:55`). Проект добавляет серверную обработку успешного входа NGP:

1. Существующий вход проверяет пароль и все обязательные факторы.
2. Только после полного успеха плагин получает JWT пользователя и создаёт криптографически случайный идентификатор длиной не менее 256 бит.
3. Плагин сохраняет запись `session_id → JWT, login, expires_at, last_renewed_at` в своём хранилище.
4. Он добавляет `Set-Cookie` в ответ входа и оставляет тело ответа без изменений.
5. Браузер сохраняет cookie автоматически, поэтому JavaScript входа не меняется.

Пример целевого заголовка:

```http
Set-Cookie: session=<случайный-id>; Path=/backend/api; HttpOnly; Secure; SameSite=Lax
```

При общем префиксе NGP `Path` должен включать `<HttpServer Prefix>/backend/api`. Атрибут `Domain` не задают: cookie остаётся привязанной к текущему узлу. `HttpOnly` закрывает чтение cookie из JavaScript, `Secure` ограничивает её HTTPS, а `SameSite=Lax` уменьшает отправку в межсайтовых запросах.

Точку выдачи cookie нужно встроить в существующий серверный ответ входа. Выдавать cookie до завершения второго фактора нельзя. Если изменить текущий обработчик входа невозможно, потребуется отдельный серверный вызов инициализации сессии, но он должен следовать той же модели и не требовать от WebUI хранить JWT.

#### Хранилище сессий

Хранилище размещается в плагине HttpServer, потому что перехватчики должны получить JWT до вызова сервиса бакенда. Первый срез использует память процесса и защищает таблицу сессий от конкурентного доступа. JWT не попадает в cookie, URL, каталог сервисов, конфигурационную единицу или журналы.

При перезапуске HttpServer такие сессии исчезают. Следующий запрос получает `401 UNAUTHORIZED`, а WebUI использует существующий переход к входу. Если продукт требует сохранить вход после перезапуска, понадобится общее защищённое хранилище NGP с шифрованием JWT, сроками жизни и отзывом записей. Сохранять JWT открытым текстом в файл или основную конфигурацию нельзя.

Проект не рекомендует класть JWT прямо в HttpOnly-cookie. Такой вариант убрал бы серверное хранилище, но оставил бы токен в браузерном хранилище и усложнил бы его ротацию и отзыв.

#### Проверка cookie перед существующими перехватчиками

Новый `CookieAuthInterceptor` действует только для `/backend/api` и стоит перед перехватчиками специальной подписанной ссылки, Bearer и Basic. HttpServer уже предоставляет заголовок `Cookie` и функции разбора cookies (`ngp.axxon/CIS/HttpServer/include/HttpServer/HttpHeaders.h:103`, `ngp.axxon/CIS/HttpServer/include/HttpServer/HttpHeaders.h:137`).

Перехватчик выполняет следующие действия:

1. Читает cookie `session` и ищет идентификатор в серверном хранилище.
2. Проверяет срок действия записи и при необходимости запускает обновление JWT.
3. Заполняет `AuthSession`: `id = LOGIN_PASSWORD_AUTH_SESSION_ID`, `data.first = JWT`, `user = login`.
4. Передаёт запрос дальше по цепочке NGP.

Существующий `RightsInterceptor` получает JWT из `AuthSession` и проверяет `FEATURE_ACCESS_WEB_UI_LOGIN` через NativeBL (`ngp.axxon/mmss/HttpPlugin/RightsInterceptor.cpp:31`). Предметные права NativeBL продолжают действовать на каждый RPC. Таким образом, cookie не создаёт новый уровень обхода прав.

Если cookie отсутствует, изменена или не найдена, перехватчик возвращает `401 application/problem+json` с кодом `UNAUTHORIZED`. Для `/backend/api` не следует передавать такой запрос в Basic-перехватчик: иначе браузер может показать встроенный диалог логина. Другие маршруты NGP новый перехватчик не меняет.

#### Путь обычного запроса и SSE

![Выдача cookie-сессии и путь обычного запроса и SSE](diagrams/08-cookie-session.svg)

<details>
<summary>Mermaid-исходник схемы</summary>

```mermaid
sequenceDiagram
    participant UI as WebUI
    participant HS as Плагин HttpServer
    participant SS as Хранилище cookie-сессий
    participant BE as Сервис бакенда
    participant BL as NativeBL

    Note over UI,BL: Однократная выдача сессии после полного входа NGP
    UI->>HS: Вход пользователя
    HS->>BL: Проверка логина, пароля и факторов
    BL-->>HS: JWT пользователя
    HS->>SS: Сохранить JWT под случайным session_id
    HS-->>UI: Set-Cookie: session=session_id<br/>HttpOnly + Secure + SameSite=Lax

    Note over UI,BL: Обычный запрос и SSE без Bearer JWT в браузере
    UI->>HS: Запрос с cookie session
    HS->>SS: Найти JWT и login
    SS-->>HS: Действующая запись пользователя
    HS->>HS: Сформировать AuthSession<br/>и проверить WEB_UI_LOGIN
    HS->>BE: HTTP-запрос + JWT только внутри узла
    BE->>BL: gRPC + auth_token пользователя
    BL-->>BE: Результат с учётом предметных прав
    BE-->>HS: Ответ API
    HS-->>UI: Ответ без JWT
```

</details>

Для обычных запросов `fetch(..., credentials: "include")` уже отправляет cookie. Для `GET /stream` браузер делает то же через `new EventSource(..., { withCredentials: true })` (`consolem/api/client.js:20`, `consolem/api/client.js:44`). Поэтому WebUI сохраняет штатные `EventSource`, автоматическое переподключение и `Last-Event-ID`.

Плагин HttpServer передаёт JWT сервису бакенда только по loopback. Сервис добавляет его в `auth_token` каждого gRPC-вызова. JWT не появляется в браузерных заголовках, JavaScript, SSE-адресе или ответе API.

#### Обновление JWT, выход и отзыв

Плагин HttpServer владеет обновлением сессии, чтобы несколько компонентов не продлевали один токен независимо:

- До истечения срока он вызывает `RenewSession2` и атомарно заменяет JWT в записи. Cookie остаётся прежней.
- Параллельные запросы одной сессии ждут результат одного обновления, а не запускают гонку продлений.
- Если NativeBL отклоняет обновление, плагин удаляет запись и возвращает `401 UNAUTHORIZED`.
- При выходе плагин удаляет запись, отправляет просроченную cookie и закрывает активные SSE этой сессии.
- При отзыве прав или сессии новые запросы отклоняются сразу. Уже открытый SSE также нужно закрыть, иначе он продолжит выдавать данные после отзыва.

Срок жизни cookie не заменяет срок жизни JWT. Плагин проверяет оба значения и не продлевает сессию без ограничения после отказа NativeBL.

#### Защита от подделки и CSRF

Cookie является полноценным доказательством сессии, поэтому решение включает дополнительные меры:

- Плагин создаёт новый случайный идентификатор при входе и смене уровня прав, а не принимает желаемый `session_id` от браузера. Это предотвращает фиксацию сессии.
- `HttpOnly`, `Secure`, host-only cookie и ограниченный `Path` уменьшают область доступа.
- Для `POST`, `PUT`, `PATCH` и `DELETE` плагин проверяет `Origin` или `Referer` на соответствие доверенному origin. `SameSite` служит дополнительной, а не единственной защитой от CSRF.
- CORS с credentials разрешается только явному списку доверенных origin тестового стенда. Значение `Access-Control-Allow-Origin: *` запрещено. Кросс-origin стенд использует отдельную cookie с `SameSite=None; Secure`, потому что `Lax` блокирует такой запрос; продуктовый профиль сохраняет `Lax` (`consolem/api/BACKEND.md:220`).
- Журналы маскируют `Cookie` и `Set-Cookie` так же, как `Authorization`.

Даже непрозрачная cookie позволяет злоумышленнику повторить чужую сессию после кражи. Поэтому HTTPS, короткий срок, выход и отзыв остаются обязательными.

## 8. Целевая архитектура

### 8.1. Процессы и границы доверия

![Целевая архитектура: процессы и границы доверия](diagrams/09-target-architecture.svg)

<details>
<summary>Mermaid-исходник схемы</summary>

```mermaid
flowchart TB
    subgraph External["Внешняя сеть: недоверенная зона"]
        UI[WebUI]
    end
    subgraph Node["Узел NGP: граница доверия"]
        subgraph NGPProc["Процессы NGP"]
            Plugin["Плагин HttpServer"]
            Sessions["Хранилище cookie-сессий<br/>(JWT на узле)"]
            NativeBL[NativeBL]
            LauncherA["A: PluginsLauncher / Watchdog"]
        end
        Backend["Сервис бакенда<br/>отдельный процесс<br/>HTTP 127.0.0.1:0"]
        Catalog["LocalServiceCatalog<br/>(только сценарий A)"]
        LifecycleB["B: systemd / Windows Service<br/>(вне процессов NGP)"]
    end
    UI -->|"HTTPS<br/>cookie session"| Plugin
    Plugin -->|"поиск по session_id"| Sessions
    Plugin -->|"HTTP/1.1 по loopback<br/>JWT внутри узла"| Backend
    Backend -->|"gRPC over TLS<br/>auth_token"| NativeBL
    LauncherA -->|"запуск и перезапуск"| Backend
    LifecycleB -->|"запуск и перезапуск"| Backend
    Backend -->|"ServiceInfo (HTTP)"| Catalog
    Catalog -->|"подписка: адрес"| Plugin
```

</details>

Между WebUI и узлом передаётся только непрозрачная cookie. JWT остаётся в хранилище плагина и используется внутри узла по loopback и gRPC over TLS. Внешняя сеть не имеет маршрута к HTTP-серверу бакенда. Плагин HttpServer — единственная входная точка API, но NativeBL остаётся конечной проверкой прав.

### 8.2. Ответственность компонентов

| Компонент | Ответственность | Чего не делает |
|---|---|---|
| WebUI | Показывает проекции, черновики, план и отчёты; повторно подключает SSE; отправляет только cookie | Не знает JWT, NativeBL endpoint, proto и внутренний HTTP-адрес |
| Плагин HttpServer | Выдаёт и проверяет cookie-сессии, хранит JWT, проверяет префикс, передаёт HTTP и отмену; в сценарии C — также запуск и надзор процесса | Не строит карточки, не меняет конфигурацию, не открывает `/grpc` |
| Сервис бакенда | Реализует OpenAPI, собирает проекции, ведёт операции и SSE, вызывает NativeBL | Не становится владельцем основной конфигурации и не обходит права |
| Механизм жизненного цикла (A/B/C) | Запускает, останавливает и перезапускает процесс, доставляет конфигурацию и адрес | Не обрабатывает предметные HTTP-запросы |
| NativeBL | Хранит конфигурацию и секреты, проверяет личность и права, возвращает предметные ошибки | Не знает модель внешнего WebUI |

### 8.3. Обычный HTTP-запрос

![Обычный HTTP-запрос: PATCH устройства](diagrams/10-http-request-flow.svg)

<details>
<summary>Mermaid-исходник схемы</summary>

```mermaid
sequenceDiagram
    participant UI as WebUI
    participant HS as Плагин HttpServer
    participant BE as Сервис бакенда
    participant BL as NativeBL
    UI->>HS: PATCH /backend/api/devices/id?x=1<br/>If-Match + cookie session + JSON
    HS->>HS: CookieAuthInterceptor<br/>получает JWT из хранилища
    HS->>HS: Перехватчики NGP<br/>и WEB_UI_LOGIN
    HS->>HS: Проверка префикса и AuthSession
    HS->>BE: PATCH /devices/id?x=1<br/>If-Match + JWT внутри узла + JSON
    BE->>BL: gRPC ChangeConfig<br/>auth_token + язык + origin
    BL->>BL: Проверка токена и предметных прав
    BL-->>BE: Результат или частичная ошибка
    BE->>BE: Обновление проекции и версии
    BE-->>HS: 200 + ETag + JSON<br/>или 412/422 + problem+json
    HS-->>UI: Статус, заголовки и тело без потери смысла
```

</details>

Если соединение разрывается после отправки записи в NativeBL, сервис отмечает исход как неизвестный до выяснения. Плагин закрывает ответ, но не повторяет запрос. Повтор с тем же `idempotencyKey` сначала обращается к журналу сервиса бакенда.

### 8.4. SSE и восстановление

![SSE и восстановление по Last-Event-ID](diagrams/11-sse-recovery.svg)

<details>
<summary>Mermaid-исходник схемы</summary>

```mermaid
sequenceDiagram
    participant UI as WebUI
    participant HS as Плагин HttpServer
    participant BE as Сервис бакенда
    participant BL as NativeBL
    UI->>HS: GET /backend/api/stream<br/>Last-Event-ID: 410 + cookie session
    HS->>HS: CookieAuthInterceptor<br/>получает JWT из хранилища
    HS->>BE: GET /stream<br/>Last-Event-ID: 410 + JWT внутри узла
    BE->>BL: Подписка/чтение событий<br/>auth_token пользователя
    BL-->>BE: Предметные события с учётом прав
    alt Сообщения после 410 сохранились
        BE-->>HS: 200 text/event-stream<br/>id: 411, id: 412 по порядку
        HS-->>UI: Те же SSE-фрагменты без полной буферизации
    else История потеряна или сервис перезапущен
        BE-->>HS: id: 1 + data: stream.reset
        HS-->>UI: stream.reset
        UI->>UI: Перечитывание снимков API
    end
    loop Пока поток открыт
        BE-->>HS: Новые id/data и heartbeat
        HS-->>UI: Запись с backpressure
    end
    UI->>HS: Повторное подключение EventSource<br/>Last-Event-ID + cookie session
```

</details>

Сервис бакенда владеет внешними монотонными SSE-идентификаторами и буфером досылки. После перезапуска он может честно отправить `stream.reset`, если журнал не сохранился. Долговечный журнал обязателен для возобновления длительных операций, но не для простого восстановления WebUI через полное перечитывание. WebUI использует прежний `EventSource` и не обрабатывает JWT.

### 8.5. Поведение при отказах компонентов

| Компонент | Отказ или перезапуск | Реакция остальных компонентов |
|---|---|---|
| Плагин HttpServer | Процесс HttpServer останавливается | Внешние соединения рвутся. Сервис бакенда продолжает работу (A, B) или перезапускается плагином при его старте (C). Новый процесс получает актуальный адрес (A: из каталога; B: из конфигурации; C: из нового handshake). Непостоянные cookie-сессии исчезают, поэтому WebUI получает `401` и повторяет вход. Записи не повторяются автоматически. |
| Сервис бакенда | Процесс завершается | Перезапуск по механизму сценария: A — Watchdog до 10 с; B — systemd/SCM по политике с backoff; C — плагин с backoff. Плагин возвращает `503` новым запросам до готовности. SSE восстанавливается по `Last-Event-ID` или через `stream.reset`. Длительные операции продолжаются только из долговечного журнала. |
| NativeBL | gRPC-канал недоступен | Сервис помечает предметную готовность как сбойную, пересоздаёт канал и возвращает `503`. Процесс не перезапускается ни в одном сценарии. Неизвестный исход записи выясняется после восстановления. |
| Узел NGP | Все процессы NGP останавливаются | A: Watchdog завершает сервис бакенда. B: юнит/служба останавливается вместе с NGP (`PartOf`/зависимость службы). C: дочерний процесс завершается вместе с процессом NGP. При запуске узла сервис стартует снова; адрес обновляется по механизму сценария. |
| WebUI | Соединение закрыто | Плагин отменяет upstream HTTP, сервис отменяет gRPC. Уже принятое изменение не откатывается; исход читается отдельно. |

### 8.6. Необходимые доработки

**До первого сквозного среза:**

1. Обработчик `/backend/api` в HttpPlugin и фиксированное отображение на адрес сервиса: A — запись из `LocalServiceCatalog`; B — адрес из конфигурации NGP; C — адрес из handshake порождённого процесса.
2. `PATCH` и статусы `409`, `412`, `422`, `428` в `CIS/HttpServer`; заодно устранить несоответствие объявленного `429` его отображению.
3. Асинхронный HTTP-клиент с потоковым ответом, backpressure, отменой и фильтрацией заголовков.
4. Callback разрыва downstream-соединения и проброс отмены.
5. Ошибки `application/problem+json` для отказов на префиксе конфигуратора, включая ранние ошибки аутентификации и размера тела.
6. Механизм жизненного цикла по выбранному сценарию: A — адаптер `PluginsProvider` и `ServiceDiscovery` в сервисе, потребитель каталога в HttpPlugin; B — юнит/служба, мостик активации от конфигурационной единицы, поле адреса и решение по экспорту TLS-конфигурации; C — spawn, handshake и надзор в HttpPlugin.
7. Выдача cookie при входе NGP, хранилище сессий и `CookieAuthInterceptor`. Существующие `client.js` и `EventSource` не меняются.

**Для объявления конкретных предметных операций:**

- compare-and-set в `ConfigurationService`, если предварительная проверка `config_etag` не удовлетворяет требованию защиты от гонки;
- идемпотентность у владельца конфигурации либо долговечная память повторов в сервисе бакенда;
- события и проекции, которые связывают принятое изменение с наблюдаемым состоянием;
- согласование полного набора `capabilities` и предметных отображений для каждой версии NGP.

### 8.7. Направление центрального режима

Внешний OpenAPI не меняется. Центральный вариант может разместить сервис бакенда отдельно и заменить loopback на HTTPS с явной аутентификацией компонентов, а `LocalServiceCatalog` — на реестр target-систем. JWT каждого домена и права NativeBL остаются обязательными. Первый срез не должен принимать адрес upstream от WebUI или разрешать не-loopback адрес в локальной записи каталога. Для центрального режима сценарий B (вплоть до контейнеризации и оркестратора) естественнее сценария A, который по построению одноузельный.

## 9. Этапы разработки

Трудоёмкость не оценивается: нет состава команды, выбранного стека и решений по предметным отображениям.

| Этап | Результат | Зависимости и доработки NGP | Критерий перехода |
|---|---|---|---|
| 0. Транспортный каркас | WebUI вызывает тестовый сервис через `/backend/api`; работают все методы, статусы, заголовки, отмена и SSE. Тестовый сервис запускается по выбранному сценарию: A — тестовый `PluginsProvider`; B — юнит/служба или прямой запуск; C — порождение из плагина | Все доработки пункта 8.6, кроме предметных; механизм жизненного цикла по 6.4 | Автотесты транспорта проходят на всех 89 операциях-заглушках. SSE переживает длительный поток без роста очереди. Нет JWT в журналах. |
| 1. Жизненный цикл и чтение камер | Реальный сервис запускается под механизмом надзора выбранного сценария (A: Watchdog; B: systemd/SCM; C: надзор плагина). `getMe`, `getReference`, `listDomains`, `listServers`, `listDevices`, `getDevice`, `stream` работают с NativeBL | Публичные proto, TLS-конфигурация (доставка по сценарию), серверные cookie-сессии, решение о коде недоступности | Пользователь без `WEB_UI_LOGIN` получает `401/403 problem+json`; пользователь без предметного права не видит объект. WebUI работает только с cookie, без Bearer JWT и изменений `client.js`. Перезапуск процесса обрабатывается по сценарию: адрес обновляется (A/C) или готовность восстанавливается (B), SSE делает reset или досылку. |
| 2. Правка камеры | `patchDevice`, одношаговые `createOperation`/`getOperation`, `ETag`, `If-Match`, `412`, `428`, частичные ошибки и идемпотентный повтор | Решение о строгости compare-and-set и журнале операций | Повтор `idempotencyKey` не вызывает вторую запись. Разрыв после записи даёт неизвестный исход и последующее выяснение. Секреты отсутствуют в журналах и diff. |
| 3. Оборудование, хранилища и поиск | Остальные операции hardware, storage, discovery и управление длительными операциями | Предметные отображения NGP, долговечный журнал, каскады и наблюдаемые состояния | Сквозные сценарии П-01…П-06, Д-01…Д-10, Х-01…Х-09, М-01…М-08 и Г-01…Г-04 проходят для объявленных возможностей. |
| 4. Автоматизация, права и настройки | Остальные операции automation, access, settings, journal; полный согласованный набор `capabilities` | Решения о моделях правил, истории, прав и опций; точечные расширения NGP только при недостающих гарантиях | Критерии А-01…А-16 и Р-01…Р-06 проходят. Необъявленные операции отвечают `404 NO_ROUTE`. Покрытие объявленного контракта — 100%. |

Каждый эпизод расширения `capabilities` проходит полный набор транспортных проверок. Ограничение первого среза камерами не разрешает позже исключить `PUT`, `DELETE` или другие методы из прокси.

## 10. План проверки

### 10.1. Транспорт

1. Вызвать каждый метод `GET`, `POST`, `PUT`, `PATCH`, `DELETE` и preflight `OPTIONS`; проверить путь, повторяемые query-параметры, Unicode и пустое тело.
2. Проверить JSON и `application/problem+json`, статусы `200`, `201`, `202`, `204`, `400`, `401`, `403`, `404`, `409`, `412`, `422`, `428`, `500`, `503`.
3. Проверить прохождение `ETag`, `If-Match`, `Last-Event-ID`, `Accept-Language`, cookie `session` и множественных заголовков.
4. Убедиться, что hop-by-hop заголовки не протекают, а `Content-Length` не противоречит телу.
5. Отправить тело на границе 10 МиБ и выше, тело chunked и неправильный `Content-Length`. Проверить код и `problem+json`.
6. Передать `/backend/api/grpc`, `/backend/apiX`, абсолютный URL и пути с небезопасными сегментами. Проверить отказ и отсутствие обращения к произвольному адресу.
7. Вести SSE несколько часов с медленным клиентом. Измерить очередь и память, проверить heartbeat, отсутствие полной буферизации и порядок сообщений.
8. Разорвать downstream до ответа, во время записи и во время SSE. Проверить отмену upstream и gRPC, отсутствие автоматического повтора и корректный неизвестный исход.
9. Выполнить весь прогон через неизменённые `client.js` и `EventSource`: запросы должны использовать только cookie, без `Authorization` и `auth_token` в браузере.

### 10.2. Безопасность

1. Проверить отсутствие доступа к `127.0.0.1:<порт>` с другого узла и невозможность выбрать upstream через запрос.
2. Вызвать API без cookie, с изменённой cookie, с просроченной сессией и после выхода. Проверить `401 application/problem+json` и отсутствие Basic-диалога.
3. Проверить, что cookie содержит только случайный идентификатор и имеет `HttpOnly`, `Secure`, `SameSite=Lax`, ограниченный `Path` и отсутствие `Domain`.
4. Проверить выдачу нового идентификатора при входе и невозможность навязать заранее выбранный `session_id`. Cookie не выдаётся до завершения второго фактора.
5. Проверить обновление JWT через `RenewSession2`: cookie не меняется, параллельные запросы используют одно продление, после отказа сессия удаляется.
6. Проверить выход и отзыв: запросы получают `401`, активные SSE закрываются.
7. Проверить CSRF: запись с недоверенным `Origin` отклоняется, CORS с credentials работает только для разрешённых origin тестового стенда.
8. Вызвать API с JWT другого домена, без активных ролей, без `WEB_UI_LOGIN` и без предметного права. Проверить, что подписанная медиа-ссылка и системный JWT не принимаются как пользовательская сессия.
9. Подменить `X-User`, `x-ngp-request-origin-address` и `x-forwarded-for`; проверить удаление служебных заголовков и правила доверия к исходному адресу.
10. Найти JWT, значения cookie, `Set-Cookie`, пароли устройств, секретные свойства и тела запросов в stdout, stderr, журналах NGP, каталоге и дампах. Их там не должно быть.
11. Проверить TLS к NativeBL неверным CA и неверным именем узла. Соединение должно отклоняться.
12. Сравнить результат прямого вызова NativeBL с вызовом через конфигуратор: права одного пользователя не должны расширяться.

### 10.3. Жизненный цикл

Общие проверки (любой сценарий):

1. Запустить узел до готовности NativeBL, при недоступном NativeBL и при занятом адресе сервиса. Сервис не должен объявлять готовность раньше bind и проверки.
2. Убить сервис бакенда во время чтения, записи и SSE. Проверить перезапуск, обновление адреса/готовности и восстановление WebUI.
3. Перезапустить HttpServer без остановки сервиса бакенда (A, B). Проверить обнаружение текущего адреса новым процессом. При непостоянном хранилище cookie должен получить `401` и пройти вход повторно.
4. Перезапустить NativeBL без остановки сервиса. Проверить `503`, восстановление канала и выяснение неизвестного исхода.
5. Остановить сервис при активных SSE и длительных RPC. Проверить отмену, сохранение журнала и отсутствие новых запросов.
6. Перезапустить узел и сменить пакет сервиса. Проверить совместимость журнала и отсутствие двух активных экземпляров.
7. Обновить JWT во время активного SSE, затем выйти и отозвать сессию. Поток не должен продолжать выдавать данные после отзыва.

Сценарий A:

1. Занять управляющий порт до запуска. Сервис должен сообщить ошибку bind и завершиться, а не выбирать другой порт молча.
2. Проверить, что первое `ProviderMessage` отправляется только после bind HTTP и проверки NativeBL, а запись каталога появляется и исчезает вместе с процессом.
3. Проверить перезапуск Watchdog с задержкой до 10 с и обновление адреса в каталоге.

Сценарий B:

1. Проверить, что `systemctl is-active` / статус службы совпадают с фактической готовностью: `READY=1` отправляется после bind и проверки NativeBL, а не при старте процесса.
2. Остановить пульс `WATCHDOG=1` и уронить процесс: проверить перезапуск по политике, backoff и переход в `failed` после `StartLimitBurst`.
3. Проверить drain: остановка юнита при активных SSE завершает поток в пределах `TimeoutStopSec` без потери журнала.
4. Остановить узел NGP: служба останавливается по `PartOf`/зависимости; запустить — стартует автоматически.
5. Проверить права на env-файл/учётные данные (0600, выделенная учётная запись) и отсутствие секретов в argv и журнале.
6. Windows: проверка автоперезапуска по `sc failure`, graceful stop через SCM, зависимость от службы NGP.

Сценарий C:

1. Перезапустить HttpPlugin: дочерний процесс завершается вместе с плагином, SSE рвутся, после старта плагина сервис перезапускается и префикс `/backend/api` снова готов.
2. Уронить дочерний процесс: плагин перезапускает его с backoff, читает новый handshake, до готовности возвращает `503 problem+json`.
3. Завершить процесс NGP: убедиться в отсутствии осиротевшего дочернего процесса.
4. Проверить разделение handshake-строк и журнальных строк stdout, отсутствие секретов в stdout и корректность PID в журнале.

### 10.4. Сквозные сценарии WebUI

Сначала выполнить транспортные тесты стенда из `consolem/api/BACKEND.md:227` против префикса `/backend/api`. Затем прогнать критерии `ACCEPTANCE.md` для каждого объявленного семейства операций. Отдельно проверить две вкладки, потерю SSE-истории, `412`, `428`, частичный успех и повтор `idempotencyKey`. Во всех сценариях WebUI использует только cookie `session`, а исходный `client.js` остаётся без изменений.

Для вертикального среза после этапа 2 пользователь открывает список и карточку камеры, меняет имя, получает новую версию и видит событие другой вкладки. После принятия изменения WebUI показывает отдельно сохранённую конфигурацию и наблюдаемое состояние, а не выдаёт ответ NativeBL за мгновенную работу устройства.

## 11. Риски и вопросы, требующие дополнительной проработки

| Вопрос | Почему он важен | Что исследовать или у кого получить решение | Блокирует первый этап |
|---|---|---|---|
| Какой сценарий жизненного цикла выбрать для первого среза? | От выбора зависят доработки NGP, способ адресации и цена входа для разработки | Совместное решение владельцев NGP и команды бакенда; рекомендация — в 6.4 | Да |
| Как сценарий B получает TLS-конфигурацию NativeBL? | Конфигурация принадлежит SecurityManager узла; systemd/SCM о ней не знают | Владельцы NGP: экспорт файла/credentials, ручная настройка или мостик | Только сценарий B |
| Может ли HttpPlugin получить локальную TLS-конфигурацию внутри процесса NGP (сценарий C)? | Доставка через stdin требует, чтобы плагин сам владел конфигурацией `grpc-channel` | Владельцы HttpPlugin и SecurityManager | Только сценарий C |
| В каком месте входа NGP сервер выдаёт cookie `session`? | Без серверной выдачи cookie плагин не получит JWT и не создаст сессию; WebUI менять не требуется | Владельцы NGP WebUI и HttpPlugin: точка обработки успешного входа и второго фактора | Да |
| Должны ли cookie-сессии переживать перезапуск HttpServer? | Хранилище в памяти завершает все сессии при перезапуске | Владельцы NGP и продукта: допустим повторный вход или нужно защищённое общее хранилище с шифрованием и отзывом | Для прототипа — нет, для выпуска — да |
| Какой код возвращать при недоступности сервиса или NativeBL? | Закрытый `ProblemCode` не содержит общего upstream-отказа | Владельцы контракта: расширить смысл `CONNECTION_FAILED` или добавить код | Да |
| Поддерживает ли cpp-netlib все нужные статусы и callback разрыва? | От них зависят доработки HttpServer и отмена unary-запросов | Владельцы `CIS/HttpServer`: проверить версию библиотеки и предложить интерфейс | Да |
| Достаточно ли предварительной проверки `config_etag`? | Между чтением и `ChangeConfig` остаётся гонка | Владельцы NativeBL и продукта: нужен ли `expected_config_etag` | Для чтения — нет, для записи — да |
| Должен ли журнал операций переживать перезапуск? | Без него нельзя безопасно продолжить длительную операцию и память повторов | Команда бакенда и продукт: сроки хранения, секреты, миграции | Для длительных операций — да |
| Какие версии NGP и proto поддерживаются? | Поля и предметные возможности различаются; сценарий B обязан явно отвергать несовместимую версию NativeBL | Владельцы NGP: публичная политика proto и совместимость | Да |
| Достаточно ли 10 МиБ для пакетов прав и нужен ли chunked? | Ограничение срабатывает до плагина и может дать неправильный формат ошибки | Замерить максимальные снимки; владельцы HttpServer подтвердить поведение chunked | Нет, если измерения укладываются |
| Нужна ли дополнительная аутентификация на loopback? | Локальный процесс может обратиться к сервису напрямую | Совместное решение NGP и безопасности: модель угроз узла, секрет запуска или UDS | Для прототипа — нет, для выпуска — да |
| Кто владеет обновлением пакета и журналом совместимости? | Самостоятельное обновление (особенно в сценарии B) может оставить несовместимые proto и состояние | Владельцы дистрибутива NGP и команда бакенда | Нет |
| Какие операции NGP может объявить полностью? | Часть модели WebUI не совпадает с NativeBL | Совместная карта операций и версий NGP | Не для чтения камер; да для этапов 3–4 |
| Как подтверждать наблюдаемое применение правки? | `ChangeConfig` подтверждает сохранение, а не работу устройства | Владельцы предметных сервисов: события и проекции состояния | Для этапа 2 — да |
| Как центральный режим получает JWT каждого домена? | Общий системный аккаунт нарушил бы модель прав | Отдельное исследование федерации удостоверений | Нет |

## 12. Список источников

### Контракт и WebUI

- `consolem/api/openapi.json:12` — переменный `baseUrl`; `:4035` — SSE и `Last-Event-ID`; `:4364` — cookie-сессия; `:8425` — коды ошибок.
- `consolem/api/client.js:17` — HTTP-клиент, credentials, `ETag` и `EventSource`.
- `consolem/api/README.md:46` — карта 86 продуктовых и 3 служебных операций.
- `consolem/api/BACKEND.md:103` — версии, групповые операции, досылка и CORS.
- `consolem/api/ACCEPTANCE.md:13` — сквозные критерии WebUI.
- `consolem/index.html:2093` — размещение `/backend/` и относительный `api`.

### HttpServer и HttpPlugin

- `ngp.axxon/CIS/HttpServer/include/HttpServer/HttpRequest.h:15` — путь, query, тело и заголовки запроса.
- `ngp.axxon/CIS/HttpServer/include/HttpServer/HttpResponse.h:18` — статусы и асинхронная запись.
- `ngp.axxon/CIS/HttpServer/include/HttpServer/IServlet.h:15` — набор методов обработчика.
- `ngp.axxon/CIS/HttpServer/src/HttpServer.cpp:328` — диспетчер методов; `:636` — регистрация; `:765` — CORS и перехватчики; `:910` — самый длинный префикс.
- `ngp.axxon/CIS/HttpServer/src/HttpServerImpl.h:19` — ограничение тела 10 МиБ.
- `ngp.axxon/mmss/HttpPlugin/Service.cpp:248` — создание HttpServer и регистрация обработчиков; `:340` — права и аутентификация.
- `ngp.axxon/mmss/HttpPlugin/BearerAuthInterceptor.cpp:78` — Bearer JWT и `AuthSession`.
- `ngp.axxon/mmss/HttpPlugin/RightsInterceptor.cpp:31` — проверка `WEB_UI_LOGIN`.
- `ngp.axxon/mmss/HttpPlugin/ProtoHelper.h:135` — потоковый SSE.
- `ngp.axxon/mmss/HttpPlugin/ProxyServlet.cpp:344` — специализированный RTSP-прокси.
- `ngp.axxon/Primitives/HttpClient/include/HttpClient/HttpClient.h:16` — cpp-netlib клиент.
- `ngp.axxon/Primitives/CloudUtils/HttpClient.cpp:62` — синхронный Curl-клиент.
- `ngp.axxon/Primitives/ConsulUtils/src/AsyncConsulRequest.cpp:82` — асинхронный Beast-клиент с буферизацией ответа.

### Сценарий A: plugins-support и обнаружение

- `ngp.axxon/mmss/plugins-support/PluginsLauncher/PluginsApp.cpp:268` — создание Watchdog и запуск процесса.
- `ngp.axxon/mmss/plugins-support/PluginsLauncher/PluginWatchdog.cpp:105` — проверка и перезапуск; `:147` — аргументы и stdin.
- `ngp.axxon/mmss/plugins-support/PluginsLauncher/PluginsService.cpp:295` — регистрация сервисов; `:344` — подключение и инициализация; `:474` — готовность; `:550` — обрыв канала.
- `ngp.axxon/mmss/plugins-support/PluginsRepLoader/protos/plugins/plugins-support/v1/PluginsProvider.proto:146` — инициализация и управляющий поток.
- `ngp.axxon/mmss/plugins-support/PluginsRepLoader/protos/plugins/plugins-support/v1/ServiceDiscovery.proto:6` — описание `ServiceInfo`.
- `ngp.axxon/mmss/plugins-support/PluginsRepLoader/protos/plugins/serialization/v1/plugin_settings.proto:109` — настройки плагина.
- `ngp.axxon/CIS/InfraServer_IDL/LocalServiceCatalog.h:21` — типы и регистрация в каталоге.
- `ngp.axxon/mmss/plugins-support/PluginsRepLoader/src/PluginsHelpers.cpp:218` — выбор управляющего порта с гонкой bind-close.
- `ngp.axxon/BL/NativeBL/PluginConfigurator.cpp:82` — связь единицы плагина с активацией.

### Сценарий C: ChildProcess

- `ngp.axxon/Primitives/CorbaHelpers/src/ChildProcess.cpp:132` — перенаправление stdout/stderr в журнал; `:290` — запуск; `:411` — завершение и ожидание.

### Сценарий B: внешние механизмы (не входят в репозиторий)

- systemd.service — типы служб, рестарт-политики: https://www.freedesktop.org/software/systemd/man/latest/systemd.service.html
- systemd.exec — `LoadCredential`, изоляция и лимиты: https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html
- sd_notify — протокол `READY=1` и `WATCHDOG=1`: https://www.freedesktop.org/software/systemd/man/latest/sd_notify.html
- Документация Microsoft по службам Windows (SCM): https://learn.microsoft.com/en-us/windows/services/services

### NativeBL и безопасность

- `ngp.axxon/BL/NativeBL/Module.cpp:64` — TLS credentials; `:334` — прослушивание `NativeBLPort`.
- `ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:15` — исключения; `:100` — проверка каждого RPC.
- `ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/auth/Authentication.proto:55` — JWT и срок действия в ответе входа.
- `ngp.axxon/BL/NativeBLClient/src/NativeBLClient.cpp:48` — реализация `GetLocalBL`.
- `ngp.axxon/BL/LocalBLClient/src/Config.cpp:25` — локальный endpoint, TLS и системная сессия.
- `ngp.axxon/BL/LocalBLClient/docs/schema/grpc-channel.schema.json:1` — формат TLS-конфигурации.
- `ngp.axxon/Primitives/GrpcHelpers/src/MetaCredentials.cpp:48` — `auth_token`.
- `ngp.axxon/Primitives/GrpcHelpers/src/NgpMetadata.cpp:14` — язык, тип клиента и исходный адрес.
- `ngp.axxon/CIS/SecurityManager/TokenManager.cpp:60` — системный JWT.
- `ngp.axxon/BL/NativeBL/PermissionsIO.cpp:716` — неограниченные права системной роли.

### Предыдущие исследования

- [04-архитектура-http-api-ngp.md](04-архитектура-http-api-ngp.md) — HTTP API, модель конфигурации и предметные ограничения.
- [05-адаптер-ngp.md](05-адаптер-ngp.md) — границы сервиса бакенда, идемпотентность, секреты и исходы операций.
- [06-grpc-подключение-адаптера-ngp.md](06-grpc-подключение-адаптера-ngp.md) — gRPC, TLS, metadata и среда выполнения.
- [07-интеграция-бакенда-конфигуратора-в-ngp-review-glm-5.3.md](07-интеграция-бакенда-конфигуратора-в-ngp-review-glm-5.3.md) — ревью выбора механизма жизненного цикла.
