"""Проверки набора one-domain для плана 0.1 (docs/plans/0.1-дерево.md).

Читает только tests/fakengp/data/one-domain.json (копия набора consolem 590e3cc), пишет в stdout.
Запуск: python3 docs/dev-notes/работа/plan_p01_fixture_checks.py
"""
import json, collections, pathlib

ROOT = pathlib.Path(__file__).resolve().parents[3]
d = json.loads((ROOT / "tests/fakengp/data/one-domain.json").read_text())
units = d["units"]
by = {u["uid"]: u for u in units}
cams = [u for u in units if u["kind"] == "camera"]
dets = [u for u in units if u["kind"] == "det"]

def norm(s):
    return str(s).lower().replace("ё", "е")

def hit(text, *vals):
    return any(v is not None and norm(text).strip() in norm(v) for v in vals)

print("== 1. Поиск q (тест 8): что даёт поле short сверх остальных полей ==")
for text in ["1", "Склад", "192.168", "Hik"]:
    full = {c["uid"] for c in cams if hit(text, c["name"], c["properties"].get("short"), c["properties"].get("identifier"),
                                            c["properties"].get("ip"), c["properties"].get("vendor"), c["properties"].get("model"))}
    noshort = {c["uid"] for c in cams if hit(text, c["name"], c["properties"].get("identifier"),
                                               c["properties"].get("ip"), c["properties"].get("vendor"), c["properties"].get("model"))}
    short_as_id = {c["uid"] for c in cams if hit(text, c["name"], c["properties"].get("short"),
                                                   c["properties"].get("ip"), c["properties"].get("vendor"), c["properties"].get("model"))}
    print(f"  «{text}»: с short {len(full)}; без short {len(noshort)} (разница {len(full - noshort)}); "
          f"short вместо identifier {len(short_as_id)} (разница {len(full ^ short_as_id)})")
diff = [c for c in cams if c["properties"].get("short") != c["properties"].get("identifier")]
print(f"  камер, у которых short != identifier: {len(diff)} из {len(cams)}")

print("== 2. Данные без формы NGP ==")
print("  камер без serverId:", sum(1 for c in cams if not c["properties"].get("serverId")))
srv = [u for u in units if u["kind"] == "server"]
print("  серверов allocated:", dict(collections.Counter(s["properties"].get("allocated") for s in srv)))
print("  серверов с status.observed.disks:", sum(1 for s in srv if (s.get("status") or {}).get("observed", {}).get("disks") is not None))
arch = [u for u in units if u["kind"].startswith("archive.")]
print("  хранилищ по виду:", dict(collections.Counter(a["kind"] for a in arch)))
print("  хранилищ без parentId:", sum(1 for a in arch if not a.get("parentId")))
print("  связь камер:", dict(collections.Counter((c.get("status") or {}).get("link") for c in cams)))
print("  камер со status.observed.fault:", sum(1 for c in cams if (c.get("status") or {}).get("observed", {}).get("fault")))

print("== 3. Папки и членство ==")
folders = [u for u in units if u["kind"] == "folder"]
memb = collections.Counter(len(c.get("folders") or []) for c in cams)
print("  папок:", len(folders), "в корне:", sum(1 for f in folders if not f.get("parentId")))
print("  камер по числу папок:", dict(sorted(memb.items())))
print("  камер без папки (noFolder):", memb.get(0, 0))

print("== 4. Детекторы и хранилища камер ==")
print("  детекторов:", len(dets), "родитель — камера:", sum(1 for x in dets if by.get(x.get("parentId"), {}).get("kind") == "camera"))
print("  камер с archiveId:", sum(1 for c in cams if c["properties"].get("archiveId")),
      "с extraArchives:", sum(1 for c in cams if c["properties"].get("extraArchives")))
print("  камер без записи (нет archiveId и extraArchives):",
      sum(1 for c in cams if not c["properties"].get("archiveId") and not c["properties"].get("extraArchives")))

print("== 5. Камеры по серверам (порог раскрытия узла) ==")
per = collections.Counter(c["properties"].get("serverId") for c in cams)
print("  серверов с камерами:", len(per), "наибольшее число камер на сервере:", max(per.values()))
print("  объектов набора всего:", len(units))
