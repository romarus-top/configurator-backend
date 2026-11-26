# Ответы исследователя NGP: отказы записей на стенде (Н-В1, Н-В2)

**Вопросы:**
- **Н-В1** (Р1-1): что кладёт NGP в `not_found_objects` для точки доступа хранилища `hosts/<узел>/MultimediaStorage.<color>/MultimediaStorage`, если хранилища нет, — через `ListUnitsByAccessPoints` и через `ListUnits` с точкой доступа? По какому правилу адаптер может сопоставить uid из `not_found` с точкой запроса для видеоканала и хранилища?
- **Н-В2** (Л-2): что значат `OPENING`, `UNMOUNTED`, `ERROR_STATE`, `FILE_ERROR_STATE`, `IN_MAINTENANCE` для block- и object-тома? Бывает ли том в `UNMOUNTED` долго, а не только ≤1,2 с после создания и форматирования (выключенное хранилище, отключённый диск)? Какое состояние у тома, которому нужно форматирование?

**Для кого:** волна В3 плана кластера В (план ещё не в git). Н-В1 — правило, по которому адаптер `internal/ngp/units.go:60-150` сопоставит uid из `not_found_objects` с точкой доступа запроса. Н-В2 — отображение состояний тома NGP в перечень контракта `ready, format, open, off, maint, broken, unfmt, error` (`../consolem/api/profiles/vms.volume.md:33`); сейчас бакенд отдаёт состояние строчными буквами (`internal/httpapi/units.go:184-191`).

**Заметка:** `docs/dev-notes/ngp-ответы-стенд-отказы.md`; скрипт — `docs/dev-notes/работа/ngp_answers_c_v_audit.py`

**Отправные точки:**
- Р1-1 — `docs/dev-notes/стенд-проверки-находки.md:126`: для точки видеоканала несуществующего устройства NGP кладёт в `not_found` uid видеоканала (`../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1916-1933`, `../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:271`, `:538`); ветка «нет конфигуратора» возвращает саму точку (`ConfigurationService.cpp:1943-1945`). Для хранилища — `../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:837-865`.
- Л-2 — `docs/dev-notes/стенд-проверки-находки.md:193`; вывод стенда `docs/dev-notes/работа/stand_lic_volumes.out.txt:32-37`, `:102-108`; перечень — `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/archive/ArchiveSupport.proto:343-372`; ответ RPC — `../ngp.axxon/BL/NativeBL/ArchiveSupport.cpp:1017-1100`.

**Ограничения:** не разбирать форматирование и восстановление томов глубже, чем нужно для смысла состояний; облачные провайдеры object-тома — только если состояние там иное.

**Приёмка:**
- на каждый вопрос — ответ «да / нет / частично / не найдено» со ссылками `путь:строка`;
- самопроверка скриптом: расхождений 0;
- Н-В1 — таблица: RPC (`ListUnits`, `ListUnitsStream`, `ListUnitsByAccessPoints`, `ListUnitsByAccessPointsStream`) × запрошенная точка (видеоканал, хранилище) × причина (нет объекта, нет права, нет конфигуратора) → что лежит в `not_found_objects`;
- Н-В2 — таблица: состояние NGP → когда бывает (кто ставит, `путь:строка`) → переходное или долгое; что не выводится из кода — «проверить на стенде».
