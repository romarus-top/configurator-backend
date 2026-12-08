package rules

import (
	"configurator-backend/internal/index"
	"configurator-backend/internal/rulecomp"
)

type indexAdapter struct {
	idx *index.Index
}

// NewIndexAdapter адаптирует неизменяемый индекс домена к узкому интерфейсу компилятора.
func NewIndexAdapter(idx *index.Index) rulecomp.Index { return indexAdapter{idx: idx} }

func (a indexAdapter) Object(uid string) (rulecomp.Object, bool) {
	entry, err := a.idx.Get(uid)
	if err != nil {
		return rulecomp.Object{}, false
	}
	object := rulecomp.Object{
		UID: entry.UID, Kind: entry.Kind, AccessPoint: entry.NGPUID,
		TelemetryAccessPoint: entry.TelemetryAccessPoint, DomainUID: entry.DomainID,
	}
	if entry.Kind == "folder" {
		object.GroupGUID = entry.NGPUID
	}
	if entry.Kind == "server" {
		object.NodeName = index.NodeNameOf(entry)
	}
	if entry.Kind == "archive.local" {
		if storage, ok := a.idx.StorageByUID(entry.NGPUID); ok {
			object.AccessPoint = storage.AccessPoint
		}
	}
	if channel, ok := wholeNumber(entry.Properties["channel"]); ok {
		object.Channel, object.HasChannel = int(channel), true
	}
	if entry.Kind == "camera" {
		for device, info := range a.idx.Devices() {
			for _, camera := range info.Cameras {
				if camera == uid {
					object.DeviceAccessPoint = device
					break
				}
			}
		}
	}
	return object, true
}

func (a indexAdapter) Detectors(cameraUID string) []rulecomp.Detector {
	page, err := a.idx.List(index.Filter{ParentID: cameraUID, Kinds: []string{"det"}}, "", 10000)
	if err != nil {
		return nil
	}
	out := make([]rulecomp.Detector, 0, len(page.Items))
	for _, item := range page.Items {
		entry := item.Entry
		kind, _ := entry.Properties["detectorKind"].(string)
		lostType, _ := entry.Properties["LostObjectType"].(string)
		out = append(out, rulecomp.Detector{
			UID: entry.UID, AccessPoint: a.idx.DetectorAccessPoint(entry.UID), Type: kind, LostObjectType: lostType,
		})
	}
	return out
}

func (a indexAdapter) FolderMembers(folderUID string) []string {
	page, err := a.idx.List(index.Filter{FolderID: folderUID}, "", 10000)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(page.Items))
	for _, item := range page.Items {
		out = append(out, item.Entry.UID)
	}
	return out
}

func (a indexAdapter) DomainNodes(domainUID string) []rulecomp.Node {
	page, err := a.idx.List(index.Filter{Kinds: []string{"server"}, DomainID: domainUID}, "", 10000)
	if err != nil {
		return nil
	}
	out := make([]rulecomp.Node, 0, len(page.Items))
	for _, item := range page.Items {
		entry := item.Entry
		out = append(out, rulecomp.Node{UID: entry.UID, Name: index.NodeNameOf(entry), AccessPoint: entry.NGPUID})
	}
	return out
}
