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

// SetMembership добавляет и удаляет пары членства, не заменяя остальные группы.
// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:53-102,224-263 — инкрементальная операция и failed_* без причины.
func (c *Conn) SetMembership(ctx context.Context, uid string, add, remove []string) (bool, error) {
	if len(add) == 0 && len(remove) == 0 {
		return false, nil
	}
	client := groupspb.NewGroupManagerClient(c.cc)
	req := &groupspb.SetObjectsMembershipRequest{
		AddedObjects:   make([]*groupspb.Membership, 0, len(add)),
		RemovedObjects: make([]*groupspb.Membership, 0, len(remove)),
	}
	for _, groupID := range add {
		req.AddedObjects = append(req.AddedObjects, &groupspb.Membership{Object: uid, GroupId: groupID})
	}
	for _, groupID := range remove {
		req.RemovedObjects = append(req.RemovedObjects, &groupspb.Membership{Object: uid, GroupId: groupID})
	}
	resp, err := client.SetObjectsMembership(ctx, req)
	if err != nil {
		return false, ToProblem(err)
	}
	return len(resp.GetFailedAddedObjects()) > 0 || len(resp.GetFailedRemovedObjects()) > 0, nil
}

// ChangeGroups создаёт и удаляет группы с клиентскими GUID.
// Повторное создание и удаление отсутствующей группы возвращают ошибку NGP, а не no-op.
func (c *Conn) ChangeGroups(ctx context.Context, add, remove []Group) error {
	if err := ctx.Err(); err != nil {
		return ToProblem(err)
	}
	if len(add) == 0 && len(remove) == 0 {
		return nil
	}
	req := &groupspb.ChangeGroupsRequest{}
	for _, group := range add {
		req.AddedGroups = append(req.AddedGroups, &groupspb.Group{
			GroupId: group.UID, Name: group.Name, Description: group.Description, Parent: group.ParentID,
		})
	}
	for _, group := range remove {
		req.RemovedGroups = append(req.RemovedGroups, group.UID)
	}
	client := groupspb.NewGroupManagerClient(c.cc)
	_, err := client.ChangeGroups(ctx, req)
	if err != nil {
		return ToProblem(err)
	}
	return nil
}

// ChangeGroup меняет имя и родителя существующей группы.
// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:409-440 — changed_groups_info обновляет пакет группы.
func (c *Conn) ChangeGroup(ctx context.Context, group Group) error {
	req := &groupspb.ChangeGroupsRequest{ChangedGroupsInfo: []*groupspb.Group{{
		GroupId: group.UID, Name: group.Name, Description: group.Description, Parent: group.ParentID,
	}}}
	_, err := groupspb.NewGroupManagerClient(c.cc).ChangeGroups(ctx, req)
	if err != nil {
		return ToProblem(err)
	}
	return nil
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
