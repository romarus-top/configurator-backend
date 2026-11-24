#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-клиент-axxonnext.md.

1. Опорные утверждения: в строке есть ожидаемый текст.
2. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.
3. В кратком выводе девять вопросов, в таблице переноса восемь находок.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_client_audit.py > docs/dev-notes/работа/ngp_answers_client_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-клиент-axxonnext.md")
STAND_NOTE = "docs/dev-notes/приёмка-С-находки.md"
STAND_NOTE_ABS = "/home/roman/Work/configurator-backend/docs/dev-notes/приёмка-С-находки.md"
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "IS": "../ngp.axxon/CIS/InfraServer",
}
CSP = "../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ConfigurationServiceProxy.cs"
CCT = "../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/ChangeConfigTransaction.cs"
EI = "../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/EventIterator.cs"
NSP = "../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NotificationServiceProxy.cs"
NEC = "../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NotificationServiceProxy.EventChannel.cs"
GCI = "../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Connection/GrpcChannelInterceptor.cs"
DS = "../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/DeadlineService.cs"

ANCHORS = [
    (CSP, 2013, "var request = new ChangeConfigRequest"),
    (CSP, 2027, "ChangeConfigStreamAsync(request, _token)"),
    (CSP, 2028, "Added = response.Added"),
    (CSP, 2029, "Failed = response.Failed"),
    ("NBL/ConfigurationService.cpp", 2768, "resp.add_added(unitConfigurator->AddUnit"),
    ("NBL/DetectorConfigurator.cpp", 2146, "SuggestObjectId"),
    ("NBL/DetectorConfigurator.cpp", 2226, "GenerateUUID"),
    ("NBL/ConfigurationService.cpp", 2720, "req.added()"),
    ("NBL/ArchiveConfigurator.cpp", 1044, "ConfigPackets()->Loaded"),
    ("NBL/ArchiveConfigurator.cpp", 3766, "ArchiveSettings settings(getPropertyString(props, \"color\"))"),
    (CSP, 294, "addOrUpdateUnitsAsync"),
    (CSP, 1574, "batchGetUnitsAsync"),
    (CSP, 1618, "var request = new ListUnitsStreamRequest"),
    (CSP, 259, "if (attempt > 1)"),
    (CSP, 260, "Task.Delay(500, token)"),
    (CSP, 268, "attempt < 10"),
    (CSP, 278, "throw new TimeoutException"),
    (CSP, 230, "if multiple parents"),
    (CSP, 215, "addUnitTask.Added.IsNullOrEmpty()"),
    (CSP, 221, "addUnitTask.Failed.Count > 0"),
    (CSP, 2036, "Error.Added = units"),
    (CSP, 2037, "SetException(Error)"),
    (CSP, 207, "await addUnitTask.Run()"),
    (CSP, 211, "new UnitsFailedException(addUnitTask.Units, ex)"),
    (CSP, 191, "RetryWithBackOff"),
    (CSP, 1809, "NgpVersion.Is460Branch"),
    (CSP, 1812, "client.ChangeConfigAsync"),
    (CSP, 1821, "grpc.Client.ChangeConfigStream"),
    (CSP, 1831, "response.MergeFrom"),
    (CCT, 53, "Interlocked.Exchange"),
    (CCT, 58, "server discards duplicates"),
    (CCT, 67, "if (set.Add(unit.Uid))"),
    (CCT, 81, "executeInOrderAsync"),
    (CCT, 109, "ChangeConfigStreamAsync"),
    (CCT, 110, "response.Failed.Any()"),
    (DS, 267, "EServiceOpertions.Add, LONG_TIMEOUT_SEC"),
    (DS, 268, "EServiceOpertions.Change, LONG_TIMEOUT_SEC"),
    (DS, 269, "EServiceOpertions.Remove, LONG_TIMEOUT_SEC"),
    (DS, 270, "EServiceOpertions.Stream, LONG_TIMEOUT_SEC"),
    (GCI, 372, "case StatusCode.Unavailable:"),
    (GCI, 373, "STATUS_UNAVAILABLE_ATTEMPTS"),
    (GCI, 366, "case StatusCode.ResourceExhausted:"),
    ("NBL/ConfigurationService.cpp", 2019, "MAX_ATTEMPTS = 15"),
    ("NBL/ConfigurationService.cpp", 2030, "XCurrentStateChanged"),
    ("NBL/ConfigurationService.cpp", 2057, "MAX_DELAY_TIME = 2000"),
    (CSP, 722, "updateChangedUnitsAsync"),
    (CSP, 727, "var removedUnits = changes.Removed"),
    (CSP, 730, "removedUnits.ForEach(RemoveUnit)"),
    (CSP, 732, "var changedUnits = changes.Changed"),
    (CSP, 737, "addOrUpdateUnitsAsync(changedUnits)"),
    (CSP, 79, "VmWithSubUnits | EUnitDisplayMode.VmWithProperties"),
    (CSP, 1597, "MAX_ITERATIONS = 3"),
    (CSP, 1616, "Math.Pow(10, iteration - 1)"),
    (CSP, 1649, "iterator.NotFoundItems"),
    (CSP, 1646, "iterator.UnreachableItems"),
    (CSP, 591, "BufferAsync(processConfigurationChangesAsync, TimeSpan.FromMilliseconds(800))"),
    (CSP, 614, "Task.Delay(TimeSpan.FromSeconds(5)"),
    (CSP, 645, "foundUnit.Etag.StartsWith(item.Etag"),
    (CSP, 663, "runLoadUnitsTask(getUnitChanges(changeEventGroup))"),
    (CSP, 665, "case ConfigChangedEvent.Types.ChangeAction.Removed:"),
    (CSP, 2144, ".Where(needToLoad)"),
    (CSP, 2166, "unitToLoad.ForceUpdate || unitToLoad.Etag.IsNullOrEmpty()"),
    (CSP, 2174, "!found.Etag.StartsWith(unitToLoad.Etag)"),
    (EI, 53, "CacheableEvent.Descriptor.FullName"),
    (EI, 54, "RenewCachedEvent.Descriptor.FullName"),
    (EI, 55, "WithdrawCachedEvent.Descriptor.FullName"),
    (EI, 68, "SubscriptionId = subscriptionId.ToString()"),
    (EI, 99, "client.PullEvents"),
    (EI, 102, "client.PullDetailedEvents"),
    (EI, 123, "!_ignoredEventTypes.ContainsKey(ev.Body.TypeUrl)"),
    (NEC, 89, "DomainWide = domainWide"),
    (NSP, 109, "EtConfigChangedEvent"),
    (NSP, 110, "EtConfigLinkageChangedEvent"),
    (NSP, 127, "EtSharedConfigChangedEvent"),
    (NSP, 196, "UpdateSubscriptionAsync(eventFilters)"),
    (NSP, 208, "_eventIterator = new EventIterator"),
    (NSP, 210, "failureCount <= 5 ? 500 * failureCount : 10000"),
    (EI, 231, "_root.Grpc.MoveNext"),
    (CSP, 1293, "Observable.Interval(DomainUnitPollingInterval)"),
    (CSP, 1312, "new ListUnitsStreamRequest"),
    (NEC, 148, "ev.Body.TryUnpack(out result)"),
    ("NBL/gRpcEventsFactory.h", 82, "events.add_items()"),
    ("NBL/gRpcEventsFactory.h", 86, "events.add_items()->Swap(&ev)"),
    ("NBL/EventSender.cpp", 98, "mutable_cacheable()"),
    ("NBL/NotifierImpl.h", 206, "withEventDetails"),
    (CSP, 1137, "GetUnitFactoriesAsync"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Configurators/BaseConfigurator.cs", 52, "ListFactoryAsync(parent.Uid, unitType"),
    (CSP, 1853, "EUnitDisplayMode.VmWithFactory"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Descriptors/BaseUnitFactory.cs", 22, "var unit = new Unit { Type = Type }"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Descriptors/BaseUnitFactory.cs", 54, "unitProperty.Value = property.Value"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Descriptors/BaseDetectorUnitFactory.cs", 33, "unitProperty.ValueString = detectorType"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Descriptors/DetectorUnitFactory.cs", 16, "PropertyName.DetectorTypeName"),
    ("../axxonnext.ui/Src/Framework/ITV.Framework.UI.Utility/PropertyName.cs", 51, "DetectorTypeName = \"detector\""),
    ("../axxonnext.ui/Src/Framework/ITV.Framework.Utility/DetectorTypes.cs", 18, "MotionDetected = \"MotionDetection\""),
    ("NBL/DetectorConfigurator.cpp", 2101, "if (cit == index.end())"),
    ("NBL/DetectorConfigurator.cpp", 2206, "initProperties"),
    (CSP, 69, "SourceCache<UnitSurrogates, string>(u => u.Uid)"),
    (CSP, 262, "addedUnitsId"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/DiscoveryProvider.cs", 57, "client.ProbeAsync"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/DiscoveryProvider.cs", 59, "Brand = brand"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/DiscoveryProvider.cs", 60, "ConnectionInfo = connectionInfo"),
    (GCI, 319, "options.Deadline == null"),
    (GCI, 320, "DeadlineService.DefaultDeadline"),
    (DS, 27, "DEFAULT_TIMEOUT_SEC = 60"),
    ("NBL/DiscoveryService.cpp", 353, "req.node()"),
    ("NBL/DiscoveryService.cpp", 379, "info += \"|\" + req.brand()"),
    ("NBL/DiscoveryService.cpp", 383, "dp->Probe"),
    ("NBL/DiscoveryService.cpp", 388, "Failed to execute Probe command."),
    ("internal/ngp/discovery.go", 30, "ProbeRequest{ConnectionInfo: connectionInfo, Brand: brand, Node: node}"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Descriptors/ArchiveUnitFactory.cs", 17, "public Unit Create"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/Descriptors/ArchiveVolumeUnitFactory.cs", 77, "Type = UnitType.ArchiveVolume"),
    ("NBL/ArchiveConfigurator.cpp", 1054, "added->type() == UNIT_TYPE_VOLUME"),
    ("NBL/ArchiveConfigurator.cpp", 1365, "fileName.empty()"),
    ("NBL/ArchiveConfigurator.cpp", 1406, "such volume already exists"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NodeRemoteFileSystem.cs", 35, "TimeSpan.FromMilliseconds(ROOTS_UPDATE_INTERVAL_MS)"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NodeRemoteFileSystem.cs", 117, "client.GetSpaceAsync"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.Contracts/NativeBLExtensions/ConfigExtensions.cs", 356, "IsWritable"),
    ("P/config/FileSystemBrowser.proto", 25, "message FileInfo"),
    ("P/config/FileSystemBrowser.proto", 39, "Free space on the filesystem."),
    ("IS/FileBrowser.cpp", 2494, "listMountedDevices"),
    ("IS/FileBrowser.cpp", 2504, "listRawDevices"),
    ("IS/FileBrowser.cpp", 464, "folders.end() && it == hiddenMounpoints.end()"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.Model/DomainComponentCollections.cs", 173, "GroupMembershipChanged.Connect()"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.Model/DomainComponentCollections.cs", 1862, "View = EViewMode.ViewModeTree"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.Model/DomainComponentCollections.cs", 1874, "CameraAccessForbid"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/MembershipManager.cs", 123, "new SetObjectsMembershipRequest"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/MembershipManager.cs", 124, "AddedObjects.AddRange"),
    ("../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/Configurator/MembershipManager.cs", 125, "RemovedObjects.AddRange"),
]


def expand(path):
    if path == STAND_NOTE:
        return STAND_NOTE_ABS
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


def audit_links():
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
            start, end = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            if not os.path.isfile(os.path.join(ROOT, last)):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            lines = read(last)
            if end > len(lines) or start > end:
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{start}-{end} (строк {len(lines)})")
                continue
            print(f"заметка:{number} {last}:{start}{'-' + str(end) if end != start else ''} | {lines[start - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}\n")
    return bad


def audit_sections():
    print("== Состав вопросов и находок ==")
    text = open(NOTE, encoding="utf-8").read()
    questions = re.findall(r"^- \*\*Н-(\d+) — (да|частично|нет|не найдено)\.\*\*", text, re.MULTILINE)
    expected_questions = [str(number) for number in range(93, 102)]
    found = [number for number, _ in questions]
    findings = re.findall(r"^\| \*\*(Г-8|Г-9|Р-1|Ф-2|Р-П0-3|Р-П0-7|Р-П0-8|Р-ПЗ-1/2) —", text, re.MULTILINE)
    expected_findings = ["Г-8", "Г-9", "Р-1", "Ф-2", "Р-П0-3", "Р-П0-7", "Р-П0-8", "Р-ПЗ-1/2"]
    bad = int(found != expected_questions) + int(findings != expected_findings)
    print(f"Вопросы: {found}; ожидалось: {expected_questions}")
    print(f"Находки: {findings}; ожидалось: {expected_findings}")
    print(f"Расхождений: {bad}\n")
    return bad


if __name__ == "__main__":
    mismatches = anchors() + audit_links() + audit_sections()
    print(f"ИТОГ: опор {len(ANCHORS)}, расхождений {mismatches}")
