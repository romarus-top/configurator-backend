package ngp_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	archivepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/archive"
	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	discoverypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/discovery"
	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	groupspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/groups"
	licensepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/license"
)

// Выражения методов проверяются компилятором: если RPC исчезнет, тест не соберётся.
func TestGeneratedServicesHaveRequiredRPCs(t *testing.T) {
	_ = authpb.AuthenticationServiceClient.AuthenticateEx2
	_ = configpb.ConfigurationServiceClient.ListUnits
	_ = configpb.ConfigurationServiceClient.ListUnitsStream
	_ = configpb.ConfigurationServiceClient.ChangeConfig
	_ = configpb.FileSystemBrowserClient.ListDirectory
	_ = archivepb.ArchiveServiceClient.FormatVolumes
	_ = archivepb.ArchiveServiceClient.GetVolumesState
	_ = discoverypb.DiscoveryServiceClient.Probe
	_ = domainpb.DomainManagerClient.AddNode
	_ = domainpb.DomainManagerClient.DropNode
	_ = groupspb.GroupManagerClient.ChangeGroups
	_ = licensepb.LicenseServiceClient.IsPossibleToLaunch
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
	if total != 406 {
		t.Fatalf("RPC: %d, ожидалось 406", total)
	}
}
