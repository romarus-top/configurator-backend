# Ответы исследователя NGP к прототипу 0.2: связи потоков и детекторов (Н-25…Н-27)

Вопросы — `docs/plans/0.2-виды.md`, раздел 9 (задача Q1). Заметка нужна тому, кто пишет адаптер (B1), загрузчик индекса (B3) и поддельный NGP (F2). Ответы Н-20…Н-24 — в `ngp-ответы-0.2.md`; здесь они только используются.

Сокращения: `P` = `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`, `NBL` = `../ngp.axxon/BL/NativeBL`, `NBLO` = `../ngp.axxon/BL/NativeBL.offers`, `CH` = `../ngp.axxon/Primitives/CorbaHelpers/include/CorbaHelpers`. Ссылки проверены скриптом `docs/dev-notes/работа/ngp_answers_02b_audit.py` (раздел 5).

Термины. Точка доступа (access point) — строка, под которой объект NGP публикует себя в топологии (топология — модель объектов домена в памяти NativeBL). Предложение (offer) — запись, которую конфигуратор объекта отдаёт в топологию; из предложений NativeBL строит компоненты `ListCameras`.

## 0. Краткий вывод

- **Н-25, поток: да.** Строка `stream_acess_point` потока в `ListCameras` и строка `access_point` потока `Streaming` в `ListUnits` строятся одной функцией NGP из одних и тех же полей: устройство, номер канала, порядковый номер потока. NGP сам ищет поток в топологии по этой строке. Пример: `hosts/Server1/DeviceIpint.5/SourceEndpoint.video:0:1`.
- **Н-25, uid видеоканала: прямого поля нет, но разбор строк не нужен.** В `domain.Camera` нет uid видеоканала. Зато точка доступа камеры совпадает с `access_point` видеоканала в `ListUnits`. Есть RPC `ListUnitsByAccessPoints`: он принимает точки доступа камер, сам переводит их в uid каналов и отдаёт каналы с потоками. Это тот же один пакетный RPC, что в плане.
- **Н-26: да для детекторов `AVDetector`.** У серверного детектора `access_point` в `ListUnits` и `access_point` в `ListCameras` — одна строка `<uid детектора>/EventSupplier`. NGP сам ищет предложение детектора по этой строке. Встроенные детекторы устройства и `AppDataDetector` индекс 0.1 не строит, у них совпадения с детьми узла нет.
- **Попутная находка, важная для B1.** Адаптер 0.1 вызывает `ListCameras` без поля `view`. По умолчанию NGP отдаёт камеры без потоков и детекторов. Чтобы получить `video_streams` и `detectors`, адаптер должен передать `view = VIEW_MODE_FULL`.
- **RPC на построение индекса: 6** (5 из 0.1 и пакетный `ListUnitsByAccessPoints`). Если владелец предпочтёт `ListUnits` по uid, тоже 6, но адаптер переводит точку доступа камеры в uid канала сам, повторяя правило NGP.
- **Н-27.** Где искать события и действия камеры — раздел 3; глубоко не исследовано.

## 1. Н-25. Поток `ListCameras` и поток `ListUnits`

**Короткий ответ.** Да, строки равны. uid видеоканала в `domain.Camera` нет, но точка доступа камеры равна точке доступа канала, и NGP принимает её в `ListUnitsByAccessPoints`.

### Доказательства: поток в `ListCameras`

- `stream_acess_point` — это `Id()` компонента `VideoStreaming` (`NBL/ComponentConverter.cpp:636-644`, строка `:639`).
- `Id()` компонента — точка доступа предложения `VideoSource`: компонент создаётся с `f.AccessPoint()` и под этим же ключом кладётся в топологию (`NBL/ComponentModel.cpp:620-621`, `:632`; конструктор — `NBL/ComponentModel.h:303-307`).
- Предложение `VideoSource` публикует конфигуратор устройства NativeBL. Для каждого канала и каждого потока по порядку он ставит точку доступа `composeVideoAP(serviceName, chIndex, streamIndex)`, а `origin` — точку доступа потока 0 того же канала (`NBL/IpintConfiguratorHelper.cpp:2808-2811`, `:2876-2897`). `chIndex` — это `ch.id` канала (`:2810`).
- `composeVideoAP` даёт `<имя устройства>/SourceEndpoint.video:<канал>:<номер потока>` (`NBL/IpintConfiguratorHelper.cpp:1825-1828`; константы — `NBL/UnitConfigurator.h:23`, `:25`, разделитель «точка» — `:49-52`).
- Имя устройства в предложении — без узла (`NBL/ConfiguratorUtils.cpp:40-45`). Узел добавляет кэш предложений при разборе: точка доступа — ссылочное свойство, и `Qualify` дописывает к нему узел (`NBLO/src/OffersCache.cpp:333-336`, `:380-382`).
- Камера NGP — это поток 0. Компонент `Camera` создаётся по `origin` потока, и его `Id()` равен точке доступа потока 0 (`NBL/ComponentModel.cpp:1609-1617`).

### Доказательства: поток в `ListUnits`

- Ответ на uid видеоканала строит `FillVideoSourceUnit`. Он берёт имя устройства с узлом (`Qualify` — узел текущего процесса, `CH/ObjectName.h:683-692`) и считает `cameraAP = composeVideoAP(…, vc.id, 0)` (`NBL/IpintListUnit.cpp:575-576`).
- У канала `uid` — запрошенный uid, а `access_point` — `cameraAP` (`NBL/IpintListUnit.cpp:604-605`).
- Потоки — по порядку `vc.streamings`: `streamAP = composeVideoAP(…, vc.id, streamIndex)`, uid — `<uid канала>/Streaming.<streamIndex>` (`NBL/IpintListUnit.cpp:712-716`).
- `FillVideoStreamingUnit` ищет в топологии компонент `VideoStreaming` именно по `streamAP` и ставит `access_point = streamAP` (`NBL/IpintListUnit.cpp:186-191`). Значит, NGP сам опирается на равенство строк.
- Запрос по uid NGP пересылает узлу, которому принадлежит uid (`NBL/ConfigurationService.cpp:518-524`). Поэтому `Qualify` в ответе даёт узел устройства, тот же, что в топологии.

### Доказательства: uid видеоканала

- Поля `domain.Camera` — `access_point`, `device_id` и другие; поля с uid видеоканала нет (`P/domain/Domain.proto:318-389`). `device_id` — uid устройства, а не канала (`NBL/ComponentConverter.cpp:135-139`).
- NGP переводит точку доступа камеры в uid канала разбором строки: `SourceEndpoint.video:<канал>:<поток>` → `VideoChannel.<канал>` (`NBL/IpintConfiguratorHelper.cpp:1955-1968`). Так же NGP поступает в `ListSimilarUnits` (`NBL/ConfigurationService.cpp:1310-1320`).
- `ListUnitsByAccessPoints` (`P/config/ConfigurationService.proto:148-152`, `:424`) принимает точки доступа. Конфигуратор устройства переводит точку доступа в uid этим правилом (`NBL/IpintConfigurator.cpp:175-206`). Затем NGP отвечает так же, как `ListUnits` на uid канала (`NBL/ConfigurationService.cpp:1916-1934`; ветка канала — `NBL/IpintConfigurator.cpp:458-463`).
- Точки доступа `ListUnitsByAccessPoints` тоже рассылаются по узлам (`NBL/ConfigurationService.cpp:1836-1840`).
- Право то же, что у `ListUnits` на устройство: `FEATURE_ACCESS_DEVICES_SETUP` (`NBL/IpintConfigurator.cpp:161-162`, `:177-178`). Без права точка доступа попадает в `not_found_objects` (`NBL/ConfigurationService.cpp:1942-1945`), а ошибки RPC нет.

### Доказательства: `ListCameras` отдаёт потоки только в полном виде

- `ListCamerasRequest.view` по умолчанию — `VIEW_MODE_NO_CHILD_OBJECTS`: камера без потоков, микрофонов и PTZ (`P/domain/Domain.proto:477-486`, `:611-614`).
- `ListCameras` передаёт `view` в `fillCamera` (`NBL/NodeService.cpp:886`, `:937`). Потоки и детекторы добавляются только при `VIEW_MODE_FULL` (`NBL/NodeService.cpp:2145-2151`).
- Адаптер 0.1 поле `view` не задаёт (`internal/ngp/cameras.go:37`).
- Поток попадает в ответ, только если у пользователя есть доступ к камере на просмотр (`NBL/NodeService.cpp:405-414`).

### Пример строк

Камера `DeviceIpint.5` узла `Server1`, канал 0, два потока:

| Что | Строка | Откуда |
|---|---|---|
| `Camera.access_point` | `hosts/Server1/DeviceIpint.5/SourceEndpoint.video:0:0` | поток 0 |
| `Camera.device_id` | `hosts/Server1/DeviceIpint.5` | устройство |
| `VideoStreaming.stream_acess_point`, поток 1 | `hosts/Server1/DeviceIpint.5/SourceEndpoint.video:0:1` | `ListCameras` |
| uid канала в `ListUnits` | `hosts/Server1/DeviceIpint.5/VideoChannel.0` | правило NGP |
| `access_point` канала в `ListUnits` | `hosts/Server1/DeviceIpint.5/SourceEndpoint.video:0:0` | = `Camera.access_point` |
| uid потока 1 в `ListUnits` | `hosts/Server1/DeviceIpint.5/VideoChannel.0/Streaming.1` | |
| `access_point` потока 1 в `ListUnits` | `hosts/Server1/DeviceIpint.5/SourceEndpoint.video:0:1` | = `stream_acess_point` |

Номер потока в строке — позиция в списке потоков канала, а не `streaming_id` потока.

### Что значит для адаптера и поддельного NGP

- **Связь потоков — равенство строк.** Поток `ListUnits` связывается с потоком `ListCameras` по `access_point` = `stream_acess_point`. Номер потока консоли берётся из `stream_index` потока или из позиции, без разбора строк.
- **Пакет для разрешения и кодека — `ListUnitsByAccessPoints`** со списком `Camera.access_point` и маской `0x5`. Каналы ответа связываются с камерой по `access_point`. Это один RPC, всего 6 на построение индекса. Адаптеру нужен новый метод: в `internal/ngp/units.go` есть только `ListUnits`.
- **Запасной путь — `ListUnits` по uid.** Адаптер сам переводит `…/SourceEndpoint.video:<канал>:0` в `…/VideoChannel.<канал>`, повторяя правило NGP. Это разбор строки, и его форма может измениться вместе с NGP. Тоже 7 RPC.
- **B1:** `ListCameras` вызывать с `view = VIEW_MODE_FULL`, иначе `video_streams` и `detectors` пустые.
- **Права.** Без `FEATURE_ACCESS_DEVICES_SETUP` пакет вернёт все точки доступа в `not_found_objects`. Индекс строится без `res` и `codec` (К-10), а в журнал идёт `WARN` с числом ненайденных.
- **F2.** Поддельный NGP сейчас задаёт `Camera.access_point` uid-ом набора (`tests/fakengp/fixture.go:229`, П1-13). Для связи достаточно трёх равенств, форма строк NGP не обязательна:
  1. `stream_acess_point` потока в `ListCameras` = `access_point` потока `Streaming` в ответе на канал;
  2. `access_point` канала = `Camera.access_point`;
  3. `ListUnitsByAccessPoints([Camera.access_point])` отдаёт канал с потоками-детьми; uid канала — любой, но потоки — `<uid канала>/Streaming.<номер>`.
  Если выбран запасной путь, поддельному NGP нужна форма строк NGP целиком (`…/SourceEndpoint.video:<канал>:<поток>`), иначе перевод в uid не сработает.

### Проверить на стенде

- П2-5: `ListUnitsByAccessPoints` на точку доступа камеры отдаёт полный канал с потоками, а не укороченный; время ответа на 78 и на 1000 точек.
- П2-6: `ListCameras` с `VIEW_MODE_FULL` отдаёт `video_streams` в порядке номеров и столько же, сколько потоков у канала в `ListUnits`. Топология обновляется по предложениям асинхронно, и сразу после правки устройства списки могут расходиться.

## 2. Н-26. Детектор `ListCameras` и детектор под узлом

**Короткий ответ.** Да для `AVDetector`: `domain.Detector.access_point` = `access_point` ребёнка узла `AVDetector` = `<uid детектора>/EventSupplier`. uid детектора — эта строка без суффикса `/EventSupplier`.

### Как индекс 0.1 строит детекторы

- Загрузчик зовёт `ListUnits` на uid узлов с маской 5 и берёт детей типа `AVDetector`: uid, имя, `detector_type`, `camera_ref` из `traits` (`internal/index/load.go:54`, `:84-93`). Точку доступа детектора индекс не хранит (`internal/index/snapshot.go:72-79`), хотя адаптер её читает (`internal/ngp/units.go:15`).

### Доказательства

- Дети узла: для `AVDetector` и `AppDataDetector` NGP строит uid `hosts/<узел>/<Тип>.<номер>` (`NBL/NodesConfigurator.cpp:159-162`, `:173-181`).
- Укороченный детектор: `uid` — этот uid, `access_point` — uid с суффиксом `EventSupplier` (`NBL/DetectorConfigurator.cpp:3073-3078`). По этой же строке NGP ищет предложение детектора и берёт из него имя и состояние (`NBL/DetectorConfigurator.cpp:3083-3091`).
- Полный ответ на uid детектора даёт ту же пару (`NBL/DetectorConfigurator.cpp:752-755`, `:803-805`), а `camera_ref` — точку доступа камеры (`:754`, `:837`).
- Предложение детектора публикует его конфигуратор: точка доступа — `<имя детектора>/EventSupplier` (`NBL/DetectorConfigurator.cpp:490`, `:503-516`). Узел дописывает кэш предложений (`NBLO/src/OffersCache.cpp:333-336`).
- Компонент `Detector` создаётся с `Id = f.AccessPoint()` (`NBL/ComponentModel.cpp:1104-1107`), а `domain.Detector.access_point` = `Id()` (`NBL/ComponentConverter.cpp:646-648`, `:93-100`).
- Обратный перевод в NGP — отрезать `/EventSupplier` (`NBL/ConfigurationService.cpp:807-811`) или дописать его к uid (`:886`).
- В `ListCameras` детектор попадает обходом связей от камеры: от потока к декодеру и к детектору по ссылкам `media_source` (`NBL/TopologyProvider.h:161-191`, `NBLO/src/OffersCache.cpp:179-196`). Офлайн-детекторы идут в `offline_detectors`, остальные — в `detectors` (`NBL/NodeService.cpp:418-425`).

### Кто не совпадает

- **Встроенные детекторы устройства.** Точка доступа — `<устройство>/EventSupplier.analytics:<канал>:<id>:<имя>` (`NBL/IpintConfiguratorHelper.cpp:1890-1894`, `:2923-2936`). Они дети видеоканала, а не узла, и индекс 0.1 их не строит. В `domain.Camera.detectors` они есть.
- **`AppDataDetector`.** Он ребёнок узла с той же формой uid и точки доступа (`NBL/DetectorConfigurator.cpp:712-713`), но индекс 0.1 берёт только тип `AVDetector` (`internal/index/load.go:84`). Попадает ли он в `domain.Camera.detectors`, по коду не прослежено (П2-7).

### Что значит для адаптера и поддельного NGP

- **B3.** Группы детектора из `ListCameras` связываются с детектором индекса по точке доступа: в `Detector` индекса добавить `AccessPoint` из `Unit.AccessPoint`. Перевод «uid + `/EventSupplier`» даёт ту же строку, но это разбор строк, и он не нужен. Дополнительного RPC нет.
- **Детекторы `ListCameras` без пары** в индексе (встроенные, `AppDataDetector`) адаптер пропускает. Это поведение 0.1: таких детекторов в дереве нет.
- **F2.** Поддельный NGP уже ставит `access_point = uid + "/EventSupplier"` (`tests/fakengp/config.go:462-469`, с пометкой `UNVERIFIED`). Пометку можно заменить ссылкой `NBL/DetectorConfigurator.cpp:3073-3078`. В `ListCameras` поддельный NGP должен отдать в `detectors` той камеры, на которую указывает `camera_ref`, `Detector` с той же строкой `access_point` и группами.

### Проверить на стенде

- П2-7: какие детекторы приходят в `domain.Camera.detectors` с `VIEW_MODE_FULL`: `AVDetector`, встроенные, `AppDataDetector`; совпадают ли их `access_point` с детьми узла.

## 3. Н-27. Где искать события и действия камеры

Только пометка, без исследования.

- События детектора: `domain.Detector.events` (`P/domain/Domain.proto:241-266`). NGP заполняет их из свойства `event_types` предложения детектора (`NBL/ComponentModel.cpp:1155-1168`) и переводит имена по каталогу драйвера (`NBL/ComponentConverter.cpp:718-722`). Источник — каталог детекторов, его можно читать без отдельного RPC вместе с `ListCameras`.
- Действия: сообщения `*Action` в `P/logic/Macro.proto` (с `:317`), правила — `LogicService.ListMacros` (`P/logic/LogicService.proto:489-497`). Как действие привязано к камере, видно в разборе макросов (`NBL/LogicService.cpp:3003`, `:3077`).
- Состояния камеры (охрана, тревога) — `domain.Camera.armed` и `LogicService.ChangeArmState` (`P/logic/LogicService.proto:526`).

## 4. Итог для планировщика

| Вопрос | Ответ | RPC на построение индекса | Что воспроизвести в F2 |
|---|---|---|---|
| Н-25, поток | да | — | `stream_acess_point` = `access_point` потока `Streaming` |
| Н-25, uid канала | частично: поля нет, но есть `ListUnitsByAccessPoints` по `Camera.access_point` | **7** (6 из 0.1б + 1 пакет; `docs/dev-notes/журнал-прототипов.md:62`) | `access_point` канала = `Camera.access_point`; `ListUnitsByAccessPoints` |
| Н-26 | да для `AVDetector`, нет для встроенных и `AppDataDetector` | 6, без нового RPC | `Detector.access_point` в `ListCameras` = `access_point` ребёнка узла |
| попутно | `ListCameras` без `VIEW_MODE_FULL` не отдаёт потоки и детекторы | — | поддельный NGP отдаёт `video_streams` и `detectors` только при `VIEW_MODE_FULL` |

Строку плана «5, если Н-25 отрицательный» можно убрать: Н-25 положительный. План нужно поправить в трёх местах: B1 — `view = VIEW_MODE_FULL` и метод `ListUnitsByAccessPoints`; B3 — точка доступа детектора в индексе; F2 — три равенства из раздела 1.

## 5. Самопроверка

Скрипт `docs/dev-notes/работа/ngp_answers_02b_audit.py`: опорные строки (в строке есть ожидаемый текст) и все ссылки `путь:строка` заметки, включая файлы этого репозитория. Вывод — `docs/dev-notes/работа/ngp_answers_02b_audit.out.txt`. Итог: опор 67, расхождений 0; ссылок-диапазонов 80, ошибок 0.

Исправлено при самопроверке: ссылка на детекторы `NodeService.cpp` сдвинута на две строки; две опоры скрипта указывали на соседнюю строку. Роль критика: утверждение «`ListUnitsByAccessPoints` отдаёт полный канал» выведено из общей ветки `ListUnit` и вынесено в П2-5; попадание `AppDataDetector` в `ListCameras` не прослежено и вынесено в П2-7.

## 6. Источники и ревизии

| Репозиторий | Ветка | Коммит | Рабочее дерево |
|---|---|---|---|
| `../ngp.axxon` | `task/ai-bootstrap` | `13eb1a57fb` | чистое |
| configurator-backend | `main` | `2611276` | чистое до заметки |
