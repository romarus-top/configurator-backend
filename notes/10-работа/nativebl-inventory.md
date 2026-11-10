# Инвентарь NativeBL

Разобрано 125 proto-файлов: 431 RPC, 1295 сообщений и 100 перечислений. Парсер сохраняет точные имена запросов, ответов, признаки потоков и исходные строки.

| RPC | Запрос | Ответ | Источник |
|---|---|---|---|
| `axxonsoft.bl.acfa.AcfaService.ListUnitsActions` | `ListUnitsActionsRequest` | `stream ListUnitsActionsResponse` | `acfa/AcfaService.proto:370` |
| `axxonsoft.bl.acfa.AcfaService.ListUnitsVisualizations` | `ListUnitsVisualizationsRequest` | `stream ListUnitsVisualizationsResponse` | `acfa/AcfaService.proto:372` |
| `axxonsoft.bl.acfa.AcfaService.ListUnitsEvents` | `ListUnitsEventsRequest` | `stream ListUnitsEventsResponse` | `acfa/AcfaService.proto:374` |
| `axxonsoft.bl.acfa.AcfaService.ListUnitsStates` | `ListUnitsStatesRequest` | `stream ListUnitsStatesResponse` | `acfa/AcfaService.proto:376` |
| `axxonsoft.bl.acfa.AcfaService.ListUnitTypes` | `ListUnitTypesRequest` | `ListUnitTypesResponse` | `acfa/AcfaService.proto:378` |
| `axxonsoft.bl.acfa.AcfaService.PerformAction` | `PerformActionRequest` | `PerformActionResponse` | `acfa/AcfaService.proto:380` |
| `axxonsoft.bl.acfa.AcfaService.DownloadData` | `DownloadDataRequest` | `stream DownloadDataResponse` | `acfa/AcfaService.proto:382` |
| `axxonsoft.bl.archive.ArchiveService.GetArchiveTraits` | `GetArchiveTraitsRequest` | `GetArchiveTraitsResponse` | `archive/ArchiveSupport.proto:550` |
| `axxonsoft.bl.archive.ArchiveService.ChangeBookmarks` | `ChangeBookmarksRequest` | `ChangeBookmarksResponse` | `archive/ArchiveSupport.proto:567` |
| `axxonsoft.bl.archive.ArchiveService.GetRecordingInfo` | `RecInfoRequest` | `RecInfoResponse` | `archive/ArchiveSupport.proto:575` |
| `axxonsoft.bl.archive.ArchiveService.CreateReaderEndpoint` | `CreateReaderEndpointRequest` | `CreateReaderEndpointResponse` | `archive/ArchiveSupport.proto:581` |
| `axxonsoft.bl.archive.ArchiveService.GetHistory` | `GetHistoryRequest` | `GetHistoryResponse` | `archive/ArchiveSupport.proto:589` |
| `axxonsoft.bl.archive.ArchiveService.GetHistory2` | `GetHistory2Request` | `GetHistory2Response` | `archive/ArchiveSupport.proto:598` |
| `axxonsoft.bl.archive.ArchiveService.GetHistoryStream` | `GetHistory2Request` | `stream GetHistoryResponse` | `archive/ArchiveSupport.proto:608` |
| `axxonsoft.bl.archive.ArchiveService.GetCalendar` | `GetCalendarRequest` | `GetCalendarResponse` | `archive/ArchiveSupport.proto:615` |
| `axxonsoft.bl.archive.ArchiveService.GetSize` | `GetSizeRequest` | `GetSizeResponse` | `archive/ArchiveSupport.proto:621` |
| `axxonsoft.bl.archive.ArchiveService.Seek` | `SeekRequest` | `SeekResponse` | `archive/ArchiveSupport.proto:627` |
| `axxonsoft.bl.archive.ArchiveService.Fps` | `FpsRequest` | `FpsResponse` | `archive/ArchiveSupport.proto:635` |
| `axxonsoft.bl.archive.ArchiveService.Resize` | `ResizeRequest` | `ResizeResponse` | `archive/ArchiveSupport.proto:642` |
| `axxonsoft.bl.archive.ArchiveService.ClearInterval` | `ClearIntervalRequest` | `ClearIntervalResponse` | `archive/ArchiveSupport.proto:649` |
| `axxonsoft.bl.archive.ArchiveService.GetVolumesState` | `GetVolumesStateRequest` | `GetVolumesStateResponse` | `archive/ArchiveSupport.proto:657` |
| `axxonsoft.bl.archive.ArchiveService.FormatVolumes` | `FormatVolumesRequest` | `FormatVolumesResponse` | `archive/ArchiveSupport.proto:663` |
| `axxonsoft.bl.archive.ArchiveService.GetDiskSpace` | `GetDiskSpaceRequest` | `GetDiskSpaceResponse` | `archive/ArchiveSupport.proto:671` |
| `axxonsoft.bl.archive.ArchiveService.Reindex` | `ReindexRequest` | `ReindexResponse` | `archive/ArchiveSupport.proto:678` |
| `axxonsoft.bl.archive.ArchiveService.CancelReindex` | `CancelReindexRequest` | `CancelReindexResponse` | `archive/ArchiveSupport.proto:685` |
| `axxonsoft.bl.archive.ArchiveVolumeService.ProbeVolume` | `ProbeVolumeRequest` | `ProbeVolumeResponse` | `archive/ArchiveVolumeService.proto:42` |
| `axxonsoft.bl.archive.BackupSourceService.BundleBackup` | `BundleBackupRequest` | `stream BundleBackupResponse` | `archive/BackupSource.proto:82` |
| `axxonsoft.bl.archive.BackupSourceService.MakeBackup` | `MakeBackupRequest` | `MakeBackupResponse` | `archive/BackupSource.proto:83` |
| `axxonsoft.bl.archive.BackupSourceService.CancelBackup` | `CancelBackupRequest` | `CancelBackupResponse` | `archive/BackupSource.proto:84` |
| `axxonsoft.bl.archive.BackupSourceService.IsBackupInProgress` | `IsBackupInProgressRequest` | `IsBackupInProgressResponse` | `archive/BackupSource.proto:85` |
| `axxonsoft.bl.archive.BackupSourceService.GetRestProgress` | `GetRestProgressRequest` | `GetRestProgressResponse` | `archive/BackupSource.proto:86` |
| `axxonsoft.bl.audit.AuditEventInjector.InjectArchiveViewingEvent` | `InjectArchiveViewingEventRequest` | `AuditClientResponse` | `audit/Audit.proto:61` |
| `axxonsoft.bl.audit.AuditEventInjector.InjectCameraViewingEvent` | `InjectCameraViewingEventRequest` | `AuditClientResponse` | `audit/Audit.proto:68` |
| `axxonsoft.bl.audit.AuditEventInjector.InjectNgpJournalExportEvent` | `InjectNgpJournalExportEventRequest` | `AuditClientResponse` | `audit/Audit.proto:75` |
| `axxonsoft.bl.audit.AuditEventInjector.InjectPtzControlEvent` | `InjectPtzControlEventRequest` | `AuditClientResponse` | `audit/Audit.proto:82` |
| `axxonsoft.bl.audit.AuditEventInjector.InjectClientAppOptionEvent` | `InjectClientAppOptionEventRequest` | `AuditClientResponse` | `audit/Audit.proto:90` |
| `axxonsoft.bl.audit.AuditEventInjector.InjectMMExportEvent` | `InjectMMExportEventRequest` | `AuditClientResponse` | `audit/Audit.proto:99` |
| `axxonsoft.bl.audit.AuditEventInjector.InjectLdapSetupEvent` | `InjectLdapSetupEventRequest` | `AuditClientResponse` | `audit/Audit.proto:107` |
| `axxonsoft.bl.auth.AuthenticationService.Authenticate` | `AuthenticateRequest` | `AuthenticateResponse` | `auth/Authentication.proto:237` |
| `axxonsoft.bl.auth.AuthenticationService.Authenticate2` | `AuthenticateRequest` | `AuthenticateResponse` | `auth/Authentication.proto:244` |
| `axxonsoft.bl.auth.AuthenticationService.AuthenticateEx` | `AuthenticateRequest` | `AuthenticateResponseEx` | `auth/Authentication.proto:253` |
| `axxonsoft.bl.auth.AuthenticationService.AuthenticateEx2` | `AuthenticateRequest` | `AuthenticateResponseEx` | `auth/Authentication.proto:261` |
| `axxonsoft.bl.auth.AuthenticationService.ApproveAuthentication` | `ApproveAuthenticationRequest` | `ApproveAuthenticationResponse` | `auth/Authentication.proto:268` |
| `axxonsoft.bl.auth.AuthenticationService.DeclineAuthentication` | `DeclineAuthenticationRequest` | `DeclineAuthenticationResponse` | `auth/Authentication.proto:275` |
| `axxonsoft.bl.auth.AuthenticationService.AuthenticateBySecondFactor` | `AuthenticateBySecondFactorRequest` | `AuthenticateResponseEx` | `auth/Authentication.proto:282` |
| `axxonsoft.bl.auth.AuthenticationService.AuthenticateWithPublicKey` | `AuthenticateTokenRequest` | `AuthenticateResponseEx` | `auth/Authentication.proto:284` |
| `axxonsoft.bl.auth.AuthenticationService.GetSessionInfo` | `GetSessionInfoRequest` | `GetSessionInfoResponse` | `auth/Authentication.proto:286` |
| `axxonsoft.bl.auth.AuthenticationService.RenewSession` | `RenewSessionRequest` | `AuthenticateResponseEx` | `auth/Authentication.proto:312` |
| `axxonsoft.bl.auth.AuthenticationService.RenewSession2` | `RenewSessionRequest` | `AuthenticateResponseEx` | `auth/Authentication.proto:319` |
| `axxonsoft.bl.auth.AuthenticationService.CloseSession` | `CloseSessionRequest` | `CloseSessionResponse` | `auth/Authentication.proto:325` |
| `axxonsoft.bl.bookmarks.BookmarkService.ListBookmarks` | `ListBookmarksRequest` | `ListBookmarksResponse` | `bookmarks/BookmarkService.proto:123` |
| `axxonsoft.bl.bookmarks.BookmarkService.GetBookmark` | `GetBookmarkRequest` | `GetBookmarkResponse` | `bookmarks/BookmarkService.proto:130` |
| `axxonsoft.bl.bookmarks.BookmarkService.CreateBookmark` | `CreateBookmarkRequest` | `CreateBookmarkResponse` | `bookmarks/BookmarkService.proto:137` |
| `axxonsoft.bl.bookmarks.BookmarkService.UpdateBookmark` | `UpdateBookmarkRequest` | `UpdateBookmarkResponse` | `bookmarks/BookmarkService.proto:144` |
| `axxonsoft.bl.bookmarks.BookmarkService.DeleteBookmark` | `DeleteBookmarkRequest` | `DeleteBookmarkResponse` | `bookmarks/BookmarkService.proto:151` |
| `axxonsoft.bl.bookmarks.BookmarkService.SetExportedTime` | `SetExportedTimeRequest` | `SetExportedTimeResponse` | `bookmarks/BookmarkService.proto:158` |
| `axxonsoft.bl.bookmarks.BookmarkService.RenderTrack` | `RenderTrackRequest` | `RenderTrackResponse` | `bookmarks/BookmarkService.proto:165` |
| `axxonsoft.bl.cloud.CloudService.GetBindingConfiguration` | `GetBindingConfigurationRequest` | `GetBindingConfigurationResponse` | `cloud/Cloud.proto:98` |
| `axxonsoft.bl.cloud.CloudService.ChangeBindingConfiguration` | `ChangeBindingConfigurationRequest` | `ChangeBindingConfigurationResponse` | `cloud/Cloud.proto:104` |
| `axxonsoft.bl.cloud.CloudService.Bind` | `BindRequest` | `BindResponse` | `cloud/Cloud.proto:111` |
| `axxonsoft.bl.cloud.CloudService.Unbind` | `UnbindRequest` | `UnbindResponse` | `cloud/Cloud.proto:117` |
| `axxonsoft.bl.config.ConfigurationService.ListUnits` | `ListUnitsRequest` | `ListUnitsResponse` | `config/ConfigurationService.proto:413` |
| `axxonsoft.bl.config.ConfigurationService.ListUnitsStream` | `ListUnitsStreamRequest` | `stream ListUnitsResponse` | `config/ConfigurationService.proto:420` |
| `axxonsoft.bl.config.ConfigurationService.ListUnitsByAccessPoints` | `ListUnitsByAccessPointsRequest` | `ListUnitsResponse` | `config/ConfigurationService.proto:424` |
| `axxonsoft.bl.config.ConfigurationService.ListUnitsByAccessPointsStream` | `ListUnitsByAccessPointsStreamRequest` | `stream ListUnitsResponse` | `config/ConfigurationService.proto:430` |
| `axxonsoft.bl.config.ConfigurationService.ChangeConfig` | `ChangeConfigRequest` | `ChangeConfigResponse` | `config/ConfigurationService.proto:432` |
| `axxonsoft.bl.config.ConfigurationService.ChangeConfigStream` | `ChangeConfigRequest` | `stream ChangeConfigResponse` | `config/ConfigurationService.proto:439` |
| `axxonsoft.bl.config.ConfigurationService.ListTemplates` | `ListTemplatesRequest` | `ListTemplatesResponse` | `config/ConfigurationService.proto:441` |
| `axxonsoft.bl.config.ConfigurationService.ChangeTemplates` | `ChangeTemplatesRequest` | `ChangeTemplatesResponse` | `config/ConfigurationService.proto:447` |
| `axxonsoft.bl.config.ConfigurationService.SetTemplateAssignments` | `SetTemplateAssignmentsRequest` | `SetTemplateAssignmentsResponse` | `config/ConfigurationService.proto:454` |
| `axxonsoft.bl.config.ConfigurationService.BatchGetTemplates` | `BatchGetTemplatesRequest` | `BatchGetTemplatesResponse` | `config/ConfigurationService.proto:461` |
| `axxonsoft.bl.config.ConfigurationService.BatchGetFactories` | `BatchGetFactoriesRequest` | `BatchGetFactoriesResponse` | `config/ConfigurationService.proto:468` |
| `axxonsoft.bl.config.ConfigurationService.ListSimilarUnits` | `ListSimilarUnitsRequest` | `ListSimilarUnitsResponse` | `config/ConfigurationService.proto:477` |
| `axxonsoft.bl.config.DevicesCatalog.ListVendors` | `ListVendorsRequest` | `ListVendorsResponse` | `config/DevicesCatalog.proto:102` |
| `axxonsoft.bl.config.DevicesCatalog.ListVendorsV2` | `ListVendorsRequest` | `stream ListVendorsResponse` | `config/DevicesCatalog.proto:108` |
| `axxonsoft.bl.config.DevicesCatalog.ListDevices` | `ListDevicesRequest` | `ListDevicesResponse` | `config/DevicesCatalog.proto:109` |
| `axxonsoft.bl.config.DevicesCatalog.ListDevicesV2` | `ListDevicesRequest` | `stream ListDevicesResponse` | `config/DevicesCatalog.proto:115` |
| `axxonsoft.bl.config.DevicesCatalog.GetDevice` | `GetDeviceRequest` | `GetDeviceResponse` | `config/DevicesCatalog.proto:116` |
| `axxonsoft.bl.config.DynamicParametersService.AcquireDynamicParameters` | `AcquireDynamicParametersRequest` | `AcquireDynamicParametersResponse` | `config/DynamicParametersService.proto:54` |
| `axxonsoft.bl.config.DynamicParametersService.AcquireDeviceAdditionalData` | `AcquireDeviceAdditionalDataRequest` | `AcquireDeviceAdditionalDataResponse` | `config/DynamicParametersService.proto:60` |
| `axxonsoft.bl.config.FileSystemBrowser.ListDirectory` | `ListDirectoryRequest` | `ListDirectoryResponse` | `config/FileSystemBrowser.proto:140` |
| `axxonsoft.bl.config.FileSystemBrowser.GetFileInfo` | `GetFileInfoRequest` | `GetFileInfoResponse` | `config/FileSystemBrowser.proto:146` |
| `axxonsoft.bl.config.FileSystemBrowser.GetSpace` | `GetSpaceRequest` | `GetSpaceResponse` | `config/FileSystemBrowser.proto:152` |
| `axxonsoft.bl.config.internal.ConfigurationService.ChangeConfig` | `ChangeConfigRequest` | `ChangeConfigResponse` | `config/Internal/ConfigurationService.Ancillary.proto:39` |
| `axxonsoft.bl.config.ServerSettings.GetLogLevel` | `GetLogLevelRequest` | `GetLogLevelResponse` | `config/ServerSettings.proto:56` |
| `axxonsoft.bl.config.ServerSettings.SetLogLevel` | `SetLogLevelRequest` | `SetLogLevelResponse` | `config/ServerSettings.proto:63` |
| `axxonsoft.bl.config.ServerSettings.DropLogs` | `DropLogsRequest` | `DropLogsResponse` | `config/ServerSettings.proto:70` |
| `axxonsoft.bl.config.SharedKVStorageService.ListRecords` | `ListRecordsRequest` | `ListRecordsResponse` | `config/SharedKeyValueStorage.proto:87` |
| `axxonsoft.bl.config.SharedKVStorageService.BatchGetRecords` | `BatchGetRecordsRequest` | `BatchGetRecordsResponse` | `config/SharedKeyValueStorage.proto:88` |
| `axxonsoft.bl.config.SharedKVStorageService.Commit` | `SharedKVCommitRequest` | `SharedKVCommitResponse` | `config/SharedKeyValueStorage.proto:89` |
| `axxonsoft.bl.config.SharedKVStorageService.GetRecordsStream` | `GetRecordsStreamRequest` | `stream GetRecordsStreamResponse` | `config/SharedKeyValueStorage.proto:90` |
| `axxonsoft.bl.detectors.ExternalDetectorService.RaiseOccasionalEvent` | `RaiseOccasionalEventRequest` | `RaiseOccasionalEventResponse` | `detectors/ExternalDetectorService.proto:13` |
| `axxonsoft.bl.detectors.ExternalDetectorService.RaisePeriodicalEvent` | `RaisePeriodicalEventRequest` | `RaisePeriodicalEventResponse` | `detectors/ExternalDetectorService.proto:20` |
| `axxonsoft.bl.discovery.DiscoveryService.Discover` | `google.protobuf.Empty` | `google.protobuf.Empty` | `discovery/Discovery.proto:77` |
| `axxonsoft.bl.discovery.DiscoveryService.DiscoverNode` | `DiscoveryRequest` | `google.protobuf.Empty` | `discovery/Discovery.proto:78` |
| `axxonsoft.bl.discovery.DiscoveryService.GetDiscoveryProgress` | `google.protobuf.Empty` | `stream GetDiscoveryProgressResponse` | `discovery/Discovery.proto:80` |
| `axxonsoft.bl.discovery.DiscoveryService.GetNodeDiscoveryProgress` | `DiscoveryRequest` | `stream GetDiscoveryProgressResponse` | `discovery/Discovery.proto:81` |
| `axxonsoft.bl.discovery.DiscoveryService.Probe` | `ProbeRequest` | `ProbeResponse` | `discovery/Discovery.proto:82` |
| `axxonsoft.bl.domain.DomainService.GetVersion` | `GetVersionRequest` | `GetVersionResponse` | `domain/Domain.proto:1065` |
| `axxonsoft.bl.domain.DomainService.GetHostPlatformInfo` | `GetHostPlatformInfoRequest` | `GetHostPlatformInfoResponse` | `domain/Domain.proto:1066` |
| `axxonsoft.bl.domain.DomainService.GetHostTimeZone` | `GetHostTimeZoneRequest` | `GetHostTimeZoneResponse` | `domain/Domain.proto:1067` |
| `axxonsoft.bl.domain.DomainService.ListCameras` | `ListCamerasRequest` | `stream ListCamerasResponse` | `domain/Domain.proto:1070` |
| `axxonsoft.bl.domain.DomainService.BatchGetCameras` | `BatchGetCamerasRequest` | `stream BatchGetCamerasResponse` | `domain/Domain.proto:1077` |
| `axxonsoft.bl.domain.DomainService.GetCamerasByComponents` | `GetCamerasByComponentsRequest` | `stream GetCamerasByComponentsResponse` | `domain/Domain.proto:1085` |
| `axxonsoft.bl.domain.DomainService.ListArchives` | `ListArchivesRequest` | `stream ListArchivesResponse` | `domain/Domain.proto:1093` |
| `axxonsoft.bl.domain.DomainService.BatchGetArchives` | `BatchGetArchivesRequest` | `stream BatchGetArchivesResponse` | `domain/Domain.proto:1100` |
| `axxonsoft.bl.domain.DomainService.ListControlPanels` | `ListControlPanelsRequest` | `stream ListControlPanelsResponse` | `domain/Domain.proto:1107` |
| `axxonsoft.bl.domain.DomainService.BatchGetControlPanels` | `BatchGetControlPanelsRequest` | `stream BatchGetControlPanelsResponse` | `domain/Domain.proto:1108` |
| `axxonsoft.bl.domain.DomainService.ListCommonDevices` | `ListCommonDevicesRequest` | `stream ListCommonDevicesResponse` | `domain/Domain.proto:1110` |
| `axxonsoft.bl.domain.DomainService.BatchGetCommonDevices` | `BatchGetCommonDevicesRequest` | `stream BatchGetCommonDevicesResponse` | `domain/Domain.proto:1111` |
| `axxonsoft.bl.domain.DomainService.ListComponents` | `ListComponentsRequest` | `stream ListComponentsResponse` | `domain/Domain.proto:1113` |
| `axxonsoft.bl.domain.DomainService.ListGlobalTrackers` | `ListGlobalTrackersRequest` | `stream ListGlobalTrackersResponse` | `domain/Domain.proto:1115` |
| `axxonsoft.bl.domain.DomainService.ListGlobalTrackerCameras` | `ListGlobalTrackerCamerasRequest` | `stream ListGlobalTrackerCamerasResponse` | `domain/Domain.proto:1117` |
| `axxonsoft.bl.domain.DomainService.ListAcfaComponents` | `ListAcfaComponentsRequest` | `stream ListAcfaComponentsResponse` | `domain/Domain.proto:1119` |
| `axxonsoft.bl.domain.DomainService.ListAcfaComponents2` | `ListAcfaComponentsRequest` | `stream ListAcfaComponentsResponse` | `domain/Domain.proto:1123` |
| `axxonsoft.bl.domain.DomainService.ListPluginComponents` | `ListPluginComponentsRequest` | `stream ListPluginComponentsResponse` | `domain/Domain.proto:1125` |
| `axxonsoft.bl.domain.DomainService.BatchGetAcfaComponents` | `BatchGetAcfaComponentsRequest` | `stream BatchGetAcfaComponentsResponse` | `domain/Domain.proto:1127` |
| `axxonsoft.bl.domain.DomainService.ListNodes` | `ListNodesRequest` | `ListNodesResponse` | `domain/Domain.proto:1129` |
| `axxonsoft.bl.domain.DomainService.SearchMaps` | `SearchMapsRequest` | `stream SearchMapsResponse` | `domain/Domain.proto:1136` |
| `axxonsoft.bl.domain.NgpNodeService.ListCameras` | `ListCamerasRequest` | `ListCamerasResponse` | `domain/Domain.proto:1210` |
| `axxonsoft.bl.domain.NgpNodeService.BatchGetCameras` | `BatchGetCamerasRequest` | `BatchGetCamerasResponse` | `domain/Domain.proto:1212` |
| `axxonsoft.bl.domain.NgpNodeService.GetCamerasByComponents` | `GetCamerasByComponentsRequest` | `GetCamerasByComponentsResponse` | `domain/Domain.proto:1214` |
| `axxonsoft.bl.domain.NgpNodeService.ListArchives` | `ListArchivesRequest` | `ListArchivesResponse` | `domain/Domain.proto:1216` |
| `axxonsoft.bl.domain.NgpNodeService.BatchGetArchives` | `BatchGetArchivesRequest` | `BatchGetArchivesResponse` | `domain/Domain.proto:1218` |
| `axxonsoft.bl.domain.NgpNodeService.ListControlPanels` | `ListControlPanelsRequest` | `ListControlPanelsResponse` | `domain/Domain.proto:1220` |
| `axxonsoft.bl.domain.NgpNodeService.BatchGetControlPanels` | `BatchGetControlPanelsRequest` | `BatchGetControlPanelsResponse` | `domain/Domain.proto:1221` |
| `axxonsoft.bl.domain.NgpNodeService.ListCommonDevices` | `ListCommonDevicesRequest` | `ListCommonDevicesResponse` | `domain/Domain.proto:1223` |
| `axxonsoft.bl.domain.NgpNodeService.BatchGetCommonDevices` | `BatchGetCommonDevicesRequest` | `BatchGetCommonDevicesResponse` | `domain/Domain.proto:1224` |
| `axxonsoft.bl.domain.NgpNodeService.ListComponents` | `ListComponentsRequest` | `ListComponentsResponse` | `domain/Domain.proto:1226` |
| `axxonsoft.bl.domain.NgpNodeService.ListGlobalTrackerMaps` | `ListGlobalTrackerMapsRequest` | `ListGlobalTrackerMapsResponse` | `domain/Domain.proto:1228` |
| `axxonsoft.bl.domain.NgpNodeService.ListGlobalTrackers` | `ListGlobalTrackersRequest` | `ListGlobalTrackersResponse` | `domain/Domain.proto:1230` |
| `axxonsoft.bl.domain.NgpNodeService.ListGlobalTrackerCameras` | `ListGlobalTrackerCamerasInternalRequest` | `ListGlobalTrackerCamerasResponse` | `domain/Domain.proto:1232` |
| `axxonsoft.bl.domain.NgpNodeService.GetSelfInfo` | `GetSelfInfoRequest` | `GetSelfInfoResponse` | `domain/Domain.proto:1235` |
| `axxonsoft.bl.domain.NgpNodeService.GetFontList` | `GetFontListRequest` | `GetFontListResponse` | `domain/Domain.proto:1241` |
| `axxonsoft.bl.domain.NgpNodeService.GetFontInfo` | `GetFontInfoRequest` | `GetFontInfoResponse` | `domain/Domain.proto:1247` |
| `axxonsoft.bl.domain.NgpNodeService.ListAcfaComponents` | `ListAcfaComponentsRequest` | `ListAcfaComponentsResponse` | `domain/Domain.proto:1254` |
| `axxonsoft.bl.domain.NgpNodeService.BatchGetAcfaComponents` | `BatchGetAcfaComponentsRequest` | `BatchGetAcfaComponentsResponse` | `domain/Domain.proto:1255` |
| `axxonsoft.bl.domain.NgpNodeService.ListPluginComponents` | `ListPluginComponentsRequest` | `ListPluginComponentsResponse` | `domain/Domain.proto:1257` |
| `axxonsoft.bl.domain.NgpNodeService.SearchMaps` | `SearchMapsRequest` | `SearchMapsResponse` | `domain/Domain.proto:1259` |
| `axxonsoft.bl.domain.DomainManager.EnumerateNodes` | `EnumerateNodesRequest` | `EnumerateNodesResponse` | `domain/DomainManager.proto:11` |
| `axxonsoft.bl.domain.DomainManager.AddNode` | `AddNodeRequest` | `AddNodeResponse` | `domain/DomainManager.proto:17` |
| `axxonsoft.bl.domain.DomainManager.DropNode` | `DropNodeRequest` | `DropNodeResponse` | `domain/DomainManager.proto:24` |
| `axxonsoft.bl.domain.DomainManager.ProclaimDomain` | `ProclaimDomainRequest` | `ProclaimDomainResponse` | `domain/DomainManager.proto:31` |
| `axxonsoft.bl.domain.TextEventSupportService.GetTextEvent` | `GetTextEventRequest` | `GetTextEventResponse` | `domain/TextEventSourceSupport.proto:35` |
| `axxonsoft.bl.events.NodeEventHistoryService.ReadEvents` | `ReadEventsRequest` | `ReadEventsResponse` | `events/EventHistory.Internal.proto:10` |
| `axxonsoft.bl.events.NodeEventHistoryService.ReadCount` | `ReadCountRequest` | `ReadCountResponse` | `events/EventHistory.Internal.proto:11` |
| `axxonsoft.bl.events.NodeEventHistoryService.ReadTextEvents` | `ReadTextEventsRequest` | `ReadTextEventsResponse` | `events/EventHistory.Internal.proto:12` |
| `axxonsoft.bl.events.NodeEventHistoryService.ReadTextCount` | `ReadTextCountRequest` | `ReadTextCountResponse` | `events/EventHistory.Internal.proto:13` |
| `axxonsoft.bl.events.NodeEventHistoryService.ReadAlerts` | `ReadAlertsRequest` | `ReadAlertsResponse` | `events/EventHistory.Internal.proto:14` |
| `axxonsoft.bl.events.NodeEventHistoryService.ReadLprEvents` | `ReadLprEventsRequest` | `ReadLprEventsResponse` | `events/EventHistory.Internal.proto:15` |
| `axxonsoft.bl.events.NodeEventHistoryService.ReadTrafficAnalysisEvents` | `ReadTrafficAnalysisEventsRequest` | `ReadTrafficAnalysisEventsResponse` | `events/EventHistory.Internal.proto:16` |
| `axxonsoft.bl.events.NodeEventHistoryService.ReadBookmarks` | `ReadBookmarksRequest` | `ReadBookmarksResponse` | `events/EventHistory.Internal.proto:17` |
| `axxonsoft.bl.events.NodeEventHistoryService.FindByPrompt` | `FindByPromptRequest` | `FindByPromptResponse` | `events/EventHistory.Internal.proto:19` |
| `axxonsoft.bl.events.NodeEventHistoryService.FindContacts` | `FindContactsRequest` | `FindContactsResponse` | `events/EventHistory.Internal.proto:20` |
| `axxonsoft.bl.events.NodeEventHistoryService.FindSimilarObjects` | `FindSimilarObjectsRequest` | `FindSimilarObjectsResponse` | `events/EventHistory.Internal.proto:21` |
| `axxonsoft.bl.events.NodeEventHistoryService.FindStrangers` | `FindStrangersRequest` | `FindStrangersResponse` | `events/EventHistory.Internal.proto:22` |
| `axxonsoft.bl.events.NodeEventHistoryService.FindStrangersByObjects` | `FindStrangersByObjectsRequest` | `FindStrangersByObjectsResponse` | `events/EventHistory.Internal.proto:23` |
| `axxonsoft.bl.events.EventHistoryService.ReadEvents` | `ReadEventsRequest` | `stream ReadEventsResponse` | `events/EventHistory.proto:513` |
| `axxonsoft.bl.events.EventHistoryService.ReadCount` | `ReadCountRequest` | `stream ReadCountResponse` | `events/EventHistory.proto:520` |
| `axxonsoft.bl.events.EventHistoryService.ReadTextEvents` | `ReadTextEventsRequest` | `stream ReadTextEventsResponse` | `events/EventHistory.proto:521` |
| `axxonsoft.bl.events.EventHistoryService.ReadTextCount` | `ReadTextCountRequest` | `stream ReadTextCountResponse` | `events/EventHistory.proto:522` |
| `axxonsoft.bl.events.EventHistoryService.ReadAlerts` | `ReadAlertsRequest` | `stream ReadAlertsResponse` | `events/EventHistory.proto:523` |
| `axxonsoft.bl.events.EventHistoryService.ReadLprEvents` | `ReadLprEventsRequest` | `stream ReadLprEventsResponse` | `events/EventHistory.proto:524` |
| `axxonsoft.bl.events.EventHistoryService.ReadTrafficAnalysisEvents` | `ReadTrafficAnalysisEventsRequest` | `stream ReadTrafficAnalysisEventsResponse` | `events/EventHistory.proto:525` |
| `axxonsoft.bl.events.EventHistoryService.ReadBookmarks` | `ReadBookmarksRequest` | `stream ReadBookmarksResponse` | `events/EventHistory.proto:531` |
| `axxonsoft.bl.events.EventHistoryService.FindByPrompt` | `FindByPromptRequest` | `stream FindByPromptResponse` | `events/EventHistory.proto:535` |
| `axxonsoft.bl.events.EventHistoryService.FindContacts` | `FindContactsRequest` | `stream FindContactsResponse` | `events/EventHistory.proto:537` |
| `axxonsoft.bl.events.EventHistoryService.FindSimilarObjects` | `FindSimilarObjectsRequest` | `stream FindSimilarObjectsResponse` | `events/EventHistory.proto:539` |
| `axxonsoft.bl.events.EventHistoryService.FindSimilarObjects2` | `FindSimilarObjectsRequest` | `stream FindSimilarObjectsResponse` | `events/EventHistory.proto:543` |
| `axxonsoft.bl.events.EventHistoryService.FindStrangers` | `FindStrangersRequest` | `stream FindStrangersResponse` | `events/EventHistory.proto:545` |
| `axxonsoft.bl.events.EventHistoryService.FindStrangersByObjects` | `FindStrangersByObjectsRequest` | `stream FindStrangersByObjectsResponse` | `events/EventHistory.proto:547` |
| `axxonsoft.bl.events.internal.EventHistoryService.ReadEvents` | `ReadEventsRequest` | `stream ReadEventsResponse` | `events/Internal/EventHistory.Ancillary.proto:32` |
| `axxonsoft.bl.events.internal.EventHistoryService.ReadCount` | `ReadCountRequest` | `stream ReadCountResponse` | `events/Internal/EventHistory.Ancillary.proto:33` |
| `axxonsoft.bl.events.internal.NodeEventHistoryService.ReadEvents` | `ReadEventsRequest` | `ReadEventsResponse` | `events/Internal/EventHistory.Ancillary.proto:38` |
| `axxonsoft.bl.events.internal.NodeEventHistoryService.ReadCount` | `ReadCountRequest` | `ReadCountResponse` | `events/Internal/EventHistory.Ancillary.proto:39` |
| `axxonsoft.bl.events.internal.NodeNotifier.TransformJsonEvents` | `TransformJsonEventsRequest` | `axxonsoft.bl.events.Events` | `events/Internal/Notification.Internal.proto:26` |
| `axxonsoft.bl.events.DomainNotifier.PullEvents` | `PullEventsRequest` | `stream Events` | `events/Notification.proto:180` |
| `axxonsoft.bl.events.DomainNotifier.PullDetailedEvents` | `PullEventsRequest` | `stream Events` | `events/Notification.proto:190` |
| `axxonsoft.bl.events.DomainNotifier.UpdateSubscription` | `UpdateSubscriptionRequest` | `UpdateSubscriptionResponse` | `events/Notification.proto:197` |
| `axxonsoft.bl.events.DomainNotifier.DisconnectEventChannel` | `DisconnectEventChannelRequest` | `DisconnectEventChannelResponse` | `events/Notification.proto:204` |
| `axxonsoft.bl.events.DomainNotifier.PushDiagnosticEvents` | `PushDiagnosticEventsRequest` | `PushDiagnosticEventsResponse` | `events/Notification.proto:211` |
| `axxonsoft.bl.events.NodeNotifier.PullEvents` | `PullEventsRequest` | `stream Events` | `events/Notification.proto:216` |
| `axxonsoft.bl.events.NodeNotifier.PullDetailedEvents` | `PullEventsRequest` | `stream Events` | `events/Notification.proto:223` |
| `axxonsoft.bl.events.NodeNotifier.UpdateSubscription` | `UpdateSubscriptionRequest` | `UpdateSubscriptionResponse` | `events/Notification.proto:230` |
| `axxonsoft.bl.events.NodeNotifier.DisconnectEventChannel` | `DisconnectEventChannelRequest` | `DisconnectEventChannelResponse` | `events/Notification.proto:237` |
| `axxonsoft.bl.events.NodeNotifier.PushDiagnosticEvents` | `PushDiagnosticEventsRequest` | `PushDiagnosticEventsResponse` | `events/Notification.proto:244` |
| `axxonsoft.bl.events.NodeNotifier.Ping` | `PingRequest` | `stream PingResponse` | `events/Notification.proto:247` |
| `axxonsoft.bl.globaltracker.GlobalTrackerService.ChangeGlobalTrackerProfiles` | `ChangeGlobalTrackerProfilesRequest` | `ChangeGlobalTrackerProfilesResponse` | `globalTracker/GlobalTracker.proto:171` |
| `axxonsoft.bl.globaltracker.GlobalTrackerService.ChangeProfiles` | `stream ChangeProfilesRequest` | `stream ChangeProfilesResponse` | `globalTracker/GlobalTracker.proto:173` |
| `axxonsoft.bl.globaltracker.GlobalTrackerService.GetGlobalTrackerProfiles` | `GetGlobalTrackerProfilesRequest` | `stream GetGlobalTrackerProfilesResponse` | `globalTracker/GlobalTracker.proto:175` |
| `axxonsoft.bl.globaltracker.GlobalTrackerService.GetProfile` | `GetProfileRequest` | `stream GetProfileResponse` | `globalTracker/GlobalTracker.proto:176` |
| `axxonsoft.bl.globaltracker.GlobalTrackerService.ClearProfiles` | `ClearProfilesRequest` | `ClearProfilesResponse` | `globalTracker/GlobalTracker.proto:179` |
| `axxonsoft.bl.globaltracker.GlobalTrackerService.BindGlobalTrackProfile` | `BindGlobalTrackProfileRequest` | `BindGlobalTrackProfileResponse` | `globalTracker/GlobalTracker.proto:181` |
| `axxonsoft.bl.globaltracker.GlobalTrackerService.GetGlobalTrackBestVisibilityPositions` | `GetGlobalTrackBestVisibilityPositionsRequest` | `GetGlobalTrackBestVisibilityPositionsResponse` | `globalTracker/GlobalTracker.proto:183` |
| `axxonsoft.bl.groups.GroupManager.ListGroups` | `ListGroupsRequest` | `ListGroupsResponse` | `groups/GroupManager.proto:80` |
| `axxonsoft.bl.groups.GroupManager.BatchGetGroups` | `BatchGetGroupsRequest` | `BatchGetGroupsResponse` | `groups/GroupManager.proto:86` |
| `axxonsoft.bl.groups.GroupManager.ChangeGroups` | `ChangeGroupsRequest` | `google.protobuf.Empty` | `groups/GroupManager.proto:92` |
| `axxonsoft.bl.groups.GroupManager.SetObjectsMembership` | `SetObjectsMembershipRequest` | `SetObjectsMembershipResponse` | `groups/GroupManager.proto:99` |
| `axxonsoft.bl.heatmap.HeatMapService.BuildHeatmap` | `BuildHeatmapRequest` | `BuildHeatmapResponse` | `heatmap/HeatMap.proto:130` |
| `axxonsoft.bl.heatmap.HeatMapService.BuildHeatmapTyped` | `BuildHeatmapTypedRequest` | `BuildHeatmapResponse` | `heatmap/HeatMap.proto:137` |
| `axxonsoft.bl.heatmap.HeatMapService.BuildEventsHeatmap` | `BuildEventsHeatmapRequest` | `BuildEventsHeatmapResponse` | `heatmap/HeatMap.proto:144` |
| `axxonsoft.bl.heatmap.HeatMapService.BuildFloorHeatmap` | `BuildFloorHeatmapRequest` | `BuildFloorHeatmapResponse` | `heatmap/HeatMap.proto:151` |
| `axxonsoft.bl.heatmap.HeatMapService.ExecuteHeatmapQuery` | `ExecuteHeatmapQueryRequest` | `stream ExecuteHeatmapQueryResponse` | `heatmap/HeatMap.proto:158` |
| `axxonsoft.bl.heatmap.HeatMapService.ExecuteHeatmapQueryTyped` | `ExecuteHeatmapQueryTypedRequest` | `stream ExecuteHeatmapQueryResponse` | `heatmap/HeatMap.proto:160` |
| `axxonsoft.bl.layout.LayoutImagesManager.ListLayoutImages` | `ListLayoutImagesRequest` | `ListLayoutImagesResponse` | `layout/LayoutImagesManager.proto:106` |
| `axxonsoft.bl.layout.LayoutImagesManager.RemoveLayoutImages` | `RemoveLayoutImagesRequest` | `RemoveLayoutImagesResponse` | `layout/LayoutImagesManager.proto:107` |
| `axxonsoft.bl.layout.LayoutImagesManager.UploadLayoutImage` | `stream UploadLayoutImageRequest` | `UploadLayoutImageResponse` | `layout/LayoutImagesManager.proto:108` |
| `axxonsoft.bl.layout.LayoutImagesManager.DownloadLayoutImage` | `DownloadLayoutImageRequest` | `stream DownloadLayoutImageResponse` | `layout/LayoutImagesManager.proto:109` |
| `axxonsoft.bl.layout.LayoutManager.ListLayouts` | `ListLayoutsRequest` | `ListLayoutsResponse` | `layout/LayoutManager.proto:771` |
| `axxonsoft.bl.layout.LayoutManager.BatchGetLayouts` | `BatchGetLayoutsRequest` | `BatchGetLayoutsResponse` | `layout/LayoutManager.proto:777` |
| `axxonsoft.bl.layout.LayoutManager.Update` | `UpdateRequest` | `UpdateResponse` | `layout/LayoutManager.proto:784` |
| `axxonsoft.bl.layout.LayoutManager.LayoutsOnView` | `LayoutsOnViewRequest` | `LayoutsOnViewResponse` | `layout/LayoutManager.proto:791` |
| `axxonsoft.bl.layout.LayoutManager.UserDataCleanup` | `UserDataCleanupRequest` | `UserDataCleanupResponse` | `layout/LayoutManager.proto:793` |
| `axxonsoft.bl.license.LicenseService.LicenseKey` | `LicenseKeyRequest` | `LicenseKeyResponse` | `license/LicenseService.proto:317` |
| `axxonsoft.bl.license.LicenseService.Restrictions` | `RestrictionsRequest` | `RestrictionsResponse` | `license/LicenseService.proto:324` |
| `axxonsoft.bl.license.LicenseService.GetGlobalRestrictions` | `GetGlobalRestrictionsRequest` | `GetGlobalRestrictionsResponse` | `license/LicenseService.proto:332` |
| `axxonsoft.bl.license.LicenseService.GetNodeRestrictions` | `GetNodeRestrictionsRequest` | `stream GetNodeRestrictionsResponse` | `license/LicenseService.proto:339` |
| `axxonsoft.bl.license.LicenseService.DistributeLicenseKey` | `DistributeLicenseKeyRequest` | `DistributeLicenseKeyResponse` | `license/LicenseService.proto:346` |
| `axxonsoft.bl.license.LicenseService.DropLicenseKey` | `DropLicenseKeyRequest` | `DropLicenseKeyResponse` | `license/LicenseService.proto:353` |
| `axxonsoft.bl.license.LicenseService.IsPossibleToLaunch` | `IsPossibleToLaunchRequest` | `IsPossibleToLaunchResponse` | `license/LicenseService.proto:360` |
| `axxonsoft.bl.license.LicenseService.LicenseKeyInfo` | `LicenseKeyInfoRequest` | `LicenseKeyInfoResponse` | `license/LicenseService.proto:367` |
| `axxonsoft.bl.license.LicenseService.GetDomainLicenseKeyInfo` | `GetDomainLicenseKeyInfoRequest` | `GetDomainLicenseKeyInfoResponse` | `license/LicenseService.proto:374` |
| `axxonsoft.bl.license.LicenseService.CreateLicenseDocument` | `CreateLicenseDocumentRequest` | `stream CreateLicenseDocumentResponse` | `license/LicenseService.proto:380` |
| `axxonsoft.bl.license.LicenseService.GetHostInfo` | `GetHostInfoRequest` | `GetHostInfoResponse` | `license/LicenseService.proto:381` |
| `axxonsoft.bl.logic.EventDescription.GetEventGroupingTags` | `GetEventGroupingTagsRequest` | `GetEventGroupingTagsResponse` | `logic/EventDescription.proto:82` |
| `axxonsoft.bl.logic.LogicServiceInternal.BatchGetActiveAlerts` | `BatchGetActiveAlertsRequest` | `BatchGetActiveAlertsResponse` | `logic/LogicService.Internal.proto:10` |
| `axxonsoft.bl.logic.LogicServiceInternal.BatchFilterActiveAlerts` | `BatchFilterActiveAlertsRequest` | `BatchFilterActiveAlertsResponse` | `logic/LogicService.Internal.proto:11` |
| `axxonsoft.bl.logic.LogicServiceInternal.BatchBeginAlertsReview` | `BatchBeginAlertsReviewRequest` | `BatchBeginAlertsReviewResponse` | `logic/LogicService.Internal.proto:12` |
| `axxonsoft.bl.logic.LogicServiceInternal.BatchContinueAlertsRewiew` | `BatchContinueAlertsRewiewRequest` | `BatchContinueAlertsRewiewResponse` | `logic/LogicService.Internal.proto:13` |
| `axxonsoft.bl.logic.LogicServiceInternal.BatchCancelAlertsReview` | `BatchCancelAlertsReviewRequest` | `BatchCancelAlertsReviewResponse` | `logic/LogicService.Internal.proto:14` |
| `axxonsoft.bl.logic.LogicServiceInternal.BatchCompleteAlertsReview` | `BatchCompleteAlertsReviewRequest` | `BatchCompleteAlertsReviewResponse` | `logic/LogicService.Internal.proto:15` |
| `axxonsoft.bl.logic.LogicServiceInternal.BatchEscalateAlerts` | `BatchEscalateAlertsRequest` | `BatchEscalateAlertsResponse` | `logic/LogicService.Internal.proto:16` |
| `axxonsoft.bl.logic.LogicService.ListMacros` | `ListMacrosRequest` | `ListMacrosResponse` | `logic/LogicService.proto:491` |
| `axxonsoft.bl.logic.LogicService.ListMacrosV2` | `ListMacrosRequest` | `stream ListMacrosResponse` | `logic/LogicService.proto:497` |
| `axxonsoft.bl.logic.LogicService.SearchStrippedMacros` | `SearchStrippedMacrosRequest` | `SearchStrippedMacrosResponse` | `logic/LogicService.proto:499` |
| `axxonsoft.bl.logic.LogicService.BatchGetMacros` | `BatchGetMacrosRequest` | `BatchGetMacrosResponse` | `logic/LogicService.proto:506` |
| `axxonsoft.bl.logic.LogicService.ChangeMacros` | `ChangeMacrosRequest` | `ChangeMacrosResponse` | `logic/LogicService.proto:512` |
| `axxonsoft.bl.logic.LogicService.LaunchMacro` | `LaunchMacroRequest` | `LaunchMacroResponse` | `logic/LogicService.proto:519` |
| `axxonsoft.bl.logic.LogicService.ChangeArmState` | `ChangeArmStateRequest` | `ChangeArmStateResponse` | `logic/LogicService.proto:526` |
| `axxonsoft.bl.logic.LogicService.GetActiveAlerts` | `GetActiveAlertsRequest` | `GetActiveAlertsResponse` | `logic/LogicService.proto:533` |
| `axxonsoft.bl.logic.LogicService.BatchGetActiveAlerts` | `BatchGetActiveAlertsRequest` | `stream BatchGetActiveAlertsResponse` | `logic/LogicService.proto:540` |
| `axxonsoft.bl.logic.LogicService.BatchFilterActiveAlerts` | `BatchFilterActiveAlertsRequest` | `stream BatchFilterActiveAlertsResponse` | `logic/LogicService.proto:547` |
| `axxonsoft.bl.logic.LogicService.BatchBeginAlertsReview` | `BatchBeginAlertsReviewRequest` | `stream BatchBeginAlertsReviewResponse` | `logic/LogicService.proto:554` |
| `axxonsoft.bl.logic.LogicService.BatchContinueAlertsRewiew` | `BatchContinueAlertsRewiewRequest` | `stream BatchContinueAlertsRewiewResponse` | `logic/LogicService.proto:561` |
| `axxonsoft.bl.logic.LogicService.BatchCancelAlertsReview` | `BatchCancelAlertsReviewRequest` | `stream BatchCancelAlertsReviewResponse` | `logic/LogicService.proto:568` |
| `axxonsoft.bl.logic.LogicService.BatchCompleteAlertsReview` | `BatchCompleteAlertsReviewRequest` | `stream BatchCompleteAlertsReviewResponse` | `logic/LogicService.proto:575` |
| `axxonsoft.bl.logic.LogicService.BatchEscalateAlerts` | `BatchEscalateAlertsRequest` | `stream BatchEscalateAlertsResponse` | `logic/LogicService.proto:582` |
| `axxonsoft.bl.logic.LogicService.RaiseAlert` | `RaiseAlertRequest` | `RaiseAlertResponse` | `logic/LogicService.proto:589` |
| `axxonsoft.bl.logic.LogicService.BeginAlertReview` | `BeginAlertReviewRequest` | `BeginAlertReviewResponse` | `logic/LogicService.proto:596` |
| `axxonsoft.bl.logic.LogicService.CancelAlertReview` | `CancelAlertReviewRequest` | `CancelAlertReviewResponse` | `logic/LogicService.proto:603` |
| `axxonsoft.bl.logic.LogicService.ContinueAlertReview` | `ContinueAlertReviewRequest` | `ContinueAlertReviewResponse` | `logic/LogicService.proto:610` |
| `axxonsoft.bl.logic.LogicService.CompleteAlertReview` | `CompleteAlertReviewRequest` | `CompleteAlertReviewResponse` | `logic/LogicService.proto:617` |
| `axxonsoft.bl.logic.LogicService.EscalateAlert` | `EscalateAlertRequest` | `EscalateAlertResponse` | `logic/LogicService.proto:624` |
| `axxonsoft.bl.logic.LogicService.ChangeConfig` | `ChangeConfigRequest` | `ChangeConfigResponse` | `logic/LogicService.proto:631` |
| `axxonsoft.bl.logic.LogicService.GetConfig` | `GetConfigRequest` | `GetConfigResponse` | `logic/LogicService.proto:638` |
| `axxonsoft.bl.logic.LogicService.ListCounters` | `ListCountersRequest` | `ListCountersResponse` | `logic/LogicService.proto:644` |
| `axxonsoft.bl.logic.LogicService.BatchGetCounters` | `BatchGetCountersRequest` | `ListCountersResponse` | `logic/LogicService.proto:650` |
| `axxonsoft.bl.logic.LogicService.ChangeCounters` | `ChangeCountersRequest` | `ChangeCountersResponse` | `logic/LogicService.proto:656` |
| `axxonsoft.bl.logic.LogicService.CounterAction` | `CounterActionRequest` | `CounterActionResponse` | `logic/LogicService.proto:663` |
| `axxonsoft.bl.logic.LogicService.GetCounterState` | `GetCounterStateRequest` | `GetCounterStateResponse` | `logic/LogicService.proto:670` |
| `axxonsoft.bl.logic.LogicService.GetCounterGroupState` | `GetCounterGroupStateRequest` | `GetCounterGroupStateResponse` | `logic/LogicService.proto:676` |
| `axxonsoft.bl.logic.LogicService.GetUserScripts` | `GetUserScriptsRequest` | `GetUserScriptsResponse` | `logic/LogicService.proto:682` |
| `axxonsoft.bl.maintenance.ConfigurationManager.GetRevisionInfo` | `GetRevisionInfoRequest` | `GetRevisionInfoResponse` | `maintenance/ConfigurationManager.proto:112` |
| `axxonsoft.bl.maintenance.ConfigurationManager.SetRevision` | `SetRevisionRequest` | `SetRevisionResponse` | `maintenance/ConfigurationManager.proto:115` |
| `axxonsoft.bl.maintenance.ConfigurationManager.CollectBackup` | `CollectBackupRequest` | `stream CollectBackupResponse` | `maintenance/ConfigurationManager.proto:118` |
| `axxonsoft.bl.maintenance.ConfigurationManager.RestoreBackup` | `stream RestoreBackupRequest` | `RestoreBackupResponse` | `maintenance/ConfigurationManager.proto:119` |
| `axxonsoft.bl.maps.MapService.ListMaps` | `ListMapsRequest` | `ListMapsResponse` | `maps/MapService.proto:562` |
| `axxonsoft.bl.maps.MapService.BatchGetMaps` | `BatchGetMapsRequest` | `BatchGetMapsResponse` | `maps/MapService.proto:569` |
| `axxonsoft.bl.maps.MapService.ChangeMaps` | `ChangeMapsRequest` | `ChangeMapsResponse` | `maps/MapService.proto:576` |
| `axxonsoft.bl.maps.MapService.GetMapImage` | `GetMapImageRequest` | `GetMapImageResponse` | `maps/MapService.proto:584` |
| `axxonsoft.bl.maps.MapService.DownloadMapImage` | `DownloadMapImageRequest` | `stream DownloadMapImageResponse` | `maps/MapService.proto:591` |
| `axxonsoft.bl.maps.MapService.UploadMapImage` | `stream UploadMapImageRequest` | `UploadMapImageResponse` | `maps/MapService.proto:592` |
| `axxonsoft.bl.maps.MapService.UploadMapImagePacket` | `UploadMapImagePacketRequest` | `UploadMapImagePacketResponse` | `maps/MapService.proto:597` |
| `axxonsoft.bl.maps.MapService.GetMarkers` | `GetMarkersRequest` | `GetMarkersResponse` | `maps/MapService.proto:605` |
| `axxonsoft.bl.maps.MapService.UpdateMarkers` | `UpdateMarkersRequest` | `UpdateMarkersResponse` | `maps/MapService.proto:613` |
| `axxonsoft.bl.maps.MapService.GetMapsByComponent` | `GetMapsByComponentRequest` | `GetMapsByComponentResponse` | `maps/MapService.proto:621` |
| `axxonsoft.bl.maps.MapService.ConfigureMapProviders` | `ConfigureMapProvidersRequest` | `ConfigureMapProvidersResponse` | `maps/MapService.proto:628` |
| `axxonsoft.bl.maps.MapService.ListMapProviders` | `ListMapProvidersRequest` | `ListMapProvidersResponse` | `maps/MapService.proto:636` |
| `axxonsoft.bl.maps.MapService.GetMapProvider` | `GetMapProviderRequest` | `GetMapProviderResponse` | `maps/MapService.proto:643` |
| `axxonsoft.bl.maps.MapService.ListDefaultMapProviders` | `ListDefaultMapProvidersRequest` | `ListDefaultMapProvidersResponse` | `maps/MapService.proto:649` |
| `axxonsoft.bl.maps.MapService.UserDataCleanup` | `UserDataCleanupRequest` | `UserDataCleanupResponse` | `maps/MapService.proto:655` |
| `axxonsoft.bl.media.MediaService.Stream` | `stream MediaRequest` | `stream MediaSample` | `media/MediaService.proto:215` |
| `axxonsoft.bl.media.MediaService.RequestConnection` | `RequestConnectionRequest` | `RequestConnectionResponse` | `media/MediaService.proto:218` |
| `axxonsoft.bl.media.MediaService.RequestQoS` | `RequestQoSRequest` | `RequestQoSResponse` | `media/MediaService.proto:219` |
| `axxonsoft.bl.media.MediaService.AwaitConnection` | `stream AwaitConnectionRequest` | `stream AwaitConnectionResponse` | `media/MediaService.proto:222` |
| `axxonsoft.bl.media.MediaService.ConnectEndpoint` | `stream ConnectEndpointRequest` | `stream ConnectEndpointResponse` | `media/MediaService.proto:225` |
| `axxonsoft.bl.media.MediaService.RequestTunnel` | `TunnelRequest` | `TunnelResponse` | `media/MediaService.proto:229` |
| `axxonsoft.bl.media.MediaService.PushStream` | `stream PushStreamRequest` | `stream PushStreamResponse` | `media/MediaService.proto:239` |
| `axxonsoft.bl.metadata.MetadataService.PullMetadata` | `stream PullMetadataRequest` | `stream PullMetadataResponse` | `metadata/MetadataService.proto:175` |
| `axxonsoft.bl.mmexport.ExportServiceInternal.ListSessions` | `ListSessionsRequest` | `ListSessionsResponse` | `mmexport/ExportService.Internal.proto:10` |
| `axxonsoft.bl.mmexport.ExportService.ListSessions` | `ListSessionsRequest` | `stream ListSessionsResponse` | `mmexport/ExportService.proto:126` |
| `axxonsoft.bl.mmexport.ExportService.StartSession` | `StartSessionRequest` | `StartSessionResponse` | `mmexport/ExportService.proto:128` |
| `axxonsoft.bl.mmexport.ExportService.GetSessionState` | `GetSessionStateRequest` | `GetSessionStateResponse` | `mmexport/ExportService.proto:129` |
| `axxonsoft.bl.mmexport.ExportService.StopSession` | `StopSessionRequest` | `StopSessionResponse` | `mmexport/ExportService.proto:130` |
| `axxonsoft.bl.mmexport.ExportService.DestroySession` | `DestroySessionRequest` | `DestroySessionResponse` | `mmexport/ExportService.proto:131` |
| `axxonsoft.bl.mmexport.ExportService.DownloadFile` | `DownloadFileRequest` | `stream FileChunk` | `mmexport/ExportService.proto:133` |
| `axxonsoft.bl.node.internal.NgpNodeService.ListSceneDescription` | `ListSceneDescriptionRequest` | `ListSceneDescriptionResponse` | `node/Node.Ancillary.proto:27` |
| `axxonsoft.bl.notifications.EMailNotifier.SendEMail` | `SendEMailRequest` | `SendEMailResponse` | `notifications/EMailNotifier.proto:62` |
| `axxonsoft.bl.notifications.EMailNotifier.GetActionState` | `GetActionStateRequest` | `GetActionStateResponse` | `notifications/EMailNotifier.proto:70` |
| `axxonsoft.bl.notifications.EMailNotifier.GetSendMode` | `GetSendModeRequest` | `GetSendModeResponse` | `notifications/EMailNotifier.proto:77` |
| `axxonsoft.bl.notifications.GSMNotifier.SendSMS` | `SendSMSRequest` | `SendSMSResponse` | `notifications/GSMNotifier.proto:36` |
| `axxonsoft.bl.notifications.GSMNotifier.GetActionStateGSM` | `GetActionStateGSMRequest` | `GetActionStateGSMResponse` | `notifications/GSMNotifier.proto:44` |
| `axxonsoft.bl.notifications.sms.SMSService.GetVersion` | `GetVersionRequest` | `GetVersionResponse` | `notifications/SMSService.proto:85` |
| `axxonsoft.bl.notifications.sms.SMSService.SendMessage` | `SendMessageRequest` | `SendMessageResponse` | `notifications/SMSService.proto:93` |
| `axxonsoft.bl.notifications.sms.SMSService.GetMessageStatus` | `GetMessageStatusRequest` | `GetMessageStatusResponse` | `notifications/SMSService.proto:101` |
| `axxonsoft.bl.package.InstallationPackageProvider.CheckPackageAvailability` | `CheckPackageAvailabilityRequest` | `CheckPackageAvailabilityResponse` | `package/InstallationPackageProvider.proto:9` |
| `axxonsoft.bl.package.InstallationPackageProvider.DownloadInstallerPackage` | `DownloadInstallerPackageRequest` | `stream DownloadInstallerPackageResponse` | `package/InstallationPackageProvider.proto:10` |
| `axxonsoft.bl.ptz.TagAndTrackService.ListTrackers` | `ListTnTTrackersRequest` | `ListTnTTrackersResponse` | `ptz/TagAndTrack.proto:82` |
| `axxonsoft.bl.ptz.TagAndTrackService.SetMode` | `SetModeRequest` | `SetModeResponse` | `ptz/TagAndTrack.proto:88` |
| `axxonsoft.bl.ptz.TagAndTrackService.FollowTrack` | `TnTFollowTrackRequest` | `TnTFollowTrackResponse` | `ptz/TagAndTrack.proto:95` |
| `axxonsoft.bl.ptz.TagAndTrackService.MoveToCoords` | `TnTMoveToCoordsRequest` | `TnTMoveToCoordsResponse` | `ptz/TagAndTrack.proto:102` |
| `axxonsoft.bl.ptz.TelemetryService.AcquireSessionId` | `AcquireSessionRequest` | `AcquireSessionResponse` | `ptz/Telemetry.proto:406` |
| `axxonsoft.bl.ptz.TelemetryService.KeepAlive` | `SessionRequest` | `KeepAliveResponse` | `ptz/Telemetry.proto:411` |
| `axxonsoft.bl.ptz.TelemetryService.ReleaseSessionId` | `SessionRequest` | `google.protobuf.Empty` | `ptz/Telemetry.proto:419` |
| `axxonsoft.bl.ptz.TelemetryService.IsSessionAvailable` | `IsSessionAvailableRequest` | `IsSessionAvailableResponse` | `ptz/Telemetry.proto:425` |
| `axxonsoft.bl.ptz.TelemetryService.Move` | `MoveRequest` | `google.protobuf.Empty` | `ptz/Telemetry.proto:431` |
| `axxonsoft.bl.ptz.TelemetryService.Zoom` | `CommonRequest` | `google.protobuf.Empty` | `ptz/Telemetry.proto:437` |
| `axxonsoft.bl.ptz.TelemetryService.Focus` | `CommonRequest` | `google.protobuf.Empty` | `ptz/Telemetry.proto:443` |
| `axxonsoft.bl.ptz.TelemetryService.FocusAuto` | `SessionID` | `google.protobuf.Empty` | `ptz/Telemetry.proto:449` |
| `axxonsoft.bl.ptz.TelemetryService.Iris` | `CommonRequest` | `google.protobuf.Empty` | `ptz/Telemetry.proto:455` |
| `axxonsoft.bl.ptz.TelemetryService.IrisAuto` | `SessionID` | `google.protobuf.Empty` | `ptz/Telemetry.proto:461` |
| `axxonsoft.bl.ptz.TelemetryService.AbsoluteMove` | `AbsoluteMoveRequest` | `google.protobuf.Empty` | `ptz/Telemetry.proto:467` |
| `axxonsoft.bl.ptz.TelemetryService.AbsoluteMoveNormalized` | `AbsoluteMoveNormalizedRequest` | `google.protobuf.Empty` | `ptz/Telemetry.proto:474` |
| `axxonsoft.bl.ptz.TelemetryService.GetPositionInformation` | `GetPositionInformationRequest` | `GetPositionInformationResponse` | `ptz/Telemetry.proto:481` |
| `axxonsoft.bl.ptz.TelemetryService.GetPositionInformationNormalized` | `GetPositionInformationRequest` | `GetPositionInformationNormalizedResponse` | `ptz/Telemetry.proto:488` |
| `axxonsoft.bl.ptz.TelemetryService.SetPreset` | `SetPresetRequest` | `google.protobuf.Empty` | `ptz/Telemetry.proto:494` |
| `axxonsoft.bl.ptz.TelemetryService.SetPreset2` | `SetPresetRequest` | `SetPresetResponse` | `ptz/Telemetry.proto:500` |
| `axxonsoft.bl.ptz.TelemetryService.ConfigurePreset` | `ConfigurePresetRequest` | `google.protobuf.Empty` | `ptz/Telemetry.proto:506` |
| `axxonsoft.bl.ptz.TelemetryService.GoPreset` | `GoPresetRequest` | `google.protobuf.Empty` | `ptz/Telemetry.proto:512` |
| `axxonsoft.bl.ptz.TelemetryService.RemovePreset` | `RemovePresetRequest` | `google.protobuf.Empty` | `ptz/Telemetry.proto:518` |
| `axxonsoft.bl.ptz.TelemetryService.PointMove` | `PointMoveRequest` | `google.protobuf.Empty` | `ptz/Telemetry.proto:525` |
| `axxonsoft.bl.ptz.TelemetryService.AreaZoom` | `AreaZoomRequest` | `google.protobuf.Empty` | `ptz/Telemetry.proto:531` |
| `axxonsoft.bl.ptz.TelemetryService.GetPresetsInfo` | `GetPresetsInfoRequest` | `PresetCollectionResponse` | `ptz/Telemetry.proto:537` |
| `axxonsoft.bl.ptz.TelemetryService.GetAuxiliaryOperations` | `GetAuxiliaryOperationsRequest` | `GetAuxiliaryOperationsResponse` | `ptz/Telemetry.proto:542` |
| `axxonsoft.bl.ptz.TelemetryService.PerformAuxiliaryOperation` | `PerformAuxiliaryOperationRequest` | `PerformAuxiliaryOperationResponse` | `ptz/Telemetry.proto:547` |
| `axxonsoft.bl.ptz.TelemetryService.GetTours` | `GetToursRequest` | `GetToursResponse` | `ptz/Telemetry.proto:562` |
| `axxonsoft.bl.ptz.TelemetryService.GetTourPoints` | `GetTourPointsRequest` | `GetTourPointsResponse` | `ptz/Telemetry.proto:567` |
| `axxonsoft.bl.ptz.TelemetryService.PlayTour` | `PlayTourRequest` | `PlayTourResponse` | `ptz/Telemetry.proto:572` |
| `axxonsoft.bl.ptz.TelemetryService.StopTour` | `StopTourRequest` | `StopTourResponse` | `ptz/Telemetry.proto:578` |
| `axxonsoft.bl.ptz.TelemetryService.StartFillTour` | `StartFillTourRequest` | `StartFillTourResponse` | `ptz/Telemetry.proto:584` |
| `axxonsoft.bl.ptz.TelemetryService.SetTourPoint` | `SetTourPointRequest` | `SetTourPointResponse` | `ptz/Telemetry.proto:590` |
| `axxonsoft.bl.ptz.TelemetryService.StopFillTour` | `StopFillTourRequest` | `StopFillTourResponse` | `ptz/Telemetry.proto:596` |
| `axxonsoft.bl.ptz.TelemetryService.RemoveTour` | `RemoveTourRequest` | `RemoveTourResponse` | `ptz/Telemetry.proto:602` |
| `axxonsoft.bl.realtimerecognizer.RealtimeRecognizerService.ChangeLists` | `ChangeListsRequest` | `ChangeListsResponse` | `realtimeRecognizer/RealtimeRecognizer.proto:258` |
| `axxonsoft.bl.realtimerecognizer.RealtimeRecognizerService.ChangeListsStream` | `stream ChangeListsStreamRequest` | `stream ChangeListsStreamResponse` | `realtimeRecognizer/RealtimeRecognizer.proto:259` |
| `axxonsoft.bl.realtimerecognizer.RealtimeRecognizerService.ChangeItems` | `stream ChangeItemsRequest` | `stream ChangeItemsResponse` | `realtimeRecognizer/RealtimeRecognizer.proto:267` |
| `axxonsoft.bl.realtimerecognizer.RealtimeRecognizerService.GetLists` | `GetListsRequest` | `GetListsResponse` | `realtimeRecognizer/RealtimeRecognizer.proto:270` |
| `axxonsoft.bl.realtimerecognizer.RealtimeRecognizerService.GetListStream` | `GetListStreamRequest` | `stream GetListStreamResponse` | `realtimeRecognizer/RealtimeRecognizer.proto:271` |
| `axxonsoft.bl.realtimerecognizer.RealtimeRecognizerService.GetItems` | `GetItemsRequest` | `stream GetItemsResponse` | `realtimeRecognizer/RealtimeRecognizer.proto:272` |
| `axxonsoft.bl.realtimerecognizer.RealtimeRecognizerService.Clear` | `ClearRequest` | `ClearResponse` | `realtimeRecognizer/RealtimeRecognizer.proto:275` |
| `axxonsoft.bl.realtimerecognizer.RealtimeRecognizerExternalService.GetData` | `GetDataRequest` | `GetDataResponse` | `realtimeRecognizer/RealtimeRecognizerExternal.proto:27` |
| `axxonsoft.bl.security.SecurityServiceInternal.CheckObjectsAccessGranted` | `CheckObjectsAccessGrantedRequest` | `CheckObjectsAccessGrantedResponse` | `security/SecurityService.Internal.proto:32` |
| `axxonsoft.bl.security.SecurityService.CheckLogin` | `CheckLoginRequest` | `CheckLoginResponse` | `security/SecurityService.proto:34` |
| `axxonsoft.bl.security.SecurityService.CheckPassword` | `CheckPasswordRequest` | `CheckPasswordResponse` | `security/SecurityService.proto:41` |
| `axxonsoft.bl.security.SecurityService.ChangeLogin` | `ChangeLoginRequest` | `ChangeLoginResponse` | `security/SecurityService.proto:48` |
| `axxonsoft.bl.security.SecurityService.ChangePassword` | `ChangePasswordRequest` | `ChangePasswordResponse` | `security/SecurityService.proto:54` |
| `axxonsoft.bl.security.SecurityService.GenGoogleAuthSecret` | `GenGoogleAuthSecretRequest` | `GenGoogleAuthSecretResponse` | `security/SecurityService.proto:61` |
| `axxonsoft.bl.security.SecurityService.EnableGoogleAuth` | `EnableGoogleAuthRequest` | `EnableGoogleAuthResponse` | `security/SecurityService.proto:62` |
| `axxonsoft.bl.security.SecurityService.DisableGoogleAuth` | `DisableGoogleAuthRequest` | `DisableGoogleAuthResponse` | `security/SecurityService.proto:63` |
| `axxonsoft.bl.security.SecurityService.ListRoles` | `ListRolesRequest` | `ListRolesResponse` | `security/SecurityService.proto:69` |
| `axxonsoft.bl.security.SecurityService.ListUsers` | `ListUsersRequest` | `ListUsersResponse` | `security/SecurityService.proto:74` |
| `axxonsoft.bl.security.SecurityService.ListLDAPServers` | `ListLDAPServersRequest` | `ListLDAPServersResponse` | `security/SecurityService.proto:86` |
| `axxonsoft.bl.security.SecurityService.TestLDAPConnection` | `TestLDAPConnectionRequest` | `TestLDAPConnectionResponse` | `security/SecurityService.proto:93` |
| `axxonsoft.bl.security.SecurityService.SearchLDAP` | `SearchLDAPRequest` | `SearchLDAPResponse` | `security/SecurityService.proto:100` |
| `axxonsoft.bl.security.SecurityService.SearchLDAP2` | `SearchLDAPRequest2` | `SearchLDAPResponse2` | `security/SecurityService.proto:101` |
| `axxonsoft.bl.security.SecurityService.SearchLDAPGroups` | `SearchLDAPGroupsRequest` | `SearchLDAPGroupsResponse` | `security/SecurityService.proto:110` |
| `axxonsoft.bl.security.SecurityService.GetLDAPSynchronization` | `GetLDAPSynchronizationRequest` | `LDAPSynchronization` | `security/SecurityService.proto:116` |
| `axxonsoft.bl.security.SecurityService.GetLDAPSynchronizationState` | `GetLDAPSynchronizationStateRequest` | `LDAPSynchronizationState` | `security/SecurityService.proto:121` |
| `axxonsoft.bl.security.SecurityService.StartLDAPSynchronization` | `StartLDAPSynchronizationRequest` | `StartLDAPSynchronizationResponse` | `security/SecurityService.proto:126` |
| `axxonsoft.bl.security.SecurityService.StopLDAPSynchronization` | `StopLDAPSynchronizationRequest` | `StopLDAPSynchronizationResponse` | `security/SecurityService.proto:132` |
| `axxonsoft.bl.security.SecurityService.ListGlobalPermissions` | `ListGlobalPermissionsRequest` | `ListGlobalPermissionsResponse` | `security/SecurityService.proto:145` |
| `axxonsoft.bl.security.SecurityService.SetGlobalPermissions` | `SetGlobalPermissionsRequest` | `SetGlobalPermissionsResponse` | `security/SecurityService.proto:154` |
| `axxonsoft.bl.security.SecurityService.ListUserGlobalPermissions` | `google.protobuf.Empty` | `ListUserGlobalPermissionsResponse` | `security/SecurityService.proto:162` |
| `axxonsoft.bl.security.SecurityService.ListGroupsPermissions` | `ListGroupsPermissionsRequest` | `ListGroupsPermissionsResponse` | `security/SecurityService.proto:169` |
| `axxonsoft.bl.security.SecurityService.ListGroupsPermissionsInfo` | `ListGroupsPermissionsInfoRequest` | `ListGroupsPermissionsInfoResponse` | `security/SecurityService.proto:174` |
| `axxonsoft.bl.security.SecurityService.SetGroupsPermissions` | `SetGroupsPermissionsRequest` | `SetGroupsPermissionsResponse` | `security/SecurityService.proto:179` |
| `axxonsoft.bl.security.SecurityService.ListObjectPermissions` | `ListObjectPermissionsRequest` | `ListObjectPermissionsResponse` | `security/SecurityService.proto:187` |
| `axxonsoft.bl.security.SecurityService.ListObjectsPermissionsInfo` | `ListObjectsPermissionsInfoRequest` | `ListObjectsPermissionsInfoResponse` | `security/SecurityService.proto:192` |
| `axxonsoft.bl.security.SecurityService.SetObjectPermissions` | `SetObjectPermissionsRequest` | `SetObjectPermissionsResponse` | `security/SecurityService.proto:197` |
| `axxonsoft.bl.security.SecurityService.ListMacrosPermissions` | `ListMacrosPermissionsRequest` | `ListMacrosPermissionsResponse` | `security/SecurityService.proto:205` |
| `axxonsoft.bl.security.SecurityService.ListMacrosPermissionsPaged` | `ListMacrosPermissionsPagedRequest` | `ListMacrosPermissionsPagedResponse` | `security/SecurityService.proto:210` |
| `axxonsoft.bl.security.SecurityService.SetMacrosPermissions` | `SetMacrosPermissionsRequest` | `SetMacrosPermissionsResponse` | `security/SecurityService.proto:215` |
| `axxonsoft.bl.security.SecurityService.ListConfig` | `ListConfigRequest` | `ListConfigResponse` | `security/SecurityService.proto:228` |
| `axxonsoft.bl.security.SecurityService.ChangeConfig` | `ChangeConfigRequest` | `ChangeConfigResponse` | `security/SecurityService.proto:234` |
| `axxonsoft.bl.security.SecurityService.GetRestrictedConfig` | `GetRestrictedConfigRequest` | `GetRestrictedConfigResponse` | `security/SecurityService.proto:242` |
| `axxonsoft.bl.security.SecurityService.GetPolicies` | `GetPoliciesRequest` | `GetPoliciesResponse` | `security/SecurityService.proto:248` |
| `axxonsoft.bl.security.SecurityService.GetCloudConfig` | `GetCloudConfigRequest` | `GetCloudConfigResponse` | `security/SecurityService.proto:257` |
| `axxonsoft.bl.settings.DomainSettingsService.GetDataStorageSettings` | `GetDataStorageSettingsRequest` | `DataStorageSettings` | `settings/DomainSettingsService.proto:20` |
| `axxonsoft.bl.settings.DomainSettingsService.UpdateDataStorageSettings` | `UpdateDataStorageSettingsRequest` | `DataStorageSettings` | `settings/DomainSettingsService.proto:24` |
| `axxonsoft.bl.settings.DomainSettingsService.GetExportSettings` | `GetExportSettingsRequest` | `GetExportSettingsResponse` | `settings/DomainSettingsService.proto:27` |
| `axxonsoft.bl.settings.DomainSettingsService.UpdateExportSettings` | `UpdateExportSettingsRequest` | `UpdateExportSettingsResponse` | `settings/DomainSettingsService.proto:31` |
| `axxonsoft.bl.settings.DomainSettingsService.GetExperimentalSettings` | `GetExperimentalSettingsRequest` | `GetExperimentalSettingsResponse` | `settings/DomainSettingsService.proto:34` |
| `axxonsoft.bl.settings.DomainSettingsService.UpdateExperimentalSettings` | `UpdateExperimentalSettingsRequest` | `UpdateExperimentalSettingsResponse` | `settings/DomainSettingsService.proto:38` |
| `axxonsoft.bl.settings.DomainSettingsService.GetGDPRSettings` | `GetGDPRSettingsRequest` | `GetGDPRSettingsResponse` | `settings/DomainSettingsService.proto:41` |
| `axxonsoft.bl.settings.DomainSettingsService.UpdateGDPRSettings` | `UpdateGDPRSettingsRequest` | `UpdateGDPRSettingsResponse` | `settings/DomainSettingsService.proto:45` |
| `axxonsoft.bl.settings.DomainSettingsService.GetBookmarkSettings` | `GetBookmarkSettingsRequest` | `GetBookmarkSettingsResponse` | `settings/DomainSettingsService.proto:48` |
| `axxonsoft.bl.settings.DomainSettingsService.UpdateBookmarkSettings` | `UpdateBookmarkSettingsRequest` | `UpdateBookmarkSettingsResponse` | `settings/DomainSettingsService.proto:52` |
| `axxonsoft.bl.settings.DomainSettingsService.GetBackupSettings` | `GetBackupSettingsRequest` | `GetBackupSettingsResponse` | `settings/DomainSettingsService.proto:55` |
| `axxonsoft.bl.settings.DomainSettingsService.UpdateBackupSettings` | `UpdateBackupSettingsRequest` | `UpdateBackupSettingsResponse` | `settings/DomainSettingsService.proto:59` |
| `axxonsoft.bl.settings.DomainSettingsService.GetSMSSettings` | `GetSMSSettingsRequest` | `GetSMSSettingsResponse` | `settings/DomainSettingsService.proto:62` |
| `axxonsoft.bl.settings.DomainSettingsService.UpdateSMSSettings` | `UpdateSMSSettingsRequest` | `UpdateSMSSettingsResponse` | `settings/DomainSettingsService.proto:66` |
| `axxonsoft.bl.settings.generic.GenericSettingsService.GetSettings` | `GetSettingsRequest` | `GetSettingsResponse` | `settings/generic/GenericSettings.proto:15` |
| `axxonsoft.bl.settings.generic.GenericSettingsService.SaveSettings` | `SaveSettingsRequest` | `SaveSettingsResponse` | `settings/generic/GenericSettings.proto:21` |
| `axxonsoft.bl.settings.generic.GenericSettingsService.RemoveSettings` | `RemoveSettingsRequest` | `RemoveSettingsResponse` | `settings/generic/GenericSettings.proto:27` |
| `axxonsoft.bl.state.StateControlService.SetState` | `SetStateRequest` | `SetStateResponse` | `state/StateControl.proto:56` |
| `axxonsoft.bl.state.StateControlService.GetDefaultState` | `GetDefaultStateRequest` | `GetDefaultStateResponse` | `state/StateControl.proto:57` |
| `axxonsoft.bl.state.StateControlService.GetCurrentState` | `GetCurrentStateRequest` | `GetCurrentStateResponse` | `state/StateControl.proto:58` |
| `axxonsoft.bl.statistics.StatisticService.GetStatistics` | `StatsRequest` | `StatsResponse` | `statistics/Statistics.proto:86` |
| `axxonsoft.bl.tz.TimeZoneManager.ListTimeZones` | `ListTimeZonesRequest` | `ListTimeZonesResponse` | `tz/TimeZonesManager.proto:163` |
| `axxonsoft.bl.tz.TimeZoneManager.BatchGetZones` | `BatchGetTimeZonesRequest` | `BatchGetTimeZonesResponse` | `tz/TimeZonesManager.proto:169` |
| `axxonsoft.bl.tz.TimeZoneManager.ChangeTimeZones` | `ChangeTimeZonesRequest` | `ChangeTimeZonesResponse` | `tz/TimeZonesManager.proto:175` |
| `axxonsoft.bl.tz.TimeZoneManager.GetNTP` | `ListNTPRequest` | `ListNTPResponse` | `tz/TimeZonesManager.proto:182` |
| `axxonsoft.bl.tz.TimeZoneManager.SetNTP` | `SetNTPRequest` | `SetNTPResponse` | `tz/TimeZonesManager.proto:188` |
| `axxonsoft.bl.tz.TimeZoneManager.SetTimeZone` | `SetTimeZoneRequest` | `SetTimeZoneResponse` | `tz/TimeZonesManager.proto:196` |
| `axxonsoft.bl.tz.TimeZoneManager.GetTimeZone` | `GetTimeZoneRequest` | `GetTimeZoneResponse` | `tz/TimeZonesManager.proto:203` |
| `axxonsoft.bl.videowall.VideowallServiceInternal.ListWalls` | `ListWallsInternalRequest` | `ListWallsResponse` | `videowall/Videowall.Internal.proto:15` |
| `axxonsoft.bl.videowall.VideowallServiceInternal.BatchGetWalls` | `BatchGetWallsRequest` | `BatchGetWallsResponse` | `videowall/Videowall.Internal.proto:16` |
| `axxonsoft.bl.videowall.VideowallService.RegisterWall` | `RegisterWallRequest` | `RegisterWallResponse` | `videowall/Videowall.proto:123` |
| `axxonsoft.bl.videowall.VideowallService.UnregisterWall` | `UnregisterWallRequest` | `UnregisterWallResponse` | `videowall/Videowall.proto:124` |
| `axxonsoft.bl.videowall.VideowallService.ChangeWall` | `ChangeWallRequest` | `ChangeWallResponse` | `videowall/Videowall.proto:125` |
| `axxonsoft.bl.videowall.VideowallService.ListWalls` | `ListWallsRequest` | `stream ListWallsResponse` | `videowall/Videowall.proto:126` |
| `axxonsoft.bl.videowall.VideowallService.BatchGetWalls` | `BatchGetWallsRequest` | `stream BatchGetWallsResponse` | `videowall/Videowall.proto:127` |
| `axxonsoft.bl.videowall.VideowallService.SetControlData` | `SetControlDataRequest` | `SetControlDataResponse` | `videowall/Videowall.proto:128` |
| `axxonsoft.bl.videowall.VideowallService.GetMyControlData` | `GetMyControlDataRequest` | `stream GetMyControlDataResponse` | `videowall/Videowall.proto:129` |
| `axxonsoft.bl.vmda.VMDAService.EnumerateSchemes` | `EnumerateSchemesRequest` | `EnumerateSchemesResponse` | `vmda/VMDA.proto:69` |
| `axxonsoft.bl.vmda.VMDAService.Cleanup` | `CleanupRequest` | `CleanupResponse` | `vmda/VMDA.proto:70` |
| `axxonsoft.bl.vmda.VMDAService.ExecuteQuery` | `ExecuteQueryRequest` | `stream ExecuteQueryResponse` | `vmda/VMDA.proto:71` |
| `axxonsoft.bl.vmda.VMDAService.ExecuteQueryTyped` | `ExecuteQueryTypedRequest` | `stream ExecuteQueryResponse` | `vmda/VMDA.proto:72` |
| `axxonsoft.bl.watermarks.WatermarkSettingsService.GetActiveWatermarkPreset` | `google.protobuf.Empty` | `GetActiveWatermarkPresetResponse` | `watermarks/WatermarkSettingsService.proto:13` |
| `axxonsoft.bl.watermarks.WatermarkSettingsService.SetActiveWatermarkPreset` | `SetActiveWatermarkPresetRequest` | `SetActiveWatermarkPresetResponse` | `watermarks/WatermarkSettingsService.proto:20` |
| `axxonsoft.bl.watermarks.WatermarkSettingsService.GetDefaultWatermarkPresets` | `google.protobuf.Empty` | `GetDefaultWatermarkPresetsResponse` | `watermarks/WatermarkSettingsService.proto:28` |
