# Ответы исследователя NGP к прототипу 1.3а: маска приватности и потеря узла (Н-75…Н-76)

Вопросы — `docs/plans/1.3а-контракт-0.35.md:147-152`, задача Q4. Н-75 нужен задаче M1: свойству `privacyMasks`, адаптеру и поддельному NGP. Н-76 нужен Р-3 и решению В-70; поведение бакенда здесь не выбирается.

Сокращения: `NBL` = `../ngp.axxon/BL/NativeBL`, `P` = `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`, `IS` = `../ngp.axxon/CIS/InfraServer`. Скрипт самопроверки — `docs/dev-notes/работа/ngp_answers_1.3a_audit.py`.

Термины. Пакет конфигурации — запись репозитория NGP, которая хранит устройство и его дочерние объекты. Предложение (offer) — описание объекта, которое драйвер публикует в топологию NativeBL. `ListUnitsStream` возвращает снимок объектов порциями; это не подписка на изменения.

## 0. Краткий вывод

- **Н-75: да, запись есть, но не одним свойством камеры.** Каждая область — дочерний `PrivacyMask` видеоканала. Клиент добавляет, меняет и удаляет такие объекты через `ChangeConfig`. Полигон передаётся в `value_simple_polygon`, тип — целым `privacy_mask_type`: 0 — `Default`, 1 — `Mosaic`. NativeBL требует минимум 3 точки и допускает 100 областей; верхнего предела 64 точки и проверки координат 0–1 в пути записи нет. Удаление всех областей — удаление их объектов по uid.
- **Н-75, события: частично.** Новая ревизия пакета устройства видна в `config_etag`, а `DomainNotifier` отдаёт `ConfigChangedEvent`. `ListUnitsStream` событий не передаёт. `CameraChangedEvent` нельзя считать гарантированным сигналом правки только маски: хэш камеры не включает маски.
- **Н-76: частично.** Внешний клиент получает состояние каждого узла через `EnumerateNodes` и локальное `HostStatusChangedEvent`. При недоступности удалённого узла чтение его uid даёт `unreachable_objects`, а не общий сбой gRPC и не удаление объектов. После возвращения узла новый RPC снова читает сохранившуюся конфигурацию. Отдельных публичных понятий «центр домена», «свой кластер» и события `domain.link` в проверенном API нет.

## 1. Н-75. Маска приватности камеры

**Вопрос brief.** «Как внешний клиент NativeBL записывает `privacy_mask` камеры (`Camera.privacy_mask = 40`): через `ConfigurationService.ChangeConfig` свойствами камеры или иначе; имя свойства и формат строки `id|…` — обратная сторона чтения `ComponentConverter.cpp` и `Config::getPrivacyMaskInfo`. Нужно знать единицы координат многоугольника и тип маски; пределы числа точек и областей; как удалить все маски и что NGP делает с пустым списком; приходит ли изменение маски событием в `ListUnitsStream` и меняется ли `config_etag`; где ещё маска читается и чем эти пути отличаются.»

**Короткий ответ.** Да, `ChangeConfig` записывает маски, но каждая маска является объектом `PrivacyMask` под `VideoChannel`. Свойство `privacy_mask` принимает `SimplePolygon`, а не строку JSON и не список всех областей. Строка `id|JSON` существует только во внутреннем предложении для модели `ListCameras`.

### 1.1. Объекты и вызовы записи

NativeBL объявляет тип `PrivacyMask` и свойства `privacy_mask`, `privacy_mask_type` (`NBL/IpintConfigurator.cpp:86-105`). Обработчик `ChangeConfig` передаёт каждый вложенный объект `added.units` в конфигуратор родителя (`NBL/ConfigurationService.cpp:2695-2729`, `:2764-2769`). Для `PrivacyMask` родителем должен быть uid видеоканала: NativeBL извлекает номер канала из пути родителя и вызывает `AddPrivacyMask` (`NBL/IpintConfigurator.cpp:577-634`).

| Действие | Что передаёт клиент | Что делает NativeBL |
|---|---|---|
| Добавить область | `added`: родитель `hosts/<узел>/<устройство>/VideoChannel.<канал>`, вложенный `Unit.type="PrivacyMask"` | Генерирует UUID маски, сохраняет полигон и тип, возвращает полный uid в `response.added` (`NBL/VisualElementHelper.cpp:1432-1456`, `P/config/ConfigurationService.proto:218-219`). |
| Изменить область | `changed`: uid `…/VideoChannel.<канал>/PrivacyMask.<UUID>` и оба свойства | Находит параметр по UUID и заменяет сохранённое значение (`NBL/IpintChangeUnit.cpp:928-954`). |
| Удалить область | `removed`: uid этой `PrivacyMask` | Удаляет параметр маски из канала (`NBL/IpintConfigurator.cpp:1173-1218`). |
| Удалить все области | По одному элементу `removed` на каждую существующую маску | Общего свойства-списка нет; пустой `removed` ничего не удаляет. Форма запроса — `P/config/ConfigurationService.proto:199-209`. |

Пример добавления области с координатами в долях кадра:

```proto
added: {
  uid: "hosts/Server1/DeviceIpint.5/VideoChannel.0"
  units: {
    type: "PrivacyMask"
    properties: {
      id: "privacy_mask"
      value_simple_polygon: {
        points: { x: 0.1 y: 0.2 }
        points: { x: 0.3 y: 0.2 }
        points: { x: 0.3 y: 0.4 }
      }
    }
    properties: { id: "privacy_mask_type" value_int32: 1 }
  }
}
```

`Property.value_simple_polygon` имеет тип `primitive.SimplePolygon` (`P/config/Property.proto:17-55`). Клиентский uid вложенного объекта не задаёт идентификатор маски: `SavePrivacyMask` сам вызывает `GenerateUUIDString` и строит uid из нового имени (`NBL/VisualElementHelper.cpp:1445-1456`).

При изменении без `privacy_mask_type` NativeBL ставит тип `Default`: он создаёт новое значение и читает тип с умолчанием 0 (`NBL/IpintChangeUnit.cpp:947-952`). Поэтому изменение только полигона без сохранения типа теряет `Mosaic`.

### 1.2. Внутренняя строка `id|JSON`

`PrivacyMaskToValue` сериализует весь `PrivacyMask` через protobuf `MessageToJsonString` (`NBL/VisualElementHelper.cpp:258-270`, `:1427-1429`). При построении предложения NativeBL соединяет UUID и JSON через `|` и кладёт строки в `privacy_masks` (`NBL/IpintConfiguratorHelper.cpp:2847-2862`).

Пример строки после добавления из раздела 1.1:

```text
7e5a6f62-43dc-4a0f-b68d-e31c08b1305b|{"type":"Mosaic","value":{"points":[{"x":0.1,"y":0.2},{"x":0.3,"y":0.2},{"x":0.3,"y":0.4}]}}
```

UUID здесь условный. Форма JSON следует из proto: `type=2`, `value=3`, а `value.points` содержит `double x/y` (`P/primitive/Primitives.proto:9-13`, `:112-127`). При чтении `ListCameras` NativeBL делит строку по `|`, разбирает вторую часть через `JsonStringToMessage` и переносит её в `CameraPrivacyMask` (`NBL/ComponentConverter.cpp:159-176`, `NBL/PropertyHelper.cpp:524-534`).

### 1.3. Координаты, тип и пределы

| Правило контракта | Что делает NGP | Доказательство |
|---|---|---|
| 3–64 точки | Меньше 3 точек даёт `CONFIG_ERROR_INVALID_ARGUMENT`. Верхнего предела 64 в `privacyMaskToString` и чтении `SimplePolygon` нет; этот путь не отклоняет 65 и больше точек. | `NBL/VisualElementHelper.cpp:258-270`, `NBL/PropertyHelper.cpp:536-542`. |
| Доли кадра 0–1 | NativeBL передаёт `double x/y` без масштабирования. Factory использует доли 0.4 и 0.5 для маски по умолчанию. Проверки диапазона 0–1 в записи нет. | `NBL/VisualElementHelper.cpp:857-873`, `NBL/VisualElementHelper.cpp:1440-1452`. |
| Не больше 16 областей | NativeBL допускает 100 областей. Добавление 101-й даёт `CONFIG_ERROR_INVALID_ARGUMENT`; factory новой маски исчезает уже при 100. | `NBL/VisualElementHelper.cpp:30-32`, `:1422-1438`, `NBL/IpintListUnit.cpp:762-768`. |
| `null` / пустой список — удалить все | Спискового свойства для записи нет. Клиент удаляет каждый `PrivacyMask` через `removed`. Пустой список точек не означает удаление: он не проходит минимум 3 точки. | `NBL/IpintConfigurator.cpp:1203-1218`, `NBL/VisualElementHelper.cpp:258-262`. |
| Тип маски | Публичный `PrivacyMask.MaskType` содержит только `Default=0` и `Mosaic=1`. В записи любое ненулевое `privacy_mask_type` превращается в `Mosaic`; 0 и пропуск означают `Default`. | `P/primitive/Primitives.proto:117-127`, `NBL/VisualElementHelper.cpp:1447-1452`. |

Пределы конкретного драйвера и применение нестандартных координат этим кодом не доказываются.

### 1.4. Два пути чтения

| Путь | Откуда берёт значение | Что получает клиент |
|---|---|---|
| `ListCameras` → `Camera.privacy_mask` | Предложение `PrivacyMask` со строками `privacy_masks`; компонент камеры читает его отдельно (`NBL/ComponentModel.cpp:484-489`). | Список `{id, value: PrivacyMask}`. Неверная строка или JSON молча пропускаются (`NBL/ComponentConverter.cpp:159-176`). |
| `ListUnitsStream` на видеоканал с `VM_WITH_SUB_UNITS` | `metaParams` канала в пакете устройства | Дочерние `PrivacyMask.<UUID>` с типизированными свойствами `privacy_mask` и `privacy_mask_type` (`NBL/IpintListUnit.cpp:533-560`, `:759-760`). |
| `ListUnitsStream` на uid одной маски | Тот же `metaParams`, поиск по UUID | Один `Unit` с теми же свойствами; при запросе диапазонов тип получает варианты 0/1 (`NBL/IpintListUnit.cpp:342-386`). |

Таким образом, `ListCameras` зависит от обновления предложений топологии, а `ListUnitsStream` читает конфигурацию пакета. Для `ListCameras` есть ещё одно отличие: у неполной (`incomplete`) камеры `fillCamera` возвращается до заполнения масок (`NBL/ComponentConverter.cpp:197-202`, `:223-227`).

### 1.5. События и `config_etag`

`ListUnitsStream` только разбивает ответ на порции и вызывает обычный `ListUnits` для каждой части (`P/config/ConfigurationService.proto:154-179`, `:420-430`; `NBL/ConfigurationService.cpp:1760-1826`). Событие изменения в этом RPC не появляется.

Запись маски меняет пакет `DeviceIpint` и фиксируется через `CommitAsync` (`NBL/ConfigurationService.cpp:2497-2506`, `:2542-2549`). Репозиторий порождает событие с новой ревизией пакета (`IS/ConfigRepo.cpp:818-855`), а `DomainNotifier` преобразует его в `ConfigChangedEvent` с `name`, `action` и `etag` (`NBL/EventTransform.cpp:1729-1748`). Поля события объявлены в `P/events/Events.proto:2067-2100`.

При новом чтении `ListUnitsStream` NativeBL заполняет `config_etag` из версии этого пакета у всех неукороченных детей (`NBL/IpintConfigurator.cpp:275-290`, `NBL/ConfiguratorUtils.cpp:295-314`). Поэтому после успешной записи маски ревизия пакета и видимый `config_etag` обновляются.

Правка только маски не гарантирует `CameraChangedEvent`. Топология сравнивает хэш компонента до и после загрузки предложений (`NBL/TopologyProvider.cpp:383-425`), но `Camera::CalculateHash` не включает `m_privacyMasks` (`NBL/ComponentModel.cpp:346-389`). Для инвалидации маски остаётся событие пакета; при удалении NativeBL также ставит драйверу перезапуск, потому что ветка `PrivacyMask` не задаёт `groupName` (`NBL/IpintConfigurator.cpp:1143-1162`, `:1203-1218`; `NBL/IpintConfiguratorHelper.h:505-512`).

### 1.6. Что значит для адаптера и поддельного NGP

- Источник записи есть. Адаптеру нужно сопоставлять список контракта с дочерними `PrivacyMask`: новые элементы идут в `added`, существующие — в `changed` по сохранённому UUID, отсутствующие — в `removed`.
- В `added` и `changed` полигон передаётся как `value_simple_polygon`; тип надо передавать при каждой правке, иначе NGP вернёт `Default`.
- Поддельный NGP должен генерировать UUID, возвращать uid в `response.added`, отклонять меньше 3 точек, применять предел 100 и не добавлять собственные пределы 64 точки или 16 областей.
- Для чтения подделка должна поддержать оба представления: детей `PrivacyMask` в `ListUnitsStream` и `Camera.privacy_mask` в `ListCameras`. Событие правки — `ConfigChangedEvent` пакета устройства, а не сообщение в `ListUnitsStream`.
- Контрактные пределы 64 точки и 16 областей строже найденных правил NativeBL. Их происхождение и необходимость дополнительной проверки остаются на стороне контракта, а не поддельного NGP.

### 1.7. Проверить на стенде

- **П13а-1.** Добавить, изменить и удалить `PrivacyMask` через показанные `ChangeConfig`; сверить `response.added`, оба пути чтения, `ConfigChangedEvent`, `config_etag` и наличие `CameraChangedEvent` при правке только маски.
- **П13а-2.** Проверить 2, 3, 64 и 65 точек, 16 и 100 областей, координаты вне 0–1 и нечисловые значения. Отдельно отметить ограничения конкретного драйвера.
- **П13а-3.** Удалить все маски одним групповым `ChangeConfig.removed`; проверить пустой результат в `ListUnitsStream` и `ListCameras`, перезапуск драйвера и задержку обновления предложения.
- **П13а-4.** Изменить только полигон без `privacy_mask_type` и подтвердить сброс `Mosaic` в `Default`; проверить значения типа вне 0/1.

## 2. Н-76. Потеря связи с узлом домена

**Вопрос brief.** «Что видит внешний клиент NativeBL, когда узел кластера (домена) пропадает или возвращается: события потока объектов (`ListUnitsStream`), ошибка gRPC, состояние узла (RPC или поле объекта); остаются ли объекты пропавшего узла в `ListUnitsStream` и в `ListUnits*` после переподключения; есть ли отдельное понятие “центр домена” и “свой кластер” у NGP. Нужна таблица “событие NGP → что видит клиент → ссылка C++” для будущего поддельного NGP.»

**Короткий ответ.** Частично. NGP даёт состояние каждого узла, но не событие связи всего домена. Потеря удалённого узла не означает удаление его конфигурации. Конкретный запрос объектов этого узла возвращает `unreachable_objects`, а событие узла приходит отдельно через `DomainNotifier`.

### 2.1. Что видит внешний клиент

Локальный `NodeStatesWatchdog` получает от домена полный `EnumerateHostStatuses` и сравнивает новый список со снимком (`NBL/NodeStatesWatchdog.cpp:393-427`, `:494-552`). Он публикует `HostStatusChangedEvent` на своём узле; этот тип строго локален и не пересылается как событие удалённого узла (`NBL/DomainNotificationService.cpp:38-68`). Начальный снимок клиент получает через `EnumerateNodes` (`NBL/DomainManager.cpp:201-212`).

| Событие NGP | Что видит клиент | Ссылка |
|---|---|---|
| Узел остался в `EnumerateHostStatuses` со статусом `STOPPED` или `CRASHED` | Локальный `DomainNotifier.PullEvents` отдаёт `HostStatusChangedEvent` с `node_name` и тем же статусом. Новый `EnumerateNodes` сохраняет узел в `nodes` и показывает `STOPPED`/`CRASHED`. | `NBL/NodeStatesWatchdog.cpp:439-475`, `:501-531`; `NBL/DomainManager.cpp:41-60`, `:104-126`. |
| Узел исчез из `EnumerateHostStatuses` | Watchdog заменяет статус на `HOST_STOPPED`, отправляет событие и удаляет узел из своего снимка. Следующий `EnumerateNodes` его уже не содержит. | `NBL/NodeStatesWatchdog.cpp:534-552`, `:572-601`. |
| Узел вернулся в списке | Клиент получает `HostStatusChangedEvent` с фактическим новым статусом, обычно `HOST_STARTED`; `EnumerateNodes` снова содержит узел. | `NBL/NodeStatesWatchdog.cpp:501-531`; поля события — `P/events/Events.proto:1682-1706`. |
| Домен читает дерево при известном неактивном узле | Дочерний узел домена получает `UNIT_STATUS_INACTIVE`; если watchdog удалил узел из снимка, дочерний узел исчезает из этого списка. Это не событие удаления пакетов устройств. | `NBL/DomainConfigurator.cpp:208-239`. |
| Клиент вызывает `ListUnits`/`ListUnitsStream` для uid недоступного удалённого узла | Внешний RPC сохраняет статус OK. Запрошенные uid попадают в `unreachable_objects`; ответы доступных узлов сохраняются. | `NBL/ConfigurationService.cpp:135-144`, `:511-553`; `NBL/SendFanoutRequest.h:39-52`, `NBL/FanoutCall.h:81-99`. |
| То же в потоковом варианте | `ListUnitsStream` делит исходный список на порции, использует тот же обработчик ошибки fanout и возвращает `unreachable_objects` в порции. Это не уведомление об изменении и не обязательный обрыв всего потока. | `NBL/ConfigurationService.cpp:1760-1826`. |
| Узел снова доступен | Новый `ListUnits`/`ListUnitsStream` снова маршрутизирует запрос по имени узла и возвращает объекты, если их пакеты остались в репозитории. Сам watchdog не удаляет пакеты и не порождает `ConfigChangedEvent REMOVED` для них. | `NBL/ConfiguratorUtils.cpp:450-462`, `NBL/ConfigurationService.cpp:518-544`; действия watchdog — `NBL/NodeStatesWatchdog.cpp:494-552`. |
| Пропал сам NativeBL, к которому подключён клиент | Клиент теряет этот gRPC-канал и текущие RPC. Точный статус, момент обрыва и поведение уже открытого `ListUnitsStream` по коду сервера не определяются — **UNVERIFIED**. | Проверка на стенде П13а-5. |

`Node.state` поддерживает `STARTED`, `STOPPED`, `CRASHED`, `ALIEN`, `FORBIDDEN` и `UNKNOWN` (`P/domain/DomainManager.proto:46-68`). `HostStatusChangedEvent` передаёт похожий набор в другом перечислении (`P/events/Events.proto:1690-1705`). Поля `config_etag` у события узла нет.

Недоступность узла и отсутствие объекта надо различать: первая даёт `unreachable_objects`, вторая — `not_found_objects` (`P/config/ConfigurationService.proto:166-179`). Само состояние `STOPPED` не подменяет результат чтения: fanout заполняет `unreachable_objects` только при фактической ошибке вызова узла (`NBL/SendFanoutRequest.h:47-52`, `NBL/FanoutCall.h:81-92`).

### 2.2. «Центр домена» и «свой кластер»

В публичной модели `EnumerateNodes` есть `Domain {name, display_name, activated}` и списки узлов своего домена, свободных и чужих. У `Node` нет роли центра, признака кластера или адреса центра (`P/domain/DomainManager.proto:39-97`). NativeBL распределяет узлы по этим спискам только по `DomainName` (`NBL/DomainManager.cpp:104-126`).

Проверенные proto домена и реализация `DomainManager` не содержат `domain.link`, `center`, `cluster`, `master` или `leader`. Поэтому отдельного события «потеряна связь с центром домена» в этом API не найдено. Есть наблюдение за состоянием отдельных узлов и есть обрыв подключения к конкретному NativeBL.

### 2.3. Что значит для адаптера и поддельного NGP

- Начальное состояние узлов даёт `EnumerateNodes`; изменения — локальные `HostStatusChangedEvent`. Поддельный NGP должен различать `STOPPED`/`CRASHED` в списке и полное исчезновение узла из него.
- При отказе удалённого узла подделка должна сохранять объекты в наборе, возвращать их uid в `unreachable_objects` и не создавать события удаления конфигурации. После восстановления новый RPC снова отдаёт те же объекты.
- `ListUnitsStream` не должен синтезировать событие потери узла. Для него достаточно обычных порций ответа; отдельный сигнал идёт через `DomainNotifier`.
- Прямого источника `domain.link` не найдено. Соответствие контрактного события состоянию одного узла, исчезновению узла из снимка или обрыву текущего NativeBL остаётся вопросом В-70, а не выводом из имени события.

### 2.4. Проверить на стенде

- **П13а-5.** На домене минимум из двух узлов остановить и вернуть удалённый узел. Записать `HostStatusChangedEvent`, повторные `EnumerateNodes`, дерево домена и `ListUnitsStream` до, во время и после отказа. Отдельно проверить случай, когда узел имеет статус `STOPPED`, и случай, когда он исчезает из списка.
- **П13а-6.** Во время отказа читать смешанный список uid двух узлов. Проверить статус внешнего RPC, состав `units`/`unreachable_objects`, сохранение конфигурации и отсутствие `ConfigChangedEvent REMOVED`.
- **П13а-7.** Разорвать соединение с входным NativeBL при открытом `ListUnitsStream` и `DomainNotifier.PullEvents`. Зафиксировать коды gRPC, завершение потоков и состояние после нового подключения к другому узлу.

## 3. Итог для планировщика

| Вопрос | Ответ | RPC | Что воспроизвести в поддельном NGP; что поправить в плане |
|---|---|---|---|
| Н-75 | Да, запись есть как дочерние `PrivacyMask`; ограничения NGP отличаются от контракта | `ChangeConfig`, `ListUnitsStream`, `ListCameras`, `DomainNotifier.PullEvents` | Добавление/правка/удаление по uid, генерация UUID, минимум 3 точки, максимум 100 областей, оба представления чтения, `ConfigChangedEvent` и новый `config_etag`. M1 нельзя свести к записи одного строкового свойства камеры. |
| Н-76 | Частично: есть состояния узлов и `unreachable_objects`, прямого `domain.link` нет | `EnumerateNodes`, `DomainNotifier.PullEvents`, `ListUnits`, `ListUnitsStream` | События и снимки узлов, сохранение конфигурации при offline, частичный ответ с `unreachable`, восстановление чтения. Р-3 оставить отложенным по В-70 до многоузлового стенда. |

## 4. Открытые вопросы

Новых вопросов нет. Выбор источника контрактного `domain.link` остаётся в границах существующего В-70.

## 5. Самопроверка

Команда: `python3 docs/dev-notes/работа/ngp_answers_1.3a_audit.py > docs/dev-notes/работа/ngp_answers_1.3a_audit.out.txt`. Итог: опор 66, расхождений 0; ссылок-диапазонов 81, ошибок 0.

При рецензии исправлены два пути: `response.added` ссылается на proto, а чтение `value_simple_polygon` — на `PropertyHelper.cpp`. Отдельно проверено, что `ListUnitsStream` не назван подпиской, `CameraChangedEvent` не выдан за гарантированное событие маски, а исчезновение узла из `EnumerateNodes` не выдано за удаление его конфигурации.

## 6. Источники и ревизии

| Репозиторий | Ветка | Коммит | Рабочее дерево до задачи |
|---|---|---|---|
| `../ngp.axxon` | `task/ai-bootstrap` | `13eb1a57fb` | чистое; совпадает с пином proto |
| `../consolem` | `main` | `5c3d80f` | чистое |
| `../server-vms-course` | `main` | `81244832f` | 2034 изменения |
| configurator-backend | `kimi/ngp-p13a` | `d63afd9` | чистое |
