#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-стенд-с.md (Н-79…Н-83).

1. Опорные утверждения: в указанной строке есть ожидаемый текст.
2. Обязательные фрагменты: все вопросы, выводы и проверки остались в заметке.
3. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_stand_c_audit.py > docs/dev-notes/работа/ngp_answers_stand_c_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-стенд-с.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "SM": "../ngp.axxon/CIS/SecurityManager",
    "ISM": "../ngp.axxon/CIS/InfraServer/SecurityManager.cpp",
    "RC": "../ngp.axxon/Vendor/RuntimeConfig",
    "VI": "../ngp.axxon/Vendor/VersionInfo",
}

ANCHORS = [
    # Н-79
    ("NBL/DomainService.cpp", 399, "void GetVersionHandler"),
    ("NBL/DomainService.cpp", 404, "resp.set_version(NGPVersionInfo.VersionString)"),
    ("VI/include/VersionInfo/ngpVersion.h", 59, "const char* CommitHash"),
    ("VI/include/VersionInfo/ngpVersion.h", 77, "const char* VersionString"),
    ("../ngp.axxon/Build/cmake/VersionConfiguration.cmake", 109, "COMMAND \"${GIT_EXECUTABLE}\" log -1 --format=%h"),
    ("../ngp.axxon/Build/cmake/VersionConfiguration.cmake", 126, "option(NGP_USE_BUILD_VALUES"),
    ("../ngp.axxon/Build/cmake/VersionConfiguration.cmake", 128, "set(NGP_COMMIT_HASH"),
    ("../ngp.axxon/Build/cmake/VersionConfiguration.cmake", 148, "set(NGP_VERSION_STRING"),
    ("../ngp.axxon/Vendor/default.config", 107, "NGP_COMMIT_HASH=1337c0d3"),
    ("../ngp.axxon/Vendor/default.config", 113, "NGP_VERSION_MAJOR=5"),
    ("NBL/DomainService.cpp", 429, "void GetPlatformInfoHandler"),
    ("NBL/DomainService.cpp", 461, "resp.set_server_version"),
    ("NBL/DomainService.cpp", 476, "resp.mutable_additional_info"),
    ("IS/HostAgent.cpp", 1196, "pi->NgpVersion"),
    ("IS/HostAgent.cpp", 1197, "boost::format"),
    ("IS/HostAgent.cpp", 1202, "NGPVersionInfo.CommitHash"),
    # Н-80: RPC и права
    ("NBL/ConfigurationManager.cpp", 92, "void GetRevisionInfoHandler"),
    ("NBL/ConfigurationManager.cpp", 96, "UNIMPLEMENTED"),
    ("NBL/ConfigurationManager.cpp", 99, "void SetRevisionHandler"),
    ("NBL/ConfigurationManager.cpp", 103, "UNIMPLEMENTED"),
    ("NBL/ConfigurationManager.cpp", 110, "checkAllNeededPermissions"),
    ("NBL/ConfigurationManager.cpp", 172, "auto call = NGrpcHelpers::AsyncRun"),
    ("NBL/ConfigurationManager.cpp", 187, "ha->Backup"),
    ("NBL/ConfigurationManager.cpp", 207, "AsyncWriteAll"),
    ("NBL/ConfigurationManager.cpp", 239, "InfraServer::RestoreParameters rp"),
    ("NBL/ConfigurationManager.cpp", 241, "rp.ProcessLocal"),
    ("NBL/ConfigurationManager.cpp", 245, "rp.DeleteLocal"),
    ("NBL/ConfigurationManager.cpp", 298, "wait_for(std::chrono::seconds(2))"),
    ("NBL/ConfigurationManager.cpp", 314, "ha->Restore"),
    ("NBL/ConfigurationManager.cpp", 334, "HasUnrestrictedAccess"),
    ("NBL/ConfigurationManager.cpp", 335, "FEATURE_ACCESS_DETECTORS_SETUP"),
    ("NBL/ConfigurationManager.cpp", 342, "FEATURE_ACCESS_CHANGING_LAYOUTS"),
    # Н-80: содержимое копии и восстановление
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 37, "Json::Value serializeConfigPacket"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 58, "serializeMainConfigPacket"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 61, "serializeSecretsPacket"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 108, "Json::Value saveConfig"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 112, "GetAllNames"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 115, "OBJECT_TYPE_VAULT"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 125, "void restoreConfig"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 144, "for (const auto& config : serializedConfig)"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 155, "changeSet.Created"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 159, "parsedPacket.Version"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 164, "configRepo->Commit"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 170, "Backup Tool: restored backup"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 178, "if (removeOldItems)"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 190, "processedConfigs.find"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 202, "removed old items"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 228, "SECTION_VERSION"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 251, "if (parameters.ProcessLocal)"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 256, "if (parameters.ProcessShared)"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 261, "if (parameters.ProcessLicense)"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 266, "if (parameters.ProcessTickets)"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 281, "void JsonBackupSerializer::RestoreBackup"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 296, "executionManager->StopApplications"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 300, "executionManager->StartApplications"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 355, "if (parameters.ProcessLocal)"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 358, "parameters.DeleteLocal"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 361, "if (parameters.ProcessShared)"),
    ("../ngp.axxon/CIS/Backup/BackupJson.cpp", 364, "parameters.DeleteShared"),
    ("IS/HostAgent.cpp", 846, "void Restore"),
    ("IS/HostAgent.cpp", 853, "Another restore operation in progress"),
    ("IS/HostAgent.cpp", 904, "auto task ="),
    ("IS/HostAgent.cpp", 919, "processor.RestoreBackup"),
    ("IS/HostAgent.cpp", 932, "m_executor->Post(task)"),
    ("NBL/GroupManager.cpp", 302, "CConfigRepoGetter"),
    ("../ngp.axxon/CIS/SecurityManager/ObjrefGetters.h", 67, "ConfigManagement/Manager"),
    ("SM/SecurityManagerImpl.cpp", 1234, "m_sharedRepo->GetConfigPart"),
    ("SM/SecurityManagerImpl.cpp", 1276, "m_sharedRepo->Commit"),
    ("NBL/SharedKVStorageService.cpp", 23, "ROLE_NAME_PREFIX"),
    ("NBL/SharedKVStorageService.cpp", 35, "ROLE_NAME_PREFIX + prefix"),
    ("NBL/SharedKVStorageService.cpp", 53, "CSharedRepoGetter"),
    ("NBL/SharedKVStorageService.cpp", 81, "GetAllNames"),
    ("NBL/MacrosHolder.cpp", 111, "CSharedRepoGetter"),
    ("IS/ConfigRepo.cpp", 645, "SCommitResult* Commit"),
    ("IS/ConfigRepo.cpp", 675, "m_snapshot->Commit"),
    ("IS/ConfigRepo.cpp", 821, "NotifyStatus(changes.removed"),
    ("IS/ConfigRepo.cpp", 822, "NotifyStatus(changes.modified"),
    ("IS/ConfigRepo.cpp", 823, "NotifyStatus(changes.created"),
    ("IS/ConfigRepo.cpp", 854, "configChanged.Version.Id"),
    ("NBL/EventTransform.cpp", 1729, "SConfigChangedEvent& in"),
    ("NBL/EventTransform.cpp", 1740, "out.set_action"),
    ("NBL/EventTransform.cpp", 1751, "SharedConfigChangedEvent& out"),
    ("NBL/EventTransform.cpp", 1773, "out.set_name"),
    ("NBL/DomainNotificationService.cpp", 57, "ET_HostStatusChangedEvent"),
    ("NBL/DomainNotificationService.cpp", 64, "ET_SharedConfigChangedEvent"),
    # Н-81
    ("SM/SecurityManagerImpl.cpp", 801, "std::string CreateSession"),
    ("SM/SecurityManagerImpl.cpp", 811, "query.GetRolesByUserId"),
    ("SM/ConfigurationImpl.cpp", 528, "AssignedRoles"),
    ("SM/ConfigurationImpl.cpp", 543, "GetRolesByUserId"),
    ("SM/ConfigurationImpl.cpp", 550, "uas.equal_range(userId)"),
    ("SM/TokenManager.cpp", 40, "std::string IssueToken"),
    ("SM/TokenManager.cpp", 55, "std::transform(roles.begin"),
    ("NBL/AuthenticateService.cpp", 953, "GetActiveRoles"),
    ("SM/SecurityManagerImpl.cpp", 831, "std::string RenewSession2"),
    ("SM/SecurityManagerImpl.cpp", 856, "CheckTimezonePermission"),
    ("SM/SecurityManagerImpl.cpp", 863, "query.GetRolesByUserId"),
    ("ISM", 857, "CheckTimezonePermission"),
    ("ISM", 860, "TimezoneDenied"),
    ("SM/SecurityManagerImpl.cpp", 2280, "bool isInTimezone"),
    ("SM/SecurityManagerImpl.cpp", 2286, "bool CheckTimezonePermission"),
    ("SM/SecurityManagerImpl.cpp", 2290, "AssignedRoles"),
    ("SM/SecurityManagerImpl.cpp", 2294, "allowed = isInTimezone"),
    ("NBL/AuthMetadataProcessor.cpp", 176, "GetActiveRoles"),
    ("NBL/AuthMetadataProcessor.cpp", 180, "no active roles"),
    ("SM/SessionImpl.cpp", 132, "RolesRange GetActiveRoles"),
    ("ISM", 865, "isAllowedClient"),
    ("SM/SecurityManagerImpl.cpp", 933, "bool isAllowedClient"),
    ("SM/SecurityManagerImpl.cpp", 936, "GetIPFilters"),
    ("ISM", 1032, "IsNewSessionAllowed"),
    ("../ngp.axxon/CIS/SecurityManager/client/src/Authenticate.cpp", 179, "Authenticate2"),
    ("../ngp.axxon/CIS/SecurityManager/client/src/Authenticate.cpp", 195, "GetTFAInfo"),
    ("NBL/AuthenticateService.cpp", 708, "RenewSession2"),
    ("NBL/AuthenticateService.cpp", 765, "GetNGPAuthToken"),
    # Н-82
    ("NBL/IpintConfiguratorHelper.cpp", 934, "DISPLAY_ID"),
    ("NBL/IpintConfiguratorHelper.cpp", 935, "id.empty()"),
    ("NBL/IpintConfiguratorHelper.cpp", 939, "SuggestObjectId"),
    ("NBL/IpintConfiguratorHelper.cpp", 957, "Settings settings{id}"),
    ("NBL/IpintConfiguratorHelper.cpp", 1164, "VIDEO_CHANNEL_UNITTYPE"),
    ("NBL/IpintConfiguratorHelper.cpp", 1201, "CreateNewState<IpintConfigState>"),
    ("NBL/IpintConfiguratorHelper.cpp", 1210, "return ap"),
    ("IS/ConfigRepo.cpp", 511, "char* SuggestObjectId"),
    ("IS/ConfigRepo.cpp", 520, "m_snapshot->GetNames"),
    ("IS/ConfigRepo.cpp", 525, "GetObjectType() != objectTypeView"),
    ("IS/ConfigRepo.cpp", 541, "m_idMutex"),
    ("IS/ConfigRepo.cpp", 547, "++objectId"),
    ("NBL/DetectorConfigurator.cpp", 2142, "std::string AddDetectorUnit"),
    ("NBL/DetectorConfigurator.cpp", 2146, "SuggestObjectId"),
    ("NBL/DetectorConfigurator.cpp", 2226, "GenerateUUID"),
    ("NBL/DetectorConfigurator.cpp", 2231, "CreateNewState<DetectorConfigState>"),
    ("NBL/DetectorConfigurator.cpp", 2243, "return ap"),
    ("NBL/GroupsHelper.cpp", 47, "UuidFromString"),
    ("NBL/GroupManager.cpp", 399, "for (const bl::groups::Group& g : req.added_groups())"),
    ("NBL/GroupManager.cpp", 402, "badUUID"),
    ("NBL/GroupManager.cpp", 406, "STATE_NEW"),
    ("NBL/GroupManager.cpp", 409, "g.parent().empty()"),
    ("NBL/GroupManager.cpp", 455, "Removing Groups"),
    ("NBL/GroupManager.cpp", 471, "STATE_DEAD"),
    ("NBL/ArchiveConfigurator.cpp", 3559, "ArchiveSettings::ArchiveSettings(std::string const& color)"),
    ("NBL/ArchiveConfigurator.cpp", 3761, "std::string AddArchiveUnit"),
    ("NBL/ArchiveConfigurator.cpp", 3766, "getPropertyString(props, \"color\")"),
    ("NBL/ArchiveConfigurator.cpp", 3778, "CreateNewState<ArchiveConfigState>"),
    ("NBL/ConfiguratorUtils.cpp", 24, "SettingsBase::SettingsBase"),
    ("NBL/ConfiguratorUtils.cpp", 43, "SetObjectType(serviceType()).SetObjectId(m_id)"),
    ("NBL/ArchiveConfigurator.cpp", 443, "std::string getVolumeId"),
    ("NBL/ArchiveConfigurator.cpp", 445, "ToBase32"),
    ("NBL/ArchiveConfigurator.cpp", 1455, "getVolumeId(volume)"),
    ("NBL/ArchiveConfigurator.cpp", 1598, "PROP_VOLUME_ID"),
    ("NBL/ArchiveConfigurator.cpp", 1603, "GenerateUUIDString"),
    ("NBL/ArchiveConfigurator.cpp", 1608, "volume already exists"),
    ("NBL/ArchiveConfigurator.cpp", 1698, "objectStorageVolumeSettings.volumeId"),
    # Н-83
    ("NBL/DomainManager.cpp", 79, "void fillNode"),
    ("NBL/DomainManager.cpp", 82, "status.HostName"),
    ("NBL/DomainManager.cpp", 104, "void fillResponse"),
    ("NBL/DomainManager.cpp", 111, "domainName == node.Status.DomainName"),
    ("NBL/DomainManager.cpp", 116, "DomainName.in()).empty()"),
    ("NBL/DomainManager.cpp", 119, "add_free_nodes"),
    ("NBL/DomainManager.cpp", 201, "void enumerateNodesHandler"),
    ("NBL/DomainManager.cpp", 267, "auto requestNodeStatus"),
    ("NBL/DomainManager.cpp", 276, "GetSelfInfo"),
    ("NBL/DomainManager.cpp", 295, "realNodeName"),
    ("NBL/DomainManager.cpp", 307, "Check that the node is free"),
    ("NBL/DomainManager.cpp", 311, "NODE_IS_NOT_FREE"),
    ("../ngp.axxon/Setup/debian2/next/instance.conf.in.in", 6, "NGP_PORT_BASE"),
    ("../ngp.axxon/Setup/debian2/next/instance.conf.in.in", 8, "NGP_NODE_NAME"),
    ("../ngp.axxon/Setup/debian2/next/control.sh.in", 138, "--ngp-node-name"),
    ("../ngp.axxon/Setup/debian2/next/control.sh.in", 139, "--ngp-port-base"),
    ("RC/src/Envar.cpp", 335, "uint16_t CEnvar::NgpPortBase"),
    ("RC/src/Envar.cpp", 345, "uint16_t CEnvar::NgpPortSpan"),
    ("RC/src/Envar.cpp", 413, "std::string CEnvar::NgpNodeName"),
    ("RC/src/Envar.cpp", 420, "NGP_NODE_NAME"),
    ("RC/src/Envar.cpp", 583, "uint16_t CEnvar::NativeBLPort"),
    ("RC/src/Envar.cpp", 585, "NGP_NATIVE_BL_PORT"),
    ("NBL/Module.cpp", 338, "serverAddress"),
    ("../ngp.axxon/Vendor/default.config", 82, "NGP_CORBA_BASE_PORT"),
    ("../ngp.axxon/Vendor/default.config", 83, "NGP_NATIVE_BL_PORT"),
    ("../ngp.axxon/Vendor/default.config", 88, "NGP_HTTP_PORT_L"),
    ("../ngp.axxon/Vendor/default.config", 99, "NGP_CONSUL_TCP_PORTS"),
    ("../ngp.axxon/Setup/docker/next/docker-compose.template", 34, "network_mode: \"host\""),
]

REQUIRED = [
    "## 1. Н-79.",
    "## 2. Н-80.",
    "## 3. Н-81.",
    "## 4. Н-82.",
    "## 5. Н-83.",
    "GetRevisionInfo` и `SetRevision` возвращают `UNIMPLEMENTED",
    "LOCAL, CLEAN_LOCAL, SHARED, CLEAN_SHARED",
    "| SharedKV, включая `configurator/…` | **Да, через `SHARED`**",
    "| Записанный видеоархив | **Нет** |",
    "все роли, назначенные пользователю",
    "| Серверный `AVDetector` |",
    "| Папка `Group` |",
    "| Блочный `ArchiveVolume` |",
    "| Объектный `ArchiveVolume` |",
    "24 реальных узла NGP",
    "П-С-1.", "П-С-2.", "П-С-3.", "П-С-4.", "П-С-5.", "П-С-6.",
]


def expand(path):
    for key in sorted(ABBR, key=len, reverse=True):
        if path == key:
            return ABBR[key]
        if path.startswith(key + "/"):
            return ABBR[key] + path[len(key):]
    return path


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as file:
        return file.read().splitlines()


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


def required():
    print("== Обязательные фрагменты ==")
    text = open(NOTE, encoding="utf-8").read()
    bad = 0
    for fragment in REQUIRED:
        ok = fragment in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {fragment}")
    print(f"Всего фрагментов: {len(REQUIRED)}, расхождений: {bad}\n")
    return bad


def audit():
    print("== Ссылки заметки ==")
    text = open(NOTE, encoding="utf-8").read().splitlines()
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|cmake|c|in|template|config|sh))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for number, line in enumerate(text, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            first, final = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            if not os.path.isfile(os.path.join(ROOT, last)):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            lines = read(last)
            if final > len(lines) or first > final:
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{first}-{final} (строк {len(lines)})")
                continue
            print(f"заметка:{number} {last}:{first}{'-' + str(final) if final != first else ''} | {lines[first - 1].strip()[:100]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    failures = anchors() + required() + audit()
    print(f"\nИТОГ: расхождений {failures}")
