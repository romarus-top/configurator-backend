package fakengp

import (
	"context"
	"sort"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	groupspb "configurator-backend/gen/ngp/axxonsoft/bl/groups"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
)

func groupRelationName(parent, child string) string {
	// Стенд: docs/dev-notes/работа/stand_p13b_grpmove_events.out.txt:33-50 — пакет relations/Relation.*
	// сохраняет имя при возврате той же пары родитель–ребёнок.
	// UNVERIFIED: числовой алгоритм id связи не воспроизводится; подделка кодирует саму пару в суффикс.
	return "relations/Relation." + parent + "." + child
}

// ChangeGroups атомарно проверяет набор, затем меняет пакеты групп и связей.
// NGP: ../ngp.axxon/CIS/InfraServer/GlobalManager.h:40-118,186-208 — проверка всего набора до Commit.
func (s *Server) ChangeGroups(ctx context.Context, req *groupspb.ChangeGroupsRequest) (*emptypb.Empty, error) {
	if err := s.ensureRightsSetup(ctx, securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_ALL); err != nil {
		return nil, err
	}
	held, after := s.holdFor(holdChangeGroups)
	if held && !after {
		if err := s.waitForChangeRelease(); err != nil {
			return nil, err
		}
	}
	if forwarded, resp, err := s.forwardChangeGroups(ctx, req); forwarded {
		return resp, err
	}
	resp, err := s.changeGroupsLocal(req)
	s.scheduleReplicaSync()
	if held && after && err == nil {
		err = s.waitForChangeRelease()
	}
	return resp, err
}

func (s *Server) changeGroupsLocal(req *groupspb.ChangeGroupsRequest) (*emptypb.Empty, error) {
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

	parents := map[string]string{defaultGroupID: ""}
	for id, folder := range existing {
		if id != defaultGroupID {
			parents[id] = folder.Parent
		}
	}
	for id, group := range added {
		parent := group.GetParent()
		if parent == "" {
			// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:409-413 — пустой parent означает Default.
			parent = defaultGroupID
		}
		parents[id] = parent
	}
	for _, group := range req.GetChangedGroupsInfo() {
		parent := group.GetParent()
		if parent == "" {
			// Стенд: docs/dev-notes/работа/stand_p13b_iss_grpmove.out.txt:140 — пустой parent возвращает в корень.
			parent = defaultGroupID
		}
		parents[group.GetGroupId()] = parent
	}
	for _, group := range append(append([]*groupspb.Group{}, req.GetAddedGroups()...), req.GetChangedGroupsInfo()...) {
		id := group.GetGroupId()
		parent := parents[id]
		if _, ok := parents[parent]; !ok && parent != defaultGroupID {
			// NGP: ../ngp.axxon/CIS/InfraServer/GlobalManager.h:76-100 — оба конца связи обязаны существовать.
			return nil, status.Error(codes.Internal, "Operation failed")
		}
		seen := map[string]bool{id: true}
		for parent != "" && parent != defaultGroupID {
			if seen[parent] {
				// NGP: ../ngp.axxon/CIS/InfraServer/GlobalManager.h:76-89 — самосвязь и перенос под потомка отклоняются.
				// Стенд: docs/dev-notes/работа/stand_p13b_iss_grpmove.out.txt:196-201 — наружу INTERNAL Operation failed.
				return nil, status.Error(codes.Internal, "Operation failed")
			}
			seen[parent] = true
			parent = parents[parent]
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
			parent = defaultGroupID
		}
		unit := Unit{UID: group.GetGroupId(), Kind: "folder", Name: group.GetName(), ParentID: parent, Props: map[string]any{}}
		folder := Folder{Unit: unit, Parent: parent, Description: group.GetDescription()}
		s.store.Folders = append(s.store.Folders, folder)
		s.store.Units = append(s.store.Units, unit)
		s.store.byUID[unit.UID] = unit
		s.publishGroupEvent("groups/Group."+group.GetGroupId(), eventspb.SharedConfigChangedEvent_ADDED)
		s.publishGroupEvent(groupRelationName(parent, group.GetGroupId()), eventspb.SharedConfigChangedEvent_ADDED)
	}
	for _, group := range req.GetChangedGroupsInfo() {
		for i := range s.store.Folders {
			folder := &s.store.Folders[i]
			if folder.UID != group.GetGroupId() {
				continue
			}
			groupName := "groups/Group." + group.GetGroupId()
			newParent := group.GetParent()
			if newParent == "" {
				newParent = defaultGroupID
			}
			oldParent := folder.Parent
			if oldParent != newParent {
				oldRelation := groupRelationName(oldParent, folder.UID)
				newRelation := groupRelationName(newParent, folder.UID)
				s.publishGroupEventWithETag(oldRelation, eventspb.SharedConfigChangedEvent_REMOVED, s.store.currentGroupETag(oldRelation))
				s.publishGroupEventWithETag(groupName, eventspb.SharedConfigChangedEvent_CHANGED, s.store.currentGroupETag(groupName))
				etag := s.store.nextETag(groupName)
				s.store.sharedETags[groupName] = etag
				s.store.sharedETags[newRelation] = etag
				delete(s.store.sharedETags, oldRelation)
				// Стенд: docs/dev-notes/работа/stand_p13b_grpmove_events.out.txt:35-38 — на узле записи
				// REMOVED старой связи, CHANGED группы со старым etag, ADDED связи и CHANGED с новым.
				s.publishGroupEventWithETag(newRelation, eventspb.SharedConfigChangedEvent_ADDED, etag)
				s.publishGroupEventWithETag(groupName, eventspb.SharedConfigChangedEvent_CHANGED, etag)
			} else {
				s.publishGroupEvent(groupName, eventspb.SharedConfigChangedEvent_CHANGED)
			}
			// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:419-452 — все поля группы пишутся как переданы.
			folder.Name = group.GetName()
			folder.Description = group.GetDescription()
			folder.Parent = newParent
			folder.ParentID = newParent
			s.store.byUID[group.GetGroupId()] = folder.Unit
			for j := range s.store.Units {
				if s.store.Units[j].UID == folder.UID {
					s.store.Units[j] = folder.Unit
					break
				}
			}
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
			groupName := "groups/Group." + id
			relationName := groupRelationName(folder.Parent, id)
			s.publishGroupEventWithETag(groupName, eventspb.SharedConfigChangedEvent_REMOVED, s.store.currentGroupETag(groupName))
			s.publishGroupEventWithETag(relationName, eventspb.SharedConfigChangedEvent_REMOVED, s.store.currentGroupETag(relationName))
			delete(s.store.sharedETags, groupName)
			delete(s.store.sharedETags, relationName)
		}
	}
	if err := s.consumeFailAfter("ChangeGroups"); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (st *Store) currentGroupETag(name string) string {
	if st.sharedETags == nil {
		st.sharedETags = map[string]string{}
	}
	if etag := st.sharedETags[name]; etag != "" {
		return etag
	}
	etag := st.nextETag(name)
	st.sharedETags[name] = etag
	return etag
}

func (s *Server) publishGroupEvent(name string, action eventspb.SharedConfigChangedEvent_ChangeAction) {
	etag := s.store.nextETag(name)
	if s.store.sharedETags == nil {
		s.store.sharedETags = map[string]string{}
	}
	s.store.sharedETags[name] = etag
	s.publishGroupEventWithETag(name, action, etag)
}

func (s *Server) publishGroupEventWithETag(name string, action eventspb.SharedConfigChangedEvent_ChangeAction, etag string) {
	// NGP: ../ngp.axxon/CIS/InfraServer/ConfigRepo.cpp:818-857 и
	// ../ngp.axxon/BL/NativeBL/EventTransform.cpp:1750-1776 — отдельное локальное событие типа 80 на пакет.
	s.PublishEvent(newSharedConfigChangedEvent(name, action, etag))
}

// groupDiffEvents превращает снимок соседа в события полного watch: при переносе CHANGED группы
// приходит один раз с новым etag (docs/dev-notes/работа/stand_p13b_grpmove_events.out.txt:40-42).
func groupDiffEvents(before, after *Store) []*eventspb.Event {
	if before == nil || after == nil {
		return nil
	}
	oldFolders := map[string]Folder{}
	newFolders := map[string]Folder{}
	ids := map[string]bool{}
	for _, folder := range before.Folders {
		oldFolders[folder.UID] = folder
		ids[folder.UID] = true
	}
	for _, folder := range after.Folders {
		newFolders[folder.UID] = folder
		ids[folder.UID] = true
	}
	ordered := make([]string, 0, len(ids))
	for id := range ids {
		ordered = append(ordered, id)
	}
	sort.Strings(ordered)
	var result []*eventspb.Event
	for _, id := range ordered {
		old, existed := oldFolders[id]
		current, exists := newFolders[id]
		groupName := "groups/Group." + id
		switch {
		case !existed && exists:
			relation := groupRelationName(current.Parent, id)
			result = append(result,
				newSharedConfigChangedEvent(groupName, eventspb.SharedConfigChangedEvent_ADDED, after.sharedETags[groupName]),
				newSharedConfigChangedEvent(relation, eventspb.SharedConfigChangedEvent_ADDED, after.sharedETags[relation]))
		case existed && !exists:
			relation := groupRelationName(old.Parent, id)
			result = append(result,
				newSharedConfigChangedEvent(groupName, eventspb.SharedConfigChangedEvent_REMOVED, before.sharedETags[groupName]),
				newSharedConfigChangedEvent(relation, eventspb.SharedConfigChangedEvent_REMOVED, before.sharedETags[relation]))
		case existed && exists && old.Parent != current.Parent:
			oldRelation := groupRelationName(old.Parent, id)
			newRelation := groupRelationName(current.Parent, id)
			result = append(result,
				newSharedConfigChangedEvent(oldRelation, eventspb.SharedConfigChangedEvent_REMOVED, before.sharedETags[oldRelation]),
				newSharedConfigChangedEvent(groupName, eventspb.SharedConfigChangedEvent_CHANGED, after.sharedETags[groupName]),
				newSharedConfigChangedEvent(newRelation, eventspb.SharedConfigChangedEvent_ADDED, after.sharedETags[newRelation]))
		case existed && exists && (old.Name != current.Name || old.Description != current.Description):
			result = append(result, newSharedConfigChangedEvent(groupName, eventspb.SharedConfigChangedEvent_CHANGED, after.sharedETags[groupName]))
		}
	}
	return result
}
