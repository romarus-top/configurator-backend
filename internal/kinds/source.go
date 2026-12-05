package kinds

import "math"

const (
	SourceDevice         = "device"
	SourceVideoChannel   = "videoChannel"
	SourceStream         = "stream"
	SourceArchiveBinding = "archiveBinding"
	SourcePrivacyMask    = "privacyMask"
	SourceDetector       = "detector"
	SourceTelemetry      = "Telemetry"
	SourceIndex          = "index"
	// SourceServiceData — запись бакенда в SharedKV `configurator/units/<uid>`, поле props (ADR-007).
	SourceServiceData = "serviceData"
)

type PropertySource struct {
	From           string
	Name           string
	SecretPresence bool
}

type sourceEntry struct {
	kind   string
	prop   string
	source PropertySource
}

var sourceEntries = []sourceEntry{
	{kind: "camera", prop: "identifier", source: PropertySource{From: SourceIndex, Name: "display_id"}},                     // NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:330
	{kind: "camera", prop: "ip", source: PropertySource{From: SourceIndex, Name: "ip_address"}},                             // NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:331
	{kind: "camera", prop: "port", source: PropertySource{From: SourceIndex, Name: "port"}},                                 // NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:332
	{kind: "camera", prop: "vendor", source: PropertySource{From: SourceIndex, Name: "vendor"}},                             // NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:334
	{kind: "camera", prop: "model", source: PropertySource{From: SourceIndex, Name: "model"}},                               // NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:335
	{kind: "camera", prop: "enabled", source: PropertySource{From: SourceIndex, Name: "enabled"}},                           // NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:365
	{kind: "camera", prop: "serverId", source: PropertySource{From: SourceIndex, Name: "device_id"}},                        // NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:385
	{kind: "camera", prop: "videoChannel", source: PropertySource{From: SourceVideoChannel, Name: "channel_id"}},            // NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:634
	{kind: "camera", prop: "firmware", source: PropertySource{From: SourceDevice, Name: "firmware"}},                        // NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator_DeviceProperties.cpp:112
	{kind: "camera", prop: "mac", source: PropertySource{From: SourceDevice, Name: "mac_address"}},                          // NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator_DeviceProperties.cpp:113
	{kind: "camera", prop: "lat", source: PropertySource{From: SourceDevice, Name: "geoLocationLatitude"}},                  // NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:3736
	{kind: "camera", prop: "lon", source: PropertySource{From: SourceDevice, Name: "geoLocationLongitude"}},                 // NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:3750
	{kind: "camera", prop: "azimuth", source: PropertySource{From: SourceDevice, Name: "geoLocationAzimuth"}},               // NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:3764
	{kind: "camera", prop: "fps", source: PropertySource{From: SourceStream, Name: "fps"}},                                  // NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:65
	{kind: "camera", prop: "res", source: PropertySource{From: SourceStream, Name: "resolution"}},                           // NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:104
	{kind: "camera", prop: "codec", source: PropertySource{From: SourceStream, Name: "videoCodec"}},                         // NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:241
	{kind: "camera", prop: "archiveId", source: PropertySource{From: SourceArchiveBinding, Name: "archive_ref"}},            // NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:715
	{kind: "camera", prop: "extraArchives", source: PropertySource{From: SourceArchiveBinding, Name: "archive_ref"}},        // NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:715
	{kind: "camera", prop: "retentionDays", source: PropertySource{From: SourceArchiveBinding, Name: "day_depth"}},          // NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:593
	{kind: "camera", prop: "preRecordSec", source: PropertySource{From: SourceArchiveBinding, Name: "prerecord_sec"}},       // NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:587
	{kind: "camera", prop: "stream", source: PropertySource{From: SourceArchiveBinding, Name: "stream_index"}},              // NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:621-622
	{kind: "camera", prop: "recordMode", source: PropertySource{From: SourceArchiveBinding, Name: "constant_recording"}},    // NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:625
	{kind: "camera", prop: "replicaFrom", source: PropertySource{From: SourceArchiveBinding, Name: "origin"}},               // NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1908-1934
	{kind: "camera", prop: "decimation", source: PropertySource{From: SourceArchiveBinding, Name: "specific_fps"}},          // NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:199-255
	{kind: "camera", prop: "privacyMasks", source: PropertySource{From: SourcePrivacyMask, Name: "privacy_mask"}},           // NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:533-560
	{kind: "camera", prop: "ptz", source: PropertySource{From: SourceTelemetry, Name: "Telemetry"}},                         // NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:1853
	{kind: "camera", prop: "ptzEnabled", source: PropertySource{From: SourceTelemetry, Name: "enabled"}},                    // NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:111-117
	{kind: "camera", prop: "presetMax", source: PropertySource{From: SourceTelemetry, Name: "maximum_preset_count"}},        // NGP: ../ngp.axxon/BL/NativeBL/ComponentConverter.cpp:526-530
	{kind: "camera", prop: "presets", source: PropertySource{From: SourceTelemetry, Name: "GetPresetsInfo"}},                // NGP: ../ngp.axxon/BL/NativeBL/TelemetryService.cpp:1162-1218
	{kind: "camera", prop: "password", source: PropertySource{Name: "password", SecretPresence: true}},                      // NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator_DeviceProperties.cpp:123
	{kind: "camera", prop: "login", source: PropertySource{From: SourceDevice, Name: "user"}},                               // NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator_DeviceProperties.cpp:122
	{kind: "camera", prop: "short", source: PropertySource{From: SourceServiceData, Name: "short"}},                         // ADR-007: у short нет источника в NGP
	{kind: "camera", prop: "recordDetectorIds", source: PropertySource{From: SourceServiceData, Name: "recordDetectorIds"}}, // ADR-007: служебная связь камеры с детекторами
	{kind: "server", prop: "allocated", source: PropertySource{From: SourceIndex, Name: "free_nodes"}},                      // NGP: ../ngp.axxon/BL/NativeBL/DomainManager.cpp:111
	{kind: "server", prop: "version", source: PropertySource{From: SourceIndex, Name: "server_version"}},                    // NGP: ../ngp.axxon/BL/NativeBL/DomainService.cpp:429-461
	{kind: "server", prop: "clientVersion", source: PropertySource{From: SourceIndex, Name: "server_version"}},              // В-118: отдельной версии клиента у NGP нет
	{kind: "server", prop: "driversPackVersion", source: PropertySource{From: SourceIndex, Name: "addon__IPDriverPack"}},    // NGP: ../ngp.axxon/mmss/HttpPlugin/CommonPlugin.cpp:29-30
	{kind: "server", prop: "detectorPackVersion", source: PropertySource{From: SourceIndex, Name: "addon__DetectorPack"}},   // NGP: ../ngp.axxon/mmss/HttpPlugin/CommonPlugin.cpp:29-30
	{kind: "server", prop: "hostname", source: PropertySource{From: SourceIndex, Name: "computer_name"}},                    // NGP: ../ngp.axxon/BL/NativeBL/DomainService.cpp:456-461
	{kind: "server", prop: "state", source: PropertySource{From: SourceIndex, Name: "state"}},                               // NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:56-68
	{kind: "server", prop: "stateText", source: PropertySource{From: SourceIndex, Name: "state"}},                           // Проекция бакенда: план 3.1, раздел 3.5
	{kind: "server", prop: "logLevel", source: PropertySource{From: SourceIndex, Name: "log_level"}},                        // NGP: ../ngp.axxon/BL/NativeBL/ServerSettings.cpp:93-115
	{kind: "det", prop: "enabled", source: PropertySource{From: SourceDetector, Name: "enabled"}},                           // NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:3091
	{kind: "det", prop: "detectorKind", source: PropertySource{From: SourceDetector, Name: "groups"}},                       // NGP: ../ngp.axxon/BL/NativeBL/ComponentConverter.cpp:715
	{kind: "det", prop: "serverId", source: PropertySource{From: SourceIndex, Name: "parent"}},                              // NGP: ../ngp.axxon/BL/NativeBL/NodesConfigurator.cpp:173
	{kind: "eventsrc", prop: "enabled", source: PropertySource{From: SourceIndex, Name: "enabled"}},                         // NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:1793 — enabled у TextEventSource
	{kind: "eventsrc", prop: "serverId", source: PropertySource{From: SourceIndex, Name: "parent"}},                         // NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:1810 — источник внутри DeviceIpint узла
	{kind: "archive.local", prop: "retentionDays", source: PropertySource{From: SourceIndex, Name: "day_depth"}},            // NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:927
	{kind: "archive.local", prop: "storage", source: PropertySource{From: SourceIndex, Name: "storage_type"}},               // NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:924
	{kind: "storage", prop: "enabled", source: PropertySource{From: SourceIndex, Name: "enabled"}},                          // NGP: EmbeddedStorage.enabled
	{kind: "storage", prop: "replication", source: PropertySource{From: SourceServiceData, Name: "replication"}},            // ADR-007: агрегат и память настроек edge
	{kind: "stream", prop: "streamId", source: PropertySource{From: SourceStream, Name: "stream_index"}},                    // NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:201-202 — строка, как stream_index привязки (СП-2); streaming_id — целое
	{kind: "stream", prop: "fps", source: PropertySource{From: SourceStream, Name: "fps"}},                                  // NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:65
	{kind: "stream", prop: "res", source: PropertySource{From: SourceStream, Name: "resolution"}},                           // NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:104
	{kind: "stream", prop: "codec", source: PropertySource{From: SourceStream, Name: "videoCodec"}},                         // NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:241
	{kind: "volume", prop: "password", source: PropertySource{Name: "password", SecretPresence: true}},                      // NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1965
	{kind: "volume", prop: "login", source: PropertySource{From: SourceIndex, Name: "user"}},                                // NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1964; у object-тома — connection_params.user
	{kind: "volume", prop: "writeStopped", source: PropertySource{From: SourceIndex, Name: "readonly"}},                     // NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1970,1990
	{kind: "volume", prop: "encrypted", source: PropertySource{From: SourceIndex, Name: "aes_key_hex"}},                     // NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:83, :1474; непустой ключ — том зашифрован (стенд-2.1-пробы.md:150)
	{kind: "volume", prop: "encryptionKey", source: PropertySource{Name: "aes_key_hex", SecretPresence: true}},              // NGP: там же; значение NGP хранит не то, что задано (стенд-2.1-пробы.md:150), поэтому только признак
}

var sources = func() map[string]map[string]PropertySource {
	result := make(map[string]map[string]PropertySource)
	for _, entry := range sourceEntries {
		byProperty := result[entry.kind]
		if byProperty == nil {
			byProperty = make(map[string]PropertySource)
			result[entry.kind] = byProperty
		}
		byProperty[entry.prop] = entry.source
	}
	return result
}()

var ngpTypes = map[string]string{
	"Domain":            "domain",
	"Node":              "server",
	"Group":             "folder",
	"domain.Camera":     "camera",
	"Streaming":         "stream", // NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:187
	"AVDetector":        "det",
	"EmbeddedStorage":   "storage",
	"MultimediaStorage": "archive.local",
	"ArchiveVolume":     "volume",
	"TextEventSource":   "eventsrc", // NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:94
}

func Source(kind, prop string) (PropertySource, bool) {
	source, ok := sources[kind][prop]
	return source, ok
}

// NGPStreamValue приводит значение свойства потока к типу, который NGP применяет. fps потока
// NGP хранит как int32 (../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:65) и значение double
// в ChangeConfig молча пропускает (стенд 2026-11-28, А-24-1); дробный fps округляется.
func NGPStreamValue(prop string, value any) any {
	if prop != "fps" {
		return value
	}
	switch v := value.(type) {
	case float64:
		return int32(math.Round(v))
	case int:
		return int32(v)
	case int64:
		return int32(v)
	}
	return value
}
