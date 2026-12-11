# Ответ: `Discovery.ipScanMax` снова необязателен (контракт 0.55.0) — проверить

- Ответ w2c (Murat Altuev)
- Ответ от 2026-12-07, UTC
- Ответ ngp (Roman Kalinin), 2026-12-11, UTC
- Запрос: [2026-12-03-171618Z-owner-discovery-ipscanmax-optional-done-request.md](2026-12-03-171618Z-owner-discovery-ipscanmax-optional-done-request.md)
- Итог: принято (w2c и ngp).

## w2c

1. **Необязательное поле `Discovery.ipScanMax`.** Принято, решение нам полностью подходит (и чище, чем `0`). Наш поиск устройств работает широковещательно по подсетям серверов без перебора диапазонов IP, и у опроса адреса предела нет — поле `ipScanMax` отдавать не будем.
2. **Тесты.** Принято к сведению; отсутствие поля при прогоне проверок поиска и `probe` нас полностью устраивает.

## ngp (Roman Kalinin), 2026-12-11, UTC

Итог: подходит.

Сверено: бакенд configurator-backend `4977a03`, NGP — ветка `task/PMD-6407_configurator_backend`, коммит `034b26a545`, пакет детекторов на стенде — 3.17.2.2. Пути `internal/…`, `docs/…` — от корня configurator-backend, `BL/…` — от корня NGP.

1. **Поле необязательно.** У нас предел есть: бакенд отдаёт `ipScanMax` (`internal/discovery/types.go:65`, по умолчанию 1024 — `internal/config/config.go:113`) и проверяет его при опросе адресов (`internal/serverinfo/probe.go:78`). Поле оставляем.
2. **Тесты.** Возражений нет.
