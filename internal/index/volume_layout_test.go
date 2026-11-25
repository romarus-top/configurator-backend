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
