package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	events "configurator-backend/gen/ngp/axxonsoft/bl/events"
	"configurator-backend/internal/index"
	"configurator-backend/internal/journal"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/anypb"
)

const journalNode = "20000001-0000-4000-8000-000000000000"

type journalBackend struct {
	permissions ngp.GlobalPermissions
	read        func(ngp.EventQuery, func(ngp.EventPortion) error) error
}

func (b journalBackend) UserGlobalPermissions(context.Context) (map[string]ngp.GlobalPermissions, error) {
	return map[string]ngp.GlobalPermissions{"role": b.permissions}, nil
}

func (b journalBackend) ReadEvents(_ context.Context, q ngp.EventQuery, consume func(ngp.EventPortion) error) error {
	return b.read(q, consume)
}

type journalIndexFunc func() *index.Index

func (f journalIndexFunc) Index(context.Context, ngp.Session) (*index.Index, error) {
	return f(), nil
}

func journalHTTPIndex(t *testing.T) *index.Index {
	t.Helper()
	idx, err := index.Build(index.Snapshot{
		Domain: index.Domain{UID: "journal-domain"},
		Nodes:  []index.Node{{UID: journalNode, ID: journalNode, Allocated: true, State: "STARTED"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func journalResponse(t *testing.T, backend journalBackend, source IndexSource, query string) *httptest.ResponseRecorder {
	t.Helper()
	reader := journal.Reader{Events: backend, Index: source}
	handler := listJournal(reader, backend, tokenSessions("journal-user"))
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/journal"+query, nil))
	return res
}

func requireJournalProblem(t *testing.T, res *httptest.ResponseRecorder, status int, code string) problem.Problem {
	t.Helper()
	var got problem.Problem
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Code != code || res.Code != status {
		t.Fatalf("ответ %d %s, ожидали %d %s", res.Code, res.Body, status, code)
	}
	return got
}

func assertJournalUnavailable(t *testing.T, res *httptest.ResponseRecorder) {
	t.Helper()
	requireJournalProblem(t, res, http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable)
	if retry := res.Header().Get("Retry-After"); retry != "5" {
		t.Fatalf("Retry-After = %q", retry)
	}
}

func TestNoJournalRight403(t *testing.T) {
	backend := journalBackend{read: func(ngp.EventQuery, func(ngp.EventPortion) error) error {
		t.Fatal("ReadEvents вызван без права на журнал")
		return nil
	}}
	res := journalResponse(t, backend, journalIndexFunc(func() *index.Index {
		t.Fatal("индекс читается до проверки права")
		return nil
	}), "")
	requireJournalProblem(t, res, http.StatusForbidden, problem.CodePermissionDenied)
}

func TestUnreachableNode503(t *testing.T) {
	idx := journalHTTPIndex(t)
	backend := journalBackend{
		permissions: ngp.GlobalPermissions{FeatureAccess: []ngp.FeatureAccess{ngp.FeatureSystemJournal}},
		read: func(_ ngp.EventQuery, consume func(ngp.EventPortion) error) error {
			return consume(ngp.EventPortion{UnreachableSubjects: []string{journalNode}})
		},
	}
	assertJournalUnavailable(t, journalResponse(t, backend, journalIndexFunc(func() *index.Index { return idx }), ""))
}

func TestNodeLinkChangedDuringRead503(t *testing.T) {
	idx := journalHTTPIndex(t)
	backend := journalBackend{
		permissions: ngp.GlobalPermissions{UnrestrictedAccess: ngp.UnrestrictedYes},
		read: func(ngp.EventQuery, func(ngp.EventPortion) error) error {
			idx = idx.WithStatus(journalNode, index.Status{Link: "offline"})
			return nil
		},
	}
	assertJournalUnavailable(t, journalResponse(t, backend, journalIndexFunc(func() *index.Index { return idx }), ""))
}

func TestMidStreamFailure503(t *testing.T) {
	idx := journalHTTPIndex(t)
	body, err := anypb.New(&events.AuditEvent{Guid: "c0000004-0000-4000-8000-000000000000", Timestamp: time.Now().Add(-time.Second).Format(time.RFC3339Nano)})
	if err != nil {
		t.Fatal(err)
	}
	backend := journalBackend{
		permissions: ngp.GlobalPermissions{UnrestrictedAccess: ngp.UnrestrictedYes},
		read: func(_ ngp.EventQuery, consume func(ngp.EventPortion) error) error {
			if err := consume(ngp.EventPortion{Items: []*events.Event{{Body: body}}}); err != nil {
				return err
			}
			return status.Error(codes.Internal, "поток оборвался")
		},
	}
	assertJournalUnavailable(t, journalResponse(t, backend, journalIndexFunc(func() *index.Index { return idx }), "?limit=1"))
}

func TestJournalUnsupportedQuery(t *testing.T) {
	for _, test := range []struct{ query, field string }{
		{"?q=motion", "q"}, {"?category=audit,alarm", "category"}, {"?deviceId=a&deviceId=b", "deviceId"},
		{"?source=backend,cam", "source"}, {"?actor=admin", "actor"}, {"?level=info", "level"}, {"?kind=motion", "kind"}, {"?categoryNot=audit", "categoryNot"},
		{"?around=anchor", "around"}, {"?deviceMatch=exact", "deviceMatch"},
	} {
		res := journalResponse(t, journalBackend{}, nil, test.query)
		if p := requireJournalProblem(t, res, http.StatusUnprocessableEntity, problem.CodeNotSupported); p.Field != test.field {
			t.Errorf("field = %q, ожидалось %q", p.Field, test.field)
		}
	}
}
