package ngp

import (
	"context"
	"slices"
	"testing"
	"time"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/anypb"
)

type roleAuthClient struct {
	authpb.AuthenticationServiceClient
}

func (roleAuthClient) AuthenticateEx2(context.Context, *authpb.AuthenticateRequest, ...grpc.CallOption) (*authpb.AuthenticateResponseEx, error) {
	return &authpb.AuthenticateResponseEx{TokenValue: "initial", UserId: "user", RolesIds: []string{"role-z", "role-a"}}, nil
}

func (roleAuthClient) RenewSession2(context.Context, *authpb.RenewSessionRequest, ...grpc.CallOption) (*authpb.AuthenticateResponseEx, error) {
	return &authpb.AuthenticateResponseEx{TokenValue: "renewed", UserId: "user", RolesIds: []string{"role-c", "role-a"}}, nil
}

func TestSessionRoleIDs(t *testing.T) {
	conn := &Conn{auth: roleAuthClient{}}
	session, err := conn.Authenticate(t.Context(), "operator", "")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(session.RoleIDs, []string{"role-z", "role-a"}) {
		t.Errorf("роли после входа = %v", session.RoleIDs)
	}
	renewed, err := conn.Renew(t.Context(), session, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(renewed.RoleIDs, []string{"role-c", "role-a"}) {
		t.Errorf("роли после продления = %v", renewed.RoleIDs)
	}
}

func TestConvertUnitForms(t *testing.T) {
	opaque := &configpb.UnitDescriptor{Uid: "opaque", Type: "VideoChannel"}
	readOnly := &configpb.UnitDescriptor{
		Uid: "readonly", Type: "VideoChannel", DisplayName: "Камера", Status: configpb.EUnitStatus_UNIT_STATUS_ACTIVE,
		Properties: []*configpb.PropertyDescriptor{{Id: "password", Readonly: true}},
	}
	full := &configpb.UnitDescriptor{
		Uid: "full", Type: "VideoChannel", DisplayName: "Камера", Status: configpb.EUnitStatus_UNIT_STATUS_ACTIVE,
		Properties: []*configpb.PropertyDescriptor{{Id: "name", Readonly: true}, {Id: "password"}},
	}
	full.Units = []*configpb.UnitDescriptor{opaque, readOnly}
	for _, tc := range []struct {
		name string
		desc *configpb.UnitDescriptor
		want UnitForm
	}{
		{"opaque", opaque, FormOpaque},
		{"readonly", readOnly, FormReadOnly},
		{"full", full, FormFull},
		{"without_properties", &configpb.UnitDescriptor{DisplayName: "Узел"}, FormUnknown},
		{"nil", nil, FormUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := convertUnit(tc.desc).Form; got != tc.want {
				t.Errorf("форма = %v, ожидали %v", got, tc.want)
			}
		})
	}
	children := convertUnit(full).Children
	if len(children) != 2 || children[0].Form != FormOpaque || children[1].Form != FormReadOnly {
		t.Errorf("формы дочерних юнитов = %+v", children)
	}
}

func TestConvertCameraArmState(t *testing.T) {
	const typ = eventspb.EEventType_ET_CameraArmStateEvent
	if !slices.Contains(subscriptionTypes, typ) {
		t.Error("в подписке нет события типа 21")
	}
	for _, tc := range []struct {
		title  string
		state  eventspb.CameraArmStateEvent_ECameraArmState
		action string
		login  string
	}{
		{"disarm", eventspb.CameraArmStateEvent_CS_Disarm, Disarm, ""},
		{"arm", eventspb.CameraArmStateEvent_CS_Arm, Arm, ""},
		{"private", eventspb.CameraArmStateEvent_CS_ArmPrivate, ArmPrivate, "operator"},
	} {
		t.Run(tc.title, func(t *testing.T) {
			body, err := anypb.New(&eventspb.CameraArmStateEvent{
				State: tc.state, Initiator: "operator",
				Camera:   &eventspb.ComponentRef{AccessPoint: "camera-ap"},
				NodeInfo: &eventspb.NodeRef{Name: "node"},
			})
			if err != nil {
				t.Fatal(err)
			}
			got, ok := convertEvent(&eventspb.Event{EventType: typ, Body: body, External: true})
			want := Event{Kind: KindArm, Source: SourceArm, Name: "camera-ap", Action: tc.action, Login: tc.login, Node: "node", External: true}
			if !ok || got != want {
				t.Errorf("событие = %+v, принято = %v, ожидали %+v", got, ok, want)
			}
		})
	}
}
