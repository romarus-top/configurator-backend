package ngp

import (
	"context"

	groupspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/groups"
)

// Group — группа NGP без типов protobuf.
type Group struct {
	UID         string
	Name        string
	Description string
	ParentID    string
}

// ListGroups возвращает плоский список всех групп домена.
// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:489-516 — VIEW_MODE_DEFAULT отдаёт плоский список.
func (c *Conn) ListGroups(ctx context.Context) ([]Group, error) {
	client := groupspb.NewGroupManagerClient(c.cc)
	resp, err := client.ListGroups(ctx, &groupspb.ListGroupsRequest{View: groupspb.EViewMode_VIEW_MODE_DEFAULT})
	if err != nil {
		return nil, ToProblem(err)
	}
	groups := make([]Group, 0, len(resp.GetGroups()))
	for _, group := range resp.GetGroups() {
		groups = append(groups, Group{
			UID:         group.GetGroupId(),
			Name:        group.GetName(),
			Description: group.GetDescription(),
			ParentID:    group.GetParent(),
		})
	}
	return groups, nil
}
