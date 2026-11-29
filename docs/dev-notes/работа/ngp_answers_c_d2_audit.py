#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-стенд-д2.md (Н-Д1…Н-Д3).

1. Опорные утверждения: в строке есть ожидаемый текст.
2. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.
3. Проверяются обязательные ответы, строки таблицы событий и стендовые шаги.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_c_d2_audit.py > docs/dev-notes/работа/ngp_answers_c_d2_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-стенд-д2.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "SM": "../ngp.axxon/CIS/SecurityManager",
    "SMC": "../ngp.axxon/CIS/SecurityManager/client",
    "CH": "../ngp.axxon/Primitives/CorbaHelpers/include/CorbaHelpers",
}

ANCHORS = [
    ("IS/HostAgent.cpp", 590, "explicitly && NRuntimeConfig::CEnvar::EnableConsulConfigManager()"),
    ("IS/HostAgent.cpp", 598, "m_ticketArchive->AddNode(newDomainName, m_node, vaultRootKey)"),
    ("IS/HostAgent.cpp", 601, "InitNewSharedDatabase(newDomainName, explicitly)"),
    ("IS/HostAgent.cpp", 549, "shdbManager->Archive(newDomainName, explicitly)"),
    ("IS/SharedDatabaseManager.cpp", 101, "CArchiveGuard guard"),
    ("IS/SharedDatabaseManager.cpp", 364, "InitManagers(m_createVaultConfiguration)"),
    ("IS/SharedDatabaseManager.cpp", 365, "m_state = STATE_NORMAL"),
    ("IS/Domain.cpp", 576, "AddVaultRootKeyToAddingTickets"),
    ("IS/Domain.cpp", 578, "GetVaultRootKeyEncrypted(m_localNode.Name())"),
    ("IS/Domain.cpp", 587, "ticket.VaultRootKeyEncrypted.length() != 0"),
    ("IS/Domain.cpp", 1004, "AddVaultRootKeyToAddingTickets(dst)"),
    ("IS/Domain.cpp", 1128, "AddVaultRootKeyToAddingTickets(fitted)"),
    ("IS/TicketArchive.cpp", 353, "Joining node Proclaims first with an empty root key"),
    ("IS/TicketArchive.cpp", 355, "IsVaultRootKeyEnrichment(oldTicket, t)"),
    ("IS/TicketArchive.cpp", 447, "merged.VaultRootKeyEncrypted.empty()"),
    ("IS/ConfigRepo.cpp", 199, "std::make_unique<ConfigSnapshot>"),
    ("IS/ConfigRepo.cpp", 205, "m_snapshot->Init()"),
    ("IS/ConfigSnapshot.cpp", 190, "ApplyStorageSnapshot(m_backend->Load()"),
    ("IS/ConfigSnapshot.cpp", 67, 'return "vault is not available"'),
    ("IS/ConfigSnapshot.cpp", 73, "packet.Secrets = vault->GetSecrets(key, secretsConfig)"),
    ("IS/ConfigSnapshot.cpp", 95, "auto error = HydrateSecrets"),
    ("IS/SharedDatabaseManager.cpp", 275, "CreateVaultManager"),
    ("IS/SharedDatabaseManager.cpp", 276, "m_configRepo->SetVaultManager(vm)"),
    ("IS/VaultManager.cpp", 95, "std::string getRootKeyName"),
    ("IS/VaultManager.cpp", 97, "shared ? VAULT_MANAGER_SHARED_PREFIX"),
    ("IS/VaultManager.cpp", 1185, "vm->ChangeState(false)"),
    ("IS/ConfigSnapshot.cpp", 176, "void SetVaultManager"),
    ("IS/ConfigSnapshot.cpp", 180, "Reload()"),
    ("IS/ConfigSnapshot.cpp", 207, "ApplyStorageSnapshot(m_backend->Load()"),
    ("IS/VaultManager.cpp", 1043, "tryInitVaultBackend(false"),
    ("IS/VaultManager.cpp", 1049, 'throw std::runtime_error("Failed to initialize vault backend")'),
    ("IS/KeyStorage.cpp", 266, "GetVaultRootKeyEncrypted()"),
    ("IS/KeyStorage.cpp", 268, 'throw std::runtime_error("Vault root key is not provisioned")'),
    ("IS/HostAgent.cpp", 943, "GetVaultRootKeyEncrypted(m_node.Name())"),
    ("IS/Domain.cpp", 1105, "ArchiveSharedDatabase()"),
    ("IS/Domain.cpp", 1117, "ReplicateSharedDatabase"),
    ("IS/SharedDatabaseManagerConsul.cpp", 30, "OnReplicationFinished()"),
    ("IS/SharedDatabaseManager.cpp", 146, "vaultManager->DeferredInit()"),
    ("IS/VaultManager.cpp", 1080, "bool DeferredInit() override"),
    ("IS/VaultManager.cpp", 1087, "m_backends.emplace_back"),
    ("IS/VaultManager.cpp", 1091, "scheduleBackendInit()"),
    ("IS/VaultManager.cpp", 1135, "tryInitVaultBackend(false"),
    ("IS/VaultManager.cpp", 1142, "scheduleBackendInit()"),
    ("IS/VaultManager.cpp", 47, "BACKEND_INIT_BASE_TIMEOUT(30)"),
    ("IS/VaultManager.cpp", 48, "BACKEND_INIT_BASE_TIMEOUT * 3"),
    ("IS/Domain.cpp", 1157, "SyncNodeStates()"),
    ("IS/Domain.cpp", 1158, "NotifyTicketChanged()"),
    ("IS/ConfigSnapshot.cpp", 589, "Skip XML/vault for unchanged objects"),
    ("IS/ConfigSnapshot.cpp", 594, "knownVersions.emplace"),
    ("IS/ConfigSnapshot.cpp", 130, "known->second == ConfigCodec::VersionIdFromStored"),
    ("IS/ConfigSnapshot.cpp", 600, "HydrateDecodedSecrets("),
    ("IS/ConfigSnapshot.cpp", 205, "void Reload()"),
    ("IS/ConfigSnapshot.cpp", 210, "void SynchronizeFromPeers()"),
    ("IS/HostAgent.cpp", 329, "m_ticketArchive = CreateTicketArchive()"),
    ("IS/TicketArchive.cpp", 107, "Load()"),
    ("IS/TicketArchive.cpp", 481, "m_backend.Load(adapter)"),
    ("SM/PersistenceBackendDecorator.cpp", 227, "GetConfigPart(serviceName, nis::CONF_MAIN)"),
    ("SM/PersistenceBackendDecorator.cpp", 246, "GetConfigPart(serviceName, nis::CONF_SECRETS)"),
    ("SM/PersistenceBackendDecorator.cpp", 346, 'Detected config change!'),
    ("SM/PersistenceBackendDecorator.cpp", 347, "m_backend.Reset()"),
    ("SM/SecurityManagerImpl.cpp", 1199, "m_config.Reset()"),
    ("SM/SecurityManagerImpl.cpp", 1234, "GetConfigPart(serviceName, NIS::CONF_MAIN)"),
    ("SM/SecurityManagerImpl.cpp", 1253, "GetConfigPart(serviceName, NIS::CONF_SECRETS)"),
    ("NBL/AuthenticateService.cpp", 966, "GetDomainName()"),
    ("NBL/AuthenticateService.cpp", 970, "grpc::UNAVAILABLE"),
    ("NBL/AuthenticateService.cpp", 987, "TryAuthenticateRemoteClient"),
    ("SMC/src/Authenticate.cpp", 173, "AuthenticateCode result = AuthenticateCode::GeneralError"),
    ("SMC/src/Authenticate.cpp", 209, "catch (const CORBA::Exception& e)"),
    ("SMC/src/Authenticate.cpp", 213, "return result"),
    ("NBL/AuthenticateService.cpp", 82, "case AuthenticateCode::GeneralError"),
    ("NBL/AuthenticateService.cpp", 83, "AUTHENTICATE_CODE_GENERAL_ERROR"),
    ("IS/SecurityManager.cpp", 803, "DoPreAuthenticate(login)"),
    ("IS/SecurityManager.cpp", 805, "catch (const std::exception& e)"),
    ("SM/ObjrefGetters.h", 38, "throw CORBA::OBJECT_NOT_EXIST()"),
    ("CH/LazyObjref.h", 46, "MIN_CHECK_INTERVAL(3)"),
    ("CH/LazyObjref.h", 51, "_non_existent()"),
    ("CH/LazyObjref.h", 60, "m_getter()"),
    ("IS/SecurityManager.cpp", 949, "if (rc == VRFail)"),
    ("IS/SecurityManager.cpp", 976, "throw InfraServer::SecurityManager::AuthFailed()"),
    ("SMC/src/Authenticate.cpp", 82, "catch (const SecurityManager::AuthFailed&)"),
    ("SMC/src/Authenticate.cpp", 85, "AuthenticateCode::WrongCredentials"),
    ("NBL/SecurityService.cpp", 3143, "USER_RIGHTS_SETUP_ACCESS_ALL"),
    ("NBL/SecurityService.cpp", 3956, "sm->SetConfig(packet)"),
    ("NBL/SecurityService.cpp", 3960, "updatePasswords"),
    ("SM/ChangeSetConverter.h", 1278, "changeset->Created"),
    ("SM/ChangeSetConverter.h", 1280, "NIS::CONF_MAIN | NIS::CONF_SECRETS"),
    ("SM/ChangeSetConverter.h", 1283, "current_security_config.Save"),
    ("SM/SecurityManagerImpl.cpp", 1276, "m_sharedRepo->Commit"),
    ("NBL/SecurityService.cpp", 2374, "sm->SetPasswordsEx(passwords)"),
    ("IS/SecurityManager.cpp", 1153, "m_authBackend->SetPasswords"),
    ("SM/PersistenceBackendDecorator.cpp", 103, "WriteConfig(copy.get())"),
    ("SM/PersistenceBackendDecorator.cpp", 273, "nis::CONF_MAIN | nis::CONF_SECRETS"),
    ("SM/PersistenceBackendDecorator.cpp", 277, "m_sharedRepo->Commit"),
    ("NBL/SecurityService.cpp", 3312, "sm->SetPasswordsEx(passwords)"),
    ("NBL/SecurityService.cpp", 3331, "ForceSyncConfigSnapshot"),
    ("IS/ConfigRepo.cpp", 835, "nis::SConfigChangedEvent configChanged"),
    ("IS/ConfigRepo.cpp", 855, "NCommonNotification::MakeEvent"),
    ("IS/ConfigRepo.cpp", 737, "m_snapshot->Reload()"),
    ("P/security/SecurityService.proto", 54, "rpc ChangePassword"),
    ("P/security/SecurityService.proto", 234, "rpc ChangeConfig"),
    ("P/security/SecurityService.proto", 412, "modified_user_passwords"),
    ("P/maintenance/ConfigurationManager.proto", 119, "rpc RestoreBackup"),
    ("proto/ngp/PIN", 1, "commit=64aaee1c65"),
]

REQUIRED_TEXT = [
    "**Н-Д1 — да.**",
    "**Н-Д2 — частично.**",
    "**Н-Д3 — частично.**",
    "Первый `ADDING` без ключа, `ConfigSnapshot.Init`",
    "Пришёл тикет с ключом",
    "`Detected config change` в PersistenceDecorator",
    "Перезапуск процесса узла",
    "`SecurityService.ChangeConfig` с одним элементом `modified_user_passwords`",
    "`ChangePassword` от имени выделенного пользователя",
]


def expand(path):
    for key in sorted(ABBR, key=len, reverse=True):
        if path.startswith(key + "/"):
            return ABBR[key] + path[len(key):]
    return path


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as src:
        return src.read().splitlines()


def anchors():
    print("== Опорные утверждения ==")
    bad = 0
    for path, line, text in ANCHORS:
        lines = read(expand(path))
        got = lines[line - 1] if line <= len(lines) else ""
        ok = text in got
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}" + ("" if ok else f"  | есть: {got.strip()[:90]}"))
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def audit_links():
    print("== Ссылки заметки ==")
    text = open(NOTE, encoding="utf-8").read().splitlines()
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for no, line in enumerate(text, 1):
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
                print(f"[нет файла] заметка:{no} {last}")
                continue
            lines = read(last)
            if end > len(lines) or start > end:
                bad += 1
                print(f"[вне файла] заметка:{no} {last}:{start}-{end} (строк {len(lines)})")
                continue
            print(f"заметка:{no} {last}:{start}{'-' + str(end) if end != start else ''} | {lines[start - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad, total


def required():
    print("\n== Обязательные элементы ==")
    text = open(NOTE, encoding="utf-8").read()
    bad = 0
    for item in REQUIRED_TEXT:
        ok = item in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {item}")
    print(f"Обязательных элементов: {len(REQUIRED_TEXT)}, расхождений: {bad}")
    return bad


if __name__ == "__main__":
    anchor_bad = anchors()
    link_bad, link_total = audit_links()
    required_bad = required()
    total_bad = anchor_bad + link_bad + required_bad
    print(f"\nИТОГ: опор {len(ANCHORS)}, ссылок-диапазонов {link_total}, обязательных элементов {len(REQUIRED_TEXT)}, расхождений {total_bad}")
