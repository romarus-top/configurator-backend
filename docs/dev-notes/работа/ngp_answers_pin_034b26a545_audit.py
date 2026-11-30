#!/usr/bin/env python3
import difflib
import re
import subprocess
import sys
from collections import Counter, defaultdict
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
NGP = ROOT.parent / "ngp.axxon"
OLD = "64aaee1c65"
NEW = "034b26a545"
NOTE = ROOT / "docs/dev-notes/ngp-ответы-пин-034b26a545.md"


def git(rev, path=None):
    args = ["git", "-C", str(NGP), "show", f"{rev}:{path}" if path else rev]
    return subprocess.check_output(args, text=True)


def changed_files(prefix=""):
    args = ["git", "-C", str(NGP), "diff", "--name-only", OLD, NEW]
    if prefix:
        args += ["--", prefix]
    return subprocess.check_output(args, text=True).splitlines()


def public_protos(rev):
    cmake = git(rev, "BL/bl.grpc.proto/CMakeLists.txt")
    public = False
    result = []
    for line in cmake.splitlines():
        if "PUBLIC_SOURCES" in line:
            public = True
            continue
        if "INTERNAL_SOURCES" in line:
            public = False
        match = re.match(r"\s*(protos/\S+\.proto)", line)
        if public and match:
            result.append(match.group(1))
    return result


def rpc_count(rev, paths):
    total = 0
    by_service = Counter()
    for path in paths:
        text = git(rev, "BL/bl.grpc.proto/" + path)
        service = None
        for line in text.splitlines():
            found = re.match(r"\s*service\s+(\w+)", line)
            if found:
                service = found.group(1)
            if re.match(r"\s*rpc\s+\w+\s*\(", line):
                total += 1
                by_service[service or Path(path).stem] += 1
    return total, by_service


CLIENT_FIELDS = {
    "auth": "AuthenticationService",
    "config": "ConfigurationService",
    "kv": "SharedKVStorageService",
    "sec": "SecurityService",
    "tz": "TimeZoneManager",
}
SERVICES_BY_VAR = {"client"}


def used_rpcs():
    calls = {}
    for path in sorted((ROOT / "internal/ngp").glob("*.go")):
        if path.name.endswith("_test.go"):
            continue
        var_services = {}
        text = path.read_text(encoding="utf-8")
        for match in re.finditer(r"New(\w+)Client", text):
            var_services.setdefault("client", set()).add(match.group(1))
        patterns = [
            (r"\bclient\.(\w+)\s*\(", lambda m: var_services.get("client", set()), 1),
            (r"\bc\.(auth|config|kv|sec|tz)\.(\w+)\s*\(", lambda m: {CLIENT_FIELDS[m.group(1)]}, 2),
            (r"\bs\.client\.(\w+)\s*\(", lambda m: {"DomainNotifier"}, 1),
            (r"New(\w+)Client\([^)]*\)\.(\w+)\s*\(", lambda m: {m.group(1)}, 2),
        ]
        lines = text.splitlines()
        for number, line in enumerate(lines, 1):
            for pattern, service_fn, method_group in patterns:
                for match in re.finditer(pattern, line):
                    method = match.group(method_group)
                    for service in service_fn(match):
                        key = (service, method)
                        source = f"internal/ngp/{path.name}:{number}"
                        calls.setdefault(key, [])
                        if source not in calls[key]:
                            calls[key].append(source)
    return calls


IMPLEMENTATIONS = {
    ("AuthenticationService", "AuthenticateEx2"): ["BL/NativeBL/AuthenticateService.cpp"],
    ("AuthenticationService", "RenewSession2"): ["BL/NativeBL/AuthenticateService.cpp"],
    ("ConfigurationService", "ListUnitsStream"): ["BL/NativeBL/ConfigurationService.cpp", "BL/NativeBL/IpintListUnit.cpp"],
    ("ConfigurationService", "ListUnitsByAccessPointsStream"): ["BL/NativeBL/ConfigurationService.cpp", "BL/NativeBL/IpintListUnit.cpp"],
    ("ConfigurationService", "ChangeConfig"): ["BL/NativeBL/ConfigurationService.cpp", "BL/NativeBL/IpintChangeUnit.cpp", "BL/NativeBL/IpintConfiguratorHelper.cpp", "BL/NativeBL/IpintConfigurator_DeviceProperties.cpp"],
    ("SharedKVStorageService", "Commit"): ["BL/NativeBL/SharedKVStorageService.cpp"],
    ("SharedKVStorageService", "GetRecordsStream"): ["BL/NativeBL/SharedKVStorageService.cpp"],
    ("SecurityService", "CheckLogin"): ["BL/NativeBL/SecurityService.cpp"],
    ("SecurityService", "ListUserGlobalPermissions"): ["BL/NativeBL/SecurityService.cpp"],
    ("SecurityService", "GetRestrictedConfig"): ["BL/NativeBL/SecurityService.cpp"],
    ("TimeZoneManager", "GetTimeZone"): ["BL/NativeBL/TimeZonesManager.cpp"],
    ("ArchiveService", "FormatVolumes"): ["BL/NativeBL/ArchiveSupport.cpp"],
    ("ArchiveService", "GetVolumesState"): ["BL/NativeBL/ArchiveSupport.cpp"],
    ("DiscoveryService", "Probe"): ["BL/NativeBL/DiscoveryService.cpp"],
    ("DomainManager", "EnumerateNodes"): ["BL/NativeBL/DomainManager.cpp"],
    ("DomainManager", "AddNode"): ["BL/NativeBL/DomainManager.cpp"],
    ("DomainManager", "DropNode"): ["BL/NativeBL/DomainManager.cpp"],
    ("DomainService", "ListCameras"): ["BL/NativeBL/DomainService.cpp", "BL/NativeBL/NodeService.cpp", "BL/NativeBL/ComponentConverter.cpp"],
    ("DomainService", "BatchGetCameras"): ["BL/NativeBL/DomainService.cpp", "BL/NativeBL/NodeService.cpp", "BL/NativeBL/ComponentConverter.cpp"],
    ("DomainService", "GetCamerasByComponents"): ["BL/NativeBL/DomainService.cpp", "BL/NativeBL/NodeService.cpp", "BL/NativeBL/ComponentConverter.cpp"],
    ("GroupManager", "SetObjectsMembership"): ["BL/NativeBL/GroupManager.cpp"],
    ("GroupManager", "ChangeGroups"): ["BL/NativeBL/GroupManager.cpp"],
    ("GroupManager", "ListGroups"): ["BL/NativeBL/GroupManager.cpp"],
    ("LicenseService", "IsPossibleToLaunch"): ["BL/NativeBL/LicenseService.cpp"],
    ("FileSystemBrowser", "ListDirectory"): ["BL/NativeBL/FileSystemBrowser.cpp"],
    ("DomainNotifier", "PullEvents"): ["BL/NativeBL/DomainNotificationService.cpp", "BL/NativeBL/EventSupplier.cpp", "BL/NativeBL/EventSender.cpp"],
    ("DomainNotifier", "DisconnectEventChannel"): ["BL/NativeBL/DomainNotificationService.cpp", "BL/NativeBL/NotifierImpl.h"],
}

REFERENCE_RE = re.compile(r"\.\./ngp\.axxon/([A-Za-z0-9_./-]+):(\d+)(?:-(\d+))?")
DEFECT_CARDS = [
    "docs/dev-notes/дефект-ngp-вход-на-принятом-узле.md",
    "docs/dev-notes/дефект-ngp-форматирование-тома-с-ошибкой.md",
    "docs/dev-notes/дефект-ngp-камера-с-удалённым-хранилищем.md",
    "docs/dev-notes/дефект-ngp-удаление-хранилища-с-томами.md",
]


def reference_files():
    result = []
    for name in ["internal", "cmd", "tests", "docs/adr"]:
        for path in (ROOT / name).rglob("*"):
            if path.is_file() and ".git" not in path.parts:
                result.append(path)
    result.append(ROOT / "docs/dev-notes/компромиссы.md")
    result.extend(ROOT / name for name in DEFECT_CARDS)
    return sorted(set(result))


def references():
    result = []
    for path in reference_files():
        try:
            lines = path.read_text(encoding="utf-8").splitlines()
        except UnicodeDecodeError:
            continue
        for number, line in enumerate(lines, 1):
            for match in REFERENCE_RE.finditer(line):
                result.append({
                    "source": f"{path.relative_to(ROOT)}:{number}",
                    "path": match.group(1),
                    "old_start": int(match.group(2)),
                    "old_end": int(match.group(3) or match.group(2)),
                    "text": line.strip(),
                })
    return result


MANUAL_LINE_MAP = {
    ("CIS/SecurityManager/TokenManager.cpp", 52): (52, "текст_изменён_строка_сохранена"),
}


def map_reference(ref, changed):
    path = ref["path"]
    manual = MANUAL_LINE_MAP.get((path, ref["old_start"]))
    if manual:
        return manual[1], manual[0]
    old_lines = git(OLD, path).splitlines()
    if path not in changed:
        return "не_изменена", ref["old_start"]
    new_lines = git(NEW, path).splitlines()
    old_start = ref["old_start"]
    matcher = difflib.SequenceMatcher(a=old_lines, b=new_lines, autojunk=False)
    for tag, a1, a2, b1, b2 in matcher.get_opcodes():
        if tag == "equal" and a1 < old_start <= a2:
            return "сдвинута" if b1 + old_start - a1 != old_start else "точная", b1 + old_start - a1
    if old_start <= len(old_lines):
        needle = old_lines[old_start - 1].strip()
        candidates = [i for i, line in enumerate(new_lines, 1) if line.strip() == needle and needle]
        if len(candidates) == 1:
            return "текст_перенесён", candidates[0]
    return "смысл_проверить", None


REVERTS = {
    "ACR-69774": ("9e97b340c2", ["mmss/DeviceIpint_3/VideoChannelLeaseManager.cpp"]),
    "ACR-88791": ("9279d37a00", ["BL/NativeBL/SecurityService.cpp"]),
    "ACR-86934": ("030c21fbcf", ["mmss/DeviceIpint_3/CachedHistoryRequester.cpp"]),
    "ACR-89382": ("13d72e0ce3", ["mmss/HttpPlugin/ConverterHelpers.cpp"]),
    "ACR-89209": ("b9f18b2fcc", ["BL/NativeBL/LayoutManager.cpp", "BL/bl.grpc.proto/protos/axxonsoft/bl/layout/LayoutManager.proto"]),
}
DEFECT_ROOTS = {
    "ACR-89379": ["CIS/InfraServer/HostAgent.cpp", "CIS/InfraServer/ConfigRepo.cpp", "CIS/InfraServer/ConfigSnapshot.cpp", "CIS/InfraServer/VaultManager.cpp", "CIS/InfraServer/Domain.cpp"],
    "ACR-89594": ["BL/NativeBL/ArchiveSupport.cpp", "mmss/VideoFileSystem/newFS.cpp", "mmss/VideoFileSystem/AsyncVolume.cpp", "mmss/VideoFileSystem/Volume.cpp"],
    "ACR-89595": ["BL/NativeBL/BatchLoader.h", "BL/NativeBL/BatchLoader.cpp", "BL/NativeBL/ConfigurationService.cpp"],
    "ACR-85002": ["BL/NativeBL/ArchiveConfigurator.cpp"],
}


def print_reverts_and_defects():
    print("== Откаты ==")
    changed = set(changed_files())
    for task, (original, paths) in REVERTS.items():
        present = subprocess.run(
            ["git", "-C", str(NGP), "merge-base", "--is-ancestor", original, OLD],
            check=False,
        ).returncode == 0
        altered = [path for path in paths if path in changed]
        print(f"{task} | исходный_коммит={original} | в_старом_пине={str(present).lower()} | ключевые_файлы_с_итоговой_разницей={', '.join(altered) or 'нет'}")
    print("== Дефекты ==")
    for task, paths in DEFECT_ROOTS.items():
        log = subprocess.check_output(
            ["git", "-C", str(NGP), "log", "--format=%H", f"{OLD}..{NEW}", "--grep=" + task, "-i"],
            text=True,
        ).splitlines()
        altered = [path for path in paths if path in changed]
        print(f"{task} | коммитов_с_номером={len(log)} | ключевые_файлы_причины_изменены={', '.join(altered) or 'нет'}")


def print_inventory():
    old_public = public_protos(OLD)
    new_public = public_protos(NEW)
    old_count, _ = rpc_count(OLD, old_public)
    new_count, _ = rpc_count(NEW, new_public)
    print("== Ревизии и количества ==")
    print(f"публичных_proto: {OLD}={len(old_public)} {NEW}={len(new_public)}")
    print(f"публичных_RPC: {OLD}={old_count} {NEW}={new_count}")
    print(f"NativeBL_изменённых_файлов: {len(changed_files('BL/NativeBL'))}")
    calls = used_rpcs()
    print(f"используемых_RPC: {len(calls)}")
    print("== Используемые RPC и изменённые файлы реализации ==")
    changed = set(changed_files("BL/NativeBL"))
    for key in sorted(calls):
        files = IMPLEMENTATIONS.get(key)
        if files is None:
            raise RuntimeError(f"нет карты реализации для {key}")
        altered = [path for path in files if path in changed]
        print(f"{key[0]}.{key[1]} | {', '.join(calls[key])} | изменённые: {', '.join(altered) or 'нет'}")
    print_reverts_and_defects()
    refs = references()
    print("== Ссылки на NGP ==")
    print(f"ссылок_всего: {len(refs)}")
    by_path = Counter(ref["path"] for ref in refs)
    print(f"уникальных_файлов_NGP: {len(by_path)}")
    changed = set(changed_files())
    affected = [ref for ref in refs if ref["path"] in changed]
    print(f"ссылок_в_изменённых_файлах: {len(affected)}")
    statuses = Counter()
    grouped = defaultdict(list)
    mapping_cache = {}
    for ref in affected:
        key = (ref["path"], ref["old_start"], ref["old_end"])
        if key not in mapping_cache:
            mapping_cache[key] = map_reference(ref, changed)
        status, new_line = mapping_cache[key]
        statuses[status] += 1
        old_link = f"../ngp.axxon/{ref['path']}:{ref['old_start']}"
        new_link = "?"
        if new_line is not None:
            new_link = f"../ngp.axxon/{ref['path']}:{new_line}"
            if ref["old_end"] != ref["old_start"]:
                old_link += f"-{ref['old_end']}"
                new_link += f"-{new_line + ref['old_end'] - ref['old_start']}"
        grouped[(status, old_link, new_link)].append(ref["source"])
    print("статусы_ссылок: " + " ".join(f"{key}={value}" for key, value in sorted(statuses.items())))
    print(f"уникальных_ссылок_в_изменённых_файлах: {len(grouped)}")
    for (status, old_link, new_link), sources in sorted(grouped.items(), key=lambda item: (item[0][1], item[0][0])):
        print(f"{status} | {old_link} -> {new_link} | источники: {', '.join(sources)}")
    commits = subprocess.check_output(["git", "-C", str(NGP), "rev-list", "--count", f"{OLD}..{NEW}"], text=True).strip()
    print(f"коммитов_между_ревизиями: {commits}")
    http_text = (NGP / "mmss/HttpPlugin").rglob("*.cpp")
    required_comment = sum(path.read_text(encoding="utf-8").count("required_comment") for path in http_text)
    print(f"required_comment_в_HTTP_plugin: {required_comment}")


ALIASES = {
    "NBL": "BL/NativeBL",
    "NBC": "BL/NativeBL.common",
    "P": "BL/bl.grpc.proto/protos/axxonsoft/bl",
    "IS": "CIS/InfraServer",
    "SEC": "CIS/SecurityManager",
    "JWT": "CIS/SecurityManagerCommon",
    "V": "Vendor/RuntimeConfig",
    "M": "mmss",
}
NGP_LINK_RE = re.compile(r"(?:(64aaee1c65):)?\b(NBL|NBC|P|IS|SEC|JWT|V|M)/([A-Za-z0-9_./-]+):(\d+)(?:-(\d+))?")
LOCAL_LINK_RE = re.compile(r"\b((?:internal|tests|scripts|docs)/[A-Za-z0-9_./\-\u0400-\u04ff]+):(\d+)(?:-(\d+))?")
AUDIT_LINK_RE = re.compile(r"\bAUDIT:(\d+)(?:-(\d+))?")

ANCHORS = [
    (NEW, "BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto", 337, "AE_ACFA_ACTION = 103"),
    (NEW, "BL/bl.grpc.proto/protos/axxonsoft/bl/maps/MapService.proto", 509, "view.home"),
    (NEW, "BL/NativeBL/IpintChangeUnit.cpp", 655, "removeCodecProperties(oldCodecInfo.properties"),
    (NEW, "BL/NativeBL/IpintChangeUnit.cpp", 865, "ChangeVideoStream"),
    (NEW, "BL/NativeBL/IpintConfigurator_DeviceProperties.cpp", 50, "mainConf.macAddress = mac->value_string()"),
    (NEW, "BL/NativeBL/AuthMetadataProcessor.cpp", 161, "JWT::CheckTimeWindow"),
    (NEW, "BL/NativeBL/AuthMetadataProcessor.cpp", 215, "issuer == m_currentNodeName"),
    (NEW, "CIS/SecurityManagerCommon/src/JWT.cpp", 407, "now > exp + leeway"),
    (NEW, "CIS/SecurityManagerCommon/src/JWT.cpp", 410, "iat > now + leeway"),
    (NEW, "Vendor/RuntimeConfig/src/Envar.cpp", 1456, "DEFAULT_AUTH_TOKEN_LEEWAY_SEC = 60"),
    (NEW, "BL/NativeBL/EventSender.cpp", 99, "UnpackTo"),
    (NEW, "BL/NativeBL/LicenseService.cpp", 557, "IsPossibleToLaunchHandler"),
    (NEW, "BL/NativeBL/audit/src/AuditController.cpp", 216, "CAuditController::AcfaAction"),
    (NEW, "mmss/MMServer/StorageVolume.cpp", 174, "VS_Unmounting"),
    (NEW, "CIS/SecurityManager/TokenManager.cpp", 52, "JWT::UtcNow()"),
    (NEW, "CIS/InfraServer/ConfigSnapshot.cpp", 130, "known->second == ConfigCodec::VersionIdFromStored"),
    (NEW, "CIS/InfraServer/VaultManager.cpp", 1080, "DeferredInit()"),
    (NEW, "BL/NativeBL/BatchLoader.h", 185, "auto& state = m_custom[id]"),
    (NEW, "BL/NativeBL/BatchLoader.cpp", 529, "state.second->FlushChangedState(ch)"),
    (NEW, "BL/NativeBL/ArchiveSupport.cpp", 1173, "Format(DEFAULT_BLOCK_SIZE_IN_MEGABYTES, false)"),
    (NEW, "mmss/VideoFileSystem/AsyncVolume.cpp", 677, "if (bStop)"),
    (NEW, "BL/NativeBL/ArchiveConfigurator.cpp", 1209, "for (auto& it : volumes)"),
    (NEW, "BL/NativeBL/ArchiveConfigurator.cpp", 2906, "volumes.erase(it)"),
    (NEW, "BL/NativeBL/ConfigurationService.cpp", 2504, "loader.FlushChangedStates"),
    (NEW, "BL/NativeBL/ConfigurationService.cpp", 2784, "if (!req.force_add_units())"),
    (NEW, "BL/NativeBL/IpintConfiguratorHelper.cpp", 1011, "AcquireExistingState<ArchiveConfigState>"),
    (OLD, "CIS/SecurityManager/TokenManager.cpp", 52, "second_clock::universal_time()"),
]


def verify_note():
    print("== Самопроверка заметки ==")
    discrepancies = []
    text = NOTE.read_text(encoding="utf-8")
    lines = text.splitlines()
    checked_anchors = 0
    for rev, path, number, expected in ANCHORS:
        content = git(rev, path).splitlines()
        actual = content[number - 1] if number <= len(content) else ""
        if expected not in actual:
            discrepancies.append(f"опора {rev}:{path}:{number}: нет {expected!r} в {actual!r}")
        checked_anchors += 1
    link_count = 0
    for match in NGP_LINK_RE.finditer(text):
        old, alias, relative, start, end = match.groups()
        rev = OLD if old else NEW
        path = f"{ALIASES[alias]}/{relative}"
        first, last = int(start), int(end or start)
        content = git(rev, path).splitlines()
        if first < 1 or last < first or last > len(content):
            discrepancies.append(f"ссылка вне файла {match.group(0)}")
            continue
        link_count += 1
        print(f"ссылка {match.group(0)} => {content[first - 1].strip()}")
    for match in AUDIT_LINK_RE.finditer(text):
        first, last = int(match.group(1)), int(match.group(2) or match.group(1))
        output_path = ROOT / "docs/dev-notes/работа/ngp_answers_pin_034b26a545_audit.out.txt"
        output_lines = output_path.read_text(encoding="utf-8").splitlines() if output_path.exists() else []
        if first < 1 or last < first or last > len(output_lines):
            discrepancies.append(f"ссылка вне вывода аудита {match.group(0)}")
        link_count += 1
    for match in LOCAL_LINK_RE.finditer(text):
        relative, start, end = match.groups()
        path = ROOT / relative
        if not path.is_file():
            discrepancies.append(f"нет локального файла {relative}")
            continue
        content = path.read_text(encoding="utf-8").splitlines()
        first, last = int(start), int(end or start)
        if first < 1 or last < first or last > len(content):
            discrepancies.append(f"локальная ссылка вне файла {match.group(0)}")
        link_count += 1
    required = [
        "публичных proto и 406 RPC",
        "27 RPC",
        "583 ссылки",
        "65 сдвинуты",
        "ACR-89379",
        "ACR-89594",
        "ACR-89595",
        "ACR-85002",
        "## 6. Итог для планировщика",
        "## 7. Открытые вопросы",
    ]
    for phrase in required:
        if phrase not in text:
            discrepancies.append(f"в заметке нет фразы {phrase!r}")
    changed = set(changed_files())
    seen = set()
    for ref in references():
        if ref["path"] not in changed:
            continue
        key = (ref["path"], ref["old_start"], ref["old_end"])
        if key in seen:
            continue
        seen.add(key)
        status, new_line = map_reference(ref, changed)
        if status == "точная":
            continue
        alias, alias_root = next((name, root) for name, root in ALIASES.items() if ref["path"].startswith(root + "/"))
        relative = ref["path"][len(alias_root) + 1:]
        old_range = str(ref["old_start"])
        new_range = str(new_line)
        if ref["old_end"] != ref["old_start"]:
            old_range += f"-{ref['old_end']}"
            new_range += f"-{new_line + ref['old_end'] - ref['old_start']}"
        old_link = f"64aaee1c65:{alias}/{relative}:{old_range}"
        new_link = f"{alias}/{relative}:{new_range}"
        if old_link not in text or new_link not in text:
            discrepancies.append(f"в таблице нет переноса {old_link} -> {new_link}")
    forbidden = re.findall(r"\b(?:осуществляется|данный|настоящий|функционал|оптимизация)\b|в рамках|в целях", text, flags=re.I)
    if forbidden:
        discrepancies.append("канцелярит: " + ", ".join(sorted(set(forbidden))))
    if "Будет заполнено после запуска скрипта" in text:
        print("самопроверка_раздел_ещё_не_заполнен=1")
    print(f"опор: {checked_anchors}")
    print(f"ссылок_проверено: {link_count}")
    print(f"переносов_проверено: {sum(1 for ref in seen if map_reference({'path': ref[0], 'old_start': ref[1], 'old_end': ref[2]}, changed)[0] != 'точная')}")
    print(f"расхождений: {len(discrepancies)}")
    for item in discrepancies:
        print("РАСХОЖДЕНИЕ:", item)
    if discrepancies:
        raise SystemExit(1)


def main():
    print_inventory()
    verify_note()


if __name__ == "__main__":
    main()
