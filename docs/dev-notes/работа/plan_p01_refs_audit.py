"""Проверка ссылок `путь:строка` (путь без строки — только учёт будущих файлов) в плане 0.1 и ADR 005, 016-018: файл есть, строки в пределах файла.
Ссылка вида `:NN` относится к последнему пути в той же строке документа.
Сокращения: P = ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl, NBL = ../ngp.axxon/BL/NativeBL.
Только чтение; вывод в stdout. Запуск: python3 docs/dev-notes/работа/plan_p01_refs_audit.py
"""
import pathlib, re, sys
ROOT = pathlib.Path(__file__).resolve().parents[3]
DOCS = [
    "docs/plans/0.1-дерево.md",
    "docs/adr/005-domain-index-cache/005-domain-index-cache.md",
    "docs/adr/016-kind-mapping-p01/016-kind-mapping-p01.md",
    "docs/adr/017-camera-identity-video-channel/017-camera-identity-video-channel.md",
    "docs/adr/018-ngp-secret-properties/018-ngp-secret-properties.md",
    "docs/dev-notes/компромиссы.md",
]
ABBR = {"P/": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/", "NBL/": "../ngp.axxon/BL/NativeBL/"}
TOKEN = re.compile(r"`([^`\s]+?)`")
REF = re.compile(r"^((?:\.\./|docs/|internal/|tests/|notes/|prompts/|cmd/|api/|scripts/|P/|NBL/)[^:]+?)(?::(\d+)(?:-(\d+))?)?$")
CONT = re.compile(r"^:(\d+)(?:-(\d+))?$")
lines_cache = {}
def nlines(path):
    if path not in lines_cache:
        p = (ROOT / path).resolve()
        lines_cache[path] = len(p.read_text(errors="replace").splitlines()) if p.is_file() else (-1 if not p.exists() else 0)
    return lines_cache[path]
total = errors = 0
planned = set()
only = sys.argv[1:] or DOCS
for doc in only:
    text = (ROOT / doc).read_text().splitlines()
    for i, line in enumerate(text, 1):
        last = None
        for tok in TOKEN.findall(line):
            m = REF.match(tok); c = CONT.match(tok)
            if m:
                path = m.group(1)
                for a, full in ABBR.items():
                    if path.startswith(a):
                        path = full + path[len(a):]
                last = path
                start, end = m.group(2), m.group(3)
            elif c and last:
                path, start, end = last, c.group(1), c.group(2)
            else:
                continue
            n = nlines(path)
            hi = int(end or start or 0)
            if not start:
                if n == -1:
                    planned.add(path)
                continue
            total += 1
            if n == -1:
                errors += 1; print(f"НЕТ ФАЙЛА  {doc}:{i}: {tok} -> {path}")
            elif n and hi > n:
                errors += 1; print(f"ЗА КОНЦОМ  {doc}:{i}: {tok} -> {path} (строк {n})")
print(f"Файлов без строки, которых ещё нет (создаются задачами плана): {len(planned)}")
print(f"Ссылок путь:строка проверено: {total}, ошибок: {errors}")
