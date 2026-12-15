#!/usr/bin/env python3
"""Проверяет ссылки, опоры и поиск по источникам заметки Н-216…Н-221."""

import json
import re
import subprocess
import xml.etree.ElementTree as ET
from functools import cache
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
NOTE = ROOT / "docs/dev-notes/ngp-ответы-rule-pipeline.md"
NGP = ROOT.parent / "ngp.axxon"
CONSOLEM = ROOT.parent / "consolem"
CONTRACT_REVISION = "5f6ebe4c"
PACKAGE = Path("/opt/AxxonSoft/DetectorPack")

PATHS = {
    "NBL": NGP / "BL/NativeBL",
    "P": NGP / "BL/bl.grpc.proto/protos/axxonsoft/bl",
    "LS": NGP / "BL/LogicServer",
    "OS": NGP / "Notification/ObjectSearcher/src",
    "NGP": NGP,
    "MM": NGP / "mmss",
    "DP": PACKAGE,
}
LINK = re.compile(r"`([^:`\s]+/[^:`\s]+):([0-9]+)(?:-([0-9]+))?`")

ANCHORS = [
    ("NBL/DeviceInfoLoader.cpp", 88, "!= REP_EXT"),
    ("NBL/DeviceInfoLoader.cpp", 185, "dl.detectorModule.detectors"),
    ("NBL/DetectorConfigurator.cpp", 106, 'PROP_DETECTOR_TYPE = "detector"'),
    ("NBL/DetectorConfigurator.cpp", 2308, "CONFIG_ERROR_NOT_FOUND, PROP_DETECTOR_TYPE"),
    ("P/events/EventHistory.proto", 386, "string prompt = 1;"),
    ("P/events/EventHistory.proto", 388, "float minimal_score = 3;"),
    ("P/events/EventHistory.proto", 535, "rpc FindByPrompt"),
    ("NBL/EventHistoryService.cpp", 1061, "&TExtIface::Stub::AsyncFindByPrompt"),
    ("NBL/NodeEventHistoryService.cpp", 1350, "req.minimal_score()"),
    ("OS/CRecognizerPrompt.cpp", 14, '"BlipDetector"'),
    ("OS/CRecognizerPrompt.cpp", 15, '"2.0.0"'),
    ("OS/CRecognizerPrompt.cpp", 61, "ListPromptSearchSupportedDescriptors"),
    ("OS/CRecognizerPrompt.cpp", 98, "BuildDescriptor(&desc, prompt.c_str())"),
    ("OS/CFindHelpersImpl.cpp", 410, "score > minimalScore"),
    ("OS/CFindHelpersImpl.cpp", 461, "eventsDb.GetItems(timeInterval)"),
    ("OS/CFindByPromptImpl.cpp", 51, "set `error`"),
    ("NBL/DetectorConfigurator.cpp", 539, "PROP_REPORT_IMAGE_DESCRIPTOR, mainConf.publicParams"),
    ("NBL/ComponentConverter.cpp", 664, "mutable_report_image_descriptor()->set_value"),
    ("NBL/DetectorConfigurator.cpp", 1301, "changeVisualElement"),
    ("DP/SituationDetector.rep", 165, 'id="TimeAlarm"'),
    ("DP/SituationDetector.rep", 174, "<value>Greater</value>"),
    ("DP/SituationDetector.rep", 260, "<input>TargetList</input>"),
    ("DP/SituationDetector.rep", 315, 'id="StopDuration"'),
    ("DP/SituationDetector.rep", 350, 'type="polygon"'),
    ("DP/en/SituationDetector.rep.loc", 132, "Events when reacting to a group"),
    ("NBL/EventTransform.cpp", 713, "VLPpeDetectorInfo::EHelmet"),
    ("NBL/EventTransform.cpp", 802, "set_ppe_type_enum"),
    ("NBL/DetectorConfigurator.cpp", 2450, "validateAppDataSource(appDataId, inputType)"),
    ("NBL/media/src/AppDataSinks.cpp", 311, "tracklet->set_id(id)"),
    ("LS/MacroEventFilter.cpp", 155, "Subscribe(ORM::MIT_DetectorEvent, cond.Source)"),
    ("LS/WebQueryHandler.cpp", 240, "Finish(NSystem::CError::NO_ERROR_HAPPENED)"),
    ("C/api/profiles/vms.detector.md", 49, "| `params` | string |"),
    ("NBL/IpintChangeUnit.cpp", 1155, "cp.SetStringValue(prop.value_string())"),
    ("NBL/IpintChangeUnit.cpp", 1207, "Skip non repository properties"),
    ("NBL/IpintChangeUnit.cpp", 1212, "getProperty(i, iter->second)"),
    ("NBL/ConfigurationService.cpp", 2707, "!req.force_add_units()"),
    ("NBL/ConfigurationService.cpp", 2715, "frd->add_properties(p)"),
    ("NBL/ConfigurationService.cpp", 2783, "err.code(), err.what(), err.props()"),
    ("NBL/DetectorConfigurator.cpp", 820, "current.GetEnabled() ?"),
    ("NBL/ComponentConverter.cpp", 653, "set_is_activated(m_states->GetState(in.Id()))"),
    ("NBL/StateEventsBroker.cpp", 154, "return current;"),
    ("NBL/EventTransform.cpp", 1707, "ServiceStatus::ABENDED"),
    ("NBL/EventTransform.cpp", 1723, "out.set_status(convertStatus(in.Status))"),
    ("MM/Detector2/DetectorBase.cpp", 303, "Internal error code:"),
    ("NBL/OfflineAnalyticsConfig.cpp", 256, "current.displayName ="),
    ("NBL/OfflineAnalyticsConfig.cpp", 401, "item.appDataDetectors.emplace_back"),
    ("MM/MMServerSettings/include/MMServerSettings/OfflineAnalyticsSettings.h", 83, '"settings_providers"'),
    ("MM/MMServer/OfflineAnalytics.cpp", 566, "if (!m_analyzersInitialized)"),
    ("MM/MMServer/OfflineAnalytics.cpp", 850, "configRepo->GetSeveralConfigs(names)"),
    ("MM/MMServer/OfflineAnalytics.cpp", 855, "FromMainConfig(packet.Main, settings)"),
    ("MM/MMServer/OfflineAnalytics.cpp", 857, "packet.Meta.StartupType"),
    ("internal/kinds/data/kinds.json", 3843, '"vms.detector/1"'),
]

TEXT_SEARCH = (
    r"rule_pipeline|MetaDetector|BlipDetector|ReportImageDescriptor|FindByPrompt|"
    r"(^|[^[:alnum:]_])prompts?([^[:alnum:]_]|$)|text.?prompt|search.?by.?text"
)
OPEN_VOCAB = (
    r"open.?vocab|text.to.object|grounding.?dino|yolo.?world|owl.?vit|поиск по описанию|"
    r"(^|[^[:alnum:]_])(clip|siglip)([^[:alnum:]_]|$)"
)
VLM = (
    r"(^|[^[:alnum:]_])(vlm|llm|qwen|llava)([^[:alnum:]_]|$)|vision.?language|visual.?language|"
    r"verify.?frame|image.?caption|describe.?image|visual.?question|verify[._]model|vlmVerdict"
)
PACKAGE_TEXT = re.compile(
    r"rule_pipeline|metadetector|blipdetector|reportimagedescriptor|prompt|"
    r"open.?vocab|text.to.object|grounding.?dino|yolo.?world|owl.?vit|поиск по описанию|"
    r"\b(?:clip|siglip|vlm|llm|qwen|llava|ppe|helmet)\b|"
    r"vision.?language|visual.?language|verify.?frame|image.?caption|describe.?image",
    re.IGNORECASE,
)
PACKAGE_PROPERTY = re.compile(
    r'id="(?:params|settings|pipeline|customParams|jsonParams|rule_pipeline)"', re.IGNORECASE
)
STATUS = r"ServiceStatus|ServiceLifeEvent|SystemError|DetectorError|StartingFailed|Abended|ReadLogs|GetLogs"
SEARCH_DIRS = (
    "BL/NativeBL",
    "BL/bl.grpc.proto/protos",
    "BL/LogicServer",
    "ITV/DetectorManager2",
    "Notification/ObjectSearcher",
    "mmss",
)
SOURCE_EXTENSIONS = ("cpp", "h", "proto", "rep", "idl")


@cache
def read_lines(name):
    prefix, _, suffix = name.partition("/")
    if prefix == "C":
        return subprocess.check_output(
            ["git", "-C", str(CONSOLEM), "show", f"{CONTRACT_REVISION}:{suffix}"],
            encoding="utf-8",
        ).splitlines()
    path = PATHS[prefix] / suffix if prefix in PATHS else ROOT / name
    return path.read_text(encoding="utf-8").splitlines()


def check_line(name, start, end, errors):
    try:
        lines = read_lines(name)
    except (OSError, UnicodeError, subprocess.CalledProcessError) as exc:
        errors.append(f"{name}: {exc}")
        return None

    if not 1 <= start <= end <= len(lines):
        errors.append(f"{name}:{start}-{end}: в файле {len(lines)} строк")
        return None
    return lines[start - 1:end]


def catalog_check(errors):
    reps = sorted(PACKAGE.rglob("*.rep"))
    expected_names = {"CoreDetector.rep", "GlowEstimateDetector.rep", "QosDetector.rep", "SituationDetector.rep"}
    if len(reps) != len(expected_names) or {rep.name for rep in reps} != expected_names:
        errors.append("изменился состав .rep DetectorPack")

    detector_count = 0
    module_refs = 0
    matches = []
    print("DetectorPack: объявления и ссылки detectorModule")
    for rep in reps:
        root = ET.parse(rep).getroot()
        ids = [element.attrib["id"] for element in root.findall(".//{*}driver/{*}detector")]
        refs = root.findall(".//{*}detectorModule/{*}detectorRef")
        detector_count += len(ids)
        module_refs += len(refs)
        print(f"  {rep.relative_to(PACKAGE)} ({len(ids)} / {len(refs)}): {', '.join(ids)}")

        for number, line in enumerate(read_lines(f"DP/{rep.relative_to(PACKAGE)}"), 1):
            if PACKAGE_TEXT.search(line) or PACKAGE_PROPERTY.search(line):
                matches.append(f"{rep.relative_to(PACKAGE)}:{number}")
    print(f"  Репозиториев: {len(reps)}. Объявлений: {detector_count}. Ссылок detectorModule: {module_refs}.")
    print(f"  Шаблоны объявлений и свойств: {PACKAGE_TEXT.pattern} | {PACKAGE_PROPERTY.pattern}")
    print(f"  Совпадений в .rep: {len(matches)}.")
    if matches:
        errors.append(f"повторно проверить .rep: {', '.join(matches)}")

    binary_names = sorted(
        str(path.relative_to(PACKAGE))
        for path in PACKAGE.rglob("*.so")
        if re.search(r"meta|blip|ppe|prompt|vlm", path.name, re.IGNORECASE)
    )
    print(f"  Имена .so по meta|blip|ppe|prompt|vlm: {len(binary_names)}.")
    if binary_names:
        errors.append(f"повторно проверить имена .so: {', '.join(binary_names)}")

    catalog = json.loads((ROOT / "internal/kinds/data/kinds.json").read_text(encoding="utf-8"))
    detectors = [kind for kind in catalog["items"] if kind["kind"] == "det"]
    if len(detectors) != 1 or "rule_pipeline" in json.dumps(detectors[0]):
        errors.append("перепроверить объявление det и rule_pipeline в каталоге бакенда")


def source_search(label, pattern, directories):
    paths = [f"{directory}/*.{ext}" for directory in directories for ext in SOURCE_EXTENSIONS]
    result = subprocess.run(
        ["git", "-C", str(NGP), "grep", "-IilE", pattern, "--", *paths],
        capture_output=True,
        encoding="utf-8",
    )
    if result.returncode not in (0, 1):
        result.check_returncode()

    matches = result.stdout.splitlines()
    print(f"{label} ({len(matches)} файлов): {pattern}")
    print("  " + (", ".join(matches) if matches else "Совпадений нет."))
    return matches


def main():
    errors = []
    catalog_check(errors)
    print(f"Исходники NGP: {', '.join(SEARCH_DIRS)} ({', '.join(SOURCE_EXTENSIONS)})")
    source_search("Текст, дескрипторы и поиск", TEXT_SEARCH, SEARCH_DIRS)
    source_search("Открытый словарь и альтернативные имена", OPEN_VOCAB, SEARCH_DIRS)
    if source_search("Проверка кадра языковой моделью", VLM, SEARCH_DIRS):
        errors.append("повторно проверить совпадения по VLM")
    source_search(
        "Ошибки и состояния",
        STATUS,
        ("BL/NativeBL", "BL/bl.grpc.proto/protos", "CIS/ExecManager2", "mmss/Detector2", "mmss/MMServer"),
    )

    print("\nОпоры")
    for name, number, expected in ANCHORS:
        lines = check_line(name, number, number, errors)
        if lines is not None:
            print(f"  {name}:{number}: {lines[0].strip()}")
            if expected not in lines[0]:
                errors.append(f"{name}:{number}: ожидалось {expected!r}")

    print("\nСсылки")
    links = LINK.findall(NOTE.read_text(encoding="utf-8"))
    for name, start, end in links:
        lines = check_line(name, int(start), int(end or start), errors)
        if lines is not None:
            where = f"{name}:{start}" + (f"-{end}" if end else "")
            excerpt = lines[0].strip()
            if end:
                excerpt += f" … {lines[-1].strip()}"
            print(f"  {where}: {excerpt}")

    for error in errors:
        print(f"Расхождение: {error}")
    print(f"Итог: опор {len(ANCHORS)}, ссылок {len(links)}, расхождений {len(errors)}.")
    return bool(errors)


if __name__ == "__main__":
    raise SystemExit(main())
