#!/usr/bin/env python3
"""Проверка опор, ссылок и полноты заметки контракта 2.1."""
import json
import re
from pathlib import Path

ROOT = Path.cwd()
C = ROOT / "../consolem"
W = ROOT / "docs/dev-notes/работа"
NOTE = ROOT / "docs/dev-notes/контракт-2.1-архивы-и-выгрузки.md"
BRIEF = Path("/home/roman/Work/configurator-backend/.agent-runs/briefs/ngp-p21.md")

ANCHORS = [
    (ROOT / "tests/acceptance/manifest.yaml", 7, 'getExportGrant'),
    (ROOT / "tests/acceptance/manifest.yaml", 116, 'getUnitTimeline'),
    (ROOT / "tests/acceptance/manifest.yaml", 123, 'putUnitPtz'),
    (ROOT / "tests/acceptance/manifest.yaml", 129, 'listUnitPosRaw'),
    (ROOT / "tests/acceptance/manifest.yaml", 138, 'getExportFileLink'),
    (C / "tests/harness.js", 109, '/test/reset'),
    (C / "tests/harness.js", 233, 'since'),
    (C / "tests/harness.js", 263, 'feature:'),
    (C / "tests/layers.js", 40, 'kindsBody.profiles'),
    (C / "tests/api-archive.js", 51, 'Виды:'),
    (C / "tests/api-archive.js", 58, 'incidents'),
    (C / "tests/api-archive.js", 66, 'Карта сервера'),
    (C / "tests/api-archive.js", 99, 'NOT_SUPPORTED'),
    (C / "tests/api-archive.js", 116, 'инциденты'),
    (C / "tests/api-archive.js", 135, '"none"'),
    (C / "tests/api-archive.js", 287, 'kind:storage'),
    (C / "tests/api-archive.js", 295, 'P("stream")'),
    (C / "tests/api-archive.js", 321, 'P("replicaFrom")'),
    (C / "tests/api-archive.js", 330, 'Источник снят'),
    (C / "tests/api-archive.js", 343, '/journal'),
    (C / "tests/api-archive.js", 437, '/schedules/'),
    (C / "tests/api-archive.js", 451, 'minDepthDays'),
    (C / "tests/api-archive.js", 470, 'preRecordSec'),
    (C / "tests/api-archive.js", 489, 'depthDays'),
    (C / "tests/api-archive.js", 511, 'чужой микрофон'),
    (C / "tests/api-archive.js", 594, 'recordingTarget'),
    (C / "tests/api-archive.js", 610, 'alarmArchiveId'),
    (C / "tests/api-edge.js", 20, '30000029'),
    (C / "tests/api-edge.js", 47, 'writable'),
    (C / "tests/api-edge.js", 61, 'cams.length, 10'),
    (C / "tests/api-edge.js", 79, 'replica'),
    (C / "tests/api-edge.js", 110, 'excludedCameras'),
    (C / "tests/api-edge.js", 129, '1001'),
    (C / "tests/api-edge.js", 137, 'mode: "all"'),
    (C / "tests/api-edge.js", 322, '28 * 4'),
    (C / "tests/api-edge.js", 355, 'версии камер те же'),
    (C / "tests/api-edge.js", 377, 'motion'),
    (C / "tests/api-edge.js", 395, 'edgeOnly'),
    (C / "tests/api-edge.js", 459, 'mode: null'),
    (C / "tests/api-edge.js", 475, 'replication.changed'),
    (C / "tests/api-view.js", 68, 'recordingId'),
    (C / "tests/api-view.js", 78, 'timelineUnavailable'),
    (C / "tests/api-view.js", 90, '60000'),
    (C / "tests/api-view.js", 92, 'expiresAt'),
    (C / "tests/api-view.js", 99, 'Удержание'),
    (C / "tests/api-view.js", 133, 'VALIDATION_FAILED'),
    (C / "tests/api-view.js", 143, 'accepted, 7'),
    (C / "tests/api-view.js", 150, 'heldBy'),
    (C / "tests/api-export.js", 36, 'passwordRequired'),
    (C / "tests/api-export.js", 52, 'maxCameras'),
    (C / "tests/api-export.js", 60, '31'),
    (C / "tests/api-export.js", 80, 'NO_RECORDING'),
    (C / "tests/api-export.js", 109, 'Location'),
    (C / "tests/api-export.js", 112, 'idempotencyKey'),
    (C / "tests/api-export.js", 122, 'export.progress'),
    (C / "tests/api-export.js", 129, 'stub://'),
    (C / "tests/api-export.js", 135, 'expired'),
    (C / "tests/api-export.js", 148, 'retryOf'),
    (C / "tests/api-export.js", 157, 'cancelled'),
    (C / "tests/api-export.js", 172, 'LIMIT_EXCEEDED'),
    (C / "tests/api-export.js", 200, 'DEVICE_OFFLINE'),
    (C / "tests/api-export.js", 213, '"/to"'),
    (C / "tests/api-export.js", 240, 'PERMISSION_DENIED'),
    (C / "tests/api-export.js", 249, 'singleFile'),
    (C / "tests/api-export.js", 265, 'PASSWORD_REQUIRED'),
    (C / "tests/api-export.js", 277, 'SUPERVISOR_REQUIRED'),
    (C / "tests/api-export.js", 317, 'privacy'),
    (C / "tests/api-devices.js", 1430, 'presetMax'),
    (C / "tests/api-devices.js", 1460, 'operations'),
    (C / "tests/api-devices.js", 1481, 'срок обязателен'),
    (C / "tests/api-devices.js", 1496, 'ptzEnabled'),
    (C / "tests/api-devices.js", 1514, 'iris'),
    (C / "tests/api-devices.js", 1857, 'posTest'),
    (C / "tests/api-devices.js", 1875, '200'),
    (C / "tests/api-storage.js", 502, 'replicateFrom'),
    (C / "tests/api-storage.js", 515, 'notFound'),
    (C / "tests/api-storage.js", 526, 'replication.started'),
    (C / "tests/api-storage.js", 530, 'no_link'),
    (C / "tests/api-domains.js", 775, 'шаблон экспорта'),
    (C / "tests/api-domains.js", 784, 'uploadFile'),
    (C / "api/BACKEND.md", 167, 'replication.started'),
    (C / "api/BACKEND.md", 168, 'frameSkip'),
    (C / "api/BACKEND.md", 205, 'ttlSec'),
    (C / "api/BACKEND.md", 218, 'serverWide'),
    (C / "api/BACKEND.md", 220, 'preRecordSec'),
    (C / "api/BACKEND.md", 240, 'unavailable'),
    (C / "api/BACKEND.md", 241, 'Токен внутри'),
    (C / "api/BACKEND.md", 244, 'stub://piece'),
    (C / "api/BACKEND.md", 249, 'пересекает'),
    (C / "api/BACKEND.md", 250, 'per_person'),
    (C / "api/BACKEND.md", 253, 'export.progress'),
    (C / "api/BACKEND.md", 255, 'supervisorRequired'),
    (C / "api/BACKEND.md", 259, 'linkTtlSec'),
    (C / "api/openapi.json", 7183, 'edgeOnly'),
    (C / "api/openapi.json", 7529, 'больше года'),
    (C / "api/openapi.json", 7594, 'последние 200'),
    (C / "api/openapi.json", 7891, 'задание и файлы'),
    (C / "api/openapi.json", 7931, 'готовые файлы удаляются'),
    (C / "api/openapi.json", 7980, 'прежний супервизор'),
    (C / "api/openapi.json", 8067, 'EXPORT_EXPIRED'),
    (C / "api/openapi.json", 18044, 'expired'),
    (C / "api/openapi.json", 18185, 'supervisorRequired'),
    (C / "api/openapi.json", 18522, 'linkTtlSec'),
    (W / "simulate_caps.p21.599fce7.out.txt", 2, 'PASS 207, FAIL 3, SKIP 382'),
    (W / "simulate_caps.p13b-caps.599fce7.out.txt", 2, 'PASS 181, FAIL 3, SKIP 408'),
    (W / "contract_p21_inventory.out.txt", 1, 'all=581'),
    (W / "contract_p21_inventory.out.txt", 154, 'total=70'),
    (W / "contract_p21_inventory.out.txt", 234, 'newOps": 22'),
    (W / "contract_p21_inventory.out.txt", 235, 'PASS": 43'),
    (W / "contract_p21_inventory.out.txt", 236, 'PASS": 18'),
    (W / "contract_p21_inventory.out.txt", 239, '"storage": 0'),
    (W / "contract_p21_tables.out.txt", 93, 'ROWS 64'),
    (W / "contract_p21_tables.out.txt", 94, '"да": 7'),
    (BRIEF, 7, 'Н-113'),
    (BRIEF, 26, 'Н-120'),
]

REF_RE = re.compile(r'(?P<path>(?:C|W|Н13б)/[^`\s]+?|docs/[^`\s]+?|internal/[^`\s]+?|tests/acceptance/[^`\s]+?|prompts/[^`\s]+?|/home/roman/Work/configurator-backend/\.agent-runs/briefs/[^`\s]+?):(?P<a>\d+)(?:-(?P<b>\d+))?')


def resolve(path):
    if path.startswith("C/"):
        return C / path[2:]
    if path.startswith("W/"):
        return W / path[2:]
    if path.startswith("Н13б/"):
        return ROOT / "docs/dev-notes/контракт-1.3б-возможности.md"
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
        "## 0. Краткий вывод", "## 1. Тесты этапа", "## 2. Границы этапа",
        "## 3. Прогон эталона", "## 4. Требования поведения",
        "## 5. Данные без подтверждённого источника в NGP", "## 6. Нарезка реализации",
        "## 8. Открытые вопросы", "Н-121", "Н-122", "Н-123", "Н-124", "Н-125",
        "43 PASS, 27 SKIP, 0 FAIL", "207 PASS, 3 FAIL, 382 SKIP", "cap:volume:delete",
        "П-21-К1", "П-21-К5", "ROWS 64", "Семь «да»",
    ]
    linked = {"api-archive.js:179", "api-archive.js:220", "api-archive.js:238",
              "api-storage.js:371", "api-storage.js:454", "api-storage.js:486"}
    for line in (W / "contract_p21_inventory.out.txt").read_text(encoding="utf-8").splitlines():
        if line.startswith('{"group":'):
            row = json.loads(line)
            if "at" in row and row["at"] not in linked:
                required.extend([row["title"], "C/tests/" + row["at"]])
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
