#!/usr/bin/env python3
"""Разрыв бакенда с эталоном на контракте 564ba43 для плана этапа 1.3а.

Эталон — встроенный сервер consolem с теми же capabilities, что у бакенда
(`simulate_caps.p13-s2.out.txt`, снят на 564ba43). Отчёт бакенда — принятый прогон
`accept-1.3-564ba43.report.txt`. Строка разрыва — PASS у эталона и не PASS у бакенда.

Для каждой строки печатает: статус у бакенда, есть ли тест на 590e3cc (по имени до « — »
в tests/*.js), запись known_fail 1.3 (начало причины), текст отказа бакенда.

Запуск из корня configurator-backend:
  python3 docs/dev-notes/работа/gap_564ba43.py [отчёт бакенда]
"""
import collections
import re
import subprocess
import sys

sys.path.insert(0, "tests/acceptance")
import run  # noqa: E402

W = "docs/dev-notes/работа/"
OLD = "590e3cc"


def report(path):
    return run.parse_report(open(path, encoding="utf-8").read())


def short(name):
    return name.split(" — ")[0]


def old_names():
    files = subprocess.run(["git", "-C", "../consolem", "ls-tree", "--name-only", OLD, "tests/"],
                           capture_output=True, text=True).stdout.split()
    text = ""
    for f in files:
        if f.endswith(".js"):
            text += subprocess.run(["git", "-C", "../consolem", "show", f"{OLD}:{f}"],
                                   capture_output=True, text=True).stdout
    return text


def known_fail(manifest, proto):
    item = manifest["prototypes"][run._prototype_index(manifest, proto)]
    out = {}
    for k in item.get("known_fail", []):
        name = k["test"] if isinstance(k, dict) else k
        out[name] = (k.get("reason", "") if isinstance(k, dict) else "")
    return out


def main():
    ref = report(W + "simulate_caps.p13-s2.out.txt")
    # Необязательный аргумент — другой отчёт бакенда (R4 этапа 1.3а)
    ours = report(sys.argv[1] if len(sys.argv) > 1 else W + "accept-1.3-564ba43.report.txt")
    rs = {short(k): (v, k) for k, v in ref.items()}
    os_ = {short(k): (v, k) for k, v in ours.items()}
    manifest = run._load_manifest(run.ACCEPTANCE_DIR / "manifest.yaml")
    kf = known_fail(manifest, "1.3")
    oldtext = old_names()

    def kf_reason(name):
        for k, r in kf.items():
            if name == k or name.startswith(k) or k.startswith(name):
                return r
        return None

    gap = [n for n, (v, _) in rs.items() if v == "PASS" and os_.get(n, ("—",))[0] != "PASS"]
    st = collections.Counter(v for v, _ in os_.values())
    print(f"== бакенд: PASS {st['PASS']}, FAIL {st['FAIL']}, SKIP {st['SKIP']}")
    sr = collections.Counter(v for v, _ in rs.values())
    print(f"== эталон: PASS {sr['PASS']}, FAIL {sr['FAIL']}, SKIP {sr['SKIP']}")
    print(f"== разрыв (PASS у эталона, не PASS у бакенда): {len(gap)}")
    cnt = collections.Counter()
    for n in sorted(gap):
        status, full = os_.get(n, ("нет", n))
        existed = "старый" if n[:60] in oldtext else "новый"
        r = kf_reason(n)
        tag = "kf:" + (r[:70] if r else "—") if r is not None else "НЕ в known_fail"
        cnt[(existed, "564ba43" if r and r.startswith("пин 564ba43") else ("kf" if r is not None else "нет"))] += 1
        why = full.split(" — ", 1)[1][:160] if " — " in full else ""
        print(f"- [{status}] [{existed}] {n[:110]}\n    {tag}\n    отказ: {why}")
    print("== сводка: (тест на 590e3cc, запись known_fail) -> число")
    for k, v in sorted(cnt.items()):
        print(f"  {k}: {v}")
    extra = [n for n, (v, _) in os_.items() if v == "PASS" and rs.get(n, ("—",))[0] != "PASS"]
    print(f"== PASS у бакенда, но не у эталона: {len(extra)}")
    for n in extra:
        print(f"  {rs.get(n, ('нет',))[0]}: {n[:120]}")
    # known_fail, которые в отчёте 564ba43 — PASS: кандидаты в required (храповик ADR-004)
    print("== known_fail со статусом PASS в отчёте бакенда (прототип: имя)")
    n_pass = 0
    for item in manifest["prototypes"]:
        for k in item.get("known_fail", []):
            name = k["test"] if isinstance(k, dict) else k
            if run.status_of(ours, name) == "PASS":
                n_pass += 1
                print(f"  {item['id']}: {name[:110]}")
    print(f"  всего записей: {n_pass}")
    # ссылки на строки тестов consolem в причинах манифеста — сняты на 590e3cc
    text = open(run.ACCEPTANCE_DIR / "manifest.yaml", encoding="utf-8").read()
    refs = re.findall(r"\b(api-[a-z]+\.js|BACKEND\.md|index\.html|server\.js):(\d+)", text)
    print(f"== ссылок «файл consolem:строка» в manifest.yaml: {len(refs)}, разных: {len(set(refs))}")


if __name__ == "__main__":
    main()
