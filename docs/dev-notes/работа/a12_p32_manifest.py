#!/usr/bin/env python3
"""A12 (план 3.2): печатает запись прототипа 3.2 для tests/acceptance/manifest.yaml.

Берёт списки 3.1 как текст (allowed_skip, known_fail, stand_known_fail) и добавляет записи раздела 4.2
плана 3.2. Названия тестов читает из ../consolem/tests по файлу и строке.
Запуск из корня: python3 docs/dev-notes/работа/a12_p32_manifest.py > <файл>. Ничего не пишет сам.
"""
import json
import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parent))
from a9_p31_manifest import q, title, block_lines, field  # noqa: E402

PLAN = "docs/plans/3.2-права.md"
OPS_32 = ["getAccess", "listAccessUsers", "listAccessGroups", "listAccessHistory", "listAccessCellHistory",
          "listRoleObjects", "applyAccess", "getAccessPolicy", "patchAccessPolicy", "unlockAccessUser"]

# План 3.2, раздел 4.1: обязательные сразу.
REQUIRED = [("api-read.js", 34), ("api-read.js", 255)]

# План 3.2, раздел 4.2: строки с группами пользователей и сроком назначения (П-32-2, В-131, запрос RQ1).
RQ1 = "api/requests/2026-12-06-113040Z-ngp-access-groups-request.md"
NEW_KNOWN_FAIL = [
    (("api-access.js", 94), "owner",
     "П-32-2: групп пользователей в NGP нет, kind:group — 422 NOT_SUPPORTED; тест снимает «Администратора» и у групп "
     "(api-access.js:99, :106), а черновик несёт группы набора (api-access.js:13); запрос %s, п. 1" % RQ1),
    (("api-access.js", 136), "owner",
     "П-32-2 и В-131: тест считает роли групп и срок назначения roleUntil (api-access.js:142, :148); групп и срока "
     "назначения в NGP нет — 422 NOT_SUPPORTED; запрос %s, пп. 1–2" % RQ1),
    (("api-access.js", 250), "owner",
     "П-32-2: тест назначает «Администратора» через группу (api-access.js:260-264); групп пользователей в NGP нет; "
     "запрос %s, п. 1" % RQ1),
]


def main():
    manifest = Path("tests/acceptance/manifest.yaml").read_text(encoding="utf-8")
    b31 = block_lines(manifest, "3.1")
    required = [title(k) for k in REQUIRED]

    caps_line = next(l for l in b31 if l.startswith("    capabilities:"))
    ops = re.search(r"operations: \[(.*?)\]", caps_line).group(1).split(", ")
    features = re.search(r"features: \[(.*?)\]", caps_line).group(1)
    caps = "    capabilities: {operations: [%s], features: [%s]}" % (", ".join(ops + OPS_32), features)
    if len(ops + OPS_32) != 61:
        raise SystemExit("операций %d, ждали 61" % len(ops + OPS_32))

    new_names = {title(k) for k, _, _ in NEW_KNOWN_FAIL}
    kept = [l for l in field(b31, "known_fail") if not any(n in l for n in new_names)]

    out = ['  - id: "3.2"',
           "    # План %s, разделы 2.2–2.4 и 4. Строки 0.0–3.1 обязательны через accepted_before." % PLAN,
           "    # Срез — 61 операция: 51 из 3.1 и десять операций прав (раздел 2.2); features 3.2 не добавляет до Н-144 (В-129).",
           "    # syncCatalog — owner-pending (П-32-3); accessCatalogs и streamGrants не объявляются (П-32-3, П-32-6).",
           "    # Эталон — образец с этим срезом и vms.discovery/1 у домена (simulate_caps.py --implements domain:vms.discovery/1).",
           "    state: draft",
           "    baseline: docs/dev-notes/работа/simulate_caps.p32-caps.599fce7.out.txt",
           "    scenarios: [tests/scenarios]",
           caps,
           "    forbidden_fail:",
           '      - "Тестовый стенд доступен"',
           '      - "Система объявляет возможности"',
           "    # Раздел 4.1 плана: api-read.js:34, :255 — сразу; строки api-access.js и api-pages.js:525 — после F12, X15, X16.",
           "    # SKIP без записи (раздел 4.2): api-access.js:382, :531 (syncCatalog, accessCatalogs — П-32-3); :335, :366, :553",
           "    # (streamGrants, listStreamAccounts — П-32-6); :634, api-domains.js:703 (getSettings, vms.domain.video/1);",
           "    # :471, :489, :513 (class:tel, security_controller не объявлены).",
           "    required:"]
    out += ["      - %s" % q(n) for n in required]
    out.append("    allowed_skip:")
    out += field(b31, "allowed_skip")
    out.append("    known_fail:")
    out.append("      # Перешли из 3.1 без изменений.")
    out += kept
    out.append("      # Новые строки 3.2 (план 3.2, раздел 4.2): группы пользователей и срок назначения.")
    for key, until, reason in NEW_KNOWN_FAIL:
        out.append("      - {test: %s, until: %s, reason: %s}" % (q(title(key)), until, q(reason)))
    out.append("    stand_known_fail:")
    out += field(b31, "stand_known_fail")
    print("\n".join(out))


if __name__ == "__main__":
    main()
