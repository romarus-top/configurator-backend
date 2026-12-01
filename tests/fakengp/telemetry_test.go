package fakengp_test

import (
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	ptz "configurator-backend/gen/ngp/axxonsoft/bl/ptz"
	"configurator-backend/tests/fakengp"
)

const telemetryAP = "hosts/Node1/DeviceIpint.6/TelemetryControl.0"

func telemetryLogin(t *testing.T, e *env, login string) string {
	t.Helper()
	resp, err := e.auth.AuthenticateEx2(t.Context(), &authpb.AuthenticateRequest{UserName: login, Password: testPassword})
	if err != nil || resp.GetTokenValue() == "" {
		t.Fatalf("вход %s: %v, %v", login, resp, err)
	}
	return resp.GetTokenValue()
}

func acquireTelemetry(t *testing.T, e *env, token string) *ptz.AcquireSessionResponse {
	t.Helper()
	resp, err := ptz.NewTelemetryServiceClient(e.conn).AcquireSessionId(withToken(token), &ptz.AcquireSessionRequest{AccessPoint: telemetryAP, HostName: "Node1"})
	if err != nil {
		t.Fatalf("AcquireSessionId: %v", err)
	}
	return resp
}

func moveTelemetry(e *env, token string, sessionID int32) error {
	_, err := ptz.NewTelemetryServiceClient(e.conn).Move(withToken(token), &ptz.MoveRequest{
		AccessPoint: telemetryAP, SessionId: sessionID, Mode: &ptz.Capabilities{IsContinuous: true}, ValPan: 0.2,
	})
	return err
}

func TestTelemetrySessionExpires(t *testing.T) {
	e := newEnv(t)
	token := e.login(t).GetTokenValue()
	client := ptz.NewTelemetryServiceClient(e.conn)
	session := acquireTelemetry(t, e, token)
	wantExpiration := e.now.Add(10 * time.Second)
	if session.GetSessionId() == 0 || session.GetExpirationTime().AsTime() != wantExpiration {
		t.Fatalf("сессия = %v, срок = %v, want %v", session.GetSessionId(), session.GetExpirationTime().AsTime(), wantExpiration)
	}
	if err := moveTelemetry(e, token, session.GetSessionId()); err != nil {
		t.Fatal(err)
	}
	keep, err := client.KeepAlive(withToken(token), &ptz.SessionRequest{AccessPoint: telemetryAP, SessionId: session.GetSessionId()})
	if err != nil || !keep.GetResult() || keep.GetExpirationTime().AsTime() != e.now.Add(10*time.Second) {
		t.Fatalf("KeepAlive = %v, %v", keep, err)
	}
	*e.now = e.now.Add(9 * time.Second)
	if err := moveTelemetry(e, token, session.GetSessionId()); err != nil {
		t.Fatalf("KeepAlive не продлил сессию: %v", err)
	}
	*e.now = e.now.Add(2 * time.Second)
	if err := moveTelemetry(e, token, session.GetSessionId()); status.Code(err) != codes.Internal || status.Convert(err).Message() != "Move operation returned error: 1" {
		t.Fatalf("команда после срока: %v", err)
	}
	keep, err = client.KeepAlive(withToken(token), &ptz.SessionRequest{AccessPoint: telemetryAP, SessionId: session.GetSessionId()})
	if err != nil || keep.GetResult() || !keep.GetExpirationTime().AsTime().Equal(time.Unix(0, 0)) {
		t.Fatalf("KeepAlive после срока = %v, %v", keep, err)
	}
}

func TestTelemetryReacquireSameSession(t *testing.T) {
	e := newEnv(t)
	token := e.login(t).GetTokenValue()
	first := acquireTelemetry(t, e, token)
	second := acquireTelemetry(t, e, token)
	if second.GetSessionId() != first.GetSessionId() || !second.GetExpirationTime().AsTime().Equal(first.GetExpirationTime().AsTime()) {
		t.Fatalf("повторный захват = %v, первая = %v", second, first)
	}
	client := ptz.NewTelemetryServiceClient(e.conn)
	if _, err := client.ReleaseSessionId(withToken(token), &ptz.SessionRequest{AccessPoint: telemetryAP, SessionId: first.GetSessionId()}); err != nil {
		t.Fatal(err)
	}
	third := acquireTelemetry(t, e, token)
	if third.GetSessionId() == first.GetSessionId() {
		t.Fatalf("после ReleaseSessionId выдана прежняя сессия %d", third.GetSessionId())
	}
}

func TestTelemetryOperatorDenied(t *testing.T) {
	operator := fakengp.User{ID: "u1-id", Login: "u1", Name: "Operator", Enabled: true}
	e, _ := newEnvWithOptions(t, fakengp.Options{Users: []fakengp.User{testUser, operator}, Password: testPassword})
	client := ptz.NewTelemetryServiceClient(e.conn)
	if _, err := client.AcquireSessionId(withToken(telemetryLogin(t, e, "u1")), &ptz.AcquireSessionRequest{AccessPoint: telemetryAP}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("operator на свободной камере: %v", err)
	}
	rootToken := e.login(t).GetTokenValue()
	acquireTelemetry(t, e, rootToken)
	if _, err := client.AcquireSessionId(withToken(telemetryLogin(t, e, "u1")), &ptz.AcquireSessionRequest{AccessPoint: telemetryAP}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("operator на занятой камере: %v", err)
	}
}

func TestTelemetryNoSessionAccepted(t *testing.T) {
	e := newEnv(t)
	token := e.login(t).GetTokenValue()
	client := ptz.NewTelemetryServiceClient(e.conn)
	ctx := withToken(token)
	if err := moveTelemetry(e, token, 0); err != nil {
		t.Fatalf("Move без сессии: %v", err)
	}
	if _, err := client.Zoom(ctx, &ptz.CommonRequest{AccessPoint: telemetryAP, Value: 0.2}); err != nil {
		t.Fatalf("Zoom без сессии: %v", err)
	}
	if _, err := client.Iris(ctx, &ptz.CommonRequest{AccessPoint: telemetryAP, Value: 0.2}); err != nil {
		t.Fatalf("Iris без сессии: %v", err)
	}
	if _, err := client.SetPreset2(ctx, &ptz.SetPresetRequest{AccessPoint: telemetryAP, Position: 90, Label: "Без сессии"}); err != nil {
		t.Fatalf("SetPreset2 без сессии: %v", err)
	}
	if _, err := client.GoPreset(ctx, &ptz.GoPresetRequest{AccessPoint: telemetryAP, Position: 90, Speed: 0.5}); err != nil {
		t.Fatalf("GoPreset без сессии: %v", err)
	}
	if _, err := client.RemovePreset(ctx, &ptz.RemovePresetRequest{AccessPoint: telemetryAP, Position: 90}); err != nil {
		t.Fatalf("RemovePreset без сессии: %v", err)
	}
}

func TestTelemetryPresetsRoundTrip(t *testing.T) {
	e := newEnv(t)
	ctx := withToken(e.login(t).GetTokenValue())
	client := ptz.NewTelemetryServiceClient(e.conn)
	if _, err := client.SetPreset2(ctx, &ptz.SetPresetRequest{AccessPoint: telemetryAP, Position: 90, Label: "Исходный"}); err != nil {
		t.Fatal(err)
	}
	info, err := client.GetPresetsInfo(ctx, &ptz.GetPresetsInfoRequest{AccessPoint: telemetryAP})
	if err != nil || len(info.GetPresetInfo()) != 1 || info.GetPresetInfo()[0].GetLabel() != "Исходный" || info.GetPresetInfo()[0].GetPosition() != 90 {
		t.Fatalf("пресеты после SetPreset2 = %v, %v", info, err)
	}
	if _, err := client.ConfigurePreset(ctx, &ptz.ConfigurePresetRequest{AccessPoint: telemetryAP, Position: 90, Preset: &ptz.Preset{Label: "Переименованный"}}); err != nil {
		t.Fatal(err)
	}
	info, err = client.GetPresetsInfo(ctx, &ptz.GetPresetsInfoRequest{AccessPoint: telemetryAP})
	if err != nil || len(info.GetPresetInfo()) != 1 || info.GetPresetInfo()[0].GetLabel() != "Переименованный" {
		t.Fatalf("пресеты после ConfigurePreset = %v, %v", info, err)
	}
	if _, err := client.GoPreset(ctx, &ptz.GoPresetRequest{AccessPoint: telemetryAP, Position: 90, Speed: 0.5}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.RemovePreset(ctx, &ptz.RemovePresetRequest{AccessPoint: telemetryAP, Position: 90}); err != nil {
		t.Fatal(err)
	}
	info, err = client.GetPresetsInfo(ctx, &ptz.GetPresetsInfoRequest{AccessPoint: telemetryAP})
	if err != nil || len(info.GetPresetInfo()) != 0 {
		t.Fatalf("пресеты после RemovePreset = %v, %v", info, err)
	}
}

func TestTelemetryHigherPriorityPreempts(t *testing.T) {
	secondUser := fakengp.User{ID: "root2-id", Login: "root2", Name: "Root 2", Enabled: true}
	e, _ := newEnvWithOptions(t, fakengp.Options{Users: []fakengp.User{testUser, secondUser}, Password: testPassword})
	lowToken := telemetryLogin(t, e, "root2")
	low := acquireTelemetry(t, e, lowToken)
	high := acquireTelemetry(t, e, e.login(t).GetTokenValue())
	if high.GetSessionId() == low.GetSessionId() || high.GetErrorCode() != ptz.EErrorCode_NotError {
		t.Fatalf("вытеснение = %v, прежняя = %v", high, low)
	}
	again := acquireTelemetry(t, e, lowToken)
	if again.GetErrorCode() != ptz.EErrorCode_SessionUnavailable || again.GetSessionInfo().GetSubjectName() != "root" {
		t.Fatalf("низкий приоритет после вытеснения = %v", again)
	}
}
