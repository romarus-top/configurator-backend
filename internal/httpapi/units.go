package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/problem"
)

func listUnits(src IndexSource, sessions Sessions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		params, p := parseListParams(r.URL.Query())
		if p != nil {
			problem.Write(w, p)
			return
		}
		filter := index.Filter{
			Q: params.Q, Fields: params.Fields, Kinds: params.Kind, Implements: params.Implements,
			Statuses: params.Status, DomainID: params.DomainID, ParentID: params.ParentID,
			ArchiveID: params.ArchiveID, ServerID: params.ServerID, FolderID: params.FolderID,
			Ref: params.Ref, IDs: params.IDs, NoFolder: params.NoFolder, NoRecord: params.NoRecord,
			NoDetector: params.NoDetector,
		}
		if _, present := r.URL.Query()["ids"]; !present {
			filter.IDs = nil
		}
		var page index.ListPage
		var idx *index.Index
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			var err error
			idx, err = src.Index(ctx, session)
			if err != nil {
				return err
			}
			page, err = idx.List(filter, params.Cursor, params.Limit)
			return err
		})
		if err != nil {
			writeIndexProblem(w, err, "Объект")
			return
		}
		items := make([]map[string]any, 0, len(page.Items))
		for _, item := range page.Items {
			unit := renderUnitWithSummary(item.Entry, idx, time.Now(), standState(r.Context()))
			if params.Q != "" && item.Match != "" {
				unit["match"] = map[string]any{"field": item.Match}
			}
			items = append(items, unit)
		}
		body := map[string]any{"items": items}
		if page.NextCursor != "" {
			body["nextCursor"] = page.NextCursor
		}
		if page.Total != nil {
			body["total"] = *page.Total
		}
		writeHandlerJSON(w, body)
	})
}

func getUnit(src IndexSource, sessions Sessions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var entry index.Entry
		var idx *index.Index
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			var err error
			idx, err = src.Index(ctx, session)
			if err != nil {
				return err
			}
			entry, err = idx.Get(r.PathValue("uid"))
			return err
		})
		if err != nil {
			writeIndexProblem(w, err, "Объект")
			return
		}
		w.Header().Set("ETag", `"`+entry.Version+`"`)
		writeHandlerJSON(w, renderUnitWithSummary(entry, idx, time.Now(), standState(r.Context())))
	})
}
