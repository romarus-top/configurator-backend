package index

import (
	"testing"

	"github.com/romarus-top/configurator-backend/internal/ngp"
)

// Решение владельца 2026-11-26: на блочном устройстве меньше 1 ГиБ том не создать, а системный
// диск ограничений не имеет — корень «/» остаётся среди дисков.
func TestUsableDisksDropsSmallBlockDevices(t *testing.T) {
	got := UsableDisks([]ngp.Disk{
		{Path: "/", Type: DiskDirectory, Permissions: "NONE"},
		{Path: "/dev/fd0", Type: DiskBlockDevice, Permissions: "READ_WRITE", SizeBytes: 1474560},
		{Path: "/dev/sda1", Type: DiskBlockDevice, Permissions: "READ_WRITE", SizeBytes: 1 << 20},
		{Path: "/dev/sdb", Type: DiskBlockDevice, Permissions: "READ_WRITE", SizeBytes: 1 << 30},
		{Path: "/dev/sdc", Type: DiskBlockDevice, Permissions: "READ", SizeBytes: 2 << 30},
	})
	want := []Disk{{Path: "/", Type: DiskDirectory}, {Path: "/dev/sdb", Type: DiskBlockDevice, SizeBytes: 1 << 30}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("UsableDisks = %+v, want %+v", got, want)
	}
}

// Т1и-2: у тома SMB NGP отдаёт path внутри общей папки; disk — сетевой путь целиком
// (стенд, том AntiqueWhite; как у тома NAS набора consolem: «\\nas01\vms»).
func TestVolumePathSMB(t *testing.T) {
	props := map[string]any{"volume_id": "4ad71fca", ngp.ConnectionParams: map[string]any{
		"schema": "smb", "host": "192.168.1.138", "smb_share": "D", "path": "ArchiveAntiqueWhite",
	}}
	path := volumePath(props, "object")
	if path != `\\192.168.1.138\D\ArchiveAntiqueWhite` {
		t.Fatalf("path = %q", path)
	}
	if got := volumeLayout(path, "object", []Disk{{Path: "/", Type: DiskDirectory}}); got["disk"] != path || got["mode"] != nil {
		t.Fatalf("layout = %v", got)
	}
}
