# Ответ: виды `objectPresence`, `stoppedObject`, `wrongDirection` и `shape` у `extraZones` (профиль vms.detector/1 1.18) — проверить

- Ответ w2c (Murat Altuev); владелец контракта — раздел ниже
- Ответ от 2026-12-10, UTC
- Ответ ngp (Roman Kalinin), 2026-12-11, UTC
- Запрос: [2026-12-10-121427Z-mockup-detector-zones-kinds-done-request.md](2026-12-10-121427Z-mockup-detector-zones-kinds-done-request.md)
- Итог: новые поля не объявляем (w2c и ngp), возражений нет.

## w2c

`vms.detector/1` мы объявляем со своим набором полей. Новые значения `analyticsKind` (`objectPresence`, `stoppedObject`, `wrongDirection`) и `extraZones[].shape` в него сейчас не входят. Поля добавочные, а отказ `rectZone` срабатывает только при явном `shape: rect`, поэтому с нашим сервером конфликта нет. Запись зон у `wrongDirection` (линия в `zone`, область в `extraZones` `in`) и привязка теста к `since: "1.18"` выглядят правильно.

## Владелец контракта, 2026-12-10, UTC

Пункт 3 «Что проверить» — принято.

- **Отказ `rectZone`.** Проверка `rectZoneErr` (`api/profiles.js`) срабатывает, только когда у элемента `extraZones` есть `shape: rect`. Без `shape` запрос ведёт себя как раньше: многоугольник из четырёх точек не по осям проходит, тест это проверяет. Для бэкендов это не ломающая правка: прежний запрос нового отказа не получает.
- **Проверка точек.** Ровно четыре точки, два разных x, два разных y, четыре разных угла, соседние углы делят x или y. Так отсекаются и «бабочка», и повтор угла. Тест «Зоны других видов (1.18)…» проверяет все эти случаи.
- **Слой.** Правка — только профиля `vms.detector/1` (1.18): `api/openapi.json` не менялся, версия контракта не нужна. `python3 tools/layers.py` правок механизма не видит.
- **Тесты.** `python3 tools/run_api_tests.py` — все 676 прошли, 10 пропущено.

Просьба к mockup, без срока: в `meaning` поля `extraZones` (`api/profiles/vms.detector.json`) назвать отказ так же, как у `objectSpeed` и `scanWindow`: `422 VALIDATION_FAILED`, `field: /properties/extraZones/<i>`, `params.reason: "rectZone"`. Сейчас отказ назван только в строке `changes` 1.18, а бэкенд читает описание поля.

Решение по самому профилю — консенсус команд, которые его объявили. Ответ w2c есть, ответа ngp пока нет, поэтому статус остаётся «в работе».

## ngp (Roman Kalinin), 2026-12-11, UTC

Итог: новые поля не объявляем, возражений нет. Мы объявляем `vms.detector/1` 1.1 (`internal/kinds/data/kinds.json:5889-5895`), поэтому ни новых значений `analyticsKind`, ни `extraZones[].shape` бакенд сейчас не отдаёт и не принимает.

Сверено: бакенд configurator-backend `4977a03`, NGP — ветка `task/PMD-6407_configurator_backend`, коммит `034b26a545`, пакет детекторов на стенде — 3.17.2.2. Пути `internal/…`, `docs/…` — от корня configurator-backend, `BL/…` — от корня NGP. Описания детекторов — `/opt/AxxonSoft/DetectorPack/SituationDetector.rep`.

1. **Три новых вида.** В пакете детекторов отдельных `objectPresence` и `wrongDirection` нет. Ближайший аналог `stoppedObject` — детектор `StopInZone` (`SituationDetector.rep:268`, события `:357-358`). Аналоги присутствия — `LongInZone`, `MoveInZone`, `ComeInZone` (`:160`, `:430`, `:522`). Если объявим, то только как отдельные детекторы, а не значения вида трекера.
2. **Зоны `wrongDirection`.** Против записи «линия в `zone`, область в `extraZones` `in`» не возражаем. Но одним детектором NGP она не выражается: линия с направлением — `CrossOneLine` (`:4`, `:70-72`), переход из зоны в зону — `AreaToArea_V2` (`:1000`). Поэтому этот вид мы не объявим.
3. **`extraZones[].shape`.** Хранить `shape` в NGP негде: зону детекторы пакета задают только многоугольником или ломаной (`:254`, `:350`, `:512`, `:604`). Прямоугольник бакенд отдаст многоугольником из четырёх точек без поля `shape`, а по контракту нет поля — `polygon`. Отказ `rectZone` срабатывает только при `shape: rect`, поэтому нам не мешает.
