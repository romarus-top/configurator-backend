package httpapi

import (
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/problem"
)

func requireValidationProblem(t *testing.T, p *problem.Problem, field string) {
	t.Helper()
	if p == nil {
		t.Fatalf("ожидали 422 VALIDATION_FAILED для поля %q", field)
	}
	if p.Status != http.StatusUnprocessableEntity || p.Code != problem.CodeValidationFailed || p.Field != field {
		t.Fatalf("Problem = %#v, ожидали 422 VALIDATION_FAILED, field=%q", p, field)
	}
}

func TestParamsIdsOverMax(t *testing.T) {
	ids := strings.TrimSuffix(strings.Repeat("same,", idsMax+1), ",")
	_, p := parseListParams(url.Values{"ids": {ids}})
	requireValidationProblem(t, p, "ids")

	_, p = parseTreePathsParams(url.Values{"layout": {"folders"}, "ids": {ids}})
	requireValidationProblem(t, p, "ids")
}

func TestParamsBadFlag(t *testing.T) {
	for _, tt := range []struct {
		name  string
		field string
		value string
	}{
		{name: "noFolder", field: "noFolder", value: "1"},
		{name: "noFolderEmpty", field: "noFolder", value: ""},
		{name: "noRecord", field: "noRecord", value: "yes"},
		{name: "noRecordEmpty", field: "noRecord", value: ""},
		{name: "noDetector", field: "noDetector", value: "unknown"},
		{name: "noDetectorEmpty", field: "noDetector", value: ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, p := parseListParams(url.Values{tt.field: {tt.value}})
			requireValidationProblem(t, p, tt.field)
		})
	}
}

func TestParamsLimitBounds(t *testing.T) {
	for _, raw := range []string{"0", "1001", "not-a-number"} {
		t.Run("list/"+raw, func(t *testing.T) {
			_, p := parseListParams(url.Values{"limit": {raw}})
			requireValidationProblem(t, p, "limit")
		})
		t.Run("tree/"+raw, func(t *testing.T) {
			_, p := parseTreeChildrenParams(url.Values{"layout": {"folders"}, "limit": {raw}})
			requireValidationProblem(t, p, "limit")
		})
	}

	got, p := parseListParams(url.Values{})
	if p != nil || got.Limit != 200 {
		t.Fatalf("limit по умолчанию = %d, Problem = %v; ожидали 200", got.Limit, p)
	}
	for _, raw := range []string{"1", "1000"} {
		got, p = parseListParams(url.Values{"limit": {raw}})
		if p != nil || got.Limit != map[string]int{"1": 1, "1000": pageMax}[raw] {
			t.Errorf("limit=%s: Limit = %d, Problem = %v", raw, got.Limit, p)
		}
	}
}

func TestParamsListAllFields(t *testing.T) {
	q := url.Values{
		"limit":      {"25"},
		"cursor":     {"cursor-1"},
		"q":          {"камера"},
		"fields":     {"name,uid"},
		"kind":       {"camera,det"},
		"implements": {"vms.camera/1,vms.detector/1"},
		"status":     {"online,offline"},
		"domainId":   {"domain-1"},
		"parentId":   {"parent-1"},
		"archiveId":  {"archive-1"},
		"serverId":   {"server-1"},
		"folderId":   {"folder-1"},
		"ref":        {"ref-1"},
		"ids":        {"id-1,id-1,id-2"},
		"noFolder":   {"true"},
		"noRecord":   {"false"},
		"noDetector": {"motion"},
	}
	got, p := parseListParams(q)
	if p != nil {
		t.Fatalf("parseListParams() Problem = %v", p)
	}
	want := listParams{
		Limit: 25, Cursor: "cursor-1", Q: "камера",
		Fields: []string{"name", "uid"}, Kind: []string{"camera", "det"},
		Implements: []string{"vms.camera/1", "vms.detector/1"},
		Status:     []string{"online", "offline"}, DomainID: "domain-1",
		ParentID: "parent-1", ArchiveID: "archive-1", ServerID: "server-1",
		FolderID: "folder-1", Ref: "ref-1", IDs: []string{"id-1", "id-1", "id-2"},
		NoFolder: true, NoRecord: false, NoDetector: "motion",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseListParams() = %#v, ожидали %#v", got, want)
	}
}

func TestParamsDetectorCodesAndBooleanFlags(t *testing.T) {
	for _, code := range []string{"true", "false", "motion", "linecross", "abandoned", "disappeared", "crowd", "lpr", "other"} {
		got, p := parseListParams(url.Values{"noDetector": {code}})
		if p != nil || got.NoDetector != code {
			t.Errorf("noDetector=%q: NoDetector = %q, Problem = %v", code, got.NoDetector, p)
		}
	}
}

func TestParamsTree(t *testing.T) {
	children, p := parseTreeChildrenParams(url.Values{"layout": {"servers"}, "parentId": {"domain-1"}, "cursor": {"next"}})
	if p != nil || children.Layout != "servers" || children.ParentID != "domain-1" || children.Cursor != "next" || children.Limit != 200 {
		t.Fatalf("children = %#v, Problem = %v", children, p)
	}
	_, p = parseTreeChildrenParams(url.Values{"layout": {"unknown"}})
	requireValidationProblem(t, p, "layout")

	paths, p := parseTreePathsParams(url.Values{"layout": {"archives"}, "ids": {"id-1,id-1,,id-2"}})
	if p != nil || paths.Layout != "archives" || !reflect.DeepEqual(paths.IDs, []string{"id-1", "id-1", "id-2"}) {
		t.Fatalf("paths = %#v, Problem = %v", paths, p)
	}
	_, p = parseTreePathsParams(url.Values{"ids": {"id-1"}})
	requireValidationProblem(t, p, "layout")
}
