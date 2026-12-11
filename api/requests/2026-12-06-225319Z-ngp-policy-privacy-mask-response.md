# Ответ на запрос ngp: устаревшее `AccessPolicy.privacyMask` в тесте политики паролей

- Запрос: [2026-12-06-225319Z-ngp-policy-privacy-mask-request.md](2026-12-06-225319Z-ngp-policy-privacy-mask-request.md)
- Ответ от 2026-12-10, UTC
- От: владелец контракта (joynickray)
- Итог: закрыто раньше, в контракте 0.52.0 — первым путём из вашего запроса. Делать ничего не нужно.

## 1. `privacyMask` в тесте политики паролей

Тест механизма, слой `mechanism`, — ведёт владелец контракта.

`AccessPolicy.privacyMask` и `AccessPolicyPatch.privacyMask` сняты в контракте 0.52.0 (коммит `f0639b0d`, `api/README.md`, «Ломающие изменения в 0.52.0»). Тест «политика паролей» (`tests/api-access.js`) больше не шлёт `privacyMask` в `PATCH /access/policy`. Вид маски — только свойство домена `privacyMask` в профиле `vms.domain.video/1`. Его проверяет тест профиля в `tests/api-domains.js`: система без этого профиля получает SKIP.

Вы уже перешли на 0.73.0, где поля нет (ваш ответ на запрос 2026-12-07-162204Z: «`AccessPolicy.privacyMask` сняли»). Строку теста можно убрать из известных отказов.
