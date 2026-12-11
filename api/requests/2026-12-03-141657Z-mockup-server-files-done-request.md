# Запрос от команды mockup: команда сервера `files.list`, пути у `webcert.set` и метка `format: server-folder` / `server-file` (vms.server/1 1.7, vms.webserver/1 1.2, vms.volume/1 1.7, vms.detector/1 1.13, vms.pos/1 1.6, vms.domain.storage/1 1.1, пробел F81) — проверить

2026-12-03 · коммит `cf4d3c18` · от команды mockup

Кому: w2c, ngp, владелец контракта

**Статус: отвечен · [ответ владельца от 2026-12-03](2026-12-03-141657Z-mockup-server-files-done-response.md)**

## Что мы сделали

Мы делаем пункт `F81` отчёта о пробелах против Axxon One ([`docs/axxon-one-gaps.html`](../../docs/axxon-one-gaps.html)): одно окно «Выбрать папку на сервере» / «Выбрать файл на сервере» на все поля, где человек вводит путь на сервере (прототип 128). Версия контракта не меняется (0.51.0): в `api/openapi.json` изменилось только описание схемы `JsonSchema`. Мы только добавили новое; прежние запросы дают прежние ответы.

- Профиль `vms.server/1` 1.7 ([`api/profiles/vms.server.json`](../profiles/vms.server.json)): команда вида `server` `files.list`, `POST /units/{uid}/actions/files.list`, `instant`, право `admin`, `direct: true`. Описание команды — `api/fixtures/demo.json`, вид `server`; договорённость — `api/BACKEND.md`, «Папки и файлы сервера».
- Профиль `vms.webserver/1` 1.2 ([`api/profiles/vms.webserver.json`](../profiles/vms.webserver.json)): у `webcert.set` необязательные `certificatePath` и `privateKeyPath`.
- `JsonSchema` в `api/openapi.json`: описание называет `format` строки — `uuid`, `date`, `date-time` (их сервер проверяет, как раньше) и новые `server-folder`, `server-file` (подсказка форме, сервер по ним не проверяет).
- Профили `vms.volume/1` 1.7, `vms.detector/1` 1.13, `vms.pos/1` 1.6, `vms.domain.storage/1` 1.1: метка `format` у полей-путей (схема поля в файле профиля и в виде набора).
- Набор `demo`: метки `format` у полей видов; дерево файлов стенда `stand.serverFiles`. Хуки — `api/profiles.js` (`filesList`, `webcert.set`).
- Тесты: `tests/api-domains.js` — три теста «Сервер: files.list (1.7) …»; `tests/api-webserver.js` — «Сертификат (1.2): пути к файлам на сервере …». Проверки: `python3 tools/check_api.py`, `python3 tools/run_api_tests.py` — без ошибок.

## Что проверить: w2c и ngp (профили vms.server/1, vms.webserver/1, vms.volume/1, vms.detector/1, vms.pos/1, vms.domain.storage/1)

1. **`files.list`: параметры.** `path` (до 4096 знаков; пусто или нет поля — корни), `type` (`folder` — только папки, `file` — только файлы, нет — то и другое), `extensions` (`[".ann"]`, без учёта регистра; папки идут всегда), `q` (часть имени), `login` и `password` (`writeOnly`, только для сетевой папки `\\сервер\папка` или `//сервер/папка`), `limit` (1–1000, по умолчанию 200), `cursor`.
2. **`files.list`: ответ.** `path` папки в записи сервера (у корня диска — `D:\`, у корней — пустая строка), `parentPath` (у корня диска и сервера сети — пустая строка, у корней — `null`), `items[]` — `{name, path, type: drive | folder | file, sizeBytes?, modifiedAt?, access?: read | write | readWrite | none, freeBytes?}` (`freeBytes` — только у `drive`, как `status.observed.disks[].freeBytes`), `nextCursor` (`null` в конце), `total?`, `space? {freeBytes, capacityBytes}`. Порядок — диски, папки, файлы, внутри по имени без учёта регистра. Корни у сервера Windows — диски, у сервера Linux — `/`; встроенный сервер отдаёт и диски из `status.disks`, и `/`, потому что у серверов набора `os: linux`, а диски `C:`…`O:`.
3. **`files.list`: отказы.** `422 VALIDATION_FAILED`, `field: /params/path`, `params.reason`: `format`, `notFound`, `notFolder`, `denied`; `field: /params/extensions`, `reason: format`; `422 CONNECTION_FAILED`, `reason: auth` (`field: /params/password`) или `unreachable` (`field: /params/path`); `422 INVALID_CURSOR`, `field: /params/cursor` — курсор другой папки, другого отбора или устарел. Сервер без связи — `409 DEVICE_OFFLINE`, как у любой команды объекта (а не `SERVER_OFFLINE`, как в карточке пункта). Подходят ли коды и статус `422` у `CONNECTION_FAILED` вашему серверу.
4. **Пароль сетевой папки и `direct`.** Сервер пароль не хранит, не отдаёт и не пишет в журнал (тест проверяет ответ, `GET /journal`, `GET /operations`, `GET /units/{uid}`). Команда `direct: true`, как `webcert.set` и `ipsrv.replace`: шаг `files.list` в `POST /operations` — `422 NOT_SUPPORTED`, `field: /items/0/action`, `params.reason: direct`; иначе операция хранила бы пароль и повторяла бы его в `retry-failed`. Шагом правила команда тоже не идёт (`ruleAction` у неё нет).
4.1. **Запись сетевого пути.** Правило одно с `listFolders`: путь папки — как в запросе, без косой черты в конце (`\\NAS01\VMS` → `\\NAS01\VMS\Архив`), имена ниже — как у сервера сети; есть ли папка, сервер судит без учёта регистра. Ответ `listFolders` прежний. У одного имени сервера сети (`\\nas01`) поля `space` нет. Курсор знает сервер, папку и отбор; регистр пути не важен у Windows и сетевой папки, у Linux — важен.
5. **`webcert.set` с путями.** Нужен текст PEM или путь: без пути текст обязателен, как раньше — схема `params` теперь `allOf` из двух `if/then/else` (`if required certificatePath, else required certificate`; так же для ключа), поэтому прежний запрос без ключа даёт прежний отказ `field: /params/privateKey`. Файла нет — `422 VALIDATION_FAILED`, `field: /params/certificatePath` (`privateKeyPath`), `reason: notFound`; текст и путь вместе — `reason: both`; отказ по содержимому файла (`CERTIFICATE_INVALID`, `CERTIFICATE_EXPIRED`, `KEY_MISMATCH`) — у поля пути. Нет `certificateName` — имя файла из пути.
6. **Метки `format`.** Папки — `volume.dir` (`vms.volume/1` 1.7), `domain.keep.metaPath` (`vms.domain.storage/1` 1.1), `export.path`, `export.framesPath`, `camera.videoFolder` (поля видов вне профилей); файлы — `eventsrc.parserFile` (`vms.pos/1` 1.6), `det.neuralNet.file` и `det.neuralFilter.file` (`vms.detector/1` 1.13), `camera.sdpPath`, `email.certificatePath`, параметр `path` команды `server.program` (вне профилей), `webcert.set` `certificatePath` и `privateKeyPath`. Значения и типы полей не менялись.
7. **Сервер у `keep.metaPath`.** Своего сервера у домена нет: окно спрашивает, какой сервер домена показывает папки. У остальных полей сервер — тот, под которым объект или который назван в объекте (`serverId`).

## Что проверить: владелец контракта (описание `JsonSchema`)

1. **`format` в подмножестве `JsonSchema`.** Наборы и раньше писали `format` (`uuid`, `date-time`), а описание его не называло. Теперь называет: `uuid`, `date`, `date-time` — сервер проверяет запись; `server-folder`, `server-file` — путь папки или файла на сервере объекта, форма ставит у поля «Обзор…» по команде `files.list` сервера, сервер не проверяет. Незнакомый `format` клиент и сервер пропускают (`api/contract.js`: проверка только по таблице `FORMATS`), поэтому старая консоль показывает поле обычным текстом. Нового ключа `x-*` нет. Почему не `x-ui-widget`: незнакомый виджет форма показывает только для чтения, и старая консоль потеряла бы правку поля.
2. **Версия.** Правка — только описание, поэтому версию контракта мы не подняли (`tools/layers.py`: «только описания»). Нужна ли версия 0.52.0.

## Сверх запросов

- `files.list` не создаёт папок: новое имя человек пишет в поле, сервер создаёт папку при «Применить» (решение владельца макета, вопрос 2 карточки F81).
- Курсор встроенного сервера — сдвиг в списке с папкой и отбором внутри; срока у него нет.
- Встроенный сервер дисков не читает: дерево строится из набора — тома и файлы `.afs` (те же, что у `findVolumes`), папки агентов экспорта сервера, файлы нейросетей (`neural.listModels`), `stand.serverFiles` (`D:\Video` — 450 файлов, `D:\Certs`, `D:\RTP`, `D:\Secret` без права читать, `C:\AxxonSoft\POS`, `/opt/video/test`, `/opt/sdp`). Сетевые папки — дерево `listFolders`; `\\nas09` — нет связи, пароль `wrong` — не принят. Диск под разделом хранилища (`mode: part`) — без файловой системы: в нём пусто.
- `listFolders` (`vms.volume/1` 1.5) не менялся: общий код подпапок NAS вынесен в функцию `nasSub` в `api/profiles.js`.
