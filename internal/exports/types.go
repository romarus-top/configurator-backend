// Пакет exports хранит задания выгрузки в SharedKV и исполняет их через ExportService NGP.
package exports

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/sse"
)

const (
	JobPrefix     = "exports/"
	idemPrefix    = "idem/"
	linkKeyRecord = "export-link/key"
)

// NGP — вызовы NGP, нужные заданиям выгрузки. Все они выполняются с токеном автора.
type NGP interface {
	ExportRights(context.Context) (ngp.ExportRights, error)
	BatchGetCameras(context.Context, []string) ([]ngp.Camera, []string, []string, error)
	ArchiveContexts(context.Context, string) ([]ngp.ArchiveContext, error)
	History(context.Context, string, time.Time, time.Time) (ngp.History, error)
	ExportStart(context.Context, ngp.ExportStartOptions) (string, error)
	ExportState(context.Context, string) (ngp.ExportState, error)
	ExportStop(context.Context, string) (ngp.ExportState, error)
	ExportDestroy(context.Context, string) error
	ExportDownload(context.Context, string, string) (io.ReadCloser, error)
	ExportDownloadRange(context.Context, string, string, int64) (io.ReadCloser, error)
}

// KV — общие для экземпляров записи SharedKV.
type KV interface {
	KVGet(context.Context, []ngp.KVRecord, bool) ([]ngp.KVRecord, error)
	KVCommit(context.Context, []ngp.KVRecord) (ngp.KVCommitResult, error)
	KVRemove(context.Context, []string) (ngp.KVCommitResult, error)
}

// Publisher отправляет сообщение только потокам одного пользователя.
type Publisher interface {
	PublishUser(string, sse.Message)
}

// Service не хранит задание в памяти: локальны только цикл опроса и признаки уже отправленных событий.
type Service struct {
	ngp       NGP
	kv        KV
	Instance  string
	Now       func() time.Time
	Do        func(context.Context, string, func(context.Context, ngp.Session) error) error
	Publisher Publisher
	Log       *slog.Logger
	LinkKey   []byte
	Limits    ExportLimits
	Lease     time.Duration
	Keep      time.Duration
	LinkTTL   time.Duration
	Location  *time.Location

	seenProgress      map[string]string
	seenFinished      map[string]bool
	primed            bool
	lastProgressWrite map[string]time.Time
	ownedJobs         map[string]bool
	jobsMu            sync.Mutex
	eventsMu          sync.Mutex
	linkMu            sync.Mutex
	CallTimeout       time.Duration
}

func New(client NGP, kv KV) *Service {
	limits := Reference().Limits
	return &Service{
		ngp: client, kv: kv, Instance: newUUID()[:8], Now: time.Now,
		Limits: limits, Lease: 30 * time.Second, Keep: time.Duration(limits.KeepSec) * time.Second,
		LinkTTL: time.Duration(limits.LinkTtlSec) * time.Second, Location: time.UTC,
		seenProgress: map[string]string{}, seenFinished: map[string]bool{},
		lastProgressWrite: map[string]time.Time{}, ownedJobs: map[string]bool{}, CallTimeout: 3 * time.Second,
	}
}

func (s *Service) PollInterval() time.Duration {
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()
	for _, active := range s.ownedJobs {
		if active {
			return time.Second
		}
	}
	return 2 * time.Second
}

func (s *Service) setActiveJob(id string, active bool) {
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()
	s.ownedJobs[id] = active
}

func (s *Service) progressWriteDue(id string) bool {
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()
	return s.Now().Sub(s.lastProgressWrite[id]) >= 2*time.Second
}

func (s *Service) markProgressWrite(id string) {
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()
	s.lastProgressWrite[id] = s.Now()
}

func (s *Service) ngpCallContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if s.CallTimeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, s.CallTimeout)
}

// Camera — разрешённая индексом камера заказа. Access заполняется свежим BatchGetCameras.
type Camera struct {
	UID                string             `json:"uid"`
	Kind               string             `json:"kind"`
	Name               string             `json:"name,omitempty"`
	ServerName         string             `json:"serverName,omitempty"`
	AccessPoint        string             `json:"accessPoint,omitempty"`
	Online             bool               `json:"online"`
	Access             int32              `json:"access"`
	OtherCluster       string             `json:"otherCluster,omitempty"`
	ArchiveAccessPoint string             `json:"archiveAccessPoint,omitempty"`
	Sources            []ngp.ExportSource `json:"sources,omitempty"`
}

// ExportCamera — камера заказа.
type ExportCamera struct {
	UID       string      `json:"uid"`
	ArchiveID string      `json:"archiveId,omitempty"`
	Area      *ExportArea `json:"area,omitempty"`
}

type ExportArea struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

type ExportPeriod struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

type ExportQuality struct {
	Codec       string  `json:"codec,omitempty"`
	Compression string  `json:"compression,omitempty"`
	Resolution  string  `json:"resolution,omitempty"`
	FPSDivisor  int     `json:"fpsDivisor,omitempty"`
	MaxFps      int     `json:"maxFps,omitempty"`
	Speed       float64 `json:"speed,omitempty"`
}

type ExportSpecial struct {
	Player    bool `json:"player,omitempty"`
	Audio     bool `json:"audio,omitempty"`
	MaxFileMb int  `json:"maxFileMb,omitempty"`
}

// Supervisor — логин из заказа; пароля супервизора пакет не получает.
type Supervisor struct {
	Login string `json:"login"`
}

// CreateRequest — ExportCreate. Секреты и ключ идемпотентности не сериализуются в запись задания.
type CreateRequest struct {
	IdempotencyKey string         `json:"-"`
	Mode           string         `json:"mode"`
	Source         string         `json:"source,omitempty"`
	Cameras        []ExportCamera `json:"cameras"`
	Periods        []ExportPeriod `json:"periods,omitempty"`
	At             *time.Time     `json:"at,omitempty"`
	BookmarkID     string         `json:"bookmarkId,omitempty"`
	Format         string         `json:"format"`
	SingleFile     bool           `json:"singleFile,omitempty"`
	Name           string         `json:"name,omitempty"`
	Password       string         `json:"-"`
	Comment        string         `json:"comment,omitempty"`
	Supervisor     *Supervisor    `json:"supervisor,omitempty"`
	Destination    string         `json:"destination,omitempty"`
	Quality        *ExportQuality `json:"quality,omitempty"`
	Special        *ExportSpecial `json:"special,omitempty"`
	Highlight      any            `json:"highlight,omitempty"`
	Privacy        any            `json:"privacy,omitempty"`
	Titles         any            `json:"titles,omitempty"`
}

type RetryRequest struct {
	Password   string      `json:"-"`
	Supervisor *Supervisor `json:"supervisor,omitempty"`
}

type Progress struct {
	Percent int `json:"percent"`
	Done    int `json:"done"`
	Total   int `json:"total"`
}

type Part struct {
	UID     string     `json:"uid"`
	From    *time.Time `json:"from,omitempty"`
	To      *time.Time `json:"to,omitempty"`
	At      *time.Time `json:"at,omitempty"`
	State   string     `json:"state"`
	Percent int        `json:"percent"`
	Code    string     `json:"code,omitempty"`
	Partial bool       `json:"partial,omitempty"`
}

type File struct {
	ID        string    `json:"id"`
	UID       string    `json:"uid,omitempty"`
	Name      string    `json:"name"`
	SizeBytes int64     `json:"sizeBytes"`
	SHA256    string    `json:"sha256,omitempty"`
	MediaType string    `json:"mediaType"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type Enforced struct {
	Privacy   bool `json:"privacy"`
	Watermark bool `json:"watermark"`
	Password  bool `json:"password"`
}

type Job struct {
	ID           string        `json:"id"`
	State        string        `json:"state"`
	CreatedAt    time.Time     `json:"createdAt"`
	FinishedAt   *time.Time    `json:"finishedAt,omitempty"`
	ExpiresAt    *time.Time    `json:"expiresAt,omitempty"`
	By           string        `json:"by"`
	SupervisedBy string        `json:"supervisedBy,omitempty"`
	Progress     Progress      `json:"progress"`
	Parts        []Part        `json:"parts"`
	Files        []File        `json:"files"`
	Request      CreateRequest `json:"request"`
	Enforced     Enforced      `json:"enforced"`
	Transcode    bool          `json:"transcode"`
	RetryOf      string        `json:"retryOf,omitempty"`
}

type CheckFile struct {
	UID  string `json:"uid,omitempty"`
	Name string `json:"name"`
}

type NoRecording struct {
	Camera int `json:"camera"`
	Period int `json:"period"`
}

type Estimate struct {
	Bytes int64 `json:"bytes"`
	Sec   int   `json:"sec"`
}

type CheckResult struct {
	Ok          bool             `json:"ok"`
	Errors      []*exportProblem `json:"errors"`
	Transcode   bool             `json:"transcode"`
	Estimate    Estimate         `json:"estimate"`
	Files       []CheckFile      `json:"files"`
	NoRecording []NoRecording    `json:"noRecording"`
}

type Grant struct {
	Allowed            bool          `json:"allowed"`
	PasswordRequired   bool          `json:"passwordRequired"`
	PrivacyForced      bool          `json:"privacyForced"`
	SupervisorRequired bool          `json:"supervisorRequired"`
	Watermark          bool          `json:"watermark"`
	DepthHours         int           `json:"depthHours,omitempty"`
	Refusal            string        `json:"refusal,omitempty"`
	Devices            []GrantDevice `json:"devices"`
}

type GrantDevice struct {
	UID     string `json:"uid"`
	Archive bool   `json:"archive"`
	Live    bool   `json:"live"`
}

// PolicyOverride — только служебные приёмы стенда. Боевые значения приходят из NGP.
type PolicyOverride struct {
	Allowed          *bool
	PasswordRequired *bool
	PrivacyForced    *bool
	Refusal          *string
	Denied           map[string]bool
	OtherCluster     map[string]string
}

type ListOptions struct {
	Mine   bool
	States []string
	Limit  int
	Cursor string
}

type Page struct {
	Items      []Job  `json:"items"`
	NextCursor string `json:"nextCursor,omitempty"`
}

type Link struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type LinkOptions struct {
	BaseURL string
	Stub    bool
}

type Download struct {
	File   File
	Reader io.ReadCloser
}

type ExportFormat struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	Codecs     []string `json:"codecs"`
	SoftTitles bool     `json:"softTitles"`
	Chapters   bool     `json:"chapters"`
	Player     bool     `json:"player"`
	Password   string   `json:"password"`
	SingleFile string   `json:"singleFile"`
	Entries    []string `json:"entries"`
}

type IDLabel struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
}

type ExportFont struct {
	ID    string `json:"id"`
	Sizes []int  `json:"sizes"`
}

type ExportLimits struct {
	MaxCameras       int `json:"maxCameras"`
	MaxPeriods       int `json:"maxPeriods"`
	MaxTotalSec      int `json:"maxTotalSec"`
	MaxFileMbDefault int `json:"maxFileMbDefault"`
	MaxFileMbMax     int `json:"maxFileMbMax"`
	MaxActivePerUser int `json:"maxActivePerUser"`
	KeepSec          int `json:"keepSec"`
	LinkTtlSec       int `json:"linkTtlSec"`
	BookmarkPadSec   int `json:"bookmarkPadSec"`
}

type ExportReference struct {
	Formats      []ExportFormat `json:"formats"`
	Compression  []IDLabel      `json:"compression"`
	Resolutions  []IDLabel      `json:"resolutions"`
	FPSDivisors  []int          `json:"fpsDivisors"`
	TitleFields  []string       `json:"titleFields"`
	Fonts        []ExportFont   `json:"fonts"`
	PrivacyModes []string       `json:"privacyModes"`
	Destinations []string       `json:"destinations"`
	Limits       ExportLimits   `json:"limits"`
}

// Reference — проверенный поднабор форматов ExportService и пределы окна.
func Reference() ExportReference {
	video := func(id string, _ []string, single string) ExportFormat {
		return ExportFormat{ID: id, Kind: "video", Codecs: []string{"source"}, Player: false, Password: "zip", SingleFile: single, Entries: []string{"archive"}}
	}
	mkv := video("mkv", nil, "tracks")
	mp4 := video("mp4", []string{"source", "h264"}, "none")
	avi := video("avi", []string{"source", "mpeg4", "mjpeg"}, "none")
	avi.SoftTitles = false
	frame := func(id, password string) ExportFormat {
		return ExportFormat{ID: id, Kind: "frame", Codecs: []string{"source"}, Password: password, SingleFile: "none", Entries: []string{"archive", "live"}}
	}
	return ExportReference{
		Formats:     []ExportFormat{mkv, mp4, avi, frame("jpg", "zip"), frame("pdf", "zip")},
		Compression: []IDLabel{{ID: "default", Label: "По умолчанию"}, {ID: "min", Label: "Минимальный уровень"}, {ID: "low", Label: "Низкий уровень"}, {ID: "midlow", Label: "Средний/Низкий"}, {ID: "mid", Label: "Средний уровень"}, {ID: "midhigh", Label: "Средний/Высокий"}, {ID: "high", Label: "Высокий уровень"}, {ID: "max", Label: "Максимальный уровень"}},
		Resolutions: []IDLabel{{ID: "source", Label: "Оригинальное"}, {ID: "320x240", Label: "320×240 (4:3 240p)"}, {ID: "426x240", Label: "426×240 (16:9 240p)"}, {ID: "640x360", Label: "640×360 (16:9 360p)"}, {ID: "640x480", Label: "640×480 (4:3 480p)"}, {ID: "854x480", Label: "854×480 (16:9 480p)"}, {ID: "1024x768", Label: "1024×768 (4:3 XGA)"}, {ID: "1280x720", Label: "1280×720 (HD 720p)"}, {ID: "1920x1080", Label: "1920x1080 (Full HD 1080p)"}, {ID: "2560x1440", Label: "2560x1440 (2K QHD 1440p)"}, {ID: "3840x2160", Label: "3840x2160 (4K UHD 2160p)"}},
		FPSDivisors: []int{1, 2, 4, 8}, TitleFields: []string{"dateTime", "shortName", "cameraName", "coordinates", "user", "bookmark"},
		Fonts: []ExportFont{{ID: "Inter", Sizes: []int{12, 16, 20, 24}}}, PrivacyModes: []string{"none", "hide", "invert"}, Destinations: []string{"download"},
		Limits: ExportLimits{MaxCameras: 16, MaxPeriods: 32, MaxTotalSec: 86400, MaxFileMbDefault: 4000, MaxFileMbMax: 4000, MaxActivePerUser: 4, KeepSec: 86400, LinkTtlSec: 120, BookmarkPadSec: 30},
	}
}
