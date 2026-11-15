#!/usr/bin/env python3
"""Самопроверка docs/dev-notes/ngp-ответы-1.2.md (Н-51…Н-55).

Проверяет опорные строки C++ и proto, обязательные выводы, состав RPC
SharedKVStorageService и все ссылки `путь:строка` из заметки.
Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_p12_audit.py > docs/dev-notes/работа/ngp_answers_p12_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-1.2.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "SM": "../ngp.axxon/CIS/SecurityManager",
    "RC": "../ngp.axxon/Vendor/RuntimeConfig",
    "GH": "../ngp.axxon/Primitives/GrpcHelpers",
    "NCN": "../ngp.axxon/Notification/CommonNotificationCpp",
}

ANCHORS = [
    ("prompts/разработка-бакенда-конфигуратора.md", 203, "Токен дольше 300 с"),
    ("P/config/ConfigurationService.proto", 199, "message ChangeConfigRequest"),
    ("P/config/ConfigurationService.proto", 206, "repeated Unit changed = 2"),
    ("P/config/ConfigurationService.proto", 214, "repeated Unit failed = 1"),
    ("NBL/ConfigurationService.cpp", 176, "splitChangeConfigRequest"),
    ("NBL/ConfigurationService.cpp", 184, "req.changed()"),
    ("NBL/ConfigurationService.cpp", 187, "add_changed()->CopyFrom(u)"),
    ("NBL/ConfigurationService.cpp", 157, "req.changed()"),
    ("NBL/ConfigurationService.cpp", 161, "CONFIG_ERROR_UNKNOWN"),
    ("NBL/ConfigurationService.cpp", 162, "fanout request has failed"),
    ("NBL/ConfigurationService.cpp", 2074, "SendFanoutRequest"),
    ("NBL/ConfigurationService.cpp", 2487, "scheduleChangeUnits"),
    ("NBL/ConfigurationService.cpp", 2546, "CommitAsync"),
    ("NBL/ConfigurationService.cpp", 2615, "waitConfigRepoInSync"),
    ("NBL/ConfigurationService.cpp", 2619, "ForceSyncConfigSnapshot"),
    ("GH/src/GrpcServer.cpp", 117, "GRPC_ARG_MAX_RECEIVE_MESSAGE_LENGTH"),
    ("RC/src/Envar.cpp", 1065, "4 * 1024 * 1024"),
    ("P/config/SharedKeyValueStorage.proto", 9, "string key"),
    ("P/config/SharedKeyValueStorage.proto", 10, "string revision"),
    ("P/config/SharedKeyValueStorage.proto", 11, "bytes value"),
    ("P/config/SharedKeyValueStorage.proto", 52, "repeated SharedKVRecord set = 2"),
    ("NBL/SharedKVStorageService.cpp", 35, "ROLE_NAME_PREFIX + prefix"),
    ("NBL/SharedKVStorageService.cpp", 276, "prefix + r.key()"),
    ("NBL/SharedKVStorageService.cpp", 277, "p.Version.Id = r.revision()"),
    ("NBL/SharedKVStorageService.cpp", 293, "m_sharedRepo->Commit"),
    ("IS/ConfigSnapshot.cpp", 393, "incomingVersion != it->second"),
    ("IS/ConfigSnapshot.cpp", 396, "incomingVersion.empty()"),
    ("IS/ConfigSnapshot.cpp", 423, "removedKeys.emplace_back"),
    ("NBL/SharedKVStorageService.cpp", 304, "EConflict"),
    ("NBL/SharedKVStorageService.cpp", 208, "req.items_size() == 0"),
    ("NBL/SharedKVStorageService.cpp", 211, "getNames(prefix)"),
    ("NBL/SharedKVStorageService.cpp", 231, "loadRecordsIfChanged"),
    ("NBL/SharedKVStorageService.cpp", 242, "make_range(packets.in())"),
    ("NBL/SharedKVStorageService.cpp", 246, "set_key"),
    ("NBL/SharedKVStorageService.cpp", 247, "set_revision"),
    ("NBL/SharedKVStorageService.cpp", 257, "AsyncWriteAll"),
    ("IS/ConfigRepo.cpp", 837, "nis::RT_SHARED"),
    ("IS/ConfigRepo.cpp", 848, "configChanged.ServiceName"),
    ("IS/ConfigRepo.cpp", 854, "configChanged.Version.Id"),
    ("IS/ConfigRepo.cpp", 855, "MakeEvent"),
    ("NCN/include/CommonNotificationCpp/EventsFactory.h", 42, "details::MakeEvent"),
    ("NCN/include/CommonNotificationCpp/EventsFactory.h", 78, "CacheableEvent cacheablePrefix"),
    ("NBL/EventTransform.cpp", 1753, "RT_SHARED"),
    ("NBL/EventTransform.cpp", 1773, "out.set_name"),
    ("NBL/EventTransform.cpp", 1774, "out.set_action"),
    ("NBL/EventTransform.cpp", 1775, "out.set_etag"),
    ("P/events/Events.proto", 2103, "message SharedConfigChangedEvent"),
    ("NBL/EventTypeTraits.h", 814, "t.name()"),
    ("NBL/EventSupplier.cpp", 211, "fSubject.empty()"),
    ("NBL/DomainNotificationService.cpp", 63, "ET_SharedConfigChangedEvent"),
    ("NBL/DomainNotificationService.cpp", 102, "IsStrictlyLocalEvent"),
    ("IS/SharedDBOperations.cpp", 233, "void Commit()"),
    ("IS/SharedDBOperations.cpp", 242, "m_onAccepted"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 239, "cleanAndGet"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 271, "sendToDynamicSubscribers(events)"),
    ("P/config/ConfigurationService.proto", 196, "string operation_id = 2"),
    ("NBL/ConfigurationService.cpp", 261, "ch.properties_size() != 0"),
    ("NBL/ConfigurationService.cpp", 2818, "unitConfigurator->ChangeUnit"),
    ("NBL/IpintConfigurator.cpp", 829, "Some changes could be stored on device"),
    ("NBL/IpintConfigurator.cpp", 833, "PROP_LAST_MODIFICATION_TIME"),
    ("NBL/IpintConfigurator.cpp", 834, "changeProperty"),
    ("RC/src/Envar.cpp", 1435, "DEFAULT_AUTH_TOKEN_TTL = 300"),
    ("RC/src/Envar.cpp", 1436, "NGP_AUTH_TOKEN_TTL_SECONDS"),
    ("SM/TokenManager.cpp", 53, "claims.IssuedAt + m_defaultAuthTokenTtl"),
    ("P/auth/Authentication.proto", 319, "rpc RenewSession2"),
    ("NBL/AuthenticateService.cpp", 765, "GetNGPAuthToken"),
    ("NBL/AuthenticateService.cpp", 785, "sm->RenewSession2"),
    ("NBL/AuthenticateService.cpp", 790, "fillResponse"),
    ("SM/SecurityManagerImpl.cpp", 862, "IssueToken(sessionInfo.sid"),
    ("NBL/AuthMetadataProcessor.cpp", 158, "reader->IsExpired()"),
    ("NBL/NotifierImpl.h", 208, "m_checker->GetReader"),
    ("NBL/EventSender.cpp", 163, "AsyncWaitForAny"),
    ("SM/SessionImpl.cpp", 124, "m_claims.ExpirationTime"),
]

REQUIRED = [
    "Н-51 — да",
    "Н-52 — частично",
    "Н-53 — частично",
    "Н-54 — нет",
    "Н-55 — да",
    "по умолчанию 4 МиБ",
    "roles/configurator/leases/op-42",
    '"deadline": "2026-11-16T12:30:00Z"',
    "SharedConfigChangedEvent",
    "last_modification_time",
    "Срок токена по умолчанию — 300 секунд",
    "RenewSession2",
    "П-53",
    "П-54",
    "П-55",
]

FORBIDDEN = [
    "Итог будет внесён после прогона скрипта",
    "SharedKV автоматически удаляет просроченный ключ",
    "ChangeConfig атомарен для всего домена",
    "повтор одинаковой правки камеры является no-op",
    "RenewSession2 обновляет токен внутри открытого потока",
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
        suffix = "" if ok else f"  | есть: {got.strip()[:90]}"
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}{suffix}")
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def phrases():
    print("== Обязательные и запрещённые фрагменты ==")
    text = open(NOTE, encoding="utf-8").read()
    bad = 0
    for fragment in REQUIRED:
        ok = fragment in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] обязательный: {fragment}")
    for fragment in FORBIDDEN:
        ok = fragment not in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] отсутствует: {fragment}")
    print(f"Обязательных: {len(REQUIRED)}, запрещённых: {len(FORBIDDEN)}, расхождений: {bad}\n")
    return bad


def rpc_counts():
    print("== RPC SharedKVStorageService ==")
    text = "\n".join(read(expand("P/config/SharedKeyValueStorage.proto")))
    service = re.search(r"service\s+SharedKVStorageService\s*\{(.*)\}", text, re.S)
    names = re.findall(r"\brpc\s+(\w+)\s*\(", service.group(1) if service else "")
    expected = ["ListRecords", "BatchGetRecords", "Commit", "GetRecordsStream"]
    watch = [name for name in names if re.search(r"watch|subscribe|lease|renew", name, re.I)]
    bad = int(names != expected) + int(bool(watch))
    print(f"[{'ok' if names == expected else 'НЕТ'}] RPC: {len(names)} — {', '.join(names)}")
    print(f"[{'ok' if not watch else 'НЕТ'}] watch/subscribe/lease/renew: {len(watch)}")
    print(f"Расхождений: {bad}\n")
    return bad


def audit():
    print("== Ссылки заметки ==")
    text = open(NOTE, encoding="utf-8").read().splitlines()
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|idl))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for no, line in enumerate(text, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            first, last_line = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            if not os.path.isfile(os.path.join(ROOT, last)):
                bad += 1
                print(f"[нет файла] заметка:{no} {last}")
                continue
            lines = read(last)
            if last_line > len(lines) or first > last_line:
                bad += 1
                print(f"[вне файла] заметка:{no} {last}:{first}-{last_line} (строк {len(lines)})")
                continue
            print(f"заметка:{no} {last}:{first}{'-' + str(last_line) if last_line != first else ''} | {lines[first - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    failures = anchors() + phrases() + rpc_counts() + audit()
    print(f"\nИТОГ: расхождений {failures}")
