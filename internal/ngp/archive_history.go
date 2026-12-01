package ngp

import (
	"context"
	"time"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
)

const ngpEpochUnixMilliseconds = int64(-2208988800000)

func ngpMilliseconds(value time.Time) int64 {
	return value.UnixMilli() - ngpEpochUnixMilliseconds
}

func ngpTime(milliseconds int64) time.Time {
	seconds := milliseconds / 1000
	nanoseconds := (milliseconds % 1000) * int64(time.Millisecond)
	return time.Unix(ngpEpochUnixMilliseconds/1000+seconds, nanoseconds).UTC()
}

// HistoryInterval — необрезанный интервал записи NGP.
type HistoryInterval struct {
	Begin time.Time
	End   time.Time
}

// History — ответ унарного GetHistory2.
type History struct {
	Result    string
	Intervals []HistoryInterval
}

// History читает историю StorageSource унарным GetHistory2: потоковый RPC на неразрешимой точке ждёт срока.
// Стенд: docs/dev-notes/стенд-2.1-пробы.md:48-55.
func (c *Conn) History(ctx context.Context, source string, from, to time.Time) (History, error) {
	resp, err := archivepb.NewArchiveServiceClient(c.cc).GetHistory2(ctx, &archivepb.GetHistory2Request{
		AccessPoint: source, BeginTime: ngpMilliseconds(from), EndTime: ngpMilliseconds(to),
	})
	if err != nil {
		return History{}, err
	}
	result := History{Result: resp.GetResult().String()}
	for _, interval := range resp.GetIntervals() {
		result.Intervals = append(result.Intervals, HistoryInterval{Begin: ngpTime(interval.GetBeginTime()), End: ngpTime(interval.GetEndTime())})
	}
	return result, nil
}

// Calendar читает дни записи и переводит миллисекунды эпохи 1900 года в полночи UTC.
func (c *Conn) Calendar(ctx context.Context, source string, from, to time.Time) ([]time.Time, error) {
	resp, err := archivepb.NewArchiveServiceClient(c.cc).GetCalendar(ctx, &archivepb.GetCalendarRequest{
		AccessPoint: source, BeginTime: ngpMilliseconds(from), EndTime: ngpMilliseconds(to),
	})
	if err != nil {
		return nil, err
	}
	result := make([]time.Time, 0, len(resp.GetDays()))
	for _, day := range resp.GetDays() {
		result = append(result, ngpTime(day))
	}
	return result, nil
}
