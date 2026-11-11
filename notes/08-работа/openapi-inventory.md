# Программный инвентарь OpenAPI

Источник: `/home/roman/Work/consolem/api/openapi.json`. SHA-256: `b1ea4293ee9d5d7562590d852609c55a8029e799faeffffed81d7651c5310391`.

Найдено **122 продуктовых операций**, **5 операций test-support** и **187 схем**. Связи схем включают транзитивные `$ref`; признаки вложенных структур собраны рекурсивно.

## Операции

| operationId | Метод и путь | Строка | Теги | Схемы, включая вложенные |
|---|---|---:|---|---:|
| `getMe` | `GET /me` | 93 | session | 1 |
| `getExportGrant` | `GET /me/export` | 120 | export | 1 |
| `getReference` | `GET /reference` | 162 | reference | 6 |
| `listOperations` | `GET /operations` | 190 | operations | 3 |
| `createOperation` | `POST /operations` | 254 | operations | 7 |
| `getOperation` | `GET /operations/{operationId}` | 317 | operations | 3 |
| `pauseOperation` | `POST /operations/{operationId}/pause` | 358 | operations | 3 |
| `resumeOperation` | `POST /operations/{operationId}/resume` | 404 | operations | 3 |
| `cancelOperation` | `POST /operations/{operationId}/cancel` | 450 | operations | 3 |
| `retryFailedOperation` | `POST /operations/{operationId}/retry-failed` | 495 | operations | 3 |
| `revertOperation` | `POST /operations/{operationId}/revert` | 540 | operations | 3 |
| `redoOperation` | `POST /operations/{operationId}/redo` | 585 | operations | 3 |
| `getDiscovery` | `GET /domains/{domainId}/discovery` | 630 | discovery | 2 |
| `startDiscovery` | `POST /domains/{domainId}/discovery` | 690 | discovery | 2 |
| `stopDiscovery` | `DELETE /domains/{domainId}/discovery` | 733 | discovery | 2 |
| `listRules` | `GET /rules` | 775 | automation | 15 |
| `createRule` | `POST /rules` | 812 | automation | 16 |
| `getRule` | `GET /rules/{ruleId}` | 861 | automation | 15 |
| `putRule` | `PUT /rules/{ruleId}` | 905 | automation | 16 |
| `listRuleFires` | `GET /rules/{ruleId}/fires` | 983 | automation | 4 |
| `updateRules` | `POST /rules/update` | 1066 | automation | 18 |
| `reorderRules` | `POST /rules/reorder` | 1107 | automation | 16 |
| `testRule` | `POST /rules/test` | 1165 | automation | 16 |
| `runRule` | `POST /rules/{ruleId}/run` | 1209 | automation | 5 |
| `listRuleVersions` | `GET /rules/{ruleId}/versions` | 1264 | automation | 15 |
| `retryRuleFire` | `POST /rules/{ruleId}/fires/{fireId}/retry` | 1317 | automation | 5 |
| `listSchedules` | `GET /schedules` | 1381 | automation | 1 |
| `createSchedule` | `POST /schedules` | 1418 | automation | 2 |
| `getSchedule` | `GET /schedules/{scheduleId}` | 1463 | automation | 1 |
| `putSchedule` | `PUT /schedules/{scheduleId}` | 1507 | automation | 2 |
| `deleteSchedule` | `DELETE /schedules/{scheduleId}` | 1582 | automation | 0 |
| `listDayGroups` | `GET /day-groups` | 1635 | automation | 1 |
| `createDayGroup` | `POST /day-groups` | 1672 | automation | 2 |
| `getDayGroup` | `GET /day-groups/{dayGroupId}` | 1717 | automation | 1 |
| `putDayGroup` | `PUT /day-groups/{dayGroupId}` | 1761 | automation | 2 |
| `deleteDayGroup` | `DELETE /day-groups/{dayGroupId}` | 1836 | automation | 0 |
| `getModes` | `GET /modes` | 1889 | automation | 2 |
| `putModes` | `PUT /modes` | 1919 | automation | 3 |
| `getModeCurrent` | `GET /modes/current` | 1985 | automation | 1 |
| `setModeCurrent` | `POST /modes/current` | 2010 | automation | 2 |
| `listMaintenanceWindows` | `GET /maintenance-windows` | 2054 | automation | 1 |
| `createMaintenanceWindow` | `POST /maintenance-windows` | 2093 | automation | 5 |
| `getMaintenanceWindow` | `GET /maintenance-windows/{windowId}` | 2135 | automation | 1 |
| `putMaintenanceWindow` | `PUT /maintenance-windows/{windowId}` | 2181 | automation | 2 |
| `deleteMaintenanceWindow` | `DELETE /maintenance-windows/{windowId}` | 2258 | automation | 0 |
| `getAccess` | `GET /access` | 2312 | access | 6 |
| `getSettings` | `GET /settings` | 2344 | settings | 1 |
| `patchSettings` | `PATCH /settings` | 2374 | settings | 2 |
| `listLicenses` | `GET /licenses` | 2436 | settings | 1 |
| `listJournal` | `GET /journal` | 2475 | journal | 1 |
| `assistTurn` | `POST /assist/turns` | 2602 | assist | 54 |
| `stream` | `GET /stream` | 2643 | stream | 1 |
| `testReset` | `POST /test/reset` | 2695 | test-support | 2 |
| `testClock` | `POST /test/clock` | 2736 | test-support | 2 |
| `testEvent` | `POST /test/events` | 2777 | test-support | 3 |
| `deleteObjects` | `POST /objects/delete` | 2821 | hardware | 3 |
| `applyAccess` | `POST /access/apply` | 2862 | access | 16 |
| `syncCatalog` | `POST /access/catalogs/{catalogId}/sync` | 2920 | access | 3 |
| `listStreamAccounts` | `GET /stream-accounts` | 2975 | access | 1 |
| `createStreamAccount` | `POST /stream-accounts` | 3012 | access | 2 |
| `patchStreamAccount` | `PATCH /stream-accounts/{name}` | 3056 | access | 2 |
| `deleteStreamAccount` | `DELETE /stream-accounts/{name}` | 3107 | access | 0 |
| `resetStreamAccountPassword` | `POST /stream-accounts/{name}/password` | 3140 | access | 1 |
| `listArchiveWatches` | `GET /archive-watches` | 3181 | storage | 2 |
| `createArchiveWatch` | `POST /archive-watches` | 3260 | storage | 3 |
| `patchArchiveWatch` | `PATCH /archive-watches/{id}` | 3306 | storage | 3 |
| `deleteArchiveWatch` | `DELETE /archive-watches/{id}` | 3382 | storage | 0 |
| `listArchiveScans` | `GET /archive-scans` | 3435 | storage | 3 |
| `createArchiveScan` | `POST /archive-scans` | 3514 | storage | 4 |
| `deleteArchiveScan` | `DELETE /archive-scans/{id}` | 3560 | storage | 0 |
| `listRulePrompts` | `GET /rule-prompts` | 3598 | automation | 1 |
| `answerRulePrompt` | `POST /rule-prompts/{promptId}/answer` | 3638 | automation | 1 |
| `getTreeChildren` | `GET /tree/children` | 3692 | hardware | 2 |
| `getTreePaths` | `GET /tree/paths` | 3795 | hardware | 2 |
| `listAccessUsers` | `GET /access/users` | 3864 | access | 1 |
| `listAccessGroups` | `GET /access/groups` | 3947 | access | 1 |
| `listAccessHistory` | `GET /access/history` | 4030 | access | 1 |
| `listAccessCellHistory` | `GET /access/cell-history` | 4113 | access | 1 |
| `listRoleObjects` | `GET /access/roles/{roleId}/objects` | 4196 | access | 1 |
| `putStreamWatch` | `PUT /stream/{clientId}/watch` | 4288 | stream | 1 |
| `getScenarios` | `GET /domains/{domainId}/scenarios` | 4336 | automation | 4 |
| `putScenarios` | `PUT /domains/{domainId}/scenarios` | 4381 | automation | 5 |
| `getScenariosStatus` | `GET /domains/{domainId}/scenarios/status` | 4462 | automation | 1 |
| `listRelays` | `GET /domains/{domainId}/relays` | 4516 | hardware | 1 |
| `getRelay` | `GET /domains/{domainId}/relays/{name}` | 4569 | hardware | 1 |
| `testStreamElsewhere` | `POST /test/stream-elsewhere` | 4618 | test-support | 0 |
| `deleteHold` | `DELETE /holds/{holdId}` | 4633 | hardware | 0 |
| `verifyHold` | `POST /holds/{holdId}/verify` | 4673 | hardware | 1 |
| `listKinds` | `GET /kinds` | 4720 | units | 9 |
| `getKind` | `GET /kinds/{kind}` | 4772 | units | 7 |
| `runKindAction` | `POST /kinds/{kind}/actions/{action}` | 4818 | units | 2 |
| `listUnits` | `GET /units` | 4884 | units | 5 |
| `createUnits` | `POST /units` | 5089 | units | 10 |
| `getUnit` | `GET /units/{uid}` | 5130 | units | 5 |
| `patchUnit` | `PATCH /units/{uid}` | 5174 | units | 6 |
| `deleteUnit` | `DELETE /units/{uid}` | 5250 | units | 0 |
| `moveUnit` | `POST /units/{uid}/move` | 5315 | units | 6 |
| `runUnitAction` | `POST /units/{uid}/actions/{action}` | 5393 | units | 10 |
| `startUnitLive` | `POST /units/{uid}/live` | 5472 | hardware | 2 |
| `moveUnitLive` | `PUT /units/{uid}/live` | 5531 | hardware | 1 |
| `startUnitTalk` | `POST /units/{uid}/talk` | 5585 | hardware | 1 |
| `getUnitTimeline` | `GET /units/{uid}/timeline` | 5639 | hardware | 3 |
| `getUnitPlayback` | `GET /units/{uid}/playback` | 5724 | hardware | 1 |
| `listUnitHolds` | `GET /units/{uid}/holds` | 5788 | hardware | 3 |
| `createUnitHold` | `POST /units/{uid}/holds` | 5848 | hardware | 3 |
| `listUnitBookmarks` | `GET /units/{uid}/bookmarks` | 5919 | hardware | 2 |
| `createUnitBookmark` | `POST /units/{uid}/bookmarks` | 6005 | hardware | 2 |
| `fetchUnitArchive` | `POST /units/{uid}/archive-fetch` | 6066 | hardware | 2 |
| `putUnitPtz` | `PUT /units/{uid}/ptz` | 6127 | hardware | 2 |
| `deleteUnitPtz` | `DELETE /units/{uid}/ptz` | 6183 | hardware | 0 |
| `putUnitPreset` | `PUT /units/{uid}/presets/{n}` | 6218 | hardware | 6 |
| `deleteUnitPreset` | `DELETE /units/{uid}/presets/{n}` | 6288 | hardware | 5 |
| `putUnitRecordingTarget` | `PUT /units/{uid}/recording-target` | 6350 | hardware | 6 |
| `getUnitRecordingDays` | `GET /units/{uid}/recording-days` | 6408 | export | 2 |
| `listUnitPosRaw` | `GET /units/{uid}/pos/raw` | 6471 | units | 2 |
| `checkExport` | `POST /exports/check` | 6528 | export | 10 |
| `listExports` | `GET /exports` | 6569 | export | 10 |
| `createExport` | `POST /exports` | 6637 | export | 9 |
| `getExport` | `GET /exports/{exportId}` | 6695 | export | 9 |
| `deleteExport` | `DELETE /exports/{exportId}` | 6737 | export | 0 |
| `cancelExport` | `POST /exports/{exportId}/cancel` | 6775 | export | 9 |
| `retryExport` | `POST /exports/{exportId}/retry-failed` | 6823 | export | 9 |
| `getExportFileLink` | `POST /exports/{exportId}/files/{fileId}/link` | 6909 | export | 1 |
| `getCreatable` | `GET /units/{uid}/creatable` | 6965 | units | 3 |
| `getUnitSchema` | `GET /units/{uid}/schema` | 7006 | units | 1 |
| `validateUnits` | `POST /units/validate` | 7056 | units | 6 |
| `testPutKind` | `PUT /test/kinds/{kind}` | 7097 | test-support | 7 |

## Схемы

| Схема | Строка | Прямые и вложенные refs | Признаки |
|---|---:|---:|---|
| `Problem` | 7181 | 2 | additionalProperties, items, properties, required |
| `Me` | 7222 | 0 | additionalProperties, properties, required |
| `RecordMode` | 7255 | 0 | enum |
| `RuleTrigger` | 7267 | 1 | additionalProperties, anyOf, enum, items, properties, required |
| `RuleAction` | 7330 | 2 | additionalProperties, anyOf, enum, properties, required |
| `Rule` | 7496 | 5 | additionalProperties, anyOf, enum, items, properties, required |
| `RuleFire` | 7749 | 5 | additionalProperties, anyOf, enum, items, properties, required |
| `DiscoveryCandidate` | 7988 | 0 | additionalProperties, enum, properties, required |
| `Discovery` | 8049 | 1 | additionalProperties, enum, items, properties, required |
| `RoleGlobal` | 8109 | 0 | additionalProperties, enum, items, properties, required |
| `Role` | 8171 | 1 | additionalProperties, enum, items, properties, required |
| `AccessUser` | 8296 | 0 | additionalProperties, items, properties, required |
| `UserGroup` | 8398 | 0 | additionalProperties, enum, items, properties, required |
| `CatalogEntry` | 8495 | 0 | additionalProperties, enum, items, properties, required |
| `Catalog` | 8526 | 1 | additionalProperties, enum, items, properties, required |
| `AccessHistoryEntry` | 8661 | 0 | additionalProperties, items, properties, required |
| `Access` | 8707 | 3 | additionalProperties, items, properties, required |
| `Settings` | 8743 | 0 | additionalProperties, enum, items, properties, required |
| `License` | 8813 | 0 | additionalProperties, enum, properties, required |
| `JournalEvent` | 8837 | 0 | additionalProperties, enum, properties, required |
| `Reference` | 8896 | 4 | additionalProperties, enum, items, properties, required |
| `Feature` | 9446 | 0 | enum |
| `Capabilities` | 9510 | 1 | additionalProperties, items, properties, required |
| `StreamMessage` | 9535 | 0 | additionalProperties, enum, items, properties, required |
| `TestResetRequest` | 9637 | 0 | additionalProperties, enum, properties, required |
| `TestResetResponse` | 9670 | 0 | additionalProperties, properties, required |
| `TestClockRequest` | 9691 | 0 | additionalProperties, properties, required |
| `TestClockResponse` | 9704 | 0 | additionalProperties, items, properties, required |
| `TestEventRequest` | 9738 | 1 | additionalProperties, enum, properties, required |
| `TestEventResponse` | 9908 | 0 | additionalProperties, properties, required |
| `OperationItemRequest` | 9925 | 2 | additionalProperties, enum, items, properties, required |
| `OperationRequest` | 9973 | 1 | additionalProperties, default, items, properties, required |
| `OperationItem` | 10011 | 1 | additionalProperties, anyOf, enum, properties, required |
| `Operation` | 10081 | 1 | additionalProperties, enum, items, properties, required |
| `ProblemCode` | 10186 | 0 | enum |
| `ObjectsDeleteRequest` | 10286 | 0 | additionalProperties, items, properties, required |
| `ObjectsDeleteResult` | 10324 | 1 | additionalProperties, items, properties, required |
| `RuleWrite` | 10361 | 3 | additionalProperties, anyOf, enum, items, properties, required |
| `SettingsPatch` | 10584 | 0 | additionalProperties, enum, items, properties, required |
| `AccessCellEntry` | 10640 | 0 | additionalProperties, properties, required |
| `AccessHistoryWrite` | 10691 | 0 | additionalProperties, items, properties, required |
| `AccessCellWrite` | 10723 | 0 | additionalProperties, properties, required |
| `AccessApplyRequest` | 10759 | 3 | additionalProperties, items, properties, required |
| `AccessApplyResult` | 10804 | 2 | additionalProperties, anyOf, items, properties, required |
| `CatalogSyncRequest` | 10864 | 0 | additionalProperties, properties, required |
| `RuleTarget` | 10881 | 0 | additionalProperties, enum, items, properties, required |
| `RuleCondition` | 10939 | 1 | additionalProperties, anyOf, enum, items, properties, required |
| `RuleWait` | 10988 | 0 | additionalProperties, enum, properties, required |
| `RuleWaitEvent` | 11010 | 3 | additionalProperties, enum, items, properties, required |
| `RuleAsk` | 11050 | 2 | additionalProperties, default, enum, items, properties, required |
| `RuleEscalate` | 11107 | 0 | additionalProperties, enum, items, properties, required |
| `RuleStep` | 11168 | 8 | anyOf |
| `RuleContent` | 11197 | 3 | additionalProperties, anyOf, enum, items, properties, required |
| `RuleMute` | 11400 | 0 | additionalProperties, properties, required |
| `RuleCreate` | 11426 | 3 | additionalProperties, anyOf, enum, items, properties, required |
| `RuleMessage` | 11629 | 0 | additionalProperties, properties, required |
| `RuleVersion` | 11647 | 2 | additionalProperties, anyOf, properties, required |
| `RulesUpdateRequest` | 11695 | 0 | additionalProperties, anyOf, enum, items, properties, required |
| `RulesUpdateResult` | 11790 | 2 | additionalProperties, items, properties, required |
| `RulesReorderRequest` | 11826 | 0 | additionalProperties, items, properties, required |
| `RuleRunRequest` | 11863 | 0 | additionalProperties, properties, required |
| `RuleTestRequest` | 11876 | 1 | additionalProperties, enum, items, properties, required |
| `RuleRetryRequest` | 11956 | 0 | additionalProperties, properties, required |
| `Schedule` | 11969 | 0 | additionalProperties, anyOf, enum, items, properties, required |
| `ScheduleWrite` | 12229 | 0 | additionalProperties, anyOf, enum, items, properties, required |
| `DayGroup` | 12473 | 0 | additionalProperties, enum, items, properties, required |
| `DayGroupWrite` | 12545 | 0 | additionalProperties, enum, items, properties, required |
| `ObjectMode` | 12605 | 0 | additionalProperties, enum, items, properties, required |
| `Modes` | 12678 | 1 | additionalProperties, items, properties, required |
| `ModesWrite` | 12709 | 1 | additionalProperties, items, properties, required |
| `ModeCurrent` | 12734 | 0 | additionalProperties, anyOf, enum, properties, required |
| `ModeCurrentWrite` | 12801 | 0 | additionalProperties, properties, required |
| `MaintenanceWindow` | 12826 | 0 | additionalProperties, items, properties, required |
| `MaintenanceWindowWrite` | 12872 | 0 | additionalProperties, items, properties, required |
| `MaintenanceWindowCreate` | 12907 | 1 | additionalProperties, items, properties, required |
| `MaintenanceWindowCreated` | 12941 | 2 | additionalProperties, properties, required |
| `AssistTurnRequest` | 12959 | 1 | additionalProperties, items, properties, required |
| `AssistChange` | 12988 | 0 | additionalProperties, properties, required |
| `AssistPlanItem` | 13012 | 2 | additionalProperties, items, properties, required |
| `AssistEvent` | 13048 | 6 | additionalProperties, enum, items, properties, required |
| `AssistLearnLink` | 13160 | 0 | additionalProperties, properties, required |
| `LiveRequest` | 13187 | 0 | additionalProperties, enum, properties, required |
| `LiveResult` | 13222 | 0 | additionalProperties, properties, required |
| `DetectorZone` | 13250 | 0 | additionalProperties, enum, items, properties, required |
| `PresetWrite` | 13282 | 0 | additionalProperties, properties |
| `PtzMove` | 13293 | 0 | additionalProperties, properties, required |
| `PtzLease` | 13329 | 0 | additionalProperties, properties, required |
| `StreamAccount` | 13342 | 0 | additionalProperties, properties, required |
| `StreamAccountCreate` | 13368 | 0 | additionalProperties, properties, required |
| `StreamAccountPatch` | 13380 | 0 | additionalProperties, properties, required |
| `StreamAccountSecret` | 13392 | 0 | additionalProperties, properties, required |
| `ArchiveWatch` | 13409 | 1 | additionalProperties, anyOf, enum, items, properties, required |
| `ArchiveWatchCreate` | 13538 | 1 | additionalProperties, anyOf, enum, items, properties, required |
| `ArchiveWatchPatch` | 13630 | 1 | additionalProperties, anyOf, enum, items, properties |
| `ArchiveScanResult` | 13711 | 0 | additionalProperties, enum, items, properties, required |
| `ArchiveScan` | 13755 | 2 | additionalProperties, anyOf, enum, items, properties, required |
| `ArchiveScanCreate` | 13853 | 1 | additionalProperties, anyOf, items, properties, required |
| `AccessUserWrite` | 13917 | 0 | additionalProperties, items, properties, required, writeOnly |
| `StreamGrant` | 14025 | 0 | additionalProperties, items, properties, required |
| `RuleStatus` | 14062 | 0 | additionalProperties, enum, properties, required |
| `RulePrompt` | 14111 | 0 | additionalProperties, enum, properties, required |
| `RulePromptAnswer` | 14186 | 0 | additionalProperties, enum, properties, required |
| `AssistFoundFilter` | 14204 | 0 | additionalProperties, enum, items, properties |
| `AssistRuleEdit` | 14268 | 0 | additionalProperties, enum, oneOf, properties, required |
| `TreeNode` | 14343 | 1 | additionalProperties, items, properties, required |
| `TreePath` | 14389 | 1 | additionalProperties, items, properties, required |
| `TreePathStep` | 14412 | 0 | additionalProperties, properties, required |
| `RoleRow` | 14433 | 1 | additionalProperties, enum, items, properties, required |
| `RoleObject` | 14549 | 0 | additionalProperties, properties, required |
| `AccessChange` | 14566 | 6 | additionalProperties, anyOf, enum, properties, required |
| `RoleObjectWrite` | 14624 | 0 | additionalProperties, properties, required |
| `StreamGrantsWrite` | 14643 | 1 | additionalProperties, items, properties, required |
| `StreamWatch` | 14658 | 0 | additionalProperties, items, properties, required |
| `ScenarioWhen` | 14673 | 0 | additionalProperties, properties, required |
| `ScenarioThen` | 14691 | 0 | additionalProperties, enum, properties, required |
| `Scenario` | 14728 | 2 | additionalProperties, properties, required, then |
| `ScenarioDoc` | 14760 | 1 | additionalProperties, items, properties, required |
| `ScenarioDocWrite` | 14781 | 1 | additionalProperties, items, properties, required |
| `ScenarioStatus` | 14796 | 0 | additionalProperties, enum, properties, required |
| `RelayMember` | 14865 | 0 | additionalProperties, properties, required |
| `Relay` | 14877 | 0 | additionalProperties, items, properties, required |
| `RecordingTargetRequest` | 14897 | 0 | additionalProperties, items, properties, required |
| `AssistWorld` | 14923 | 9 | additionalProperties, items, properties, required |
| `LiveMove` | 15011 | 0 | additionalProperties, enum, properties, required |
| `TalkResult` | 15032 | 0 | additionalProperties, properties, required |
| `TimelineSpan` | 15058 | 0 | additionalProperties, enum, properties, required |
| `TimelineUnavailable` | 15121 | 0 | additionalProperties, enum, properties, required |
| `TimelinePage` | 15153 | 2 | additionalProperties, items, properties, required |
| `PlaybackResult` | 15179 | 0 | additionalProperties, properties, required |
| `HoldState` | 15212 | 0 | additionalProperties, properties, required |
| `Hold` | 15232 | 1 | additionalProperties, items, properties, required |
| `HoldCreate` | 15294 | 0 | additionalProperties, items, properties, required |
| `HoldPage` | 15322 | 1 | additionalProperties, items, properties, required |
| `HoldVerifyResult` | 15340 | 0 | additionalProperties, enum, items, properties, required |
| `Bookmark` | 15382 | 0 | additionalProperties, enum, properties, required |
| `BookmarkCreate` | 15435 | 0 | additionalProperties, enum, properties, required |
| `BookmarkPage` | 15468 | 1 | additionalProperties, items, properties, required |
| `ExportArea` | 15486 | 0 | additionalProperties, properties, required |
| `ExportCamera` | 15519 | 1 | additionalProperties, properties, required |
| `ExportPeriod` | 15539 | 0 | additionalProperties, properties, required |
| `ExportQuality` | 15558 | 0 | additionalProperties, properties |
| `ExportTitles` | 15591 | 0 | additionalProperties, enum, items, properties, required |
| `ExportCreate` | 15667 | 4 | additionalProperties, enum, items, properties, required, writeOnly |
| `AssistExport` | 15840 | 4 | additionalProperties, enum, items, properties, required |
| `ExportCheck` | 15986 | 1 | additionalProperties, items, properties, required |
| `ExportPart` | 16071 | 0 | additionalProperties, enum, properties, required |
| `ExportFile` | 16144 | 0 | additionalProperties, properties, required |
| `Export` | 16182 | 3 | additionalProperties, enum, items, properties, required |
| `ExportPage` | 16304 | 1 | additionalProperties, items, properties, required |
| `ExportFileLink` | 16322 | 0 | additionalProperties, properties, required |
| `ExportGrant` | 16340 | 0 | additionalProperties, items, properties, required |
| `RecordingDays` | 16410 | 1 | additionalProperties, items, properties, required |
| `ExportReference` | 16448 | 0 | additionalProperties, enum, items, properties, required |
| `ArchiveFetchRequest` | 16696 | 0 | additionalProperties, properties, required |
| `ArchiveFetchResult` | 16723 | 0 | additionalProperties, items, properties, required |
| `Text` | 16768 | 0 | additionalProperties, properties, required |
| `JsonSchema` | 16790 | 0 | additionalProperties, properties |
| `AccessClass` | 16796 | 4 | additionalProperties, items, properties, required |
| `ActionDescriptor` | 16863 | 6 | additionalProperties, default, enum, items, properties, required |
| `EventDescriptor` | 16944 | 3 | additionalProperties, default, enum, properties, required |
| `Profile` | 16992 | 1 | additionalProperties, items, properties, required |
| `UnitKind` | 17031 | 8 | additionalProperties, enum, items, properties, required |
| `UnitCondition` | 17294 | 0 | additionalProperties, enum, properties, required |
| `UnitStatus` | 17329 | 2 | additionalProperties, enum, items, properties |
| `Unit` | 17378 | 1 | additionalProperties, enum, items, properties, required |
| `UnitCreate` | 17496 | 1 | additionalProperties, items, properties, required |
| `UnitPatch` | 17546 | 0 | additionalProperties, items, properties |
| `UnitsCreateRequest` | 17568 | 1 | additionalProperties, items, properties, required |
| `UnitsCreateResult` | 17588 | 3 | additionalProperties, items, properties, required |
| `Creatable` | 17655 | 2 | additionalProperties, items, properties, required |
| `UnitActionRequest` | 17696 | 0 | additionalProperties, properties |
| `UnitActionResult` | 17711 | 1 | additionalProperties, properties, required |
| `UnitMoveRequest` | 17729 | 0 | additionalProperties, properties, required |
| `UnitsValidateRequest` | 17750 | 2 | additionalProperties, anyOf, items, properties, required |
| `UnitsValidateResult` | 17792 | 1 | additionalProperties, items, properties, required |
| `ProblemError` | 17826 | 1 | additionalProperties, properties, required |
| `KindsList` | 17848 | 2 | additionalProperties, items, properties, required |
| `UnitBrief` | 17869 | 0 | additionalProperties, enum, properties, required |
| `Right` | 17948 | 0 | additionalProperties, properties, required |
| `KindActionResult` | 17966 | 0 | additionalProperties, properties, required |
| `RuleCheck` | 17982 | 3 | additionalProperties, anyOf, enum, items, properties, required |
| `RuleAfter` | 18041 | 0 | additionalProperties, enum, properties, required |
| `RuleAbort` | 18064 | 0 | additionalProperties, enum, properties, required |
| `PosRawLines` | 18080 | 1 | additionalProperties, items, properties, required |
| `PosRawLine` | 18096 | 0 | additionalProperties, properties, required |
| `EdgeReplicationStatus` | 18115 | 2 | additionalProperties, enum, items, properties, required |
| `EdgeReplicationGap` | 18230 | 0 | additionalProperties, enum, properties, required |

## Контроль полноты

Скрипт завершается ошибкой, если состав отличается от 122 продуктовых операций, 5 операций test-support и 187 схем. Полный машинный реестр, тела операций, ответы, параметры, заголовки и исходные схемы находятся в `openapi-inventory.json`.
