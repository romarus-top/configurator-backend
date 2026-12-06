#!/usr/bin/env python3
"""A12 (план 3.2): какие тесты api-access.js шлют applyAccess черновиком draft() из набора.

draft() берёт FX.access (набор), а не ответ бакенда (../consolem/tests/api-access.js:11-14), и changesOf
сравнивает его со снимком бакенда (:15-41). Без групп в бакенде (П-32-2) и с пустым roleUntil (В-131)
каждый такой вызов несёт kind:group и roleUntil из набора. Печатает тесты, их статус в эталоне 3.2 и
состав набора. Запуск из корня; ничего не пишет.
"""
import json
import re
from pathlib import Path

src = Path("../consolem/tests/api-access.js").read_text(encoding="utf-8").splitlines()
base = Path("docs/dev-notes/работа/simulate_caps.p32-caps.599fce7.out.txt").read_text(encoding="utf-8")
fx = json.loads(Path("../consolem/api/fixtures/one-domain.json").read_text(encoding="utf-8"))["access"]

starts = [i for i, l in enumerate(src) if re.search(r'^\s*test\("', l)] + [len(src)]
rows = []
for a, b in zip(starts, starts[1:]):
    body = "\n".join(src[a:b])
    name = json.loads('"%s"' % re.search(r'test\("((?:\\.|[^"])*)"', src[a]).group(1))
    st = next((l[:4] for l in base.splitlines() if name in l), "нет")
    uses = "draft()" in body and "apply(env" in body
    rows.append((a + 1, st, uses, name))
print("набор one-domain: групп %d, пользователей с roleUntil %d, с lastLoginDate %d" % (
    len(fx["groups"]), sum(1 for u in fx["users"] if u.get("roleUntil")),
    sum(1 for u in fx["users"] if u.get("lastLoginDate"))))
hit = [r for r in rows if r[2] and r[1] == "PASS"]
print("тестов api-access.js: %d; PASS в эталоне и apply черновиком draft(): %d" % (len(rows), len(hit)))
for line, st, uses, name in rows:
    if uses:
        print("api-access.js:%d\t%s\t%s" % (line, st, name[:90]))
