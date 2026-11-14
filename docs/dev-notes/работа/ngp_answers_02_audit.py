#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-0.2.md (Н-20…Н-24).

1. Свойства профиля vms.camera/1 (набор one-domain consolem): сколько из них заметка относит к имеющим
   источник в NGP (таблица раздела 3, множество SOURCED ниже) и какие остались без источника.
2. Поиск сетевых полей сервера (netmask, gateway, dns) в proto NGP.
3. Опорные утверждения: в строке есть ожидаемый текст.
4. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_02_audit.py > docs/dev-notes/работа/ngp_answers_02_audit.out.txt
"""
import json
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import research_p02_audit as base  # noqa: E402  общие expand/read/проверка ссылок

ROOT = base.ROOT
base.NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-0.2.md")

# Свойства консоли, у которых заметка нашла источник (раздел 3, таблица)
SOURCED = {
    "identifier", "ip", "port", "vendor", "model", "serverId",
    "enabled", "videoChannel", "firmware", "mac", "login", "password",
    "lat", "lon", "azimuth", "fps", "res", "codec", "resOptions",
    "archiveId", "extraArchives", "retentionDays", "preRecordSec", "stream", "ptz",
}

base.ANCHORS = [
    ("NBL/IpintConfigurator.cpp", 87, 'VIDEO_STREAMING_UNITTYPE = "Streaming"'),
    ("../ngp.axxon/Vendor/RuntimeConfig/src/Envar.cpp", 1534, '"NGP_TOGGLE_STRIPPED_VIDEO_CHANNEL", true'),
    ("NBL/IpintListUnit.cpp", 620, "if (stripped)"),
    ("NBL/IpintListUnit.cpp", 853, "NgpToggleStrippedVideoChannel()"),
    ("NBL/IpintConfigurator.cpp", 463, "GetVideoSourceUnit(resp, channelId"),
    ("NBL/IpintListUnit.cpp", 822, "FillVideoSourceUnit(resp.add_units(), reqUnit, *it"),
    ("NBL/IpintListUnit.cpp", 716, "VIDEO_STREAMING_UNITTYPE, std::to_string(streamIndex)"),
    ("NBL/IpintListUnit.cpp", 187, "streamUnit->set_type(VIDEO_STREAMING_UNITTYPE)"),
    ("NBL/IpintListUnit.cpp", 233, "if (it == driverInfo.videoStreamings.end())"),
    ("NBL/IpintConfiguratorHelper.cpp", 3601, "getDeviceModelInfoRange"),
    ("NBL/IpintConfiguratorHelper.cpp", 2335, "mainConf.model == NComponents::GENERIC"),
    ("NBL/ComponentModel.cpp", 30, 'GENERIC = "generic"'),
    ("NBL/IpintListUnit.cpp", 682, "OffersConsts::ENABLED_PROP, vc.enabled"),
    ("NBL/IpintListUnit.cpp", 634, "PropertyName::CHANNEL_ID, vc.id"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 108, "PROP_NAME_MAC_ADDRESS"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 135, "listGeoLocationProperties"),
    ("NBL/IpintConfiguratorHelper.cpp", 151, "AZIMUTH_MAX_VALUE = 360"),
    ("NBL/ArchiveConfigurator.cpp", 69, 'PROP_PRERECORD_SEC = "prerecord_sec"'),
    ("NBL/IpintConfigurator.cpp", 1860, "FillTelemetryUnit("),
    ("P/ptz/Telemetry.proto", 537, "rpc GetPresetsInfo"),
    ("NBL/DetectorConfigurator.cpp", 106, 'PROP_DETECTOR_TYPE = "detector"'),
    ("NBL/DetectorConfigurator.cpp", 825, "PROP_DETECTOR_TYPE, detectorType, trSettings, true"),
    ("P/domain/Domain.proto", 264, "repeated events.EDetectorsGroup groups"),
    ("NBL/ComponentConverter.cpp", 715, "detector->add_groups(dg)"),
    ("P/events/Events.proto", 156, "DG_MOTION_DETECTOR = 1"),
    ("P/events/Events.proto", 160, "DG_LPR_DETECTOR = 5"),
    ("NBL/test/TestGenerics.cpp", 51, '"Sensitivity"'),
    ("P/domain/DomainManager.proto", 52, "repeated string grpc_endpoints"),
    ("NBL/DomainManager.cpp", 95, "NativeBLEndpoints"),
    ("NBL/NodesConfigurator.cpp", 143, "PropertyName::DISPLAY_NAME"),
]


def profile():
    print("== Профиль vms.camera/1 ==")
    fx = json.load(open(os.path.join(ROOT, "../consolem/api/fixtures/one-domain.json"), encoding="utf-8"))
    props = next(p for p in fx["profiles"] if p["id"] == "vms.camera/1")["properties"]
    extra = sorted(SOURCED - set(props))
    have = sorted(set(props) & SOURCED)
    miss = sorted(set(props) - SOURCED)
    print(f"свойств профиля: {len(props)}; с источником: {len(have)}; без источника: {len(miss)}")
    print("без источника:", ", ".join(miss))
    if extra:
        print("ОШИБКА: в SOURCED есть имена вне профиля:", extra)
    print()
    return len(extra)


def net_fields():
    print("== Сетевые поля в proto NGP ==")
    proto_root = os.path.join(ROOT, base.expand("P"))
    hits = []
    for d, _, files in os.walk(proto_root):
        for f in files:
            if f.endswith(".proto"):
                for no, ln in enumerate(open(os.path.join(d, f), encoding="utf-8", errors="replace"), 1):
                    if re.search(r"\b(netmask|subnet_mask|gateway|dns)\b\s*=", ln, re.I):
                        hits.append(f"{os.path.relpath(os.path.join(d, f), proto_root)}:{no}: {ln.strip()}")
    print(f"полей netmask/gateway/dns: {len(hits)}")
    for h in hits:
        print("  ", h)
    print()
    return 0


if __name__ == "__main__":
    bad = profile() + net_fields() + base.anchors() + base.audit()
    print(f"\nИТОГ: расхождений {bad}")
