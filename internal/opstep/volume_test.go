package opstep

import "testing"

// В-mode: путь тома NGP из полей контракта.
func TestVolumePath(t *testing.T) {
	const storage = "hosts/Node1/MultimediaStorage.archive-op-1"
	for _, test := range []struct {
		props       map[string]any
		storageType string
		want        string
	}{
		{map[string]any{"disk": "/dev/sdb", "mode": "part"}, "block", "/dev/sdb"},
		{map[string]any{"disk": "/mnt/diskd", "mode": "file"}, "block", "/mnt/diskd/axxon-archive-op-1.afs"},
		{map[string]any{"disk": "/mnt/diskd", "mode": "file", "dir": "/mnt/diskd/arc", "file": "a.afs"}, "block", "/mnt/diskd/arc/a.afs"},
		{map[string]any{"disk": "D:", "mode": "file", "file": "a.afs"}, "block", `D:\a.afs`},
		{map[string]any{"disk": "/mnt/diskf", "mode": "dir", "dir": "/mnt/diskf/t1"}, "object", "/mnt/diskf/t1"},
		{map[string]any{"disk": "/mnt/diskf", "mode": "dir"}, "object", "/mnt/diskf"},
	} {
		if got := volumePath(test.props, test.storageType, storage); got != test.want {
			t.Errorf("volumePath(%v, %s) = %q, want %q", test.props, test.storageType, got, test.want)
		}
	}
}
