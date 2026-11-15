# Ответы исследователя NGP к прототипу 0.2: полный канал и виды детекторов (П2-5, П2-7)

Вопросы — открытые П2-5 и П2-7 из `docs/dev-notes/ngp-ответы-0.2б.md`. Заметка нужна адаптеру (B1), индексу (B3) и поддельному NGP (F2). Отвечаю только на часть, которую видно по коду. Время ответа не исследую.

Сокращения: `P` = `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`, `NBL` = `../ngp.axxon/BL/NativeBL`, `NBLO` = `../ngp.axxon/BL/NativeBL.offers`. Ссылки проверяет скрипт `docs/dev-notes/работа/ngp_answers_02c_audit.py` (раздел 5).

Термины. Точка доступа (`access_point`) — строка, под которой объект NGP виден в топологии. Предложение (offer) — описание объекта и его ссылок, из которого NativeBL строит топологию. Топология — модель объектов домена в памяти NativeBL.

## 0. Краткий вывод

- **П2-5: да.** Для точки доступа камеры `ListUnitsByAccessPoints` переводит её в uid видеоканала и вызывает тот же `ListUnit`, что `ListUnits`. Маска `0x5` даёт свойства канала и детей `Streaming.<n>` с их свойствами. Укороченного ответа на этом пути нет. Отличия касаются идентификаторов в `not_found_objects` и `unreachable_objects`: пакетный RPC возвращает там исходную точку доступа, а не uid. Право доступа то же.
- **П2-7: да, все три вида попадают в `detectors`, если предложение детектора связано с камерой.** Это `AVDetector`, встроенный детектор устройства и `AppDataDetector`. В `offline_detectors` NativeBL кладёт только компонент типа `OfflineAnalytics`. Точка доступа в `ListCameras` совпадает с точкой доступа ребёнка узла у `AVDetector` и `AppDataDetector`, а у встроенного детектора — с точкой доступа ребёнка видеоканала.

## 1. П2-5. Полнота `ListUnitsByAccessPoints` для видеоканала

**Короткий ответ.** Да: ответ на `Camera.access_point` строит та же ветка кода, что ответ `ListUnits` на uid канала. Поля и свойства не укорачиваются; состав детей задаёт общая маска `display_mode`.

### Доказательства: общий путь до `ListUnit`

- Обработчик убирает повторы точек доступа и передаёт `display_mode` без изменений (`NBL/ConfigurationService.cpp:1968-1972`).
- На каждом узле `PrepareListUnitByAPs` переводит точку доступа в uid. После этого `listUnitsByAps` вызывает `unitConfigurator->ListUnit(RequestedUnit(uid, displayMode), …)` (`NBL/ConfigurationService.cpp:1916-1934`). Обычный `ListUnits` вызывает тот же метод с `RequestedUnit(unitId, displayMode)` (`NBL/ConfigurationService.cpp:584-600`).
- Конфигуратор устройства принимает точку доступа только при праве `FEATURE_ACCESS_DEVICES_SETUP` и получает uid через `composeUid` (`NBL/IpintConfigurator.cpp:175-206`). Для `SourceEndpoint.video:<канал>:<поток>` `composeUid` возвращает `<устройство>/VideoChannel.<канал>` (`NBL/IpintConfiguratorHelper.cpp:1955-1968`). Номер потока в исходной точке доступа на uid канала не влияет.
- Обычный `ListUnits` на uid устройства проверяет то же право `FEATURE_ACCESS_DEVICES_SETUP` (`NBL/IpintConfigurator.cpp:155-172`). Если ни один конфигуратор не принял запрос, в том числе из-за отсутствия права, оба RPC кладут исходный идентификатор в `not_found_objects` и не создают ошибку RPC (`NBL/ConfigurationService.cpp:609-613`, `:1942-1946`).

### Доказательства: полный канал, свойства и потоки

- Ветка `VideoChannel` вызывает `GetVideoSourceUnit` (`NBL/IpintConfigurator.cpp:458-464`). Та вызывает `FillVideoSourceUnit` без аргумента `stripped` (`NBL/IpintListUnit.cpp:807-823`), а значение по умолчанию — `false` (`NBL/IpintConfigurator.h:407-417`). Ранний выход укороченного канала поэтому не срабатывает (`NBL/IpintListUnit.cpp:620-621`).
- Маска `0x5` объединяет `VM_WITH_PROPERTIES = 0x001` и `VM_WITH_SUB_UNITS = 0x004` (`P/config/ConfigurationService.proto:125-131`).
- Свойства канала заполняются при `WithProperties()` (`NBL/IpintListUnit.cpp:632-634`). При `WithSubunits()` цикл проходит все `vc.streamings`, строит uid `<uid канала>/Streaming.<streamIndex>` и вызывает `FillVideoStreamingUnit` (`NBL/IpintListUnit.cpp:709-729`). Этот вызов получает тот же `displayMode`, поэтому свойства потока тоже входят в ответ при маске `0x5` (`NBL/IpintListUnit.cpp:717-719`).

### Отличия только в идентификаторах ошибок

- При недоступном узле `ListUnits` возвращает uid в `unreachable_objects` (`NBL/ConfigurationService.cpp:135-143`), а `ListUnitsByAccessPoints` — исходную точку доступа (`NBL/ConfigurationService.cpp:1852-1859`). Исключение при построении объекта даёт то же различие (`NBL/ConfigurationService.cpp:602-606`, `:1935-1939`).
- Оба RPC объединяют ответы узлов по одним полям: `units`, `unreachable_objects`, `not_found_objects`, `extern_enum_constraints` (`NBL/ConfigurationService.cpp:496-505`, `:1872-1883`). Другого набора полей или отдельного правила прав у пакетного RPC нет.

### Что значит для адаптера, индекса и поддельного NGP

- **B1.** `ListUnitsByAccessPoints(Camera.access_point, 0x5)` подходит для чтения канала и потоков. Адаптеру не нужен отдельный разбор укороченного ответа. В `not_found_objects` и `unreachable_objects` он должен ожидать точку доступа из запроса.
- **B3.** Связь с камерой остаётся по равенству `Camera.access_point` и `Unit.access_point` канала; uid канала для этой связи не нужен.
- **F2.** Поддельный NGP должен вернуть тот же полный канал с детьми `Streaming`, который он вернул бы `ListUnits` на uid канала. При неизвестной точке доступа, отсутствии права или недоступном узле в списки ошибок он должен записать исходную точку доступа.

### Проверить на стенде

- Сравнить на одной камере ответы `ListUnitsByAccessPoints(Camera.access_point, 0x5)` и `ListUnits(uid канала, 0x5)`: поля канала, свойства и число потоков с их свойствами.
- Проверить `not_found_objects` без `FEATURE_ACCESS_DEVICES_SETUP` и `unreachable_objects` при недоступном узле. Измерить время ответа на 78 и 1000 точек доступа; по коду время не оценивается.

## 2. П2-7. Виды детекторов в `ListCameras` и пары в `ListUnits`

**Короткий ответ.** Все три вида становятся общим компонентом `Detector` и попадают в `detectors`, если обход ссылок от камеры до них доходит. `AppDataDetector` не является исключением. Строки `access_point` совпадают с `ListUnits` у всех трёх видов.

| Вид детектора | `detectors` / `offline_detectors` | `access_point` в `ListCameras` | Пара в `ListUnits`, совпадение строки |
|---|---|---|---|
| `AVDetector` | `detectors` | `<uid детектора>/EventSupplier` | ребёнок узла `AVDetector`; **совпадает** |
| Встроенный детектор устройства | `detectors` | `<устройство>/EventSupplier.analytics:<канал>:<id>:<имя>` | ребёнок видеоканала `Detector`; **совпадает** |
| `AppDataDetector` | `detectors` | `<uid детектора>/EventSupplier` | ребёнок узла `AppDataDetector`; **совпадает** |

### Доказательства: обход камеры не отбирает детекторы по типу объекта

- При `VIEW_MODE_FULL` `fillCamera` создаёт `CameraFiller` и обходит компоненты камеры (`NBL/NodeService.cpp:2131-2151`). Обход начинается со связанных компонентов камеры и рекурсивно идёт по обратным ссылкам предложений (`NBL/TopologyProvider.h:257-280`, `:161-191`).
- Кэш предложений создаёт ссылку для каждого reference-свойства, а не только для `media_source` (`NBLO/src/OffersCache.cpp:179-196`). Обход не содержит условия по `AVDetector`, `AppDataDetector` или встроенному детектору (`NBL/TopologyProvider.h:178-191`).
- Любое предложение типа `DETECTOR_EVENT_OFFER` превращается в компонент `Detector` (`NBL/ComponentModel.cpp:1507-1526`). Его `Id()` равен точке доступа предложения (`NBL/ComponentModel.cpp:1079-1107`).
- `CameraFiller` принимает любой `NComponents::Detector`. Он выбирает `offline_detectors` только по `IsOfflineAnalytics`, иначе добавляет объект в `detectors` (`NBL/NodeService.cpp:418-425`). `ConvertComponent` переносит `Id()` в `domain.Detector.access_point` через `fillPrimaryInfo` (`NBL/ComponentConverter.cpp:646-650`, `:92-103`).
- Признак `IsOfflineAnalytics` выставляется только для объектного типа `OfflineAnalytics`; `AVDetector`, встроенный детектор и `AppDataDetector` его не получают (`NBL/ComponentModel.h:773-800`, `:826-832`). Это совпадает с назначением полей в proto: `detectors` — живые детекторы, `offline_detectors` — офлайн-аналитика (`P/domain/Domain.proto:356-359`).

### Доказательства: `AVDetector` и `AppDataDetector`

- Один `DetectorConfigurator` обрабатывает `AVDetector`, `DetectorEx` и `AppDataDetector` (`NBL/DetectorConfigurator.cpp:660-676`).
- Общий код сохранения предложения создаёт `DETECTOR_EVENT_OFFER`, ставит `media_source = mainConf.sourceName` и точку доступа `<служба>/EventSupplier` (`NBL/DetectorConfigurator.cpp:480-518`). У `AppDataDetector` нет другой ветки предложения детектора.
- При создании `AppDataDetector` источником может быть `AppDataSource`: код записывает его точку доступа в `sourceName` и сохраняет родительский детектор (`NBL/DetectorConfigurator.cpp:2312-2318`). Для вложения под серверный детектор код проходит его `AppDataSources` и тоже задаёт `ParentDetector` (`NBL/DetectorConfigurator.cpp:2421-2429`). Эти ссылки входят в общий обход камеры.
- В ответе на uid узла оба типа попадают в дети через `AddStrippedDetectorUnit` (`NBL/NodesConfigurator.cpp:150-181`). Эта функция строит `access_point` заменой суффикса uid на `EventSupplier` и сохраняет исходный тип объекта (`NBL/DetectorConfigurator.cpp:3066-3081`).
- В `ListCameras` точка доступа приходит из того же предложения. Поэтому для обоих типов она равна `access_point` ребёнка узла, без преобразования строки в адаптере.

### Доказательства: встроенный детектор устройства

- Конфигуратор устройства публикует для каждого `vc.detectors` предложение `DETECTOR_EVENT_OFFER` со ссылкой `media_source` на камеру. Точку доступа строит `composeAnalyticsAP` (`NBL/IpintConfiguratorHelper.cpp:2900-2906`, `:2923-2938`).
- `composeAnalyticsAP` даёт `EventSupplier.analytics:<канал>:<id>:<имя>` (`NBL/IpintConfiguratorHelper.cpp:1891-1895`).
- В `ListUnits` встроенные детекторы — дети видеоканала. Их uid получает суффикс `Detector.<id>`, а `FillDetectorUnit` вызывает ту же `composeAnalyticsAP` и записывает результат в `access_point` (`NBL/IpintListUnit.cpp:732-754`, `:399-415`; константа типа — `NBL/IpintConfigurator.cpp:90`).
- Предложение и ответ `ListUnits` используют одну функцию с одинаковыми параметрами, поэтому строка в `ListCameras` совпадает с `access_point` ребёнка канала.

### Пример строк

Для узла `Server1`, устройства `DeviceIpint.5`, канала 0 и встроенного детектора с id 3:

| Вид | Пример `access_point` |
|---|---|
| `AVDetector` | `hosts/Server1/AVDetector.1/EventSupplier` |
| `AppDataDetector` | `hosts/Server1/AppDataDetector.2/EventSupplier` |
| Встроенный | `hosts/Server1/DeviceIpint.5/EventSupplier.analytics:0:3:MotionDetection` |

Первые две строки собирает замена суффикса на `EventSupplier` (`NBL/DetectorConfigurator.cpp:3073-3078`), третью — `composeAnalyticsAP` (`NBL/IpintConfiguratorHelper.cpp:1891-1895`).

### Что значит для адаптера, индекса и поддельного NGP

- **B1.** В `ListCameras` с `VIEW_MODE_FULL` нужно принимать детекторы всех трёх видов как один формат `domain.Detector`. Поле `offline_detectors` не заменяет и не дополняет эти три вида.
- **B3.** Связь с объектом индекса — точное равенство `domain.Detector.access_point` и `Unit.AccessPoint`. Пары находятся у детей узла для `AVDetector` и `AppDataDetector`, у детей видеоканала для встроенных. Если индекс не содержит такой объект, связь остаётся без пары; это не повод синтезировать uid из точки доступа.
- **F2.** Для каждого вида поддельный NGP должен отдать одну строку `access_point` в `ListCameras` и в соответствующем ребёнке `ListUnits`. Встроенный детектор надо поместить под видеоканал, `AVDetector` и `AppDataDetector` — под узел. Все три идут в `detectors`; `offline_detectors` заполняется только для отдельного вида `OfflineAnalytics`.

### Проверить на стенде

- На конфигурации с тремя видами детекторов вызвать `ListCameras(VIEW_MODE_FULL)` и сверить их списки и точки доступа с `ListUnits` узла и видеоканала.
- Проверить `AppDataDetector`, созданный под камерой и под серверным детектором: оба ли попадают в `detectors` той же камеры.
- Проверить, что `OfflineAnalytics` попадает только в `offline_detectors`.

## 3. Итог для планировщика

| Вопрос | Ответ | Что учесть в B1/B3/F2 |
|---|---|---|
| П2-5 | да | общий полный ответ канала; ошибки содержат точку доступа, а не uid |
| П2-7 | да для всех трёх видов | точное равенство `access_point`; все три — `detectors`, не `offline_detectors` |

П2-5 и П2-7 можно снять из списка вопросов, видимых по коду. Проверки на живом NGP остаются в разделах 1 и 2. Выбор реализации остаётся за владельцами B1, B3 и F2.

## 4. Открытые вопросы

Нет.

## 5. Самопроверка

Скрипт `docs/dev-notes/работа/ngp_answers_02c_audit.py` проверяет опорные строки и все ссылки `путь:строка` заметки. Вывод — `docs/dev-notes/работа/ngp_answers_02c_audit.out.txt`. Итог: опор 74, расхождений 0; ссылок-диапазонов 49, ошибок 0.

Рецензия: ответ П2-5 ограничен существующим каналом и одинаковой маской; различие идентификаторов ошибок вынесено отдельно. Ответ П2-7 ограничен детекторами, связанными с камерой; из общего компонента не сделан вывод, что любой детектор домена попадает в каждую камеру. События и действия (Н-27) не исследовались. Скрипт не нашёл расхождений, правки ссылок не потребовались.

## 6. Источники и ревизии

Пин proto — `13eb1a57fb` (`proto/ngp/PIN`). Коммит `../ngp.axxon` совпадает с пином.

| Репозиторий | Ветка | Коммит | Рабочее дерево до заметки |
|---|---|---|---|
| `../ngp.axxon` | `task/ai-bootstrap` | `13eb1a57fb` | чистое |
| `../consolem` | `main` | `590e3cc` | чистое |
| `../server-vms-course` | `main` | `81244832f` | 2034 изменения; источник не использовался |
| configurator-backend | `kimi/ngp-p02c` | `2611276` | 2 изменения, не от этой задачи |
