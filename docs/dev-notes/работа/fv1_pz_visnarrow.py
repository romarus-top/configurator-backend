#!/usr/bin/env python3
"""ФВ-1, волна ПЗ: что видит visnarrow на стенде рядом с root (план ФВ-1, раздел 2.1, пункты 1, 2, 4).

Аргументы — адреса двух экземпляров: A (root) и B (visnarrow); их поднимает fv1_pz_visnarrow.sh.
Права visnarrow (docs/dev-notes/стенд-фв1-пробы.md, раздел 1): по умолчанию FULL, камера 2 — FORBID,
камера 3 — ONLY_ARCHIVE. Ожидание: камеры 2 и её детей у B нет ни в списке, ни в поиске, ни в ids=,
GET /units/{uid} — 404; камера 3 видна, writable пуст; остальное у B — как у A.
"""
import json
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

A, B = sys.argv[1], sys.argv[2]
# Скрытая у visnarrow камера (FORBID, tests/stand/probe/fv1.go: fv1ForbidAP). С 2026-12-18 — «Камера 5»:
# «Камеру 2» тест api-bulk удаляет, и сброс заводит её заново без прав (П-С-183, решение владельца (а)).
HIDDEN = "Камера 5 (несколько потоков)"
HIDDEN_Q = "Камера 5"
FAILS = []


def req(base, path):
    try:
        with urllib.request.urlopen(base + path, timeout=15) as r:
            return r.status, dict(r.headers), json.loads(r.read() or b"null")
    except urllib.error.HTTPError as e:
        body = e.read()
        return e.code, dict(e.headers), json.loads(body) if body else None
    except (urllib.error.URLError, ConnectionError):
        return 0, {}, None


def check(ok, text):
    print(("PASS " if ok else "FAIL ") + text)
    if not ok:
        FAILS.append(text)


def first(base, who):
    """Пункт 4: первые ответы нового набора — 503 прогрева с Retry-After, затем 200."""
    seen = []
    deadline = time.time() + 120
    while time.time() < deadline:
        code, headers, body = req(base, "/units?limit=1")
        if code:
            seen.append(code)
            if code == 503:
                reason = ((body or {}).get("params") or {}).get("reason")
                print(f"  {who}: 503 reason={reason} Retry-After={headers.get('Retry-After')}")
            if code == 200:
                break
        time.sleep(0.2)
    codes = [c for i, c in enumerate(seen) if i == 0 or c != seen[i - 1]]
    print(f"  {who}: коды первых ответов {codes}")
    check(seen and seen[-1] == 200, f"{who}: экземпляр отвечает 200")


def all_units(base):
    out, cursor = {}, None
    while True:
        q = {"limit": 500}
        if cursor:
            q["cursor"] = cursor
        code, _, body = req(base, "/units?" + urllib.parse.urlencode(q))
        if code != 200:
            raise SystemExit(f"{base} /units → {code}: {body}")
        for u in body["items"]:
            out[u["uid"]] = u
        cursor = body.get("nextCursor")
        if not cursor:
            return out


def main():
    first(A, "root")
    first(B, "visnarrow")
    ua, ub = all_units(A), all_units(B)
    cams = {u["name"]: u for u in ua.values() if u["kind"] == "camera"}
    print(f"  root: объектов {len(ua)}, камер {len(cams)}: {sorted(cams)}")
    print(f"  visnarrow: объектов {len(ub)}")
    cam2, cam3 = cams.get(HIDDEN), cams.get("Камера 3")
    check(cam2 is not None and cam3 is not None, f"у root есть «{HIDDEN}» и «Камера 3»")
    if not (cam2 and cam3):
        return
    # дети скрытой камеры у root (каналы, потоки, детекторы) — по parentId, транзитивно
    hidden = {cam2["uid"]}
    grew = True
    while grew:
        grew = False
        for u in ua.values():
            if u.get("parentId") in hidden and u["uid"] not in hidden and not u["kind"].startswith(("archive", "volume", "storage")):
                hidden.add(u["uid"])
                grew = True
    print(f"  скрытых у visnarrow ожидается {len(hidden)}: " +
          ", ".join(sorted(f"{ua[x]['kind']}:{ua[x]['name']}" for x in hidden)))
    check(not (hidden & ub.keys()), "visnarrow: скрытая камера и её дети не в списке /units")
    extra = ub.keys() - ua.keys()
    check(not extra, f"visnarrow не видит лишнего против root ({len(extra)})")
    # у visNarrow нет FEATURE_ACCESS_ARCHIVES_SETUP: хранилища и тома скрыты (ADR-022, пункт 3; план, раздел 2.3)
    storage = {x for x in ua.keys() - ub.keys() if ua[x]["kind"].startswith(("archive", "volume", "storage"))}
    print(f"  скрыто хранилищ и томов (нет ARCHIVES_SETUP): {len(storage)}")
    missing = (ua.keys() - ub.keys()) - hidden - storage
    check(not missing, "visnarrow видит всё прочее: " +
          (", ".join(f"{ua[x]['kind']}:{ua[x]['name']}" for x in sorted(missing)) or "пропусков нет"))
    for uid in sorted(hidden):
        code, _, body = req(B, "/units/" + uid)
        check(code == 404, f"visnarrow: GET /units/{ua[uid]['kind']}:{ua[uid]['name']} → {code} (ждём 404)")
        code, _, _ = req(A, "/units/" + uid)
        check(code == 200, f"root: GET /units/{ua[uid]['kind']}:{ua[uid]['name']} → {code}")
    code, _, body = req(B, "/units?" + urllib.parse.urlencode({"ids": ",".join(sorted(hidden))}))
    check(code == 200 and not body["items"], f"visnarrow: ids= скрытых → {code}, {len((body or {}).get('items', []))} шт.")
    code, _, body = req(B, "/units?" + urllib.parse.urlencode({"q": HIDDEN_Q}))
    names = [u["name"] for u in (body or {}).get("items", [])]
    check(code == 200 and not (set(u["uid"] for u in body["items"]) & hidden), f"visnarrow: поиск q=«{HIDDEN_Q}» → {names}")
    code, _, body = req(A, "/units?" + urllib.parse.urlencode({"q": HIDDEN_Q}))
    check(code == 200 and cam2["uid"] in {u["uid"] for u in body["items"]}, f"root: поиск находит «{HIDDEN}»")
    code, _, c3b = req(B, "/units/" + cam3["uid"])
    check(code == 200 and not c3b.get("writable"), f"visnarrow: «Камера 3» видна, writable={c3b.get('writable') if c3b else None}")
    code, _, c3a = req(A, "/units/" + cam3["uid"])
    check(code == 200 and c3a.get("writable"), f"root: «Камера 3» writable непуст ({len(c3a.get('writable') or [])})")
    full = [u for n, u in cams.items() if u["uid"] not in hidden and u["uid"] != cam3["uid"]]
    for u in full:
        code, _, ubv = req(B, "/units/" + u["uid"])
        # writable у visnarrow короче на поля видов, закрытых роли (mic: FORBID → drv.mic.*), но не пуст
        only_root = sorted(set(req(A, "/units/" + u["uid"])[2].get("writable") or []) - set((ubv or {}).get("writable") or []))
        check(code == 200 and bool(ubv.get("writable")), f"visnarrow: «{u['name']}» (FULL) — writable непуст; только у root: {only_root}")
    print(f"== ошибок: {len(FAILS)}")
    sys.exit(1 if FAILS else 0)


if __name__ == "__main__":
    main()
