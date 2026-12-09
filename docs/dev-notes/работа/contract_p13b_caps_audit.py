#!/usr/bin/env python3
"""Проверка опор, ссылок и обязательных элементов заметки контракта 1.3б."""
import json
import re
from collections import Counter
from pathlib import Path

ROOT = Path.cwd()
C = ROOT / "../consolem"
W = ROOT / "docs/dev-notes/работа"
NOTE = ROOT / "docs/dev-notes/контракт-1.3б-возможности.md"
BRIEF = Path("/home/roman/Work/configurator-backend/.agent-runs/briefs/ngp-p13b-caps.md")

ANCHORS = [
    (C / "tests/api-domains.js", 348, 'test("Папка: перенести с подпапками'),
    (C / "tests/api-domains.js", 352, '428, "PRECONDITION_REQUIRED"'),
    (C / "tests/api-domains.js", 364, '422, "PARENT_MISMATCH"'),
    (C / "tests/api-domains.js", 365, 'cyc.body.field, "/parentId"'),
    (C / "tests/api-domains.js", 368, '422, "VALIDATION_FAILED"'),
    (C / "tests/api-access.js", 329, '403, "PERMISSION_DENIED"'),
    (C / "tests/api-access.js", 332, '[["fail", "PERMISSION_DENIED"]]'),
    (C / "tests/api-cluster.js", 191, '409, "SERVER_OFFLINE"'),
    (C / "tests/api-cluster.js", 193, '[["fail", "SERVER_OFFLINE"]]'),
    (C / "tests/api-domains.js", 167, 'test("Серверы: ownConfig'),
    (C / "tests/api-domains.js", 172, '["groups", "layouts", "macros", "maps", "roles", "users"]'),
    (C / "tests/api-domains.js", 175, 'после исключения все числа 0'),
    (C / "tests/api-domains.js", 179, 'откат: снова в домене, настройки не вернулись'),
    (C / "tests/api-domains.js", 181, 'me.serverId, FX.me.serverId'),
    (C / "tests/api-storage.js", 349, 'test("Диски сервера: freeBytes'),
    (C / "tests/api-storage.js", 354, 'Number.isInteger(d.freeBytes)'),
    (C / "tests/api-storage.js", 358, 'freeBytes, was - size'),
    (C / "tests/api-archive.js", 179, 'test("Том: с записями (профиль 1.3)'),
    (C / "tests/api-archive.js", 192, '"notFound"'),
    (C / "tests/api-archive.js", 194, '"storageMismatch"'),
    (C / "tests/api-archive.js", 200, '["ready", part.sizeBytes, part.recordsFrom, part.recordsTo, false]'),
    (C / "tests/api-archive.js", 211, 'после форматирования периода нет'),
    (C / "tests/api-archive.js", 220, 'test("Том: findVolumes с папкой'),
    (C / "tests/api-archive.js", 230, 'регистр и косая черта в конце не важны'),
    (C / "tests/api-archive.js", 233, 'пустая папка — пустой список'),
    (C / "tests/api-archive.js", 234, 'пустой path — все тома'),
    (C / "tests/api-archive.js", 238, 'test("Том: listFolders'),
    (C / "tests/api-archive.js", 260, '["/params/disk", "format"]'),
    (C / "tests/api-archive.js", 265, 'поле login'),
    (C / "tests/api-archive.js", 267, '404, "NOT_FOUND"'),
    (C / "tests/api-archive.js", 270, 'test("Том: «только чтение»'),
    (C / "tests/api-archive.js", 274, '[true, "ready", true]'),
    (C / "tests/api-archive.js", 278, 'запись снова идёт'),
    (C / "tests/api-storage.js", 371, 'test("Том: удалить с keepFiles'),
    (C / "tests/api-storage.js", 379, 'keepFiles=yes'),
    (C / "tests/api-storage.js", 386, '422, "LAST_VOLUME"'),
    (C / "tests/api-storage.js", 387, 'last.body.field, "/uid"'),
    (C / "tests/api-storage.js", 400, 'test("Хранилище: удалить с keepFiles'),
    (C / "tests/api-storage.js", 410, 'options: { keepFiles: false }'),
    (C / "tests/api-storage.js", 415, 'code: "LAST_VOLUME"'),
    (C / "tests/api-storage.js", 425, 'params: { keepFiles: true }'),
    (C / "tests/api-storage.js", 430, 'test("Хранилище: последний том'),
    (C / "tests/api-storage.js", 445, '[0, "fail", "LAST_VOLUME"]'),
    (C / "tests/api-storage.js", 450, 'все шаги выполнены'),
    (C / "tests/api-storage.js", 454, 'test("Том: шифрование'),
    (C / "tests/api-storage.js", 458, '^[0-9a-f]{64}$'),
    (C / "tests/api-storage.js", 459, 'каждый раз новый ключ'),
    (C / "tests/api-storage.js", 462, 'блочный том не шифруется'),
    (C / "tests/api-storage.js", 469, '"/properties/encryptionKey", "keyRequired"'),
    (C / "tests/api-storage.js", 473, 'f.encrypted, true'),
    (C / "tests/api-storage.js", 478, 'подключён без ключа: записи не читаются'),
    (C / "tests/api-storage.js", 481, '"keyMismatch"'),
    (C / "tests/api-storage.js", 483, 'ключ введён — том читается'),
    (C / "tests/api-storage.js", 486, 'test("Том: шифрование'),
    (C / "tests/api-storage.js", 499, 'новый том меняет свой ключ'),
    (C / "tests/api-units.js", 1236, 'test("Параметры удаления (0.44.0)'),
    (C / "tests/api-units.js", 1242, 'field — имя параметра'),
    (C / "tests/api-units.js", 1245, 'VALIDATION_FAILED'),
    (C / "tests/api-pages.js", 403, 'откат папок — fail NOT_SUPPORTED'),
    (C / "tests/api-pages.js", 420, 'params && x.params.reason'),
    (C / "tests/harness.js", 233, 'const cond = since'),
    (C / "tests/harness.js", 289, 'ConsolemTestLayers.profileLack'),
    (C / "tests/harness.js", 405, 'for (const t of selected)'),
    (C / "tests/harness.js", 413, 'SKIP'),
    (C / "tests/layers.js", 40, 'kindsBody.profiles'),
    (C / "tests/layers.js", 42, 'item.implements'),
    (C / "tests/layers.js", 64, 'тесту нужна'),
    (C / "api/BACKEND.md", 141, 'все шесть чисел или не отдавайте поле'),
    (C / "api/BACKEND.md", 142, 'Отказа сервера на слишком большой том'),
    (C / "api/BACKEND.md", 163, 'Регистр, косая черта в конце'),
    (C / "api/BACKEND.md", 164, 'field: /params/login'),
    (C / "api/BACKEND.md", 165, '422 LAST_VOLUME'),
    (C / "api/BACKEND.md", 166, 'AES-256-GCM'),
    (C / "api/BACKEND.md", 286, 'Папку с подпапками переносят'),
    (C / "api/profiles/README.md", 36, 'Младшую версию сервер отдаёт в `GET /kinds`'),
    (C / "api/profiles/vms.server.md", 49, 'После исключения все числа 0'),
    (C / "api/profiles/vms.server.md", 58, '`NO_SPACE`'),
    (C / "api/profiles/vms.volume.md", 15, 'storageMismatch'),
    (C / "api/profiles/vms.volume.md", 21, 'AES-256-GCM'),
    (C / "api/profiles/vms.volume.md", 22, 'keyMismatch'),
    (C / "api/profiles/vms.volume.md", 40, 'writeStopped'),
    (C / "api/profiles/vms.volume.md", 56, 'LAST_VOLUME'),
    (C / "api/profiles/vms.volume.md", 59, 'findVolumes'),
    (C / "api/profiles/vms.archive.md", 29, '`deleteOptions`'),
    (C / "api/openapi.json", 8599, '"serverId"'),
    (C / "api/openapi.json", 8607, '"required"'),
    (C / "api/openapi.json", 19045, '"deleteOptions"'),
    (C / "api/fixtures/one-domain.json", 2266, '"move"'),
    (C / "api/fixtures/one-domain.json", 4035, '"createParents": []'),
    (C / "api/fixtures/one-domain.json", 14401, '"version": "1.2"'),
    (C / "api/fixtures/one-domain.json", 14873, '"version": "1.5"'),
    (C / "api/fixtures/one-domain.json", 15007, '"version": "1.6"'),
    (C / "api/fixtures/one-domain.json", 15430, '"ownConfig"'),
    (C / "api/fixtures/one-domain.json", 34275, '"serverId"'),
    (C / "api/requests/2026-11-25-162356Z-mockup-volume-no-space-request.md", 7, 'Статус: новый'),
    (C / "api/requests/2026-11-25-162356Z-mockup-volume-no-space-request.md", 17, '422 NO_SPACE'),
    (W / "simulate_caps.p13b-caps.599fce7.out.txt", 2, 'PASS 181, FAIL 3, SKIP 408'),
    (W / "simulate_caps.p13-s2.599fce7.out.txt", 2, 'PASS 181, FAIL 4, SKIP 407'),
    (W / "simulate_caps.p13b-caps.599fce7.out.txt", 136, 'NOT_SUPPORTED'),
    (W / "simulate_caps.p13b-caps.599fce7.out.txt", 137, 'cap:volume:delete'),
    (W / "simulate_caps.p13b-caps.599fce7.out.txt", 621, '9, не прошли 0, пропущено 6'),
    (W / "contract_p13b_caps_inventory.out.txt", 1, 'marker_candidates=20'),
    (W / "contract_p13b_caps_inventory.out.txt", 82, '"FAIL": 1, "PASS": 8, "SKIP": 5'),
    (W / "contract_p13b_caps_inventory.out.txt", 83, 'differences=0'),
    (ROOT / "internal/kinds/data/kinds.json", 4276, '"version": "1.0"'),
    (ROOT / "internal/kinds/data/kinds.json", 4610, '"version": "1.0"'),
    (ROOT / "internal/kinds/data/kinds.json", 4708, '"version": "1.0"'),
    (BRIEF, 7, 'Н-102'),
    (BRIEF, 21, 'Н-110'),
]

REF_RE = re.compile(r'(?P<path>(?:C|W)/[^`\s]+?|docs/[^`\s]+?|internal/[^`\s]+?|tests/acceptance/[^`\s]+?|/home/roman/Work/configurator-backend/\.agent-runs/briefs/[^`\s]+?):(?P<a>\d+)(?:-(?P<b>\d+))?')


def resolve(path):
    if path.startswith("C/"):
        return C / path[2:]
    if path.startswith("W/"):
        return W / path[2:]
    return ROOT / path


def main():
    note = NOTE.read_text(encoding="utf-8")
    mismatches = []
    for path, line, expected in ANCHORS:
        try:
            actual = path.read_text(encoding="utf-8").splitlines()[line - 1]
        except Exception as exc:
            mismatches.append(f"ANCHOR {path}:{line}: {exc}")
            continue
        if expected not in actual:
            mismatches.append(f"ANCHOR {path}:{line}: нет {expected!r} в {actual!r}")
    print(f"ANCHORS {len(ANCHORS)}")

    refs = []
    for match in REF_RE.finditer(note):
        raw, a, b = match.group("path"), int(match.group("a")), int(match.group("b") or match.group("a"))
        path = resolve(raw)
        refs.append((raw, a, b))
        try:
            lines = path.read_text(encoding="utf-8").splitlines()
        except Exception as exc:
            mismatches.append(f"REF {raw}:{a}-{b}: {exc}")
            continue
        if a < 1 or b < a or b > len(lines):
            mismatches.append(f"REF {raw}:{a}-{b}: вне 1..{len(lines)}")
            continue
        print(f"REF {raw}:{a}" + (f"-{b}" if b != a else "") + f" :: {lines[a-1][:180]}")
    print(f"REFS {len(refs)} unique={len(set(refs))}")

    required = [
        "## 0. Краткий вывод", "## 1. Тесты этапа", "## 2. Версии профилей и пропуски",
        "## 3. Прогон с возможностями 1.3", "## 4. Требования поведения",
        "## 5. Данные без подтверждённого источника в NGP", "## 7. Открытые вопросы",
        "Н-111", "Н-112", "cap:volume:delete", "profile:vms.archive/1@1.2",
        "8 PASS, 1 FAIL, 5 SKIP", "under:volume", "NO_SPACE",
    ]
    inventory = (W / "contract_p13b_caps_inventory.out.txt").read_text(encoding="utf-8")
    for line in inventory.splitlines():
        if line.startswith('{"group":'):
            row = json.loads(line)
            required.extend([row["title"], row["at"]])
    for token in required:
        if token not in note:
            mismatches.append(f"REQUIRED нет {token!r}")
    print(f"REQUIRED {len(required)}")

    forbidden = re.findall(r'(?i)\b(?:осуществляется|данный|настоящий|функционал|оптимизация)\b|в целях|в рамках', note)
    if forbidden:
        mismatches.append(f"FORBIDDEN {forbidden}")
    print(f"FORBIDDEN {len(forbidden)}")
    print(f"MISMATCH {len(mismatches)}")
    for item in mismatches:
        print("  " + item)
    raise SystemExit(bool(mismatches))


if __name__ == "__main__":
    main()
