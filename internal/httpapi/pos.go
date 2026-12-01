package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

type textEventReader interface {
	ReadTextEvents(context.Context, string, time.Time, time.Time, int) ([]ngp.TextEvent, error)
}

type posRawLine struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

func listUnitPosRaw(reader textEventReader, sessions Sessions, source IndexSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := 50
		if raw := r.URL.Query().Get("limit"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil {
				problem.Write(w, invalid("/limit", "limit должен быть целым числом от 1 до 200"))
				return
			}
			limit = parsed
		}
		if limit < 1 || limit > 200 {
			problem.Write(w, invalid("/limit", "limit должен быть от 1 до 200"))
			return
		}
		if reader == nil {
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "журнал кассы не настроен"))
			return
		}
		var lines []posRawLine
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			idx, err := source.Index(ctx, session)
			if err != nil {
				return err
			}
			entry, err := idx.Get(r.PathValue("uid"))
			if err != nil {
				return problem.New(http.StatusNotFound, problem.CodeNotFound, "объект не найден")
			}
			if entry.Kind != "eventsrc" {
				return notSupported("/kind", "объект не является источником событий")
			}
			events, err := reader.ReadTextEvents(ctx, entry.NGPUID, time.Time{}, time.Time{}, 200)
			if err != nil {
				return err
			}
			for _, event := range events {
				for _, tuple := range event.Data {
					at := tuple.Timestamp
					if at.IsZero() {
						at = event.Timestamp
					}
					lines = append(lines, posRawLine{At: at, Text: tuple.Text})
				}
			}
			return nil
		})
		if err != nil {
			var p *problem.Problem
			if errors.As(err, &p) {
				problem.Write(w, p)
			} else {
				problem.Write(w, ngp.ToProblem(err))
			}
			return
		}
		if len(lines) > limit {
			lines = lines[len(lines)-limit:]
		}
		if lines == nil {
			lines = []posRawLine{}
		}
		writeHandlerJSON(w, map[string]any{"items": lines})
	})
}
