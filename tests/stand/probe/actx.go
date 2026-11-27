package main

// Форма uid ArchiveContext при правке (расхождение подделки и бакенда, internal/httpapi/patch.go:404).
// ЗАПИСЬ: проба создаёт на Node1 пробное устройство Virtual с привязкой к AliceBlue (archiveBinding, как З1),
// берёт его ArchiveContext и шлёт ChangeConfig changed с текущим prerecord_sec дважды: по uid с сырой точкой доступа камеры (как собирает бакенд) и по uid
// с base32 точки без hosts/<узел>/ (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:433-436, :745). Затем
// читает привязку снова и сравнивает prerecord_sec. В конце пробное устройство удаляется.

import (
	"encoding/base32"
	"fmt"
	"strings"
	"time"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
)

func probeArchiveContextUID(nodes, creds map[string]string) {
	n := r2Dial(nodes, creds, "Node1")
	defer n.close()
	p := &edgeProbe{n: n, creds: creds, cfg: configpb.NewConfigurationServiceClient(n.cc),
		dom: domainpb.NewDomainServiceClient(n.cc), sec: securitypb.NewSecurityServiceClient(n.cc)}
	p.tag = time.Now().Format("150405")
	defer p.cleanup()
	r := p.raw("admin", "пробное устройство с привязкой к AliceBlue", &configpb.ChangeConfigRequest{ForceAddUnits: true,
		Added: []*configpb.Unit{{Uid: "hosts/Node1", Type: "Node", Units: []*configpb.Unit{z1Unit("", "DeviceIpint",
			z1Virtual("ACTX "+p.tag, map[string]any{"display_id": "ACTX" + p.tag, "archiveBinding": edgeAlice, "recordingMode": "always"}))}}}})
	for _, uid := range r.GetAdded() {
		if strings.Count(uid, "/") == 2 {
			p.created = append(p.created, uid)
		}
	}
	if len(p.created) == 0 {
		fail("пробное устройство не создано")
	}
	cameraAP := z1AP(p.created[0], 0)
	time.Sleep(2 * time.Second)
	s, err := p.list("admin", edgeAlice)
	if err != nil || len(s.GetUnits()) == 0 {
		fmt.Printf("AliceBlue не читается: %v\n", err)
		return
	}
	var ctxUID string
	for _, child := range s.GetUnits()[0].GetUnits() {
		if child.GetType() == "ArchiveContext" && child.GetDisplayId() == cameraAP {
			ctxUID = child.GetUid()
		}
	}
	if ctxUID == "" {
		fmt.Printf("у AliceBlue нет привязки камеры %s\n", cameraAP)
		return
	}
	read := func(label string) int32 {
		r, err := p.list("admin", ctxUID)
		if err != nil || len(r.GetUnits()) == 0 {
			fmt.Printf("  %s: привязка не читается: %v not_found=%v\n", label, err, r.GetNotFoundObjects())
			return -1
		}
		for _, prop := range r.GetUnits()[0].GetProperties() {
			if prop.GetId() == "prerecord_sec" {
				fmt.Printf("  %s: prerecord_sec=%d\n", label, prop.GetValueInt32())
				return prop.GetValueInt32()
			}
		}
		fmt.Printf("  %s: prerecord_sec нет\n", label)
		return -1
	}
	_, short, _ := strings.Cut(strings.TrimPrefix(cameraAP, "hosts/"), "/")
	encoded := edgeAlice + "/ArchiveContext." + base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte(short))
	fmt.Printf("привязка %s\nкамера %s\nbase32-uid совпадает с uid NGP: %v\n", ctxUID, cameraAP, encoded == ctxUID)
	pre := read("до правок")
	if pre < 0 {
		return
	}
	rawUID := edgeAlice + "/ArchiveContext." + cameraAP
	p.change("admin", "uid с сырой точкой камеры (как internal/httpapi/patch.go:404)", rawUID, map[string]any{"prerecord_sec": pre}, "ArchiveContext")
	read("после правки по сырому uid")
	p.change("admin", "uid NGP (base32)", encoded, map[string]any{"prerecord_sec": pre}, "ArchiveContext")
	read("после правки по uid NGP")
}
