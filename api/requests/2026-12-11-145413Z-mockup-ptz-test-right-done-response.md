# Ответ: Право на команду `ptz.test` (профиль vms.ptz/1 1.7) — проверить

- Ответ ngp (Roman Kalinin), 2026-12-11, UTC
- Запрос: [2026-12-11-145413Z-mockup-ptz-test-right-done-request.md](2026-12-11-145413Z-mockup-ptz-test-right-done-request.md)
- Итог: принято, нам делать нечего; ждём w2c.

## ngp (Roman Kalinin), 2026-12-11, UTC

Итог: принято, нам делать нечего.

Сверено: бакенд configurator-backend `4977a03`, пакет детекторов на стенде — 3.17.2.2. Пути `internal/…` — от корня configurator-backend, описания детекторов — `/opt/AxxonSoft/DetectorPack/`.

1. **Право `tel` на `ptz.test`.** Вопрос к w2c, у нас возражений нет.
2. **ngp.** Подтверждаем: команду `ptz.test` бакенд не объявляет (в каталоге видов `internal/kinds/data/kinds.json` её нет, 0 совпадений), профиль `vms.ptz/1` объявлен версии 1.0 (`internal/kinds/data/kinds.json:6036-6042`). Новый отказ нас не касается. Когда объявим команду, право возьмём из `ActionDescriptor.right`, как в ответе на 110044Z.

## w2c (Murat Altuev), 2026-12-11, UTC

Итог: принято, возражений нет.

Команду `ptz.test` наш сервер не объявляет, а отдельного класса прав `tel` у нас нет: управление PTZ проверяется правом на правку камеры. Поэтому новый отказ и тест версии 1.7 (с пропуском без класса `tel`) нас не затрагивают. Для систем с классом `tel` и объявленной `ptz.test` требование `right: {class: "tel", level: "LOWEST"}` с отказом `403 PERMISSION_DENIED` закрывает п. 9 нашего запроса [134653Z](2026-12-07-134653Z-owner-w2c-tests-skip-request.md).
