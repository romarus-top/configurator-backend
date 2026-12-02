package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"testing"

	"configurator-backend/internal/index"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

const catchUpOther = "50000012-0000-4000-8000-000000000000" // второе хранилище набора one-domain

// moveArchive переводит запись камеры в другой архив правкой на A.
func (e *patchEnv) moveArchive(t *testing.T, version, archive string) (string, string) {
	t.Helper()
	rec := e.patch(patchCamera, version, fmt.Sprintf(`{"properties":{"archiveId":%q,"recordMode":"always","extraArchives":[]}}`, archive))
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH archiveId: %d %s", rec.Code, rec.Body)
	}
	return unitArchive(t, rec.Body.Bytes())
}

func unitArchive(t *testing.T, raw []byte) (version, archive string) {
	t.Helper()
	var body struct {
		Version    string `json:"version"`
		Properties struct {
			ArchiveID string `json:"archiveId"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	return body.Version, body.Properties.ArchiveID
}

// ПП-1: GET на экземпляре B сразу после правки архива на A отдаёт новую версию вместе с новым архивом,
// а не новую версию с архивом из своего старого индекса.
func TestGetCatchesUpArchiveWithVersion(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	b := e.replica(t, 0)
	detectors := func() map[string]string {
		t.Helper()
		out := map[string]string{}
		page, err := b.cache.Current(index.Key{}).List(index.Filter{Kinds: []string{"det"}, ParentID: patchCamera}, "", 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range page.Items {
			out[entry.Entry.UID] = entry.Entry.Version
		}
		return out
	}
	_, version := e.get(t, patchCamera)
	before := detectors()
	if len(before) == 0 {
		t.Fatal("у камеры нет детекторов: проверять нечего")
	}
	want, archive := e.moveArchive(t, version, catchUpOther)
	if archive != catchUpOther {
		t.Fatalf("ответ PATCH: архив %s", archive)
	}
	for _, label := range []string{"первый", "второй"} {
		rec := doReq(b.h, http.MethodGet, "/units/"+patchCamera, "")
		gotVersion, gotArchive := unitArchive(t, rec.Body.Bytes())
		if gotVersion != want || gotArchive != catchUpOther {
			t.Fatalf("%s GET на B: версия %s, архив %s; want %s, %s", label, gotVersion, gotArchive, want, catchUpOther)
		}
	}
	if after := detectors(); !maps.Equal(before, after) {
		t.Fatalf("версии детекторов камеры: %v, want %v", after, before)
	}
}

// ПП-1: чтение на B во время пересборки попадает в журнал кэша и повторяется поверх неё: пересборка с новым
// архивом не получает обратно архив из старого индекса.
func TestCatchUpReplayKeepsRebuiltArchive(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	b := e.replica(t, 0)
	_, version := e.get(t, patchCamera)
	session, err := e.conn.Authenticate(context.Background(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	build := BuildIndex(e.conn, e.versions)
	var want string
	_, updated, err := b.cache.Refresh(context.Background(), index.Key{}, func(ctx context.Context, prev *index.Index) (*index.Index, error) {
		want, _ = e.moveArchive(t, version, catchUpOther)
		doReq(b.h, http.MethodGet, "/units/"+patchCamera, "")
		return build(ctx, session, prev)
	})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := updated.Get(patchCamera)
	if err != nil {
		t.Fatal(err)
	}
	if entry.Version != want || entry.Properties["archiveId"] != catchUpOther {
		t.Fatalf("индекс B после пересборки: версия %s, архив %v; want %s, %s", entry.Version, entry.Properties["archiveId"], want, catchUpOther)
	}
}
