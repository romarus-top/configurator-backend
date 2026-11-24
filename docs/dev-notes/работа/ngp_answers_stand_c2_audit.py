#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-стенд-с2.md.

1. Опорные утверждения: ожидаемый текст есть в указанной строке.
2. Обязательные разделы, ответы и схема повторов присутствуют.
3. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.
4. В proto SharedKV объявлены четыре RPC.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_stand_c2_audit.py > docs/dev-notes/работа/ngp_answers_stand_c2_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-стенд-с2.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "SM": "../ngp.axxon/CIS/SecurityManager",
    "CU": "../ngp.axxon/Primitives/ConsulUtils",
    "RC": "../ngp.axxon/Vendor/RuntimeConfig",
}

ANCHORS = [
    ("docs/dev-notes/С-ЧТЕН-находки.md", 147, "Чтение отдало ревизию `7620.0.0.0.0`"),
    ("internal/standreset/kv.go", 22, "kvResetAttempts = 5"),
    ("internal/standreset/kv.go", 114, "for range kvResetAttempts"),
    ("internal/standreset/kv.go", 115, "prev, revision"),
    ("internal/standreset/kv.go", 119, "KVGet(ctx, nil, true)"),
    ("internal/standreset/kv.go", 125, "record.Key != StateKey"),
    ("internal/standreset/kv.go", 136, "KVCommitBatch"),
    ("internal/standreset/kv.go", 145, "всё время меняется другим экземпляром"),
    ("NBL/SharedKVStorageService.cpp", 81, "GetAllNames"),
    ("NBL/SharedKVStorageService.cpp", 116, "GetChangedConfig"),
    ("NBL/SharedKVStorageService.cpp", 198, "BatchGetRecordsStreamHandler"),
    ("NBL/SharedKVStorageService.cpp", 208, "req.items_size() == 0"),
    ("NBL/SharedKVStorageService.cpp", 228, "r.revision()"),
    ("NBL/SharedKVStorageService.cpp", 231, "loadRecordsIfChanged"),
    ("NBL/SharedKVStorageService.cpp", 247, "set_revision(packet.Version.Id.in())"),
    ("NBL/SharedKVStorageService.cpp", 178, "loadRecordsIfChanged"),
    ("NBL/SharedKVStorageService.cpp", 278, "p.Mask = nis::CONF_MAIN"),
    ("NBL/SharedKVStorageService.cpp", 293, "m_sharedRepo->Commit"),
    ("NBL/SharedKVStorageService.cpp", 302, "XRetry"),
    ("NBL/SharedKVStorageService.cpp", 306, "XInconsistentChangeSet"),
    ("NBL/SharedKVStorageService.cpp", 310, "XCurrentStateChanged"),
    ("IS/ConfigRepo.cpp", 494, "GetChangedConfig"),
    ("IS/ConfigRepo.cpp", 497, "WithFillConfig"),
    ("IS/ConfigRepo.cpp", 504, "EIsNotChanged"),
    ("IS/ConfigSnapshot.cpp", 190, "m_backend->Load()"),
    ("IS/ConfigSnapshot.cpp", 191, "StartWatch"),
    ("IS/ConfigSnapshot.cpp", 222, "GetNames"),
    ("IS/ConfigSnapshot.cpp", 227, "m_cache"),
    ("IS/ConfigSnapshot.cpp", 271, "m_cache.find"),
    ("IS/ConfigSnapshot.cpp", 278, "std::strcmp(cachedVersion, previous)"),
    ("IS/ConfigSnapshot.cpp", 281, "CopyPacketWithMask"),
    ("IS/ConfigSnapshot.cpp", 308, "m_backend->Commit"),
    ("IS/ConfigSnapshot.cpp", 311, "ApplyLocalCommit"),
    ("IS/ConfigSnapshot.cpp", 383, "CopyVersions"),
    ("IS/ConfigSnapshot.cpp", 393, "incomingVersion != it->second"),
    ("IS/ConfigSnapshot.cpp", 394, "XCurrentStateChanged"),
    ("IS/ConfigSnapshot.cpp", 396, "incomingVersion.empty()"),
    ("IS/ConfigSnapshot.cpp", 421, "request.removedKeys.reserve"),
    ("IS/ConfigSnapshot.cpp", 423, "PacketKeyChecked(removed.ServiceName)"),
    ("IS/ConfigSnapshot.cpp", 431, "Changeset has duplicate packets"),
    ("IS/ConfigSnapshot.cpp", 460, "storageResult.removedKeys"),
    ("IS/ConfigSnapshot.cpp", 477, "VersionIdFromStored"),
    ("IS/ConfigSnapshot.cpp", 496, "old->second = std::move(next)"),
    ("IS/ConfigSnapshot.cpp", 505, "m_revision = storageResult.revision"),
    ("IS/ConfigSnapshot.cpp", 583, "IsStaleRevision"),
    ("IS/ConfigSnapshot.cpp", 619, "snapshot.fullReplace"),
    ("IS/ConfigSnapshot.cpp", 623, "m_revision = std::move(snapshot.revision)"),
    ("IS/ConfigBackendConsul.cpp", 24, "std::stoll(version)"),
    ("IS/ConfigBackendConsul.cpp", 54, "rec.ModifyIndex"),
    ("IS/ConfigBackendConsul.cpp", 112, "m_store.LoadRecords()"),
    ("IS/ConfigBackendConsul.cpp", 118, "m_persistence->Load()"),
    ("IS/ConfigBackendConsul.cpp", 123, "m_lastIndex = list.index"),
    ("IS/ConfigBackendConsul.cpp", 140, "m_store.ExecTransaction"),
    ("IS/ConfigBackendConsul.cpp", 144, "XConfigBackendConflict"),
    ("IS/ConfigBackendConsul.cpp", 149, "m_lastIndex = transactionResult.index"),
    ("IS/ConfigBackendConsul.cpp", 174, "RecordsToSnapshot(transactionResult.records"),
    ("IS/ConfigBackendConsul.cpp", 194, "it->version = std::move(part.version)"),
    ("IS/ConfigBackendConsul.cpp", 202, "void PullReplicas() override {}"),
    ("IS/ConfigBackendConsul.cpp", 208, "subscribeLocked"),
    ("IS/ConfigBackendConsul.cpp", 276, "m_store.MonitorChanges"),
    ("IS/ConfigBackendConsul.cpp", 290, "m_store.LoadRecords"),
    ("IS/ConfigBackendConsul.cpp", 304, "if (!error.empty())"),
    ("IS/ConfigBackendConsul.cpp", 320, "m_persistence->Store"),
    ("IS/ConfigBackendConsul.cpp", 325, "handler(RecordsToSnapshot"),
    ("IS/ConfigRepo.cpp", 668, "m_commitMutex"),
    ("IS/ConfigRepo.cpp", 675, "m_snapshot->Commit"),
    ("IS/ConfigRepo.cpp", 682, "Commit conflict"),
    ("IS/ConfigRepo.cpp", 683, "XCurrentStateChanged"),
    ("IS/ConfigRepo.cpp", 687, "Commit retry"),
    ("IS/ConfigRepo.cpp", 688, "XRetry"),
    ("IS/ConfigRepo.cpp", 692, "Commit inconsistent"),
    ("IS/ConfigRepo.cpp", 693, "XInconsistentChangeSet"),
    ("IS/ConfigRepo.cpp", 695, "XCurrentStateChanged"),
    ("IS/ConfigRepo.cpp", 702, "XFailed"),
    ("IS/ConfigRepo.cpp", 724, "SynchronizeFromPeers"),
    ("IS/ConfigRepo.cpp", 729, "m_snapshot->SynchronizeFromPeers"),
    ("IS/ConfigRepo.cpp", 732, "ApplyExternalStorageChange"),
    ("IS/ConfigRepo.cpp", 737, "m_snapshot->Reload"),
    ("IS/ConfigBackendHg.cpp", 190, "XConfigBackendRetry"),
    ("IS/SharedDatabaseManager.cpp", 264, "CreateConfigRepository"),
    ("IS/SharedDatabaseManager.cpp", 285, "ActivateServant(m_configRepo"),
    ("IS/SharedDatabaseManagerConsul.cpp", 58, "CreateConfigRepository"),
    ("IS/SharedDatabaseManagerConsul.cpp", 60, "CreateConfigRepoConsul"),
    ("SM/ObjrefGetters.h", 34, "ResolveServant<InfraServer::SharedDatabaseManager>"),
    ("SM/ObjrefGetters.h", 40, "GetSharedRepository"),
    ("CU/src/KVStore.cpp", 317, "?recurse"),
    ("CU/src/KVStore.cpp", 416, "?keys&index="),
    ("CU/src/KVStore.cpp", 423, "NConsulUtils::MonitorChanges"),
    ("CU/src/KVStore.cpp", 458, "j[\"Verb\"] = \"cas\""),
    ("CU/src/KVStore.cpp", 474, "j[\"Index\"]"),
    ("CU/src/KVStore.cpp", 482, "j[\"Verb\"] = \"delete\""),
    ("CU/src/KVStore.cpp", 540, "IsConflict(status)"),
    ("CU/src/KVStore.cpp", 542, "TransactionFailed(body)"),
    ("CU/src/KVStore.cpp", 549, "Wrong status"),
    ("CU/include/ConsulUtils/KVStore.h", 85, "transaction was rolled back"),
    ("CU/src/Subscription.cpp", 26, "RETRY_TIMEOUT = std::chrono::seconds(5)"),
    ("CU/src/Subscription.cpp", 37, "MAX_WAIT_S = 10ULL * 60"),
    ("CU/src/Subscription.cpp", 41, "ConsulHttpTimeoutSeconds"),
    ("CU/src/Subscription.cpp", 44, "clientSpread"),
    ("CU/src/Subscription.cpp", 49, "requestTimeoutS"),
    ("CU/src/Subscription.cpp", 265, "RETRY_TIMEOUT"),
    ("CU/src/Subscription.cpp", 297, "m_index == newIndex"),
    ("CU/src/Subscription.cpp", 308, "sendRequestLocked"),
    ("CU/src/Subscription.cpp", 321, "finalizeLocked"),
    ("CU/src/Subscription.cpp", 368, "wait={}s"),
    ("RC/src/Envar.cpp", 802, "DEFAULT_TIMEOUT = 35ULL"),
    ("RC/src/Envar.cpp", 803, "NGP_CONSUL_HTTP_TIMEOUT_SECONDS"),
    ("IS/ConfigCodec.cpp", 21, "VERSION_PARTS = 5"),
    ("IS/ConfigCodec.cpp", 22, "SLOT_MAIN = 0"),
    ("IS/ConfigCodec.cpp", 36, "main.meta.offers.metaoffers.secrets"),
    ("IS/ConfigCodec.cpp", 94, "part.version"),
    ("P/config/SharedKeyValueStorage.proto", 68, "message GetRecordsStreamRequest"),
    ("P/config/SharedKeyValueStorage.proto", 70, "string prefix"),
    ("P/config/SharedKeyValueStorage.proto", 71, "ESharedKVRecordView view"),
    ("P/config/SharedKeyValueStorage.proto", 72, "repeated SharedKVRecordInfo items"),
    ("P/config/SharedKeyValueStorage.proto", 73, "uint64 chunk_size_kb"),
    ("P/config/SharedKeyValueStorage.proto", 87, "rpc ListRecords"),
    ("P/config/SharedKeyValueStorage.proto", 88, "rpc BatchGetRecords"),
    ("P/config/SharedKeyValueStorage.proto", 89, "rpc Commit"),
    ("P/config/SharedKeyValueStorage.proto", 90, "rpc GetRecordsStream"),
    ("proto/ngp/PIN", 1, "commit=64aaee1c65"),
]

FRAGMENTS = [
    "## 1. Н-87.",
    "## 2. Н-88.",
    "## 3. Н-89.",
    "## 4. Итог для планировщика",
    "## 5. Открытые вопросы",
    "## 6. Самопроверка",
    "## 7. Источники и ревизии",
    "**Н-87 — да.**",
    "**Н-88 — частично.**",
    "**Н-89 — частично.**",
    "Верхней границы нет",
    "`XRetry`: не возникает в пути Consul",
    "`XInconsistentChangeSet`: только неправильный набор изменений",
    "`XCurrentStateChanged`: две разные проверки",
    "8 попыток за 168 секунд ожидания",
    "1, 2, 5, 10, 30, 60 и 60 секунд",
    "Публичного чтения в обход кэша нет",
    "П-С-15",
    "П-С-16",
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
    for path, line, text in ANCHORS:
        lines = read(expand(path))
        got = lines[line - 1] if line <= len(lines) else ""
        ok = text in got
        bad += not ok
        suffix = "" if ok else f"  | есть: {got.strip()[:100]}"
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}{suffix}")
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def fragments(note_text):
    print("== Разделы и обязательные фрагменты ==")
    bad = 0
    for text in FRAGMENTS:
        ok = text in note_text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {text}")
    print(f"Проверок содержимого: {len(FRAGMENTS)}, расхождений: {bad}\n")
    return bad


def rpc_count():
    print("== Число RPC SharedKV ==")
    lines = read(expand("P/config/SharedKeyValueStorage.proto"))
    names = []
    in_service = False
    for line in lines:
        if line.startswith("service SharedKVStorageService"):
            in_service = True
        elif in_service and line.startswith("}"):
            break
        elif in_service:
            match = re.search(r"\brpc\s+(\w+)\s*\(", line)
            if match:
                names.append(match.group(1))
    expected = ["ListRecords", "BatchGetRecords", "Commit", "GetRecordsStream"]
    bad = names != expected
    print(f"RPC ({len(names)}): {', '.join(names)}")
    print(f"Расхождений: {int(bad)}\n")
    return int(bad)


def audit(note_lines):
    print("== Ссылки заметки ==")
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|resx|html|txt|PIN))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for number, line in enumerate(note_lines, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            start, end = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            full = os.path.join(ROOT, last)
            if not os.path.isfile(full):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            lines = read(last)
            if end > len(lines) or start > end or start < 1:
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{start}-{end} (строк {len(lines)})")
                continue
            print(f"заметка:{number} {last}:{start}{'-' + str(end) if end != start else ''} | {lines[start - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}\n")
    return bad


if __name__ == "__main__":
    with open(NOTE, encoding="utf-8") as handle:
        content = handle.read()
    failures = anchors() + fragments(content) + rpc_count() + audit(content.splitlines())
    print(f"ИТОГ: расхождений {failures}")
