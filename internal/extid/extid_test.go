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

// В-84 (Р-1): псевдоним заменяет хэш только для своего uid NGP; nil снимает таблицу.
func TestFromNGPUsesAliases(t *testing.T) {
	const recreated, desired = "hosts/Node1/AVDetector.6", "hosts/Node1/AVDetector.1"
	want := extid.FromNGP(desired)
	other := extid.FromNGP("hosts/Node1/AVDetector.7")
	extid.SetAliases(map[string]string{recreated: want})
	t.Cleanup(func() { extid.SetAliases(nil) })
	if got := extid.FromNGP(recreated); got != want {
		t.Fatalf("псевдоним: %q, ждали %q", got, want)
	}
	if got := extid.FromNGP("hosts/Node1/AVDetector.7"); got != other {
		t.Fatalf("чужой uid: %q, ждали %q", got, other)
	}
	if got := extid.Hash(recreated); got == want {
		t.Fatalf("Hash не должен смотреть в псевдонимы: %q", got)
	}
	extid.SetAliases(nil)
	if got := extid.FromNGP(recreated); got != extid.Hash(recreated) {
		t.Fatalf("после снятия таблицы: %q", got)
	}
}
