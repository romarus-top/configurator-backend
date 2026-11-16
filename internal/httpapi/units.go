package httpapi

import (
	"context"
	"errors"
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

// getUnit читает объект из индекса. Камеру при настроенной записи сверяет с записью SharedKV
// (UnitWriter.catchUp): правка через другой экземпляр видна сразу, а не после события NGP.
func getUnit(src IndexSource, sessions Sessions, wr *UnitWriter, hub ChangePublisher) http.Handler {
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
			if errors.Is(err, index.ErrNotFound) && wr != nil && wr.NGP != nil && wr.Versions != nil {
				idx, err = wr.refreshUnitIndex(ctx, src, hub, session, idx)
				if err == nil {
					entry, err = idx.Get(r.PathValue("uid"))
				}
			}
			if err == nil && entry.Kind == "camera" && wr != nil && wr.NGP != nil && wr.Versions != nil {
				publisher := wr.Publisher
				if publisher == nil {
					publisher = hub
				}
				entry, idx = wr.catchUp(ctx, src, publisher, session, idx, entry)
			}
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

// refreshUnitIndex перечитывает домен потоковыми RPC, когда индекс не знает uid: созданный объект
// мог появиться на другом экземпляре после последней пересборки (В-41).
func (wr *UnitWriter) refreshUnitIndex(ctx context.Context, src IndexSource, publisher ChangePublisher,
	session ngp.Session, previous *index.Index) (*index.Index, error) {
	updated, err := index.BuildVersioned(ctx, wr.NGP, wr.NGP, wr.Versions, previous)
	if err != nil {
		return nil, err
	}
	updater, ok := src.(IndexUpdater)
	if !ok {
		return updated, nil
	}
	old, next, err := updater.Update(ctx, session, func(*index.Index) *index.Index { return updated })
	if err != nil {
		return nil, err
	}
	if publisher != nil {
		publisher.Publish(session.UserID, index.Diff(old, next))
	}
	return next, nil
}
