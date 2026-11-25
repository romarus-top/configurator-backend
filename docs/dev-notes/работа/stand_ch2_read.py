#!/usr/bin/env python3
"""Разбор снимка волны Ч2 (docs/plans/С-проверки-на-стенде.md): факты по строкам проверок на стенде.

Снимок снимает `go run ./tests/stand/probe -node <узел> -dump .run/ch2` (только чтение NGP).
Скрипт только читает файлы .run/ch2/<узел>.<ключ>.json и печатает факты; значения паролей
не печатает — только есть ли значение и его атрибуты.

    python3 docs/dev-notes/работа/stand_ch2_read.py [.run/ch2]
"""
import glob
import json
import os
import re
import statistics
import sys

DIR = sys.argv[1] if len(sys.argv) > 1 else ".run/ch2"


def load(key, node="Node1"):
    path = os.path.join(DIR, f"{node}.{key}.json")
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def packets(key, node="Node1"):
    return load(key, node).get("packets") or []


def first(key, node="Node1"):
    return packets(key, node)[0]


def walk(units):
    for u in units or []:
        yield u
        yield from walk(u.get("units"))


def props(u):
    return {p["id"]: p for p in u.get("properties", [])}


def value(p):
    for k, v in p.items():
        if k.startswith("value"):
            return v
    return None


def cameras(key, node="Node1"):
    return [c for pk in packets(key, node) for c in pk.get("items", [])]


def ms(key, node):
    return load(key, node)["ms"]


def head(row, text):
    print(f"\n== {row}: {text}")


def main():
    # П0-4, П0-12, П1-13: корень.
    head("П0-4", "ListUnits([]) — корень, домен, узлы; влияние display_mode")
    for node in ("Node1", "Node2"):
        same = first("lu_empty_m0", node) == first("lu_empty_m7", node)
        print(f"{node}: ответ при маске 0 и 7 одинаков: {same}")
    root = first("lu_empty_m0")["units"][0]
    dom = root["units"][0]
    print(f"корень uid={root['uid']} type={root['type']}")
    print(f"домен uid={dom['uid']} displayId={dom['displayId']} displayName={dom.get('displayName')!r} status={dom.get('status')}")
    for n in dom.get("units", []):
        print(f"  узел uid={n['uid']} status={n.get('status')} stripped={n.get('stripped')} детей={len(n.get('units', []))}")
    head("П0-12", "свойство display_name домена")
    print(json.dumps(props(dom).get("display_name"), ensure_ascii=False))

    # П0-13: узел по uid.
    head("П0-13", "ListUnits([hosts/<узел>]) — статус и дети")
    for nn in ("node1", "node2"):
        u = first(f"lu_{nn}_m5")["units"][0]
        kids = u.get("units", [])
        print(f"{u['uid']} status={u.get('status')} детей={len(kids)} типы={sorted({k['type'] for k in kids})}"
              f" все дети stripped={all(k.get('stripped') for k in kids)}")

    # П0-10, П1-17, П1-18: что не найдено.
    head("П0-10 / П1-17 / П1-18", "ответ на несуществующие и особые uid (через Node1 и Node2)")
    for key, what in (("lu_nonexist", "узел, которого нет"), ("lu_nonexist_dev", "устройство, которого нет, на живом узле"),
                      ("lu_node3_m5", "свободный узел Node3"), ("lu_ap", "точка доступа видеоканала")):
        for node in ("Node1", "Node2"):
            r = first(key, node)
            print(f"{node} {what}: units={len(r.get('units', []))} not_found={r.get('notFoundObjects', [])}"
                  f" unreachable={r.get('unreachableObjects', [])} за {ms(key, node):.1f} мс")
    ac = [u for u in walk(first("lu_ch_m5_0")["units"]) if u["type"] == "ArchiveContext"]
    print(f"ArchiveContext под видеоканалом DeviceIpint.1: {len(ac)}")

    # П0-1: символы и стабильность uid.
    head("П0-1", "символы в uid стенда и совпадение uid через два узла")
    uids = set()
    for f in glob.glob(os.path.join(DIR, "*.json")):
        with open(f, encoding="utf-8") as fh:
            text = fh.read()
        uids.update(re.findall(r'"(?:uid|accessPoint|deviceId|streamAcessPoint|storage|binding)": "([^"]+)"', text))
    chars = sorted({ch for u in uids for ch in u if not ch.isalnum()})
    print(f"uid и точек доступа: {len(uids)}; не буквы и не цифры: {chars}")
    print(f"не ASCII: {sorted({ch for u in uids for ch in u if ord(ch) > 127})}")
    for key in ("lu_node1_m5", "lu_node2_m5", "lc_full", "lu_dev1_m5"):
        a = sorted(u["uid"] for u in walk(first(key, "Node1").get("units"))) if key.startswith("lu") else sorted(c["accessPoint"] for c in cameras(key, "Node1"))
        b = sorted(u["uid"] for u in walk(first(key, "Node2").get("units"))) if key.startswith("lu") else sorted(c["accessPoint"] for c in cameras(key, "Node2"))
        print(f"{key}: uid через Node1 и Node2 совпадают: {a == b} ({len(a)})")

    # П1-7, П11-11, П2-1, П1-20: устройство по uid.
    head("П11-11 / П1-7", "устройство по uid с VM_WITH_PROPERTIES: user, password")
    dev = first("lu_dev1_m1")["units"][0]
    dp = props(dev)
    for pid in ("user", "password", "useDefaultAuthentication"):
        p = dp.get(pid)
        if p is None:
            print(f"{pid}: нет")
            continue
        v = value(p)
        shown = f"длина значения {len(v)}" if pid == "password" else repr(v)
        print(f"{pid}: type={p.get('type')} attributes={p.get('attributes')} {shown}")
    kids_props = {k["uid"]: props(k) for k in walk(first("lu_node1_m5")["units"][0].get("units"))}
    print(f"среди детей узла у DeviceIpint.1 свойств: {len(kids_props.get('hosts/Node1/DeviceIpint.1', {}))} {sorted(kids_props.get('hosts/Node1/DeviceIpint.1', {}))}")
    head("П2-1", "видеоканал в ответе на устройство (маска 5)")
    for u in first("lu_dev1_m5")["units"][0].get("units", []):
        print(f"{u['type']} {u['uid']} stripped={u.get('stripped')} свойств={len(u.get('properties', []))} детей={len(u.get('units', []))}")
    head("П1-20", "какие поля и свойства отсутствуют в ответе")
    for u in walk(first("lu_node2_m5")["units"]):
        if u["type"] == "DeviceIpint":
            print(f"{u['uid']} status={u.get('status')} enabled={value(props(u).get('enabled', {})) if 'enabled' in props(u) else 'нет свойства'}")
    for u in walk(first("lu_node1_m5")["units"]):
        if "status" not in u:
            print(f"без поля status: {u['type']} {u['uid']}")
    for c in cameras("lc_full"):
        print(f"ListCameras {c['displayId']}: enabled={c.get('enabled', 'нет поля')} isActivated={c.get('isActivated', 'нет поля')}")

    # П2-2: время канала с диапазонами и без.
    head("П2-2", "ListUnits видеоканала: маска 5 против 7 (с диапазонами), 5 замеров")
    for node in ("Node1", "Node2"):
        a = [ms(f"lu_ch_m5_{i}", node) for i in range(5)]
        b = [ms(f"lu_ch_m7_{i}", node) for i in range(5)]
        print(f"{node}: маска 5 медиана {statistics.median(a):.2f} мс, маска 7 медиана {statistics.median(b):.2f} мс")
    print(f"размер ответа: маска 5 — {len(json.dumps(first('lu_ch_m5_0')))} байт JSON, маска 7 — {len(json.dumps(first('lu_ch_m7_0')))}")

    # Д11-8, С-8: домен целиком.
    head("Д11-8 / С-8", "ListUnitsStream корня и узлов домена (как индекс), 3 замера, малый домен")
    for node in ("Node1", "Node2"):
        r = [ms(f"lus_root_{i}", node) for i in range(3)]
        n = [ms(f"lus_nodes_{i}", node) for i in range(3)]
        units = sum(1 for pk in packets("lus_nodes_0", node) for _ in walk(pk.get("units")))
        print(f"{node}: корень {r} мс; оба узла {n} мс; объектов в ответе узлов {units}")

    # П1-1: группы.
    head("П1-1", "ListGroups(VIEW_MODE_DEFAULT)")
    for g in first("groups_default")["groups"]:
        print(f"группа {g['groupId']} name={g['name']!r} parent={g.get('parent', 'нет')}")

    # П1-2, П1-13, П2-6, П2-7: камеры.
    head("П1-2 / П1-13", "ListCameras FULL: точки доступа, device_id, группы")
    default = "e2f20843-7ce5-d04c-8a4f-826e8b16d39c"
    dev_uids = {u["uid"] for u in walk(first("lu_node1_m5")["units"])} | {u["uid"] for u in walk(first("lu_node2_m5")["units"])}
    for c in cameras("lc_full"):
        print(f"{c['displayId']}: access_point={c['accessPoint']} device_id={c['deviceId']} device_id в ListUnits={c['deviceId'] in dev_uids}"
              f" Default в group_ids={default in c['groupIds']}")
    for f in sorted(glob.glob(os.path.join(DIR, "Node1.lc_group_*.json"))):
        gid = f.split("lc_group_")[1][:-5]
        with open(f, encoding="utf-8") as fh:
            items = [c["displayId"] for pk in json.load(fh)["packets"] for c in pk.get("items", [])]
        print(f"ListCameras(group_ids=[{gid}]): камеры {items}")
    head("П2-6", "video_streams против потоков канала в ListUnits")
    streams_lu = [u for u in walk(first("lu_ch_m5_0")["units"]) if u["type"] == "Streaming"]
    c1 = cameras("lc_full")[0]
    print(f"DeviceIpint.1: Streaming в ListUnits {len(streams_lu)}, video_streams {len(c1.get('videoStreams', []))}")
    for c in cameras("lc_full"):
        print(f"{c['displayId']}: stream_acess_point == access_point: {[s.get('streamAcessPoint') == c['accessPoint'] for s in c.get('videoStreams', [])]}"
              f" displayId потоков {[s.get('displayId') for s in c.get('videoStreams', [])]}")
    head("П2-7", "detectors камеры против детей узла")
    for c in cameras("lc_full"):
        for d in c.get("detectors", []):
            base = d["accessPoint"].rsplit("/", 1)[0]
            print(f"{c['displayId']}: {d['accessPoint']} type={d.get('type')} groups={d.get('groups')}; uid без хвоста {base} среди детей узла: {base in dev_uids}")
    head("П1-15", "привязки архива камер")
    for c in cameras("lc_full"):
        print(f"{c['displayId']}: hasArchiveBindings={c.get('hasArchiveBindings', 'нет поля')} привязки {[(b['storage'], b['archive'].get('storageType')) for b in c.get('archiveBindings', [])]}")

    # П1-3: курсор.
    head("П1-3", "ListCameras page_size=1: пакеты каждой страницы")
    for i in range(20):
        try:
            pk = packets(f"lc_p1_{i:02d}")
        except FileNotFoundError:
            break
        print(f"страница {i}: пакетов {len(pk)}; " + "; ".join(
            f"камер {len(p.get('items', []))} {[c['displayId'] for c in p.get('items', [])]} токен={'да' if p.get('nextPageToken') else 'нет'}" for p in pk))
    print(f"page_size=1000: пакетов {len(packets('lc_full'))}, токен в пакетах: {[bool(p.get('nextPageToken')) for p in packets('lc_full')]}")

    # П11-12: BatchGetCameras через другой узел.
    head("П11-12", "BatchGetCameras по точкам доступа против ListCameras FULL")
    base = {c["accessPoint"]: c for c in cameras("lc_full", "Node1")}
    for node in ("Node1", "Node2"):
        got = {c["accessPoint"]: c for c in cameras("bgc_full", node)}
        diff = {ap: sorted(k for k in set(base[ap]) | set(got.get(ap, {})) if base[ap].get(k) != got.get(ap, {}).get(k)) for ap in base}
        print(f"через {node}: камер {len(got)} из {len(base)}; различающиеся поля {diff}")

    # П1-21, П2-4, П1-14: узлы.
    head("П1-21 / П2-4 / П1-14", "EnumerateNodes")
    en = first("enumerate_nodes")
    print(f"домен name={en['domain']['name']} displayName={en['domain'].get('displayName')!r}")
    for kind in ("nodes", "freeNodes"):
        for n in en.get(kind, []):
            print(f"{kind}: name={n['name']} displayName={n.get('displayName')!r} state={n.get('state')} grpc_endpoints={n.get('grpcEndpoints')}")
    storages = [u["uid"] for nn in ("node1", "node2") for u in walk(first(f"lu_{nn}_m5")["units"]) if u["type"] == "MultimediaStorage"]
    print(f"MultimediaStorage среди детей узлов: {storages}")


if __name__ == "__main__":
    main()
