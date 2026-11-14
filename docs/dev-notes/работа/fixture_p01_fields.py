#!/usr/bin/env python3
"""Поля набора one-domain, которые читают тесты 0.1 и WebUI при старте и в дереве.

Читает ../consolem/api/fixtures/one-domain.json (только чтение). Печатает по каждому виду: число объектов,
ключи properties и status (link, observed.*) с числом объектов, где ключ есть; данные для поиска камер
(name, short, identifier, ip, vendor, model), subtype, выключенные и без связи камеры, членства в папках,
хранилища и тома, implements видов из раздела kinds.
"""
import argparse
import json
import os
from collections import Counter, defaultdict

HERE = os.path.dirname(os.path.abspath(__file__))
ap = argparse.ArgumentParser()
ap.add_argument("--fixture", default=os.path.join(HERE, "..", "..", "..", "..", "consolem", "api", "fixtures", "one-domain.json"))
args = ap.parse_args()
fx = json.load(open(args.fixture, encoding="utf-8"))
units = fx["units"]
by = defaultdict(list)
for u in units:
    by[u["kind"]].append(u)

print("видов объектов:", len(by), "объектов:", len(units))
for kind, lst in sorted(by.items(), key=lambda x: -len(x[1])):
    props = Counter(k for u in lst for k in (u.get("properties") or {}))
    st = Counter(k for u in lst for k in (u.get("status") or {}) if k != "observed")
    obs = Counter(k for u in lst for k in ((u.get("status") or {}).get("observed") or {}))
    top = Counter(k for u in lst for k in u)
    print(f"\n[{kind}] {len(lst)}")
    print("  поля верхнего уровня:", dict(top))
    print("  properties:", dict(props))
    print("  status:", dict(st), " observed:", dict(obs))

print("\n== implements видов (раздел kinds) ==")
for k in fx.get("kinds", []):
    if k["kind"] in by:
        print(f"  {k['kind']}: {k.get('implements')}")
print("видов в kinds:", len(fx.get("kinds", [])))

cams = by["camera"]
print("\n== камеры ==")
for f in ("short", "identifier", "ip", "vendor", "model", "subtype", "serverId", "archiveId", "extraArchives", "enabled"):
    print(f"  properties.{f}: есть у {sum(1 for c in cams if f in c['properties'])} из {len(cams)}")
print("  enabled=false:", sum(1 for c in cams if c["properties"].get("enabled") is False))
print("  status.link offline:", sum(1 for c in cams if (c.get("status") or {}).get("link") == "offline"))
print("  observed.licenseExceeded:", sum(1 for c in cams if ((c.get("status") or {}).get("observed") or {}).get("licenseExceeded")))
print("  observed.fault:", Counter(((c.get("status") or {}).get("observed") or {}).get("fault") for c in cams))
print("  vendors:", Counter(c["properties"].get("vendor") for c in cams))
print("  в папках:", sum(1 for c in cams if c.get("folders")), "членств:", sum(len(c.get("folders") or []) for c in cams),
      "в >1 папке:", sum(1 for c in cams if len(c.get("folders") or []) > 1))
print("  с детьми-детекторами:", len({d["parentId"] for d in by["det"]}))
print("  «Главный вход»:", [(c["uid"], c["properties"].get("serverId")) for c in cams if c["name"] == "Главный вход"])
sub = Counter((u["kind"], u["properties"].get("subtype")) for u in units if (u.get("properties") or {}).get("subtype"))
print("\n== subtype у объектов ==", dict(sub))
allf = Counter(k for u in units for k in (u.get("properties") or {}) if k == "subtype")
print("  объектов с properties.subtype:", sum(allf.values()))

print("\n== серверы ==")
for s in by["server"]:
    p, o = s["properties"], (s.get("status") or {}).get("observed") or {}
print("  allocated true/false/нет:", Counter(str((s.get("properties") or {}).get("allocated", ((s.get("status") or {}).get("observed") or {}).get("allocated"))) for s in by["server"]))
print("  disks есть:", sum(1 for s in by["server"] if "disks" in s["properties"] or "disks" in ((s.get("status") or {}).get("observed") or {})))
cam_srv = Counter(c["properties"].get("serverId") for c in cams)
print("  серверов с камерами:", len([k for k in cam_srv if k]))

print("\n== хранилища и тома ==")
arch = [u for u in units if u["kind"].startswith("archive.")]
vols = by["volume"]
print("  хранилищ:", len(arch), "с parentId:", sum(1 for a in arch if a["parentId"]))
print("  томов:", len(vols), "родители-хранилища:", len({v['parentId'] for v in vols}))
print("  хранилищ с томами:", sum(1 for a in arch if any(v["parentId"] == a["uid"] for v in vols)))

print("\n== папки ==")
fol = by["folder"]
members = Counter(f for u in units for f in (u.get("folders") or []))
print("  папок:", len(fol), "в корне:", sum(1 for f in fol if not f["parentId"]), "с членами:", sum(1 for f in fol if members[f["uid"]]))
print("  члены не-камеры:", Counter(u["kind"] for u in units if u.get("folders") and u["kind"] != "camera"))

print("\n== домен ==")
d = by["domain"][0]
print("  ", json.dumps(d, ensure_ascii=False)[:600])
print("\n== stand ==", json.dumps(fx.get("stand"), ensure_ascii=False)[:300])
print("== reference.limits ==", fx["reference"].get("limits"))
