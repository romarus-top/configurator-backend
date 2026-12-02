package archfetch

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"configurator-backend/internal/ngp"
)

var ErrHistoryUnavailable = errors.New("история архива временно недоступна")

func (s *Service) orderEdge(ctx context.Context, primary ngp.ArchiveContext, from, to time.Time) (*int, error) {
	zero := 0
	if len(primary.Sources) == 0 {
		return &zero, nil
	}
	replications, err := s.ngp.Replications(ctx, primary.CameraRef)
	if err != nil {
		return nil, err
	}
	for _, replication := range replications {
		// Точка обычного архива — …/MultimediaStorage.<цвет>/MultimediaStorage, встроенного — <устройство>/MultimediaStorage.N
		// (docs/dev-notes/стенд-2.1-пробы.md:71, :83).
		if replication.StorageUID != primary.StorageUID || replication.BackupSource == "" ||
			strings.HasSuffix(replication.Origin, "/MultimediaStorage") || replication.OriginStorageSource == "" {
			continue
		}
		originHistory, err := s.fullHistory(ctx, replication.OriginStorageSource, from, to)
		if err != nil {
			return nil, err
		}
		primaryHistory, err := s.fullHistory(ctx, primary.Sources[0].AccessPoint, from, to)
		if err != nil {
			return nil, err
		}
		gaps := missingIntervals(originHistory.Intervals, primaryHistory.Intervals, from, to)
		if len(gaps) == 0 {
			return &zero, nil
		}
		intervals := make([]ngp.BackupInterval, 0, len(gaps))
		for _, gap := range gaps {
			intervals = append(intervals, ngp.BackupInterval{Begin: gap.Begin, End: gap.End})
		}
		callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, err = s.ngp.MakeBackup(callCtx, replication.BackupSource, intervals)
		cancel()
		if isUnknownBackupOutcome(err) {
			return &zero, nil
		}
		if err != nil {
			return nil, err
		}
		ordered := len(gaps)
		return &ordered, nil
	}
	return &zero, nil
}

func (s *Service) fullHistory(ctx context.Context, source string, from, to time.Time) (ngp.History, error) {
	callCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	history, err := s.ngp.History(callCtx, source, from, to)
	cancel()
	if err != nil {
		return ngp.History{}, err
	}
	if history.Result != "FULL" {
		return ngp.History{}, ErrHistoryUnavailable
	}
	return history, nil
}

func missingIntervals(origin, primary []ngp.HistoryInterval, from, to time.Time) []ngp.HistoryInterval {
	origin = sortedIntervals(origin)
	primary = sortedIntervals(primary)
	var result []ngp.HistoryInterval
	for _, item := range origin {
		begin, end := maxTime(item.Begin, from), minTime(item.End, to)
		if !begin.Before(end) {
			continue
		}
		cursor := begin
		for _, existing := range primary {
			if !existing.End.After(cursor) || !existing.Begin.Before(end) {
				continue
			}
			if existing.Begin.After(cursor) {
				result = append(result, ngp.HistoryInterval{Begin: cursor, End: minTime(existing.Begin, end)})
			}
			cursor = maxTime(cursor, existing.End)
			if !cursor.Before(end) {
				break
			}
		}
		if cursor.Before(end) {
			result = append(result, ngp.HistoryInterval{Begin: cursor, End: end})
		}
	}
	return result
}

func sortedIntervals(input []ngp.HistoryInterval) []ngp.HistoryInterval {
	result := append([]ngp.HistoryInterval(nil), input...)
	sort.Slice(result, func(i, j int) bool { return result[i].Begin.Before(result[j].Begin) })
	return result
}
