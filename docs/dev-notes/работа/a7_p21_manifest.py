#!/usr/bin/env python3
"""A7 (план 2.1): печатает запись прототипа 2.1 для tests/acceptance/manifest.yaml.

Берёт списки 1.3б как текст (allowed_skip, known_fail, stand_known_fail), убирает строки, которые
2.1 делает целевыми, меняет причину у строк, которые 2.1 исключает, и добавляет строки раздела 4
плана. Названия тестов — из ../consolem/tests (contract_p21_inventory.tests()).
Запуск из корня: python3 docs/dev-notes/работа/a7_p21_manifest.py > <файл>. Ничего не пишет сам.
"""
import importlib.util
import json
import re
from pathlib import Path

W = Path("docs/dev-notes/работа")
spec = importlib.util.spec_from_file_location("rows", W / "a7_p21_rows.py")
rows = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rows)
inv = rows.inv

PLAN = "docs/plans/2.1-архивы-и-выгрузки.md"
REASON_EXCLUDED = {
    "В-90": "вид archive.incidents и Hold не объявляем (В-90)",
    "В-91": "требует listJournal, расписаний, class:tel или clock — вне этапа (В-91)",
    "В-92": "W2C: recordingTarget, карта storage, камера direct:false — absent: unsupported (В-92)",
    "В-94": "getUnitPlayback отложен (В-94)",
    "В-95": "PDF-шаблон и uploadFile отложены, vms.domain.export/1 не объявляем (В-95)",
    "В-96": "надзор выгрузки не объявляем (В-96)",
    "В-100": "server-wide archive.edge и archiveModes не объявляем (В-100)",
    "В-101": "speedLimitMbps не объявляем (В-101)",
    "В-102": "minDepthDays, audioDeviceId, alarmArchiveId без источника в NGP не объявляем (В-102)",
}
PARTIAL_REASON = {
    29: ("owner", "ветка предела скорости: speedLimitMbps не объявлен (В-101), остальные ветки доказывает A8; решает П0"),
    38: ("owner", "тест требует спан с fenced: true, а отсечённых эпох в NGP нет — fenced всегда false (К-44, ADR-028); вопрос R8"),
    60: ("owner", "переименование пресета без связи — отказ: пресеты только на устройстве (В-99, К-46); решает П0"),
    62: ("owner", "телеметрия через COM-порт сервера — источника в этапе нет (план 2.1, раздел 4.1); решает П0"),
}
SKIP_REASON = {
    46: "нужны features exportArea и exportTranscode — не объявляем: область и перекодирование П-С-65 не проверяла (план 2.1, раздел 2.2)",
}
HOLD = [("api-view.js", 99), ("api-view.js", 150)]
OPS_21 = ["getExportGrant", "getUnitTimeline", "listUnitBookmarks", "createUnitBookmark", "fetchUnitArchive",
          "putUnitPtz", "deleteUnitPtz", "putUnitPreset", "deleteUnitPreset", "getUnitRecordingDays",
          "listUnitPosRaw", "checkExport", "listExports", "createExport", "getExportReference", "getExport",
          "deleteExport", "cancelExport", "retryExport", "getExportFileLink"]
FEATURES = ["exportVideo", "exportFrame", "exportLiveFrame", "exportMultiCamera", "exportSingleFile", "exportPassword"]


def q(text):
    return json.dumps(text, ensure_ascii=False)


def block_lines(text, start_id):
    lines = text.splitlines()
    i = next(n for n, l in enumerate(lines) if l.strip() == f'- id: "{start_id}"')
    j = next((n for n in range(i + 1, len(lines)) if lines[n].startswith("  - id:")), len(lines))
    return lines[i:j]


def field(block, name):
    i = next(n for n, l in enumerate(block) if l.startswith(f"    {name}:"))
    out = []
    for l in block[i + 1:]:
        # комментарий с отступом 4 внутри списка (1.3б, known_fail) поле не заканчивает
        if l.startswith("    ") and not l.startswith("      ") and not l.lstrip().startswith("#"):
            break
        out.append(l)
    return block[i], out


def main():
    manifest = Path("tests/acceptance/manifest.yaml").read_text(encoding="utf-8")
    b13 = block_lines(manifest, "1.3б")
    by_key = {(t["file"], t["line"]): t for t in inv.tests()}
    title = lambda key: by_key[key]["title"]
    numbered = {n: key for key, n in rows.NUMBER.items()}

    required = [numbered[n] for n in sorted(rows.REQUIRED_NOW)]
    after = [numbered[n] for n in sorted(rows.AFTER_PROBE - {1, 2} - set(rows.PARTIAL) - {38} - set(SKIP_REASON))]
    targets = {title(k) for k in required + after}
    excluded = {title(numbered[n]): rows.EXCLUDED[n] for n in rows.EXCLUDED}
    partial = {title(numbered[n]): v for n, v in PARTIAL_REASON.items()}

    caps_line = next(l for l in b13 if l.startswith("    capabilities:"))
    ops = re.search(r"operations: \[(.*?)\]", caps_line).group(1).split(", ")
    caps = "    capabilities: {operations: [%s], features: [%s]}" % (", ".join(ops + OPS_21), ", ".join(FEATURES))

    _, kf = field(b13, "known_fail")
    kept, seen = [], set()
    for l in kf:
        m = re.match(r'      - \{test: "((?:\\.|[^"])*)"', l)
        name = m.group(1) if m else None
        if name in targets:
            continue
        if name in excluded:
            l = '      - {test: %s, until: owner, reason: %s}' % (q(name), q(REASON_EXCLUDED[excluded[name]]))
        if name:
            seen.add(name)
        kept.append(l)
    _, skf = field(b13, "stand_known_fail")
    _, askip = field(b13, "allowed_skip")

    out = ['  - id: "2.1"',
           "    # План %s, разделы 2.2–2.4 и 4. Строки 1.1–1.3б обязательны через accepted_before." % PLAN,
           "    # Срез — 20 операций из 22 (getUnitPlayback — В-94, putUnitRecordingTarget — В-92) и шесть features выгрузки.",
           "    # Эталон — образец с этим срезом и полным каталогом пина (docs/dev-notes/работа/a7_p21_rows.out.txt).",
           "    state: draft",
           "    baseline: docs/dev-notes/работа/simulate_caps.p21-caps.599fce7.out.txt",
           "    scenarios: [tests/scenarios]",
           caps,
           "    forbidden_fail:",
           '      - "Тестовый стенд доступен"',
           '      - "Система объявляет возможности"',
           "    # Обязательны сразу (В-93): api-archive.js:121, :128, :460; api-export.js:49. После проб S1 (2026-12-01,",
           "    # docs/dev-notes/стенд-2.1-пробы.md) — строки раздела 4.1 плана, кроме частичных (known_fail) и api-export.js:71.",
           "    # Тома 1.3–1.6 и хранилище 1.2 (api-archive.js:179, :220, :238; api-storage.js:371, :400, :430, :454, :486)",
           "    # станут обязательными после проб П-С-51…55.",
           "    required:"]
    out += ["      - %s" % q(title(k)) for k in required + after]
    out.append("    allowed_skip:")
    out += askip
    for n, reason in SKIP_REASON.items():
        out.append("      - {test: %s, reason: %s}" % (q(title(numbered[n])), q(reason)))
    out.append("    known_fail:")
    out.append("      # Перешли из 1.3б; строки, которые 2.1 делает целевыми, убраны, у исключённых — причина раздела 4.2 плана.")
    out += kept
    out.append("      # Частичные отказы внутри строк среза (план 2.1, раздел 4.1) и К-44.")
    for name, (until, reason) in partial.items():
        out.append("      - {test: %s, until: %s, reason: %s}" % (q(name), until, q(reason)))
    out.append("      # Исключённые строки (план 2.1, раздел 4.2): записаны явно, чтобы подъём версий профилей не открыл их молча.")
    for name, dec in excluded.items():
        if name not in seen:
            out.append("      - {test: %s, until: owner, reason: %s}" % (q(name), q(REASON_EXCLUDED[dec])))
    for key in HOLD:
        out.append("      - {test: %s, until: \"4.x\", reason: %s}" % (q(title(key)), q("Hold — операции 4.x (В-90)")))
    out.append("    stand_known_fail:")
    out += skf
    print("\n".join(out))


if __name__ == "__main__":
    main()
