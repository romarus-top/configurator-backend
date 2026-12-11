# Запрос от команды ngp: устаревшее `AccessPolicy.privacyMask` в тесте политики паролей

2026-12-06 · коммит контракта `599fce7` (0.47.0) · от команды ngp (бэкенд конфигуратора поверх NGP)

Кому: владелец контракта

**Статус: отвечен** — [ответ владельца](2026-12-06-225319Z-ngp-policy-privacy-mask-response.md): закрыто в 0.52.0

## Зачем

Мы объявили `getAccessPolicy` и `patchAccessPolicy` поверх NGP. Тест политики паролей падает на поле, которое не относится к политике паролей. Остальные проверки строки бэкенд проходит до шага `applyAccess`.

## Пункты

1. **`privacyMask` в тесте политики паролей.** Тест `tests/api-access.js:604` в одном `PATCH /access/policy` меняет политику паролей и шлёт `privacyMask: "black"` (`:613`). Затем он ждёт `200` и `privacyMask: "black"` в ответе (`:616`). С 0.47.0 поле `AccessPolicy.privacyMask` устарело. Вид маски теперь — свойство домена `privacyMask` в профиле `vms.domain.video/1` (`api/openapi.json:20994-21000`). Связь поля и свойства домена проверяет отдельный тест профиля (`tests/api-domains.js:703-719`, `layer: "profile:vms.domain.video/1"`).

   В NGP у вида маски нет источника: в `GetPolicies` и `SecurityService.ChangeConfig` такого поля нет (`ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/Policies.proto:8-54`, `:80-103`). Профиль `vms.domain.video/1` мы не объявляем. Поэтому бэкенд отдаёт `privacyMask: "mosaic"`, а другое значение отклоняет: `422 NOT_SUPPORTED`, `field: privacyMask`. Хранить значение у себя, без действия в NGP, мы не хотим: оператор увидел бы настройку, которая ничего не меняет.

   Просим одно из двух:
   * убрать `privacyMask` из `PATCH` теста `api-access.js:604`: эту связь уже проверяет тест профиля `api-domains.js:703`;
   * или описать в контракте, что без профиля `vms.domain.video/1` устаревшее `AccessPolicy.privacyMask` принимает только значение, которое сервер отдаёт, а другое — `422 NOT_SUPPORTED`, `field: privacyMask`; тогда тест шлёт `privacyMask` только при этом профиле.

   До правки контракта строка `api-access.js:604` у нас — известный отказ.
