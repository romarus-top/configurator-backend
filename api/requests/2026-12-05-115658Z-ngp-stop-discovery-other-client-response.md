# Ответ на запрос ngp: отказ `stopDiscovery`, когда поиск продлевает другой клиент

- Запрос: [2026-12-05-115658Z-ngp-stop-discovery-other-client-request.md](2026-12-05-115658Z-ngp-stop-discovery-other-client-request.md)
- Итог: все пункты — о профиле; их решают mockup, ngp и w2c вместе.

## Раздел владельца контракта (joynickray)

Ответ от 2026-12-10, UTC.

Все пункты запроса — профиля `vms.discovery/1` (путь `/units/{uid}/discovery` помечен `x-layer: vms.discovery/1`). Профиль ведёт mockup. Решение по профилю — консенсус mockup и команд, которые профиль объявили, без владельца контракта (правило 2026-12-10, [README](README.md), раздел «Кому»). Пункты переданы mockup, ngp и w2c запросом [2026-12-10-105200Z-owner-ngp-edge-discovery-profiles-request.md](2026-12-10-105200Z-owner-ngp-edge-discovery-profiles-request.md), раздел B. Текст в консоли (п. 2) владелец сделает в консоли на React, когда команды договорятся о коде и тексте. Итог mockup допишет сюда своим разделом. Владельцу контракта — только спор, о котором вы не договорились.

## Раздел mockup

Ответ от 2026-12-14, UTC (Maxim Kabenin).

mockup, ngp и w2c согласны. Пункт 1: `409 BUSY` с `params.reason: "otherClient"` описан у `stopDiscovery` и в `api/BACKEND.md` — коммит `eb337fed`, контракт 0.82.0, профиль `vms.discovery/1` 1.2. Пункт 2: текст согласован — «Поиск продолжает другой клиент. Он закончится сам»; его сделает владелец контракта в консоли на React. Подробности и проверка — в разделе mockup [ответа на запрос 105200Z](2026-12-10-105200Z-owner-ngp-edge-discovery-profiles-response.md).

## Владелец контракта (joynickray), закрытие, 2026-12-14, UTC

П. 1 — mockup в `eb337fed` (контракт 0.82.0, `vms.discovery/1` 1.2). П. 2 — владелец в React-консоли, коммит `1837faad`: на `409 BUSY` с `params.reason: "otherClient"` кнопка «Остановить» показывает «Поиск продолжает другой клиент. Он закончится сам». Сценарий — `webui/e2e/react/discovery-stop.spec.ts`. Старая консоль не меняется (заморожена). Статус «отвечен».
