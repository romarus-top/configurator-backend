#!/usr/bin/env python3
"""Карта ссылок на consolem 5c3d80f → 599fce7, без перезаписи файлов.

Ищет ../consolem/<путь>:N и короткие <файл>:N в коде, манифесте,
запросах, ADR и docs/dev-notes/компромиссы.md. Текст старой строки ищется на
новой ревизии; при повторах выбирается лучшее совпадение соседних строк.
"""
import re
import subprocess
from collections import Counter
from pathlib import Path

OLD, NEW = "5c3d80f", "599fce7"
C = "../consolem"
ROOTS = ["internal", "cmd", "tests", "api/requests", "docs/adr"]
EXTRA = [Path("docs/dev-notes/компромиссы.md")]
SUFFIXES = {".go", ".py", ".sh", ".md", ".yaml", ".js"}
ALIAS = {
    "BACKEND.md": "api/BACKEND.md",
    "server.js": "api/server.js",
    "openapi.json": "api/openapi.json",
}
MANUAL = {
    "api/requests/README.md|BACKEND.md:361": "BACKEND.md:461",
    "docs/adr/002-go-stack/002-go-stack.md|../consolem/api/BACKEND.md:703": "../consolem/api/BACKEND.md:488",
    "docs/adr/004-capabilities-manifest-and-acceptance/004-capabilities-manifest-and-acceptance.md|../consolem/api/BACKEND.md:721": "../consolem/api/BACKEND.md:518",
    "docs/adr/004-capabilities-manifest-and-acceptance/004-capabilities-manifest-and-acceptance.md|BACKEND.md:735": "BACKEND.md:559",
    "tests/demo/0.0.md|../consolem/api/BACKEND.md:703": "../consolem/api/BACKEND.md:488",
    "docs/dev-notes/компромиссы.md|../consolem/api/BACKEND.md:238": "../consolem/api/BACKEND.md:290",
    "internal/httpapi/unitrender.go|../consolem/index.html:4900": "../consolem/index.html:5269",
    "internal/httpapi/operations_move_test.go|../consolem/tests/api-domains.js:157-172": "../consolem/tests/api-domains.js:185-200",
    "tests/smoke/webui_smoke.py|../consolem/index.html:11318,14474": "../consolem/index.html:12028,16590",
    "tests/smoke/webui_smoke.py|../consolem/index.html:15123-15146,15485-15486": "../consolem/index.html:15862-15893,16590-16591",
    "api/requests/2026-11-15-072855Z-ngp-discovery-without-can-request.md|index.html:15485-15486": "index.html:16590-16591",
    "api/requests/2026-11-15-072855Z-ngp-discovery-without-can-request.md|index.html:15036-15049": "index.html:15862-15875",
    "api/requests/2026-11-15-072855Z-ngp-discovery-without-can-request.md|index.html:15055-15059": "index.html:15881-15893",
    "api/requests/2026-11-15-072855Z-ngp-discovery-without-can-request.md|`:13647-13653`": "`:14452-14461`",
    "api/requests/2026-11-19-100935Z-ngp-undo-toast-race-request.md|index.html:39551-39556": "index.html:43144-43149",
    "api/requests/2026-11-19-100935Z-ngp-undo-toast-race-request.md|index.html:41989-41991": "index.html:45613-45615",
    "api/requests/2026-11-19-100935Z-ngp-undo-toast-race-request.md|index.html:41990": "index.html:45614",
    "api/requests/2026-11-19-111531Z-ngp-format-result-request.md|index.html:35865-35872": "index.html:38852-38860",
    "api/requests/2026-11-19-111531Z-ngp-format-result-request.md|index.html:6323": "index.html:6853",
    "api/requests/2026-11-19-111531Z-ngp-format-result-request.md|index.html:5222": "index.html:5601",
    "api/requests/2026-11-19-111531Z-ngp-format-result-request.md|index.html:39551": "index.html:43144",
    "api/requests/2026-11-19-111532Z-ngp-rename-without-writable-request.md|index.html:13340": "index.html:14143",
    "api/requests/2026-11-19-111532Z-ngp-rename-without-writable-request.md|index.html:10896-10903": "index.html:11689-11698",
    "api/requests/2026-11-19-111532Z-ngp-rename-without-writable-request.md|index.html:6459": "index.html:7002",
    "api/requests/2026-11-19-134154Z-ngp-card-draft-hides-rename-request.md|index.html:9265": "index.html:9919",
    "api/requests/2026-11-19-134154Z-ngp-card-draft-hides-rename-request.md|index.html:10891-10892": "index.html:11684-11685",
    "api/requests/2026-11-19-134154Z-ngp-card-draft-hides-rename-request.md|index.html:5961-5971": "index.html:6489-6501",
    "api/requests/2026-11-19-134154Z-ngp-card-draft-hides-rename-request.md|index.html:9334": "index.html:10019",
}
REF = re.compile(r"(?<![A-Za-z0-9_./-])(?:(?:\.\./consolem/)?((?:api|tests)/[A-Za-z0-9_./-]+\.(?:js|json|md|mjs)|index\.html)|(api-[a-z]+\.js|BACKEND\.md|server\.js|openapi\.json|index\.html)):(\d+(?:-\d+)?(?:\s*,\s*:?\d+(?:-\d+)?)*)")
BARE = re.compile(r"`:(\d+(?:-\d+)?)`")
cache = {}


def lines(rev, path):
    key = rev, path
    if key not in cache:
        result = subprocess.run(["git", "-C", C, "show", f"{rev}:{path}"], capture_output=True, text=True)
        cache[key] = result.stdout.split("\n") if result.returncode == 0 else None
    return cache[key]


def score(old, new, i, j):
    return sum(1 for d in range(-3, 4)
               if 0 <= i + d < len(old) and 0 <= j + d < len(new) and old[i + d].strip() == new[j + d].strip())


def map_line(path, number):
    old, new = lines(OLD, path), lines(NEW, path)
    if old is None or new is None or number < 1 or number > len(old):
        return None, "нет файла или строки"
    text = old[number - 1].strip()
    if not text:
        if number <= len(new) and not new[number - 1].strip():
            return number, ""
        return None, "пустая строка"
    hits = [j for j, line in enumerate(new) if line.strip() == text]
    if not hits:
        return None, "текст строки исчез"
    best = max(hits, key=lambda j: score(old, new, number - 1, j))
    note = "" if len(hits) == 1 else f"совпадений={len(hits)}, окно={score(old, new, number - 1, best)}/7"
    return best + 1, note


def path_of(full, short):
    value = full or short
    if full:
        return value
    return ALIAS.get(value, f"tests/{value}")


def files():
    result = []
    for root in ROOTS:
        for path in Path(root).rglob("*"):
            if not path.is_file() or path.suffix not in SUFFIXES or "reports" in path.parts:
                continue
            result.append(path)
    result.extend(EXTRA)
    return sorted(set(result))


def remap(path, nums):
    output = []
    notes = []
    unresolved = []
    for part in re.split(r"(\s*,\s*)", nums):
        if part.startswith(","):
            output.append(part)
            continue
        clean = part.lstrip(":")
        a, _, b = clean.partition("-")
        na, note_a = map_line(path, int(a))
        nb, note_b = map_line(path, int(b)) if b else (na, "")
        prefix = ":" if part.startswith(":") else ""
        if na is None or nb is None or (b and nb < na):
            unresolved.append(note_a or note_b or "конец раньше начала")
            output.append(prefix + clean)
            continue
        output.append(prefix + (f"{na}-{nb}" if b else str(na)))
        notes.extend(note for note in (note_a, note_b) if note)
        if b and nb - na != int(b) - int(a):
            notes.append(f"длина={int(b)-int(a)}->{nb-na}")
    return "".join(output), notes, unresolved


def main():
    total = moved = ambiguous = unresolved_count = stale = manual = 0
    per_root = Counter()
    for source in files():
        text = source.read_text(encoding="utf-8", errors="ignore")
        for line_no, line in enumerate(text.splitlines(), 1):
            last_path = None
            occupied = []
            for match in REF.finditer(line):
                path = path_of(match.group(1), match.group(2))
                last_path = path
                occupied.append(match.span())
                nums = match.group(3)
                old_ref = match.group(0)
                root = source.parts[0] if source.parts[0] != "docs" else "/".join(source.parts[:2])
                per_root[root] += 1
                manual_key = f"{source}|{old_ref}"
                if manual_key in MANUAL:
                    total += 1
                    manual += 1
                    print(f"MANUAL\t{source}:{line_no}\t{old_ref}\t{MANUAL[manual_key]}")
                    continue
                mapped, notes, unresolved = remap(path, nums)
                new_ref = old_ref[:match.start(3) - match.start()] + mapped
                total += 1
                if unresolved:
                    label = "STALE" if all("нет файла или строки" in note for note in unresolved) else "LOST"
                    if label == "STALE":
                        stale += 1
                    else:
                        unresolved_count += 1
                    print(f"{label}\t{source}:{line_no}\t{old_ref}\t{path}: {'; '.join(unresolved)}")
                elif new_ref != old_ref:
                    moved += 1
                    suffix = f" ({'; '.join(notes)})" if notes else ""
                    print(f"MOVED\t{source}:{line_no}\t{old_ref}\t{new_ref}{suffix}")
                elif notes:
                    ambiguous += 1
                    print(f"CHECK\t{source}:{line_no}\t{old_ref}\t{old_ref} ({'; '.join(notes)})")
            for match in BARE.finditer(line):
                if any(start <= match.start() < end for start, end in occupied) or not last_path:
                    continue
                previous = line[:match.start()]
                if "NBL/" in previous or "../ngp.axxon" in previous:
                    continue
                old_ref = match.group(0)
                root = source.parts[0] if source.parts[0] != "docs" else "/".join(source.parts[:2])
                per_root[root] += 1
                manual_key = f"{source}|{old_ref}"
                if manual_key in MANUAL:
                    total += 1
                    manual += 1
                    print(f"MANUAL\t{source}:{line_no}\t{old_ref}\t{MANUAL[manual_key]}")
                    continue
                mapped, notes, unresolved = remap(last_path, match.group(1))
                total += 1
                if unresolved:
                    label = "STALE" if all("нет файла или строки" in note for note in unresolved) else "LOST"
                    if label == "STALE":
                        stale += 1
                    else:
                        unresolved_count += 1
                    print(f"{label}\t{source}:{line_no}\t{old_ref}\t{last_path}: {'; '.join(unresolved)}")
                else:
                    new_ref = "`:" + mapped + "`"
                    if new_ref != old_ref:
                        moved += 1
                        suffix = f" ({'; '.join(notes)})" if notes else ""
                        print(f"MOVED\t{source}:{line_no}\t{old_ref}\t{new_ref}{suffix}")
                    elif notes:
                        ambiguous += 1
                        print(f"CHECK\t{source}:{line_no}\t{old_ref}\t{old_ref} ({'; '.join(notes)})")
    print(f"SUMMARY refs={total} moved={moved} same_ambiguous={ambiguous} unresolved={unresolved_count} stale_already={stale} manual={manual} unchanged={total-moved-ambiguous-unresolved_count-stale-manual}")
    print("SUMMARY by_root " + ", ".join(f"{key}={value}" for key, value in sorted(per_root.items())))


if __name__ == "__main__":
    main()
