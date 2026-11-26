#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-стенд-чтение.md.

1. Опорные утверждения: в строке есть ожидаемый текст.
2. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.
3. В заметке три ответа и шесть строк таблицы Н-Б2.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_c_read_audit.py > docs/dev-notes/работа/ngp_answers_c_read_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-стенд-чтение.md")
ABBR = {
    "NBL": "../ngp.axxon/BL/NativeBL",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "RC": "../ngp.axxon/Vendor/RuntimeConfig",
    "MMS": "../ngp.axxon/mmss/DeviceIpint_3",
    "OUT": "docs/dev-notes/работа",
}

ANCHORS = [
    ("NBL/ConfiguratorUtils.h", 75, "GetVersion() const"),
    ("NBL/IpintConfigurator.cpp", 279, "settings.GetVersion()"),
    ("NBL/IpintConfigurator.cpp", 290, "FillConfigInfoDFT"),
    ("NBL/ConfiguratorUtils.cpp", 310, "FillConfigInfo(&unit"),
    ("NBL/ConfiguratorUtils.cpp", 313, "unit.mutable_units()"),
    ("NBL/ConfiguratorUtils.h", 190, "set_config_etag"),
    ("NBL/TopologyProvider.cpp", 470, "packet.Version.Id.in()"),
    ("NBL/TopologyProvider.cpp", 583, "m_configVersions.find"),
    ("NBL/IpintConfigurator.cpp", 2472, "GetConfigVersion"),
    ("NBL/GlobalTrackerConfigurator.cpp", 764, "GetConfigVersion"),
    ("IS/ConfigCodec.h", 15, "PART_MAIN"),
    ("IS/ConfigCodec.h", 19, "PART_SECRETS"),
    ("IS/ConfigCodec.cpp", 21, "VERSION_PARTS = 5"),
    ("IS/ConfigCodec.cpp", 26, "SLOT_SECRETS = 4"),
    ("IS/ConfigCodec.cpp", 36, "main.meta.offers.metaoffers.secrets"),
    ("IS/ConfigBackendConsul.cpp", 54, "rec.ModifyIndex"),
    ("IS/ConfigCodec.cpp", 94, "part.version.empty()"),
    ("IS/ConfigCodec.cpp", 101, "stored.version.empty()"),
    ("IS/ConfigCodec.cpp", 103, "JoinVersion"),
    ("IS/ConfigCodec.cpp", 293, "outPacket.Version.Id"),
    ("IS/ConfigCodec.cpp", 333, "src.Mask & nis::CONF_MAIN"),
    ("IS/ConfigCodec.cpp", 343, "JoinVersion(destTokens)"),
    ("IS/tests/TestConfigCodec.cpp", 203, '"1.2.3.4.5"'),
    ("IS/tests/TestConfigCodec.cpp", 223, '"1.1.9.1.1"'),
    ("IS/ConfigBackendHg.cpp", 81, "content.GetRevision()"),
    ("IS/ConfigManager.cpp", 306, "EnableConsulConfigManager()"),
    ("IS/ConfigManager.cpp", 308, "CConfigManagerConsul"),
    ("IS/ConfigManager.cpp", 313, "CConfigManagerHg"),
    ("IS/SharedDatabaseManager.cpp", 380, "EnableConsulConfigManager()"),
    ("IS/ConfigRepo.cpp", 874, "CreateConfigBackendHg"),
    ("IS/ConfigRepo.cpp", 887, "CreateConfigBackendConsul"),
    ("RC/src/Envar.cpp", 745, "NGP_ENABLE_CONSUL_CONFIG_MANAGER"),
    ("RC/src/Envar.cpp", 790, "false"),
    ("NBL/IpintConfigurator.cpp", 161, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/IpintConfigurator.cpp", 177, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/ConfigurationService.cpp", 590, "PrepareListUnit"),
    ("NBL/ConfigurationService.cpp", 612, "add_not_found_objects"),
    ("NBL/ConfigurationService.cpp", 1757, "listUnits"),
    ("NBL/ConfigurationService.cpp", 1805, "AsyncListUnits"),
    ("NBL/ConfigurationService.cpp", 1922, "PrepareListUnitByAPs"),
    ("NBL/ConfigurationService.cpp", 1945, "add_not_found_objects(ap)"),
    ("NBL/NodesConfigurator.cpp", 97, "loader.Nodes()->Order()"),
    ("NBL/NodesConfigurator.cpp", 98, "loader.ConfigNames()->Order()"),
    ("NBL/NodesConfigurator.cpp", 164, "UNIT_TYPE_DEVICEIPINT"),
    ("NBL/NodesConfigurator.cpp", 166, "AddStrippedDeviceUnit"),
    ("NBL/IpintConfigurator.cpp", 2464, "set_stripped(true)"),
    ("NBL/IpintConfigurator.cpp", 2474, "WithProperties()"),
    ("NBL/IpintConfigurator.cpp", 2476, "PROP_NAME_VENDOR"),
    ("NBL/IpintConfigurator.cpp", 2491, "DISPLAY_ID"),
    ("OUT/stand_ch3_rights.out.txt", 93, "not_found=['hosts/Node1/DeviceIpint.1']"),
    ("OUT/stand_ch3_rights.out.txt", 102, "not_found=['hosts/Node1/DeviceIpint.1/VideoChannel.0']"),
    ("OUT/stand_ch3_rights.out.txt", 113, "ответы одинаковы: True"),
    ("OUT/stand_ch3_rights.out.txt", 127, "stripped=True"),
    ("NBL/IpintChangeBrandModel.cpp", 72, "initEmbeddedStorages(settings)"),
    ("NBL/IpintConfiguratorHelper.cpp", 1703, "embeddedStorages"),
    ("NBL/IpintConfiguratorHelper.cpp", 1719, "deviceInfo.storageRef"),
    ("NBL/GenericDeviceConfigurator.cpp", 1908, 'isMember("embeddedStorages")'),
    ("NBL/GenericDeviceConfigurator.cpp", 1334, "not associated with video channels"),
    ("NBL/IpintConfigurator.cpp", 640, "EMBEDDEDSTORAGE_UNITTYPE"),
    ("NBL/IpintAddUnit.cpp", 422, "embeddedStorages.empty()"),
    ("NBL/IpintAddUnit.cpp", 433, "EMBEDDEDSTORAGE_UNITTYPE"),
    ("NBL/IpintListUnit.cpp", 1919, "storageRef.empty()"),
    ("MMS/CIpInt30.cpp", 249, "embeddedStorages.begin()"),
    ("MMS/CIpInt30.cpp", 691, "EmbeddedStoragePtr"),
    ("MMS/EmbeddedStorage.cpp", 322, "MultimediaStorage."),
    ("MMS/EmbeddedStorage.cpp", 448, '"src."'),
    ("MMS/EmbeddedStorage.cpp", 455, "ActivateServant"),
    ("NBL/IpintConfigurator.cpp", 356, "ListEmbeddedStorages"),
    ("NBL/IpintListUnit.cpp", 1901, "EMBEDDEDSTORAGE_UNITTYPE"),
    ("NBL/IpintListUnit.cpp", 1904, "deviceUnit->add_units()"),
    ("NBL/IpintListUnit.cpp", 1828, "composeMultimediaStorageAP"),
    ("NBL/IpintListUnit.cpp", 1835, "set_uid(reqUnit.id)"),
    ("NBL/IpintListUnit.cpp", 1836, "set_access_point(accessPoint)"),
    ("NBL/IpintConfiguratorHelper.cpp", 1807, "MULTIMEDIA_STORAGE"),
    ("NBL/IpintConfiguratorHelper.cpp", 2071, "EMBEDDEDSTORAGE_UNITTYPE"),
    ("OUT/stand_ch3_rights.out.txt", 135, "hosts/Node1/DeviceIpint.1/MultimediaStorage.0"),
    ("OUT/stand_ch3_rights.out.txt", 163, "встроенное: ответ по точке доступа равен ответу по uid: True"),
    ("NBL/ComponentModel.cpp", 930, "MultimediaStorage(f.AccessPoint()"),
    ("NBL/ComponentModel.cpp", 941, "EmbeddedIntoIpDevice"),
    ("NBL/ComponentModel.cpp", 1670, "Archive(ms.Id()"),
    ("NBL/ComponentConverter.cpp", 100, "set_access_point(inLogical.Id())"),
    ("NBL/ComponentConverter.cpp", 269, "set_is_embedded"),
    ("NBL/NodeService.cpp", 81, "std::any_of"),
    ("NBL/NodeService.cpp", 93, "HasArchiveAccess"),
    ("NBL/NodeService.cpp", 1039, "ArchivesSorted()"),
    ("NBL/NodeService.cpp", 1050, "hasArchiveAccess"),
    ("NBL/NodeService.cpp", 1063, "fillArchive"),
    ("NBL/ArchiveConfigurator.cpp", 855, "FEATURE_ACCESS_ARCHIVES_SETUP"),
    ("NBL/ArchiveConfigurator.cpp", 864, "FEATURE_ACCESS_ARCHIVES_SETUP"),
    ("NBL/ArchiveConfigurator.cpp", 878, "UNIT_TYPE_ARCHIVE"),
    ("docs/dev-notes/стенд-проверки-находки.md", 18, "FEATURE_ACCESS_DEVICES_SETUP"),
]


def expand(path):
    for key in sorted(ABBR, key=len, reverse=True):
        if path.startswith(key + "/"):
            return ABBR[key] + path[len(key):]
    return path


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as file:
        return file.read().splitlines()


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


def structure(text):
    print("== Структура ==")
    bad = 0
    for question in ("Н-Б1", "Н-Б2", "Н-Б3"):
        count = sum(line.startswith(f"## {question[3:]}. {question}.") for line in text)
        bad += count != 1
        print(f"[{'ok' if count == 1 else 'НЕТ'}] вопрос {question}: {count}")
    start = next(i for i, line in enumerate(text) if line.startswith("### 2.3."))
    end = next(i for i in range(start + 1, len(text)) if text[i].startswith("### "))
    rows = sum(line.startswith("| `ListUnits") for line in text[start:end])
    bad += rows != 6
    print(f"[{'ok' if rows == 6 else 'НЕТ'}] строк таблицы Н-Б2: {rows}\n")
    return bad


def audit(text):
    print("== Ссылки заметки ==")
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|out\.txt|txt))?:(\d+)(?:-(\d+))?`")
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
            if not os.path.isfile(os.path.join(ROOT, last)):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            lines = read(last)
            if last_line > len(lines) or first > last_line:
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{first}-{last_line} (строк {len(lines)})")
                continue
            print(f"заметка:{number} {last}:{first}{'-' + str(last_line) if last_line != first else ''} | {lines[first - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    note_lines = open(NOTE, encoding="utf-8").read().splitlines()
    discrepancies = anchors() + structure(note_lines) + audit(note_lines)
    print(f"\nИТОГ: расхождений {discrepancies}")
