package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"configurator-backend/internal/access"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

func accessHandlers(service *access.Service, sessions Sessions, source IndexSource) map[string]http.Handler {
	list := func(call func(context.Context, ngp.Session, *index.Index, access.Page, *http.Request) (any, error), withIndex bool) http.Handler {
		return accessHTTP(service, sessions, source, withIndex, func(ctx context.Context, session ngp.Session, idx *index.Index, r *http.Request) (any, error) {
			limit, p := parseLimit(r.URL.Query())
			if p != nil {
				return nil, p
			}
			return call(ctx, session, idx, access.Page{Limit: limit, Cursor: r.URL.Query().Get("cursor"), Q: r.URL.Query().Get("q")}, r)
		})
	}
	return map[string]http.Handler{
		"getAccess": accessHTTP(service, sessions, source, true, func(ctx context.Context, session ngp.Session, idx *index.Index, r *http.Request) (any, error) {
			return service.Snapshot(ctx, session, idx)
		}),
		"listAccessUsers": list(func(ctx context.Context, session ngp.Session, _ *index.Index, page access.Page, _ *http.Request) (any, error) {
			return service.Users(ctx, session, page)
		}, false),
		"listAccessGroups": list(func(ctx context.Context, session ngp.Session, _ *index.Index, page access.Page, _ *http.Request) (any, error) {
			return service.Groups(ctx, session, page)
		}, false),
		"listAccessHistory": list(func(ctx context.Context, session ngp.Session, _ *index.Index, page access.Page, _ *http.Request) (any, error) {
			return service.History(ctx, session, page)
		}, false),
		"listAccessCellHistory": list(func(ctx context.Context, session ngp.Session, _ *index.Index, page access.Page, _ *http.Request) (any, error) {
			return service.CellHistory(ctx, session, page)
		}, false),
		"listRoleObjects": list(func(ctx context.Context, session ngp.Session, idx *index.Index, page access.Page, r *http.Request) (any, error) {
			return service.RoleObjects(ctx, session, r.PathValue("roleId"), idx, page)
		}, true),
	}
}

func accessHTTP(service *access.Service, sessions Sessions, source IndexSource, withIndex bool, call func(context.Context, ngp.Session, *index.Index, *http.Request) (any, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "чтение прав не настроено"))
			return
		}
		var body any
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			var idx *index.Index
			if withIndex {
				var err error
				idx, err = source.Index(ctx, session)
				if err != nil {
					return err
				}
			}
			var err error
			body, err = call(ctx, session, idx, r)
			return err
		})
		if err != nil {
			writeAccessProblem(w, err)
			return
		}
		if snapshot, ok := body.(access.Snapshot); ok {
			w.Header().Set("ETag", strconv.Quote(snapshot.Version))
		}
		writeHandlerJSON(w, body)
	})
}

func writeAccessProblem(w http.ResponseWriter, err error) {
	var p *problem.Problem
	if errors.As(err, &p) {
		problem.Write(w, p)
		return
	}
	problem.Write(w, ngp.ToProblem(err))
}
