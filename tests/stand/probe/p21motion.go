package main

// Проба П-С-79 (находка ПП-2): recordingMode при создании камеры.
// ЗАПИСЬ. Создаёт по одной камере Virtual на значение режима, читает детекторы, привязку и макросы и удаляет
// камеру; удаление повторяется через defer. Права, учётки, лицензию и хранилища не меняет.

import (
	"context"
	"fmt"
	"strings"
	"time"

	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"configurator-backend/internal/ngp"
)

func (p *p21Probe) motion() {
	fmt.Println("\n=== motion: П-С-79")
	p.motionMacros("до")
	for n, mode := range []string{"none", "", "always", "on_motion"} {
		p.motionOne(fmt.Sprint(9810+n), mode)
	}
	p.motionMacros("после")
}

func (p *p21Probe) motionMacros(label string) {
	ctx, cancel := context.WithTimeout(p.ctx("admin"), 30*time.Second)
	defer cancel()
	resp, err := logicpb.NewLogicServiceClient(p.n1.cc).ListMacros(ctx, &logicpb.ListMacrosRequest{View: logicpb.ListMacrosRequest_VIEW_MODE_STRIPPED})
	if err != nil {
		fmt.Printf("макросы %s: %s\n", label, r1Err(err))
		return
	}
	fmt.Printf("макросы %s: %d\n", label, len(resp.GetItems()))
	for _, item := range resp.GetItems() {
		if text := string(z1JSON(item)); strings.Contains(text, "П-С-79") {
			fmt.Printf("  %s\n", text)
		}
	}
}

func (p *p21Probe) motionOne(id, mode string) {
	ctx, cancel := context.WithTimeout(p.ctx("admin"), 120*time.Second)
	defer cancel()
	conn := p.n1.conn
	props := map[string]any{"vendor": "Virtual", "model": "Virtual", "display_id": id, "display_name": "П-С-79 " + id,
		"address": "127.0.0.1", "port": int32(80), "user": "root", "enabled": true,
		"archiveBinding": p21ExportRoot + "/MultimediaStorage", "recordingMode": mode}
	uid, created, err := conn.AddDevice(ctx, "Node1", props)
	fmt.Printf("\nAddDevice recordingMode=%q → uid=%q failed=%+v err=%v\n", mode, uid, created.Failed, err)
	if uid == "" {
		return
	}
	defer func() {
		c, stop := context.WithTimeout(p.ctx("admin"), 60*time.Second)
		defer stop()
		result, err := conn.Remove(c, []ngp.UnitRemove{{UID: uid, Type: "DeviceIpint"}})
		fmt.Printf("удаление %s: failed=%+v err=%v\n", uid, result.Failed, err)
	}()
	time.Sleep(5 * time.Second)
	units, missing, unreachable, err := conn.ListUnitsStream(ctx, []string{uid + "/VideoChannel.0"}, 5)
	fmt.Printf("канал: нет=%v недоступны=%v err=%v\n", missing, unreachable, err)
	for _, unit := range units {
		for _, child := range unit.Children {
			if child.Type == "AVDetector" {
				fmt.Printf("  детектор uid=%s имя=%q detector=%v enabled=%v статус=%s\n", child.UID, child.DisplayName,
					child.Properties["detector"], child.Properties["enabled"], child.Status)
			}
		}
	}
	contexts, err := conn.ArchiveContexts(ctx, uid+"/SourceEndpoint.video:0:0")
	for _, item := range contexts {
		fmt.Printf("  привязка %s default=%v constant_recording=%v prerecord=%d\n", item.UID, item.IsDefault, item.ConstantRecording, item.PrerecordSec)
	}
	if err != nil {
		fmt.Printf("  привязки: %v\n", err)
	}
	p.motionMacros("с камерой " + id)
}
