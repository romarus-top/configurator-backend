package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"configurator-backend/internal/access"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

func accessHandlers(service *access.Service, sessions, system Sessions, source IndexSource) map[string]http.Handler {
	list := func(call func(context.Context, ngp.Session, *index.Index, access.Page, *http.Request) (any, error), withIndex bool) http.Handler {
		return accessHTTP(service, sessions, system, source, withIndex, func(ctx context.Context, session ngp.Session, idx *index.Index, r *http.Request) (any, error) {
			limit, p := parseLimit(r.URL.Query())
			if p != nil {
				return nil, p
			}
			return call(ctx, session, idx, access.Page{Limit: limit, Cursor: r.URL.Query().Get("cursor"), Q: r.URL.Query().Get("q")}, r)
		})
	}
	return map[string]http.Handler{
		"applyAccess": accessHTTP(service, sessions, system, source, true, func(ctx context.Context, session ngp.Session, idx *index.Index, r *http.Request) (any, error) {
			var req access.ApplyRequest
			if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&req); err != nil {
				return nil, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "тело applyAccess не разобрано")
			}
			return service.Apply(ctx, session, req, idx)
		}),
		"getAccess": accessHTTP(service, sessions, system, source, true, func(ctx context.Context, session ngp.Session, idx *index.Index, r *http.Request) (any, error) {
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
		"getAccessPolicy": accessHTTP(service, sessions, system, source, true, func(ctx context.Context, _ ngp.Session, idx *index.Index, _ *http.Request) (any, error) {
			return service.Policy(ctx, idx)
		}),
		"patchAccessPolicy": patchAccessPolicy(service, sessions, system, source),
		"unlockAccessUser": accessHTTP(service, sessions, system, source, true, func(ctx context.Context, session ngp.Session, idx *index.Index, r *http.Request) (any, error) {
			return service.Unlock(ctx, session, r.PathValue("userId"), idx)
		}),
		"listRoleObjects": list(func(ctx context.Context, session ngp.Session, idx *index.Index, page access.Page, r *http.Request) (any, error) {
			return service.RoleObjects(ctx, session, r.PathValue("roleId"), idx, page)
		}, true),
	}
}

func accessHTTP(service *access.Service, sessions, system Sessions, source IndexSource, withIndex bool, call func(context.Context, ngp.Session, *index.Index, *http.Request) (any, error)) http.Handler {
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
				idx, err = accessIndex(ctx, source, system, session)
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
		switch v := body.(type) {
		case access.Snapshot:
			w.Header().Set("ETag", strconv.Quote(v.Version))
		case access.PolicyView:
			w.Header().Set("ETag", strconv.Quote(v.Version))
		case access.UnlockResult:
			// Ответ — пользователь, ETag — версия снимка прав (../consolem/tests/api-access.js:717-740).
			w.Header().Set("ETag", strconv.Quote(v.Version))
			body = v.User
		case access.ApplyResult:
			w.Header().Set("ETag", strconv.Quote(v.Version))
		}
		writeHandlerJSON(w, body)
	})
}

// patchAccessPolicy: 428 без If-Match раньше чтения тела, затем 403, 422 по телу и 412 по версии
// (план 3.2, раздел 3.6).
func patchAccessPolicy(service *access.Service, sessions, system Sessions, source IndexSource) http.Handler {
	inner := accessHTTP(service, sessions, system, source, true, func(ctx context.Context, session ngp.Session, idx *index.Index, r *http.Request) (any, error) {
		ifMatch, _ := parseIfMatch(r.Header.Get("If-Match"))
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			return nil, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "тело запроса не прочитано")
		}
		return service.PatchPolicy(ctx, session, ifMatch, body, idx)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := parseIfMatch(r.Header.Get("If-Match")); !ok {
			problem.Write(w, problem.New(http.StatusPreconditionRequired, problem.CodePreconditionRequired, "Нужен заголовок If-Match с версией политики"))
			return
		}
		inner.ServeHTTP(w, r)
	})
}

// accessIndex — индекс всего домена для модели прав: объекты роли и хэш прав в версии access не должны
// зависеть от видимости вызывающего (ADR-030), поэтому индекс берётся сеансом системной учётной записи.
// Без неё — индекс сеанса запроса.
func accessIndex(ctx context.Context, source IndexSource, system Sessions, session ngp.Session) (*index.Index, error) {
	if system == nil {
		return source.Index(ctx, session)
	}
	var idx *index.Index
	err := system.Do(ctx, func(sctx context.Context, sys ngp.Session) error {
		var err error
		idx, err = source.Index(sctx, sys)
		return err
	})
	return idx, err
}

func writeAccessProblem(w http.ResponseWriter, err error) {
	var p *problem.Problem
	if errors.As(err, &p) {
		problem.Write(w, p)
		return
	}
	problem.Write(w, ngp.ToProblem(err))
}
