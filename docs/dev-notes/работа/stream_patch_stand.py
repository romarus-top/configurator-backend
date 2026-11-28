#!/usr/bin/env python3
"""PATCH поля stream камеры бакендом на настоящем NGP (кандидат из передачи после А-24).

ЗАПИСЬ на стенд: камера «SP <время>» модели Virtual several streams на сервере камеры 5 с привязкой
к хранилищу Archive AliceBlue создаётся через бакенд и в конце удаляется.
Запуск — только при поднятых A и B на стенде:
    STAND_CMD="python3 docs/dev-notes/работа/stream_patch_stand.py" scripts/accept-stand.sh

Шаги: создать камеру на A; прочитать её поле stream и потоки; PATCH stream на второй поток (A);
перечитать камеру на A и на B; PATCH stream обратно на первый поток; удалить камеру.
"""
import json
import sys
import time
import urllib.error
import urllib.request

A, B = "http://127.0.0.1:18081", "http://127.0.0.1:18082"


def call(base, method, path, body=None, version=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(base + path, data=data, method=method)
    if body is not None:
        req.add_header("Content-Type", "application/merge-patch+json" if method == "PATCH" else "application/json")
    if version:
        req.add_header("If-Match", f'"{version}"')
    try:
        with urllib.request.urlopen(req, timeout=60) as resp:
            raw, code = resp.read(), resp.status
    except urllib.error.HTTPError as err:
        raw, code = err.read(), err.code
    try:
        parsed = json.loads(raw) if raw else None
    except ValueError:
        parsed = raw.decode(errors="replace")
    return code, parsed


def items(base, query):
    code, page = call(base, "GET", "/units?" + query + "&limit=1000")
    if code != 200:
        sys.exit(f"GET /units?{query}: {code} {page}")
    return page["items"]


def show(label, base, uid):
    code, cam = call(base, "GET", f"/units/{uid}")
    if code != 200:
        print(f"{label}: GET {code} {cam}")
        return None
    props = cam["properties"]
    print(f"{label}: stream={props.get('stream')!r} archiveId={props.get('archiveId')!r} "
          f"preRecordSec={props.get('preRecordSec')!r} retentionDays={props.get('retentionDays')!r} "
          f"recordMode={props.get('recordMode')!r} version={cam['version']}")
    return cam


def main():
    domain = items(A, "kind=domain")[0]["uid"]
    cams = items(A, "kind=camera")
    found = [c for c in cams if c["name"].startswith("Камера 5")]
    if not found:
        sys.exit("камера 5 не найдена: " + ", ".join(repr(c["name"]) for c in cams))
    cam5 = call(A, "GET", f"/units/{found[0]['uid']}")[1]
    archives = items(A, "kind=archive.local")
    found = [a for a in archives if "AliceBlue" in a["name"]]
    if not found:
        sys.exit("AliceBlue не найдено: " + ", ".join(repr(a["name"]) for a in archives))
    alice = found[0]
    tag = time.strftime("%H%M%S")
    body = {"items": [{"kind": "camera", "name": f"SP {tag}", "domainId": domain, "properties": {
        "identifier": f"9{tag[-3:]}", "archiveId": alice["uid"], "ip": "127.0.0.1", "port": 80,
        "vendor": "Virtual", "model": "Virtual several streams", "serverId": cam5["properties"]["serverId"],
        "login": "root"}}]}
    code, created = call(A, "POST", "/units", body)
    print(f"POST камеры: {code}")
    if code != 200 or created.get("failed"):
        sys.exit(f"камера не создана: {json.dumps(created, ensure_ascii=False)}")
    uid = created["done"][0]["units"][0]["uid"]
    print(f"камера {uid}")
    failures = []
    try:
        time.sleep(2)
        cam = show("до правки, A", A, uid)
        streams = sorted(items(A, f"kind=stream&parentId={uid}"), key=lambda s: s.get("order", 0))
        for s in streams:
            print(f"  поток {s['uid']} name={s['name']!r} streamId={s['properties'].get('streamId')!r} "
                  f"res={s['properties'].get('res')!r}")
        if len(streams) < 2:
            sys.exit("у камеры меньше двух потоков")
        first, second = (s["properties"]["streamId"] for s in streams[:2])
        for label, value in (("на второй поток", second), ("обратно на первый", first)):
            code, resp = call(A, "PATCH", f"/units/{uid}", {"properties": {"stream": value}}, cam["version"])
            print(f"PATCH stream {label} ({value!r}): {code} "
                  f"{json.dumps(resp, ensure_ascii=False)[:400] if code != 200 else 'stream=' + repr(resp['properties'].get('stream'))}")
            if code != 200:
                failures.append(f"PATCH {label}: {code}")
            time.sleep(2)
            cam = show(f"после правки {label}, A", A, uid)
            other = show(f"после правки {label}, B", B, uid)
            if other and other["properties"].get("stream") != value:
                failures.append(f"B после правки {label}: stream={other['properties'].get('stream')!r}, ждали {value!r}")
            if cam is None:
                break
        # Сверка полей привязки после СП-1: правка preRecordSec и retentionDays, чтение на A и B.
        if cam is not None:
            patch = {"preRecordSec": 7, "retentionDays": 3}
            code, resp = call(A, "PATCH", f"/units/{uid}", {"properties": patch}, cam["version"])
            print(f"PATCH {patch}: {code} {json.dumps(resp, ensure_ascii=False)[:400] if code != 200 else ''}")
            time.sleep(2)
            cam = show("после правки привязки, A", A, uid)
            other = show("после правки привязки, B", B, uid)
            # Правка preRecordSec и retentionDays вне среза (К-18): 422 NOT_SUPPORTED — ожидаемо, не отказ пробы.
            for name, value in (patch.items() if code == 200 else ()):
                for side, unit in (("A", cam), ("B", other)):
                    if unit and unit["properties"].get(name) != value:
                        failures.append(f"{side}: {name}={unit['properties'].get(name)!r}, ждали {value!r}")
    finally:
        code, cam = call(A, "GET", f"/units/{uid}")
        if code == 200:
            dcode, dbody = call(A, "DELETE", f"/units/{uid}", version=cam["version"])
            print(f"DELETE камеры: {dcode} {dbody if dcode != 204 else ''}")
    for line in failures:
        print("ОТКАЗ", line)
    sys.exit(1 if failures else 0)


if __name__ == "__main__":
    main()
