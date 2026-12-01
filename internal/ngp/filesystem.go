package ngp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	"configurator-backend/internal/problem"
)

// Disk — блочное устройство из FileSystemBrowser.
type Disk struct {
	Path        string
	Name        string
	Type        string
	Permissions string
	SizeBytes   uint64
}

// ListDisks перечисляет блочные устройства узла по всем страницам ListDirectory.
// NGP: ../ngp.axxon/CIS/InfraServer/FileBrowser.cpp:200-224,2408-2499 — признака занятости архивом нет.
func (c *Conn) ListDisks(ctx context.Context, node string) ([]Disk, error) {
	return c.listRoot(ctx, node, configpb.EFileType_BLOCK_DEVICE)
}

// ListRoots перечисляет корни узла: смонтированные разделы — каталогами, несмонтированные —
// блочными устройствами (../ngp.axxon/CIS/InfraServer/FileBrowser.cpp:2491-2507). Так корни
// выбирает клиент AxxonNext: ListDirectory с пустым path без фильтра типа
// (../axxonnext.ui/Src/BusinessLayer/ITV.BusinessLayer.NblServices/NodeRemoteFileSystem.cpp:166-190).
func (c *Conn) ListRoots(ctx context.Context, node string) ([]Disk, error) {
	return c.listRoot(ctx, node, configpb.EFileType_FILE_TYPE_UNSPECIFIED)
}

// RootsTTL — срок кэша корней узла: решение владельца 2026-11-26 (волна Т1и) — 1 мин.
// Индекс пересобирается на каждую пачку событий (ADR-005), а корни меняются редко.
const RootsTTL = time.Minute

type rootCache struct {
	mu    sync.Mutex
	items map[string]rootCacheItem
	now   func() time.Time
}

type rootCacheItem struct {
	disks []Disk
	at    time.Time
}

// CachedRoots — ListRoots с кэшем на соединение сроком RootsTTL. Ошибка не кэшируется.
// Кэш общий для пользователей: корни узла не зависят от прав на объекты конфигурации.
func (c *Conn) CachedRoots(ctx context.Context, node string) ([]Disk, error) {
	c.roots.mu.Lock()
	now := time.Now
	if c.roots.now != nil {
		now = c.roots.now
	}
	item, ok := c.roots.items[node]
	c.roots.mu.Unlock()
	if ok && now().Sub(item.at) < RootsTTL {
		return item.disks, nil
	}
	disks, err := c.ListRoots(ctx, node)
	if err != nil {
		return nil, err
	}
	c.roots.mu.Lock()
	if c.roots.items == nil {
		c.roots.items = map[string]rootCacheItem{}
	}
	c.roots.items[node] = rootCacheItem{disks: disks, at: now()}
	c.roots.mu.Unlock()
	return disks, nil
}

// ErrFSError — ошибка файловой системы внутри успешного ответа gRPC.
var ErrFSError = errors.New("ngp: ошибка файловой системы")

// GetSpace возвращает свободное и полное место каталога на указанном узле.
// NGP: ../ngp.axxon/BL/NativeBL/FileSystemBrowser.cpp:264-315 — FSError не является ошибкой gRPC.
func (c *Conn) GetSpace(ctx context.Context, node, path string) (free, total uint64, err error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, ToProblem(err)
	}
	resp, err := configpb.NewFileSystemBrowserClient(c.cc).GetSpace(ctx, &configpb.GetSpaceRequest{NodeName: node, Path: path})
	if err != nil {
		return 0, 0, ToProblem(err)
	}
	if fsErr := resp.GetError(); fsErr != nil && fsErr.GetStatus() != configpb.FSError_OK {
		return 0, 0, fmt.Errorf("%w: %s: %s", ErrFSError, fsErr.GetStatus().String(), fsErr.GetMessage())
	}
	return resp.GetSpaceInfo().GetFreeBytes(), resp.GetSpaceInfo().GetCapacityBytes(), nil
}

func (c *Conn) listRoot(ctx context.Context, node string, fileType configpb.EFileType) ([]Disk, error) {
	return c.listDirectory(ctx, node, "", fileType)
}

// ListDir перечисляет содержимое каталога узла по всем страницам ListDirectory. Ошибка файловой
// системы (нет каталога, нет прав) приходит при gRPC OK в теле ответа и возвращается как ErrFSError:
// стенд — docs/dev-notes/стенд-2.1-пробы.md:148-149; NGP — ../ngp.axxon/CIS/InfraServer/FileBrowser.cpp:2149-2174.
func (c *Conn) ListDir(ctx context.Context, node, path string) ([]Disk, error) {
	return c.listDirectory(ctx, node, path, configpb.EFileType_FILE_TYPE_UNSPECIFIED)
}

func (c *Conn) listDirectory(ctx context.Context, node, path string, fileType configpb.EFileType) ([]Disk, error) {
	if err := ctx.Err(); err != nil {
		return nil, ToProblem(err)
	}
	client := configpb.NewFileSystemBrowserClient(c.cc)
	var result []Disk
	token := ""
	for range 10000 {
		resp, err := client.ListDirectory(ctx, &configpb.ListDirectoryRequest{
			NodeName: node, Path: path, Type: fileType, PageToken: token,
		})
		if err != nil {
			return nil, ToProblem(err)
		}
		if fsErr := resp.GetError(); fsErr != nil && fsErr.GetStatus() != configpb.FSError_OK {
			return nil, fmt.Errorf("%w: %s: %s", ErrFSError, fsErr.GetStatus().String(), fsErr.GetMessage())
		}
		for _, entry := range resp.GetEntries() {
			result = append(result, Disk{
				Path: entry.GetPath(), Name: entry.GetName(), Type: entry.GetType().String(),
				Permissions: entry.GetPerms().String(), SizeBytes: entry.GetSizeBytes(),
			})
		}
		if resp.GetNextPageToken() == "" {
			return result, nil
		}
		if resp.GetNextPageToken() == token {
			return nil, problem.New(502, problem.CodeUpstreamUnavailable, "NGP зациклил список дисков")
		}
		token = resp.GetNextPageToken()
	}
	return nil, problem.New(502, problem.CodeUpstreamUnavailable, "NGP вернул слишком много страниц дисков")
}
