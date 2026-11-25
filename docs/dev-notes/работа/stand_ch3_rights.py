#!/usr/bin/env python3
"""Разбор волны Ч3 (docs/plans/С-проверки-на-стенде.md): права узкой учётки u1 как есть.

Снимки снимают (только чтение NGP):
    go run ./tests/stand/probe -node Node1 -perms                 # права, печать в консоль
    go run ./tests/stand/probe -node Node1 -dump .run/ch3            # администратор → Node1.*
    go run ./tests/stand/probe -node Node1 -as narrow -dump .run/ch3 # u1 → Node1.u1.*
Скрипт читает .run/ch3/<учётка>.<ключ>.json и печатает факты по строкам Ч3. Значения свойств
и паролей не печатает — только типы, uid, число свойств и детей.

    python3 docs/dev-notes/работа/stand_ch3_rights.py [.run/ch3]
"""
import json
import os
import sys

DIR = sys.argv[1] if len(sys.argv) > 1 else ".run/ch3"
ADMIN, NARROW = "Node1", "Node1.u1"


def load(key, who):
    with open(os.path.join(DIR, f"{who}.{key}.json"), encoding="utf-8") as f:
        return json.load(f)


def packets(key, who):
    return load(key, who).get("packets") or []


def walk(units):
    for u in units or []:
        yield u
        yield from walk(u.get("units"))


def units(key, who):
    return [u for p in packets(key, who) for u in walk(p.get("units"))]


def lists(key, who, field):
    return [x for p in packets(key, who) for x in p.get(field) or []]


def brief(u):
    return (f"{u['type']} {u['uid']} stripped={bool(u.get('stripped'))} свойств={len(u.get('properties') or [])} "
            f"детей={len(u.get('units') or [])} config_name={u.get('configName', '')!r} "
            f"config_etag задан={bool(u.get('configEtag'))}")


def reply(key, who, types=None):
    us = [u for u in units(key, who) if types is None or u["type"] in types]
    nf, unr = lists(key, who, "notFoundObjects"), lists(key, who, "unreachableObjects")
    print(f"  {who:9} {key}: объектов={len(us)} not_found={nf} unreachable={unr} за {load(key, who)['ms']} мс")
    for u in us:
        print("    " + brief(u))
    return us


def same(key):
    return packets(key, ADMIN) == packets(key, NARROW)


def by_ap(items):
    return {c["accessPoint"]: c for c in items}


def main():
    top = ("Node", "DeviceIpint", "MultimediaStorage", "EmbeddedStorage", "VideoChannel", "AVDetector")

    print("== П0-10 (остаток), П-БД-15: устройство и канал по uid без FEATURE_ACCESS_DEVICES_SETUP")
    for key in ("lu_dev1_m5", "lus_dev1", "lu_ch_m5_0"):
        for who in (ADMIN, NARROW):
            reply(key, who, top)

    print("\n== П-БД-15: ребёнок узла против верхнего устройства (администратор)")
    child = next(u for u in units("lus_nodes_0", ADMIN) if u["uid"] == "hosts/Node1/DeviceIpint.1")
    full = next(u for u in units("lus_dev1", ADMIN) if u["uid"] == "hosts/Node1/DeviceIpint.1")
    print("  ребёнок:  " + brief(child))
    print("  верхний:  " + brief(full))
    print("  дети верхнего:", [u["type"] for u in full.get("units") or []])
    cp = {p["id"] for p in child.get("properties") or []}
    fp = {p["id"] for p in full.get("properties") or []}
    print("  свойства ребёнка ⊂ свойств верхнего:", cp <= fp, "; только у верхнего:", sorted(fp - cp))
    print("  config_name и config_etag совпадают:",
          child.get("configName") == full.get("configName") and child.get("configEtag") == full.get("configEtag"))

    print("\n== П1-5, П11-10, С-7: дети узлов и корень — администратор против u1")
    for key in ("lu_empty_m0", "lu_node1_m5", "lu_node2_m5", "lus_root_0", "lus_nodes_0", "enumerate_nodes", "la_full"):
        print(f"  {key}: ответы одинаковы: {same(key)}")
    for who in (ADMIN, NARROW):
        kids = [u for u in units("lus_nodes_0", who) if u["type"] in ("DeviceIpint", "MultimediaStorage")]
        print(f"  {who}: DeviceIpint и MultimediaStorage среди детей узлов:")
        for u in kids:
            print("    " + brief(u))

    print("\n== П-БД-6: хранилище по точке доступа ArchiveChangedEvent.id и по uid")
    aps = [a["accessPoint"] for a in lists("la_full", ADMIN, "items")]
    print("  ListArchives (администратор):", aps)
    print("  ListArchives одинаков у u1:", same("la_full"))
    for ap in aps:
        if not ap.startswith("hosts/Node1/"):
            continue
        key = "luap_" + ap.replace("/", "_").replace(":", "_").replace(".", "-")
        for who in (ADMIN, NARROW):
            reply(key, who)
    for uid in ("hosts/Node1/MultimediaStorage.AliceBlue", "hosts/Node1/MultimediaStorage.AntiqueWhite",
                "hosts/Node1/DeviceIpint.1/EmbeddedStorage.0"):
        key = "lus_" + uid.replace("/", "_").replace(".", "-")
        for who in (ADMIN, NARROW):
            reply(key, who)
    a = packets("luap_hosts_Node1_MultimediaStorage-AliceBlue_MultimediaStorage", ADMIN)
    b = packets("lus_hosts_Node1_MultimediaStorage-AliceBlue", ADMIN)
    print("  обычное: ответ по точке доступа равен ответу по uid:", a == b)
    a = packets("luap_hosts_Node1_DeviceIpint-1_MultimediaStorage-0", ADMIN)
    b = packets("lus_hosts_Node1_DeviceIpint-1_EmbeddedStorage-0", ADMIN)
    print("  встроенное: ответ по точке доступа равен ответу по uid:", a == b)

    print("\n== П11-8, С-7: ListCameras и BatchGetCameras — администратор против u1 (сравнение по access_point)")
    for key in ("lc_full", "bgc_full"):
        ca, cn = by_ap(lists(key, ADMIN, "items")), by_ap(lists(key, NARROW, "items"))
        print(f"  {key}: камер у администратора {len(ca)}, у u1 {len(cn)}; набор одинаков: {set(ca) == set(cn)}")
        for ap in sorted(ca):
            x, y = ca[ap], cn.get(ap, {})
            diff = sorted(k for k in set(x) | set(y) if x.get(k) != y.get(k))
            print(f"    {ap}: camera_access {x.get('cameraAccess')} → {y.get('cameraAccess')}; "
                  f"различаются поля {diff}")
    print("  ListGroups: различаются только права групп:")
    ga, gn = lists("groups_default", ADMIN, "groups"), lists("groups_default", NARROW, "groups")
    for x, y in zip(ga, gn):
        diff = sorted(k for k in set(x) | set(y) if x.get(k) != y.get(k))
        print(f"    группа {x.get('groupId')}: поля {diff}; права u1 {y.get('permissions')}")


if __name__ == "__main__":
    main()
