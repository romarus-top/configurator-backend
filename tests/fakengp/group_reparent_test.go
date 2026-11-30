package fakengp_test

import (
	"slices"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	groupspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/groups"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

const (
	reparentP  = "43000001-0000-4000-8000-000000000001"
	reparentT  = "43000001-0000-4000-8000-000000000002"
	reparentS1 = "43000001-0000-4000-8000-000000000003"
	reparentS2 = "43000001-0000-4000-8000-000000000004"
)

func reparentClient(e *env) groupspb.GroupManagerClient {
	return groupspb.NewGroupManagerClient(e.conn)
}

func reparentGroup(t *testing.T, client groupspb.GroupManagerClient, token, id string) *groupspb.Group {
	t.Helper()
	groups, err := client.ListGroups(withToken(token), &groupspb.ListGroupsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range groups.GetGroups() {
		if group.GetGroupId() == id {
			return group
		}
	}
	t.Fatalf("группа %s не найдена", id)
	return nil
}

func addReparentGroups(t *testing.T, client groupspb.GroupManagerClient, token string) {
	t.Helper()
	_, err := client.ChangeGroups(withToken(token), &groupspb.ChangeGroupsRequest{AddedGroups: []*groupspb.Group{
		{GroupId: reparentP, Name: "P", Description: "описание P"},
		{GroupId: reparentT, Name: "T", Description: "описание T"},
		{GroupId: reparentS1, Name: "S1", Parent: reparentP},
		{GroupId: reparentS2, Name: "S2", Parent: reparentP},
	}})
	if err != nil {
		t.Fatalf("ChangeGroups(add): %v", err)
	}
}

func moveReparentGroup(t *testing.T, client groupspb.GroupManagerClient, token, id, parent string) error {
	t.Helper()
	_, err := client.ChangeGroups(withToken(token), &groupspb.ChangeGroupsRequest{ChangedGroupsInfo: []*groupspb.Group{{
		GroupId: id, Name: "P", Description: "описание P", Parent: parent,
	}}})
	return err
}

func TestChangeGroupsReparent(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	client := reparentClient(e)
	addReparentGroups(t, client, token)
	if _, err := client.SetObjectsMembership(withToken(token), &groupspb.SetObjectsMembershipRequest{AddedObjects: []*groupspb.Membership{
		{Object: cameraUID, GroupId: reparentP}, {Object: cameraUID, GroupId: reparentS1},
	}}); err != nil {
		t.Fatal(err)
	}

	if err := moveReparentGroup(t, client, token, reparentP, reparentT); err != nil {
		t.Fatalf("P → T: %v", err)
	}
	if got := reparentGroup(t, client, token, reparentP); got.GetParent() != reparentT || got.GetName() != "P" || got.GetDescription() != "описание P" {
		t.Fatalf("P после переноса = %v", got)
	}
	for _, id := range []string{reparentS1, reparentS2} {
		if got := reparentGroup(t, client, token, id); got.GetParent() != reparentP {
			t.Fatalf("подпапка %s отделилась: %v", id, got)
		}
	}
	camera, notFound := batchGetFakeCamera(t, e, cameraUID)
	if camera == nil || len(notFound) != 0 || !slices.Contains(camera.GetGroupIds(), reparentP) || !slices.Contains(camera.GetGroupIds(), reparentS1) {
		t.Fatalf("члены после переноса: camera=%v not_found=%v", camera, notFound)
	}

	if err := moveReparentGroup(t, client, token, reparentP, ""); err != nil {
		t.Fatalf("P → корень пустым parent: %v", err)
	}
	if got := reparentGroup(t, client, token, reparentP); got.GetParent() != defaultGroupID {
		t.Fatalf("пустой parent = %q, хотели GUID корня", got.GetParent())
	}
	if err := moveReparentGroup(t, client, token, reparentP, defaultGroupID); err != nil {
		t.Fatalf("P → корень явным GUID: %v", err)
	}
	if got := reparentGroup(t, client, token, reparentP); got.GetParent() != defaultGroupID {
		t.Fatalf("явный GUID корня = %q", got.GetParent())
	}
}

func TestChangeGroupsCycleRejected(t *testing.T) {
	n := loadedNotifierEnv(t)
	filters := includeEventTypes(eventspb.EEventType_ET_SharedConfigChangedEvent)
	stream, cancel := n.pull(t, "groups-reparent-reject", filters)
	defer cancel()
	n.awaitActive(t, "groups-reparent-reject", filters)
	client := reparentClient(n.env)
	_, err := client.ChangeGroups(withToken(n.token), &groupspb.ChangeGroupsRequest{AddedGroups: []*groupspb.Group{
		{GroupId: reparentP, Name: "P", Description: "описание P"},
		{GroupId: reparentT, Name: "T"},
		{GroupId: reparentS1, Name: "S1", Parent: reparentP},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for range 6 {
		nextEvent(t, stream)
	}

	for _, parent := range []string{reparentP, reparentS1, "43000001-ffff-4000-8000-000000000000"} {
		if err := moveReparentGroup(t, client, n.token, reparentP, parent); status.Code(err) != codes.Internal || status.Convert(err).Message() != "Operation failed" {
			t.Errorf("parent %q: %v, хотели INTERNAL Operation failed", parent, err)
		}
	}
	_, err = client.ChangeGroups(withToken(n.token), &groupspb.ChangeGroupsRequest{ChangedGroupsInfo: []*groupspb.Group{
		{GroupId: reparentP, Name: "частичная правка", Parent: reparentT},
		{GroupId: reparentS1, Name: "S1", Parent: "43000001-ffff-4000-8000-000000000000"},
	}})
	if status.Code(err) != codes.Internal {
		t.Fatalf("атомарный запрос = %v, хотели INTERNAL", err)
	}
	if got := reparentGroup(t, client, n.token, reparentP); got.GetParent() != defaultGroupID || got.GetName() != "P" || got.GetDescription() != "описание P" {
		t.Fatalf("P изменилась после отказов: %v", got)
	}
	if got := reparentGroup(t, client, n.token, reparentS1); got.GetParent() != reparentP {
		t.Fatalf("S1 изменилась после отказов: %v", got)
	}
	expectNoEvent(t, stream, cancel)
}

func TestChangeGroupsEmptyNameErases(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	client := reparentClient(e)
	const id = "43000002-0000-4000-8000-000000000001"
	if _, err := client.ChangeGroups(withToken(token), &groupspb.ChangeGroupsRequest{AddedGroups: []*groupspb.Group{{
		GroupId: id, Name: "До", Description: "описание до",
	}}}); err != nil {
		t.Fatal(err)
	}
	if got := reparentGroup(t, client, token, id); got.GetDescription() != "описание до" {
		t.Fatalf("описание после создания = %q", got.GetDescription())
	}
	if _, err := client.ChangeGroups(withToken(token), &groupspb.ChangeGroupsRequest{ChangedGroupsInfo: []*groupspb.Group{{
		GroupId: id, Name: "", Description: "", Parent: defaultGroupID,
	}}}); err != nil {
		t.Fatal(err)
	}
	if got := reparentGroup(t, client, token, id); got.GetName() != "" || got.GetDescription() != "" {
		t.Fatalf("пустые поля не стёрли значения: %v", got)
	}
}

func nextSharedGroupEvent(t *testing.T, stream eventStream) *eventspb.SharedConfigChangedEvent {
	t.Helper()
	event := nextEvent(t, stream)
	body := &eventspb.SharedConfigChangedEvent{}
	if event.GetEventType() != eventspb.EEventType_ET_SharedConfigChangedEvent || event.GetBody().UnmarshalTo(body) != nil {
		t.Fatalf("не SharedConfigChangedEvent: %v", event)
	}
	return body
}

func TestChangeGroupsReparentEventCounts(t *testing.T) {
	_, writer, neighbor := newSharedKVReplicaEnv(t)
	if err := writer.server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	if err := neighbor.server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	filters := includeEventTypes(eventspb.EEventType_ET_SharedConfigChangedEvent)
	writerStream, writerCancel := writer.pull(t, "groups-reparent-writer", filters)
	defer writerCancel()
	neighborStream, neighborCancel := neighbor.pull(t, "groups-reparent-neighbor", filters)
	defer neighborCancel()
	writer.awaitActive(t, "groups-reparent-writer", filters)
	neighbor.awaitActive(t, "groups-reparent-neighbor", filters)
	client := reparentClient(writer.env)
	_, err := client.ChangeGroups(withToken(writer.token), &groupspb.ChangeGroupsRequest{AddedGroups: []*groupspb.Group{
		{GroupId: reparentP, Name: "P"}, {GroupId: reparentT, Name: "T"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for range 4 {
		nextSharedGroupEvent(t, writerStream)
		nextSharedGroupEvent(t, neighborStream)
	}

	if err := moveReparentGroup(t, client, writer.token, reparentP, reparentT); err != nil {
		t.Fatal(err)
	}
	wantWriter := []struct {
		action eventspb.SharedConfigChangedEvent_ChangeAction
		name   string
	}{
		{eventspb.SharedConfigChangedEvent_REMOVED, "relations/Relation." + defaultGroupID + "." + reparentP},
		{eventspb.SharedConfigChangedEvent_CHANGED, "groups/Group." + reparentP},
		{eventspb.SharedConfigChangedEvent_ADDED, "relations/Relation." + reparentT + "." + reparentP},
		{eventspb.SharedConfigChangedEvent_CHANGED, "groups/Group." + reparentP},
	}
	for i, want := range wantWriter {
		if got := nextSharedGroupEvent(t, writerStream); got.GetAction() != want.action || got.GetName() != want.name {
			t.Errorf("узел записи, событие %d = %v %s, хотели %v %s", i, got.GetAction(), got.GetName(), want.action, want.name)
		}
	}
	wantNeighbor := []int{0, 3, 2}
	for i, writerIndex := range wantNeighbor {
		want := wantWriter[writerIndex]
		if got := nextSharedGroupEvent(t, neighborStream); got.GetAction() != want.action || got.GetName() != want.name {
			t.Errorf("сосед, событие %d = %v %s, хотели %v %s", i, got.GetAction(), got.GetName(), want.action, want.name)
		}
	}
	expectNoEvent(t, writerStream, writerCancel)
	expectNoEvent(t, neighborStream, neighborCancel)
}
