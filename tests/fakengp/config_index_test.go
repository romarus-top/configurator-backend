package fakengp

import (
	"testing"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

func TestConfigIndexStorageAccessPoints(t *testing.T) {
	store, err := LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := New(Options{Password: "secret"})
	server.mu.Lock()
	defer server.mu.Unlock()
	idx := server.configIndex(store)
	for uid, storage := range idx.byStorage {
		if got := idx.storageByAP[uid+"/MultimediaStorage"]; got != storage {
			t.Fatalf("точка доступа хранилища %s не сопоставлена", uid)
		}
	}
}

func TestConfigIndexAddDeviceKeepsCachedIndex(t *testing.T) {
	store, err := LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := New(Options{Password: "secret"})
	if err := server.Load(store); err != nil {
		t.Fatal(err)
	}
	server.mu.Lock()
	defer server.mu.Unlock()
	before := server.configIndex(store)
	parent := &configpb.Unit{Uid: "hosts/20000001-0000-4000-8000-000000000000", Units: []*configpb.Unit{{
		Type: "DeviceIpint", Properties: []*configpb.Property{
			{Id: "vendor", Value: &configpb.Property_ValueString{ValueString: "ACME"}},
			{Id: "model", Value: &configpb.Property_ValueString{ValueString: "Camera1"}},
			{Id: "display_id", Value: &configpb.Property_ValueString{ValueString: "cache-index"}},
		},
	}}}
	resp := &configpb.ChangeConfigResponse{}
	server.addDeviceLocked(resp, parent, parent.Units[0])
	if len(resp.Failed) != 0 || len(resp.Added) != 1 {
		t.Fatalf("создание: %+v", resp)
	}
	after := server.configIndex(store)
	if before != after {
		t.Fatal("создание камеры заново построило configIndex")
	}
	camera := after.byDevice[resp.Added[0]]
	if camera == nil || after.byVideoAP[camera.VideoAP] != camera {
		t.Fatal("в сохранённом configIndex нет новой камеры")
	}
}
