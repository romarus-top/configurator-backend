package fakengp_test

import (
	"slices"
	"testing"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	discoverypb "configurator-backend/gen/ngp/axxonsoft/bl/discovery"
)

func discoveryDevicesPatch() []byte {
	return []byte(`{"network":[
		{"domainIds":["10000001-0000-4000-8000-000000000000"],"serverIds":["20000001-0000-4000-8000-000000000000"],"type":"camera","ip":"192.0.2.21","port":8080,"mac":"00:00:00:00:00:21","vendor":"Alpha","model":"Cam","firmware":"fw-1","driver":"AlphaDrv","support":"ok"},
		{"domainIds":["10000001-0000-4000-8000-000000000000"],"serverIds":["20000001-0000-4000-8000-000000000000"],"category":"acfa","type":"acfa","ip":"192.0.2.22","port":4000,"mac":"00:00:00:00:00:22","vendor":"Access","model":"Door","support":"manual"},
		{"domainIds":["10000001-0000-4000-8000-000000000000"],"serverIds":["20000004-0000-4000-8000-000000000000"],"category":"textEvent","type":"eventsrc","ip":"192.0.2.23","port":9100,"mac":"00:00:00:00:00:23","vendor":"POS","model":"Text","support":"ok"},
		{"domainIds":["10000001-0000-4000-8000-000000000000"],"serverIds":["20000004-0000-4000-8000-000000000000"],"type":"ipsrv","ip":"192.0.2.24","port":80,"mac":"00:00:00:00:00:24","vendor":"Multi","model":"Four","support":"manual"},
		{"domainIds":["10000001-0000-4000-8000-000000000000"],"serverIds":["20000004-0000-4000-8000-000000000000"],"type":"camera","ip":"192.0.2.25","port":80,"mac":"00:00:00:00:00:25","vendor":"Unknown","model":"Unknown","support":"bad"},
		{"domainIds":["another-domain"],"serverIds":["20000004-0000-4000-8000-000000000000"],"type":"camera","ip":"192.0.2.99","port":80,"mac":"00:00:00:00:00:99","vendor":"WrongDomain","model":"Hidden","support":"ok"}
	]}`)
}

func completedDevices(t *testing.T, client discoverypb.DiscoveryServiceClient, token, node string) []*discoverypb.DeviceDescription {
	t.Helper()
	startDiscovery(t, client, token, node)
	stream, cancel := progressStream(t, client, token, node)
	defer cancel()
	for {
		packet := recvProgress(t, stream)
		if packet.GetState() == discoverypb.EProgressState_PROGRESS_STATE_COMPLETED {
			return packet.GetDeviceDescription()
		}
	}
}

func TestDiscoveryDevicesByNodeCategoriesAndSupport(t *testing.T) {
	_, _, client, token := newDiscoveryEnv(t, discoveryDevicesPatch(), `{"toolMs":5,"watchdogMs":1000}`)
	node1 := completedDevices(t, client, token, discoveryNode1)
	node2 := completedDevices(t, client, token, discoveryNode2)
	if len(node1) != 2 || len(node2) != 3 {
		t.Fatalf("находок по узлам = %d/%d, ожидали 2/3", len(node1), len(node2))
	}

	camera := node1[0]
	if camera.GetIpAddress() != "192.0.2.21" || camera.GetIpPort() != 8080 || camera.GetMacAddress() != "00:00:00:00:00:21" ||
		camera.GetVendor() != "Alpha" || camera.GetModel() != "Cam" || camera.GetFirmwareVersion() != "fw-1" || camera.GetDriver() != "AlphaDrv" {
		t.Fatalf("поля находки = %v", camera)
	}
	if camera.GetSupportMode() != discoverypb.ESupportMode_FULL_SUPPORT || !slices.Equal(camera.GetCategories(), []discoverypb.EDeviceCategory{discoverypb.EDeviceCategory_IP_DEVICE}) {
		t.Fatalf("камера: support=%v categories=%v", camera.GetSupportMode(), camera.GetCategories())
	}
	acfa := node1[1]
	if acfa.GetSupportMode() != discoverypb.ESupportMode_PARTIAL_SUPPORT || !slices.Equal(acfa.GetCategories(), []discoverypb.EDeviceCategory{discoverypb.EDeviceCategory_IP_DEVICE, discoverypb.EDeviceCategory_ACFA_DEVICE}) {
		t.Fatalf("СКУД: support=%v categories=%v", acfa.GetSupportMode(), acfa.GetCategories())
	}
	if !slices.Equal(node2[0].GetCategories(), []discoverypb.EDeviceCategory{discoverypb.EDeviceCategory_IP_DEVICE, discoverypb.EDeviceCategory_TEXT_EVENT_DEVICE}) {
		t.Fatalf("текстовое устройство: categories=%v", node2[0].GetCategories())
	}
	if node2[1].GetSupportMode() != discoverypb.ESupportMode_PARTIAL_SUPPORT {
		t.Fatalf("ipsrv support = %v", node2[1].GetSupportMode())
	}
	// NGP: ../ngp.axxon/BL/NativeBL/DiscoveryService.cpp:117-121 — неизвестная модель не получает категории.
	if node2[2].GetSupportMode() != discoverypb.ESupportMode_UNSUPPORTED || len(node2[2].GetCategories()) != 0 {
		t.Fatalf("неизвестная модель: support=%v categories=%v", node2[2].GetSupportMode(), node2[2].GetCategories())
	}
}

func TestDiscoveryGetDeviceVideoChannels(t *testing.T) {
	e, _, _, token := newDiscoveryEnv(t, discoveryDevicesPatch(), `{"toolMs":5,"watchdogMs":1000}`)
	client := configpb.NewDevicesCatalogClient(e.conn)
	for _, tc := range []struct {
		vendor, model string
		want          int32
	}{
		{vendor: "Alpha", model: "Cam", want: 1},
		{vendor: "Multi", model: "Four", want: 4},
	} {
		resp, err := client.GetDevice(withToken(token), &configpb.GetDeviceRequest{Vendor: tc.vendor, Model: tc.model})
		if err != nil {
			t.Fatalf("GetDevice(%s/%s): %v", tc.vendor, tc.model, err)
		}
		if got := resp.GetDevice().GetTraits().GetVideoChannelsCount(); got != tc.want {
			t.Errorf("GetDevice(%s/%s) channels = %d, want %d", tc.vendor, tc.model, got, tc.want)
		}
	}
}
