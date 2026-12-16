#!/usr/bin/env python3
"""Сверяет код, ссылки и количества в ответах Н-240…Н-245."""

from functools import cache
import json
from pathlib import Path
import re
import subprocess
import sys


ROOT = Path(__file__).resolve().parents[3]
CONSOLEM = ROOT.parent / "consolem"
NOTE = ROOT / "docs/dev-notes/ngp-ответы-скрытые-объекты.md"
PIN = (ROOT / "api/PIN").read_text().splitlines()[0].removeprefix("commit=")
REQUEST_REV = "77bbf3ee"
REFERENCE = re.compile(r"`([\w./-]+\.[\w]+):(\d+)(?:-(\d+))?`")

ANCHORS = [
    ("R/2026-12-15-142012Z-owner-hidden-units-request.md", 26, "params.usedBy"),
    ("R/2026-12-15-142012Z-owner-hidden-units-request.md", 40, "только если виден его родитель"),
    ("R/2026-12-15-142012Z-owner-hidden-units-response.md", 19, "дочерние объекты камеры наследуют"),
    ("C77/api/openapi.json", 13436, "params.usedBy"),
    ("C/api/openapi.json", 20770, "view < edit < admin"),
    ("C/api/BACKEND.md", 500, "на `ids=` скрытое не отбирается"),
    ("cmd/configurator/main.go", 216, "httpapi.AllVisible{}"),
    ("cmd/configurator/main.go", 266, "System: system, Visibility: visibility"),
    ("internal/config/config.go", 224, "!cfg.VisibilityAll"),
    ("internal/httpapi/indexsource.go", 37, "return nil, nil"),
    ("internal/httpapi/indexsource.go", 138, "s.visibility.For(ctx, session)"),
    ("internal/httpapi/misswait.go", 100, "idx.For(visible)"),
    ("internal/index/visible.go", 19, "scoped.visibleSummary = newSummaryCache()"),
    ("internal/index/build.go", 710, "!ok || !i.sees(uid)"),
    ("internal/httpapi/tree.go", 107, "http.StatusNotFound, problem.CodeNotFound"),
    ("internal/httpapi/units.go", 70, "filter.IDs == nil && stand.hidden[item.Entry.UID]"),
    ("internal/httpapi/units.go", 105, "errors.Is(err, index.ErrNotFound)"),
    ("internal/httpapi/units.go", 175, "return updated"),
    ("internal/httpapi/patch.go", 282, "CanSetupDevices"),
    ("internal/httpapi/patch.go", 319, "Access < ngp.CameraAccessFull"),
    ("internal/httpapi/patch.go", 1118, "http.StatusForbidden, problem.CodePermissionDenied"),
    ("internal/index/fresh.go", 126, "ErrNotFound, notFound"),
    ("internal/httpapi/units_write.go", 477, "idx.Get(uid)"),
    ("internal/httpapi/units_write.go", 549, "http.StatusNoContent"),
    ("internal/httpapi/units_write.go", 825, "AddNode и DropNode"),
    ("internal/httpapi/units_write.go", 1098, "idx.Get(uid)"),
    ("internal/httpapi/units_write.go", 1251, "idx.Get(uid)"),
    ("internal/opstep/deletion.go", 124, "errors.Is(err, index.ErrNotFound)"),
    ("internal/index/list.go", 73, "ok && i.sees(uid)"),
    ("internal/index/list.go", 117, "range i.byUID.all()"),
    ("internal/index/list.go", 159, "i.ordered.Ascend"),
    ("internal/index/tree.go", 107, "i.treeRowsAll(layout, uid)"),
    ("internal/index/tree.go", 243, 'range i.kindAll("camera")'),
    ("internal/index/tree.go", 345, "i.lookup(top.ParentID)"),
    ("internal/httpapi/tree.go", 91, 'entry.Kind == "domain" || entry.Kind == "unalloc"'),
    ("internal/index/summary.go", 53, "!i.sees(entry.UID)"),
    ("internal/httpapi/unitrender.go", 16, "properties[name] = value"),
    ("internal/index/versions.go", 127, 'properties["archiveId"] = primary'),
    ("internal/httpapi/system_index_test.go", 90, "http.StatusNotFound"),
    ("internal/httpapi/units_test.go", 286, '"/units?ids="'),
    ("internal/httpapi/indexsource_test.go", 94, "len(got) != 0"),
    ("tests/fakengp/domain.go", 70, "s.store.Hidden[camera.VideoAP]"),
    ("tests/fakengp/domain.go", 175, "CAMERA_ACCESS_MONITORING"),
    ("internal/access/model.go", 155, "s.security.GroupsPermissions"),
    ("internal/access/model.go", 308, 'levels["spk"] = "FORBID"'),
    ("internal/access/apply.go", 346, '"kind": "access"'),
    ("internal/live/live.go", 866, 'Publish("", changes)'),
    ("internal/sse/hub.go", 205, 'client.visible == nil || msg["kind"] == "operation"'),
    ("internal/sse/hub.go", 368, "visible: visible"),
    ("internal/sse/hub.go", 470, "visibleMessage(client, entry.msg)"),
    ("internal/index/build.go", 261, "entry.ParentID = parentID"),
    ("internal/index/build.go", 519, "ParentID:   cameraID"),
    ("NBL/NodeService.cpp", 907, "CAMERA_ACCESS_ONLY_ARCHIVE"),
    ("NBL/NodeService.cpp", 1495, "resp.add_not_found_objects(item.access_point())"),
    ("NBL/NodeService.cpp", 2143, "out->set_camera_access(access)"),
    ("P/security/ObjectsPermissions.proto", 35, "CAMERA_ACCESS_FORBID = 10"),
    ("NBL/PermissionsChecker.cpp", 95, "|="),
    ("NBL/PermissionsChecker.cpp", 721, "cs.User == login"),
    ("NBL/PermissionsChecker.cpp", 1522, "objectAccessGetter(currentAccessPoint)"),
    ("NBL/PermissionsChecker.cpp", 1758, "!requiredPermissions.has_required_global_permissions()"),
    ("NBL/AuthMetadataProcessor.cpp", 199, "grpc::PERMISSION_DENIED"),
    ("NBL/IpintConfigurator.cpp", 161, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/ConfigurationService.cpp", 612, "resp.add_not_found_objects(unitId)"),
    ("NBL/ConfigurationService.cpp", 1945, "resp.add_not_found_objects(ap)"),
    ("NBL/IpintListUnit.cpp", 616, "makeUnitOpaque(*videoUnit, true)"),
    ("NBL/IpintConfiguratorHelper.cpp", 2129, "makeUnitOpaque(subunit, traverseSubunits)"),
    ("NBL/NodesConfigurator.cpp", 174, "UNIT_TYPE_APP_DATA_DETECTOR"),
    ("NBL/DetectorConfigurator.cpp", 782, "makeUnitImmutable(*lastAdded"),
    ("NBL/DetectorConfigurator.cpp", 2454, "s.ParentDetector = detectorId"),
    ("NBL/DetectorConfigurator.cpp", 2920, "AddStrippedDetectorUnit"),
    ("NBL/ArchiveConfigurator.cpp", 855, "FEATURE_ACCESS_ARCHIVES_SETUP"),
    ("NBL/ArchiveConfigurator.cpp", 924, "GetBlockVolumeUnit"),
    ("NBL/NodeService.cpp", 93, "ARCHIVE_ACCESS_FULL"),
    ("NBL/NotifierImpl.h", 208, "m_checker->GetReader(ctx.client_metadata())"),
    ("NBL/EventSender.cpp", 362, "CheckOnlyGlobalAccessGranted"),
    ("NBL/BroadcastSearch.h", 127, "!status.ok() || get_size(*res) == 0"),
    ("tests/perf/scale/dataset.go", 51, "index.Snapshot{Domain:"),
    ("tests/perf/scale/dataset.go", 69, "snapshot.Nodes = append("),
    ("tests/perf/scale/dataset.go", 74, "snapshot.Storages = append("),
    ("tests/perf/scale/dataset.go", 78, "snapshot.Volumes = append("),
    ("tests/perf/scale/dataset.go", 117, "snapshot.Cameras = append("),
]


@cache
def read_source(path):
    """Читает закреплённый consolem через git show, остальные файлы с диска."""
    prefix, _, rest = path.partition("/")
    if prefix in {"C", "C77", "R"}:
        revision = PIN if prefix == "C" else REQUEST_REV
        name = f"api/requests/{rest}" if prefix == "R" else rest
        return subprocess.check_output(
            ["git", "-C", str(CONSOLEM), "show", f"{revision}:{name}"],
            text=True,
        )
    if prefix == "NBL":
        path = f"../ngp.axxon/BL/NativeBL/{rest}"
    if prefix == "P":
        path = f"../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/{rest}"
    return (ROOT / path).read_text()


@cache
def source_lines(path):
    return read_source(path).splitlines()


def count_contract_and_scale():
    """Проверяет справочники и считает размер синтетического индекса по генератору."""
    reference = json.loads(read_source("internal/caps/reference.json"))["access"]
    levels = reference["levels"]
    defaults = [item["key"] for item in reference["defaults"]]
    forbid = [key for key, values in levels.items() if values[0] == "FORBID"]
    demo = json.loads(read_source("C/api/fixtures/demo.json"))
    demo_kinds = {kind["kind"]: kind for kind in demo["kinds"]}
    catalog = json.loads(read_source("internal/kinds/data/kinds.json"))["items"]
    access_of_kind = {kind["kind"]: kind["access"]["class"] for kind in catalog if "access" in kind}
    checks = {
        "справочник и пин различаются по cam, tel, ur": (
            set(demo["reference"]["access"]["levels"]) - set(levels) == {"tel"}
            and set(demo["reference"]["access"]["levels"]["cam"]) - set(levels["cam"]) == {"MON_PROT"}
            and set(demo["reference"]["access"]["levels"]["ur"]) - set(levels["ur"]) == {"DEV"}
        ),
        "камера и поток cam, архив arch, источник событий pos": access_of_kind == {
            "camera": "cam", "stream": "cam", "archive.local": "arch", "eventsrc": "pos",
        },
        "у det, subdet, volume в demo нет access": all(
            "access" not in demo_kinds[kind] for kind in ("det", "subdet", "volume")
        ),
        "subdet отсутствует в каталоге бакенда": not any(kind["kind"] == "subdet" for kind in catalog),
        "количества справочника": (len(levels), len(defaults), len(forbid)) == (15, 11, 13),
    }
    print(f"Уровни справочника: {len(levels)} списков, {len(defaults)} классов умолчаний, {len(forbid)} с FORBID")
    print(f"FORBID: {', '.join(forbid)}")

    scale = read_source("tests/perf/scale/main.go")
    dataset = read_source("tests/perf/scale/dataset.go")
    cameras = int(re.search(r'flag.Int\("cameras", (\d+),', scale)[1])
    nodes = int(re.search(r'flag.Int\("nodes", (\d+),', scale)[1])
    folders = int(re.search(r"folders := make\(\[\]string, (\d+)\)", dataset)[1])
    streams = int(re.search(r"for stream := range (\d+)", dataset)[1])
    detector_step = int(re.search(r"if n%(\d+) == 0 \{\s+detectorUID", dataset)[1])
    detectors = (cameras + detector_step - 1) // detector_step
    total = 1 + folders + 3 * nodes + cameras * (1 + streams) + detectors
    checks["размер умолчания синтетического индекса"] = total == 782751
    print(f"Масштаб: {cameras} камер, {nodes} узлов, {folders} папок, {total} записей")
    print(f"Камер на узел: {cameras // nodes}, камер на папку: {cameras // folders}")
    return checks


def main():
    bad = 0
    print("Опорные строки")
    for path, line, fragment in ANCHORS:
        lines = source_lines(path)
        ok = line <= len(lines) and fragment in lines[line - 1]
        if ok:
            print(f"OK {path}:{line} {lines[line - 1].strip()}")
        else:
            print(f"DIFF {path}:{line} ожидалось {fragment!r}")
            bad += 1

    note = NOTE.read_text()
    print("\nСсылки заметки")
    references = REFERENCE.findall(note)
    for path, start, end in references:
        first, last = int(start), int(end or start)
        display = f"{path}:{first}" + (f"-{last}" if end else "")
        try:
            lines = source_lines(path)
            if 1 <= first <= last <= len(lines):
                print(f"OK {display} {lines[first - 1].strip()}")
                continue
            print(f"DIFF {display}: в источнике {len(lines)} строк")
        except (OSError, subprocess.CalledProcessError) as err:
            print(f"DIFF {display}: {err}")
        bad += 1

    print("\nПроверки вида, объёма и отсутствия реализации")
    checks = count_contract_and_scale()
    go_search = subprocess.run(
        ["git", "grep", "-n", "-w", "-e", "IN_USE", "-e", "usedBy",
         "--", ":(glob)internal/**/*.go", ":(glob)cmd/**/*.go", ":(glob)tests/**/*.go"],
        cwd=ROOT, capture_output=True, text=True, check=False,
    )
    checks["IN_USE / usedBy отсутствуют в Go-коде и тестах"] = go_search.returncode == 1
    subdet_search = subprocess.run(
        ["git", "grep", "-n", "-w", "-e", "subdet", "-e", "AppDataDetector",
         "--", ":(glob)internal/index/**/*.go", ":(exclude,glob)internal/index/**/*_test.go"],
        cwd=ROOT, capture_output=True, text=True, check=False,
    )
    checks["в коде индекса нет отдельной проекции subdet"] = subdet_search.returncode == 1
    proto_dir = ROOT.parent / "ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl"
    reverse_rpc = re.compile(r"\brpc\s+\w*(?:UsedBy|Referrer|Dependenc)\w*", re.IGNORECASE)
    paths = [path for service in ("config", "domain", "security", "logic")
             for path in (proto_dir / service).rglob("*.proto")]
    checks["в proto конфигурации, домена, прав и правил нет отдельного RPC обратных зависимостей"] = (
        bool(paths) and not any(reverse_rpc.search(path.read_text()) for path in paths)
    )
    checks["в заметке есть все ответы Н-240…Н-245"] = (
        [int(number) for number in re.findall(r"^## \d+\. Н-(\d+)", note, re.M)]
        == list(range(240, 246))
    )
    current_behaviour = note.split("## 1. Н-240", 1)[1].split("### Режим стенда", 1)[0]
    checks["в таблице Н-240 восемь строк запроса"] = current_behaviour.count("\n| ") == 9
    for name, ok in checks.items():
        print(f"{'OK' if ok else 'DIFF'} {name}")
        bad += not ok
    print(f"\nОпор: {len(ANCHORS)}, ссылок: {len(references)}, проверок: {len(checks)}, расхождений: {bad}")
    return int(bool(bad))


if __name__ == "__main__":
    sys.exit(main())
