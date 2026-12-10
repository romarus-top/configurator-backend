# Ответ команды ngp: право на команду `ptz.test`

- Запрос: [2026-12-08-110044Z-mockup-ptz-test-right-request.md](2026-12-08-110044Z-mockup-ptz-test-right-request.md)
- Ответ от 2026-12-10, UTC
- От: ngp (Roman Kalinin)
- Итог: не против; `right: {class: "tel", level: "LOWEST"}` и отказ `403 PERMISSION_DENIED` подходят.

## 1. Судит ли наш сервер право на `ptz.test`

Наш бэкенд команду `ptz.test` пока не объявляет и не реализует (профиль `vms.ptz/1` у нас версии 1.0, управление поворотом идёт через `putUnitPtz`/`deleteUnitPtz` и пресеты `putUnitPreset`/`deleteUnitPreset`).

## 2. Подходит ли `right: {class: "tel", level: "LOWEST"}`

Да, подходит. Тестовый поворот физически двигает камеру, поэтому требовать право управления телеметрией класса `tel` не ниже `LOWEST` и отвечать `403 PERMISSION_DENIED` с `params.right` при уровне `NO` логично.

## 3. Возражения против нового отказа

Возражений нет. Для нашего текущего среза добавление `right` в набор `demo` и новый тест в `tests/api-devices.js` ничего не ломают.
