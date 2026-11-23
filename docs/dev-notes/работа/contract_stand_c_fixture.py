#!/usr/bin/env python3
"""Безопасный инвентарь полей one-domain, от которых зависят обязательные тесты этапа С."""
from collections import Counter
from pathlib import Path
import json

ROOT = Path(__file__).resolve().parents[3]
fx = json.loads((ROOT / "tests/fakengp/data/one-domain.json").read_text(encoding="utf-8"))
units = fx["units"]
by_uid = {u["uid"]: u for u in units}
by_kind = Counter(u["kind"] for u in units)
print(f"units={len(units)} kinds={len(fx['kinds'])} profiles={len(fx['profiles'])} versions={sorted({u.get('version') for u in units})}")
print("виды: " + ", ".join(f"{k}={v}" for k, v in sorted(by_kind.items())))
print(f"domains={by_kind['domain']} domain uid={next(u['uid'] for u in units if u['kind'] == 'domain')}")
users = fx["access"]["users"]
me_user = next(u for u in users if u["id"] == fx["me"]["userId"])
print(f"me={fx['me']['userId']} login={me_user['login']} timezone={fx['timezone']}")
print(f"access: users={len(users)} enabled={sum(bool(u.get('enabled')) for u in users)} roles={len(fx['access']['roles'])} groups={len(fx['access']['groups'])}")
others = [u["login"] for u in users if u.get("enabled") and u["id"] != fx["me"]["userId"]]
print(f"другие включённые логины={len(others)}; первые={others[:5]}")
print(f"reference: operations={len(fx['reference']['capabilities']['operations'])} features={len(fx['reference']['capabilities']['features'])}; stand keys={sorted(fx.get('stand', {}))}")

servers = [u for u in units if u["kind"] == "server"]
cams = [u for u in units if u["kind"] == "camera"]
def allocated(s): return s.get("properties", {}).get("allocated") is not False
def online(s): return (s.get("status") or {}).get("link") == "online"
def sid(c): return c.get("properties", {}).get("serverId")
def observed(u): return (u.get("status") or {}).get("observed") or {}
print(f"servers={len(servers)} allocated={sum(allocated(s) for s in servers)} free={sum(not allocated(s) for s in servers)} online={sum(online(s) for s in servers)} offline={sum(not online(s) for s in servers)}")
print(f"cameras={len(cams)} со serverId={sum(bool(sid(c)) for c in cams)} на offline allocated={sum(bool(sid(c)) and not online(by_uid[sid(c)]) and allocated(by_uid[sid(c)]) for c in cams if sid(c) in by_uid)}")
print(f"camera enabled=false={sum(c.get('properties', {}).get('enabled') is False for c in cams)} licenseExceeded={sum(observed(c).get('licenseExceeded') is True for c in cams)}")
print("распределение камер по allocated servers: " + ", ".join(f"{s['name']}={sum(sid(c) == s['uid'] for c in cams)}" for s in servers if allocated(s)))

folders = [u for u in units if u["kind"] == "folder"]
members = {f["uid"]: [u["uid"] for u in units if f["uid"] in (u.get("folders") or [])] for f in folders}
print(f"folders={len(folders)} root={sum(f.get('parentId') is None for f in folders)} nested={sum(f.get('parentId') is not None for f in folders)} memberships={sum(map(len, members.values()))}")
print("folders >2 devices: " + ", ".join(f"{f['name']}={len(members[f['uid']])}" for f in folders if len(members[f['uid']]) > 2))
main = next(u for u in cams if u["name"] == "Главный вход")
children = [u for u in units if u.get("parentId") == main["uid"]]
print(f"Главный вход: uid={main['uid']} identifier={main.get('properties', {}).get('identifier')} server={by_uid[sid(main)]['name']} children={dict(Counter(u['kind'] for u in children))} folders={len(main.get('folders') or [])}")
print(f"otherFolder вне Главного входа={sum(f['domainId'] == main['domainId'] and main['uid'] not in members[f['uid']] for f in folders)}")
print(f"камера только с потоками={sum(any(x.get('parentId') == c['uid'] for x in units) and all(x['kind'] == 'stream' for x in units if x.get('parentId') == c['uid']) for c in cams)}")
unknown = [u for u in units if u.get("parentId") in {c['uid'] for c in cams} and u["kind"] not in {"camera", "stream", "det", "mic", "spk", "storage"}]
print(f"незнакомые дочерние строки камер={len(unknown)}")

archives = [u for u in units if u["kind"].startswith("archive.")]
volumes = [u for u in units if u["kind"] == "volume"]
print("archives: " + ", ".join(f"{k}={v}" for k, v in sorted(Counter(u["kind"] for u in archives).items())) + f"; volumes={len(volumes)}")
for s in servers:
    disks = observed(s).get("disks") or []
    used = {v.get("properties", {}).get("disk") for v in volumes if by_uid.get(v.get("parentId"), {}).get("parentId") == s["uid"] and by_uid.get(v.get("parentId"), {}).get("kind") == "archive.local"}
    free = [d.get("disk") for d in disks if not d.get("system") and d.get("disk") not in used]
    if allocated(s) and online(s) and len(free) >= 3:
        print(f"storage server={s['name']} uid={s['uid']} freeNonSystem={len(free)} disks={free}")
print(f"камера на offline server: " + ", ".join(c["name"] for c in cams if sid(c) in by_uid and allocated(by_uid[sid(c)]) and not online(by_uid[sid(c)])))
print(f"unallocated: " + ", ".join(s["name"] for s in servers if not allocated(s)))
