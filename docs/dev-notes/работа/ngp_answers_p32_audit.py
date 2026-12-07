#!/usr/bin/env python3
"""Самопроверка docs/dev-notes/ngp-ответы-3.2.md (Н-135…Н-152).

Проверяет опорные строки, ссылки путь:строка, структуру и число путей записи.
Запуск из корня worktree:
    python3 docs/dev-notes/работа/ngp_answers_p32_audit.py \
        > docs/dev-notes/работа/ngp_answers_p32_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-3.2.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "SM": "../ngp.axxon/CIS/SecurityManager",
    "SMC": "../ngp.axxon/CIS/SecurityManagerCommon",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "IDL": "../ngp.axxon/CIS/InfraServer_IDL",
    "V": "../ngp.axxon/CIS/Vault",
    "RC": "../ngp.axxon/Vendor/RuntimeConfig",
    "CU": "../ngp.axxon/Primitives/ConsulUtils",
    "CH": "../ngp.axxon/Primitives/CorbaHelpers/include/CorbaHelpers",
    "BC": "../ngp.axxon/BL/NativeBL.common/include/common",
    "C": "../consolem",
}

ANCHORS = [
    ("P/security/SecurityService.proto", 395, "message ChangeConfigRequest"),
    ("P/security/SecurityService.proto", 412, "modified_user_passwords"),
    ("P/security/SecurityService.proto", 414, "reserved 13 to 15"),
    ("P/security/SecurityService.proto", 437, "message SetGlobalPermissionsRequest"),
    ("P/security/SecurityService.proto", 501, "message SetObjectPermissionsRequest"),
    ("P/security/SecurityService.proto", 513, "message SetMacrosPermissionsRequest"),
    ("P/security/SecurityService.proto", 312, "message ListConfigResponse"),
    ("P/security/SecurityService.proto", 327, "message ListRolesRequest"),
    ("P/security/SecurityService.proto", 340, "message ListUsersRequest"),
    ("P/security/SecurityService.proto", 378, "message GetPoliciesResponse"),
    ("P/security/SecurityService.proto", 632, "message GetRestrictedConfigResponse"),
    ("P/security/SecurityService.proto", 777, "message UserAssignment"),
    ("P/security/User.proto", 13, "message User"),
    ("P/security/User.proto", 34, "locked_till"),
    ("P/security/Policies.proto", 8, "message PasswordPolicy"),
    ("P/security/Policies.proto", 56, "message UserPasswordAssignment"),
    ("P/security/Policies.proto", 63, "Obfuscated password as base64 string"),
    ("P/security/LDAP.proto", 72, "message Group"),
    ("P/security/LDAP.proto", 89, "message LDAPSynchronization"),
    ("P/security/LDAP.proto", 103, "message LDAPSynchronizationState"),
    ("P/security/GroupsPermissions.proto", 34, "message SetGroupsPermissionsRequest"),
    ("P/events/Events.proto", 100, "ET_UserLockedEvent = 54"),
    ("P/events/Events.proto", 143, "ET_LDAPSynchronizationStateChangedEvent = 75"),
    ("P/events/Events.proto", 2080, "message ConfigChangedEvent"),
    ("P/events/Events.proto", 2115, "message SharedConfigChangedEvent"),
    ("P/events/EventHistory.proto", 511, "service EventHistoryService"),
    ("NBL/SecurityService.cpp", 1382, "void convert(const bl::security::ChangeConfigRequest& req"),
    ("NBL/SecurityService.cpp", 1546, "split_request_by_node"),
    ("NBL/SecurityService.cpp", 1632, "split_request_by_node"),
    ("NBL/SecurityService.cpp", 2338, "void updatePasswords"),
    ("NBL/SecurityService.cpp", 2374, "SetPasswordsEx"),
    ("NBL/SecurityService.cpp", 2385, "void trySetGlobalPermissions"),
    ("NBL/SecurityService.cpp", 2438, "Global Permissions update"),
    ("NBL/SecurityService.cpp", 2456, "void trySetMacrosPermissions"),
    ("NBL/SecurityService.cpp", 2474, "p.Version = initialPacket->Version"),
    ("NBL/SecurityService.cpp", 2548, "void trySetGroupsPermissions"),
    ("NBL/SecurityService.cpp", 2599, "if (changeSet.Modified.length())"),
    ("NBL/SecurityService.cpp", 2683, "void validateRequest(bl::security::ChangeConfigRequest const& req"),
    ("NBL/SecurityService.cpp", 2696, "PERMISSION_DENIED"),
    ("NBL/SecurityService.cpp", 2765, "void validateRequest(bl::security::SetGlobalPermissionsRequest const& req"),
    ("NBL/SecurityService.cpp", 2879, "void validateModifiedUserPasswords"),
    ("NBL/SecurityService.cpp", 3142, "void ensureHasPermissions"),
    ("NBL/SecurityService.cpp", 3265, "void ChangePasswordHandler"),
    ("NBL/SecurityService.cpp", 3316, "if ((*res)[0].status != 0)"),
    ("NBL/SecurityService.cpp", 3389, "void ListConfigHandler"),
    ("NBL/SecurityService.cpp", 3445, "void ListRolesHandler"),
    ("NBL/SecurityService.cpp", 3482, "void ListUsersHandler"),
    ("NBL/SecurityService.cpp", 3599, "void GetLDAPSynchronizationHandler"),
    ("NBL/SecurityService.cpp", 3676, "void StartLDAPSynchronizationHandler"),
    ("NBL/SecurityService.cpp", 3761, "void GetPoliciesHandler"),
    ("NBL/SecurityService.cpp", 3815, "void GetRestrictedConfigHandler"),
    ("NBL/SecurityService.cpp", 3876, "void ChangeConfigHandler"),
    ("NBL/SecurityService.cpp", 3944, "SecurityService::CheckPasswords"),
    ("NBL/SecurityService.cpp", 3956, "sm->SetConfig(packet)"),
    ("NBL/SecurityService.cpp", 3960, "updatePasswords"),
    ("NBL/SecurityService.cpp", 4008, "void ListUserGlobalPermissionsHandler"),
    ("NBL/SecurityService.cpp", 4112, "void ListGroupsPermissionsInfoHandler"),
    ("NBL/SecurityService.cpp", 4146, "ObjectsPermissionsMap_t loadObjectsPermissions"),
    ("NBL/SecurityService.cpp", 4161, "void ListObjectPermissionsHandler"),
    ("NBL/SecurityService.cpp", 4276, "void ListObjectsPermissionsInfoHandler"),
    ("NBL/SecurityService.cpp", 4388, "void SetObjectPermissionsHandler"),
    ("NBL/SecurityService.cpp", 4421, "std::function<std::shared_ptr<bl::security::SetObjectPermissionsResponse>"),
    ("NBL/SecurityService.cpp", 4479, "m_configRepo->Commit"),
    ("NBL/SecurityService.cpp", 4490, "void ListMacrosPermissionsHandler"),
    ("NBL/SecurityService.cpp", 4540, "void SetMacrosPermissionsHandler"),
    ("NBL/PermissionsIO.cpp", 699, "GetAdminRoleId"),
    ("NBL/PermissionsIO.cpp", 819, "void MergeUpdate"),
    ("NBL/PermissionsIO.cpp", 849, "dest.mutable_feature_access"),
    ("NBL/PermissionsIO.cpp", 947, "std::string getGroupPacketName"),
    ("NBL/PermissionsIO.cpp", 1064, "void ObjectsPermissionsPackage::Update"),
    ("NBL/PermissionsIO.cpp", 1085, "void GroupPermissionsPackage::Update"),
    ("NBL/PermissionsChecker.cpp", 554, "void Init(PConfigSnapshot cs)"),
    ("NBL/PermissionsChecker.cpp", 1224, "void updateImportedObjectPermissions"),
    ("NBL/AuthMetadataProcessor.cpp", 195, "auto roles = reader->GetActiveRoles()"),
    ("NBL/ConfigSnapshot.cpp", 380, "void ForceSyncConfigSnapshot"),
    ("NBL/DomainNotificationService.cpp", 64, "ET_SharedConfigChangedEvent"),
    ("NBL/EventTypeTraits.h", 369, "LDAPSynchronizationStateChangedEvent"),
    ("NBL/EventTypeTraits.h", 787, "ConfigChangedEvent"),
    ("NBL/EventTypeTraits.h", 803, "SharedConfigChangedEvent"),
    ("NBL/audit/src/AuditController.cpp", 16, "SEND_AUDIT_EVENTS_TIMEOUT"),
    ("NBL/audit/src/AuditController.cpp", 426, "void CAuditController::setTimer"),
    ("SM/ChangeSetConverter.h", 87, "struct ThrowAddingException"),
    ("SM/ChangeSetConverter.h", 451, "MissingAssignable CheckExistenceOfAssignable"),
    ("SM/ChangeSetConverter.h", 1139, "NIS::SChangeSet* operator()"),
    ("SM/ChangeSetConverter.h", 1275, "NIS::SChangeSet* ConvertConfigInChangeSet"),
    ("SM/ChangeSetConverter.h", 1280, "modified.Mask"),
    ("SM/SecurityManagerImpl.cpp", 811, "IssueToken"),
    ("SM/SecurityManagerImpl.cpp", 831, "std::string RenewSession2"),
    ("SM/SecurityManagerImpl.cpp", 862, "IssueToken"),
    ("SM/SecurityManagerImpl.cpp", 1002, "void SetConfiguration"),
    ("SM/SecurityManagerImpl.cpp", 1196, "SECURITY_MANAGER_CONFIG"),
    ("SM/SecurityManagerImpl.cpp", 1270, "void SaveConfiguration"),
    ("SM/SecurityManagerImpl.cpp", 1276, "m_sharedRepo->Commit"),
    ("SM/SecurityManagerImpl.cpp", 1571, "bool IsUserLocked"),
    ("SM/SecurityManagerImpl.cpp", 1630, "bool BlockUserIfNeeded"),
    ("SM/SecurityManagerImpl.cpp", 1640, "m_incorrectLoginCounterGuard"),
    ("SM/SecurityManagerImpl.cpp", 1651, "if (policies[0].accountLockoutDurationMinutes > 0)"),
    ("SM/SecurityManagerImpl.cpp", 1673, "SaveConfiguration(changeUser"),
    ("SM/SecurityManagerImpl.cpp", 1680, "bool MarkUserFirstLoginIfNeeded"),
    ("SM/SecurityManagerImpl.cpp", 2164, "void ChargeAsyncACLLoaderTimer"),
    ("SM/SecurityManagerImpl.cpp", 2312, "void securityManagerConfigChanged"),
    ("SM/SecurityManagerImpl.cpp", 2485, "void CSecurityManagerImpl::scheduleAsyncLoad"),
    ("SM/PersistenceBackendDecorator.cpp", 98, "passwordsResultMap_t SetPasswords"),
    ("SM/PersistenceBackendDecorator.cpp", 267, "void WriteConfig"),
    ("SM/PersistenceBackendDecorator.cpp", 277, "m_sharedRepo->Commit"),
    ("SM/LDAPSynchronizationManager.cpp", 426, "void DoSynchronizationImpl"),
    ("SM/LDAPSynchronizationManager.cpp", 464, "impl->SetConfiguration"),
    ("SM/LDAPSynchronizationManager.cpp", 529, "SLDAPSynchronizationState GetSynchronizationState"),
    ("SM/LDAPSynchronizationManager.cpp", 552, "void StartSynchronization"),
    ("SM/LDAPSynchronizationManager.cpp", 561, "void StopSynchronization"),
    ("SM/LDAPSynchronizationManager.cpp", 636, "void updateState"),
    ("SM/LDAPSynchronizationManager.cpp", 651, "bool launchSynchronization"),
    ("SM/LDAPSynchronizationManager.cpp", 690, "lastSuccessfulSynchronization"),
    ("SM/ShadowAuthBackend.cpp", 537, "void LoadConfiguration"),
    ("SM/ShadowAuthBackend.cpp", 548, "long setPassword"),
    ("SM/ShadowAuthBackend.cpp", 550, "NBCrypt::GenHash"),
    ("SM/ShadowAuthBackend.cpp", 598, "return SPRRepeat"),
    ("SMC/src/PasswordEncoder.cpp", 29, "void EncodePassword"),
    ("SMC/src/PasswordEncoder.cpp", 38, "SHA256"),
    ("SMC/src/CustomBCrypt.cpp", 47, "_crypt_gensalt_blowfish_rn"),
    ("SMC/src/CustomBCrypt.cpp", 58, "_crypt_blowfish_rn"),
    ("IS/ConfigSnapshot.cpp", 377, "RepoCommitRequest BuildCommitRequest"),
    ("IS/ConfigSnapshot.cpp", 393, "incomingVersion != it->second"),
    ("IS/ConfigBackendHg.cpp", 175, "hg->Commit"),
    ("IS/ConfigBackendHg.cpp", 181, "hg->RevertAll"),
    ("IS/ConfigBackendConsul.cpp", 130, "RepoStorageSnapshot Commit"),
    ("IDL/SecurityManager.idl", 216, "struct SConfig"),
    ("IDL/SecurityManager.idl", 220, "sequence<SGroup>"),
    ("CU/src/KVStore.cpp", 435, "IndexedRecords KvStore::Impl::ExecTransaction"),
    ("CU/src/KVStore.cpp", 458, "j[\"Verb\"] = \"cas\""),
    ("BC/SafeWaitAsyncExec.h", 32, "grpc::StatusCode::INTERNAL"),
    ("C/api/BACKEND.md", 287, "POST /access/apply"),
    ("C/api/BACKEND.md", 342, "PERMISSION_DENIED"),
    ("C/api/BACKEND.md", 351, "SELF_LOCKOUT"),
    ("C/api/BACKEND.md", 353, "dryRun"),
    ("internal/ngp/users.go", 11, "func (c *Conn) UserLogins"),
    ("internal/ngp/me.go", 43, "func (c *Conn) MeUser"),
    ("notes/14-работа/архитектура-и-решения.md", 115, "applyAccess"),
    ("notes/13-проверка-документа-11-и-сравнение-с-10.md", 569, "T-12"),
    ("NBL/SecurityService.cpp", 118, "TOO_SHORT"),
    ("NBL/SecurityService.cpp", 343, "encoded password can not be checked"),
    ("NBL/SecurityService.cpp", 1173, "void copyRoles"),
    ("NBL/SecurityService.cpp", 1189, "s.supervisor"),
    ("NBL/SecurityService.cpp", 1514, "data.packet.Version"),
    ("NBL/SecurityService.cpp", 2369, "passwordAndIndexModifiedUsers"),
    ("NBL/SecurityService.cpp", 3325, "USER_PASSWORD_PROPERTY_KEYNAME"),
    ("NBL/SecurityService.cpp", 3925, "set_password(mup.password())"),
    ("NBL/SecurityService.cpp", 3944, "SecurityService::CheckPasswords"),
    ("NBL/SecurityService.cpp", 4413, "reportAudit"),
    ("NBL/SecurityService.cpp", 4450, "AsyncRun"),
    ("NBL/SecurityService.cpp", 4479, "m_configRepo->Commit"),
    ("NBL/audit/src/AuditController.cpp", 100, "NUnicode::ToUtf8(settingValue)"),
    ("NBL/EventTransform.cpp", 2720, "p[\"value\"].asString(), true"),
    ("NBL/NodeEventHistoryService.cpp", 788, "m_checker->GetReader"),
    ("NBL/EventPermissions.h", 20, "RestrictedEvents_t"),
    ("NBL/EventPermissions.cpp", 97, "UnpackRequiredPermissions"),
    ("P/security/Role.proto", 22, "supervisor"),
    ("P/security/Role.proto", 25, "Restrictions restrictions"),
    ("P/config/ConfigurationService.proto", 98, "config_etag"),
    ("NBL/ConfiguratorUtils.cpp", 288, "FillConfigInfo"),
    ("IDL/SecurityManager.idl", 98, "struct SGroupPermission"),
    ("SM/SessionImpl.cpp", 132, "RolesRange GetActiveRoles"),
    ("SM/SecurityManagerImpl.cpp", 699, "AuthTokenTTL"),
    ("SM/SecurityManagerImpl.cpp", 1306, "sessionRoles = reader.GetActiveRoles"),
    ("SM/TokenManager.cpp", 53, "claims.ExpirationTime"),
    ("RC/src/Envar.cpp", 1440, "DEFAULT_AUTH_TOKEN_TTL = 300"),
    ("SM/PersistenceBackendDecorator.cpp", 102, "copy->ptr->SetPasswords"),
    ("SM/PersistenceBackendDecorator.cpp", 103, "WriteConfig"),
    ("SM/PersistenceBackendDecorator.cpp", 347, "m_backend.Reset"),
    ("CH/LazyObjref.h", 89, "class CLazyPtr"),
    ("CH/LazyObjref.h", 143, "ptr_holder_type Get"),
    ("IS/ConfigSnapshot.cpp", 305, "PrepareSecretsBlobs"),
    ("IS/ConfigSnapshot.cpp", 357, "m_vault->PutSecrets"),
    ("IS/VaultManager.cpp", 216, "m_vault->Put(serviceName, data)"),
    ("IS/VaultManager.cpp", 493, "packet->Version.Id"),
    ("V/src/AESVault.cpp", 98, "AESEncryptPaddedBase64"),
    ("V/src/B64Vault.cpp", 12, "without storage"),
    ("V/src/B64Vault.cpp", 48, "ToBase64Padded"),
    # Н-144: модель роли и features.
    ("P/security/Role.proto", 17, "string index"),
    ("P/security/Role.proto", 20, "string timezone_id"),
    ("P/security/Role.proto", 22, "string supervisor"),
    ("P/security/Role.proto", 23, "string export_supervisor"),
    ("P/security/GlobalPermissions.proto", 12, "unrestricted_access"),
    ("P/security/GlobalPermissions.proto", 16, "feature_access"),
    ("P/security/GlobalPermissions.proto", 19, "GlobalRestrictions restrictions"),
    ("P/security/GlobalPermissions.proto", 23, "user_rights_setup_access"),
    ("P/security/GlobalPermissions.proto", 25, "default_camera_access"),
    ("P/security/GlobalPermissions.proto", 37, "archive_view_restrictions"),
    ("P/security/GlobalPermissions.proto", 122, "enum EUserRightsSetupAccess"),
    ("P/security/GlobalPermissions.proto", 133, "depth_hours"),
    ("P/security/GlobalRestrictions.proto", 12, "force_username_watermarking"),
    ("P/security/GlobalRestrictions.proto", 18, "prohibit_client_special_options_setup"),
    ("P/security/GlobalRestrictions.proto", 21, "prohibit_password_change"),
    ("P/security/GroupsPermissions.proto", 10, "camera_access"),
    ("P/security/GroupsPermissions.proto", 11, "microphone_access"),
    ("P/security/GroupsPermissions.proto", 13, "acfa_access"),
    ("P/security/ObjectsPermissions.proto", 10, "camera_access"),
    ("P/security/ObjectsPermissions.proto", 13, "microphone_access"),
    ("P/security/ObjectsPermissions.proto", 19, "archive_access"),
    ("P/security/ObjectsPermissions.proto", 22, "acfa_access"),
    ("P/security/ObjectsPermissions.proto", 25, "videowall_access"),
    ("P/security/ObjectsPermissions.proto", 28, "plugin_access"),
    ("NBL/PermissionsTraits.inl", 48, "FeatureAccessTraits"),
    ("NBL/PermissionsTraits.inl", 84, "enum class ERestriction"),
    ("NBL/PermissionsTraits.inl", 124, "UserRightsSetupAccessTraits"),
    ("NBL/PermissionsTraits.inl", 138, "CameraAccessTraits"),
    ("NBL/PermissionsTraits.inl", 207, "groups_transformers_t"),
    ("NBL/PermissionsTraits.inl", 214, "objects_transformers_t"),
    ("NBL/PermissionsIO.cpp", 68, "depth_hours"),
    ("NBL/PermissionsIO.cpp", 699, "GetAdminRoleId"),
    ("NBL/PermissionsIO.cpp", 835, "ACR-60508"),
    ("NBL/PermissionsChecker.cpp", 427, "Speaker"),
    ("NBL/PermissionsChecker.cpp", 445, "Relay"),
    ("NBL/PermissionsChecker.cpp", 451, "Detector"),
    ("NBL/PermissionsChecker.cpp", 478, "TextEventSource"),
    ("NBL/PermissionsChecker.cpp", 1507, "checkAccessLevel"),
    ("NBL/SecurityService.cpp", 572, "set_timezone_id"),
    ("NBL/SecurityService.cpp", 574, "set_supervisor"),
    ("NBL/SecurityService.cpp", 575, "set_export_supervisor"),
    ("NBL/SecurityService.cpp", 3984, "CreateDefaultGlobalPermissions"),
    ("SMC/include/SecurityManagerCommon/BasicTypes.h", 422, "GetAdminRoleId"),
    ("SMC/include/SecurityManagerCommon/BasicTypes.h", 424, "ADMIN_ROLE_ID"),
    ("SM/ConfigurationImpl.cpp", 851, "GetAdminRoleId"),
    ("SM/SecurityManagerImpl.cpp", 1542, "supervisorId"),
    ("SM/SecurityManagerImpl.cpp", 2280, "isInTimezone"),
    ("SM/SecurityManagerImpl.cpp", 1833, "webCount"),
    ("SM/SecurityManagerImpl.cpp", 1836, "mobileCount"),
    ("SM/SecurityManagerImpl.cpp", 1859, "connections >= maxConnectionCount"),
    ("C/api/fixtures/one-domain.json", 34647, "\"levels\""),
    ("C/api/fixtures/one-domain.json", 34720, "\"ur\""),
    ("C/api/fixtures/one-domain.json", 34865, "\"loginSchedules\""),
    ("C/api/openapi.json", 9854, "webSessions"),
    ("C/api/server.js", 2135, "ur !=="),
    # Н-145: заданные uid и активная сессия.
    ("SM/ChangeSetConverter.h", 48, "uuid.empty"),
    ("SM/ChangeSetConverter.h", 50, "uuidgen"),
    ("SM/ChangeSetConverter.h", 164, "MakeSafeIndex"),
    ("SM/ChangeSetConverter.h", 220, "MakeSafeIndex"),
    ("SM/ChangeSetConverter.h", 309, "MakeSafeIndex"),
    ("SM/DataManager.h", 39, "m_data.insert"),
    ("SM/DataManager.h", 43, "duplicate index"),
    ("SM/ChangeSetConverter.h", 621, "SuchAlreadyExists"),
    ("SM/ChangeSetConverter.h", 960, "removedUsers"),
    ("SM/ChangeSetConverter.h", 962, "Delete"),
    ("SM/ConfigurationImpl.cpp", 314, "CascadeDeleteUser"),
    ("SM/SecurityManagerImpl.cpp", 841, "HasUser"),
    ("SM/SecurityManagerImpl.cpp", 842, "invalid user"),
    ("NBL/AuthMetadataProcessor.cpp", 195, "GetActiveRoles"),
    # Н-146: исход пароля.
    ("NBL/SecurityService.cpp", 2374, "SetPasswordsEx"),
    ("NBL/SecurityService.cpp", 3182, "CheckLogin"),
    ("NBL/SecurityService.cpp", 3233, "set_password"),
    ("NBL/SecurityService.cpp", 3244, "CheckPassword"),
    ("IS/SecurityManager.cpp", 1153, "SetPasswords"),
    ("IS/SecurityManager.cpp", 1159, "setPwdResults"),
    ("IS/SecurityManager.cpp", 1303, "MatchOldPassword"),
    ("SM/ShadowAuthBackend.cpp", 598, "SPRRepeat"),
    ("SM/ShadowAuthBackend.cpp", 610, "m_config.shadow[u]"),
    ("SM/PersistenceBackendDecorator.cpp", 103, "WriteConfig"),
    ("P/events/Events.proto", 2115, "SharedConfigChangedEvent"),
    ("NBL/DomainNotificationService.cpp", 64, "ET_SharedConfigChangedEvent"),
    # Н-147: политика и блокировка.
    ("NBL/SecurityService.cpp", 729, "minimum_password_length"),
    ("NBL/SecurityService.cpp", 730, "maximum_password_age_days"),
    ("NBL/SecurityService.cpp", 731, "password_history_count"),
    ("NBL/SecurityService.cpp", 732, "maximum_failed_logon_attempts"),
    ("NBL/SecurityService.cpp", 733, "account_lockout_duration_minutes"),
    ("NBL/SecurityService.cpp", 735, "complexity_requirements"),
    ("NBL/SecurityService.cpp", 736, "forbid_multiple_user_sessions"),
    ("NBL/SecurityService.cpp", 737, "allow_remember_me_feature"),
    ("NBL/SecurityService.cpp", 744, "set_prefix"),
    ("NBL/SecurityService.cpp", 104, "LONG_PASSWORD_LEN"),
    ("NBL/SecurityService.cpp", 313, "MIN_LOGGIN_LENGTH"),
    ("NBL/SecurityService.cpp", 314, "MIN_DIGIT_COUNT"),
    ("NBL/SecurityService.cpp", 430, "from_iso_string"),
    ("NBL/SecurityService.cpp", 443, "to_iso_string"),
    ("NBL/SecurityService.cpp", 614, "set_locked_till"),
    ("NBL/SecurityService.cpp", 1235, "lockedTill"),
    ("NBL/SecurityService.cpp", 1340, "has_allow_remember_me_feature"),
    ("SM/ChangeSetConverter.h", 1155, "modifiedPwdPolicy"),
    ("SM/ChangeSetConverter.h", 1173, "MM_OVERWRITE_DATA"),
    ("SM/ChangeSetConverter.h", 1183, "modifiedIPFilters"),
    ("SM/ChangeSetConverter.h", 1194, "MM_OVERWRITE_DATA"),
    ("SM/SecurityManagerImpl.cpp", 1579, "lockedTill"),
    ("SM/SecurityManagerImpl.cpp", 1635, "maximumFailedLogonAttempts"),
    ("SM/SecurityManagerImpl.cpp", 1651, "accountLockoutDurationMinutes"),
    ("SM/SecurityManagerImpl.cpp", 1654, "lockedTill"),
    ("SM/SecurityManagerImpl.cpp", 1659, "enabled = false"),
    ("SM/SecurityManagerImpl.cpp", 1730, "m_incorrectLoginCounter[userID] = 0"),
    ("SM/SecurityManagerImpl.cpp", 936, "GetIPFilters"),
    ("SM/SecurityManagerImpl.cpp", 961, "filter.prefix"),
    ("C/api/openapi.json", 20907, "\"AccessPolicy\""),
    ("C/api/openapi.json", 20969, "lockMinutes"),
    ("C/api/openapi.json", 20976, "singleLogon"),
    ("C/api/openapi.json", 20986, "clientIpAllow"),
    ("C/api/openapi.json", 9883, "lockedUntil"),
    # Н-148: несколько ролей и порядок фаз.
    ("P/security/SecurityService.proto", 505, "role_to_permissions"),
    ("NBL/SecurityService.cpp", 1636, "role_to_permissions_size"),
    ("NBL/SecurityService.cpp", 1640, "mutable_role_to_permissions"),
    ("NBL/SecurityService.cpp", 4454, "role_to_permissions_size"),
    ("NBL/SecurityService.cpp", 4479, "m_configRepo->Commit"),
    ("NBL/PermissionsIO.cpp", 527, "pair.second == val"),
    ("NBL/PermissionsChecker.cpp", 554, "Init(PConfigSnapshot"),
    ("NBL/PermissionsChecker.cpp", 1224, "updateImportedObjectPermissions"),
    ("docs/plans/3.2-права.md", 335, "Н-144"),
    ("docs/plans/3.2-права.md", 339, "Н-148"),
    # Н-149: ревизия, два уведомления и ленивая загрузка.
    ("NBL/SecurityService.cpp", 2397, "m_globalPermCache->get().copy()"),
    ("NBL/SecurityService.cpp", 2409, "Meta.AccessControlList"),
    ("NBL/SecurityService.cpp", 2438, "Global Permissions update."),
    ("NBL/SecurityService.cpp", 1473, "SubscribeShared"),
    ("NBL/SecurityService.cpp", 1514, "data.packet.Version"),
    ("IS/ConfigRepo.cpp", 668, "std::scoped_lock lock(m_commitMutex)"),
    ("IS/ConfigRepo.cpp", 675, "m_snapshot->Commit"),
    ("IS/ConfigRepo.cpp", 170, "m_repo.m_deferredEvents"),
    ("IS/ConfigRepo.cpp", 837, "configChanged.Repository"),
    ("IS/ConfigSnapshot.cpp", 308, "m_backend->Commit"),
    ("IS/ConfigSnapshot.cpp", 311, "ApplyLocalCommit"),
    ("IS/ConfigSnapshot.cpp", 480, "auto old = m_cache.find"),
    ("IS/ConfigSnapshot.cpp", 491, "joinPartVersions"),
    ("IS/ConfigSnapshot.cpp", 583, "IsStaleRevision"),
    ("IS/ConfigBackendConsul.cpp", 149, "m_lastIndex = transactionResult.index"),
    ("IS/ConfigBackendConsul.cpp", 163, "stored.complete = false"),
    ("IS/ConfigCodec.cpp", 21, "VERSION_PARTS = 5"),
    ("IS/ConfigCodec.cpp", 36, "main.meta.offers.metaoffers.secrets"),
    ("IS/ConfigCodec.cpp", 336, "destTokens[SLOT_META]"),
    ("SM/SecurityManagerImpl.cpp", 771, "Subscribe(SECURITY_MANAGER_CONFIG"),
    ("SM/SecurityManagerImpl.cpp", 2329, "Schedule ACL update after clear"),
    ("SM/SecurityManagerImpl.cpp", 2333, "m_config.Reset"),
    ("SM/SecurityManagerImpl.cpp", 1266, "Loading SecurityManager config revision"),
    ("SM/SecurityManagerImpl.cpp", 617, "CLazyPtr"),
    ("CH/LazyObjref.h", 143, "ptr_holder_type Get"),
    ("CH/LazyObjref.h", 166, "void Reset"),
    # Н-150: источник версии, CAS и отсутствие повтора ChangeConfig.
    ("SM/SecurityManagerImpl.cpp", 1234, "GetConfigPart"),
    ("SM/SecurityManagerImpl.cpp", 1236, "version = packet->Version.Id"),
    ("SM/SecurityManagerImpl.cpp", 1274, "GetConfiguration()->Copy()"),
    ("SM/ChangeSetConverter.h", 1281, "current_security_config.Revision()"),
    ("IS/ConfigSnapshot.cpp", 393, "incomingVersion != it->second"),
    ("IS/ConfigSnapshot.cpp", 394, "XCurrentStateChanged"),
    ("IS/ConfigBackendConsul.cpp", 75, "rec.ModifyIndex"),
    ("IS/ConfigRepo.cpp", 680, "XConfigBackendConflict"),
    ("IS/ConfigRepo.cpp", 683, "XCurrentStateChanged"),
    ("IS/SecurityManager.cpp", 611, "m_impl->SetConfiguration"),
    ("IS/SecurityManager.cpp", 622, "throw;"),
    ("NBL/SecurityService.cpp", 3956, "sm->SetConfig(packet)"),
    ("NBL/SecurityService.cpp", 3964, "ForceSyncConfigSnapshot"),
    ("BC/SafeWaitAsyncExec.h", 34, "catch (const CORBA::Exception"),
    ("BC/SafeWaitAsyncExec.h", 37, "grpc::StatusCode::INTERNAL"),
    ("NBL/SecurityService.cpp", 2392, "i < MAX_ATTEMPTS"),
    ("NBL/SecurityService.cpp", 2449, "MIN_DELAY_TIME, MAX_DELAY_TIME"),
    # Н-151: чтение, no-op и границы ForceSyncConfigSnapshot.
    ("NBL/SecurityService.cpp", 2420, "if (noChanges)"),
    ("NBL/SecurityService.cpp", 2430, "sm->GetConfig()"),
    ("NBL/SecurityService.cpp", 4005, "ForceSyncConfigSnapshot"),
    ("NBL/SecurityService.cpp", 2615, "sm->GetConfig()"),
    ("NBL/PermissionsIO.cpp", 1097, "if (noChanges)"),
    ("NBL/SecurityService.cpp", 4411, "sm->GetConfig()"),
    ("NBL/SecurityService.cpp", 4479, "m_configRepo->Commit"),
    ("IS/SecurityManager.cpp", 635, "m_impl->GetConfiguration()"),
    ("IS/SecurityManager.cpp", 752, "m_impl->GetConfiguration()"),
    ("NBL/SecurityService.cpp", 3406, "sm->GetConfig()"),
    ("NBL/SecurityService.cpp", 3834, "sm->GetConfig()"),
    ("NBL/SecurityService.cpp", 3978, "m_globalPermCache->get()"),
    ("NBL/ConfigSnapshot.cpp", 320, "GetChangedConfig"),
    ("IS/ConfigRepo.cpp", 497, "WithFillConfig"),
    ("SM/ChangeSetConverter.h", 1278, "changeset->Created"),
    ("IS/ConfigSnapshot.cpp", 380, "if (totalChanges == 0)"),
    # Н-152: события и отсутствие таймера перечитывания.
    ("SM/EventConsumerSink.cpp", 53, "m_changedObjects[name]"),
    ("SM/EventConsumerSink.cpp", 59, "callback();"),
    ("SM/SecurityManagerImpl.cpp", 1153, "onEventChannelReconnect"),
    ("SM/SecurityManagerImpl.cpp", 1157, "m_config.Reset"),
    ("SM/SecurityManagerImpl.cpp", 1220, "Renew SECURITY_MANAGER_CONFIG on node state change"),
    ("SM/SecurityManagerImpl.cpp", 2167, "std::chrono::milliseconds(500)"),
    ("SM/SecurityManagerImpl.cpp", 2180, "m_userNotifiedAboutChange.clear"),
    ("NBL/ConfigSnapshot.cpp", 209, "WAIT_DURATION = std::chrono::seconds(5)"),
    ("IS/ConfigBackendConsul.cpp", 301, "subscribeLocked"),
    ("internal/standreset/access_ngp.go", 159, "ChangeSecurityConfig"),
    ("internal/standreset/access_ngp.go", 172, "SetGlobalPermissions"),
    ("internal/access/apply_execute.go", 40, "ChangeSecurityConfig"),
    ("internal/access/apply_execute.go", 51, "SetGlobalPermissions"),
]

WRITE_RPC = [
    "ChangeConfig", "ChangeLogin", "ChangePassword", "SetGlobalPermissions",
    "SetGroupsPermissions", "SetObjectPermissions", "SetMacrosPermissions",
]
OPERATIONS = [
    "getAccess", "applyAccess", "syncCatalog", "listAccessUsers", "listAccessGroups",
    "listAccessHistory", "listAccessCellHistory", "listRoleObjects", "getAccessPolicy",
    "patchAccessPolicy", "unlockAccessUser", "getMe",
]
FEATURES = ["accessUserRights", "accessDepth", "accessLoginSchedule", "accessSessions", "accessSupervision"]
POLICY_FIELDS = [
    "version", "pwdMinLength", "pwdComplexity", "pwdHistory", "pwdage", "lockAfterFails",
    "lockMinutes", "singleLogon", "rememberMe", "clientIpAllow", "privacyMask",
    "loginMinLength", "loginMinDigits", "loginNotRoleName",
]
NEW_TASKS = ["F11", "F12", "N8", "X14", "X15 / R10", "X16", "X17"]
RECOVERY_RPC = [
    "SetGlobalPermissions", "SetGroupsPermissions", "SetObjectPermissions",
    "SecurityService.ChangeConfig", "ListRoles", "GetPolicies", "ListConfig",
    "GetRestrictedConfig", "ListGlobalPermissions", "ListUserGlobalPermissions",
]
REQUIRED = ["## 0. Краткий вывод", "## 10. Атомарность `applyAccess`", "## 11. Итог для планировщика",
            "## 12. Проверить на стенде", "## 13. Открытые вопросы", "## 14. Н-144…Н-148",
            "## 17. Н-149…Н-152", "## 18. Самопроверка", "## 19. Источники и ревизии"]
FORBIDDEN = ["осуществляется", "в целях", "данный", "настоящий", "в рамках", "функционал", "оптимизация"]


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


def links(text):
    print("== Ссылки заметки ==")
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|inl|proto|go|md|py|json|PIN)):(\d+)(?:-(\d+))?`")
    total = bad = 0
    seen = set()
    for no, line in enumerate(text, 1):
        for match in token.finditer(line):
            path = expand(match.group(1))
            start, end = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            seen.add((path, start, end))
            if not os.path.isfile(os.path.join(ROOT, path)):
                bad += 1
                print(f"[нет файла] заметка:{no} {path}")
                continue
            lines = read(path)
            if start < 1 or end > len(lines) or start > end:
                bad += 1
                print(f"[вне файла] заметка:{no} {path}:{start}-{end} (строк {len(lines)})")
                continue
            print(f"заметка:{no} {path}:{start}{'-' + str(end) if end != start else ''} | {lines[start - 1].strip()[:90]}".rstrip())
    print(f"\nВсего ссылок-диапазонов: {total} (уникальных {len(seen)}), ошибок: {bad}\n")
    return bad, total, len(seen)


def structure(text):
    print("== Структура, язык и количества ==")
    whole = "\n".join(text)
    bad = 0
    for item in REQUIRED:
        ok = item in whole
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {item}")
    for number in range(135, 144):
        for suffix in (f"Н-{number}.", f"Н-{number}:"):
            if suffix in whole:
                break
        else:
            bad += 1
            print(f"[НЕТ] ответ Н-{number}")
        item = f"## {number - 134}. Н-{number}."
        ok = item in whole
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] раздел {item}")
        item = "### Что значит для адаптера и поддельного NGP"
        # Наличие по каждому вопросу проверяется отдельным проходом ниже.
    sections = re.split(r"(?m)^## (\d+)\. Н-(135|136|137|138|139|140|141|142|143)\.", whole)
    answered = set()
    for i in range(1, len(sections), 3):
        number = sections[i + 1]
        body = sections[i + 2]
        if "### Что значит для адаптера и поддельного NGP" in body:
            answered.add(number)
        else:
            bad += 1
            print(f"[НЕТ] следствие для адаптера и поддельного NGP: Н-{number}")
    print(f"[{'ok' if len(answered) == 9 else 'НЕТ'}] следствия по вопросам: {len(answered)}/9")
    for rpc in WRITE_RPC:
        ok = f"| `{rpc}` |" in whole
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] путь записи {rpc}")
    print(f"Непосредственных путей записи: {len(WRITE_RPC)}")
    for operation in OPERATIONS:
        ok = f"| `{operation}` |" in whole
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] операция планировщика {operation}")
    print(f"Операций в итоге планировщика: {len(OPERATIONS)}")
    for number in range(1, 12):
        item = f"П32-{number}"
        ok = item in whole
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] стендовая проверка {item}")

    addition = re.split(r"(?m)^## 14\. Н-144…Н-148\.", whole, maxsplit=1)
    if len(addition) != 2:
        bad += 1
        print("[НЕТ] тело дополнения Н-144…Н-148")
    else:
        body = addition[1].split("\n## 18. Самопроверка", 1)[0]
        for number in range(144, 149):
            ok = f"Н-{number}." in body and "**Короткий ответ:" in body
            bad += not ok
            print(f"[{'ok' if ok else 'НЕТ'}] новый ответ Н-{number}")
        for feature in FEATURES:
            ok = f"| `{feature}` |" in body
            bad += not ok
            print(f"[{'ok' if ok else 'НЕТ'}] feature {feature}")
        for field in POLICY_FIELDS:
            ok = f"| `{field}` |" in body
            bad += not ok
            print(f"[{'ok' if ok else 'НЕТ'}] поле политики {field}")
        for task in NEW_TASKS:
            ok = f"**{task}**" in body
            bad += not ok
            print(f"[{'ok' if ok else 'НЕТ'}] итог для {task}")
        for number in range(105, 111):
            item = f"П-С-{number}"
            ok = item in body
            bad += not ok
            print(f"[{'ok' if ok else 'НЕТ'}] стендовая проверка {item}")
        print(f"Features: {len(FEATURES)}, полей AccessPolicy: {len(POLICY_FIELDS)}, задач: {len(NEW_TASKS)}")
    recovery = re.split(r"(?m)^## 17\. Н-149…Н-152\.", whole, maxsplit=1)
    if len(recovery) != 2:
        bad += 1
        print("[НЕТ] тело дополнения Н-149…Н-152")
    else:
        body = recovery[1].split("\n## 18. Самопроверка", 1)[0]
        for number in range(149, 153):
            ok = f"Н-{number}." in body and "**Короткий ответ:" in body
            bad += not ok
            print(f"[{'ok' if ok else 'НЕТ'}] ответ о застревании Н-{number}")
        for rpc in RECOVERY_RPC:
            ok = f"| `{rpc}`" in body
            bad += not ok
            print(f"[{'ok' if ok else 'НЕТ'}] строка таблицы восстановления {rpc}")
        for number in range(113, 117):
            item = f"П-С-{number}"
            ok = item in body
            bad += not ok
            print(f"[{'ok' if ok else 'НЕТ'}] стендовая проверка {item}")
        for item in ("A.B.0.0.A", "main.meta.offers.meta_offers.secrets", "П-32-9",
                     "Полный журнал", "поддельный NGP"):
            # Регистр первой буквы проверки полного журнала не меняем отдельным правилом.
            ok = item in body or item.lower() in body.lower()
            bad += not ok
            print(f"[{'ok' if ok else 'НЕТ'}] обязательный вывод {item}")
        print(f"RPC в таблице восстановления: {len(RECOVERY_RPC)}, новых стендовых проверок: 4")
    for word in FORBIDDEN:
        found = re.search(rf"\b{re.escape(word)}\b", whole, re.IGNORECASE)
        bad += bool(found)
        print(f"[{'НЕТ' if found else 'ok'}] запрещённое слово: {word}")
    return bad


if __name__ == "__main__":
    note_lines = open(NOTE, encoding="utf-8").read().splitlines()
    failures = anchors()
    link_failures, link_count, unique_count = links(note_lines)
    failures += link_failures + structure(note_lines)
    print(f"ИТОГ: опор {len(ANCHORS)}, ссылок {link_count} (уникальных {unique_count}), расхождений {failures}")
    raise SystemExit(1 if failures else 0)
