#!/usr/bin/env python3
"""A9 (план 3.1): печатает запись прототипа 3.1 для tests/acceptance/manifest.yaml.

Берёт списки 2.1 как текст (allowed_skip, known_fail, stand_known_fail), убирает строки, которые
3.1 делает целевыми, меняет причину у строк раздела 4.2 плана и добавляет новые записи.
Названия тестов читает из ../consolem/tests по файлу и строке.
Запуск из корня: python3 docs/dev-notes/работа/a9_p31_manifest.py > <файл>. Ничего не пишет сам.
"""
import json
import re
from pathlib import Path

C = Path("../consolem/tests")
PLAN = "docs/plans/3.1-домены-и-поиск.md"
OPS_31 = ["getDiscovery", "startDiscovery", "stopDiscovery", "listLicenses"]

# План 3.1, раздел 4.1: обязательные сразу и после проб П-С-85, П-С-86 (обе подтверждены 2026-12-05).
REQUIRED = [("api-read.js", 155), ("api-devices.js", 202), ("api-devices.js", 228),
            ("api-domains.js", 211), ("api-domains.js", 575)]

# Причины строк, которые уже есть в known_fail 2.1 (план 3.1, раздел 4.2; контракт-3.1, раздел 1.6).
NEW_REASON = {
    ("api-domains.js", 88): "тест шлёт If-Match из версии набора (api-domains.js:20), а версия бакенда непрозрачна — <epoch>.<n> (ADR-008); запрос 2026-11-15-204822Z-ngp-fixture-version, п. 1; переименование домена — сценарий A11 и тесты X13 (план 3.1, раздел 4.2)",
    ("api-domains.js", 230): "В-120: сервер по адресу не заводим — в NGP нет нераспределённой записи узла, AddNode сразу принимает узел (ngp-ответы-3.1, раздел 4.1)",
    ("api-domains.js", 241): "вне среза 3.1: у сервера 1.4 пишется только уровень журнала (setLogLevel); имя, роль и сеть сервера в NGP не правим (план 3.1, раздел 2.4)",
    ("api-domains.js", 254): "вне среза 3.1: правку сервера и домена тест ведёт шагами операции, а 3.1 пишет только имя домена и уровень журнала (план 3.1, раздел 2.4); expectedVersions из версии набора (запрос 2026-11-15-204822Z-ngp-fixture-version, п. 1)",
    ("api-devices.js", 374): "поиск в срезе 3.1, но MAC камеры NGP хранит у устройства (mac_address, internal/kinds/source.go:40), а не только из находки (план 3.1, раздел 4.2)",
}

# Новые known_fail (план 3.1, раздел 4.2).
ONE_DOMAIN = "discovery и network набора one-domain пусты (C/api/fixtures/one-domain.json:26360-26361); строку проверяет прогон на своём наборе (В-121, план 3.1, раздел 4.4)"
NEW_KNOWN_FAIL = [
    (("api-read.js", 237), "owner", ONE_DOMAIN),
    (("api-devices.js", 123), "owner", ONE_DOMAIN),
    (("api-pages.js", 546), "owner", ONE_DOMAIN),
    (("api-domains.js", 597), "owner", "В-119: clearLogs, logLevelBase и статистику файлов журнала не объявляем — базового уровня и статистики в NGP нет, DropLogs не возвращает итог (ngp-ответы-3.1, раздел 4.3)"),
]

ALLOWED_SKIP = [
    (("api-cluster.js", 92), "3.7", "needs требует startUnitLive: после PATCH тест трижды вызывает POST /units/{uid}/live и ждёт OTHER_CLUSTER/params.url и whepUrl (api-cluster.js:92-110); живое видео — 3.7 (контракт-3.1, раздел 1.7)"),
]

STAND_KNOWN_FAIL = [
    (("api-devices.js", 202), "поиск на стенде не заканчивается: драйвер HikvisionGeneric зависает в StartSearch, RUNNING и promille=0 больше часа (П-С-83, docs/dev-notes/стенд-3.1-пробы.md); строки поиска проверяет поддельный NGP и свой набор", "В-121, владелец 2026-12-05"),
    (("api-devices.js", 228), "поиск на стенде не заканчивается: драйвер HikvisionGeneric зависает в StartSearch (П-С-83, docs/dev-notes/стенд-3.1-пробы.md); строки поиска проверяет поддельный NGP и свой набор", "В-121, владелец 2026-12-05"),
]


def q(text):
    return json.dumps(text, ensure_ascii=False)


def title(key):
    line = (C / key[0]).read_text(encoding="utf-8").splitlines()[key[1] - 1]
    return json.loads('"%s"' % re.search(r'test\("((?:\\.|[^"])*)"', line).group(1))


def block_lines(text, start_id):
    lines = text.splitlines()
    i = next(n for n, l in enumerate(lines) if l.strip() == f'- id: "{start_id}"')
    j = next((n for n in range(i + 1, len(lines)) if lines[n].startswith("  - id:")), len(lines))
    return lines[i:j]


def field(block, name):
    i = next(n for n, l in enumerate(block) if l.startswith(f"    {name}:"))
    out = []
    for l in block[i + 1:]:
        if l.startswith("    ") and not l.startswith("      ") and not l.lstrip().startswith("#"):
            break
        out.append(l)
    # комментарии перед следующим полем записи — не часть списка
    while out and out[-1].startswith("    #"):
        out.pop()
    return out


def test_name(line):
    m = re.match(r'      - \{test: ("(?:\\.|[^"])*")', line)
    return json.loads(m.group(1)) if m else None


def main():
    manifest = Path("tests/acceptance/manifest.yaml").read_text(encoding="utf-8")
    b21 = block_lines(manifest, "2.1")
    required = [title(k) for k in REQUIRED]
    reasons = {title(k): r for k, r in NEW_REASON.items()}

    caps_line = next(l for l in b21 if l.startswith("    capabilities:"))
    ops = re.search(r"operations: \[(.*?)\]", caps_line).group(1).split(", ")
    features = re.search(r"features: \[(.*?)\]", caps_line).group(1)
    caps = "    capabilities: {operations: [%s], features: [%s]}" % (", ".join(ops + OPS_31), features)

    new_names = {title(k) for k, _, _ in NEW_KNOWN_FAIL}
    kept = []
    for l in field(b21, "known_fail"):
        name = test_name(l)
        # строки сервера 1.4 2.1 получила после A9 (каталог 3.1) — в 3.1 у них своя запись
        if name in required or name in new_names or l.startswith("      # Открыты каталогом 3.1"):
            continue
        if name in reasons:
            l = "      - {test: %s, until: owner, reason: %s}" % (q(name), q(reasons.pop(name)))
        kept.append(l)
    if reasons:
        raise SystemExit("нет в known_fail 2.1: %s" % list(reasons))

    out = ['  - id: "3.1"',
           "    # План %s, разделы 2.3–2.4 и 4. Строки 0.0–2.1 обязательны через accepted_before." % PLAN,
           "    # Срез — 51 операция: 47 из 2.1 и getDiscovery, startDiscovery, stopDiscovery (П-31-1), listLicenses (П-31-2);",
           "    # каталог — vms.discovery/1 у домена, vms.server/1 1.4 (без clearLogs и статистики журнала — В-119).",
           "    # Эталон — образец с этим срезом и vms.discovery/1 у домена (simulate_caps.py --implements domain:vms.discovery/1).",
           "    state: draft",
           "    baseline: docs/dev-notes/работа/simulate_caps.p31-caps.599fce7.out.txt",
           "    scenarios: [tests/scenarios]",
           caps,
           "    forbidden_fail:",
           '      - "Тестовый стенд доступен"',
           '      - "Система объявляет возможности"',
           "    # Раздел 4.1 плана: api-read.js:155, api-devices.js:202, :228 — сразу; api-domains.js:211 (probe) и :575 (сервер 1.4)",
           "    # — после проб П-С-85 и П-С-86 (обе подтверждены 2026-12-05, docs/dev-notes/стенд-3.1-пробы.md).",
           "    # api-domains.js:656, :675 (лицензии детекторов и Tag&Track Pro) в required не ставим: при kind без семейств детекторов",
           "    # и без tagTrackPro их PASS пустой; если kind попадёт в семейство, строка требует owners — known_fail по П-31-2.",
           "    # :675 к тому же требует vms.ptz/1 1.4, а каталог объявляет 1.0 — SKIP при любом ответе (красный прогон A9).",
           "    # SKIP без записи (needs cap:domain:create или cap:domain:delete — не объявляем, П-31-3, П-31-4; граница NGP, AxxonNext",
           "    # так же): api-domains.js:59, :78, :117, :140, :440; api-units.js:373, :390, :403; api-automation.js:721 (ждёт 3.3).",
           "    # SKIP без записи (нужны *LicenseKey, owner-pending): api-domains.js:475, :512.",
           "    required:"]
    out += ["      - %s" % q(n) for n in required]
    out.append("    allowed_skip:")
    out += field(b21, "allowed_skip")
    for key, until, reason in ALLOWED_SKIP:
        out.append("      - {test: %s, until: %s, reason: %s}" % (q(title(key)), q(until), q(reason)))
    out.append("    known_fail:")
    out.append("      # Перешли из 2.1; строки, которые 3.1 делает целевыми, убраны, у строк раздела 4.2 плана — новая причина.")
    out += kept
    out.append("      # Новые строки 3.1 (план 3.1, раздел 4.2).")
    for key, until, reason in NEW_KNOWN_FAIL:
        out.append("      - {test: %s, until: %s, reason: %s}" % (q(title(key)), until, q(reason)))
    out.append("    stand_known_fail:")
    out += field(b21, "stand_known_fail")
    for key, reason, decision in STAND_KNOWN_FAIL:
        out.append("      - {test: %s, overrides_required: true, reason: %s, decision: %s}" % (q(title(key)), q(reason), q(decision)))
    print("\n".join(out))


if __name__ == "__main__":
    main()
