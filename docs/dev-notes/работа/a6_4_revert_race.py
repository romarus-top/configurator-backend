#!/usr/bin/env python3
"""А6-4: откат на Б сразу после шага на А (make run2). Считает отказы отката переноса папки и правки тома.

Каждая попытка: сброс набора, шаг на А через POST /operations, без паузы — revert на Б, ожидание итога.
"""
import importlib.util
import sys
import time
from collections import Counter

spec = importlib.util.spec_from_file_location("demo", __file__.replace("a6_4_revert_race.py", "demo_1.3б.py"))
d = importlib.util.module_from_spec(spec)
spec.loader.exec_module(d)
N = int(sys.argv[1]) if len(sys.argv) > 1 else 40

for label, uid, step in (("move папки", d.MAIN, {"move": d.GATE}),
                         ("patch тома writeStopped", d.VOLUME, {"patch": {"properties": {"writeStopped": True}}})):
    outcome = Counter()
    for _ in range(N):
        d.call(d.A, "POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False})
        version = d.unit(d.A, uid)["version"]
        _, op, _ = d.run_op(d.A, [dict(uid=uid, **step)], {uid: version})
        _, rev, _ = d.call(d.B, "POST", f"/operations/{op['id']}/revert")
        while rev["state"] != "done":
            time.sleep(0.05)
            _, rev, _ = d.call(d.B, "GET", "/operations/" + rev["id"])
        item = rev["items"][0]
        outcome[item["state"] if item["state"] == "ok" else f"{item['state']} {item['code']}"] += 1
    print(f"{label}: {N} попыток, итоги отката на Б: {dict(outcome)}")
