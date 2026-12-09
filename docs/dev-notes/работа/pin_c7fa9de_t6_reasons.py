#!/usr/bin/env python3
"""Т6 доводки 0.11.1: причины 14 строк known_fail с бывшей ссылкой на 204822Z (fixture-version).

Заменяет reason у строк manifest.yaml, где причина называет 204822Z или fixture-version, на причину
из заметки docs/dev-notes/контракт-пин-c7fa9de-fail.md (раздел 5.2). Правит текст файла построчно,
не перестраивая YAML. Причины С4 и С7 поправлены после ревью note-reviewer (2026-12-09); повторный запуск ничего не меняет: 204822Z в манифесте нет.
Запуск из корня: python3 docs/dev-notes/работа/pin_c7fa9de_t6_reasons.py
"""
import re
import sys
from pathlib import Path

N = "заметка контракт-пин-c7fa9de-fail.md"
REASONS = {
    "Групповое удаление: устройства, папка, том": f"тест удаляет FX.volumes[0] — единственный том хранилища набора one-domain: LAST_VOLUME по контракту (openapi.json:12290, internal/opstep/deletion.go:411); вопрос Р-5 — {N}, С1",
    "Групповое удаление: хранилище": f"камера без хранилища не несёт archiveId, тест ждёт null (api-bulk.js:41); исправление — кластер К4 — {N}, С2",
    "Операция: «Отменить» после чужой правки того же поля": f"чужая правка — через testActAs (api-hardware.js:488), его нет; исправление — Т13 — {N}, С3",
    "Операция: папку, в которую ещё не выполненный шаг": f"операция захватывает только цели шагов, папку назначения шага folders — нет (internal/httpapi/operations.go:206-210): DELETE папки — 204; исправление — кластер К5 — {N}, С4",
    "Операция: план карточки сервера и домена": f"правка сервера шагами операции вне среза 3.1: у сервера writable пуст (internal/kinds/kinds.go:31-39) — {N}, С5",
    "Операция: план карточки — шаги по одному": f"recordMode: motion не объявлен (К-43, internal/unitpatch/record.go:112-123) — {N}, С6",
    "Операция: пока идёт, её объекты не меняются": f"PATCH ждёт чужой захват до BusyWait 3 с (internal/unitver/store.go:58, internal/httpapi/patch.go:288), операция за это время кончается — 412 VERSION_MISMATCH вместо 409 BUSY; вопрос Р-5 — {N}, С7",
    "Операция: правка другого поля откату не мешает": f"POST /test/events device.lost стенд не умеет (internal/httpapi/testsupport.go:130); исправление — кластер К2 — {N}, С8",
    "Откат: удаление хранилища": f"тест форматирует object-том: NGP его не форматирует (internal/httpapi/units_write.go:1233) — {N}, С9",
    "Повтор: чужая правка поля": f"POST /test/events device.lost стенд не умеет (internal/httpapi/testsupport.go:130); исправление — кластер К2 — {N}, С10",
    "Серверы: принять в домен и исключить": f"fingerprint в NGP нет (В-61, Н-73), 409 FINGERPRINT_MISMATCH бакенд не отдаёт — {N}, С11",
    "Том: удалить — 204": f"тест удаляет FX.volumes[0] — единственный том хранилища: LAST_VOLUME по контракту (openapi.json:12290); вопрос Р-5 — {N}, С12",
    "Устройство: null убирает поле": f"identifier — ListCameras.display_id, null его не убирает (Б1-2, docs/dev-notes/компромиссы.md:356) — {N}, С13",
    "Хранилище: удалить — тома удалены": f"тест ставит строке extraArchives recordMode: motion — 422 NOT_SUPPORTED (К-43, internal/unitpatch/record.go:121) — {N}, С14",
}
path = Path("tests/acceptance/manifest.yaml")
lines = path.read_text(encoding="utf-8").splitlines(keepends=True)
changed, used = 0, set()
for i, line in enumerate(lines):
    if "204822Z" not in line and "fixture-version" not in line:
        continue
    for prefix, reason in REASONS.items():
        if f'test: "{prefix}' in line:
            new = re.sub(r'reason: "(?:[^"\\]|\\.)*"', 'reason: "' + reason.replace("\\", "\\\\") + '"', line, count=1)
            if new == line:
                sys.exit(f"строка {i + 1}: reason не найден")
            lines[i] = new
            changed += 1
            used.add(prefix)
            break
    else:
        sys.exit(f"строка {i + 1}: 204822Z у теста вне списка")
path.write_text("".join(lines), encoding="utf-8")
print(f"заменено причин: {changed}; тестов: {len(used)} из {len(REASONS)}")
left = sum("204822Z" in l or "fixture-version" in l for l in lines)
print(f"строк с 204822Z или fixture-version осталось: {left}")
