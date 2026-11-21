# Ответы исследователя NGP: источники полей камеры (Н-43)

**Вопросы:**
- **Н-43.1.** Для каждого поля `domain.Camera` (`../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto`, сообщение `Camera` и вложенные `VideoStream`, `Detector`, `Ptz`) — есть ли те же данные: (а) в `ConfigurationService.ListUnits*` (свойства и дети устройства, канала, потока, детектора), (б) в `GroupManager`, (в) в событиях NGP, (г) только в `DomainService`. Поля, которые бакенд сейчас читает, — `internal/ngp/cameras.go:109-148`.
- **Н-43.2.** Можно ли получить состав папки (какие камеры в группе) без обхода камер через `ListCameras(group_ids)`: из `GroupManager`, из `ConfigurationService` (свойство канала или связь), из событий? Если нет — это надо сказать явно со ссылками на код.
- **Н-43.3.** Можно ли получить начальную связь камеры (`Camera.is_activated`) и право текущей сессии (`camera_access`) не через `ListCameras`/`BatchGetCameras`; какой RPC даёт то же дешевле.
- **Н-43.4.** Вид детектора (`Detector.groups`, `EDetectorsGroup`): выводится ли он из типа детектора в `ListUnits` без `ListCameras` (по какому правилу, `NBL/...`).

**Для кого:** план `docs/plans/большой-домен.md` (раздел 3.4, БД-5, и новое решение: индекс строится системным аккаунтом при старте). Планировщик решит, оставлять ли `ListCameras` в загрузке снимка (`internal/index/load.go:164-175`) или заменить его чтением через ConfigurationService.

**Заметка:** `docs/dev-notes/ngp-ответы-бд-3.md`; скрипт — `docs/dev-notes/работа/ngp_answers_bd3_audit.py`

**Отправные точки:**
- что бакенд берёт из `ListCameras` и зачем: `docs/adr/005-domain-index-cache/` строки 20-65; `docs/dev-notes/ngp-ответы-0.3.md:13`, `:103`, `:124-136`; `docs/dev-notes/ngp-ответы-0.2в.md:12`; `internal/index/versions.go:15`, `internal/index/build.go:266`, `internal/index/snapshot.go:120`;
- права и видимость: `docs/dev-notes/ngp-ответы-бд-2.md` раздел 2 и 3.2 (различие ребёнка узла и прямого чтения устройства);
- C++: `../ngp.axxon/BL/NativeBL/ComponentConverter.cpp`, `NodeService.cpp:872-950`, `IpintListUnit.cpp`, `GroupManager.cpp`, `ComponentModel.h`.

**Ограничения:** запись конфигурации и события, не названные выше, не исследуй. Стенд недоступен: что не видно в коде — «проверить на стенде» с точной проверкой.

**Приёмка:**
- на каждый подвопрос — «да / нет / частично / не найдено» со ссылками `путь:строка`;
- таблица «поле `domain.Camera` → ConfigurationService / GroupManager / события / только DomainService» (по строке на поле; поля, которые бакенд не читает, отметь отдельно);
- самопроверка скриптом: расхождений 0;
- итог для планировщика: можно ли убрать `ListCameras` из загрузки снимка и что для этого нужно дочитать.

<!-- Запуск: KIMI_AGENT=researcher KIMI_EFFORT=high KIMI_TIMEOUT=1800 scripts/kimi-run.sh ngp-bd3 docs/dev-notes/работа/ngp-bd3-brief.md -->
