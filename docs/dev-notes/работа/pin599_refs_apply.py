#!/usr/bin/env python3
"""Переносит ссылки consolem и NGP на новые ревизии по принятым таблицам."""
from collections import defaultdict
from dataclasses import dataclass
from pathlib import Path
import re
import subprocess

ROOT = Path(__file__).resolve().parents[3]
CONSOLE_TABLE = ROOT / "docs/dev-notes/работа/contract_pin_599fce7_refs.out.txt"
NGP_TABLE = ROOT / "docs/dev-notes/ngp-ответы-пин-034b26a545.md"
NGP_AUDIT = ROOT / "docs/dev-notes/работа/ngp_answers_pin_034b26a545_audit.out.txt"
# Правка ревью: на 034b26a545 ответ «expired auth token» — ветка Expired новой проверки окна,
# а не первые строки switch (`AuthMetadataProcessor.cpp:159-170`).
NGP_OVERRIDE = {
    "../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:157-161": "../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:159-170",
}
ALIASES = {"BACKEND.md": "api/BACKEND.md", "server.js": "api/server.js", "openapi.json": "api/openapi.json"}


@dataclass(frozen=True)
class Entry:
    system: str
    kind: str
    source: str
    old: str
    new: str

    @property
    def path(self):
        return self.source.rsplit(":", 1)[0]

    @property
    def adr(self):
        return self.path.startswith("docs/adr/")


def console_entries():
    result = []
    for raw in CONSOLE_TABLE.read_text(encoding="utf-8").splitlines():
        parts = raw.split("\t")
        if len(parts) >= 4 and parts[0] in {"MOVED", "MANUAL", "CHECK"}:
            new = re.sub(r" \([^()]*(?:\([^)]*\)[^()]*)?\)$", "", parts[3])
            result.append(Entry("consolem", parts[0], parts[1], parts[2], new))
    return result


def ngp_entries():
    expected = set()
    in_table = False
    for line in NGP_TABLE.read_text(encoding="utf-8").splitlines():
        if line.startswith("| Источник в бакенде |"):
            in_table = True
            continue
        if in_table and not line.startswith("|"):
            break
        if not in_table or "`64aaee1c65:" not in line:
            continue
        cells = [cell.strip() for cell in line.strip("|").split("|")]
        old = re.search(r"`64aaee1c65:([^`]+)`", cells[1]).group(1)
        new = re.search(r"`([^`]+)`", cells[2]).group(1)
        if old != new:
            expected.add((old, new))

    aliases = {
        "NBL": "BL/NativeBL", "NBC": "BL/NativeBL.common",
        "P": "BL/bl.grpc.proto/protos/axxonsoft/bl", "IS": "CIS/InfraServer",
        "SEC": "CIS/SecurityManager", "JWT": "CIS/SecurityManagerCommon",
        "V": "Vendor/RuntimeConfig", "M": "mmss",
    }
    result = []
    seen = set()
    pattern = re.compile(r"^сдвинута \| \.\./ngp\.axxon/(.+?) -> \.\./ngp\.axxon/(.+?) \| источники: (.+)$")
    for line in NGP_AUDIT.read_text(encoding="utf-8").splitlines():
        match = pattern.match(line)
        if not match:
            continue
        old_path, new_path, sources = match.groups()
        for source in sources.split(", "):
            key = source, old_path, new_path
            if key not in seen:
                old_ref = "../ngp.axxon/" + old_path
                result.append(Entry("ngp", "MOVED", source, old_ref, NGP_OVERRIDE.get(old_ref, "../ngp.axxon/" + new_path)))
                seen.add(key)
        short_old = next((old_path[len(v) + 1:].join([k + "/", ""]) for k, v in aliases.items() if old_path.startswith(v + "/")), old_path)
        short_new = next((new_path[len(v) + 1:].join([k + "/", ""]) for k, v in aliases.items() if new_path.startswith(v + "/")), new_path)
        short_old = short_old.rstrip("/")
        short_new = short_new.rstrip("/")
        if (short_old, short_new) in expected:
            expected.remove((short_old, short_new))
    if expected:
        raise RuntimeError(f"строки таблицы NGP не найдены в аудите: {sorted(expected)}")
    return result


def entries():
    return console_entries() + ngp_entries()


def target_path(entry, reference=None):
    reference = reference or entry.new
    value = reference.strip("`")
    if entry.system == "ngp":
        return value.removeprefix("../ngp.axxon/").rsplit(":", 1)[0]
    if value.startswith(":"):
        line = source_line(entry)
        matches = list(re.finditer(r"(?:\.\./consolem/)?((?:api|tests)/[A-Za-z0-9_./-]+\.(?:js|json|md|mjs)|index\.html|api-[a-z]+\.js|BACKEND\.md|server\.js|openapi\.json):\d", line))
        if not matches:
            raise ValueError(f"не найден файл для короткой ссылки: {entry}")
        value = matches[-1].group(1) + ":0"
    value = value.removeprefix("../consolem/")
    match = re.match(r"(.+?):\d", value)
    if not match:
        raise ValueError(f"не удалось разобрать ссылку: {reference}")
    path = match.group(1)
    return ALIASES.get(path, f"tests/{path}" if path.startswith("api-") else path)


def ranges(reference):
    value = reference.strip("`").rsplit(":", 1)[1]
    result = []
    for part in value.split(","):
        part = part.strip().lstrip(":")
        start, _, end = part.partition("-")
        result.append((int(start), int(end or start)))
    return result


def source_line(entry):
    text = (ROOT / entry.path).read_text(encoding="utf-8")
    lines = text.splitlines()
    hinted = int(entry.source.rsplit(":", 1)[1])
    if hinted <= len(lines) and (entry.new in lines[hinted - 1] or entry.old in lines[hinted - 1]):
        return lines[hinted - 1]
    for reference in (entry.new, entry.old):
        matches = [line for line in lines if reference in line]
        if len(matches) == 1:
            return matches[0]
    raise ValueError(f"ссылка не найдена или неоднозначна: {entry}")


def revision_lines(system, revision, path):
    repo = "../consolem" if system == "consolem" else "../ngp.axxon"
    output = subprocess.check_output(["git", "-C", repo, "show", f"{revision}:{path}"], cwd=ROOT, text=True)
    return output.splitlines()


def check_text(entry):
    old_path, new_path = target_path(entry, entry.old), target_path(entry, entry.new)
    old_lines = revision_lines(entry.system, "5c3d80f" if entry.system == "consolem" else "64aaee1c65", old_path)
    new_lines = revision_lines(entry.system, "599fce7" if entry.system == "consolem" else "034b26a545", new_path)
    for (old_start, old_end), (new_start, new_end) in zip(ranges(entry.old), ranges(entry.new), strict=True):
        old = [" ".join(line.split()) for line in old_lines[old_start - 1:old_end]]
        new = [" ".join(line.split()) for line in new_lines[new_start - 1:new_end]]
        if old != new:
            return False
    return True


def main():
    grouped = defaultdict(list)
    for entry in entries():
        grouped[entry.path, entry.old, entry.new, entry.system, entry.kind, entry.adr].append(entry)

    transferred = defaultdict(int)
    already = defaultdict(int)
    skipped_adr = 0
    missing = []
    for (path, old, new, system, kind, adr), items in sorted(grouped.items(), key=lambda item: (item[0][0], -len(item[0][1]), item[0][1])):
        if adr:
            skipped_adr += len(items)
            continue
        if kind == "CHECK":
            continue
        file = ROOT / path
        text = file.read_text(encoding="utf-8")
        old_count, new_count = text.count(old), text.count(new)
        if old_count:
            file.write_text(text.replace(old, new), encoding="utf-8")
            transferred[system] += len(items)
        elif new_count:
            already[system] += len(items)
        else:
            missing.append(f"{path}: {old}")

    manifest = ROOT / "tests/acceptance/manifest.yaml"
    text = manifest.read_text(encoding="utf-8")
    lines = text.splitlines(keepends=True)
    if lines[0] != "# ссылки consolem — 599fce7\n":
        lines[0] = "# ссылки consolem — 599fce7\n"
        manifest.write_text("".join(lines), encoding="utf-8")

    for system in ("consolem", "ngp"):
        print(f"перенесено {system}: {transferred[system]}; уже перенесено: {already[system]}")
    print(f"пропущено ADR: {skipped_adr}")
    print(f"не найдено: {len(missing)}")
    for item in missing:
        print(f"НЕ ПЕРЕНЕСЕНО\t{item}")

    checks = [entry for entry in console_entries() if entry.kind == "CHECK"]
    print("\nCHECK: ссылка | решение | причина")
    print("--- | --- | ---")
    for entry in checks:
        same = check_text(entry)
        decision = "оставить" if same else "требуется ручной разбор"
        reason = "текст на 5c3d80f и 599fce7 совпадает с точностью до пробелов" if same else "текст диапазона различается"
        print(f"{entry.path}: `{entry.old}` | {decision} | {reason}")
    print(f"CHECK: {len(checks)}; совпали: {sum(check_text(entry) for entry in checks)}")


if __name__ == "__main__":
    main()
