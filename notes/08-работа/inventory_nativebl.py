#!/usr/bin/env python3
import argparse
import json
import re
from pathlib import Path

RPC_RE = re.compile(
    r"\brpc\s+(?P<name>\w+)\s*\(\s*(?P<request_stream>stream\s+)?(?P<request>[\w.]+)\s*\)\s*"
    r"returns\s*\(\s*(?P<response_stream>stream\s+)?(?P<response>[\w.]+)\s*\)",
    re.MULTILINE,
)
SERVICE_RE = re.compile(r"^service\s+(?P<name>\w+)\s*\{", re.MULTILINE)
MESSAGE_RE = re.compile(r"^message\s+(?P<name>\w+)\s*\{", re.MULTILINE)
ENUM_RE = re.compile(r"^enum\s+(?P<name>\w+)\s*\{", re.MULTILINE)
PACKAGE_RE = re.compile(r"^package\s+(?P<name>[\w.]+)\s*;", re.MULTILINE)


def line_at(text, offset):
    return text.count("\n", 0, offset) + 1


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("proto_root", type=Path)
    parser.add_argument("output_dir", type=Path)
    args = parser.parse_args()
    services = []
    messages = []
    enums = []
    files = sorted(args.proto_root.rglob("*.proto"))
    for path in files:
        text = path.read_text()
        relative = str(path.relative_to(args.proto_root))
        package_match = PACKAGE_RE.search(text)
        package = package_match.group("name") if package_match else ""
        for match in SERVICE_RE.finditer(text):
            name = match.group("name")
            next_service = SERVICE_RE.search(text, match.end())
            end = next_service.start() if next_service else len(text)
            body = text[match.end():end]
            for rpc in RPC_RE.finditer(body):
                services.append({
                    "package": package,
                    "service": name,
                    "fullService": f"{package}.{name}" if package else name,
                    "rpc": rpc.group("name"),
                    "fullRpc": f"{package}.{name}.{rpc.group('name')}" if package else f"{name}.{rpc.group('name')}",
                    "request": rpc.group("request"),
                    "requestStreaming": bool(rpc.group("request_stream")),
                    "response": rpc.group("response"),
                    "responseStreaming": bool(rpc.group("response_stream")),
                    "file": relative,
                    "line": line_at(text, match.end() + rpc.start()),
                })
        for match in MESSAGE_RE.finditer(text):
            messages.append({"package": package, "name": match.group("name"), "file": relative, "line": line_at(text, match.start())})
        for match in ENUM_RE.finditer(text):
            enums.append({"package": package, "name": match.group("name"), "file": relative, "line": line_at(text, match.start())})
    output = {
        "root": str(args.proto_root),
        "counts": {"files": len(files), "rpc": len(services), "messages": len(messages), "enums": len(enums)},
        "rpc": services,
        "messages": messages,
        "enums": enums,
    }
    args.output_dir.mkdir(parents=True, exist_ok=True)
    (args.output_dir / "nativebl-inventory.json").write_text(json.dumps(output, ensure_ascii=False, indent=2) + "\n")
    md = ["# Инвентарь NativeBL", "", f"Разобрано {len(files)} proto-файлов: {len(services)} RPC, {len(messages)} сообщений и {len(enums)} перечислений. Парсер сохраняет точные имена запросов, ответов, признаки потоков и исходные строки.", "", "| RPC | Запрос | Ответ | Источник |", "|---|---|---|---|"]
    for item in services:
        request = ("stream " if item["requestStreaming"] else "") + item["request"]
        response = ("stream " if item["responseStreaming"] else "") + item["response"]
        md.append(f"| `{item['fullRpc']}` | `{request}` | `{response}` | `{item['file']}:{item['line']}` |")
    (args.output_dir / "nativebl-inventory.md").write_text("\n".join(md) + "\n")
    print(json.dumps(output["counts"], ensure_ascii=False))


if __name__ == "__main__":
    main()
