package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"testing"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/serverdisks"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

func serverDisk(t *testing.T, body map[string]any, path string) map[string]any {
	t.Helper()
	status, _ := body["status"].(map[string]any)
	observed, _ := status["observed"].(map[string]any)
	disks, _ := observed["disks"].([]any)
	for _, raw := range disks {
		disk, _ := raw.(map[string]any)
		if disk["disk"] == path {
			return disk
		}
	}
	t.Fatalf("диск %q не найден: %v", path, body)
	return nil
}

func diskFree(t *testing.T, disk map[string]any) uint64 {
	t.Helper()
	value, ok := disk["freeBytes"].(float64)
	if !ok {
		t.Fatalf("freeBytes отсутствует: %v", disk)
	}
	return uint64(value)
}

type spaceSourceFunc func(context.Context, string, string) (uint64, uint64, error)

func (f spaceSourceFunc) GetSpace(ctx context.Context, node, path string) (uint64, uint64, error) {
	return f(ctx, node, path)
}

func TestServerDisksFreeBytes(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	failD := false
	cache := serverdisks.NewCache(spaceSourceFunc(func(ctx context.Context, node, path string) (uint64, uint64, error) {
		if failD && path == `D:\` {
			return 0, 0, errors.New("GetSpace D: недоступен")
		}
		return e.conn.GetSpace(ctx, node, path)
	}))
	e.writer.Disks = cache
	e.runner.Stepper.(*OperationStepper).Disks = cache
	server, _ := e.get(t, writeServer)
	before := diskFree(t, serverDisk(t, server, "D:"))

	const quota = 1 << 20
	body := `{"items":[{"kind":"archive.local","parentId":"` + writeServer + `","name":"Место HTTP","properties":{"storage":"object","encrypted":false,"retentionDays":14,"provider":null},"children":[{"kind":"volume","name":"D:\\free-test","properties":{"disk":"D:","dir":"D:\\free-test","sizeBytes":` + strconv.FormatUint(quota, 10) + `,"mode":"dir"}}]}]}`
	rec := doReq(e.h, http.MethodPost, "/units", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var created struct {
		Done []struct {
			Units []map[string]any `json:"units"`
		} `json:"done"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || len(created.Done) != 1 || len(created.Done[0].Units) == 0 {
		t.Fatalf("create response: %s, %v", rec.Body, err)
	}
	storageID := created.Done[0].Units[0]["uid"].(string)
	server, _ = e.get(t, writeServer)
	afterCreate := diskFree(t, serverDisk(t, server, "D:"))
	if before-afterCreate != quota+20_480 {
		t.Fatalf("после создания: before=%d after=%d разница=%d", before, afterCreate, before-afterCreate)
	}

	_, version := e.get(t, storageID)
	if rec := deleteWithVersion(e.h, storageID, version); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	server, _ = e.get(t, writeServer)
	if afterDelete := diskFree(t, serverDisk(t, server, "D:")); afterDelete != before {
		t.Fatalf("после удаления: before=%d after=%d", before, afterDelete)
	}

	failD = true
	cache.Invalidate(writeServer)
	server, _ = e.get(t, writeServer)
	if _, ok := serverDisk(t, server, "D:")["freeBytes"]; ok {
		t.Fatalf("freeBytes сохранилось после ошибки GetSpace: %v", server)
	}
}

type volumeStateFunc func(context.Context, string, []string) (map[string]ngp.VolumeState, error)

func (f volumeStateFunc) VolumesState(ctx context.Context, accessPoint string, ids []string) (map[string]ngp.VolumeState, error) {
	return f(ctx, accessPoint, ids)
}

func TestServerDisksFreeBytesDirectoryZeroSize(t *testing.T) {
	idx, err := index.Build(index.Snapshot{
		Domain: index.Domain{UID: "domain", Name: "Домен"},
		Nodes: []index.Node{{
			UID: "hosts/Node1", ID: "Node1", Name: "Сервер", Allocated: true,
			Disks: []index.Disk{{Path: "/mnt/zero", Type: index.DiskDirectory, SizeBytes: 0}},
		}},
		Storages: []index.Storage{{UID: "storage", NodeUID: "hosts/Node1", Name: "Хранилище"}},
		Volumes: []index.Volume{{
			UID: "volume", StorageUID: "storage", Name: "Том",
			Properties: map[string]any{"sizeBytes": uint64(200), "path": "/mnt/zero/volume", "volume_type": "object"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	server, ok := idx.ByNGP("hosts/Node1")
	if !ok {
		t.Fatal("сервер не найден")
	}
	states := volumeStateFunc(func(context.Context, string, []string) (map[string]ngp.VolumeState, error) {
		return map[string]ngp.VolumeState{"volume": {State: "MOUNTED", UsedBytes: 50, CapacityBytes: 200}}, nil
	})
	cache := serverdisks.NewCache(spaceSourceFunc(func(context.Context, string, string) (uint64, uint64, error) {
		return 700, 1000, nil
	}))
	entries := readServerDisks(t.Context(), states, cache, idx, []index.Entry{server})
	disk := serverDisk(t, renderUnit(entries[0]), "/mnt/zero")
	if got := disk["sizeBytes"]; got != uint64(1000) {
		t.Fatalf("sizeBytes=%v, ожидали total=1000", got)
	}
	if got := disk["freeBytes"]; got != uint64(550) {
		t.Fatalf("freeBytes=%v, ожидали 700-(200-50)=550", got)
	}

	failed := serverdisks.NewCache(spaceSourceFunc(func(context.Context, string, string) (uint64, uint64, error) {
		return 0, 0, errors.New("GetSpace недоступен")
	}))
	entries = readServerDisks(t.Context(), states, failed, idx, []index.Entry{server})
	disk = serverDisk(t, renderUnit(entries[0]), "/mnt/zero")
	if got := disk["sizeBytes"]; got != uint64(0) {
		t.Fatalf("sizeBytes после ошибки=%v, ожидали прежний 0", got)
	}
	if _, ok := disk["freeBytes"]; ok {
		t.Fatalf("freeBytes после ошибки: %v", disk)
	}
}
