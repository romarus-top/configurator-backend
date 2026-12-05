package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"configurator-backend/internal/discovery"
	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

func discoveryHandlers(service *discovery.Service, sessions Sessions, source IndexSource) map[string]http.Handler {
	return map[string]http.Handler{
		"getDiscovery":   discoveryHTTP(service, sessions, source, http.StatusOK),
		"startDiscovery": discoveryHTTP(service, sessions, source, http.StatusAccepted),
		"stopDiscovery":  discoveryHTTP(service, sessions, source, http.StatusOK),
	}
}

// discoveryHTTP разбирает запрос и проверяет профиль области до вызова сервиса.
func discoveryHTTP(service *discovery.Service, sessions Sessions, source IndexSource, success int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "поиск устройств не настроен"))
			return
		}
		var request discovery.StartRequest
		if r.Method == http.MethodPost {
			var body struct {
				ServerID       *string `json:"serverId"`
				Category       string  `json:"category,omitempty"`
				IdempotencyKey *string `json:"idempotencyKey,omitempty"`
			}
			if err := decodeOptionalWriteBody(r, &body); err != nil {
				var p *problem.Problem
				if errors.As(err, &p) && p.Field == "" {
					const prefix = `json: unknown field "`
					if start := strings.Index(p.Message, prefix); start >= 0 {
						name := strings.TrimSuffix(p.Message[start+len(prefix):], `"`)
						p.Field = "/" + name
					}
				}
				writeDiscoveryError(w, err)
				return
			}
			if body.IdempotencyKey != nil && len(*body.IdempotencyKey) < 8 {
				writeDiscoveryError(w, invalid("/idempotencyKey", "idempotencyKey — строка от 8 знаков"))
				return
			}
			request.ServerID = body.ServerID
			request.Category = body.Category
			if body.IdempotencyKey != nil {
				request.IdempotencyKey = *body.IdempotencyKey
			}
		}
		var doc discovery.Doc
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			domain, err := discoveryArea(ctx, source, session, r.PathValue("uid"))
			if err != nil {
				return err
			}
			switch r.Method {
			case http.MethodGet:
				limit, p := parseLimit(r.URL.Query())
				if p != nil {
					return p
				}
				doc, err = service.Get(ctx, domain, discovery.Page{Limit: limit, Cursor: r.URL.Query().Get("cursor")})
			case http.MethodPost:
				doc, err = service.Start(ctx, session.Login, domain, request)
			case http.MethodDelete:
				doc, err = service.Stop(ctx, domain)
			}
			return err
		})
		if err != nil {
			writeDiscoveryError(w, err)
			return
		}
		writeArchiveJSON(w, success, doc)
	})
}

func discoveryArea(ctx context.Context, source IndexSource, session ngp.Session, uid string) (discovery.Domain, error) {
	idx, err := source.Index(ctx, session)
	if err != nil {
		return discovery.Domain{}, err
	}
	entry, err := idx.Get(uid)
	if err != nil {
		return discovery.Domain{}, problem.New(http.StatusNotFound, problem.CodeNotFound, "Область не найдена")
	}
	if !slices.Contains(kinds.Implements(entry.Kind), "vms.discovery/1") {
		return discovery.Domain{}, notSupported("/kind", "Вид объекта не поддерживает поиск устройств")
	}
	domain := discovery.Domain{UID: entry.UID, NGPUID: entry.NGPUID, Servers: map[string]string{}}
	cursor := ""
	for {
		page, err := idx.List(index.Filter{Kinds: []string{"server"}, DomainID: entry.UID}, cursor, 1000)
		if err != nil {
			return discovery.Domain{}, err
		}
		for _, item := range page.Items {
			domain.Servers[item.Entry.UID] = index.NodeNameOf(item.Entry)
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	return domain, nil
}

func writeDiscoveryError(w http.ResponseWriter, err error) {
	var p *problem.Problem
	if errors.As(err, &p) {
		problem.Write(w, p)
		return
	}
	problem.Write(w, ngp.ToProblem(err))
}
