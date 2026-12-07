package fakengp_test

import (
	"fmt"
	"net/http"
	"regexp"
	"testing"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/tests/fakengp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func addSecurityUser(t *testing.T, client securitypb.SecurityServiceClient, token, id, login, password string) *securitypb.User {
	t.Helper()
	user := &securitypb.User{Index: id, Login: login, Name: login, Enabled: true}
	_, err := client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{
		AddedUsers:            []*securitypb.User{user},
		ModifiedUserPasswords: []*securitypb.UserPasswordAssignment{{UserIndex: id, Password: password}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return user
}

func loginSecurityUser(t *testing.T, e *env, login, password string) *authpb.AuthenticateResponseEx {
	t.Helper()
	resp, err := e.auth.AuthenticateEx2(t.Context(), &authpb.AuthenticateRequest{UserName: login, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestChangeConfigTwoCommits(t *testing.T) {
	e, server, client, token := securityEnv(t, fakengp.Options{})
	n := &notifierEnv{env: e, server: server, client: eventspb.NewDomainNotifierClient(e.conn), token: token}
	filters := includeEventTypes(eventspb.EEventType_ET_SharedConfigChangedEvent)
	stream, cancel := n.pull(t, "security-two-commits", filters)
	defer cancel()
	n.awaitActive(t, "security-two-commits", filters)
	addSecurityUser(t, client, token, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1", "two.commits", "Initial-pass-1")
	for i := 0; i < 2; i++ {
		event := nextEvent(t, stream)
		body := &eventspb.SharedConfigChangedEvent{}
		if err := event.GetBody().UnmarshalTo(body); err != nil {
			t.Fatal(err)
		}
		want := "security/SecurityManager.0"
		if i == 1 {
			want = "security/ShadowPasswdBackend.0"
		}
		if body.GetName() != want || body.GetAction() != eventspb.SharedConfigChangedEvent_CHANGED {
			t.Fatalf("событие %d = %v, ожидался пакет %s", i, body, want)
		}
	}
}

func TestChangeConfigPasswordPolicyInvalidArgument(t *testing.T) {
	_, _, client, token := securityEnv(t, fakengp.Options{})
	roleID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2"
	_, err := client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{AddedRoles: []*securitypb.Role{{Index: roleID, Name: "policy-before"}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{
		ModifiedPwdPolicy: &securitypb.PasswordPoliciesModification{
			Method: securitypb.EModificationMethod_MM_OVERWRITE_DATA,
			Data:   []*securitypb.PasswordPolicy{{PolicyName: "strict", Guid: "strict", MinimumPasswordLength: 12, ComplexityRequirements: securitypb.PasswordPolicy_NONE}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{
		ModifiedRoles:         []*securitypb.Role{{Index: roleID, Name: "policy-after"}},
		ModifiedUserPasswords: []*securitypb.UserPasswordAssignment{{UserIndex: "90000001-0000-4000-8000-000000000000", Password: "short"}},
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("короткий пароль: %v", err)
	}
	roles, listErr := client.ListRoles(withToken(token), &securitypb.ListRolesRequest{PageSize: 500})
	if listErr != nil {
		t.Fatal(listErr)
	}
	for _, role := range roles.GetRoles() {
		if role.GetIndex() == roleID && role.GetName() != "policy-before" {
			t.Fatalf("основная правка записана до отказа пароля: %v", role)
		}
	}
}

func TestChangeConfigEncodedPasswordRejected(t *testing.T) {
	_, _, client, token := securityEnv(t, fakengp.Options{})
	_, err := client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{
		ModifiedPwdPolicy: &securitypb.PasswordPoliciesModification{
			Method: securitypb.EModificationMethod_MM_OVERWRITE_DATA,
			Data:   []*securitypb.PasswordPolicy{{MinimumPasswordLength: 1, ComplexityRequirements: securitypb.PasswordPolicy_NONE}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	roleID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3"
	_, err = client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{
		AddedRoles:            []*securitypb.Role{{Index: roleID, Name: "encoded-must-not-write"}},
		ModifiedUserPasswords: []*securitypb.UserPasswordAssignment{{UserIndex: "90000001-0000-4000-8000-000000000000", EncodedPassword: "encoded"}},
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("encoded_password: %v", err)
	}
	roles, listErr := client.ListRoles(withToken(token), &securitypb.ListRolesRequest{PageSize: 500})
	if listErr != nil {
		t.Fatal(listErr)
	}
	for _, role := range roles.GetRoles() {
		if role.GetIndex() == roleID {
			t.Fatalf("роль записана вместе с отклонённым encoded_password: %v", role)
		}
	}
}

func TestChangeConfigPasswordHistorySilent(t *testing.T) {
	e, _, client, token := securityEnv(t, fakengp.Options{})
	const userID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4"
	addSecurityUser(t, client, token, userID, "history.user", "First-pass-1")
	_, err := client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{
		ModifiedPwdPolicy: &securitypb.PasswordPoliciesModification{
			Method: securitypb.EModificationMethod_MM_OVERWRITE_DATA,
			Data:   []*securitypb.PasswordPolicy{{MinimumPasswordLength: 0, ComplexityRequirements: securitypb.PasswordPolicy_NONE, PasswordHistoryCount: 3}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{
		ModifiedUserPasswords: []*securitypb.UserPasswordAssignment{{UserIndex: userID, Password: "Second-pass-2"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{
		ModifiedUsers:         []*securitypb.User{{Index: userID, Login: "history.user", Name: "history.user", Comment: "after-repeat", Enabled: true}},
		ModifiedUserPasswords: []*securitypb.UserPasswordAssignment{{UserIndex: userID, Password: "First-pass-1"}},
	})
	if err != nil {
		t.Fatalf("повтор пароля должен быть тихим OK: %v", err)
	}
	if got := loginSecurityUser(t, e, "history.user", "First-pass-1").GetErrorCode(); got != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_WRONG_CREDENTIALS {
		t.Fatalf("прежний пароль из истории неожиданно принят: %v", got)
	}
	if got := loginSecurityUser(t, e, "history.user", "Second-pass-2").GetErrorCode(); got != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK {
		t.Fatalf("текущий пароль не работает: %v", got)
	}
}

func TestChangeConfigDuplicateIndexInternal(t *testing.T) {
	_, _, client, token := securityEnv(t, fakengp.Options{})
	const roleID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa5"
	_, err := client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{AddedRoles: []*securitypb.Role{{Index: roleID, Name: "first-name"}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{AddedRoles: []*securitypb.Role{{Index: roleID, Name: "second-name"}}})
	if status.Code(err) != codes.Internal || status.Convert(err).Message() != "Operation failed" {
		t.Fatalf("повтор uid: %v", err)
	}
	roles, listErr := client.ListRoles(withToken(token), &securitypb.ListRolesRequest{PageSize: 500})
	if listErr != nil {
		t.Fatal(listErr)
	}
	for _, role := range roles.GetRoles() {
		if role.GetIndex() == roleID && role.GetName() != "first-name" {
			t.Fatalf("повтор uid перезаписал роль: %v", role)
		}
	}
}

func TestChangeConfigRaceInternal(t *testing.T) {
	_, server, client, token := securityEnv(t, fakengp.Options{})
	rec := postControlPath(t, server.ControlHandler(), "/control/security", `{"raceNext":true}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("raceNext: %d %s", rec.Code, rec.Body)
	}
	_, err := client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{AddedRoles: []*securitypb.Role{{Name: "race-loser"}}})
	if status.Code(err) != codes.Internal || status.Convert(err).Message() != "Operation failed" {
		t.Fatalf("гонка: %v", err)
	}
	roles, listErr := client.ListRoles(withToken(token), &securitypb.ListRolesRequest{PageSize: 500})
	if listErr != nil {
		t.Fatal(listErr)
	}
	for _, role := range roles.GetRoles() {
		if role.GetName() == "race-loser" {
			t.Fatalf("проигравший CAS записан: %v", role)
		}
	}
}

func TestLockTemporaryAndPermanent(t *testing.T) {
	e, _, client, token := securityEnv(t, fakengp.Options{})
	const userID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa6"
	user := addSecurityUser(t, client, token, userID, "lock.user", "Lock-pass-1")
	setPolicy := func(minutes int64) {
		t.Helper()
		_, err := client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{
			ModifiedPwdPolicy: &securitypb.PasswordPoliciesModification{
				Method: securitypb.EModificationMethod_MM_OVERWRITE_DATA,
				Data:   []*securitypb.PasswordPolicy{{MinimumPasswordLength: 0, ComplexityRequirements: securitypb.PasswordPolicy_NONE, MaximumFailedLogonAttempts: 2, AccountLockoutDurationMinutes: minutes}},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	lock := func() *securitypb.User {
		t.Helper()
		for i := 0; i < 2; i++ {
			loginSecurityUser(t, e, "lock.user", "wrong")
		}
		resp, err := client.ListUsers(withToken(token), &securitypb.ListUsersRequest{PageSize: 500})
		if err != nil {
			t.Fatal(err)
		}
		for _, current := range resp.GetUsers() {
			if current.GetIndex() == userID {
				return current
			}
		}
		t.Fatal("пользователь не найден")
		return nil
	}
	setPolicy(2)
	locked := lock()
	if !regexp.MustCompile(`^\d{8}T\d{6}$`).MatchString(locked.GetLockedTill()) || !locked.GetEnabled() {
		t.Fatalf("временная блокировка: %v", locked)
	}
	user.LockedTill = ""
	_, err := client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{ModifiedUsers: []*securitypb.User{user}})
	if err != nil {
		t.Fatal(err)
	}
	if got := loginSecurityUser(t, e, "lock.user", "Lock-pass-1").GetErrorCode(); got != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK {
		t.Fatalf("после снятия временной блокировки: %v", got)
	}
	setPolicy(0)
	locked = lock()
	if locked.GetEnabled() || locked.GetLockedTill() != "" {
		t.Fatalf("постоянная блокировка: %v", locked)
	}
	user.Enabled = true
	_, err = client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{ModifiedUsers: []*securitypb.User{user}})
	if err != nil {
		t.Fatal(err)
	}
	if got := loginSecurityUser(t, e, "lock.user", "Lock-pass-1").GetErrorCode(); got != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK {
		t.Fatalf("после снятия постоянной блокировки: %v", got)
	}
	_, err = client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{ModifiedUsers: []*securitypb.User{user}})
	if err != nil {
		t.Fatalf("повторное снятие без блокировки: %v", err)
	}
}

func TestControlSecurityHoldBetweenCommits(t *testing.T) {
	_, server, client, token := securityEnv(t, fakengp.Options{})
	rec := postControlPath(t, server.ControlHandler(), "/control/security", `{"holdBetweenCommits":true}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("holdBetweenCommits: %d %s", rec.Code, rec.Body)
	}
	result := make(chan error, 1)
	go func() {
		_, err := client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{
			AddedRoles:            []*securitypb.Role{{Index: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa7", Name: "between"}},
			ModifiedUserPasswords: []*securitypb.UserPasswordAssignment{{UserIndex: "90000001-0000-4000-8000-000000000000", Password: "Another-pass-1"}},
		})
		result <- err
	}()
	for i := 0; i < 100; i++ {
		roles, err := client.ListRoles(withToken(token), &securitypb.ListRolesRequest{PageSize: 500})
		if err == nil {
			found := false
			for _, role := range roles.GetRoles() {
				found = found || role.GetName() == "between"
			}
			if found {
				goto held
			}
		}
	}
	t.Fatal("первая фиксация не стала видна")
held:
	select {
	case err := <-result:
		t.Fatalf("RPC завершился до снятия удержания: %v", err)
	default:
	}
	rec = postControlPath(t, server.ControlHandler(), "/control/security", `{"holdBetweenCommits":false}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("снятие удержания: %d %s", rec.Code, rec.Body)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestControlSecurityBypassEdit(t *testing.T) {
	_, server, client, token := securityEnv(t, fakengp.Options{})
	body := fmt.Sprintf(`{"bypassEdit":{"modifiedRoles":[{"index":%q,"name":"Администратор","comment":"Внешний клиент"}]}}`, builtinAdminRoleID)
	rec := postControlPath(t, server.ControlHandler(), "/control/security", body)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("bypassEdit: %d %s", rec.Code, rec.Body)
	}
	roles, err := client.ListRoles(withToken(token), &securitypb.ListRolesRequest{PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range roles.GetRoles() {
		if role.GetIndex() == builtinAdminRoleID && role.GetComment() != "Внешний клиент" {
			t.Fatalf("внешняя правка не видна: %v", role)
		}
	}
}

// ПС-1 приёмки 3.2: застревание держится при повторе и пустой записи прав, снимается записью,
// которая меняет права роли (ngp-ответы-3.2.md, 17.5).
func TestChangeConfigStuckUntilGlobalChange(t *testing.T) {
	_, server, client, token := securityEnv(t, fakengp.Options{})
	const roleID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaab1"
	newSecurityRole(t, client, token, roleID, "stuck-role")
	if rec := postControlPath(t, server.ControlHandler(), "/control/security", `{"stuck":true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("stuck: %d %s", rec.Code, rec.Body)
	}
	change := func() error {
		_, err := client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{ModifiedRoles: []*securitypb.Role{{Index: roleID, Name: "stuck-role", Comment: "после"}}})
		return err
	}
	for i := 0; i < 2; i++ {
		if err := change(); status.Code(err) != codes.Internal {
			t.Fatalf("застревание, попытка %d: %v", i+1, err)
		}
	}
	if _, err := client.SetGlobalPermissions(withToken(token), &securitypb.SetGlobalPermissionsRequest{}); err != nil {
		t.Fatal(err)
	}
	if err := change(); status.Code(err) != codes.Internal {
		t.Fatalf("пустая запись прав сняла застревание: %v", err)
	}
	set := func(m securitypb.EMapAccess) {
		t.Helper()
		_, err := client.SetGlobalPermissions(withToken(token), &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{roleID: {MapsAccess: m}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	set(securitypb.EMapAccess_MAP_ACCESS_VIEW_ONLY)
	if err := change(); status.Code(err) != codes.Internal {
		t.Fatalf("сразу после толчка — окно перечитывания, ждали INTERNAL: %v", err)
	}
	if err := change(); err != nil {
		t.Fatalf("запись прав не сняла застревание: %v", err)
	}
	// Запись тех же прав коммита не даёт и застревание не снимает.
	postControlPath(t, server.ControlHandler(), "/control/security", `{"stuck":true}`)
	set(securitypb.EMapAccess_MAP_ACCESS_VIEW_ONLY)
	if err := change(); status.Code(err) != codes.Internal {
		t.Fatalf("запись тех же прав сняла застревание: %v", err)
	}
}

// Общий INTERNAL не доказывает отказ: applyThenFailNext записывает и отвечает INTERNAL.
func TestChangeConfigApplyThenFail(t *testing.T) {
	_, server, client, token := securityEnv(t, fakengp.Options{})
	postControlPath(t, server.ControlHandler(), "/control/security", `{"applyThenFailNext":true}`)
	const roleID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaab2"
	_, err := client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{AddedRoles: []*securitypb.Role{{Index: roleID, Name: "applied-role"}}})
	if status.Code(err) != codes.Internal {
		t.Fatalf("ответ: %v", err)
	}
	roles, err := client.ListRoles(withToken(token), &securitypb.ListRolesRequest{PageSize: 500})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, role := range roles.GetRoles() {
		found = found || role.GetIndex() == roleID
	}
	if !found {
		t.Fatal("роль не записана")
	}
	_, err = client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{ModifiedRoles: []*securitypb.Role{{Index: roleID, Name: "applied-role", Comment: "дальше"}}})
	if err != nil {
		t.Fatalf("флаг разовый: %v", err)
	}
}
