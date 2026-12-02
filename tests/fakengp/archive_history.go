package fakengp

import (
	"context"
	"math"
	"sort"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
)

type archiveHistoryInterval struct {
	begin int64
	end   int64
}

// resolveHistorySourceLocked разрешает только StorageSource известной привязки, реплики или встроенного архива.
// Стенд: docs/dev-notes/стенд-2.1-пробы.md:53-55.
func (s *Server) resolveHistorySourceLocked(accessPoint string) (bool, error) {
	for _, binding := range s.store.Bindings {
		if bindingSourceAccessPoint(binding) == accessPoint {
			return true, nil
		}
	}
	for _, replication := range s.store.Replications {
		if replication.BackupSource == accessPoint {
			return true, nil
		}
	}
	for _, embedded := range s.store.EmbeddedStorages {
		if originSourceAccessPoint(embedded.AccessPoint) == accessPoint {
			if !enabled(embedded.Props) {
				return false, status.Error(codes.Unavailable, "Can't resolve reference")
			}
			return true, nil
		}
	}
	for _, camera := range s.store.Cameras {
		if camera.VideoAP == accessPoint {
			return false, status.Error(codes.Internal, "BAD_OPERATION")
		}
	}
	return false, status.Error(codes.Unavailable, "Can't resolve reference")
}

func historyTime(ms int64) time.Time {
	seconds := ms / 1000
	nanoseconds := (ms % 1000) * int64(time.Millisecond)
	return time.Unix(-2208988800+seconds, nanoseconds).UTC()
}

func historyMilliseconds(value time.Time) int64 {
	return value.UnixMilli() + 2208988800000
}

func exportHistoryGrid(now time.Time, oldest int64) []archiveHistoryInterval {
	base := now.UTC().Truncate(4 * time.Hour)
	intervals := make([]archiveHistoryInterval, 0, 42)
	for i := 0; i < 1000; i++ {
		start := base.Add(-time.Duration(i) * 4 * time.Hour)
		end := start.Add(3 * time.Hour)
		if i == 0 {
			end = now.UTC().Truncate(time.Minute)
			if end.Before(start.Add(time.Minute)) {
				end = start.Add(time.Minute)
			}
		}
		beginMS, endMS := historyMilliseconds(start), historyMilliseconds(end)
		if beginMS < oldest {
			if endMS <= oldest {
				break
			}
			beginMS = oldest
		}
		if endMS > beginMS {
			intervals = append(intervals, archiveHistoryInterval{begin: beginMS, end: endMS})
		}
		if beginMS == oldest {
			break
		}
	}
	return intervals
}

func historyOverlaps(interval archiveHistoryInterval, begin, end int64) bool {
	return interval.end >= begin && interval.begin <= end
}

// historyLocked читает интервалы источника. Записи не обрезаются по окну; обратные границы меняются местами.
// Стенд: docs/dev-notes/стенд-2.1-пробы.md:48-57.
func (s *Server) historyLocked(req *archivepb.GetHistory2Request) (*archivepb.GetHistory2Response, error) {
	if _, err := s.resolveHistorySourceLocked(req.GetAccessPoint()); err != nil {
		return nil, err
	}
	s.refreshBackupsLocked()
	if s.historyTryLater[req.GetAccessPoint()] {
		return &archivepb.GetHistory2Response{Result: archivepb.GetHistory2Response_TRY_LATER}, nil
	}
	if until, ok := s.historyReadyAt[req.GetAccessPoint()]; ok {
		if time.Now().Before(until) {
			return &archivepb.GetHistory2Response{Result: archivepb.GetHistory2Response_TRY_LATER}, nil
		}
		delete(s.historyReadyAt, req.GetAccessPoint())
	}
	begin, end := req.GetBeginTime(), req.GetEndTime()
	if begin > end {
		begin, end = end, begin
	}
	configured, exists := s.historyIntervals[req.GetAccessPoint()]
	if !exists {
		for _, binding := range s.store.Bindings {
			if bindingSourceAccessPoint(binding) != req.GetAccessPoint() {
				continue
			}
			historyBegin, seeded := s.store.HistoryBegin[req.GetAccessPoint()]
			if !seeded {
				// UNVERIFIED: время начала записи набора не сохранено; запись начинается вчера в полночь UTC —
				// начало постоянно в течение суток, поэтому spanId не меняется между запросами.
				historyBegin = historyMilliseconds(s.opts.Now().UTC().Truncate(24 * time.Hour).Add(-24 * time.Hour))
			}
			switch {
			case boolValue("constant_recording", binding.Props["constant_recording"]):
				if seeded {
					// UNVERIFIED: набор повторяет сетку consolem camSpans: 3 часа записи и часовая дыра.
					configured = exportHistoryGrid(s.opts.Now(), historyBegin)
				} else {
					// Новая привязка без сохранённого начала пишется только со вчерашних суток.
					configured = []archiveHistoryInterval{{begin: historyBegin, end: math.MaxInt64}}
				}
			case seeded:
				configured = []archiveHistoryInterval{{begin: historyBegin, end: historyMilliseconds(time.Now())}}
			}
			break
		}
	}
	intervals := append([]archiveHistoryInterval(nil), configured...)
	sort.Slice(intervals, func(i, j int) bool {
		if intervals[i].begin == intervals[j].begin {
			return intervals[i].end < intervals[j].end
		}
		return intervals[i].begin < intervals[j].begin
	})
	var selected []archiveHistoryInterval
	for _, interval := range intervals {
		if !historyOverlaps(interval, begin, end) {
			continue
		}
		if len(selected) > 0 {
			last := &selected[len(selected)-1]
			gap := interval.begin - last.end
			if gap >= 0 && uint64(gap) < req.GetMinGapMs() {
				last.end = max(last.end, interval.end)
				continue
			}
		}
		selected = append(selected, interval)
	}
	result := archivepb.GetHistory2Response_FULL
	if req.GetMaxCount() > 0 && len(selected) > int(req.GetMaxCount()) {
		selected = selected[:req.GetMaxCount()]
		result = archivepb.GetHistory2Response_PARTIAL
	}
	resp := &archivepb.GetHistory2Response{Result: result}
	for _, interval := range selected {
		resp.Intervals = append(resp.Intervals, &archivepb.GetHistory2Response_Interval{BeginTime: interval.begin, EndTime: interval.end})
	}
	return resp, nil
}

// GetHistory2 — унарная история StorageSource.
// NGP: ../ngp.axxon/BL/NativeBL/ArchiveSupport.cpp:536-617.
func (s *Server) GetHistory2(_ context.Context, req *archivepb.GetHistory2Request) (*archivepb.GetHistory2Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.historyLocked(req)
}

// GetHistoryStream на неразрешимой точке молчит до отмены или срока вызова.
// Стенд: docs/dev-notes/стенд-2.1-пробы.md:54; NGP: ../ngp.axxon/BL/NativeBL/ArchiveSupport.cpp:619-708.
func (s *Server) GetHistoryStream(req *archivepb.GetHistory2Request, stream archivepb.ArchiveService_GetHistoryStreamServer) error {
	s.mu.Lock()
	_, resolveErr := s.resolveHistorySourceLocked(req.GetAccessPoint())
	s.mu.Unlock()
	if status.Code(resolveErr) == codes.Unavailable {
		<-stream.Context().Done()
		return stream.Context().Err()
	}
	if resolveErr != nil {
		return resolveErr
	}
	s.mu.Lock()
	resp, err := s.historyLocked(req)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	result := &archivepb.GetHistoryResponse{}
	for _, interval := range resp.GetIntervals() {
		result.Intervals = append(result.Intervals, &archivepb.GetHistoryResponse_Interval{BeginTime: interval.GetBeginTime(), EndTime: interval.GetEndTime()})
	}
	return stream.Send(result)
}

// GetCalendar возвращает полночи UTC в миллисекундах от 1900-01-01.
// Стенд: docs/dev-notes/стенд-2.1-пробы.md:52; NGP: ../ngp.axxon/BL/NativeBL/ArchiveSupport.cpp:710-778.
func (s *Server) GetCalendar(_ context.Context, req *archivepb.GetCalendarRequest) (*archivepb.GetCalendarResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	history, err := s.historyLocked(&archivepb.GetHistory2Request{AccessPoint: req.GetAccessPoint(), BeginTime: req.GetBeginTime(), EndTime: req.GetEndTime()})
	if err != nil {
		return nil, err
	}
	if history.GetResult() == archivepb.GetHistory2Response_TRY_LATER {
		return &archivepb.GetCalendarResponse{}, nil
	}
	begin, end := req.GetBeginTime(), req.GetEndTime()
	if begin > end {
		begin, end = end, begin
	}
	days := map[int64]bool{}
	for _, interval := range history.GetIntervals() {
		from := max(begin, interval.GetBeginTime())
		to := min(end, interval.GetEndTime())
		day := historyTime(from).Truncate(24 * time.Hour)
		last := historyTime(to)
		for !day.After(last) {
			days[historyMilliseconds(day)] = true
			day = day.AddDate(0, 0, 1)
		}
	}
	result := &archivepb.GetCalendarResponse{Days: make([]int64, 0, len(days))}
	for day := range days {
		result.Days = append(result.Days, day)
	}
	sort.Slice(result.Days, func(i, j int) bool { return result.Days[i] < result.Days[j] })
	return result, nil
}
