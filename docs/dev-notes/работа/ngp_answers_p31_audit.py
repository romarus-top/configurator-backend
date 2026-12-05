#!/usr/bin/env python3
"""Самопроверка docs/dev-notes/ngp-ответы-3.1.md (Н-126…Н-131).

Проверяет опорные строки, все ссылки путь:строка и обязательные части ответа.
Запуск из корня worktree:
    python3 docs/dev-notes/работа/ngp_answers_p31_audit.py \
        > docs/dev-notes/работа/ngp_answers_p31_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-3.1.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "DI3": "../ngp.axxon/mmss/DeviceIpint_3",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "EM2": "../ngp.axxon/CIS/ExecManager2",
    "AH": "../ngp.axxon/CIS/AppHost",
    "SM": "../ngp.axxon/CIS/SecurityManager",
    "RC": "../ngp.axxon/Vendor/RuntimeConfig",
    "HP": "../ngp.axxon/mmss/HttpPlugin",
    "C": "../consolem",
}

ANCHORS = [
    ("P/domain/DomainManager.proto", 31, "rpc ProclaimDomain"),
    ("P/domain/DomainManager.proto", 46, "message Node"),
    ("P/domain/DomainManager.proto", 85, "message EnumerateNodesResponse"),
    ("P/domain/DomainManager.proto", 155, "message ProclaimDomainRequest"),
    ("NBL/DomainManager.cpp", 540, "GenerateUUIDString"),
    ("NBL/DomainManager.cpp", 542, "credentialsProvided"),
    ("NBL/DomainManager.cpp", 602, "NODE_IS_NOT_FREE"),
    ("NBL/DomainManager.cpp", 618, "authenticateWithUserAndPassword"),
    ("NBL/DomainConfigurator.cpp", 122, "virtual std::string AddUnit"),
    ("NBL/DomainConfigurator.cpp", 126, "proclaimDomain"),
    ("NBL/DomainConfigurator.cpp", 147, "friendlyName"),
    ("NBL/DomainConfigurator.cpp", 168, "SetFriendlyName"),
    ("NBL/DomainConfigurator.cpp", 195, "PrepareRemoveUnit"),
    ("NBL/DomainConfigurator.cpp", 197, "return false"),
    ("NBL/DomainConfigurator.cpp", 269, "ForwardRequestToRemoteNode"),
    ("NBL/DomainConfigurator.cpp", 282, "changeFriendlyName"),
    ("IS/HostAgent.cpp", 585, "GetDomain()"),
    ("IS/HostAgent.cpp", 598, "AddNode(newDomainName"),
    ("SM/ConfigurationImpl.cpp", 846, "CreateNewConfiguration"),
    ("SM/ConfigurationImpl.cpp", 851, "SRole admin"),
    ("SM/ConfigurationImpl.cpp", 857, "SUser rootUser"),
    ("IS/SecurityManager.cpp", 763, "ProclaimAdmin"),
    ("IS/SecurityManager.cpp", 770, "CreateNewAuthBackend"),
    ("IS/DomainConfig.h", 31, "FriendlyName"),
    ("IS/DomainConfig.h", 37, "friendly_name"),
    ("IS/DomainConfig.h", 84, "FriendlyName = friendlyName"),
    ("NBL/NodeStatesWatchdog.cpp", 352, "Include<InfraServer::ObjName>"),
    ("NBL/NodeStatesWatchdog.cpp", 412, "GetFriendlyName()"),
    ("NBL/NodeStatesWatchdog.cpp", 499, "Domain.DisplayName"),
    ("NBL/NodeStatesWatchdog.cpp", 540, "actualNodesList.count"),
    ("NBL/NodeStatesWatchdog.cpp", 545, "HOST_STOPPED"),
    ("NBL/NodeStatesWatchdog.cpp", 547, "nodes.erase"),
    ("IS/TicketArchive.cpp", 432, "t.IsExclusion()"),
    ("IS/TicketArchive.cpp", 433, "m_tickets.clear()"),
    ("IS/HomelessDomainState.cpp", 291, "Archive(\"\", false)"),
    ("NBL/AuthMetadataProcessor.cpp", 22, "DomainManager/ProclaimDomain"),
    ("P/discovery/Discovery.proto", 48, "message DiscoveryRequest"),
    ("P/discovery/Discovery.proto", 78, "rpc DiscoverNode"),
    ("P/discovery/Discovery.proto", 81, "rpc GetNodeDiscoveryProgress"),
    ("DI3/CDiscovery.cpp", 501, "m_discoveryProgress"),
    ("DI3/CDiscovery.cpp", 503, "m_deviceInfoCache"),
    ("DI3/CDiscovery.cpp", 519, "EP_NEVER_RAN"),
    ("DI3/CDiscovery.cpp", 620, "m_deviceInfoCache"),
    ("DI3/CDiscovery.cpp", 677, "EP_RUNNING"),
    ("DI3/CDiscovery.cpp", 682, "ENotReady"),
    ("DI3/CDiscovery.cpp", 684, "client->StartDiscovery()"),
    ("DI3/CDiscovery.cpp", 693, "m_deviceInfoCache.length(0)"),
    ("DI3/CDiscovery.cpp", 699, "stopIfAbandonedAfterTimeoutMillisec"),
    ("DI3/CDiscovery.cpp", 709, "scheduleConfirmationCheck"),
    ("DI3/CDiscovery.cpp", 726, "result = m_deviceInfoCache"),
    ("DI3/CDiscovery.cpp", 775, "m_confirmationCheckTimer.expires_after"),
    ("DI3/CDiscovery.cpp", 785, "StopDiscovery(nullptr)"),
    ("DI3/CDiscovery.cpp", 495, "m_deviceSearchTimeoutSec = 30"),
    ("DI3/CDiscovery.cpp", 658, "deviceManager->StopSearch()"),
    ("DI3/CDiscovery.cpp", 817, "dm->StopSearch()"),
    ("NBL/DiscoveryService.cpp", 28, "SLEEP_TIMEOUT = 1000"),
    ("NBL/DiscoveryService.cpp", 40, "PROGRESS_STATE_INTERRUPTED"),
    ("NBL/DiscoveryService.cpp", 226, "SLEEP_TIMEOUT * 3"),
    ("NBL/DiscoveryService.cpp", 236, "grpc::UNAVAILABLE"),
    ("NBL/DiscoveryService.cpp", 306, "GetDiscoveryProgress()"),
    ("NBL/DiscoveryService.cpp", 307, "GetDiscoveryResult()"),
    ("NBL/DiscoveryService.cpp", 325, "EP_COMPLETED"),
    ("NBL/DiscoveryService.cpp", 328, "CancelPromise"),
    ("NBL/DiscoveryService.cpp", 330, "return; // cancelled"),
    ("P/license/LicenseService.proto", 141, "message LicenseKeyResponse"),
    ("P/license/LicenseService.proto", 161, "message Constraint"),
    ("P/license/LicenseService.proto", 173, "message LeaseInfo"),
    ("P/license/LicenseService.proto", 175, "string feature"),
    ("P/license/LicenseService.proto", 176, "int32 count"),
    ("P/license/LicenseService.proto", 201, "LeasesInfo acquired"),
    ("P/license/LicenseService.proto", 202, "Constraints total"),
    ("P/license/LicenseService.proto", 241, "message LicenseKeyInfoResponse"),
    ("P/license/LicenseService.proto", 265, "message GetDomainLicenseKeyInfoResponse"),
    ("P/license/LicenseService.proto", 374, "rpc GetDomainLicenseKeyInfo"),
    ("NBL/LicenseService.cpp", 249, "GetKeyBitstream()"),
    ("NBL/LicenseService.cpp", 323, "GetGlobalConstraints()"),
    ("NBL/LicenseService.cpp", 366, "No node is specified"),
    ("NBL/LicenseService.cpp", 420, "GetAcquiredLeasesInfo"),
    ("NBL/LicenseService.cpp", 429, "GetConstraints"),
    ("NBL/LicenseService.cpp", 487, "DistributeLicenseKey(da)"),
    ("NBL/LicenseService.cpp", 523, "DEMO_LICENSE_NAME"),
    ("NBL/LicenseService.cpp", 537, "DistributeLicenseKey(da)"),
    ("NBL/LicenseService.cpp", 607, "GetLicenseKeyInfo()"),
    ("NBL/LicenseService.cpp", 658, "EnumerateHostStatuses"),
    ("NBL/LicenseService.cpp", 670, "grpc::UNAVAILABLE"),
    ("NBL/LicenseService.cpp", 692, "mutable_key_info"),
    ("NBL/LicenseService.cpp", 869, "HasUnrestrictedAccess"),
    ("IS/LicenseService.cpp", 185, "GetGlobalConstraints"),
    ("IS/LicenseService.cpp", 205, "GetConstraints"),
    ("IS/LicenseService.cpp", 213, "GetNodeConstraints"),
    ("IS/LicenseService.cpp", 238, "liRaw.feature"),
    ("IS/LicenseService.cpp", 240, "liRaw.leaseId"),
    ("P/events/Events.proto", 95, "ET_LicenseServiceEvent = 48"),
    ("P/events/Events.proto", 429, "oneof reporter"),
    ("P/events/Events.proto", 435, "oneof value"),
    ("P/events/Events.proto", 438, "RestrictionsUpdated restrictions_updated"),
    ("NBL/EventTransform.cpp", 666, "LS_RestrictionsUpdated"),
    ("NBL/EventTransform.cpp", 667, "mutable_restrictions_updated"),
    ("../ngp.axxon/CIS/LicenseService/src/LeaseProducerBase.cpp", 48, "OnUpdateRestrictions"),
    ("../ngp.axxon/CIS/LicenseService/src/LeaseProducerBase.cpp", 50, "LS_RestrictionsUpdated"),
    ("P/config/ServerSettings.proto", 27, "map<string, LogLevel>"),
    ("P/config/ServerSettings.proto", 40, "repeated string failed_nodes"),
    ("P/config/ServerSettings.proto", 56, "rpc GetLogLevel"),
    ("P/config/ServerSettings.proto", 63, "rpc SetLogLevel"),
    ("P/config/ServerSettings.proto", 70, "rpc DropLogs"),
    ("NBL/ServerSettings.cpp", 99, "LogLevel()"),
    ("NBL/ServerSettings.cpp", 123, "ChangeLogLevel"),
    ("NBL/ServerSettings.cpp", 149, "DropLogs()"),
    ("EM2/ExecutionManager.cpp", 399, "EMCommand::LogLevel"),
    ("EM2/ExecutionManager.cpp", 405, "GetMaxLevel()"),
    ("EM2/ExecutionManager.cpp", 417, "EMCommand::DropLogs"),
    ("EM2/ExecutionManager.cpp", 1279, "DropAndRotateLogs()"),
    ("EM2/ExecutionManager.cpp", 1281, "DropLogsAndReopenLogChannels()"),
    ("AH/src/AppHost.cpp", 230, "PARAM_NGP_LOG_LEVEL"),
    ("AH/src/AppHost.cpp", 307, "nDebugLevel"),
    ("RC/src/Envar.cpp", 428, "NgpLogLevel"),
    ("RC/src/Envar.cpp", 1386, "NGP_DOMAIN_VERIFICATION_PERIOD_MS"),
    ("IS/HostAgent.cpp", 1195, "ComputerName"),
    ("IS/HostAgent.cpp", 1196, "NgpVersion"),
    ("IS/HostAgent.cpp", 1207, "GetInstalledAxxonAddonVersions"),
    ("IS/HostAgent.cpp", 1213, "addonPrefix"),
    ("HP/CommonPlugin.cpp", 29, "addon__IPDriverPack"),
    ("HP/CommonPlugin.cpp", 30, "addon__DetectorPack"),
    ("HP/CommonPlugin.cpp", 102, "DriverPackVersion"),
    ("HP/CommonPlugin.cpp", 105, "DetectorPackVersion"),
    ("NBL/DomainService.cpp", 172, "GetAvailableNodes()"),
    ("NBL/DomainService.cpp", 434, "node_name()"),
    ("NBL/DomainService.cpp", 460, "set_computer_name"),
    ("NBL/DomainService.cpp", 461, "set_server_version"),
    ("NBL/DomainService.cpp", 474, "AdditionalInfo.length()"),
    ("P/domain/Domain.proto", 1149, "message GetSelfInfoResponse"),
    ("P/domain/Domain.proto", 1235, "rpc GetSelfInfo"),
    ("NBL/NodeService.cpp", 585, "set_node_name"),
    ("NBL/NodeService.cpp", 586, "set_domain"),
    ("NBL/NodeService.cpp", 587, "set_native_bl_endpoints"),
    ("NBL/NodeService.cpp", 1717, "req.node_name()"),
    ("NBL/NodeService.cpp", 1735, "GetSelfInfo()"),
    ("NBL/DomainManager.cpp", 276, "GetSelfInfo()"),
    ("NBL/DomainManager.cpp", 308, "DomainName"),
    ("NBL/DomainManager.cpp", 311, "NODE_IS_NOT_FREE"),
    ("NBL/DomainManager.cpp", 334, "DistributeTickets"),
    ("IS/Domain.cpp", 1205, "t.IsExclusion()"),
    ("IS/Domain.cpp", 1211, "actualMembers.insert"),
    ("IS/Domain.cpp", 1217, "MemberCrashed"),
    ("IS/Domain.cpp", 1253, "Cleanup staled nodes"),
    ("IS/Domain.cpp", 1264, "NodeRemoved"),
    ("IS/NodeNotifier.h", 94, "NodeStopped"),
    ("IS/NodeNotifier.h", 96, "m_nodeStatuses.erase"),
    ("NBL/ConfigurationService.cpp", 141, "add_unreachable_objects"),
    ("NBL/ConfigurationService.cpp", 153, "CONFIG_ERROR_UNKNOWN"),
    ("NBL/ConfigurationService.cpp", 154, "fanout request has failed"),
    ("NBL/ConfigurationService.cpp", 165, "req.removed()"),
    ("NBL/ConfigurationService.cpp", 169, "CONFIG_ERROR_UNKNOWN"),
    ("NBL/ConfigurationService.cpp", 2074, "SendFanoutRequest"),
    ("P/domain/Domain.proto", 217, "message Relay"),
    ("P/domain/Domain.proto", 355, "repeated Relay relay"),
    ("P/domain/Domain.proto", 419, "repeated Relay relay"),
    ("NBL/ComponentModel.cpp", 1047, "StateControl.relay"),
    ("NBL/ComponentModel.cpp", 1062, "IoDeviceChannel"),
]

REQUIRED = [
    "## 1. Н-126.", "## 2. Н-127.", "## 3. Н-128.",
    "## 4. Н-129.", "## 5. Н-130.", "## 6. Н-131.",
    "Действие контракта → источник NGP",
    "Однозначный вывод по `BUSY`",
    "Однозначный вывод по `stopDiscovery`",
    "### 3.2. Пример ответов для поддельного NGP",
    "## 7. Проверить на стенде", "## 8. Итог для планировщика",
    "## 9. Открытые вопросы", "## 11. Источники и ревизии",
]
FORBIDDEN = ["осуществляется", "в целях", "данный", "настоящий", "в рамках", "функционал", "оптимизация"]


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
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}" + ("" if ok else f" | есть: {got.strip()[:100]}"))
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def links(text):
    print("== Ссылки заметки ==")
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|json|PIN))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    seen = set()
    for no, line in enumerate(text, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            start, end = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            seen.add((last, start, end))
            if not os.path.isfile(os.path.join(ROOT, last)):
                bad += 1
                print(f"[нет файла] заметка:{no} {last}")
                continue
            lines = read(last)
            if start < 1 or end > len(lines) or start > end:
                bad += 1
                print(f"[вне файла] заметка:{no} {last}:{start}-{end} (строк {len(lines)})")
                continue
            print(f"заметка:{no} {last}:{start}{'-' + str(end) if end != start else ''} | {lines[start - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total} (уникальных {len(seen)}), ошибок: {bad}\n")
    return bad, total, len(seen)


def structure(text):
    print("== Структура и язык ==")
    whole = "\n".join(text)
    bad = 0
    for item in REQUIRED:
        ok = item in whole
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {item}")
    for number in range(1, 9):
        item = f"П31-{number}"
        ok = item in whole
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] стендовая проверка {item}")
    for word in FORBIDDEN:
        found = re.search(rf"\b{re.escape(word)}\b", whole, re.IGNORECASE)
        bad += bool(found)
        print(f"[{'НЕТ' if found else 'ok'}] запрещённое слово: {word}")
    return bad


if __name__ == "__main__":
    note_lines = open(NOTE, encoding="utf-8").read().splitlines()
    failures = anchors()
    link_failures, link_count, unique_count = links(note_lines)
    failures += link_failures + structure(note_lines)
    print(f"ИТОГ: опор {len(ANCHORS)}, ссылок {link_count} (уникальных {unique_count}), расхождений {failures}")
