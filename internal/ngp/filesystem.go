package ngp

import (
	"context"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/internal/problem"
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
	if err := ctx.Err(); err != nil {
		return nil, ToProblem(err)
	}
	client := configpb.NewFileSystemBrowserClient(c.cc)
	var result []Disk
	token := ""
	for range 10000 {
		resp, err := client.ListDirectory(ctx, &configpb.ListDirectoryRequest{
			NodeName: node, Type: configpb.EFileType_BLOCK_DEVICE, PageToken: token,
		})
		if err != nil {
			return nil, ToProblem(err)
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
