package main

// Поток записи привязки (PATCH stream камеры, internal/httpapi/patch.go, writeTargets → stream_index).
// ЗАПИСЬ: проба создаёт на Node1 пробное устройство «Virtual several streams» с привязкой к AliceBlue,
// печатает свойства ArchiveContext и потоков Streaming канала, затем правит привязку: stream_index — строкой
// значений, которые даёт NGP (DisplayId потока, ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:2675-2702),
// и значением streaming_id потока; после каждой правки читает привязку. В конце устройство удаляется.

import (
	"fmt"
	"strings"
	"time"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
)

func propsLine(props []*configpb.PropertyDescriptor) string {
	var parts []string
	for _, prop := range props {
		parts = append(parts, fmt.Sprintf("%s=%s", prop.GetId(), fmt.Sprintf("%v", prop.GetValue())))
	}
	return strings.Join(parts, " ")
}

func probeStreamBinding(nodes, creds map[string]string) {
	n := r2Dial(nodes, creds, "Node1")
	defer n.close()
	p := &edgeProbe{n: n, creds: creds, cfg: configpb.NewConfigurationServiceClient(n.cc),
		dom: domainpb.NewDomainServiceClient(n.cc), sec: securitypb.NewSecurityServiceClient(n.cc)}
	p.tag = time.Now().Format("150405")
	defer p.cleanup()
	r := p.raw("admin", "пробное устройство с двумя потоками и привязкой к AliceBlue", &configpb.ChangeConfigRequest{ForceAddUnits: true,
		Added: []*configpb.Unit{{Uid: "hosts/Node1", Type: "Node", Units: []*configpb.Unit{z1Unit("", "DeviceIpint",
			z1Virtual("SB "+p.tag, map[string]any{"model": "Virtual several streams", "display_id": "SB" + p.tag,
				"archiveBinding": edgeAlice, "recordingMode": "always"}))}}}})
	for _, uid := range r.GetAdded() {
		if strings.Count(uid, "/") == 2 {
			p.created = append(p.created, uid)
		}
	}
	if len(p.created) == 0 {
		fail("пробное устройство не создано")
	}
	dev := p.created[0]
	cameraAP := z1AP(dev, 0)
	time.Sleep(2 * time.Second)

	ch, err := p.list("admin", dev+"/VideoChannel.0")
	if err != nil || len(ch.GetUnits()) == 0 {
		fmt.Printf("канал не читается: %v\n", err)
		return
	}
	fmt.Println("\n=== потоки канала")
	for _, child := range ch.GetUnits()[0].GetUnits() {
		if child.GetType() == "Streaming" {
			fmt.Printf("  %s display_id=%q access_point=%q\n    %s\n", child.GetUid(), child.GetDisplayId(), child.GetAccessPoint(), propsLine(child.GetProperties()))
		}
	}

	s, err := p.list("admin", edgeAlice)
	if err != nil || len(s.GetUnits()) == 0 {
		fmt.Printf("AliceBlue не читается: %v\n", err)
		return
	}
	var ctxUID string
	for _, child := range s.GetUnits()[0].GetUnits() {
		if child.GetType() == "ArchiveContext" && child.GetDisplayId() == cameraAP {
			ctxUID = child.GetUid()
			fmt.Printf("\n=== привязка в детях AliceBlue\n  %s\n    %s\n", ctxUID, propsLine(child.GetProperties()))
		}
	}
	if ctxUID == "" {
		fmt.Printf("у AliceBlue нет привязки камеры %s\n", cameraAP)
		return
	}
	read := func(label string) {
		r, err := p.list("admin", ctxUID)
		if err != nil || len(r.GetUnits()) == 0 {
			fmt.Printf("  %s: привязка не читается: %v\n", label, err)
			return
		}
		u := r.GetUnits()[0]
		for _, prop := range u.GetProperties() {
			switch prop.GetId() {
			case "stream_index", "streaming_id", "prerecord_sec", "day_depth", "constant_recording":
				fmt.Printf("  %s: %s=%s\n", label, prop.GetId(), fmt.Sprintf("%v", prop.GetValue()))
			}
		}
	}
	read("до правок")
	for _, step := range []struct {
		label string
		props map[string]any
	}{
		{"stream_index \"1\"", map[string]any{"stream_index": "1"}},
		{"stream_index \"0\"", map[string]any{"stream_index": "0"}},
		{"streaming_id — access point второго потока", map[string]any{"streaming_id": dev + "/SourceEndpoint.video:0:1"}},
		{"stream_index \"0\" обратно", map[string]any{"stream_index": "0"}},
	} {
		p.change("admin", step.label, ctxUID, step.props, "ArchiveContext")
		time.Sleep(time.Second)
		read("после " + step.label)
	}
}
