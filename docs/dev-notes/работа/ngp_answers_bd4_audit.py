#!/usr/bin/env python3
"""Самопроверка docs/dev-notes/ngp-ответы-бд-4.md (Н-44.1…Н-44.4).

Проверяет опорные строки, обязательные фрагменты, три поля сообщения
и все ссылки на строки исходников.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_bd4_audit.py > docs/dev-notes/работа/ngp_answers_bd4_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-бд-4.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "OFF": "../ngp.axxon/BL/NativeBL.offers",
    "CH": "../ngp.axxon/Primitives/CorbaHelpers/include/CorbaHelpers",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "UI": "/home/roman/Shared/axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices",
}

ANCHORS = [
    ("P/events/Events.proto", 87, "ET_ConfigLinkageChangedEvent = 45"),
    ("P/events/Events.proto", 2155, "message ConfigLinkageChangedEvent"),
    ("P/events/Events.proto", 2158, "string name = 1"),
    ("P/events/Events.proto", 2161, "string type = 2"),
    ("P/events/Events.proto", 2164, "string node_name = 3"),
    ("NBL/TopologyProvider.cpp", 70, "staleLinkageEntities"),
    ("NBL/TopologyProvider.cpp", 75, "std::set_symmetric_difference"),
    ("NBL/TopologyProvider.cpp", 89, "FromString(link.Entity).SetAccessPoint"),
    ("NBL/TopologyProvider.cpp", 90, "FromString(link.Target).SetAccessPoint"),
    ("NBL/TopologyProvider.cpp", 91, "originServiceName != targetServiceName && doesExist"),
    ("NBL/TopologyProvider.cpp", 93, "staleLinkageEntities.insert"),
    ("NBL/TopologyProvider.cpp", 99, "Find and forcedly push cameras"),
    ("NBL/TopologyProvider.cpp", 130, "observer.Changed"),
    ("NBL/TopologyProvider.cpp", 134, "staleLinkageEntities.insert"),
    ("NBL/TopologyProvider.cpp", 141, "!cam->IsLocal() || cam->IsIncomplete()"),
    ("NBL/TopologyProvider.cpp", 144, "observer.Changed"),
    ("NBL/TopologyProvider.cpp", 146, "FromString(cam->Id()).SetAccessPoint"),
    ("NBL/TopologyProvider.cpp", 149, "staleLinkageEntities.insert"),
    ("NBL/TopologyProvider.cpp", 215, "sendCorbaEvents"),
    ("NBL/TopologyProvider.cpp", 267, "CommonDeviceChangedEvent"),
    ("NBL/TopologyProvider.cpp", 268, "CameraChangedEvent"),
    ("NBL/TopologyProvider.cpp", 270, "ArchiveChangedEvent"),
    ("NBL/TopologyProvider.cpp", 272, "addAllComponentEvents<ComponentChangedEvent>"),
    ("NBL/TopologyProvider.cpp", 274, "addLinkageChangedEvents"),
    ("NBL/TopologyProvider.cpp", 276, "addGroupMembershipChangedEvents"),
    ("NBL/TopologyProvider.cpp", 279, "SendEvents"),
    ("NBL/TopologyProvider.cpp", 306, "ConfigLinkageChangedEvent ev"),
    ("NBL/TopologyProvider.cpp", 309, "ev.set_name(name)"),
    ("NBL/TopologyProvider.cpp", 311, "ev.set_type"),
    ("NBL/TopologyProvider.cpp", 312, "ev.set_node_name"),
    ("NBL/TopologyProvider.cpp", 313, "MakeBinaryEvent(ev)"),
    ("NBL/TopologyProvider.cpp", 379, "PurgeOffersBy(removedServices)"),
    ("NBL/TopologyProvider.cpp", 384, "PurgeOffersBy(changedServices)"),
    ("NBL/TopologyProvider.cpp", 405, "m_offersCache.Load(offers)"),
    ("NBL/TopologyProvider.cpp", 427, "observeChanges"),
    ("NBL/TopologyProvider.cpp", 437, "OnConfigChanges"),
    ("NBL/TopologyProvider.cpp", 472, "applyConfigChanges"),
    ("NBL/TopologyProvider.cpp", 475, "OnSharedConfigChanges"),
    ("NBL/TopologyProvider.cpp", 513, "applyConfigChanges"),
    ("OFF/include/offers/OffersCache.h", 69, "Offer in NGP"),
    ("OFF/include/offers/OffersCache.h", 161, "Object --relation--> Target"),
    ("OFF/include/offers/OffersCache.h", 166, "ServiceConfig(config)"),
    ("OFF/include/offers/OffersCache.h", 177, "Link to configuration"),
    ("OFF/include/offers/OffersCache.h", 182, "std::string Target"),
    ("OFF/include/offers/OffersCache.h", 199, "using FacilitiesList"),
    ("OFF/include/offers/OffersCache.h", 200, "using LinksList"),
    ("OFF/include/offers/OffersCache.h", 201, "using MembershipList"),
    ("OFF/src/OffersCache.cpp", 70, "AddAssociationOffer"),
    ("OFF/src/OffersCache.cpp", 84, "ASSOCIATION_OFFER_TYPE"),
    ("OFF/src/OffersCache.cpp", 122, "AddDefaultArchiveOffer"),
    ("OFF/src/OffersCache.cpp", 140, "DEFAULT_ARCHIVE_OFFER_TYPE"),
    ("OFF/src/OffersCache.cpp", 148, "AddTagAndTrackOffer"),
    ("OFF/src/OffersCache.cpp", 172, "TAG_AND_TRACK_OFFER"),
    ("OFF/src/OffersCache.cpp", 179, "AddFacilityOffer"),
    ("OFF/src/OffersCache.cpp", 191, "boost::get<ReferenceProperty>"),
    ("OFF/src/OffersCache.cpp", 194, "Link link"),
    ("OFF/src/OffersCache.cpp", 219, "ASSOCIATION_OFFER_TYPE"),
    ("OFF/src/OffersCache.cpp", 223, "MEMBERSHIP_OFFER_TYPE"),
    ("OFF/src/OffersCache.cpp", 227, "DEFAULT_ARCHIVE_OFFER_TYPE"),
    ("OFF/src/OffersCache.cpp", 231, "TAG_AND_TRACK_OFFER"),
    ("NBL/ArchiveConfigurator.cpp", 3328, "composeStorageAP"),
    ("NBL/ArchiveConfigurator.cpp", 3348, "context.CameraAccessPoint"),
    ("NBL/ArchiveConfigurator.cpp", 3353, "STORAGE_SOURCE_OFFER"),
    ("NBL/ArchiveConfigurator.cpp", 3354, "addStorageRef(storageAP)"),
    ("NBL/ArchiveConfigurator.cpp", 3356, "addMediaSource(s.AccessPoint)"),
    ("NBL/ArchiveConfigurator.cpp", 3357, "addOrigin(s.Origin)"),
    ("NBL/ArchiveConfigurator.cpp", 3360, "addBindingName(bindingName)"),
    ("NBL/ComponentModel.cpp", 949, "createStorageSource"),
    ("NBL/ComponentModel.cpp", 953, "source.Storage"),
    ("NBL/ComponentModel.cpp", 954, "source.MediaSource"),
    ("NBL/ComponentModel.cpp", 955, "source.Origin"),
    ("NBL/ComponentModel.cpp", 964, "BINDING_NAME_PROP"),
    ("NBL/DetectorConfigurator.cpp", 504, "DETECTOR_EVENT_OFFER"),
    ("NBL/DetectorConfigurator.cpp", 505, "addMedia_Source(mainConf.sourceName)"),
    ("NBL/DetectorConfigurator.cpp", 524, "addParentDetector"),
    ("NBL/ComponentModel.cpp", 1079, "createDetectorComponent"),
    ("NBL/ComponentModel.cpp", 1081, "DETECTOR_EVENT_OFFER"),
    ("NBL/ComponentModel.cpp", 1129, "PARENT_DETECTOR_PROP"),
    ("NBL/ComponentModel.cpp", 1130, "detector.ParentDetector"),
    ("NBL/ComponentModel.h", 1342, "StorageSource"),
    ("NBL/ComponentModel.h", 1343, "MultimediaStorage"),
    ("NBL/ComponentModel.h", 1344, "Detector"),
    ("NBL/IpintConfiguratorHelper.cpp", 2977, "Sources/src."),
    ("NBL/IpintConfiguratorHelper.cpp", 2979, "STORAGE_SOURCE_OFFER"),
    ("NBL/IpintConfiguratorHelper.cpp", 2982, "addMediaSource(origin)"),
    ("CH/ObjectName.h", 221, 'return "hosts"'),
    ("CH/ObjectName.h", 230, 'value.append(this->Id()).append("/")'),
    ("CH/ObjectName.h", 232, 'value.append("/").append(data.AccessPoint)'),
    ("CH/ObjectName.h", 246, "P_OWNER"),
    ("CH/ObjectName.h", 247, "P_ID_KIND"),
    ("CH/ObjectName.h", 248, "GetAccessPoint"),
    ("CH/ObjectName.h", 627, "SetAccessPoint"),
    ("CH/ObjectName.h", 629, "m_data.AccessPoint"),
    ("NBL/EventTypeTraits.h", 819, "ConfigLinkageChangedEvent"),
    ("NBL/EventTypeTraits.h", 823, "ET_ConfigLinkageChangedEvent"),
    ("NBL/EventTypeTraits.h", 828, "t.name()"),
    ("NBL/EventTypeTraits.h", 829, "t.type()"),
    ("NBL/EventTypeTraits.h", 830, "t.node_name()"),
    ("NBL/Events.cpp", 93, "TypesFromBinaryEvent"),
    ("NBL/Events.cpp", 100, "ConfigLinkageChangedEvent"),
    ("IS/ConfigRepo.cpp", 807, "OnSnapshotChanged"),
    ("IS/ConfigRepo.cpp", 821, "changes.removed"),
    ("IS/ConfigRepo.cpp", 822, "changes.modified"),
    ("IS/ConfigRepo.cpp", 823, "changes.created"),
    ("IS/ConfigRepo.cpp", 837, "RT_LOCAL"),
    ("IS/ConfigRepo.cpp", 848, "configChanged.ServiceName"),
    ("IS/ConfigRepo.cpp", 854, "configChanged.Version.Id"),
    ("IS/ConfigRepo.cpp", 855, "MakeEvent"),
    ("IS/ConfigRepo.cpp", 857, "SendEvents"),
    ("NBL/EventTransform.cpp", 1729, "ConfigChangedEvent"),
    ("NBL/EventTransform.cpp", 1731, "RT_LOCAL"),
    ("NBL/EventTransform.cpp", 1736, "out.set_name"),
    ("NBL/EventTransform.cpp", 1738, "out.set_type"),
    ("NBL/EventTransform.cpp", 1739, "out.set_node_name"),
    ("NBL/EventTransform.cpp", 1741, "out.set_etag"),
    ("NBL/EventTransform.cpp", 1751, "SharedConfigChangedEvent"),
    ("NBL/EventTransform.cpp", 1753, "RT_SHARED"),
    ("NBL/EventTransform.cpp", 1773, "out.set_name"),
    ("NBL/EventTransform.cpp", 1775, "out.set_etag"),
    ("NBL/EventSupplier.cpp", 181, "contains(item, m_filter.include())"),
    ("NBL/EventSupplier.cpp", 197, "std::any_of"),
    ("NBL/EventSupplier.cpp", 205, "fCurrent && eExternal"),
    ("NBL/EventSupplier.cpp", 208, "fType != eType"),
    ("NBL/EventSupplier.cpp", 211, "fSubject.empty()"),
    ("NBL/EventSupplier.cpp", 214, "fSubject == esubject"),
    ("NBL/DomainNotificationService.cpp", 44, "IsStrictlyLocalEvent"),
    ("NBL/DomainNotificationService.cpp", 63, "ET_SharedConfigChangedEvent"),
    ("NBL/DomainNotificationService.cpp", 67, "return false"),
    ("NBL/DomainNotificationService.cpp", 101, "unspecified"),
    ("NBL/DomainNotificationService.cpp", 102, "strictlyCurrentNode"),
    ("NBL/DomainNotificationService.cpp", 105, "m_domainWideEvents.insert"),
    ("NBL/DomainNotificationService.cpp", 191, "GetAvailableNodes"),
    ("NBL/DomainNotificationService.cpp", 192, "GetFiltersForTheNode"),
    ("NBL/DomainNotificationService.cpp", 318, "GetFiltersSplittedByNode"),
    ("NBL/DomainNotificationService.cpp", 337, "AsyncEventReader_t"),
    ("NBL/DomainNotificationService.cpp", 339, "external = nodeId != m_nodeName"),
    ("NBL/DomainNotificationService.cpp", 348, "ev.set_external(external)"),
    ("NBL/DomainNotificationService.cpp", 350, "supplier->SendEvents"),
    ("UI/ConfigurationServiceProxy.cs", 583, "ConfigLinkageChanged.Connect"),
    ("UI/ConfigurationServiceProxy.cs", 586, "Changed"),
    ("UI/ConfigurationServiceProxy.cs", 587, "Name = ev.Name"),
    ("UI/ConfigurationServiceProxy.cs", 588, "NodeName = ev.NodeName"),
    ("UI/ConfigurationServiceProxy.cs", 589, "Type = ev.Type"),
    ("UI/ConfigurationServiceProxy.cs", 700, "_relinkedUnits.TryGetValue"),
    ("UI/ConfigurationServiceProxy.cs", 705, "getTopConfigUnit"),
    ("UI/ConfigurationServiceProxy.cs", 706, "UnitChangeTag"),
    ("internal/index/load.go", 154, 'case "ArchiveContext"'),
    ("internal/index/load.go", 156, "snapshot.Bindings"),
    ("internal/index/build.go", 300, "archivesByCamera"),
    ("internal/index/build.go", 304, 'properties["archiveId"]'),
    ("internal/index/build.go", 312, "len(archives) > 1"),
    ("internal/ngp/events.go", 79, "subscriptionTypes"),
    ("internal/ngp/events.go", 82, "subscriptionTypes"),
    ("internal/ngp/events.go", 90, "ET_ObjectActivatedEvent"),
    ("internal/ngp/events.go", 388, "convertEvent"),
    ("internal/ngp/events.go", 450, "default:"),
    ("internal/ngp/events.go", 451, "return Event{}, false"),
]

REQUIRED = [
    "Н-44.1 — да",
    "Н-44.2 — да",
    "Н-44.3 — частично",
    "Н-44.4 — да",
    "Итог для БД-4:** тип 45 не нужен",
    "ConfigLinkageChangedEvent` (45) | **Бакенду не нужно",
    "П-БД-17",
    "Shared-пакета со ссылками, который меняет записи текущего индекса, не найдено",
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


def fields():
    print("== Поля ConfigLinkageChangedEvent ==")
    lines = read(expand("P/events/Events.proto"))
    start = next(i for i, line in enumerate(lines) if line.strip() == "message ConfigLinkageChangedEvent")
    depth = 0
    opened = False
    body = []
    for line in lines[start:]:
        body.append(line)
        depth += line.count("{") - line.count("}")
        opened = opened or "{" in line
        if opened and depth == 0:
            break
    names = re.findall(r"^\s*string\s+(\w+)\s*=\s*\d+;", "\n".join(body), re.M)
    expected = ["name", "type", "node_name"]
    bad = names != expected
    print(f"Поля: {names}; ожидалось: {expected}")
    print(f"Всего полей: {len(names)}, расхождений: {bad}\n")
    return bad


def audit():
    print("== Ссылки заметки ==")
    text = open(NOTE, encoding="utf-8").read().splitlines()
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|cs))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for number, line in enumerate(text, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            first, last_line = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            full = os.path.join(ROOT, last)
            if not os.path.isfile(full):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            lines = read(last)
            if last_line > len(lines) or first > last_line:
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{first}-{last_line} (строк {len(lines)})")
                continue
            print(f"заметка:{number} {last}:{first}{'-' + str(last_line) if last_line != first else ''} | {lines[first - 1].strip()[:100]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    failures = anchors() + required() + fields() + audit()
    print(f"\nИТОГ: расхождений {failures}")
