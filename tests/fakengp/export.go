package fakengp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	mmexport "configurator-backend/gen/ngp/axxonsoft/bl/mmexport"
)

const defaultExportDelay = 3 * time.Second

type exportSession struct {
	id            string
	options       *mmexport.Options
	created       time.Time
	delay         time.Duration
	fail          bool
	noRecording   bool
	stopRequested bool
	files         map[string][]byte
}

// StartSession создаёт сессию в памяти текущего узла.
// NGP: ../ngp.axxon/BL/NativeBL/ExportService.cpp:772-790 — полный id содержит узел;
// стенд: docs/dev-notes/работа/stand_p21_export.out.txt:22-24.
func (s *Server) StartSession(ctx context.Context, req *mmexport.StartSessionRequest) (*mmexport.StartSessionResponse, error) {
	if _, ok := s.callerUser(ctx); !ok {
		return nil, status.Error(codes.Unauthenticated, "invalid auth token")
	}
	if req.GetSessionOptions() == nil || exportFormat(req.GetSessionOptions()) == "" {
		return nil, status.Error(codes.InvalidArgument, "export format is not specified")
	}
	s.control.mu.Lock()
	delay := s.control.exportDelay
	fail := s.control.exportFail
	noRecording := s.control.exportNoRecording
	s.control.exportFail = false
	s.control.mu.Unlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	// UNVERIFIED: stand.exportFail задаёт камеру и код; ветка unreachable воспроизводится отказом StartSession.
	if code := s.exportFailureLocked(req.GetSessionOptions()); code != "" {
		if code == "unreachable" {
			return nil, status.Error(codes.Unavailable, "export source unavailable")
		}
		return nil, status.Error(codes.Internal, "export source failed")
	}
	if s.exports == nil {
		s.exports = map[string]*exportSession{}
	}
	id := "hosts/" + s.currentNodeLocked() + "/" + newPrivacyMaskUUID()
	s.exports[id] = &exportSession{
		id: id, options: proto.Clone(req.GetSessionOptions()).(*mmexport.Options), created: s.opts.Now(),
		delay: delay, fail: fail, noRecording: noRecording, files: map[string][]byte{},
	}
	return &mmexport.StartSessionResponse{StartedSessionId: id}, nil
}

func exportFormat(options *mmexport.Options) string {
	switch output := options.GetOutputType().(type) {
	case *mmexport.Options_Stream:
		return output.Stream.GetFormat().String()
	case *mmexport.Options_Snapshot:
		return output.Snapshot.GetFormat().String()
	default:
		return ""
	}
}

func (s *Server) exportFailureLocked(options *mmexport.Options) string {
	if s.store == nil {
		return ""
	}
	for _, source := range options.GetArchive().GetSources() {
		if code := s.store.Stand.ExportFail[source.GetOrigin()]; code != "" {
			return code
		}
	}
	for _, source := range options.GetLive().GetSources() {
		if code := s.store.Stand.ExportFail[source.GetOrigin()]; code != "" {
			return code
		}
	}
	return ""
}

// GetSessionState отдаёт текущий снимок; обращение продлевает жизнь сессии у NGP, срок TTL здесь не моделируется.
func (s *Server) GetSessionState(ctx context.Context, req *mmexport.GetSessionStateRequest) (*mmexport.GetSessionStateResponse, error) {
	s.mu.Lock()
	_, local := s.exports[req.GetSessionId()]
	if local {
		state := s.exportStateLocked(req.GetSessionId())
		s.mu.Unlock()
		return &mmexport.GetSessionStateResponse{SessionState: state}, nil
	}
	s.mu.Unlock()
	peer, client := s.exportPeer()
	if peer == "" {
		return nil, exportSessionNotFound()
	}
	resp := &mmexport.GetSessionStateResponse{}
	if err := forwardExportUnary(ctx, client, peer+"/control/internal/export-state", req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// StopSession не меняет состояние синхронно: на стенде и ответ, и следующий опрос остались S_RUNNING
// (docs/dev-notes/работа/stand_p21_export.out.txt:349-359).
// UNVERIFIED: после наступления обычного срока подделка завершает остановленную сессию как непрерванную;
// стенд проверял только немедленное состояние.
func (s *Server) StopSession(ctx context.Context, req *mmexport.StopSessionRequest) (*mmexport.StopSessionResponse, error) {
	s.mu.Lock()
	session, local := s.exports[req.GetSessionId()]
	if local {
		session.stopRequested = true
		state := s.exportStateLocked(req.GetSessionId())
		s.mu.Unlock()
		return &mmexport.StopSessionResponse{SessionState: state}, nil
	}
	s.mu.Unlock()
	peer, client := s.exportPeer()
	if peer == "" {
		return nil, exportSessionNotFound()
	}
	resp := &mmexport.StopSessionResponse{}
	if err := forwardExportUnary(ctx, client, peer+"/control/internal/export-stop", req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// DestroySession удаляет запись и все байты файлов.
// NGP: ../ngp.axxon/BL/NativeBL/ExportService.cpp:1999-2023, :1077-1092;
// стенд: docs/dev-notes/работа/stand_p21_export.out.txt:361-367.
func (s *Server) DestroySession(ctx context.Context, req *mmexport.DestroySessionRequest) (*mmexport.DestroySessionResponse, error) {
	s.mu.Lock()
	_, local := s.exports[req.GetSessionId()]
	if local {
		delete(s.exports, req.GetSessionId())
		s.mu.Unlock()
		return &mmexport.DestroySessionResponse{}, nil
	}
	s.mu.Unlock()
	peer, client := s.exportPeer()
	if peer == "" {
		return nil, exportSessionNotFound()
	}
	resp := &mmexport.DestroySessionResponse{}
	if err := forwardExportUnary(ctx, client, peer+"/control/internal/export-destroy", req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func exportSessionNotFound() error {
	return status.Error(codes.NotFound, "There is no session with provided ID")
}

// exportStateLocked вызывается под s.mu. Завершение вычисляется по Options.Now, без фонового таймера.
func (s *Server) exportStateLocked(id string) *mmexport.State {
	session := s.exports[id]
	if session == nil {
		return nil
	}
	if s.opts.Now().Before(session.created.Add(session.delay)) {
		// Начало до первого кадра — значение из проб всех форматов, например stand_p21_export.out.txt:26-41.
		return &mmexport.State{State: mmexport.EState_S_RUNNING, LastFrameTimestamp: "14000101T000000", Result: &mmexport.Result{}}
	}
	if session.fail || session.noRecording && session.options.GetArchive() != nil {
		// Пустой архивный интервал — S_COMPLETED без файлов и без ошибки (stand_p21_export.out.txt:319-342).
		return &mmexport.State{State: mmexport.EState_S_COMPLETED, Result: &mmexport.Result{}}
	}
	if len(session.files) == 0 {
		s.finishExportLocked(session)
	}
	files := make([]*mmexport.Result_File, 0, len(session.files))
	paths := make([]string, 0, len(session.files))
	for path := range session.files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		files = append(files, exportFileInfo(session, path, len(session.files[path])))
	}
	last := exportEndTimestamp(session)
	return &mmexport.State{
		State: mmexport.EState_S_COMPLETED, LastFrameTimestamp: last,
		Result: &mmexport.Result{Files: files, Succeeded: true},
	}
}

func exportEndTimestamp(session *exportSession) string {
	if archive := session.options.GetArchive(); archive != nil {
		if archive.GetEndTimestamp() != "" {
			return archive.GetEndTimestamp()
		}
		if archive.GetStartTimestamp() != "" {
			return archive.GetStartTimestamp()
		}
	}
	return session.created.Add(session.delay).UTC().Format("20060102T150405.000")
}

func exportFileInfo(session *exportSession, path string, size int) *mmexport.Result_File {
	mime := "application/octet-stream"
	switch {
	case strings.HasSuffix(path, ".mkv"):
		mime = "video/x-matroska"
	case strings.HasSuffix(path, ".avi"):
		mime = "video/x-msvideo"
	case strings.HasSuffix(path, ".srt"):
		mime = "application/x-srt"
	case strings.HasSuffix(path, ".exe"):
		mime = "application/exe"
	case strings.HasSuffix(path, ".mp4"):
		mime = "video/mp4"
	case strings.HasSuffix(path, ".jpg"):
		mime = "image/jpeg"
	case strings.HasSuffix(path, ".pdf"):
		mime = "application/pdf"
	}
	minTimestamp, maxTimestamp := exportEndTimestamp(session), exportEndTimestamp(session)
	if archive := session.options.GetArchive(); archive != nil {
		minTimestamp = archive.GetStartTimestamp()
	}
	if strings.HasSuffix(path, ".srt") {
		// Стенд AVI: stand_p21_export.out.txt:75-79.
		minTimestamp, maxTimestamp = "14000101T000000", "14000101T000000.125000"
	}
	return &mmexport.Result_File{
		Path: path, Size: uint64(size), MinTimestamp: minTimestamp, MaxTimestamp: maxTimestamp,
		MimeType: mime, Timezone: 300,
	}
}

func (s *Server) finishExportLocked(session *exportSession) {
	format := exportFormat(session.options)
	extension, mimeMagic := exportExtensionAndMagic(format)
	parts := 1
	sources := 0
	discrete := false
	if archive := session.options.GetArchive(); archive != nil {
		sources = len(archive.GetSources())
		discrete = archive.GetDiscrete()
	} else if live := session.options.GetLive(); live != nil {
		sources = len(live.GetSources())
		discrete = live.GetDiscrete()
	}
	if discrete && sources > 1 {
		parts = sources
	}
	for part := 0; part < parts; part++ {
		path := "file" + extension
		if part > 0 {
			// UNVERIFIED: стенд проверял объединённый file.<ext>; имена второго discrete-контейнера выбраны для различения.
			path = fmt.Sprintf("file-%d%s", part+1, extension)
		}
		size := 256*1024 + 17 + part
		content := bytes.Repeat([]byte{byte('a' + part)}, size)
		copy(content, mimeMagic)
		session.files[path] = content
		if format == mmexport.StreamType_AVI.String() {
			// AVI дополнительно отдаёт SRT (stand_p21_export.out.txt:75-83).
			subtitle := fmt.Sprintf("1\n00:00:00,000 --> 00:00:01,000\nfake export part %d\n", part+1)
			subtitlePath := "file [1.DeviceIpint].srt"
			if part > 0 {
				subtitlePath = fmt.Sprintf("file-%d [1.DeviceIpint].srt", part+1)
			}
			session.files[subtitlePath] = []byte(subtitle)
		}
	}
}

func exportExtensionAndMagic(format string) (string, []byte) {
	switch format {
	case mmexport.StreamType_MKV.String():
		return ".mkv", []byte{0x1a, 0x45, 0xdf, 0xa3}
	case mmexport.StreamType_AVI.String():
		return ".avi", []byte("RIFF")
	case mmexport.StreamType_EXE.String():
		return ".exe", []byte{0x4d, 0x5a}
	case mmexport.StreamType_MP4.String():
		return ".mp4", []byte{0x00, 0x00, 0x00, 0x20, 'f', 't', 'y', 'p'}
	case mmexport.SnapshotType_JPEG.String():
		return ".jpg", []byte{0xff, 0xd8, 0xff}
	case mmexport.SnapshotType_PDF.String():
		return ".pdf", []byte("%PDF-1.3\n")
	default:
		return ".bin", []byte("NGP")
	}
}

// ListSessions повторяет BroadcastSearch: каждый узел пишет свою страницу с пустым next_page_token,
// а продолжение приходит последним пакетом без сессий. Пустой ответ не порождает пакетов.
// NGP: ../ngp.axxon/BL/NativeBL/BroadcastSearch.h:80-81, :131-151;
// fanout выгрузок — ../ngp.axxon/BL/NativeBL/ExportService.cpp:1750-1762.
func (s *Server) ListSessions(req *mmexport.ListSessionsRequest, stream grpc.ServerStreamingServer[mmexport.ListSessionsResponse]) error {
	if req.GetPageSize() < 0 {
		return status.Error(codes.InvalidArgument, "negative page size")
	}
	groups := [][]*mmexport.ListSessionsResponse_SessionInfo{s.listLocalExportSessions()}
	peer, client := s.exportPeer()
	if peer != "" {
		resp, err := requestExportList(stream.Context(), client, peer+"/control/internal/export-list")
		if err != nil {
			return err
		}
		groups = append(groups, resp)
	}
	offsets := make([]int, len(groups))
	if req.GetPageToken() != "" {
		parts := strings.Split(req.GetPageToken(), "/")
		if len(parts) != len(groups) {
			return status.Error(codes.InvalidArgument, "invalid page token")
		}
		for i, part := range parts {
			offset, err := strconv.Atoi(part)
			if err != nil || offset < 0 || offset > len(groups[i]) {
				return status.Error(codes.InvalidArgument, "invalid page token")
			}
			offsets[i] = offset
		}
	}
	pageSize := int(req.GetPageSize())
	if pageSize == 0 {
		pageSize = 100
	}
	nextOffsets := append([]int(nil), offsets...)
	for i, items := range groups {
		if offsets[i] == len(items) {
			continue
		}
		end := min(len(items), offsets[i]+pageSize)
		// Токен узла удаляется из его полезной страницы (BroadcastSearch.h:135-139).
		if err := stream.Send(&mmexport.ListSessionsResponse{Sessions: items[offsets[i]:end]}); err != nil {
			return err
		}
		nextOffsets[i] = end
	}
	more := false
	for i, items := range groups {
		more = more || nextOffsets[i] < len(items)
	}
	if !more {
		return nil
	}
	parts := make([]string, len(nextOffsets))
	for i, offset := range nextOffsets {
		parts[i] = strconv.Itoa(offset)
	}
	// UNVERIFIED: позиции узлов кодируются как localOffset/peerOffset; у NGP это opaque node2tagList.
	return stream.Send(&mmexport.ListSessionsResponse{NextPageToken: strings.Join(parts, "/")})
}

func (s *Server) listLocalExportSessions() []*mmexport.ListSessionsResponse_SessionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.exports))
	for id := range s.exports {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]*mmexport.ListSessionsResponse_SessionInfo, 0, len(ids))
	for _, id := range ids {
		out = append(out, &mmexport.ListSessionsResponse_SessionInfo{
			Session: &mmexport.Session{Id: id, Options: proto.Clone(s.exports[id].options).(*mmexport.Options)},
			State:   s.exportStateLocked(id),
		})
	}
	return out
}

func requestExportList(ctx context.Context, client *http.Client, endpoint string) ([]*mmexport.ListSessionsResponse_SessionInfo, error) {
	resp := &mmexport.ListSessionsResponse{}
	if err := forwardExportUnary(ctx, client, endpoint, &mmexport.ListSessionsRequest{}, resp); err != nil {
		return nil, err
	}
	return resp.GetSessions(), nil
}

// DownloadFile отдаёт куски запрошенного размера, не собирая ответ в один protobuf.
// NGP: ../ngp.axxon/BL/NativeBL/ExportService.cpp:2026-2093.
func (s *Server) DownloadFile(req *mmexport.DownloadFileRequest, stream grpc.ServerStreamingServer[mmexport.FileChunk]) error {
	s.mu.Lock()
	_, local := s.exports[req.GetSessionId()]
	s.mu.Unlock()
	if local {
		return s.downloadLocalExport(stream.Context(), req, stream.Send)
	}
	peer, client := s.exportPeer()
	if peer == "" {
		return exportSessionNotFound()
	}
	return forwardExportDownload(stream.Context(), client, peer+"/control/internal/export-download", req, stream.Send)
}

func (s *Server) downloadLocalExport(ctx context.Context, req *mmexport.DownloadFileRequest, send func(*mmexport.FileChunk) error) error {
	s.mu.Lock()
	if s.exports[req.GetSessionId()] == nil {
		s.mu.Unlock()
		return exportSessionNotFound()
	}
	s.exportStateLocked(req.GetSessionId())
	data, ok := s.exports[req.GetSessionId()].files[req.GetFilePath()]
	s.mu.Unlock()
	if !ok {
		return status.Error(codes.InvalidArgument, "invalid file path")
	}
	chunkSize := req.GetChunkSizeKb() * 1024
	if chunkSize == 0 {
		chunkSize = 32 * 1024
	}
	if chunkSize > 4*1024*1024 || req.GetStartFromChunkIndex() > uint64(len(data))/chunkSize {
		return status.Error(codes.InvalidArgument, "invalid chunk size or index")
	}
	offset := req.GetStartFromChunkIndex() * chunkSize
	for index := req.GetStartFromChunkIndex(); offset < uint64(len(data)); index++ {
		if err := ctx.Err(); err != nil {
			return status.FromContextError(err).Err()
		}
		end := min(uint64(len(data)), offset+chunkSize)
		if err := send(&mmexport.FileChunk{Index: index, Data: data[offset:end]}); err != nil {
			return err
		}
		offset = end
	}
	return nil
}

func (s *Server) exportPeer() (string, *http.Client) {
	s.replica.mu.Lock()
	defer s.replica.mu.Unlock()
	return s.replica.peer, s.replica.client
}

func forwardExportUnary(ctx context.Context, client *http.Client, endpoint string, req, resp proto.Message) error {
	raw, err := protojson.Marshal(req)
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpResp, err := client.Do(httpReq)
	if err != nil {
		return status.Error(codes.Unavailable, err.Error())
	}
	defer httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		return exportHTTPError(httpResp.StatusCode)
	}
	raw, err = io.ReadAll(io.LimitReader(httpResp.Body, 16<<20))
	if err != nil {
		return status.Error(codes.Unavailable, err.Error())
	}
	if err := protojson.Unmarshal(raw, resp); err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	return nil
}

func exportHTTPError(code int) error {
	switch code {
	case http.StatusNotFound:
		return exportSessionNotFound()
	case http.StatusBadRequest:
		return status.Error(codes.InvalidArgument, "remote export rejected request")
	default:
		return status.Errorf(codes.Unavailable, "remote export returned HTTP %d", code)
	}
}

func forwardExportDownload(ctx context.Context, client *http.Client, endpoint string, req *mmexport.DownloadFileRequest, send func(*mmexport.FileChunk) error) error {
	raw, err := protojson.Marshal(req)
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpResp, err := client.Do(httpReq)
	if err != nil {
		return status.Error(codes.Unavailable, err.Error())
	}
	defer httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		return exportHTTPError(httpResp.StatusCode)
	}
	decoder := json.NewDecoder(httpResp.Body)
	for {
		chunk := &mmexport.FileChunk{}
		if err := decoder.Decode(chunk); err == io.EOF {
			return nil
		} else if err != nil {
			return status.Error(codes.Unavailable, err.Error())
		}
		if err := send(chunk); err != nil {
			return err
		}
	}
}

func (s *Server) controlInternalExportState(w http.ResponseWriter, r *http.Request) {
	req := &mmexport.GetSessionStateRequest{}
	if !decodeReplicaRPC(w, r, req) {
		return
	}
	s.mu.Lock()
	state := s.exportStateLocked(req.GetSessionId())
	s.mu.Unlock()
	if state == nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	writeReplicaRPC(w, &mmexport.GetSessionStateResponse{SessionState: state})
}

func (s *Server) controlInternalExportStop(w http.ResponseWriter, r *http.Request) {
	req := &mmexport.StopSessionRequest{}
	if !decodeReplicaRPC(w, r, req) {
		return
	}
	s.mu.Lock()
	session := s.exports[req.GetSessionId()]
	if session != nil {
		session.stopRequested = true
	}
	state := s.exportStateLocked(req.GetSessionId())
	s.mu.Unlock()
	if state == nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	writeReplicaRPC(w, &mmexport.StopSessionResponse{SessionState: state})
}

func (s *Server) controlInternalExportDestroy(w http.ResponseWriter, r *http.Request) {
	req := &mmexport.DestroySessionRequest{}
	if !decodeReplicaRPC(w, r, req) {
		return
	}
	s.mu.Lock()
	_, ok := s.exports[req.GetSessionId()]
	delete(s.exports, req.GetSessionId())
	s.mu.Unlock()
	if !ok {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	writeReplicaRPC(w, &mmexport.DestroySessionResponse{})
}

func (s *Server) controlInternalExportList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeReplicaRPC(w, &mmexport.ListSessionsResponse{Sessions: s.listLocalExportSessions()})
}

func (s *Server) controlInternalExportDownload(w http.ResponseWriter, r *http.Request) {
	req := &mmexport.DownloadFileRequest{}
	if !decodeReplicaRPC(w, r, req) {
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	encoder := json.NewEncoder(w)
	if err := s.downloadLocalExport(r.Context(), req, func(chunk *mmexport.FileChunk) error {
		return encoder.Encode(chunk)
	}); err != nil {
		if code := status.Code(err); code == codes.NotFound {
			http.Error(w, "session not found", http.StatusNotFound)
		} else {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
	}
}
