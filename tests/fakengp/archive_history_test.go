package fakengp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
)

var historyEpoch = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)

func historyMS(value time.Time) int64 {
	return value.Sub(historyEpoch).Milliseconds()
}

func historySource(t *testing.T, fixture archiveBindingEnv) string {
	t.Helper()
	binding := bindingByStorage(t, testArchiveBindings(t, fixture), fixture.storages[0])
	if len(binding.GetSources()) == 0 {
		t.Fatal("у привязки нет StorageSource")
	}
	return binding.GetSources()[0].GetAccessPoint()
}

func setTestHistory(t *testing.T, fixture archiveBindingEnv, source string, intervals [][2]int64, tryLater bool) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"source": source, "intervals": intervals, "tryLater": tryLater})
	if err != nil {
		t.Fatal(err)
	}
	recorder := postControlPath(t, fixture.server.ControlHandler(), "/control/history", string(body))
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("POST /control/history: %d %s", recorder.Code, recorder.Body)
	}
}

func getTestHistory(t *testing.T, fixture archiveBindingEnv, source string, begin, end int64, minGap uint64, maxCount uint32) *archivepb.GetHistory2Response {
	t.Helper()
	resp, err := archivepb.NewArchiveServiceClient(fixture.env.conn).GetHistory2(withToken(fixture.token), &archivepb.GetHistory2Request{
		AccessPoint: source, BeginTime: begin, EndTime: end, MinGapMs: minGap, MaxCount: maxCount,
	})
	if err != nil {
		t.Fatalf("GetHistory2: %v", err)
	}
	return resp
}

func historyBounds(resp *archivepb.GetHistory2Response) [][2]int64 {
	var result [][2]int64
	for _, interval := range resp.GetIntervals() {
		result = append(result, [2]int64{interval.GetBeginTime(), interval.GetEndTime()})
	}
	return result
}

func newHistoryEnv(t *testing.T) (archiveBindingEnv, string) {
	t.Helper()
	fixture := newArchiveBindingEnv(t)
	_, resp := addTestArchiveContext(t, fixture, fixture.storages[0])
	if len(resp.GetFailed()) != 0 {
		t.Fatalf("привязка: %v", resp.GetFailedReason())
	}
	return fixture, historySource(t, fixture)
}

func TestHistoryGapsByWindow(t *testing.T) {
	fixture, source := newHistoryEnv(t)
	base := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	intervals := [][2]int64{
		{historyMS(base), historyMS(base.Add(10 * time.Second))},
		{historyMS(base.Add(30 * time.Second)), historyMS(base.Add(40 * time.Second))},
		{historyMS(base.Add(70 * time.Second)), historyMS(base.Add(80 * time.Second))},
	}
	setTestHistory(t, fixture, source, intervals, false)
	begin, end := historyMS(base.Add(-5*time.Second)), historyMS(base.Add(100*time.Second))
	resp := getTestHistory(t, fixture, source, begin, end, 0, 0)
	if resp.GetResult() != archivepb.GetHistory2Response_FULL || !slices.Equal(historyBounds(resp), intervals) {
		t.Fatalf("интервалы обрезаны или изменены: result=%v intervals=%v", resp.GetResult(), historyBounds(resp))
	}
	if got := historyBounds(getTestHistory(t, fixture, source, begin, end, 1000, 0)); !slices.Equal(got, intervals) {
		t.Fatalf("min_gap_ms=1000: %v", got)
	}
	merged := getTestHistory(t, fixture, source, begin, end, 60000, 0)
	if got := historyBounds(merged); !slices.Equal(got, [][2]int64{{intervals[0][0], intervals[2][1]}}) {
		t.Fatalf("min_gap_ms=60000: %v", got)
	}
	limited := getTestHistory(t, fixture, source, begin, end, 0, 2)
	if limited.GetResult() != archivepb.GetHistory2Response_PARTIAL || len(limited.GetIntervals()) != 2 {
		t.Fatalf("max_count=2: result=%v intervals=%v", limited.GetResult(), historyBounds(limited))
	}
	point := historyMS(base.Add(35 * time.Second))
	if got := historyBounds(getTestHistory(t, fixture, source, point, point, 0, 0)); !slices.Equal(got, intervals[1:2]) {
		t.Fatalf("begin=end: %v", got)
	}
}

func TestHistoryReversedBounds(t *testing.T) {
	fixture, source := newHistoryEnv(t)
	base := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	intervals := [][2]int64{{historyMS(base), historyMS(base.Add(10 * time.Second))}}
	setTestHistory(t, fixture, source, intervals, false)
	begin, end := historyMS(base.Add(-time.Second)), historyMS(base.Add(20*time.Second))
	direct := getTestHistory(t, fixture, source, begin, end, 0, 0)
	reversed := getTestHistory(t, fixture, source, end, begin, 0, 0)
	if !slices.Equal(historyBounds(direct), historyBounds(reversed)) {
		t.Fatalf("обратные границы: direct=%v reversed=%v", historyBounds(direct), historyBounds(reversed))
	}
}

func TestHistorySourceErrors(t *testing.T) {
	fixture, source := newHistoryEnv(t)
	client := archivepb.NewArchiveServiceClient(fixture.env.conn)
	_, err := client.GetHistory2(withToken(fixture.token), &archivepb.GetHistory2Request{AccessPoint: "hosts/Node1/MultimediaStorage.missing/Sources/src.missing"})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("неизвестный источник: %v", err)
	}
	_, err = client.GetHistory2(withToken(fixture.token), &archivepb.GetHistory2Request{AccessPoint: fixture.camera.VideoAP})
	if status.Code(err) != codes.Internal {
		t.Fatalf("точка камеры: %v", err)
	}
	setTestHistory(t, fixture, source, nil, true)
	resp, err := client.GetHistory2(withToken(fixture.token), &archivepb.GetHistory2Request{AccessPoint: source})
	if err != nil || resp.GetResult() != archivepb.GetHistory2Response_TRY_LATER {
		t.Fatalf("TRY_LATER: resp=%v err=%v", resp, err)
	}
}

func TestHistoryStreamHangsOnUnresolved(t *testing.T) {
	fixture := newArchiveBindingEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	ctx = metadata.AppendToOutgoingContext(ctx, "auth_token", fixture.token)
	stream, err := archivepb.NewArchiveServiceClient(fixture.env.conn).GetHistoryStream(ctx, &archivepb.GetHistory2Request{
		AccessPoint: "hosts/Node1/MultimediaStorage.missing/Sources/src.missing",
	})
	if err != nil {
		t.Fatalf("GetHistoryStream: %v", err)
	}
	started := time.Now()
	_, err = stream.Recv()
	if status.Code(err) != codes.DeadlineExceeded || time.Since(started) < 40*time.Millisecond {
		t.Fatalf("неразрешимая точка не ждала срок вызова: elapsed=%v err=%v", time.Since(started), err)
	}
}

func TestConstantRecordingCalendarIsRecent(t *testing.T) {
	fixture := newArchiveBindingEnv(t)
	_, resp := addTestArchiveContext(t, fixture, fixture.storages[0], boolChangeProperty("constant_recording", true))
	if len(resp.GetFailed()) != 0 {
		t.Fatalf("привязка: %v", resp.GetFailedReason())
	}
	source := historySource(t, fixture)
	now := *fixture.env.now
	calendar, err := archivepb.NewArchiveServiceClient(fixture.env.conn).GetCalendar(withToken(fixture.token), &archivepb.GetCalendarRequest{
		AccessPoint: source, BeginTime: historyMS(now.AddDate(0, 0, -31)), EndTime: historyMS(now.AddDate(0, 0, 1)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(calendar.GetDays()) == 0 || len(calendar.GetDays()) > 3 {
		t.Fatalf("постоянная запись покрывает %d суток вместо свежих: %v", len(calendar.GetDays()), calendar.GetDays())
	}
}

func TestCalendarDays(t *testing.T) {
	fixture, source := newHistoryEnv(t)
	base := time.Date(2026, 11, 29, 23, 59, 0, 0, time.UTC)
	setTestHistory(t, fixture, source, [][2]int64{
		{historyMS(base), historyMS(base.Add(3 * time.Minute))},
		{historyMS(base.Add(24 * time.Hour)), historyMS(base.Add(24*time.Hour + time.Minute))},
	}, false)
	resp, err := archivepb.NewArchiveServiceClient(fixture.env.conn).GetCalendar(withToken(fixture.token), &archivepb.GetCalendarRequest{
		AccessPoint: source, BeginTime: historyMS(base.Add(-time.Hour)), EndTime: historyMS(base.Add(26 * time.Hour)),
	})
	if err != nil {
		t.Fatalf("GetCalendar: %v", err)
	}
	want := []int64{
		historyMS(time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)),
		historyMS(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)),
		historyMS(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)),
	}
	if !slices.Equal(resp.GetDays(), want) {
		t.Fatalf("days=%v, ожидали %v", resp.GetDays(), want)
	}
	for _, day := range resp.GetDays() {
		if time.Unix(day/1000-2208988800, 0).UTC().Hour() != 0 {
			t.Fatalf("день не является полуночью UTC: %d", day)
		}
	}
}
