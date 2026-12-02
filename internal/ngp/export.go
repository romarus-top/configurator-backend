package ngp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	mmexport "configurator-backend/gen/ngp/axxonsoft/bl/mmexport"
	primitive "configurator-backend/gen/ngp/axxonsoft/bl/primitive"
)

// ExportSource — видеоканал и необязательный список хранилищ для выгрузки.
type ExportSource struct {
	AccessPoint string
	Storages    []string
}

// ExportInterval — архивный отрезок в UTC или с локальной зоной; на проводе время всегда UTC.
type ExportInterval struct {
	From time.Time
	To   time.Time
}

// ExportStartOptions — поддерживаемый адаптером поднабор ExportService.Options.
type ExportStartOptions struct {
	Sources   []ExportSource
	Intervals []ExportInterval
	Format    string
	Passcode  string
	Live      bool
	Discrete  bool
}

// ExportFile — файл результата NGP. Path передаётся обратно в ExportDownload.
type ExportFile struct {
	Path         string
	Size         uint64
	MinTimestamp time.Time
	MaxTimestamp time.Time
	MIMEType     string
}

// ExportState — снимок State. Отдельного процента и частей в RPC нет: ход определяется LastFrameTimestamp,
// а источники доступны в ExportList (proto/ngp/axxonsoft/bl/mmexport/ExportService.proto:22-50).
type ExportState struct {
	State              string
	LastFrameTimestamp time.Time
	Succeeded          bool
	Files              []ExportFile
}

// ExportSession — элемент доменного списка сессий.
type ExportSession struct {
	ID      string
	Options ExportStartOptions
	State   ExportState
}

// ExportStart создаёт сессию. Полный id сохраняет узел-владельца hosts/<узел>/<uuid>;
// последующие RPC передают его NativeBL, который сам пересылает вызов владельцу
// (../ngp.axxon/BL/NativeBL/ExportService.cpp:772-790, :1770-1813).
func (c *Conn) ExportStart(ctx context.Context, opts ExportStartOptions) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", notSentError{err}
	}
	request, err := makeExportStartRequest(opts)
	if err != nil {
		return "", err
	}
	resp, err := mmexport.NewExportServiceClient(c.cc).StartSession(ctx, request)
	if err != nil {
		// Отказ или обрыв после начала RPC — неизвестный исход записи, ErrNotSent не добавляем.
		return "", err
	}
	return resp.GetStartedSessionId(), nil
}

func makeExportStartRequest(opts ExportStartOptions) (*mmexport.StartSessionRequest, error) {
	options := &mmexport.Options{}
	switch strings.ToUpper(opts.Format) {
	case "MKV", "AVI", "EXE", "MP4":
		format := mmexport.StreamType_EFormat(mmexport.StreamType_EFormat_value[strings.ToUpper(opts.Format)])
		stream := &mmexport.StreamType{Format: format}
		if opts.Passcode != "" {
			stream.Settings = []*mmexport.StreamSetting{{Setting: &mmexport.StreamSetting_Password{Password: opts.Passcode}}}
		}
		options.OutputType = &mmexport.Options_Stream{Stream: stream}
	case "JPEG", "PDF":
		format := mmexport.SnapshotType_EFormat(mmexport.SnapshotType_EFormat_value[strings.ToUpper(opts.Format)])
		options.OutputType = &mmexport.Options_Snapshot{Snapshot: &mmexport.SnapshotType{Format: format}}
	default:
		return nil, fmt.Errorf("ngp: неподдерживаемый формат выгрузки %q", opts.Format)
	}
	if opts.Live {
		live := &mmexport.LiveMode{Discrete: opts.Discrete}
		for _, source := range opts.Sources {
			live.Sources = append(live.Sources, &mmexport.LiveMode_Source{Origin: source.AccessPoint})
		}
		options.Mode = &mmexport.Options_Live{Live: live}
		return &mmexport.StartSessionRequest{SessionOptions: options}, nil
	}
	archive := &mmexport.ArchiveMode{Discrete: opts.Discrete}
	for _, source := range opts.Sources {
		archive.Sources = append(archive.Sources, &mmexport.ArchiveMode_Source{
			Origin: source.AccessPoint, Storages: append([]string(nil), source.Storages...),
		})
	}
	if len(opts.Intervals) > 0 {
		begin, end := opts.Intervals[0].From, opts.Intervals[0].To
		for _, interval := range opts.Intervals {
			if begin.IsZero() || !interval.From.IsZero() && interval.From.Before(begin) {
				begin = interval.From
			}
			if interval.To.After(end) {
				end = interval.To
			}
			archive.TimelineMask = append(archive.TimelineMask, &primitive.TimeRange{
				BeginTime: formatNGPTimestamp(interval.From), EndTime: formatNGPTimestamp(interval.To),
			})
		}
		archive.StartTimestamp = formatNGPTimestamp(begin)
		archive.EndTimestamp = formatNGPTimestamp(end)
	}
	options.Mode = &mmexport.Options_Archive{Archive: archive}
	return &mmexport.StartSessionRequest{SessionOptions: options}, nil
}

func formatNGPTimestamp(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format("20060102T150405.000")
}

func parseNGPTimestamp(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	for _, layout := range []string{"20060102T150405.999999999", "20060102T150405", time.RFC3339Nano} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("ngp: неизвестная метка времени %q", value)
}

// ExportState читает состояние по полному id сессии. Отказ NGP возвращается без ToProblem.
func (c *Conn) ExportState(ctx context.Context, id string) (ExportState, error) {
	if err := ctx.Err(); err != nil {
		return ExportState{}, err
	}
	resp, err := mmexport.NewExportServiceClient(c.cc).GetSessionState(ctx, &mmexport.GetSessionStateRequest{SessionId: id})
	if err != nil {
		return ExportState{}, err
	}
	return exportStateFromProto(resp.GetSessionState())
}

// ExportStop просит остановить сессию; NGP может ещё некоторое время вернуть S_RUNNING.
func (c *Conn) ExportStop(ctx context.Context, id string) (ExportState, error) {
	if err := ctx.Err(); err != nil {
		return ExportState{}, notSentError{err}
	}
	resp, err := mmexport.NewExportServiceClient(c.cc).StopSession(ctx, &mmexport.StopSessionRequest{SessionId: id})
	if err != nil {
		return ExportState{}, err
	}
	return exportStateFromProto(resp.GetSessionState())
}

// ExportDestroy удаляет сессию и её файлы на узле-владельце.
func (c *Conn) ExportDestroy(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return notSentError{err}
	}
	_, err := mmexport.NewExportServiceClient(c.cc).DestroySession(ctx, &mmexport.DestroySessionRequest{SessionId: id})
	return err
}

// ExportList читает все страницы доменного списка. Пароль из Options намеренно не восстанавливается:
// повтор задания должен получить его заново (ADR-026).
func (c *Conn) ExportList(ctx context.Context) ([]ExportSession, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	client := mmexport.NewExportServiceClient(c.cc)
	var out []ExportSession
	token := ""
	for {
		stream, err := client.ListSessions(ctx, &mmexport.ListSessionsRequest{PageToken: token, PageSize: 100})
		if err != nil {
			return nil, err
		}
		nextToken := ""
		for {
			page, err := stream.Recv()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, err
			}
			for _, item := range page.GetSessions() {
				session, err := exportSessionFromProto(item)
				if err != nil {
					return nil, err
				}
				out = append(out, session)
			}
			if page.GetNextPageToken() != "" {
				nextToken = page.GetNextPageToken()
			}
		}
		// Полезные страницы узлов имеют пустой токен; продолжение приходит отдельным пакетом
		// перед EOF (../ngp.axxon/BL/NativeBL/BroadcastSearch.h:131-151).
		if nextToken == "" {
			return out, nil
		}
		if nextToken == token {
			return nil, errors.New("ngp: ListSessions повторил next_page_token")
		}
		token = nextToken
	}
}

func exportSessionFromProto(item *mmexport.ListSessionsResponse_SessionInfo) (ExportSession, error) {
	state, err := exportStateFromProto(item.GetState())
	if err != nil {
		return ExportSession{}, err
	}
	opts := ExportStartOptions{}
	options := item.GetSession().GetOptions()
	if live := options.GetLive(); live != nil {
		opts.Live = true
		opts.Discrete = live.GetDiscrete()
		for _, source := range live.GetSources() {
			opts.Sources = append(opts.Sources, ExportSource{AccessPoint: source.GetOrigin()})
		}
	}
	if archive := options.GetArchive(); archive != nil {
		opts.Discrete = archive.GetDiscrete()
		for _, source := range archive.GetSources() {
			opts.Sources = append(opts.Sources, ExportSource{AccessPoint: source.GetOrigin(), Storages: append([]string(nil), source.GetStorages()...)})
		}
		if len(archive.GetTimelineMask()) > 0 {
			for _, interval := range archive.GetTimelineMask() {
				from, err := parseNGPTimestamp(interval.GetBeginTime())
				if err != nil {
					return ExportSession{}, err
				}
				to, err := parseNGPTimestamp(interval.GetEndTime())
				if err != nil {
					return ExportSession{}, err
				}
				opts.Intervals = append(opts.Intervals, ExportInterval{From: from, To: to})
			}
		} else if archive.GetStartTimestamp() != "" || archive.GetEndTimestamp() != "" {
			from, err := parseNGPTimestamp(archive.GetStartTimestamp())
			if err != nil {
				return ExportSession{}, err
			}
			to, err := parseNGPTimestamp(archive.GetEndTimestamp())
			if err != nil {
				return ExportSession{}, err
			}
			opts.Intervals = []ExportInterval{{From: from, To: to}}
		}
	}
	if stream := options.GetStream(); stream != nil {
		opts.Format = stream.GetFormat().String()
	} else if snapshot := options.GetSnapshot(); snapshot != nil {
		opts.Format = snapshot.GetFormat().String()
	}
	return ExportSession{ID: item.GetSession().GetId(), Options: opts, State: state}, nil
}

func exportStateFromProto(state *mmexport.State) (ExportState, error) {
	last, err := parseNGPTimestamp(state.GetLastFrameTimestamp())
	if err != nil {
		return ExportState{}, err
	}
	out := ExportState{State: state.GetState().String(), LastFrameTimestamp: last, Succeeded: state.GetResult().GetSucceeded()}
	for _, file := range state.GetResult().GetFiles() {
		minTimestamp, err := parseNGPTimestamp(file.GetMinTimestamp())
		if err != nil {
			return ExportState{}, err
		}
		maxTimestamp, err := parseNGPTimestamp(file.GetMaxTimestamp())
		if err != nil {
			return ExportState{}, err
		}
		out.Files = append(out.Files, ExportFile{
			Path: file.GetPath(), Size: file.GetSize(), MinTimestamp: minTimestamp, MaxTimestamp: maxTimestamp, MIMEType: file.GetMimeType(),
		})
	}
	return out, nil
}

// ExportDownload проксирует поток DownloadFile кусками по 32 КиБ. Читатель хранит только текущий кусок,
// Close отменяет RPC. Полный id с узлом-владельцем передаётся без разбора и подмены.
func (c *Conn) ExportDownload(ctx context.Context, id, file string) (io.ReadCloser, error) {
	return c.exportDownload(ctx, id, file, 0, 0)
}

// ExportDownloadRange начинает с ближайшего куска перед offset и пропускает только остаток куска.
// Индекс куска соответствует DownloadFile.start_from_chunk_index (ExportService.cpp:2026-2093).
func (c *Conn) ExportDownloadRange(ctx context.Context, id, file string, offset int64) (io.ReadCloser, error) {
	if offset < 0 {
		return nil, errors.New("ngp: отрицательное смещение выгрузки")
	}
	const chunk = int64(32 * 1024)
	return c.exportDownload(ctx, id, file, offset/chunk, offset%chunk)
}

func (c *Conn) exportDownload(ctx context.Context, id, file string, chunkIndex int64, skip int64) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	stream, err := mmexport.NewExportServiceClient(c.cc).DownloadFile(ctx, &mmexport.DownloadFileRequest{
		SessionId: id, FilePath: file, ChunkSizeKb: 32, StartFromChunkIndex: uint64(chunkIndex),
	})
	if err != nil {
		cancel()
		return nil, err
	}
	return &exportDownloadReader{stream: stream, cancel: cancel, skip: skip}, nil
}

type exportDownloadReader struct {
	stream grpcServerStream[mmexport.FileChunk]
	cancel context.CancelFunc
	once   sync.Once
	chunk  []byte
	skip   int64
}

type grpcServerStream[T any] interface {
	Recv() (*T, error)
}

func (r *exportDownloadReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for len(r.chunk) == 0 {
		chunk, err := r.stream.Recv()
		if err != nil {
			return 0, err
		}
		r.chunk = chunk.GetData()
	}
	if r.skip > 0 {
		n := min(r.skip, int64(len(r.chunk)))
		r.chunk = r.chunk[n:]
		r.skip -= n
		return r.Read(p)
	}
	n := copy(p, r.chunk)
	r.chunk = r.chunk[n:]
	return n, nil
}

func (r *exportDownloadReader) Close() error {
	r.once.Do(r.cancel)
	return nil
}
