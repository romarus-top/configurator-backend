#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-3.4-р0.md (Н-181…Н-184).

1. Опорные утверждения: в строке есть ожидаемый текст.
2. Все ссылки `путь:строка` заметки (C++, proto, markdown): файл есть, строки в пределах файла.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_34_r0_audit.py > docs/dev-notes/работа/ngp_answers_34_r0_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-3.4-р0.md")
ABBR = {
    "NBL": "../ngp.axxon/BL/NativeBL",
    "LS": "../ngp.axxon/BL/LogicServer",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "IDL": "../ngp.axxon/CIS/InfraServer_IDL",
    "SEC": "../ngp.axxon/CIS/SecurityManager",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "GH": "../ngp.axxon/Primitives/GrpcHelpers/src",
    "CU": "../ngp.axxon/Primitives/ConsulUtils/src",
    "RC": "../ngp.axxon/Vendor/RuntimeConfig/src",
}

ANCHORS = [
    # Н-181: аудит ChangeTimeZones
    ("NBL/TimeZonesManager.cpp", 287, "TimeZoneManager(DECLARE_LOGGER_ARG, NCorbaHelpers::IContainer* container, PPermissionChecker permChecker)"),
    ("NBL/TimeZonesManager.cpp", 662, "auto session = m_permChecker->GetReader(ctx.client_metadata());"),
    ("NBL/TimeZonesManager.cpp", 663, "FEATURE_ACCESS_SETTINGS_SETUP"),
    ("NBL/TimeZonesManager.cpp", 691, "ensureHasPermissions(ctx);"),
    ("NBL/TimeZonesManager.cpp", 788, 'tzManager->Apply(change, "Changing TimeZones from Native BL.");'),
    ("NBL/TimeZonesManager.cpp", 805, "return std::make_unique<TimeZoneManager>(ctx.GetLogger(), ctx.GetContainer(), ctx.GetPermissionChecker());"),
    ("IS/GlobalManager.h", 181, "virtual void DoApply(const globC::TPackets &raw, const char *comment)"),
    ("IS/GlobalManager.h", 200, "m_repo->Commit(cs.Get(), comment)"),
    ("IS/GlobalManager.h", 320, "virtual void Apply(const globC::TPackets &raw, const char *comment)"),
    ("P/events/Events.proto", 226, "enum EAuditEventType"),
    ("NBL/SecurityService.cpp", 1779, "m_auditor->RoleSetup"),

    # Н-182: предел размера и стоимость пересоздания
    ("GH/GrpcServer.cpp", 117, "GRPC_ARG_MAX_RECEIVE_MESSAGE_LENGTH, NRuntimeConfig::CEnvar::GrpcMaxReceiveMessageLength()"),
    ("RC/Envar.cpp", 1052, 'NGP_GRPC_MAX_RECEIVE_MESSAGE_LENGTH'),
    ("RC/Envar.cpp", 1070, "return Get(NGP_GRPC_MAX_RECEIVE_MESSAGE_LENGTH, 4 * 1024 * 1024);"),
    ("IS/ConfigBackendConsul.cpp", 134, "AppendObjectParts(request.created, setRecords, deleteKeys);"),
    ("IS/ConfigBackendConsul.cpp", 140, "m_store.ExecTransaction(setRecords, request.removedKeys"),
    ("CU/KVStore.cpp", 458, 'j["Verb"] = "cas";'),
    ("CU/KVStore.cpp", 490, 'j["Verb"] = "delete-tree";'),
    ("CU/KVStore.cpp", 516, "IndexedRecords KvStore::Impl::sendTransaction"),
    ("CU/KVStore.cpp", 564, '"{}/v1/txn"'),
    ("IS/ConfigBackendHg.cpp", 159, "WriteFileBytes(path, part.value);"),
    ("IS/ConfigBackendHg.cpp", 170, "if (!hg->ContainsChanges())"),
    ("IS/GlobalSnapshot.h", 405, "Get(objects, versions, m_objName.c_str());"),
    ("IS/GlobalSnapshot.h", 406, 'Get(relations, versions, "Relation");'),
    ("LS/TimezonesScheduler.cpp", 262, "for (auto const& sh : m_schedulers)"),
    ("LS/TimezonesScheduler.cpp", 304, "timezones = NTimezone::EnumerateTimezones(container.Get());"),
    ("LS/TimezonesScheduler.cpp", 349, "if (m_lastStatusChangeset == changedEvent->Version.Id.in())"),
    ("IDL/Timezone.cpp", 793, "TTimezoneList EnumerateTimezones(NCorbaHelpers::IContainer* container)"),
    ("IDL/Snapshot.h", 36, "slice->Get(InfraServer::Global::GEN_ALL, 0, 0)"),
    ("IDL/Snapshot.h", 81, "TTimezoneSet Roots()"),
    ("IDL/Snapshot.h", 95, "bool IsRoot(const boost::uuids::uuid& id)"),
    ("IDL/Timezone.cpp", 531, "TIntervalList lhs, rhs;"),
    ("IDL/Timezone.cpp", 539, "m_list[i]->GetIntervals(scope, rhs);"),
    ("IDL/Timezone.cpp", 663, "rhs_periods.clear();"),
    ("SEC/SecurityManagerImpl.cpp", 557, "timezones = NTimezone::EnumerateTimezones(container.Get());"),
    ("SEC/SecurityManagerImpl.cpp", 1190, "NT_TIMEZONE"),

    # Н-183: порядок 6 списков, removed+added с одним id, modified_intervals
    ("NBL/TimeZonesManager.cpp", 112, "tz->Oper = STimezone::OP_NONE;"),
    ("NBL/TimeZonesManager.cpp", 135, "tz->Oper = STimezone::OP_UNION;"),
    ("NBL/TimeZonesManager.cpp", 672, "if (usedIds.find(blInterval.id()) != usedIds.end())"),
    ("NBL/TimeZonesManager.cpp", 703, "std::set<TGuid> removedIds;"),
    ("NBL/TimeZonesManager.cpp", 716, "if (req.removed_zones_size() > 0)"),
    ("NBL/TimeZonesManager.cpp", 747, "for (const auto& id : req.removed_intervals())"),
    ("NBL/TimeZonesManager.cpp", 753, "for (const bl::tz::TimeZone& z : req.modified_zones())"),
    ("NBL/TimeZonesManager.cpp", 759, "for (const bl::tz::TZInterval& i : req.modified_intervals())"),
    ("NBL/TimeZonesManager.cpp", 764, "std::unordered_set<std::string> intervalIds;"),
    ("NBL/TimeZonesManager.cpp", 767, "for (const bl::tz::TimeZone& z : req.added_zones())"),
    ("NBL/TimeZonesManager.cpp", 779, "for (const auto& iv : req.added_intervals())"),
    ("IS/GlobalConfig.h", 156, "SModifiable() : State(STATE_NONE) {}"),
    ("IS/GlobalManager.h", 47, "if(!m_snapshot.Add(obj))"),
    ("IS/GlobalManager.h", 53, "if(SModifiable::STATE_DEAD == obj->State && DoRemove(obj))"),
    ("IS/GlobalManager.h", 57, "if(SModifiable::STATE_NONE == obj->State && m_snapshot.Modify(obj))"),
    ("IS/GlobalManager.h", 62, "throw globC::XDoesNotExist"),
    ("IS/GlobalManager.h", 268, "if(SModifiable::STATE_NONE == tz->State && HowManyChildren(tz) > 0)"),
    ("IS/ChangeSet.h", 34, "m_changed.erase(name);"),
    ("IS/ChangeSet.h", 35, "m_removed.erase(name);"),
    ("IS/ChangeSet.h", 43, "CChangeSet& Modify("),
    ("IS/ConfigSnapshot.cpp", 393, "if (incomingVersion != it->second)"),
    ("IS/ConfigSnapshot.cpp", 430, "if (!keys.insert(key).second)"),
    ("IS/ConfigSnapshot.cpp", 481, "if (old == m_cache.end())"),
    ("IS/ConfigBackendConsul.cpp", 75, "rec.ModifyIndex = VersionToModifyIndex(part.version);"),

    # Н-184: TimeZoneMacroCondition через затвор mode.time_zone и лидер домена
    ("LS/MacrosManager.cpp", 45, "m_evFilter = CRootMacroEventFilter::Make("),
    ("LS/MacrosManager.cpp", 78, "if (m_macro->Mode->GetType() == SMacroMode::AUTORULE"),
    ("LS/MacrosManager.cpp", 92, "else if (m_macro->Mode->GetType() == SMacroMode::CONTINUOUS)"),
    ("LS/MacroEventAdapter.cpp", 78, "m_type(ORM::MIT_TimezoneEvent)"),
    ("LS/MacroEventAdapter.cpp", 85, "m_isLocal = evt.Node.in() == GetNgpNodeName();"),
    ("LS/MacroEventFilter.cpp", 42, "if (!onlyLocal || source == s_localNode)"),
    ("LS/MacroEventFilter.cpp", 394, "if (evt->GetType() != ORM::MIT_Keepalive)"),
    ("LS/MacroEventFilter.cpp", 401, "if (!NvrUtils::IsEmptyGuid(pMode->Timezone) && !scheduler->IsActiveTimezone(pMode->Timezone))"),
    ("LS/MacroEventFilter.cpp", 420, "CMacroEventFilter::ProcessMacroEvent(evt);"),
    ("LS/MacroEventFilter.cpp", 446, "if (m_mode->GetType() == SMacroMode::TIMEZONE || m_mode->GetType() == SMacroMode::COMMON)"),
    ("LS/MacroEventFilter.cpp", 448, "c->Node = leader;"),
    ("LS/MacroEventFilter.cpp", 493, "CMacroEventFilter::Subscribe(type, source, true, nodeIsSource);"),
    ("LS/TimezonesScheduler.cpp", 172, "result.Node = NRuntimeConfig::CEnvar::NgpNodeName().c_str();"),
    ("LS/TimezonesScheduler.cpp", 241, "return iter->second->LastBoundary() == NVRBL::TimezonesBoundary::Beginning;"),
]


def expand(path):
    for k in sorted(ABBR, key=len, reverse=True):
        if path.startswith(k + "/"):
            return ABBR[k] + path[len(k):]
    return path


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as f:
        return f.read().splitlines()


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


def audit():
    print("== Ссылки заметки ==")
    text = open(NOTE, encoding="utf-8").read().splitlines()
    abbr_re = "|".join(re.escape(k) for k in sorted(ABBR, key=len, reverse=True))
    pat = re.compile(rf"((?:(?:{abbr_re})|docs|internal|tests)/[A-Za-z0-9_./А-Яа-яЁё-]+\.[a-z]+):(\d+)(?:-(\d+))?")
    bad = 0
    total = 0
    cache = {}
    for lno, line in enumerate(text, 1):
        for m in pat.finditer(line):
            raw_path, a_s, b_s = m.group(1), m.group(2), m.group(3)
            a = int(a_s)
            b = int(b_s) if b_s else a
            total += 1
            rel = expand(raw_path)
            full = os.path.join(ROOT, rel)
            if not os.path.isfile(full):
                bad += 1
                print(f"[НЕТ ФАЙЛА] заметка:{lno} → {raw_path}:{a_s}{'-' + b_s if b_s else ''}")
                continue
            if rel not in cache:
                cache[rel] = read(rel)
            lines = cache[rel]
            if a < 1 or b > len(lines) or a > b:
                bad += 1
                print(f"[ДИАПАЗОН] заметка:{lno} → {raw_path}:{a}-{b} (всего строк: {len(lines)})")
                continue
            sample = lines[a - 1].strip()[:90]
            print(f"[ok] заметка:{lno} → {raw_path}:{a}" + (f"-{b}" if b != a else "") + f" | {sample}")
    print(f"Всего ссылок: {total}, расхождений: {bad}")
    return bad


if __name__ == "__main__":
    b1 = anchors()
    b2 = audit()
    raise SystemExit(1 if (b1 + b2) else 0)
