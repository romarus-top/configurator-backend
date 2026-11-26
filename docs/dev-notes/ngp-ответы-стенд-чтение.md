# Ответы исследователя NGP к этапу С: чтение и права на стенде (Н-Б1…Н-Б3)

Вопросы записаны в `docs/plans/С-чтение-и-права.md:79-81`. Н-Б1 нужен для комментария в поддельном NGP (В-Б3), Н-Б2 — волне Б2 и режиму `NoDeviceSetup`, Н-Б3 — отдельной задаче о встроенных хранилищах после В-Б1.

Сокращения путей: `NBL` = `../ngp.axxon/BL/NativeBL`, `IS` = `../ngp.axxon/CIS/InfraServer`, `RC` = `../ngp.axxon/Vendor/RuntimeConfig`, `MMS` = `../ngp.axxon/mmss/DeviceIpint_3`, `OUT` = `docs/dev-notes/работа`. Скрипт самопроверки — `docs/dev-notes/работа/ngp_answers_c_read_audit.py`.

`config_etag` — ревизия конфигурационного пакета, а не отдельного объекта. `stripped=true` обозначает укороченное представление объекта. `ModifyIndex` — ревизия записи Consul.

## 0. Краткий вывод

- **Н-Б1 — да.** В Consul `config_etag` соединяет пять `ModifyIndex`: `main`, `meta`, `offers`, `meta_offers`, `secrets`. Частичная правка меняет только ревизии затронутых частей, поэтому числа могут различаться. Отсутствующая часть даёт `0`. Переменная `NGP_ENABLE_CONSUL_CONFIG_MANAGER` выбирает Consul; по умолчанию выбран Hg.
- **Н-Б2 — да.** Без `FEATURE_ACCESS_DEVICES_SETUP` прямые uid устройства и канала уходят в `not_found_objects` и у унарного, и у потокового RPC. Среди детей узла устройство остаётся как `stripped=true` без детей и с малым набором свойств; `VideoChannel` там отсутствует. Стенд это подтвердил.
- **Н-Б3 — да, с условием видимости в `ListArchives`.** `EmbeddedStorage` — ребёнок `DeviceIpint`, не `VideoChannel`. Пример: uid `hosts/Node1/DeviceIpint.1/EmbeddedStorage.0`, точка доступа `hosts/Node1/DeviceIpint.1/MultimediaStorage.0`. Стенд отдаёт эту точку в `ListArchives`; код пропускает встроенный архив, если хотя бы один его источник доступен пользователю. Прямое чтение конфигурации требует права настройки устройств, а не архивов.

## 1. Н-Б1. `config_etag` в Consul и выбор хранилища

**Вопрос.** Как собирается `config_etag` камеры и устройства в варианте consul? Что значат пять чисел через точку и бывают ли они разными? Где выбирается вариант consul или Hg?

**Короткий ответ.** Да. Это пять независимых ревизий частей одного пакета. Камера и устройство получают ревизию пакета `DeviceIpint`, поэтому у них одинаковый `config_etag`.

### 1.1. Путь ревизии до устройства и канала

`SettingsBase` хранит `SPacketVersion` и возвращает его `Id` через `GetVersion()` (`NBL/ConfiguratorUtils.h:62-76`). При чтении верхнего `DeviceIpint` конфигуратор берёт `settings.GetVersion()` и вызывает `FillConfigInfoDFT` (`NBL/IpintConfigurator.cpp:275-290`). Этот помощник записывает имя пакета и ревизию сначала в устройство, затем рекурсивно во все дети, включая `VideoChannel` (`NBL/ConfiguratorUtils.cpp:295-314`; установка полей — `NBL/ConfiguratorUtils.h:185-190`).

Укороченный ребёнок узла идёт через `TopologyProvider`: он сохраняет `packet.Version.Id` по имени пакета (`NBL/TopologyProvider.cpp:452-470`), а `GetConfigVersion` возвращает сохранённую строку (`NBL/TopologyProvider.cpp:580-586`). `AddStrippedDeviceUnit` переносит её в `config_etag` (`NBL/IpintConfigurator.cpp:2469-2473`). Отправная точка `GlobalTrackerConfigurator` использует тот же `GetConfigVersion` (`NBL/GlobalTrackerConfigurator.cpp:755-765`), но путь устройства прямее, как показано выше.

### 1.2. Пять чисел и их порядок

Порядок задан константами: `main.conf`, `meta.conf`, `offers.conf`, `meta_offers.conf`, `secrets.conf` (`IS/ConfigCodec.h:15-19`; номера позиций — `IS/ConfigCodec.cpp:21-27`). Комментарий реализации прямо задаёт строку `main.meta.offers.metaoffers.secrets` (`IS/ConfigCodec.cpp:36-38`).

Consul хранит части как отдельные записи. При чтении каждая часть получает `part.version = rec.ModifyIndex` (`IS/ConfigBackendConsul.cpp:41-56`). Если объектной непрозрачной ревизии нет, `VersionIdFromStoredImpl` раскладывает части по позициям и соединяет их точками; отсутствующая часть остаётся `0` (`IS/ConfigCodec.cpp:86-104`). Общий `DecodeObject` записывает результат в `outPacket.Version.Id` (`IS/ConfigCodec.cpp:278-294`).

Числа **могут различаться**. `MergePacket` заменяет ревизии только тех частей, которые отмечены в `src.Mask`, и сохраняет остальные (`IS/ConfigCodec.cpp:325-343`). Тест исходного кода даёт два однозначных примера: части `1`, `2`, `3`, `4`, `5` образуют `1.2.3.4.5`, а изменение только `offers` превращает `1.1.1.1.1` в `1.1.9.1.1` (`IS/tests/TestConfigCodec.cpp:193-223`). Это код теста, он в этой задаче не запускался.

Пример стенда `31672.31672.31672.31672.31672` (`docs/dev-notes/стенд-проверки-находки.md:43`) означает, что у всех пяти частей в том чтении был одинаковый `ModifyIndex`. Из одинаковых значений не следует правило «всегда равны».

### 1.3. Почему Hg здесь ни при чём и где делается выбор

Hg заполняет объектное `stored.version` из `content.GetRevision()` (`IS/ConfigBackendHg.cpp:77-92`). Если оно задано, общий код возвращает его как есть и не соединяет ревизии частей (`IS/ConfigCodec.cpp:99-104`). Формат самой Hg-ревизии здесь не разбирается.

Локальную конфигурацию выбирает `ConfigManagerFactory`: при `EnableConsulConfigManager()` создаётся `CConfigManagerConsul`, иначе `CConfigManagerHg` (`IS/ConfigManager.cpp:299-315`). Общую конфигурацию так же выбирает `SharedDatabaseFactory` (`IS/SharedDatabaseManager.cpp:375-389`). Обёртки вызывают соответственно `CreateConfigRepoConsul` и `CreateConfigRepoHg` (`IS/ConfigRepo.cpp:866-889`; локальный префикс Consul — `IS/ConfigManager.cpp:280-285`).

Флаг читается из `NGP_ENABLE_CONSUL_CONFIG_MANAGER`, значение по умолчанию — `false` (`RC/src/Envar.cpp:745-748`, `RC/src/Envar.cpp:789-790`). Поэтому raft сам по себе не является условием выбора в коде: непосредственное условие — переменная окружения.

### Что значит для адаптера и поддельного NGP

- Адаптер продолжает считать `config_etag` непрозрачной строкой. Разбор пяти чисел не нужен.
- Комментарий подделки для варианта Consul должен ссылаться на `ConfigCodec`, а не на `Hg.cpp`. Пять целых чисел через точку — правильная форма; равенство всех пяти не обязательно.
- Для проверки частичных изменений полезен пример с разными позициями, но В-Б3 уже выбрал формат текущего стенда для обычной подделки.

### Проверить на стенде

Новых проб не требуется. Формат стенда уже записан в Е1-6, а различие позиций доказывает код `MergePacket` и его тест.

## 2. Н-Б2. Устройство и канал без права настройки устройств

**Вопрос.** Без `FEATURE_ACCESS_DEVICES_SETUP` отдаёт ли `ListUnits` узла `DeviceIpint` среди детей и в каком виде — полный, укороченный, без детей?

**Короткий ответ.** Да, среди детей узла устройство остаётся укороченным и без детей. Прямой uid устройства или канала в это же время получает `not_found_objects`.

### 2.1. Прямые uid

`DeviceIpintConfigurator.PrepareListUnit` проверяет `FEATURE_ACCESS_DEVICES_SETUP` до заказа пакета и возвращает `false` при отсутствии права (`NBL/IpintConfigurator.cpp:155-172`). Тот же конфигуратор принимает весь путь по корневому `ServiceType == DeviceIpint`, включая `VideoChannel` (`NBL/IpintConfigurator.cpp:125-131`). Поэтому правило одинаково для устройства и канала.

Если ни один конфигуратор не принял uid, `ConfigurationService` добавляет исходный uid в `not_found_objects` (`NBL/ConfigurationService.cpp:584-613`). Унарный `ListUnitsHandler` вызывает общий `listUnits` (`NBL/ConfigurationService.cpp:1751-1758`). Потоковый обработчик разбивает uid на порции, но для каждой порции вызывает унарный `AsyncListUnits` через fanout (`NBL/ConfigurationService.cpp:1760-1805`). Поэтому у двух RPC одинаковый результат по каждому uid.

Путь по точке доступа тоже проверяет это право (`NBL/IpintConfigurator.cpp:175-193`). При отказе в `not_found_objects` попадает исходная точка доступа (`NBL/ConfigurationService.cpp:1916-1945`).

### 2.2. Дети узла

`NodeConfigurator.PrepareListUnit` заказывает узлы и имена конфигураций без проверки `FEATURE_ACCESS_DEVICES_SETUP` (`NBL/NodesConfigurator.cpp:92-100`). При `WithSubunits` он перебирает конфигурации узла и для `DeviceIpint` вызывает `AddStrippedDeviceUnit` (`NBL/NodesConfigurator.cpp:150-172`). Ветки для `VideoChannel` в этом обходе нет: канал не является отдельной конфигурацией узла.

`AddStrippedDeviceUnit` заполняет uid, точку доступа, тип и `stripped=true` (`NBL/IpintConfigurator.cpp:2450-2465`). При наличии сведений о связи он добавляет статус и ревизию, а при запрошенных свойствах — vendor, model, адрес, порт, отображаемые id и имя (`NBL/IpintConfigurator.cpp:2469-2493`). Он не вызывает `ListVideoSources` и не добавляет детей. Проверки права настройки устройств здесь нет.

Стенд подтверждает оба пути. Под узкой учёткой прямые uid устройства и канала дали пустой `units` и `not_found_objects` (`OUT/stand_ch3_rights.out.txt:89-102`). Ответы на узлы у администратора и `u1` совпали; в обоих устройства осталось `stripped=true`, со свойствами и без детей (`OUT/stand_ch3_rights.out.txt:111-132`).

### 2.3. Таблица для поддельного NGP

В таблице предполагается запрос с маской 5 и отсутствие только `FEATURE_ACCESS_DEVICES_SETUP`. Результат указан для каждого запрошенного uid; другие объекты в том же запросе он не скрывает.

| RPC и путь | Объект | Что отдаёт NGP без права |
|---|---|---|
| `ListUnits`, прямой uid | `DeviceIpint` | uid в `not_found_objects`; этого объекта нет в `units` |
| `ListUnits`, прямой uid | `VideoChannel` | uid в `not_found_objects`; этого объекта нет в `units` |
| `ListUnitsStream`, прямой uid | `DeviceIpint` | то же, что унарный `ListUnits` |
| `ListUnitsStream`, прямой uid | `VideoChannel` | то же, что унарный `ListUnits` |
| `ListUnits` или `ListUnitsStream` по uid узла, среди детей | `DeviceIpint` | ребёнок с `stripped=true`, uid, точкой доступа, типом, именем, статусом и малым набором свойств; детей нет |
| `ListUnits` или `ListUnitsStream` по uid узла, среди детей | `VideoChannel` | строки канала нет; отдельной ошибки для канала тоже нет |

### Что значит для адаптера и поддельного NGP

- Ч3-1 должен различать прямой путь и детей узла. Нельзя применять `not_found` ко всем представлениям устройства.
- Подделка должна оставить устройство среди детей узла укороченным и не добавлять туда `VideoChannel`.
- В-Б2 уже требует права настройки устройств у системной учётки. Поэтому `not_found` у системного чтения означает ошибку развёртывания, а не обычную фильтрацию видимого набора.

### Проверить на стенде

Новая проба П-С-22 не нужна: дамп Ч3 уже сравнил детей узла у администратора и `u1`, а код объясняет форму ответа.

## 3. Н-Б3. `EmbeddedStorage`: появление, идентификаторы и `ListArchives`

**Вопрос.** Когда у камеры появляется `EmbeddedStorage`, какой у него uid и точка доступа, чей он ребёнок и есть ли он в `ListArchives`?

**Короткий ответ.** Да. Конфигурационный `EmbeddedStorage` появляется из настроек устройства и является ребёнком `DeviceIpint`. В `ListArchives` отдаётся связанный `Archive` с точкой доступа `MultimediaStorage.<id>`, но видимость зависит от источников архива.

### 3.1. Когда появляется объект

Для обычной модели `initBrandModel` вызывает `initEmbeddedStorages` вместе с остальными модельными детьми (`NBL/IpintChangeBrandModel.cpp:58-75`). Инициализация берёт `deviceInfo.storageRef`, использует индекс 0 и вставляет запись в `mainConf.embeddedStorages` после успешного чтения описания хранилища (`NBL/IpintConfiguratorHelper.cpp:1677-1704`, `NBL/IpintConfiguratorHelper.cpp:1711-1721`). Сейчас код поддерживает одно встроенное хранилище.

Generic-модель получает такие записи из раздела `embeddedStorages` JSON-описания (`NBL/GenericDeviceConfigurator.cpp:1902-1933`). Комментарий парсера прямо отмечает, что они не связаны с видеоканалами (`NBL/GenericDeviceConfigurator.cpp:1332-1336`).

`ChangeConfig.added` тоже имеет ветку `EmbeddedStorage` (`NBL/IpintConfigurator.cpp:636-643`). `AddStorage` работает только при пустой коллекции, вызывает инициализацию с индексом 0 и возвращает `<устройство>/EmbeddedStorage.0` (`NBL/IpintAddUnit.cpp:416-437`). Отдельная factory предлагает такой объект только при непустом `storageRef` и пустой коллекции (`NBL/IpintListUnit.cpp:1915-1930`).

Драйвер создаёт рабочие объекты для каждой записи настроек (`MMS/CIpInt30.cpp:245-252`, `MMS/CIpInt30.cpp:679-695`). При включении хранилище публикует уведомитель по пути `<устройство>/MultimediaStorage.<displayId>` (`MMS/EmbeddedStorage.cpp:318-326`). После сведений о записях драйвер создаёт источники `src.<n>` (`MMS/EmbeddedStorage.cpp:400-417`, `MMS/EmbeddedStorage.cpp:434-486`). Так конфигурационный объект и рабочий архив связываются через одну точку доступа.

### 3.2. Родитель, uid и точка доступа

Верхнее чтение устройства вызывает `ListEmbeddedStorages` наряду с `ListVideoSources` (`NBL/IpintConfigurator.cpp:353-357`). Для каждой записи метод создаёт uid через `qualify(reqUnit.id, EmbeddedStorage.<displayId>)` и добавляет объект в `deviceUnit->add_units()` (`NBL/IpintListUnit.cpp:1886-1912`). Следовательно, родитель — `DeviceIpint`, не `VideoChannel` и не узел напрямую.

`fillEmbeddedStorageUnit` отдельно строит точку доступа `composeMultimediaStorageAP(..., displayId)` и записывает её в `access_point`, а исходный uid — в `uid` (`NBL/IpintListUnit.cpp:1828-1837`). `composeMultimediaStorageAP` заменяет суффикс на `MultimediaStorage.<id>` (`NBL/IpintConfiguratorHelper.cpp:1805-1808`). Обратный `composeUid` переводит этот суффикс в `EmbeddedStorage.<id>` (`NBL/IpintConfiguratorHelper.cpp:2064-2072`).

Пример для устройства `hosts/Node1/DeviceIpint.1`:

| Поле | Значение |
|---|---|
| родитель | `hosts/Node1/DeviceIpint.1` |
| uid | `hosts/Node1/DeviceIpint.1/EmbeddedStorage.0` |
| точка доступа | `hosts/Node1/DeviceIpint.1/MultimediaStorage.0` |

Стенд отдал эту точку доступа в `ListArchives` (`OUT/stand_ch3_rights.out.txt:135-141`). Прямое чтение показало указанный uid; ответы по точке доступа и по uid совпали (`OUT/stand_ch3_rights.out.txt:159-163`).

### 3.3. Есть ли хранилище в `ListArchives`

Модель превращает offer `MultimediaStorage` в компонент и отмечает встроенное хранилище связью с `DeviceIpint` (`NBL/ComponentModel.cpp:927-946`). Затем она создаёт `Archive` с тем же `Id()` (`NBL/ComponentModel.cpp:1667-1677`). Конвертер переносит этот идентификатор в `Archive.access_point` и ставит `is_embedded` (`NBL/ComponentConverter.cpp:92-109`, `NBL/ComponentConverter.cpp:261-281`).

`ListArchives` перебирает `ArchivesSorted`, применяет `hasArchiveAccess` и заполняет ответ через `fillArchive` (`NBL/NodeService.cpp:1019-1074`). Для встроенного архива проверка проходит только при наличии хотя бы одного источника, чья привязка доступа разрешает просмотр; обычный архив вместо этого проверяет архивный объектный доступ (`NBL/NodeService.cpp:65-95`). Поэтому ответ «есть в `ListArchives`» не означает «виден всегда и без источников».

На стенде список содержит четыре встроенных архива, включая `hosts/Node1/DeviceIpint.1/MultimediaStorage.0`, и совпадает у администратора и `u1` (`OUT/stand_ch3_rights.out.txt:134-136`).

### 3.4. Какое глобальное право нужно для прямого чтения

Uid начинается с `DeviceIpint`, поэтому прямой путь обслуживает `DeviceIpintConfigurator` и требует `FEATURE_ACCESS_DEVICES_SETUP` (`NBL/IpintConfigurator.cpp:125-131`, `NBL/IpintConfigurator.cpp:155-162`). Точка доступа `DeviceIpint.../MultimediaStorage.0` тоже проходит этот конфигуратор и ту же проверку (`NBL/IpintConfigurator.cpp:175-193`; обратный разбор — `NBL/IpintConfiguratorHelper.cpp:2064-2072`).

`ArchiveConfigurator` проверяет `FEATURE_ACCESS_ARCHIVES_SETUP`, но принимает только корневой тип `MultimediaStorage` обычного хранилища (`NBL/ArchiveConfigurator.cpp:837-864`, `:878-882`). Поэтому для встроенного хранилища `NoArchiveSetup` без `NoDeviceSetup` не должен закрывать прямое чтение. Снимок Ч3 этого изолированно не доказывает: у `u1` отсутствовали оба права (`docs/dev-notes/стенд-проверки-находки.md:18-23`).

### Что значит для адаптера и поддельного NGP

- Нельзя подменять uid `EmbeddedStorage.0` точкой доступа `MultimediaStorage.0`: это разные идентификаторы одного объекта.
- В подделке родитель — устройство. `ListArchives` должен отдавать точку доступа, а не uid.
- Для обычной модели достаточно одной записи с индексом 0, если описание модели поддерживает хранилище. Источники влияют на видимость встроенного архива.
- Будущему режиму прав надо различать обычное и встроенное хранилище: прямой путь последнего относится к настройке устройств.

### Проверить на стенде

- На модели без поддержки встроенного хранилища проверить отдельный `added EmbeddedStorage`: `AddStorage` возвращает uid, но вставка зависит от инициализации, а её ошибки поглощаются (`NBL/IpintAddUnit.cpp:422-437`, `NBL/IpintConfiguratorHelper.cpp:1692-1708`).
- Проверить `ListArchives` при выключенном устройстве и при отсутствии `StorageSource`: код допускает скрытие архива, а текущий снимок содержит только рабочие примеры.
- При будущей задаче о правах отдельно снять случай «есть `FEATURE_ACCESS_DEVICES_SETUP`, нет `FEATURE_ACCESS_ARCHIVES_SETUP`», потому что Ч3 проверял отсутствие обоих.

## 4. Итог для планировщика

| Вопрос | Ответ | RPC | Что воспроизвести и что учесть в плане |
|---|---|---|---|
| Н-Б1 | да | `ListUnits`, `ListUnitsStream` | Комментарий подделки — на `ConfigCodec`; пять чисел, позиции могут различаться. Формат Hg не затрагивать |
| Н-Б2 | да | `ListUnits`, `ListUnitsStream`, дети узла; также путь по точке доступа | Ч3-1 — таблица из раздела 2.3. П-С-22 закрыть без новой пробы |
| Н-Б3 | да, с условием видимости | `ListUnits*`, `ListArchives` | Отдельная задача В-Б1: uid/AP, родитель-устройство, один объект с индексом 0, источники и право настройки устройств |

Решения В-Б1…В-Б4 менять не требуется.

## 5. Открытые вопросы

Нет. Выбор представления встроенных хранилищ в контракте уже отложен решением В-Б1 в отдельную задачу.

## 6. Самопроверка

Скрипт: `python3 docs/dev-notes/работа/ngp_answers_c_read_audit.py > docs/dev-notes/работа/ngp_answers_c_read_audit.out.txt`.

Результат: **91 опора, 3 вопроса, 6 строк таблицы Н-Б2, 75 ссылок-диапазонов, расхождений 0**. Критик отдельно проверил: ответы не выведены из имён полей; одинаковый `etag` не назван обязательным; прямой путь и дети узла не смешаны; `EmbeddedStorage` не приравнен к обычному `MultimediaStorage`; условие `ListArchives` и различие прав указаны явно. После рецензии исправлена фраза примера: `ListArchives` отдаёт точку доступа, а uid виден при чтении конфигурации.

## 7. Источники и ревизии

| Репозиторий | Ветка | Коммит | Рабочее дерево на начало исследования |
|---|---|---|---|
| `../ngp.axxon` | `task/PMD-6407_configurator_backend` | `64aaee1c65` | чистое, 0 изменений; совпадает с `proto/ngp/PIN` |
| `../consolem` | `main` | `5c3d80f` | чистое, 0 изменений |
| `../server-vms-course` | `main` | `81244832f` | 2034 изменённые записи, уже были |
| `configurator-backend` | `kimi/ngp-c-read` | `210b65e` | чистое, 0 изменений |

Соседние репозитории не менялись и не запускались. Формат Hg-ревизии и права кроме двух указанных в brief не исследовались.
