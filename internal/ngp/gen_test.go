package ngp_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
)

// Выражения методов проверяются компилятором: если RPC исчезнет, тест не соберётся.
func TestGeneratedServicesHaveRequiredRPCs(t *testing.T) {
	_ = authpb.AuthenticationServiceClient.AuthenticateEx2
	_ = configpb.ConfigurationServiceClient.ListUnits
	const want = "axxonsoft.bl.auth.AuthenticationService"
	if got := authpb.AuthenticationService_ServiceDesc.ServiceName; got != want {
		t.Fatalf("ServiceName = %q, ожидалось %q", got, want)
	}
}

func TestPublicRPCCount(t *testing.T) {
	root := filepath.Join("..", "..", "gen", "ngp")
	total := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, "_grpc.pb.go") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		s := string(b)
		total += strings.Count(s, "MethodName:") + strings.Count(s, "StreamName:")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if total != 401 {
		t.Fatalf("RPC: %d, ожидалось 401", total)
	}
}
