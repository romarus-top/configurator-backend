package fakengp_test

import (
	"testing"

	groupspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/groups"
)

func TestFakeListGroupsDefaultRoot(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	client := groupspb.NewGroupManagerClient(e.conn)

	resp, err := client.ListGroups(withToken(tok), &groupspb.ListGroupsRequest{View: groupspb.EViewMode_VIEW_MODE_DEFAULT})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetGroups()) != 32 {
		t.Fatalf("групп = %d, want 32", len(resp.GetGroups()))
	}
	byID := make(map[string]*groupspb.Group, len(resp.GetGroups()))
	for _, group := range resp.GetGroups() {
		byID[group.GetGroupId()] = group
	}
	root := byID[defaultGroupID]
	if root == nil {
		t.Fatal("нет группы Default")
	}
	if root.GetName() != "Домен 1" || root.GetParent() != "" || len(root.GetGroups()) != 0 {
		t.Fatalf("Default: name=%q parent=%q children=%d", root.GetName(), root.GetParent(), len(root.GetGroups()))
	}
	folder := byID["40000003-0000-4000-8000-000000000000"]
	if folder == nil || folder.GetName() != "Входная группа" || folder.GetParent() != "40000002-0000-4000-8000-000000000000" {
		t.Fatalf("папка: %v", folder)
	}
}

func TestFakeBatchGetGroupsUnknownID(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	client := groupspb.NewGroupManagerClient(e.conn)
	const known = "40000003-0000-4000-8000-000000000000"
	const unknown = "99999999-0000-4000-8000-000000000000"

	resp, err := client.BatchGetGroups(withToken(tok), &groupspb.BatchGetGroupsRequest{GroupIds: []string{known, unknown}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetGroups()) != 1 || resp.GetGroups()[0].GetGroupId() != known {
		t.Fatalf("группы: %v", resp.GetGroups())
	}
	if len(resp.GetNotFoundGroups()) != 1 || resp.GetNotFoundGroups()[0] != unknown {
		t.Fatalf("not_found_groups: %v", resp.GetNotFoundGroups())
	}
}

func TestFakeBatchGetGroupsWithSubGroups(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	client := groupspb.NewGroupManagerClient(e.conn)

	resp, err := client.BatchGetGroups(withToken(tok), &groupspb.BatchGetGroupsRequest{
		GroupIds:      []string{"40000002-0000-4000-8000-000000000000"},
		WithSubGroups: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetGroups()) != 1 {
		t.Fatalf("корней = %d, want 1", len(resp.GetGroups()))
	}
	children := resp.GetGroups()[0].GetGroups()
	for _, child := range children {
		if child.GetGroupId() == "40000003-0000-4000-8000-000000000000" {
			return
		}
	}
	t.Fatalf("нет дочерней группы 40000003: %v", children)
}
