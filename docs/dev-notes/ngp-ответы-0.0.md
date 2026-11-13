# Ответы исследователя NGP к плану 0.0 (Н-1…Н-6)

Вопросы — `docs/plans/0.0-каркас.md`, раздел 8. Заметка нужна двум разработчикам: тому, кто пишет поддельный NGP (gRPC-сервер, который повторяет поведение NativeBL), и тому, кто пишет адаптер бакенда к NGP. Поэтому в каждом ответе есть коды, поля proto и значения, а в конце — что из этого следует для обоих.

Уже найденное не повторяю, а ссылаюсь: `notes/14-работа/ngp-подключение.md`, раздел 4.1 (`ListUnits`) и раздел 2.3 (токен). Поведение, которое видно только на стенде, помечено `UNVERIFIED` и внесено в `docs/dev-notes/проверки-на-стенде.md`, раздел 3 (П0-4…П0-10).

Сокращение `P` = `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`, `NBL` = `../ngp.axxon/BL/NativeBL`. Номера строк проверены скриптом `docs/dev-notes/работа/ngp_answers_audit.py` (раздел 8).

## 0. Краткий вывод

- **Н-1.** Пустой `unit_uids` NativeBL заменяет на `root`. Ответ — один объект `root` (`type="root"`), внутри него домен (`type="Domain"`, uid `domains/<имя домена>`), внутри домена узлы (`type="Node"`, uid `hosts/<узел>`, `stripped=true`). Маску `display_mode` для корня NativeBL не применяет. Дочерние объекты узла приходят только на запрос `hosts/<узел>`.
- **Н-2.** Неверный пароль и неизвестный логин — `error_code=2` (`WRONG_CREDENTIALS`). Блокировка — `4` (`USER_LOCKED`), в том числе на той попытке, которая блокирует. Второй фактор — `12` (`SECOND_FACTOR_AUTH_NEEDED`) без токена. Статус gRPC при всех этих кодах — OK. `expires_at` — строка вида `20261113T153000` в UTC без `Z` и без разделителей.
- **Н-3.** `userId` даёт `AuthenticateEx2.user_id`; `login` и `name` даёт `SecurityService.GetRestrictedConfig.current_user`. Часовой пояс ОС узла даёт `TimeZoneManager.GetTimeZone.current_timezone`. Одного RPC «кто я» в NGP нет.
- **Н-4.** Узел — только `[-A-Za-z0-9]`. Части uid разделены `/`, тип и номер — `.`. Номер камеры — `[A-Za-z0-9_]{1,20}`, числовой счётчик или UUID с `-`. Контекст архива содержит Base32 (`A-Z2-7`). Экранирования нет. Узел входит в uid, поэтому перенос камеры на другой сервер меняет uid. Номер удалённой камеры может достаться новой камере.
- **Н-5.** Статус gRPC — OK. Несуществующий объект на живом узле — в `not_found_objects`. Объект несуществующего или недоступного узла — в `unreachable_objects`, после таймаута рассылки до 15 с. Отказ в праве на устройства выглядит как `not_found_objects`.
- **Н-6.** Отдельного поля «объект → сервер» нет ни в `UnitDescriptor`, ни в `domain.Camera`. Связь даёт только uid: префикс `hosts/<узел>` или положение объекта в дереве под `hosts/<узел>`. Сам NativeBL маршрутизирует запросы разбором uid.

## 1. Н-1. `ListUnits` с пустым списком

**Короткий ответ.** Корень `root` → домен → узлы. Дочерние объекты узла (камеры, архивы, детекторы) в ответ на пустой список не попадают; их отдаёт отдельный запрос `ListUnits(["hosts/<узел>"])`.

### Доказательства

**Маршрут.** Пустой список не уходит в рассылку по узлам: карта запросов пуста, и NativeBL обрабатывает запрос сам (`NBL/ConfigurationService.cpp:527`). Затем подставляет `root` (`NBL/ConfigurationService.cpp:557-558`). `root` обслуживает `RootConfigurator`: он принимает `root` и `domains/<x>` (`NBL/DomainConfigurator.cpp:55-59`).

**Объект `root`** (`NBL/DomainConfigurator.cpp:81-98`):

| Поле `UnitDescriptor` | Значение |
|---|---|
| `uid` | `"root"` |
| `display_id` | `"root"` |
| `type` | `"root"` |
| `units` | один объект-домен, если домен есть |
| `factory` | один шаблон `type="Domain"`, только если домена нет (`domainId` пуст) |
| остальное | пусто: `display_name`, `status` (0, `UNIT_STATUS_UNSPECIFIED`), `properties` |

**Объект домена** (`NBL/DomainConfigurator.cpp:208-239`, имя и признак активации — `NBL/BatchLoader.cpp:105-108` из `DomainManager.EnumerateNodes`):

| Поле | Значение |
|---|---|
| `type` | `"Domain"` (`NBL/DomainConfigurator.cpp:26`) |
| `display_id` | имя домена `domain.name()` |
| `uid` | `"domains/" + имя домена` |
| `display_name` | `domain.display_name()` |
| `properties` | одно строковое свойство `display_name` |
| `status` | `UNIT_STATUS_ACTIVE`(1), если домен активирован, иначе `UNIT_STATUS_INACTIVE`(2); у неактивного домена узлов и шаблонов нет |
| `units` | узлы домена (`GetOwned`) |
| `factory` | шаблон `type="Node"` со свойствами адреса и порта; в перечисление адресов попадают свободные узлы (`NBL/DomainConfigurator.cpp:241-260`) |

**Объект узла внутри домена** (`NBL/DomainConfigurator.cpp:228-239`):

| Поле | Значение |
|---|---|
| `type` | `"Node"` (`NBL/DomainConfigurator.cpp:27`) |
| `display_id` | имя узла `HostName` |
| `uid` | `"hosts/" + имя узла` |
| `status` | `ACTIVE`(1), если узел в состоянии `STARTED`, иначе `INACTIVE`(2) |
| `stripped` | `true` |
| `display_name` | `node.display_name()` (`NBL/BatchLoader.cpp:58`) |
| `properties`, `units`, `factory` | пусто |

**Маска не действует на корень.** `RootConfigurator::ListUnit` не вызывает `WithSubunits()`/`WithFactory()` и всегда кладёт домен и узлы (`NBL/DomainConfigurator.cpp:75-108`). Маска `0` означает полный ответ (`NBL/UnitConfigurator.cpp:31-58`).

**Дочерние объекты узла** — ответ на `ListUnits(["hosts/<узел>"])`, его обслуживает `NodeConfigurator` (`NBL/NodesConfigurator.cpp:86-90`, `:107-286`):

- Сам узел: `uid` как в запросе, `type="Node"`, `display_id` = имя узла, `display_name` из списка узлов домена или имя узла, `status` **всегда** `ACTIVE` (`NBL/NodesConfigurator.cpp:130-135`). Свойство `display_name` — при `VM_WITH_PROPERTIES` (`:141-144`).
- Дочерние объекты — при `VM_WITH_SUB_UNITS` (`:151`). NativeBL перебирает имена конфигураций узла и добавляет укороченные (`stripped`) описания: 18 ветвей с 17 разными функциями `AddStripped*` (камера `DeviceIpint`, детекторы, архив, аудиомонитор, HTTP-сервер, агент экспорта, СКУД и другие; `:159-251`). uid ребёнка — `hosts/<узел>/<Тип>.<номер>` (`:162`; формат — `../ngp.axxon/Primitives/CorbaHelpers/include/CorbaHelpers/ObjectName.h:223-231`).
- Камера (`NBL/IpintConfigurator.cpp:2450-2496`): `uid` = `access_point` = `hosts/<узел>/DeviceIpint.<номер>`, `type="DeviceIpint"`, `stripped=true`, `status` по признаку «включена», `config_name` и `config_etag`. При `VM_WITH_PROPERTIES` — свойства производителя, модели, адреса, порта, `display_id`, `display_name`.
- Шаблоны создания (`factory`) — при `VM_WITH_FACTORY`, 14 вызовов `Add*Factory` (`:264-285`).

**Особенность: обрыв списка детей.** Если на узле есть хотя бы один шаблон настроек, а у очередного дочернего объекта нет назначенных шаблонов, `ListUnit` выходит через `return` (`NBL/NodesConfigurator.cpp:253-258`). Остальные дети и все `factory` в ответ не попадают. По коду это ошибка NativeBL; на стенде — `UNVERIFIED` (П0-6).

### Что значит для поддельного NGP

- На пустой список отдавать ровно один `root` с вложенным доменом и узлами, независимо от `display_mode`. Узлы — `stripped=true`, без детей.
- На `hosts/<узел>` отдавать узел со `status=ACTIVE` и детьми по маске. Детей — `stripped=true`, uid в форме `hosts/<узел>/<Тип>.<номер>`.
- Обрыв списка (П0-6) поддельный NGP по умолчанию не воспроизводит; его можно включить флагом для теста адаптера.

### Что значит для адаптера

- Индекс домена строится в два шага: `ListUnits([])` даёт узлы, затем `ListUnits(["hosts/<узел>", …])` по узлам. Это совпадает с выводом документа 14 (раздел 4.1).
- Статус узла брать из ответа на `root`, а не из ответа на `hosts/<узел>`: там он всегда `ACTIVE`.
- Не считать, что `stripped=true` означает «детей нет»: это «описание неполное, запроси отдельно» (`P/config/ConfigurationService.proto:72-78`).

## 2. Н-2. Коды `AuthenticateEx2` и формат `expires_at`

**Короткий ответ.** Ошибки входа приходят в `error_code` при статусе gRPC OK. `expires_at` — строка `YYYYMMDDTHHMMSS` в UTC (базовый формат ISO 8601 без `Z`), не RFC 3339.

### Доказательства

Путь вызова: `AuthenticateEx2` → `AuthenticateExHandler` → `authenticate()` → `processAuthError()` (`NBL/AuthenticateService.cpp:368`, `:402-408`, `:72-122`). Код входа рождает клиент менеджера безопасности: он переводит исключения CORBA в `AuthenticateCode` (`../ngp.axxon/CIS/SecurityManager/client/src/Authenticate.cpp:82-111`). Исключения бросает `doAuthenticate` менеджера безопасности (`../ngp.axxon/CIS/InfraServer/SecurityManager.cpp:825-978`).

| Ситуация | Где решается | `error_code` (`P/auth/Authentication.proto:131-154`) | Прочие поля |
|---|---|---|---|
| Неизвестный логин | `PreAuthenticate` подставляет несуществующего пользователя (`../ngp.axxon/CIS/InfraServer/SecurityManager.cpp:1476-1479`), затем `AuthFailed` (`:848-849`) | `2` `WRONG_CREDENTIALS` | токена нет |
| Неверный пароль | `VerifyResponse` → `VRFail` → `runtime_error("backend")` → `AuthFailed` (`../ngp.axxon/CIS/InfraServer/SecurityManager.cpp:948-956`, `:973-977`) | `2` `WRONG_CREDENTIALS` | токена нет |
| Неверный пароль, исчерпан лимит попыток | `BlockUserIfNeeded` → `UserLocked` (`../ngp.axxon/CIS/InfraServer/SecurityManager.cpp:952-953`) | `4` `USER_LOCKED` | токена нет |
| Пользователь уже заблокирован (пароль любой) | проверка до пароля (`../ngp.axxon/CIS/InfraServer/SecurityManager.cpp:851-855`) | `4` `USER_LOCKED` | токена нет |
| Вход запрещён расписанием | `TimezoneDenied` (`../ngp.axxon/CIS/InfraServer/SecurityManager.cpp:857-861`) | `11` `TIMEZONE_DENIED` | |
| IP-адрес клиента запрещён | `IPBlocked` (`../ngp.axxon/CIS/InfraServer/SecurityManager.cpp:865-869`) | `5` `IP_BLOCKED` | |
| Второй сеанс запрещён | `AlreadyLogged` (`../ngp.axxon/CIS/InfraServer/SecurityManager.cpp:1032-1036`) | `6` `ALREADY_LOGGED` | |
| Лимит соединений по типу клиента | `ConnectionsCountLimit` (`../ngp.axxon/CIS/InfraServer/SecurityManager.cpp:1037-1042`) | `1` `GENERAL_ERROR` | `error_description.reached_connection_limit=true` (`NBL/AuthenticateService.cpp:109-112`) |
| Нужен второй фактор | пароль верен, у пользователя включён TFA (`../ngp.axxon/CIS/SecurityManager/client/src/Authenticate.cpp:192-201`) | `12` `SECOND_FACTOR_AUTH_NEEDED` | см. ниже |
| Любое исключение в обработчике | `NBL/AuthenticateService.cpp:1043-1057` | `1` `GENERAL_ERROR` | |
| Узел вне домена | `NBL/AuthenticateService.cpp:966-971` | — | **статус gRPC `UNAVAILABLE`** «domain not activated, try again later» |

Коды `8` `PASSWORD_INVALID` и `10` `WRONG_SUPERVISOR_ROLE` в `processAuthError` есть (`NBL/AuthenticateService.cpp:97-102`), но путь `Authenticate2` их не порождает: `tryAuthenticateCommonPart` не ловит соответствующих исключений (`../ngp.axxon/CIS/SecurityManager/client/src/Authenticate.cpp:82-111`). Коды `20`–`25` относятся к `AuthenticateBySecondFactor` (`NBL/AuthenticateService.cpp:660-752`).

**Второй фактор** (`NBL/AuthenticateService.cpp:1000-1018`):

- `error_code=12`, `token_value` пуст: `fillResponse` не вызывается.
- `auth_second_factor_info.type` = `GOOGLE_AUTHENTICATOR`(1) или `SUPERVISOR_AUTHENTICATOR`(2) (`P/auth/Authentication.proto:18-23`).
- `auth_second_factor_info.session_id` — новый UUID.
- `auth_second_factor_info.session_expires_at` — **строка с числом секунд**, а не дата: `"60"` для Google Authenticator, `"270"` для подтверждения супервизором (`NBL/AuthenticateService.cpp:34-35`, `:1008-1012`). Комментарий proto называет поле «временем», но код кладёт длительность.
- Следующий шаг — `AuthenticateBySecondFactor` (`P/auth/Authentication.proto:282`).

**Успешный ответ** (`NBL/AuthenticateService.cpp:931-957`): `token_name="auth_token"` (`../ngp.axxon/Primitives/GrpcHelpers/src/MetaCredentials.cpp:48`), `token_value` = JWT, `expires_at`, `expires_in` (секунды жизни токена), `is_unrestricted`, `user_id` (UUID пользователя), `roles_ids`, `credential_traits`.

**Формат `expires_at`.** Значение — `boost::posix_time::to_iso_string(GetExpirationTime())` (`NBL/AuthenticateService.cpp:942`). Время жизни задаёт `TokenManager`: `IssuedAt = second_clock::universal_time()`, `ExpirationTime = IssuedAt + TTL` (`../ngp.axxon/CIS/SecurityManager/TokenManager.cpp:52-53`). Значит, время в UTC и с точностью до секунды. `to_iso_string` даёт базовый формат ISO 8601 `YYYYMMDDTHHMMSS`; дробная часть `,ffffff` появляется только при ненулевых долях секунды, а при `second_clock` их нет. Признака зоны (`Z`, `+00:00`) нет. Пример: `20261113T153000`. Что `GetReader(token)` на стороне NativeBL читает то же время из JWT без потерь, — `UNVERIFIED` (П0-2, уже в списке).

Для сравнения: `GetSessionInfo` отдаёт `expires_at` типом `google.protobuf.Timestamp` (`P/auth/Authentication.proto:226-232`, `NBL/AuthenticateService.cpp:379-392`).

### Что значит для поддельного NGP

- Отвечать статусом OK и кодом в `error_code`; `UNAVAILABLE` — только для режима «узел вне домена».
- Для неизвестного логина и неверного пароля — одинаково `2`. Счётчик неудачных попыток с переходом в `4` на пороговой попытке — по настройке набора; порог в NGP задаёт политика, его значение по умолчанию не прослежено (`UNVERIFIED`, П0-5).
- `expires_at` формировать как `YYYYMMDDTHHMMSS` в UTC, `expires_in` — целое число секунд (300 по умолчанию, документ 14, раздел 2.3).
- Второй фактор: `error_code=12`, пустой `token_value`, `session_expires_at="60"`.

### Что значит для адаптера

- Не проверять успех по статусу gRPC: проверять `error_code == 0` и непустой `token_value`.
- Разбирать `expires_at` форматом `%Y%m%dT%H%M%S` как UTC; при неудаче разбора считать срок от `expires_in`. Наружу отдавать RFC 3339.
- Код `1` с `error_description.reached_connection_limit` и код `1` без него — разные ответы клиенту: первый — «лимит сеансов», второй — внутренняя ошибка.
- Код `12` на этапе 0 — отказ во входе с понятной причиной: второй фактор в план 0.0 не входит.

## 3. Н-3. `userId`, `login`, `name` и часовой пояс для `GET /me`

**Короткий ответ.** Один RPC всё не даёт. Нужны два вызова и одно значение из ответа входа.

| Поле `/me` | Источник | Ссылка |
|---|---|---|
| `userId` | `AuthenticateResponseEx.user_id` (UUID владельца токена) при входе; либо `GetRestrictedConfigResponse.current_user.index` | `NBL/AuthenticateService.cpp:945`; `NBL/SecurityService.cpp:3829-3830`, `:3866-3867` |
| `login` | `current_user.login`; также `GetSessionInfoResponse.login` | `NBL/SecurityService.cpp:580-584`; `NBL/AuthenticateService.cpp:388` |
| `name` | `current_user.name` | `NBL/SecurityService.cpp:591` |
| часовой пояс | `GetTimeZoneResponse.current_timezone.timezone_id` (и `timezone_name`) | `NBL/TimeZonesManager.cpp:215-237` |

### Доказательства

**`SecurityService.GetRestrictedConfig`** — метод «для непривилегированных пользователей» (`P/security/SecurityService.proto:241-246`). Обработчик берёт владельца сессии из метаданных вызова, ищет его среди пользователей конфигурации и заполняет `current_user` полностью через `fillUser` (`NBL/SecurityService.cpp:3815-3876`). Проверки права в начале обработчика нет; списки `all_users` и `all_roles` заполняются только при праве настройки пользователей (`:3843-3852`). Поля `User` — `P/security/User.proto:13-46`; `fillUser` заполняет `index`, `login`, `name`, `comment`, даты, `enabled`, `email`, `restrictions`, `locked_till` (`NBL/SecurityService.cpp:580-616`).

**`AuthenticationService.GetSessionInfo`** отдаёт только `login` и `expires_at` и принимает токен в теле запроса (`P/auth/Authentication.proto:221-232`). Подпись токена он не проверяет: вызывает `MakeDummyVerifier` (`NBL/AuthenticateService.cpp:381-386`). Имени пользователя в JWT пользователя нет: `TokenManager` заполняет `Name` только у системного токена (`../ngp.axxon/CIS/SecurityManager/TokenManager.cpp:46-53`, `:68-71`).

**`TimeZoneManager.GetTimeZone`** читает часовой пояс операционной системы того узла, который принял вызов (`P/tz/TimeZonesManager.proto:202-207`). На Linux он запускает `tzManager --get` и делит первую строку по пробелу: `timezone_id` = `Europe/Moscow`, `timezone_name` = `UTC+03:00` (`NBL/TimeZonesManager.cpp:215-237`). На Windows `timezone_id` — ключ реестра Windows, например `Russian Standard Time` (`:163-172`). При сбое `tzManager` ответ пустой, статус OK (`:238-243`). Каждый вызов ещё и перечисляет все пояса через `tzManager --list` (`:245-260`). Поля `node_name` у запроса нет (`P/tz/TimeZonesManager.proto:143-145`), то есть пояс другого узла этим RPC не узнать.

Не путать с `ListTimeZones`/`BatchGetZones` того же сервиса: это расписания (`TZInterval`), а не пояса ОС (`NBL/TimeZonesManager.cpp:108-136`).

### Что значит для поддельного NGP

- `AuthenticateEx2` заполняет `user_id` UUID-строкой пользователя набора.
- `GetRestrictedConfig` отдаёт `current_user` с `index` = тот же UUID, `login`, `name`; `all_users`/`all_roles` можно оставлять пустыми.
- `GetTimeZone` отдаёт `current_timezone{timezone_id:"Europe/Moscow", timezone_name:"UTC+03:00"}` и пустой или короткий `available_timezones`. Значение — из набора.

### Что значит для адаптера

- `userId` взять из ответа входа и держать рядом с токеном; `login` и `name` — из `GetRestrictedConfig`.
- Совпадает ли строка `user_id` (`StringifyUUID`) со строкой `current_user.index` побуквенно (регистр, дефисы), по коду не видно — `UNVERIFIED` (П0-7). До проверки сравнивать без учёта регистра.
- `GetTimeZone` дорогой (два запуска внешней программы) и отдаёт пояс одного узла. Кэшировать ответ; на Windows-узле `timezone_id` не IANA и требует перевода таблицей. Какой узел считать «поясом системы» в многоузловом домене — решение владельца.
- Нужно ли право на `GetTimeZone` и `GetRestrictedConfig` на уровне перехватчика gRPC, по обработчикам не видно — `UNVERIFIED` (П0-8).

## 4. Н-4. Символы в uid и стабильность uid

**Короткий ответ.** Экранирования в uid нет: `/` всегда разделяет части, последняя `.` в части отделяет тип от номера. Отсюда ограничения на символы. uid стабилен между перезапусками, пока не меняется имя узла. Перенос на другой сервер меняет uid.

### Доказательства

**Разбор строки.** `StringToCosName` режет строку по каждому `/` и делит часть по **последней** `.` на `id` и `kind`; экранирование не поддерживается (`../ngp.axxon/Primitives/CorbaHelpers/src/Naming.cpp:461-498`). Строка из частей собирается без экранирования (`../ngp.axxon/Primitives/CorbaHelpers/include/CorbaHelpers/ObjectName.h:223-231`). Разбор uid камеры в NativeBL требует, чтобы части не содержали ни `/`, ни `.`: `+~(set='/','.')` (`NBL/UnitConfigurator.cpp:280-307`). uid, который не прошёл разбор, не совпадает ни с одним конфигуратором камеры.

**Какие символы бывают** (по коду; полный перечень видов объектов не проверен):

| Часть uid | Символы | Ссылка |
|---|---|---|
| Префикс | `hosts`, `domains`, `root` | `NBL/UnitConfigurator.cpp:20-21`, `NBL/DomainConfigurator.cpp:24` |
| Имя узла | `[-A-Za-z0-9]+`; запрещены `LOCALHOST`, `TEST`, `EXAMPLE`, `INVALID`. Без `NGP_NODE_NAME` берётся имя хоста в верхнем регистре | `../ngp.axxon/CIS/AppHost/src/Misc.cpp:21-37`; `../ngp.axxon/Vendor/RuntimeConfig/src/Envar.cpp:413-425`, `:34-37` |
| Тип объекта | латинские буквы без `.` и `/`: `DeviceIpint`, `MultimediaStorage`, `AVDetector` и т. п. | `NBL/NodesConfigurator.cpp:164-251` |
| Номер камеры | `[A-Za-z0-9_]`, 1–20 символов, если клиент задал `display_id`; иначе номер от `SuggestObjectId` | `NBL/IpintConfiguratorHelper.cpp:931-941` |
| Номер от `SuggestObjectId` | десятичное число «максимум + 1»; после 10⁹ — UUID с `-` | `../ngp.axxon/CIS/InfraServer/ConfigRepo.cpp:511-554`, `:45` |
| Контекст архива | `ArchiveContext.<Base32 имени камеры>`, алфавит `A-Z2-7` | `NBL/ArchiveConfigurator.cpp:395-398`, `:707`; `../ngp.axxon/Primitives/Crypto/src/Base32.cpp:12` |

Итого в uid встречаются `A-Z a-z 0-9 - _ . /`. Символы `:`, пробел, кириллица по найденному коду в uid не попадают; для видов объектов, которые я не открывал, это `UNVERIFIED` (П0-1, уже в списке).

**Стабильность между перезапусками.** Имена конфигураций хранятся в репозитории без узла (`NT_INCOMPLETE`, `Тип.номер`), а `NodeConfigurator` добавляет имя текущего узла при каждом перечислении (`NBL/NodesConfigurator.cpp:159-162`; `QualifyNode` — `../ngp.axxon/Primitives/CorbaHelpers/include/CorbaHelpers/ObjectName.h:694-704`). Значит, uid стабилен, пока не меняется имя узла. Если `NGP_NODE_NAME` не задан и меняется имя хоста, меняются uid всех объектов узла.

**Перенос на другой сервер.** RPC переноса объекта между узлами в proto нет (поиск `rpc .*(Move|Transfer|Migrat|Relocat)` находит только PTZ и удаление). Перенос — это удаление на одном узле и создание на другом: uid получает другое имя узла и, скорее всего, другой номер.

**Повторное использование номера.** `SuggestObjectId` ищет максимум среди существующих имён и помнит выданные номера только в памяти процесса (`../ngp.axxon/CIS/InfraServer/ConfigRepo.cpp:519-549`). После удаления камеры с наибольшим номером и перезапуска новая камера получит тот же номер и тот же uid. На стенде — `UNVERIFIED` (П0-9).

### Что значит для поддельного NGP

- Генерировать uid строго `hosts/<узел>/<Тип>.<номер>`, узел — `[-A-Za-z0-9]`, номер — счётчик «максимум + 1» по типу.
- Отвергать (класть в `not_found_objects`) uid с лишней `.` в номере камеры, как делает разбор NativeBL.

### Что значит для адаптера

- Внешний uid нельзя строить как «uid NGP как есть» в пути URL без кодирования: в нём `/`. Если внешний uid выводится из uid NGP (ADR-015, К-2), кодирование должно быть обратимым и устойчивым к `-`, `_`, `.`.
- Внешний uid, вычисленный из uid NGP, меняется при переносе камеры и при смене имени узла. Повторное использование номера даёт тот же внешний uid новой камере. Если это неприемлемо, нужен собственный постоянный идентификатор (например в SharedKV) — решение владельца в ADR-015.

## 5. Н-5. `ListUnits` на несуществующий и недоступный uid

**Короткий ответ.** Статус gRPC в этих случаях — OK; сбой виден только в списках ответа. Статус `INTERNAL` NativeBL возвращает только на исключение вне конфигураторов.

### Доказательства

Поля ответа: `units`, `unreachable_objects` («временно недоступны»), `not_found_objects` («не существуют»), `more_data`, `extern_enum_constraints` (`P/config/ConfigurationService.proto:167-179`).

| Запрос | Что делает NativeBL | Куда попадает uid | Ссылка |
|---|---|---|---|
| uid текущего узла, объекта нет (камера, архив, детектор…) | конфигуратор вида принял uid, пакета конфигурации нет | `not_found_objects` | `NBL/IpintConfigurator.cpp:265-272`, `:538`; такие же ветки — в 15 конфигураторах (раздел 8) |
| uid, который не принял ни один конфигуратор (чужой формат, лишняя `.`) | «Can't find configurator» | `not_found_objects` | `NBL/ConfigurationService.cpp:609-613` |
| `domains/<чужое имя>` | `RootConfigurator` не нашёл домен | `not_found_objects` | `NBL/DomainConfigurator.cpp:100-107` |
| Объект есть, но нет права `FEATURE_ACCESS_DEVICES_SETUP` | конфигуратор камеры отказывается принять uid, дальше — как «нет конфигуратора» | `not_found_objects` | `NBL/IpintConfigurator.cpp:161-162`; `NBL/ConfigurationService.cpp:609-613` |
| Конфигуратор бросил исключение | перехват в цикле | `unreachable_objects` | `NBL/ConfigurationService.cpp:597-606` |
| `hosts/<другой узел>/…`, узел недоступен | рассылка на узел, ошибка вызова | **все** uid этой части — в `unreachable_objects` | `NBL/ConfigurationService.cpp:135-144`, `:536-544`; `NBL/SendFanoutRequest.h:47-52`; `NBL/FanoutCall.h:84-88` |
| `hosts/<несуществующий узел>/…` | маршрут по префиксу на узел с этим именем; по коду — так же, как недоступный | `unreachable_objects` (`UNVERIFIED`, П0-10) | `NBL/ConfiguratorUtils.cpp:450-462`; `NBL/RequestSender.h:168` |
| `hosts/<текущий узел>` | `NodeConfigurator` принимает любое имя узла вида `hosts/<x>` | `units`, `status=ACTIVE` | `NBL/NodesConfigurator.cpp:86-90`, `:130-135` |
| Исключение CORBA или `std::exception` вне конфигураторов (загрузка пакетов, локализация) | — | весь вызов: статус `INTERNAL`, текст `Corba exception…` или `std exception:…` | `NBL/ConfigurationService.cpp:621-630` |

**Таймаут рассылки.** `listUnits` вызывает `SendFanoutRequest` без таймаута, значит действует значение по умолчанию 15 с на узел (`NBL/SendFanoutRequest.h:221`; вызов — `NBL/ConfigurationService.cpp:536-544`). Документ 14 называет 60 с — это таймаут `ChangeConfig`, а не `ListUnits`.

**Смешанный запрос.** Если хотя бы один uid относится к другому узлу или uid разных узлов больше одного, NativeBL рассылает все части, включая часть текущего узла, по gRPC и сливает ответы (`NBL/ConfigurationService.cpp:524-553`, слияние — `:487-509`). Порядок `units` в ответе — порядок прихода ответов узлов; NativeBL его не упорядочивает.

**Повторы в списках.** `on_listunits_error` кладёт в `unreachable_objects` каждый uid части отказавшего узла (`NBL/ConfigurationService.cpp:139-142`). Если клиент передал один uid дважды, NativeBL сначала собирает uid в `unordered_set` (`NBL/ConfigurationService.cpp:1756`), повтора в ответе нет.

### Что значит для поддельного NGP

- Всегда статус OK; несуществующий объект живого узла — `not_found_objects`; объект узла, помеченного «недоступен», — `unreachable_objects` после настраиваемой задержки (по умолчанию короче 15 с, чтобы тесты шли быстро).
- uid вида `hosts/<узел не из набора>/…` — в `unreachable_objects`, как в NativeBL по коду.
- Режим «нет права на устройства» — объекты камер уходят в `not_found_objects`.

### Что значит для адаптера

- `not_found_objects` → `404` наружу только при уверенности, что у пользователя есть право: иначе NGP прячет отказ в праве под «не найдено». До проверки П0-10 и С-7 не выдавать разницу `403`/`404` по этому полю.
- `unreachable_objects` → частичный ответ с пометкой «узел недоступен», а не ошибка всего запроса.
- Таймаут адаптера на `ListUnits` — больше 15 с (рассылка NativeBL) плюс запас; повтор — один, на уровне адаптера, только для uid из `unreachable_objects`.
- Отличить «узла нет в домене» от «узел выключен» по `ListUnits` нельзя: оба дают `unreachable_objects`. Сверять имя узла со списком узлов из ответа на `root`.

## 6. Н-6. Связь «объект → сервер» без разбора uid

**Короткий ответ.** Отдельного поля нет. Связь даёт либо префикс uid `hosts/<узел>`, либо положение объекта в дереве: дети узла приходят в ответе на `ListUnits(["hosts/<узел>"])`. Сам NativeBL маршрутизирует запросы разбором uid.

### Доказательства

- В `UnitDescriptor` 20 полей (раздел 8), поля узла или сервера среди них нет (`P/config/ConfigurationService.proto:27-99`).
- В `domain.Camera` узла тоже нет, есть только `access_point` (`P/domain/Domain.proto:318-345`).
- NativeBL выбирает узел для `ListUnits` и `ChangeConfig` разбором uid: регулярное выражение `hosts/<x>/…` (`NBL/ConfiguratorUtils.cpp:450-462`; использование — `NBL/ConfigurationService.cpp:519-524`, `:190-195`).
- Поле `node_name` в proto есть у служебных запросов (`ListNodes`, `GetSelfInfo`, `ListSimilarUnits` и др., `P/domain/Domain.proto:866`, `:1146`; `P/config/ConfigurationService.proto:358`), но это параметр «где выполнить», а не свойство объекта.
- Дети узла в ответе `NodeConfigurator` получают uid с префиксом узла, у которого их спросили (`NBL/NodesConfigurator.cpp:162`). Поэтому обход дерева и разбор префикса дают один и тот же результат.

### Что значит для поддельного NGP

- Никакого отдельного поля не добавлять: адаптер должен работать с NGP, где его нет.

### Что значит для адаптера

- Источник истины — обход дерева: при построении индекса записывать узел, под которым объект пришёл. Разбор префикса uid допустим как быстрый путь, потому что NativeBL опирается на тот же формат.
- Перенос объекта между узлами (раздел 4) в индексе выглядит как удаление и появление нового объекта.

## 7. Строки, добавленные в «Проверки на стенде»

Внесены в `docs/dev-notes/проверки-на-стенде.md`, раздел 3:

| № | Что проверить | Вопрос |
|---|---|---|
| П0-4 | Ответ `ListUnits([])` на стенде: `root` → домен → узлы, `display_mode` не влияет | Н-1 |
| П0-5 | Коды `AuthenticateEx2`: неизвестный логин и неверный пароль — `2`, блокировка — `4` (на пороговой попытке тоже), порог блокировки по умолчанию | Н-2 |
| П0-6 | Обрыв списка детей узла при назначенных шаблонах (`NBL/NodesConfigurator.cpp:253-258`) | Н-1 |
| П0-7 | Совпадение строк `user_id` из `AuthenticateEx2` и `current_user.index` из `GetRestrictedConfig` | Н-3 |
| П0-8 | Нужны ли права на `GetRestrictedConfig` и `GetTimeZone` пользователю без ролей; формат `timezone_id` на стенде | Н-3 |
| П0-9 | Повторное использование номера камеры после удаления и перезапуска | Н-4 |
| П0-10 | `ListUnits` на `hosts/<несуществующий узел>/…` и на камеру без права на устройства: в какой список и за сколько секунд | Н-5 |

## 8. Самопроверка скриптом

Скрипт `docs/dev-notes/работа/ngp_answers_audit.py` (Python stdlib) считает перечисления и проверяет каждую ссылку `путь:строка` этой заметки: файл существует, строка в пределах файла. Вывод — `docs/dev-notes/работа/ngp_answers_audit.out.txt`.

```text
== Перечисления ==
UnitDescriptor: полей 20: uid, display_id, type, display_name, access_point, properties, property_category, traits, reset_operations, units, factory, destruction_args, discoverable, status, stripped, opaque_params, assigned_templates, has_unapplied_templates, config_name, config_etag
EAuthenticateCode: значений 16: AUTHENTICATE_CODE_OK=0, AUTHENTICATE_CODE_GENERAL_ERROR=1, AUTHENTICATE_CODE_WRONG_CREDENTIALS=2, AUTHENTICATE_CODE_USER_LOCKED=4, AUTHENTICATE_CODE_IP_BLOCKED=5, AUTHENTICATE_CODE_ALREADY_LOGGED=6, AUTHENTICATE_CODE_PASSWORD_INVALID=8, AUTHENTICATE_CODE_WRONG_SUPERVISOR_ROLE=10, AUTHENTICATE_CODE_TIMEZONE_DENIED=11, AUTHENTICATE_CODE_SECOND_FACTOR_AUTH_NEEDED=12, AUTHENTICATE_CODE_TFA_WRONG_CODE=20, AUTHENTICATE_CODE_TFA_NOT_ENABLED=21, AUTHENTICATE_CODE_TFA_TYPE_MISMATCH=22, AUTHENTICATE_CODE_TFA_TYPE_UNSUPPORTED=23, AUTHENTICATE_CODE_TFA_ATTEMPT_LIMIT_EXCEEDED=24, AUTHENTICATE_CODE_TFA_TIME_EXCEEDED=25
processAuthError: кодов 10: AUTHENTICATE_CODE_ALREADY_LOGGED, AUTHENTICATE_CODE_GENERAL_ERROR, AUTHENTICATE_CODE_IP_BLOCKED, AUTHENTICATE_CODE_OK, AUTHENTICATE_CODE_PASSWORD_INVALID, AUTHENTICATE_CODE_SECOND_FACTOR_AUTH_NEEDED, AUTHENTICATE_CODE_TIMEZONE_DENIED, AUTHENTICATE_CODE_USER_LOCKED, AUTHENTICATE_CODE_WRONG_CREDENTIALS, AUTHENTICATE_CODE_WRONG_SUPERVISOR_ROLE
tryAuthenticateCommonPart: исключений 6: AuthFailed->WrongCredentials, UserLocked->UserLocked, IPBlocked->IPBlocked, AlreadyLogged->AlreadyLogged, ConnectionsCountLimit->ConnectionsCountLimit, TimezoneDenied->TimezoneDenied
NodeConfigurator::ListUnit: сравнений типа 19, вызовов AddStripped* 18, разных AddStripped* 17
NodeConfigurator::ListUnit: вызовов Add*Factory 14
Конфигураторы с add_not_found_objects: 15: AcfaConfigurator.cpp, ArchiveConfigurator.cpp, AudioMonitorConfigurator.cpp, DetectorConfigurator.cpp, DomainConfigurator.cpp, GlobalTrackerConfigurator.cpp, HeatMapConfigurator.cpp, HttpServerConfigurator.cpp, IpintConfigurator.cpp, OfflineAnalyticsConfig.cpp, PluginConfigurator.cpp, RealtimeRecognizerExternalConfigurator.cpp, ScriptConfigurator.cpp, VMDA2Configurator.cpp, VMDAConfigurator.cpp

== Ссылки заметки == (построчный список — в .out.txt)
Всего ссылок-диапазонов: 122, ошибок: 0
```

## 9. Источники и ревизии

| Репозиторий | Ветка | Коммит | Рабочее дерево |
|---|---|---|---|
| ngp.axxon | `task/ai-bootstrap` | `13eb1a57fb` | чистое (0 изменений) |

Ревизия совпадает с заданием и с документом 14.
