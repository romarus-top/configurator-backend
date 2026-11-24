#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-стенд-п1.md.

1. Опорные утверждения: ожидаемый текст есть в указанной строке.
2. Обязательные ответы, вызов толчка и выводы присутствуют.
3. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.
4. Число попыток, пауз и их пределы вычисляются по константам NGP.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_stand_p1_audit.py > docs/dev-notes/работа/ngp_answers_stand_p1_audit.out.txt
"""
import functools
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-стенд-п1.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "SM": "../ngp.axxon/CIS/SecurityManager",
    "CU": "../ngp.axxon/Primitives/ConsulUtils",
    "UP": "../ngp.axxon/CIS/InfraServer/ConfigUpdate",
    "VA": "../ngp.axxon/CIS/Vault",
}

ANCHORS = [
    ("docs/dev-notes/приёмка-С-находки.md", 47, "Восстановление стенда"),
    ("docs/dev-notes/работа/p0_node1_log.txt", 4, "new index: 13813"),
    ("docs/dev-notes/работа/p0_node1_log.txt", 6, "Loaded snapshot: index: 13813"),
    ("docs/dev-notes/работа/p0_node1_log.txt", 8, "successfully finished"),
    ("docs/dev-notes/работа/p0_node1_log.txt", 10, "index is stale"),
    ("docs/dev-notes/работа/p0_node1_log.txt", 28, "XCurrentStateChanged"),
    ("docs/dev-notes/работа/p0_node1_log.txt", 29, "busy: 17.562s"),
    ("proto/ngp/PIN", 1, "commit=64aaee1c65"),
    ("internal/ngp/conn.go", 24, "3 * time.Second"),
    ("internal/ngp/change.go", 89, "c.config.ChangeConfig"),
    ("internal/ngp/change.go", 101, "resp.GetFailed"),
    ("internal/ngp/change.go", 103, "resp.GetFailedReason"),
    ("internal/ngp/errors.go", 30, "DeadlineExceeded"),
    ("internal/ngp/errors.go", 45, "codes.Unavailable, codes.DeadlineExceeded"),
    ("NBL/ConfigurationService.cpp", 146, "on_changeconfig_error"),
    ("NBL/ConfigurationService.cpp", 153, "CONFIG_ERROR_UNKNOWN"),
    ("NBL/ConfigurationService.cpp", 154, "fanout request has failed"),
    ("NBL/ConfigurationService.cpp", 157, "req.changed()"),
    ("NBL/ConfigurationService.cpp", 165, "req.removed()"),
    ("NBL/ConfigurationService.cpp", 2012, "ChangeConfigInternalHandler"),
    ("NBL/ConfigurationService.cpp", 2019, "MAX_ATTEMPTS = 15"),
    ("NBL/ConfigurationService.cpp", 2025, "clear_failed"),
    ("NBL/ConfigurationService.cpp", 2026, "clear_failed_reason"),
    ("NBL/ConfigurationService.cpp", 2030, "XCurrentStateChanged"),
    ("NBL/ConfigurationService.cpp", 2050, "i == MAX_ATTEMPTS"),
    ("NBL/ConfigurationService.cpp", 2053, "grpc::INTERNAL"),
    ("NBL/ConfigurationService.cpp", 2056, "MIN_DELAY_TIME = 1"),
    ("NBL/ConfigurationService.cpp", 2057, "MAX_DELAY_TIME = 2000"),
    ("NBL/ConfigurationService.cpp", 2058, "WaitRandomTimeForContextCancel"),
    ("NBL/ConfigurationService.cpp", 2062, "ChangeConfigHandler"),
    ("NBL/ConfigurationService.cpp", 2067, "splitChangeConfigRequest"),
    ("NBL/ConfigurationService.cpp", 2074, "SendFanoutRequest"),
    ("NBL/ConfigurationService.cpp", 2081, "std::chrono::seconds(60)"),
    ("NBL/ConfigurationService.cpp", 2084, "runMacrosRequest"),
    ("NBL/ConfigurationService.cpp", 2283, "runMacrosRequest"),
    ("NBL/ConfigurationService.cpp", 2287, "mutable_failed"),
    ("NBL/ConfigurationService.cpp", 2288, "mutable_failed_reason"),
    ("NBL/ConfigurationService.cpp", 2456, "void changeConfig"),
    ("NBL/ConfigurationService.cpp", 2470, "BatchLoader loader"),
    ("NBL/ConfigurationService.cpp", 2533, "auto const& changeSet"),
    ("NBL/ConfigurationService.cpp", 2538, "loader.GetRepo"),
    ("NBL/ConfigurationService.cpp", 2546, "CommitAsync"),
    ("NBL/ConfigurationService.cpp", 2558, "CancelPromise"),
    ("NBL/ConfigurationService.cpp", 2562, "cancelPromise.GetFuture"),
    ("NBL/ConfigurationService.cpp", 2563, "grpc::ABORTED"),
    ("NBL/BatchLoader.cpp", 247, "GetSeveralConfigs"),
    ("NBL/BatchLoader.cpp", 504, "CConfigRepoGetter"),
    ("NBL/ConfiguratorUtils.cpp", 34, "m_version(packet.Version)"),
    ("NBL/ConfiguratorUtils.cpp", 51, "packet.Version = m_version"),
    ("NBL/ConfiguratorUtils.h", 119, "flushChangedState"),
    ("NBL/ConfiguratorUtils.h", 129, "changeSet.Modified"),
    ("NBL/Utility.cpp", 35, "WaitRandomTimeForContextCancel"),
    ("NBL/Utility.cpp", 39, "uniform_int_distribution"),
    ("NBL/Utility.cpp", 42, "wait_for(waitTime)"),
    ("NBL/SendFanoutRequest.h", 47, "void onError"),
    ("NBL/SendFanoutRequest.h", 49, "grpc::Status const&"),
    ("NBL/SendFanoutRequest.h", 51, "m_makeErrorResponseFunc"),
    ("NBL/SendFanoutRequest.h", 156, "get_cancellable_token(yield)"),
    ("NBL/FanoutCall.h", 85, "if (!status.ok())"),
    ("NBL/FanoutCall.h", 87, "m_handler.onError"),
    ("NBL/RequestSender.h", 90, "token.Subscribe"),
    ("NBL/RequestSender.h", 94, "client->Cancel"),
    ("NBL/RequestSender.h", 167, "m_callTimeout"),
    ("NBL/RequestSender.h", 184, "callTimeout"),
    ("NBL/IpintConfigurator.cpp", 832, "lastModificationTime"),
    ("NBL/IpintConfigurator.cpp", 833, "PROP_LAST_MODIFICATION_TIME"),
    ("NBL/IpintConfigurator.cpp", 834, "changeProperty"),
    ("NBL/ArchiveConfigurator.cpp", 1128, "DISPLAY_NAME"),
    ("NBL/ArchiveConfigurator.cpp", 1130, "SetDisplayName"),
    ("NBL/ArchiveConfigurator.cpp", 1244, "reportAudit"),
    ("NBL/ArchiveConfigurator.cpp", 1249, "for (const auto& p : props)"),
    ("NBL/ArchiveConfigurator.cpp", 1314, "loader.AddAudit"),
    ("NBL/VMDAConfigurator.cpp", 74, "saveToPacketFull"),
    ("NBL/VMDAConfigurator.cpp", 76, "CONF_MAIN | nis::CONF_META | nis::CONF_OFFERS | nis::CONF_SECRETS"),
    ("NBL/VMDAConfigurator.cpp", 78, "ToMainConfig"),
    ("NBL/VMDAConfigurator.cpp", 89, "saveMetaConf"),
    ("NBL/VMDAConfigurator.cpp", 95, "AnalyzeMetaChanges"),
    ("NBL/VMDAConfigurator.cpp", 201, "DEFAULT_VMDA_DB"),
    ("NBL/VMDAConfigurator.cpp", 278, "bool match"),
    ("NBL/VMDAConfigurator.cpp", 280, "UNIT_TYPE_VMDA_DB"),
    ("NBL/VMDAConfigurator.cpp", 369, "PROP_DAYS_KEEP"),
    ("NBL/VMDAConfigurator.cpp", 418, "PrepareChangeUnit"),
    ("NBL/VMDAConfigurator.cpp", 423, "ConfigPackets()->Order"),
    ("NBL/VMDAConfigurator.cpp", 427, "void ChangeUnit"),
    ("NBL/VMDAConfigurator.cpp", 440, "daysKeep"),
    ("NBL/VMDAConfigurator.cpp", 441, "PROP_DAYS_KEEP"),
    ("SM/ObjrefGetters.h", 34, "ResolveServant"),
    ("SM/ObjrefGetters.h", 40, "GetSharedRepository"),
    ("SM/ObjrefGetters.h", 67, "ConfigManagement/Manager"),
    ("SM/ObjrefGetters.h", 76, "ConfigRepository()"),
    ("IS/ConfigManager.cpp", 45, "InitConfigRepo"),
    ("IS/ConfigManager.cpp", 137, "CreateConfigRepo"),
    ("IS/ConfigManager.cpp", 138, "ActivateServant"),
    ("IS/ConfigManager.cpp", 283, "ConsulLocalConfigPrefix"),
    ("IS/ConfigManager.cpp", 284, "CreateConfigRepoConsul"),
    ("IS/SharedDatabaseManagerConsul.cpp", 43, "ConsulSharedConfigPrefix"),
    ("IS/SharedDatabaseManagerConsul.cpp", 60, "CreateConfigRepoConsul"),
    ("IS/ConfigRepo.cpp", 199, "std::make_unique<ConfigSnapshot>"),
    ("IS/ConfigRepo.cpp", 205, "m_snapshot->Init"),
    ("IS/ConfigRepo.cpp", 208, "CommitAsync"),
    ("IS/ConfigRepo.cpp", 213, "changeset"),
    ("IS/ConfigRepo.cpp", 221, "Commit(changeset"),
    ("IS/ConfigRepo.cpp", 645, "Commit(const nis::SChangeSet"),
    ("IS/ConfigRepo.cpp", 675, "m_snapshot->Commit"),
    ("IS/ConfigRepo.cpp", 680, "XConfigBackendConflict"),
    ("IS/ConfigRepo.cpp", 683, "XCurrentStateChanged"),
    ("IS/ConfigRepo.cpp", 714, "SetVaultManager"),
    ("IS/ConfigRepo.cpp", 724, "SynchronizeFromPeers"),
    ("IS/ConfigRepo.cpp", 732, "ApplyExternalStorageChange"),
    ("IS/ConfigRepo.cpp", 737, "m_snapshot->Reload"),
    ("IS/ConfigRepo.cpp", 807, "OnSnapshotChanged"),
    ("IS/ConfigRepo.cpp", 822, "NotifyStatus(changes.modified"),
    ("IS/ConfigRepo.cpp", 854, "configChanged.Version.Id"),
    ("IS/ConfigRepo.cpp", 857, "SendEvents"),
    ("IS/ConfigRepo.h", 27, "bool isShared = false"),
    ("IS/ConfigRepo.cpp", 879, "CreateConfigRepoConsul"),
    ("IS/ConfigRepo.cpp", 887, "CreateConfigBackendConsul"),
    ("IS/ConfigRepo.cpp", 888, "new ConfigRepo"),
    ("IS/ConfigSnapshot.cpp", 176, "SetVaultManager"),
    ("IS/ConfigSnapshot.cpp", 180, "Reload()"),
    ("IS/ConfigSnapshot.cpp", 188, "void Init()"),
    ("IS/ConfigSnapshot.cpp", 190, "m_backend->Load()"),
    ("IS/ConfigSnapshot.cpp", 191, "StartWatch"),
    ("IS/ConfigSnapshot.cpp", 205, "void Reload()"),
    ("IS/ConfigSnapshot.cpp", 207, "m_backend->Load()"),
    ("IS/ConfigSnapshot.cpp", 302, "ConfigSnapshot::CommitOutcome Commit"),
    ("IS/ConfigSnapshot.cpp", 308, "m_backend->Commit"),
    ("IS/ConfigSnapshot.cpp", 311, "ApplyLocalCommit"),
    ("IS/ConfigSnapshot.cpp", 344, "PrepareSecretsBlobs"),
    ("IS/ConfigSnapshot.cpp", 357, "PutSecrets"),
    ("IS/ConfigSnapshot.cpp", 383, "CopyVersions"),
    ("IS/ConfigSnapshot.cpp", 393, "incomingVersion != it->second"),
    ("IS/ConfigSnapshot.cpp", 394, "XCurrentStateChanged"),
    ("IS/ConfigSnapshot.cpp", 410, "ConfigCodec::EncodePacket"),
    ("IS/ConfigSnapshot.cpp", 454, "ApplyLocalCommit"),
    ("IS/ConfigSnapshot.cpp", 477, "VersionIdFromStored"),
    ("IS/ConfigSnapshot.cpp", 480, "m_cache.find"),
    ("IS/ConfigSnapshot.cpp", 491, "MergePacket"),
    ("IS/ConfigSnapshot.cpp", 505, "m_revision = storageResult.revision"),
    ("IS/ConfigSnapshot.cpp", 575, "ApplyStorageSnapshot"),
    ("IS/ConfigSnapshot.cpp", 583, "IsStaleRevision"),
    ("IS/ConfigSnapshot.cpp", 612, "IsStaleRevision"),
    ("IS/ConfigSnapshot.cpp", 619, "snapshot.fullReplace"),
    ("IS/ConfigSnapshot.cpp", 620, "ReplaceCache"),
    ("IS/ConfigSnapshot.cpp", 623, "m_revision = std::move(snapshot.revision)"),
    ("IS/ConfigBackendConsul.cpp", 18, "VersionToModifyIndex"),
    ("IS/ConfigBackendConsul.cpp", 54, "rec.ModifyIndex"),
    ("IS/ConfigBackendConsul.cpp", 60, "AppendObjectParts"),
    ("IS/ConfigBackendConsul.cpp", 75, "rec.ModifyIndex"),
    ("IS/ConfigBackendConsul.cpp", 107, "RepoStorageSnapshot Load"),
    ("IS/ConfigBackendConsul.cpp", 112, "m_store.LoadRecords"),
    ("IS/ConfigBackendConsul.cpp", 130, "RepoStorageSnapshot Commit"),
    ("IS/ConfigBackendConsul.cpp", 140, "ExecTransaction"),
    ("IS/ConfigBackendConsul.cpp", 149, "m_lastIndex = transactionResult.index"),
    ("IS/ConfigBackendConsul.cpp", 163, "stored.complete = false"),
    ("IS/ConfigBackendConsul.cpp", 272, "subscribeLocked"),
    ("IS/ConfigBackendConsul.cpp", 276, "m_store.MonitorChanges"),
    ("IS/ConfigBackendConsul.cpp", 286, "onRepositoryChanged"),
    ("IS/ConfigBackendConsul.cpp", 290, "m_store.LoadRecords"),
    ("IS/ConfigBackendConsul.cpp", 315, "m_lastIndex = index"),
    ("IS/ConfigBackendConsul.cpp", 325, "fullReplace"),
    ("IS/ConfigBackendConsul.cpp", 329, "NConsulUtils::KvStore m_store"),
    ("IS/ConfigBackendConsul.cpp", 335, "m_subscr"),
    ("IS/ConfigCodec.cpp", 36, "main.meta.offers.metaoffers.secrets"),
    ("IS/ConfigCodec.cpp", 145, "EncodePacket"),
    ("IS/ConfigCodec.cpp", 150, "SplitVersion"),
    ("IS/ConfigCodec.cpp", 156, "part.version = tokens[SLOT_MAIN]"),
    ("IS/ConfigCodec.cpp", 166, "part.version = tokens[SLOT_META]"),
    ("IS/ConfigCodec.cpp", 196, "part.version = tokens[SLOT_SECRETS]"),
    ("IS/ConfigCodec.cpp", 325, "MergePacket"),
    ("IS/ConfigCodec.cpp", 331, "SplitVersion(src.Version"),
    ("IS/ConfigCodec.cpp", 334, "destTokens[SLOT_MAIN] = srcTokens[SLOT_MAIN]"),
    ("IS/ConfigCodec.cpp", 343, "JoinVersion"),
    ("CU/src/KVStore.cpp", 406, "MonitorChanges"),
    ("CU/src/KVStore.cpp", 416, "?keys&index="),
    ("CU/src/KVStore.cpp", 455, "for (const auto& s : setList)"),
    ("CU/src/KVStore.cpp", 458, "j[\"Verb\"] = \"cas\""),
    ("CU/src/KVStore.cpp", 474, "j[\"Index\"]"),
    ("CU/src/Subscription.cpp", 297, "m_index == newIndex"),
    ("CU/src/Subscription.cpp", 299, "spurious wake up"),
    ("CU/src/Subscription.cpp", 308, "sendRequestLocked"),
    ("CU/src/Subscription.cpp", 319, "detected config change"),
    ("../ngp.axxon/Vendor/RuntimeConfig/src/Envar.cpp", 810, "ngp/local/"),
    ("../ngp.axxon/Vendor/RuntimeConfig/src/Envar.cpp", 813, "ngp/shared/"),
    ("UP/ConfigUpdate.cpp", 16, "UpdateLocalConfig"),
    ("UP/ConfigUpdate.cpp", 19, "VMDA_DB.0"),
    ("UP/ConfigUpdate.cpp", 43, "GetAllNames"),
    ("UP/ConfigUpdate.cpp", 45, "servicesToCreate.erase"),
    ("UP/ConfigUpdate.cpp", 74, "changeset.Created.length()"),
    ("UP/ConfigUpdate.cpp", 75, "configRepo->Commit"),
    ("UP/CreateVMDADatabase.cpp", 12, "VMDA_DB_NAME"),
    ("UP/CreateVMDADatabase.cpp", 20, "daysKeep = 30"),
    ("VA/src/AESVault.cpp", 84, "PMetadata Put"),
    ("VA/src/AESVault.cpp", 98, "AESEncryptPaddedBase64"),
]

FRAGMENTS = [
    "## 1. Н-90.",
    "## 2. Н-91.",
    "## 3. Н-92.",
    "## 4. Итог для планировщика",
    "## 5. Открытые вопросы",
    "## 6. Самопроверка",
    "## 7. Источники и ревизии",
    "**Н-90 — да.**",
    "**Н-91 — частично.**",
    "**Н-92 — частично.**",
    "`uid = hosts/<узел>/VMDA_DB.0`",
    "`type = VMDA_DB`",
    "`days_keep = <прочитанное значение>`",
    "статус gRPC **OK**",
    "«fanout request has failed»",
    "14 пауз",
    "до 28 секунд",
    "**35 секунд**",
    "П-С-17",
    "П-С-18",
    "П-С-19",
    "О-1",
]


def expand(path):
    for key in sorted(ABBR, key=len, reverse=True):
        if path.startswith(key + "/"):
            return ABBR[key] + path[len(key):]
    return path


@functools.lru_cache(maxsize=None)
def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as handle:
        return tuple(handle.read().splitlines())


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


def retry_budget(note_text):
    print("== Попытки и паузы ==")
    source = "\n".join(read(expand("NBL/ConfigurationService.cpp")))
    attempts = int(re.search(r"MAX_ATTEMPTS = (\d+)", source).group(1))
    min_ms = int(re.search(r"MIN_DELAY_TIME = (\d+)", source).group(1))
    max_ms = int(re.search(r"MAX_DELAY_TIME = (\d+)", source).group(1))
    pauses = attempts - 1
    minimum = pauses * min_ms
    maximum = pauses * max_ms
    print(f"Попыток: {attempts}; пауз: {pauses}; каждая: {min_ms}…{max_ms} мс")
    print(f"Сумма пауз: {minimum}…{maximum} мс ({maximum / 1000:g} с максимум)")
    expected = ["15 попыток", "14 пауз", "1–2000 мс", "до 28 секунд"]
    bad = 0
    for text in expected:
        ok = text in note_text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] в заметке: {text}")
    bad += (attempts, pauses, min_ms, max_ms, maximum) != (15, 14, 1, 2000, 28000)
    print(f"Расхождений: {bad}\n")
    return bad


def audit(note_lines):
    print("== Ссылки заметки ==")
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|txt|PIN))?:(\d+)(?:-(\d+))?`")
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
    failures = anchors() + fragments(content) + retry_budget(content) + audit(content.splitlines())
    print(f"ИТОГ: расхождений {failures}")
