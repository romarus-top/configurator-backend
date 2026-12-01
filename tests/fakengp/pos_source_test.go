package fakengp_test

import (
	"strings"
	"testing"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

// Касса набора: DeviceIpint узла с дочерним TextEventSource и примером чека в журнале (план 2.1, X9).
func TestPosSourceOnFixtureNode(t *testing.T) {
	e, server := newEnvServer(t)
	token := e.login(t).GetTokenValue()
	if err := server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	node := "hosts/" + foundServerUID
	resp, err := e.cfg.ListUnits(withToken(token), &configpb.ListUnitsRequest{UnitUids: []string{node}, DisplayMode: 5})
	if err != nil {
		t.Fatal(err)
	}
	var device string
	for _, child := range resp.GetUnits()[0].GetUnits() {
		if child.GetType() == "DeviceIpint" && strings.Contains(child.GetDisplayName(), "Касса") {
			device = child.GetUid()
		}
	}
	if device == "" {
		t.Fatal("на узле нет устройства кассы")
	}
	resp, err = e.cfg.ListUnits(withToken(token), &configpb.ListUnitsRequest{UnitUids: []string{device}, DisplayMode: 5})
	if err != nil || len(resp.GetUnits()) != 1 {
		t.Fatalf("устройство кассы: %v %v", resp, err)
	}
	units := resp.GetUnits()[0].GetUnits()
	if len(units) != 1 || units[0].GetType() != "TextEventSource" || units[0].GetUid() != device+"/TextEventSource.0" {
		t.Fatalf("дети устройства кассы: %v", units)
	}
	stream, err := eventspb.NewEventHistoryServiceClient(e.conn).ReadTextEvents(withToken(token), &eventspb.ReadTextEventsRequest{
		Range: textRange("19700101T000000.000", "29991231T235959.000"),
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := stream.Recv()
	if err != nil {
		t.Fatal(err)
	}
	samples := 0
	for _, item := range page.GetItems() {
		if item.GetTextSource().GetAccessPoint() == device+"/SourceEndpoint.textEvent:0" {
			samples++
		}
	}
	if samples == 0 {
		t.Fatalf("в журнале кассы нет примера чека: %v", page.GetItems())
	}
	// Первая настоящая строка начинает журнал с пустого: пример чека не хранится (api-devices.js:1870-1871).
	postTextEvent(t, server, device+"/SourceEndpoint.textEvent:0", "20261113T145901.000", "ЧЕК 777")
	stream, err = eventspb.NewEventHistoryServiceClient(e.conn).ReadTextEvents(withToken(token), &eventspb.ReadTextEventsRequest{
		Range: textRange("19700101T000000.000", "29991231T235959.000"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if page, err = stream.Recv(); err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, item := range page.GetItems() {
		if item.GetTextSource().GetAccessPoint() == device+"/SourceEndpoint.textEvent:0" {
			texts = append(texts, item.GetData()[0].GetText())
		}
	}
	if len(texts) != 1 || texts[0] != "ЧЕК 777" {
		t.Fatalf("после первой строки журнал = %v", texts)
	}
}

// Сброс стенда удаляет лишние устройства одним ChangeConfig: касса удаляется, как устройство камеры.
func TestPosDeviceRemoved(t *testing.T) {
	e, server := newEnvServer(t)
	token := e.login(t).GetTokenValue()
	if err := server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	device := "hosts/" + foundServerUID + "/DeviceIpint.990001"
	resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{Removed: []*configpb.Unit{{Uid: device, Type: "DeviceIpint"}}})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("удаление кассы: %v %v", resp, err)
	}
}
