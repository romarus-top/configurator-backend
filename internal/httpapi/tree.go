package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/problem"
)

func getTreeChildren(src IndexSource, sessions Sessions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		params, p := parseTreeChildrenParams(r.URL.Query())
		if p != nil {
			problem.Write(w, p)
			return
		}
		var idx *index.Index
		var page index.TreePage
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			var err error
			idx, err = src.Index(ctx, session)
			if err != nil {
				return err
			}
			page, err = idx.Children(params.Layout, params.ParentID, params.Cursor, params.Limit)
			return err
		})
		if err != nil {
			writeIndexProblem(w, err, "Узел")
			return
		}
		items := make([]map[string]any, 0, len(page.Items))
		for _, entry := range page.Items {
			hasChildren, err := treeEntryHasChildren(idx, params.Layout, entry)
			if err != nil {
				writeIndexProblem(w, err, "Узел")
				return
			}
			items = append(items, renderNode(entry, params.ParentID, hasChildren))
		}
		body := map[string]any{"items": items}
		if page.NextCursor != "" {
			body["nextCursor"] = page.NextCursor
		}
		if page.ParentCount != nil {
			body["parentCount"] = *page.ParentCount
		}
		writeHandlerJSON(w, body)
	})
}

func getTreePaths(src IndexSource, sessions Sessions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		params, p := parseTreePathsParams(r.URL.Query())
		if p != nil {
			problem.Write(w, p)
			return
		}
		var idx *index.Index
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			var err error
			idx, err = src.Index(ctx, session)
			return err
		})
		if err != nil {
			problem.Write(w, ngp.ToProblem(err))
			return
		}
		paths := idx.Paths(params.Layout, params.IDs)
		items := make([]map[string]any, 0, len(paths))
		for _, path := range paths {
			chains := make([][]map[string]any, 0, len(path.Chains))
			for _, chain := range path.Chains {
				steps := make([]map[string]any, 0, len(chain))
				for _, entry := range chain {
					steps = append(steps, renderStep(entry))
				}
				chains = append(chains, steps)
			}
			items = append(items, map[string]any{"id": path.ID, "chains": chains})
		}
		writeHandlerJSON(w, map[string]any{"items": items})
	})
}

func treeEntryHasChildren(idx *index.Index, layout string, entry index.Entry) (bool, error) {
	if entry.Kind == "domain" || entry.Kind == "unalloc" {
		return true, nil
	}
	// Эталон отдаёт распределённый сервер в servers и detectors с hasChildren: true
	// (../consolem/api/server.js:2800 на 590e3cc, unitNode(s, parentId, true)), даже без камер.
	// Свободный сервер под unalloc — hasChildren: false (там же, :2662).
	if allocated, _ := entry.Properties["allocated"].(bool); entry.Kind == "server" && layout != "archives" {
		return allocated, nil
	}
	page, err := idx.Children(layout, entry.UID, "", 1)
	return len(page.Items) > 0, err
}

func writeIndexProblem(w http.ResponseWriter, err error, notFoundLabel string) {
	switch {
	case errors.Is(err, index.ErrNotFound):
		problem.Write(w, problem.New(http.StatusNotFound, problem.CodeNotFound, notFoundLabel+" не найден(а)"))
	case errors.Is(err, index.ErrBadLayout):
		problem.Write(w, invalid("layout", "Нет такой раскладки"))
	case errors.Is(err, index.ErrBadCursor):
		problem.Write(w, invalidCursor())
	default:
		problem.Write(w, ngp.ToProblem(err))
	}
}

func invalidCursor() *problem.Problem {
	p := problem.New(http.StatusUnprocessableEntity, "INVALID_CURSOR", "Курсор просрочен или чужой: читайте с начала")
	p.Field = "cursor"
	return p
}

func writeHandlerJSON(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(body)
}
