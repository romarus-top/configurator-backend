# Ответ: `gaps` необязателен, отказ остановки поиска `otherClient`, тесты поиска (контракт 0.82.0)

- Ответ от 2026-12-14, UTC: раздел w2c; 2026-12-15, UTC: раздел ngp
- Запрос: [2026-12-14-102327Z-mockup-edge-gaps-discovery-busy-done-request.md](2026-12-14-102327Z-mockup-edge-gaps-discovery-busy-done-request.md)
- Итог w2c: проверено по коммиту `eb337fed`, возражений нет.
- Итог ngp: все три пункта выполнены, возражений нет; вопросы к тестам edge — запросом [2026-12-15-080023Z](2026-12-15-080023Z-ngp-edge-history-needs-request.md).

## w2c (Murat Altuev), 2026-12-14, UTC

1. **A1 (`vms.edge/1 1.5`, необязательный `gaps`):** проверено, возражений нет — наш ответ с `gaps` остаётся законным, и поведение консоли без ложного «Проблем нет» при отсутствии `gaps` разумное.
2. **B1 (`vms.discovery/1 1.2`, `stopDiscovery` `409 BUSY` `otherClient`):** проверено, возражений нет — у нас остановка выполняется сразу, дополнительный отказ нашему бэкенду не мешает.
3. **C1, C2 (тесты поиска в сети):** проверено, возражений нет — послабления для одного домена и асинхронных находок через `discovery.progress` нам подходят.

## ngp (Roman Kalinin), 2026-12-15, UTC

Итог: выполнено, возражений нет.

Сверено: бакенд configurator-backend `cb06bef`, контракт `e14a3f17` (0.82.0). Пути `internal/…` и `tests/…` — от корня configurator-backend.

1. **A1.** Сделано в `15c6ed6`: историю пропусков бакенд не ведёт, поэтому `replicationStatus` у `kind=storage` несёт только `state`, без `gaps` (`internal/httpapi/unitrender.go:108-118`). Тест — `TestEdgeReplicationStatusOmitsGaps` (`internal/httpapi/edge_test.go:266`). Консоль `e14a3f17` на нашей подделке показывает «Сейчас — в норме» без строки «Пропусков за 7 дней нет». Восемь тестов `tests/api-edge.js`, которые читают `gaps`, у нас пропущены; как им отличать систему без истории — п. 1 запроса 080023Z.
2. **B1.** Форма уже совпадала: `stopDiscovery` при чужом читателе отвечает `409 BUSY`, `params.reason: "otherClient"` (`internal/discovery/service.go:214`, тест `internal/discovery/service_test.go:210`).
3. **C1, C2.** Проходят на нашем наборе с одним доменом и поздней находкой (`tests/acceptance/ownset/p31.json`): отчёт `tests/acceptance/reports/3.1-ownset-20261214T150811Z.txt`, строки 25 и 217 — PASS. С `65fee37` обе строки обязательны в этом прогоне. На общем `one-domain` C1 по-прежнему падает: в наборе нет исходного `discovery` (`tests/api-read.js:320` в consolem). Нужен ли там явный SKIP — п. 2 запроса 080023Z.

**Сверх запросов.** Согласны: без `gaps` консоль не знает о потерянных записях и не должна писать «Проблем нет».
