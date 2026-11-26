#!/usr/bin/env python3
"""Разбор журналов проверок с лицензией (окно демо-ключа 08:00–18:00, находка Л-1).

volrec <журнал .run/z1/z1-*.jsonl> — шаги фазы volrec пробы -z1 и события пробного хранилища T1rc*
    и камеры 2 (без активации и охраны, без кэша): тип, имя тела, action, subjects (П13-8, П-БД-19).
o1cam <журнал .run/o1/o1-*.jsonl> — шаги DELETE/PUT и события состояния камеры 3 (Node2) и самого
    узла hosts/Node2 во всех потоках: IpDeviceStateChangedEvent, ObjectActivatedEvent, отзыв кэша
    (П-БД-25, П3-5).
edge <журнал .run/licedge/licedge-*.jsonl> — смены состояния лицензии, камер и архива и события
    ServiceStatus, состояния устройств и активации камер по времени стенда (П13-2, П12-10, П3-10).
"""
import json
import sys


def rows(path):
    return [json.loads(l) for l in open(path, encoding="utf-8")]


def name(it):
    return (it.get("name") or "").split(".")[-1]


def volrec(path):
    rs = rows(path)
    print(f"== журнал {path}")
    for r in rs:
        if r.get("kind") == "fact":
            t = r.get("text", "")
            if "удалить" in t or "привязка:" in t or t.startswith("том C 1"):
                print(f"   ШАГ {r['s']:7.3f} {t[:110]}")
    print("== события T1rc* и камеры 2 (с, поток, тип, тело, action, subjects)")
    for r in rs:
        if r.get("kind") != "packet":
            continue
        for it in r.get("items", []):
            if it["type"] in ("ET_ObjectActivatedEvent", "ET_CameraArmStateEvent", "ET_IpDeviceStateChangedEvent"):
                continue
            if name(it) in ("CacheableEvent", "RenewCachedEvent", "WithdrawCachedEvent"):
                continue
            b = it.get("body") or {}
            subj = [s for s in it["subjects"] if "T1rc" in s or "DeviceIpint.2" in s]
            if not subj:
                continue
            print(f"   {r['s']:7.3f} {r['stream']} {it['type'].removeprefix('ET_')} {name(it)} {b.get('action', '')} {subj[:2]}")


def o1cam(path):
    rs = rows(path)
    print(f"== журнал {path}")
    for r in rs:
        if r.get("kind") == "note" and r.get("stream") == "H" and ("DELETE /" in r["msg"] or "PUT /" in r["msg"]):
            print(f"   ШАГ {r['s']:7.3f} {r['msg']}")
        if r.get("kind") != "packet":
            continue
        for it in r.get("items", []):
            if it["type"] not in ("ET_IpDeviceStateChangedEvent", "ET_ObjectActivatedEvent", "ET_HostStatusChangedEvent"):
                continue
            subj = it["subjects"]
            if not any(s.startswith("hosts/Node2/DeviceIpint.3") or s in ("hosts/Node2", "Node2") for s in subj):
                continue
            b = it.get("body") or {}
            n = name(it)
            if n == "RenewCachedEvent":
                continue
            if n == "CacheableEvent":
                if b.get("is_retransmit"):
                    continue
                print(f"   {r['s']:7.3f} {r['stream']:6} +{r['since_open_ms']:6} мс  CacheableEvent (новое, не повтор) {subj}")
                continue
            if n == "WithdrawCachedEvent":
                print(f"   {r['s']:7.3f} {r['stream']:6} +{r['since_open_ms']:6} мс  WithdrawCachedEvent {b.get('tag')}")
                continue
            if it["type"] == "ET_IpDeviceStateChangedEvent":
                v = b.get("state", "IPDS_CONNECTED (0, поле опущено)")
            elif it["type"] == "ET_HostStatusChangedEvent":
                v = b.get("status", "HOST_STARTED (поле опущено)")
            else:
                v = f"is_activated={b.get('is_activated', False)}"
            print(f"   {r['s']:7.3f} {r['stream']:6} +{r['since_open_ms']:6} мс  {it['type'].removeprefix('ET_')[:22]:22} {v:34} "
                  f"{'external' if it.get('external') else '':8} {subj[0]}")


def edge(path):
    rs = rows(path)
    print(f"== журнал {path}")
    for r in rs:
        t = r["t"][11:23]
        k = r.get("kind")
        if k == "state":
            print(f"   {t} СОСТОЯНИЕ {r['key']:9} {r['value']}")
        elif k == "write":
            print(f"   {t} ПРАВКА    {r['label']}: err={r['err']} failed={r['failed']}")
        elif k == "closed":
            print(f"   {t} ПОТОК {r['stream']} закрыт: {r['code']} {r['msg']!r}")
        elif k == "packet":
            if r["since_open_ms"] < 2000:
                continue  # кэш при открытии
            for it in r.get("items", []):
                n = name(it)
                b = it.get("body") or {}
                if n in ("CacheableEvent", "RenewCachedEvent"):
                    continue
                if it["type"] == "ET_ServiceStatus":
                    print(f"   {t} {r['stream']} ServiceStatus {b.get('service_name')} status={b.get('status', '0 (поле опущено)')} {n}")
                elif it["type"] == "ET_IpDeviceStateChangedEvent" and n != "WithdrawCachedEvent":
                    print(f"   {t} {r['stream']} IpDeviceState {it['subjects'][0]} {b.get('state', 'IPDS_CONNECTED (0)')}")
                elif it["type"] == "ET_ObjectActivatedEvent" and n != "WithdrawCachedEvent":
                    ap = (b.get("object_id_ext") or {}).get("access_point", it["subjects"][0])
                    if "DeviceIpint" in ap and ap.count("/") <= 3:
                        print(f"   {t} {r['stream']} ObjectActivated {ap} is_activated={b.get('is_activated', False)}")
                elif it["type"] == "ET_ConfigChangedEvent":
                    print(f"   {t} {r['stream']} ConfigChanged {b.get('action')} {it['subjects'][:1]}")


def main():
    if len(sys.argv) != 3 or sys.argv[1] not in ("volrec", "o1cam", "edge"):
        print(__doc__)
        return 2
    {"volrec": volrec, "o1cam": o1cam, "edge": edge}[sys.argv[1]](sys.argv[2])
    return 0


if __name__ == "__main__":
    sys.exit(main())
