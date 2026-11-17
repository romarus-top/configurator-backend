#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-1.3б.md (Н-74).

1. Опорные утверждения: в строке есть ожидаемый текст.
2. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.
3. Приёмка: пять частей Н-74 и таблица для поддельного NGP.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_p13b_audit.py > docs/dev-notes/работа/ngp_answers_p13b_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-1.3б.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "NBC": "../ngp.axxon/BL/NativeBL.common/include/common",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "CR": "../ngp.axxon/Primitives/Crypto/src",
}

ANCHORS = [
    ("P/groups/GroupManager.proto", 20, "string group_id = 1"),
    ("P/groups/GroupManager.proto", 23, "string parent = 4"),
    ("P/groups/GroupManager.proto", 53, "repeated Group added_groups = 3"),
    ("P/groups/GroupManager.proto", 92, "rpc ChangeGroups"),
    ("NBL/GroupsHelper.cpp", 47, "group->Id = NCrypto::UuidFromString"),
    ("NBL/GroupManager.cpp", 401, "auto group = convert(g)"),
    ("NBL/GroupManager.cpp", 402, "if (badUUID(group->Id))"),
    ("NBL/GroupManager.cpp", 403, "grpc::StatusCode::INVALID_ARGUMENT"),
    ("NBL/GroupManager.cpp", 406, "group->State = SModifiable::STATE_NEW"),
    ("NBL/GroupManager.cpp", 409, "g.parent().empty() ? Config::DEFUALT_GROUP_ID"),
    ("NBL/GroupManager.cpp", 411, "relation->Parent ="),
    ("NBL/GroupManager.cpp", 412, "relation->Child = group->Id"),
    ("NBL/GroupManager.cpp", 462, "getAllChildsOf(groupsSnapshot, removeList, id)"),
    ("NBL/GroupManager.cpp", 469, "PGroup group = std::make_shared<SGroup>()"),
    ("NBL/GroupManager.cpp", 471, "group->State = SModifiable::STATE_DEAD"),
    ("NBL/GroupManager.cpp", 481, "gManager->Apply(change"),
    ("NBL/GroupManager.cpp", 605, "void getAllChildsOf"),
    ("NBL/GroupManager.cpp", 610, "getAllChildsOf(groups, childs, child.group_id())"),
    ("NBL/GroupManager.cpp", 131, "m_configRepo->GetSeveralConfigParts"),
    ("NBL/GroupManager.cpp", 159, "packet.MetaOffers = metaOffers"),
    ("NBL/GroupManager.cpp", 166, "m_configRepo->Commit(changeSet"),
    ("CR/Uuid.cpp", 19, "MIN_UUID_LENGTH = 16"),
    ("CR/Uuid.cpp", 103, "strlen(str) < MIN_UUID_LENGTH"),
    ("CR/Uuid.cpp", 105, "boost::uuids::nil_generator nilGen"),
    ("NBL/GroupManager.cpp", 289, "bool badUUID"),
    ("NBL/GroupManager.cpp", 291, "return m_nilGen == ui"),
    ("IS/GlobalSnapshot.h", 48, "ordered_unique<member<TObject"),
    ("IS/GlobalSnapshot.h", 165, "bool Add(const PObject object)"),
    ("IS/GlobalSnapshot.h", 168, "return m_objects.insert(object).second"),
    ("IS/GlobalManager.h", 45, "case SModifiable::STATE_NEW"),
    ("IS/GlobalManager.h", 47, "if(!m_snapshot.Add(obj))"),
    ("IS/GlobalManager.h", 48, "throw globC::XTheIdIsNotUnique()"),
    ("IS/GlobalManager.h", 53, "STATE_DEAD == obj->State && DoRemove(obj)"),
    ("IS/GlobalManager.h", 62, "throw globC::XDoesNotExist"),
    ("IS/GlobalManager.h", 81, "CheckExistence(rel->Parent)"),
    ("IS/GlobalManager.h", 82, "CheckExistence(rel->Child)"),
    ("IS/GlobalManager.h", 98, "if(!m_snapshot.Lookup(id))"),
    ("IS/GlobalManager.h", 99, "throw globC::XDoesNotExist"),
    ("IS/GlobalManager.h", 103, "if(!m_snapshot.Remove(obj))"),
    ("IS/GlobalManager.h", 107, "m_cs.Remove(name"),
    ("IS/GlobalManager.h", 110, "m_snapshot.GetFamily(family, obj->Id)"),
    ("IS/GlobalManager.h", 116, "m_cs.Remove(name"),
    ("IS/GlobalManager.h", 193, "std::for_each(packs.begin()"),
    ("IS/GlobalManager.h", 195, "throw globC::XNothingToCommit()"),
    ("IS/GlobalManager.h", 200, "m_repo->Commit(cs.Get(), comment)"),
    ("IS/GlobalManager.h", 204, "catch(const CORBA::UserException&) { throw; }"),
    ("IS/GlobalSnapshot.h", 209, "GetParents(lock, family, object)"),
    ("IS/GlobalSnapshot.h", 210, "GetChildren(lock, family, object)"),
    ("IS/GroupsManager.cpp", 147, "DoApply(raw, comment)"),
    ("NBC/SafeWaitAsyncExec.h", 34, "catch (const CORBA::Exception& e)"),
    ("NBC/SafeWaitAsyncExec.h", 37, "grpc::StatusCode::INTERNAL, \"Operation failed\""),
    ("IS/ChangeSet.h", 38, "m_created.insert"),
    ("IS/ChangeSet.h", 61, "m_removed.insert"),
    ("IS/ChangeSet.h", 84, "pack->ServiceName ="),
    ("IS/SharedDatabaseManager.cpp", 296, "CreateGroupsManager(m_containerCommon.Get(), configRepo)"),
    ("IS/SharedDatabaseManagerHg.cpp", 588, "CreateConfigRepoHg("),
    ("IS/SharedDatabaseManagerHg.cpp", 589, "m_groupConfigRepo, true)"),
    ("IS/SharedDatabaseManagerConsul.cpp", 60, "Notification::SCOPE_NODE"),
    ("IS/ConfigRepo.cpp", 875, "const auto scope = qualifyOffers"),
    ("IS/ConfigRepo.cpp", 886, "const bool qualifyOffers = !isShared"),
    ("IS/ConfigRepo.cpp", 821, "NotifyStatus(changes.removed"),
    ("IS/ConfigRepo.cpp", 832, "events->length(static_cast<CORBA::ULong>(packets.size()))"),
    ("IS/ConfigRepo.cpp", 837, "configChanged.Repository ="),
    ("IS/ConfigRepo.cpp", 841, "for (const auto& packet : packets)"),
    ("IS/ConfigRepo.cpp", 848, "configChanged.ServiceName ="),
    ("IS/ConfigRepo.cpp", 854, "configChanged.Version.Id ="),
    ("IS/ConfigRepo.cpp", 855, "NCommonNotification::MakeEvent(configChanged"),
    ("NBL/EventTransform.cpp", 1753, "in.Repository != InfraServer::New::RT_SHARED"),
    ("NBL/EventTransform.cpp", 1773, "out.set_name(in.ServiceName.in())"),
    ("NBL/EventTransform.cpp", 1774, "out.set_action(convertStatus(in.Status))"),
    ("NBL/EventTransform.cpp", 1775, "out.set_etag(in.Version.Id.in())"),
    ("P/events/Events.proto", 82, "ET_SharedConfigChangedEvent = 80"),
    ("P/events/Events.proto", 45, "ET_GroupMembershipChangedEvent = 19"),
    ("P/events/Events.proto", 1717, "string group_id = 1"),
    ("NBL/DomainNotificationService.cpp", 63, "ET_SharedConfigChangedEvent"),
    ("NBL/DomainNotificationService.cpp", 103, "if (unspecified && !strictlyCurrentNode)"),
    ("NBL/TopologyProvider.cpp", 276, "addGroupMembershipChangedEvents(m_observer.GetChanged()"),
    ("NBL/TopologyProvider.cpp", 293, "corbaEvents->length(corbaEvents->length() + groups.size())"),
    ("NBL/ComponentModel.h", 1624, "m_included[groupId].insert(c.Id())"),
    ("NBL/ComponentModel.h", 1639, "m_excluded[groupId].insert(c.Id())"),
    ("NBL/ComponentModel.h", 1701, "Groups GetChanged()"),
    ("NBL/ComponentModel.cpp", 511, "camera.AddGroup(gr)"),
    ("NBL/ComponentConverter.cpp", 254, "if (groups.contains(g))"),
    ("NBL/ComponentConverter.cpp", 256, "camera->add_group_ids(g)"),
    ("NBL/EventTypeTraits.h", 430, "ET_GroupMembershipChangedEvent"),
    ("NBL/EventTypeTraits.h", 435, "t.group_id()"),
]

REQUIRED = [
    "## 1. Н-74.1.",
    "## 2. Н-74.2.",
    "## 3. Н-74.3.",
    "## 4. Н-74.4.",
    "## 5. Н-74.5.",
    "### Таблица для поддельного NGP",
    "Повторный `added_groups` с тем же id в одном вызове",
    "`removed_groups`: группа с поддеревом",
    "`removed_groups`: несуществующий id",
    "Создание или правка с несуществующим `parent`",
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


def audit():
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
            if not os.path.isfile(os.path.join(ROOT, last)):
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
    return bad


def acceptance():
    print("\n== Приёмочные проверки ==")
    text = open(NOTE, encoding="utf-8").read()
    bad = 0
    for phrase in REQUIRED:
        ok = phrase in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {phrase}")
    count = text.count("**Вопрос brief.**")
    ok = count == 5
    bad += not ok
    print(f"[{'ok' if ok else 'НЕТ'}] вопросов brief: {count}, ожидается 5")
    print(f"Приёмочных проверок: {len(REQUIRED) + 1}, расхождений: {bad}")
    return bad


if __name__ == "__main__":
    failures = anchors() + audit() + acceptance()
    print(f"\nИТОГ: расхождений {failures}")
