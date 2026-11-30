#!/usr/bin/env python3
"""Статусы запросов ngp на consolem 599fce7 и совпадение с нашей таблицей."""
import re
import subprocess
from pathlib import Path

C = Path("../consolem")
ours = sorted(Path("api/requests").glob("*-ngp-*-request.md"))
print(f"REQUESTS ours={len(ours)}")
transferred = answered = changed = 0
for request in ours:
    name = request.name
    remote = C / "api/requests" / name
    response = remote.with_name(name.replace("-request.md", "-response.md"))
    if remote.exists():
        transferred += 1
        old = subprocess.run(["git", "-C", str(C), "show", f"5c3d80f:api/requests/{name}"],
                             capture_output=True).stdout
        current = remote.read_bytes()
        same = old == current
        changed += not same
        text = remote.read_text(encoding="utf-8")
        status = re.search(r"Статус:\s*([^*\n]+)", text)
        print(f"  {name}: перенесён, статус={status.group(1) if status else 'не найден'}, ответ={response.exists()}, без_изменений={same}")
    else:
        print(f"  {name}: НЕ перенесён")
    answered += response.exists()
print(f"REQUESTS transferred={transferred} responses={answered} changed_files={changed} not_transferred={len(ours)-transferred}")
readme = (C / "api/requests/README.md").read_text(encoding="utf-8")
rows = [line for line in readme.splitlines() if "| ngp |" in line]
print(f"REQUESTS readme_ngp_rows={len(rows)} new={sum('| новый |' in row for row in rows)}")
