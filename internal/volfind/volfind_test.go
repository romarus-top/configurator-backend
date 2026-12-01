package volfind

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"configurator-backend/internal/ngp"
)

// stubFS — дерево каталогов узла: путь → содержимое; objects — папки object-томов с ответом ProbeVolume.
type stubFS struct {
	dirs    map[string][]ngp.Disk
	objects map[string]ngp.VolumeProbe
	lists   int
}

func (f *stubFS) ListDir(_ context.Context, _ string, path string) ([]ngp.Disk, error) {
	f.lists++
	entries, ok := f.dirs[path]
	if !ok {
		return nil, fmt.Errorf("%w: NOT_FOUND", ngp.ErrFSError)
	}
	return entries, nil
}

func (f *stubFS) ProbeVolume(_ context.Context, _ string, path, _ string) (ngp.VolumeProbe, error) {
	if probe, ok := f.objects[path]; ok {
		return probe, nil
	}
	return ngp.VolumeProbe{Status: "NOT_A_VOLUME"}, nil
}

func dir(path string) ngp.Disk {
	return ngp.Disk{Path: path, Name: path[strings.LastIndexAny(path, `/\`)+1:], Type: "DIRECTORY"}
}

func file(path string, size uint64) ngp.Disk {
	return ngp.Disk{Path: path, Name: path[strings.LastIndexAny(path, `/\`)+1:], Type: "REGULAR_FILE", SizeBytes: size}
}

func newStub() *stubFS {
	return &stubFS{
		dirs: map[string][]ngp.Disk{
			`D:\`:                  {dir(`D:\Axxon`), dir(`D:\AxxonArchive`), file(`D:\notes.txt`, 1)},
			`D:\Axxon`:             {file(`D:\Axxon\Архив 2024.afs`, 800), file(`D:\Axxon\readme`, 2)},
			`D:\AxxonArchive`:      {dir(`D:\AxxonArchive\Объектный`), dir(`D:\AxxonArchive\Офис`), dir(`D:\AxxonArchive\Шифр`)},
			`D:\AxxonArchive\Офис`: {},
			`E:\`:                  {dir(`E:\Deep`)},
			`E:\Deep`:              {dir(`E:\Deep\A`)},
			`E:\Deep\A`:            {dir(`E:\Deep\A\B`)},
			`E:\Deep\A\B`:          {dir(`E:\Deep\A\B\C`)},
			`E:\Deep\A\B\C`:        {dir(`E:\Deep\A\B\C\D`)},
			`E:\Deep\A\B\C\D`:      {file(`E:\Deep\A\B\C\D\too-deep.afs`, 5)},
			`/mnt/diske`:           {dir(`/mnt/diske/t21v`)},
			`/mnt/diske/t21v`:      {file(`/mnt/diske/t21v/vol.AFS`, 7)},
		},
		objects: map[string]ngp.VolumeProbe{
			`D:\AxxonArchive\Объектный`: {Status: "OK", CapacityBytes: 1000},
			`D:\AxxonArchive\Офис`:      {Status: "OK", CapacityBytes: 900},
			`D:\AxxonArchive\Шифр`:      {Status: "ENCRYPTED"},
		},
	}
}

var roots = []Root{{Path: "C:", System: true}, {Path: "D:"}, {Path: "E:"}, {Path: "/mnt/diske"}}

func keys(items []Item) []string {
	var out []string
	for _, item := range items {
		out = append(out, item.Mode+":"+item.Disk+"|"+item.Dir+"|"+item.File)
	}
	return out
}

func TestFindAllDisks(t *testing.T) {
	fs := newStub()
	attached := []Address{{Disk: "D:", Mode: "dir", Dir: `D:\AxxonArchive\Офис`}}
	items, err := Find(context.Background(), fs, Request{Node: "n1", Roots: roots, Attached: attached})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`file:/mnt/diske|/mnt/diske/t21v|vol.AFS`,
		`file:D:|D:\Axxon|Архив 2024.afs`,
		`dir:D:|D:\AxxonArchive\Объектный|`,
		`dir:D:|D:\AxxonArchive\Шифр|`,
	}
	if got := keys(items); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("тома:\n%s\nхотели:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if items[1].SizeBytes != 800 || items[1].Storage != "block" || items[2].SizeBytes != 1000 || items[2].Storage != "object" || !items[3].Encrypted || items[2].Encrypted {
		t.Fatalf("поля: %+v", items)
	}
}

func TestFindPath(t *testing.T) {
	cases := map[string][]string{
		`D:\Axxon`:                  {`file:D:|D:\Axxon|Архив 2024.afs`},
		`d:\axxon\`:                 {`file:D:|D:\Axxon|Архив 2024.afs`},
		`D:/Axxon`:                  {`file:D:|D:\Axxon|Архив 2024.afs`},
		`D:\Axxon\Архив 2024.afs`:   {`file:D:|D:\Axxon|Архив 2024.afs`},
		`D:\AxxonArchive\Объектный`: {`dir:D:|D:\AxxonArchive\Объектный|`},
		`D:\Нет`:                    {},
		`Z:\x`:                      {},
		`/MNT/DISKE/`:               {`file:/mnt/diske|/mnt/diske/t21v|vol.AFS`},
	}
	for path, want := range cases {
		items, err := Find(context.Background(), newStub(), Request{Node: "n1", Roots: roots, Path: path})
		if err != nil {
			t.Fatalf("%q: %v", path, err)
		}
		if got := keys(items); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("%q: %v, хотели %v", path, got, want)
		}
	}
	root, _ := Find(context.Background(), newStub(), Request{Node: "n1", Roots: roots, Path: "D:"})
	all, _ := Find(context.Background(), newStub(), Request{Node: "n1", Roots: roots})
	onD := 0
	for _, item := range all {
		if item.Disk == "D:" {
			onD++
		}
	}
	if len(root) != onD {
		t.Fatalf("корень D: %d, на диске D: %d", len(root), onD)
	}
}

type failingFS struct{ stubFS }

func (failingFS) ProbeVolume(context.Context, string, string, string) (ngp.VolumeProbe, error) {
	return ngp.VolumeProbe{}, errors.New("сбой")
}

func TestFindProbeFailure(t *testing.T) {
	if _, err := Find(context.Background(), &failingFS{*newStub()}, Request{Node: "n1", Roots: roots}); err == nil {
		t.Fatal("сбой ProbeVolume не дошёл до вызывающего")
	}
}

func TestFindListingBudget(t *testing.T) {
	fs := newStub()
	for i := range 2 * MaxListings {
		path := fmt.Sprintf(`D:\Axxon\d%d`, i)
		fs.dirs[`D:\Axxon`] = append(fs.dirs[`D:\Axxon`], dir(path))
		fs.dirs[path] = nil
	}
	if _, err := Find(context.Background(), fs, Request{Node: "n1", Roots: roots}); err != nil {
		t.Fatal(err)
	}
	if fs.lists > MaxListings {
		t.Fatalf("ListDirectory вызван %d раз, предел %d", fs.lists, MaxListings)
	}
}
