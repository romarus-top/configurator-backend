// Пакет discovery хранит общий итог поиска устройств и ведёт ход NGP под арендой.
package discovery

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/sse"
)

const (
	// Prefix — префикс документов поиска внутри configurator/ SharedKV.
	Prefix = "discovery/"
)

// Domain — область поиска. UID и ServerID в Candidates внешние, NGPUID и имена Servers — узлы NGP.
type Domain struct {
	UID     string
	NGPUID  string
	Servers map[string]string
}

// StartRequest — необязательное тело startDiscovery.
type StartRequest struct {
	ServerID       *string `json:"serverId"`
	Category       string  `json:"category,omitempty"`
	IdempotencyKey string  `json:"idempotencyKey,omitempty"`
}

// Page — страница находок последнего итога.
type Page struct {
	Limit  int
	Cursor string
}

// Candidate — находка контракта. Node нужен только для разбора и не покидает пакет в JSON ответа.
type Candidate struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	IP       string `json:"ip"`
	Port     int    `json:"port"`
	MAC      string `json:"mac"`
	Vendor   string `json:"vendor"`
	Model    string `json:"model"`
	Support  string `json:"support"`
	Category string `json:"category,omitempty"`
	ServerID string `json:"serverId,omitempty"`
	Node     string `json:"-"`
}

// Doc — документ поиска в форме контракта.
type Doc struct {
	DomainID   string      `json:"domainId"`
	State      string      `json:"state"`
	Progress   int         `json:"progress"`
	StartedAt  *time.Time  `json:"startedAt"`
	FinishedAt *time.Time  `json:"finishedAt"`
	Candidates []Candidate `json:"candidates"`
	NextCursor string      `json:"nextCursor,omitempty"`
	Total      int         `json:"total"`
	IPScanMax  int         `json:"ipScanMax"`
	ServerID   *string     `json:"serverId"`
	Category   string      `json:"category,omitempty"`
}

// NGP — вызовы поиска. DiscoveryProgress у *ngp.Conn уже использует прямое соединение с узлом.
type NGP interface {
	EnumerateNodes(context.Context) ([]ngp.NodeInfo, error)
	DiscoverNode(context.Context, string) error
	DiscoveryProgress(context.Context, string) (<-chan ngp.Progress, error)
	DeviceModel(context.Context, string, string) (int, error)
}

// KV — SharedKV с CAS по ревизии документа.
type KV interface {
	KVGet(context.Context, []ngp.KVRecord, bool) ([]ngp.KVRecord, error)
	KVCommit(context.Context, []ngp.KVRecord) (ngp.KVCommitResult, error)
}

// Publisher публикует предметные события поиска всем подходящим потокам экземпляра.
type Publisher interface {
	PublishAll(sse.Message)
}

// Options — сроки ADR-029. Нулевые значения заменяются рабочими значениями по умолчанию.
type Options struct {
	Instance        string
	Now             func() time.Time
	Lease           time.Duration
	RenewInterval   time.Duration
	ControlInterval time.Duration
	WriteInterval   time.Duration
	StartWait       time.Duration
	StopWait        time.Duration
	StopTimeout     time.Duration
	SearchTimeout   time.Duration
	PollInterval    time.Duration
	IPScanMax       int
	Publisher       Publisher
	Do              func(context.Context, string, func(context.Context, ngp.Session) error) error
	Log             *slog.Logger
}

type ownerRun struct {
	cancel context.CancelFunc
	done   chan struct{}
	gen    int64
}

type eventState struct {
	present    bool
	startedAt  string
	state      string
	candidates map[string]bool
	finished   bool
}

// Service держит в памяти только работающие читатели и признаки уже опубликованных событий.
type Service struct {
	ngp  NGP
	kv   KV
	opts Options

	mu     sync.Mutex
	runs   map[string]*ownerRun
	events map[string]eventState
	primed bool
	closed bool
}

func New(client NGP, kv KV, options Options) *Service {
	if options.Instance == "" {
		options.Instance = sse.RandomClientID()[:8]
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.Lease <= 0 {
		options.Lease = 10 * time.Second
	}
	if options.RenewInterval <= 0 {
		options.RenewInterval = 3 * time.Second
	}
	if options.ControlInterval <= 0 {
		options.ControlInterval = 500 * time.Millisecond
	}
	if options.WriteInterval <= 0 {
		options.WriteInterval = 500 * time.Millisecond
	}
	if options.StartWait <= 0 {
		options.StartWait = 500 * time.Millisecond
	}
	if options.StopWait <= 0 {
		options.StopWait = 9 * time.Second
	}
	if options.StopTimeout <= 0 {
		options.StopTimeout = 10 * time.Second
	}
	if options.SearchTimeout <= 0 {
		options.SearchTimeout = 45 * time.Second
	}
	if options.PollInterval <= 0 {
		options.PollInterval = time.Second
	}
	if options.IPScanMax <= 0 {
		options.IPScanMax = 1024
	}
	if options.Log == nil {
		options.Log = slog.Default()
	}
	return &Service{ngp: client, kv: kv, opts: options, runs: map[string]*ownerRun{}, events: map[string]eventState{}}
}

// PollInterval — период опроса документов всеми экземплярами.
func (s *Service) PollInterval() time.Duration { return s.opts.PollInterval }

// Reset забывает локальных владельцев и опубликованные события после сброса SharedKV.
func (s *Service) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, run := range s.runs {
		run.cancel()
	}
	s.runs = map[string]*ownerRun{}
	s.events = map[string]eventState{}
	s.primed = false
}

// Close останавливает читателей этого экземпляра. Документы и поиск NGP не удаляются.
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.Reset()
}

func (s *Service) now() time.Time { return s.opts.Now() }

func domainKey(domain Domain) string {
	uid := domain.NGPUID
	if uid == "" {
		uid = domain.UID
	}
	return Prefix + uid
}

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
