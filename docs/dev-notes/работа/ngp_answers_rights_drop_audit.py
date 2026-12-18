#!/usr/bin/env python3
"""Сверяет опорные строки и все построчные ссылки заметки Н-251."""

import re
from functools import lru_cache
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]
NOTE = ROOT / "docs/dev-notes/ngp-ответы-снятие-прав.md"
PREFIXES = {
    "NBL": "../ngp.axxon/BL/NativeBL",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "CU": "../ngp.axxon/Primitives/ConsulUtils",
}
REFERENCE = re.compile(r"`(?P<path>[^`\s:]+/[^\s`:]+):(?P<start>\d+)(?:-(?P<end>\d+))?`")

SUPPORTS = [
    ("docs/dev-notes/работа/fv1_p6_bisect.out.txt", 4, "CAMERA_ACCESS_UNSPECIFIED"),
    ("docs/dev-notes/работа/fv1_p6_bisect.out.txt", 9, "CAMERA_ACCESS_ONLY_ARCHIVE] unreachable=[]"),
    ("docs/dev-notes/работа/fv1_p6_bisect.out.txt", 11, "ran=FAIL"),
    ("docs/dev-notes/работа/fv1_p6_bisect.out.txt", 12, "ran=PASS"),
    ("docs/dev-notes/работа/fv1_p6_bisect.out.txt", 13, "CAMERA_ACCESS_FORBID ran=PASS"),
    ("tests/stand/probe/fv1.go", 285, "p.sec.ListObjectPermissions"),
    ("../consolem/tests/api-bulk.js", 39, "items: [{ id: a.id, version: await ver(env, a.id) }]"),
    ("internal/httpapi/units_write.go", 677, 'Action: "delete"'),
    ("internal/httpapi/units_write.go", 687, "s.runDirect"),
    ("internal/opstep/stepper.go", 277, "s.execDelete"),
    ("internal/opstep/deletion.go", 172, "intent.Erase = !keepFiles"),
    ("internal/opstep/deletion.go", 356, "conn.ChangeGroups"),
    ("internal/opstep/deletion.go", 393, 'ngp.RemoveErasingData(volume, "ArchiveVolume")'),
    ("internal/opstep/deletion.go", 404, "[]ngp.UnitRemove{remove}"),
    ("internal/ngp/groups.go", 57, "req.RemovedGroups = append"),
    ("internal/ngp/creation.go", 112, "c.ChangeConfig(ctx, nil, nil, uids)"),
    ("internal/ngp/change.go", 128, "req.Removed = append"),
    ("internal/ngp/change.go", 131, "c.config.ChangeConfig"),
    ("NBL/SecurityService.cpp", 1543, "GetObjectParent()"),
    ("NBL/SecurityService.cpp", 1640, "map[getNodeName(id)]"),
    ("NBL/SecurityService.cpp", 4157, "GetSeveralConfigParts(configNames, nis::CONF_META)"),
    ("NBL/SecurityService.cpp", 4213, "loadObjectsPermissions(objects)"),
    ("NBL/SecurityService.cpp", 4218, "CAMERA_ACCESS_UNSPECIFIED"),
    ("NBL/SecurityService.cpp", 4219, "locateObjectPermissions(objId, roleId, maps)"),
    ("NBL/SecurityService.cpp", 4396, "USER_RIGHTS_SETUP_ACCESS_DEVICES_RIGHTS_ONLY"),
    ("NBL/SecurityService.cpp", 4452, "loadObjectsPermissions(objects)"),
    ("NBL/SecurityService.cpp", 4479, 'Commit(changeSet, "Object Permissions update.")'),
    ("NBL/PermissionsIO.cpp", 624, "permMap[NCrypto::UuidFromString(p.roleId.in())]"),
    ("NBL/PermissionsIO.cpp", 1036, "packet.Meta.AccessControlList"),
    ("NBL/PermissionsIO.cpp", 1046, "SetAccessPoint(std::string()).Unqualify()"),
    ("NBL/PermissionsIO.cpp", 1081, "packet.Meta.AccessControlList = acl"),
    ("NBL/PermissionsChecker.cpp", 1144, "m_objects.erase(r)"),
    ("NBL/PermissionsChecker.cpp", 1148, "Permissions.swap"),
    ("NBL/ConfigurationService.cpp", 195, "result[nodeId].add_removed()"),
    ("NBL/ConfigurationService.cpp", 2079, "Stub::AsyncChangeConfig"),
    ("NBL/ConfigurationService.cpp", 2027, "changeConfig(GET_LOGGER_PTR, filtered"),
    ("NBL/ConfigurationService.cpp", 2488, "scheduleRemoveUnits(req"),
    ("NBL/ConfigurationService.cpp", 2517, "scheduleOffersRemoved(diff.removed"),
    ("NBL/ConfigurationService.cpp", 2546, "configRepo->CommitAsync(changeSet"),
    ("NBL/ConfigurationService.cpp", 2841, "currentUnitUid[prevUnitUid.size()] == '/'"),
    ("NBL/ConfigurationService.cpp", 2859, "unitConfigurator->RemoveUnit"),
    ("NBL/ConfigurationService.cpp", 2923, "intrcptr->OfferRemoved"),
    ("NBL/UnitConfigurator.cpp", 245, "PushOffersFromRemoved"),
    ("NBL/BatchLoader.cpp", 247, "GetSeveralConfigs(configNames)"),
    ("NBL/BatchLoader.cpp", 529, "FlushChangedState(ch)"),
    ("NBL/BatchLoader.h", 198, "std::make_unique<TConfigState>(packet)"),
    ("NBL/ConfiguratorUtils.h", 127, "h.changeSet.Removed, packet"),
    ("NBL/ConfiguratorUtils.h", 129, "h.changeSet.Modified, packet"),
    ("NBL/ConfiguratorUtils.cpp", 348, "m_meta(packet.Meta)"),
    ("NBL/ConfiguratorUtils.cpp", 383, "meta = m_meta.value()"),
    ("NBL/IpintConfigurator.cpp", 1129, "state->MarkRemoved()"),
    ("NBL/IpintConfigurator.cpp", 1184, "mainConf.videoChannels, channelIndex"),
    ("NBL/IpintConfigurator.cpp", 1908, "settings.defaultArchives.erase(objectTypeId)"),
    ("NBL/IpintConfigurator.cpp", 2545, "make_unique<RemoveDefaultArchiveTagOnStorageSource>"),
    ("NBL/IpintConfiguratorHelper.cpp", 2725, "metaConf.Convert(out)"),
    ("NBL/ArchiveConfigurator.cpp", 1192, "state->MarkRemoved()"),
    ("NBL/ArchiveConfigurator.cpp", 1218, "removeLiveContext"),
    ("NBL/ArchiveConfigurator.cpp", 2783, "contexts.erase(it)"),
    ("NBL/ArchiveConfigurator.cpp", 2888, "volumes.erase(it)"),
    ("NBL/ArchiveConfigurator.cpp", 3441, "addBindingName(bindingName)"),
    ("NBL/GroupManager.cpp", 471, "STATE_DEAD"),
    ("NBL/GroupManager.cpp", 481, "gManager->Apply"),
    ("IS/GlobalManager.h", 107, "m_cs.Remove"),
    ("IS/GlobalManager.h", 200, "m_repo->Commit(cs.Get(), comment)"),
    ("IS/SharedDatabaseManager.cpp", 298, "CreateGroupsManager(m_containerCommon.Get(), configRepo)"),
    ("IS/ConfigRepo.cpp", 221, "Commit(changeset, commentCopy.c_str())"),
    ("IS/ConfigRepo.cpp", 675, "m_snapshot->Commit(changeSet, comment)"),
    ("IS/ConfigSnapshot.cpp", 423, "removedKeys.emplace_back(PacketKeyChecked(removed.ServiceName))"),
    ("IS/ConfigSnapshot.cpp", 466, "m_cache.erase(it)"),
    ("IS/ConfigSnapshot.cpp", 491, "ConfigCodec::MergePacket(src, *next"),
    ("IS/ConfigCodec.cpp", 167, "CMetaConfig metaSrc(packet.Meta)"),
    ("IS/ConfigCodec.h", 16, 'PART_META = "meta.conf"'),
    ("IS/MetaConfig.h", 294, "m_acl.push_back(op)"),
    ("IS/MetaConfig.h", 320, "AppendBack(meta.AccessControlList)"),
    ("IS/ConfigBackendConsul.cpp", 140, "ExecTransaction(setRecords, request.removedKeys"),
    ("IS/ConfigBackendConsul.cpp", 325, "RecordsToSnapshot(list, index, dc, /*fullReplace*/ true)"),
    ("CU/src/KVStore.cpp", 490, 'j["Verb"] = "delete-tree"'),
    ("CU/src/KVStore.cpp", 491, 'd.empty() ? "" : "/"'),
    ("IS/ConfigBackendHg.cpp", 140, "hg->Remove(rnames)"),
]


@lru_cache(maxsize=None)
def read_lines(path):
    prefix, suffix = path.split("/", 1)
    expanded = f"{PREFIXES[prefix]}/{suffix}" if prefix in PREFIXES else path
    return (ROOT / expanded).read_text(encoding="utf-8").splitlines()


def cited_line(path, start, end):
    lines = read_lines(path)
    if not 1 <= start <= end <= len(lines):
        raise ValueError(f"диапазон {start}–{end} вне файла ({len(lines)} строк)")
    return lines[start - 1].strip()


def main():
    failures = []
    for path, line, expected in SUPPORTS:
        try:
            actual = cited_line(path, line, line)
            if expected not in actual:
                raise ValueError(f"ожидалось {expected!r}, получено {actual!r}")
            print(f"Опора {path}:{line} {actual}")
        except (OSError, ValueError) as error:
            failures.append(f"{path}:{line} — {error}")

    references = list(REFERENCE.finditer(NOTE.read_text(encoding="utf-8")))
    for ref in references:
        path = ref["path"]
        start = int(ref["start"])
        end = int(ref["end"] or start)
        try:
            print(f"Ссылка {path}:{start}–{end} {cited_line(path, start, end)}")
        except (OSError, ValueError) as error:
            failures.append(f"{path}:{start}–{end} — {error}")

    for failure in failures:
        print(f"РАСХОЖДЕНИЕ {failure}")
    print(f"Итог: опор {len(SUPPORTS)}, ссылок {len(references)}, расхождений {len(failures)}.")
    return int(bool(failures))


if __name__ == "__main__":
    raise SystemExit(main())
