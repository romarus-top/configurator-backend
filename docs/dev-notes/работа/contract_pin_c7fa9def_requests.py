#!/usr/bin/env python3
"""Ответы владельца контракта на наши запросы ngp: какие запросы получили ответ между 599fce7 и c7fa9def.

Читает consolem через git, рабочее дерево не меняет. Наши запросы — api/requests/*-request.md.
"""
import subprocess
from pathlib import Path

C = "../consolem"
OLD, NEW = "599fce7", "c7fa9def"


def tree(rev):
    out = subprocess.run(["git", "-C", C, "ls-tree", "-r", "--name-only", rev, "api/requests/"],
                         check=True, capture_output=True, text=True).stdout.split()
    return {Path(p).name for p in out}


old, new = tree(OLD), tree(NEW)
ours = sorted(p.name for p in Path("api/requests").glob("*-request.md"))
print(f"consolem api/requests: файлов {len(old)} -> {len(new)}; ответов (-response.md) {sum(n.endswith('-response.md') for n in old)} -> {sum(n.endswith('-response.md') for n in new)}")
print(f"наших запросов в api/requests: {len(ours)}")
now_answered, was_answered, no_answer, not_moved = [], [], [], []
for name in ours:
    resp = name.replace("-request.md", "-response.md")
    if name not in new:
        not_moved.append(name)
    elif resp in old:
        was_answered.append(name)
    elif resp in new:
        now_answered.append(name)
    else:
        no_answer.append(name)
print(f"ответ был уже на {OLD}: {len(was_answered)}")
print(f"ответ появился после {OLD}: {len(now_answered)}")
for n in now_answered:
    print("  +", n)
print(f"в consolem есть, ответа нет: {len(no_answer)}")
for n in no_answer:
    print("  ?", n)
print(f"в consolem нет (не перенесены владельцем): {len(not_moved)}")
for n in not_moved:
    print("  !", n)
