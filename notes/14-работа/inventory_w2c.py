#!/usr/bin/env python3
"""Реестр образца W2C (VMS/11-backend) для документа 14.

Только stdlib, только чтение соседних репозиториев. Пишет w2c-inventory.json рядом с собой
и печатает контрольные количества.

  python3 notes/14-работа/inventory_w2c.py
"""
import collections
import hashlib
import json
import re
import subprocess
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent.parent
COURSE = (ROOT / "../server-vms-course").resolve()
LESSON = COURSE / "VMS/11-backend"
CONSOLEM = (ROOT / "../consolem").resolve()
METHODS = {"get", "post", "put", "patch", "delete", "head", "options"}


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def git(repo, *args):
    return subprocess.run(["git", "-C", str(repo), *args], capture_output=True, text=True).stdout.strip()


def ops(spec):
    out = {}
    for path, item in spec.get("paths", {}).items():
        for m, op in item.items():
            if m in METHODS:
                out[f"{m.upper()} {path}"] = {
                    "operationId": op.get("operationId"),
                    "tags": op.get("tags", []),
                }
    return out


def tsv_rows(path):
    """Строки TSV без комментариев '#'; первая некомментарная — заголовок."""
    header, rows, comments = None, [], 0
    for line in path.read_text(encoding="utf-8").splitlines():
        if not line.strip():
            continue
        if line.startswith("#"):
            comments += 1
            continue
        cells = line.split("\t")
        if header is None:
            header = cells
        else:
            rows.append(cells)
    return header, rows, comments


def contract():
    w2c_path = LESSON / "consolem.openapi.json"
    cur_path = CONSOLEM / "api/openapi.json"
    pinned = (LESSON / "consolem.openapi.json.sha256").read_text().split()[0]
    w2c, cur = json.loads(w2c_path.read_text()), json.loads(cur_path.read_text())
    ow, oc = ops(w2c), ops(cur)
    # Блоб файла на пиненном коммите форка, если он есть в локальном consolem
    pinned_commit = "cb728a42cf2708bae186c95607d8edfcda6462fc"
    blob = subprocess.run(["git", "-C", str(CONSOLEM), "show", f"{pinned_commit}:api/openapi.json"],
                          capture_output=True).stdout
    by_id_w = {v["operationId"]: k for k, v in ow.items()}
    by_id_c = {v["operationId"]: k for k, v in oc.items()}
    test_ops_c = sorted(k for k in oc if " /test/" in k)
    codes = lambda s: s.get("components", {}).get("schemas", {}).get("ProblemCode", {}).get("enum", [])
    return {
        "w2c_copy_sha256": sha(w2c_path),
        "w2c_pinned_sha256_file": pinned,
        "consolem_head_sha256": sha(cur_path),
        "consolem_head_commit": git(CONSOLEM, "rev-parse", "--short", "HEAD"),
        "pinned_commit_blob_sha256": hashlib.sha256(blob).hexdigest() if blob else None,
        "same_bytes": sha(w2c_path) == sha(cur_path),
        "w2c_info": w2c.get("info", {}).get("version"),
        "consolem_info": cur.get("info", {}).get("version"),
        "w2c_operations": len(ow),
        "consolem_operations": len(oc),
        "w2c_schemas": len(w2c.get("components", {}).get("schemas", {})),
        "consolem_schemas": len(cur.get("components", {}).get("schemas", {})),
        "only_in_w2c": sorted(set(ow) - set(oc)),
        "only_in_consolem": sorted(set(oc) - set(ow)),
        "operationId_only_in_w2c": sorted(set(by_id_w) - set(by_id_c)),
        "operationId_only_in_consolem": sorted(set(by_id_c) - set(by_id_w)),
        "consolem_test_ops": test_ops_c,
        "consolem_api_test_files_head": len(list((CONSOLEM / "tests").glob("api-*.js"))),
        "consolem_api_test_files_pinned": sum(1 for n in git(CONSOLEM, "ls-tree", "--name-only", pinned_commit, "tests/").split()
                                              if re.match(r"tests/api-.*\.js$", n)),
        "problem_codes_w2c": len(codes(w2c)),
        "problem_codes_consolem": len(codes(cur)),
        "problem_codes_only_in_consolem": sorted(set(codes(cur)) - set(codes(w2c))),
        "problem_codes_only_in_w2c": sorted(set(codes(w2c)) - set(codes(cur))),
    }


def mapping():
    header, rows, comments = tsv_rows(LESSON / "data/mapping.tsv")
    widths = collections.Counter(len(r) for r in rows)
    col = {name: i for i, name in enumerate(header)}
    get = lambda r, n: r[col[n]] if col[n] < len(r) else ""
    way = collections.Counter(get(r, "way") for r in rows)
    kinds = collections.Counter(get(r, "kind") for r in rows)
    subs = collections.Counter()
    for r in rows:
        v = get(r, "vms")
        m = re.match(r"^([a-z]+)/", v)
        if m:
            subs[m.group(1)] += 1
        elif v.startswith(("GET ", "PUT ", "POST ", "DELETE ", "PATCH ")):
            subs["console door"] += 1
        elif v in ("—", ""):
            subs["—"] += 1
        else:
            subs["other"] += 1
    return {
        "header": header,
        "data_rows": len(rows),
        "comment_lines": comments,
        "row_widths": dict(widths),
        "way": dict(way.most_common()),
        "distinct_kind_values": len(kinds),
        "top_kinds": kinds.most_common(12),
        "vms_target": dict(subs.most_common()),
    }


def fate_table():
    """Таблица N1.2 главы V/11.2: судьба каждой операции контракта."""
    text = (LESSON / "spec/11.2-backend.norms.md").read_text(encoding="utf-8").splitlines()
    rows = []
    for i, line in enumerate(text, 1):
        m = re.match(r"^\| (\d+) \| `([A-Z]+ [^`]+)` \| ([^|]+) \|", line)
        if m:
            rows.append({"n": int(m.group(1)), "op": m.group(2), "fate": m.group(3).strip(), "line": i})
    fates = collections.Counter()
    for r in rows:
        f = r["fate"]
        fates["translated" if f.startswith("translated") else "NO_ROUTE" if "NO_ROUTE" in f else
              "stand" if "stand" in f else f] += 1
    return {"rows": len(rows), "first_line": rows[0]["line"] if rows else None,
            "last_line": rows[-1]["line"] if rows else None, "fates": dict(fates)}


def profiles():
    h1, r1, _ = tsv_rows(LESSON / "data/profile.tsv")
    h2, r2, _ = tsv_rows(LESSON / "data/profile-tests.tsv")
    i1, i2 = h1.index("profile"), h2.index("profile")
    files = collections.Counter(r[0] for r in r2)
    return {
        "profile_header": h1, "profile_rows": len(r1),
        "profile": dict(collections.Counter(r[i1] for r in r1)),
        "profile_tests_header": h2, "profile_tests_rows": len(r2),
        "profile_tests": dict(collections.Counter(r[i2] for r in r2)),
        "profile_tests_files": len(files),
    }


def acceptance():
    out = {}
    for ch in sorted(p.name for p in (LESSON / "acceptance").iterdir() if p.is_dir()):
        header, rows, _ = tsv_rows(LESSON / "acceptance" / ch / "scenarios.tsv")
        req = header.index("request")
        scen = {r[0] for r in rows}
        kinds = collections.Counter()
        for r in rows:
            q = r[req]
            if "console2" in q and " /api/" in q:
                kinds["contract API (console2 /api/)"] += 1
            elif q.startswith("@manual"):
                kinds["@manual"] += 1
            elif re.search(r"\bmember m1 (store|console2?)\b|^holder |\bholder [A-Z]+ /", q):
                kinds["W2C doors (store/holder/console, not /api/)"] += 1
            elif q.startswith("@"):
                kinds["stand directive (@...)"] += 1
            else:
                kinds["other"] += 1
        out[ch] = {"scenarios": len(scen), "steps": len(rows), "step_kinds": dict(kinds.most_common())}
    return out


def vectors():
    out = {}
    for p in sorted((LESSON / "vectors").iterdir()):
        files = sorted(f.name for f in p.iterdir())
        n = None
        if (p / "cases.json").exists():
            d = json.loads((p / "cases.json").read_text())
            c = d.get("cases", d) if isinstance(d, dict) else d
            n = len(c)
        elif (p / "cases.tsv").exists():
            n = len(tsv_rows(p / "cases.tsv")[1])
        out[p.name] = {"files": files, "cases": n}
    return out


def harness():
    tools = json.loads((LESSON / "harness/tools.json").read_text())
    return {"tools": [t.get("function", t).get("name") for t in tools],
            "subdirs": sorted(p.name for p in (LESSON / "harness").iterdir() if p.is_dir())}


def code_search():
    """Есть ли код бакенда: исполняемые файлы в уроке и упоминания NO_ROUTE в Source/."""
    exts = collections.Counter(p.suffix or p.name for p in LESSON.rglob("*") if p.is_file())
    src_hits = subprocess.run(["grep", "-rlI", "NO_ROUTE", str(COURSE / "Source")],
                              capture_output=True, text=True).stdout.split()
    return {"lesson_files": sum(exts.values()), "lesson_extensions": dict(exts.most_common()),
            "Source_files_with_NO_ROUTE": src_hits}


def main():
    inv = {
        "revisions": {
            "server-vms-course": [git(COURSE, "branch", "--show-current"), git(COURSE, "rev-parse", "--short", "HEAD")],
            "consolem": [git(CONSOLEM, "branch", "--show-current"), git(CONSOLEM, "rev-parse", "--short", "HEAD")],
        },
        "code": code_search(),
        "contract": contract(),
        "mapping": mapping(),
        "fate_table": fate_table(),
        "profiles": profiles(),
        "acceptance": acceptance(),
        "vectors": vectors(),
        "harness": harness(),
    }
    (HERE / "w2c-inventory.json").write_text(json.dumps(inv, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
    c, m = inv["contract"], inv["mapping"]
    print("revisions:", inv["revisions"])
    print("lesson files:", inv["code"]["lesson_files"], inv["code"]["lesson_extensions"])
    print("Source files with NO_ROUTE:", inv["code"]["Source_files_with_NO_ROUTE"])
    print("sha256 W2C copy:", c["w2c_copy_sha256"], "pinned file:", c["w2c_pinned_sha256_file"])
    print("sha256 consolem HEAD", c["consolem_head_commit"], ":", c["consolem_head_sha256"], "same:", c["same_bytes"])
    print("sha256 consolem @cb728a4 blob:", c["pinned_commit_blob_sha256"])
    print("info.version W2C / consolem:", c["w2c_info"], "/", c["consolem_info"])
    print("operations W2C / consolem:", c["w2c_operations"], "/", c["consolem_operations"],
          "schemas:", c["w2c_schemas"], "/", c["consolem_schemas"])
    print("only in W2C:", len(c["only_in_w2c"]), c["only_in_w2c"])
    print("only in consolem:", len(c["only_in_consolem"]), c["only_in_consolem"])
    print("consolem /test/ ops:", c["consolem_test_ops"])
    print("consolem tests/api-*.js HEAD / @cb728a4:", c["consolem_api_test_files_head"], "/", c["consolem_api_test_files_pinned"])
    print("ProblemCode W2C / consolem:", c["problem_codes_w2c"], "/", c["problem_codes_consolem"],
          "new:", c["problem_codes_only_in_consolem"], "gone:", c["problem_codes_only_in_w2c"])
    print("mapping.tsv header:", m["header"], "rows:", m["data_rows"], "comments:", m["comment_lines"],
          "widths:", m["row_widths"])
    print("mapping way:", m["way"])
    print("mapping kinds:", m["distinct_kind_values"], m["top_kinds"])
    print("mapping vms target:", m["vms_target"])
    print("fate table V/11.2 N1.2:", inv["fate_table"])
    print("profiles:", {k: v for k, v in inv["profiles"].items() if not k.endswith("header")})
    for ch, a in inv["acceptance"].items():
        print(f"acceptance/{ch}:", a)
    for k, v in inv["vectors"].items():
        print("vectors", k, v["cases"], v["files"])
    print("harness tools:", inv["harness"])


if __name__ == "__main__":
    main()
