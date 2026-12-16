#!/usr/bin/env python3
"""Сверяет опоры, ссылки, расчёт порций и тела запросов Н-247…Н-250."""

import json
import re
from functools import cache
from pathlib import Path
from uuid import UUID

ROOT = Path(__file__).resolve().parents[3]
NOTE = "docs/dev-notes/ngp-ответы-видимость-1.md"
ALIASES = {
    "NBL": "../ngp.axxon/BL/NativeBL",
    "SM": "../ngp.axxon/CIS/SecurityManager",
    "SMC": "../ngp.axxon/CIS/SecurityManagerCommon",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "GH": "../ngp.axxon/Primitives/GrpcHelpers",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
}
REFERENCE = re.compile(r"(?P<path>[\w./-]+/[\w./-]+):(?P<start>\d+)(?:-(?P<end>\d+))?")
SUPPORTS = (
    ("SM/SecurityManagerImpl.cpp", 811, "query.GetRolesByUserId(userId)"),
    ("SM/ConfigurationImpl.cpp", 550, "uas.equal_range(userId)"),
    ("SM/ConfigurationImpl.cpp", 555, "it != roles.end()"),
    ("SM/SecurityManagerImpl.cpp", 2294, "allowed = isInTimezone(timezone)"),
    ("SM/LDAPSynchronizationManager.cpp", 235, "group.rolesAssignments"),
    ("SM/LDAPSynchronizationManager.cpp", 299, "configChanges.addedUserAssignments"),
    ("SM/TokenManager.cpp", 55, "claims.Roles"),
    ("SMC/src/JWT.cpp", 434, "j[CLAIM_RLS].append(roleId)"),
    ("SM/SessionImpl.cpp", 135, "m_claims.Roles"),
    ("NBL/AuthenticateService.cpp", 954, "resp.add_roles_ids"),
    ("NBL/AuthenticateService.cpp", 790, "fillResponse(resp, new_token_str)"),
    ("NBL/SecurityService.cpp", 3838, "config->userAssignments"),
    ("NBL/SecurityService.cpp", 3856, "resp.add_current_roles()"),
    ("NBL/SecurityService.cpp", 4021, "session->GetActiveRoles()"),
    ("NBL/AuthMetadataProcessor.cpp", 170, "grpc::UNAUTHENTICATED"),
    ("NBL/AuthMetadataProcessor.cpp", 199, "grpc::PERMISSION_DENIED"),
    ("SM/SecurityManagerImpl.cpp", 1579, "!userInfo.info.enabled"),
    ("SM/SecurityManagerImpl.cpp", 863, "query.GetRolesByUserId(userId)"),
    ("SM/ConfigurationImpl.cpp", 311, "d.userAssignments.get<by_role>().erase(roleId)"),
    ("SM/ChangeSetConverter.h", 1280, "NIS::CONF_MAIN | NIS::CONF_SECRETS"),
    ("IS/ConfigCodec.cpp", 303, "mask & nis::CONF_META"),
    ("IS/ConfigCodec.cpp", 327, "OverlayPacket(src, dest, src.Mask)"),
    ("NBL/PermissionsChecker.cpp", 647, "ap, roleId"),
    ("NBL/PermissionsChecker.cpp", 654, "m_groups, roleId"),
    ("NBL/PermissionsChecker.cpp", 665, "result.HasAccess |= res.HasAccess"),
    ("NBL/PermissionsChecker.cpp", 721, "cs.User == login"),
    ("NBL/ConfigurationService.cpp", 100, "DEFAULT_PORTION_SIZE = 100"),
    ("NBL/ConfigurationService.cpp", 1840, "perNodeRequests[nodeId].add_access_points(ap)"),
    ("NBL/ConfigurationService.cpp", 1844, "perNodeRequests.begin()->first != currentNode"),
    ("NBL/ConfigurationService.cpp", 1857, "result->add_unreachable_objects(ap)"),
    ("NBL/ConfigurationService.cpp", 1866, "InheritNGPAuthToken"),
    ("NBL/ConfigurationService.cpp", 1868, "AsyncListUnitsByAccessPoints"),
    ("NBL/ConfigurationService.cpp", 1945, "resp.add_not_found_objects(ap)"),
    ("NBL/ConfigurationService.cpp", 1995, "packetToSend.set_more_data"),
    ("NBL/FanoutCall.h", 87, "m_handler.onError(nodeId, request, status)"),
    ("NBL/Chunker.h", 21, "4 * 1024 * 1024"),
    ("GH/src/GrpcServer.cpp", 117, "GRPC_ARG_MAX_RECEIVE_MESSAGE_LENGTH"),
    ("GH/src/ConnectionManager.cpp", 66, "SetMaxReceiveMessageSize"),
    ("internal/index/load.go", 244, "= 2000"),
    ("internal/ngp/units.go", 49, "= 1000"),
    ("internal/ngp/units.go", 179, "return units, notFound, unreachable, nil"),
    ("NBL/SecurityService.cpp", 4479, "m_configRepo->Commit(changeSet"),
    ("NBL/SecurityService.cpp", 2602, "m_sharedDb, changeSet"),
    ("NBL/SecurityService.cpp", 2409, "pt.packet.Meta.AccessControlList"),
    ("NBL/SecurityService.cpp", 2438, "m_sharedDb, changeset"),
    ("SM/SecurityManagerImpl.cpp", 1276, "m_sharedRepo->Commit"),
    ("IS/ConfigRepo.cpp", 837, "nis::RT_LOCAL : nis::RT_SHARED"),
    ("NBL/EventTransform.cpp", 1730, "InfraServer::New::RT_LOCAL"),
    ("NBL/EventTransform.cpp", 1752, "InfraServer::New::RT_SHARED"),
    ("NBL/DomainNotificationService.cpp", 64, "ET_SharedConfigChangedEvent"),
    ("NBL/DomainNotificationService.cpp", 104, "unspecified && !strictlyCurrentNode"),
    ("NBL/audit/src/AuditController.cpp", 16, "SEND_AUDIT_EVENTS_TIMEOUT{ 2 }"),
    ("NBL/ConfigSnapshot.cpp", 209, "std::chrono::seconds(5)"),
    ("NBL/PermissionsChecker.cpp", 560, "updateObjectPermissions"),
    ("NBL/PermissionsChecker.cpp", 567, "updateGlobalPermissions"),
    ("NBL/PermissionsChecker.cpp", 642, "true, true, maxLevel"),
    ("NBL/PermissionsChecker.cpp", 1251, "UNRESTRICTED_ACCESS_YES"),
    ("NBL/PermissionsChecker.cpp", 1522, "objectAccessGetter(currentAccessPoint)"),
    ("NBL/NodeService.cpp", 93, "ARCHIVE_ACCESS_FULL"),
    ("NBL/NodeService.cpp", 907, "CAMERA_ACCESS_ONLY_ARCHIVE"),
    ("NBL/GroupManager.cpp", 587, "for (const auto& g : groups)"),
    ("NBL/EventSender.cpp", 321, "m_checker->HasUnrestrictedAccess(m_session)"),
    ("NBL/EventSender.cpp", 362, "CheckOnlyGlobalAccessGranted"),
    ("NBL/SecurityService.cpp", 3956, "sm->SetConfig(packet)"),
    ("NBL/SecurityService.cpp", 3960, "updatePasswords("),
    ("P/security/SecurityService.proto", 410, "added_users_assignments"),
    ("P/security/SecurityService.proto", 446, "map<string, GlobalPermissions> permissions"),
    ("P/security/SecurityService.proto", 505, "role_to_permissions"),
    ("P/security/ObjectsPermissions.proto", 10, "map<string, ECameraAccess> camera_access"),
    ("P/security/ObjectsPermissions.proto", 35, "CAMERA_ACCESS_FORBID"),
    ("P/security/ObjectsPermissions.proto", 36, "CAMERA_ACCESS_ONLY_ARCHIVE"),
    ("P/security/GlobalPermissions.proto", 57, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("P/security/GlobalPermissions.proto", 109, "UNRESTRICTED_ACCESS_YES"),
)


@cache
def lines(path):
    prefix, _, rest = path.partition("/")
    filename = f"{ALIASES[prefix]}/{rest}" if prefix in ALIASES else path
    return (ROOT / filename).read_text(encoding="utf-8").splitlines()


def cited_lines(path, start, end):
    source = lines(path)
    if not 1 <= start <= end <= len(source):
        raise ValueError(f"строк в файле {len(source)}, запрошено {start}–{end}")
    first_line = source[start - 1].strip() or "[пустая строка]"
    if start == end:
        return first_line
    last_line = source[end - 1].strip() or "[пустая строка]"
    return f"{first_line} … {last_line}"


def node_calls(nodes, batch_size, portion_size):
    portions = visited = unary = remote = 0
    for batch_start in range(0, len(nodes), batch_size):
        batch = nodes[batch_start:batch_start + batch_size]
        for start in range(0, len(batch), portion_size):
            owners = set(batch[start:start + portion_size])
            portions += 1
            visited += len(owners)
            remote += len(owners - {0})
            if owners != {0}:
                unary += len(owners)
    return portions, visited, unary, remote


def check_counts(note):
    total = 250_000
    nodes = 10
    batch = 2_000
    count = (total + batch - 1) // batch
    grouped = [index // (total // nodes) for index in range(total)]
    mixed = [index % nodes for index in range(total)]
    print(f"Модель: {total} AP, {nodes} узлов, {count} внешних потоков по {batch} AP.")
    print("Числа после порядка AP: обращения к узлам / унарные RPC / удалённые унарные RPC.")
    if str(count) + " потоковых запросов" not in note:
        raise ValueError("число внешних RPC в заметке расходится с расчётом")
    for portion in (100, 1_000):
        block_count, *grouped_result = node_calls(grouped, batch, portion)
        mixed_blocks, *mixed_result = node_calls(mixed, batch, portion)
        bound = block_count * min(nodes, portion)
        if (
            block_count != mixed_blocks
            or mixed_result[0] != bound
            or f"{grouped_result[0]:,} / {mixed_result[0]:,}".replace(",", " ") not in note
        ):
            raise ValueError(f"число обращений в заметке расходится с расчётом при порции {portion}")
        print(
            f"Порция {portion}: {block_count} порций; "
            f"по узлам {' / '.join(map(str, grouped_result))}; "
            f"циклически {' / '.join(map(str, mixed_result))}."
        )


def check_bodies(note):
    blocks = re.findall(r"```json\n(.*?)\n```", note, re.DOTALL)
    if len(blocks) != 5:
        raise ValueError(f"ожидалось пять тел, найдено {len(blocks)}")
    index_change, index_global, narrow_change, narrow_global, narrow_acl = map(json.loads, blocks)
    indices = set()
    logins = set()
    for change, permissions, expected in (
        (index_change, index_global, "UNRESTRICTED_ACCESS_YES"),
        (narrow_change, narrow_global, "UNRESTRICTED_ACCESS_NO"),
    ):
        role, = change["added_roles"]
        user, = change["added_users"]
        assignment, = change["added_users_assignments"]
        password, = change["modified_user_passwords"]
        role_id, user_id = role["index"], user["index"]
        indices.update((UUID(role_id), UUID(user_id)))
        logins.add(user["login"])
        if not (
            role["name"]
            and user["enabled"] is True
            and assignment == {"user_id": user_id, "role_id": role_id}
            and password["user_index"] == user_id
            and re.fullmatch(r"<ПАРОЛЬ_\w+>", password["password"])
            and password["must_change_password"] is False
            and list(permissions["permissions"]) == [role_id]
            and permissions["permissions"][role_id]["unrestricted_access"] == expected
        ):
            raise ValueError(f"тело роли {role['name']} не соответствует описанию")
    if len(indices) != 4 or len(logins) != 2:
        raise ValueError("идентификаторы или логины повторяются")

    role_id = narrow_change["added_roles"][0]["index"]
    narrow_permissions = narrow_global["permissions"][role_id]
    if narrow_permissions["feature_access"] != ["FEATURE_ACCESS_DEVICES_SETUP"]:
        raise ValueError("для узкой роли ожидался только DEVICES_SETUP")
    if narrow_permissions["default_camera_access"] != "CAMERA_ACCESS_FORBID":
        raise ValueError("для узкой роли ожидался запрет по умолчанию")
    if narrow_acl["role_to_permissions"] != {
        role_id: {
            "camera_access": {
                "<AP_ЗАПРЕЩЁННОЙ_КАМЕРЫ>": "CAMERA_ACCESS_FORBID",
                "<AP_КАМЕРЫ_ТОЛЬКО_АРХИВ>": "CAMERA_ACCESS_ONLY_ARCHIVE",
            },
        },
    }:
        raise ValueError("карта ACL двух камер расходится с описанием")
    print(f"Тел запросов JSON: {len(blocks)}. UUID, назначения и ACL согласованы.")


def main():
    failures = []
    for path, line, substring in SUPPORTS:
        try:
            actual = cited_lines(path, line, line)
            if substring not in actual:
                raise ValueError(f"ожидалось {substring!r}, получено {actual!r}")
            print(f"Опора {path}:{line} {actual}")
        except (OSError, ValueError) as error:
            failures.append(f"{path}:{line} — {error}")

    note = (ROOT / NOTE).read_text(encoding="utf-8")
    references = list(REFERENCE.finditer(note))
    for ref in references:
        path, start, end = ref.group("path", "start", "end")
        try:
            print(f"Ссылка {ref.group()} {cited_lines(path, int(start), int(end or start))}")
        except (OSError, ValueError) as error:
            failures.append(f"{ref.group()} — {error}")

    for check in (check_counts, check_bodies):
        try:
            check(note)
        except (KeyError, ValueError) as error:
            failures.append(str(error))

    for failure in failures:
        print(f"РАСХОЖДЕНИЕ {failure}")
    print(f"Итог: опор {len(SUPPORTS)}, ссылок {len(references)}, расхождений {len(failures)}.")
    return int(bool(failures))


if __name__ == "__main__":
    raise SystemExit(main())
