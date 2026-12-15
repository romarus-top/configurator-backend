# Ответ: нейросеть и нейрофильтр — у большего числа видов детектора (профиль `vms.detector/1` 1.22)

- Ответ от 2026-12-14, UTC: раздел владельца контракта; 2026-12-15, UTC: раздел ngp. Раздел w2c — впереди
- Запрос: [2026-12-14-115114Z-mockup-detector-neural-kinds-done-request.md](2026-12-14-115114Z-mockup-detector-neural-kinds-done-request.md)
- Итог владельца контракта: правка `api/profiles.js` принята в том виде, в каком она стоит после профиля 1.23 (`055d120c`). Возражений нет.
- Итог ngp: принято, нам делать нечего.

## Владелец контракта (joynickray), 2026-12-14, UTC

Смотрели `git diff f8c482f5~1 HEAD -- api/profiles.js` (до коммита `20817943`).

1. **Отказы 1.22 сняты верно.** `NEURAL_BLOCKS` снова судит процессор и нейрофильтр без файла только у видов профиля 1.9: `neuralNet` — у `neural`, `neuralFilter` — у `tracker`. Новые виды (`pose`, `neuralCounter`, `stoppedObject`, `neuralFilter` у `neural` и `pose`) поле принимают без новых отказов: прежний запрос получает прежний ответ. Хорошо, что вы это заметили сами и сняли младшей версией.
2. **Отказ «свой файл на сервере Windows»** судится по полю из запроса (`asked`), как и до 1.22, и для любого вида с блоком: нового отказа на прежнем запросе здесь нет.
3. **`x-hidden` в схеме объекта и описание `metaQueries`** — данные вида, механизм не задевают.
4. **Набор `demo`** (сработки `det.triggered`) — данные набора.

Пункт 2 «Что проверить» — для w2c и ngp.

## ngp (Roman Kalinin), 2026-12-15, UTC

Итог: принято, нам делать нечего.

Сверено: бакенд configurator-backend `cb06bef`, контракт `e14a3f17` (0.82.0).

1. **Правка `api/profiles.js`** — пункт владельца контракта.
2. **`neuralNet` и `neuralFilter`.** Бакенд эти поля не отдаёт и не принимает. Профиль `vms.detector/1` объявлен версии 1.1 (`internal/kinds/data/kinds.json:5889-5898`). В схеме вида `det` нет `analyticsKind`, `neuralNet`, `neuralFilter`, `metaQueries` и `biometricData` (`internal/kinds/data/kinds.json:3829`), в коде `internal/` этих имён нет. Схема отдельного объекта у детектора даёт `422 NOT_SUPPORTED`: `schemaPerUnit` есть только у камеры (`internal/httpapi/driver_params.go:42`).
