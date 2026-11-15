package main

import (
	"encoding/json"
	"fmt"

	"github.com/romarus-top/configurator-backend/internal/index"
)

type fixtureUnit struct {
	UID        string         `json:"uid"`
	Kind       string         `json:"kind"`
	ParentID   string         `json:"parentId"`
	DomainID   string         `json:"domainId"`
	Name       string         `json:"name"`
	Folders    []string       `json:"folders,omitempty"`
	Properties map[string]any `json:"properties"`
	Status     fixtureStatus  `json:"status"`
}

type fixtureStatus struct {
	Link string `json:"link"`
}

type fixtureDocument struct {
	Timezone string        `json:"timezone"`
	Units    []fixtureUnit `json:"units"`
	Access   struct {
		Users []fixtureUser `json:"users"`
	} `json:"access"`
	Me struct {
		UserID string `json:"userId"`
	} `json:"me"`
}

type fixtureUser struct {
	ID      string `json:"id"`
	Login   string `json:"login"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

func scaleUID(prefix, n int) string {
	return fmt.Sprintf("%08x-0000-4000-8000-%012x", prefix, n)
}

func generateDataset(cameras, nodes int) ([]byte, index.Snapshot) {
	doc := fixtureDocument{Timezone: "Europe/Moscow"}
	doc.Access.Users = []fixtureUser{{ID: scaleUID(0x90000000, 1), Login: "root", Name: "Администратор", Enabled: true}}
	doc.Me.UserID = doc.Access.Users[0].ID
	snapshot := index.Snapshot{Domain: index.Domain{UID: scaleUID(0x10000000, 1), Name: "Домен замера"}}
	doc.Units = append(doc.Units, fixtureUnit{UID: snapshot.Domain.UID, Kind: "domain", Name: snapshot.Domain.Name, Properties: map[string]any{}, Status: fixtureStatus{Link: "online"}})

	folders := make([]string, 250)
	for n := range folders {
		folders[n] = scaleUID(0x40000000, n+1)
		snapshot.Groups = append(snapshot.Groups, index.Group{UID: folders[n], Name: fmt.Sprintf("Папка %04d", n+1)})
		doc.Units = append(doc.Units, fixtureUnit{UID: folders[n], Kind: "folder", DomainID: snapshot.Domain.UID, Name: snapshot.Groups[n].Name, Properties: map[string]any{}})
	}

	storages := make([]string, nodes)
	for n := range nodes {
		nodeUID := scaleUID(0x20000000, n+1)
		link := "online"
		state := "STARTED"
		if n%100 == 0 {
			link, state = "offline", "STOPPED"
		}
		snapshot.Nodes = append(snapshot.Nodes, index.Node{UID: nodeUID, Name: fmt.Sprintf("Сервер %04d", n+1), Allocated: true, State: state})
		doc.Units = append(doc.Units, fixtureUnit{UID: nodeUID, Kind: "server", DomainID: snapshot.Domain.UID, Name: snapshot.Nodes[n].Name,
			Properties: map[string]any{"allocated": true, "ip": "10.0.0.1", "port": 20111, "role": "primary"}, Status: fixtureStatus{Link: link}})
		storageUID := scaleUID(0x50000000, n+1)
		storages[n] = storageUID
		snapshot.Storages = append(snapshot.Storages, index.Storage{UID: storageUID, NodeUID: nodeUID, Name: fmt.Sprintf("Хранилище %04d", n+1), RetentionDays: 30, Storage: "object"})
		doc.Units = append(doc.Units, fixtureUnit{UID: storageUID, Kind: "archive.local", ParentID: nodeUID, DomainID: snapshot.Domain.UID, Name: snapshot.Storages[n].Name,
			Properties: map[string]any{"storage": "object", "retentionDays": 30, "admits": true}, Status: fixtureStatus{Link: "online"}})
		volumeUID := scaleUID(0x60000000, n+1)
		snapshot.Volumes = append(snapshot.Volumes, index.Volume{UID: volumeUID, StorageUID: storageUID, Name: "D:"})
		doc.Units = append(doc.Units, fixtureUnit{UID: volumeUID, Kind: "volume", ParentID: storageUID, DomainID: snapshot.Domain.UID, Name: "D:",
			Properties: map[string]any{"disk": "D:", "sizeBytes": 4398046511104, "state": "ready", "mode": "dir"}, Status: fixtureStatus{Link: "online"}})
	}

	for n := range cameras {
		node := n * nodes / cameras
		nodeUID := scaleUID(0x20000000, node+1)
		cameraUID := scaleUID(0x30000000, n+1)
		deviceUID := scaleUID(0x70000000, n+1)
		link := "online"
		activated := true
		if n%10 == 0 {
			link, activated = "offline", false
		}
		archiveID := storages[node]
		props := map[string]any{
			"short": fmt.Sprintf("%d", n+1), "identifier": fmt.Sprintf("%d", n+1), "ip": "192.168.1.21", "port": 80,
			"mac": "00:11:22:33:44:55", "vendor": "Hikvision", "model": "DS-2CD2143G2", "archiveId": archiveID,
			"recordMode": "always", "serverId": nodeUID, "enabled": true, "res": "1920x1080", "fps": 25, "codec": "H.264",
		}
		doc.Units = append(doc.Units, fixtureUnit{UID: cameraUID, Kind: "camera", DomainID: snapshot.Domain.UID, Name: fmt.Sprintf("Камера %06d", n+1), Folders: []string{folders[n%len(folders)]}, Properties: props, Status: fixtureStatus{Link: link}})
		camera := index.Camera{
			AccessPoint: cameraUID, DeviceID: deviceUID, Name: doc.Units[len(doc.Units)-1].Name, DisplayID: fmt.Sprintf("%d", n+1),
			IPAddress: "192.168.1.21", Port: 80, Vendor: "Hikvision", Model: "DS-2CD2143G2", GroupIDs: []string{folders[n%len(folders)]},
			Enabled: true, Activated: activated, ChannelProperties: props,
		}
		snapshot.Devices = append(snapshot.Devices, index.Device{UID: deviceUID, NodeUID: nodeUID, Properties: map[string]any{"firmware": "1.0"}})
		for stream := range 2 {
			streamUID := scaleUID(0x31000000+stream, n+1)
			name := "Основной"
			streamID := "main"
			if stream == 1 {
				name, streamID = "Дополнительный", "sub"
			}
			streamProps := map[string]any{"streamId": streamID, "res": "1920x1080", "fps": 25, "codec": "H.264", "width": 1920, "height": 1080}
			doc.Units = append(doc.Units, fixtureUnit{UID: streamUID, Kind: "stream", ParentID: cameraUID, DomainID: snapshot.Domain.UID, Name: name, Properties: streamProps, Status: fixtureStatus{Link: link}})
			camera.Streams = append(camera.Streams, index.Stream{AccessPoint: streamUID, DisplayName: name, DisplayID: streamID, FPS: 25, Number: stream + 1, Properties: streamProps})
		}
		snapshot.Cameras = append(snapshot.Cameras, camera)
		snapshot.Bindings = append(snapshot.Bindings, index.Binding{StorageUID: archiveID, CameraRef: cameraUID, Properties: map[string]any{"constant_recording": true}})
		if n%10 == 0 {
			detectorUID := scaleUID(0x32000000, n+1)
			snapshot.Detectors = append(snapshot.Detectors, index.Detector{UID: detectorUID, Name: "Детектор движения", CameraAP: cameraUID, AccessPoint: detectorUID, Enabled: true, Kind: "motion"})
			doc.Units = append(doc.Units, fixtureUnit{UID: detectorUID, Kind: "det", ParentID: cameraUID, DomainID: snapshot.Domain.UID, Name: "Детектор движения",
				Properties: map[string]any{"detectorKind": "motion", "sensitivity": 12, "enabled": true}, Status: fixtureStatus{Link: link}})
		}
	}
	encoded, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	return encoded, snapshot
}
