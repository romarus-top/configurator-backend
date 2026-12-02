#!/usr/bin/env python3
"""Показ этапа 2.1 через HTTP на поддельном NGP (tests/demo/2.1.md, раздел 3).

Нужен стенд make run2: экземпляры А (18081), Б (18082), управление подделки 21110.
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
from pathlib import Path

A = "http://127.0.0.1:18081"
B = "http://127.0.0.1:18082"
CONTROL = "http://127.0.0.1:21110"
FIXTURE = Path(__file__).resolve().parents[3] / "tests/fakengp/data/one-domain.json"

# Набор one-domain, те же uid, что в tests/scenarios/archive_test.go.
REC = "30000041-0000-4000-8000-000000000000"       # камера «always» в хранилище ARCHIVE
PTZ = "30000013-0000-4000-8000-000000000000"       # «Главный вход», поворотная
SECOND = "30000038-0000-4000-8000-000000000000"    # второй канал регистратора при stand.channels
ARCHIVE = "50000001-0000-4000-8000-000000000000"
NETWORK = "50000012-0000-4000-8000-000000000000"
SERVER = "20000001-0000-4000-8000-000000000000"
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


def reset(body=None):
    body = {"fixture": "one-domain", "freezeClock": False, **(body or {})}
    code, out, ms = call(A, "POST", "/test/reset", body)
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
    code, out, ms = patch(A, REC, {
        "archiveId": NETWORK, "recordMode": "always", "preRecordSec": 9, "retentionDays": 20,
        "extraArchives": [{"archiveId": ARCHIVE, "recordMode": "always", "stream": "main"}]})
    print(f"PATCH на А → {code} за {ms:.0f} мс; {rec_text(out)}")
    t = wait("Б видит запись", lambda: unit(B, REC)["properties"]["archiveId"] == NETWORK)
    print(f"на Б то же через {t:.2f} с")
    rev = ok(call(B, "POST", f"/operations/{last_op(B, REC)['id']}/revert"), 200, 202)
    while rev["state"] != "done":
        time.sleep(0.1)
        rev = ok(call(B, "GET", "/operations/" + rev["id"]), 200)
    wait("откат на А", lambda: unit(A, REC)["properties"]["archiveId"] == ARCHIVE)
    print(f"«Отменить» на Б → ok={rev.get('ok')}; на А {rec_text(unit(A, REC))}")
    for mode in ("none", "always"):
        code, out, ms = patch(A, REC, {"recordMode": mode})
        print(f"режим {mode} → {code} за {ms:.0f} мс, recordMode={out['properties']['recordMode']}")


def edge():
    print("\n== 2. Встроенное хранилище: забор на все каналы ==")
    doc = json.loads(FIXTURE.read_text(encoding="utf-8"))
    count = 0
    for u in doc["units"]:
        if u["kind"] != "camera" or count == 2:
            continue
        count += 1
        u["properties"].update(vendor="Virtual", model="Virtual", serverId=SERVER, archiveId=ARCHIVE, recordMode="always")
        u["properties"].pop("extraArchives", None)
        u["status"]["link"] = "online"
    print("сброс с двумя каналами на регистраторе Virtual →",
          reset({"fixturePatch": {"units": doc["units"], "stand": {"channels": 2}}}))
    storage = listing(A, kind="storage")[0]["uid"]
    modes = lambda base: {u[:8]: unit(base, u)["properties"]["recordMode"] for u in (PTZ, SECOND)}
    print(f"до: replication={unit(A, storage)['properties'].get('replication')}, режимы {modes(A)}")
    code, _, ms = patch(A, storage, {"replication": {"mode": "all"}})
    wait("Б видит забор", lambda: set(modes(B).values()) == {"replica"})
    print(f"mode: all → {code} за {ms:.0f} мс; режимы на Б {modes(B)}")
    code, out, _ = patch(B, storage, {"replication": {"mode": "all", "excludedCameras": [SECOND]}})
    if code == 200:
        wait("исключение", lambda: unit(A, SECOND)["properties"]["recordMode"] == "always")
        print(f"исключить камеру {SECOND[:8]}… → {code}; режимы на А {modes(A)}")
    else:
        print(f"исключить камеру {SECOND[:8]}… → {code} {out.get('code')} {out.get('field')}")
    code, _, ms = patch(B, storage, {"replication": {"mode": "off"}})
    wait("прежние режимы", lambda: set(modes(A).values()) == {"always"})
    print(f"mode: off на Б → {code} за {ms:.0f} мс; режимы на А {modes(A)}")


def timeline():
    print("\n== 3. Шкала, дни с записью, отметки ==")
    print("сброс →", reset())
    to = datetime.now(timezone.utc).replace(minute=0, second=0, microsecond=0)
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
    at = to - timedelta(hours=5)
    for body in ({"note": "Показ: момент", "occurred": iso(at)},
                 {"note": "Показ: отрезок", "occurred": iso(at), "type": "span", "to": iso(at + timedelta(minutes=10))}):
        code, out, _ = call(A, "POST", f"/units/{REC}/bookmarks", body)
        print(f"отметка «{body['note']}» → {code} type={out.get('type')} {out.get('code') or ''}".rstrip())
    marks = lambda: ok(call(B, "GET", f"/units/{REC}/bookmarks?" + urllib.parse.urlencode({"from": day["from"], "to": day["to"]})), 200)["items"]
    wait("отметки на Б", lambda: len(marks()) >= 2)
    print("на Б отметок:", sorted(m["note"] for m in marks()))


def fetch():
    print("\n== 4. «Закрепить» период: квота 7 суток ==")
    ok(patch(A, REC, {"archiveId": NETWORK, "recordMode": "replica", "replicaFrom": ARCHIVE,
                      "extraArchives": [{"archiveId": ARCHIVE, "recordMode": "always", "stream": "main"}]}), 200)
    wait("Б видит реплику", lambda: unit(B, REC)["properties"]["recordMode"] == "replica")
    for base, label, start in ((A, "А", 1), (B, "Б", 11)):
        body = {"archiveId": NETWORK, "from": f"2026-10-{start:02d}T00:00:00Z", "to": f"2026-10-{start + 5:02d}T00:00:00Z"}
        code, out, ms = call(base, "POST", f"/units/{REC}/archive-fetch", body)
        print(f"5 суток на {label} → {code} за {ms:.0f} мс: accepted={out['accepted']}, "
              f"refused={[r['reason'] for r in out['refused']]}")


def export_job(base, jid):
    return ok(call(base, "GET", "/exports/" + jid), 200)


def export():
    print("\n== 5. Выгрузка двух камер с паролем ==")
    grid = datetime.fromtimestamp(time.time() // 14400 * 14400, timezone.utc) - timedelta(hours=3, minutes=30)
    cams = [{"uid": REC}, {"uid": PTZ}]
    body = {"mode": "video", "cameras": cams, "format": "mkv", "singleFile": False, "password": secrets.token_hex(8),
            "periods": [{"from": iso(grid), "to": iso(grid + timedelta(hours=1))}]}
    ok(call(CONTROL, "POST", "/control/export-delay", {"ms": 1500}), 204)
    code, job, ms = call(A, "POST", "/exports", {**body, "idempotencyKey": key("exp")})
    print(f"POST /exports на А → {code} за {ms:.0f} мс: state={job['state']}, частей {len(job['parts'])}")
    wait("выгрузка готова", lambda: export_job(B, job["id"])["state"] not in ("queued", "running"), 30)
    done = export_job(B, job["id"])
    print(f"на Б: state={done['state']}, части {[p['state'] for p in done['parts']]}, файлы "
          f"{[(f['mediaType'], f['sizeBytes']) for f in done['files']]}")
    f = done["files"][0]
    link = ok(call(A, "POST", f"/exports/{job['id']}/files/{f['id']}/link"), 200)
    query = urllib.parse.parse_qs(urllib.parse.urlparse(link["url"]).query)
    token = (query.get("t") or query.get("token"))[0]
    expires = int(datetime.fromisoformat(link["expiresAt"].replace("Z", "+00:00")).timestamp())
    path = f"/exports/{job['id']}/files/{f['id']}/content?" + urllib.parse.urlencode({"expires": expires, "token": token})
    code, data, hdr = call(B, "GET", path, raw=True)
    print(f"ссылка с А, скачивание с Б → {code}: {len(data)} байт, начало {data[:2]!r}, "
          f"{hdr['Content-Disposition'].split(';')[0]}")
    ok(call(CONTROL, "POST", "/control/export-delay", {"ms": 600000}), 204)
    job = ok(call(A, "POST", "/exports", {**body, "idempotencyKey": key("cancel")}), 202)
    wait("выгрузка идёт", lambda: export_job(B, job["id"])["state"] == "running")
    code, out, _ = call(B, "POST", f"/exports/{job['id']}/cancel")
    print(f"отмена на Б → {code}: state={out['state']}, части {[p['state'] for p in out['parts']]}")
    ok(call(CONTROL, "POST", "/control/export-delay", {"ms": 0}), 204)
    code, out, _ = call(A, "POST", f"/exports/{job['id']}/retry-failed", {"password": body["password"]})
    if code not in (200, 201, 202):
        print(f"«Повторить неудачные» → {code} {out.get('code')}")
        return
    wait("повтор готов", lambda: export_job(A, out["id"])["state"] not in ("queued", "running"), 30)
    again = export_job(A, out["id"])
    print(f"«Повторить неудачные» → {code}: retryOf верный: {again.get('retryOf') == job['id']}, state={again['state']}, "
          f"части {[p['state'] for p in again['parts']]}")


def ptz():
    print("\n== 6. PTZ ==")
    tele = lambda: ok(call(CONTROL, "GET", "/control/telemetry"), 200)
    moving = lambda: any(m["pan"] or m["tilt"] for m in (tele().get("moves") or {}).values())
    code, _, ms = call(A, "PUT", f"/units/{PTZ}/ptz", {"pan": 0.4, "tilt": -0.2, "ttlSec": 2})
    print(f"PUT ptz ttlSec=2 на А → {code} за {ms:.0f} мс; движется: {moving()}")
    t = wait("остановка", lambda: not moving() and not tele()["sessions"])
    print(f"без продления остановилась через {t:.1f} с, сессий NGP нет")
    for label, method, body in (("запомнить", "PUT", {}), ("подписать", "PUT", {"name": "Ворота"}), ("удалить", "DELETE", None)):
        hdr = {"If-Match": f'"{unit(A, PTZ)["version"]}"'}
        code, out, _ = call(A, method, f"/units/{PTZ}/presets/7", body, hdr)
        rows = [p for p in unit(A, PTZ)["properties"].get("presets") or [] if p["n"] == 7]
        err = f" {out.get('code')}" if code >= 400 else ""
        print(f"пресет 7: {label} → {code}{err}; в карточке {rows}")


def pos():
    print("\n== 7. Касса ==")
    source = listing(A, kind="eventsrc")[0]
    # Точка журнала кассы — tests/fakengp/pos_source.go.
    access = f"hosts/{SERVER}/DeviceIpint.990001/SourceEndpoint.textEvent:0"
    for text in ("ЧЕК №1", "Молоко 89,00", "ИТОГ 89,00"):
        ok(call(CONTROL, "POST", "/control/text-event", {"source": access, "text": text}), 200, 204)
    code, out, ms = call(B, "GET", f"/units/{source['uid']}/pos/raw?limit=200")
    print(f"pos/raw «{source['name']}» на Б → {code} за {ms:.0f} мс: {[i.get('text') for i in out['items']]}")


def volumes():
    print("\n== 8. Тома ==")
    folder = "O:\\demo21"
    row = {"kind": "archive.local", "parentId": SERVER, "name": "Хранилище показа 2.1",
           "properties": {"storage": "block", "encrypted": False, "retentionDays": 14, "provider": None},
           "children": [{"kind": "volume", "name": "O:", "properties":
                         {"disk": "O:", "sizeBytes": GIB, "mode": "file", "dir": folder, "file": "demo.afs"}}]}
    create = lambda base, r: ok(call(base, "POST", "/units", {"idempotencyKey": key("vol"), "items": [r]}), 200)["done"][0]["units"]
    find = lambda: ok(call(B, "POST", "/kinds/archive.local/actions/findVolumes",
                           {"params": {"serverId": SERVER, "path": folder}}), 200)["result"]["items"]
    made = create(A, row)
    wait("том на Б", lambda: call(B, "GET", "/units/" + made[1]["uid"])[0] == 200)
    print(f"хранилище создано на А; findVolumes на Б, пока том подключён: {len(find())}")
    s = unit(A, made[0]["uid"])
    code = call(A, "DELETE", f"/units/{s['uid']}?keepFiles=true", headers={"If-Match": f'"{s["version"]}"'})[0]
    wait("том найден", lambda: len(find()) == 1)
    found = find()[0]
    print(f"DELETE ?keepFiles=true → {code}; findVolumes на Б: файл {found['file']}, {found['sizeBytes']} байт")
    row["children"][0]["properties"].update(sizeBytes=found["sizeBytes"], attachExisting=True)
    again = create(B, row)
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


if __name__ == "__main__":
    main()
