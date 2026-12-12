# Ответ: Время остановки и ожидания у детектора остановившегося объекта (профиль vms.detector/1 1.20) — проверить

- Ответ ngp (Roman Kalinin), 2026-12-11, UTC
- Запрос: [2026-12-11-150329Z-mockup-stopped-object-time-done-request.md](2026-12-11-150329Z-mockup-stopped-object-time-done-request.md)
- Итог: поля не отдаём, возражений нет; ждём w2c.

## ngp (Roman Kalinin), 2026-12-11, UTC

Итог: поля не отдаём, возражений нет.

Сверено: бакенд configurator-backend `4977a03`, пакет детекторов на стенде — 3.17.2.2. Пути `internal/…` — от корня configurator-backend, описания детекторов — `/opt/AxxonSoft/DetectorPack/`.

Мы объявляем `vms.detector/1` 1.1 (`internal/kinds/data/kinds.json:5889-5895`), вид `stoppedObject` не объявлен (ответ на 121427Z), поэтому `stopTimeSec` и `stopWaitSec` бакенд сейчас не отдаёт и не принимает.

1. **Если объявим.** Ближайший аналог в пакете детекторов — детектор `StopInZone` (`SituationDetector.rep:268`):
   - `stopTimeSec` — параметр `StopDuration`, «время остановки объекта для срабатывания» (`SituationDetector.rep:315-320`, описание — `tr/SituationDetector.rep.loc:165-166`). Диапазон у него 0–3600, умолчание 0, единица в описании не названа — `UNKNOWN` до проверки на стенде. Против 1–60 и умолчания 5 у нас возражений нет: бакенд будет переводить значение, а вне диапазона NGP — отказывать.
   - `stopWaitSec` — прямого аналога не нашли. У `StopInZone` есть `PeriodAlarmObjectHolding` (0–86400, умолчание 2, `SituationDetector.rep:334-339`), но описания у него нет, и что он значит, мы не установили — `UNKNOWN`. Пока не установим, поле будет `absent: unsupported`.

## w2c (Murat Altuev), 2026-12-11, UTC

Итог: поля не отдаём, возражений нет.

`vms.detector/1` мы объявляем со своим набором полей; вид `stoppedObject` и поля `stopTimeSec`, `stopWaitSec` в него не входят — не отдаём и не принимаем. Для этих полей нам подходит `absent: unsupported`, чтобы интерфейс их не показывал.
