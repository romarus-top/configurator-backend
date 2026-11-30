package fakengp_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func fakeTokenIssuer(t *testing.T, value string) string {
	t.Helper()
	parts := strings.Split(value, ".")
	if len(parts) != 3 {
		t.Fatalf("токен не JWT: %d частей", len(parts))
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("payload не base64url: %v", err)
	}
	var claims struct {
		Issuer string `json:"iss"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Issuer == "" {
		t.Fatalf("нет iss: %v", err)
	}
	return claims.Issuer
}

func newIssuerNode(t *testing.T, node string, key []byte) *env {
	t.Helper()
	e, _ := newEnvWithOptions(t, fakengp.Options{
		Users: []fakengp.User{testUser}, Password: testPassword, Nodes: []string{node}, TokenKey: key,
	})
	return e
}

func TestTokenIssuerUsesFixtureNode(t *testing.T) {
	e, server := newEnvServer(t)
	if err := server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	if got := fakeTokenIssuer(t, e.login(t).GetTokenValue()); got != testNodeUID {
		t.Fatalf("iss набора = %q, хотели текущий узел %s", got, testNodeUID)
	}
}

func TestTokenIssuerFollowsRenewNode(t *testing.T) {
	key := []byte("p13b-test-domain-key")
	node1 := newIssuerNode(t, "Node1", key)
	node2 := newIssuerNode(t, "Node2", key)
	first := node1.login(t)
	if got := fakeTokenIssuer(t, first.GetTokenValue()); got != "Node1" {
		t.Fatalf("iss входа = %q, хотели Node1", got)
	}

	second, err := node2.auth.RenewSession2(withToken(first.GetTokenValue()), &authpb.RenewSessionRequest{})
	if err != nil || second.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK {
		t.Fatalf("продление на Node2: resp=%v err=%v", second, err)
	}
	if got := fakeTokenIssuer(t, second.GetTokenValue()); got != "Node2" {
		t.Fatalf("iss после продления на Node2 = %q", got)
	}
	if second.GetTokenValue() == first.GetTokenValue() {
		t.Fatal("продление вернуло прежний токен")
	}

	third, err := node1.auth.RenewSession2(withToken(second.GetTokenValue()), &authpb.RenewSessionRequest{})
	if err != nil || third.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK {
		t.Fatalf("обратное продление на Node1: resp=%v err=%v", third, err)
	}
	if got := fakeTokenIssuer(t, third.GetTokenValue()); got != "Node1" {
		t.Fatalf("iss после возврата на Node1 = %q", got)
	}
	if third.GetTokenValue() == second.GetTokenValue() || third.GetTokenValue() == first.GetTokenValue() {
		t.Fatal("токен потерял уникальность")
	}
}
