#!/usr/bin/env python3
"""Самопроверка docs/dev-notes/ngp-ответы-1.3б-возможности.md (Н-102…Н-112).

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_p13b_caps_audit.py > docs/dev-notes/работа/ngp_answers_p13b_caps_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-1.3б-возможности.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "NBC": "../ngp.axxon/BL/NativeBL.common/include/common",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "SM": "../ngp.axxon/CIS/SecurityManager",
    "SMC": "../ngp.axxon/CIS/SecurityManagerCommon",
    "SS": "../ngp.axxon/mmss/StorageSettings",
    "VFS": "../ngp.axxon/mmss/VideoFileSystem",
    "OS": "../ngp.axxon/mmss/ObjectStorage",
    "IO": "../ngp.axxon/Primitives/ngp_io",
    "C": "../consolem",
}

ANCHORS = [
    ("P/groups/GroupManager.proto", 50, "repeated Group changed_groups_info"),
    ("NBL/GroupManager.cpp", 427, "const std::string newParent"),
    ("NBL/GroupManager.cpp", 439, "PRelation relation"),
    ("NBL/GroupManager.cpp", 446, "if (!newRelationExists)"),
    ("NBL/GroupsHelper.cpp", 34, "TChildrenRange range"),
    ("IS/GlobalManager.h", 81, "CheckExistence(rel->Parent)"),
    ("IS/GlobalManager.h", 84, "m_snapshot.AreRelatives"),
    ("IS/GlobalSnapshot.h", 321, "bool AreRelatives"),
    ("NBC/SafeWaitAsyncExec.h", 32, "grpc::StatusCode::INTERNAL"),
    ("NBL/GroupManager.cpp", 570, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("IS/ConfigRepo.cpp", 841, "for (const auto& packet : packets)"),
    ("NBL/EventTransform.cpp", 1772, "out.set_name"),
    ("P/events/Events.proto", 82, "ET_SharedConfigChangedEvent = 80"),
    ("NBL/DomainNotificationService.cpp", 64, "ET_SharedConfigChangedEvent"),
    ("NBL/TopologyProvider.cpp", 276, "addGroupMembershipChangedEvents"),
    ("SM/ObjrefGetters.h", 40, "GetSharedRepository"),
    ("NBL/MacrosHolder.cpp", 111, "m_sharedDb(CSharedRepoGetter"),
    ("NBL/LogicService.cpp", 515, "m_macroHolder->GetConfig"),
    ("NBL/LayoutManager.cpp", 793, "m_sharedDb(CSharedRepoGetter"),
    ("NBL/MapService.cpp", 1519, "m_sharedDb(CSharedRepoGetter"),
    ("NBL/GroupsProvider.cpp", 108, "SubscribeShared"),
    ("SM/SecurityManagerImpl.cpp", 748, "m_sharedRepo(CSharedRepoGetter"),
    ("NBL/SecurityService.cpp", 3464, "sm->GetRoles"),
    ("NBL/SecurityService.cpp", 3510, "sm->GetUsers"),
    ("NBL/DomainManager.cpp", 435, "InfraServer::E_REMOVING"),
    ("IS/Operations.cpp", 40, "m_ticketArchive->AddTickets"),
    ("SMC/include/SecurityManagerCommon/JWT.h", 48, '"iss": "Node1"'),
    ("SM/TokenManager.cpp", 48, "claims.Issuer = m_issuerId"),
    ("SM/SecurityManagerImpl.cpp", 699, "CreateTokenManager"),
    ("SM/SecurityManagerImpl.cpp", 862, "getTokenManager()->IssueToken"),
    ("NBL/DomainManager.cpp", 82, "out.set_name(status.HostName"),
    ("NBL/DomainManager.cpp", 95, "NativeBLEndpoints"),
    ("P/domain/Domain.proto", 531, "current node provides"),
    ("NBL/DomainService.cpp", 460, "set_computer_name"),
    ("IS/HostAgent.cpp", 1205, "NameValueList_var params"),
    ("P/config/FileSystemBrowser.proto", 40, "uint64 free_bytes"),
    ("NBL/FileSystemBrowser.cpp", 290, "m_fsBrowser->GetSpace"),
    ("IS/FileBrowser.cpp", 2396, "ensureDirectory"),
    ("IS/FileBrowser.cpp", 2404, "ret.free = info.free"),
    ("NBL/FileSystemBrowser.cpp", 123, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/ArchiveConfigurator.cpp", 1433, "ResizeVolumeFile"),
    ("NBL/ArchiveConfigurator.cpp", 341, "CONFIG_ERROR_UNKNOWN"),
    ("OS/src/FileStorageVolumeOps.cpp", 476, "info.free < vi.MaxVolumeSizeBytes"),
    ("OS/src/FileStorageVolumeOps.cpp", 480, "VolumeErrc::no_space"),
    ("NBL/ArchiveConfigurator.cpp", 1335, "volume.bReadOnly"),
    ("NBL/ArchiveConfigurator.cpp", 1599, "objectStorageVolumeSettings.readOnly"),
    ("NBL/ArchiveConfigurator.cpp", 2825, "volume.bReadOnly ="),
    ("NBL/ArchiveConfigurator.cpp", 1469, "objectStorageVolumeSettings.readOnly ="),
    ("NBL/ArchiveConfigurator.cpp", 1970, "PROP_READ_ONLY"),
    ("NBL/ArchiveConfigurator.cpp", 1990, "PROP_READ_ONLY"),
    ("P/archive/ArchiveSupport.proto", 379, "bool readonly"),
    ("NBL/ArchiveSupport.cpp", 125, "set_readonly"),
    ("VFS/ObjectStorageVolumeAdaptor.cpp", 369, "if (m_readOnly)"),
    ("VFS/ObjectStorageVolumeAdaptor.cpp", 371, "MountReadOnly"),
    ("P/archive/ArchiveVolumeService.proto", 42, "rpc ProbeVolume"),
    ("P/config/FileSystemBrowser.proto", 140, "rpc ListDirectory"),
    ("IS/FileBrowser.cpp", 2240, "fs->ListDirectory"),
    ("NBL/ArchiveVolumeService.cpp", 83, "TODO: block volume part"),
    ("NBL/ArchiveVolumeService.cpp", 163, "set_label"),
    ("NBL/ArchiveVolumeService.cpp", 183, "MountReadOnly"),
    ("NBL/ArchiveConfigurator.cpp", 1441, "!volumeSize && !needFormat"),
    ("NBL/ArchiveConfigurator.cpp", 1664, "if (needFormat)"),
    ("NBL/ArchiveVolumeService.cpp", 211, "BoundaryLookup"),
    ("P/archive/ArchiveVolumeService.proto", 34, "create_time"),
    ("OS/src/GenericVolume.cpp", 1138, "vi.CreatedAt"),
    ("NBL/ArchiveSupport.cpp", 498, "StorageSource_var"),
    ("P/archive/ArchiveSupport.proto", 199, "string access_point"),
    ("IO/src/ParseURI.cpp", 348, "if (!share)"),
    ("IO/src/ParseURI.cpp", 349, "SMBDiscoveryConnection is not implemented"),
    ("NBL/FileSystemBrowser.cpp", 152, "PERMISSIONS_ERROR"),
    ("NBL/FileSystemBrowser.cpp", 187, "FSError::NOT_FOUND"),
    ("IS/FileBrowser.cpp", 1276, "PermissionError"),
    ("NBL/ArchiveConfigurator.cpp", 1474, "PROP_AES_KEY"),
    ("NBL/ArchiveConfigurator.cpp", 2485, "PROP_AES_KEY"),
    ("NBL/ArchiveConfigurator.cpp", 2489, "size_bytes(32)"),
    ("NBL/ArchiveConfigurator.cpp", 2490, "AES-256-GCM"),
    ("SS/StorageSettings.cpp", 297, "FillUserCipherInfoFromAES"),
    ("SS/StorageSettings.cpp", 604, "PROP_USER_CIPHER_INFO"),
    ("NBL/ArchiveConfigurator.cpp", 2039, "PROP_AES_KEY"),
    ("NBL/ArchiveVolumeService.cpp", 225, "invalid_cipher_key"),
    ("P/archive/ArchiveSupport.proto", 388, "is_encrypted"),
    ("NBL/ArchiveSupport.cpp", 132, "set_is_encrypted"),
    ("VFS/ObjectStorageVolumeAdaptor.cpp", 1105, "invalid_cipher_key"),
    ("NBL/ArchiveConfigurator.cpp", 2888, "volumes.erase"),
    ("NBL/ArchiveConfigurator.cpp", 2890, "PROP_REMOVE_VOLUME_FILE"),
    ("NBL/ArchiveConfigurator.cpp", 2906, "volumes.erase"),
    ("NBL/ArchiveConfigurator.cpp", 2908, "needEraseVolumeData"),
    ("NBL/ArchiveConfigurator.cpp", 1194, "PROP_REMOVE_VOLUME_FILE"),
    ("NBL/ArchiveConfigurator.cpp", 1205, "eraseVolumeData"),
    ("NBL/ArchiveConfigurator.cpp", 1209, "for (auto& it : volumes)"),
    ("NBL/EventTransform.cpp", 1730, "RT_LOCAL"),
    ("P/events/Events.proto", 1128, "message ArchiveChangedEvent"),
    ("docs/dev-notes/дефект-ngp-удаление-хранилища-с-томами.md", 63, "затем само хранилище"),
    ("OS/src/Volume.cpp", 45, "VI_UUID"),
    ("OS/src/Volume.cpp", 60, "Parameters.ToJson"),
    ("OS/RawVolume.h", 109, "std::string VolumeLabel"),
    ("NBL/ArchiveVolumeService.cpp", 163, "resp.set_label"),
    ("NBL/ArchiveConfigurator.cpp", 1684, "vtp.VolumeLabel"),
    ("NBL/ArchiveConfigurator.cpp", 1852, "containerNameKeys.push_back(PATH)"),
    ("VFS/ObjectStorageFS.cpp", 1239, 'AddLabel("origin", m_archiveName)'),
    ("VFS/ObjectStorageVolumeAdaptor.cpp", 1196, "DeviceIpint.1/SourceEndpoint.video"),
    ("SS/StorageSettings.h", 162, "std::wstring sFileName"),
    ("NBL/ArchiveConfigurator.cpp", 354, "pVolume->Format(blockSizeBytes, false)"),
    ("VFS/VolumeImpl.h", 151, "SContextInfo theContextInfo"),
    ("VFS/VFS.h", 219, "gContextUID"),
    ("VFS/VFS.h", 220, "gSourceUIDs"),
    ("IS/FileBrowser.cpp", 2151, "fs->IsExist(path)"),
    ("IS/FileBrowser.cpp", 2140, "std::regex_constants::icase"),
    ("IO/src/ParseURI.cpp", 161, "smb_uri ="),
    ("IO/src/ParseURI.cpp", 169, "unc_extended_with_credentials ="),
    ("IO/src/ParseURI.cpp", 381, "char_type('/')"),
    ("IS/FileBrowser.cpp", 2173, "p.path.is_absolute()"),
    ("NBL/FileSystemBrowser.cpp", 202, "FSError::INVALID_PATH"),
    ("IS/FileBrowser.cpp", 2210, "isEmpty(path)"),
    ("IS/FileBrowser.cpp", 2494, "listMountedDevices"),
    ("NBL/FileSystemBrowser.cpp", 187, "FSError::NOT_FOUND"),
    ("NBL/ArchiveConfigurator.cpp", 1433, "ResizeVolumeFile"),
    ("IO/src/nix_io.cpp", 246, "ftruncate64"),
    ("IO/src/win_io.cpp", 1111, "SetEndOfFile"),
    ("IO/src/smb2_io.cpp", 299, "smb2_ftruncate"),
    ("VFS/Volume.cpp", 2489, "if (bWipe)"),
    ("OS/src/FileStorageVolumeOps.cpp", 485, "vs.AvailableSizeBytes = vi.MaxVolumeSizeBytes"),
    ("OS/src/GenericVolume.cpp", 1291, "vs.AvailableSizeBytes = vi.MaxVolumeSizeBytes - vs.UsedSizeBytes"),
    ("NBL/FileSystemBrowser.cpp", 272, "ForwardRequestToRemoteNode"),
    ("NBL/FileSystemBrowser.cpp", 290, "m_fsBrowser->GetSpace"),
    ("IS/FileBrowser.cpp", 2399, "p.fs->Space"),
]

REQUIRED = [
    "## 1. Н-102.",
    "## 2. Н-103.",
    "## 3. Н-104.",
    "## 4. Н-105.",
    "## 5. Н-106.",
    "## 6. Н-107.",
    "## 7. Н-108.",
    "## 8. Н-109.",
    "## 9. Н-110.",
    "## 10. Н-111.",
    "## 11. Н-112.",
    "## 12. Итог для планировщика",
    "## 14. Проверить на стенде: сводный список",
    'absent: "unsupported"',
    "SMBDiscoveryConnection is not implemented",
    "keyRequired = is_encrypted && !is_valid_encrypted_key",
    "recordsVisible",
    "VolumeLabel",
    "ftruncate64",
    "physicalFreeBytes",
    "LAST_VOLUME",
    "ACR-85002",
]


def expand(path):
    for key in sorted(ABBR, key=len, reverse=True):
        if path.startswith(key + "/"):
            return ABBR[key] + path[len(key):]
    return path


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as handle:
        return handle.read().splitlines()


def anchors():
    print("== Опорные утверждения ==")
    bad = 0
    for path, line, expected in ANCHORS:
        lines = read(expand(path))
        got = lines[line - 1] if line <= len(lines) else ""
        ok = expected in got
        bad += not ok
        suffix = "" if ok else f" | есть: {got.strip()[:100].rstrip()}"
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {expected}{suffix}")
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def links():
    print("== Ссылки заметки ==")
    text = read(os.path.relpath(NOTE, ROOT))
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|js))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for note_line, line in enumerate(text, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            start = int(match.group(2))
            end = int(match.group(3) or start)
            total += 1
            full = os.path.join(ROOT, last)
            if not os.path.isfile(full):
                bad += 1
                print(f"[нет файла] заметка:{note_line} {last}")
                continue
            source = read(last)
            if start > end or end > len(source):
                bad += 1
                print(f"[вне файла] заметка:{note_line} {last}:{start}-{end} (строк {len(source)})")
                continue
            print(f"заметка:{note_line} {last}:{start}{'-' + str(end) if end != start else ''} | {source[start - 1].strip()[:100].rstrip()}".rstrip())
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}\n")
    return bad, total


def structure():
    print("== Структура и язык ==")
    text = open(NOTE, encoding="utf-8").read()
    bad = 0
    questions = len(re.findall(r"^## (?:[1-9]|1[01])\. Н-", text, re.M))
    consequences = text.count("### Что значит для адаптера и поддельн")
    stands = text.count("### Проверить на стенде")
    print(f"Вопросов: {questions}; разделов следствий: {consequences}; подразделов стенда: {stands}")
    if questions != 11 or consequences != 11 or stands != 11:
        bad += 1
    for required in REQUIRED:
        ok = required in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {required}")
    placeholders = re.findall(r"@@[A-Z]+@@", text)
    print(f"Незаполненных чисел: {len(placeholders)}")
    bad += len(placeholders)
    forbidden = re.findall(r"\b(?:осуществляется|в целях|данный|настоящий|в рамках|функционал|оптимизация)\b", text, re.I)
    print(f"Запрещённых слов: {len(forbidden)}")
    if forbidden:
        print(" ".join(forbidden))
        bad += len(forbidden)
    readme = read("docs/dev-notes/README.md")
    row = any("ngp-ответы-1.3б-возможности.md" in line and "ngp_answers_p13b_caps_audit.py" in line for line in readme)
    print(f"[{'ok' if row else 'НЕТ'}] строка оглавления")
    bad += not row
    print(f"Структурных расхождений: {bad}\n")
    return bad


if __name__ == "__main__":
    failures = anchors()
    link_failures, link_count = links()
    failures += link_failures + structure()
    print(f"ИТОГ: опор {len(ANCHORS)}, ссылок-диапазонов {link_count}, расхождений {failures}")
