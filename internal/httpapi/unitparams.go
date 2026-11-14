package httpapi

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/problem"
)

// Пределы совпадают с reference.limits в internal/caps/reference.json.
const (
	defaultPageLimit = 200
	pageMax          = 1000
	idsMax           = 200
)

var treeLayouts = map[string]struct{}{
	"folders": {}, "servers": {}, "archives": {}, "detectors": {},
}

// Коды — перечень detectorKind набора one-domain.
var detectorCodes = map[string]struct{}{
	"motion": {}, "linecross": {}, "abandoned": {}, "disappeared": {},
	"crowd": {}, "lpr": {}, "other": {},
}

// IndexSource отдаёт индекс для сеанса пользователя.
type IndexSource interface {
	Index(ctx context.Context, session ngp.Session) (*index.Index, error)
}

type listParams struct {
	Limit      int
	Cursor     string
	Q          string
	Fields     []string
	Kind       []string
	Implements []string
	Status     []string
	DomainID   string
	ParentID   string
	ArchiveID  string
	ServerID   string
	FolderID   string
	Ref        string
	IDs        []string
	NoFolder   bool
	NoRecord   bool
	NoDetector string
}

type treeChildrenParams struct {
	Layout   string
	ParentID string
	Limit    int
	Cursor   string
}

type treePathsParams struct {
	Layout string
	IDs    []string
}

func parseListParams(q url.Values) (listParams, *problem.Problem) {
	limit, p := parseLimit(q)
	if p != nil {
		return listParams{}, p
	}
	out := listParams{
		Limit: limit, Cursor: q.Get("cursor"), Q: q.Get("q"),
		Fields: splitParam(q.Get("fields")), Kind: splitParam(q.Get("kind")),
		Implements: splitParam(q.Get("implements")), Status: splitParam(q.Get("status")),
		DomainID: q.Get("domainId"), ParentID: q.Get("parentId"), ArchiveID: q.Get("archiveId"),
		ServerID: q.Get("serverId"), FolderID: q.Get("folderId"), Ref: q.Get("ref"),
		IDs: splitParam(q.Get("ids")), NoDetector: q.Get("noDetector"),
	}
	if len(out.IDs) > idsMax {
		return listParams{}, invalid("ids", "ids содержит больше idsMax идентификаторов")
	}
	for _, field := range []string{"noFolder", "noRecord"} {
		value, p := parseFlag(q, field)
		if p != nil {
			return listParams{}, p
		}
		if field == "noFolder" {
			out.NoFolder = value
		} else {
			out.NoRecord = value
		}
	}
	if values, present := q["noDetector"]; present {
		raw := q.Get("noDetector")
		_, code := detectorCodes[raw]
		if len(values) == 0 || (raw != "true" && raw != "false" && !code) {
			return listParams{}, invalid("noDetector", "noDetector — true, false или код вида детектора")
		}
	}
	return out, nil
}

func parseTreeChildrenParams(q url.Values) (treeChildrenParams, *problem.Problem) {
	if _, ok := treeLayouts[q.Get("layout")]; !ok {
		return treeChildrenParams{}, invalid("layout", "нет такой раскладки")
	}
	limit, p := parseLimit(q)
	if p != nil {
		return treeChildrenParams{}, p
	}
	return treeChildrenParams{
		Layout: q.Get("layout"), ParentID: q.Get("parentId"), Limit: limit, Cursor: q.Get("cursor"),
	}, nil
}

func parseTreePathsParams(q url.Values) (treePathsParams, *problem.Problem) {
	if _, ok := treeLayouts[q.Get("layout")]; !ok {
		return treePathsParams{}, invalid("layout", "нет такой раскладки")
	}
	ids := splitParam(q.Get("ids"))
	if len(ids) > idsMax {
		return treePathsParams{}, invalid("ids", "ids содержит больше idsMax идентификаторов")
	}
	return treePathsParams{Layout: q.Get("layout"), IDs: ids}, nil
}

func parseLimit(q url.Values) (int, *problem.Problem) {
	raw, ok := q["limit"]
	if !ok {
		return defaultPageLimit, nil
	}
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || len(raw) == 0 || limit < 1 || limit > pageMax {
		return 0, invalid("limit", "limit — целое от 1 до pageMax")
	}
	return limit, nil
}

func parseFlag(q url.Values, field string) (bool, *problem.Problem) {
	values, present := q[field]
	if !present {
		return false, nil
	}
	if len(values) == 0 {
		return false, invalid(field, field+" — true или false")
	}
	switch values[0] {
	case "false":
		return false, nil
	case "true":
		return true, nil
	default:
		return false, invalid(field, field+" — true или false")
	}
}

func splitParam(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
