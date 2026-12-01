package fakengp_test

import (
	"testing"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
)

const foundServerUID = "20000001-0000-4000-8000-000000000000"

func listNames(t *testing.T, e *env, token, node, path string) map[string]configpb.EFileType {
	t.Helper()
	resp, err := configpb.NewFileSystemBrowserClient(e.conn).ListDirectory(withToken(token), &configpb.ListDirectoryRequest{NodeName: node, Path: path})
	if err != nil || resp.GetError() != nil {
		t.Fatalf("ListDirectory(%q): resp=%v err=%v", path, resp, err)
	}
	names := map[string]configpb.EFileType{}
	for _, entry := range resp.GetEntries() {
		names[entry.GetName()] = entry.GetType()
	}
	return names
}

// Тома с записями на дисках сервера набора: файл .afs и папка object-тома (findVolumes, план 2.1, X4).
func TestFoundVolumesOnFixtureDisks(t *testing.T) {
	e, server := newEnvServer(t)
	token := e.login(t).GetTokenValue()
	if err := server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	root := listNames(t, e, token, foundServerUID, `E:\`)
	if root["Axxon"] != configpb.EFileType_DIRECTORY || root["AxxonArchive"] != configpb.EFileType_DIRECTORY {
		t.Fatalf("корень E: = %v", root)
	}
	if files := listNames(t, e, token, foundServerUID, `E:\Axxon`); files["Архив 2024.afs"] != configpb.EFileType_REGULAR_FILE {
		t.Fatalf(`E:\Axxon = %v`, files)
	}
	// Папка тома из конфигурации тоже видна: D:\AxxonArchive\Офис.
	if dirs := listNames(t, e, token, foundServerUID, `D:\AxxonArchive`); dirs["Офис"] != configpb.EFileType_DIRECTORY || dirs["Объектный"] != configpb.EFileType_DIRECTORY {
		t.Fatalf(`D:\AxxonArchive = %v`, dirs)
	}
	if system := listNames(t, e, token, foundServerUID, `C:\`); len(system) != 0 {
		t.Fatalf("системный диск = %v", system)
	}
	probe, err := archivepb.NewArchiveVolumeServiceClient(e.conn).ProbeVolume(withToken(token), &archivepb.ProbeVolumeRequest{
		VolumeType: "object", NodeName: foundServerUID, ConnectionParams: map[string]string{"path": `E:\AxxonArchive\Объектный`},
	})
	if err != nil || probe.GetStatusCode() != archivepb.ProbeVolumeResponse_OK || probe.GetCapacityBytes() == 0 {
		t.Fatalf("ProbeVolume: resp=%v err=%v", probe, err)
	}
	probe, err = archivepb.NewArchiveVolumeServiceClient(e.conn).ProbeVolume(withToken(token), &archivepb.ProbeVolumeRequest{
		VolumeType: "object", NodeName: foundServerUID, ConnectionParams: map[string]string{"path": `E:\Axxon`},
	})
	if err != nil || probe.GetStatusCode() != archivepb.ProbeVolumeResponse_NOT_A_VOLUME {
		t.Fatalf("ProbeVolume папки без тома: resp=%v err=%v", probe, err)
	}
}
