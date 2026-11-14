# Ответы исследователя NGP к плану 0.1 (Н-7…Н-11)

Вопросы — `docs/plans/0.1-дерево.md`, раздел 6, и дополнительный вопрос Н-11 координатора. Заметка нужна тому, кто дописывает поддельный NGP, и тому, кто пишет адаптер бакенда к NGP. Ответы на Н-1…Н-6 — в `docs/dev-notes/ngp-ответы-0.0.md`; здесь они не повторяются, только используются: дерево `ListUnits` (Н-1), `not_found`/`unreachable` (Н-5), формат uid (Н-4).

Поведение, которое видно только на стенде, помечено `UNVERIFIED` и внесено в `docs/dev-notes/проверки-на-стенде.md`, раздел 3 (П1-1…П1-12).

Сокращения: `P` = `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`, `NBL` = `../ngp.axxon/BL/NativeBL`, `CIS` = `../ngp.axxon/CIS`. Номера строк и количества проверены скриптом `docs/dev-notes/работа/ngp_answers_01_audit.py` (раздел 7).

## 0. Краткий вывод

- **Н-7. Папки — это группы `GroupManager`, а состав папки — в `DomainService`.** У `GroupManager` 4 RPC: список групп целиком, группы по id, правка групп, правка состава. RPC «члены группы» в нём нет. Членство хранится у самого объекта, и читают его через `DomainService.ListCameras` (поле `Camera.group_ids` и отбор `group_ids`). Список групп приходит целиком, без страниц и без поиска. Камеры по группе приходят страницами с непрозрачным курсором. Член группы — точка доступа видеоканала (`hosts/<узел>/DeviceIpint.<n>/SourceEndpoint.video:<канал>:0`), а не uid устройства. Камера может быть в нескольких группах. Кроме того, она всегда состоит в корневой группе `Default`, которая изображает сам домен. Читать группы может любой вошедший пользователь. Менять группы и состав можно только с правом `FEATURE_ACCESS_DEVICES_SETUP`, иначе `PERMISSION_DENIED`.
- **Н-8. Хранилище — объект `MultimediaStorage` под узлом, том — объект `ArchiveVolume` под хранилищем.** Хранилища узла приходят в ответе `ListUnits(["hosts/<узел>"])`, тома — в ответе `ListUnits` на uid хранилища. Тот же ответ несёт привязки камер: объекты `ArchiveContext` со свойством `camera_ref`. `ArchiveVolumeService` тома не перечисляет: он только проверяет новый том. Без права `FEATURE_ACCESS_ARCHIVES_SETUP` хранилище попадает в `not_found_objects`. Внимание: у сетевого тома в свойствах приходит пароль открытым текстом.
- **Н-9. Свойства камеры (`DeviceIpint`):** `address` (string), `port` (int32), `vendor`, `model`, `model_display_name`, `display_id`, `display_name` (string), `enabled` (bool). Укороченное описание под узлом даёт все, кроме `enabled`; включённость там передаётся через `status`. В полном описании есть ещё `user` и `password` открытым текстом. Детекторы бывают двух видов. Серверный детектор — объект `AVDetector` под узлом со ссылкой на камеру `camera_ref` в `traits`. Встроенный детектор — объект `Detector` внутри камеры.
- **Н-10. На истёкший токен `RenewSession2` вызвать нельзя.** Проверка токена отклоняет вызов до обработчика: `UNAUTHENTICATED`, «expired auth token». Токен, выданный другим узлом того же домена, принимается: его адресат — домен, а не узел. Токен другого домена отклоняется: `UNAUTHENTICATED`, «invalid audience». Продление выдаёт новый токен с той же сессией и новым `expires_at` (сейчас + TTL). Предела числа продлений в коде нет.
- **Н-11. Детей узла даёт один RPC без чтения всего домена: `ListUnits(["hosts/<узел>"])` с маской `VM_WITH_SUB_UNITS | VM_WITH_PROPERTIES`.** Страниц у `ListUnits` нет: все дети узла приходят одним ответом. «≤ 2 RPC на `getTreeChildren`» достижимо только при прогретом индексе. Тогда раскладка `servers` стоит 0 RPC, а без индекса — 1 RPC на узел. Раскладка `folders` без индекса стоит `ListGroups` и страницы `ListCameras`, поэтому индекс групп и членства нужен обязательно.

**Решения владельца, которые следуют из ответов.** (1) Группа `Default` не показывается как папка: это корень домена. (2) В uid камеры консоли нужна связь с точкой доступа видеоканала: членство, привязки к архиву и детекторы ссылаются на неё, а не на `DeviceIpint` (продолжение К-2). (3) Бакенд вырезает свойства с атрибутом `secret` (`password`) из всего, что отдаёт WebUI.

## 1. Н-7. Папки дерева

**Короткий ответ.** Папка консоли — группа NGP (`axxonsoft.bl.groups.Group`). Иерархия групп и сами группы — в `GroupManager`. Членство — свойство объекта, читается через `DomainService`. В `ConfigurationService` (`ListUnits`) групп нет.

### Доказательства

**RPC `GroupManager`** (`P/groups/GroupManager.proto:78-105`, скрипт насчитал 4):

| RPC | Что делает по C++ | Страницы, поиск | Права |
|---|---|---|---|
| `ListGroups(view)` | `VIEW_MODE_DEFAULT` — плоский список всех групп с `parent`; `VIEW_MODE_TREE` — дерево от `Default`, дети в `groups` (`NBL/GroupManager.cpp:489-516`, `:597-608`) | нет: в запросе только `view` (`P/groups/GroupManager.proto:56-59`) | не проверяются, к каждой группе добавляются `permissions` текущего пользователя (`NBL/GroupManager.cpp:574-583`) |
| `BatchGetGroups(group_ids, with_sub_groups)` | группы по id, с поддеревом по флагу; неизвестные id — в `not_found_groups` (`NBL/GroupManager.cpp:518-555`) | нет | не проверяются |
| `ChangeGroups` | добавить, изменить, удалить группы; удаление забирает всё поддерево, `Default` не удаляется (`NBL/GroupManager.cpp:376-486`) | — | `FEATURE_ACCESS_DEVICES_SETUP`, иначе `PERMISSION_DENIED` (`NBL/GroupManager.cpp:567-572`) |
| `SetObjectsMembership` | добавить и убрать объекты из групп; запрос делится по узлам объектов (`NBL/GroupManager.cpp:334-373`) | — | то же |

**Группа** (`P/groups/GroupManager.proto:17-26`): `group_id` (GUID), `name`, `description`, `parent`, `groups` (дети, только в режиме дерева), `permissions` (`camera_access`, `microphone_access`, `telemetry_priority`, `acfa_access` — `P/security/GroupsPermissions.proto:8-14`).

**Иерархия.**
- Корень — группа `Default` с постоянным id `e2f20843-7ce5-d04c-8a4f-826e8b16d39c` (`NBL/ConfiguratorUtils.cpp:22`). Её имя в ответе подменяется именем домена (`NBL/GroupManager.cpp:577-581`). Если `Default` не сохранена в базе, поставщик групп подставляет пустую группу с этим id (`NBL/GroupsProvider.cpp:173-178`).
- Новая группа без `parent` получает родителя `Default` (`NBL/GroupManager.cpp:409-413`).
- Связи «родитель — ребёнок» хранятся отдельными записями `relations/Relation.*` (`NBL/GroupsProvider.cpp:115-116`). Хранилище допускает несколько родителей (`NBL/GroupsProvider.h:68-76`). Но `parent` берётся из первой найденной связи (`NBL/GroupsHelper.cpp:34-38`). А `ChangeGroups` при смене родителя помечает удалёнными все прочие связи (`NBL/GroupManager.cpp:431-450`). Итог: у группы, созданной через gRPC, ровно один родитель.
- Кэш групп обновляется при изменении записей `groups/Group.*` или `relations/Relation.*`. При сбое чтения повтор идёт через 3 с, а в ответах остаётся прежний кэш (`NBL/GroupsProvider.cpp:105-124`, `:144-162`).

**Где хранится членство.** У объекта в мета-предложениях конфигурации лежит предложение `membership` со списком строк `groups` и точкой доступа объекта. `SetObjectsMembership` переписывает этот список (`NBL/GroupManager.cpp:53-102`) и всегда добавляет `Default` (`NBL/GroupManager.cpp:88-89`). Конфигуратор камеры при сохранении делает то же самое для каждого видеоканала и источника текстовых событий (`NBL/IpintConfiguratorHelper.cpp:2757-2797`). Отсюда:

- **Член группы — точка доступа видеоканала**, а не uid `DeviceIpint`. Это `composeVideoAP(…, канал, 0)` = `hosts/<узел>/DeviceIpint.<n>/SourceEndpoint.video:<канал>:0` (`NBL/IpintConfiguratorHelper.cpp:2762`, `:1825-1828`, `NBL/UnitConfigurator.h:23`, `:25`, `:49-52`). Членами бывают и источники текстовых событий (`NBL/IpintConfiguratorHelper.cpp:2778-2796`) и объекты СКУД (`NBL/AcfaConfigurator.cpp:395-396`). Аудит отличает камеру от «компонента» (`NBL/GroupManager.cpp:183-209`).
- **Камера может быть в нескольких группах:** `groups` — множество (`NBL/GroupManager.cpp:66-89`). `Default` в нём есть всегда. Камеру без групп модель помечает предупреждением «groupless camera» (`NBL/ComponentModel.cpp:1628-1629`).
- **`ListUnits` членство не отдаёт.** Конфигуратор камеры читает `groups` только для того, чтобы сохранить их обратно (`NBL/IpintConfiguratorHelper.cpp:2142`). В `IpintListUnit.cpp` групп нет: скрипт нашёл 0 вхождений `group_ids`/`GROUPS_PROPERTY`.

**Как читать состав папки.** Модель домена переносит членство в камеру (`NBL/ComponentModel.cpp:505-513`). Конвертер кладёт его в `domain.Camera.group_ids`, оставляя только существующие группы (`NBL/ComponentConverter.cpp:252-258`). Поле заполняется при любом `view`: `fillCamera` зависит от `view` только в части дочерних объектов (`NBL/NodeService.cpp:2139-2151`). RPC — `DomainService.ListCameras` (`P/domain/Domain.proto:1070`):

- Запрос (`P/domain/Domain.proto:611-627`): `query`, `view`, `page_token`, `page_size`, `group_ids` (камера проходит, если состоит хотя бы в одной из групп), `nodes`.
- Узел NativeBL, принявший вызов, рассылает его всем доступным узлам (`NBL/DomainService.cpp:167-181`), до 50 параллельно; `page_size` по умолчанию — 1000 (`NBL/BroadcastSearch.h:193-202`).
- Каждый узел проходит свои камеры в порядке id (`CamerasSorted`). Отсеивает камеры без права хотя бы `CAMERA_ACCESS_ONLY_ARCHIVE`, затем отбирает по `group_ids` и `query`. Останавливается на `page_size` и возвращает id последней камеры как позицию (`NBL/NodeService.cpp:872-950`). Продолжение начинается со следующего id; если камеры с этим id уже нет, узел отвечает пустой страницей (`NBL/NodeService.cpp:753-772`).
- Курсор, который получает клиент, — запутанная (`ObfuscatePageToken`) строка пар «узел|позиция» (`NBL/BroadcastSearch.cpp:47-54`). Испорченный курсор — `INVALID_ARGUMENT` «Wrong page_token.» (`NBL/BroadcastSearch.h:69-74`). Если список не исчерпан, последний пакет потока несёт курсор отдельно, без камер. Когда все узлы дошли до конца, такого пакета нет (`NBL/BroadcastSearch.h:143-153`, `NBL/BroadcastSearch.cpp:21-25`).
- **Недоступный узел молча выпадает:** ошибку gRPC узла поиск принимает за конец его списка (`NBL/BroadcastSearch.h:127-130`). Признака неполного ответа нет.
- Размер страницы не точный: ответ узла пишется целиком, пока собрано меньше `page_size` (`NBL/BroadcastSearch.h:133-139`). При нескольких узлах страница бывает больше `page_size`.
- **Поиск** `query` идёт по имени, номеру, комментарию и точке доступа (`P/domain/Domain.proto:561-583`, `NBL/NodeService.cpp:664-696`). По адресу, производителю и модели он не ищет.

Объекты СКУД и прочие компоненты отбираются по группам так же: `ListAcfaComponents2` и `ListComponents` с `group_ids` (`P/domain/Domain.proto:953-963`). В 0.1 они не нужны.

**Ошибки.**

| Ситуация | Ответ | Где |
|---|---|---|
| Нет права на правку групп и состава | `PERMISSION_DENIED` | `NBL/GroupManager.cpp:567-572` |
| Нулевой или неверный GUID группы в `ChangeGroups`/`SetObjectsMembership` | `INVALID_ARGUMENT` | `NBL/GroupManager.cpp:346-349`, `:401-404` |
| Конфликт записи состава 10 раз подряд | `INTERNAL` «Max attempts reached…» | `NBL/GroupManager.cpp:271-287` |
| Менеджер групп не найден (при правке) | `UNAVAILABLE` | `NBL/GroupsHelper.cpp:10-20` |
| Неизвестный id в `BatchGetGroups` | `not_found_groups`, статус OK | `NBL/GroupManager.cpp:536-540` |
| Объект на другом узле не записан | `failed_added_objects`/`failed_removed_objects` | `NBL/GroupManager.cpp:226-253` |

Состав на своём узле записывается без проверки, что объект существует. Строка, не совпавшая с точкой доступа объекта, пропускается без ошибки (`NBL/GroupManager.cpp:73-85`, `:126-160`). Это важно для записи (1.x), а не для 0.1.

### Что значит для поддельного NGP

- Нужен сервис `GroupManager` с `ListGroups` (оба `view`) и `BatchGetGroups`. Группа `Default` с id `e2f20843-7ce5-d04c-8a4f-826e8b16d39c` и именем домена — корень; папки набора `one-domain` — её потомки.
- Нужен `DomainService.ListCameras` (серверный поток) с `group_ids`, `page_size`, `page_token` и полями камеры `access_point`, `display_name`, `display_id`, `ip_address`, `port`, `vendor`, `model`, `enabled`, `group_ids`, `device_id`. `group_ids` камеры всегда содержит `Default`.
- `access_point` камеры — `hosts/<узел>/DeviceIpint.<n>/SourceEndpoint.video:0:0`, `device_id` — `hosts/<узел>/DeviceIpint.<n>` (`NBL/ComponentConverter.cpp:135-139`).
- Курсор — непрозрачная строка; если список не исчерпан, в последнем пакете потока — пустой список камер и курсор. Конец списка — поток без пакета с курсором; на стенде — `UNVERIFIED` (П1-3).
- Флаг для тестов адаптера: «узел недоступен» — его камеры просто пропадают из ответа.

### Что значит для адаптера

- Индекс папок: `ListGroups(VIEW_MODE_DEFAULT)` целиком (1 RPC) плюс членство из `ListCameras` по всему домену. Чтение состава одной папки по запросу WebUI (`ListCameras(group_ids=[g])`) — это проход по всем камерам на каждом узле. Держать его на пути клика нельзя.
- `Default` — не папка, а корень домена. Камера, у которой в `group_ids` только `Default`, — «без папки» (`noFolder`).
- Для `getTreePaths` в раскладке `folders`: камера в нескольких группах даёт несколько цепочек — это совпадает с контрактом (`../consolem/api/BACKEND.md:233`).
- Ответ `ListCameras` при недоступном узле неполный без признака. Адаптер сверяет список узлов из `ListUnits([])` (статус узла — Н-1) и помечает данные этих узлов как устаревшие, а не удалённые.
- Права: группы видны всем, а камеры без права в `ListCameras` не попадают. Папка может оказаться «пустой» только для этого пользователя.

## 2. Н-8. Хранилища и тома для раскладки `archives`

**Короткий ответ.** Хранилище — `MultimediaStorage` под узлом, том — `ArchiveVolume` под хранилищем. Нужно 2 RPC `ListUnits`: дети узлов и затем пакет uid хранилищ. Камеры, которые пишут в хранилище, — объекты `ArchiveContext` в том же ответе.

### Доказательства

**Типы и uid** (`NBL/ArchiveConfigurator.cpp:51-52`, `:61-62`, формы uid — `:799-808`):

| Объект | `type` | uid | Родитель |
|---|---|---|---|
| Хранилище | `MultimediaStorage` | `hosts/<узел>/MultimediaStorage.<id>` | узел |
| Том | `ArchiveVolume` | `hosts/<узел>/MultimediaStorage.<id>/ArchiveVolume.<id тома>` | хранилище |
| Привязка камеры (запись) | `ArchiveContext` | `…/MultimediaStorage.<id>/ArchiveContext.<Base32 точки доступа камеры>` | хранилище |
| Репликация | `Replication` | `…/MultimediaStorage.<id>/Replication.<…>` | хранилище |

`id тома` блочного хранилища — Base32 от имени файла тома (`NBL/ArchiveConfigurator.cpp:405-408`), у объектного — `volumeId` (`:2074`).

**Хранилище под узлом.** `NodeConfigurator` добавляет укороченное хранилище для каждой конфигурации типа `MultimediaStorage` (`NBL/NodesConfigurator.cpp:192-195`). `AddStrippedArchiveUnit` (`NBL/ArchiveConfigurator.cpp:3801-3808`) через `addStrippedUnit` (`NBL/ConfiguratorUtils.cpp:272-293`) заполняет:
- `uid`;
- `access_point` = `…/MultimediaStorage.<id>/MultimediaStorage` (`NBL/ArchiveConfigurator.cpp:257-260`);
- `type`, `display_id` = `<id>`, `stripped=true`;
- `status` по свойству `enabled` предложения хранилища, `config_name` и `config_etag`;
- `display_name` — имя хранилища.

Свойств и томов нет.

**Полное хранилище** — ответ `ListUnits(["hosts/<узел>/MultimediaStorage.<id>"])` (`NBL/ArchiveConfigurator.cpp:847-939`):
- поля: `uid`, `access_point`, `type`, `display_id`, `display_name`, `status` (`:907-914`);
- свойства при `VM_WITH_PROPERTIES`: `display_name`, `enabled`, `storage_type` (`block`/`object`), `day_depth` (`:917-929`);
- дети при `VM_WITH_SUB_UNITS`: тома, привязки, репликации (`:932-938`).

**Том.**
- Блочный (`NBL/ArchiveConfigurator.cpp:1913-1934`): `type=ArchiveVolume`, `display_id` = имя файла, `status` = `ACTIVE`, если том подключается сам (`bAutoMount`). Свойство `volume_id` есть всегда, `readonly` — при `VM_WITH_PROPERTIES`. **У сетевого тома с учётной записью в свойствах `user` и `password` открытым текстом** (`:1923-1927`). Свойство `password` помечается атрибутом `secret`, но значение остаётся (`NBL/PropertyHelper.h:189-205`, `:95-110`).
- Объектный (`NBL/ArchiveConfigurator.cpp:1937-1950`): `display_id` = `label`, свойства `label`, `volume_id`, `readonly` и параметры подключения.
- Тома не укороченные (`stripped` не ставится), но приходят только внутри полного хранилища.

**Права.** Хранилище и его части обслуживаются только при `FEATURE_ACCESS_ARCHIVES_SETUP` (`NBL/ArchiveConfigurator.cpp:811-821`). Иначе ни один конфигуратор не берёт uid, и он уходит в `not_found_objects` (`NBL/ConfigurationService.cpp:584-612`). У укороченного хранилища под узлом проверки права в коде нет — `UNVERIFIED` (П1-5).

**Связь «камера → хранилище».** Три источника:
1. Дети хранилища `ArchiveContext`, по одному на привязанную камеру (`NBL/ArchiveConfigurator.cpp:2523-2556`). `display_id` = точка доступа камеры. Свойства при `VM_WITH_PROPERTIES`: `archive_ref`, `archive_name`, `camera_ref` (`NBL/ArchiveConfigurator.cpp:694-723`, имена — `NBL/UnitConfigurator.h:42`, `:44`). Права здесь не проверяются (`// TODO: check permissions`, `NBL/ArchiveConfigurator.cpp:2538`).
2. Со стороны камеры: под видеоканалом в полном описании камеры — те же `ArchiveContext` для хранилищ, куда пишет канал (`NBL/ArchiveConfigurator.cpp:3723-3753`).
3. `DomainService`: `Camera.archive_bindings` и `Archive.bindings` — только при `VIEW_MODE_FULL` (`P/domain/Domain.proto:147-161`, `:185`, `:353`; `NBL/NodeService.cpp:2145-2151`, `:2175-2179`). `DomainService.ListArchives` — список хранилищ домена страницами, как `ListCameras` (`NBL/NodeService.cpp:1018-1070`).

**Чего нет.**
- `ArchiveVolumeService` содержит один RPC `ProbeVolume`: проверить том по параметрам подключения до добавления (`P/archive/ArchiveVolumeService.proto:6-11`, `:40-45`). Для блочного тома он не реализован (`NBL/ArchiveVolumeService.cpp:84-88`).
- `ArchiveService.GetVolumesState` (`P/archive/ArchiveSupport.proto:657`) даёт состояние томов работающего хранилища, а не состав.
- Встроенное хранилище камеры (`EmbeddedStorage`) — ребёнок камеры, а не узла (`NBL/IpintConfigurator.cpp:92`, `NBL/IpintListUnit.cpp:1832`).

### Что значит для поддельного NGP

- В ответ на `hosts/<узел>` с `VM_WITH_SUB_UNITS` добавить укороченные `MultimediaStorage` по набору (`FX.archives`).
- В ответ на uid хранилища отдавать полное хранилище с томами `ArchiveVolume` (`FX.volumes`) и привязками `ArchiveContext` со свойством `camera_ref`.
- Без права `FEATURE_ACCESS_ARCHIVES_SETUP` — uid хранилища в `not_found_objects`.
- В том сетевого хранилища набора положить `password`, чтобы тест адаптера проверял, что пароль не уходит в WebUI.

### Что значит для адаптера

- Раскладка `archives`: домен → хранилища (из детей узлов, которые уже есть в индексе раскладки `servers`) → тома. Тома и привязки — одним `ListUnits` с пакетом uid всех хранилищ домена; NativeBL сам разошлёт запрос по узлам (`NBL/ConfigurationService.cpp:511-551`).
- В консоли родитель хранилища — домен, а в NGP — узел. Узел хранилища берётся из uid.
- `getTreePaths` в раскладке `archives` для камеры — по `ArchiveContext.camera_ref`. Привязок может быть несколько, поэтому и цепочек несколько.
- Ответ на пакет хранилищ несёт по одному `ArchiveContext` на каждую привязанную камеру. На большом домене это тысячи объектов: стоимость — П1-6.
- Свойства с атрибутом `secret` (`password`) в WebUI не отдавать.

## 3. Н-9. Свойства камеры и детекторы

**Короткий ответ.** Всё нужное для поиска `q` есть в укороченном описании камеры под узлом при маске `VM_WITH_PROPERTIES`; включённость там передаётся через `status`. Тот же набор, плюс членство в группах, даёт `domain.Camera`.

### Доказательства

**Укороченное описание под узлом** (`AddStrippedDeviceUnit`, `NBL/IpintConfigurator.cpp:2450-2496`). Источник — компонент подключения устройства в модели домена (`IpComponentConnectionInfo`):

| Что | Где в `UnitDescriptor` | Тип | Строки |
|---|---|---|---|
| uid, точка доступа | `uid` = `access_point` = `hosts/<узел>/DeviceIpint.<n>` | — | `:2460-2463` |
| Включена | `status`: `ACTIVE`(1) / `INACTIVE`(2) | enum | `:2471` |
| Производитель | свойство `vendor` | string | `:2476` |
| Модель | `model`, `model_display_name` | string | `:2477-2478` |
| IP-адрес | `address` | string | `:2479` |
| Порт | `port` | int32 | `:2480` |
| Номер | поле `display_id` и свойство `display_id` | string | `:2483`, `:2487`, `:2491` |
| Имя | поле `display_name` и свойство `display_name` | string | `:2484`, `:2488`, `:2492` |

Свойства — только при `VM_WITH_PROPERTIES` (`:2474`, `:2489`). Если компонента подключения нет, `status` не задан, `display_id` = номер из uid, `display_name` пуст (`:2466-2467`, `:2469`).

**Полное описание** — ответ `ListUnits(["hosts/<узел>/DeviceIpint.<n>"])` (`NBL/IpintConfigurator.cpp:303-329`). Источник — конфигурация устройства (`listBaseSettings`, `NBL/IpintConfigurator_DeviceProperties.cpp:90-118`):
- те же поля;
- свойство `enabled` (bool);
- `object_id`, `firmware`, `mac_address`, `useDefaultAuthentication`;
- **`user` и `password` открытым текстом** (`:117-118`).

Пользователь без права правки получает свойства только для чтения. Пользователь без права просмотра получает «непрозрачный» объект: без имени, номера, свойств и `status` (`NBL/IpintConfigurator.cpp:312-321`, `NBL/IpintConfiguratorHelper.cpp:2077-2106`).

**Id свойств** (константы): `address`, `port` (`NBL/IpintConfiguratorHelper.cpp:80`, `:100`); `vendor`, `model_display_name`, `model` (`../ngp.axxon/BL/NativeBL.offers/include/offers/OffersCache.h:253-255`); `display_name`, `display_id` (`NBL/UnitConfigurator.cpp:93-94`); `enabled` (`../ngp.axxon/BL/NativeBL.offers/src/OffersCache.cpp:451`). Типы задают помощники: `string` (`NBL/PropertyHelper.h:193-194`), `int32` (`:404-405`), `bool` (`:855`). Значение лежит в `value_string`/`value_int32`/`value_bool` (`P/config/PropertyDescriptor.proto:40-44`).

**Устройство и камера — разные объекты.** `DeviceIpint` — устройство. Камера NGP — его видеоканал `VideoChannel` (`NBL/IpintConfigurator.cpp:86`). У канала свои `display_name`, `display_id`, `enabled` (`NBL/IpintListUnit.cpp:601-607`, `:641`, `:657`, `:682`). `domain.Camera` описывает именно канал: `access_point` — точка доступа видеоканала. Адрес, порт, производитель, модель берутся из устройства (`NBL/ComponentConverter.cpp:121-133`), `device_id` — uid устройства (`P/domain/Domain.proto:385`). Поля `Camera`: `ip_address` (`:331`), `vendor` (`:334`), `model` (`:335`), `group_ids` (`:360`), `enabled` (`:365`).

**Детекторы.**

| Вид | `type` | Где в дереве `ListUnits` | Связь с камерой |
|---|---|---|---|
| Серверный (анализ видео/звука) | `AVDetector` | ребёнок узла: `hosts/<узел>/AVDetector.<n>` (`NBL/NodesConfigurator.cpp:173-182`); ещё раз — под потоком камеры (`NBL/DetectorConfigurator.cpp:2791-2865`) | `traits` → `camera_ref` (`NBL/DetectorConfigurator.cpp:3139`); при `VM_WITH_PROPERTIES` |
| Детектор данных приложения | `AppDataDetector` | под узлом той же ветвью (`NBL/NodesConfigurator.cpp:173-174`) и под `AVDetector` (`NBL/DetectorConfigurator.cpp:2867-2900`) | через родительский детектор |
| Встроенный в камеру | `Detector` | внутри камеры под видеоканалом (`NBL/IpintConfigurator.cpp:90`, `NBL/IpintListUnit.cpp:410-422`) | родитель — камера |

Укороченный серверный детектор (`NBL/DetectorConfigurator.cpp:3066-3091`):
- `uid` = `hosts/<узел>/AVDetector.<n>`, `access_point` = `…/EventSupplier`, `type` по uid, `display_id` = номер;
- `display_name` — из предложения детектора;
- `status` — по `enabled`.

Значения типов: `AVDetector`, `AppDataDetector`, `DeviceIpint` (`../ngp.axxon/BL/NativeBL.offers/src/OffersCache.cpp:571`, `:578`, `:580`). Ветвь `else if (… APP_DATA_DETECTOR)` в `NodeConfigurator` недостижима: тот же тип ловит первая ветвь (`NBL/NodesConfigurator.cpp:173-190`).

### Что значит для поддельного NGP

- Камеры набора под `hosts/<узел>` — `DeviceIpint` со свойствами `vendor`, `model`, `address`, `port`, `display_id`, `display_name` при `VM_WITH_PROPERTIES`; `status` по `enabled` набора.
- На полный запрос камеры — те же поля плюс `enabled` (bool) и `password` (с атрибутом `secret`) для теста вырезания.
- Детекторы набора — `AVDetector` под узлом с `traits.camera_ref` = точка доступа видеоканала камеры.

### Что значит для адаптера

- Поиск `q` по адресу, производителю и модели — по собственному индексу: `DomainService.query` этих полей не знает.
- Включённость брать из `status` укороченного описания, а не из свойства `enabled`: в укороченном его нет.
- Сопоставление «камера консоли ↔ объекты NGP» — две точки доступа: `DeviceIpint` (настройки, `ListUnits`) и видеоканал (группы, привязки, детекторы). Для одноканального устройства это одна камера консоли, для многоканального — решение К-2.
- Раскладка `detectors` строится из детей узла (`AVDetector` с `camera_ref`) без чтения каждой камеры. Встроенные детекторы требуют полного описания камеры: 1 `ListUnits` с пакетом uid.

## 4. Н-10. `RenewSession2`

**Короткий ответ.** Продлить можно только живой токен своего домена. Ответ — новый токен с новым сроком; число продлений не ограничено.

### Доказательства

**Проверка до обработчика.** Перехватчик метаданных gRPC установлен на сервер NativeBL (`../ngp.axxon/BL/NativeBL/Module.cpp:350-356`). Без токена пропускаются только 10 методов: вход, `ProclaimDomain`, `Ping`, health (`NBL/AuthMetadataProcessor.cpp:15-25`, скрипт насчитал 10). `RenewSession2` в их числе нет. Поэтому:

| Токен | Ответ | Где |
|---|---|---|
| Нет токена | `UNAUTHENTICATED` «missing auth token» | `NBL/AuthMetadataProcessor.cpp:132-137` |
| Подпись не проверена | `UNAUTHENTICATED` «invalid auth token» | `:151-156` |
| **Истёк** | `UNAUTHENTICATED` «expired auth token» | `:158-162` |
| **Другого домена или свободного узла** | `UNAUTHENTICATED` «invalid audience» | `:165-174`; правило — `CIS/SecurityManagerCommon/src/JWT.cpp:548-575` |
| Нет активных ролей | `PERMISSION_DENIED` «no active roles» | `NBL/AuthMetadataProcessor.cpp:176-181` |
| Узел ещё входит в домен | `UNAVAILABLE` | `NBL/AuthMetadataProcessor.cpp:106-111` |

**Токен другого узла того же домена принимается.** При входе адресат токена — домен без узла (`CIS/SecurityManager/SecurityManagerImpl.cpp:801-811`, `CIS/SecurityManagerCommon/src/JWT.cpp:532-538`). `VerifyAudience` сверяет узел, только если он задан (`CIS/SecurityManagerCommon/src/JWT.cpp:568-573`). Тест NGP прямо проверяет, что токен узла 1 принимается узлом 2 того же домена (`../ngp.axxon/CIS/SecurityManager/tests/TestTokenManager.cpp:126-142`). Комментарий proto говорит то же (`P/auth/Authentication.proto:299-301`).

**Обработчик** (`NBL/AuthenticateService.cpp:755-823`) вызывает `SecurityManager.RenewSession2` (`CIS/SecurityManager/SecurityManagerImpl.cpp:831-887`):
- пользователь удалён — исключение `invalid user` (`:840-842`) → обработчик ловит `std::exception` и отвечает `error_code=1` (`GENERAL_ERROR`) при статусе OK (`NBL/AuthenticateService.cpp:778`, `:815-822`);
- пользователь заблокирован — `4`; IP запрещён — `5`; запрет по времени — `11` (`CIS/SecurityManager/SecurityManagerImpl.cpp:844-860`, `NBL/AuthenticateService.cpp:792-806`);
- другой тип клиента, чем при входе на этом узле, — `1` и `error_description.incorrect_client_type=true` (`CIS/SecurityManager/SecurityManagerImpl.cpp:872-878`, `NBL/AuthenticateService.cpp:807-813`).

**Что возвращает.** Новый токен с той же сессией (`sid`) и тем же адресатом (`CIS/SecurityManager/SecurityManagerImpl.cpp:862-863`). Роли берутся заново, издатель — узел, который продлил. Срок — «сейчас + TTL» (`CIS/SecurityManager/TokenManager.cpp:40-56`). Ответ заполняет тот же `fillResponse`, что и вход: `token_value`, `expires_at` в формате Н-2, `expires_in`, `user_id`, `roles_ids` (`NBL/AuthenticateService.cpp:931-955`).

**Бесконечное продление.** В `RenewSession2` нет проверки возраста сессии или числа продлений (`CIS/SecurityManager/SecurityManagerImpl.cpp:831-887`), и `IssueToken` не ограничивает срок ничем, кроме TTL. По коду цепочку можно продлевать бесконечно, пока каждый токен жив. Старый токен при продлении не отзывается: кода отзыва в `RenewSession2` нет — `UNVERIFIED` (П1-9).

### Что значит для поддельного NGP

- `RenewSession2` с истёкшим токеном — статус gRPC `UNAUTHENTICATED` с текстом «expired auth token», без тела. С чужим доменом — `UNAUTHENTICATED` «invalid audience».
- Живой токен — новый токен, `expires_at` = сейчас + TTL, тот же `user_id`. TTL поддельного NGP настраивается, чтобы тест мог дождаться истечения.
- Токен экземпляра А принимается на «узле» Б того же домена.

### Что значит для адаптера

- Продлевать заранее: за 60 с до `expires_at` (`notes/14-работа/ngp-подключение.md:121`). Истёкший токен продлить нельзя — только новый вход.
- Различать: `UNAUTHENTICATED` (токен мёртв — новый вход З-1), `error_code` ≠ 0 при OK (учётка заблокирована или удалена — `403` в WebUI), `UNAVAILABLE` (повтор с задержкой).
- Повтор продления безопасен: каждый успешный вызов даёт новый токен той же сессии. Повторять только при `UNAVAILABLE`/`DEADLINE_EXCEEDED`, не дольше срока текущего токена.

## 5. Н-11. Дети одного узла без чтения домена

**Короткий ответ.** Да: один `ListUnits(["hosts/<узел>"], VM_WITH_SUB_UNITS | VM_WITH_PROPERTIES)`. Страниц и отбора по типу у `ListUnits` нет. На `getTreeChildren` при прогретом индексе нужно 0 RPC.

### Доказательства

**Маска `display_mode`** (`P/config/ConfigurationService.proto:125-132`, скрипт: 5 значений). `0` — всё; иначе каждый бит включает своё: свойства (`0x1`), диапазоны (`0x2`, включают и свойства), дети (`0x4`), шаблоны создания (`0x8`) (`NBL/UnitConfigurator.cpp:29-58`). Дети узла получают ту же маску (`NBL/NodesConfigurator.cpp:166`, `RequestedUnit {fullServiceId, reqUnit.displayMode}`). Значит:

| Маска | Что приходит на `hosts/<узел>` |
|---|---|
| `0x4` | узел и укороченные дети без свойств: uid, `type`, `display_id`, `display_name`, `status`, `stripped=true` |
| `0x5` | то же плюс свойства детей (у камеры — адрес, производитель, модель, порт, номер, имя) |
| `0` | всё, включая шаблоны создания (`factory`) |

**Поля `UnitDescriptor` для дерева.**
- `stripped=true` — «описание неполное, запроси отдельно», а не «детей нет» (Н-1).
- `units` — дети, только при бите `0x4`.
- `status` — включённость ребёнка.

Признака «есть дети» нет. Для `hasChildren` нужен либо запрос ребёнка, либо знание вида: у хранилища тома есть почти всегда, у камеры — потоки и детекторы.

**Страниц нет.**
- `ListUnitsRequest` — только `unit_uids` и `display_mode`; в комментарии стоит «Add paging» как несделанное (`P/config/ConfigurationService.proto:134-146`).
- `ListUnitsStream` режет на порции список запрошенных uid (по 100), а не детей одного uid (`NBL/ConfigurationService.cpp:1760-1785`, `:100`).
- Все дети узла — один ответ. Его размер на узле с тысячами камер упирается в предел сообщения gRPC клиента — `UNVERIFIED` (П1-11).

**Порядок.** Дети идут в порядке имён конфигураций узла (`NBL/NodesConfigurator.cpp:158-159`). Ответ на пакет uid собирается из множества (`unordered_set`) и частей от разных узлов (`NBL/ConfigurationService.cpp:511-551`). Порядок ответа не задан, поэтому стабильный порядок страниц консоли задаёт индекс бакенда.

**Сколько RPC.**

| Запрос WebUI | Индекс прогрет | Индекс холодный |
|---|---|---|
| `servers`, верх (домен) | 0 | 1: `ListUnits([])` |
| `servers`, дети домена (серверы) | 0 | 1: `ListUnits([])` |
| `servers`, дети сервера | 0 | 1: `ListUnits(["hosts/<узел>"], 0x5)` |
| `servers`, дети камеры | 0 | 1: `ListUnits(["…/DeviceIpint.<n>"], 0x5)` |
| `archives`, дети хранилища (тома) | 0 | 1: `ListUnits(["…/MultimediaStorage.<id>"], 0x5)` |
| `folders`, верх и подпапки | 0 | 1: `ListGroups` |
| `folders`, состав папки | 0 | ≥ 1: `ListCameras(group_ids=[g])` — проход по всем камерам каждого узла, страница за страницей |
| `detectors`, дети домена | 0 | 1 на узел или 1 пакетом: `ListUnits(["hosts/<у1>", …], 0x5)` |

**Построение индекса при старте:** `ListUnits([])` (1). Затем `ListUnits` пакетом всех узлов с `0x5` (1). Затем пакет всех хранилищ (1), `ListGroups` (1) и `ListCameras` страницами по 1000 (⌈камер/1000⌉, на `one-domain` — 1). Итого на `one-domain` — 5 RPC. Полные описания камер (потоки, встроенные детекторы) в индекс при старте не входят.

### Что значит для поддельного NGP

- Учитывать маску: при `0x4` — дети без свойств, при `0x5` — со свойствами. Поддельный NGP уже отдаёт детей узла (П0-13); учитывает ли он маску, в этой заметке не проверялось. Добавить свойства камеры и хранилища.
- Не давать страниц в `ListUnits`: если тест ждёт страниц от NGP, он проверяет не то.
- Счётчик RPC по методам — для порога «≤ 2 RPC на `getTreeChildren`» (план 0.1, раздел 4).

### Что значит для адаптера

- Порог «≤ 2 RPC» выполним только с индексом: страницы, `parentCount` и `cursor` консоли — из индекса, NGP их не даёт.
- Раскрытие объекта, детей которого нет в индексе (камера: потоки, встроенные детекторы), — 1 RPC `ListUnits` на uid. Укладывается в порог.
- Индекс живёт без событий до 0.3, значит, устаревает. Срок перечитывания (например, по клику на узел старше N секунд) — решение плана 0.1, а не NGP.

## 6. Строки, добавленные в «Проверки на стенде»

| № | Что проверить |
|---|---|
| П1-1 | `ListGroups(VIEW_MODE_DEFAULT)` на стенде: есть ли группа `Default` с id `e2f20843-…` и именем домена; `parent` у её детей |
| П1-2 | `ListCameras(group_ids=[g])`: состав папки; `group_ids` камеры содержит `Default`; `access_point` — `…/SourceEndpoint.video:0:0` |
| П1-3 | Курсор `ListCameras`: форма последнего пакета потока; курсор после конца; страница больше `page_size` при двух узлах |
| П1-4 | `ListCameras` при недоступном втором узле: камеры узла молча пропадают, статус OK |
| П1-5 | `ListUnits(["hosts/<узел>"])` пользователем без `FEATURE_ACCESS_ARCHIVES_SETUP`: есть ли укороченные `MultimediaStorage` |
| П1-6 | Размер и время ответа `ListUnits` на пакет всех хранилищ с тысячами `ArchiveContext` |
| П1-7 | Пароль сетевого тома и камеры в свойствах `ListUnits` администратора (`password` с атрибутом `secret`) |
| П1-8 | `RenewSession2` с истёкшим токеном и с токеном другого домена — `UNAUTHENTICATED` |
| П1-9 | Действует ли старый токен после `RenewSession2` до своего срока |
| П1-10 | `RenewSession2` на узле Б токеном узла А при выключенном узле А |
| П1-11 | Размер ответа `ListUnits(["hosts/<узел>"], 0x5)` на узле с 1000+ камер; не упирается ли он в предел сообщения gRPC 4 МБ |
| П1-12 | Членство многоканального устройства: у каждого канала свои `group_ids` |

## 7. Самопроверка скриптом

Скрипт `docs/dev-notes/работа/ngp_answers_01_audit.py` (Python stdlib) делает три вещи:
- считает перечисления, на которые опирается заметка;
- сверяет 67 опорных утверждений с текстом строк NGP;
- проверяет каждую ссылку `путь:строка` заметки: файл есть, строки в пределах файла.

Вывод — `docs/dev-notes/работа/ngp_answers_01_audit.out.txt`.

```text
== Перечисления ==
GroupManager: RPC 4: ListGroups, BatchGetGroups, ChangeGroups, SetObjectsMembership
EUnitDisplayMode: значений 5: VM_FULL=0x000, VM_WITH_PROPERTIES=0x001, VM_WITH_PROPERTY_RANGES=0x002, VM_WITH_SUB_UNITS=0x004, VM_WITH_FACTORY=0x008
ListUnitsRequest: полей 2: unit_uids, display_mode
ListCamerasRequest: полей 7: query, view, page_token, page_size, group_ids, nodes, filter
Camera: полей 40; нужные заметке есть: access_point=да, display_name=да, display_id=да, ip_address=да, port=да, vendor=да, model=да, group_ids=да, enabled=да, device_id=да, archive_bindings=да, detectors=да
Методы без токена: 10; RenewSession2 среди них: нет
IpintListUnit.cpp: вхождений group_ids/GROUPS_PROPERTY: 0
ArchiveVolumeService: RPC 1: ProbeVolume

== Опорные утверждения == (построчно — в .out.txt)
Всего опор: 67, расхождений: 0

== Ссылки заметки == (построчно — в .out.txt)
Всего ссылок-диапазонов: 194, ошибок: 0
```

## 8. Источники и ревизии

| Репозиторий | Ветка | Коммит | Рабочее дерево |
|---|---|---|---|
| ngp.axxon | `task/ai-bootstrap` | `13eb1a57fb` | чистое (0 изменений) |
| consolem | `main` | `590e3cc` | чистое (0 изменений) |

Ревизия ngp.axxon совпадает с заданием и с `docs/dev-notes/ngp-ответы-0.0.md`.
