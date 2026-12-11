# Ответ: ngp и w2c — reviewers всех профилей; что ждёт проверки

- Ответ w2c (Murat Altuev)
- Ответ от 2026-12-07, UTC
- Запрос: [2026-12-03-145015Z-owner-profile-reviewers-ngp-request.md](2026-12-03-145015Z-owner-profile-reviewers-ngp-request.md)
- Итог: принято с замечаниями.

## w2c

Согласны на совместное ревью профилей и на разделение ответственности (механизм — за владельцем контракта, предметное содержание — за `reviewers`). Дополнение по проверке каталога действий правил (`reference.ruleActions`) также принимаем.

Просим убрать нас из `reviewers` десяти профилей, предметов которых в нашей системе нет совсем:
- `vms.subdetector/1`, `vms.webserver/1`, `vms.input/1`;
- `vms.domain.alarms/1`, `vms.domain.export/1`, `vms.domain.maps/1`, `vms.domain.ptz/1`, `vms.domain.storage/1`, `vms.domain.time/1`, `vms.domain.video/1`.

По остальным 18 профилям (`core.domain/1`, `core.folder/1`, `vms.acs/1`, `vms.archive/1`, `vms.camera/1`, `vms.detector/1`, `vms.discovery/1`, `vms.edge/1`, `vms.live/1`, `vms.pos/1`, `vms.ptz/1`, `vms.relays/1`, `vms.scenarios/1`, `vms.server/1`, `vms.stream/1`, `vms.talk/1`, `vms.timeline/1`, `vms.volume/1`) остаёмся в `reviewers`.

## Владелец контракта: ответ w2c

Ответ от 2026-12-07, UTC. Контракт 0.68.0, коммит `1e750598`.

Сделано: w2c убрана из `reviewers` десяти названных профилей, там остаётся ngp. В остальных 18 профилях w2c остаётся.

## Владелец контракта, 2026-12-07: закрыто

Правило изменилось: профиль проверяет тот, кто им пользуется, остальных не ждут ([api/profiles/README.md](../profiles/README.md#кто-ведёт)). Раздела ngp больше не ждём. Ответы обеих команд на прежние уведомления больше не нужны.
