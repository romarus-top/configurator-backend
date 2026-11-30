#!/usr/bin/env python3
"""Тесты манифеста и отчёт capabilities 1.3 на consolem 599fce7.

Сравнивает тела тестов с одинаковыми именами, ищет исчезнувшие имена манифеста,
сравнивает новый simulate_caps с базой прототипа 1.3.
"""
import difflib
import re
import subprocess
import sys
from collections import Counter, defaultdict
from dataclasses import dataclass
from pathlib import Path

OLD = "5c3d80f"
NEW = "599fce7"
C = "../consolem"
SECTIONS = {"required", "known_fail", "forbidden_fail", "allowed_skip"}
BASELINE = Path("docs/dev-notes/работа/simulate_caps.p13-s2.out.txt")
CURRENT = Path("docs/dev-notes/работа/simulate_caps.p13-s2.599fce7.out.txt")
TEST_RE = re.compile(r'\b(?:test\(\s*|kindTest\(\s*"[^"]+",\s*)(["`\'])((?:\\.|(?!\1).)*)\1')


@dataclass
class Test:
    title: str
    file: str
    line: int
    body: str


def git(*args):
    return subprocess.run(["git", "-C", C, *args], check=True, capture_output=True, text=True).stdout


def test_body(text, match, fallback_end):
    start = match.start()
    line_start = text.rfind("\n", 0, start) + 1
    indent = re.match(r"[ \t]*", text[line_start:start]).group(0)
    lines = text[start:fallback_end].splitlines(keepends=True)
    offset = start
    for i, line in enumerate(lines):
        stripped = line.strip()
        if line.startswith(indent + "}, { needs:"):
            for following in lines[i:]:
                offset += len(following)
                if following.strip().endswith("});"):
                    return text[start:offset]
        if line.startswith(indent + "});") and stripped == "});":
            return text[start:offset + len(line)]
        offset += len(line)
    return text[start:fallback_end]


def tests(rev):
    files = [f for f in git("ls-tree", "-r", "--name-only", rev, "tests").split() if f.endswith(".js")]
    direct = []
    service = set()
    for file in files:
        text = git("show", f"{rev}:{file}")
        matches = list(TEST_RE.finditer(text))
        for i, match in enumerate(matches):
            end = matches[i + 1].start() if i + 1 < len(matches) else len(text)
            title = match.group(2).replace('\\"', '"')
            direct.append(Test(title, file, text.count("\n", 0, match.start()) + 1, test_body(text, match, end)))
        for match in re.finditer(r'(?:PASS|FAIL|SKIP|INFO)\s+([^`$"]{6,})', text):
            service.add(match.group(1).strip())
    return direct, service


def manifest():
    entries = []
    proto = section = None
    for line_no, line in enumerate(Path("tests/acceptance/manifest.yaml").read_text(encoding="utf-8").splitlines(), 1):
        match = re.match(r'\s{2}- id: "([^"]+)"', line)
        if match:
            proto, section = match.group(1), None
            continue
        match = re.match(r"\s{4}([a-z_]+):", line)
        if match:
            section = match.group(1) if match.group(1) in SECTIONS else None
            continue
        match = re.match(r'\s+- (?:\{test: )?"((?:\\.|[^"])*)"', line)
        if match and proto and section:
            entries.append((proto, section, match.group(1).replace('\\"', '"'), line_no))
    return entries


def matching(title, pool):
    return [t for t in pool if t.title == title or t.title.startswith(title + " — ")]


def report(path, titles):
    out = {}
    ordered = sorted(set(titles), key=len, reverse=True)
    for line in path.read_text(encoding="utf-8").splitlines():
        match = re.match(r"^(PASS|FAIL|SKIP)\s+(?:\[([^]]+)\]\s+)?(.*)$", line)
        if not match:
            continue
        status, layer, rest = match.groups()
        title = next((t for t in ordered if rest == t or rest.startswith(t + " — ") or t.startswith(rest + " — ")), None)
        if title is None:
            title = rest.split(" — ", 1)[0]
        out[title] = (status, layer or "")
    return out


def main():
    old_tests, old_service = tests(OLD)
    new_tests, new_service = tests(NEW)
    old_titles = {t.title for t in old_tests} | old_service
    new_titles = {t.title for t in new_tests} | new_service
    print(f"TEST_COUNTS old={len(old_titles)} new={len(new_titles)} added={len(new_titles-old_titles)} removed={len(old_titles-new_titles)}")

    entries = manifest()
    names = sorted({name for _, _, name, _ in entries})
    print(f"MANIFEST entries={len(entries)} unique={len(names)}")
    lost = [name for name in names if any(t == name or t.startswith(name + " — ") for t in old_titles)
            and not any(t == name or t.startswith(name + " — ") for t in new_titles)]
    never = [name for name in names if not any(t == name or t.startswith(name + " — ") for t in old_titles)]
    print(f"MANIFEST lost={len(lost)} not_direct_or_service_old={len(never)}")
    for name in lost:
        print(f"  LOST {name}")
    for name in never:
        print(f"  SERVICE {name}")

    old_by_title = defaultdict(list)
    new_by_title = defaultdict(list)
    for test in old_tests:
        old_by_title[test.title].append(test)
    for test in new_tests:
        new_by_title[test.title].append(test)
    changed = []
    for name in names:
        old_matches = matching(name, old_tests)
        new_matches = matching(name, new_tests)
        if not old_matches or not new_matches:
            continue
        old_bodies = sorted(t.body for t in old_matches)
        new_bodies = sorted(t.body for t in new_matches)
        if old_bodies != new_bodies:
            changed.append((name, old_matches[0], new_matches[0]))
    print(f"MANIFEST changed_bodies={len(changed)}")
    for name, old, new in changed:
        usage = sorted({f"{proto}/{section}" for proto, section, title, _ in entries if title == name})
        print(f"CHANGED\t{name}\t{';'.join(usage)}\t{OLD}:{old.file}:{old.line}\t{NEW}:{new.file}:{new.line}")
        if "--body-diffs" in sys.argv:
            print(f"\nBODY_DIFF {name}")
            for line in difflib.unified_diff(old.body.splitlines(), new.body.splitlines(),
                                             fromfile=f"{OLD}:{old.file}:{old.line}",
                                             tofile=f"{NEW}:{new.file}:{new.line}", lineterm=""):
                print(line)

    print("REPORT compare")
    baseline = report(BASELINE, old_titles | new_titles)
    current = report(CURRENT, old_titles | new_titles)
    for label, data in (("baseline", baseline), ("current", current)):
        print(f"REPORT {label} parsed={len(data)} statuses={dict(sorted(Counter(v[0] for v in data.values()).items()))}")
    added_report = sorted(set(current) - set(baseline))
    removed_report = sorted(set(baseline) - set(current))
    transitions = sorted(title for title in set(baseline) & set(current) if baseline[title][0] != current[title][0])
    print(f"REPORT added={len(added_report)} removed={len(removed_report)} transitions={len(transitions)}")
    print(f"REPORT added_statuses={dict(sorted(Counter(current[title][0] for title in added_report).items()))}")
    for title in added_report:
        found = matching(title, new_tests)
        location = f"{NEW}:{found[0].file}:{found[0].line}" if found else "служебная строка"
        print(f"  NEW\t{current[title][0]}\t{title}\t{location}")
    for title in removed_report:
        print(f"  GONE\t{baseline[title][0]}\t{title}")
    for title in transitions:
        mark = " MANIFEST" if title in names else ""
        print(f"  TRANSITION\t{baseline[title][0]}->{current[title][0]}\t{title}{mark}")
    print("REPORT current failures")
    for title, (status, layer) in sorted(current.items()):
        if status == "FAIL":
            print(f"  FAIL\t[{layer}]\t{title}")


if __name__ == "__main__":
    main()
