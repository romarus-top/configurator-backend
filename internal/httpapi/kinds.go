package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/romarus-top/configurator-backend/internal/kinds"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/problem"
)

// requireLogin проверяет вход так же, как остальные операции, но NGP не вызывает:
// описания видов от NGP не зависят (план 0.2, раздел 3).
func requireLogin(w http.ResponseWriter, r *http.Request, sessions Sessions) bool {
	err := sessions.Do(r.Context(), func(context.Context, ngp.Session) error { return nil })
	if err != nil {
		problem.Write(w, ngp.ToProblem(err))
		return false
	}
	return true
}

// listKinds — GET /kinds: готовые байты каталога, ETag по ADR-006, 304 по If-None-Match.
// Vary: Accept-Language — по контракту 0.35.0 (заголовок Vary у 200 и 304): подписи text зависят
// от языка. Бакенд пока отдаёт подписи набора на одном языке, но кэш не должен смешивать языки.
func listKinds(catalog *kinds.Catalog, sessions Sessions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !requireLogin(w, r, sessions) {
			return
		}
		etag := catalog.ETag()
		w.Header().Set("ETag", etag)
		w.Header().Add("Vary", "Accept-Language")
		if etagMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		writeRawJSON(w, catalog.List())
	})
}

// getKind — GET /kinds/{kind}: одно описание со своим ETag, 304 по If-None-Match (с 0.16.0), Vary как у listKinds.
func getKind(catalog *kinds.Catalog, sessions Sessions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !requireLogin(w, r, sessions) {
			return
		}
		code := r.PathValue("kind")
		body, ok := catalog.Kind(code)
		etag, _ := catalog.KindETag(code)
		if !ok {
			problem.Write(w, problem.New(http.StatusNotFound, problem.CodeNotFound, "Вид "+code+" не найден"))
			return
		}
		w.Header().Set("ETag", etag)
		w.Header().Add("Vary", "Accept-Language")
		if etagMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		writeRawJSON(w, body)
	})
}

// getUnitSchema — GET /units/{uid}/schema. Схема объекта в 0.2 не отдаётся (В-18):
// объект есть — 422 NOT_SUPPORTED, нет — 404.
func getUnitSchema(src IndexSource, sessions Sessions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			idx, err := src.Index(ctx, session)
			if err != nil {
				return err
			}
			_, err = idx.Get(r.PathValue("uid"))
			return err
		})
		if err != nil {
			writeIndexProblem(w, err, "Объект")
			return
		}
		problem.Write(w, problem.New(http.StatusUnprocessableEntity, problem.CodeNotSupported,
			"Схема объекта не поддерживается: пределы берутся из описания вида"))
	})
}

// etagMatches сравнивает If-None-Match со списком тегов через запятую (RFC 9110, 13.1.2:
// для GET сравнение слабое, префикс W/ не учитывается).
func etagMatches(header, etag string) bool {
	if header == "" {
		return false
	}
	for _, item := range strings.Split(header, ",") {
		item = strings.TrimSpace(item)
		if item == "*" || strings.TrimPrefix(item, "W/") == etag {
			return true
		}
	}
	return false
}

func writeRawJSON(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
