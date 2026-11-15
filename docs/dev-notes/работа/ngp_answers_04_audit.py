#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-0.4.md (Н-38, Н-43…Н-48).

1. Опорные утверждения: в указанной строке есть ожидаемый текст.
2. Все ссылки `путь:строка` заметки: файл существует, диапазон не выходит за файл.
3. Обязательные разделы, таблицы и выводы присутствуют.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_04_audit.py > docs/dev-notes/работа/ngp_answers_04_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-0.4.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "CU": "../ngp.axxon/Primitives/ConsulUtils",
    "GH": "../ngp.axxon/Primitives/GrpcHelpers/src",
    "LS": "../ngp.axxon/BL/LogicServer",
    "NCN": "../ngp.axxon/Notification/CommonNotificationCpp",
    "MMSS": "../ngp.axxon/mmss",
    "C": "../consolem",
}

ANCHORS = [
    ("P/config/ConfigurationService.proto", 101, "message Unit"),
    ("P/config/ConfigurationService.proto", 110, "repeated Property properties"),
    ("P/config/ConfigurationService.proto", 199, "message ChangeConfigRequest"),
    ("P/config/ConfigurationService.proto", 206, "repeated Unit changed"),
    ("P/config/ConfigurationService.proto", 211, "message ChangeConfigResponse"),
    ("P/config/ConfigurationService.proto", 214, "repeated Unit failed"),
    ("P/config/Errors.proto", 10, "CONFIG_ERROR_PERMISSION_DENIED"),
    ("P/config/Errors.proto", 17, "EConfigurationError code"),
    ("P/config/SharedKeyValueStorage.proto", 49, "message SharedKVCommitRequest"),
    ("P/config/SharedKeyValueStorage.proto", 53, "repeated SharedKVRecordInfo removed"),
    ("P/config/SharedKeyValueStorage.proto", 61, "EConflict"),
    ("NBL/ConfigurationService.cpp", 146, "on_changeconfig_error"),
    ("NBL/ConfigurationService.cpp", 153, "CONFIG_ERROR_UNKNOWN"),
    ("NBL/ConfigurationService.cpp", 154, "fanout request has failed"),
    ("NBL/ConfigurationService.cpp", 176, "splitChangeConfigRequest"),
    ("NBL/ConfigurationService.cpp", 252, "ChangeConfigRequest filter"),
    ("NBL/ConfigurationService.cpp", 261, "ch.properties_size()"),
    ("NBL/ConfigurationService.cpp", 2019, "MAX_ATTEMPTS = 15"),
    ("NBL/ConfigurationService.cpp", 2027, "changeConfig(GET_LOGGER_PTR"),
    ("NBL/ConfigurationService.cpp", 2053, "XCurrentStateChanged"),
    ("NBL/ConfigurationService.cpp", 2074, "SendFanoutRequest"),
    ("NBL/ConfigurationService.cpp", 2456, "void changeConfig"),
    ("NBL/ConfigurationService.cpp", 2504, "FlushChangedStates"),
    ("NBL/ConfigurationService.cpp", 2527, "ch.empty()"),
    ("NBL/ConfigurationService.cpp", 2546, "CommitAsync"),
    ("NBL/ConfigurationService.cpp", 2615, "waitConfigRepoInSync"),
    ("NBL/ConfigurationService.cpp", 2800, "scheduleChangeUnits"),
    ("NBL/ConfigurationService.cpp", 2818, "ChangeUnit"),
    ("NBL/FanoutCall.h", 85, "!status.ok()"),
    ("NBL/SendFanoutRequest.h", 47, "void onError"),
    ("NBL/SendFanoutRequest.h", 51, "m_makeErrorResponseFunc"),
    ("NBL/IpintConfigurator.cpp", 697, "PrepareChangeUnit"),
    ("NBL/IpintConfigurator.cpp", 703, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/IpintConfigurator.cpp", 817, "const auto parsedUnitId"),
    ("NBL/IpintConfigurator.cpp", 829, "Some changes could be stored on device"),
    ("NBL/IpintConfigurator.cpp", 833, "PROP_LAST_MODIFICATION_TIME"),
    ("NBL/IpintConfigurator.cpp", 884, "canModifyCameraComponent"),
    ("NBL/IpintConfigurator.cpp", 886, "Insufficient privileges"),
    ("NBL/IpintChangeUnit.cpp", 18, "void changeUnit"),
    ("NBL/IpintChangeUnit.cpp", 21, "getPropertyBoolOrDefault"),
    ("NBL/IpintChangeUnit.cpp", 260, "ChangeDevice"),
    ("NBL/IpintChangeUnit.cpp", 285, "getPropertyStringOrDefault"),
    ("NBL/IpintChangeUnit.cpp", 322, "ChangeVideoChannel"),
    ("NBL/IpintChangeUnit.cpp", 333, "DISPLAY_NAME"),
    ("NBL/IpintChangeUnit.cpp", 349, "changeGeoLocationProperties"),
    ("NBL/IpintChangeUnit.cpp", 850, "ChangeVideoStream"),
    ("NBL/IpintChangeUnit.cpp", 874, "newStreamId >= maxCount"),
    ("NBL/IpintChangeUnit.cpp", 920, "forbidden to switch off the mainstream"),
    ("NBL/IpintChangeUnit.cpp", 1044, "void changeProperty"),
    ("NBL/IpintChangeUnit.cpp", 1131, "kValueString"),
    ("NBL/IpintChangeUnit.cpp", 1145, "kValueInt32"),
    ("NBL/IpintChangeUnit.cpp", 1183, "changePropertiesFromPublicParams"),
    ("NBL/IpintChangeUnit.cpp", 1193, "std::find_if(modelProps"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 36, "findBoolProperty"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 41, "PROP_NAME_ADDRESS"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 42, "PROP_NAME_PORT"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 44, "PROP_NAME_PASSWORD"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 111, "PROP_NAME_PORT"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 114, "setIntRange"),
    ("NBL/IpintConfiguratorHelper.cpp", 3468, "canModifyDevice"),
    ("NBL/IpintConfiguratorHelper.cpp", 3473, "CAMERA_ACCESS_FULL"),
    ("NBL/IpintConfiguratorHelper.cpp", 3484, "canModifyCameraComponent"),
    ("NBL/IpintConfiguratorHelper.cpp", 3743, "set_min_double"),
    ("NBL/IpintConfiguratorHelper.cpp", 3789, "findDoubleProperty"),
    ("NBL/IpintConfiguratorHelper.cpp", 3794, "getLimited<double>"),
    ("NBL/IpintListUnit.cpp", 65, "addIntPropLocalized"),
    ("NBL/IpintListUnit.cpp", 81, "set_min_int"),
    ("NBL/IpintListUnit.cpp", 104, "RESOLUTION_PROP"),
    ("NBL/IpintListUnit.cpp", 241, "PROP_NAME_CODEC_VIDEO"),
    ("NBL/IpintListUnit.cpp", 601, "VIDEO_CHANNEL_UNITTYPE"),
    ("NBL/IpintListUnit.cpp", 664, "listGeoLocationProperties"),
    ("NBL/IpintListUnit.cpp", 682, "ENABLED_PROP"),
    ("NBL/ArchiveConfigurator.cpp", 67, "constant_recording"),
    ("NBL/ArchiveConfigurator.cpp", 102, "DAY_DEPTH_MIN"),
    ("NBL/ArchiveConfigurator.cpp", 105, "PRERECORD_SEC_MIN"),
    ("NBL/ArchiveConfigurator.cpp", 586, "PROP_CONSTANT_REC"),
    ("NBL/ArchiveConfigurator.cpp", 587, "PROP_PRERECORD_SEC"),
    ("NBL/ArchiveConfigurator.cpp", 593, "PROP_DAY_DEPTH"),
    ("NBL/ArchiveConfigurator.cpp", 610, "PROP_BIND_DETECTOR_STORYBOARDS"),
    ("NBL/ArchiveConfigurator.cpp", 711, "FillConfigInfo"),
    ("NBL/ArchiveConfigurator.cpp", 2628, "ctx.ConstantRecording"),
    ("NBL/ArchiveConfigurator.cpp", 2630, "ctx.PreRecording"),
    ("NBL/ArchiveConfigurator.cpp", 2633, "getLimited<int>"),
    ("NBL/ArchiveConfigurator.cpp", 2658, "availableVideoStreams.end()"),
    ("NBL/ArchiveConfigurator.cpp", 3355, "addDefaultState"),
    ("NBL/ConfiguratorUtils.cpp", 47, "SettingsBase::SaveToPacket"),
    ("NBL/ConfiguratorUtils.cpp", 51, "packet.Version = m_version"),
    ("NBL/ConfiguratorUtils.cpp", 295, "FillConfigInfoDFT"),
    ("NBL/ConfiguratorUtils.cpp", 303, "unit.config_name().empty()"),
    ("NBL/ConfiguratorUtils.h", 119, "flushChangedState"),
    ("NBL/ConfiguratorUtils.h", 129, "changeSet.Modified"),
    ("NBL/ConfiguratorUtils.h", 187, "void FillConfigInfo"),
    ("NBL/ConfiguratorUtils.h", 190, "set_config_etag"),
    ("NBL/PropertyHelper.h", 998, "INVALID_ARGUMENT"),
    ("NBL/PropertyHelper.h", 1012, "checkLimits"),
    ("NBL/SharedKVStorageService.cpp", 23, "ROLE_NAME_PREFIX"),
    ("NBL/SharedKVStorageService.cpp", 35, "ROLE_NAME_PREFIX + prefix"),
    ("NBL/SharedKVStorageService.cpp", 262, "void CommitHandler"),
    ("NBL/SharedKVStorageService.cpp", 275, "changeSet.Created"),
    ("NBL/SharedKVStorageService.cpp", 277, "p.Version.Id = r.revision()"),
    ("NBL/SharedKVStorageService.cpp", 287, "changeSet.Removed"),
    ("NBL/SharedKVStorageService.cpp", 293, "m_sharedRepo->Commit"),
    ("NBL/SharedKVStorageService.cpp", 302, "XRetry"),
    ("NBL/SharedKVStorageService.cpp", 310, "XCurrentStateChanged"),
    ("IS/ConfigSnapshot.cpp", 101, "SnapshotChange MakeChange"),
    ("IS/ConfigSnapshot.cpp", 103, "packet.Version.Id"),
    ("IS/ConfigSnapshot.cpp", 302, "CommitOutcome Commit"),
    ("IS/ConfigSnapshot.cpp", 306, "BuildCommitRequest"),
    ("IS/ConfigSnapshot.cpp", 308, "m_backend->Commit"),
    ("IS/ConfigSnapshot.cpp", 311, "ApplyLocalCommit"),
    ("IS/ConfigSnapshot.cpp", 377, "BuildCommitRequest"),
    ("IS/ConfigSnapshot.cpp", 380, "totalChanges == 0"),
    ("IS/ConfigSnapshot.cpp", 393, "incomingVersion != it->second"),
    ("IS/ConfigSnapshot.cpp", 396, "0.0.0.0.0"),
    ("IS/ConfigSnapshot.cpp", 421, "removedKeys.reserve"),
    ("IS/ConfigSnapshot.cpp", 423, "request.removedKeys.emplace_back"),
    ("IS/ConfigSnapshot.cpp", 431, "duplicate packets"),
    ("IS/ConfigSnapshot.cpp", 480, "m_cache.find(key)"),
    ("IS/ConfigSnapshot.cpp", 495, "changes.modified"),
    ("IS/ConfigSnapshot.cpp", 508, "m_listener"),
    ("IS/ConfigRepo.cpp", 645, "Commit(const nis::SChangeSet"),
    ("IS/ConfigRepo.cpp", 668, "m_commitMutex"),
    ("IS/ConfigRepo.cpp", 690, "XConfigBackendInconsistent"),
    ("IS/ConfigRepo.cpp", 693, "XInconsistentChangeSet"),
    ("IS/ConfigRepo.cpp", 818, "SendChanges"),
    ("IS/ConfigRepo.cpp", 837, "RT_SHARED"),
    ("IS/ConfigRepo.cpp", 854, "packet.revision"),
    ("IS/ConfigBackendHg.cpp", 129, "RepoStorageSnapshot Commit"),
    ("IS/ConfigBackendHg.cpp", 170, "ContainsChanges"),
    ("IS/ConfigBackendHg.cpp", 175, "hg->Commit"),
    ("IS/ConfigBackendHg.cpp", 406, "MakeEmptyIncremental"),
    ("IS/ConfigBackendHg.cpp", 447, "stored.version"),
    ("IS/Hg.cpp", 792, "manifest --debug"),
    ("IS/Hg.cpp", 1345, "combineRevisions"),
    ("IS/Hg.cpp", 1356, "uint8_t l, uint8_t r"),
    ("IS/Hg.cpp", 1357, "boost::algorithm::hex"),
    ("IS/Hg.cpp", 1401, "std::move(revision)"),
    ("IS/ConfigBackendConsul.cpp", 54, "rec.ModifyIndex"),
    ("IS/ConfigBackendConsul.cpp", 75, "VersionToModifyIndex"),
    ("IS/ConfigBackendConsul.cpp", 130, "RepoStorageSnapshot Commit"),
    ("IS/ConfigBackendConsul.cpp", 140, "ExecTransaction"),
    ("IS/ConfigBackendConsul.cpp", 174, "RecordsToSnapshot"),
    ("IS/ConfigBackendConsul.cpp", 276, "MonitorChanges"),
    ("IS/ConfigBackendConsul.cpp", 290, "LoadRecords"),
    ("IS/ConfigBackendConsul.cpp", 325, "RecordsToSnapshot"),
    ("IS/ConfigCodec.cpp", 36, "main.meta.offers.metaoffers.secrets"),
    ("IS/ConfigCodec.cpp", 38, "SplitVersion"),
    ("IS/ConfigCodec.cpp", 68, "fmt::join"),
    ("IS/SharedDBOperations.cpp", 192, "void Prepare"),
    ("IS/SharedDBOperations.cpp", 224, "a new head has been created"),
    ("IS/SharedDBOperations.cpp", 233, "void Commit"),
    ("IS/SharedDBOperations.cpp", 242, "m_onAccepted"),
    ("IS/Domain.cpp", 442, "void Execute"),
    ("IS/Domain.cpp", 492, "CommitRequest"),
    ("IS/Domain.cpp", 493, "CommitPrepare"),
    ("IS/Domain.cpp", 497, "Commit"),
    ("CU/src/KVStore.cpp", 100, "TRIGGER_COMPRESSION_VALUE_SIZE"),
    ("CU/src/KVStore.cpp", 435, "ExecTransaction"),
    ("CU/src/KVStore.cpp", 458, "cas"),
    ("CU/src/KVStore.cpp", 564, "/v1/txn"),
    ("GH/GrpcServer.cpp", 117, "GRPC_ARG_MAX_RECEIVE_MESSAGE_LENGTH"),
    ("NBL/EventTransform.cpp", 1729, "SConfigChangedEvent"),
    ("NBL/EventTransform.cpp", 1741, "set_etag"),
    ("NBL/EventTransform.cpp", 1751, "SharedConfigChangedEvent"),
    ("NBL/EventTransform.cpp", 1753, "RT_SHARED"),
    ("NBL/DomainNotificationService.cpp", 44, "IsStrictlyLocalEvent"),
    ("NBL/DomainNotificationService.cpp", 63, "ET_SharedConfigChangedEvent"),
    ("MMSS/StorageSettings/StorageSettings.cpp", 421, "bAutoConnect"),
    ("MMSS/MMServer/Storage.cpp", 566, "CStorage::CreateSource"),
    ("MMSS/MMServer/Storage.cpp", 603, "DefaultState"),
    ("MMSS/MMServer/Storage.cpp", 628, "SetState"),
    ("MMSS/MMServer/StorageSource.cpp", 680, "DoStart"),
    ("MMSS/MMServer/StorageSource.cpp", 684, "m_sink->Start"),
    ("LS/WriteArchiveHandler.cpp", 54, "m_binding->Write(true)"),
    ("LS/ArchiveBinding.cpp", 64, "CArchiveBinding::Write"),
    ("LS/ArchiveBinding.cpp", 74, "EStateControlClientDirective"),
    ("LS/ArchiveBinding.cpp", 78, "channel->SetState"),
    ("LS/StateControlClientFactory.cpp", 141, "CreateSharedStateControlClient"),
    ("LS/StateControlClientFactory.cpp", 147, "Notification::StateControl::DAEMON"),
    ("NCN/src/StateControlClient.cpp", 37, "StateControl::ON"),
    ("NCN/src/StatePlanner.h", 174, "m_state = m_defaultState"),
    ("NCN/src/StatePlanner.h", 180, "const PDirective highest"),
    ("NCN/src/StatePlanner.h", 186, "m_state = m_defaultState"),
    ("NCN/src/StatePlanner.h", 188, "(m_state || i->State)"),
    ("NBL/ArchiveConfigurator.cpp", 1056, "FEATURE_ACCESS_ARCHIVES_SETUP"),
    ("NBL/ArchiveConfigurator.cpp", 2623, "TODO: check permissions"),
    ("P/events/Events.proto", 2096, "Empty if the packet has been removed"),
    ("C/api/openapi.json", 18124, "writable"),
    ("IS/ConfigSnapshot.cpp", 322, "CopyVersions"),
    ("IS/ConfigSnapshot.cpp", 383, "const auto versions = CopyVersions()"),
    ("IS/ConfigSnapshot.cpp", 393, "incomingVersion != it->second"),
    ("IS/ConfigBackendConsul.cpp", 286, "onRepositoryChanged"),
    ("IS/ConfigBackendConsul.cpp", 290, "LoadRecords"),
    ("IS/ConfigBackendHg.cpp", 175, "hg->Commit"),
    ("IS/Domain.cpp", 459, "GetNodeRefCache"),
    ("IS/Domain.cpp", 460, "if (!refCache)"),
    ("IS/Domain.cpp", 495, "если мы здесь упадем"),
    ("CU/src/KVStore.cpp", 474, "j[\"Index\"]"),
    ("CU/src/KVStore.cpp", 482, "j[\"Verb\"] = \"delete\""),
    ("P/logic/Macro.proto", 74, "message DetectorMacroCondition"),
    ("P/logic/Macro.proto", 317, "message WriteArchiveAction"),
    ("tests/fakengp/control.go", 303, "nextETag"),
    ("tests/fakengp/control.go", 305, "UNVERIFIED"),
    ("C/api/BACKEND.md", 108, "Меняется при любом изменении"),
    ("C/api/BACKEND.md", 109, "Никогда не возвращается"),
    ("C/api/BACKEND.md", 110, "Не меняется без изменений"),
]

REQUIRED = [
    "## 1. Н-43.",
    "## 2. Н-44.",
    "## 3. Н-45.",
    "## 4. Н-46.",
    "## 5. Н-47.",
    "## 6. Н-38.",
    "## 7. Н-48.",
    "| Свойство бакенда | Объект и свойство NGP для `changed` |",
    "| Кандидат | Формат | Норма 1:",
    "### `SharedKVStorageService.Commit`",
    "не проверяет ревизию",
    "8.3 остаётся нужна",
    "8.2 остаётся нужна",
    "constant_recording=false",
    "configurator/ver/<external-id>",
    "Конфликт T-02 ↔ T-03",
    "Порядок наблюдений на двух экземплярах",
    "CAS `pending{owner, expected n, deadline}`",
    "A→B→A — `UNKNOWN`",
    "ложный `EConflict`",
    "Пересоздание с `n=1`",
    "FEATURE_ACCESS_ARCHIVES_SETUP",
    "DefaultState=false",
    "writable",
    "Empty if the packet has been removed",
    "не доказывает, что ничего не записалось",
    "печатные ASCII",
]

FORBIDDEN = [
    "закрывает три нормы",
    "Минимальный вариант версии, который выполняет три нормы",
    "Этот вариант не использует монотонность ревизии SharedKV и потому работает одинаково",
    "Ревизия Hg не монотонна",
    "Hg-ревизия содержимого немонотонна",
    "Строка хэша содержимого, не монотонна",
    "Ревизия ключа A совпадает с первоначальной",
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
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}" + ("" if ok else f" | есть: {got.strip()[:100]}"))
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def required(note_lines):
    print("== Обязательные фрагменты ==")
    text = "\n".join(note_lines)
    bad = 0
    for fragment in REQUIRED:
        ok = fragment in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {fragment}")
    print(f"Всего фрагментов: {len(REQUIRED)}, расхождений: {bad}\n")
    return bad


def forbidden(note_lines):
    print("== Запрещённые прежние утверждения ==")
    text = "\n".join(note_lines)
    bad = 0
    for fragment in FORBIDDEN:
        ok = fragment not in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] отсутствует: {fragment}")
    print(f"Всего проверок: {len(FORBIDDEN)}, расхождений: {bad}\n")
    return bad


def audit(note_lines):
    print("== Ссылки заметки ==")
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|json))?:(\d+)(?:-(\d+))?`")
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
            print(f"заметка:{number} {last}:{start}{'-' + str(end) if end != start else ''} | {lines[start - 1].strip()[:100]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    note = open(NOTE, encoding="utf-8").read().splitlines()
    failures = anchors() + required(note) + forbidden(note) + audit(note)
    print(f"\nИТОГ: опор {len(ANCHORS)}, обязательных фрагментов {len(REQUIRED)}, запрещённых утверждений {len(FORBIDDEN)}, расхождений {failures}")
