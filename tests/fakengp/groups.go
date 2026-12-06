package fakengp

import (
	"context"
	"sort"

	"google.golang.org/protobuf/proto"

	groupspb "configurator-backend/gen/ngp/axxonsoft/bl/groups"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
)

// ListGroups возвращает плоский список или дерево от Default.
// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:489-516
func (s *Server) ListGroups(_ context.Context, req *groupspb.ListGroupsRequest) (*groupspb.ListGroupsResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	groups, children := s.groupsLocked()
	if req.GetView() == groupspb.EViewMode_VIEW_MODE_TREE {
		return &groupspb.ListGroupsResponse{Groups: []*groupspb.Group{groupTree(defaultGroupID, groups, children)}}, nil
	}
	resp := &groupspb.ListGroupsResponse{}
	for _, group := range groups {
		resp.Groups = append(resp.Groups, group)
	}
	sort.Slice(resp.Groups, func(i, j int) bool { return resp.Groups[i].GetGroupId() < resp.Groups[j].GetGroupId() })
	return resp, nil
}

// BatchGetGroups сообщает неизвестные id в not_found_groups без ошибки RPC.
// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:518-555
func (s *Server) BatchGetGroups(_ context.Context, req *groupspb.BatchGetGroupsRequest) (*groupspb.BatchGetGroupsResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	groups, children := s.groupsLocked()
	ids := append([]string(nil), req.GetGroupIds()...)
	sort.Strings(ids)
	resp := &groupspb.BatchGetGroupsResponse{}
	previous := ""
	for i, id := range ids {
		if i > 0 && id == previous {
			continue
		}
		previous = id
		if _, ok := groups[id]; !ok {
			resp.NotFoundGroups = append(resp.NotFoundGroups, id)
			continue
		}
		if req.GetWithSubGroups() {
			resp.Groups = append(resp.Groups, groupTree(id, groups, children))
		} else {
			resp.Groups = append(resp.Groups, proto.Clone(groups[id]).(*groupspb.Group))
		}
	}
	return resp, nil
}

// SetObjectsMembership удаляет и добавляет отдельные пары, сохраняя остальные группы.
// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:53-102,224-263,334-364 — инкрементальная запись и fanout по узлам.
func (s *Server) SetObjectsMembership(ctx context.Context, req *groupspb.SetObjectsMembershipRequest) (*groupspb.SetObjectsMembershipResponse, error) {
	if err := s.ensureRightsSetup(ctx, securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_ALL); err != nil {
		return nil, err
	}
	if forwarded, resp, err := s.forwardMembership(ctx, req); forwarded {
		return resp, err
	}
	resp := s.setMembershipLocal(req)
	s.scheduleReplicaSync()
	return resp, nil
}

func (s *Server) setMembershipLocal(req *groupspb.SetObjectsMembershipRequest) *groupspb.SetObjectsMembershipResponse {
	resp := &groupspb.SetObjectsMembershipResponse{}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil {
		resp.FailedRemovedObjects = append(resp.FailedRemovedObjects, req.GetRemovedObjects()...)
		resp.FailedAddedObjects = append(resp.FailedAddedObjects, req.GetAddedObjects()...)
		return resp
	}
	apply := func(membership *groupspb.Membership, add bool) bool {
		cameraIndex := -1
		for i := range s.store.Cameras {
			camera := &s.store.Cameras[i]
			if membership.GetObject() == camera.VideoAP || membership.GetObject() == videoChannelUID(*camera) || membership.GetObject() == camera.DeviceUID {
				cameraIndex = i
				break
			}
		}
		if cameraIndex < 0 || s.nodeUnavailable(s.store.Cameras[cameraIndex].NodeUID) {
			return false
		}
		videoAP := s.store.Cameras[cameraIndex].VideoAP
		changed := false
		if !add {
			kept := s.store.Memberships[:0]
			for _, current := range s.store.Memberships {
				if current.VideoAP == videoAP && current.GroupID == membership.GetGroupId() {
					changed = true
					continue
				}
				kept = append(kept, current)
			}
			s.store.Memberships = kept
		} else {
			found := false
			for _, current := range s.store.Memberships {
				if current.VideoAP == videoAP && current.GroupID == membership.GetGroupId() {
					found = true
					break
				}
			}
			if !found {
				s.store.Memberships = append(s.store.Memberships, Membership{VideoAP: videoAP, GroupID: membership.GetGroupId()})
				changed = true
			}
		}
		if changed {
			groups := []string{}
			for _, current := range s.store.Memberships {
				if current.VideoAP == videoAP {
					groups = append(groups, current.GroupID)
				}
			}
			s.store.Cameras[cameraIndex].GroupIDs = cameraGroupIDsFromKnown(knownCameraGroups(s.store), groups)
		}
		// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:88-89 — Default сохраняется всегда.
		if membership.GetGroupId() == defaultGroupID {
			found := false
			for _, current := range s.store.Memberships {
				if current.VideoAP == videoAP && current.GroupID == defaultGroupID {
					found = true
					break
				}
			}
			if !found {
				s.store.Memberships = append(s.store.Memberships, Membership{VideoAP: videoAP, GroupID: defaultGroupID})
			}
		}
		if changed || add {
			s.PublishEvent(newGroupMembershipChangedEvent(membership.GetGroupId()))
		}
		return true
	}
	// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:69-102 — внутри offer сначала удаление, затем добавление.
	for _, membership := range req.GetRemovedObjects() {
		if !apply(membership, false) {
			resp.FailedRemovedObjects = append(resp.FailedRemovedObjects, membership)
		}
	}
	for _, membership := range req.GetAddedObjects() {
		if !apply(membership, true) {
			resp.FailedAddedObjects = append(resp.FailedAddedObjects, membership)
		}
	}
	return resp
}

func (s *Server) groupsLocked() (map[string]*groupspb.Group, map[string][]string) {
	domainName := s.opts.DomainName
	if s.store != nil && s.store.Domain != "" {
		domainName = s.store.Domain
	}
	// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:574-583 — Default получает имя домена.
	groups := map[string]*groupspb.Group{
		defaultGroupID: {GroupId: defaultGroupID, Name: domainName},
	}
	children := make(map[string][]string)
	if s.store != nil {
		for _, folder := range s.store.Folders {
			groups[folder.UID] = &groupspb.Group{
				GroupId:     folder.UID,
				Name:        folder.Name,
				Description: folder.Description,
				Parent:      folder.Parent,
			}
			children[folder.Parent] = append(children[folder.Parent], folder.UID)
		}
	}
	for parent := range children {
		sort.Strings(children[parent])
	}
	return groups, children
}

// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:591-603
func groupTree(id string, groups map[string]*groupspb.Group, children map[string][]string) *groupspb.Group {
	return groupTreeWithoutCycles(id, groups, children, map[string]bool{})
}

func groupTreeWithoutCycles(id string, groups map[string]*groupspb.Group, children map[string][]string, path map[string]bool) *groupspb.Group {
	group := proto.Clone(groups[id]).(*groupspb.Group)
	group.Groups = nil
	path[id] = true
	defer delete(path, id)
	for _, childID := range children[id] {
		// Вручную собранный Store тоже не должен приводить к бесконечной рекурсии.
		if path[childID] {
			continue
		}
		group.Groups = append(group.Groups, groupTreeWithoutCycles(childID, groups, children, path))
	}
	return group
}
