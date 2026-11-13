package extid_test

import (
	"regexp"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/extid"
)

// Форма format: uuid контракта: ../consolem/api/contract.js:9
var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func TestFromNGPKeepsCanonicalUUID(t *testing.T) {
	const in = "30000013-0000-4000-8000-000000000000"
	if got := extid.FromNGP(in); got != in {
		t.Fatalf("FromNGP(%q) = %q", in, got)
	}
}

func TestFromNGPHashesPath(t *testing.T) {
	got := extid.FromNGP("hosts/Server1/DeviceIpint.1/SourceEndpoint.video:0:0")
	if got != "2d00da2c-5ac6-5614-b8fd-b20fb9f7299b" {
		t.Fatalf("got %q", got)
	}
}

func TestFromNGPHashesUpperCaseUUID(t *testing.T) {
	const in = "30000013-ABCD-4000-8000-00000000000F"
	got := extid.FromNGP(in)
	if got == in || !uuidRe.MatchString(got) {
		t.Fatalf("got %q", got)
	}
}
