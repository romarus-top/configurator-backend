#!/usr/bin/env python3
"""Проверка ссылок `путь:строка` разделов 3–5 документа 11 на текущей ревизии соседних репозиториев.

Для каждой ссылки: файл существует, диапазон строк в пределах файла, в диапазоне
есть ожидаемый фрагмент кода (таблица EXPECT — что утверждает документ 11).
Если фрагмент не найден в диапазоне, скрипт ищет его в файле и предлагает
ближайшую строку.

Запуск из корня репозитория:
    python3 notes/14-работа/ngp_check_doc11_refs.py            # сводка
    python3 notes/14-работа/ngp_check_doc11_refs.py --dump     # плюс текст диапазонов
Пишет ngp-doc11-refs.json рядом с собой.
"""
import json
import pathlib
import re
import subprocess
import sys

HERE = pathlib.Path(__file__).resolve().parent
ROOT = (HERE / "../..").resolve()
DOC = ROOT / "notes/11-единый-openapi-сначала-бакенд.md"
NGP = (ROOT / "../ngp.axxon").resolve()
CONSOLEM = (ROOT / "../consolem").resolve()
P = "BL/bl.grpc.proto/protos/axxonsoft/bl"
SECTION_START, SECTION_END = "## 3. Хранилище состояния в NGP", "## 6. Без состояния"

# Что документ 11 утверждает по каждой ссылке: регулярное выражение, которое
# должно встретиться в указанном диапазоне строк.
EXPECT = {
    f"{P}/config/SharedKeyValueStorage.proto:80-87": r"service\s+SharedKVStorageService",
    f"{P}/config/SharedKeyValueStorage.proto:7-12": r"message\s+Record\b|bytes\s+value",
    "BL/NativeBL/SharedKVStorageService.cpp:262-300": r"Commit",
    "BL/NativeBL/SharedKVStorageService.cpp:277": r"revision",
    "CIS/InfraServer/ConfigSnapshot.cpp:384-393": r"XCurrentStateChanged",
    "BL/NativeBL/SharedKVStorageService.cpp:297-313": r"EConflict|CONFLICT|Conflict",
    "BL/NativeBL/SharedKVStorageService.cpp:196-260": r"GetRecordsStream|revision",
    "CIS/SecurityManager/ObjrefGetters.h:16-41": r"[Ss]hared",
    "BL/NativeBL/LogicService.cpp:447": r"[Ss]hared",
    f"{P}/events/Events.proto:2103": r"SharedConfigChangedEvent",
    "BL/NativeBL/EventTransform.cpp:1751": r"SharedConfigChanged",
    "doc/architecture/INTEGRATION/34-AUXILIARY-SERVICES.md:222-226": r"optimistic concurrency",
    "CIS/InfraServer/SharedDatabaseManager.cpp:359-372": r"getenv|Envar|CEnvar|[Cc]onsul",
    "CIS/InfraServer/GroupConfigRepo.cpp:152-175": r"domain->Execute",
    "CIS/InfraServer/SharedDBOperations.cpp:241-280": r"a new head has been created",
    "CIS/InfraServer/GroupConfigRepo.cpp:117-149": r"Rollback\(\)",
    "CIS/InfraServer/ConfigBackendConsul.cpp:18": r"ModifyIndex|cas|CAS",
    "CIS/InfraServer/ConfigBackendConsul.cpp:66": r"ModifyIndex|cas|CAS",
    "CIS/InfraServer/Domain.cpp:455-482": r"continue;",
    "CIS/InfraServer/GroupConfigRepo.cpp:208-265": r"[Mm]erge",
    "CIS/InfraServer/SharedDBOperations.cpp:241-275": r"a new head has been created",
    "CIS/InfraServer/Domain.cpp:447": r"[Mm]utex|[Ll]ock|[Ss]erializ",
    "BL/NativeBL/SharedKVStorageService.cpp:196": r"GetRecordsStream|ListRecords|BatchGetRecords|[Pp]ermission|[Cc]heck",
    "BL/NativeBL/SharedKVStorageService.cpp:262": r"Commit",
    "BL/NativeBL/DomainNotificationService.cpp:44-65": r"SharedConfigChanged|MacroConfig|[Ll]ocal|node",
    f"{P}/config/ConfigurationService.proto:413": r"rpc\s+ListUnits\b",
    f"{P}/config/ConfigurationService.proto:424": r"rpc\s+ListUnitsByAccessPoints\b",
    f"{P}/config/ConfigurationService.proto:468": r"rpc\s+BatchGetFactories\b",
    f"{P}/config/PropertyDescriptor.proto:14-110": r"message\s+PropertyDescriptor",
    f"{P}/config/ConfigurationService.proto:134-146": r"message\s+ListUnitsRequest",
    f"{P}/config/ConfigurationService.proto:199-207": r"message\s+ChangeConfigRequest",
    f"{P}/groups/GroupManager.proto:17-25": r"message\s+Group\b",
    "consolem/api/BACKEND.md:173": r"WHEP|whep",
    "BL/NativeBL/BookmarkService.cpp:1063": r"scheduleProtection",
    "BL/NativeBL/BookmarkService.cpp:1068-1197": r"[Pp]rotect",
    "BL/NativeBL/BookmarkService.cpp:2187-2190": r"TODO: remove the section to support protection logic",
    "BL/NativeBL/BookmarkService.cpp:2221-2224": r"TODO: remove the section to support protection logic",
    "BL/NativeBL/ArchiveConfigurator.cpp:69": r"(?i)prerecord",
    "BL/NativeBL/ArchiveConfigurator.cpp:105-106": r"(?i)prerecord|30",
    "BL/NativeBL/ArchiveConfigurator.cpp:587": r"(?i)prerecord",
    f"{P}/vmda/VMDA.proto:48-72": r"ExecuteQuery",
    "BL/NativeBL/VMDAService.cpp:301": r"ExecuteQuery",
    f"{P}/domain/Domain.proto:143": r"(?i)archive|prerecording",
    f"{P}/domain/Domain.proto:158": r"replica|record",
    f"{P}/archive/BackupSource.proto:46-86": r"service\s+BackupSourceService|rpc\s+",
    f"{P}/events/Events.proto:1209-1287": r"message\s+MacroEvent",
    f"{P}/logic/LogicService.proto:114-119": r"LaunchMacro",
    f"{P}/security/SecurityService.proto:154-234": r"rpc\s+Set\w*Permissions",
    f"{P}/security/SecurityService.proto:395-420": r"message\s+ChangeConfigRequest",
    f"{P}/domain/DomainManager.proto:11-31": r"rpc\s+EnumerateNodes",
    f"{P}/domain/Domain.proto:217": r"Relay",
    f"{P}/discovery/Discovery.proto:62-83": r"service\s+DiscoveryService|rpc\s+",
    f"{P}/events/EventHistory.proto:206-222": r"ReadEvents|message\s+ReadEventsRequest",
    f"{P}/events/EventHistory.proto:513": r"rpc\s+ReadEvents",
    f"{P}/events/EventHistory.proto:24-42": r"subjects|values|texts",
    f"{P}/events/Events.proto:222-357": r"message\s+AuditEvent",
    f"{P}/audit/Audit.proto:75": r"InjectNgpJournalExportEvent",
    "BL/NativeBL/ConfigurationService.cpp:2011-2058": r"15|retr|[Rr]etry|attempt",
    "BL/NativeBL/ConfiguratorUtils.cpp:288": r"FillConfigInfo",
    "BL/NativeBL/ConfiguratorUtils.cpp:295-310": r"FillConfigInfo",
    "BL/NativeBL/ConfigurationService.cpp:177-205": r"node|Node|fanout|Fanout",
    "BL/NativeBL/ConfigurationService.cpp:146-176": r"fanout request has failed",
    "BL/NativeBL/ConfigurationService.cpp:2011-2085": r"60|deadline|Deadline|seconds",
}

REF_RX = re.compile(r"(?:(?P<path>[\w./-]+\.(?:proto|cpp|h|md|json|js))(?=:\d))?:(?P<a>\d+)(?:-(?P<b>\d+))?")


def section_lines():
    lines = DOC.read_text(encoding="utf-8").splitlines()
    s = next(i for i, l in enumerate(lines) if l.startswith(SECTION_START))
    e = next(i for i, l in enumerate(lines) if l.startswith(SECTION_END))
    return [(i + 1, lines[i]) for i in range(s, e)]


def resolve(path, last_full):
    """Путь из документа → (репозиторий, относительный путь)."""
    if path.startswith("P/"):
        path = P + path[1:]
    if path.startswith("consolem/"):
        return CONSOLEM, path[len("consolem/"):]
    if (NGP / path).exists():
        return NGP, path
    # короткое имя файла: ищем полный путь среди ранее встреченных ссылок
    for full in reversed(last_full):
        if full.endswith("/" + path):
            return NGP, full
    hits = [p for p in NGP.glob(f"**/{path}") if ".git" not in p.parts and "3rdparty" not in p.parts]
    if len(hits) == 1:
        return NGP, hits[0].relative_to(NGP).as_posix()
    return NGP, path


def extract():
    refs, seen_full = [], []
    for ln, text in section_lines():
        cur = None
        for code in re.findall(r"`([^`]+)`", text):
            for m in REF_RX.finditer(code):
                path = m.group("path") or cur
                if not path:
                    continue
                repo, rel = resolve(path, seen_full)
                cur = rel if repo == NGP else "consolem/" + rel
                if repo == NGP and rel not in seen_full:
                    seen_full.append(rel)
                a = int(m.group("a"))
                b = int(m.group("b") or a)
                key_path = rel if repo == NGP else "consolem/" + rel
                refs.append({"doc_line": ln, "repo": "consolem" if repo == CONSOLEM else "ngp.axxon",
                             "path": key_path, "a": a, "b": b, "written": code})
    # убрать повторы одной и той же ссылки
    uniq, keys = [], set()
    for r in refs:
        k = (r["path"], r["a"], r["b"])
        if k not in keys:
            keys.add(k)
            uniq.append(r)
    return uniq


def check(ref, dump):
    repo = CONSOLEM if ref["repo"] == "consolem" else NGP
    rel = ref["path"][len("consolem/"):] if ref["repo"] == "consolem" else ref["path"]
    f = repo / rel
    key = f"{ref['path']}:{ref['a']}" + (f"-{ref['b']}" if ref["b"] != ref["a"] else "")
    ref["key"] = key
    if not f.exists():
        ref["status"] = "FILE_MISSING"
        return ref
    lines = f.read_text(encoding="utf-8", errors="replace").split("\n")
    ref["file_lines"] = len(lines)
    if ref["b"] > len(lines):
        ref["status"] = "OUT_OF_RANGE"
        return ref
    rx = EXPECT.get(key)
    chunk = "\n".join(lines[ref["a"] - 1: ref["b"]])
    if dump:
        ref["excerpt"] = chunk
    if not rx:
        ref["status"] = "NO_EXPECTATION"
        return ref
    ref["expect"] = rx
    if re.search(rx, chunk):
        ref["status"] = "OK"
    else:
        ref["status"] = "CONTENT_MISMATCH"
        hits = [i + 1 for i, l in enumerate(lines) if re.search(rx, l)]
        near = sorted(hits, key=lambda h: abs(h - ref["a"]))[:3]
        ref["nearest_match_lines"] = near
    return ref


def main():
    dump = "--dump" in sys.argv
    revs = {}
    for name, repo in (("ngp.axxon", NGP), ("consolem", CONSOLEM)):
        br = subprocess.run(["git", "-C", str(repo), "branch", "--show-current"], capture_output=True, text=True).stdout.strip()
        rv = subprocess.run(["git", "-C", str(repo), "rev-parse", "--short", "HEAD"], capture_output=True, text=True).stdout.strip()
        revs[name] = f"{br} {rv}"
    refs = [check(r, dump) for r in extract()]
    stats = {}
    for r in refs:
        stats[r["status"]] = stats.get(r["status"], 0) + 1
    json.dump({"revisions": revs, "stats": stats, "refs": refs}, open(HERE / "ngp-doc11-refs.json", "w"), ensure_ascii=False, indent=1)
    print("ревизии:", revs)
    print(f"ссылок с номером строки в разделах 3–5: {len(refs)}; итог: {stats}")
    for r in refs:
        extra = ""
        if r["status"] == "CONTENT_MISMATCH":
            extra = f" ожидалось /{r['expect']}/; найдено в строках {r['nearest_match_lines']}"
        if r["status"] != "OK" or dump:
            print(f"[{r['status']}] док.11:{r['doc_line']} {r['key']}{extra}")
        if dump and "excerpt" in r:
            for i, l in enumerate(r["excerpt"].splitlines()[:12], r["a"]):
                print(f"      {i}: {l[:150]}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
