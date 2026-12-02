package fakengp

import (
	"encoding/json"
	"net/http"
	"sort"
)

type controlArchiveContext struct {
	Storage string         `json:"storage"`
	Default bool           `json:"default"`
	Props   map[string]any `json:"props"`
}

// controlArchiveContexts отдаёт набор ArchiveContext камеры (?camera=<точка доступа>) в порядке хранилищ.
func (s *Server) controlArchiveContexts(w http.ResponseWriter, r *http.Request) {
	camera := r.URL.Query().Get("camera")
	contexts := []controlArchiveContext{}
	s.mu.Lock()
	if s.store != nil {
		for _, binding := range s.store.Bindings {
			if binding.CameraRef == camera {
				contexts = append(contexts, controlArchiveContext{Storage: binding.StorageUID, Default: s.bindingIsDefault(binding), Props: binding.Props})
			}
		}
	}
	sort.Slice(contexts, func(i, j int) bool { return contexts[i].Storage < contexts[j].Storage })
	raw, err := json.Marshal(contexts)
	s.mu.Unlock()
	writeControlJSON(w, raw, err)
}

// controlTelemetry отдаёт живые сессии и последнее движение каждой точки PTZ.
func (s *Server) controlTelemetry(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	sessions := map[string]int32{}
	now := s.opts.Now()
	for accessPoint, session := range s.telemetry {
		if now.Before(session.expires) {
			sessions[accessPoint] = session.id
		}
	}
	raw, err := json.Marshal(struct {
		Sessions map[string]int32         `json:"sessions"`
		Moves    map[string]telemetryMove `json:"moves"`
	}{sessions, s.telemetryMoves})
	s.mu.Unlock()
	writeControlJSON(w, raw, err)
}

func writeControlJSON(w http.ResponseWriter, raw []byte, err error) {
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}
