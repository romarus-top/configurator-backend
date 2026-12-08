package fakengp

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"time"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type macroLaunch struct {
	GUID  string    `json:"guid"`
	Login string    `json:"login"`
	At    time.Time `json:"at"`
}

// UNVERIFIED: /control/macros — управление подделкой для проверки внешних правок и запусков,
// у NGP такого HTTP-интерфейса нет.
func (s *Server) proxyMacrosControl(w http.ResponseWriter, r *http.Request) bool {
	peer, client, forward := s.replicaWriteTarget()
	if !forward {
		return false
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, peer+r.URL.Path, r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return true
	}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return true
	}
	defer resp.Body.Close()
	if contentType := resp.Header.Get("Content-Type"); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
	return true
}

func (s *Server) controlMacrosGet(w http.ResponseWriter, r *http.Request) {
	if s.proxyMacrosControl(w, r) {
		return
	}
	s.mu.Lock()
	ids := make([]string, 0, len(s.macros))
	for id := range s.macros {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	macros := make([]json.RawMessage, 0, len(ids))
	for _, id := range ids {
		raw, err := protojson.Marshal(s.macros[id])
		if err != nil {
			s.mu.Unlock()
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		macros = append(macros, raw)
	}
	launches := append([]macroLaunch(nil), s.macroLaunches...)
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Macros   []json.RawMessage `json:"macros"`
		Launches []macroLaunch     `json:"launches"`
	}{Macros: macros, Launches: launches})
}

func newControlMacroGUID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = raw[6]&0x0f | 0x40
	raw[8] = raw[8]&0x3f | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16]), nil
}

// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2328-2373 — autorule записи
// по движению содержит BEGAN детектора, запись с prerecord 3 с и cancel ENDED того же детектора.
func (s *Server) controlAutorule(cameraRef string) (*logicpb.MacroConfig, error) {
	id, err := newControlMacroGUID()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var detector *Detector
	cameraName := cameraRef
	archive := ""
	for i := range s.store.Detectors {
		if s.store.Detectors[i].CameraRef == cameraRef {
			detector = &s.store.Detectors[i]
			break
		}
	}
	for _, camera := range s.store.Cameras {
		if camera.VideoAP == cameraRef {
			cameraName = camera.Name
			archive = s.defaultArchiveAP(camera)
			break
		}
	}
	if archive == "" {
		for _, binding := range s.store.Bindings {
			if binding.CameraRef == cameraRef {
				archive = binding.StorageUID + "/MultimediaStorage"
				break
			}
		}
	}
	if detector == nil {
		return nil, fmt.Errorf("у камеры нет серверного детектора")
	}
	condition := &logicpb.DetectorMacroCondition{EventType: "MotionDetected", SourceAp: detectorAccessPoint(*detector), State: eventspb.DetectorEvent_BEGAN}
	cancel := proto.Clone(condition).(*logicpb.DetectorMacroCondition)
	cancel.State = eventspb.DetectorEvent_ENDED
	return &logicpb.MacroConfig{
		Guid:       id,
		Name:       cameraName + ": " + detector.Name,
		Mode:       &logicpb.MacroMode{Enabled: true, Type: &logicpb.MacroMode_Autorule{Autorule: &logicpb.MacroModeAutorule{ZoneAp: cameraRef}}},
		Conditions: map[int32]*logicpb.MacroCondition{0: {Condition: &logicpb.MacroCondition_Detector{Detector: condition}}},
		Rules: map[int32]*logicpb.MacroRule{0: {Type: &logicpb.MacroRule_Action{Action: &logicpb.MacroActionRule{
			CancelConditions: map[int32]*logicpb.MacroCondition{0: {Condition: &logicpb.MacroCondition_Detector{Detector: cancel}}},
			Action:           &logicpb.Action{Type: &logicpb.Action_WriteArchive{WriteArchive: &logicpb.WriteArchiveAction{Camera: cameraRef, Archive: archive, MinPrerecordMs: 3000}}},
		}}}},
	}, nil
}

func (s *Server) controlMacrosPost(w http.ResponseWriter, r *http.Request) {
	if s.proxyMacrosControl(w, r) {
		return
	}
	var body struct {
		BypassEdit *struct {
			GUID  string          `json:"guid"`
			Macro json.RawMessage `json:"macro"`
		} `json:"bypassEdit"`
		Foreign  json.RawMessage `json:"foreign"`
		Autorule *struct {
			CameraRef string `json:"cameraRef"`
		} `json:"autorule"`
		LaunchWindowMs *int64 `json:"launchWindowMs"`
		ClearLaunchLog bool   `json:"clearLaunchLog"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&body); err != nil || (body.LaunchWindowMs != nil && *body.LaunchWindowMs < 0) {
		http.Error(w, "некорректные настройки макросов", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	if body.LaunchWindowMs != nil {
		s.macroLaunchWindow = time.Duration(*body.LaunchWindowMs) * time.Millisecond
	}
	if body.ClearLaunchLog {
		s.macroLaunches = nil
	}
	s.mu.Unlock()

	var added, modified []*logicpb.MacroConfig
	if body.Foreign != nil {
		macro := &logicpb.MacroConfig{}
		if err := protojson.Unmarshal(body.Foreign, macro); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		added = append(added, macro)
	}
	if body.Autorule != nil {
		macro, err := s.controlAutorule(body.Autorule.CameraRef)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		added = append(added, macro)
	}
	if body.BypassEdit != nil {
		macro := &logicpb.MacroConfig{}
		if err := protojson.Unmarshal(body.BypassEdit.Macro, macro); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		macro.Guid = body.BypassEdit.GUID
		modified = append(modified, macro)
	}
	if len(added) > 0 || len(modified) > 0 {
		if _, err := (logicServer{s: s}).ChangeMacros(r.Context(), &logicpb.ChangeMacrosRequest{AddedMacros: added, ModifiedMacros: modified}); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
