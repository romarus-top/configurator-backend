# Ответы исследователя NGP к этапу 1.3б: новые возможности контракта (Н-102…Н-112)

Вопросы поставлены brief оркестратора для планировщика этапа 1.3б. Ответы определяют, какие поля и команды можно объявить, что бакенд должен посчитать сам и что должен повторить поддельный NGP. Контрактные ссылки относятся к consolem 0.47.0, коммит `599fce7`; поведение NGP проверено на коммите `034b26a545`.

Сокращения: `P` — `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`, `NBL` — `../ngp.axxon/BL/NativeBL`, `NBC` — `../ngp.axxon/BL/NativeBL.common/include/common`, `IS` — `../ngp.axxon/CIS/InfraServer`, `SM` — `../ngp.axxon/CIS/SecurityManager`, `SMC` — `../ngp.axxon/CIS/SecurityManagerCommon`, `SS` — `../ngp.axxon/mmss/StorageSettings`, `VFS` — `../ngp.axxon/mmss/VideoFileSystem`, `OS` — `../ngp.axxon/mmss/ObjectStorage`, `IO` — `../ngp.axxon/Primitives/ngp_io`, `C` — `../consolem`. Скрипт самопроверки — `docs/dev-notes/работа/ngp_answers_p13b_caps_audit.py`.

Папка консоли соответствует группе NGP. Блочный том NGP хранит записи в файле `.afs` или на разделе; объектный том хранит их в каталоге, SMB-ресурсе или облаке. «Общий репозиторий» ниже означает конфигурацию домена, а не локальный пакет одного узла.

## 0. Краткий вывод

- **Н-102 — частично.** Родителя папки меняет `ChangeGroups.changed_groups_info`; подпапки и члены сохраняются без отдельных вызовов. NGP отклоняет цикл, но не имеет операции переноса между доменами. Откат — повторная смена на прежний `parent`.
- **Н-103 — нет.** Все шесть видов настроек читаются из общего репозитория домена, без признака «создано на узле». `DropNode` меняет билеты членства и не удаляет макросы, раскладки, карты, группы, роли или пользователей. Для `ownConfig` нет источника.
- **Н-104 — да.** Имя узла, выдавшего текущий токен, находится в JWT `iss`; `RenewSession2` на другом узле выпускает токен уже с его именем. Его надо сопоставить с `EnumerateNodes.nodes[].name` и затем с uid сервера в индексе.
- **Н-105 — частично.** Свободное место смонтированного каталога даёт `FileSystemBrowser.GetSpace`. Общей проверки размера при создании нет: block-том доходит до `Expand` и возвращает общий `CONFIG_ERROR_UNKNOWN`, а object-том на файловой системе проверяет место и возвращает общий отказ вместо `NO_SPACE`.
- **Н-106 — да.** Свойство `readonly` записывается и снимается через `ChangeConfig.changed`, читается через `ListUnitsStream` и `GetVolumesState.readonly`. Объектный том монтируется для чтения и сохраняет читателя без писателя.
- **Н-107 — частично.** Готового поиска томов нет. Бакенд может рекурсивно обойти каталог через `ListDirectory` и проверить объектный том через `ProbeVolume`, но block-том проверить нечем. Подключение без форматирования есть через `format=false`; готовых `recordsFrom/recordsTo` нет.
- **Н-108 — частично.** `ListDirectory` перечисляет подпапки SMB-ресурса по учётной записи и узлу. Перечисление общих папок по одному имени сервера NAS не реализовано; `archiveId` бакенд должен сопоставить сам.
- **Н-109 — частично.** Объектные тома поддерживают AES-256-GCM и ключ `aes_key_hex`; состояние ключа видно через `GetVolumesState`. NGP не генерирует ключ для клиента, а `ListUnitsStream` может вернуть сохранённый ключ открытым текстом. Синхронный `keyMismatch` и генерацию ключа делает бакенд.
- **Н-110 — частично.** Сохранение и стирание файлов управляются флагами `remove_file` и `erase_volume_data`; NGP разрешает удалить последний том, поэтому `LAST_VOLUME` целиком проверяет бакенд. При стирании object-хранилища с несколькими томами нужен известный обход дефекта ACR-85002.
- **Н-111 — частично.** Object-том хранит только произвольный `VolumeLabel`, а block-том — UUID контекста и источников; ни один не даёт надёжных `archiveName`, `serverName` и `recordsVisible` после удаления конфигурации. `ListDirectory` не выполняет контрактную нормализацию путей: регистр зависит от файловой системы, `D:` не считается корнем, пустой путь перечисляет локальные диски, несуществующий даёт `FSError.NOT_FOUND`.
- **Н-112 — частично.** Создание `.afs` сразу задаёт логическую длину через `ftruncate`/`SetEndOfFile`, но не гарантирует выделение всех блоков; object-том хранит `MaxVolumeSizeBytes` как квоту и не резервирует место. `GetSpace` при каждом вызове читает целевой узел заново и отличается от суммы квот, которую знает только бакенд.

## 1. Н-102. Перенос папки

**Вопрос brief.** «Как в NGP сменить родителя папки (группы `GroupManager`)? Хранит ли группа ссылку на родителя, и каким RPC её меняют? Переносятся ли подпапки и члены вместе с папкой одним вызовом или каждый отдельно? Отклоняет ли NGP цикл (перенос папки под свою подпапку) и перенос в другой домен, и с каким кодом? Какие события получает подписчик `PullEvents`? Чем вернуть папку на прежнее место при откате операции?»

**Короткий ответ.** Частично. Внутри домена достаточно одного `ChangeGroups`; цикл NGP отклоняет. Междоменного переноса нет, а проверку домена цели должен делать бакенд.

### Доказательства: RPC и связи

- `ChangeGroupsRequest.changed_groups_info` принимает `Group{group_id,name,description,parent}` (`P/groups/GroupManager.proto:17-26`, `P/groups/GroupManager.proto:47-54`). Пустой `parent` означает корневую группу `Default` (`NBL/GroupManager.cpp:419-428`).
- Родитель не является скалярным полем сохранённого `SGroup`: gRPC-обработчик превращает `parent` в отдельную `SRelation{Parent,Child}`. При смене он помечает прежние родительские связи удалёнными и добавляет новую (`NBL/GroupManager.cpp:430-452`). При чтении `Group.parent` заполняется из первой найденной связи (`NBL/GroupsHelper.cpp:27-40`).
- Обработчик меняет только переданную группу и её родительские связи. Он не обходит детей при `changed_groups_info` и не вызывает `SetObjectsMembership`; обход потомков существует только в ветке `removed_groups` (`NBL/GroupManager.cpp:455-473`). Поэтому подпапки сохраняют свои связи с перенесённой папкой, а камеры сохраняют состав групп.

### Доказательства: цикл, домен и отказы

- Для новой связи `CChecker` проверяет оба конца, затем отклоняет самосвязь и случай, когда новый родитель уже является потомком переносимой группы: `rel->Child == rel->Parent || m_snapshot.AreRelatives(rel->Child, rel->Parent)` (`IS/GlobalManager.h:76-89`). Рекурсивная проверка потомков находится в `IS/GlobalSnapshot.h:321-332`.
- `XRecursion` и `XDoesNotExist` доходят через CORBA до `SafeWaitExec`, который отвечает gRPC `INTERNAL` с `Operation failed` (`NBC/SafeWaitAsyncExec.h:29-38`). Машинных кодов `PARENT_MISMATCH` и «другой домен» здесь нет.
- В запросе нет домена или второго подключения. Группы и связи принадлежат общему репозиторию текущего домена (`NBL/GroupsProvider.cpp:105-123`). Несуществующий `parent`, в том числе id папки из другого домена, даёт тот же общий `INTERNAL`, а не перенос между доменами (`IS/GlobalManager.h:81-100`, `NBC/SafeWaitAsyncExec.h:29-38`).
- Недостаток права `FEATURE_ACCESS_DEVICES_SETUP` даёт gRPC `PERMISSION_DENIED` до набора изменений (`NBL/GroupManager.cpp:567-572`).

### Доказательства: события и откат

- Набор содержит изменение пакета группы, удаление старого пакета связи и создание нового. Репозиторий выпускает событие для каждого пакета отдельно (`IS/ConfigRepo.cpp:818-857`), а NativeBL преобразует их в `SharedConfigChangedEvent` с `name`, `action`, `etag` (`NBL/EventTransform.cpp:1750-1776`). Это событие типа 80 (`P/events/Events.proto:78-82`).
- При обычном переносе ожидаются `CHANGED` для группы, `REMOVED` для старой связи и `ADDED` для новой. Событий камер и `GroupMembershipChangedEvent` этот путь не создаёт, потому что членство не меняется (`NBL/GroupManager.cpp:419-452`, `NBL/TopologyProvider.cpp:267-276`).
- Тип 80 строго локален для `DomainNotifier`; код не обещает доставку каждого события подписчику на произвольном узле (`NBL/DomainNotificationService.cpp:44-66`, `NBL/DomainNotificationService.cpp:98-111`).
- Откат использует тот же `ChangeGroups.changed_groups_info` с прежним `parent`. `group_id` папки, её подпапки и члены сохраняются, поэтому пересоздание не требуется (`NBL/GroupManager.cpp:427-452`).

### Что значит для адаптера и поддельного NGP

- Адаптеру нужен вызов `ChangeGroups(changed_groups_info=[{group_id,name,description,parent}])`; `parent=""` переносит в корень. До вызова он должен проверить цель и домен по индексу, чтобы вернуть контрактные `422 PARENT_MISMATCH` или `422 VALIDATION_FAILED`, а не общий `INTERNAL` (`C/api/BACKEND.md:286`).
- Поддельный NGP должен хранить связь родителя отдельно, менять только её, отклонять самосвязь и цикл с `INTERNAL`, сохранять подпапки и членов. Он должен выпускать три события пакетов при смене родителя и не выпускать событие членства.
- После неизвестного исхода надо перечитать `ListGroups` или `BatchGetGroups`. Если `parent` уже прежний, повторная запись для отката не нужна. Решение о досылке событий между узлами не следует выводить из локального кода.

### Проверить на стенде

Перенести папку с двумя подпапками и камерой в другую папку и в корень; попробовать перенос под потомка и с несуществующим id родителя. Проверить внешние коды, число и порядок событий типа 80 на узле записи и соседнем узле, отсутствие событий членства и повторный перенос для отката.

## 2. Н-103. `ownConfig` и исключение узла

**Вопрос brief.** «Какие настройки NGP привязывает к узлу, так что исключение узла из домена (`DropNode`) их удаляет: макросы, раскладки, карты, группы объектов, роли, пользователи? Как сосчитать каждый вид по RPC до исключения? Что из этого возвращается, если узел снова принять в домен (откат)?»

**Короткий ответ.** Нет. Ни один из шести видов не имеет найденной связи «создано на этом узле», а `DropNode` не удаляет их. Контрактное обнуление и невозврат после отката нельзя воспроизвести из поведения NGP.

### Доказательства: области хранения и RPC

`CSharedRepoGetter` разрешает `SharedDatabaseManagement/Manager` и возвращает общий репозиторий домена (`SM/ObjrefGetters.h:27-41`). Все перечисленные сервисы используют его или общий `SecurityManager`:

| Вид | RPC для видимого доменного списка | Почему это не `ownConfig` |
|---|---|---|
| Макросы | `ListMacros`, страницы `page_token/page_size` (`P/logic/LogicService.proto:40-60`) | `ListMacrosRequest` не имеет узла; `MacrosHolder` читает `AXXONSMARTIP/NvrLogic.0` из общего репозитория (`NBL/MacrosHolder.cpp:108-115`, `NBL/MacrosHolder.cpp:199-210`, `NBL/LogicService.cpp:512-524`). |
| Раскладки | `ListLayouts(view)` (`P/layout/LayoutManager.proto:639-655`) | Сервис хранит индекс и тела раскладок в общем репозитории и фильтрует их по пользователю и правам, не по узлу (`NBL/LayoutManager.cpp:788-800`, `NBL/LayoutManager.cpp:982-1020`, `NBL/LayoutManager.cpp:1418-1458`). |
| Карты | `ListMaps(view)` (`P/maps/MapService.proto:332-340`) | Сервис читает общий репозиторий и доступные пользователю карты; поля узла в запросе нет (`NBL/MapService.cpp:1512-1526`, `NBL/MapService.cpp:1566-1607`). |
| Группы объектов | `ListGroups(view)` (`P/groups/GroupManager.proto:56-64`) | Пакеты `groups/Group.*` и `relations/Relation.*` приходят из общей подписки (`NBL/GroupsProvider.cpp:105-123`). |
| Роли | `ListRoles`, страницы (`P/security/SecurityService.proto:327-338`) | `SecurityManager` использует общий репозиторий; ответ не содержит узла создания (`SM/SecurityManagerImpl.cpp:742-749`, `NBL/SecurityService.cpp:3445-3479`). |
| Пользователи | `ListUsers`, страницы (`P/security/SecurityService.proto:340-355`) | Тот же общий `SecurityManager`; фильтр только по ролям и правам (`NBL/SecurityService.cpp:3482-3534`). |

Эти RPC позволяют сосчитать видимые текущему пользователю объекты домена. Они не позволяют отнести объект к серверу создания. Для ролей, пользователей и макросов надо пройти страницы до пустого `next_page_token`.

### Доказательства: что делает `DropNode`

- Обработчик проверяет членство и распространяет билет `E_REMOVING`, затем обновляет снимок узлов (`NBL/DomainManager.cpp:370-463`). Он не вызывает ни один из сервисов настроек и не формирует набор удаления конфигурации.
- Операция `DistributeTickets` на узлах лишь добавляет билеты в `TicketArchive`; её `Commit` не обращается к репозиторию конфигурации (`IS/Operations.cpp:9-60`).
- Поэтому повторный `AddNode` не «возвращает» удалённые настройки: общие настройки домена оставались в репозитории. Это противоречит ожиданию контракта, где после исключения все шесть чисел равны нулю (`C/api/BACKEND.md:141`, `C/tests/api-domains.js:165-183`).

### Что значит для адаптера и поддельного NGP

- Поле `status.observed.ownConfig` следует считать неподдержанным: нельзя выдавать доменные totals за объекты, созданные на узле. Не нужно синтезировать нули после `DropNode`.
- Поддельному NGP не следует удалять шесть видов настроек при `DropNode`. Если планировщик решит моделировать контрактную заглушку вне поведения NGP, это должно быть явно отделено от адаптера реального NGP.
- События `DropNode` относятся к членству узла; специальных событий удаления шести видов настроек этот путь не создаёт.

### Проверить на стенде

На выделенном домене создать по одному объекту каждого вида, записать полные списки через Node1, исключить Node2 и принять его обратно. Сверить списки после каждого шага и проверить, нет ли внешнего очистителя, которого не видно в пути `DropNode`.

## 3. Н-104. `Me.serverId`

**Вопрос brief.** «Как бакенд узнаёт узел NGP, к которому относится сессия (узел подключения), и как сопоставить его с uid сервера в дереве? Меняется ли ответ в кластере, если бакенд подключён к другому узлу?»

**Короткий ответ.** Да. Текущий токен содержит имя узла-издателя в `iss`. При входе и продлении через другой узел издателем становится он; бакенд сопоставляет это имя с `EnumerateNodes` и своим индексом серверов.

### Доказательства

- NGP описывает `iss` как имя узла или интегрированного сервиса, например `Node1` (`SMC/include/SecurityManagerCommon/JWT.h:41-50`). `TokenManager` записывает свой `m_issuerId` в каждый новый токен (`SM/TokenManager.cpp:40-58`).
- `SecurityManager` создаёт `TokenManager` с `m_nodeName`, который получен из `NgpNodeName()` (`SM/SecurityManagerImpl.cpp:690-701`, `SM/SecurityManagerImpl.cpp:742-748`). Вход создаёт токен через этот менеджер (`SM/SecurityManagerImpl.cpp:805-811`).
- `RenewSession2` можно вызвать на любом узле домена (`P/auth/Authentication.proto:288-302`). Обработчик выпускает новый токен через локальный `getTokenManager()` (`SM/SecurityManagerImpl.cpp:831-863`), поэтому после продления на другом узле `iss` меняется на его имя.
- `EnumerateNodes.nodes[]` содержит `name` и `grpc_endpoints`; `fillNode` берёт `name` из `HostStatus.HostName` (`P/domain/DomainManager.proto:46-54`, `P/domain/DomainManager.proto:85-97`, `NBL/DomainManager.cpp:79-101`). Это тот же доменный список, из которого индекс строит серверы.
- `GetHostPlatformInfo` не заменяет этот путь: при пустом `node_name` он опрашивает текущий узел, но ответ содержит `computer_name` ОС, а не `NgpNodeName`; `additional_info` заполнен версиями дополнений (`P/domain/Domain.proto:528-558`, `NBL/DomainService.cpp:429-479`, `IS/HostAgent.cpp:1184-1219`).

`iss` строго обозначает издателя токена, а не сам по себе TCP-пир. Если бакенд сменил подключение без нового входа или продления, старый токен сохранит прежний `iss`; после обычного продления на новом подключении значение обновится.

### Что значит для адаптера и поддельного NGP

- Адаптер может декодировать payload текущего JWT без проверки подписи на стороне бакенда, взять `iss`, найти `EnumerateNodes.nodes[].name == iss` и использовать уже сопоставленный внешний uid сервера. Секреты и сам токен в журнал писать не нужно.
- Ответ `/me` надо обновлять из нового токена после `AuthenticateEx2` и каждого `RenewSession2`. При другом узле подключения и продлении на нём `Me.serverId` изменится.
- Поддельный NGP должен выдавать JWT с `iss` текущего узла и менять его при продлении через другой узел. В наборах с одним узлом достаточно постоянного `iss`, но кластерный сценарий должен проверить смену.
- Специального RPC и события для `Me.serverId` нет; это производная сессии и снимка узлов.

### Проверить на стенде

Войти и продлить сессию через Node1 и Node2, декодировать только `iss`, сопоставить его с `EnumerateNodes`. Отдельно проверить поведение до первого продления после смены endpoint и после исключения узла-издателя.

## 4. Н-105. `freeBytes` и нехватка места

**Вопрос brief.** «Откуда взять свободное место диска сервера для блочного устройства и для смонтированного каталога? Проверяет ли NGP при создании тома, что размер не больше свободного места, и чем отвечает на превышение?»

**Короткий ответ.** Частично. Для каталога есть точный RPC, для неразмеченного блочного устройства контракт сам предписывает ноль. Проверки при создании различаются по типу тома и не дают машинного `NO_SPACE`.

### Доказательства: чтение места

- `FileSystemBrowser.GetSpace{node_name,path,credentials}` возвращает `space_info.capacity_bytes` и `space_info.free_bytes` (`P/config/FileSystemBrowser.proto:121-136`). NativeBL перенаправляет вызов на указанный узел, читает файловую систему и копирует значения ОС в ответ (`NBL/FileSystemBrowser.cpp:264-315`, `IS/FileBrowser.cpp:2381-2413`).
- `GetSpace` требует каталог: реализация вызывает `ensureDirectory` до `Space` (`IS/FileBrowser.cpp:2390-2404`). Поэтому путь неразмеченного block-устройства этим RPC не читается. Контракт отдельно требует `freeBytes=0` для раздела, отданного хранилищу целиком (`C/api/BACKEND.md:142`).
- Все три RPC `FileSystemBrowser`, включая `GetSpace`, требуют права настройки устройств, архивов и детекторов; недостаток любого даёт gRPC `PERMISSION_DENIED` (`NBL/FileSystemBrowser.cpp:120-129`, `NBL/FileSystemBrowser.cpp:278-285`).
- Ошибки чтения каталога возвращаются в `GetSpaceResponse.error`: `NOT_FOUND`, `PERMISSIONS_ERROR`, `NOT_A_DIRECTORY`; это не коды gRPC (`P/config/FileSystemBrowser.proto:43-55`, `NBL/FileSystemBrowser.cpp:288-313`).

### Доказательства: создание тома

- В `addBlockVolume` нет сравнения `volume_size` с `GetSpace`. При ненулевом размере NativeBL вызывает `ResizeVolumeFile`, который открывает файл и вызывает `Expand` (`NBL/ArchiveConfigurator.cpp:1319-1355`, `NBL/ArchiveConfigurator.cpp:1427-1446`, `NBL/ArchiveConfigurator.cpp:299-325`).
- Если `Expand` вернул меньший размер или ошибку, `ResizeVolumeFile` выбрасывает `XConfigurationError(CONFIG_ERROR_UNKNOWN)`; отдельной ветки нехватки места нет (`NBL/ArchiveConfigurator.cpp:319-341`).
- Object-том на файловой системе проверяет место при `format=true`: `Format` сравнивает `info.free` с `MaxVolumeSizeBytes` и возвращает `VolumeErrc::no_space` (`OS/src/FileStorageVolumeOps.cpp:466-481`). Наружу `SafeWaitExec` превращает это исключение в общий `INTERNAL`/`Operation failed`, а не `NO_SPACE` (`NBL/ArchiveConfigurator.cpp:1675-1693`, `NBC/SafeWaitAsyncExec.h:29-38`).
- Контракт требует вычесть объёмы всех томов на диске, даже если файловая система сообщает другое фактическое место. Это вычисление бакенда, а не смысл сырого `GetSpace.free_bytes` (`C/api/BACKEND.md:142`, `C/tests/api-storage.js:347-359`).

### Что значит для адаптера и поддельного NGP

- Для смонтированного каталога адаптер может вызвать `GetSpace` на узле сервера. Затем бакенд применяет контрактное право вычета всех размещённых томов и возврата размера редактируемого тома.
- Для block-устройства, доступного как целый раздел, бакенд отдаёт ноль по правилу контракта. Не нужно называть `FileInfo.size_bytes` свободным местом: это ёмкость (`P/config/FileSystemBrowser.proto:25-32`).
- Поддельный NGP должен вернуть `GetSpace` для каталога и `FSError` внутри ответа. Для создания он должен различать block `CONFIG_ERROR_UNKNOWN` и object общий отказ при нехватке места; специального `NO_SPACE` у него нет.
- Чтение места не создаёт событий. Создание тома использует обычные события конфигурации хранилища.

### Проверить на стенде

Сравнить `GetSpace` с `df` для локального и SMB-каталога, проверить ошибки пути и права. На выделенных дисках попытаться создать block-файл и object-том больше свободного места; записать внешний `ChangeConfig.failed` или gRPC-статус, не полагаясь на внутренний `VolumeErrc::no_space`.

## 5. Н-106. `writeStopped`

**Вопрос brief.** «Есть ли у тома NGP признак «только чтение»: запись остановлена, старые записи видны? Как его задать, прочитать и снять?»

**Короткий ответ.** Да. Это свойство `readonly` у block- и object-тома. Оно меняется в обе стороны и не равно выключению тома.

### Доказательства

- Константа свойства — `readonly`; отдельные константы `remove_file` и `format` показывают, что это самостоятельная настройка (`NBL/ArchiveConfigurator.cpp:64-83`).
- При создании block-тома `readonly` попадает в `SVolumeSettings.bReadOnly`, у object-тома — в `SObjectStorageVolumeSettings.readOnly` (`NBL/ArchiveConfigurator.cpp:1330-1349`, `NBL/ArchiveConfigurator.cpp:1591-1600`).
- `ChangeConfig.changed` на uid `ArchiveVolume` вызывает `ChangeBlockVolume` или `ChangeObjectStorageVolume` (`NBL/ArchiveConfigurator.cpp:1146-1155`). Оба принимают новое `readonly`, сохраняя прежнее при отсутствии свойства (`NBL/ArchiveConfigurator.cpp:2808-2825`, `NBL/ArchiveConfigurator.cpp:2835-2876`, `NBL/ArchiveConfigurator.cpp:1468-1476`). Значение `false` снимает режим.
- `ListUnitsStream` возвращает `readonly` для обоих типов (`NBL/ArchiveConfigurator.cpp:1952-1973`, `NBL/ArchiveConfigurator.cpp:1976-1991`). `GetVolumesState` дополнительно отдаёт фактический `VolumeState.readonly` (`P/archive/ArchiveSupport.proto:343-389`, `NBL/ArchiveSupport.cpp:95-133`).
- Object-том с `readonly=true` вызывает `MountReadOnly`, создаёт `m_internalReader`, не создаёт писателя и переходит в `MOUNTED` (`VFS/ObjectStorageVolumeAdaptor.cpp:354-410`). Это подтверждает модель «старые записи читаются, новая запись остановлена».

### Что значит для адаптера и поддельного NGP

- `writeStopped=true/false` переводится в `ChangeConfig.changed.properties[readonly]` без изменения `enabled`. Откат записывает прежнее булево значение.
- Для ответа карточки достаточно конфигурационного `readonly`; `GetVolumesState.readonly` полезен как подтверждение работающего состояния. Нельзя выводить `writeStopped` из `UNMOUNTED` или `enabled=false`.
- Поддельный NGP должен хранить флаг, монтировать object-том только для чтения, оставлять его `ready/MOUNTED` и разрешать обратную запись. Отсутствующий uid даёт общий отказ записи, недостаток `FEATURE_ACCESS_ARCHIVES_SETUP` — отказ подготовки изменения (`NBL/ArchiveConfigurator.cpp:1164-1174`).
- Отдельного события `writeStopped` нет. Изменение пакета хранилища даёт обычный `ConfigChangedEvent/CHANGED` типа 44 и изменение топологии `ArchiveChangedEvent` типа 52 (`P/events/Events.proto:78-98`, `NBL/TopologyProvider.cpp:267-272`).

### Проверить на стенде

Для block и object включить `readonly` во время записи, проверить остановку новых записей, доступность старых интервалов, `MOUNTED`, `ListUnitsStream` и `GetVolumesState`. Снять флаг и убедиться, что запись и чтение восстановились; записать события обоих изменений.

## 6. Н-107. Поиск томов с записями и `attachExisting`

**Вопрос brief.** «Как найти на диске сервера (`archive.local`) и в папке NAS (`archive.network`) тома, которые уже содержат записи? Как ограничить поиск папкой и её подпапками (`path`)? Как подключить такой том к хранилищу без форматирования (`attachExisting`)? Откуда взять период записей тома (`recordsFrom`, `recordsTo`)?»

**Короткий ответ.** Частично. Публичного `FindVolumes` нет. Есть примитивы обхода каталогов, проверки object-тома и подключения без форматирования; полного поиска block/SolidStore и полей периода нет.

### Доказательства: поиск

- `ArchiveVolumeService` объявляет только `ProbeVolume`, а `FileSystemBrowser` — `ListDirectory`, `GetFileInfo`, `GetSpace`; RPC поиска томов среди них нет (`P/archive/ArchiveVolumeService.proto:40-47`, `P/config/FileSystemBrowser.proto:138-156`).
- `ListDirectory` принимает `node_name`, `path`, `credentials`, фильтр типа, `name_pattern`, страницу. Он перечисляет один каталог, а не рекурсивное поддерево (`P/config/FileSystemBrowser.proto:64-100`, `IS/FileBrowser.cpp:2199-2240`). Бакенд может начать с заданного `path`, рекурсивно вызывать RPC только для подпапок и так выполнить контрактное ограничение области поиска (`C/api/BACKEND.md:163`).
- Object-том можно проверить по известному адресу через `ProbeVolume{volume_type:"object",connection_params,aes_key_hex,node_name}`. Ответ содержит `label`, `create_time`, `capacity_bytes`, `used_bytes` и служебные `details` (`P/archive/ArchiveVolumeService.proto:9-38`). NativeBL монтирует том только для чтения и заполняет эти поля (`NBL/ArchiveVolumeService.cpp:138-185`).
- `create_time` — время форматирования `VolumeInfo.CreatedAt`, а не начало записей (`NBL/ArchiveVolumeService.cpp:157-178`, `OS/src/GenericVolume.cpp:1131-1149`). Подменять им `recordsFrom` нельзя.
- Для `volume_type != "object"` `ProbeVolume` отвечает `NOT_A_VOLUME` с `not implemented` (`NBL/ArchiveVolumeService.cpp:75-89`). Поэтому найденный `.afs` или раздел SolidStore нельзя проверить на наличие записей публичным RPC.

### Доказательства: подключение без форматирования

- Специального свойства `attachExisting` у NGP нет. Его смысл выражается добавлением `ArchiveVolume` с `format=false`.
- Для block при нулевом `volume_size` и `format=false` NativeBL не изменяет и не форматирует файл, а лишь проверяет, что существующий размер не меньше 1 ГиБ (`NBL/ArchiveConfigurator.cpp:1410-1424`, `NBL/ArchiveConfigurator.cpp:1441-1447`).
- Для object при `format=false` NativeBL проверяет параметры подключения, но не вызывает `Format`; затем добавляет настройки тома (`NBL/ArchiveConfigurator.cpp:1632-1664`, `NBL/ArchiveConfigurator.cpp:1694-1700`). Перед записью бакенд может отдельно вызвать `ProbeVolume`, чтобы отличить существующий том от пустого адреса.
- Ошибки `ProbeVolume` возвращаются в теле: `INVALID_ARGUMENT`, `ACCESS_DENIED`, `IO_ERROR`, `NOT_A_VOLUME`, `ENCRYPTED` (`P/archive/ArchiveVolumeService.proto:17-37`, `NBL/ArchiveVolumeService.cpp:104-135`, `NBL/ArchiveVolumeService.cpp:230-247`).

### Доказательства: период записей

- Внутри `ProbeVolume` NGP находит границы одного потока через `BoundaryLookup`, но использует их только для проверки ключа и не кладёт в ответ (`NBL/ArchiveVolumeService.cpp:187-228`). Поля периода в схеме ответа отсутствуют (`P/archive/ArchiveVolumeService.proto:17-38`).
- После подключения `ArchiveService.GetHistory` или `GetHistory2` возвращает интервалы для `StorageSource.access_point`, а не для отдельного detached-тома (`P/archive/ArchiveSupport.proto:170-190`, `P/archive/ArchiveSupport.proto:197-250`, `NBL/ArchiveSupport.cpp:473-508`, `NBL/ArchiveSupport.cpp:536-585`). Из них можно получить границы конкретного источника записи, но не готовый период всего тома до подключения.

### Что значит для адаптера и поддельного NGP

- Полный `findVolumes` для `.afs`, SolidStore и object-томов объявлять нельзя: block-ветка не имеет проверки. Для object-ветки адаптер может строить кандидатов по `volume.info`, найденному рекурсивным `ListDirectory`, затем вызывать `ProbeVolume`; это лишь часть контракта.
- `path` реализуется обходом бакенда с нормализацией слешей, регистра и корня диска по правилам контракта. Сервер NGP сам рекурсию и нормализацию контракта не выполняет.
- `attachExisting` переводится в `format=false`; object-том проверяется через `ProbeVolume`, block-том подключается по адресу без полноценной предварительной проверки. Нужен стендовый ответ о необходимости `Reindex` для старых записей.
- `recordsFrom/recordsTo` следует оставить без значения. `create_time`, размер и `used_bytes` не заменяют их.
- Поддельный NGP должен повторять `ProbeVolume` только для object, одноуровневый `ListDirectory`, отсутствие форматирования при `format=false` и коды тела. Если планировщик объявит только частичный object-сценарий, это должно быть явным ограничением возможности.

### Проверить на стенде

На отдельных носителях подготовить `.afs`, раздел SolidStore и object-каталог с известными интервалами. Проверить рекурсивный обход, подключение с `format=false`, необходимость `Reindex`, видимость старых интервалов через `GetHistory2` и все коды `ProbeVolume`. Не форматировать носители с нужными записями.

## 7. Н-108. `listFolders` для NAS

**Вопрос brief.** «Перечисляет ли NGP общие папки NAS по имени сервера и подпапки папки по учётной записи (логин, пароль, необязательный узел)? Можно ли узнать, что в папке уже лежит том хранилища, и какого? Чем NGP отвечает на неверный путь и на отказ входа?»

**Короткий ответ.** Частично. Подпапки известного SMB-ресурса доступны; список общих папок по `\\nas01` не реализован. Связь папки с хранилищем в ответе NGP отсутствует.

### Доказательства

- `ListDirectoryRequest` содержит `node_name`, `path` и `Credentials{username,password}`; NativeBL перенаправляет запрос на нужный узел и передаёт учётную запись в файловый браузер (`P/config/FileSystemBrowser.proto:58-90`, `NBL/FileSystemBrowser.cpp:132-175`). SMB `\\server\share\folder` и `smb://server/share/folder` разбираются как подключение к ресурсу (`IO/src/ParseURI.cpp:159-173`, `IO/src/ParseURI.cpp:339-351`).
- Для пути внутри ресурса `ListDirectory` вызывает SMB `opendir` и возвращает `FileInfo{name,path,type,perms,size_bytes}` (`P/config/FileSystemBrowser.proto:25-32`, `IO/src/smb2_io.cpp:702-720`). Поля `archiveId` там нет.
- При пути `smb://server` или `\\server` без имени ресурса `ParseURI` бросает `SMBDiscoveryConnection is not implemented` (`IO/src/ParseURI.cpp:277-351`). Это прямо закрывает перечисление общих папок по имени NAS.
- Неверный путь и отказ входа возвращаются в `ListDirectoryResponse.error`: `NOT_FOUND`, `PERMISSIONS_ERROR`, `NOT_A_DIRECTORY`, `INVALID_PATH` (`P/config/FileSystemBrowser.proto:43-55`, `NBL/FileSystemBrowser.cpp:177-203`). Ошибки авторизации SMB преобразуются в `PermissionError` (`IS/FileBrowser.cpp:1266-1286`). Недостаток глобальных прав — отдельный gRPC `PERMISSION_DENIED` (`NBL/FileSystemBrowser.cpp:120-129`).
- Контрактные `422` на формат `disk` и обязательный `login` являются проверками бакенда; NGP принимает другой набор путей и возвращает `FSError`, а не эти HTTP-коды (`C/api/BACKEND.md:164`, `C/tests/api-archive.js:237-268`).

### Что значит для адаптера и поддельного NGP

- Адаптер может реализовать только ветку подпапок: `ListDirectory(node_name=serverId-узел,path=disk,credentials={username:login,password})` с обходом страниц и отбором `DIRECTORY`.
- Ветку общих папок по имени сервера NAS нельзя реализовать этим RPC. Не следует подставлять пустой `path`: он перечисляет локальные диски узла, а не ресурсы NAS (`IS/FileBrowser.cpp:2207-2225`).
- `archiveId` бакенд сопоставляет сам по нормализованным путям существующих томов `MultimediaStorage` в индексе. NGP не возвращает такую связь вместе с `FileInfo`.
- Поддельный NGP должен отклонять server-only SMB как неподдержанный discovery, перечислять подпапки известного ресурса, возвращать `FSError.PERMISSIONS_ERROR` на неверную учётную запись и не знать `archiveId`. Проверка формата и обязательного логина остаётся на HTTP-бакенде.
- RPC только читает каталог и не создаёт событий.

### Проверить на стенде

Проверить `ListDirectory` для `\\nas\share\folder` с верной и неверной учётной записью на Linux и Windows, страницы и слеши. Отдельно вызвать `\\nas` и зафиксировать внешний `FSError`/gRPC-статус; сравнить ошибки несуществующего пути и отказа входа.

## 8. Н-109. Шифрование тома

**Вопрос brief.** «Поддерживает ли NGP зашифрованные тома: как задать ключ, как узнать, что тому нужен ключ при подключении (`keyRequired`), генерирует ли NGP ключ сам? Как ключ хранится и отдаётся ли при чтении?»

**Короткий ответ.** Частично. Object-тома поддерживают AES-256-GCM и позволяют подключить зашифрованный том без ключа. Генерацию ключа, строгую проверку формата и синхронный `keyMismatch` должен обеспечить бакенд.

### Доказательства: запись и генерация

- Только object-конфигуратор обрабатывает `aes_key_hex`; block-конфигуратор такого свойства не читает (`NBL/ArchiveConfigurator.cpp:74-84`, `NBL/ArchiveConfigurator.cpp:1460-1476`). Непустой ключ создаёт `UserCipherInfo::ET_AES256`.
- Factory объявляет `aes_key_hex` секретным ключом размером 32 байта и алгоритмом `AES-256-GCM` (`NBL/ArchiveConfigurator.cpp:2481-2491`). В публичных proto есть только параметр `ProbeVolume.aes_key_hex`; RPC `generateKey` не объявлен (`P/archive/ArchiveVolumeService.proto:9-15`, `P/archive/ArchiveVolumeService.proto:40-47`).
- `FillUserCipherInfoFromAES` лишь декодирует hex и сохраняет байты; генерации и явной проверки длины там нет (`SS/StorageSettings.cpp:297-315`). Поэтому 64 hex-знака и случайные 32 байта должен обеспечить вызывающий.
- Пустой `aes_key_hex` не очищает прежний `userCipherInfo`: изменение выполняется только при непустой строке (`NBL/ArchiveConfigurator.cpp:1474-1476`). Отдельного булева `encrypted` для отключения шифрования в этом пути нет.

### Доказательства: хранение и чтение ключа

- `SStorageSettings.MakeSecrets` сериализует `user_cipher_info` в секретную часть пакета хранилища и убирает её из основной части; `RestoreSecrets` восстанавливает ключ по `volumeId` (`SS/StorageSettings.cpp:578-607`, `SS/StorageSettings.cpp:675-704`).
- При чтении `FillObjectStorageVolume` преобразует сохранённые байты обратно в hex и добавляет `aes_key_hex` в свойства (`NBL/ArchiveConfigurator.cpp:2028-2049`). Таким образом NGP может вернуть ключ открытым текстом через `ListUnitsStream`; адаптер обязан вырезать его и оставить только признак секрета.

### Доказательства: подключение и `keyRequired`

- `ProbeVolume` монтирует object-том для чтения и пытается прочитать последнюю последовательность с переданным ключом. При `invalid_cipher_key` он отвечает `status_code=ENCRYPTED`; отсутствие и неверный ключ этим кодом не различаются (`NBL/ArchiveVolumeService.cpp:181-228`).
- Работающий том отдаёт `GetVolumesState.VolumeState.is_encrypted` и `is_valid_encrypted_key` (`P/archive/ArchiveSupport.proto:383-390`). NativeBL копирует их из статистики (`NBL/ArchiveSupport.cpp:124-133`).
- Object-адаптер при наличии шифрования проверяет чтение последовательности: ошибка ключа даёт `isValidEncryptedKey=false`, успешное чтение — `true` (`VFS/ObjectStorageVolumeAdaptor.cpp:1065-1117`). Поэтому рабочее правило `keyRequired = is_encrypted && !is_valid_encrypted_key` имеет источник, но пустой том без последовательностей требует отдельной проверки на стенде.
- `ChangeObjectStorageVolume` просто сохраняет новый ключ и не вызывает `ProbeVolume` (`NBL/ArchiveConfigurator.cpp:2828-2876`). Синхронного отказа `keyMismatch` при PATCH у NGP нет; бакенд может предварительно вызвать `ProbeVolume` с новым ключом и перевести `ENCRYPTED` в контрактный 422.

### Что значит для адаптера и поддельного NGP

- `encrypted=true` с `encryptionKey` переводится в object `ArchiveVolume.aes_key_hex`; block-том должен получить `422 NOT_SUPPORTED` до записи. `generateKey` бакенд реализует сам генератором 32 случайных байтов и не сохраняет ответ команды.
- Для подключения без ключа бакенд пропускает `aes_key_hex` и читает `is_encrypted/is_valid_encrypted_key`. Для переданного ключа он вызывает `ProbeVolume`; `ENCRYPTED` становится `keyMismatch`, `ACCESS_DENIED` и `IO_ERROR` сохраняют свой смысл.
- Адаптер никогда не отдаёт значение `aes_key_hex` из `ListUnitsStream` в `Unit.properties`; он отмечает `secrets.encryptionKey`. Поддельный NGP, наоборот, должен воспроизвести опасное чтение ключа, чтобы страж адаптера проверялся на реалистичных данных.
- Поддельный NGP должен поддержать AES-флаг, неверный/отсутствующий ключ, `ProbeVolume.ENCRYPTED`, `GetVolumesState` и смену ключа через `ChangeConfig`. Генератор ключа относится к бакенду, а не к подделке.
- Изменение ключа и тома сопровождается обычными событиями конфигурации хранилища; отдельного события `keyRequired` нет.

### Проверить на стенде

Для непустого и пустого object-тома проверить верный, неверный и отсутствующий ключ: `ProbeVolume`, `GetVolumesState`, чтение записей и смену ключа через `ChangeConfig`. Проверить фактическое значение `aes_key_hex` в `ListUnitsStream`, хранение после перезапуска узла и отсутствие способа снять шифрование пустой строкой.

## 9. Н-110. Удаление тома и хранилища

**Вопрос brief.** «Можно ли удалить том, сохранив файлы записей (`keepFiles`), и найдёт ли такой том поиск из Н-107? Запрещает ли NGP удалить последний том хранилища, или правило `LAST_VOLUME` целиком на бакенде? Как удалить хранилище вместе с томами с сохранением файлов и без него? Учти известный дефект `docs/dev-notes/дефект-ngp-удаление-хранилища-с-томами.md`.»

**Короткий ответ.** Частично. NGP поддерживает оба режима удаления и не запрещает последний том. `keepFiles` требует обратного перевода в флаги NGP; повторный поиск сохранённых object-томов возможен только частично по Н-107.

### Доказательства: отдельный том и последний том

- Для block `RemoveBlockVolume` удаляет элемент `vVolumes`. Файл удаляется только при `remove_file=true`; без флага он остаётся (`NBL/ArchiveConfigurator.cpp:2879-2893`).
- Для object `RemoveObjectStorageVolume` удаляет элемент `objectStorageVolumes`. Данные стираются только при `erase_volume_data=true` в post-commit задаче (`NBL/ArchiveConfigurator.cpp:2896-2935`).
- В обеих функциях нет проверки размера коллекции до `erase`; `RemoveUnit` вызывает их для любого указанного тома (`NBL/ArchiveConfigurator.cpp:1230-1237`, `NBL/ArchiveConfigurator.cpp:2879-2908`). Следовательно, NGP разрешает оставить хранилище без томов. `LAST_VOLUME` и порядок группового удаления целиком реализует бакенд (`C/api/BACKEND.md:165`).
- `keepFiles=true` означает не передавать оба флага. `keepFiles=false` означает `remove_file=true` для block и `erase_volume_data=true` для object. У NGP по умолчанию оба флага ложны, то есть его поведение по умолчанию противоположно новому контрактному default `keepFiles:false` (`NBL/ArchiveConfigurator.cpp:1968-1973`, `NBL/ArchiveConfigurator.cpp:2051-2053`).
- Сохранённый object-каталог с `volume.info` можно снова обнаружить частичным поиском Н-107. Для `.afs` и SolidStore сохранность файлов есть, а публичной проверки и полного поиска нет (`NBL/ArchiveVolumeService.cpp:75-89`).

### Доказательства: всё хранилище и дефект

- При удалении корня `MultimediaStorage` NGP помечает весь пакет удалённым. Для block `remove_file=true` добавляет удаление каждого файла; для object `erase_volume_data=true` вызывает удаление каждого тома (`NBL/ArchiveConfigurator.cpp:1189-1214`). Без флагов конфигурация хранилища и томов исчезает, а данные остаются.
- В object-ветке цикл изменяет `objectStorageVolumes` через `RemoveObjectStorageVolume` во время обхода того же вектора (`NBL/ArchiveConfigurator.cpp:1205-1210`, `NBL/ArchiveConfigurator.cpp:2896-2906`). Это причина подтверждённого дефекта ACR-85002: object-хранилище с двумя и более томами может не удалиться, запрос откатывается (`docs/dev-notes/дефект-ngp-удаление-хранилища-с-томами.md:38-63`).
- На коммите `034b26a545` проблемный цикл сохранился. Для стирания нужен обход: сначала удалить каждый object-том отдельными `ChangeConfig.removed` с `erase_volume_data=true`, затем удалить пустое хранилище. Для `keepFiles=true` этот обход не нужен, потому что проблемная ветка не выполняется.
- Удаление пакета даёт `ConfigChangedEvent/REMOVED` с `name`, `type`, `node_name`, `action`, `etag` (`NBL/EventTransform.cpp:1728-1747`, `P/events/Events.proto:2080-2111`). Изменение топологии архива даёт `ArchiveChangedEvent{id,action}` типа 52 (`P/events/Events.proto:1128-1140`, `NBL/TopologyProvider.cpp:267-272`).

### Что значит для адаптера и поддельного NGP

- Бакенд проверяет `LAST_VOLUME` до NGP по полному снимку хранилища и учитывает хранилище, удалённое тем же запросом. Полагаться на отказ NGP нельзя.
- Для `keepFiles=true` адаптер удаляет uid без флагов. Для `keepFiles=false` он ставит оба известных флага в общем API удаления либо выбирает флаг по фактическому `storage_type`; при object-хранилище с несколькими томами выполняет обход ACR-85002.
- Поддельный NGP должен сохранять файлы без флагов, стирать их по флагам, разрешать последний том и воспроизводить отказ object-хранилища с двумя томами при `erase_volume_data=true`. Он должен оставить обход рабочим.
- После `keepFiles=true` подделка может находить object-том частичным поиском, но не должна показывать полный block-поиск, которого нет у NGP. События удаления относятся к пакету хранилища, а post-commit стирание не имеет отдельного гарантированного итогового события.

### Проверить на стенде

Для block и object удалить один том и всё хранилище с каждым значением `keepFiles`; проверить конфигурацию, файлы и события. Отдельно удалить последний том, object-хранилище с двумя и тремя томами со стиранием и повторить обход по одному тому. Проверить повторное подключение оставленных данных по Н-107.

## 10. Н-111. Имена хранилища и сервера после удаления, `recordsVisible`, пути

**Вопрос brief.** «Откуда NGP после удаления конфигурации берёт `archiveName` и `serverName` для строки `findVolumes`? Хранит ли object-том (`volume.info`, метаданные) или block-том (`.afs`, SolidStore) имя хранилища, id хранилища или имя узла, записавшего данные? Как вычислить `recordsVisible` (совпадает ли сервер записи с переданным `serverId`)? Как `ListDirectory` обращается с путём: учитывает ли регистр, принимает ли `/` вместо `\` и концевую косую черту, считает ли `D:` корнем диска? Что он возвращает для пустого и для несуществующего пути? Начни с `ProbeVolume` (`NBL/ArchiveVolumeService.cpp:138-185`) и `ListDirectory` (`IS/FileBrowser.cpp:2199-2240`).»

**Короткий ответ.** Частично. В object-томе есть произвольная метка, но обязательных имени хранилища, его id и имени узла записи нет. В block-томе найдены только UUID контекста и источников. Поэтому после удаления конфигурации NGP не даёт надёжных `archiveName`, `serverName` и `recordsVisible`. Правила путей `ListDirectory` уже контрактных: кроссплатформенной нормализации регистра, слешей и `D:` нет.

### Доказательства: object-том

- `volume.info` сериализует `FormatVersion`, `UUID`, `MaxVolumeSizeBytes`, `CreatedAt` и `Parameters`. В `Parameters` сохраняются размеры блоков, срок обновления блокировки и `VolumeLabel`; полей хранилища или узла нет (`OS/src/Volume.cpp:42-72`, `OS/RawVolume.h:102-113`).
- `ProbeVolume` отдаёт наружу `label=info.Parameters.VolumeLabel`, время создания, ёмкость и занятость. Он не добавляет имя хранилища или узла ни в явные поля, ни в `details` (`NBL/ArchiveVolumeService.cpp:157-179`, `P/archive/ArchiveVolumeService.proto:17-38`).
- При создании NativeBL копирует `objectStorageVolumeSettings.label` в `vtp.VolumeLabel` (`NBL/ArchiveConfigurator.cpp:1675-1685`). Если клиент не задал метку, `fillLabelIfEmpty` собирает её из SMB host/share, контейнера, бакета и пути. Имя `MultimediaStorage.display_name` в эту ветку не передаётся (`NBL/ArchiveConfigurator.cpp:1827-1861`). Поэтому даже доступный `label` не доказывает `archiveName`: клиент мог задать любое значение, а по умолчанию там адрес.
- Работающий `CObjectStorageFS` знает `m_archiveName`, но использует его как метку статистики `origin`; этот объект живёт с конфигурацией хранилища и не добавляет имя в `VolumeInfo` (`VFS/ObjectStorageFS.cpp:534-587`, `VFS/ObjectStorageFS.cpp:1236-1241`).
- Внешние имена потоков object-тома могут содержать идентификатор устройства, например `DeviceIpint.1/SourceEndpoint.video:0:X`. `ProbeVolume` читает только первый поток для проверки ключа и не возвращает его имя; код не извлекает из него узел записи (`VFS/ObjectStorageVolumeAdaptor.cpp:1192-1204`, `NBL/ArchiveVolumeService.cpp:205-228`).

### Доказательства: block-том и `recordsVisible`

- `FormatVolume` получает `SVolumeSettings` и размер блока, открывает файл и вызывает `pVolume->Format(blockSizeBytes,false)`. Имя хранилища, его id и узел в функцию не передаются (`NBL/ArchiveConfigurator.cpp:346-355`; состав настроек — `SS/StorageSettings.h:154-167`).
- Заголовок block-тома содержит версию, размеры, время, дескриптор и `SContextInfo`. Последний состоит из `gContextUID` и массива `gSourceUIDs`; строковых имён хранилища и узла там нет (`VFS/VolumeImpl.h:141-164`, `VFS/VFS.h:216-220`).
- Публичный `ProbeVolume` для block не реализован (`NBL/ArchiveVolumeService.cpp:75-89`). Поэтому даже имеющиеся внутри `.afs` UUID источников нельзя получить через этот RPC для строки `findVolumes`.
- Адрес локального диска или SMB-папки говорит, где нашли том, но не кто его записывал. После удаления пакета хранилища сопоставление с прежним узлом не восстанавливается из перечисленных метаданных. Следовательно, `serverName` и булево `recordsVisible = serverName == serverId` не имеют надёжного источника. Для NAS одна папка доступна разным узлам, поэтому место чтения также не заменяет узел записи.

### Доказательства: путь `ListDirectory`

- Путь не приводится к нижнему регистру. `ensureDirectory` проверяет его через `IsExist` и `IsDirectory` файловой системы (`IS/FileBrowser.cpp:2149-2160`). Флаг `icase` относится только к `name_pattern`, а не к `path` (`IS/FileBrowser.cpp:2135-2146`). Таким образом регистр пути определяют ОС и файловая система: контрактное безусловное игнорирование регистра NGP не обещает.
- Грамматика различает SMB URI `smb://server/share/...` с прямыми слешами и UNC `\\server\share\...` с обратными. После разбора SMB внутренние `\` заменяются на `/` (`IO/src/ParseURI.cpp:159-173`, `IO/src/ParseURI.cpp:369-382`). Запись `//server/share` не имеет отдельной UNC-ветки: она попадает в локальный путь (`IO/src/ParseURI.cpp:173`, `IO/src/ParseURI.cpp:384`). На Windows её может принять файловая система, на Linux это не SMB-подключение; явные credentials такого локального fallback не создают.
- Концевой разделитель допускается грамматикой SMB/UNC и сохраняется в `boost::filesystem::path`; отдельного удаления или нормализации нет (`IO/src/ParseURI.cpp:159-173`, `IO/src/ParseURI.cpp:380-382`). Его надо отличать от контрактного правила эквивалентности строк: NGP лишь передаёт путь файловой системе.
- Для локального пути `ensureAbsolutePath` требует `path.is_absolute()` (`IS/FileBrowser.cpp:2171-2174`). `D:` без корневого разделителя не является абсолютным путём в модели Boost, поэтому получает `FSError.INVALID_PATH`; `D:\` или `D:/` проходит эту проверку на Windows (`NBL/FileSystemBrowser.cpp:200-203`).
- Пустой `path` — отдельная ветка `listRoot`: она перечисляет смонтированные каталоги и неразмеченные устройства узла, а не содержимое текущей папки (`IS/FileBrowser.cpp:2207-2215`, `IS/FileBrowser.cpp:2418-2425`, `IS/FileBrowser.cpp:2491-2508`).
- Для несуществующего непустого пути `ensureDirectory` бросает `BadName`; NativeBL отвечает статусом OK с `ListDirectoryResponse.error.status=NOT_FOUND` (`IS/FileBrowser.cpp:2149-2157`, `NBL/FileSystemBrowser.cpp:185-188`). Существующий обычный файл даёт `NOT_A_DIRECTORY`, относительный локальный путь — `INVALID_PATH` (`IS/FileBrowser.cpp:2159-2160`, `NBL/FileSystemBrowser.cpp:195-203`).

### Что значит для адаптера и поддельного NGP

- `ProbeVolume.label` можно отдать только как метку тома. Нельзя гарантированно заполнять из него `archiveName`; `serverName` и `recordsVisible` после удаления конфигурации следует оставить неизвестными. Восстановление имени из собственной истории бакенда было бы отдельным источником, не поведением NGP.
- Нельзя считать узел, выполняющий поиск, сервером записи. Для `recordsVisible` нет корректного универсального вычисления по публичному ответу NGP.
- Нормализацию регистра, `/`/`\`, концевого разделителя, `D:` и принадлежности подпапкам должен выполнять бакенд до ограничения поиска. Для сетевого вызова с credentials переносимая форма — `smb://server/share/path` либо UNC с обратными слешами; `//server/share` нельзя считать эквивалентом на всех ОС.
- Поддельный NGP должен хранить произвольную object-метку и block UUID без выдуманных имён хранилища/узла. Он должен различать пустой путь, относительный путь, отсутствующий путь и обычный файл. Если подделка всегда нормализует регистр и слеши, она скроет различие реальных ОС; лучше иметь явные режимы Linux/Windows.
- Чтение метаданных и каталогов не создаёт событий. Удаление конфигурации не дописывает имена в уже оставленный том.

### Проверить на стенде

Создать object-том с явной и пустой меткой, переименовать хранилище, удалить его с сохранением данных и прочитать `ProbeVolume`; отдельно проверить `.afs` после переноса диска. Для `ListDirectory` на Linux и Windows проверить регистр, оба вида слешей, концевой разделитель, `D:`, `D:\`, пустой путь, отсутствующий путь и обычный файл. Для NAS вызвать поиск через два узла и проверить, можно ли получить `recordsVisible` без прежней конфигурации.

## 11. Н-112. Физическое место и квоты томов

**Вопрос brief.** «Уточни модель `freeBytes` из Н-105. Учитывает ли `GetSpace.free_bytes` уже выделенный `.afs`-файл block-тома сразу после создания, или файл растёт позже? Резервирует ли object-том место заранее (`MaxVolumeSizeBytes`) или только занимает по мере записи? Через какой RPC и когда другой узел увидит новое значение? Можно ли отличить физически свободное место от суммы квот томов?»

**Короткий ответ.** Частично. Логический размер `.afs` назначается при создании, а гарантии физического резервирования всего размера в коде нет. Object-том не резервирует квоту на файловой системе. `GetSpace` возвращает физическое состояние ФС на момент вызова; сумму квот надо читать из конфигурации отдельно.

### Доказательства: block-том

- Перед форматированием `addBlockVolume` вызывает `ResizeVolumeFile` с заданным `volume_size`, поэтому логическая длина файла назначается синхронно до завершения создания (`NBL/ArchiveConfigurator.cpp:1427-1439`).
- На Linux `Expand` для обычного файла вызывает `ftruncate64`; для блочного устройства изменение размера пропускается (`IO/src/nix_io.cpp:233-256`). На Windows используются `Seek(newSize)`, `SetEndOfFile` и затем необязательный `SetFileValidData`; на SMB — `smb2_ftruncate` (`IO/src/win_io.cpp:1099-1130`, `IO/src/smb2_io.cpp:294-307`).
- В этих путях нет `posix_fallocate`, записи нулей на весь объём или другого явного резервирования всех блоков. `FormatVolume` передаёт `bWipe=false`; полная запись блоков выполняется только в ветке `bWipe=true` (`NBL/ArchiveConfigurator.cpp:346-355`, `VFS/Volume.cpp:2472-2503`).
- Следовательно, код доказывает немедленную логическую длину, но не немедленное уменьшение `GetSpace.free_bytes` на весь `volume_size`. Разреженный файл и отложенное выделение зависят от ОС и ФС; по мере записи метаданных и медиа физическая занятость может расти. Для целого block-устройства размер не меняется, а контрактный `freeBytes=0` остаётся правилом бакенда.

### Доказательства: object-том

- При `format=true` object-file сначала проверяет `info.free >= MaxVolumeSizeBytes`, затем записывает `VolumeStatus.AvailableSizeBytes=MaxVolumeSizeBytes` и `volume.info`. Создания файла размером `MaxVolumeSizeBytes` или резервирования блоков в этом пути нет (`OS/src/FileStorageVolumeOps.cpp:466-495`).
- `MaxVolumeSizeBytes` — поле метаданных тома, а `VolumeStatus` хранит логические `UsedSizeBytes` и `AvailableSizeBytes` (`OS/src/Volume.cpp:44-72`, `OS/src/Volume.cpp:77-95`). При перестроении статуса NGP вычисляет `AvailableSizeBytes = MaxVolumeSizeBytes - UsedSizeBytes`; это учёт квоты, а не запрос свободного места ФС (`OS/src/GenericVolume.cpp:1274-1294`).
- `ProbeVolume.capacity_bytes` берётся из `MaxVolumeSizeBytes`, а `used_bytes` — из логического `VolumeStatus.UsedSizeBytes` (`NBL/ArchiveVolumeService.cpp:157-178`). Поэтому эти значения нельзя складывать с физическим `GetSpace.free_bytes` как будто они имеют один смысл.

### Доказательства: чтение с другого узла

- `GetSpace` принимает `node_name`. Если оно отличается от текущего узла, NativeBL пересылает тот же запрос на указанный узел (`NBL/FileSystemBrowser.cpp:264-275`).
- На целевом узле каждый вызов заново выполняет `m_fsBrowser->GetSpace`; в обработчике нет кэша (`NBL/FileSystemBrowser.cpp:278-292`). Реализация каждый раз вызывает `p.fs->Space` и копирует текущие `capacity/free` (`IS/FileBrowser.cpp:2381-2405`). Другой узел увидит новое физическое значение при следующем RPC после того, как ОС/ФС его учла; ожидания `ConfigChangedEvent` для этого пути нет.
- Конфигурационные квоты томов распространяются отдельно от физического опроса. Поэтому свежесть индекса бакенда и свежесть `GetSpace` могут различаться. Ни `GetSpace`, ни `ProbeVolume` не возвращают сумму квот всех хранилищ на диске.

### Что значит для адаптера и поддельного NGP

- Нужно различать два числа: физическое `GetSpace.free_bytes` и контрактный остаток после учёта квот. Универсального правила «вычесть все размеры томов из `GetSpace`» нет: для уже выделенных блоков это может повторно вычесть занятое место, а для object-квоты физический ответ ещё не учитывает будущий предел.
- Для контрактного `freeBytes` бакенду нужна собственная модель квот по конфигурации всех хранилищ; `GetSpace` даёт физическое наблюдение и не заменяет её. Одним RPC различие не снять.
- При чтении через любой узел адаптер должен задавать `node_name` владельца диска и повторять `GetSpace` для обновления. Не нужно ждать событие конфигурации ради физического значения, но для суммы квот нужен свежий снимок объектов.
- Поддельный NGP должен хранить отдельно `physicalFreeBytes`, логическую длину `.afs` и object `MaxVolumeSizeBytes/UsedSizeBytes`. Сразу после создания object-тома физический остаток меняется только на метаданные; block-сценарии должны позволять проверить как разреженный, так и полностью выделенный файл.
- Событие `ConfigChangedEvent` сообщает о конфигурации тома, но не о каждом изменении физического места во время записи.

### Проверить на стенде

На Linux, Windows и SMB измерить `GetSpace`, `df`/свойства диска, логический размер и физически занятые байты до создания, сразу после block/object-тома и после записи известного объёма. Проверить, является ли `.afs` разреженным. Повторить `GetSpace` через другой узел сразу после создания и во время записи; отдельно сравнить физический остаток с суммой `volume_size`/`MaxVolumeSizeBytes`.

## 12. Итог для планировщика

| Поле или возможность контракта | Источник в NGP | Что делает бакенд сам |
|---|---|---|
| `cap:folder:move` | **Есть:** `ChangeGroups.changed_groups_info`, одна смена связи | Проверить домен и цель для контрактных 422; сохранить прежний `parent` для отката; перечитать группы после неизвестного исхода |
| `ownConfig` | **Нет:** шесть общих доменных списков без владельца-узла; `DropNode` их не удаляет | Не объявлять или отдать `absent: "unsupported"`; не синтезировать нули |
| `Me.serverId` | **Есть:** JWT `iss` + `EnumerateNodes.nodes[].name` | Декодировать текущий токен, обновлять после входа/продления, сопоставить с uid индекса |
| `disks[].freeBytes` | **Частично:** `GetSpace` даёт физический остаток каталога, не квоты | Вести отдельную модель квот всех хранилищ; не вычитать их повторно из физического остатка; для целого раздела отдать 0 |
| Физическое место против квот | **Частично:** block задаёт логическую длину без гарантии полного выделения; object хранит квоту | Разделять `physicalFreeBytes`, логический размер и квоту; обновлять физическое значение повторным `GetSpace(node_name)` |
| `writeStopped` | **Есть:** `readonly`, `ChangeConfig`, `ListUnitsStream`, `GetVolumesState` | Перевести bool и откат; не менять `enabled` |
| `findVolumes` для всех видов | **Нет полного источника:** только обход каталогов и object `ProbeVolume` | Не объявлять полную возможность; возможен лишь явно ограниченный object-обход |
| `findVolumes.path` | **Частично:** одноуровневый `ListDirectory(path)` | Рекурсия, нормализация путей, фильтрация поддерева |
| `attachExisting` | **Частично:** `ArchiveVolume format=false` | Проверить object через `ProbeVolume`; block подключить без форматирования, но без полной предварительной проверки |
| `recordsFrom`, `recordsTo` | **Нет:** `ProbeVolume.create_time` не период; `GetHistory` относится к подключённому источнику | Не подставлять другие поля; оставить значения отсутствующими |
| `archiveName`, `serverName`, `recordsVisible` после удаления | **Нет надёжного источника:** object имеет произвольную метку, block — UUID источников | Не выводить имена и видимость из адреса или узла поиска; возможна только отдельная история самого бакенда |
| Нормализация `findVolumes.path` | **Нет полной:** NGP передаёт путь в ФС; пустой путь — локальный root, `D:` не root | Нормализовать регистр, слеши, концевой разделитель и корень диска; несуществующий путь отличать от пустого |
| `listFolders` | **Частично:** подпапки SMB есть, shares по имени NAS нет | Проверить `disk/login`, сопоставить `archiveId` по индексу; не объявлять полную команду без shares |
| `generateKey` | **Нет RPC** | Сгенерировать 32 случайных байта, вернуть 64 hex-знака и не хранить командный ответ |
| `encrypted`, `encryptionKey` | **Есть для object:** `aes_key_hex`, AES-256-GCM | Проверить формат, запретить block, вырезать ключ при чтении, проверить переданный ключ через `ProbeVolume` |
| `keyRequired` | **Есть:** `is_encrypted && !is_valid_encrypted_key` | Сопоставить состояние; учесть неопределённость пустого тома до стендовой проверки |
| `keepFiles` тома и хранилища | **Есть:** отсутствие флагов сохраняет, `remove_file`/`erase_volume_data` стирают | Инвертировать контрактный default; для object со стиранием применить обход ACR-85002 |
| `LAST_VOLUME` | **Нет:** NGP удаляет последний том | Полностью проверять самому, включая групповой порядок и фактический итог удаления хранилища |
| Удаление хранилища с томами | **Есть с дефектом:** каскад пакета и флаги данных | Для object со стиранием сначала тома, потом хранилище; читать итог и не повторять неизвестный исход вслепую |

Главные поправки к плану: `folder:move`, `Me.serverId`, `writeStopped`, AES object-томов и `keepFiles` имеют опору в NGP. `ownConfig`, полный `findVolumes`, `recordsFrom/recordsTo`, `archiveName/serverName/recordsVisible` после удаления, полный `listFolders` и `LAST_VOLUME` нельзя объявлять как готовые возможности NGP. Для `freeBytes` нужна отдельная модель квот: физического `GetSpace` недостаточно, а безусловное вычитание всех томов из него может дать повторный учёт.

## 13. Открытые вопросы

Нет. Выбор между отказом от возможности и явно ограниченным срезом остаётся у планировщика; таблица выше не предполагает скрытой подмены поведения NGP.

## 14. Проверить на стенде: сводный список

1. Перенос папки: цикл, отсутствующий родитель, корень, события типа 80 на двух узлах и откат.
2. `DropNode`/`AddNode`: сохранность шести видов настроек и отсутствие внешнего очистителя.
3. JWT `iss` после входа и продления через разные узлы; сопоставление с сервером и поведение после исключения издателя.
4. `GetSpace` для local/SMB и внешние отказы при создании block/object-тома сверх свободного места.
5. `readonly` для block/object: запись, чтение, состояние и обратное включение.
6. Подключение `.afs`, SolidStore и object-тома без форматирования; необходимость `Reindex` и чтение старых интервалов.
7. SMB `ListDirectory`: подпапки, server-only путь, страницы, неверный путь и неверная учётная запись.
8. AES: пустой и непустой том, верный/неверный/отсутствующий ключ, `ProbeVolume`, `GetVolumesState`, чтение секрета и перезапуск.
9. Удаление: последний том, оба `keepFiles`, block/object, два и три object-тома, обход ACR-85002 и повторное подключение сохранённых данных.
10. Метаданные после удаления: object label, block UUID, `archiveName/serverName/recordsVisible`; правила путей `ListDirectory` на Linux/Windows, включая `D:`, слеши, регистр, пустой и отсутствующий путь.
11. Физическое место и квоты: логический/физический размер `.afs`, object без резерва, изменения во время записи и свежесть `GetSpace` через другой узел.

## 15. Самопроверка

Команда: `python3 docs/dev-notes/работа/ngp_answers_p13b_caps_audit.py > docs/dev-notes/работа/ngp_answers_p13b_caps_audit.out.txt`.

Итог: 126 опор, 208 ссылок-диапазонов, 11 вопросов, 11 обязательных разделов следствий, расхождений 0. Числа взяты из вывода скрипта.

Проверка рецензентом: `iss` не назван безусловным TCP-узлом; различие издателя и подключения указано. `create_time` не принят за `recordsFrom`; block и object нехватка места разделены. Для `ownConfig` проверена не только форма RPC, но и общий репозиторий и путь `DropNode`. Произвольный `VolumeLabel` не принят за `archiveName`, а логическая длина `.afs` — за физическое резервирование. Поправка Н-112 устраняет возможное повторное вычитание квот из `GetSpace`. В итог не включены `vms.server/1` 1.4–1.5, доменные профили и переносы других объектов.

## 16. Источники и ревизии

| Репозиторий | Ветка | Коммит | Рабочее дерево |
|---|---|---|---|
| `../ngp.axxon` | `task/PMD-6407_configurator_backend` | `034b26a545` | 0 изменений; совпадает с `proto/ngp/PIN` |
| `../consolem` | `main` | `599fce7` | 0 изменений; совпадает с `api/PIN` |
| `../server-vms-course` | `main` | `81244832f` | 2034 изменения были до задачи; источник не использовался |
| текущий worktree | `kimi/ngp-p13b-caps` | `4a6e60d` | на старте раунда 2 — 6 разрешённых файлов раунда 1; меняются только они |

Стендовые вызовы и сборка NGP не выполнялись. Все утверждения о поведении получены чтением указанных исходников; прошлый стендовый дефект ACR-85002 использован только вместе с проверкой, что его код остаётся на новом пине.
