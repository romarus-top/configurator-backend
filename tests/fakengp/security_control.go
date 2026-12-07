package fakengp

import (
	"encoding/json"
	"net/http"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"google.golang.org/protobuf/encoding/protojson"
)

type securityControlBody struct {
	RaceNext           bool            `json:"raceNext"`
	Stuck              bool            `json:"stuck"`
	ApplyThenFailNext  bool            `json:"applyThenFailNext"`
	HoldBetweenCommits bool            `json:"holdBetweenCommits"`
	BypassEdit         json.RawMessage `json:"bypassEdit"`
}

// UNVERIFIED: /control/security — управление подделкой, у NGP такого HTTP-интерфейса нет.
func (s *Server) controlSecurityGet(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	assignments := 0
	for _, roles := range s.security.Assignments {
		assignments += len(roles)
	}
	points := map[string]int{}
	seen := map[string]map[string]bool{}
	for _, role := range s.security.Roles {
		for id, node := range role.ObjectNodes {
			if seen[node] == nil {
				seen[node] = map[string]bool{}
			}
			if !seen[node][id] {
				seen[node][id] = true
				points[node]++
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Roles         int            `json:"roles"`
		Users         int            `json:"users"`
		Assignments   int            `json:"assignments"`
		ObjectPoints  map[string]int `json:"objectPointsByNode"`
		BuiltinRoleID string         `json:"builtinRoleId"`
		FixtureRoleID string         `json:"fixtureRoleId"`
		HoldWaiting   bool           `json:"holdWaiting"`
		Stuck         bool           `json:"stuck"`
	}{
		Roles: len(s.security.Roles), Users: len(s.security.Users), Assignments: assignments,
		ObjectPoints: points, BuiltinRoleID: builtinAdminRole, FixtureRoleID: s.security.AdminFixtureUID,
		HoldWaiting: s.security.HoldWaiting, Stuck: s.security.Stuck,
	})
}

func (s *Server) controlSecurityPost(w http.ResponseWriter, r *http.Request) {
	var body securityControlBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.security.RaceNext = body.RaceNext
	s.security.Stuck = body.Stuck
	s.security.ApplyThenFailNext = body.ApplyThenFailNext
	s.security.HoldBetween = body.HoldBetweenCommits
	if !body.HoldBetweenCommits && s.security.HoldRelease != nil {
		close(s.security.HoldRelease)
		s.security.HoldRelease = nil
		s.security.HoldWaiting = false
	}
	s.mu.Unlock()
	if len(body.BypassEdit) > 0 && string(body.BypassEdit) != "null" {
		req := &securitypb.ChangeConfigRequest{}
		if err := protojson.Unmarshal(body.BypassEdit, req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if _, err := s.changeSecurityConfig(r.Context(), req); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
