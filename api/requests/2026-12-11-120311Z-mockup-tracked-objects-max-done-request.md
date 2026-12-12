# Запрос от команды mockup: предел `trackedObjectsMax` у детектора (профиль vms.detector/1 1.19) — проверить

2026-12-11 · коммиты `3036f37b`, `7b0c65d3` · от команды mockup

Кому: w2c, ngp, владелец контракта

**Статус: отвечен** — [ответы ngp, владельца контракта и w2c, 2026-12-11](2026-12-11-120311Z-mockup-tracked-objects-max-done-response.md)

## Что мы сделали

Мы закрыли пункт `F140` отчёта о пробелах против Axxon One ([`docs/axxon-one-gaps.html`](../../docs/axxon-one-gaps.html)) в прототипе 154 (поддетекторы, группа 5 раздела `det`). Версия контракта не меняется: `api/openapi.json` не правился. Профиль `vms.detector/1` — 1.19. Только добавление: прежние запросы ведут себя как раньше.

1. **Свойство `trackedObjectsMax`** (`api/profiles/vms.detector.json`, схема вида `det`): целое от 1, только чтение. Сколько объектов одновременно ведут поддетекторы детектора. Нет поля — без предела, как раньше. Axxon One: «You can track up to 25 objects at the same time» (стандартные поддетекторы, документ 292156 в lexiro).
2. **Новая проверка сервера** (`api/profiles.js`, хук `vms.subdetector/1`, `subProblem`): у родителя есть `trackedObjectsMax`, а у поддетектора `multi` `minObjects` или `maxObjects` больше — `422 VALIDATION_FAILED`, `field: /properties/minObjects` или `/properties/maxObjects`, `params: {reason: "aboveTracked", max}`. Проверка идёт при создании и в правке, где есть `minObjects`, `maxObjects` или `subdetectorKind`. Правка других полей поддетектора, которое уже выше предела, проходит. Без поля у родителя проверки нет.
3. **Сброс к умолчаниям** (`defaults` детектора) не отдаёт свойства только для чтения: иначе `PATCH` с результатом давал бы 422 на `trackedObjectsMax`.
4. **Набор `demo`**: `trackedObjectsMax: 25` у детектора движения `30000016-0000-…` и трекера `30000027-0001-…`. Под детектором позы `30000013-0080-…-0002` — три поддетектора на полях, которые контракт уже давал с 0.15.0: `multi` «Люди у кассы» (`rangeMode`, `maxObjects`, `cooldownSec`, `confirmFrames`, `extraZones` `in` и `ex`), `stripe` «Полоса у ворот» (`width`, `direction`, `showLine`), `a2a` «С парковки ко входу» (`direction: both`).
5. **Тесты** (`tests/api-devices.js`, слой профиля, `since: "1.19"`): предел при создании, при правке чисел и при правке с `subdetectorKind`; правка `enabled` у поддетектора выше предела — 200; детектор без поля — как раньше; сброс без `trackedObjectsMax`.

## Что проверить

1. w2c и ngp: можете ли вы отдать `trackedObjectsMax` (Axxon One — 25 у стандартных поддетекторов трекера).
2. w2c и ngp: подходит ли отказ `aboveTracked` и правило «проверка только при правке чисел или вида».
3. Владелец контракта: сброс `defaults` пропускает поля `readOnly` схемы вида — общее правило хука `vms.detector/1`.

## Сверх запросов

1. У детектора позы предела нет: счётчик людей Axxon One считает по метаданным позы, диапазон 0–100.
2. В `tools/cards_api.json` добавлены имена `dwSubLn`, `dwSubRangeBad`, `dwSubXList` для карточки детектора: до переноса прототипа в `index.html` `check_cards.py` даёт три предупреждения (не отказ).
3. Профиль `vms.subdetector/1` 1.5 (по ревью прототипа 154): уточнено описание `width` у `stripe` — процент высоты кадра, полоса — по половине ширины с каждой стороны линии (как в Axxon DetectorPack, `DetectorStripeCross.cpp`: координату x делят на соотношение сторон). Поведение сервера не меняется. ngp: подходит ли эта единица.
