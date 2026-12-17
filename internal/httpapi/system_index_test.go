package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"

	"google.golang.org/grpc/metadata"
)

// testUserKey — пользователь запроса в тесте системного индекса (заголовок X-Test-User).
type testUserKey struct{}

// usersSessions — сеанс З-1 с UserID пользователя запроса: так два «пользователя» ходят через один NGP.
type usersSessions struct{ base Sessions }

func (u usersSessions) Do(ctx context.Context, fn func(context.Context, ngp.Session) error) error {
	user, _ := ctx.Value(testUserKey{}).(string)
	return u.base.Do(ctx, func(ctx context.Context, s ngp.Session) error {
		if user != "" {
			s.UserID = user
		}
		return fn(ctx, s)
	})
}

func withTestUser(ctx context.Context, user string) context.Context {
	return context.WithValue(ctx, testUserKey{}, user)
}

// hideFrom — Visibility «скрыть uid от пользователя»: доказывает, что хук стоит на каждом чтении.
type hideFrom struct{ user, uid string }

func (h hideFrom) For(_ context.Context, s ngp.Session) (index.Scope, error) {
	if s.UserID != h.user {
		return index.Scope{}, nil
	}
	return index.Scope{Visible: func(uid string) bool { return uid != h.uid }}, nil
}

func newSystemIndexServer(t *testing.T, vis Visibility) (http.Handler, IndexSource, Sessions, *index.Cache) {
	t.Helper()
	var f restartableFake
	f.start(t)
	t.Cleanup(func() { stopTreeFake(t, &f) })
	conn := f.conn(t)
	system := NewSystemLogin(conn, "root", devPassword, time.Now)
	sessions := usersSessions{base: NewDevLogin(conn, "root", devPassword, time.Now)}
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	source := NewSystemIndexSource(cache, conn, nil, nil, SystemIndexOptions{System: system, Visibility: vis})
	h, _ := newTestServerWith(t, Deps{
		Conn: conn, Sessions: sessions, IndexSource: source,
		Hub: NewVisibleHub(Deps{}.Stream, sessions, vis),
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(withTestUser(r.Context(), r.Header.Get("X-Test-User"))))
	}), source, sessions, cache
}

func userReq(h http.Handler, user, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Header.Set("X-Test-User", user)
	h.ServeHTTP(rec, req)
	return rec
}

// БД-6: Visibility «скрыть X от Боба» скрывает X во всех ручках чтения, Алиса видит X.
func TestSystemIndexVisibilityOnEveryHandler(t *testing.T) {
	const cameraUID = "30000013-0000-4000-8000-000000000000"
	h, _, _, _ := newSystemIndexServer(t, hideFrom{user: "bob", uid: cameraUID})

	rec := userReq(h, "alice", "/units/"+cameraUID)
	if rec.Code != http.StatusOK {
		t.Fatalf("Алиса: GET /units/X = %d %s", rec.Code, rec.Body)
	}
	var camera struct {
		Name     string `json:"name"`
		ParentID string `json:"parentId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &camera); err != nil {
		t.Fatal(err)
	}
	if rec := userReq(h, "bob", "/units/"+cameraUID); rec.Code != http.StatusNotFound {
		t.Errorf("Боб: GET /units/X = %d, ожидали 404", rec.Code)
	}

	for _, target := range []string{
		"/units?ids=" + cameraUID,
		"/units?limit=1000",
		"/units?kind=camera&limit=1000",
		"/units?q=" + strings.ReplaceAll(camera.Name, " ", "+"),
		"/tree/paths?layout=servers&ids=" + cameraUID,
	} {
		alice, bob := userReq(h, "alice", target), userReq(h, "bob", target)
		if alice.Code != http.StatusOK || bob.Code != http.StatusOK {
			t.Fatalf("%s: Алиса %d, Боб %d", target, alice.Code, bob.Code)
		}
		if !containsObject(alice, cameraUID) {
			t.Errorf("%s: Алиса не видит X", target)
		}
		if containsObject(bob, cameraUID) {
			t.Errorf("%s: Боб видит X: %s", target, bob.Body)
		}
	}

	// Дерево: X пропадает у Боба во всех раскладках, где он есть у Алисы; счётчик родителя меньше на 1.
	var shown int
	for _, layout := range []string{"folders", "servers", "archives", "detectors"} {
		var paths struct {
			Items []struct {
				Chains [][]struct {
					ID string `json:"id"`
				} `json:"chains"`
			} `json:"items"`
		}
		rec := userReq(h, "alice", "/tree/paths?layout="+layout+"&ids="+cameraUID)
		if err := json.Unmarshal(rec.Body.Bytes(), &paths); err != nil {
			t.Fatalf("paths %s: %v %s", layout, err, rec.Body)
		}
		for _, item := range paths.Items {
			for _, chain := range item.Chains {
				if len(chain) < 2 {
					continue
				}
				parent := chain[len(chain)-2].ID
				target := "/tree/children?layout=" + layout + "&parentId=" + parent + "&limit=1000"
				alice, bob := userReq(h, "alice", target), userReq(h, "bob", target)
				if !containsObject(alice, cameraUID) {
					continue
				}
				shown++
				if containsObject(bob, cameraUID) {
					t.Errorf("%s: Боб видит X", target)
				}
				if aliceCount, bobCount := treeCount(t, alice), treeCount(t, bob); bobCount != aliceCount-1 {
					t.Errorf("%s: счётчик Боба %d, Алисы %d", target, bobCount, aliceCount)
				}
			}
		}
	}
	if shown == 0 {
		t.Fatal("X не нашёлся ни в одной ветке дерева Алисы: проверка дерева пуста")
	}
	if rec := userReq(h, "bob", "/tree/children?layout=detectors&parentId="+cameraUID); rec.Code != http.StatusNotFound {
		t.Errorf("Боб: дети невидимой X = %d, ожидали 404", rec.Code)
	}
}

// containsObject — есть ли в ответе объект uid (поле uid объекта или id цепочки), а не ссылка на него.
func containsObject(rec *httptest.ResponseRecorder, uid string) bool {
	body := rec.Body.String()
	return strings.Contains(body, `"uid":"`+uid+`"`) || strings.Contains(body, `"id":"`+uid+`"`)
}

func treeCount(t *testing.T, rec *httptest.ResponseRecorder) int {
	t.Helper()
	var body struct {
		ParentCount *int `json:"parentCount"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.ParentCount == nil {
		t.Fatalf("тело дерева без parentCount: %v %s", err, rec.Body)
	}
	return *body.ParentCount
}

// БД-6: восемь пользователей читают один индекс; запись одного видна другим без пересборки.
func TestSystemIndexSharedByUsers(t *testing.T) {
	const cameraUID = "30000013-0000-4000-8000-000000000000"
	_, source, sessions, cache := newSystemIndexServer(t, AllVisible{})
	var first *index.Index
	for n := range 8 {
		ctx := withTestUser(context.Background(), "user-"+string(rune('a'+n)))
		err := sessions.Do(ctx, func(ctx context.Context, s ngp.Session) error {
			idx, err := source.Index(ctx, s)
			if err != nil {
				return err
			}
			if first == nil {
				first = idx
			} else if idx != first {
				t.Errorf("пользователь %s получил другой индекс", s.UserID)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if cache.Current(index.Key{}) != first {
		t.Fatal("в кэше не тот индекс, что читают пользователи")
	}

	updater := source.(IndexUpdater)
	alice := withTestUser(context.Background(), "alice")
	err := sessions.Do(alice, func(ctx context.Context, s ngp.Session) error {
		_, _, err := updater.Update(ctx, s, func(idx *index.Index) *index.Index {
			return idx.WithStatus(cameraUID, index.Status{Link: "offline-by-alice"})
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	bob := withTestUser(context.Background(), "bob")
	err = sessions.Do(bob, func(ctx context.Context, s ngp.Session) error {
		idx, err := source.Index(ctx, s)
		if err != nil {
			return err
		}
		entry, err := idx.Get(cameraUID)
		if err != nil {
			return err
		}
		if entry.Status.Link != "offline-by-alice" {
			t.Errorf("Боб не видит записи Алисы: связь %q", entry.Status.Link)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type recordingLive struct{ sessions []ngp.Session }

func (r *recordingLive) Ensure(_ index.Key, s ngp.Session) { r.sessions = append(r.sessions, s) }

type fixedSessions struct{ session ngp.Session }

func (f fixedSessions) Do(ctx context.Context, fn func(context.Context, ngp.Session) error) error {
	return fn(ngp.WithToken(ctx, f.session.Token), f.session)
}

// БД-6: общий индекс строит и держит живым системный аккаунт, а не пользователь запроса.
func TestSystemIndexBuiltBySystemSession(t *testing.T) {
	cache := index.NewCache(time.Now)
	defer cache.Close()
	var built []ngp.Session
	live := &recordingLive{}
	source := &cachedIndexSource{
		cache: cache, live: live,
		system: fixedSessions{ngp.Session{UserID: "system", Token: "system-token"}},
		build: func(_ context.Context, s ngp.Session, _ *index.Index) (*index.Index, error) {
			built = append(built, s)
			return index.Build(index.Snapshot{Domain: index.Domain{UID: "domains/d1", Name: "Домен"}})
		},
	}
	for _, user := range []string{"alice", "bob"} {
		if _, err := source.Index(context.Background(), ngp.Session{UserID: user, Token: user + "-token"}); err != nil {
			t.Fatal(err)
		}
	}
	if len(built) != 1 || built[0].Token != "system-token" {
		t.Errorf("индекс построен сеансами %+v, ожидали один раз системным", built)
	}
	for _, s := range live.sessions {
		if s.Token != "system-token" {
			t.Errorf("живой индекс получил сеанс %+v, ожидали системный", s)
		}
	}
	if len(live.sessions) != 2 {
		t.Errorf("Ensure вызван %d раз, ожидали 2", len(live.sessions))
	}
}

// readOnlyFor — Visibility «uid только для чтения у пользователя» (ФВ-4).
type readOnlyFor struct{ user, uid string }

func (r readOnlyFor) For(_ context.Context, s ngp.Session) (index.Scope, error) {
	if s.UserID != r.user {
		return index.Scope{}, nil
	}
	return index.Scope{ReadOnly: func(uid string) bool { return uid == r.uid }}, nil
}

// ФВ-4: камера только для чтения — Unit.writable пуст в GET /units/{uid} и в списке, у остальных — по виду.
func TestSystemIndexReadOnlyWritableEmpty(t *testing.T) {
	const cameraUID = "30000013-0000-4000-8000-000000000000"
	h, _, _, _ := newSystemIndexServer(t, readOnlyFor{user: "bob", uid: cameraUID})
	writable := func(user, target string) []string {
		t.Helper()
		rec := userReq(h, user, target)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", user, target, rec.Code, rec.Body)
		}
		var one struct {
			Writable *[]string `json:"writable"`
			Items    []struct {
				UID      string    `json:"uid"`
				Writable *[]string `json:"writable"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil {
			t.Fatal(err)
		}
		if one.Writable != nil {
			return *one.Writable
		}
		for _, item := range one.Items {
			if item.UID == cameraUID && item.Writable != nil {
				return *item.Writable
			}
		}
		t.Fatalf("%s %s: нет writable камеры: %s", user, target, rec.Body)
		return nil
	}
	for _, target := range []string{"/units/" + cameraUID, "/units?ids=" + cameraUID} {
		if got := writable("alice", target); len(got) == 0 {
			t.Errorf("Алиса %s: writable пуст", target)
		}
		if got := writable("bob", target); len(got) != 0 {
			t.Errorf("Боб %s: writable = %v, ожидали []", target, got)
		}
	}
}

// ФВ-7: пересборка общего индекса после записи или промаха идёт системным сеансом от общего индекса,
// а не сеансом запроса: иначе общий кэш сузился бы до прав пользователя для всех. Итог для запроса
// остаётся суженным той же областью.
func TestRebuildIndexUsesSystemSessionAndKeepsScope(t *testing.T) {
	cache := index.NewCache(time.Now)
	defer cache.Close()
	shared, err := index.Build(index.Snapshot{Domain: index.Domain{UID: "domains/d1", Name: "Домен"}})
	if err != nil {
		t.Fatal(err)
	}
	key := index.Key{}
	if _, err := cache.Get(context.Background(), key, func(context.Context) (*index.Index, error) { return shared, nil }); err != nil {
		t.Fatal(err)
	}
	var system ngp.Session = ngp.Session{UserID: "system", Token: "system-token"}
	var builtBy []ngp.Session
	src := &cachedIndexSource{cache: cache, system: recordingSessions{session: system, used: &builtBy}}
	hidden := func(uid string) bool { return false }
	user := ngp.Session{UserID: "bob", Token: "bob-token"}
	scoped := shared.ForScope(index.Scope{Visible: hidden})

	var gotPrevious *index.Index
	rebuilt, err := index.Build(index.Snapshot{Domain: index.Domain{UID: "domains/d1", Name: "Домен 2"}})
	if err != nil {
		t.Fatal(err)
	}
	// Контекст запроса уже несёт токен пользователя: системный вызов не должен задвоить токен.
	var tokens []string
	old, next, err := rebuildIndex(ngp.WithToken(context.Background(), user.Token), src, user, scoped, func(ctx context.Context, previous *index.Index) (*index.Index, error) {
		md, _ := metadata.FromOutgoingContext(ctx)
		tokens = md.Get("auth_token")
		gotPrevious = previous
		return rebuilt, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(builtBy) != 1 || builtBy[0].Token != system.Token {
		t.Fatalf("пересборка шла сеансами %+v, ожидали один раз системным", builtBy)
	}
	if len(tokens) != 1 || tokens[0] != system.Token {
		t.Errorf("пересборка шла с токенами %v, ожидали только системный", tokens)
	}
	if gotPrevious != shared {
		t.Errorf("пересборка получила previous %p, ожидали общий индекс %p, а не суженный", gotPrevious, shared)
	}
	if old != shared {
		t.Errorf("old = %p, ожидали общий индекс до пересборки %p", old, shared)
	}
	if got := cache.Current(key); got != rebuilt {
		t.Errorf("в кэше %p, ожидали пересобранный индекс %p", got, rebuilt)
	}
	if _, err := next.Get("domains/d1"); err == nil {
		t.Error("итог для запроса не сужен областью previous: скрытый домен виден")
	}
}

// recordingSessions — системный сеанс, который запоминает каждый вызов Do.
type recordingSessions struct {
	session ngp.Session
	used    *[]ngp.Session
}

func (r recordingSessions) Do(ctx context.Context, fn func(context.Context, ngp.Session) error) error {
	*r.used = append(*r.used, r.session)
	return fn(ngp.WithToken(ctx, r.session.Token), r.session)
}
