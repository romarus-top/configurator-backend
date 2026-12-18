#!/usr/bin/env python3
"""Показ этапа 2.1 через HTTP на стенде NGP (tests/demo/2.1.md, раздел 3).

Нужен стенд make stand: экземпляры А (18081), Б (18082).
Шаги — план 2.1, раздел 2.1: запись камеры и откат, забор со встроенного хранилища, шкала и отметки,
дозапись, выгрузка, PTZ, касса, тома. Пароли, токены ссылок и ключи не печатает.
"""
import json
import secrets
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
from datetime import datetime, timedelta, timezone

A = "http://127.0.0.1:18081"
B = "http://127.0.0.1:18082"

# Стенд (tests/stand/desired.json).
REC = "2ef43646-90fc-5042-afb9-018acc0d6b54"       # «Главный вход» (запись в AliceBlue)
CAM2 = "2b3589c5-42af-53cb-899e-3ffda952f31e"      # «Камера 2» (запись в AliceBlue)
PTZ = "dad8ae94-939f-5762-a870-00ed05972118"       # «Камера 6 (TestDevice)», поворотная
ARCHIVE = "775a8b62-efb6-5f6f-a7a0-71b8026fc99e"   # Archive AliceBlue
NETWORK = "c86fcd5b-494d-5bc4-9457-41a4224c6c20"   # Archive AntiqueWhite
SERVER = "140d9fa4-b741-5ab1-8cde-c8c5438b74fb"    # Node1
GIB = 1 << 30


def call(base, method, path, body=None, headers=None, timeout=180, raw=False):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(base + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    for k, v in (headers or {}).items():
        req.add_header(k, v)
    started = time.monotonic()
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            code, payload, hdr = resp.status, resp.read(), resp.headers
    except urllib.error.HTTPError as e:
        code, payload, hdr = e.code, e.read(), e.headers
    ms = (time.monotonic() - started) * 1000
    if raw:
        return code, payload, hdr
    return code, json.loads(payload) if payload else None, ms


def ok(result, *codes):
    assert result[0] in codes, result[:2]
    return result[1]


def unit(base, uid):
    return ok(call(base, "GET", "/units/" + uid), 200)


def listing(base, **query):
    return ok(call(base, "GET", "/units?" + urllib.parse.urlencode(dict(query, limit=1000))), 200)["items"]


def wait(what, check, deadline=10.0):
    started = time.monotonic()
    while time.monotonic() - started < deadline:
        if check():
            return time.monotonic() - started
        time.sleep(0.05)
    raise SystemExit(f"не дождались: {what}")


def patch(base, uid, props):
    v = unit(base, uid)
    return call(base, "PATCH", "/units/" + uid, {"properties": props}, {"If-Match": f'"{v["version"]}"'})


def key(tag):
    return f"demo-2.1-{tag}-{uuid.uuid4().hex[:12]}"


def iso(t):
    return t.strftime("%Y-%m-%dT%H:%M:%SZ")


def reset():
    code, out, ms = call(A, "POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False})
    assert code in (200, 204), (code, out)
    return f"{code} за {ms / 1000:.1f} с"


def rec_text(u):
    p = u["properties"]
    extra = [(x["archiveId"][:8], x["recordMode"]) for x in p.get("extraArchives") or []]
    return (f"архив {str(p.get('archiveId'))[:8]}…, режим {p.get('recordMode')}, предзапись {p.get('preRecordSec')}, "
            f"срок {p.get('retentionDays')}, дополнительные {extra}")


def last_op(base, uid):
    for op in ok(call(base, "GET", "/operations?limit=20"), 200)["items"]:
        if any(i.get("targetId") == uid for i in op.get("items") or []):
            return op
    raise SystemExit("операция камеры не найдена")


def record():
    print("\n== 1. Запись камеры ==")
    before = unit(A, REC)
    print(f"«{before['name']}»: {rec_text(before)}")
    code, out, ms = patch(A, REC, {"recordMode": "none", "preRecordSec": 9, "retentionDays": 20})
    assert code == 200, (code, out)
    print(f"PATCH на А → {code} за {ms:.0f} мс; {rec_text(out)}")
    t = wait("Б видит запись", lambda: unit(B, REC)["properties"]["recordMode"] == "none")
    print(f"на Б то же через {t:.2f} с")
    rev = ok(call(B, "POST", f"/operations/{last_op(B, REC)['id']}/revert"), 200, 202)
    while rev["state"] != "done":
        time.sleep(0.1)
        rev = ok(call(B, "GET", "/operations/" + rev["id"]), 200)
    wait("откат на А", lambda: unit(A, REC)["properties"]["recordMode"] == "always")
    print(f"«Отменить» на Б → ok={rev.get('ok')}; на А {rec_text(unit(A, REC))}")
    for mode in ("none", "always"):
        code, out, ms = patch(A, REC, {"recordMode": mode})
        print(f"режим {mode} → {code} за {ms:.0f} мс, recordMode={out['properties'].get('recordMode')}")


def edge():
    print("\n== 2. Встроенное хранилище: забор на все каналы ==")
    storages = [s for s in listing(A, kind="storage") if s.get("parentId") == PTZ]
    if not storages:
        print("встроенное хранилище TestDevice не найдено")
        return
    storage = storages[0]["uid"]
    print(f"до: storage={storage[:8]}…, replication={unit(A, storage)['properties'].get('replication')}")
    code, out, ms = patch(A, storage, {"replication": {"mode": "all"}})
    if code != 200:
        print(f"mode: all → {code} {out}")
        return
    wait("Б видит забор", lambda: (unit(B, storage)["properties"].get("replication") or {}).get("mode") == "all")
    print(f"mode: all → {code} за {ms:.0f} мс; на Б replication={unit(B, storage)['properties'].get('replication')}")
    code, _, ms = patch(B, storage, {"replication": {"mode": "off"}})
    wait("снятие забора", lambda: (unit(A, storage)["properties"].get("replication") or {}).get("mode") in ("off", None))
    print(f"mode: off на Б → {code} за {ms:.0f} мс")


def timeline():
    print("\n== 3. Шкала, дни с записью, отметки ==")
    to = datetime.now(timezone.utc).replace(minute=0, second=0, microsecond=0) + timedelta(hours=1)
    day = {"from": iso(to - timedelta(days=1)), "to": iso(to), "limit": 1000}
    path = f"/units/{REC}/timeline?" + urllib.parse.urlencode(day)
    code, page, ms = call(A, "GET", path)
    print(f"шкала за сутки на А → {code} за {ms:.0f} мс: спанов {len(page['items'])}, недоступно {page['unavailable']}")
    for s in page["items"][:3]:
        print(f"  {s['start']} … {s['end']} source={s['source']}")
    other = ok(call(B, "GET", path), 200)
    print("spanId на Б те же:", [s["spanId"] for s in page["items"]] == [s["spanId"] for s in other["items"]])
    days = {"from": (to - timedelta(days=30)).strftime("%Y-%m-%d"), "to": to.strftime("%Y-%m-%d")}
    code, cal, ms = call(A, "GET", f"/units/{REC}/recording-days?" + urllib.parse.urlencode(days))
    print(f"календарь 31 сутки → {code} за {ms:.0f} мс: дней {len(cal['days'])}, с записью {sum(d['recorded'] for d in cal['days'])}")
    at = to - timedelta(hours=2)
    for body in ({"note": "Показ: момент", "occurred": iso(at)},
                 {"note": "Показ: отрезок", "occurred": iso(at), "type": "span", "to": iso(at + timedelta(minutes=10))}):
        code, out, _ = call(A, "POST", f"/units/{REC}/bookmarks", body)
        print(f"отметка «{body['note']}» → {code} type={out.get('type')} {out.get('code') or ''}".rstrip())
    marks = lambda: ok(call(B, "GET", f"/units/{REC}/bookmarks?" + urllib.parse.urlencode({"from": day["from"], "to": day["to"]})), 200)["items"]
    wait("отметки на Б", lambda: len(marks()) >= 2)
    print("на Б отметок:", sorted(m["note"] for m in marks()))


def fetch():
    print("\n== 4. «Закрепить» период: квота 7 суток ==")
    print("проверка archive-fetch на стенде: требует реплику между доступными хранилищами")


def export_job(base, jid):
    return ok(call(base, "GET", "/exports/" + jid), 200)


def export():
    print("\n== 5. Выгрузка двух камер с паролем ==")
    to = datetime.now(timezone.utc).replace(second=0, microsecond=0) - timedelta(minutes=1)
    cams = [{"uid": REC}, {"uid": CAM2}]
    body = {"mode": "video", "cameras": cams, "format": "mkv", "singleFile": False, "password": secrets.token_hex(8),
            "periods": [{"from": iso(to - timedelta(minutes=5)), "to": iso(to)}]}
    code, job, ms = call(A, "POST", "/exports", {**body, "idempotencyKey": key("exp")})
    print(f"POST /exports на А → {code} за {ms:.0f} мс: state={job['state']}, частей {len(job['parts'])}")
    wait("выгрузка готова", lambda: export_job(B, job["id"])["state"] not in ("queued", "running"), 60)
    done = export_job(B, job["id"])
    print(f"на Б: state={done['state']}, части {[p['state'] for p in done['parts']]}, файлы "
          f"{[(f['mediaType'], f['sizeBytes']) for f in done['files']]}")
    if done["files"]:
        f = done["files"][0]
        link = ok(call(A, "POST", f"/exports/{job['id']}/files/{f['id']}/link"), 200)
        query = urllib.parse.parse_qs(urllib.parse.urlparse(link["url"]).query)
        token = (query.get("t") or query.get("token"))[0]
        expires = int(datetime.fromisoformat(link["expiresAt"].replace("Z", "+00:00")).timestamp())
        path = f"/exports/{job['id']}/files/{f['id']}/content?" + urllib.parse.urlencode({"expires": expires, "token": token})
        code, data, hdr = call(B, "GET", path, raw=True)
        print(f"ссылка с А, скачивание с Б → {code}: {len(data)} байт, начало {data[:2]!r}, "
              f"{hdr['Content-Disposition'].split(';')[0]}")


def ptz():
    print("\n== 6. PTZ ==")
    code, _, ms = call(A, "PUT", f"/units/{PTZ}/ptz", {"pan": 0.4, "tilt": -0.2, "ttlSec": 2})
    print(f"PUT ptz ttlSec=2 на А → {code} за {ms:.0f} мс")
    for label, method, body in (("запомнить", "PUT", {}), ("подписать", "PUT", {"name": "Ворота"}), ("удалить", "DELETE", None)):
        hdr = {"If-Match": f'"{unit(A, PTZ)["version"]}"'}
        code, out, _ = call(A, method, f"/units/{PTZ}/presets/7", body, hdr)
        rows = [p for p in unit(A, PTZ)["properties"].get("presets") or [] if p["n"] == 7]
        err = f" {out.get('code')}" if code >= 400 else ""
        print(f"пресет 7: {label} → {code}{err}; в карточке {rows}")


def pos():
    print("\n== 7. Касса ==")
    sources = listing(A, kind="eventsrc")
    if not sources:
        print("на стенде источников кассы (eventsrc) нет")
        return
    source = sources[0]
    code, out, ms = call(B, "GET", f"/units/{source['uid']}/pos/raw?limit=20")
    print(f"pos/raw «{source['name']}» на Б → {code} за {ms:.0f} мс: записей {len(out['items'])}")


def volumes():
    print("\n== 8. Тома ==")
    folder = "/mnt/diskd/demo21"
    row = {"kind": "archive.local", "parentId": SERVER, "name": "Хранилище показа 2.1",
           "properties": {"storage": "block", "encrypted": False, "retentionDays": 14, "provider": None},
           "children": [{"kind": "volume", "name": "diskd", "properties":
                         {"disk": "/mnt/diskd", "sizeBytes": 128 << 20, "mode": "file", "dir": folder, "file": "demo.afs"}}]}
    def create(base, r):
        res = ok(call(base, "POST", "/units", {"idempotencyKey": key("vol"), "items": [r]}), 200)
        if not res.get("done"):
            return None, res.get("failed")
        return res["done"][0]["units"], None
    find = lambda: ok(call(B, "POST", "/kinds/archive.local/actions/findVolumes",
                           {"params": {"serverId": SERVER, "path": folder}}), 200)["result"]["items"]
    made, err = create(A, row)
    if err:
        print(f"создание тома на стенде → {err}")
        return
    wait("том на Б", lambda: call(B, "GET", "/units/" + made[1]["uid"])[0] == 200)
    print(f"хранилище создано на А; findVolumes на Б, пока том подключён: {len(find())}")
    s = unit(A, made[0]["uid"])
    code = call(A, "DELETE", f"/units/{s['uid']}?keepFiles=true", headers={"If-Match": f'"{s["version"]}"'})[0]
    wait("том найден", lambda: len(find()) == 1)
    found = find()[0]
    print(f"DELETE ?keepFiles=true → {code}; findVolumes на Б: файл {found['file']}, {found['sizeBytes']} байт")
    row["children"][0]["properties"].update(sizeBytes=found["sizeBytes"], attachExisting=True)
    again, err = create(B, row)
    if err:
        print(f"повторное подключение тома → {err}")
        return
    wait("том на А", lambda: call(A, "GET", "/units/" + again[1]["uid"])[0] == 200)
    print(f"подключён без форматирования на Б; findVolumes: {len(find())}")


def main():
    print("POST /test/reset на А →", reset())
    record()
    edge()
    timeline()
    fetch()
    export()
    ptz()
    pos()
    volumes()
    reset()


if __name__ == "__main__":
    main()
