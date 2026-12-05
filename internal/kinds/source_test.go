package kinds

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestUnsourcedPropertiesReadOnly(t *testing.T) {
	data, err := os.ReadFile("data/kinds.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog fixtureCatalog
	if err := json.Unmarshal(data, &catalog); err != nil {
		t.Fatal(err)
	}

	sourcedReadOnly := map[string]bool{
		"server.allocated":           true,
		"server.version":             true,
		"server.clientVersion":       true,
		"server.driversPackVersion":  true,
		"server.detectorPackVersion": true,
		"server.hostname":            true,
		"server.state":               true,
		"server.stateText":           true,
		"server.logLevel":            true,
		"camera.codec":               true,
		"camera.ptz":                 true,
		"camera.ptzEnabled":          true,
		"camera.presetMax":           true,
		"camera.presets":             true,
		"stream.codec":               true,
		"stream.streamId":            true,
		// ADR-018, правка Т1и: логин тома NAS читается из user, правки тома NAS на NGP нет.
		"volume.login":    true,
		"storage.enabled": true,
	}
	for _, kind := range catalog.Items {
		for name, raw := range kind.Schema.Properties {
			property := decodeFixtureProperty(t, raw)
			source, ok := Source(kind.Kind, name)
			if !ok {
				if !property.ReadOnly && !property.WriteOnly {
					t.Errorf("%s.%s не имеет источника и не помечено readOnly или writeOnly", kind.Kind, name)
				}
				continue
			}
			if source.SecretPresence {
				if !property.WriteOnly {
					t.Errorf("%s.%s является признаком секрета, но не writeOnly", kind.Kind, name)
				}
				if Allowed(kind.Kind, name) {
					t.Errorf("%s.%s: признак секрета не должен разрешать копирование значения", kind.Kind, name)
				}
				continue
			}
			if property.ReadOnly && !sourcedReadOnly[kind.Kind+"."+name] {
				t.Errorf("%s.%s имеет источник, но неожиданно readOnly", kind.Kind, name)
			}
		}
	}
}

func TestSourcesMatchNGP(t *testing.T) {
	want := map[string]PropertySource{
		"camera.identifier":           {From: "index", Name: "display_id"},
		"camera.ip":                   {From: "index", Name: "ip_address"},
		"camera.port":                 {From: "index", Name: "port"},
		"camera.vendor":               {From: "index", Name: "vendor"},
		"camera.model":                {From: "index", Name: "model"},
		"camera.enabled":              {From: "index", Name: "enabled"},
		"camera.serverId":             {From: "index", Name: "device_id"},
		"camera.videoChannel":         {From: "videoChannel", Name: "channel_id"},
		"camera.firmware":             {From: "device", Name: "firmware"},
		"camera.mac":                  {From: "device", Name: "mac_address"},
		"camera.lat":                  {From: "device", Name: "geoLocationLatitude"},
		"camera.lon":                  {From: "device", Name: "geoLocationLongitude"},
		"camera.azimuth":              {From: "device", Name: "geoLocationAzimuth"},
		"camera.fps":                  {From: "stream", Name: "fps"},
		"camera.res":                  {From: "stream", Name: "resolution"},
		"camera.codec":                {From: "stream", Name: "videoCodec"},
		"camera.archiveId":            {From: "archiveBinding", Name: "archive_ref"},
		"camera.extraArchives":        {From: "archiveBinding", Name: "archive_ref"},
		"camera.retentionDays":        {From: "archiveBinding", Name: "day_depth"},
		"camera.preRecordSec":         {From: "archiveBinding", Name: "prerecord_sec"},
		"camera.stream":               {From: "archiveBinding", Name: "stream_index"},
		"camera.recordMode":           {From: "archiveBinding", Name: "constant_recording"},
		"camera.replicaFrom":          {From: "archiveBinding", Name: "origin"},
		"camera.decimation":           {From: "archiveBinding", Name: "specific_fps"},
		"camera.privacyMasks":         {From: "privacyMask", Name: "privacy_mask"},
		"camera.ptz":                  {From: "Telemetry", Name: "Telemetry"},
		"camera.ptzEnabled":           {From: "Telemetry", Name: "enabled"},
		"camera.presetMax":            {From: "Telemetry", Name: "maximum_preset_count"},
		"camera.presets":              {From: "Telemetry", Name: "GetPresetsInfo"},
		"camera.password":             {Name: "password", SecretPresence: true},
		"camera.login":                {From: "device", Name: "user"},
		"camera.short":                {From: "serviceData", Name: "short"},
		"camera.recordDetectorIds":    {From: "serviceData", Name: "recordDetectorIds"},
		"server.allocated":            {From: "index", Name: "free_nodes"},
		"server.version":              {From: "index", Name: "server_version"},
		"server.clientVersion":        {From: "index", Name: "server_version"},
		"server.driversPackVersion":   {From: "index", Name: "addon__IPDriverPack"},
		"server.detectorPackVersion":  {From: "index", Name: "addon__DetectorPack"},
		"server.hostname":             {From: "index", Name: "computer_name"},
		"server.state":                {From: "index", Name: "state"},
		"server.stateText":            {From: "index", Name: "state"},
		"server.logLevel":             {From: "index", Name: "log_level"},
		"det.enabled":                 {From: "detector", Name: "enabled"},
		"det.detectorKind":            {From: "detector", Name: "groups"},
		"det.serverId":                {From: "index", Name: "parent"},
		"archive.local.retentionDays": {From: "index", Name: "day_depth"},
		"archive.local.storage":       {From: "index", Name: "storage_type"},
		"storage.enabled":             {From: "index", Name: "enabled"},
		"storage.replication":         {From: "serviceData", Name: "replication"},
		"stream.streamId":             {From: "stream", Name: "stream_index"},
		"stream.fps":                  {From: "stream", Name: "fps"},
		"stream.res":                  {From: "stream", Name: "resolution"},
		"stream.codec":                {From: "stream", Name: "videoCodec"},
		"volume.password":             {Name: "password", SecretPresence: true},
		"volume.login":                {From: "index", Name: "user"},
		"volume.writeStopped":         {From: "index", Name: "readonly"},
		"volume.encrypted":            {From: "index", Name: "aes_key_hex"},
		"volume.encryptionKey":        {Name: "aes_key_hex", SecretPresence: true},
		"eventsrc.enabled":            {From: "index", Name: "enabled"},
		"eventsrc.serverId":           {From: "index", Name: "parent"},
	}

	for key, expected := range want {
		t.Run(key, func(t *testing.T) {
			kind, name := splitSourceKey(t, key)
			got, ok := Source(kind, name)
			if !ok {
				t.Fatal("источник не найден")
			}
			if !reflect.DeepEqual(got, expected) {
				t.Errorf("Source(%q, %q) = %+v; ожидалось %+v", kind, name, got, expected)
			}
		})
	}
	for _, entry := range sourceEntries {
		key := entry.kind + "." + entry.prop
		if _, ok := want[key]; !ok {
			t.Errorf("в таблице есть неожиданный источник %s", key)
		}
	}
}

func TestSecretsHavePresenceWithoutValueSource(t *testing.T) {
	for _, item := range []struct {
		kind string
		name string
	}{
		{kind: "camera", name: "password"},
		{kind: "volume", name: "password"},
	} {
		source, ok := Source(item.kind, item.name)
		if !ok || !source.SecretPresence || source.From != "" || source.Name != "password" {
			t.Errorf("Source(%q, %q) = %+v, %v; ожидался только признак заданного пароля", item.kind, item.name, source, ok)
		}
		if Allowed(item.kind, item.name) {
			t.Errorf("Allowed(%q, %q) = true; значение секрета копировать нельзя", item.kind, item.name)
		}
	}
	if _, ok := Source("volume", "secret"); ok {
		t.Error("volume.secret не должен копироваться")
	}
}

func TestOfStreamMapping(t *testing.T) {
	if got, ok := Of("Streaming"); !ok || got != "stream" {
		t.Errorf("Of(Streaming) = %q, %v; ожидалось stream, true", got, ok)
	}
}

func splitSourceKey(t *testing.T, key string) (string, string) {
	t.Helper()
	for _, kind := range fixtureKindOrder {
		prefix := kind + "."
		if len(key) > len(prefix) && key[:len(prefix)] == prefix {
			return kind, key[len(prefix):]
		}
	}
	t.Fatalf("неизвестный вид в ключе %q", key)
	return "", ""
}

// План 2.1: камера также правит привязки и поля записи, поток — name/res/fps, том — writeStopped.
func TestWritable(t *testing.T) {
	want := []string{"name", "short", "identifier", "login", "password", "recordDetectorIds", "res", "fps", "stream", "privacyMasks", "archiveId", "recordMode", "replicaFrom", "extraArchives", "preRecordSec", "retentionDays", "decimation"}
	if got := Writable("camera"); !reflect.DeepEqual(got, want) {
		t.Errorf("Writable(camera) = %v; ожидалось %v", got, want)
	}
	if got := Writable("det"); !reflect.DeepEqual(got, []string{"name"}) {
		t.Errorf("Writable(det) = %v; ожидалось [name]", got)
	}
	// План 3.1, раздел 3.4: домен переименовывается.
	if got := Writable("domain"); !reflect.DeepEqual(got, []string{"name"}) {
		t.Errorf("Writable(domain) = %v; ожидалось [name]", got)
	}
	for _, kind := range []string{"server", "folder", "archive.local"} {
		got := Writable(kind)
		if got == nil || len(got) != 0 {
			t.Errorf("Writable(%s) = %#v; ожидался пустой срез", kind, got)
		}
	}
	if got := Writable("volume"); !reflect.DeepEqual(got, []string{"writeStopped", "encrypted", "encryptionKey"}) {
		t.Errorf("Writable(volume) = %v", got)
	}
	if got := Writable("storage"); !reflect.DeepEqual(got, []string{"replication"}) {
		t.Errorf("Writable(storage) = %v", got)
	}
	if got := Writable("stream"); !reflect.DeepEqual(got, []string{"name", "res", "fps"}) {
		t.Errorf("Writable(stream) = %v", got)
	}
	got := Writable("camera")
	got[0] = "x"
	if Writable("camera")[0] != "name" {
		t.Error("Writable отдаёт общий срез: вызывающий код может его испортить")
	}
}
