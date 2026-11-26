#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-стенд-события.md.

1. Опорные утверждения: в строке есть ожидаемый текст.
2. Обязательные фрагменты: ответы и таблица subjects присутствуют.
3. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_stand_events_audit.py > docs/dev-notes/работа/ngp_answers_stand_events_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-стенд-события.md")
ABBR = {
    "NBL": "../ngp.axxon/BL/NativeBL",
    "NBC": "../ngp.axxon/BL/NativeBLClient/include/NativeBLClient",
    "NCN": "../ngp.axxon/Notification/CommonNotificationCpp/include/CommonNotificationCpp",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "GH": "../ngp.axxon/Primitives/GrpcHelpers/include/GrpcHelpers",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "RC": "../ngp.axxon/Vendor/RuntimeConfig/src",
}

ANCHORS = [
    ("NBL/EventSupplier.cpp", 197, "std::any_of"),
    ("NBL/EventSupplier.cpp", 208, "fType != eType"),
    ("NBL/EventSupplier.cpp", 211, "fSubject.empty()"),
    ("NBL/EventSupplier.cpp", 214, "fSubject == esubject"),
    ("NBL/DomainNotificationService.cpp", 110, "GetNodeName(i.subject())"),
    ("NBL/DomainNotificationService.cpp", 111, "m_cache[node].Include(i.subject(), i.event_type())"),
    ("NBL/DomainNotificationService.cpp", 342, "filterBuilder"),
    ("NBC/FilterBuilder.h", 18, "GetObjectParent()"),
    ("NBC/FilterBuilder.h", 43, "NgpNodeName()"),
    ("NBL/gRpcEventsFactory.h", 142, "SetEventSubjects(subjects, e)"),
    ("NBL/EventTypeTraits.h", 72, "ET_CameraChangedEvent"),
    ("NBL/EventTypeTraits.h", 77, "t.id()"),
    ("NBL/EventTypeTraits.h", 472, "ET_CameraArmStateEvent"),
    ("NBL/EventTypeTraits.h", 477, "g.camera().access_point()"),
    ("NBL/EventTypeTraits.h", 791, "ET_ConfigChangedEvent"),
    ("NBL/EventTypeTraits.h", 796, "t.name()"),
    ("NBL/EventTypeTraits.h", 797, "t.type()"),
    ("NBL/EventTypeTraits.h", 798, "t.node_name()"),
    ("NBL/TopologyProvider.cpp", 185, "changed.set_id(c)"),
    ("NBL/EventTransform.cpp", 1736, "out.set_name(in.ServiceName.in())"),
    ("NBL/EventTransform.cpp", 1738, "out.set_type(objName.GetObjectType())"),
    ("NBL/EventTransform.cpp", 1739, "out.set_node_name(objName.GetObjectParent())"),
    ("P/events/Events.proto", 18, "ET_CameraChangedEvent = 3"),
    ("P/events/Events.proto", 47, "ET_CameraArmStateEvent = 21"),
    ("P/events/Events.proto", 79, "ET_ConfigChangedEvent = 44"),
    ("docs/dev-notes/работа/stand_m1_events.py", 26, 'replace("hosts/", "")'),
    ("docs/dev-notes/работа/stand_m1_events.out.txt", 15, "[Node1/DeviceIpint.1,DeviceIpint,Node1]"),
    ("docs/dev-notes/работа/stand_m1_events.out.txt", 582, "N2subj"),
    ("tests/stand/probe/m1.go", 476, 'Subject: "hosts/Node1"'),
    ("tests/fakengp/notifier.go", 304, "subject == filter.GetSubject()"),
    ("tests/fakengp/events.go", 26, "}, name)"),
    ("NCN/GenericEventSupplier.h", 223, "m_jobs.emplace(clientId, job)"),
    ("NCN/GenericEventSupplier.h", 228, "!old_job->IsShutdown()"),
    ("NCN/GenericEventSupplier.h", 232, "job->Shutdown()"),
    ("NCN/GenericEventSupplier.h", 235, "old_job = job"),
    ("NBL/NotifierImpl.h", 213, "m_supplier->Connect(subscription_id"),
    ("NBL/NotifierImpl.h", 216, "ALREADY_EXISTS"),
    ("NBL/NotifierImpl.h", 230, "writer->Run()"),
    ("NBL/NotifierImpl.h", 232, "disconnectFn"),
    ("NBL/EventSender.cpp", 163, "AsyncWaitForAny"),
    ("NBL/EventSender.cpp", 214, "if (isError)"),
    ("NBL/EventSender.cpp", 399, "/*shutdownOnError=*/true"),
    ("NCN/GenericEventSenderJob.h", 293, "m_shutdownOnError"),
    ("NCN/GenericEventSenderJob.h", 295, "Shutdown()"),
    ("NCN/GenericEventSenderJob.h", 347, "std::chrono::seconds(1)"),
    ("docs/dev-notes/работа/stand_e1_events.out.txt", 79, "1051"),
    ("docs/dev-notes/работа/stand_e1_events.out.txt", 83, "1082"),
    ("NBL/NotifierImpl.h", 135, "AsyncRun"),
    ("NBL/NotifierImpl.h", 138, "m_supplier->Disconnect(req.subscription_id())"),
    ("NBL/NotifierImpl.h", 141, "SafeWaitExec"),
    ("../ngp.axxon/BL/NativeBL.common/include/common/SafeWaitAsyncExec.h", 22, "return f.get()"),
    ("NCN/GenericEventSupplier.h", 253, "m_jobs.erase(it)"),
    ("NCN/GenericEventSupplier.h", 256, "job->Shutdown()"),
    ("NCN/GenericEventSenderJob.h", 175, "m_sender->Cancel()"),
    ("tests/fakengp/notifier.go", 186, "n.remove(id, sub)"),
    ("IS/RemoteNodeProxy.h", 790, "GetLocalKeyID()"),
    ("IS/RemoteNodeProxy.h", 792, "catch(const CORBA::Exception&)"),
    ("IS/RemoteNodeProxy.h", 796, "return false"),
    ("IS/RemoteNodeProxy.h", 811, "SameLicense()"),
    ("IS/RemoteNodeProxy.h", 819, "NodeForbidden"),
    ("IS/RemoteNodeProxy.h", 183, "GetLicenseID()"),
    ("IS/NodeNotifier.h", 119, "HOST_FORBIDDEN"),
    ("IS/NodeNotifier.h", 65, "node.Certificate().empty()"),
    ("docs/dev-notes/работа/stand_o1_node_down.out.txt", 210, "HOST_CRASHED"),
    ("docs/dev-notes/работа/stand_o1_node_down.out.txt", 212, "HOST_STOPPED"),
    ("docs/dev-notes/работа/stand_lic_o1_cameras.out.txt", 237, "HOST_STOPPED"),
    ("docs/dev-notes/работа/stand_lic_o1_cameras.out.txt", 238, "HOST_FORBIDDEN"),
    ("IS/RemoteNodeProxy.h", 24, "ALLOWED_ATTEMPTS_COUNT = 2"),
    ("IS/RemoteNodeProxy.h", 655, "GetSelfStatus()"),
    ("IS/RemoteNodeProxy.h", 677, "IsUnregisteredMember()"),
    ("IS/RemoteNodeProxy.h", 678, "MemberStopped()"),
    ("IS/RemoteNodeProxy.h", 681, "m_successiveFailedAttempts < ALLOWED_ATTEMPTS_COUNT"),
    ("IS/RemoteNodeProxy.h", 683, "MemberCrashed()"),
    ("IS/RemoteNodeProxy.h", 528, "REG_DOMAIN_OUT"),
    ("IS/Domain.cpp", 662, "REG_DOMAIN_OUT"),
    ("IS/RemoteNodeProxy.h", 839, "NodeCrashed"),
    ("IS/NodeNotifier.h", 102, "HOST_CRASHED"),
    ("IS/RemoteNodeProxy.h", 827, "NodeStopped"),
    ("IS/NodeNotifier.h", 80, "HOST_STOPPED"),
    ("NBL/NodeStatesWatchdog.cpp", 463, "overriddenState"),
    ("NBL/NodeStatesWatchdog.cpp", 531, "makeEvent(currentStatus"),
    ("IS/DomainImpl.cpp", 295, "DomainVerificationPeriodMs()"),
    ("IS/DomainImpl.cpp", 395, "m_verificationPeriod + m_verificationJitterGenerator"),
    ("RC/Envar.cpp", 1386, "10000"),
    ("IS/RemoteNodeProxy.h", 867, "PING_TIMEOUT_SECONDS = 5"),
]

FRAGMENTS = [
    "точное совпадение хотя бы с одним subject",
    "не совпадает ни с одним subject",
    "Таймера удержания id на одну секунду в коде нет",
    "после успешного RPC запись того же id не мешает новому `Connect`",
    "не доказательство неработающей службы лицензий",
    "не универсальное правило NGP",
    "| 3, `CameraChangedEvent` |",
    "| 21, `CameraArmStateEvent` |",
    "| 44, `ConfigChangedEvent` |",
]


def expand(path):
    for key in sorted(ABBR, key=len, reverse=True):
        if path.startswith(key + "/"):
            return ABBR[key] + path[len(key):]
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
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}" + ("" if ok else f"  | есть: {got.strip()[:100]}"))
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def fragments(text):
    print("== Обязательные фрагменты ==")
    bad = 0
    for fragment in FRAGMENTS:
        ok = fragment in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {fragment}")
    question_headers = len(re.findall(r"^## [123]\. ", text, re.M))
    table_rows = sum(fragment in text for fragment in FRAGMENTS[-3:])
    print(f"Разделов с ответами: {question_headers}, строк таблицы subjects: {table_rows}")
    bad += question_headers != 3 or table_rows != 3
    print(f"Всего фрагментов: {len(FRAGMENTS)}, расхождений: {bad}\n")
    return bad


def audit(text):
    print("== Ссылки заметки ==")
    tok = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|txt))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for no, ln in enumerate(text.splitlines(), 1):
        for match in tok.finditer(ln):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            a, b = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            full = os.path.join(ROOT, last)
            if not os.path.isfile(full):
                bad += 1
                print(f"[нет файла] заметка:{no} {last}")
                continue
            lines = read(last)
            if b > len(lines) or a > b:
                bad += 1
                print(f"[вне файла] заметка:{no} {last}:{a}-{b} (строк {len(lines)})")
                continue
            print(f"заметка:{no} {last}:{a}{'-' + str(b) if b != a else ''} | {lines[a - 1].strip()[:100]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    note_text = open(NOTE, encoding="utf-8").read()
    failures = anchors() + fragments(note_text) + audit(note_text)
    print(f"\nИТОГ: расхождений {failures}")
