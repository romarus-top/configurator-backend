#!/usr/bin/env python3
"""Markdown-таблицы по выводу contract_p21_inventory.py."""
import json
from pathlib import Path

W = Path("docs/dev-notes/работа")
rows = []
for line in (W / "contract_p21_inventory.out.txt").read_text(encoding="utf-8").splitlines():
    if line.startswith('{"group":'):
        row = json.loads(line)
        if "at" in row:
            rows.append(row)
linked_volumes = {"api-archive.js:179", "api-archive.js:220", "api-archive.js:238",
                  "api-storage.js:371", "api-storage.js:454", "api-storage.js:486"}
rows = [r for r in rows if r["at"] not in linked_volumes]

DATA = {
    "api-archive.js:51": "A0; ровно пять видов, включая incidents",
    "api-archive.js:66": "A0; новая archive.edge с томом, откат",
    "api-archive.js:93": "A0; камеры двух серверов, DELETE edge",
    "api-archive.js:109": "A0; backup/incidents, отрицательные PATCH",
    "api-archive.js:121": "A0; отклоняемая строка новой камеры",
    "api-archive.js:128": "A0; DELETE основного хранилища",
    "api-archive.js:138": "A0; admits у incidents/local, прежние камеры",
    "api-archive.js:289": "R0; main/sub и встроенный источник",
    "api-archive.js:301": "R0; second/backup, циклы и чужой источник",
    "api-archive.js:317": "R0; bare без storage, DELETE источника",
    "api-archive.js:334": "R0; камеры lag/lost, журнал, план из трёх шагов",
    "api-archive.js:359": "R0; строки с replicaLagSec",
    "api-archive.js:429": "A0; plainCam и FX.schedules; GET/DELETE /schedules/{id}",
    "api-archive.js:445": "A0; plainCam, основной и network-архив",
    "api-archive.js:460": "A0; plainCam и два других local/network-архива",
    "api-archive.js:475": "A0; камера с depthDays у основной записи и строки",
    "api-archive.js:503": "A0; камера с двумя mic и чужой mic",
    "api-archive.js:583": "fixturePatch: W2C camera direct:false; allocated server",
    "api-archive.js:602": "A0; камера с основным и дополнительным архивом, третий архив",
    "api-archive.js:621": "A0; камера с основным и дополнительным архивом",
    "api-archive.js:395": "Особая W2C-карта storage, обычное storage; откат",
    "api-archive.js:410": "Ровно одна особая W2C-карта и обычное storage",
    "api-view.js:64": "cam; fixturePatch timelineUnavailable для volume t7",
    "api-view.js:83": "cam; fenced и неотсечённый спаны с общим start",
    "api-view.js:125": "cam; fixturePatch keepDenied",
    "api-view.js:139": "cam и cam.archiveId; девять суток в одном заказе",
    "api-export.js:57": "X0; cam и det",
    "api-export.js:205": "X0; момент и отрезок на шкале cam",
    "api-edge.js:311": "E0; queued gap, /test/clock",
    "api-export.js:32": "X0; exportGrant, idsMax",
    "api-export.js:49": "stand.exportReference",
    "api-export.js:71": "X0; full/gap, exportGrant.passwordRequired",
    "api-export.js:100": "X0; SSE, idempotencyKey, password; срок файлов только при clock",
    "api-export.js:139": "X0; exportFail для cam2",
    "api-export.js:164": "X0; limits, exportDenied, otherCluster, passwordRequired",
    "api-export.js:188": "X0; full/gap/half, online/offline камеры",
    "api-export.js:235": "X0; fixturePatch exports: чужое готовое задание",
    "api-export.js:247": "X0; singleFile и две камеры",
    "api-export.js:259": "X0; exportFail и passwordRequired",
    "api-export.js:272": "X0; exportSupervisor, supervisorRequired, Me",
    "api-export.js:299": "X0; exportFail и exportSupervisor",
    "api-export.js:312": "X0; privacyForced и refusal",
    "api-export.js:322": "X0; refusal",
    "api-domains.js:775": "d1; PATCH export; POST /files только при uploadFile",
    "api-domains.js:798": "d1; PATCH export.blocks",
    "api-access.js:513": "P0; роли cam/tel, fixturePatch kinds.apiRights, actAs",
    "api-cluster.js:74": "fixturePatch W2C camera direct:false, online/offline",
    "api-devices.js:1435": "P0; flat/det, /test/events device.signal, откат",
    "api-devices.js:1475": "P0; /test/events device.signal",
    "api-devices.js:1488": "P0; server COM1, PATCH ptzEnabled/ptzPort",
    "api-devices.js:1505": "P0; /test/clock",
    "api-devices.js:1857": "posSrc/posCams; /test/events pos.raw, clear и 210 строк",
    "api-storage.js:400": "D0; хранилища WholeKeep/WholeDrop/Group/Vols/Step",
    "api-storage.js:430": "D0; Stale/StepFail/StepOk, один и два тома",
    "api-storage.js:502": "FX.archives/devices/servers; online/offline источник, журнал цели",
}

OWNER = {"api-archive.js:51", "api-archive.js:109", "api-archive.js:138", "api-archive.js:334",
         "api-archive.js:429", "api-archive.js:503", "api-archive.js:583", "api-archive.js:395",
         "api-archive.js:410", "api-edge.js:311", "api-storage.js:502",
         "api-domains.js:775", "api-domains.js:798"}
YES = {"api-archive.js:121", "api-archive.js:128", "api-archive.js:445", "api-archive.js:460",
       "api-archive.js:602", "api-archive.js:621", "api-export.js:49"}


def candidate(r):
    if r["group"] in ("PTZ", "касса"):
        return "решает владелец"
    if r["at"] in OWNER:
        return "решает владелец"
    if r["at"] in YES:
        return "да"
    return "после стенда"


def result(r):
    text = r["result"] + (": " + r["reason"] if r["reason"] else "")
    return f'{text} (`W/simulate_caps.p21.599fce7.out.txt:{r["reportLine"]}`)'

order = ["тома и архив 1.2", "привязка и запись", "edge: настройки", "шкала и отметки", "выгрузки", "PTZ", "касса"]
for group in order:
    print(f"### {group}")
    print("| Тест | `путь:строка` | `needs` | Слой; `since` | Результат | Данные и `/test/*` | Кандидат |")
    print("|---|---|---|---|---|---|---|")
    for r in rows:
        if r["group"] != group:
            continue
        needs = ", ".join(f"`{n}`" for n in r["needs"])
        layer = f'`{r["layer"]}`; {r["since"] or "—"}'
        data = DATA.get(r["at"], "E0" if r["at"].startswith("api-edge.js:") else "A0") + "; reset"
        print(f'| {r["title"]} | `C/tests/{r["at"]}` | {needs} | {layer} | {result(r)} | {data} | {candidate(r)} |')
    print()
print(f"ROWS {len(rows)}; linked volume rows 6; total 70")
from collections import Counter
candidates = Counter(candidate(r) for r in rows)
candidates["после стенда"] += 6
print("CANDIDATES " + json.dumps(candidates, ensure_ascii=False, sort_keys=True))
