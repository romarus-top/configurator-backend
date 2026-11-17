package fakengp

import (
	"context"
	"sort"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	groupspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/groups"
)

// ChangeGroups атомарно проверяет набор, затем меняет пакеты групп и связей.
// NGP: ../ngp.axxon/CIS/InfraServer/GlobalManager.h:40-118,186-208 — проверка всего набора до Commit.
func (s *Server) ChangeGroups(_ context.Context, req *groupspb.ChangeGroupsRequest) (*emptypb.Empty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil {
		return nil, status.Error(codes.Internal, "Operation failed")
	}

	existing := map[string]Folder{}
	for _, folder := range s.store.Folders {
		existing[folder.UID] = folder
	}
	existing[defaultGroupID] = Folder{Unit: Unit{UID: defaultGroupID}}
	added := map[string]*groupspb.Group{}
	for _, group := range req.GetAddedGroups() {
		if group.GetGroupId() == "" {
			// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:401-404 — пустой UUID отклоняется явно.
			return nil, status.Error(codes.InvalidArgument, "group_id is empty")
		}
		if _, ok := existing[group.GetGroupId()]; ok {
			// NGP: ../ngp.axxon/CIS/InfraServer/GlobalManager.h:43-50 — повторный id не уникален.
			return nil, status.Error(codes.Internal, "Operation failed")
		}
		if _, ok := added[group.GetGroupId()]; ok {
			return nil, status.Error(codes.Internal, "Operation failed")
		}
		added[group.GetGroupId()] = group
	}
	for _, group := range req.GetChangedGroupsInfo() {
		if _, ok := existing[group.GetGroupId()]; !ok {
			return nil, status.Error(codes.Internal, "Operation failed")
		}
	}
	parentExists := func(id string) bool {
		_, old := existing[id]
		_, fresh := added[id]
		return old || fresh
	}
	for _, group := range req.GetAddedGroups() {
		parent := group.GetParent()
		if parent == "" {
			parent = defaultGroupID
		}
		if !parentExists(parent) {
			// NGP: ../ngp.axxon/CIS/InfraServer/GlobalManager.h:76-100 — оба конца связи обязаны существовать.
			return nil, status.Error(codes.Internal, "Operation failed")
		}
	}
	for _, group := range req.GetChangedGroupsInfo() {
		if group.GetParent() != "" && !parentExists(group.GetParent()) {
			return nil, status.Error(codes.Internal, "Operation failed")
		}
	}

	children := map[string][]string{}
	for _, folder := range s.store.Folders {
		children[folder.Parent] = append(children[folder.Parent], folder.UID)
	}
	removed := map[string]bool{}
	var collect func(string)
	collect = func(id string) {
		if removed[id] {
			return
		}
		removed[id] = true
		for _, child := range children[id] {
			collect(child)
		}
	}
	for _, id := range req.GetRemovedGroups() {
		if _, ok := existing[id]; !ok || id == defaultGroupID {
			return nil, status.Error(codes.Internal, "Operation failed")
		}
		collect(id)
	}
	for id := range added {
		if removed[id] {
			return nil, status.Error(codes.Internal, "Operation failed")
		}
	}

	for _, group := range req.GetAddedGroups() {
		parent := group.GetParent()
		if parent == "" {
			// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:409-413 — пустой parent означает Default.
			parent = defaultGroupID
		}
		unit := Unit{UID: group.GetGroupId(), Kind: "folder", Name: group.GetName(), ParentID: parent, Props: map[string]any{}}
		folder := Folder{Unit: unit, Parent: parent}
		s.store.Folders = append(s.store.Folders, folder)
		s.store.Units = append(s.store.Units, unit)
		s.store.byUID[unit.UID] = unit
		s.publishGroupEvent("groups/Group."+group.GetGroupId(), eventspb.SharedConfigChangedEvent_ADDED)
		s.publishGroupEvent("groups/Relation."+parent+"."+group.GetGroupId(), eventspb.SharedConfigChangedEvent_ADDED)
	}
	for _, group := range req.GetChangedGroupsInfo() {
		for i := range s.store.Folders {
			if s.store.Folders[i].UID != group.GetGroupId() {
				continue
			}
			s.store.Folders[i].Name = group.GetName()
			if group.GetParent() != "" {
				s.store.Folders[i].Parent = group.GetParent()
				s.store.Folders[i].ParentID = group.GetParent()
			}
			s.store.byUID[group.GetGroupId()] = s.store.Folders[i].Unit
			s.publishGroupEvent("groups/Group."+group.GetGroupId(), eventspb.SharedConfigChangedEvent_CHANGED)
		}
	}
	if len(removed) > 0 {
		folders := s.store.Folders[:0]
		for _, folder := range s.store.Folders {
			if !removed[folder.UID] {
				folders = append(folders, folder)
			}
		}
		s.store.Folders = folders
		s.store.Units = filterUnits(s.store.Units, removed)
		ids := make([]string, 0, len(removed))
		for id := range removed {
			ids = append(ids, id)
			delete(s.store.byUID, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			folder := existing[id]
			// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:455-482 и
			// ../ngp.axxon/CIS/InfraServer/GlobalManager.h:101-118 — удаляются группы и связи, не членства устройств.
			s.publishGroupEvent("groups/Group."+id, eventspb.SharedConfigChangedEvent_REMOVED)
			s.publishGroupEvent("groups/Relation."+folder.Parent+"."+id, eventspb.SharedConfigChangedEvent_REMOVED)
		}
	}
	if err := s.consumeFailAfter("ChangeGroups"); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *Server) publishGroupEvent(name string, action eventspb.SharedConfigChangedEvent_ChangeAction) {
	// NGP: ../ngp.axxon/CIS/InfraServer/ConfigRepo.cpp:818-857 и
	// ../ngp.axxon/BL/NativeBL/EventTransform.cpp:1751-1777 — отдельное локальное событие типа 80 на пакет.
	s.PublishEvent(newSharedConfigChangedEvent(name, action, s.store.nextETag(name)))
}
