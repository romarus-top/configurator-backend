package main

import (
	"reflect"
	"testing"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	"configurator-backend/internal/ngp"
)

func TestP21VolPhaseSet(t *testing.T) {
	if got := p21VolPhaseSet(""); len(got) != 0 {
		t.Fatalf("без явного списка выбраны фазы %v", got)
	}
	want := map[string]bool{"vol21attach": true, "vol21aes": true, "vol21rm": true}
	if got := p21VolPhaseSet(" vol21attach,vol21aes,,vol21attach,unknown,vol21rm "); !reflect.DeepEqual(got, want) {
		t.Fatalf("выбранные фазы %v, ждали %v", got, want)
	}
}

func TestP21VolPropsAttach(t *testing.T) {
	props := p21VolProps("object", "/mnt/diskf/t21v-a-7", 0, false, "", "")
	if _, ok := props["volume_size"]; ok {
		t.Fatal("подключение без форматирования не должно задавать volume_size")
	}
	if got := props["format"]; got != false {
		t.Fatalf("format=%v, ждали false", got)
	}
	nested, ok := props["volume_type"].(ngp.Nested)
	if !ok || nested.Value != "object" {
		t.Fatalf("volume_type=%#v", props["volume_type"])
	}
	params, ok := nested.Props["connection_params"].(ngp.PropGroup)
	if !ok || params["path"] != "/mnt/diskf/t21v-a-7" || params["schema"] != "file" {
		t.Fatalf("connection_params=%#v", nested.Props["connection_params"])
	}
	if got := nested.Props["label"]; got != "" {
		t.Fatalf("label=%v, ждали явную пустую метку", got)
	}
}

func TestP21VolPropsFormatAES(t *testing.T) {
	const key = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	props := p21VolProps("object", "/mnt/diskf/t21v-e-7", t1GiB, true, "метка", key)
	if props["format"] != true || props["volume_size"] != uint64(t1GiB) || props["aes_key_hex"] != key {
		t.Fatalf("свойства тома=%#v", props)
	}
	nested := props["volume_type"].(ngp.Nested)
	if nested.Props["label"] != "метка" {
		t.Fatalf("label=%#v", nested.Props["label"])
	}
}

func TestP21VolRemoveUnit(t *testing.T) {
	keep := p21VolRemoveUnit("hosts/Node1/MultimediaStorage.T21vK7/ArchiveVolume.1", "ArchiveVolume", true)
	if len(keep.GetProperties()) != 0 {
		t.Fatalf("при keepFiles=true флаги не нужны: %v", keep.GetProperties())
	}
	erase := p21VolRemoveUnit("hosts/Node1/MultimediaStorage.T21vK7", "MultimediaStorage", false)
	values := map[string]bool{}
	for _, p := range erase.GetProperties() {
		values[p.GetId()] = p.GetValue().(*configpb.Property_ValueBool).ValueBool
	}
	if !values["remove_file"] || !values["erase_volume_data"] || len(values) != 2 {
		t.Fatalf("при keepFiles=false ждали оба флага: %v", values)
	}
}

func TestP21VolMine(t *testing.T) {
	for _, uid := range []string{
		"hosts/Node1/MultimediaStorage.T21vA7",
		"hosts/Node1/MultimediaStorage.T21vrm7",
	} {
		if !p21VolMine(uid) {
			t.Errorf("пробное хранилище не распознано: %s", uid)
		}
	}
	for _, uid := range []string{
		"hosts/Node1/MultimediaStorage.AliceBlue",
		"hosts/Node1/MultimediaStorage.T21vA7/ArchiveVolume.1",
		"hosts/Node2/MultimediaStorage.T21vA7",
		"hosts/Node1/DeviceIpint.T21vA7",
	} {
		if p21VolMine(uid) {
			t.Errorf("чужой объект выбран для уборки: %s", uid)
		}
	}
}
