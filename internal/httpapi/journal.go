package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"configurator-backend/internal/journal"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

type journalPermissions interface {
	UserGlobalPermissions(context.Context) (map[string]ngp.GlobalPermissions, error)
}

func requireJournalRight(ctx context.Context, source journalPermissions) error {
	permissions, err := source.UserGlobalPermissions(ctx)
	if err != nil {
		return err
	}
	for _, role := range permissions {
		if role.UnrestrictedAccess == ngp.UnrestrictedYes || slices.Contains(role.FeatureAccess, ngp.FeatureSystemJournal) {
			return nil
		}
	}
	return problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Нет права читать системный журнал")
}

func listJournal(reader journal.Reader, rights journalPermissions, sessions Sessions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		filter, p := parseJournalFilter(query)
		if p != nil {
			problem.Write(w, p)
			return
		}
		limit, p := parseLimit(query)
		if p != nil {
			problem.Write(w, p)
			return
		}
		language, _, _ := strings.Cut(r.Header.Get("Accept-Language"), ",")
		language, _, _ = strings.Cut(language, ";")
		filter.Language = strings.TrimSpace(language)
		var page journal.Page
		err := sessions.Do(r.Context(), func(ctx context.Context, sess ngp.Session) error {
			if err := requireJournalRight(ctx, rights); err != nil {
				return err
			}
			var err error
			page, err = reader.Page(ctx, sess, filter, query.Get("cursor"), limit)
			return err
		})
		switch {
		case errors.Is(err, journal.ErrIncomplete):
			w.Header().Set("Retry-After", "5")
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable,
				"Журнал NGP прочитан не полностью, повторите запрос"))
		case errors.Is(err, journal.ErrInvalidCursor):
			problem.Write(w, invalidCursor())
		case err != nil:
			problem.Write(w, ngp.ToProblem(err))
		default:
			page.Unavailable = journalUnavailable(r.Context(), page.Unavailable)
			w.Header().Add("Vary", "Accept-Language")
			writeHandlerJSON(w, page)
		}
	})
}

func journalUnavailable(ctx context.Context, natural []journal.SourceUnavailable) []journal.SourceUnavailable {
	raw := standState(ctx).unavailable
	if len(raw) != 0 {
		var override []journal.SourceUnavailable
		if json.Unmarshal(raw, &override) == nil && len(override) != 0 {
			return override
		}
	}
	return natural
}

func listJournalKinds(catalog *kinds.Catalog, rights journalPermissions, sessions Sessions) http.Handler {
	body := struct {
		Items []journal.Kind `json:"items"`
	}{Items: journal.Kinds(*catalog)}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := sessions.Do(r.Context(), func(ctx context.Context, _ ngp.Session) error {
			return requireJournalRight(ctx, rights)
		})
		if err != nil {
			problem.Write(w, ngp.ToProblem(err))
			return
		}
		writeHandlerJSON(w, body)
	})
}

func parseJournalFilter(query url.Values) (journal.Filter, *problem.Problem) {
	for field, values := range query {
		switch field {
		case "limit", "cursor", "from", "to":
			if len(values) == 1 {
				continue
			}
		case "category", "deviceId", "source":
			if len(values) == 1 && !strings.Contains(values[0], ",") {
				continue
			}
		}
		p := problem.New(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Параметр журнала не поддержан")
		p.Field = field
		return journal.Filter{}, p
	}
	filter := journal.Filter{
		Category: query.Get("category"), DeviceID: query.Get("deviceId"), Source: query.Get("source"),
	}
	switch filter.Category {
	case "", "audit", "alarm", "info":
	default:
		return journal.Filter{}, invalid("category", "category — audit, alarm или info")
	}
	for _, bound := range []struct {
		name string
		dest *time.Time
	}{{"from", &filter.From}, {"to", &filter.To}} {
		if raw := query.Get(bound.name); raw != "" {
			parsed, err := time.Parse(time.RFC3339Nano, raw)
			if err != nil {
				return journal.Filter{}, invalid(bound.name, "Нужны дата и время в формате RFC 3339")
			}
			*bound.dest = parsed.UTC()
		}
	}
	return filter, nil
}
