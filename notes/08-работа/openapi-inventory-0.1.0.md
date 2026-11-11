# Программный инвентарь OpenAPI

Источник: `/home/roman/Work/consolem/api/openapi.json`. SHA-256: `44acc1d7ce1d8ed1471f70814e79513c998c65398a10d7d3c426679fb5a75e33`.

Найдено **127 продуктовых операций**, **4 операций test-support** и **168 схем**. Связи схем включают транзитивные `$ref`; признаки вложенных структур собраны рекурсивно.

## Операции

| operationId | Метод и путь | Строка | Теги | Схемы, включая вложенные |
|---|---|---:|---|---:|
| `getMe` | `GET /me` | 85 | session | 1 |
| `getReference` | `GET /reference` | 112 | reference | 6 |
| `listDomains` | `GET /domains` | 140 | hardware | 1 |
| `createDomain` | `POST /domains` | 177 | hardware | 2 |
| `getDomain` | `GET /domains/{domainId}` | 225 | hardware | 1 |
| `patchDomain` | `PATCH /domains/{domainId}` | 269 | hardware | 2 |
| `deleteDomain` | `DELETE /domains/{domainId}` | 345 | hardware | 0 |
| `listServers` | `GET /servers` | 411 | hardware | 4 |
| `createServer` | `POST /servers` | 449 | hardware | 5 |
| `probeServers` | `POST /servers/probe` | 500 | hardware | 2 |
| `assignServers` | `POST /servers/assign` | 552 | hardware | 7 |
| `getServer` | `GET /servers/{serverId}` | 593 | hardware | 4 |
| `patchServer` | `PATCH /servers/{serverId}` | 637 | hardware | 5 |
| `listDevices` | `GET /devices` | 715 | hardware | 2 |
| `createDevices` | `POST /devices` | 891 | hardware | 16 |
| `updateDevices` | `POST /devices/update` | 932 | hardware | 15 |
| `probeDevice` | `POST /devices/probe` | 973 | hardware | 2 |
| `getDevice` | `GET /devices/{deviceId}` | 1014 | hardware | 11 |
| `patchDevice` | `PATCH /devices/{deviceId}` | 1058 | hardware | 12 |
| `deleteDevice` | `DELETE /devices/{deviceId}` | 1134 | hardware | 0 |
| `startLive` | `POST /devices/{deviceId}/live` | 1190 | hardware | 2 |
| `createStream` | `POST /devices/{deviceId}/streams` | 1248 | hardware | 12 |
| `patchStream` | `PATCH /devices/{deviceId}/streams/{streamId}` | 1311 | hardware | 12 |
| `deleteStream` | `DELETE /devices/{deviceId}/streams/{streamId}` | 1380 | hardware | 11 |
| `putPreset` | `PUT /devices/{deviceId}/presets/{n}` | 1441 | hardware | 12 |
| `deletePreset` | `DELETE /devices/{deviceId}/presets/{n}` | 1511 | hardware | 11 |
| `putPtz` | `PUT /devices/{deviceId}/ptz` | 1573 | hardware | 2 |
| `deletePtz` | `DELETE /devices/{deviceId}/ptz` | 1629 | hardware | 0 |
| `runDeviceOperation` | `POST /devices/{deviceId}/operations/{operation}` | 1664 | hardware | 0 |
| `listFolders` | `GET /folders` | 1729 | hardware | 1 |
| `createFolder` | `POST /folders` | 1829 | hardware | 2 |
| `getFolder` | `GET /folders/{folderId}` | 1881 | hardware | 1 |
| `patchFolder` | `PATCH /folders/{folderId}` | 1925 | hardware | 2 |
| `deleteFolder` | `DELETE /folders/{folderId}` | 2004 | hardware | 0 |
| `listArchives` | `GET /archives` | 2060 | storage | 1 |
| `createArchive` | `POST /archives` | 2170 | storage | 5 |
| `checkArchive` | `POST /archives/check` | 2217 | storage | 4 |
| `getArchive` | `GET /archives/{archiveId}` | 2258 | storage | 1 |
| `patchArchive` | `PATCH /archives/{archiveId}` | 2302 | storage | 2 |
| `deleteArchive` | `DELETE /archives/{archiveId}` | 2378 | storage | 0 |
| `createVolume` | `POST /archives/{archiveId}/volumes` | 2431 | storage | 2 |
| `listVolumes` | `GET /volumes` | 2493 | storage | 1 |
| `getVolume` | `GET /volumes/{volumeId}` | 2577 | storage | 1 |
| `patchVolume` | `PATCH /volumes/{volumeId}` | 2621 | storage | 2 |
| `deleteVolume` | `DELETE /volumes/{volumeId}` | 2697 | storage | 0 |
| `formatVolume` | `POST /volumes/{volumeId}/format` | 2750 | storage | 1 |
| `listOperations` | `GET /operations` | 2800 | operations | 3 |
| `createOperation` | `POST /operations` | 2864 | operations | 16 |
| `getOperation` | `GET /operations/{operationId}` | 2917 | operations | 3 |
| `pauseOperation` | `POST /operations/{operationId}/pause` | 2958 | operations | 3 |
| `resumeOperation` | `POST /operations/{operationId}/resume` | 3004 | operations | 3 |
| `cancelOperation` | `POST /operations/{operationId}/cancel` | 3050 | operations | 3 |
| `retryFailedOperation` | `POST /operations/{operationId}/retry-failed` | 3095 | operations | 3 |
| `revertOperation` | `POST /operations/{operationId}/revert` | 3140 | operations | 3 |
| `redoOperation` | `POST /operations/{operationId}/redo` | 3185 | operations | 3 |
| `getDiscovery` | `GET /domains/{domainId}/discovery` | 3230 | discovery | 2 |
| `startDiscovery` | `POST /domains/{domainId}/discovery` | 3290 | discovery | 2 |
| `stopDiscovery` | `DELETE /domains/{domainId}/discovery` | 3333 | discovery | 2 |
| `listRules` | `GET /rules` | 3375 | automation | 12 |
| `createRule` | `POST /rules` | 3412 | automation | 13 |
| `getRule` | `GET /rules/{ruleId}` | 3461 | automation | 12 |
| `putRule` | `PUT /rules/{ruleId}` | 3505 | automation | 13 |
| `listRuleFires` | `GET /rules/{ruleId}/fires` | 3583 | automation | 4 |
| `updateRules` | `POST /rules/update` | 3666 | automation | 15 |
| `reorderRules` | `POST /rules/reorder` | 3707 | automation | 13 |
| `testRule` | `POST /rules/test` | 3765 | automation | 13 |
| `runRule` | `POST /rules/{ruleId}/run` | 3809 | automation | 5 |
| `listRuleVersions` | `GET /rules/{ruleId}/versions` | 3864 | automation | 12 |
| `retryRuleFire` | `POST /rules/{ruleId}/fires/{fireId}/retry` | 3917 | automation | 5 |
| `listSchedules` | `GET /schedules` | 3981 | automation | 1 |
| `createSchedule` | `POST /schedules` | 4018 | automation | 2 |
| `getSchedule` | `GET /schedules/{scheduleId}` | 4063 | automation | 1 |
| `putSchedule` | `PUT /schedules/{scheduleId}` | 4107 | automation | 2 |
| `deleteSchedule` | `DELETE /schedules/{scheduleId}` | 4182 | automation | 0 |
| `listDayGroups` | `GET /day-groups` | 4235 | automation | 1 |
| `createDayGroup` | `POST /day-groups` | 4272 | automation | 2 |
| `getDayGroup` | `GET /day-groups/{dayGroupId}` | 4317 | automation | 1 |
| `putDayGroup` | `PUT /day-groups/{dayGroupId}` | 4361 | automation | 2 |
| `deleteDayGroup` | `DELETE /day-groups/{dayGroupId}` | 4436 | automation | 0 |
| `getModes` | `GET /modes` | 4489 | automation | 2 |
| `putModes` | `PUT /modes` | 4519 | automation | 3 |
| `getModeCurrent` | `GET /modes/current` | 4585 | automation | 1 |
| `setModeCurrent` | `POST /modes/current` | 4610 | automation | 2 |
| `listMaintenanceWindows` | `GET /maintenance-windows` | 4653 | automation | 1 |
| `createMaintenanceWindow` | `POST /maintenance-windows` | 4690 | automation | 5 |
| `getMaintenanceWindow` | `GET /maintenance-windows/{windowId}` | 4730 | automation | 1 |
| `putMaintenanceWindow` | `PUT /maintenance-windows/{windowId}` | 4774 | automation | 2 |
| `deleteMaintenanceWindow` | `DELETE /maintenance-windows/{windowId}` | 4849 | automation | 0 |
| `getAccess` | `GET /access` | 4902 | access | 6 |
| `getSettings` | `GET /settings` | 4934 | settings | 1 |
| `patchSettings` | `PATCH /settings` | 4964 | settings | 2 |
| `listLicenses` | `GET /licenses` | 5026 | settings | 1 |
| `listJournal` | `GET /journal` | 5065 | journal | 1 |
| `assistTurn` | `POST /assist/turns` | 5192 | assist | 41 |
| `stream` | `GET /stream` | 5233 | stream | 1 |
| `testReset` | `POST /test/reset` | 5285 | test-support | 2 |
| `testClock` | `POST /test/clock` | 5326 | test-support | 2 |
| `testEvent` | `POST /test/events` | 5367 | test-support | 4 |
| `deleteObjects` | `POST /objects/delete` | 5411 | hardware | 3 |
| `applyAccess` | `POST /access/apply` | 5452 | access | 16 |
| `syncCatalog` | `POST /access/catalogs/{catalogId}/sync` | 5510 | access | 3 |
| `listStreamAccounts` | `GET /stream-accounts` | 5565 | access | 1 |
| `createStreamAccount` | `POST /stream-accounts` | 5602 | access | 2 |
| `patchStreamAccount` | `PATCH /stream-accounts/{name}` | 5646 | access | 2 |
| `deleteStreamAccount` | `DELETE /stream-accounts/{name}` | 5697 | access | 0 |
| `resetStreamAccountPassword` | `POST /stream-accounts/{name}/password` | 5730 | access | 1 |
| `listArchiveWatches` | `GET /archive-watches` | 5771 | storage | 2 |
| `createArchiveWatch` | `POST /archive-watches` | 5850 | storage | 3 |
| `patchArchiveWatch` | `PATCH /archive-watches/{id}` | 5896 | storage | 3 |
| `deleteArchiveWatch` | `DELETE /archive-watches/{id}` | 5972 | storage | 0 |
| `listArchiveScans` | `GET /archive-scans` | 6025 | storage | 3 |
| `createArchiveScan` | `POST /archive-scans` | 6104 | storage | 4 |
| `deleteArchiveScan` | `DELETE /archive-scans/{id}` | 6150 | storage | 0 |
| `listRulePrompts` | `GET /rule-prompts` | 6188 | automation | 1 |
| `answerRulePrompt` | `POST /rule-prompts/{promptId}/answer` | 6228 | automation | 1 |
| `getTreeChildren` | `GET /tree/children` | 6282 | hardware | 3 |
| `getTreePaths` | `GET /tree/paths` | 6385 | hardware | 2 |
| `setFolderDevices` | `POST /folders/{folderId}/devices` | 6454 | hardware | 2 |
| `listAccessUsers` | `GET /access/users` | 6520 | access | 1 |
| `listAccessGroups` | `GET /access/groups` | 6603 | access | 1 |
| `listAccessHistory` | `GET /access/history` | 6686 | access | 1 |
| `listAccessCellHistory` | `GET /access/cell-history` | 6769 | access | 1 |
| `listRoleObjects` | `GET /access/roles/{roleId}/objects` | 6852 | access | 1 |
| `putStreamWatch` | `PUT /stream/{clientId}/watch` | 6944 | stream | 1 |
| `getScenarios` | `GET /domains/{domainId}/scenarios` | 6992 | automation | 4 |
| `putScenarios` | `PUT /domains/{domainId}/scenarios` | 7037 | automation | 5 |
| `getScenariosStatus` | `GET /domains/{domainId}/scenarios/status` | 7118 | automation | 1 |
| `listRelays` | `GET /domains/{domainId}/relays` | 7172 | hardware | 1 |
| `getRelay` | `GET /domains/{domainId}/relays/{name}` | 7225 | hardware | 1 |
| `putRecordingTarget` | `PUT /devices/{deviceId}/recording-target` | 7274 | hardware | 12 |
| `testStreamElsewhere` | `POST /test/stream-elsewhere` | 7332 | test-support | 0 |

## Схемы

| Схема | Строка | Прямые и вложенные refs | Признаки |
|---|---:|---:|---|
| `Problem` | 7376 | 1 | additionalProperties, properties, required |
| `Me` | 7410 | 0 | additionalProperties, properties, required |
| `Domain` | 7443 | 0 | additionalProperties, properties, required |
| `ServerTelemetry` | 7515 | 0 | additionalProperties, properties |
| `Gpu` | 7546 | 0 | additionalProperties, properties, required |
| `ServerDisk` | 7568 | 0 | additionalProperties, properties, required |
| `Server` | 7589 | 3 | additionalProperties, anyOf, enum, items, properties, readOnly, required |
| `ExtraArchive` | 7698 | 1 | additionalProperties, anyOf, items, properties, readOnly, required |
| `RecordMode` | 7770 | 0 | enum |
| `EventWord` | 7782 | 0 | additionalProperties, properties, required |
| `Device` | 7800 | 9 | additionalProperties, enum, items, properties, readOnly, required |
| `Folder` | 8279 | 0 | additionalProperties, properties, required |
| `Archive` | 8316 | 0 | additionalProperties, enum, properties, required |
| `Volume` | 8402 | 0 | additionalProperties, enum, properties, required |
| `RuleTrigger` | 8534 | 1 | additionalProperties, anyOf, properties, required |
| `RuleAction` | 8588 | 1 | additionalProperties, anyOf, enum, properties, required |
| `Rule` | 8732 | 5 | additionalProperties, anyOf, enum, items, properties, required |
| `RuleFire` | 8959 | 5 | additionalProperties, anyOf, enum, items, properties, required |
| `DiscoveryCandidate` | 9193 | 0 | additionalProperties, enum, properties, required |
| `Discovery` | 9254 | 1 | additionalProperties, enum, items, properties, required |
| `RoleGlobal` | 9314 | 0 | additionalProperties, enum, items, properties, required |
| `Role` | 9424 | 1 | additionalProperties, enum, items, properties, required |
| `AccessUser` | 9539 | 0 | additionalProperties, items, properties, required |
| `UserGroup` | 9641 | 0 | additionalProperties, enum, items, properties, required |
| `CatalogEntry` | 9738 | 0 | additionalProperties, enum, items, properties, required |
| `Catalog` | 9769 | 1 | additionalProperties, enum, items, properties, required |
| `AccessHistoryEntry` | 9904 | 0 | additionalProperties, items, properties, required |
| `Access` | 9950 | 3 | additionalProperties, items, properties, required |
| `Settings` | 9986 | 0 | additionalProperties, enum, items, properties, required |
| `License` | 10056 | 0 | additionalProperties, enum, properties, required |
| `JournalEvent` | 10080 | 0 | additionalProperties, enum, properties, required |
| `Reference` | 10134 | 3 | additionalProperties, default, enum, items, properties, required |
| `DeviceType` | 10827 | 0 | enum |
| `Feature` | 10850 | 0 | enum |
| `Capabilities` | 10882 | 4 | additionalProperties, items, properties, required |
| `StreamMessage` | 10940 | 0 | additionalProperties, enum, items, properties, required |
| `TestResetRequest` | 11057 | 0 | additionalProperties, enum, properties, required |
| `TestResetResponse` | 11088 | 0 | additionalProperties, properties, required |
| `TestClockRequest` | 11109 | 0 | additionalProperties, properties, required |
| `TestClockResponse` | 11122 | 0 | additionalProperties, items, properties, required |
| `TestEventRequest` | 11156 | 2 | additionalProperties, enum, properties, required |
| `TestEventResponse` | 11247 | 0 | additionalProperties, properties, required |
| `DevicePatch` | 11264 | 4 | additionalProperties, anyOf, enum, items, properties |
| `OperationItemRequest` | 11924 | 6 | additionalProperties, anyOf, items, properties, required |
| `OperationRequest` | 11969 | 1 | additionalProperties, items, properties, required |
| `OperationItem` | 12002 | 1 | additionalProperties, anyOf, enum, properties, required |
| `Operation` | 12058 | 1 | additionalProperties, enum, items, properties, required |
| `ProblemCode` | 12163 | 0 | enum |
| `ServerPatch` | 12245 | 0 | additionalProperties, anyOf, enum, items, properties |
| `DomainPatch` | 12316 | 0 | additionalProperties, properties |
| `DomainCreate` | 12329 | 0 | additionalProperties, properties, required |
| `FolderPatch` | 12341 | 0 | additionalProperties, properties |
| `FolderCreate` | 12351 | 0 | additionalProperties, properties, required |
| `ServerCreate` | 12377 | 0 | additionalProperties, properties, required |
| `ProbeRequest` | 12401 | 0 | additionalProperties, items, properties, required |
| `ProbeResult` | 12432 | 0 | additionalProperties, enum, properties, required |
| `AssignRequest` | 12476 | 0 | additionalProperties, items, properties, required |
| `AssignResult` | 12528 | 2 | additionalProperties, items, properties, required |
| `VolumeCreate` | 12565 | 0 | additionalProperties, enum, properties, required |
| `VolumePatch` | 12650 | 0 | additionalProperties, anyOf, enum, properties |
| `ArchivePatch` | 12849 | 0 | additionalProperties, anyOf, enum, properties |
| `ArchiveCreate` | 12893 | 1 | additionalProperties, enum, properties, required |
| `ArchiveCreated` | 12971 | 2 | additionalProperties, items, properties, required |
| `ArchiveCheckRequest` | 12990 | 1 | additionalProperties, properties, required |
| `ArchiveCheckResult` | 13016 | 1 | additionalProperties, anyOf, properties, required |
| `DeviceCreate` | 13040 | 6 | additionalProperties, enum, items, properties, required |
| `DevicesCreateRequest` | 13352 | 1 | additionalProperties, items, properties, required |
| `DevicesCreateResult` | 13411 | 3 | additionalProperties, items, properties, required |
| `DevicesUpdateRequest` | 13475 | 1 | additionalProperties, items, properties, required |
| `DevicesUpdateResult` | 13517 | 2 | additionalProperties, items, properties, required |
| `DeviceProbeRequest` | 13556 | 0 | additionalProperties, properties, required |
| `DeviceProbeResult` | 13585 | 0 | additionalProperties, properties, required |
| `ObjectsDeleteRequest` | 13601 | 0 | additionalProperties, items, properties, required |
| `ObjectsDeleteResult` | 13639 | 1 | additionalProperties, items, properties, required |
| `RuleWrite` | 13676 | 3 | additionalProperties, anyOf, enum, items, properties, required |
| `SettingsPatch` | 13873 | 0 | additionalProperties, enum, items, properties, required |
| `AccessCellEntry` | 13929 | 0 | additionalProperties, properties, required |
| `AccessHistoryWrite` | 13980 | 0 | additionalProperties, items, properties, required |
| `AccessCellWrite` | 14012 | 0 | additionalProperties, properties, required |
| `AccessApplyRequest` | 14048 | 3 | additionalProperties, items, properties, required |
| `AccessApplyResult` | 14093 | 2 | additionalProperties, anyOf, items, properties, required |
| `CatalogSyncRequest` | 14153 | 0 | additionalProperties, properties, required |
| `RuleTarget` | 14170 | 0 | additionalProperties, enum, items, properties, required |
| `RuleCondition` | 14229 | 1 | additionalProperties, anyOf, enum, items, properties, required |
| `RuleWait` | 14277 | 0 | additionalProperties, enum, properties, required |
| `RuleWaitEvent` | 14299 | 3 | additionalProperties, enum, items, properties, required |
| `RuleAsk` | 14339 | 2 | additionalProperties, default, enum, items, properties, required |
| `RuleEscalate` | 14396 | 0 | additionalProperties, enum, items, properties, required |
| `RuleStep` | 14457 | 5 | anyOf |
| `RuleContent` | 14477 | 3 | additionalProperties, anyOf, enum, items, properties, required |
| `RuleMute` | 14654 | 0 | additionalProperties, properties, required |
| `RuleCreate` | 14680 | 3 | additionalProperties, anyOf, enum, items, properties, required |
| `RuleMessage` | 14857 | 0 | additionalProperties, properties, required |
| `RuleVersion` | 14875 | 2 | additionalProperties, anyOf, properties, required |
| `RulesUpdateRequest` | 14923 | 0 | additionalProperties, anyOf, enum, items, properties, required |
| `RulesUpdateResult` | 15018 | 2 | additionalProperties, items, properties, required |
| `RulesReorderRequest` | 15054 | 0 | additionalProperties, items, properties, required |
| `RuleRunRequest` | 15091 | 0 | additionalProperties, properties, required |
| `RuleTestRequest` | 15104 | 1 | additionalProperties, items, properties, required |
| `RuleRetryRequest` | 15179 | 0 | additionalProperties, properties, required |
| `Schedule` | 15192 | 0 | additionalProperties, anyOf, enum, items, properties, required |
| `ScheduleWrite` | 15452 | 0 | additionalProperties, anyOf, enum, items, properties, required |
| `DayGroup` | 15696 | 0 | additionalProperties, enum, items, properties, required |
| `DayGroupWrite` | 15768 | 0 | additionalProperties, enum, items, properties, required |
| `ObjectMode` | 15828 | 0 | additionalProperties, enum, properties, required |
| `Modes` | 15872 | 1 | additionalProperties, items, properties, required |
| `ModesWrite` | 15899 | 1 | additionalProperties, items, properties, required |
| `ModeCurrent` | 15920 | 0 | additionalProperties, anyOf, properties, required |
| `ModeCurrentWrite` | 15959 | 0 | additionalProperties, properties, required |
| `MaintenanceWindow` | 15984 | 0 | additionalProperties, items, properties, required |
| `MaintenanceWindowWrite` | 16029 | 0 | additionalProperties, items, properties, required |
| `MaintenanceWindowCreate` | 16062 | 1 | additionalProperties, items, properties, required |
| `MaintenanceWindowCreated` | 16095 | 2 | additionalProperties, properties, required |
| `AssistTurnRequest` | 16111 | 1 | additionalProperties, enum, items, properties, required |
| `AssistChange` | 16148 | 0 | additionalProperties, properties, required |
| `AssistPlanItem` | 16172 | 2 | additionalProperties, items, properties, required |
| `AssistEvent` | 16207 | 3 | additionalProperties, enum, items, properties, required |
| `DeviceStream` | 16271 | 0 | additionalProperties, items, properties, required |
| `StreamCreate` | 16321 | 0 | additionalProperties, properties, required |
| `StreamPatch` | 16342 | 0 | additionalProperties, properties |
| `LiveRequest` | 16360 | 0 | additionalProperties, properties, required |
| `LiveResult` | 16379 | 0 | additionalProperties, properties, required |
| `DetectorOption` | 16401 | 0 | additionalProperties, enum, items, properties, required |
| `DetectorZone` | 16447 | 0 | additionalProperties, enum, items, properties, required |
| `DevicePreset` | 16479 | 0 | additionalProperties, properties, required |
| `PresetWrite` | 16497 | 0 | additionalProperties, properties |
| `PtzMove` | 16508 | 0 | additionalProperties, properties, required |
| `PtzLease` | 16544 | 0 | additionalProperties, properties, required |
| `UnitProperty` | 16557 | 0 | additionalProperties, default, items, properties, required |
| `UnitOption` | 16579 | 2 | additionalProperties, items, properties, required |
| `StreamAccount` | 16621 | 0 | additionalProperties, properties, required |
| `StreamAccountCreate` | 16647 | 0 | additionalProperties, properties, required |
| `StreamAccountPatch` | 16659 | 0 | additionalProperties, properties, required |
| `StreamAccountSecret` | 16671 | 0 | additionalProperties, properties, required |
| `ArchiveKind` | 16688 | 1 | additionalProperties, enum, items, properties, required |
| `ArchiveWatch` | 16770 | 1 | additionalProperties, anyOf, enum, items, properties, required |
| `ArchiveWatchCreate` | 16899 | 1 | additionalProperties, anyOf, enum, items, properties, required |
| `ArchiveWatchPatch` | 16991 | 1 | additionalProperties, anyOf, enum, items, properties |
| `ArchiveScanResult` | 17072 | 0 | additionalProperties, enum, items, properties, required |
| `ArchiveScan` | 17116 | 2 | additionalProperties, anyOf, enum, items, properties, required |
| `ArchiveScanCreate` | 17214 | 1 | additionalProperties, anyOf, items, properties, required |
| `AccessUserWrite` | 17278 | 0 | additionalProperties, items, properties, required, writeOnly |
| `StreamGrant` | 17386 | 0 | additionalProperties, items, properties, required |
| `RuleStatus` | 17423 | 0 | additionalProperties, enum, properties, required |
| `RulePrompt` | 17453 | 0 | additionalProperties, enum, properties, required |
| `RulePromptAnswer` | 17528 | 0 | additionalProperties, enum, properties, required |
| `AssistRuleEdit` | 17546 | 0 | additionalProperties, enum, oneOf, properties, required |
| `DeviceRow` | 17621 | 1 | additionalProperties, properties, required |
| `TreeNode` | 17697 | 1 | additionalProperties, enum, properties, required |
| `TreePath` | 17742 | 1 | additionalProperties, items, properties, required |
| `TreePathStep` | 17765 | 0 | additionalProperties, enum, properties, required |
| `FolderDevicesRequest` | 17794 | 0 | additionalProperties, items, properties, required |
| `RoleRow` | 17819 | 1 | additionalProperties, enum, items, properties, required |
| `RoleObject` | 17925 | 0 | additionalProperties, properties, required |
| `AccessChange` | 17942 | 6 | additionalProperties, anyOf, enum, properties, required |
| `RoleObjectWrite` | 18000 | 0 | additionalProperties, properties, required |
| `StreamGrantsWrite` | 18019 | 1 | additionalProperties, items, properties, required |
| `StreamWatch` | 18034 | 0 | additionalProperties, items, properties, required |
| `ScenarioWhen` | 18049 | 0 | additionalProperties, properties, required |
| `ScenarioThen` | 18067 | 0 | additionalProperties, enum, properties, required |
| `Scenario` | 18104 | 2 | additionalProperties, properties, required, then |
| `ScenarioDoc` | 18136 | 1 | additionalProperties, items, properties, required |
| `ScenarioDocWrite` | 18157 | 1 | additionalProperties, items, properties, required |
| `ScenarioStatus` | 18172 | 0 | additionalProperties, enum, properties, required |
| `RelayMember` | 18241 | 0 | additionalProperties, properties, required |
| `Relay` | 18253 | 0 | additionalProperties, items, properties, required |
| `RecordingTargetRequest` | 18273 | 0 | additionalProperties, properties, required |
| `AssistWorld` | 18295 | 8 | additionalProperties, items, properties, required |

## Контроль полноты

Скрипт завершается ошибкой, если состав отличается от 127 продуктовых операций, 4 операций test-support и 168 схем. Полный машинный реестр, тела операций, ответы, параметры, заголовки и исходные схемы находятся в `openapi-inventory.json`.
