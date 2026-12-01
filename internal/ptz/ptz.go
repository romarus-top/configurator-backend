// Пакет ptz держит контрактную аренду PTZ поверх десятисекундной сессии NGP.
package ptz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"configurator-backend/internal/ngp"
)

var (
	ErrSpeedRange         = errors.New("скорость PTZ вне диапазона [-1,1]")
	ErrTTLRange           = errors.New("срок аренды PTZ вне диапазона 1–5 секунд")
	ErrSessionUnavailable = errors.New("сессия PTZ занята другим пользователем")
	ErrLeaseLost          = errors.New("аренда PTZ уже не принадлежит пользователю")
)

// Timer — таймер часов аренды.
type Timer interface {
	C() <-chan time.Time
	Stop() bool
}

// Clock — часы аренды; тесты подставляют ручные.
type Clock interface {
	Now() time.Time
	NewTimer(time.Duration) Timer
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
func (realClock) NewTimer(d time.Duration) Timer {
	return realTimer{timer: time.NewTimer(d)}
}

type realTimer struct{ timer *time.Timer }

func (t realTimer) C() <-chan time.Time { return t.timer.C }
func (t realTimer) Stop() bool          { return t.timer.Stop() }

// NGP — команды TelemetryService, которые нужны аренде.
type NGP interface {
	TelemetryAcquire(context.Context, string, string) (ngp.TelemetrySession, error)
	TelemetryKeepAlive(context.Context, string, int32) (bool, time.Time, error)
	TelemetryRelease(context.Context, string, int32) error
	TelemetryMove(context.Context, string, int32, float64, float64, bool) error
	TelemetryZoom(context.Context, string, int32, float64, bool) error
	TelemetryFocus(context.Context, string, int32, float64, bool) error
	TelemetryIris(context.Context, string, int32, float64, bool) error
}

// KV — записи аренд в общем для экземпляров SharedKV.
type KV interface {
	KVGet(context.Context, []ngp.KVRecord, bool) ([]ngp.KVRecord, error)
	KVCommit(context.Context, []ngp.KVRecord) (ngp.KVCommitResult, error)
}

// Camera — камера консоли и настоящая точка TelemetryControl из ListCameras.
type Camera struct {
	UID         string
	AccessPoint string
	Host        string
}

// Speeds — нормированные скорости осей; нулевое значение останавливает ось.
type Speeds struct {
	Pan   float64
	Tilt  float64
	Zoom  float64
	Focus float64
	Iris  float64
}

// Lease — срок аренды для ответа контракта.
type Lease struct {
	ExpiresAt time.Time `json:"expiresAt"`
}

// SessionError — отказ в EErrorCode успешного ответа AcquireSessionId.
type SessionError struct {
	Code         string
	BlockingUser string
	BlockingHost string
}

func (e *SessionError) Error() string { return "NGP Telemetry: " + e.Code }
func (e *SessionError) Unwrap() error {
	if e.Code == "SessionUnavailable" {
		return ErrSessionUnavailable
	}
	return nil
}

type leaseRecord struct {
	UserID      string    `json:"userId"`
	Login       string    `json:"login"`
	SessionID   int32     `json:"sessionId"`
	AccessPoint string    `json:"accessPoint"`
	ExpiresAt   time.Time `json:"expiresAt"`
	Stopped     bool      `json:"stopped,omitempty"`
}

type storedLease struct {
	record   leaseRecord
	revision string
	found    bool
}

type runningLease struct {
	camera     Camera
	user       ngp.Session
	record     leaseRecord
	ngpExpires time.Time
	cancel     context.CancelFunc
}

// Service хранит только локальные циклы KeepAlive; владение арендой разделяется через SharedKV.
type Service struct {
	ngp   NGP
	kv    KV
	clock Clock

	mu      sync.Mutex
	running map[string]*runningLease
	locks   map[string]*sync.Mutex
	closed  bool
}

func New(ngpClient NGP, kv KV, clock Clock) *Service {
	if clock == nil {
		clock = realClock{}
	}
	return &Service{ngp: ngpClient, kv: kv, clock: clock, running: map[string]*runningLease{}, locks: map[string]*sync.Mutex{}}
}

func (s *Service) cameraLock(uid string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	lock := s.locks[uid]
	if lock == nil {
		lock = &sync.Mutex{}
		s.locks[uid] = lock
	}
	return lock
}

func (s *Service) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func leaseKey(cameraUID string) string { return "ptz/" + cameraUID }
func runningKey(userID, cameraUID string) string {
	return userID + "\x00" + cameraUID
}

// Lease создаёт или продлевает аренду пользователя и применяет абсолютные скорости осей.
func (s *Service) Lease(ctx context.Context, user ngp.Session, camera Camera, speeds Speeds, ttl time.Duration) (Lease, error) {
	if err := validateSpeeds(speeds); err != nil {
		return Lease{}, err
	}
	if ttl < time.Second || ttl > 5*time.Second || ttl%time.Second != 0 {
		return Lease{}, ErrTTLRange
	}
	if s.ngp == nil || s.kv == nil || camera.UID == "" || camera.AccessPoint == "" {
		return Lease{}, errors.New("ptz: аренда не настроена")
	}

	if s.isClosed() {
		return Lease{}, context.Canceled
	}
	cameraLock := s.cameraLock(camera.UID)
	cameraLock.Lock()
	defer cameraLock.Unlock()

	key := leaseKey(camera.UID)
	for attempt := 0; attempt < 3; attempt++ {
		now := s.clock.Now()
		stored, err := s.read(ctx, key)
		if err != nil {
			return Lease{}, err
		}
		if stored.found && now.Before(stored.record.ExpiresAt) && stored.record.UserID != user.UserID {
			return Lease{}, &SessionError{Code: "SessionUnavailable", BlockingUser: stored.record.Login}
		}

		acquired, err := s.ngp.TelemetryAcquire(ctx, camera.AccessPoint, camera.Host)
		if err != nil {
			return Lease{}, err
		}
		if acquired.ErrorCode == "SessionUnavailable" {
			return Lease{}, &SessionError{Code: acquired.ErrorCode, BlockingUser: acquired.BlockingUser, BlockingHost: acquired.BlockingHost}
		}
		if acquired.ErrorCode != "" && acquired.ErrorCode != "NotError" {
			return Lease{}, &SessionError{Code: acquired.ErrorCode, BlockingUser: acquired.BlockingUser, BlockingHost: acquired.BlockingHost}
		}
		record := leaseRecord{
			UserID: user.UserID, Login: user.Login, SessionID: acquired.ID,
			AccessPoint: camera.AccessPoint, ExpiresAt: now.Add(ttl),
		}
		value, err := json.Marshal(record)
		if err != nil {
			return Lease{}, err
		}
		result, err := s.kv.KVCommit(ctx, []ngp.KVRecord{{Key: key, Revision: stored.revision, Value: value}})
		if err != nil {
			return Lease{}, err
		}
		if result.Conflict {
			continue
		}

		if err := s.applySpeeds(ctx, key, record, speeds); err != nil {
			if s.finish(ctx, key, record) {
				_ = s.stopMovement(ctx, record)
				_ = s.ngp.TelemetryRelease(ctx, record.AccessPoint, record.SessionID)
			}
			return Lease{}, err
		}
		s.start(user, camera, record, acquired.ExpiresAt)
		return Lease{ExpiresAt: record.ExpiresAt}, nil
	}
	return Lease{}, ErrLeaseLost
}

func validateSpeeds(speeds Speeds) error {
	for _, value := range []float64{speeds.Pan, speeds.Tilt, speeds.Zoom, speeds.Focus, speeds.Iris} {
		if math.IsNaN(value) || math.IsInf(value, 0) || value < -1 || value > 1 {
			return ErrSpeedRange
		}
	}
	return nil
}

func (s *Service) read(ctx context.Context, key string) (storedLease, error) {
	records, err := s.kv.KVGet(ctx, []ngp.KVRecord{{Key: key}}, false)
	if err != nil {
		return storedLease{}, err
	}
	if len(records) == 0 || records[0].Revision == "" {
		// NGP возвращает отсутствующий ключ без ревизии.
		return storedLease{}, nil
	}
	var record leaseRecord
	if err := json.Unmarshal(records[0].Value, &record); err != nil {
		return storedLease{}, fmt.Errorf("ptz: запись аренды: %w", err)
	}
	return storedLease{record: record, revision: records[0].Revision, found: true}, nil
}

func (s *Service) owns(ctx context.Context, key string, record leaseRecord) error {
	stored, err := s.read(ctx, key)
	if err != nil {
		return err
	}
	if !stored.found || stored.record.UserID != record.UserID || stored.record.SessionID != record.SessionID ||
		!s.clock.Now().Before(stored.record.ExpiresAt) {
		return ErrLeaseLost
	}
	return nil
}

func (s *Service) applySpeeds(ctx context.Context, key string, record leaseRecord, speeds Speeds) error {
	commands := []func() error{
		func() error {
			return s.ngp.TelemetryMove(ctx, record.AccessPoint, record.SessionID, speeds.Pan, speeds.Tilt, true)
		},
		func() error {
			return s.ngp.TelemetryZoom(ctx, record.AccessPoint, record.SessionID, speeds.Zoom, true)
		},
		func() error {
			return s.ngp.TelemetryFocus(ctx, record.AccessPoint, record.SessionID, speeds.Focus, true)
		},
		func() error {
			return s.ngp.TelemetryIris(ctx, record.AccessPoint, record.SessionID, speeds.Iris, true)
		},
	}
	for _, command := range commands {
		// NGP принимает команды и с session_id=0, поэтому общую аренду проверяем до каждого вызова.
		if err := s.owns(ctx, key, record); err != nil {
			return err
		}
		if err := command(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) start(user ngp.Session, camera Camera, record leaseRecord, ngpExpires time.Time) {
	key := runningKey(user.UserID, camera.UID)
	ctx, cancel := context.WithCancel(ngp.WithToken(context.Background(), user.Token))
	running := &runningLease{camera: camera, user: user, record: record, ngpExpires: ngpExpires, cancel: cancel}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		cancel()
		return
	}
	if previous := s.running[key]; previous != nil {
		previous.cancel()
	}
	s.running[key] = running
	go s.run(ctx, key, running)
}

func (s *Service) run(ctx context.Context, key string, running *runningLease) {
	for {
		s.mu.Lock()
		if s.closed || s.running[key] != running {
			s.mu.Unlock()
			return
		}
		now := s.clock.Now()
		delay := 4 * time.Second
		if until := running.record.ExpiresAt.Sub(now); until < delay {
			delay = until
		}
		if !running.ngpExpires.IsZero() {
			if until := running.ngpExpires.Sub(now) - time.Second; until < delay {
				delay = until
			}
		}
		timer := s.clock.NewTimer(delay)
		s.mu.Unlock()

		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C():
		}

		cameraLock := s.cameraLock(running.camera.UID)
		cameraLock.Lock()
		s.mu.Lock()
		active := !s.closed && s.running[key] == running
		s.mu.Unlock()
		if !active {
			cameraLock.Unlock()
			return
		}
		stored, err := s.read(ctx, leaseKey(running.camera.UID))
		if err != nil || !sameLease(stored, running.record) {
			s.removeRunning(key, running)
			cameraLock.Unlock()
			return
		}
		running.record = stored.record
		if !s.clock.Now().Before(stored.record.ExpiresAt) {
			if s.finish(ctx, leaseKey(running.camera.UID), running.record) {
				_ = s.stopMovement(ctx, running.record)
				_ = s.ngp.TelemetryRelease(ctx, running.record.AccessPoint, running.record.SessionID)
			}
			s.removeRunning(key, running)
			cameraLock.Unlock()
			return
		}
		alive, expires, err := s.ngp.TelemetryKeepAlive(ctx, running.record.AccessPoint, running.record.SessionID)
		cameraLock.Unlock()
		if err == nil && alive {
			running.ngpExpires = expires
			continue
		}
		s.removeRunning(key, running)
		return
	}
}

func (s *Service) removeRunning(key string, running *runningLease) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running[key] == running {
		delete(s.running, key)
	}
}

func sameLease(stored storedLease, record leaseRecord) bool {
	return stored.found && !stored.record.Stopped && stored.record.UserID == record.UserID && stored.record.SessionID == record.SessionID
}

// finish атомарно отмечает свою аренду завершённой. Победитель CAS один останавливает устройство.
func (s *Service) finish(ctx context.Context, key string, record leaseRecord) bool {
	stored, err := s.read(ctx, key)
	if err != nil || !sameLease(stored, record) || !stored.record.ExpiresAt.Equal(record.ExpiresAt) {
		return false
	}
	stored.record.ExpiresAt = s.clock.Now()
	stored.record.Stopped = true
	value, err := json.Marshal(stored.record)
	if err != nil {
		return false
	}
	result, err := s.kv.KVCommit(ctx, []ngp.KVRecord{{Key: key, Revision: stored.revision, Value: value}})
	return err == nil && !result.Conflict
}

// Stop останавливает свою аренду. Чужая или уже снятая аренда не даёт команд устройству.
func (s *Service) Stop(ctx context.Context, user ngp.Session, camera Camera) error {
	if s.ngp == nil || s.kv == nil {
		return nil
	}
	cameraLock := s.cameraLock(camera.UID)
	cameraLock.Lock()
	defer cameraLock.Unlock()
	key := leaseKey(camera.UID)
	stored, err := s.read(ctx, key)
	if err != nil {
		return err
	}
	if !stored.found || stored.record.UserID != user.UserID || !s.clock.Now().Before(stored.record.ExpiresAt) {
		return nil
	}
	record := stored.record
	if !s.finish(ctx, key, record) {
		return nil
	}
	var first error
	if err := s.stopMovement(ctx, record); err != nil {
		first = err
	}
	if err := s.ngp.TelemetryRelease(ctx, record.AccessPoint, record.SessionID); err != nil && first == nil {
		first = err
	}
	runningKey := runningKey(user.UserID, camera.UID)
	s.mu.Lock()
	if running := s.running[runningKey]; running != nil {
		running.cancel()
		delete(s.running, runningKey)
	}
	s.mu.Unlock()
	return first
}

func (s *Service) stopMovement(ctx context.Context, record leaseRecord) error {
	var first error
	commands := []func() error{
		func() error { return s.ngp.TelemetryMove(ctx, record.AccessPoint, record.SessionID, 0, 0, true) },
		func() error { return s.ngp.TelemetryZoom(ctx, record.AccessPoint, record.SessionID, 0, true) },
		func() error { return s.ngp.TelemetryFocus(ctx, record.AccessPoint, record.SessionID, 0, true) },
		func() error { return s.ngp.TelemetryIris(ctx, record.AccessPoint, record.SessionID, 0, true) },
	}
	for _, command := range commands {
		if err := command(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Close останавливает локальные таймеры. Записи истекают по своему сроку без процесса бакенда.
func (s *Service) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for key, running := range s.running {
		running.cancel()
		delete(s.running, key)
	}
}
