package ngp

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	ptz "configurator-backend/gen/ngp/axxonsoft/bl/ptz"
)

// TelemetrySession — ответ AcquireSessionId, включая отказ SessionUnavailable в error_code.
type TelemetrySession struct {
	ID           int32
	ExpiresAt    time.Time
	ErrorCode    string
	BlockingUser string
	BlockingHost string
}

// TelemetryPreset — сохраняемое ConfigurePreset положение и подпись.
type TelemetryPreset struct {
	Label         string
	SavedOnDevice bool
	AbsolutePan   int32
	AbsoluteTilt  int32
	AbsoluteZoom  int32
}

// TelemetryAcquire захватывает сессию камеры. Приоритет вычисляет NGP по ролям токена:
// в AcquireSessionRequest его нет (proto/ngp/axxonsoft/bl/ptz/Telemetry.proto:37-65).
func (c *Conn) TelemetryAcquire(ctx context.Context, accessPoint, host string) (TelemetrySession, error) {
	if err := ctx.Err(); err != nil {
		return TelemetrySession{}, notSentError{err}
	}
	resp, err := ptz.NewTelemetryServiceClient(c.cc).AcquireSessionId(ctx, &ptz.AcquireSessionRequest{AccessPoint: accessPoint, HostName: host})
	if err != nil {
		return TelemetrySession{}, err
	}
	return TelemetrySession{
		ID: resp.GetSessionId(), ExpiresAt: resp.GetExpirationTime().AsTime(), ErrorCode: resp.GetErrorCode().String(),
		BlockingUser: resp.GetSessionInfo().GetSubjectName(), BlockingHost: resp.GetSessionInfo().GetHostName(),
	}, nil
}

// TelemetryKeepAlive продлевает сессию на следующие 10 секунд и возвращает фактический срок NGP.
func (c *Conn) TelemetryKeepAlive(ctx context.Context, accessPoint string, sessionID int32) (bool, time.Time, error) {
	if err := ctx.Err(); err != nil {
		return false, time.Time{}, notSentError{err}
	}
	resp, err := ptz.NewTelemetryServiceClient(c.cc).KeepAlive(ctx, &ptz.SessionRequest{AccessPoint: accessPoint, SessionId: sessionID})
	if err != nil {
		return false, time.Time{}, err
	}
	return resp.GetResult(), resp.GetExpirationTime().AsTime(), nil
}

func (c *Conn) TelemetryRelease(ctx context.Context, accessPoint string, sessionID int32) error {
	if err := ctx.Err(); err != nil {
		return notSentError{err}
	}
	_, err := ptz.NewTelemetryServiceClient(c.cc).ReleaseSessionId(ctx, &ptz.SessionRequest{AccessPoint: accessPoint, SessionId: sessionID})
	return err
}

// TelemetryMove передаёт нормированные pan/tilt. Проверку диапазона [-1,1] выполняет NGP.
func (c *Conn) TelemetryMove(ctx context.Context, accessPoint string, sessionID int32, pan, tilt float64, continuous bool) error {
	if err := ctx.Err(); err != nil {
		return notSentError{err}
	}
	_, err := ptz.NewTelemetryServiceClient(c.cc).Move(ctx, &ptz.MoveRequest{
		AccessPoint: accessPoint, SessionId: sessionID, Mode: &ptz.Capabilities{IsContinuous: continuous}, ValPan: pan, ValTilt: tilt,
	})
	return err
}

func (c *Conn) TelemetryZoom(ctx context.Context, accessPoint string, sessionID int32, value float64, continuous bool) error {
	if err := ctx.Err(); err != nil {
		return notSentError{err}
	}
	_, err := ptz.NewTelemetryServiceClient(c.cc).Zoom(ctx, &ptz.CommonRequest{
		AccessPoint: accessPoint, SessionId: sessionID, Mode: &ptz.Capabilities{IsContinuous: continuous}, Value: value,
	})
	return err
}

func (c *Conn) TelemetryIris(ctx context.Context, accessPoint string, sessionID int32, value float64, continuous bool) error {
	if err := ctx.Err(); err != nil {
		return notSentError{err}
	}
	_, err := ptz.NewTelemetryServiceClient(c.cc).Iris(ctx, &ptz.CommonRequest{
		AccessPoint: accessPoint, SessionId: sessionID, Mode: &ptz.Capabilities{IsContinuous: continuous}, Value: value,
	})
	return err
}

func (c *Conn) TelemetryFocus(ctx context.Context, accessPoint string, sessionID int32, value float64, continuous bool) error {
	if err := ctx.Err(); err != nil {
		return notSentError{err}
	}
	_, err := ptz.NewTelemetryServiceClient(c.cc).Focus(ctx, &ptz.CommonRequest{
		AccessPoint: accessPoint, SessionId: sessionID, Mode: &ptz.Capabilities{IsContinuous: continuous}, Value: value,
	})
	return err
}

// TelemetryPresetInfo — номер и сохранённое положение из GetPresetsInfo.
type TelemetryPresetInfo struct {
	Position int32
	Preset   TelemetryPreset
}

// TelemetryPresets читает фактические записи пресетов с устройства и конфигурации NGP.
func (c *Conn) TelemetryPresets(ctx context.Context, accessPoint string) ([]TelemetryPresetInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, notSentError{err}
	}
	resp, err := ptz.NewTelemetryServiceClient(c.cc).GetPresetsInfo(ctx, &ptz.GetPresetsInfoRequest{AccessPoint: accessPoint})
	if err != nil {
		return nil, err
	}
	if resp.GetErrorCode() != ptz.PresetCollectionResponse_NotError {
		// Занятое устройство NGP отдаёт полем успешного ответа с пустым списком
		// (../ngp.axxon/BL/NativeBL/TelemetryService.cpp:1195-1199): это не «пресетов нет».
		return nil, status.Error(codes.Unavailable, "GetPresetsInfo: "+resp.GetErrorCode().String())
	}
	out := make([]TelemetryPresetInfo, 0, len(resp.GetPresetInfo()))
	for _, item := range resp.GetPresetInfo() {
		out = append(out, TelemetryPresetInfo{Position: item.GetPosition(), Preset: TelemetryPreset{
			Label: item.GetLabel(), SavedOnDevice: item.GetSavedOnDevice(),
			AbsolutePan: item.GetAbsolutePan(), AbsoluteTilt: item.GetAbsoluteTilt(), AbsoluteZoom: item.GetAbsoluteZoom(),
		}})
	}
	return out, nil
}

// TelemetrySetPreset вызывает SetPreset2 и возвращает его EErrorCode без превращения в gRPC-ошибку.
func (c *Conn) TelemetrySetPreset(ctx context.Context, accessPoint string, sessionID, position int32, label string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", notSentError{err}
	}
	resp, err := ptz.NewTelemetryServiceClient(c.cc).SetPreset2(ctx, &ptz.SetPresetRequest{
		AccessPoint: accessPoint, SessionId: sessionID, Position: position, Label: label,
	})
	if err != nil {
		return "", err
	}
	return resp.GetErrorCode().String(), nil
}

// TelemetryConfigurePreset меняет сохранённую конфигурацию без session_id движения.
func (c *Conn) TelemetryConfigurePreset(ctx context.Context, accessPoint string, position int32, preset TelemetryPreset) error {
	if err := ctx.Err(); err != nil {
		return notSentError{err}
	}
	_, err := ptz.NewTelemetryServiceClient(c.cc).ConfigurePreset(ctx, &ptz.ConfigurePresetRequest{
		AccessPoint: accessPoint, Position: position, Preset: &ptz.Preset{
			Label: preset.Label, SavedOnDevice: preset.SavedOnDevice,
			AbsolutePan: preset.AbsolutePan, AbsoluteTilt: preset.AbsoluteTilt, AbsoluteZoom: preset.AbsoluteZoom,
		},
	})
	return err
}

func (c *Conn) TelemetryRemovePreset(ctx context.Context, accessPoint string, sessionID, position int32) error {
	if err := ctx.Err(); err != nil {
		return notSentError{err}
	}
	_, err := ptz.NewTelemetryServiceClient(c.cc).RemovePreset(ctx, &ptz.RemovePresetRequest{
		AccessPoint: accessPoint, SessionId: sessionID, Position: position,
	})
	return err
}
