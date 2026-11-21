#!/usr/bin/env python3
"""Самопроверка docs/dev-notes/ngp-ответы-бд-3.md (Н-43).

Проверяет опорные строки, обязательные фрагменты, все ссылки на строки,
покрытие полей Camera, VideoStreaming, Detector и Telemetry в таблицах.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_bd3_audit.py > docs/dev-notes/работа/ngp_answers_bd3_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-бд-3.md")
DOMAIN_PROTO = "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto"
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "NBLO": "../ngp.axxon/BL/NativeBL.offers",
    "NCN": "../ngp.axxon/Notification/CommonNotificationCpp",
    "SDK": "../ngp.axxon/external/axxonsoft.sdk",
}

ANCHORS = [
    ("P/domain/Domain.proto", 15, "message VideoStreaming"),
    ("P/domain/Domain.proto", 17, "stream_acess_point"),
    ("P/domain/Domain.proto", 26, "is_activated"),
    ("P/domain/Domain.proto", 111, "message Telemetry"),
    ("P/domain/Domain.proto", 116, "telemetry_priority"),
    ("P/domain/Domain.proto", 255, "message Detector"),
    ("P/domain/Domain.proto", 264, "groups"),
    ("P/domain/Domain.proto", 318, "message Camera"),
    ("P/domain/Domain.proto", 327, "incomplete"),
    ("P/domain/Domain.proto", 333, "camera_access"),
    ("P/domain/Domain.proto", 360, "group_ids"),
    ("P/domain/Domain.proto", 362, "is_activated"),
    ("P/domain/Domain.proto", 385, "device_id"),
    ("P/domain/Domain.proto", 482, "VIEW_MODE_NO_CHILD_OBJECTS"),
    ("P/config/ConfigurationService.proto", 27, "message UnitDescriptor"),
    ("P/config/ConfigurationService.proto", 43, "access_point"),
    ("P/config/ConfigurationService.proto", 53, "traits"),
    ("P/config/ConfigurationService.proto", 59, "units"),
    ("P/config/ConfigurationService.proto", 70, "status"),
    ("P/config/ConfigurationService.proto", 78, "stripped"),
    ("P/config/ConfigurationService.proto", 95, "config_name"),
    ("P/config/ConfigurationService.proto", 98, "config_etag"),
    ("P/groups/GroupManager.proto", 17, "message Group"),
    ("P/groups/GroupManager.proto", 25, "permissions"),
    ("P/groups/GroupManager.proto", 80, "rpc ListGroups"),
    ("P/groups/GroupManager.proto", 86, "rpc BatchGetGroups"),
    ("P/groups/GroupManager.proto", 99, "rpc SetObjectsMembership"),
    ("P/events/Events.proto", 153, "enum EDetectorsGroup"),
    ("P/events/Events.proto", 1079, "message CameraChangedEvent"),
    ("P/events/Events.proto", 1110, "message ComponentChangedEvent"),
    ("P/events/Events.proto", 1298, "message CameraArmStateEvent"),
    ("P/events/Events.proto", 1308, "state"),
    ("P/events/Events.proto", 1715, "message GroupMembershipChangedEvent"),
    ("P/events/Events.proto", 1717, "group_id"),
    ("P/events/Events.proto", 1720, "message ObjectActivatedEvent"),
    ("P/events/Events.proto", 1723, "is_activated"),
    ("P/events/Events.proto", 2068, "message ConfigChangedEvent"),
    ("P/events/Events.proto", 2097, "etag"),
    ("P/events/Notification.proto", 124, "message PullEventsRequest"),
    ("P/events/Notification.proto", 180, "rpc PullEvents"),
    ("P/security/SecurityService.proto", 453, "message ListObjectPermissionsRequest"),
    ("P/security/SecurityService.proto", 455, "role_id"),
    ("P/security/SecurityService.proto", 759, "message ListObjectsPermissionsInfoRequest"),
    ("P/security/SecurityService.proto", 765, "role_id"),
    ("P/security/SecurityService.proto", 768, "page_size"),
    ("P/primitive/Primitives.proto", 117, "message PrivacyMask"),
    ("P/primitive/Primitives.proto", 125, "type"),
    ("P/primitive/Primitives.proto", 126, "value"),
    ("NBL/ComponentConverter.cpp", 100, "set_access_point"),
    ("NBL/ComponentConverter.cpp", 125, "set_ip_address"),
    ("NBL/ComponentConverter.cpp", 137, "set_device_id"),
    ("NBL/ComponentConverter.cpp", 197, "fillPrimaryInfo"),
    ("NBL/ComponentConverter.cpp", 200, "set_incomplete"),
    ("NBL/ComponentConverter.cpp", 223, "set_is_activated"),
    ("NBL/ComponentConverter.cpp", 244, "set_is_activated(true)"),
    ("NBL/ComponentConverter.cpp", 252, "c.GroupIds()"),
    ("NBL/ComponentConverter.cpp", 256, "add_group_ids"),
    ("NBL/ComponentConverter.cpp", 420, "isPrivacyInfo"),
    ("NBL/ComponentConverter.cpp", 635, "ConvertComponent(const VideoStreaming"),
    ("NBL/ComponentConverter.cpp", 639, "set_stream_acess_point"),
    ("NBL/ComponentConverter.cpp", 642, "set_decoder_acess_point"),
    ("NBL/ComponentConverter.cpp", 643, "set_fps"),
    ("NBL/ComponentConverter.cpp", 646, "ConvertComponent(const Detector"),
    ("NBL/ComponentConverter.cpp", 650, "set_parent_detector"),
    ("NBL/ComponentConverter.cpp", 651, "set_is_activated"),
    ("NBL/ComponentConverter.cpp", 664, "AppDataSources"),
    ("NBL/ComponentConverter.cpp", 713, "DetectorGroups"),
    ("NBL/ComponentConverter.cpp", 715, "add_groups"),
    ("NBL/ComponentConverter.cpp", 739, "is_privacy_detector_info"),
    ("NBL/ComponentModel.cpp", 47, "LogicalEntry::CalculateHash"),
    ("NBL/ComponentModel.cpp", 56, "VideoStreaming::CalculateHash"),
    ("NBL/ComponentModel.cpp", 60, "Decoder"),
    ("NBL/ComponentModel.cpp", 108, "Telemetry::CalculateHash"),
    ("NBL/ComponentModel.cpp", 147, "Detector::CalculateHash"),
    ("NBL/ComponentModel.cpp", 170, "DetectorGroups"),
    ("NBL/ComponentModel.cpp", 346, "Camera::CalculateHash"),
    ("NBL/ComponentModel.cpp", 505, "membership"),
    ("NBL/ComponentModel.cpp", 506, "groups.find"),
    ("NBL/ComponentModel.cpp", 511, "camera.AddGroup"),
    ("NBL/ComponentModel.cpp", 564, "findDecoder"),
    ("NBL/ComponentModel.cpp", 620, "VideoStreaming streaming"),
    ("NBL/ComponentModel.cpp", 630, "streaming.Fps"),
    ("NBL/ComponentModel.cpp", 1129, "PARENT_DETECTOR_PROP"),
    ("NBL/ComponentModel.cpp", 1170, "DETECTOR_GROUPS_PROP"),
    ("NBL/ComponentModel.cpp", 1174, "DetectorsGroupFromString"),
    ("NBL/ComponentModel.cpp", 1611, "no special offer for Camera"),
    ("NBL/ComponentModel.cpp", 2376, "DetectorsGroupFromString"),
    ("NBL/ComponentModel.cpp", 2379, "DG_MOTION_DETECTOR"),
    ("NBL/ComponentModel.cpp", 2383, "DG_LPR_DETECTOR"),
    ("NBL/ComponentModel.cpp", 2406, "DG_UNSPECIFIED"),
    ("NBL/ComponentModel.h", 1331, "VideoStreaming"),
    ("NBL/ComponentModel.h", 1338, "Telemetry"),
    ("NBL/ComponentModel.h", 1344, "Detector"),
    ("NBL/ComponentModel.h", 1345, "AppDataSource"),
    ("NBL/ComponentModel.h", 1346, "TagAndTrack"),
    ("NBL/IpintConfigurator.cpp", 155, "PrepareListUnit"),
    ("NBL/IpintConfigurator.cpp", 161, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/IpintConfigurator.cpp", 302, "resp.add_units"),
    ("NBL/IpintConfigurator.cpp", 307, "UNIT_TYPE_DEVICEIPINT"),
    ("NBL/IpintConfigurator.cpp", 324, "listBaseSettings"),
    ("NBL/IpintConfigurator.cpp", 354, "ListVideoSources"),
    ("NBL/IpintConfigurator.cpp", 1815, "mainConf.microphones"),
    ("NBL/IpintConfigurator.cpp", 1853, "mainConf.telemetries"),
    ("NBL/IpintConfigurator.cpp", 1860, "FillTelemetryUnit"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 104, "PROP_NAME_VENDOR"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 105, "PROP_NAME_MODEL"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 106, "PROP_NAME_MODEL_DISPLAY_NAME"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 107, "PROP_NAME_FIRMWARE"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 110, "PROP_NAME_ADDRESS"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 111, "PROP_NAME_PORT"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 130, "PROP_NAME_BREAK_UNUSED_CONNECTIONS"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 133, "PROP_NAME_SERIAL_NUMBER"),
    ("NBL/IpintConfigurator_DeviceProperties.cpp", 135, "listGeoLocationProperties"),
    ("NBL/IpintConfiguratorHelper.cpp", 159, "CHANNEL_META_PARAMS_MAP"),
    ("NBL/IpintConfiguratorHelper.cpp", 206, "PROP_NAME_VIDEO_BUFFER_SIZE"),
    ("NBL/IpintConfiguratorHelper.cpp", 211, "PROP_NAME_VIDEO_BUFFER_ON"),
    ("NBL/IpintConfiguratorHelper.cpp", 213, "PROP_NAME_ALTERNATIVE_CAMERA_NAME"),
    ("NBL/IpintConfiguratorHelper.cpp", 221, "PROP_NAME_CAMERA_TYPE"),
    ("NBL/IpintConfiguratorHelper.cpp", 229, "PROP_NAME_OVERLAY_TEXT_SETTINGS"),
    ("NBL/IpintConfiguratorHelper.cpp", 252, "TELEMETRY_META_PARAMS_MAP"),
    ("NBL/IpintConfiguratorHelper.cpp", 254, "PROP_NAME_DISCRETE_OVER_CONTINOUS"),
    ("NBL/IpintConfiguratorHelper.cpp", 621, "DEFAULT_EXPECTED_FPS = 30"),
    ("NBL/IpintConfiguratorHelper.cpp", 2077, "makeUnitImmutable"),
    ("NBL/IpintConfiguratorHelper.cpp", 2091, "makeUnitOpaque"),
    ("NBL/IpintConfiguratorHelper.cpp", 2098, "clear_status"),
    ("NBL/IpintConfiguratorHelper.cpp", 2821, "GetEnabled() && ch.enabled"),
    ("NBL/IpintConfiguratorHelper.cpp", 2887, "DEFAULT_EXPECTED_FPS"),
    ("NBL/IpintConfiguratorHelper.cpp", 2894, "chEnabled && strmg.enabled"),
    ("NBL/IpintConfiguratorHelper.cpp", 2931, "chEnabled && dtctr.enabled"),
    ("NBL/IpintConfiguratorHelper.cpp", 3061, "TELEMETRY_OFFER"),
    ("NBL/IpintConfiguratorHelper.cpp", 3067, "readOnlyParams"),
    ("NBL/IpintConfiguratorHelper.cpp", 3094, "GetEnabled() && tlmtr.enabled"),
    ("NBL/IpintListUnit.cpp", 63, "picture.defaultFPS"),
    ("NBL/IpintListUnit.cpp", 187, "VIDEO_STREAMING_UNITTYPE"),
    ("NBL/IpintListUnit.cpp", 191, "set_access_point"),
    ("NBL/IpintListUnit.cpp", 192, "vs.enabled"),
    ("NBL/IpintListUnit.cpp", 401, "composeAnalyticsAP"),
    ("NBL/IpintListUnit.cpp", 415, "vd.enabled"),
    ("NBL/IpintListUnit.cpp", 461, "DETECTOR_NAME"),
    ("NBL/IpintListUnit.cpp", 478, "AddDetectorTraits"),
    ("NBL/IpintListUnit.cpp", 487, "PROP_STORYBOARD_REF"),
    ("NBL/IpintListUnit.cpp", 533, "FillPrivacyMaskUnit"),
    ("NBL/IpintListUnit.cpp", 547, "PRIVACY_MASK_UNITTYPE"),
    ("NBL/IpintListUnit.cpp", 576, "composeVideoAP"),
    ("NBL/IpintListUnit.cpp", 588, "DisplayIdDecorator"),
    ("NBL/IpintListUnit.cpp", 602, "set_display_id"),
    ("NBL/IpintListUnit.cpp", 605, "set_access_point"),
    ("NBL/IpintListUnit.cpp", 607, "vc.enabled"),
    ("NBL/IpintListUnit.cpp", 644, "display ID"),
    ("NBL/IpintListUnit.cpp", 657, "DISPLAY_ID"),
    ("NBL/IpintListUnit.cpp", 680, "COMMENT_PROP"),
    ("NBL/IpintListUnit.cpp", 684, "CHANNEL_META_PARAMS_MAP"),
    ("NBL/IpintListUnit.cpp", 712, "vc.streamings"),
    ("NBL/IpintListUnit.cpp", 717, "FillVideoStreamingUnit"),
    ("NBL/IpintListUnit.cpp", 733, "vc.detectors"),
    ("NBL/IpintListUnit.cpp", 745, "FillDetectorUnit"),
    ("NBL/IpintListUnit.cpp", 1115, "composeTelemetryControlAP"),
    ("NBL/IpintListUnit.cpp", 1120, "DisplayIdDecorator"),
    ("NBL/IpintListUnit.cpp", 1123, "set_access_point"),
    ("NBL/IpintListUnit.cpp", 1125, "t.enabled"),
    ("NBL/IpintListUnit.cpp", 1163, "addPublicParams"),
    ("NBL/IpintListUnit.cpp", 1165, "TELEMETRY_META_PARAMS_MAP"),
    ("NBL/DetectorConfigurator.cpp", 333, "addDetectorTraits"),
    ("NBL/DetectorConfigurator.cpp", 342, "DETECTOR_GROUPS"),
    ("NBL/DetectorConfigurator.cpp", 346, "add_traits"),
    ("NBL/DetectorConfigurator.cpp", 499, "isRealtimeRecognitionEnabled"),
    ("NBL/DetectorConfigurator.cpp", 500, "isRecordingObjectsTrackingEnabled"),
    ("NBL/DetectorConfigurator.cpp", 510, "EVENT_TYPES_PROP"),
    ("NBL/DetectorConfigurator.cpp", 511, "DETECTOR_GROUPS_PROP"),
    ("NBL/DetectorConfigurator.cpp", 521, "IS_BIOMETRIC_RECOGNITION_ENABLED_PROP"),
    ("NBL/DetectorConfigurator.cpp", 527, "IS_COLOR_RECOGNITION_ENABLED_PROP"),
    ("NBL/DetectorConfigurator.cpp", 530, "REPORT_IMAGE_DESCRIPTOR_PROP"),
    ("NBL/DetectorConfigurator.cpp", 555, "InitializeExisting"),
    ("NBL/DetectorConfigurator.cpp", 564, "DetectorInfoRef"),
    ("NBL/DetectorConfigurator.cpp", 689, "PrepareListUnit"),
    ("NBL/DetectorConfigurator.cpp", 803, "resp.add_units"),
    ("NBL/DetectorConfigurator.cpp", 805, "set_access_point"),
    ("NBL/DetectorConfigurator.cpp", 810, "GetEnabled"),
    ("NBL/DetectorConfigurator.cpp", 825, "PROP_DETECTOR_TYPE"),
    ("NBL/DetectorConfigurator.cpp", 829, "addDetectorTraits"),
    ("NBL/DetectorConfigurator.cpp", 837, "PROP_CAMERA_REF"),
    ("NBL/DetectorConfigurator.cpp", 978, "ENABLE_REALTIME_RECOGNITION"),
    ("NBL/DetectorConfigurator.cpp", 997, "ENABLE_RECORDING_OBJECTS_TRACKING"),
    ("NBL/DetectorConfigurator.cpp", 1009, "addPublicParams"),
    ("NBL/DetectorConfigurator.cpp", 1016, "AddEventTypesProp"),
    ("NBL/DetectorConfigurator.cpp", 1056, "ListVisualElements"),
    ("NBL/DetectorConfigurator.cpp", 1827, "GetDetectorGroups"),
    ("NBL/DetectorConfigurator.cpp", 1837, "boost::split"),
    ("NBL/DetectorConfigurator.cpp", 1922, "ListVisualElements"),
    ("NBL/DetectorConfigurator.cpp", 3096, '"detector"'),
    ("NBL/DetectorConfigurator.cpp", 3100, "detectorIndex.find"),
    ("NBL/DetectorConfigurator.cpp", 3116, "addDetectorTraits"),
    ("NBL/DetectorConfigurator.cpp", 3187, "AddEventTypesProp"),
    ("NBL/DetectorConfigurator.cpp", 3191, "addStringProp"),
    ("NBLO/src/OffersCache.cpp", 492, 'DETECTOR_GROUPS_PROP = "detector_groups"'),
    ("NBLO/src/OffersCache.cpp", 493, 'DETECTOR_GROUPS = "detectorsGroup"'),
    ("NBL/NodeService.cpp", 285, "Microphone"),
    ("NBL/NodeService.cpp", 287, "HasMicAccess"),
    ("NBL/NodeService.cpp", 306, "Telemetry"),
    ("NBL/NodeService.cpp", 308, "HasPTZAccess"),
    ("NBL/NodeService.cpp", 312, "set_telemetry_priority"),
    ("NBL/NodeService.cpp", 341, "!s.IsEmbedded()"),
    ("NBL/NodeService.cpp", 342, "has_archive_bindings"),
    ("NBL/NodeService.cpp", 344, "hasArchiveAccess"),
    ("NBL/NodeService.cpp", 405, "VideoStreaming"),
    ("NBL/NodeService.cpp", 407, "HasCameraAccess"),
    ("NBL/NodeService.cpp", 418, "Detector"),
    ("NBL/NodeService.cpp", 890, "group_ids"),
    ("NBL/NodeService.cpp", 906, "HasCameraAccess"),
    ("NBL/NodeService.cpp", 913, "groupIds.empty"),
    ("NBL/NodeService.cpp", 919, "camera.GroupIds"),
    ("NBL/NodeService.cpp", 937, "fillCamera"),
    ("NBL/NodeService.cpp", 957, "GetCamerasByComponentsHandler"),
    ("NBL/NodeService.cpp", 977, "FindCameraByComponent"),
    ("NBL/NodeService.cpp", 984, "HasCameraAccess"),
    ("NBL/NodeService.cpp", 999, "fillCamera"),
    ("NBL/NodeService.cpp", 2140, "GetCameraArmState"),
    ("NBL/NodeService.cpp", 2142, "set_camera_access"),
    ("NBL/NodeService.cpp", 2143, "set_armed"),
    ("NBL/NodeService.cpp", 2145, "VIEW_MODE_FULL"),
    ("NBL/NodeService.cpp", 2149, "makeCameraFiller"),
    ("NBL/GroupManager.cpp", 35, "getConfigNames"),
    ("NBL/GroupManager.cpp", 68, "getGroupIds"),
    ("NBL/GroupManager.cpp", 131, "CONF_META_OFFERS"),
    ("NBL/GroupManager.cpp", 489, "ListGroupsHandler"),
    ("NBL/GroupManager.cpp", 518, "BatchGetGroupsHandler"),
    ("NBL/GroupManager.cpp", 574, "copyGroup"),
    ("NBL/GroupManager.cpp", 582, "GetGroupPermissions"),
    ("NBL/TopologyProvider.cpp", 268, "CameraChangedEvent"),
    ("NBL/TopologyProvider.cpp", 272, "addAllComponentEvents"),
    ("NBL/TopologyProvider.cpp", 276, "addGroupMembershipChangedEvents"),
    ("NBL/TopologyProvider.cpp", 289, "addGroupMembershipChangedEvents"),
    ("NBL/TopologyProvider.cpp", 297, "GroupId"),
    ("NBL/TopologyProvider.cpp", 410, "comparing old and new hashes"),
    ("NBL/EventTransform.cpp", 1512, "CameraArmStateEvent"),
    ("NBL/EventTransform.cpp", 1524, "set_state"),
    ("NBL/EventTransform.cpp", 1538, "set_access_point"),
    ("NBL/EventTypeTraits.h", 426, "GroupMembershipChangedEvent"),
    ("NBL/EventTypeTraits.h", 435, "group_id"),
    ("NBL/EventTypeTraits.h", 440, "ObjectActivatedEvent"),
    ("NBL/EventTypeTraits.h", 449, "access_point"),
    ("NBL/StateEventsBroker.cpp", 32, "ObjectActivatedEvent"),
    ("NBL/StateEventsBroker.cpp", 33, "set_is_activated"),
    ("NBL/StateEventsBroker.cpp", 41, "set_access_point"),
    ("NBL/StateEventsBroker.cpp", 62, "SendCachedEvent"),
    ("NBL/StateEventsBroker.cpp", 64, "SendOneShotEvent"),
    ("NBL/StateEventsBroker.cpp", 239, "GetState"),
    ("NBL/StateEventsBroker.cpp", 246, "return false"),
    ("NBL/StateEventsBroker.cpp", 330, "object.GetAccessPoint().empty"),
    ("NBL/StateEventsBroker.cpp", 333, "AVDetector"),
    ("NBL/StateEventsBroker.cpp", 348, "setState"),
    ("NBL/StateEventsBroker.cpp", 424, "removedFromCache = true"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 220, "Connect"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 239, "CopyCache"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 241, "job->Send"),
    ("NCN/include/CommonNotificationCpp/GenericEventSenderJob.h", 152, "void Send"),
    ("NCN/include/CommonNotificationCpp/GenericEventSenderJob.h", 158, "filter(events)"),
    ("NBL/PermissionsChecker.cpp", 226, "castGroupPermissions"),
    ("NBL/PermissionsChecker.cpp", 228, "camera_access"),
    ("NBL/PermissionsChecker.cpp", 240, "telemetry_priority"),
    ("NBL/PermissionsChecker.cpp", 672, "HasCameraAccess"),
    ("NBL/PermissionsChecker.cpp", 676, "GetActiveRoles"),
    ("NBL/PermissionsChecker.cpp", 718, "MONITORING_ON_PROTECTION"),
    ("NBL/PermissionsChecker.cpp", 721, "ArmPrivate"),
    ("NBL/SecurityService.cpp", 824, "fillPermissionInfo"),
    ("NBL/SecurityService.cpp", 831, "HasCameraAccess"),
    ("NBL/SecurityService.cpp", 833, "set_camera_access"),
    ("NBL/SecurityService.cpp", 926, "PermissionInfoPaginationEngine"),
    ("NBL/SecurityService.cpp", 956, "PERMISSION_INFO_PAGE_SIZE"),
    ("NBL/SecurityService.cpp", 996, "fillPermissionInfo"),
    ("NBL/SecurityService.cpp", 4165, "ListObjectPermissionsHandler"),
    ("NBL/SecurityService.cpp", 4172, "USER_RIGHTS_SETUP_ACCESS_DEVICES_RIGHTS_ONLY"),
    ("NBL/SecurityService.cpp", 4219, "role_id"),
    ("NBL/SecurityService.cpp", 4222, "CAMERA_ACCESS_UNSPECIFIED"),
    ("NBL/SecurityService.cpp", 4301, "role_id"),
    ("NBL/SecurityService.cpp", 4305, "rolesVec"),
    ("NBL/ConfigurationService.cpp", 1575, "fillDetectorSimilarUnits"),
    ("NBL/ConfigurationService.cpp", 1601, "ParentDetector"),
    ("NBL/ConfigurationService.cpp", 1606, "fillSimilarUnit"),
    ("NBL/NodesConfigurator.cpp", 212, "UNIT_TYPE_OFFLINE_ANALYTICS"),
    ("NBL/OfflineAnalyticsConfig.cpp", 195, "ListUnit"),
    ("NBL/OfflineAnalyticsConfig.cpp", 208, "UNIT_TYPE_OFFLINE_ANALYTICS"),
    ("NBL/OfflineAnalyticsConfig.cpp", 222, "PROP_STORAGE_SOURCE"),
    ("NBL/IpintTrackerHelper.cpp", 51, "fillAllTrackerUnits"),
    ("NBL/IpintTrackerHelper.cpp", 71, "add_units"),
    ("NBL/FriendlyNameDecorator.cpp", 160, "Camera"),
    ("NBL/FriendlyNameDecorator.cpp", 165, "camera.DisplayName().empty"),
    ("NBL/FriendlyNameDecorator.cpp", 206, "Detector"),
    ("NBL/FriendlyNameDecorator.cpp", 211, "ParentDetector"),
    ("NBL/FriendlyNameDecorator.cpp", 335, "DisplayIdDecorator::Get"),
    ("SDK/ItvDetectorSdk/include/DetectorConstants.h", 74, 'ITV8_DETECTOR_GROUP_MOTION_DETECTOR "MotionDetector"'),
    ("SDK/ItvDetectorSdk/include/DetectorConstants.h", 107, 'ITV8_DETECTOR_GROUP_LPRDETECTOR'),
    ("internal/ngp/cameras.go", 71, "client.ListCameras"),
    ("internal/ngp/cameras.go", 72, "VIEW_MODE_FULL"),
    ("internal/ngp/cameras.go", 109, "func convertCamera"),
    ("internal/ngp/cameras.go", 119, "GetGroupIds"),
    ("internal/ngp/cameras.go", 121, "GetIsActivated"),
    ("internal/ngp/cameras.go", 122, "GetPtzs"),
    ("internal/ngp/cameras.go", 123, "GetCameraAccess"),
    ("internal/ngp/cameras.go", 125, "GetVideoStreams"),
    ("internal/ngp/cameras.go", 134, "GetDetectors"),
    ("internal/ngp/cameras.go", 142, "GetGroups"),
    ("internal/index/load.go", 172, "src.ListCameras"),
    ("internal/index/load.go", 185, "loadChannelBatch"),
    ("internal/index/load.go", 186, "applyDetectorGroups"),
    ("internal/index/load.go", 202, "deviceSource"),
    ("internal/index/load.go", 225, "slog.Warn"),
    ("internal/index/load.go", 236, "devices[i].Properties"),
    ("internal/index/load.go", 350, "func applyDetectorGroups"),
    ("internal/index/build.go", 264, "К-20"),
]

REQUIRED = [
    "## 1. Н-43.1.",
    "## 2. Н-43.2.",
    "## 3. Н-43.3.",
    "## 4. Н-43.4.",
    "## 5. Итог для планировщика",
    "ConfigurationService `ListUnits*` | GroupManager | События | Только DomainService",
    "**Можно ли убрать `ListCameras` из `internal/index/load.go:164-186`: нет",
    "`VIEW_MODE_NO_CHILD_OBJECTS`",
    "`traits.detectorsGroup`",
    "DetectorsGroupFromString",
    "GroupMembershipChangedEvent",
    "ObjectActivatedEvent",
    "GetCamerasByComponents",
]

READ_FIELDS = {
    "Camera": {
        "access_point", "display_name", "display_id", "ip_address", "port",
        "camera_access", "vendor", "model", "video_streams", "ptzs", "detectors",
        "group_ids", "is_activated", "enabled", "device_id",
    },
    "VideoStreaming": {"stream_acess_point", "enabled", "display_name", "display_id", "fps"},
    "Detector": {"access_point", "display_name", "display_id", "type", "enabled", "groups"},
    "Telemetry": set(),
}


def expand(path):
    for key in sorted(ABBR, key=len, reverse=True):
        if path.startswith(key + "/"):
            return ABBR[key] + path[len(key):]
    return path


def read(rel):
    with open(os.path.join(ROOT, expand(rel)), encoding="utf-8", errors="replace") as f:
        return f.read().splitlines()


def anchors():
    print("== Опорные утверждения ==")
    bad = 0
    for path, line, expected in ANCHORS:
        lines = read(path)
        got = lines[line - 1] if line <= len(lines) else ""
        ok = expected in got
        bad += not ok
        suffix = "" if ok else f" | есть: {got.strip()[:100]}"
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {expected}{suffix}")
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def required(note):
    print("== Обязательные фрагменты ==")
    bad = 0
    for fragment in REQUIRED:
        ok = fragment in note
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {fragment}")
    print(f"Всего обязательных фрагментов: {len(REQUIRED)}, расхождений: {bad}\n")
    return bad


def proto_fields(message):
    lines = read(DOMAIN_PROTO)
    start = next(i for i, line in enumerate(lines) if re.fullmatch(rf"message\s+{message}\s*", line.strip()))
    depth = 0
    begun = False
    result = []
    field_re = re.compile(r"(?:repeated\s+)?[A-Za-z_][\w.]*\s+([A-Za-z_]\w*)\s*=\s*\d+")
    for raw in lines[start:]:
        line = raw.split("//", 1)[0]
        if not begun:
            if "{" in line:
                begun = True
                depth = 1
            continue
        match = field_re.search(line)
        if depth == 1 and match:
            result.append(match.group(1))
        depth += line.count("{") - line.count("}")
        if depth == 0:
            break
    return result


def fields(note):
    print("== Покрытие полей proto ==")
    bad = 0
    total = read_total = 0
    for message in ("Camera", "VideoStreaming", "Detector", "Telemetry"):
        expected = proto_fields(message)
        rows = {}
        for field in expected:
            matches = list(re.finditer(rf"^\|\s*`{message}\.{re.escape(field)}`\s*\|(.*)$", note, re.M))
            rows[field] = matches
            if len(matches) != 1:
                bad += 1
                print(f"[НЕТ] {message}.{field}: строк в таблицах {len(matches)}")
        read_found = set()
        for field, matches in rows.items():
            if len(matches) == 1 and "•" in matches[0].group(0).split("|")[2]:
                read_found.add(field)
        missing_marks = READ_FIELDS[message] - read_found
        extra_marks = read_found - READ_FIELDS[message]
        bad += bool(missing_marks) + bool(extra_marks)
        if missing_marks:
            print(f"[НЕТ] {message}: не отмечены читаемые поля {sorted(missing_marks)}")
        if extra_marks:
            print(f"[НЕТ] {message}: лишние отметки чтения {sorted(extra_marks)}")
        total += len(expected)
        read_total += len(read_found)
        print(f"{message}: полей {len(expected)}, строк {sum(len(v) for v in rows.values())}, читает бакенд {len(read_found)}")
    print(f"Всего полей: {total}, отмечено читаемых: {read_total}, расхождений: {bad}\n")
    return bad


def links(note):
    print("== Ссылки заметки ==")
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for number, line in enumerate(note.splitlines(), 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            first, last_line = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            filename = os.path.join(ROOT, last)
            if not os.path.isfile(filename):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            lines = read(last)
            if last_line > len(lines) or first > last_line or first < 1:
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{first}-{last_line} (строк {len(lines)})")
                continue
            print(f"заметка:{number} {last}:{first}{'-' + str(last_line) if last_line != first else ''} | {lines[first - 1].strip()[:100]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}\n")
    return bad


if __name__ == "__main__":
    note_text = open(NOTE, encoding="utf-8").read()
    failures = anchors() + required(note_text) + fields(note_text) + links(note_text)
    print(f"ИТОГ: расхождений {failures}")
    raise SystemExit(bool(failures))
