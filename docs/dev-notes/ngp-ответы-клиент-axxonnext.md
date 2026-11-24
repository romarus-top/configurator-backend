# Ответы исследователя NGP: как клиент AxxonNext работает с NativeBL (Н-93…Н-101)

Вопросы поставлены для приёмки этапа С. Нужно сравнить поведение клиента AxxonNext с отказами бакенда на реальном стенде: Г-8, Г-9, Р-1, Ф-2, Р-П0-3, Р-П0-7, Р-П0-8, Р-ПЗ-1/2. Исследованы только `BusinessLayer` и `Framework` клиента; WPF и вью-модели не рассматривались.

Сокращения: `NBL` = `../ngp.axxon/BL/NativeBL`, `P` = `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`, `IS` = `../ngp.axxon/CIS/InfraServer`. Скрипт самопроверки — `docs/dev-notes/работа/ngp_answers_client_audit.py`, вывод — `docs/dev-notes/работа/ngp_answers_client_audit.out.txt`.

Термин «пакет» означает конфигурационный пакет NGP. Термин «factory» означает описание допустимых свойств нового юнита, которое NativeBL возвращает в `ListUnits` или `BatchGetFactories`.

## 0. Краткий вывод

- **Н-93 — да.** Камеру, `AVDetector`, хранилище и том клиент создаёт общим `ChangeConfig`/`ChangeConfigStream`; uid берёт из `response.added`, затем дочитывает объект через `ListUnitsStream`. Определённый отказ возвращает как ошибку, а после обрыва или таймаута запись не повторяет и объект по признакам не ищет.
- **Н-94 — да.** Для NGP 4.6.0 клиент выбирает унарный `ChangeConfig`, для остальных версий — потоковый `ChangeConfigStream`. Транзакция разделяет добавления, изменения и повторные uid; бюджет записи — час. Специальной обработки «index is stale» и условной записи по `etag` нет.
- **Н-95 — да.** После своей записи клиент сразу перечитывает изменённые юниты через `ListUnitsStream`, а удалённые убирает локально. Созданные дочитывает очередь создания. Повтор своего события отсекается по `Etag.StartsWith`, удаление события тоже применяется локально без RPC.
- **Н-96 — да.** Клиент использует `PullEvents` на NGP 4.6.0 и `PullDetailedEvents` на более новых версиях, клиентский GUID в `subscription_id` и динамический белый список. Переподключение есть, но таймера тишины и полной сверки конфигурации после разрыва нет. Пульс без событий конфигурации ничем не отличается от нормальной работы.
- **Н-97 — да.** Клиент сначала отбрасывает элементы с телом `CacheableEvent`, `RenewCachedEvent` или `WithdrawCachedEvent`, затем распаковывает полезное тело. Это относится и к `ObjectActivatedEvent`, и к `SharedConfigChangedEvent`.
- **Н-98 — частично.** Factory читается из `ListUnitsStream(VM_WITH_FACTORY)`; клиент копирует её значения и меняет только `detector=MotionDetection`, специальной записи `contrastSensitivity` нет. Связи «старый uid → новый uid» после пересоздания в разрешённых слоях не найдено.
- **Н-99 — да.** Модель определяет `DiscoveryService.Probe(connection_info, brand, node)`, а не каталог устройств. Общий бюджет вызова — 60 с; есть повторы только транспортных `Unavailable` и `ResourceExhausted`. Запрос бакенда совпадает по форме, но его общий таймаут 3 с намного короче.
- **Н-100 — частично.** Клиент формирует хранилище и том разными объектами `Unit`; NativeBL требует два последовательных `ChangeConfig`. Диски и свободное место клиент читает через `FileSystemBrowser`, но признака «системный диск» и соответствующей проверки в разрешённых слоях нет.
- **Н-101 — частично.** Дерево папок читается через `ListGroups(VIEW_MODE_TREE)`, членство редактируется парами `SetObjectsMembershipRequest`. Фактический вызов `ChangeGroups` и `SetObjectsMembership` в разрешённых слоях не найден.

Главное для стенда: клиент закрывает чтение после записи только в своём процессе. Он не решает окно между двумя экземплярами бакенда, не хранит псевдонимы пересозданных детекторов и не замечает молчание конфигурационных событий при живом потоке.

## 1. Н-93. Создание юнитов

**Короткий ответ: да.** Для всех четырёх видов клиент использует общий путь `AddNewUnitsTask` → `ChangeConfigStreamAsync`. Специальных RPC создания камеры, детектора, хранилища или тома нет. Успешный uid приходит в `response.added`; поиска после неизвестного исхода нет.

### 1.1. RPC и форма запроса

`AddNewUnitsTask.Run` собирает `ChangeConfigRequest.added`: внешний `Unit` содержит uid и тип родителя, а вложенные `units` — создаваемые объекты. Затем вызывается `ChangeConfigStreamAsync`; ответ разбирается на `Added` и `Failed` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:2011-2030`).

| Объект | Родитель и RPC | Как получается uid |
| --- | --- | --- |
| Камера `DeviceIpint` | Узел, общий `ChangeConfig`/`ChangeConfigStream` | Строка из `response.added` |
| Серверный `AVDetector` | Видеоканал, тот же RPC | Строка из `response.added` |
| `MultimediaStorage` | Узел, первый вызов | Строка из `response.added` |
| `ArchiveVolume` | Уже созданное хранилище, следующий вызов | Строка из `response.added` |

Для камеры и детектора общий механизм подтверждают зарегистрированные конфигураторы `DeviceIpintConfigurator` и `DetectorConfigurator` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:112-131`). NativeBL вызывает `AddUnit` выбранного конфигуратора и помещает возвращённую строку в `resp.added` (`NBL/ConfigurationService.cpp:2764-2769`). Для `AVDetector` эта строка формируется после выделения нового id и GUID (`NBL/DetectorConfigurator.cpp:2142-2148`, `:2225-2243`).

Хранилище и том требуют два вызова не только по коду клиента, но и по устройству NativeBL. `scheduleAddUnits` обходит только непосредственных детей внешних `added` (`NBL/ConfigurationService.cpp:2720-2729`). При добавлении тома `ArchiveConfigurator` требует уже загруженный пакет хранилища (`NBL/ArchiveConfigurator.cpp:1038-1058`). Новый пакет хранилища создаёт отдельный `AddArchiveUnit` (`NBL/ArchiveConfigurator.cpp:3761-3782`).

### 1.2. Как клиент дочитывает созданный объект

После ответа очередь группирует задачи по родителю и вызывает `addOrUpdateUnitsAsync` с uid из `Added` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:284-304`). Чтение идёт через `ListUnitsStream`, а не поиском по имени, номеру, цвету или factory (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:1574-1587`, `:1618-1637`). Затем клиент до десяти раз проверяет локальный кэш; между попытками после первой — 500 мс. Если объект не появился, возвращается `TimeoutException` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:249-279`).

Для запроса с несколькими родителями клиент сначала перечитывает родителей, затем ждёт все uid в кэше. Комментарий прямо называет результат такой операции неопределённым (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:230-245`).

### 1.3. `failed`, обрыв и таймаут

- Пустой `Added` превращается в `UnitsFailedException`; непустой `Failed` сохраняется как ошибка даже при частичном успехе (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:215-224`).
- Если создание частично удалось, `UnitsFailedException.Added` получает уже найденные объекты, а сама ошибка остаётся (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:2032-2049`; `../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.Contracts/UnitsFailedException.cs:8-18`).
- Исключение RPC перехватывается в `runAddUnitTask` и завершает задачу с `UnitsFailedException`. Повторного `ChangeConfig` и поиска по естественным признакам после обрыва нет (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:203-213`).
- `RetryWithBackOff` оборачивает обработку очереди, но не повторяет запись конкретной задачи: исключение записи уже поймано внутри `runAddUnitTask` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:171-196`, `:203-213`).

### Что значит для адаптера и поддельного NGP

Текущее различение определённого `failed` и неизвестного исхода соответствует клиенту. Поиск корня после неизвестного исхода — более осторожное поведение бакенда, а не заимствованная схема клиента. Поддельный NGP должен возвращать полные uid в `added`, отдельный `failed` и позволять дочитать созданный объект через `ListUnitsStream`.

### Проверить на стенде

Для каждого вида записать `response.added`, `failed`, последующий `ListUnitsStream` и результат при принудительном обрыве после применения записи. Отдельно проверить два вызова «хранилище → том», потому что один вложенный запрос NativeBL не выполняет.

## 2. Н-94. Транзакция и сохранение

**Короткий ответ: да.** Выбор RPC зависит от версии домена. Повтора записи на уровне транзакции и специальной обработки конфликта ревизий нет. Длинный клиентский дедлайн позволяет дождаться внутренних повторов NativeBL, но не устраняет застревание узла.

### 2.1. Унарный или потоковый вызов

`NgpVersion.Is460Branch` распознаёт версию 4.6.0 (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.Utility/NgpVersion.cs:17-20`, `:88-93`). Для неё `ChangeConfigStreamAsync` вызывает унарный `ChangeConfigAsync`; для остальных версий открывает `ChangeConfigStream` и объединяет все сообщения ответа через `MergeFrom` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:1804-1841`). Сам потоковый RPC объявлен в текущем proto (`P/config/ConfigurationService.proto:439`).

### 2.2. Группировка правок

`BeginChanges` создаёт одну общую транзакцию через compare-and-swap; повторный вызов добавляет ссылку на неё (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:752-769`). `AddChanges` объединяет запросы через `MergeFrom` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ChangeConfigTransaction.cs:39-42`).

При `CommitAsync` клиент:

1. забирает накопленный запрос атомарно;
2. оставляет первый `changed` для каждого uid, последующие одинаковые uid выносит в отдельный запрос;
3. разделяет `added`, `changed` вместе с `removed`/`reset_units`, повторные `changed`;
4. по умолчанию отправляет изменения, повторные изменения, затем добавления; с `addFirst=true` порядок обратный (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ChangeConfigTransaction.cs:51-101`).

Если любой ответ содержит `Failed`, транзакция бросает `UnitsFailedException` и останавливает следующие части. Компенсации уже принятых частей нет (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ChangeConfigTransaction.cs:104-112`).

### 2.3. Таймауты, повторы и конфликт

Для `ChangeConfigRequest` дедлайн вычисляется как максимум среди операций `Add`, `Change`, `Remove` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/DeadlineService.cs:96-130`). Для всех этих операций и `Stream` у ConfigurationService установлен час (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/DeadlineService.cs:263-271`). Потоковое чтение продлевает отдельный токен после каждого сообщения (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Connection/GrpcInvoker.cs:279-286`, `:309-314`).

Собственного повтора в `ChangeConfigTransaction` нет. Общий перехватчик повторяет транспортные `Unavailable` до трёх раз с растущей паузой и `ResourceExhausted` до пяти раз; другие статусы не повторяются (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Connection/GrpcChannelInterceptor.cs:356-386`). Строк «index is stale», `XCurrentStateChanged` и отдельной ветки `DeadlineExceeded` в транзакции нет. Условного `If-Match` по `etag` в `ChangeConfigRequest` клиент также не формирует: транзакция объединяет только списки изменений (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ChangeConfigTransaction.cs:51-84`).

На стороне NativeBL конфликт `XCurrentStateChanged` повторяется до 15 раз с паузой 1–2000 мс, после чего внутренний вызов завершается `INTERNAL` (`NBL/ConfigurationService.cpp:2012-2058`). Поэтому час ожидания клиента объясняет, почему он реже получает свой таймаут, но не доказывает успешную запись.

### Что значит для адаптера и поддельного NGP

Не следует копировать часовой дедлайн на все записи бакенда. После неизвестного исхода по-прежнему нужно перечитывание. Поддельному NGP полезны отдельные ответы `failed` и задержка применения после отмены клиента; специальной модели «клиент сам чинит stale» не требуется, потому что её нет.

## 3. Н-95. Чтение своей записи

**Короткий ответ: да.** Клиент обновляет локальную модель сразу после ответа записи, не дожидаясь события. Это устраняет окно только в том процессе, который выполнил запись.

### 3.1. Что происходит сразу после записи

`AddConfigChangesAsync` и `CommitChanges` вызывают `updateChangedUnitsAsync` после `CommitAsync` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:878-905`). Метод обрабатывает только `Removed` и `Changed` исходного запроса:

- для `Removed` находит объект в `_allUnits` и вызывает `RemoveUnit` без нового RPC;
- для `Changed` собирает существующие объекты с родителем и вызывает `addOrUpdateUnitsAsync` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:722-738`).

`RemoveUnit` удаляет объект и всё поддерево из локального кэша (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:1101-1124`). Созданные объекты этот метод не обрабатывает: их дочитывает очередь из Н-93.

Перечитывание использует `ListUnitsStream` с `VM_WITH_SUB_UNITS | VM_WITH_PROPERTIES` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:76-80`, `:1511-1518`). Недочитанные uid повторяются до трёх итераций с `portion_size` 1000 → 100 → 10; `not_found` исключается, `unreachable` остаётся для повтора (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:1590-1668`).

### 3.2. События и гашение повтора

`ConfigChanged` и преобразованный `ConfigLinkageChanged` склеиваются пачками по 800 мс (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:580-597`). Если открыта транзакция, обработчик ждёт её до 5 с и затем всё равно продолжает (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:600-624`).

Для `Added` клиент загружает только перечисленные корневые типы и только при новом uid или отличающемся `Etag` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:626-659`). Для `Changed` формируется `UnitChangeTag` с `Etag` события (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:691-708`). Перед чтением `LoadUnitsTask` пропускает объект, если сохранённый `found.Etag.StartsWith(unitToLoad.Etag)`; пустой `Etag` и `forceUpdate` всегда читаются (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:2139-2175`). Поэтому собственное перечитывание без `Etag` обязательно, а позднее событие с уже применённой ревизией можно пропустить.

Для `Removed` клиент снова находит объект по имени пакета и удаляет его локально без чтения (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:665-669`).

### Что значит для адаптера и поддельного NGP

Немедленное обновление индекса писателя соответствует клиенту. Оно не даёт свежести второму экземпляру: у того нет ни исходного запроса, ни общего локального кэша. `StartsWith` нельзя переносить в бакенд без отдельной проверки формата `config_etag`; для индекса уже есть сравнение полного `etag` и хэша записи.

### Проверить на стенде

На Consul сравнить строки `found.Etag` и `item.Etag`, для которых клиент использует `StartsWith`. Проверить, что собственное событие после принудительного перечитывания действительно пропускается, а более новая ревизия не пропускается.

## 4. Н-96. Подписка на события

**Короткий ответ: да.** Подписка одна на процесс, фильтры собираются из активных каналов. Переподключение выполняется по ошибке потока и состоянию gRPC-канала. Защиты от потока с пульсом, но без событий конфигурации, не найдено.

### 4.1. RPC, идентификатор и фильтры

`ConfigChanged` и `ConfigLinkageChanged` — каналы типов `ET_CONFIG_CHANGED_EVENT` и `ET_CONFIG_LINKAGE_CHANGED_EVENT`; `SharedConfigChanged` объявлен отдельно (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NotificationServiceProxy.cs:109-110`, `:127`). При `Connect()` без аргументов фильтр получает пустой subject и `DomainWide=false`; при явном `domainWide:true` это значение попадает в `EventFilter` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NotificationServiceProxy.EventChannel.cs:54-64`, `:76-101`). `ObjectActivatedServiceProxy` запрашивает `domainWide:true` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ObjectActivatedServiceProxy.cs:45-54`).

При создании `EventIterator` клиент генерирует GUID и помещает его в `PullEventsRequest.subscription_id` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/EventIterator.cs:50-70`). На NGP 4.6.0 вызывается `PullEvents`, на остальных — `PullDetailedEvents`; заголовки отключают повторы общего перехватчика (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/EventIterator.cs:95-105`).

`NotificationServiceProxy` объединяет фильтры активных каналов и вызывает `UpdateSubscription`. При неудаче старый итератор уничтожается и создаётся новый с новым GUID (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NotificationServiceProxy.cs:183-210`; `../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/EventIterator.cs:168-197`).

### 4.2. Переподключение и тишина

Ошибка чтения передаётся в `observer.OnError`; отмена и `StatusCode.Cancelled` завершают поток без такого повтора (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/EventIterator.cs:108-152`, `:226-245`). `RetryWithBackOff` повторяет подписку на observable с паузой `500 мс × failureCount` первые пять ошибок и 10 с далее (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NotificationServiceProxy.cs:205-244`). Но gRPC-вызов создаётся до возврата observable, поэтому такой повтор сам по себе не доказывает новый `PullEvents`: он заново входит в цикл чтения того же `_call` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/EventIterator.cs:95-114`).

`ConnectionSuspend` уничтожает подписку, `ConnectionReady` запускает обновление (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NotificationServiceProxy.cs:74-82`). Эти события вычисляются из состояния gRPC-канала (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.Model/RootContainer/BaseRootContainer.cs:333-351`). Новый `PullEvents` гарантирован только когда `updateSubscriptionAsync` создаёт новый `EventIterator`: после `ConnectionReady` или неудачного `UpdateSubscription` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NotificationServiceProxy.cs:183-210`).

В `EventIterator` нет watchdog последнего пакета, таймера событий конфигурации или счётчика пропусков. `MoveNext` ждёт следующий пакет с общим токеном отмены (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/EventIterator.cs:226-245`). Повторное открытие само по себе не вызывает полную загрузку юнитов: `ConfigurationServiceProxy` подписан только на события уведомлений (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:152-157`, `:580-598`). Периодические 15 с относятся только к корневому юниту домена, а не ко всей конфигурации (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:1281-1325`).

### Что значит для адаптера и поддельного NGP

Текущий heartbeat бакенда доказывает только доставку пакетов, а не полноту конфигурации. Это совпадает с устройством NGP: обычные события не образуют журнал с позициями, а `SharedConfigChangedEvent` строго локален (`NBL/DomainNotificationService.cpp:40-69`). Поддельный NGP должен уметь отдельно прекращать `ConfigChanged`, продолжая heartbeat и `ObjectActivatedEvent`.

### Проверить на стенде

При повторе Г-9 сравнить две подписки с `PullEvents` и `PullDetailedEvents`, одинаковыми типами и новыми GUID. После контрольной правки проверить событие, полную сверку и время восстановления. Поведение клиента AxxonNext в таком окне отдельно не доказывает исправность NGP: у него нет детектора этого сбоя.

## 5. Н-97. Разбор `ObjectActivatedEvent` и `SharedConfigChangedEvent`

**Короткий ответ: да.** Клиент фильтрует служебные тела до типизированной распаковки. Поэтому префикс `CacheableEvent` не попадает в `ObjectActivatedEvent` или `SharedConfigChangedEvent`.

`EventIterator` заполняет словарь игнорируемых `TypeUrl` для `CacheableEvent`, `RenewCachedEvent` и `WithdrawCachedEvent` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/EventIterator.cs:37-55`). Из каждого пакета он удаляет такие элементы и только остаток передаёт подписчикам (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/EventIterator.cs:119-128`). Типизированный канал затем вызывает `ev.Body.TryUnpack(out result)`; неудача молча пропускает элемент (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NotificationServiceProxy.EventChannel.cs:116-149`).

Это соответствует NativeBL. Обычный `PullEvents` возвращает пару элементов: сначала `CacheableEvent` с тем же `event_type`, затем полезное событие (`NBL/gRpcEventsFactory.h:73-87`). `PullDetailedEvents` объединяет пару и переносит префикс в `details.cacheable` (`NBL/EventSender.cpp:79-121`). Создатель потока получает признак `withEventDetails` (`NBL/NotifierImpl.h:192-209`).

`ObjectActivatedServiceProxy` использует уже распакованные `ObjectIdExt.AccessPoint`, `IsActivated` и выбирает последнее состояние по `Timestamp` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ObjectActivatedServiceProxy.cs:57-68`). `SharedConfigChangedEvent` проходит тот же базовый канал `EventChannel<T>`, отдельного разбора префикса ему не требуется (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NotificationServiceProxy.cs:127`, `:131-150`).

### Что значит для адаптера и поддельного NGP

Бакенд должен пропускать служебное тело до `unpack`, а не выбирать сообщение только по `event_type`. Менять RPC не обязательно: текущий `PullEvents` даёт полезное тело следующим элементом. Поддельный NGP должен проверять пару с одинаковым `event_type`, значения `is_retransmit=true/false` и такой же префикс для кэшируемых событий других типов.

## 6. Н-98. Детекторы

**Короткий ответ: частично.** Создание через factory найдено полностью. Стабильной связи со старым uid в разрешённых слоях нет: после удаления объект исчезает из кэша, после добавления загружается уже по новому uid.

### 6.1. Factory и свойства `MotionDetection`

`GetUnitFactoriesAsync` выбирает конфигуратор по типу и вызывает его `GetUnitFactoriesAsync` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:1131-1145`). Базовый путь вызывает `ListFactoryAsync(parent.Uid, unitType)` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Configurators/BaseConfigurator.cs:43-55`). Он читает `ListUnitsStream` с `VM_WITH_FACTORY` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:1851-1855`, `:1618-1628`). Для `AVDetector` используется `DetectorUnitFactory` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Configurators/DetectorConfigurator.cs:63-77`).

`BaseUnitFactory` копирует свойства factory и её выбранные enum-значения в новый `Unit` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Descriptors/BaseUnitFactory.cs:20-73`). `BaseDetectorUnitFactory.Create(detectorType)` дополнительно меняет свойство с именем из `TypePropertyName`; особая ветка есть только для `onlyKeyFrames` у `TamperingDetector` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Descriptors/BaseDetectorUnitFactory.cs:26-50`). Для серверного детектора это свойство — `detector` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Descriptors/DetectorUnitFactory.cs:9-17`; `../axxonnext.ui/Src/Framework/ITV.Framework.UI.Utility/PropertyName.cs:51`). Строка `MotionDetection` объявлена константой клиента (`../axxonnext.ui/Src/Framework/ITV.Framework.Utility/DetectorTypes.cs:10-19`). Специального присваивания `contrastSensitivity` или `sizeSensitivity` в разрешённых слоях не найдено: создание наследует эти значения из factory.

NativeBL проверяет `detector` по индексу и отклоняет неизвестное имя (`NBL/DetectorConfigurator.cpp:2088-2105`). Значения свойств нового детектора инициализируются из описания драйвера (`NBL/DetectorConfigurator.cpp:2166-2207`).

### 6.2. Новый uid после пересоздания

NativeBL выделяет числовой id через `SuggestObjectId` и новый GUID (`NBL/DetectorConfigurator.cpp:2142-2148`, `:2225-2231`). Поэтому рост `AVDetector.N` соответствует коду, а не сбою счётчика приёмки.

Общий кэш клиента ключован по `Uid` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:66-70`). При `Removed` старый объект удаляется (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:665-669`), при создании новый ищется только по строкам `response.added` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:249-281`). Таблицы соответствия старого и нового uid в `BusinessLayer` и `Framework` не найдено. `DetectorUnitTypeDescriptor` заново получает `TypeName`, `CameraRef` и другие свойства из прочитанного объекта, а не из прежнего детектора (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Descriptors/DetectorUnitTypeDescriptor.cs:31-50`).

### Что значит для адаптера и поддельного NGP

Factory остаётся источником допустимых имён и значений по умолчанию. Для тестового набора нужен отдельный псевдоним, потому что клиент его не даёт. Если под одним каналом несколько детекторов одной factory, пары «канал + factory» недостаточно; нужен дополнительный признак строки набора.

## 7. Н-99. Определение модели камеры (`probe`)

**Короткий ответ: да.** Клиент вызывает тот же `DiscoveryService.Probe`, что бакенд. Отличие найдено в бюджете: клиент ждёт до 60 с, бакенд ограничивает унарный вызов 3 с.

`DiscoveryProvider.Probe` передаёт `connectionInfo` и `brand`, а возвращает `ProbeResponse.device_description` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/DiscoveryProvider.cs:54-65`). Явный дедлайн здесь не задан, поэтому перехватчик подставляет `DeadlineService.DefaultDeadline` — 60 с (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Connection/GrpcChannelInterceptor.cs:307-325`; `../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/DeadlineService.cs:27-31`, `:58-62`). Специального перехвата ошибок или запасного определения модели через `DeviceCatalogProxy` нет; исключение RPC уходит вызывающему (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/DiscoveryProvider.cs:54-65`). Каталог предоставляет отдельные `GetDevice`, `ListDevices` и `ListVendors`, но в `Probe` не участвует (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/DeviceCatalogProxy.cs:24-50`, `:53-77`).

`Unavailable` и `ResourceExhausted` повторяет общий перехватчик с паузами; прочие ошибки, включая `INTERNAL`, сразу возвращаются (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Connection/GrpcChannelInterceptor.cs:356-386`). Дедлайн остаётся общим для попыток, потому что повторяется continuation с тем же контекстом (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Connection/GrpcChannelInterceptor.cs:101-129`).

NativeBL перенаправляет запрос на `node`, если он отличается от текущего, дописывает `|<brand>` к `connection_info` и вызывает discovery (`NBL/DiscoveryService.cpp:348-383`). Пустое `connection_info` даёт `INVALID_ARGUMENT`, CORBA-ошибка — `INTERNAL` (`NBL/DiscoveryService.cpp:364-389`). Бакенд передаёт те же три поля (`internal/ngp/discovery.go:24-43`), но общий таймаут унарного NGP-вызова равен 3 с; вопрос Р-П0-8 зафиксирован как `503 UPSTREAM_UNAVAILABLE` (`docs/dev-notes/приёмка-С-находки.md:244`).

### Что значит для адаптера и поддельного NGP

Форму запроса менять не требуется. Кандидат на проверку — отдельный бюджет `probe` порядка 60 с вместо общих 3 с. Пока фактический статус и длительность стендового вызова не записаны, причину Р-П0-8 нельзя объявить доказанной. Поддельному NGP нужны задержка `probe`, пустой результат, `INVALID_ARGUMENT`, `INTERNAL` и `Unavailable`.

### Проверить на стенде

Повторить `Probe` напрямую с теми же `connection_info`, `brand`, `node`, измерить ответ до 60 с и сохранить gRPC-статус. Затем сравнить его с отказом шага бакенда. Отдельно проверить пустой список моделей: он не является RPC-ошибкой и требует другого ответа операции.

## 8. Н-100. Хранилища и тома

**Короткий ответ: частично.** Клиент создаёт два разных `Unit`, а NativeBL требует два вызова. Проверки «свободный несистемный диск» в разрешённых слоях клиента не найдено; сама находка Р-П0-3 относится к отсутствию подходящих дисков стенда.

`ArchiveUnitFactory.Create` формирует `MultimediaStorage` с `display_name`, `color`, `storage_type` и без вложенного тома (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Descriptors/ArchiveUnitFactory.cs:17-40`). `ArchiveVolumeUnitFactory.Create` отдельно формирует `ArchiveVolume` с `volume_type`, размером, форматированием и параметрами подключения (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Descriptors/ArchiveVolumeUnitFactory.cs:67-124`). Для тома factory читается через `BatchGetFactories` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Configurators/ArchiveConfigurator.cs:41-53`; `../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Configurators/BaseConfigurator.cs:58-65`).

Порядок записи подтверждён NativeBL: сначала `AddArchiveUnit` создаёт пакет (`NBL/ArchiveConfigurator.cpp:3761-3782`), затем другой `ChangeConfig` добавляет том к загруженному пакету (`NBL/ArchiveConfigurator.cpp:1038-1058`). Путь тома обязателен (`NBL/ArchiveConfigurator.cpp:1342-1369`), дубликат пути проверяется только внутри текущего хранилища (`NBL/ArchiveConfigurator.cpp:1394-1408`).

Клиент периодически обновляет корни файловой системы раз в 3 с через `ListDirectory` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NodeRemoteFileSystem.cs:20-40`, `:166-190`). Свободное место он получает через `GetSpace`, а права проверяет по `FileInfo.perms` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NodeRemoteFileSystem.cs:114-147`; `../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.Contracts/NativeBLExtensions/ConfigExtensions.cs:354-378`). Отдельного поля «системный» в `FileInfo` нет (`P/config/FileSystemBrowser.proto:25-40`). NativeBL перечисляет смонтированные каталоги и неразмеченные устройства (`IS/FileBrowser.cpp:2491-2508`), а `/` добавляет, если его не скрыли настройкой (`IS/FileBrowser.cpp:452-466`). Поэтому сам NGP не гарантирует набор «три свободных несистемных диска».

В отчёте приёмки причина Р-П0-3 — отсутствие сервера `srv` с тремя подходящими дисками, а не отказ `ChangeConfig` (`docs/dev-notes/приёмка-С-находки.md:239`).

### Что значит для адаптера и поддельного NGP

Не нужно объединять создание хранилища и тома в один вызов. Для диагностики приёмки полезно до теста печатать выбранные диски, права и свободное место. Ослаблять требование теста или выбирать системный диск по коду клиента нельзя: такого разрешения он не даёт.

### Проверить на стенде

До прогона сохранить `ListDirectory` и `GetSpace` по кандидатам и убедиться, что три требуемых диска существуют. После создания хранилища проверить, что второй `ChangeConfig` идёт уже под uid из первого `response.added`.

## 9. Н-101. Папки и права

**Короткий ответ: частично.** Чтение дерева и подготовка изменения членства найдены. Фактические вызовы записи находятся вне разрешённых слоёв, поэтому повторы и обработка ошибок здесь не оцениваются.

`DomainComponentCollections` первоначально и по событиям `groups/`, `relations/`, `GroupMembershipChanged` вызывает `listGroupsAsync` с склейкой 1 с (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.Model/DomainComponentCollections.cs:169-177`). Чтение идёт через `GroupManager.ListGroups(VIEW_MODE_TREE)` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.Model/DomainComponentCollections.cs:1853-1869`). На версиях новее 4.6.0 клиент собирает папки с `CameraAccessForbid` и удаляет запрещённого ребёнка только если его родитель тоже входит в этот набор. Это не общее правило скрытия всего поддерева (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.Model/DomainComponentCollections.cs:1871-1884`).

`MembershipManager` получает текущие группы объекта, хранит добавленные и удалённые id и строит пары `{group_id, object=accessPoint}` для `SetObjectsMembershipRequest` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/MembershipManager.cs:32-61`, `:85-99`, `:121-131`). Пустая разница не порождает запрос. Вызовов `ChangeGroupsAsync` и `SetObjectsMembershipAsync` в `BusinessLayer` и `Framework` не найдено, поэтому правила повторной записи и частичного отказа из этого источника не выводятся.

### Что значит для адаптера и поддельного NGP

Существующее чтение дерева и запись разницы членства соответствуют клиенту. Скрытие папки по `CameraAccessForbid` не заменяет фильтрацию самих камер: в клиенте она относится к дереву папок.

## 10. Что перенять бакенду

Все пункты ниже имеют статус **предложено**. Это следствия для обсуждения, а не принятые решения владельца.

| Находка | Что делает клиент | Предложение для бакенда |
| --- | --- | --- |
| **Г-8 — «index is stale»** | Не разбирает конфликт и не толкает watch. Ждёт до часа, пока NativeBL делает 15 попыток (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/DeadlineService.cs:263-271`; `NBL/ConfigurationService.cpp:2012-2058`). | Не переносить часовой дедлайн и не добавлять скрытый толчок. Сохранить решение В-П1-1: при повторе перезапустить застрявший узел и повторить прогон (`docs/dev-notes/приёмка-С-находки.md:54-60`). |
| **Г-9 — живой поток без событий конфигурации** | Не отличает такую тишину от отсутствия правок и не делает полную сверку после reopen (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/EventIterator.cs:226-245`; `../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NotificationServiceProxy.cs:205-244`). | Добавить независимую от heartbeat периодическую полную сверку с меткой последнего события конфигурации. До выбора периода сохранить предпрогонную проверку `evprobe`; порог и цену для большого домена вынести владельцу. |
| **Р-1 — новый номер детектора** | Не связывает старый и новый uid; новый объект загружает по `response.added` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:249-281`). | Оставить тестовые псевдонимы по каналу и factory. Задокументировать ограничение для нескольких одинаковых factory на канале; не переносить псевдонимы в продуктовую модель. |
| **Ф-2 — `CacheableEvent` вместо полезного тела** | Сначала отбрасывает `CacheableEvent`, `RenewCachedEvent`, `WithdrawCachedEvent`, затем делает `TryUnpack` (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/EventIterator.cs:50-55`, `:119-128`). | Добавить такой же фильтр перед `convertEvent`. Покрыть `ObjectActivatedEvent` и кэшируемые события других типов; переход на `PullDetailedEvents` не требовать. |
| **Р-П0-3 — хранилища** | Читает диски и место, но не даёт признака «несистемный»; хранилище и том создаёт раздельно (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NodeRemoteFileSystem.cs:114-147`; `NBL/ArchiveConfigurator.cpp:1038-1058`). | Не менять алгоритм создания. Сохранить `stand_known_fail`, пока стенд не получит три подходящих диска; добавить предпрогонную распечатку кандидатов и причин отбора. |
| **Р-П0-7 — чтение после удаления на B** | Удаляет локально только в процессе писателя (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:722-738`). Другой процесс ждёт событие. | Сохранить решение В-П3-1 и `stand_known_fail`: схема клиента не закрывает окно между экземплярами (`docs/dev-notes/приёмка-С-находки.md:110-120`). |
| **Р-П0-8 — `probe`** | Использует тот же RPC, но ждёт до 60 с (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/DiscoveryProvider.cs:54-65`; `../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Connection/GrpcChannelInterceptor.cs:307-325`). | Проверить отдельный бюджет `probe` 60 с и возврат фактического gRPC-статуса в диагностику шага. После прямого замера решить, снимать ли `stand_known_fail`. |
| **Р-ПЗ-1/2 — создание или откат на A, чтение на B** | Дочитывает созданное и применяет откат только в своём процессе (`../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs:284-304`, `:722-738`). | Сохранить решение В-ПЗ-1 и `stand_known_fail`. Не выдавать локальное обновление писателя за решение распределённого чтения (`docs/dev-notes/приёмка-С-находки.md:187-194`, `:223-226`). |

## 11. Итог для планировщика

| Вопрос | Ответ | Основные RPC | Что учесть в работе |
| --- | --- | --- | --- |
| Н-93 | Да | `ChangeConfig`/`ChangeConfigStream`, `ListUnitsStream` | Оставить `response.added`, определённый `failed` и чтение после неизвестного исхода |
| Н-94 | Да | `ChangeConfig`, `ChangeConfigStream` | Не копировать час ожидания; отдельной обработки stale у клиента нет |
| Н-95 | Да | `ListUnitsStream` | Обновлять писателя сразу; не считать это решением для второго экземпляра |
| Н-96 | Да | `PullEvents`, `PullDetailedEvents`, `UpdateSubscription` | Нужна независимая сверка при молчании конфигурации |
| Н-97 | Да | `PullEvents` или `PullDetailedEvents` | Пропускать служебные тела до распаковки |
| Н-98 | Частично | `ListUnitsStream(VM_WITH_FACTORY)`, `ChangeConfig` | Читать factory; псевдоним uid остаётся тестовой задачей |
| Н-99 | Да | `DiscoveryService.Probe` | Проверить бюджет 60 с и фактический статус |
| Н-100 | Частично | Два `ChangeConfig`, `FileSystemBrowser` | Проблема Р-П0-3 — состав стенда, не новый порядок RPC |
| Н-101 | Частично | `ListGroups`, `SetObjectsMembership` | Сохранить текущую разницу членства; повторы из клиента не выводить |

## 12. Открытые вопросы

- **П-К-1.** Какой период полной сверки допустим при живом heartbeat и молчащей конфигурации на малом стенде и большом домене? Решает владелец, потому что полная сверка создаёт нагрузку на NGP.
- **П-К-2.** Как отличать несколько детекторов одной factory на одном канале в тестовых псевдонимах? Решает владелец тестового набора; у клиента стабильного ключа нет.
- **П-К-3.** Что покажет `probe` с бюджетом 60 с: успех, пустой список или тот же `INTERNAL`? Проверяется на стенде до изменения `stand_known_fail`.
- **П-К-4.** Какие именно диски и права должен предоставить стенд для трёх строк Р-П0-3? Остаётся существующим вопросом подготовки стенда, а не вопросом RPC.

## 13. Самопроверка

Команда: `python3 docs/dev-notes/работа/ngp_answers_client_audit.py > docs/dev-notes/работа/ngp_answers_client_audit.out.txt`. Итог: **128 опор, 147 ссылок-диапазонов, 9 вопросов, 8 находок, расхождений 0**. До исправления были две неточные строки в опорах; ссылки заметки ошибок не имели.

Роль критика: отдельно проверены отсутствие повтора записи после неизвестного исхода, отличие локального кэша клиента от распределённого индекса бакенда, отсутствие watchdog конфигурации, фактические 1000 → 100 → 10 вместо комментария «→ 1», отсутствие специального `contrastSensitivity`, разница между отсутствием дисков и ошибкой создания хранилища. После рецензии уточнено, что `RetryWithBackOff` повторяет чтение того же `_call`, а новый RPC создаётся только с новым `EventIterator`; фильтр `CameraAccessForbid` больше не назван удалением любого поддерева. Не найденные вызовы и свойства названы «не найдено», а не отрицанием всего клиента.

## 14. Источники и ревизии

| Репозиторий | Ветка | Коммит | Рабочее дерево при исследовании |
| --- | --- | --- | --- |
| `../axxonnext.ui` | `main` | `513cc99968` | Чистое, 0 изменённых путей |
| `../ngp.axxon` | `task/PMD-6407_configurator_backend` | `64aaee1c65` | Чистое, 0 изменённых путей; совпадает с `proto/ngp/PIN` |
| `../consolem` | `main` | `5c3d80f` | Чистое, 0 изменённых путей |
| `../server-vms-course` | `main` | `81244832f` | 2034 изменённых пути, не использовался как источник ответов |
| `.` | `kimi/ngp-client` | `f0a9be4` | До заметки чистое; изменены только разрешённые документы и аудит |

Дополнительный источник находок — незакоммиченная рабочая копия `docs/dev-notes/приёмка-С-находки.md` из `/home/roman/Work/configurator-backend`. Скрипт проверяет её по абсолютному пути, в заметке ссылки записаны относительно корня проекта.
