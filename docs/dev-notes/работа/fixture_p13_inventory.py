#!/usr/bin/env python3
"""Виды и данные one-domain, которые читают тесты записи прототипа 1.3."""
import collections
import json
import pathlib

ROOT = pathlib.Path(__file__).resolve().parents[3]
FX = json.loads((ROOT.parent / "consolem/api/fixtures/one-domain.json").read_text(encoding="utf-8"))
units = FX["units"]
by_kind = collections.Counter(u["kind"] for u in units)
kinds = {k["kind"]: k for k in FX["kinds"]}
print(f"FIXTURE units={len(units)} kinds={len(kinds)} domains={sum(u['kind'] == 'domain' for u in units)}")
print(f"EMPTY network={len(FX.get('network', []))} discovery={len(FX.get('discovery', []))}")
for code in sorted(kinds):
    k = kinds[code]
    print("KIND", code,
          "objects=" + str(by_kind[code]),
          "implements=" + json.dumps(k.get("implements", []), ensure_ascii=False),
          "capabilities=" + json.dumps(k.get("capabilities", []), ensure_ascii=False),
          "parents=" + json.dumps(k.get("parents", []), ensure_ascii=False),
          "createParents=" + json.dumps(k.get("createParents", []), ensure_ascii=False),
          "children=" + json.dumps(k.get("children", []), ensure_ascii=False))

servers = [u for u in units if u["kind"] == "server"]
volumes = [u for u in units if u["kind"] == "volume"]
archives = [u for u in units if u["kind"].startswith("archive.")]
print("\nSTORAGE candidates: allocated online server with at least three free non-system disks")
for s in servers:
    p = s.get("properties", {})
    obs = (s.get("status") or {}).get("observed") or {}
    disks = p.get("disks") or obs.get("disks") or []
    used = {v.get("properties", {}).get("disk") for v in volumes
            if any(a["uid"] == v.get("parentId") and a.get("parentId") == s["uid"] and a["kind"] == "archive.local" for a in archives)}
    free = [d.get("disk") for d in disks if not d.get("system") and d.get("disk") not in used]
    if p.get("allocated") and (s.get("status") or {}).get("link") == "online" and len(free) >= 3:
        print("SERVER", s["uid"], s["name"], "free=" + json.dumps(free, ensure_ascii=False), "disks=" + str(len(disks)))
        print("LOCAL_ARCHIVES", json.dumps([a["uid"] for a in archives if a.get("parentId") == s["uid"] and a["kind"] == "archive.local"]))

print("\nREFERENCE")
print("deviceModels=" + str(len(FX.get("reference", {}).get("deviceModels", []))))
print("limits=" + json.dumps(FX.get("reference", {}).get("limits", {}), ensure_ascii=False, sort_keys=True))
print("camera identifiers=" + json.dumps(sorted(int(u.get("properties", {}).get("identifier", 0) or 0) for u in units if u["kind"] == "camera")[-5:]))
