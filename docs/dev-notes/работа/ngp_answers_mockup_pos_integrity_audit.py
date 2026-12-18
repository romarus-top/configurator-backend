"""Проверяет опоры, ссылки и таблицу наборов для ответов Н-252…Н-256."""

from functools import cache
from pathlib import Path
import re


ROOT = Path(__file__).resolve().parents[3]
NOTE = ROOT / "docs/dev-notes/ngp-ответы-mockup-pos-целостность.md"
PREFIXES = {
    "N": "../ngp.axxon",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "C": "../consolem",
}
REFERENCE = re.compile(r"`([^\s`:]+/(?:[^\s`:/]+\.[a-z]+|PIN)):(\d+)(?:-(\d+))?`")
ANCHORS = [
    ("P/domain/TextEventSourceSupport.proto", 35, "rpc GetTextEvent"),
    ("NBL/TextEventSupport.cpp", 37, "set_begin_words"),
    ("NBL/TextEventSupport.cpp", 38, "set_end_words"),
    ("NBL/NodeEventHistoryService.cpp", 885, "m_asipDatabase->ReadTextEvents"),
    ("P/events/Events.proto", 1898, "raw text from driver"),
    ("N/mmss/DeviceIpint_3/CTextEventSource.cpp", 752, "titles[s_text_message]"),
    ("internal/index/load.go", 266, "UID: child.UID, DeviceUID: device.UID"),
    ("internal/index/build.go", 543, "NGPUID:     accessPoint"),
    ("internal/httpapi/pos.go", 55, "reader.ReadTextEvents(ctx, entry.NGPUID"),
    ("NBL/IpintListUnit.cpp", 1811, "fillTextEventsUnit(deviceUnit->add_units()"),
    ("NBL/IpintConfigurator.cpp", 130, "fullUnitId.ServiceType == OffersConsts::UNIT_TYPE_DEVICEIPINT"),
    ("NBL/IpintConfigurator.cpp", 1101, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/IpintConfigurator.cpp", 1272, "removeUnit(errorMessage, mainConf.textEventSources"),
    ("NBL/IpintConfiguratorHelper.h", 332, "collection.erase(it)"),
    ("NBL/ConfigurationService.cpp", 2047, "grpc::INTERNAL"),
    ("NBL/ConfigurationService.cpp", 2854, "Can't locate configurator"),
    ("NBL/SendFanoutRequest.h", 51, "m_makeErrorResponseFunc(request)"),
    ("NBL/ConfigurationService.cpp", 167, "result->add_failed()->CopyFrom(uid)"),
    ("NBL/ConfigurationService.cpp", 169, "CONFIG_ERROR_UNKNOWN"),
    ("NBL/ConfigurationService.cpp", 2288, "resp.mutable_failed_reason()->CopyFrom"),
    ("NBL/NodesConfigurator.cpp", 279, "AddGsmModuleFactory"),
    ("NBL/BaseConfigurator.h", 276, "FillUnit(context, parentUnit->add_factory(), settings, true, true)"),
    ("NBL/GsmModuleConfigurator.cpp", 103, 'value["name"].asString()'),
    ("NBL/GsmModuleConfigurator.cpp", 208, "portConstraint->add_items()->set_value_string(name)"),
    ("N/CIS/InfraServer/SerialPortDiscovery.cpp", 522, 'LinuxPhysicalDeviceDiscovery("/sys/class/tty"'),
    ("N/CIS/InfraServer/HostAgent.cpp", 201, "core.sha256sums"),
    ("N/CIS/InfraServer/HostAgent.cpp", 359, "m_sysIntegrityStatus = CheckSystemIntegrity"),
    ("N/CIS/InfraServer/HostAgent.cpp", 165, 'jManifest["FilesChecked"]'),
    ("N/CIS/InfraServer/HostAgent.cpp", 171, 'jFileError["File"]'),
    ("N/CIS/InfraServer/HostAgent.cpp", 172, 'jFileError["Error"]'),
    ("N/CIS/InfraServer/HostAgent.cpp", 192, "SendCachedEvent"),
    ("N/CIS/InfraServer/ConfigUpdate/CreateDomainEventsSender.cpp", 83, '"EventChannel.0/EventConsumer"'),
    ("N/CIS/SystemIntegrity/src/SystemIntegrity.cpp", 191, "Verity_CheckSignature"),
    ("N/CIS/SystemIntegrity/src/SystemIntegrity.cpp", 240, "SI_FILE_FORBIDDEN"),
    ("N/CIS/InfraServer_IDL/HostAgent.idl", 114, "SI_FILE_FORBIDDEN"),
    ("N/CIS/InfraServer_IDL/SystemIntegrityHelpers.cpp", 115, "fe.Error = ToCorba(e.second)"),
    ("NBL/DomainService.cpp", 462, "set_host_system_integrity_state"),
    ("NBL/DomainService.cpp", 468, "set_file_path(fe.FileName.in())"),
    ("NBL/DomainService.cpp", 469, "set_file_error_type"),
    ("NBL/EventTypeTraits.h", 618, "ET_IntegrityEvent"),
    ("NBL/EventTransform.cpp", 2600, "set_files_checked"),
    ("NBL/EventTransform.cpp", 2606, 'set_file(anyFileError["File"]'),
    ("NBL/EventTransform.cpp", 2607, 'set_file(anyFileError["Error"]'),
    ("NBL/SecurityService.cpp", 1410, "req.modified_system_integrity_reaction_modes()"),
    ("NBL/SecurityService.cpp", 3779, "fillSystemIntegrityReactionMode"),
    ("N/CIS/InfraServer/LicenseService.cpp", 134, "m_licenseServer->ReleaseAll"),
    ("NBL/watermarks/src/WatermarkSettingsService.cpp", 95, "*resp.mutable_settings() = *preset"),
    ("NBL/watermarks/src/WatermarkSettingsService.cpp", 179, "resp.add_watermark_presets()"),
    ("NBL/watermarks/src/WatermarkSettingsProvider.cpp", 119, "m_sharedConfigRepo->Commit"),
    ("N/mmss/MMExport/MMExportAgent.cpp", 239, "result.Height = params.text_height_px()"),
    ("N/mmss/MMExport/FilteredMediaSink.h", 126, "src && ResizeFilter"),
    ("N/mmss/MMExport/FilteredMediaSink.h", 166, "src && WatermarkFilter"),
    ("N/mmss/MMCoding/TextWatermarkFilter.cpp", 372, "cairo_set_font_size(cairo, m_params.fontSize)"),
]


@cache
def lines_at(path):
    prefix, _, rest = path.partition("/")
    expanded = f"{PREFIXES[prefix]}/{rest}" if prefix in PREFIXES else path
    try:
        return (ROOT / expanded).read_text(encoding="utf-8").splitlines()
    except (OSError, UnicodeError):
        return []


def audit_anchors():
    failures = 0
    for path, number, expected in ANCHORS:
        lines = lines_at(path)
        actual = lines[number - 1].strip() if number <= len(lines) else ""
        ok = expected in actual
        failures += not ok
        print(f"[{'OK' if ok else 'НЕТ'}] {path}:{number} | {actual}")
    return failures


def audit_references(note_lines):
    references = failures = 0
    for number, line in enumerate(note_lines, 1):
        for match in REFERENCE.finditer(line):
            path, first, last = match.groups()
            start, end = int(first), int(last or first)
            lines = lines_at(path)
            ok = 1 <= start <= end <= len(lines)
            failures += not ok
            references += 1
            excerpt = lines[start - 1].strip() if ok else "нет файла или неверный диапазон"
            print(f"[{'OK' if ok else 'НЕТ'}] заметка:{number} {path}:{start}-{end} | {excerpt}")
    return references, failures


def audit_presets(note_lines):
    source = "\n".join(lines_at("NBL/watermarks/src/WatermarkPresetManager.cpp"))
    localization = "\n".join(lines_at("NBL/Localization/NgpStringResources.ru.resx"))
    labels = dict(re.findall(r'name="(Watermarks_DefaultWatermarkPreset_\d+)"[^>]*>\s*<value>([^<]+)', localization))
    pattern = re.compile(
        r'p\.set_display_name\("(Watermarks_DefaultWatermarkPreset_\d+)"\);\s*'
        r'auto\* params = p\.mutable_params\(\);\s*'
        r'params->set_opacity\(([\d.]+)f\);\s*'
        r'params->set_text_height_px\((\d+)\);\s*'
        r'params->set_vertical_gap_px\((\d+)\);\s*'
        r'params->set_horizontal_gap_px\((\d+)\);\s*'
        r'params->set_rotate_angle_deg\((-?\d+)\);'
    )
    presets = pattern.findall(source)
    expected = [
        f"| {labels.get(key, '')} | {opacity.replace('.', ',')} | {height} | {vertical} | {horizontal} |"
        for key, opacity, height, vertical, horizontal, _ in presets
    ]
    actual = [
        line for line in note_lines
        if re.fullmatch(r"\| [^|]+ \| \d+,\d+ \| \d+ \| \d+ \| \d+ \|", line)
    ]
    angle_matches = all(angle == "-30" for _, _, _, _, _, angle in presets)
    ok = len(presets) == 5 and actual == expected and angle_matches
    print(f"[{'OK' if ok else 'НЕТ'}] Таблица водяных знаков: {len(actual)} строк, {len(presets)} наборов NGP")
    return len(presets), int(not ok)


def main():
    note_lines = NOTE.read_text(encoding="utf-8").splitlines()
    failures = audit_anchors()
    references, reference_failures = audit_references(note_lines)
    presets, preset_failures = audit_presets(note_lines)
    failures += reference_failures + preset_failures
    print(f"ИТОГ: опор {len(ANCHORS)}, ссылок {references}, наборов {presets}, расхождений {failures}")
    return int(failures != 0)


if __name__ == "__main__":
    raise SystemExit(main())
