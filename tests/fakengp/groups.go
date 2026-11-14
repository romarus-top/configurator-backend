package fakengp

import (
	"context"
	"sort"

	"google.golang.org/protobuf/proto"

	groupspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/groups"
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
				GroupId: folder.UID,
				Name:    folder.Name,
				Parent:  folder.Parent,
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
