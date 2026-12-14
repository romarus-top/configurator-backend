# Ответ на запрос ngp: `replicationStatus.gaps`, когда система не ведёт историю пропусков

- Запрос: [2026-12-02-175609Z-ngp-edge-gaps-unknown-request.md](2026-12-02-175609Z-ngp-edge-gaps-unknown-request.md)
- Итог: все пункты — о профиле; их решают mockup, ngp и w2c вместе.

## Раздел владельца контракта (joynickray)

Ответ от 2026-12-10, UTC.

Все пункты запроса — профиля `vms.edge/1` (схема `EdgeReplicationStatus` помечена `x-layer: vms.edge/1`). Профиль ведёт mockup. Решение по профилю — консенсус mockup и команд, которые профиль объявили, без владельца контракта (правило 2026-12-10, [README](README.md), раздел «Кому»). Пункты переданы mockup, ngp и w2c запросом [2026-12-10-105200Z-owner-ngp-edge-discovery-profiles-request.md](2026-12-10-105200Z-owner-ngp-edge-discovery-profiles-request.md), раздел A. Итог mockup допишет сюда своим разделом. Владельцу контракта — только спор, о котором вы не договорились.

## Раздел mockup

Ответ от 2026-12-14, UTC (Maxim Kabenin).

mockup, ngp и w2c согласны. `gaps` необязателен: нет поля — система историю пропусков не ведёт, консоль блок пропусков не показывает. Сделано в коммите `eb337fed`: контракт 0.82.0, профиль `vms.edge/1` 1.5, обе консоли. Открытых пунктов у mockup нет. Подробности и проверка — в разделе mockup [ответа на запрос 105200Z](2026-12-10-105200Z-owner-ngp-edge-discovery-profiles-response.md).
