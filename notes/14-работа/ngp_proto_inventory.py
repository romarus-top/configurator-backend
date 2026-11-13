#!/usr/bin/env python3
"""Реестр gRPC-интерфейса NativeBL для генерации внешнего клиента.

Читает ../ngp.axxon (только чтение): proto из BL/bl.grpc.proto/protos,
список PUBLIC/INTERNAL из BL/bl.grpc.proto/CMakeLists.txt и импорты.
Пишет ngp-proto-inventory.json рядом с собой и печатает сводку.

Запуск из корня репозитория: python3 notes/14-работа/ngp_proto_inventory.py
"""
import json
import pathlib
import re
import subprocess
import sys

HERE = pathlib.Path(__file__).resolve().parent
NGP = (HERE / "../../../ngp.axxon").resolve()
PROTO_ROOT = NGP / "BL/bl.grpc.proto/protos"
EXT_ROOT = NGP / "Primitives/ExternalProto/protos"
CMAKE = NGP / "BL/bl.grpc.proto/CMakeLists.txt"

# Well-known types, которые поставляются вместе с protoc (include/google/protobuf).
WKT = {
    "google/protobuf/any.proto", "google/protobuf/duration.proto", "google/protobuf/empty.proto",
    "google/protobuf/field_mask.proto", "google/protobuf/struct.proto", "google/protobuf/timestamp.proto",
    "google/protobuf/wrappers.proto", "google/protobuf/descriptor.proto",
}

# Сервисы этапов 0–1 документа 11, по которым нужен подробный список RPC.
FOCUS = {"ConfigurationService", "SharedKVStorageService", "AuthenticationService",
         "DomainNotifier", "NodeNotifier", "DomainService", "DomainManager", "GroupManager", "LogicService"}


def strip_comments(text):
    text = re.sub(r"/\*.*?\*/", "", text, flags=re.S)
    return re.sub(r"//[^\n]*", "", text)


def parse_cmake():
    txt = CMAKE.read_text()
    pub = txt.split("PUBLIC_SOURCES", 1)[1].split("INTERNAL_SOURCES", 1)[0]
    internal = txt.split("INTERNAL_SOURCES", 1)[1].split(")", 1)[0]
    rx = re.compile(r"protos/(\S+\.proto)")
    return set(rx.findall(pub)), set(rx.findall(internal))


def parse_proto(path):
    raw = path.read_text(encoding="utf-8", errors="replace")
    text = strip_comments(raw)
    pkg = re.search(r"^\s*package\s+([\w.]+)\s*;", text, re.M)
    imports = re.findall(r'^\s*import\s+(?:public\s+|weak\s+)?"([^"]+)"\s*;', text, re.M)
    go_pkg = re.search(r'option\s+go_package\s*=\s*"([^"]+)"', text)
    services = []
    for m in re.finditer(r"\bservice\s+(\w+)\s*\{", text):
        # тело сервиса — до парной фигурной скобки
        depth, i = 1, m.end()
        while depth and i < len(text):
            depth += {"{": 1, "}": -1}.get(text[i], 0)
            i += 1
        body = text[m.end():i]
        rpcs = []
        for r in re.finditer(r"\brpc\s+(\w+)\s*\(\s*(stream\s+)?([\w.]+)\s*\)\s*returns\s*\(\s*(stream\s+)?([\w.]+)\s*\)", body):
            cs, ss = bool(r.group(2)), bool(r.group(4))
            kind = "bidi" if cs and ss else "client-stream" if cs else "server-stream" if ss else "unary"
            # http-аннотация: ищем google.api.http в теле этого rpc до следующего rpc
            nxt = body.find("rpc ", r.end())
            seg = body[r.end(): nxt if nxt != -1 else len(body)]
            rpcs.append({"name": r.group(1), "kind": kind, "request": r.group(3), "response": r.group(5),
                         "http": "google.api.http" in seg})
        # строка объявления сервиса в исходном файле
        line = next((n for n, l in enumerate(raw.splitlines(), 1) if re.match(rf"\s*service\s+{m.group(1)}\b", l)), None)
        services.append({"name": m.group(1), "line": line, "rpcs": rpcs})
    messages = len(re.findall(r"^\s*message\s+\w+", text, re.M))
    enums = len(re.findall(r"^\s*enum\s+\w+", text, re.M))
    return {"package": pkg.group(1) if pkg else None, "imports": imports, "go_package": go_pkg.group(1) if go_pkg else None,
            "services": services, "messages": messages, "enums": enums}


def main():
    rev = subprocess.run(["git", "-C", str(NGP), "rev-parse", "--short", "HEAD"], capture_output=True, text=True).stdout.strip()
    br = subprocess.run(["git", "-C", str(NGP), "branch", "--show-current"], capture_output=True, text=True).stdout.strip()
    pub, internal = parse_cmake()
    files = sorted(p.relative_to(PROTO_ROOT).as_posix() for p in PROTO_ROOT.rglob("*.proto"))
    data = {}
    for f in files:
        data[f] = parse_proto(PROTO_ROOT / f)
        data[f]["visibility"] = "public" if f in pub else "internal" if f in internal else "not-in-cmake"

    # Разрешение импортов
    unresolved, external, wkt_used = set(), set(), set()
    for f, d in data.items():
        for imp in d["imports"]:
            if (PROTO_ROOT / imp).exists():
                continue
            if imp in WKT:
                wkt_used.add(imp)
            elif (EXT_ROOT / imp).exists():
                external.add(imp)
            else:
                unresolved.add((f, imp))
    # Импортирует ли публичный proto внутренний (тогда клиенту нужны и внутренние файлы)
    pub_imports_internal = sorted({(f, i) for f, d in data.items() if d["visibility"] == "public"
                                   for i in d["imports"] if i in internal})

    def count(vis=None):
        sel = [d for d in data.values() if vis is None or d["visibility"] == vis]
        svcs = [s for d in sel for s in d["services"]]
        rpcs = [r for s in svcs for r in s["rpcs"]]
        kinds = {}
        for r in rpcs:
            kinds[r["kind"]] = kinds.get(r["kind"], 0) + 1
        return {"files": len(sel), "services": len(svcs), "rpcs": len(rpcs), "messages": sum(d["messages"] for d in sel),
                "enums": sum(d["enums"] for d in sel), "rpc_kinds": kinds, "http_annotated": sum(r["http"] for r in rpcs)}

    summary = {"ngp": {"branch": br, "commit": rev}, "all": count(), "public": count("public"),
               "internal": count("internal"), "not_in_cmake": [f for f, d in data.items() if d["visibility"] == "not-in-cmake"],
               "external_imports": sorted(external), "wkt_imports": sorted(wkt_used),
               "unresolved_imports": sorted(unresolved), "public_imports_internal": pub_imports_internal,
               "go_package_files": sum(1 for d in data.values() if d["go_package"]),
               "packages": sorted({d["package"] for d in data.values() if d["package"]})}
    focus = {}
    for f, d in data.items():
        for s in d["services"]:
            if s["name"] in FOCUS:
                focus[f"{d['package']}.{s['name']}"] = {"file": f, "line": s["line"], "visibility": d["visibility"],
                                    "rpcs": [(r["name"], r["kind"]) for r in s["rpcs"]]}
    out = {"summary": summary, "focus": focus, "files": data}
    (HERE / "ngp-proto-inventory.json").write_text(json.dumps(out, ensure_ascii=False, indent=1))

    print(f"ngp.axxon {br} {rev}")
    for k in ("all", "public", "internal"):
        print(f"{k:9}", json.dumps(summary[k], ensure_ascii=False))
    print("файлы вне CMake-списка:", summary["not_in_cmake"])
    print("внешние импорты (Primitives/ExternalProto):", summary["external_imports"])
    print("well-known types (идут с protoc):", summary["wkt_imports"])
    print("неразрешённые импорты:", summary["unresolved_imports"])
    print("публичные proto, импортирующие внутренние:", pub_imports_internal)
    print("файлов с option go_package:", summary["go_package_files"])
    print("пакетов protobuf:", len(summary["packages"]))
    gomap = {}
    for f, d in data.items():
        gomap.setdefault(d["go_package"], set()).add(d["package"])
    print("файлы без go_package:", sorted(f for f, d in data.items() if not d["go_package"]))
    print("go_package с несколькими proto-пакетами:", {k: sorted(v) for k, v in gomap.items() if k and len(v) > 1})
    for name in sorted(focus):
        f = focus[name]
        print(f"\n{name} ({f['visibility']}) {f['file']}:{f['line']} — {len(f['rpcs'])} RPC")
        print("  " + ", ".join(f"{n}[{k}]" if k != "unary" else n for n, k in f["rpcs"]))
    return 0


if __name__ == "__main__":
    sys.exit(main())
