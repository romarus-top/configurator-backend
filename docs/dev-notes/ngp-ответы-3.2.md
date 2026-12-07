# Ответы исследователя NGP к прототипу 3.2: права и пользователи (Н-135…Н-152)

Вопросы поставлены brief `ngp-p32` для решения владельца по пункту 14 (`notes/14-работа/архитектура-и-решения.md:115`), планировщика 3.2 и ADR об `applyAccess`, а также разработчика адаптера и поддельного NGP. Главный вопрос — какие свойства `POST /access/apply` можно получить без правки NGP. Норма — `C/api/BACKEND.md:287`, проверки пакета — `C/api/BACKEND.md:342-353`, сценарий T-12 — `notes/13-проверка-документа-11-и-сравнение-с-10.md:569`.

Сокращения: `P` = `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`, `NBL` = `../ngp.axxon/BL/NativeBL`, `SM` = `../ngp.axxon/CIS/SecurityManager`, `SMC` = `../ngp.axxon/CIS/SecurityManagerCommon`, `IS` = `../ngp.axxon/CIS/InfraServer`, `IDL` = `../ngp.axxon/CIS/InfraServer_IDL`, `V` = `../ngp.axxon/CIS/Vault`, `RC` = `../ngp.axxon/Vendor/RuntimeConfig`, `CU` = `../ngp.axxon/Primitives/ConsulUtils`, `CH` = `../ngp.axxon/Primitives/CorbaHelpers/include/CorbaHelpers`, `BC` = `../ngp.axxon/BL/NativeBL.common/include/common`, `C` = `../consolem`. Самопроверка — `docs/dev-notes/работа/ngp_answers_p32_audit.py`.

Термины. Фиксация — один вызов `ConfigRepo.Commit` с набором пакетов. CAS (compare-and-swap) — запись только при совпадении ревизии пакета с прочитанной. Общий репозиторий хранит доменные пакеты, локальный репозиторий узла — пакеты устройств этого узла. ACL (access control list) — набор разрешений ролей. Роль и группа пользователей здесь различаются: роль получает права, группа пользователей объединяет людей; папка объектов — отдельная сущность для наследования прав на устройства.

## 0. Краткий вывод

- **Н-135: частично.** Семь непосредственных путей записи используют пять разных наборов пакетов. `ChangeConfig` с паролем делает две последовательные фиксации, `SetObjectPermissions` — по одной на узел. Полной карты одной доменной транзакции нет.
- **Н-136: частично.** Пользователи, роли, назначения, LDAP и политики входят в один пакет `security/SecurityManager.0`; глобальные, групповые, объектные и макросные права в `ChangeConfig` не входят. Пароли пишутся после основного пакета без общего отката. Проверки собственных действий есть, проверки «остаётся бессрочный администратор» нет.
- **Н-137: частично.** `SetGlobalPermissions` правит `meta.AccessControlList` роли, остальные `Set*Permissions` правит точки ACL. Групповые права всех папок фиксируются одним вызовом общего репозитория, объектные — отдельно на каждом узле без повторов CAS; недоступный узел оставляет частичный результат.
- **Н-138: частично.** Репозиторий выполняет CAS по ревизии каждого пакета, но `SecurityService` не отдаёт её и запросы не принимают ожидаемую ревизию вызывающего. `Unit.config_etag` раскрывает ревизию объектного пакета, но не даёт precondition. `main` и `meta` одного пакета делят ревизию, поэтому `SetGlobalPermissions` и `ChangeConfig` конфликтуют. Единой `version` для `412` нет.
- **Н-139: частично.** Права существующей роли действуют после обновления ACL-кэшей, новые назначения ролей попадают в токен при продлении. Снятая роль, отключённый или удалённый пользователь сохраняют прежний JWT до продления или истечения — по умолчанию до 300 секунд. События не дают верхней границы распространения, а первая фиксация открывает окно частичного пакета.
- **Н-140: частично.** Узкая правка помогает только ограниченному пакету: общие пакеты можно собрать в один `ConfigRepo.Commit` и добавить внешний CAS. `PutSecrets` лишь готовит шифртекст в памяти до CAS и не создаёт отдельную запись vault. Полный `applyAccess` требует транзакции между репозиториями либо другой границы хранения.
- **Н-141: частично.** Роли, пользователи, назначения и эффективные права читаются существующими RPC. Модели локальных групп пользователей нет ни публично, ни внутри: `SGroup` — ресурс RBAC, LDAP-группы — настройки каталога. Для сроков назначений, `passwordByAdmin` и `lastLoginDate` прямых полей нет.
- **Н-142: частично.** NGP пишет аудит многих правок, включая пароли в читаемом значении параметра, но не модель `history`/`cellHistory` контракта. Синхронизация идёт сразу по всем каталогам и по одной фиксации на каталог, без итога по конкретному каталогу или группе. Отдельного unlock RPC нет.
- **Н-143: частично.** Администратор меняет чужой пароль через `ChangeConfig`, пользователь свой — через `ChangePassword`. При длине и сложности по умолчанию `encoded_password` не проходит предварительную проверку: она получает пустой открытый пароль и отклоняет весь вызов `INVALID_ARGUMENT`. Возврат возможен только без этих требований и при успешной проверке истории, поэтому безопасного отката пакета нет.
- **Н-144…Н-148: частично.** Модель роли в основном отображается на существующие RPC, но четыре класса наследуют камеру, а часть политики отличается по смыслу. Заданные UUID сохраняются, повтор даёт ошибку, удалённый пользователь держит старый JWT. Надёжной проверки записи пароля нет; порядок «снять, затем дать» требует контрольного чтения на узлах для строгого результата.
- **Н-149: частично.** Код подтверждает гонку локального эха и watch, а также ленивое перечитывание SecurityManager. Точный порядок событий ПС-1 по одной выдержке не доказан.
- **Н-150: да.** `SetConfig` берёт полную ревизию из ленивого снимка SecurityManager, а `BuildCommitRequest` сравнивает её с ревизией из `ConfigSnapshot`. Повтора у `SecurityService.ChangeConfig` нет; в отличие от него `SetGlobalPermissions` повторяет запись до десяти раз.
- **Н-151: частично.** Чтение и no-op `SetGroupsPermissions` могут загрузить сброшенный кэш, но не заставляют репозиторий перечитать Consul. No-op `SetGlobalPermissions` не читает SecurityManager и не коммитит. Надёжного безопасного «толчка» по коду не найдено.
- **Н-152: частично.** Следующее событие пакета или переподключение канала сбрасывает кэш, но таймера самовосстановления нет. Срок и гарантия такого события отсутствуют.

Главная развилка для владельца: NGP уже даёт атомарность отдельной фиксации и внутренний CAS, но не атомарность всего пакета `applyAccess`. Бакенд может валидировать черновик, вести историю и собственную версию, но не может исключить временное повышение прав, гонку прямого клиента и частичную запись между узлами.

## 1. Н-135. Карта записи

> Какие RPC `SecurityService` меняют пользователей, роли, назначения ролей, LDAP-каталоги, политики, пароли, глобальные права, права групп объектов, объектов и макросов (`P/security/SecurityService.proto:34-257`, реализация `NBL/SecurityService.cpp`)? Для каждого: какую запись хранилища он пишет (`SecurityManager.0`, `ShadowPasswdBackend.0`, `meta.AccessControlList` пакета `DeviceIpint`, другое), на каком узле, одной фиксацией или несколькими. Таблица: RPC → запись → узел → фиксаций.

**Короткий ответ: частично.** Найдено семь непосредственных путей записи. Их атомарные границы различаются, поэтому нельзя считать вызовы `SecurityService` единым механизмом записи прав. Google Auth не рассматривается по ограничению brief.

### Таблица записи

| RPC | Что меняет и какую запись пишет | Узел записи | Фиксаций на вызов |
|---|---|---|---|
| `ChangeConfig` | `security/SecurityManager.0`, части `main` и `secrets`: пользователи, роли, назначения, LDAP, настройка синхронизации, политики и фильтры. Поля запроса — `P/security/SecurityService.proto:395-420`. Конвертер создаёт один пакет с текущей ревизией — `SM/ChangeSetConverter.h:1275-1285`. | Принявший RPC, через его общий репозиторий — `SM/SecurityManagerImpl.cpp:1270-1277`. | Одна без паролей; с `modified_user_passwords` — вторая в `security/ShadowPasswdBackend.0` после первой — `NBL/SecurityService.cpp:3949-3961`, `SM/PersistenceBackendDecorator.cpp:267-277`. |
| `ChangeLogin` | `security/SecurityManager.0`, `main` и `secrets`, через `modified_users`. | Принявший RPC. | Одна — `NBL/SecurityService.cpp:3354-3371`. |
| `ChangePassword` | `security/ShadowPasswdBackend.0`, `main` и `secrets`, только владелец сессии. | Принявший RPC. | Одна — `NBL/SecurityService.cpp:3300-3312`, `SM/PersistenceBackendDecorator.cpp:98-105`. |
| `SetGlobalPermissions` | `meta.AccessControlList` пакета `security/SecurityManager.0`. | Принявший RPC, общий репозиторий. | Одна с изменённым пакетом; до десяти попыток CAS, no-op без фиксации — `NBL/SecurityService.cpp:2392-2449`. |
| `SetGroupsPermissions` | `meta.AccessControlList` пакетов `groups/Group.*`, по одному на изменённую папку. Имя формируется как `NT_GROUP` с числовым хэшем UUID папки — `NBL/PermissionsIO.cpp:947-964`. | Принявший RPC, общий репозиторий. | Одна общая фиксация всех изменённых пакетов; до десяти попыток — `NBL/SecurityService.cpp:2576-2605`. |
| `SetObjectPermissions` | `meta.AccessControlList` корневых локальных пакетов объектов, включая `DeviceIpint.N`. Несколько пакетов одного узла идут в одном наборе. | Каждый узел владельца объектов после разбиения fanout — `NBL/SecurityService.cpp:4399-4436`. | Одна на доступный узел — `NBL/SecurityService.cpp:4448-4487`; между узлами общей фиксации нет. |
| `SetMacrosPermissions` | `meta.AccessControlList` общего пакета `AXXONSMARTIP/NvrLogic.0`. | Принявший RPC, общий репозиторий. | Одна; до десяти попыток CAS, no-op без фиксации — `NBL/SecurityService.cpp:2456-2517`, `NBL/SecurityService.cpp:2532-2545`. |

`StartLDAPSynchronization` сам не пишет пакет при вызове. Он запускает фоновую работу на узле из `LDAPSynchronization.server_name`; обработчик пересылает RPC этому узлу — `NBL/SecurityService.cpp:3690-3716`. Фон последовательно вызывает `SetConfiguration` для каждого каталога с разницей — `SM/LDAPSynchronizationManager.cpp:437-475`. Поэтому один запуск может дать несколько независимых фиксаций `SecurityManager.0`. `StopLDAPSynchronization` только устанавливает флаг остановки — `SM/LDAPSynchronizationManager.cpp:561-568`.

### Доказательства границ хранилищ

- `SecurityServiceImpl` отдельно создаёт `m_sharedDb` и `m_configRepo` — `NBL/SecurityService.cpp:3059-3068`. Первый адресует общий репозиторий, второй — локальный репозиторий принявшего узла (`SM/ObjrefGetters.h:16-77`).
- Глобальные права и права макросов идут через `m_sharedDb`, объектные — через `m_configRepo` (`NBL/SecurityService.cpp:2433-2439`, `NBL/SecurityService.cpp:4474-4480`).
- Конвертер `ChangeConfig` применяет удаления, добавления и изменения к копии всей конфигурации, затем формирует один пакет (`SM/ChangeSetConverter.h:1139-1153`, `SM/ChangeSetConverter.h:1275-1285`). Права из `meta` этот пакет не включает: маска содержит только `CONF_MAIN | CONF_SECRETS`.

### Что значит для адаптера и поддельного NGP

- Адаптеру нужны отдельные обёртки всех семи RPC; нельзя заменить `Set*Permissions` вызовом `ChangeConfig`. Подделке нужны общие записи `security/SecurityManager.0`, `security/ShadowPasswdBackend.0`, `groups/Group.*`, `AXXONSMARTIP/NvrLogic.0` и локальные `meta` пакетов устройств.
- Подделка должна различать фиксацию общего репозитория и фиксацию на узле. Для `SetObjectPermissions` она должна собирать `failed` по объектам недоступного узла, для `SetGroupsPermissions` — `not_found_groups` (`NBL/SecurityService.cpp:2557-2574`, `NBL/SecurityService.cpp:4421-4442`).
- Отказ прав — `PERMISSION_DENIED` (`NBL/SecurityService.cpp:3142-3152`). Ошибки валидации запроса — `INVALID_ARGUMENT` или `PERMISSION_DENIED`; `SetConfigFailed` и прочие CORBA-ошибки превращаются в `INTERNAL Operation failed` (`BC/SafeWaitAsyncExec.h:29-38`). Эти отказы не равны контрактным `NAME_TAKEN`, `SELF_LOCKOUT` и `VERSION_MISMATCH`.

## 2. Н-136. `ChangeConfig` безопасности

> Что именно принимает `SecurityService.ChangeConfig` (`P/security/SecurityService.proto:234`, поля `ChangeConfigRequest`): пользователей, роли, назначения, пароли, политики, права? Применяет ли он всё одной фиксацией `ConfigRepo.Commit` — да или нет, с кодом. Что видит другой клиент, если запрос упал на середине: проверка до записи, частичная запись, откат? Есть ли проверка «нельзя лишить себя администрирования» (самоблокировка) или иная проверка целостности?

**Короткий ответ: частично.** Основная конфигурация фиксируется один раз, пароли — отдельно. Полный пакет прав этот RPC не принимает.

### Поля и одна фиксация

`ChangeConfigRequest` принимает удаления, изменения и добавления пользователей, ролей, назначений и LDAP-серверов; настройку LDAP-синхронизации; новые пароли; политику паролей; IP-фильтры; режим целостности и cloud-ключ (`P/security/SecurityService.proto:395-420`). В нём нет `GlobalPermissions`, `GroupPermissions`, `ObjectsPermissions` и прав макросов. Эти типы имеют отдельные запросы (`P/security/SecurityService.proto:437-447`, `P/security/SecurityService.proto:501-517`; `P/security/GroupsPermissions.proto:34-41`).

`modified_roles` меняет не только имя и комментарий: `supervisor`, `export_supervisor`, `restrictions` и `timezone_id` тоже входят в запись и влияют на доступ (`P/security/Role.proto:15-26`). Конвертер копирует эти поля в `SRole` (`NBL/SecurityService.cpp:1172-1193`). Поэтому пакет атомарности должен учитывать и изменение роли, а не только назначения прав.

Обработчик читает старую конфигурацию, выполняет проверки, конвертирует запрос и вызывает `sm->SetConfig` (`NBL/SecurityService.cpp:3893-3956`). `SaveConfiguration` применяет разницу к копии и вызывает один `m_sharedRepo->Commit` (`SM/SecurityManagerImpl.cpp:1270-1277`). До записи конвертер проверяет существование и уникальность сущностей; например, добавление назначения с несуществующим пользователем или ролью отклоняется до `Commit` (`SM/ChangeSetConverter.h:450-491`).

С паролями порядок другой: `SetConfig` успевает завершиться, затем вызывается `updatePasswords` (`NBL/SecurityService.cpp:3956-3961`). Отказ второй записи не откатывает первую. Более того, `updatePasswords` не проверяет поэлементные статусы `SetPasswordsEx`: результат записывается в `res`, но не читается (`NBL/SecurityService.cpp:2371-2382`). Поэтому отказ повторного пароля может остаться незамеченным вызывающим.

`PersistenceDecorator::SetPasswords` сначала меняет разделяемый кэш auth backend и только потом вызывает `WriteConfig` (`SM/PersistenceBackendDecorator.cpp:98-105`, `SM/PersistenceBackendDecorator.cpp:267-277`). `CLazyPtr::Get` возвращает тот же shared pointer (`CH/LazyObjref.h:88-93`, `CH/LazyObjref.h:143-158`), поэтому отказ фиксации сам по себе память не откатывает. Сброс происходит при событии изменения пакета или переподключении (`SM/PersistenceBackendDecorator.cpp:327-348`); до него память и репозиторий могут разойтись.

### Ошибка на середине и откат

- До `SetConfig` проверки прав, собственных действий, сложности пароля и логина уже выполнены (`NBL/SecurityService.cpp:3882-3947`). Ошибка конвертации тоже происходит до фиксации.
- В Hg исключение во время файловой записи вызывает `RevertAll` и `Clean` (`IS/ConfigBackendHg.cpp:169-184`). Но после успешного `hg->Commit` ошибка публикации реплики выбрасывается как retry и не откатывает уже сделанную фиксацию (`IS/ConfigBackendHg.cpp:175-190`). Потерянный ответ поэтому означает неизвестный исход, а не гарантированное отсутствие записи.
- В Consul все части одного `SChangeSet` отправляются одной транзакцией с CAS-операциями (`IS/ConfigBackendConsul.cpp:130-145`, `CU/src/KVStore.cpp:435-477`). Между двумя разными `Commit` такой атомарности нет.
- Аудит основной конфигурации отправляется после `SetConfig`, но до паролей (`NBL/SecurityService.cpp:3956-3960`). Сам аудит не доказывает успешность всего RPC.

### Проверки самоблокировки и целостности

Есть запреты отключить или удалить собственную учётку, удалить активную роль, удалить или добавить собственное назначение (`NBL/SecurityService.cpp:2688-2709`, `NBL/SecurityService.cpp:2722-2758`). Отдельно запрещено менять глобальные, групповые и объектные права своих активных ролей (`NBL/SecurityService.cpp:2765-2779`, `NBL/SecurityService.cpp:2829-2848`, `NBL/SecurityService.cpp:2851-2876`). Не администратор не может выдать или снять `unrestricted_access` (`NBL/SecurityService.cpp:2781-2826`).

Это не норма `SELF_LOCKOUT`: кода, который после всего пакета проверяет наличие хотя бы одного включённого бессрочного администратора, не найдено. Нет и проверки контрактного `PASSWORD_NOT_ADMIN`. Встроенная роль получает неограниченные права при разборе ACL (`NBL/PermissionsIO.cpp:698-699`), но это не проверка числа оставшихся администраторов.

### Что значит для адаптера и поддельного NGP

- Подделка должна выполнять `SecurityManager.0` и `ShadowPasswdBackend.0` раздельно и уметь остановиться между ними. Для T-12 нужен управляемый сбой именно на этой границе и на fanout объектных прав.
- Нельзя моделировать `ChangeConfig` как проверку всего контрактного пакета. Подделке нужны фактические отказы собственных действий, но контрактные `SELF_LOCKOUT`, `PASSWORD_NOT_ADMIN` и `BUILTIN` должен проверять бакенд.
- Для неизвестного исхода адаптер обязан перечитывать пользователя, роли и парольную запись через доступные модели; успешный HTTP-ответ после первой фиксации не доказывает смену пароля.

## 3. Н-137. Права `Set*Permissions`

> `SetGlobalPermissions`, `SetGroupsPermissions`, `SetObjectPermissions`, `SetMacrosPermissions`: заменяют весь набор роли или правят точки? Одна фиксация на вызов? Объектные права разбираются по узлам (`docs/dev-notes/ngp-ответы-стенд-права-удаление.md:130-150`): что при недоступном узле — отказ целиком или частичная запись? Можно ли передать права в `ChangeConfig` безопасности вместо отдельных RPC?

**Короткий ответ: частично.** Это точечные обновления ACL, а не полная замена модели прав. Одна фиксация возможна только внутри одного репозитория.

### Семантика обновления

| RPC | Семантика |
|---|---|
| `SetGlobalPermissions` | `MergeUpdate` сохраняет поля со значением `UNSPECIFIED`; непустой `feature_access` заменяет массив целиком. Для сброса функций нужен явный `FEATURE_ACCESS_FORBID_ALL` (`P/security/SecurityService.proto:437-447`, `NBL/PermissionsIO.cpp:819-850`). |
| `SetGroupsPermissions` | Для пары роль–папка присваивает `GroupPermissions`, затем сериализует весь ACL затронутых папок. Остальные роли и папки сохраняются (`NBL/SecurityService.cpp:2576-2603`, `NBL/PermissionsIO.cpp:1085-1103`). |
| `SetObjectPermissions` | `mergeObjectPermissions` вставляет значения по роли и точке доступа; `UNSPECIFIED` удаляет конкретное разрешение из сериализованного ACL. Права остальных объектов пакета сохраняются (`NBL/SecurityService.cpp:1592-1629`, `NBL/PermissionsIO.cpp:1064-1082`). |
| `SetMacrosPermissions` | Для одной роли меняет права по UUID макросов; `MACROS_ACCESS_UNSPECIFIED` удаляет точку, остальные макросы и роли сохраняются (`NBL/SecurityService.cpp:2488-2498`). |

### Недоступный узел и `ChangeConfig`

Входной узел разбивает объектный запрос по узлу из точки доступа (`NBL/SecurityService.cpp:1632-1652`). Доступные узлы выполняют собственные фиксации, недоступный возвращает все свои объекты в `failed`; входной узел объединяет ответы и завершает RPC без общего отката (`NBL/SecurityService.cpp:4416-4444`). Ошибка локальной фиксации также помечает объекты этого узла как `failed` (`NBL/SecurityService.cpp:4474-4487`). В отличие от глобальных, групповых и макросных прав, цикла повторов CAS здесь нет: после слияния ACL вызывается один `Commit` (`NBL/SecurityService.cpp:4450-4487`).

Поля `ChangeConfigRequest` не содержат эти четыре вида прав (`P/security/SecurityService.proto:395-420`). Внутренний `SConfigPacket` SecurityManager имеет другие `addedPermissions`/`removedPermissions` для внутренних RBAC-групп (`IDL/SecurityManager.idl:286-308`), но публичный `ChangeConfig` их не заполняет: конвертер перечисляет только пользователей, роли, назначения, LDAP и политики (`NBL/SecurityService.cpp:1382-1415`). Это не путь для `Set*Permissions`.

### Что значит для адаптера и поддельного NGP

- Для пакета прав адаптеру нужно сохранять частичные ответы, а не сводить любой `failed` к общему отказу без чтения. Подделка должна уметь применить один узел и отказать другому.
- Нужно воспроизвести merge-семантику: пустой массив функций сохраняет прежний набор, `UNSPECIFIED` сохраняет поле глобального права и удаляет объектную или макросную точку.
- Контрактное «ничего не записано» при отказе пакета нельзя выводить из `failed`: это перечень фактически незаписанных объектов, а не откат успешных узлов.

## 4. Н-138. Ревизия

> Есть ли у конфигурации безопасности номер версии или ревизии, по которому бакенд построит `version` для `412` (ревизия записи `SecurityManager.0` в SharedKV или `ConfigRepo`, поле ответа `ListConfig`)? Меняется ли она от `Set*Permissions`, от паролей, от входа пользователя (счётчики неудачных входов)? Есть ли сравнение с ожидаемой ревизией при записи (CAS)?

**Короткий ответ: частично.** Ревизии и CAS есть внутри репозитория, но нет публичной ревизии всего снимка и нет внешнего precondition.

### Что доступно наружу

`ListConfigResponse` содержит роли, пользователей, назначения, LDAP и политики, но не ревизию (`P/security/SecurityService.proto:311-325`). `ListRolesResponse`, `ListUsersResponse` и `GetPoliciesResponse` тоже имеют данные и страницы без ревизии (`P/security/SecurityService.proto:327-384`). `ListConfig` помечен deprecated (`P/security/SecurityService.proto:227-233`).

Ревизию отдельного объектного пакета всё же можно прочитать: `UnitDescriptor.config_etag` объявлен в `P/config/ConfigurationService.proto:94-99` и заполняется из версии конфигурации в `NBL/ConfiguratorUtils.cpp:272-289`. Это не ревизия снимка `SecurityService` и не precondition `SetObjectPermissions`: запрос такого поля не имеет (`P/security/SecurityService.proto:501-506`).

Внутри `SecurityManager.0` ревизия сохраняется в `packet.Version.Id` и переносится в `IConfiguration` (`SM/SecurityManagerImpl.cpp:1226-1267`, `SM/ConfigurationImpl.cpp:815-818`). Наружу её могут показать события `SharedConfigChangedEvent.etag` и `ConfigChangedEvent.etag` (`P/events/Events.proto:2080-2140`). Но событие не даёт начального чтения текущей ревизии и не заменяет согласованный снимок всех пакетов.

### CAS и изменения ревизий

Перед записью `BuildCommitRequest` сравнивает `incomingVersion` каждого пакета с ревизией в снимке; несовпадение даёт `XCurrentStateChanged` (`IS/ConfigSnapshot.cpp:377-399`). Это внутренний CAS по каждому пакету. Публичный `ChangeConfigRequest` не имеет `expected_version` (`P/security/SecurityService.proto:395-420`), а `Set*PermissionsRequest` — тоже (`P/security/SecurityService.proto:437-447`, `P/security/SecurityService.proto:501-517`). Сервис сам читает текущую ревизию; клиент не может потребовать «применить только поверх версии, которую я видел».

`main` и `meta.AccessControlList` пакета `SecurityManager.0` делят одну ревизию: кэш глобальных прав сохраняет `packet.Version` (`NBL/SecurityService.cpp:1489-1515`), а `ChangeConfig` пишет пакет с ревизией текущей конфигурации (`SM/ChangeSetConverter.h:1275-1285`). Поэтому параллельные `SetGlobalPermissions` и `ChangeConfig` конфликтуют по CAS. Первый RPC повторяет попытки (`NBL/SecurityService.cpp:2392-2453`), второй после одного `Commit` не повторяет (`SM/SecurityManagerImpl.cpp:1270-1277`) и получает общий `INTERNAL Operation failed` (`BC/SafeWaitAsyncExec.h:29-38`).

| Действие | Какая ревизия меняется |
|---|---|
| `ChangeConfig` без пароля | `security/SecurityManager.0`, если содержимое изменилось. |
| `SetGlobalPermissions` | Тот же пакет `security/SecurityManager.0`, но только `meta`. |
| `SetGroupsPermissions` | Ревизии пакетов `groups/Group.*`, не общая версия всех прав. |
| `SetObjectPermissions` | Ревизии локальных пакетов объектов на каждом узле. |
| `SetMacrosPermissions` | Ревизия `AXXONSMARTIP/NvrLogic.0`. |
| `ChangePassword` или `modified_user_passwords` | `security/ShadowPasswdBackend.0`; `SecurityManager.0` отдельно меняется только если в том же `ChangeConfig` была основная правка. |
| Неудачный вход до порога | Счётчик только в памяти узла, ревизия не меняется (`SM/SecurityManagerImpl.cpp:1630-1645`). |
| Достижение порога | `lockedTill` или `enabled=false` записывается в `SecurityManager.0` отдельной фиксацией (`SM/SecurityManagerImpl.cpp:1645-1674`). |
| Первый вход на новой версии NGP | Дополнительное поле пользователя может записать новую ревизию `SecurityManager.0` (`SM/SecurityManagerImpl.cpp:1680-1711`). |

### Что значит для адаптера и поддельного NGP

- Подделка должна хранить ревизию на пакет и проверять её при записи. Она не должна возвращать вымышленную ревизию в `ListConfig`, потому что публичный NGP её там не имеет.
- Собственная версия бакенда в SharedKV защитит только писателей этого бакенда. Для прямых NGP-клиентов нужны события и полная сверка, но окно между чтением и записью всё равно останется.
- Подделке нужны изменения версии от блокировки и первого входа, иначе тест версии будет пропускать побочные записи, которых нет в упрощённой модели «только администратор меняет права».

## 5. Н-139. Видимость промежуточного состояния

> Когда новые права начинают действовать для уже вошедших пользователей и других узлов: сразу после фиксации, по событию, по таймеру? Какие события получает `PullEvents` или другие подписки при правке прав и пользователей? Сколько длится окно, в котором другой клиент видит частично применённый пакет?

**Короткий ответ: частично.** После каждой фиксации изменения распространяются независимо от остальных RPC пакета. Код не даёт общей верхней границы окна.

### Когда меняется фактический доступ

- Записывающий NativeBL после вызова ждёт `ForceSyncConfigSnapshot` (`NBL/SecurityService.cpp:3962-3964`; `NBL/ConfigSnapshot.cpp:380-388`). Это синхронизирует его локальные подписчики после записи, но не ждёт другие узлы.
- `PermissionChecker` подписан на локальные и общие пакеты и обновляет объектные, групповые, глобальные и макросные ACL при получении изменений (`NBL/PermissionsChecker.cpp:554-573`). Импортированные объектные права других узлов обновляются по общим пакетам (`NBL/PermissionsChecker.cpp:1224-1242`).
- SecurityManager сбрасывает конфигурацию при изменении `SecurityManager.0`; следующая ленивая загрузка читает новую ревизию (`SM/SecurityManagerImpl.cpp:1196-1203`, `SM/SecurityManagerImpl.cpp:2312-2336`). Асинхронная перезагрузка ACL ставит отдельный таймер уведомления на 500 мс (`SM/SecurityManagerImpl.cpp:2164-2181`, `SM/SecurityManagerImpl.cpp:2485-2516`). Это не верхняя граница доставки пакета между узлами.
- Токен при входе содержит назначенные роли (`SM/SecurityManagerImpl.cpp:801-812`). При `RenewSession2` SecurityManager заново читает назначения и выпускает новый токен (`SM/SecurityManagerImpl.cpp:831-864`). Поэтому новая роль появляется у уже вошедшего пользователя при продлении; изменение разрешений существующей роли не требует нового набора ролей в токене, но ждёт обновления ACL-кэша.
- Обратное окно есть и при понижении. `SessionImpl.GetActiveRoles` читает роли из claims JWT (`SM/SessionImpl.cpp:132-136`), а проверка доступа использует именно их (`SM/SecurityManagerImpl.cpp:1300-1318`). Проверка токена смотрит подпись, срок, audience и непустой набор ролей, но не существование и `enabled` пользователя (`NBL/AuthMetadataProcessor.cpp:131-200`). Поэтому снятое назначение, отключённый или удалённый пользователь сохраняет прежние права до `RenewSession2` или истечения токена.
- `TokenManager` задаёт срок из `m_defaultAuthTokenTtl` (`SM/TokenManager.cpp:24-53`), который поступает из `NRuntimeConfig::CEnvar::AuthTokenTTL()` (`SM/SecurityManagerImpl.cpp:695-700`). По умолчанию `NGP_AUTH_TOKEN_TTL_SECONDS=300`, ноль тоже заменяется на 300 (`RC/src/Envar.cpp:1436-1451`). Таким образом, окно пониженных назначений по умолчанию длится до 300 секунд, а не только до доставки события конфигурации.

### События

| Событие | Когда возникает |
|---|---|
| `SharedConfigChangedEvent` (80) | Изменение `SecurityManager.0`, `ShadowPasswdBackend.0`, `groups/Group.*`, `AXXONSMARTIP/NvrLogic.0`; несёт имя, действие и `etag` (`P/events/Events.proto:2114-2140`). Для `DomainNotifier` тип строго локален (`NBL/DomainNotificationService.cpp:44-66`). |
| `ConfigChangedEvent` (44) | Изменение локального пакета с объектной ACL; несёт имя, тип, узел, действие и `etag` (`P/events/Events.proto:2080-2111`). |
| `AuditEvent` (33) | Правки пользователей, ролей, назначений, LDAP и `Set*Permissions`; вызовы формируются в `NBL/SecurityService.cpp:1738-1801` и `NBL/SecurityService.cpp:2037-2074`. Отправка накопленных событий идёт таймером 2 с (`NBL/audit/src/AuditController.cpp:16-18`, `NBL/audit/src/AuditController.cpp:426-444`). |
| `UserLockedEvent` (54) | Блокировка после порога неверных входов (`SM/SecurityManagerImpl.cpp:1663-1673`; `P/events/Events.proto:372-379`). |
| `LDAPSynchronizationStateChangedEvent` (75) | Переход `IN_PROGRESS`/`STOPPED` и время последней успешной синхронизации (`SM/LDAPSynchronizationManager.cpp:636-648`; `P/events/Events.proto:1156-1175`). Отдельного `RoleChanged` или `UserChanged` в `EEventType` нет (`P/events/Events.proto:65-143`). |

Окно начинается сразу после первой успешной фиксации: другой клиент может прочитать её до паролей, других видов прав или других узлов. Верхняя граница зависит от доставки событий, повторных попыток CAS и доступности узлов и в коде не ограничена. Поэтому «пакет виден целиком или ничего» компенсацией не достигается.

### Что значит для адаптера и поддельного NGP

- Подделка должна публиковать типы 44, 80, 33, 54 и 75 с их полями и subjects: тип 80 — имя пакета, тип 44 — имя/тип/узел, тип 75 — короткое имя узла (`NBL/EventTypeTraits.h:787-815`, `NBL/EventTypeTraits.h:368-381`).
- Нельзя делать права видимыми атомарно после всего HTTP-пакета, если тест проверяет промежуточное состояние. Нужна ручка, которая применяет первую запись и удерживает следующую.
- Адаптер должен перечитывать модель после записи и после событий; событие аудита не является подтверждением всего пакета.

## 6. Н-140. Что нужно от NGP для атомарности

> По итогам Н-135…Н-139 — какой самой узкой правкой NGP можно получить «пакет целиком или ничего» (один RPC поверх одной фиксации, расширение `ChangeConfig`, CAS по ревизии)? Где в коде она легла бы. Только описание с опорой на код; не проектировать сверх этого.

**Короткий ответ: частично.** Одной узкой правкой можно объединить только общие пакеты. Полный пакет с объектными правами и паролями требует более широкой транзакционной границы.

### Что можно объединить одной правкой

- Для пользователей, ролей, назначений, LDAP, политик и глобальных прав уже есть один пакет `SecurityManager.0`: конвертер работает с полной копией конфигурации (`SM/ChangeSetConverter.h:1139-1153`), а ACL того же пакета меняет `SetGlobalPermissions` (`NBL/SecurityService.cpp:2396-2438`). Их можно записать одним набором вместо двух RPC.
- Общие пакеты папок и макросов используют тот же `m_sharedDb` (`NBL/SecurityService.cpp:2594-2603`, `NBL/SecurityService.cpp:2512-2517`). Их можно добавить в тот же `SChangeSet`; `BuildCommitRequest` уже проверяет ревизии всех элементов набора до записи (`IS/ConfigSnapshot.cpp:377-419`).
- Пароли сейчас отделены только порядком обработчика: `SetConfig` идёт до `updatePasswords` (`NBL/SecurityService.cpp:3956-3960`), а `WriteConfig` формирует второй набор (`SM/PersistenceBackendDecorator.cpp:267-277`). Общая фиксация должна заранее проверить политику и историю паролей, сформировать пакет `ShadowPasswdBackend.0` до одного общего `Commit`, а не вызывать второй после успеха первого.
- `PrepareSecretsBlobs` действительно вызывает `m_vault->PutSecrets` до CAS (`IS/ConfigSnapshot.cpp:302-307`, `IS/ConfigSnapshot.cpp:344-365`). Но это не отдельная запись секретов: `PutSecrets` только преобразует значения и возвращает `SecretsConfig` (`IS/VaultManager.cpp:200-233`). AES создаёт шифртекст в памяти (`V/src/AESVault.cpp:83-110`), Base64-комментарий прямо называет реализацию «without storage» (`V/src/B64Vault.cpp:12-13`, `V/src/B64Vault.cpp:36-54`). Персистентной записи vault и её версии на этом пути нет; при отказе CAS `m_backend->Commit` не вызывается, поэтому подготовленный шифртекст остаётся только в памяти (`IS/ConfigSnapshot.cpp:302-318`). Отдельная версия есть у конфигурации ключевого кольца, а не у значений секретов (`IS/VaultManager.cpp:487-496`).
- Место расширения — `SecurityServiceImpl::ChangeConfigHandler` и конвертер `SM/ChangeSetConverter.h`; для CAS — поля ожидаемых ревизий в публичном запросе и ответ чтения с фактическими ревизиями. Внутреннюю проверку уже выполняет `IS/ConfigSnapshot.cpp:383-399`.

### Почему этого мало для полного `applyAccess`

Объектные ACL лежат не в общем репозитории, а в локальных пакетах узлов (`NBL/SecurityService.cpp:4146-4158`). Один общий `SChangeSet` не охватывает их. Fanout выполняет независимые `m_configRepo->Commit` (`NBL/SecurityService.cpp:4431-4479`), поэтому даже один новый RPC сохранит окно между узлами без координированной транзакции.

Следовательно, для полного пакета нужна одна из двух внешних границ: транзакция NGP между общим и всеми затронутыми локальными репозиториями или перенос объектных ACL в хранилище с одной атомарной фиксацией. Это шире расширения `ChangeConfig`. Если владелец выбирает только узкую правку, область атомарности придётся ограничить общими пакетами; это уже не вся норма `applyAccess`.

### Что значит для адаптера и поддельного NGP

Подделке не нужно заранее моделировать новый RPC. До решения владельца она должна воспроизводить существующие границы: общий CAS-набор, две записи пароля, фиксацию на узел и частичные `failed`. После решения потребуется отдельная карта новых полей запроса, ревизий и кодов отказа.

## 7. Н-141. Чтение модели

> Откуда взять для `getAccess`, `listAccessUsers`, `listAccessGroups`, `listRoleObjects`, `getMe`: роли и их права, пользователей и их роли, группы пользователей (есть ли они в NGP или это роли / LDAP-группы), объекты роли. Уже известно — `docs/dev-notes/ngp-ответы-1.3б-возможности.md:75-76`, `docs/dev-notes/ngp-ответы-2.1.md:369`; не повторять, только дополнить. Какие права нужны вызывающему.

**Короткий ответ: частично.** Основные записи и эффективные права доступны, но полного снимка контракта и публичных локальных групп пользователей нет.

### Источники чтения

| Что нужно | Источник NGP и границы |
|---|---|
| Роли и их глобальные права | `ListRoles` со страницами (`P/security/SecurityService.proto:327-338`) и `ListGlobalPermissions` по `role_ids` (`NBL/SecurityService.cpp:3967-3991`). |
| Пользователи и личные назначения | `ListUsers` со страницами; ответ содержит `User` и пары `user_id`/`role_id` (`P/security/SecurityService.proto:340-355`, `P/security/SecurityService.proto:777-781`). Поля `locked_till`, `enabled`, сроки, email и LDAP-связь читаются из `User` (`P/security/User.proto:13-46`). |
| Права папок | `ListGroupsPermissions` для сохранённых значений и `ListGroupsPermissionsInfo` для эффективных значений с наследованием (`NBL/SecurityService.cpp:4057-4107`, `NBL/SecurityService.cpp:290-303`). |
| Объекты роли | `ListObjectsPermissionsInfo` перечисляет локальные объекты узла страницами до 50 и вычисляет эффективный доступ выбранной роли (`NBL/SecurityService.cpp:4276-4302`, `NBL/SecurityService.cpp:4337-4382`). Для домена нужны вызовы по узлам. `ListObjectPermissions` возвращает сохранённую ACL только по уже известным id (`NBL/SecurityService.cpp:4210-4273`). |
| Макросы роли | `ListMacrosPermissionsPaged` возвращает id, эффективный уровень и признак наследования (`P/security/SecurityService.proto:481-499`, `NBL/SecurityService.cpp:254-258`). |
| Текущий пользователь | `GetRestrictedConfig.current_user`, `current_roles`, а глобальные права активных ролей — `ListUserGlobalPermissions` (`NBL/SecurityService.cpp:3815-3870`, `NBL/SecurityService.cpp:4008-4031`). |
| LDAP-каталоги и группы каталога | `ListLDAPServers`, `GetLDAPSynchronization`, `GetLDAPSynchronizationState`, `SearchLDAPGroups` (`NBL/SecurityService.cpp:3537-3562`, `NBL/SecurityService.cpp:3599-3673`; `P/security/LDAP.proto:72-82`). |

`ListRoles` требует `USER_RIGHTS_SETUP_ACCESS_DEVICES_RIGHTS_ONLY` (`NBL/SecurityService.cpp:3445-3454`). `ListUsers`, `ListLDAPServers`, `GetPolicies` и запуск синхронизации требуют `USER_RIGHTS_SETUP_ACCESS_ALL` (`NBL/SecurityService.cpp:3482-3491`, `NBL/SecurityService.cpp:3537-3545`, `NBL/SecurityService.cpp:3761-3769`). Чтения сохранённых глобальных, групповых, объектных и макросных прав требуют `DEVICES_RIGHTS_ONLY` (`NBL/SecurityService.cpp:3967-3975`, `NBL/SecurityService.cpp:4057-4065`, `NBL/SecurityService.cpp:4161-4169`, `NBL/SecurityService.cpp:4490-4498`).

У `ListObjectsPermissionsInfo` и `ListGroupsPermissionsInfo` обработчики не вызывают `ensureHasPermissions` (`NBL/SecurityService.cpp:4112-4129`, `NBL/SecurityService.cpp:4276-4299`). У `GetRestrictedConfig` и `ListUserGlobalPermissions` такой проверки тоже нет (`NBL/SecurityService.cpp:3815-3834`, `NBL/SecurityService.cpp:4008-4016`). Общая проверка токена всё равно требует непустой набор активных ролей (`NBL/AuthMetadataProcessor.cpp:132-200`).

### Группы пользователей и недостающие поля

Публичный `ChangeConfigRequest` не содержит групп пользователей: поля 13–15 зарезервированы (`P/security/SecurityService.proto:395-420`). `ListConfigResponse` тоже не содержит таких групп (`P/security/SecurityService.proto:311-325`). Внутренний `SGroup` не является группой пользователей: у него есть только id, имя и комментарий (`IDL/SecurityManager.idl:42-46`), а `SGroupPermission` связывает его с ролью и операцией RBAC (`IDL/SecurityManager.idl:98-102`). Таким образом, это группа ресурсов, а не запись с `memberIds`. Отдельной модели локальных групп пользователей нет ни в публичном API, ни во внутренней RBAC-модели. `UserAssignment` связывает только пользователя и роль (`P/security/SecurityService.proto:777-781`).

`LDAPServer.Group` описывает DN группы и назначаемые её членам роли (`P/security/LDAP.proto:72-82`). Синхронизация сравнивает внешние назначения с прямыми `userAssignments` (`SM/LDAPSynchronizationManager.cpp:327-354`). Это проекция LDAP-членства в назначения, а не хранимая локальная группа пользователей с `memberIds`, сроком и комментарием из контракта.

Дополнительные пробелы снимка: `UserAssignment` не имеет срока назначения, `User` не имеет `lastLoginDate` и `passwordByAdmin`, а публичный список не отдаёт `hasPassword` (`P/security/SecurityService.proto:777-781`, `P/security/User.proto:13-46`). Аудит входа может дать дату последнего события, но это отдельный журнал, а не поле модели пользователя (`P/events/Events.proto:232-239`).

### Что значит для адаптера и поддельного NGP

- Адаптер может собрать роли, пользователей, назначения и `objectAccessCount` существующими RPC. Для `listRoleObjects` нужно объединять страницы всех узлов, папок и макросов, а не читать только сохранённые ACL.
- Подделке нужны права `ALL` и `DEVICES_RIGHTS_ONLY`, фильтрация недоступных администраторов и постраничные ответы. Уже реализованный `UserLogins` обходит `ListUsers`, но не читает остальную модель (`internal/ngp/users.go:10-31`).
- Локальные `UserGroup`, сроки назначений и признаки пароля нельзя молча выводить из ролей. Их источник и допустимость `NOT_SUPPORTED` должен решить планировщик.

## 8. Н-142. История, каталоги, политика, блокировка

> Хранит ли NGP историю правок прав (`listAccessHistory`, `listAccessCellHistory`) или её ведёт только бакенд? LDAP-каталоги и синхронизация (`syncCatalog` ↔ `StartLDAPSynchronization`, `P/security/SecurityService.proto:116-132`): ход, итог, события. Политика паролей и блокировок (`getAccessPolicy`, `patchAccessPolicy` ↔ `GetPolicies` `P/security/SecurityService.proto:248`, `ChangeConfig`). Снятие блокировки пользователя (`unlockAccessUser`): есть ли RPC.

**Короткий ответ: частично.** Есть общий аудит и операции с политиками, но нет контрактной истории пакета, синхронизации одного каталога и специального unlock.

### История прав

NGP формирует `AuditEvent` для пользователей, ролей, назначений, LDAP и `Set*Permissions` (`NBL/SecurityService.cpp:1738-1801`, `NBL/SecurityService.cpp:1941-2034`, `NBL/SecurityService.cpp:2037-2074`). `EventHistoryService.ReadEvents` читает сохранённые события с фильтром типа и диапазоном (`P/events/EventHistory.proto:206-222`, `P/events/EventHistory.proto:511-518`).

### Пароли в аудите и права чтения

`ChangePassword` передаёт в `AE_USER_SETUP` закодированное значение (`NBL/SecurityService.cpp:3307-3325`). `ChangeConfig` передаёт открытый пароль, если тот же пользователь есть в `modified_users` (`NBL/SecurityService.cpp:2366-2381`). `CAuditController::UserSetup` не маскирует значение (`NBL/audit/src/AuditController.cpp:93-102`). При преобразовании `UsersConfig_UserPassword` внешний `AuditEvent` получает параметры `setting` и `value` с группой `hidden_value`, но фактическое значение сохраняется в `value` (`NBL/EventTransform.cpp:2670-2681`, `NBL/EventTransform.cpp:2704-2727`). Поэтому `ReadEvents` отдаёт секрет, а не только отметку о его наличии.

Обработчики `ReadEvents` не проверяют `FEATURE_ACCESS_SYSTEM_JOURNAL`: вызывается только `GetReader` (`NBL/NodeEventHistoryService.cpp:768-789`). Дополнительный фильтр прав применяется лишь к типам из `RestrictedEvents_t` — детекторам, отметкам, тревогам и макросам; `AuditEvent` туда не входит (`NBL/EventPermissions.h:20-27`, `NBL/EventPermissions.h:36-42`). `AuditEvent` также нет среди типов с отдельными правилами в `NBL/EventPermissions.cpp:97-112`. Таким образом, по коду достаточно общей проверки токена с активными ролями (`NBL/AuthMetadataProcessor.cpp:131-200`). Использовать аудит как источник истории можно только после фильтрации парольных параметров; проблему раскрытия секретов надо решить владельцу NGP.

Это не замена двух контрактных списков:

- Контракт принимает `history` и `cellHistory` вместе с пакетом и ставит авторство и время на бакенде (`C/api/BACKEND.md:346-353`). В запросе NGP таких записей и общего id пакета нет.
- `reportAudit(ChangeConfig)` не пишет события для политики паролей, IP-фильтров и настройки синхронизации: перечислены только роли, пользователи, назначения и LDAP (`NBL/SecurityService.cpp:1738-1938`). Изменение `locked_till` отдельно не сравнивается и не журналируется (`NBL/SecurityService.cpp:1803-1877`).
- Аудит не образует атомарную запись пакета. События накапливаются и отправляются таймером, а `ChangeConfig` аудируется до смены паролей (`NBL/audit/src/AuditController.cpp:426-444`, `NBL/SecurityService.cpp:3956-3960`).
- `SetObjectPermissions` вызывает `reportAudit` до fanout и до локального `Commit` (`NBL/SecurityService.cpp:4405-4417`, `NBL/SecurityService.cpp:4450-4487`). Поэтому событие об объектной правке может попасть в аудит и при неудачной фиксации; его нельзя считать доказательством применения.

Поэтому аудит NGP пригоден для общего системного журнала, но `listAccessHistory` и `listAccessCellHistory` с контрактными записями должен вести бакенд. Если требуется история прямых правок NGP, её можно дополнить чтением аудита, но единый пакет и непрерывность этим не гарантируются.

### LDAP: ход и итог

`StartLDAPSynchronizationRequest` пустой (`P/security/SecurityService.proto:280-285`). Запуск выполняется на назначенном узле и возвращается после постановки фоновой работы, а не после итога (`NBL/SecurityService.cpp:3676-3716`). Повторный запуск во время `IN_PROGRESS` не создаёт вторую работу (`SM/LDAPSynchronizationManager.cpp:651-663`).

Фон проходит все LDAP-серверы по очереди. Для каждого он собирает разницу пользователей и назначений, затем фиксирует её с повторами до 20 (`SM/LDAPSynchronizationManager.cpp:426-475`). Ошибка чтения одного каталога журналируется, после чего цикл продолжается (`SM/LDAPSynchronizationManager.cpp:180-248`). Поэтому запуск по конкретному `catalogId` или одной LDAP-группе не соответствует NGP: выбора в запросе нет.

`GetLDAPSynchronizationState` отдаёт только `IN_PROGRESS`/`STOPPED`, время последнего успеха и ожидаемое следующее время (`P/security/LDAP.proto:103-121`). Последнее время обновляется только если вся работа завершилась без исключения; состояние `STOPPED` возвращается и после ошибки (`SM/LDAPSynchronizationManager.cpp:666-693`). Событие 75 несёт узел и состояние, но не `catalogId`, сообщение об ошибке, список записей или признак успеха (`P/events/Events.proto:1156-1175`). Детали итога есть только в журнале процесса (`SM/LDAPSynchronizationManager.cpp:666-684`).

### Политика

`GetPolicies` возвращает политики паролей, обычные и доверенные IP-фильтры и режимы целостности (`P/security/SecurityService.proto:374-384`). `PasswordPolicy` покрывает длину, срок, историю, число неудачных входов, длительность блокировки, сложность, запрет нескольких сессий и «запомнить меня» (`P/security/Policies.proto:8-54`). Запись идёт через `modified_pwd_policy`, `modified_ip_filters`, `modified_trusted_ip_list` с методом `MM_OVERWRITE_DATA` (`P/security/SecurityService.proto:415-420`, `SM/ChangeSetConverter.h:1155-1222`).

Соответствие неполное. Требования к логину в NGP фиксированы кодом: минимум 6 символов и 2 цифры при `LOGIN_AND_PASSWORD` (`NBL/SecurityService.cpp:309-333`). Отдельных настраиваемых `loginMinLength`, `loginMinDigits`, `loginNotRoleName` и `privacyMask` в `PasswordPolicy` нет (`P/security/Policies.proto:8-54`). Контрактный `If-Match` также не имеет поля в запросе NGP.

### Снятие блокировки

Отдельного unlock RPC в `SecurityService` нет (`P/security/SecurityService.proto:20-264`). `User.locked_till` можно очистить через `ChangeConfig.modified_users` (`P/security/User.proto:30-35`, `NBL/SecurityService.cpp:1196-1236`).

При временной блокировке NGP ставит `lockedTill`; при нулевой длительности он вместо этого отключает пользователя и обнуляет `lockedTill` (`SM/SecurityManagerImpl.cpp:1650-1661`). Поэтому для постоянной блокировки разблокировка требует вернуть `enabled=true`, а не только очистить срок. Проверка `IsUserLocked` считает заблокированным и отключённого, и имеющего будущий `lockedTill` (`SM/SecurityManagerImpl.cpp:1571-1580`). Контрактные права на снятие блокировки и запись в истории должен проверять и создавать бакенд.

### Что значит для адаптера и поддельного NGP

- Для `syncCatalog` адаптер может запустить только общую синхронизацию и опрашивать общее состояние. Подделка должна эмулировать постановку, повторный запуск без второй работы, остановку, тип 75 и поэтапные фиксации каталогов.
- Подделке нужны `PasswordPolicy`, IP-фильтры и `locked_till`; для постоянной блокировки — `enabled=false`. Она не должна выдумывать unlock RPC или успех по каждому каталогу.
- Для контрактного `200` при повторной разблокировке адаптер сначала читает пользователя и пропускает запись, если блокировки уже нет. Это правило бакенда, а не гарантия `ChangeConfig`.

## 9. Н-143. Пароли

> Как меняется пароль другого пользователя (`ChangeConfig.modified_user_passwords`, `ChangePassword`), можно ли его откатить без исходного пароля, что хранится (хэш). Опора — `docs/dev-notes/ngp-ответы-стенд-д2.md:117-160`.

**Короткий ответ: частично.** Менять пароли можно, надёжного отката по публичному снимку нет.

### Изменение и хранение

`ChangePassword` принимает новый пароль текущего пользователя, проверяет политику и вызывает `SetPasswordsEx` (`NBL/SecurityService.cpp:3265-3325`). Для другого пользователя администратор заполняет `UserPasswordAssignment.user_index` и открытый `password` или внутренний `encoded_password` (`P/security/Policies.proto:56-74`). Одновременное задание обоих отклоняется `INVALID_ARGUMENT` (`NBL/SecurityService.cpp:2879-2897`).

`EncodePassword` вычисляет итеративный SHA-256 с фиксированным префиксом и кодирует результат Base64 (`SMC/src/PasswordEncoder.cpp:29-51`). `ShadowAuthBackend` затем вычисляет bcrypt-хэш этого значения с новой солью, сохраняет соль и SHA-256 от bcrypt-хэша, а также историю прежних значений (`SM/ShadowAuthBackend.cpp:548-572`; Blowfish-вызовы — `SMC/src/CustomBCrypt.cpp:38-62`). Проверка повтора сравнивает новый пароль с текущим и разрешённым числом прежних значений (`SM/ShadowAuthBackend.cpp:574-603`). Открытый пароль в пакете не хранится: `SaveConfiguration` сериализует структуру `m_config.shadow` (`SM/ShadowAuthBackend.cpp:537-545`).

### Возможен ли откат

Сам вызов `updatePasswords` принимает `encoded_password` без повторного `EncodePassword` (`NBL/SecurityService.cpp:2351-2365`). Но до него `ChangeConfigHandler` проверяет политику и строит записи только с `mup.password()`: `encoded_password` туда не копируется (`NBL/SecurityService.cpp:3911-3944`). Хотя `CheckPasswords` умеет пропускать `encoded_password` (`NBL/SecurityService.cpp:336-347`), здесь это не срабатывает. Пустая строка при положительной минимальной длине даёт `TOO_SHORT` и `INVALID_ARGUMENT` (`NBL/SecurityService.cpp:72-123`, `NBL/SecurityService.cpp:347-361`).

Поэтому возврат через `ChangeConfig` проходит предварительную проверку только при отсутствии политики либо при длине 0 и сложности `NONE`. Политика по умолчанию требует длину 8 и сложность `PASSWORD` (`SM/ConfigurationImpl.cpp:836-843`, `SM/ConfigurationImpl.cpp:863`), поэтому сохранённый `encoded_password` при ней отклоняет весь вызов до любой записи. Даже разрешённый политикой возврат при включённой истории может получить `SPRRepeat` (`SM/ShadowAuthBackend.cpp:574-599`), а `ChangeConfig` не передаёт этот статус вызывающему (`NBL/SecurityService.cpp:2371-2382`). `ChangePassword` такой статус проверяет и возвращает `NOT_UNIQUE_PASSWORD`, но только текущему пользователю (`NBL/SecurityService.cpp:3312-3319`).

Прежнее значение можно получить через аудит: `ChangePassword` пишет `encoded_password`, а `ChangeConfig` при наличии пользователя в `modified_users` — открытый пароль (`NBL/SecurityService.cpp:3307-3325`, `NBL/SecurityService.cpp:2366-2381`). `ListUsers`, `ListConfig` и `GetRestrictedConfig` само значение не отдают (`P/security/SecurityService.proto:311-325`, `P/security/SecurityService.proto:627-643`). Путь через аудит небезопасен и требует отдельного решения владельца, описанного в разделе 8; считать его штатным способом отката нельзя.

Итог для T-12: при политике по умолчанию откат через `encoded_password` отклоняется до записи. В остальных случаях остаются проверка истории, небезопасность чтения через аудит и возможное расхождение памяти с репозиторием после неудачной фиксации. Безопасного общего отката пакета нет.

### Что значит для адаптера и поддельного NGP

- Подделка должна хранить только производные значения, поддерживать историю и возвращать поэлементные отказы повтора. При политике с длиной или сложностью она должна отклонить `encoded_password` как пустой открытый пароль до записи (`NBL/SecurityService.cpp:3911-3944`). Она также должна уметь показать, что `ChangeConfig` не передал отказ истории вызывающему.
- Нельзя принимать `encoded_password` из обычного чтения и журналировать его. Адаптер не должен объявлять откат пароля, если прежнее значение не было заранее получено законным путём и возврат не подтверждён перечитыванием.
- После неудачного `Commit` подделка должна уметь сохранить новый пароль в памяти auth backend, но не в репозитории. Это воспроизводит `PersistenceDecorator` до сброса по событию (`SM/PersistenceBackendDecorator.cpp:98-105`, `SM/PersistenceBackendDecorator.cpp:327-348`).
- Контрактные `hasPassword` и `passwordByAdmin` не выводятся из `User`: для них нужен отдельный источник или явное ограничение этапа (`P/security/User.proto:13-46`).

## 10. Атомарность `applyAccess`

Норма требует пакет `AccessWrite` с версией снимка и `412 VERSION_MISMATCH` при чужой правке (`C/api/BACKEND.md:107`, `C/api/BACKEND.md:346`). Пакет отклоняется целиком при недопустимых значениях и нарушении прав применяющего (`C/api/BACKEND.md:342-351`). T-12 дополнительно проверяет отказ между записью ролей и прав, отсутствие временного повышения и самоблокировки (`notes/13-проверка-документа-11-и-сравнение-с-10.md:569`).

| Свойство нормы | Что NGP даёт как есть | Что бакенд может сделать сам | Чего не хватает |
|---|---|---|---|
| Одна версия и `412` | CAS по ревизии каждого пакета внутри `ConfigRepo` (`IS/ConfigSnapshot.cpp:383-399`). | Вести версию в SharedKV и CAS для своих экземпляров; отдавать `current`. | Публичная исходная ревизия и CAS для прямых NGP-писателей по всем пакетам. События не закрывают гонку. |
| Проверка черновика и `dryRun` | Проверки ссылок, дублей, сложности и части собственных действий (`SM/ChangeSetConverter.h:87-106`, `NBL/SecurityService.cpp:2683-2762`). | Полная проверка справочника, имён без учёта регистра, ссылок, возможностей, прав применяющего и `dryRun` без записи. | Ничего инфраструктурного; это зона бакенда. |
| Роли, пользователи, назначения, LDAP и политики | Одна фиксация `SecurityManager.0` без паролей (`SM/SecurityManagerImpl.cpp:1270-1277`). | Сформировать один `ChangeConfig`. | Внешний `412` по версии вызывающего. |
| Глобальные права, папки и макросы | По одной общей фиксации на вид (`NBL/SecurityService.cpp:2433-2439`, `NBL/SecurityService.cpp:2594-2603`, `NBL/SecurityService.cpp:2512-2517`). | Упорядочить вызовы и перечитать итог. | Одна фиксация всех общих пакетов, если требуется их атомарность вместе с ролями. |
| Объектные права | Одна фиксация пакетов на каждом доступном узле (`NBL/SecurityService.cpp:4474-4480`). | Собрать `failed`, перечитать, не повторять вслепую. | Транзакция между узлами и с общим пакетом. Компенсация не скрывает промежуточные права. |
| Пароли в том же пакете | Хэши и `encoded_password` принимаются записью (`NBL/SecurityService.cpp:2351-2365`), но предварительная проверка получает пустой открытый пароль (`NBL/SecurityService.cpp:3911-3944`). | Валидировать сложность, вызвать смену, проверить исход. | При политике по умолчанию возврат отклоняется `INVALID_ARGUMENT`; дополнительно нужны общая фиксация, безопасный источник прежнего значения, проверка поэлементных отказов и согласование кэша с репозиторием. |
| Нет временного повышения | Нет гарантии: первая успешная запись уже видна (`NBL/ConfigSnapshot.cpp:380-388`). Снятая роль и отключённый пользователь сохраняют права по JWT до продления или истечения, по умолчанию до 300 с (`SM/SessionImpl.cpp:132-136`, `RC/src/Envar.cpp:1436-1451`). | После сбоя сообщить фактический или неизвестный итог и не повторять запись вслепую. | Единая точка видимости всего пакета и отзыв прав в действующих токенах. Сага не устраняет ни одно окно. |
| `SELF_LOCKOUT` | Запреты отключить/удалить себя и менять права активных ролей (`NBL/SecurityService.cpp:2688-2758`). | Проверить итоговый снимок, бессрочных администраторов и текущего пользователя до записи. | Гарантия, что параллельный писатель не нарушит инвариант между проверкой и записью. |
| Права применяющего и `BUILTIN` | `ALL`/`DEVICES_RIGHTS_ONLY`, запрет менять unrestricted не администратору (`NBL/SecurityService.cpp:2639-2680`, `NBL/SecurityService.cpp:2781-2826`). | Проверить всю разницу и запретить изменение встроенной роли по норме. | Атомарная повторная проверка в момент записи при гонке. |
| `history` и `cellHistory` | Аудит многих действий и `ReadEvents` (`P/events/EventHistory.proto:511-518`). | Хранить контрактные записи, автора, время, пакет и страницы в SharedKV. | Связь всех прямых изменений NGP с контрактным пакетом и его id. |
| Неизвестный исход | Ошибка публикации возможна после фиксации Hg (`IS/ConfigBackendHg.cpp:175-190`). | Перечитать все затронутые записи и вернуть фактический итог. | Общая квитанция «весь пакет зафиксирован» и её восстановление после разрыва. |

**Вывод для пункта 14.** Без правки NGP доступен только протокол с явно ослабленными свойствами: предварительная проверка, последовательные записи, перечитывание, собственная версия и история. Он не выполняет T-12 как «пакет целиком или ничего». Узкая правка NGP оправдана только для заранее ограниченного пакета общих записей. Полная норма требует транзакционной границы для локальных ACL и паролей либо решения не объявлять `applyAccess`.

## 11. Итог для планировщика

| Операция контракта | Источник в NGP | Что делает бакенд сам |
|---|---|---|
| `getAccess` | **Частично:** роли, пользователи, назначения, права и каталоги читаются; нет единой версии, локальных групп и части полей. | Собрать снимок по всем узлам, вычислить `objectAccessCount`, ограничить поля по возможностям, вести версию. |
| `applyAccess` | **Частично:** все виды записи существуют по отдельности; полной атомарности и внешнего CAS нет. | `dryRun`, полная валидация, права, история, идемпотентность и перечитывание. Не объявлять до решения пункта 14. |
| `syncCatalog` | **Частично:** асинхронный запуск всех каталогов и общее состояние; нет выбора каталога/группы и подробного итога. | Соотнести запуск с карточкой каталога, опрашивать состояние, вести собственный итог и события; выбор каталога — ограничение. |
| `listAccessUsers` | **Частично:** `ListUsers` и назначения есть; нет части полей контракта. | Постраничная сборка, поиск, собственные поля и правила видимости email. |
| `listAccessGroups` | **Нет** модели локальных групп пользователей ни публично, ни внутри: `SGroup` — ресурс RBAC. LDAP-группы доступны как настройки и внешний поиск. | Не проецировать группы на роли или ресурсы RBAC. Источник — решение владельца или операция не объявляется. |
| `listAccessHistory` | **Частично:** есть общий аудит с паролями в читаемых параметрах, но нет контрактной модели пакета. | Хранить историю и страницы самому; аудит NGP использовать только после удаления парольных параметров. |
| `listAccessCellHistory` | **Нет** готовой модели ячеек и пакетных записей. | Хранить `cellHistory` самому, связывать с пакетом и не копировать пароли из аудита. |
| `listRoleObjects` | **Есть:** `ListObjectsPermissionsInfo`, `ListGroupsPermissionsInfo`, `ListMacrosPermissionsPaged`; требуется обход узлов и страниц. | Объединять и фильтровать объекты, строить страницы и `q`, не смешивать сохранённые и эффективные права. |
| `getAccessPolicy` | **Частично:** `GetPolicies`; нет части полей и версии. | Проецировать поддерживаемые поля, вести версию и явные `NOT_SUPPORTED` для остальных. |
| `patchAccessPolicy` | **Частично:** `ChangeConfig.modified_*`; нет `If-Match` и аудита политики. | Проверить права и версию, записать поддерживаемые поля, создать аудит и историю. |
| `unlockAccessUser` | **Частично:** `ChangeConfig.modified_users`; отдельного RPC нет. | Проверить права и no-op, очистить `locked_till`, для постоянной блокировки вернуть `enabled`, вести версию и историю. |
| `getMe` | **Есть:** `GetRestrictedConfig` и `ListUserGlobalPermissions`; серверная часть уже реализована в `internal/ngp/me.go`. | Собрать текущего пользователя, активные роли и вычисляемые права; не требовать административного чтения. |

Рекомендуемые ограничения плана: не переносить `applyAccess` в обязательные до решения владельца; не объявлять `listAccessGroups` как проекцию ролей; не считать общий LDAP-запуск эквивалентом синхронизации выбранного каталога. Остальные read-only операции имеют реальный источник, но требуют собственной модели страниц и явных ограничений по полям.

## 12. Проверить на стенде

1. **П32-1. Ревизии и гонка.** Прочитать доступные события после `ChangeConfig`, `SetGlobalPermissions`, `SetGroupsPermissions`, `SetObjectPermissions`, `SetMacrosPermissions` и смены пароля. Проверить CAS двумя параллельными писателями и отсутствие публичной исходной ревизии.
2. **П32-2. Отказ между пакетами.** Подать `ChangeConfig` с валидной основной правкой и повторным паролем из истории. Проверить фактический HTTP/gRPC-ответ, содержимое `SecurityManager.0` и `ShadowPasswdBackend.0`: код предсказывает основную запись и несменённый пароль без явного отказа.
3. **П32-3. Частичный fanout.** На двух узлах задать объектные права, выключить один узел, проверить успешные ACL на доступном и полный список `failed` недоступного. После возврата узла перечитать итог.
4. **П32-4. Видимость прав.** Замерить время от фиксации до применения глобального, группового и объектного права на другом узле для уже открытой сессии. Отдельно проверить новое и снятое назначение, отключение и удаление пользователя до и после `RenewSession2` и до истечения токена. Проверить фактический срок по умолчанию 300 с и промежуточное чтение между двумя RPC.
5. **П32-5. Самоблокировка.** Удалить последнее назначение администратора другому пользователю и снять `unrestricted_access` с последней такой роли. Проверить, что NGP не выполняет контрактную проверку последнего бессрочного администратора. Собственные удаление, отключение и смена прав проверить отдельно.
6. **П32-6. Группы и поля снимка.** На реальном наборе проверить отсутствие публичных локальных групп, сроков назначений, `hasPassword`, `passwordByAdmin`, `lastLoginDate`; убедиться, что LDAP-группы возвращаются только через LDAP-модель.
7. **П32-7. LDAP.** Запустить синхронизацию с двумя тестовыми каталогами, второй — во время первого запуска. Проверить отдельные фиксации, состояние после ошибки одного каталога, время последнего успеха и отсутствие итога по конкретному каталогу. Остановить между каталогами.
8. **П32-8. Блокировка.** Довести пользователя до временной и постоянной блокировки. Снять её через `ChangeConfig`: для временной очистить `locked_till`, для постоянной вернуть `enabled`. Проверить отсутствие события аудита unlock и поведение повторной разблокировки на Hg и Consul.
9. **П32-9. Возврат пароля.** При политике по умолчанию проверить `INVALID_ARGUMENT` до любой записи для `encoded_password`. Повторить при длине 0 и сложности `NONE` с `passwordHistoryCount=0` и при ненулевом значении, проверить вход и статус `SetPasswordsEx`. Пароли, их производные и содержимое аудита в отчёт не записывать.
10. **П32-10. Аудит и события.** Проверить типы 33, 44, 54, 75 и 80 на двух узлах, задержку аудита, аудит неудачной объектной записи и `locked_till`, subjects и `etag`. Отдельно подтвердить наличие значения пароля в `ReadEvents` и фактические права читателя; содержимое параметров в отчёт не включать. После разрыва подписки выполнить полную сверку снимка.
11. **П32-11. CAS и кэш паролей.** При гонке `SetGlobalPermissions` с `ChangeConfig` проверить конфликт общей ревизии и `INTERNAL` у `ChangeConfig`. При неудачной записи `ShadowPasswdBackend.0` проверить отсутствие новой записи vault/пакета и расхождение auth backend в памяти с репозиторием до события сброса.

## 13. Открытые вопросы

- **П-32-1 (владелец, пункт 14).** Выбрать: ограниченную правку NGP для общих пакетов, транзакционную правку для полного пакета, ослабленный протокол бакенда или отказ от `applyAccess` в 3.2. Компенсация и SharedKV не дают требуемой атомарности сами по себе.
- **П-32-2 (владелец и планировщик).** Определить источник локальных `UserGroup` и полей, которых нет в NGP: сроки назначений, `hasPassword`, `passwordByAdmin`, `lastLoginDate`. Не подменять группы ролями и LDAP-каталогами.
- **П-32-3 (планировщик).** Решить, допустим ли `syncCatalog`, который запускает все каталоги, и как представить общий итог NGP для выбранного каталога. Без такого решения операцию нельзя считать эквивалентной.
- **П-32-4 (планировщик).** Определить состав версии снимка при прямых правках NGP и побочных записях входа. Собственная SharedKV-версия не заменяет внешний CAS, поэтому для строгого `412` нужна правка NGP или документированное ограничение.
- **П-32-5 (владелец NGP, замечание о безопасности).** `ChangeConfig` пишет открытый пароль в аудит, `ChangePassword` — `encoded_password`, а `ReadEvents` возвращает значение с пометкой `hidden_value` без отдельной проверки журнального права. Нужно решить, удалять ли значение из аудита или ограничивать чтение. Бакенд не должен использовать такие события как небезопасное хранилище отката и должен исключить параметры паролей из своей истории.

## 14. Н-144…Н-148. Модель роли, uid, пароль, политика и порядок прав

Вопросы поставлены планом 3.2 для F11, F12, N8, X14…X17 и уточнения ADR-030 (`docs/plans/3.2-права.md:335-339`). Этот раздел дополняет ответы Н-135…Н-143 и не меняет их выводы о фиксациях.

### 14.1. Н-144. Отображение модели роли

**Короткий ответ: частично.** Большая часть полей имеет прямой источник, но четыре класса объектов наследуют права камеры, расписание хранится как UUID, а два супервизора NGP не всегда представимы одним `Role.supervision.roleId`.

#### Глобальные поля

| Поле контракта | Поле или операция NGP | Правило вывода и записи |
|---|---|---|
| `global.unr` | Фиксированный id роли; `GlobalPermissions.unrestricted_access` — отдельное право | `true` ставится только роли `9745b902-2a36-4035-bdd6-012e0dae66c0` из `GetAdminRoleId` (`SMC/include/SecurityManagerCommon/BasicTypes.h:422-430`). Начальная конфигурация создаёт её с именем `admin` (`SM/ConfigurationImpl.cpp:846-863`). Флаг встроенности в `Role` отсутствует (`P/security/Role.proto:15-26`), а `UNRESTRICTED_ACCESS_YES` может быть и у другой роли (`NBL/PermissionsIO.cpp:114-117`). |
| `global.feat` | `GlobalPermissions.feature_access`, чтение `ListGlobalPermissions`, запись `SetGlobalPermissions` | Код функции контракта соответствует имени `EFeatureAccess` без `FEATURE_ACCESS_`; перечень и serializing-таблица — `P/security/GlobalPermissions.proto:53-94`, `NBL/PermissionsTraits.inl:48-82`. `USERS_RIGHTS_SETUP` — устаревший enum 4, который для совместимости связывается с `ur=ALL` (`NBL/PermissionsIO.cpp:831-849`). При записи бакенд должен заполнять и `feature_access`, и `user_rights_setup_access`, иначе merge меняет второе по первому. |
| `global.ur` | `user_rights_setup_access` | `NO → USER_RIGHTS_SETUP_ACCESS_NO`, `DEV → …DEVICES_RIGHTS_ONLY`, `ALL → …ALL` (`P/security/GlobalPermissions.proto:122-129`). В текущем `reference.access.levels.ur` набора нет `DEV`, хотя схема его допускает (`C/api/openapi.json:9626-9633`, `C/api/fixtures/one-domain.json:34720-34723`). |
| `global.map` | `maps_access` | `FORBID/VIEW/SCALE/FULL → MAP_ACCESS_FORBID/VIEW_ONLY/VIEW_SCALE/FULL` (`P/security/GlobalPermissions.proto:43-51`). |
| `global.alert` | `alert_access` | `FORBID/VIEW/FULL → ALERT_ACCESS_FORBID/VIEW_ONLY/FULL` (`P/security/GlobalPermissions.proto:96-103`). |
| `global.bm` | `bookmark_access` | `NO/CREATE/PROTECT/EDIT → BOOKMARK_ACCESS_NO/CREATE/CREATE_PROTECT/CREATE_PROTECT_EDIT_DELETE` (`P/security/GlobalPermissions.proto:112-120`). |
| `global.depth` | `archive_view_restrictions.depth_hours` | Часы в `uint64`; 0 означает отсутствие ограничения. Проверка сравнивает возраст архива с этим числом часов (`P/security/GlobalPermissions.proto:131-134`, `NBL/PermissionsChecker.cpp:775-816`). |
| `global.restr` | `GlobalRestrictions` | Ключи справочника надо связать с wrapper-полями `force_username_watermarking`, четырьмя `personal_data.prohibit_*`, `prohibit_client_special_options_setup`, `prohibit_password_change`; `true` включает запрет (`P/security/GlobalRestrictions.proto:8-38`). Произвольный ключ источника не имеет. Сериализация использует UUID операций из `NBL/PermissionsTraits.inl:84-107`. |

`ListGlobalPermissions` сначала создаёт полный набор значений по умолчанию и затем применяет сохранённый ACL, поэтому снимок получает явные `FORBID`/`NO`, а не `UNSPECIFIED` (`NBL/SecurityService.cpp:3967-3991`, `NBL/PermissionsIO.cpp:781-816`). При записи `UNSPECIFIED` сохраняет прежнее глобальное поле; пустой список функций тоже сохраняет прежний, а очистка требует `FEATURE_ACCESS_FORBID_ALL` (`P/security/SecurityService.proto:437-447`, `NBL/PermissionsIO.cpp:819-850`).

#### `kindAccess`, папки и объекты

| Класс | `kindAccess` | `folderAccess` | `objectAccess` и уровни |
|---|---|---|---|
| `cam` | `default_camera_access` | `GroupPermissions.camera_access` | `ObjectsPermissions.camera_access`; `FORBID=10`, `ONLY_ARCHIVE=15`, `MON_PROT=20`, `MON=30`, `ARCHIVE=40`, `ARCH_MANAGE=50`, `FULL=60` (`P/security/ObjectsPermissions.proto:32-42`). |
| `arch` | `default_archive_access` | Отдельного поля нет | `archive_access`; `FORBID=10`, `FULL=20` (`P/security/ObjectsPermissions.proto:66-71`). |
| `mic` | `default_microphone_access` | `microphone_access` | `microphone_access`; `FORBID=10`, `MON=20`, `FULL=30` (`P/security/ObjectsPermissions.proto:44-50`). |
| `spk` | Нет | Нет отдельного поля; наследуется от `cam` | Нет отдельного поля. `Speaker` проверяет доступ родительской камеры (`NBL/PermissionsChecker.cpp:427-431`). |
| `sens` | Нет | Наследуется от `cam` | Нет отдельного поля. `Detector` и `Ray` проверяют родительскую камеру (`NBL/PermissionsChecker.cpp:439-455`). |
| `relay` | Нет | Наследуется от `cam` | Нет отдельного поля. `Relay` проверяет родительскую камеру (`NBL/PermissionsChecker.cpp:445-449`). |
| `pos` | Нет | Наследуется от `cam` | Нет отдельного поля. `TextEventSource` проверяет родительскую камеру (`NBL/PermissionsChecker.cpp:478-482`). Уровни `TITLES/SEARCH` нельзя записать как самостоятельные ACL POS. |
| `macro` | `default_macros_access` | Нет | Не входит в `ObjectsPermissions`: отдельные `ListMacrosPermissionsPaged` и `SetMacrosPermissions`; `FORBID=10`, `FULL=1000` (`P/security/ObjectsPermissions.proto:115-120`, `P/security/SecurityService.proto:481-517`). |
| `acfa` | `default_acfa_access` | `acfa_access` | `acfa_access`; `FORBID/VIEW/MANAGE/CONF → ACFA_ACCESS_FORBID/VIEW/VIEW_MANAGE/VIEW_MANAGE_CONFIGURE` (`P/security/ObjectsPermissions.proto:73-90`). |
| `vw` | `default_videowall_access` | Нет | `videowall_access`; `FORBID=10`, `FULL=20` (`P/security/ObjectsPermissions.proto:92-97`). |
| `plug` | `default_plugin_access` | Нет | `plugin_access`; `FORBID/READ/WRITE → PLUGIN_ACCESS_FORBID/READ/WRITE` (`P/security/ObjectsPermissions.proto:99-113`). |

Состав `GlobalPermissions` и поля групп/объектов подтверждают эту границу (`P/security/GlobalPermissions.proto:10-40`, `P/security/GroupsPermissions.proto:8-20`, `P/security/ObjectsPermissions.proto:7-29`). Для `spk`, `sens`, `relay` и `pos` бакенд может выводить уровень из фактического `cam`, но не должен сохранять независимое от него значение и называть его правом NGP.

У камеры есть ещё PTZ-приоритет `default_telemetry_priority`/`telemetry_priority`. Его порядок обратный: меньшее число означает больший приоритет (`P/security/ObjectsPermissions.proto:52-64`, `NBL/PermissionsChecker.cpp:199-205`).

#### Расписание, надзор и встроенная роль

`loginSchedule` отображается на `Role.timezone_id`: чтение заполняет строку UUID, запись копирует её в роль (`NBL/SecurityService.cpp:568-576`, `NBL/SecurityService.cpp:1172-1193`). Пустой или нулевой UUID разрешает вход; иначе SecurityManager спрашивает активность расписания (`SM/SecurityManagerImpl.cpp:2280-2309`). Целые коды `0,1,2` из `reference.access.loginSchedules` не являются значениями NGP (`C/api/fixtures/one-domain.json:34865-34869`): адаптер должен хранить отображение кода справочника на UUID и обратно.

У надзора два независимых поля: `Role.supervisor` для входа и `Role.export_supervisor` для экспорта (`P/security/Role.proto:20-25`). Контрактная форма представима, если оба непустых значения совпадают: общий `roleId` плюс флаги `login`/`export`. Если NGP хранит две разные роли, один `roleId` теряет различие; такое состояние нельзя молча нормализовать. Проверка входа действительно читает `supervisor` назначенных ролей (`SM/SecurityManagerImpl.cpp:1535-1568`).

Встроенную роль надо узнавать по фиксированному UUID, не по локализованному имени и не по `unrestricted_access`. Специального `BUILTIN` в `ChangeConfig` нет: общий конвертер добавляет, изменяет и удаляет роли по id без ветки для `GetAdminRoleId` (`SM/ChangeSetConverter.h:176-222`, `SM/ChangeSetConverter.h:700-737`, `SM/ChangeSetConverter.h:907-946`). Проверки имени, прав применяющего и неизменяемости этой роли остаются за бакендом.

#### Пять features

| Feature | Вывод | Источник и условие |
|---|---|---|
| `accessUserRights` | **Объявлять.** | `user_rights_setup_access` читается и пишется; поддерживаются `NO`, `DEV`, `ALL`. Без feature сохраняется правило контракта: `ur=ALL` при `USERS_RIGHTS_SETUP`, иначе `NO` (`C/api/server.js:2133-2137`). |
| `accessDepth` | **Объявлять.** | `depth_hours` читается и пишется в часах, 0 — без ограничения. |
| `accessLoginSchedule` | **Объявлять после добавления таблицы «код ↔ UUID».** | `Role.timezone_id` читается и пишется; передавать целый код в NGP нельзя. |
| `accessSessions` | **Объявлять только с нормализацией нуля.** | `User.restrictions.web_count/mobile_count` читаются и пишутся (`P/security/User.proto:48-52`, `NBL/SecurityService.cpp:1204-1235`). Но контрактный 0 означает «без лимита» (`C/api/openapi.json:9854-9861`), а код NGP при 0 отклоняет уже вторую сессию того же типа (`SM/SecurityManagerImpl.cpp:1818-1868`). Возможное правило адаптера — 0 ↔ `INT32_MAX`; его надо подтвердить на стенде. Без такого правила feature не объявлять. |
| `accessSupervision` | **Объявлять для общей роли супервизора.** | `supervisor` и `export_supervisor` читаются и пишутся через `Role`. Разные непустые роли входа и экспорта контракт не выражает; X14 должен явно обнаружить это состояние, а X15 — не создавать его. |

#### Что значит для адаптера и поддельного NGP

N8 нужны не только обёртки `ListRoles`/`ListGlobalPermissions`, но и чтение расписаний для таблицы кодов. X14 не должен выводить `unr` из одного флага `unrestricted_access`. F11 хранит UUID роли, оба поля супервизора и перечисленные enum; F12 вычисляет `spk/sens/relay/pos` через камеру, а права нескольких ролей объединяет по правилам `PermissionsChecker` (`NBL/PermissionsChecker.cpp:617-668`).

### 14.2. Н-145. Идентификаторы и активная сессия

**Короткий ответ: да, заданный `index` принимается.** Пустой id заменяется новым UUID; повтор существующего id даёт ошибку. Удаление чужого пользователя с активной сессией не отклоняется и не разрывает уже принятый JWT.

`added_roles` и `added_users` копируют `index` во внутреннюю запись (`NBL/SecurityService.cpp:1172-1209`). `MakeSafeIndex` генерирует UUID для пустой строки и для результата `InvalidIndex`, а остальное заданное значение преобразует в UUID (`SM/ChangeSetConverter.h:26-58`). Затем менеджер добавляет роль или пользователя с этим id (`SM/ChangeSetConverter.h:201-221`, `SM/ChangeSetConverter.h:259-310`).

Повтор не перезаписывает запись и не пропускается:

* конвертер сначала отклоняет повтор имени роли или логина (`SM/ChangeSetConverter.h:194-198`, `SM/ChangeSetConverter.h:252-256`, `SM/ChangeSetConverter.h:612-627`);
* при другом имени вставка того же id бросает `runtime_error("duplicate index")` (`SM/DataManager.h:35-48`). Общий публичный обработчик превращает такие внутренние ошибки в `INTERNAL Operation failed` (`BC/SafeWaitAsyncExec.h:29-38`). Контрактные `NAME_TAKEN` и ошибку занятого uid бакенд должен различать своей предварительной проверкой и перечитыванием.

При удалении пользователя конвертер удаляет запись и её назначения, но не обращается к реестру сессий (`SM/ChangeSetConverter.h:951-985`, `SM/ConfigurationImpl.cpp:314-318`). Проверяется только запрет удалить собственную учётку и другие ограничения применяющего, но не наличие активной сессии (`NBL/SecurityService.cpp:2683-2709`).

Проверка уже принятого токена смотрит подпись, срок, audience и непустой набор ролей, но не ищет пользователя в свежей конфигурации (`NBL/AuthMetadataProcessor.cpp:132-202`). Поэтому старый JWT действует до истечения. `RenewSession2` удалённого пользователя отклоняет как `invalid user` и не выпускает новый токен (`SM/SecurityManagerImpl.cpp:831-863`). Автоматического `CloseSession` на пути удаления нет.

#### Что значит для адаптера и поддельного NGP

F11 и X17 должны сохранять uid набора и моделировать новый UUID для пустого `index` или `InvalidIndex`. Нужны тесты повторного id при разных именах и отсутствия перезаписи. F12 должен оставить старый JWT действующим после удаления, но отклонить его продление. X17 не должен считать удаление способом немедленно закрыть чужую сессию.

### 14.3. Н-146. Исход записи пароля

**Короткий ответ: надёжного способа нет.** Без открытого пароля ни чтение, ни `CheckLogin`, ни событие не доказывают, что хэш конкретного пользователя записан. Для ADR-030 исход такой записи остаётся неподтверждённым; успешный `ChangeConfig` нельзя считать успехом пароля.

| Возможная проверка | Что она доказывает |
|---|---|
| Ответ `ChangeConfig` | Только отсутствие общей ошибки вызова. `updatePasswords` получает `res` от `SetPasswordsEx`, но не читает поэлементные `status` (`NBL/SecurityService.cpp:2338-2382`). Статусы формируются и возвращаются внутри SecurityManager (`IS/SecurityManager.cpp:1134-1162`). |
| `ListUsers`, `ListConfig`, `GetRestrictedConfig` | Они возвращают пользователей и политики, но не соль, хэш, время смены или признак пароля (`P/security/SecurityService.proto:311-325`, `P/security/SecurityService.proto:627-643`, `P/security/User.proto:13-46`). |
| `CheckLogin` | Проверяет требования к логину и занятость логина, не пароль (`NBL/SecurityService.cpp:3155-3200`). |
| `CheckPassword` | Требует открытый пароль и проверяет его по истории старых значений через `MatchOldPassword`; это не подтверждение записи (`NBL/SecurityService.cpp:3203-3262`, `IS/SecurityManager.cpp:1296-1305`). |
| Пробный вход | Тоже требует открытый пароль и меняет наблюдаемое состояние: неудачный вход увеличивает счётчик и может заблокировать пользователя (`IS/SecurityManager.cpp:891-953`, `SM/SecurityManagerImpl.cpp:1630-1674`). Как штатная проверка не подходит. |
| `SharedConfigChangedEvent` для `security/ShadowPasswdBackend.0` | Событие содержит только имя пакета, действие и `etag` (`P/events/Events.proto:2114-2140`). Оно может косвенно показать фиксацию пакета, но не пользователя и не итог каждого `setPassword`. Тип 80 строго локален для `DomainNotifier` (`NBL/DomainNotificationService.cpp:38-69`). |
| Аудит | Событие формируется без чтения `res`, поэтому не доказывает успех (`NBL/SecurityService.cpp:2374-2382`). Парольные значения из аудита читать нельзя по П-32-5. |

При повторе пароля `setPassword` возвращает `SPRRepeat` и не заменяет запись пользователя, после чего декоратор всё равно вызывает `WriteConfig` (`SM/ShadowAuthBackend.cpp:548-615`, `SM/PersistenceBackendDecorator.cpp:98-105`). В пакете из нескольких паролей часть может получить `SPRRepeat`, а часть — `SPOk` (`SM/ShadowAuthBackend.cpp:308-315`). Поэтому даже событие `CHANGED` пакета не доказывает успех всех элементов. Отсутствие события также не различает no-op, отказ и потерю доставки.

**Вывод для ADR-030.** Отдельной проверки, после которой можно вернуть «пароль записан», нет. Бакенд может перечитать основной снимок, убедиться в существовании пользователя, наблюдать новый `etag` пакета на локальном узле и сохранить собственное намерение смены пароля. Это лишь косвенные признаки. При неизвестном или неподтверждённом исходе нельзя выдавать подтверждённый `hasPassword/passwordByAdmin` как факт NGP; протокол должен явно сохранить неопределённость вместо повторной записи вслепую.

#### Что значит для адаптера и поддельного NGP

N8 не сможет вернуть поэлементный исход из существующего `ChangeConfig`: такого поля нет в `ChangeConfigResponse` (`P/security/SecurityService.proto:423-425`). F11 должен уметь вернуть RPC OK при `SPRRepeat`, записать только успешные элементы и отдельно управлять событием пакета. Тест ADR-030 не должен превращать событие `CHANGED` в доказательство смены пароля конкретного пользователя.

### 14.4. Н-147. Политика и блокировка

**Короткий ответ: частично.** У большинства полей есть одноимённые данные, но у сложности пароля и единого входа другая семантика. Настраиваемых требований к логину, `privacyMask` и публичной версии нет. Бессрочная блокировка использует `enabled=false` и неотличима от ручного отключения.

#### Таблица `AccessPolicy`

| Поле контракта | Поле NGP, чтение и запись | Единицы, значения и границы |
|---|---|---|
| `version` | **Нет источника** | `GetPoliciesResponse` содержит политики, фильтры и режимы целостности, но не ревизию (`P/security/SecurityService.proto:374-384`). `If-Match` и версию ведёт бакенд. |
| `pwdMinLength` | `PasswordPolicy.minimum_password_length`; `modified_pwd_policy` | Символы; контракт 8…20 (`C/api/openapi.json:20932-20937`). NGP сравнивает длину строки с этим числом (`NBL/SecurityService.cpp:112-123`). |
| `pwdComplexity` | `complexity_requirements` | Формально `none/password/userAndPassword → NONE/PASSWORD/LOGIN_AND_PASSWORD` (`P/security/Policies.proto:40-48`, `NBL/SecurityService.cpp:1264-1285`). **Семантика не совпадает:** `PASSWORD` требует 2 правила из четырёх при длине ≥10 и 3 при меньшей, а не просто букву и цифру (`NBL/SecurityService.cpp:72-123`). `LOGIN_AND_PASSWORD` добавляет фиксированные проверки логина, но не проверку «пароль не содержит логин» (`NBL/SecurityService.cpp:309-365`). |
| `pwdHistory` | `password_history_count` | Число прежних паролей; контракт 0…24, 0 отключает проверку (`C/api/openapi.json:20949-20954`). NGP передаёт значение в проверку истории (`IS/SecurityManager.cpp:1128-1159`). |
| `pwdage` | `maximum_password_age_days` | Сутки; 0 — без срока (`P/security/Policies.proto:12-16`). При проверке NGP переводит сутки в секунды (`IS/SecurityManager.cpp:924-944`). |
| `lockAfterFails` | `maximum_failed_logon_attempts` | Число подряд неверных входов; 0 отключает блокировку (`SM/SecurityManagerImpl.cpp:1630-1646`). Контрактный диапазон 0…999 NGP не проверяет. |
| `lockMinutes` | `account_lockout_duration_minutes` | Минуты; >0 задаёт срок, 0 выключает пользователя бессрочно (`SM/SecurityManagerImpl.cpp:1650-1661`). Контрактный диапазон 0…99999 NGP не проверяет. |
| `singleLogon` | `forbid_multiple_user_sessions` | **Поведение отличается:** NGP отклоняет новый вход при уже существующей сессии, а контракт требует закрыть прежний сеанс (`SM/SecurityManagerImpl.cpp:1818-1868`, `C/api/openapi.json:20976-20979`). |
| `rememberMe` | `allow_remember_me_feature` | Булево wrapper-поле; при записи отсутствующее значение копируется из старой политики (`NBL/SecurityService.cpp:1320-1345`). |
| `clientIpAllow` | `ip_filters`; `modified_ip_filters`, не `trusted_ip_list` | Массив IPv4 + длина префикса. Пустой список разрешает все адреса; непустой пропускает совпавший диапазон (`SM/SecurityManagerImpl.cpp:933-968`). Бакенд должен сохранить контрактные 1…32 и проверку повторов: таких проверок в конвертере нет (`SM/ChangeSetConverter.h:1182-1200`). |
| `privacyMask` | **Нет в `GetPolicies` и `SecurityService.ChangeConfig`** | В `PasswordPolicy` и IP-фильтрах такого поля нет (`P/security/Policies.proto:8-54`, `:80-103`). Это не источник для синхронизации со свойством домена из контракта. |
| `loginMinLength` | **Нет настраиваемого поля** | Только фиксированные 6 символов при `LOGIN_AND_PASSWORD` (`NBL/SecurityService.cpp:309-326`). |
| `loginMinDigits` | **Нет настраиваемого поля** | Только фиксированные 2 цифры при `LOGIN_AND_PASSWORD` (`NBL/SecurityService.cpp:313-332`). |
| `loginNotRoleName` | **Нет источника** | `CheckLogins` проверяет длину, алфавит и цифры, но не имена ролей (`NBL/SecurityService.cpp:309-334`). |

`modified_pwd_policy` и оба списка фильтров принимают только `MM_OVERWRITE_DATA` и заменяют массив целиком (`SM/ChangeSetConverter.h:1155-1222`). Это не merge отдельных scalar-полей: адаптер должен прочитать и вернуть полную `PasswordPolicy`, включая `guid`, `policy_name` и остальные значения. Диапазоны из схемы контракта проверяет бакенд до записи; путь NGP копирует числа без таких ограничений (`NBL/SecurityService.cpp:1288-1317`).

#### Чтение и снятие блокировки

`ListUsers` возвращает `User.locked_till` (`P/security/SecurityService.proto:340-355`, `P/security/User.proto:30-35`). Внутри NGP хранит Unix-секунды UTC; наружу NativeBL отдаёт Boost ISO-строку вида `20261206T123456`, а пустое значение соответствует нулю (`NBL/SecurityService.cpp:425-449`, `NBL/SecurityService.cpp:586-615`). Адаптер должен преобразовать её в RFC 3339 для `lockedUntil`.

Пользователь считается заблокированным при `enabled=false` или будущем `lockedTill`; прошедший срок не блокирует (`SM/SecurityManagerImpl.cpp:1571-1580`). Для временной блокировки бакенд отправляет `ChangeConfig.modified_users` с пустым `locked_till`. Запись пользователя заменяется целиком, поэтому надо вернуть все свежие поля, а не только `index` и `locked_till` (`SM/ChangeSetConverter.h:742-814`).

При `lockMinutes=0` NGP ставит `enabled=false` и `lockedTill=0`; ручное отключение имеет то же представление (`SM/SecurityManagerImpl.cpp:1650-1661`, `NBL/SecurityService.cpp:1204-1235`). Отдельного признака «заблокирован навсегда» нет. Поэтому нельзя по снимку отличить такую блокировку от решения администратора и нельзя обоснованно проецировать каждый `enabled=false` в контрактное `9999-12-31T23:59:59Z` (`C/api/openapi.json:9883-9889`). Явный unlock может вернуть `enabled=true`, но этим он способен включить и вручную выключенного пользователя.

Очистка `locked_till` или возврат `enabled` не сбрасывает внутренний счётчик неверных входов: он обнуляется при успешном входе, а в пути `ChangeConfig` такой операции нет (`SM/SecurityManagerImpl.cpp:1638-1642`, `SM/SecurityManagerImpl.cpp:1726-1738`). После разблокировки очередной неверный вход может сразу превысить прежний порог.

#### Что значит для адаптера и поддельного NGP

N8 должен читать и писать полную политику и полного пользователя. X16 проверяет диапазоны, дубли CIDR, If-Match и no-op сам. Поля без источника получают `NOT_SUPPORTED`; несовпадение сложности и `singleLogon` нельзя скрыть простым переименованием enum. F11 должен воспроизводить полную замену политики, временную и постоянную блокировку, а также невозможность различить последнюю с ручным `enabled=false`.

### 14.5. Н-148. Порядок прав

**Короткий ответ: частично.** Один `SetObjectPermissions` принимает несколько ролей и атомарно пишет их в пакеты одного узла. Другой узел может видеть промежуточное состояние между любыми отдельными RPC. Порядок «снять, затем дать» обязателен, но без подтверждения на узлах не исключает временное повышение всего домена.

`SetObjectPermissionsRequest.role_to_permissions` — карта `role_id → ObjectsPermissions` (`P/security/SecurityService.proto:501-506`). Входной узел сохраняет все роли при разбиении по объектам (`NBL/SecurityService.cpp:1632-1652`), а целевой узел применяет их к одному набору пакетов и делает один `Commit` (`NBL/SecurityService.cpp:4450-4480`). Значит, снятие у роли A и выдача роли B возможны одним вызовом. Между узлами общей атомарности по-прежнему нет.

`UNSPECIFIED` в объектной карте не означает `FORBID`: при сериализации такое значение не находит UUID операции и исчезает из ACL (`NBL/PermissionsIO.cpp:516-537`, `NBL/PermissionsIO.cpp:617-650`). После удаления исключения применяются папка и права по умолчанию (`NBL/PermissionsChecker.cpp:1506-1539`). Поэтому классифицировать «понижение» надо по эффективному уровню до/после с учётом наследования, а не по удалению записи.

Промежуточное состояние возможно в обоих случаях:

* `SetGroupsPermissions` фиксирует общие пакеты папок, а `SetObjectPermissions` — локальные пакеты на узлах (`NBL/SecurityService.cpp:2576-2605`, `NBL/SecurityService.cpp:4474-4487`);
* `ChangeConfig` фиксирует `SecurityManager.0`, а `Set*Permissions` вызываются после него и меняют другие пакеты (`NBL/SecurityService.cpp:3949-3964`, `NBL/SecurityService.cpp:3967-4005`);
* `PermissionChecker` на каждом узле обновляет локальные и общие ACL по подпискам независимо (`NBL/PermissionsChecker.cpp:554-573`, `NBL/PermissionsChecker.cpp:1224-1242`). `ForceSyncConfigSnapshot` после записи синхронизирует узел писателя, но не ждёт остальные (`NBL/SecurityService.cpp:3962-3964`, `NBL/ConfigSnapshot.cpp:380-388`).

**Порядок для ADR-030.** Бакенд должен разделить пакет на две фазы:

1. Сначала записать все снятия назначений, удаления и эффективные понижения прав во всех затронутых хранилищах и на всех узлах. Новую роль можно создать без назначений. Если назначение роли растёт после её прав, назначение откладывается.
2. Только после завершения первой фазы записывать повышения `global`, папок, макросов и объектов, затем новые назначения ролей.

Для строгого отсутствия повышения на другом узле между фазами нужно подтвердить там фактические понижения контрольным чтением. Ответ первого RPC подтверждает фиксацию, но не момент обновления чужого ACL-кэша. Если протокол не ждёт такого подтверждения, он лишь уменьшает окно и не доказывает отсутствие повышения. Это ограничение надо явно оставить в ADR-030 вместо безусловного утверждения «порядок исключает повышение». Даже после всех фиксаций старый JWT сохраняет прежние назначения до продления или истечения (раздел 5 выше).

#### Что значит для адаптера и поддельного NGP

N8 должен передавать много ролевой `role_to_permissions` и не подменять `UNSPECIFIED` запретом. X15 строит фазы по эффективной разнице и разделяет `ChangeConfig`, если один такой вызов смешивает снятия и новые назначения. F11/F12 должны позволить остановиться между фазами, применить объектные права только на одном узле и наблюдать промежуточный снимок на другом.

### 14.6. Проверить на стенде

1. **П-С-105. Модель роли и features.** Прочитать встроенную роль по фиксированному UUID и роль с отдельным `UNRESTRICTED_ACCESS_YES`; проверить расписание UUID ↔ код, разные роли `supervisor/export_supervisor` и наследование `spk/sens/relay/pos`. Отдельно проверить лимиты сессий 0, 1 и `INT32_MAX` на втором входе.
2. **П-С-106. uid и удаление.** Создать роль и пользователя с заданными UUID, повторить id при другом имени и проверить отсутствие перезаписи. Удалить чужого пользователя с активной сессией, проверить RPC удалённого пользователя до истечения и отказ `RenewSession2`; собственную учётку и системный аккаунт не трогать.
3. **П-С-107. Исход пароля.** На отдельных пользователях сравнить успешную смену, `SPRRepeat` и смешанный пакет: ответ `ChangeConfig`, локальные тип 80 с именем/`etag`, фактические записи только через разрешённую пробу владельца. Пароли, производные и аудит в отчёт не писать; проверить, что событие не различает пользователей.
4. **П-С-108. Политика.** Проверить полную замену `PasswordPolicy` и IP-фильтров, сохранение `guid/name`, границы контракта, фактические правила `PASSWORD` и `LOGIN_AND_PASSWORD`, отказ второго входа при `forbid_multiple_user_sessions` и пустой/непустой `ip_filters`.
5. **П-С-109. Блокировка.** Сравнить временную блокировку, постоянную при `lockMinutes=0` и ручное отключение в `ListUsers`. Снять их полным `modified_users`, проверить RFC-преобразование срока, повторный no-op и повторную блокировку после одного неверного входа из-за сохранённого счётчика.
6. **П-С-110. Порядок прав.** Выполнить много ролевой `SetObjectPermissions` со снятием и выдачей, затем раздельные фазы «снять/дать» на двух узлах. На соседнем узле читать права между `SetGroupsPermissions` и `SetObjectPermissions`, а также между `ChangeConfig` и `Set*Permissions`; проверить, видно ли понижение до следующей фазы только после контрольного чтения.

### 14.7. Итог для планировщика дополнения

| Задача | Что меняется по Н-144…Н-148 |
|---|---|
| **F11** | Хранить заданные/генерируемые UUID, фиксированный id администратора, оба поля супервизора и полные политики. Повторный id — ошибка без перезаписи. Моделировать две фиксации, `SPRRepeat` при RPC OK, полную замену политики и `locked_till/enabled`. |
| **F12** | Отдельные ACL только для перечисленных классов; `spk/sens/relay/pos` наследуют камеру. Добавить эффективное объединение ролей, права unrestricted, удаление пользователя со старым JWT и остановку между фазами прав. |
| **N8** | Добавить отображения enum, расписание «код ↔ UUID», полные `User`/`PasswordPolicy`, много ролевой `SetObjectPermissions`. Не обещать поэлементный исход пароля: RPC его не отдаёт. Для `accessSessions` нужен отдельный адаптер нуля. |
| **X14** | Использовать таблицы 14.1. `unr` определяется фиксированным UUID. Явно обнаруживать разных супервизоров и чужие unrestricted-роли; не выдумывать независимые ACL для четырёх классов. Объявления features — по условиям таблицы. |
| **X15 / R10** | Надёжной проверки пароля нет: сохранять неопределённость, не повторять вслепую и не принимать тип 80 за доказательство по пользователю. Разделить снятия и выдачи, назначения с ростом прав писать последними. Без контрольного чтения на узлах убрать безусловное обещание отсутствия повышения. |
| **X16** | Проецировать только реальные поля, проверять контрактные диапазоны и полную замену. Отдельно решить несовпадение `pwdComplexity` и `singleLogon`. Unlock пишет полного пользователя; бессрочную блокировку нельзя отличить от ручного `enabled=false`, счётчик ошибок unlock не сбрасывает. |
| **X17** | Сохранять uid набора через `added_*`, перед записью проверять занятость id и имени, после неизвестного исхода перечитывать. Не полагаться на удаление пользователя как на разрыв его активной сессии. |

### 14.8. Открытые вопросы дополнения

- **П-32-7 (планировщик).** Выбрать поведение `getAccess` для существующей роли NGP с разными `supervisor` и `export_supervisor`, а также для невстроенной роли с `UNRESTRICTED_ACCESS_YES`. Одним `Role.supervision.roleId` и булевым `unr` эти состояния не выразить без потери различия.
- **П-32-8 (планировщик и владелец контракта).** Решить, допустимы ли адаптерные правила `accessSessions: 0 ↔ INT32_MAX` и как сообщать ограничения NGP для `pwdComplexity`, `singleLogon` и постоянной блокировки. Прямое копирование значений меняет смысл контракта.

## 17. Н-149…Н-152. Застревание SecurityManager после записи глобальных прав

Раздел отвечает на вопросы приёмки 3.2, находки ПС-1 (Г-11), для сброса стенда и повторов `applyAccess`. Стендовые строки журнала взяты из brief; полный журнал исследователь не читал и пробы не запускал.

### 17.1. Н-149. Почему SecurityManager остаётся на старой ревизии

**Короткий ответ: частично.** Код подтверждает два независимых кэша и гонку, после которой сохранённая SecurityManager ревизия может отличаться от ревизии в `ConfigSnapshot`. Он также объясняет `Schedule` без `Loading`: событие только сбрасывает ленивый кэш, а загрузка ждёт следующего чтения. Точное чередование потоков ПС-1 по выдержке не доказано.

#### Путь от `Global Permissions update.` до событий

1. `SetGlobalPermissions` копирует пакет из `GlobalPermCache`, меняет только `Meta.AccessControlList` и передаёт его в `saveConfig` с комментарием `Global Permissions update.` (`NBL/SecurityService.cpp:2392-2439`). Версию этого пакета NativeBL получает из своей подписки `GlobalPermCache`, а не из `SecurityManager::m_config` (`NBL/SecurityService.cpp:1470-1517`).
2. `saveConfig` вызывает `ConfigRepo.Commit` (`NBL/SecurityService.cpp:385-405`). `ConfigRepo` сериализует коммиты через `m_commitMutex`, а `ConfigSnapshot::Commit` сначала пишет в хранилище, затем вызывает `ApplyLocalCommit` (`IS/ConfigRepo.cpp:645-679`, `IS/ConfigSnapshot.cpp:302-318`).
3. И локальное эхо, и watch вызывают слушателя `OnSnapshotChanged`; он создаёт `SConfigChangedEvent` с именем пакета и его ревизией (`IS/ConfigSnapshot.cpp:508-510`, `IS/ConfigSnapshot.cpp:629-630`, `IS/ConfigRepo.cpp:807-857`). События, пришедшие во время коммита, задерживаются до выхода из него (`IS/ConfigRepo.cpp:156-173`). Поэтому два `Schedule` могут быть двумя уведомлениями об одной записи: локальным эхом и watch.
4. SecurityManager подписан на `security/SecurityManager.0` (`SM/SecurityManagerImpl.cpp:770-772`). Обработчик события очищает ACL, ставит асинхронную загрузку ACL и сбрасывает `m_config` (`SM/SecurityManagerImpl.cpp:2312-2336`). Строка `Loading SecurityManager config revision` находится не здесь, а в `LoadConfiguration` (`SM/SecurityManagerImpl.cpp:1226-1267`). `m_config` — `CLazyPtr`: после `Reset` загрузчик вызывает только следующий `Get` (`CH/LazyObjref.h:143-170`, `SM/SecurityManagerImpl.cpp:617-618`).

Следовательно, второе `Schedule ACL update after clear` без `Loading …` — штатный признак того, что после сброса ещё не было обращения к конфигурации. Асинхронная загрузка ACL сама по себе `m_config` не читает: она проверяет и загружает только ACL (`SM/SecurityManagerImpl.cpp:2485-2516`).

#### Гонка локального эха и watch

Consul-бэкенд обновляет индекс подписки до возврата из `Commit`, а результат для локального эха помечает `complete=false` (`IS/ConfigBackendConsul.cpp:130-174`). Если watch успел принести пакет до `ApplyLocalCommit`, эхо попадает в ветку «ключ уже есть» и склеивает ревизию с ревизией из запроса (`IS/ConfigSnapshot.cpp:470-497`). Для `SetGlobalPermissions` запрос меняет только `meta`, поэтому `MergePacket` заменяет вторую позицию ревизии старым значением из запроса (`IS/ConfigCodec.cpp:325-343`). Свежесть локального эха не проверяется; проверка `IsStaleRevision` есть только у применения снимка из хранилища (`IS/ConfigSnapshot.cpp:575-623`).

Это доказанный кодом способ оставить в `ConfigSnapshot` прежний `meta`-индекс после успешного коммита. Он совпадает с журналом ПС-1: после `Global Permissions update.` чтение ещё печатает прежний B. Но журнал не показывает содержимое `m_config` и `ConfigSnapshot` на каждом шаге, поэтому конкретное чередование двух потоков остаётся гипотезой.

Отдельно нужна проверка полного журнала. После `securityManagerConfigChanged` следующий `SetConfig` вызывает `GetConfiguration`, который делает `CheckEvents` и `m_config.Get` (`SM/SecurityManagerImpl.cpp:995-1004`, `SM/SecurityManagerImpl.cpp:1270-1277`). Если кэш был сброшен, должна быть попытка `LoadConfiguration`. Если в полном журнале перед первым `XCurrentStateChanged` нет ни `Loading …`, ни `Can't find security manager configuration`, одной выдержки недостаточно для объяснения этого участка.

#### Что означает `A.B.0.0.A`

Это ревизия **одного пакета** `security/SecurityManager.0`, а не двух пакетов. На Consul пять позиций означают `main.meta.offers.meta_offers.secrets` (`IS/ConfigCodec.cpp:21-37`). Поэтому:

* A — `ModifyIndex` частей `main.conf` и `secrets.conf`;
* B — `ModifyIndex` части `meta.conf`;
* нули относятся к отсутствующим `offers` и `meta_offers`.

Равенство первой и пятой позиций ожидаемо после `SetConfig`: конвертер пишет `CONF_MAIN | CONF_SECRETS` одним пакетом (`SM/ChangeSetConverter.h:1275-1285`). `SetGlobalPermissions` меняет только `meta`, поэтому после него меняется B, а A сохраняется (`NBL/SecurityService.cpp:2409-2438`, `IS/ConfigCodec.cpp:152-169`, `IS/ConfigCodec.cpp:192-198`).

### 17.2. Н-150. Источник версии и повтор записи

**Короткий ответ: да, ошибка `ChangeConfig` сразу уходит наружу.** Версию даёт ленивая конфигурация SecurityManager. Ни обёртка InfraServer, ни `SecurityService.ChangeConfig` не повторяют `SetConfig` после `XCurrentStateChanged`.

Цепочка версии такова:

1. `LoadConfiguration` читает `main` через `m_sharedRepo->GetConfigPart` и сохраняет `packet.Version.Id` в `IConfiguration` (`SM/SecurityManagerImpl.cpp:1226-1267`, `SM/ConfigurationImpl.cpp:826-834`).
2. `SaveConfiguration` копирует результат `GetConfiguration` и отдаёт его конвертеру (`SM/SecurityManagerImpl.cpp:1270-1277`). Конвертер всегда создаёт один пакет и копирует в него `current_security_config.Revision()` (`SM/ChangeSetConverter.h:1275-1285`).
3. `BuildCommitRequest` копирует ревизии кэша `ConfigSnapshot` и сравнивает **всю строку** `packet.Version.Id` с ревизией того же пакета. Несовпадение даёт `XCurrentStateChanged` до обращения к хранилищу (`IS/ConfigSnapshot.cpp:377-419`).
4. Если эта проверка прошла, Consul выполняет CAS отдельно для каждой части с `ModifyIndex` из ревизии (`IS/ConfigCodec.cpp:145-169`, `IS/ConfigBackendConsul.cpp:60-79`). Конфликт хранилища тоже превращается в `XCurrentStateChanged` (`IS/ConfigRepo.cpp:680-697`). По одному исключению эти две причины не различить.

`CSecurityManagerImpl::SetConfig` только журналирует и повторно бросает исключение (`IS/SecurityManager.cpp:607-628`). `ChangeConfigHandler` вызывает его один раз; `ForceSyncConfigSnapshot` стоит уже после успешного завершения (`NBL/SecurityService.cpp:3893-3964`). `SafeWaitExec` превращает CORBA-исключение в gRPC `INTERNAL Operation failed` (`BC/SafeWaitAsyncExec.h:29-60`). Цикл на 15 попыток из `NBL/ConfigurationService.cpp:2017-2058` принадлежит `ChangeConfig` устройств и не вызывается из `SecurityService`.

У `SetGlobalPermissions` другой путь: `saveConfig` ловит `XCurrentStateChanged`, а вызывающий цикл делает до десяти попыток со случайной паузой 1…2000 мс (`NBL/SecurityService.cpp:377-405`, `NBL/SecurityService.cpp:2392-2453`). Этот повтор нельзя переносить на `SecurityService.ChangeConfig` как уже существующее поведение.

### 17.3. Н-151. Какой RPC может перечитать конфигурацию

**Короткий ответ: частично.** Несколько RPC вызывают ленивую загрузку, но ни один публичный RPC не доказан как принудительное и безопасное обновление обоих кэшей. Простой безопасный кандидат для пробы — `GetPolicies` или `ListRoles`, потому что они не пишут конфигурацию. Оба при загрузке читают полный `main`; более дешёвый из них без замера не выбрать. Чтение помогает только когда событие уже сбросило `m_config`.

| RPC | Перечитывает ли SecurityManager версии | Чем подтверждено и чего вызов не делает |
|---|---|---|
| `SetGlobalPermissions`, есть изменение | **До записи — да; после записи — не обязательно.** | Перед коммитом вызывает `sm->GetConfig` для аудита (`NBL/SecurityService.cpp:2429-2441`). Событие записи позже сбрасывает `m_config`; следующего чтения в обработчике нет. |
| `SetGlobalPermissions`, no-op | **Нет.** | При равном ACL функция возвращается до `sm->GetConfig` и до коммита (`NBL/SecurityService.cpp:2411-2423`). Общий `ForceSyncConfigSnapshot` обновляет кэш NativeBL, но не `m_config` (`NBL/SecurityService.cpp:3994-4005`, `NBL/ConfigSnapshot.cpp:278-343`). |
| `SetGroupsPermissions`, включая no-op | **Вызывает `GetConfig`, но только лениво.** | `oldConfig` читается до цикла (`NBL/SecurityService.cpp:2612-2616`). При неизменном ACL пакет не попадает в change set (`NBL/PermissionsIO.cpp:1085-1103`). Запись идёт в пакеты папок, не в `SecurityManager.0` (`NBL/SecurityService.cpp:2576-2605`). |
| `SetObjectPermissions` | **На целевом узле вызывает `GetConfig`; снимок общего репозитория не обновляет.** | Для объектов локального узла чтение есть (`NBL/SecurityService.cpp:4405-4414`). Запись идёт в локальный репозиторий, `ForceSyncConfigSnapshot` не вызывается (`NBL/SecurityService.cpp:4448-4487`). |
| `SecurityService.ChangeConfig` | **Да, но это не восстановительный повтор.** | Сначала читает `oldConfig`, затем `SetConfig` снова берёт конфигурацию (`NBL/SecurityService.cpp:3893-3956`, `SM/SecurityManagerImpl.cpp:1270-1276`). При конфликте повтора нет. |
| `ListRoles` | **Только если `m_config` сброшен.** | `GetRoles` вызывает `GetConfiguration` (`IS/SecurityManager.cpp:631-647`, `SM/SecurityManagerImpl.cpp:995-1000`). Отдельного `Reset` или `Reload` нет. |
| `GetPolicies` | **Только если `m_config` сброшен.** | `GetPolicies` вызывает `GetConfiguration` (`IS/SecurityManager.cpp:748-760`). Это read-only кандидат для пробы. |
| `ListConfig` | **Так же, только лениво.** | Обработчик вызывает `sm->GetConfig` (`NBL/SecurityService.cpp:3403-3407`). Дополнительного сброса нет. |
| `GetRestrictedConfig` | **Так же, только лениво.** | Обработчик вызывает `sm->GetConfig` (`NBL/SecurityService.cpp:3827-3835`). Дополнительного сброса нет. |
| `ListGlobalPermissions` | **Нет.** | Обработчик читает только `GlobalPermCache` (`NBL/SecurityService.cpp:3967-3991`). |
| `ListUserGlobalPermissions` | **Нет.** | Обработчик читает только `GlobalPermCache` (`NBL/SecurityService.cpp:4008-4031`). |

`ForceSyncConfigSnapshot` не решает задачу сам по себе. Он вызывает `GetChangedConfig` у репозитория, а тот читает уже существующий `ConfigSnapshot` (`NBL/ConfigSnapshot.cpp:278-325`, `IS/ConfigRepo.cpp:494-508`). Публичного RPC, который вызывал бы `ConfigSnapshot::Reload` для общего репозитория и затем `m_config.Reset`, не найдено.

Пустой по полям или неизменный `SecurityService.ChangeConfig` не является no-op на уровне коммита. Конвертер всё равно создаёт пакет с полной конфигурацией (`SM/ChangeSetConverter.h:1139-1149`, `SM/ChangeSetConverter.h:1275-1285`), поэтому проверка «пустой change set» его не отбрасывает (`IS/ConfigSnapshot.cpp:377-382`). На Consul такая запись ставит те же значения через CAS (`IS/ConfigBackendConsul.cpp:60-79`, `IS/ConfigBackendConsul.cpp:130-140`). Но при устаревшей ревизии она отклоняется до хранилища, поэтому не может вывести узел из уже застрявшего состояния.

### 17.4. Н-152. Самовосстановление без перезапуска

**Короткий ответ: частично.** Следующее событие `SecurityManager.0` или переподключение канала событий может сбросить кэш без перезапуска. Самостоятельного таймера восстановления и верхней границы ожидания нет.

* Новое событие вызывает `securityManagerConfigChanged` и `m_config.Reset` (`SM/EventConsumerSink.cpp:42-60`, `SM/SecurityManagerImpl.cpp:2312-2334`). Следующее чтение загрузит версию из снимка репозитория.
* Переподключение канала тоже сбрасывает `m_config` (`SM/SecurityManagerImpl.cpp:1092-1120`, `SM/SecurityManagerImpl.cpp:1153-1167`). Это реакция на reconnect, а не периодическая операция.
* Смена состояния узла сбрасывает конфигурацию при следующем `CheckEvents` (`SM/SecurityManagerImpl.cpp:1217-1223`). Публичного RPC для такого сброса не найдено.
* Таймер 500 мс в `ChargeAsyncACLLoaderTimer` только очищает признак уведомления пользователя после загрузки ACL (`SM/SecurityManagerImpl.cpp:2164-2181`). Он не читает и не сбрасывает `m_config`.
* Пятисекундный повтор в `NativeBL::ConfigSnapshot` относится к ошибке загрузки списка изменений NativeBL (`NBL/ConfigSnapshot.cpp:204-254`). Он не является таймером SecurityManager и не исправляет расхождение без нового изменения.

Если застревание вызвано эхом старой ревизии, watch продолжает ждать следующий индекс (`IS/ConfigBackendConsul.cpp:271-326`). Новая запись в общий репозиторий может дать свежий снимок, но код не обещает такую запись и срок её прихода. Поэтому «подождать N секунд» не является доказанным восстановлением.

### 17.5. Проверить на стенде

1. **П-С-113. Ленивое чтение и полный журнал.** После воспроизведения `XCurrentStateChanged` вызвать `GetPolicies`, затем повторить тот же `ChangeConfig`. Сохранить все строки `Schedule`, `Loading`, `Can't find security manager configuration`, `SetConfig failed` без фильтра. Если `GetPolicies` печатает `Loading` с новым B и повтор проходит, достаточно ленивого чтения. Если `Loading` нет, а ошибка повторяется, чтение не сбросило устаревший кэш.
2. **П-С-114. No-op вызовы.** После нового воспроизведения вызвать `SetGlobalPermissions` с неизменным ACL и повторить `ChangeConfig`; затем в другом застревании так же проверить no-op `SetGroupsPermissions`. У первого не должно быть нового коммита `Global Permissions update.`; у второго не должно быть `Groups Permissions update.`, но возможно `Loading`. По этим строкам отличить чтение от записи.
3. **П-С-115. Реальная запись как толчок.** Только на отдельной пробной роли, не активной у вызывающего, сделать обратимое изменение глобального права, дождаться ответа и вызвать `GetPolicies`. Проверить новый коммит, рост B, `Schedule` и последующий `Loading` с новым B, затем повторить `ChangeConfig` и вернуть право. Это проверка механизма, а не предложение менять права в боевом восстановлении.
4. **П-С-116. Ожидание.** После застревания не вызывать RPC безопасности и не перезапускать узел. Через 5 секунд проверить, что в журнале нет самопроизвольного `Loading`; через 60 секунд один раз вызвать `GetPolicies`, а затем повторить `ChangeConfig`. Раннее чтение не должно менять проверяемое состояние. Сохранение ошибки покажет отсутствие самовосстановления на этом интервале; код итогового срока не задаёт.

**Проверено на стенде (2026-12-07, Claude; проба `tests/stand/probe/p32.go`, фазы `stuck` и `unstick`; итог — `docs/dev-notes/приёмка-3.2-находки.md`, раздел «ПС-1», «Проба на стенде»).**

* **П-С-113 — чтение не помогает.** На застрявшем узле `ListRoles` и `ListGlobalPermissions`, затем `ChangeConfig` — снова `Internal`. По таблице 17.3 `ListRoles` и `GetPolicies` читают `m_config` одинаково лениво; `GetPolicies` отдельно не проверялся.
* **П-С-114 — пустой вызов не помогает.** `SetGlobalPermissions` с пустым набором коммита не дал (в журнале InfraServer строки нет), `ChangeConfig` — `Internal`. No-op `SetGroupsPermissions` не проверялся.
* **П-С-115 — реальная запись в пакет прав снимает застревание.** `SetGlobalPermissions` роли набора `80000002-…` с правами, прочитанными `ListGlobalPermissions`, дал коммит «Global Permissions update.» (21:25:14.598). Значит, после `MergeUpdate` ACL отличался от сохранённого, хотя значения прав — те же (при равном ACL коммита нет, `NBL/SecurityService.cpp:2411-2423`). Следующий `ChangeConfig` прошёл (21:25:14.645). Роль — не пробная: её права на стенде переписаны теми же значениями, следующий сброс стенда пишет их заново.
* **П-С-116 не ставился.** Застревание держалось 33 с между пробами (21:24:08 → 21:24:41) и 21 с в прогоне приёмки без выхода, но без чтений его не мерили.
* **Временный отказ.** `ChangeConfig` через 0–50 мс после записи прав получил `Internal`, повтор через 90 мс прошёл (`.run/ps32/probe-stuck.log`). Это отдельный от застревания случай: перечитывание с новым B пришло через 1 мс после отказа.
* **Стойкое застревание воспроизводится без бакенда.** Его дало удаление пробной роли (коммит `SetConfig`, меняющий и `meta`): «Schedule» в 21:24:08.166 и 21:24:08.178, «Loading» — только после первого, со старым B.

### 17.6. Итог для планировщика

| Место | Что меняется по Н-149…Н-152 |
|---|---|
| Проба ПС-1 | Сначала выполнить П-С-113…116. Не выбирать «толчок» только по наличию `ForceSyncConfigSnapshot`: он не перечитывает Consul и не сбрасывает SecurityManager. |
| Сброс и `applyAccess` | При `INTERNAL` от `ChangeConfig` сначала перечитать модель и определить, применилась ли запись. gRPC не раскрывает `XCurrentStateChanged`, поэтому общий `INTERNAL` не доказывает отказ до хранилища. Кандидат восстановления — ограниченное read-only ожидание и повтор после подтверждения неприменения; его надо подтвердить П-С-113. |
| Адаптер | Не считать no-op `SetGlobalPermissions` толчком. Не менять реальные права ради восстановления без решения владельца. Для диагностики полезны строки `Loading` и ревизия `A.B.0.0.A`, но публичный ответ не отдаёт эту ревизию. |
| Поддельный NGP | Добавить режим гонки: успешный `SetGlobalPermissions` меняет `meta` в репозитории, а сохранённая SecurityManager ревизия расходится со снимком; следующий `ChangeConfig` отвечает `Internal` до записи. No-op `SetGlobalPermissions` не должен лечить режим. Поведение `GetPolicies`, `ListRoles`, no-op `SetGroupsPermissions` и реальной записи зафиксировать по П-С-113…115. |
| ADR-030 | Сохранить порядок фаз, но не обещать автоматическое восстановление после конфликта. Если read-only повтор не помогает, публичного безопасного принудительного `Reload` код NGP не даёт. |

Сброс уже выполняет `ChangeConfig` и `SetGlobalPermissions` последовательно (`internal/standreset/access_ngp.go:122-173`), а `applyAccess` пишет снимок до глобальных прав (`internal/access/apply_execute.go:40-52`). Значит, последовательность сама по себе не исключает гонку между коммитом, watch и ленивым чтением.

### 17.7. Открытый вопрос дополнения

- **П-32-9 (планировщик и владелец).** Если П-С-113 не подтвердит read-only восстановление, выбрать допустимый исход: оставить ошибку с диагностикой либо разрешить отдельную обратимую запись на пробной роли. Код не даёт безопасного универсального «толчка», а повторять исходный `ChangeConfig` вслепую нельзя.

## 18. Самопроверка

Команда `python3 docs/dev-notes/работа/ngp_answers_p32_audit.py > docs/dev-notes/работа/ngp_answers_p32_audit.out.txt` завершилась с кодом 0. Проверено 178 опорных строк и 280 ссылок-диапазонов, из них 227 уникальных. Расхождений 0. Скрипт отдельно подтвердил 7 непосредственных путей записи, 12 операций в итоге планировщика, следствия для адаптера и поддельного NGP по всем 9 вопросам и 11 стендовых проверок.

Проверено рецензентом: границы общих и локальных репозиториев не смешаны; CAS не назван публичным precondition; аудит не принят за доказательство атомарности; LDAP-группы не приняты за локальные группы пользователей; восстановление по `encoded_password` не представлено общедоступным откатом. Отдельно исправлены два вывода первого чтения: `ChangeConfig` не меняет четыре вида ACL, а `SetGlobalPermissions` не заменяет всю роль, а правит поля.

Раунд 2: исправлены все 10 замечаний. Теперь учтены отказ `encoded_password` при политике по умолчанию, пароли в `ReadEvents`, окно понижения прав до 300 с, отсутствие хранилища у `PutSecrets`, `config_etag`, отсутствие повторов CAS и преждевременный аудит объектных прав, RBAC-смысл `SGroup`, поля роли, общая ревизия `main`/`meta` и расхождение кэша auth backend с репозиторием.

Раунд 3 (Н-144…Н-148): команда выше завершилась с кодом 0. Проверено 303 опорные строки и 413 ссылок-диапазонов, из них 330 уникальных; расхождений 0. Скрипт дополнительно проверил пять новых ответов, пять features, 14 полей `AccessPolicy`, семь строк итога для задач и шесть проверок П-С-105…110. Рецензирование отделило `unr` от `unrestricted_access`, заданный uid от генерации, `UNSPECIFIED` от `FORBID`, событие пакета от исхода пароля и порядок RPC от доменного барьера. Исправлены формулировки о генерации UUID при `InvalidIndex` и таблице кодов расписаний.

Раунд 4 (Н-149…Н-152): команда выше завершилась с кодом 0. Проверено 375 опорных строк и 488 ссылок-диапазонов, из них 385 уникальных; расхождений 0. Скрипт проверил четыре новых ответа, десять RPC в таблице восстановления и четыре проверки П-С-113…116. Рецензирование отделило сброс ленивого кэша от чтения Consul, локальное эхо от watch и доказанный путь от гипотезы о чередовании ПС-1. Первый прогон выявил шесть неточных опор, одну ссылку без сокращения и две объединённые строки RPC; все исправлены. Обновлены сдвинутые ссылки на вопросы Н-144…Н-148 в плане.

## 19. Источники и ревизии

| Репозиторий | Ветка | Коммит | Рабочее дерево |
|---|---|---|---|
| `../ngp.axxon` | `task/PMD-6407_configurator_backend` | `034b26a545` | чистое; совпадает с `proto/ngp/PIN` |
| `../consolem` | `main` | `599fce70` | чистое; совпадает с brief |
| `../server-vms-course` | `main` | `81244832f` | 2034 изменённых пути, не использовался как источник |
| текущий worktree | `kimi/ngp-p32-ps` | `66bd853` | изменяются только разрешённые заметки, аудит и память |

Живой NGP и стенд не запускались. Все ответы основаны на коде указанных коммитов; фактические задержки, отказы и данные установки перечислены в разделах 12, 14.6 и 17.5.
