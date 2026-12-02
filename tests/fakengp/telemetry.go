package fakengp

import (
	"context"
	"sort"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	ptz "configurator-backend/gen/ngp/axxonsoft/bl/ptz"
)

const telemetrySessionTTL = 10 * time.Second

// telemetryMove — последняя принятая команда Move: сценарий A8 проверяет, что аренда остановила движение.
type telemetryMove struct {
	Pan  float64 `json:"pan"`
	Tilt float64 `json:"tilt"`
}

type telemetrySession struct {
	id       int32
	userID   string
	login    string
	host     string
	priority int
	expires  time.Time
}

// AcquireSessionId берёт владельца из токена, а не приоритет из запроса: его в proto нет.
// NGP: ../ngp.axxon/BL/NativeBL/TelemetryService.cpp:274-364;
// стенд: docs/dev-notes/работа/stand_p21_ptz.out.txt:55-86.
func (s *Server) AcquireSessionId(ctx context.Context, req *ptz.AcquireSessionRequest) (*ptz.AcquireSessionResponse, error) {
	user, ok := s.callerUser(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "invalid auth token")
	}
	if user.Login == "u1" {
		// Роль operator стенда имеет TELEMETRY_PRIORITY_NO_ACCESS (stand_p21_ptz_pos.out.txt:15-22;
		// отказы — stand_p21_ptz.out.txt:60-82). Остальные роли подделки не различает объектные ACL.
		return nil, status.Error(codes.PermissionDenied, "")
	}
	priority := telemetryPriority(user)
	now := s.opts.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.telemetry == nil {
		s.telemetry = map[string]*telemetrySession{}
	}
	current := s.telemetry[req.GetAccessPoint()]
	if current != nil && now.Before(current.expires) {
		if current.userID == user.ID {
			// Повторный захват тем же пользователем — прежняя сессия (stand_p21_ptz.out.txt:84-86).
			return acquireTelemetryResponse(current, current.expires), nil
		}
		// UNVERIFIED: приоритет root=0, остальных допущенных пользователей=100 — упрощение ролей.
		// Правило old_priority > new_priority и отказ SessionUnavailable — Н-118,
		// ../ngp.axxon/mmss/DeviceIpint_3/CTelemetry.cpp:248-255, :677-719. multipleControl не моделируется.
		if current.priority <= priority {
			return &ptz.AcquireSessionResponse{
				ErrorCode:   ptz.EErrorCode_SessionUnavailable,
				SessionInfo: &ptz.SessionInformation{SubjectName: current.login, HostName: current.host},
			}, nil
		}
	}
	s.telemetrySeq++
	session := &telemetrySession{
		id: s.telemetrySeq, userID: user.ID, login: user.Login, host: req.GetHostName(),
		priority: priority, expires: now.Add(telemetrySessionTTL),
	}
	s.telemetry[req.GetAccessPoint()] = session
	return acquireTelemetryResponse(session, session.expires), nil
}

func telemetryPriority(user User) int {
	if user.Login == "root" {
		return 0
	}
	return 100
}

func acquireTelemetryResponse(session *telemetrySession, expires time.Time) *ptz.AcquireSessionResponse {
	return &ptz.AcquireSessionResponse{
		SessionId: session.id, ExpirationTime: timestamppb.New(expires),
		SessionInfo: &ptz.SessionInformation{SubjectName: session.login, HostName: session.host},
	}
}

// KeepAlive продлевает действующую сессию на 10 с; старая или нулевая возвращает result=false и эпоху
// (../ngp.axxon/mmss/DeviceIpint_3/CTelemetry.cpp:757-766; stand_p21_ptz.out.txt:96-98, :121-143).
func (s *Server) KeepAlive(_ context.Context, req *ptz.SessionRequest) (*ptz.KeepAliveResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.telemetry[req.GetAccessPoint()]
	now := s.opts.Now()
	if req.GetSessionId() == 0 || current == nil || current.id != req.GetSessionId() || !now.Before(current.expires) {
		return &ptz.KeepAliveResponse{ExpirationTime: timestamppb.New(time.Unix(0, 0))}, nil
	}
	current.expires = now.Add(telemetrySessionTTL)
	return &ptz.KeepAliveResponse{Result: true, ExpirationTime: timestamppb.New(current.expires)}, nil
}

func (s *Server) ReleaseSessionId(_ context.Context, req *ptz.SessionRequest) (*emptypb.Empty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.telemetry[req.GetAccessPoint()]
	now := s.opts.Now()
	if req.GetSessionId() == 0 || current == nil || current.id != req.GetSessionId() || !now.Before(current.expires) {
		// Стенд: stand_p21_ptz.out.txt:100-102.
		return nil, status.Error(codes.Internal, "ReleaseSessionId operation returned error: 1")
	}
	delete(s.telemetry, req.GetAccessPoint())
	return &emptypb.Empty{}, nil
}

// telemetryCommand проверяет только ненулевую сессию. Команды с session_id=0 NativeBL принимает
// (stand_p21_ptz.out.txt:88-94, :153-163), поэтому аренду должен проверять бакенд.
func (s *Server) telemetryCommand(accessPoint string, sessionID int32, operation string) error {
	if sessionID == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.telemetry[accessPoint]
	if current == nil || current.id != sessionID || !s.opts.Now().Before(current.expires) {
		// Истёкшая Move — точное сообщение стенда (stand_p21_ptz.out.txt:117-119).
		// UNVERIFIED: для остальных операций используется то же имя в сообщении.
		return status.Errorf(codes.Internal, "%s operation returned error: 1", operation)
	}
	return nil
}

func (s *Server) Move(_ context.Context, req *ptz.MoveRequest) (*emptypb.Empty, error) {
	if err := s.telemetryCommand(req.GetAccessPoint(), req.GetSessionId(), "Move"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.telemetryMoves == nil {
		s.telemetryMoves = map[string]telemetryMove{}
	}
	s.telemetryMoves[req.GetAccessPoint()] = telemetryMove{Pan: req.GetValPan(), Tilt: req.GetValTilt()}
	s.mu.Unlock()
	return &emptypb.Empty{}, nil
}

func (s *Server) Zoom(_ context.Context, req *ptz.CommonRequest) (*emptypb.Empty, error) {
	if err := s.telemetryCommand(req.GetAccessPoint(), req.GetSessionId(), "Zoom"); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *Server) Iris(_ context.Context, req *ptz.CommonRequest) (*emptypb.Empty, error) {
	if err := s.telemetryCommand(req.GetAccessPoint(), req.GetSessionId(), "Iris"); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// Focus разделяет проверку сессии с остальными непрерывными командами
// (proto/ngp/axxonsoft/bl/ptz/Telemetry.proto:437-449).
func (s *Server) Focus(_ context.Context, req *ptz.CommonRequest) (*emptypb.Empty, error) {
	if err := s.telemetryCommand(req.GetAccessPoint(), req.GetSessionId(), "Focus"); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// SetPreset2 сохраняет подпись и положение пресета в состоянии камеры.
// NGP: ../ngp.axxon/BL/NativeBL/TelemetryService.cpp:1071-1113;
// стенд: stand_p21_ptz.out.txt:169-175.
func (s *Server) SetPreset2(_ context.Context, req *ptz.SetPresetRequest) (*ptz.SetPresetResponse, error) {
	if err := s.telemetryCommand(req.GetAccessPoint(), req.GetSessionId(), "SetPreset"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setTelemetryPresetLocked(req.GetAccessPoint(), req.GetPosition(), &ptz.Preset{Label: req.GetLabel(), SavedOnDevice: true})
	return &ptz.SetPresetResponse{ErrorCode: ptz.EErrorCode_NotError}, nil
}

// ConfigurePreset не принимает session_id и меняет сохранённую конфигурацию пресета
// (../ngp.axxon/BL/NativeBL/TelemetryService.cpp:1221-1275; stand_p21_ptz.out.txt:177-183).
func (s *Server) ConfigurePreset(_ context.Context, req *ptz.ConfigurePresetRequest) (*emptypb.Empty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setTelemetryPresetLocked(req.GetAccessPoint(), req.GetPosition(), req.GetPreset())
	return &emptypb.Empty{}, nil
}

func (s *Server) setTelemetryPresetLocked(accessPoint string, position int32, preset *ptz.Preset) {
	if s.telemetryPresets == nil {
		s.telemetryPresets = map[string]map[int32]*ptz.Preset{}
	}
	if s.telemetryPresets[accessPoint] == nil {
		s.telemetryPresets[accessPoint] = map[int32]*ptz.Preset{}
	}
	if preset == nil {
		preset = &ptz.Preset{}
	}
	s.telemetryPresets[accessPoint][position] = proto.Clone(preset).(*ptz.Preset)
}

func (s *Server) GoPreset(_ context.Context, req *ptz.GoPresetRequest) (*emptypb.Empty, error) {
	if err := s.telemetryCommand(req.GetAccessPoint(), req.GetSessionId(), "GoPreset"); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *Server) RemovePreset(_ context.Context, req *ptz.RemovePresetRequest) (*emptypb.Empty, error) {
	if err := s.telemetryCommand(req.GetAccessPoint(), req.GetSessionId(), "RemovePreset"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.telemetryPresets[req.GetAccessPoint()], req.GetPosition())
	return &emptypb.Empty{}, nil
}

func (s *Server) GetPresetsInfo(_ context.Context, req *ptz.GetPresetsInfoRequest) (*ptz.PresetCollectionResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	presets := s.telemetryPresets[req.GetAccessPoint()]
	positions := make([]int, 0, len(presets))
	for position := range presets {
		positions = append(positions, int(position))
	}
	sort.Ints(positions)
	resp := &ptz.PresetCollectionResponse{}
	for _, position := range positions {
		preset := presets[int32(position)]
		resp.PresetInfo = append(resp.PresetInfo, &ptz.PresetInfo{
			Position: int32(position), Label: preset.GetLabel(), SavedOnDevice: preset.GetSavedOnDevice(),
			AbsolutePan: preset.GetAbsolutePan(), AbsoluteTilt: preset.GetAbsoluteTilt(), AbsoluteZoom: preset.GetAbsoluteZoom(),
		})
	}
	return resp, nil
}
