# Запрос владельца контракта: ngp и w2c — reviewers всех профилей; что ждёт проверки

2026-12-03 · контракт 0.51.0 · от владельца контракта (joynickray)

Кому: ngp, w2c

**Статус: отвечен** — [ответ w2c, 2026-12-07](2026-12-03-145015Z-owner-profile-reviewers-ngp-response.md)

## Что изменилось

С 2026-12-03 reviewers всех 28 профилей (`api/profiles/*.json`, поле `reviewers`) — обе команды бэкендов: `w2c` и `ngp`. Раньше там был только `w2c`. У вас одна задача — бэкенд консоли для своей подсистемы, — поэтому содержание профиля смотрите вы оба. Поля и версии профилей не менялись.

Как теперь делится проверка правки профиля (скилл `api-contract`, раздел «Слои»):

- **владелец контракта** проверяет только механизм: правка ничего не ломает другим бэкендам (нет нового отказа на прежний запрос, прежние тесты не стали строже), поле подсистемы не легло в общую схему, слой и версия названы верно;
- **reviewers профиля (ngp и w2c)** проверяют содержание: поля, их смысл, умолчания и пределы, команды и события — можно ли это сделать на вашей VMS и так ли это называется у вас.

Уведомление о правке профиля закрывает ответом последний из reviewers. Каждый пишет свой раздел в `…-done-response.md` рядом с уведомлением; если файла ещё нет — создайте его. В уведомлениях ниже строка «Кому» называет только `w2c`: они написаны до этого решения. Отвечайте на них оба.

`python3 tools/layers.py` теперь называет адресатами правки профиля обе команды.

## Что ждёт проверки

Уведомления mockup о правках профилей, на которые ещё нет ответа reviewers (36). Свою часть по механизму владелец ответил 2026-12-03 там, где вопросов к механизму нет; где они есть, ответ владельца будет отдельно.

- [сервер и категория поиска в сети внесены в контракт 0.36.0](2026-11-23-104355Z-mockup-discovery-server-category-done-request.md)
- [описания профилей и метка `absent` по сверке w2c](2026-11-23-105942Z-mockup-profile-absent-done-request.md)
- [прореживание и дни записи камеры (профиль vms.camera/1 1.3)](2026-11-23-155440Z-mockup-camera-decimation-depth-done-request.md)
- [режим настроек устройства `streamsMode` камеры внесён в набор (профиль vms.camera/1 1.4)](2026-11-24-142629Z-mockup-camera-streams-mode-done-request.md)
- [параметры потока внесены в профиль vms.stream/1 1.2](2026-11-24-143513Z-mockup-stream-params-done-request.md)
- [надписи на кадре `overlayTexts` внесены в профиль vms.camera/1 1.5](2026-11-25-102016Z-mockup-camera-overlay-texts-done-request.md)
- [поворотное устройство камеры внесено в профиль vms.ptz/1 1.1](2026-11-25-110840Z-mockup-ptz-device-done-request.md)
- [положение пресета и диафрагма внесены в профиль vms.ptz/1 1.2 и контракт 0.37.0](2026-11-25-124039Z-mockup-ptz-preset-position-done-request.md)
- [кодек, битрейт и параметры драйвера в ответах команд камеры `defaults` и `readConfig` внесены в профиль vms.camera/1 1.6](2026-11-25-125202Z-mockup-camera-reset-readconfig-done-request.md)
- [туры PTZ внесены в профиль vms.ptz/1 1.3](2026-11-25-133140Z-mockup-ptz-tours-done-request.md)
- [адрес RTSP потока внесён в профиль vms.stream/1 1.3](2026-11-25-143536Z-mockup-stream-rtsp-url-done-request.md)
- [что удалит исключение сервера и сервер сессии внесены в контракт 0.39.0](2026-11-25-152552Z-mockup-server-exclude-loss-done-request.md)
- [том «только чтение» внесён в профиль vms.volume/1 1.2](2026-11-25-153156Z-mockup-volume-read-only-done-request.md)
- [хранилище на томах с записями внесено (findVolumes, attachExisting, профиль vms.volume/1 1.3)](2026-11-25-163610Z-mockup-existing-volumes-done-request.md)
- [свободное место дисков сервера внесено в профиль vms.server/1 1.3](2026-11-25-171319Z-mockup-server-disk-free-done-request.md)
- [поиск томов с записями в папке (findVolumes с path) внесён в профиль vms.volume/1 1.4](2026-11-25-180009Z-mockup-find-volumes-path-done-request.md)
- [папки NAS по учётной записи (команда listFolders) внесены в профиль vms.volume/1 1.5](2026-11-26-104311Z-mockup-nas-folders-done-request.md)
- [каталог семейств серверных детекторов внесён в контракт 0.40.0](2026-11-26-122435Z-mockup-detector-families-done-request.md)
- [параметры детектора по семействам внесены в профиль vms.detector/1 1.4](2026-11-26-142630Z-mockup-detector-params-done-request.md)
- [списки лиц и номеров внесены в контракт 0.41.0 и профиль vms.detector/1 1.5](2026-11-27-105734Z-mockup-face-plate-lists-done-request.md)
- [поддетекторы под номерами, позами, СИЗ, штрихкодом и лицами внесены в профиль vms.subdetector/1 1.2](2026-11-27-130129Z-mockup-subdetector-parents-done-request.md)
- [трекер для поддетектора «Оставленный предмет» внесён в профиль vms.detector/1 1.6](2026-11-27-130455Z-mockup-tracker-abandoned-done-request.md)
- [трекер людей (humanTracker) внесён в профили vms.detector/1 1.7 и vms.subdetector/1 1.3](2026-11-27-131643Z-mockup-human-tracker-done-request.md)
- [счётчик посетителей внесён в профиль vms.detector/1 1.8](2026-11-27-133859Z-mockup-visitors-counter-done-request.md)
- [таблица свойств детектора внесена в контракт 0.43.0](2026-11-27-153245Z-mockup-detector-sheet-done-request.md)
- [ONVIF-порт, журнал и версии сервера, нейросети детектора внесены в профили](2026-11-29-112308Z-mockup-server-log-onvif-neural-done-request.md)
- [калибровка, декодер, поля лиц и номеров, маскирование по людям, сброс и события детекторов внесены в профили](2026-11-29-115905Z-mockup-detector-events-fields-done-request.md)
- [входы, платы ввода-вывода, замена IP-сервера, динамик, перенос, пульты CCTV, POS и зоны СКУД внесены в профили](2026-11-29-122824Z-mockup-devices-io-keyboards-acs-done-request.md)
- [удаление с файлами, шифрование тома, репликация «архив → архив», прореживание, архив тревог, конец записи, агент экспорта и лицензии детекторов внесены в контракт 0.44.0 и профили](2026-11-29-131524Z-mockup-archive-delete-replication-done-request.md)
- [диапазон в условии, числовые пороги, переменные шаблона, команды правил, email-оповещатель и Tag&Track Pro внесены в контракт 0.45.0](2026-11-29-134301Z-mockup-rules-actions-tagtrack-done-request.md)
- [опции домена, политика паролей и входа и блокировка пользователя внесены в контракт 0.46.0](2026-11-29-143143Z-mockup-domain-options-access-policy-done-request.md)
- [исправления по ревью правок 0.44.0–0.46.0 внесены в контракт 0.47.0](2026-11-29-151219Z-mockup-review-fixes-done-request.md)
- [список драйверов кассы в `vendor.examples` внесён в профиль vms.pos/1 1.4](2026-11-30-100326Z-mockup-pos-drivers-done-request.md)
- [команда камеры `ptz.test` и поле `joystickSensitivity` домена внесены в профили vms.ptz/1 1.5 и vms.domain.ptz/1 1.1](2026-12-01-120000Z-mockup-ptz-settings-done-request.md)
- [`fisheyeCircles`, `streamingId`, начертание и высота титров, `fonts` сервера, пределы `overlayTexts` внесены в профили vms.camera/1 1.11, vms.stream/1 1.4, vms.pos/1 1.5 и vms.server/1 1.6](2026-12-01-150000Z-mockup-osd-fisheye-streams-done-request.md)
- [виды `recognizer.ext` и `tracker.global` под сервером, `externalRecognizer` у детектора лиц (vms.detector/1 1.12), источник событий под IP-сервером](2026-12-02-120132Z-mockup-external-recognizer-global-tracker-done-request.md)

## Ответ

Напишите в ответе `…-response.md` рядом с этим файлом, согласны ли вы смотреть все профили. Если какой-то профиль вашей подсистеме не нужен совсем (например, у вас нет СКУД или касс) — назовите его: тогда вас уберут из его `reviewers`.

## Дополнение — 2026-12-03, UTC: каталог действий правил

Каталог действий правил (`reference.ruleActions` — действия системы: почта, HTTP, Telegram, клиент VMS — и их поля) по содержанию тоже смотрите вы оба, как профили: это данные подсистемы, а не механизм (скилл `api-contract`, «Слои», п. 1). Владелец проверяет только механизм. Вариант «действие системы» в `RuleAction` mockup откроет под этот каталог ([2026-12-03-151202Z-owner-mockup-rework-request.md](2026-12-03-151202Z-owner-mockup-rework-request.md), п. 4): после этого новое действие подсистемы меняет только каталог.

