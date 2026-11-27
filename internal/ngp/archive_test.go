package ngp

import "testing"

// Значения со стенда: docs/dev-notes/работа/stand_z2_multi.out.txt:202, docs/dev-notes/работа/stand_actx_uid.out.txt.
func TestArchiveContextUID(t *testing.T) {
	for _, tc := range []struct{ storage, camera, want string }{
		{"hosts/Node1/MultimediaStorage.AliceBlue", "hosts/Node1/DeviceIpint.4/SourceEndpoint.video:0:0",
			"hosts/Node1/MultimediaStorage.AliceBlue/ArchiveContext.IRSXM2LDMVEXA2LOOQXDIL2TN52XEY3FIVXGI4DPNFXHILTWNFSGK3Z2GA5DA"},
		{"hosts/Node1/MultimediaStorage.AliceBlue", "hosts/Node1/DeviceIpint.ACTX021948/SourceEndpoint.video:0:0",
			"hosts/Node1/MultimediaStorage.AliceBlue/ArchiveContext.IRSXM2LDMVEXA2LOOQXECQ2ULAYDEMJZGQ4C6U3POVZGGZKFNZSHA33JNZ2C45TJMRSW6ORQHIYA"},
	} {
		if got := ArchiveContextUID(tc.storage, tc.camera); got != tc.want {
			t.Errorf("ArchiveContextUID(%q, %q) = %q, want %q", tc.storage, tc.camera, got, tc.want)
		}
	}
}
