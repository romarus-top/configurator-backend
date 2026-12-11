package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/schedule"
	"configurator-backend/internal/schedules"
)

// scheduleBody добавляет явный null для обязательного поля owner.
type scheduleBody struct {
	schedule.Schedule
	Owner *schedule.Owner `json:"owner"`
}

func scheduleView(item schedule.Schedule) scheduleBody {
	return scheduleBody{Schedule: item, Owner: item.Owner}
}

type scheduleHTTPResult struct {
	body    any
	status  int
	version string
}

func schedulesHandlers(service *schedules.Service, sessions Sessions) map[string]http.Handler {
	call := func(fn func(context.Context, ngp.Session, *http.Request) (scheduleHTTPResult, error)) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if service == nil {
				problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "расписания не настроены"))
				return
			}
			var result scheduleHTTPResult
			err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
				var err error
				result, err = fn(ctx, session, r)
				return err
			})
			if err != nil {
				p := *ngp.ToProblem(err)
				if item, ok := p.Current.(schedule.Schedule); ok {
					p.Current = scheduleView(item)
				}
				problem.Write(w, &p)
				return
			}
			if result.status == http.StatusNoContent {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if result.version != "" {
				w.Header().Set("ETag", `"`+result.version+`"`)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(result.status)
			_ = json.NewEncoder(w).Encode(result.body)
		})
	}
	writeSchedule := func(create bool) http.Handler {
		return call(func(ctx context.Context, _ ngp.Session, r *http.Request) (scheduleHTTPResult, error) {
			match, ok := parseIfMatch(r.Header.Get("If-Match"))
			if !create && !ok {
				return scheduleHTTPResult{}, problem.New(http.StatusPreconditionRequired, problem.CodePreconditionRequired, "Нужен заголовок If-Match")
			}
			input, err := decodeScheduleRequest(r)
			if err != nil {
				return scheduleHTTPResult{}, err
			}
			status := http.StatusCreated
			var result schedule.Schedule
			if create {
				result, err = service.CreateSchedule(ctx, input)
			} else {
				status = http.StatusOK
				result, err = service.PutSchedule(ctx, r.PathValue("scheduleId"), match, input)
			}
			return scheduleHTTPResult{body: scheduleView(result), status: status, version: result.Version}, err
		})
	}
	return map[string]http.Handler{
		"listSchedules": call(func(ctx context.Context, _ ngp.Session, _ *http.Request) (scheduleHTTPResult, error) {
			items, err := service.ListSchedules(ctx)
			views := make([]scheduleBody, len(items))
			for i, item := range items {
				views[i] = scheduleView(item)
			}
			return scheduleHTTPResult{body: map[string]any{"items": views}, status: http.StatusOK}, err
		}),
		"createSchedule": writeSchedule(true),
		"getSchedule": call(func(ctx context.Context, _ ngp.Session, r *http.Request) (scheduleHTTPResult, error) {
			result, err := service.GetSchedule(ctx, r.PathValue("scheduleId"))
			return scheduleHTTPResult{body: scheduleView(result), status: http.StatusOK, version: result.Version}, err
		}),
		"putSchedule": writeSchedule(false),
		"deleteSchedule": call(func(ctx context.Context, _ ngp.Session, r *http.Request) (scheduleHTTPResult, error) {
			match, _ := parseIfMatch(r.Header.Get("If-Match"))
			return scheduleHTTPResult{status: http.StatusNoContent}, service.DeleteSchedule(ctx, r.PathValue("scheduleId"), match)
		}),
		"getModes": call(func(ctx context.Context, _ ngp.Session, _ *http.Request) (scheduleHTTPResult, error) {
			result, err := service.GetModes(ctx)
			return scheduleHTTPResult{body: result, status: http.StatusOK, version: result.Version}, err
		}),
		"putModes": call(func(ctx context.Context, _ ngp.Session, r *http.Request) (scheduleHTTPResult, error) {
			match, ok := parseIfMatch(r.Header.Get("If-Match"))
			if !ok {
				return scheduleHTTPResult{}, problem.New(http.StatusPreconditionRequired, problem.CodePreconditionRequired, "Нужен заголовок If-Match")
			}
			input, err := decodeModesRequest(r)
			if err != nil {
				return scheduleHTTPResult{}, err
			}
			result, err := service.PutModes(ctx, match, input)
			return scheduleHTTPResult{body: result, status: http.StatusOK, version: result.Version}, err
		}),
		"getModeCurrent": call(func(ctx context.Context, _ ngp.Session, _ *http.Request) (scheduleHTTPResult, error) {
			result, err := service.GetModeCurrent(ctx)
			return scheduleHTTPResult{body: result, status: http.StatusOK}, err
		}),
		"setModeCurrent": call(func(ctx context.Context, session ngp.Session, r *http.Request) (scheduleHTTPResult, error) {
			var input struct {
				ModeID *string `json:"modeId"`
				Until  *string `json:"until"`
			}
			fields, err := decodeSchedulesBody(r, &input)
			if err != nil {
				return scheduleHTTPResult{}, err
			}
			if fields["modeId"] == nil || (input.ModeID != nil && !uuidPattern.MatchString(*input.ModeID)) {
				return scheduleHTTPResult{}, invalid("modeId", "Укажите UUID режима или null")
			}
			var until *time.Time
			if input.Until != nil {
				t, err := time.Parse(time.RFC3339Nano, *input.Until)
				if err != nil {
					return scheduleHTTPResult{}, invalid("until", "Укажите дату и время окончания")
				}
				until = &t
			}
			result, err := service.SetModeCurrent(ctx, session.Login, input.ModeID, until)
			return scheduleHTTPResult{body: result, status: http.StatusOK}, err
		}),
	}
}

func decodeScheduleRequest(r *http.Request) (schedule.Schedule, error) {
	var input schedule.Schedule
	fields, err := decodeSchedulesBody(r, &input)
	if err != nil {
		return input, err
	}
	required := []string{"name", "kind", "week", "overrides", "valid", "cycle", "dates", "astro", "owner"}
	for _, name := range required {
		if raw := fields[name]; raw == nil || (name != "owner" && isJSONNull(raw)) {
			return input, invalid(name, "Нужно заполнить поле расписания")
		}
	}
	if len(fields) != len(required) {
		return input, invalid("body", "Тело содержит поля, которые ведёт сервер")
	}
	// Ограничения записи важнее формата полей, которые эта версия не принимает.
	if p := schedule.ValidateSchedule(input); p != nil {
		return input, p
	}
	for name, names := range map[string][]string{
		"valid": {"from", "to"}, "cycle": {"length", "start", "days"},
		"astro": {"window", "offsetStartMin", "offsetEndMin", "lat", "lon", "utcOffsetHours"},
	} {
		if !hasFields(fields[name], names...) {
			return input, invalid(name, "Нужно заполнить все поля объекта")
		}
	}
	return input, nil
}

func decodeModesRequest(r *http.Request) (schedules.ModesInput, error) {
	var input schedules.ModesInput
	fields, err := decodeSchedulesBody(r, &input)
	if err != nil {
		return input, err
	}
	_, input.HasOtherwise = fields["otherwise"]
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(fields["items"], &items); err != nil || items == nil {
		return input, invalid("items", "Нужен список режимов")
	}
	for _, item := range items {
		if item["scheduleId"] == nil || item["color"] == nil || item["id"] == nil || item["name"] == nil ||
			isJSONNull(item["id"]) || isJSONNull(item["name"]) ||
			isJSONNull(item["system"]) || isJSONNull(item["builtin"]) {
			return input, invalid("items", "Нужно заполнить поля режима")
		}
		if off := item["off"]; off != nil && !hasFields(off, "all", "ruleIds") {
			return input, invalid("items", "Нужно указать all и ruleIds")
		}
	}
	return input, nil
}

func decodeSchedulesBody(r *http.Request, input any) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	var raw json.RawMessage
	if dec.Decode(&raw) != nil || dec.Decode(new(json.RawMessage)) != io.EOF {
		return nil, invalid("body", "Нужно тело запроса в JSON")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return nil, invalid("body", "Нужен объект JSON")
	}
	strict := json.NewDecoder(bytes.NewReader(raw))
	strict.DisallowUnknownFields()
	if err := strict.Decode(input); err != nil {
		var badType *json.UnmarshalTypeError
		field := "body"
		if errors.As(err, &badType) && badType.Field != "" {
			field, _, _ = strings.Cut(badType.Field, ".")
		}
		return nil, invalid(field, "Поля запроса не соответствуют схеме")
	}
	return fields, nil
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(raw, []byte("null"))
}

func hasFields(raw json.RawMessage, required ...string) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	for _, key := range required {
		if fields[key] == nil || isJSONNull(fields[key]) {
			return false
		}
	}
	return true
}

// ScheduleLocation использует пояс /me, включая подмену стенда и смену его поколения.
func ScheduleLocation(conn *ngp.Conn, stand StandStateReader) func(context.Context) (*time.Location, error) {
	zones := &timezoneCache{now: time.Now}
	return func(ctx context.Context) (*time.Location, error) {
		state, fromRequest := ctx.Value(standRequestKey{}).(standRequest)
		if !fromRequest && stand != nil {
			value, err := stand.State(ctx)
			if err != nil {
				return nil, err
			}
			state = newStandRequest(value)
		}
		if state.timezone != "" {
			return time.LoadLocation(state.timezone)
		}
		zone, ok, stale := zones.get(state.generation)
		if !ok || stale {
			value, err := conn.TimeZone(ctx)
			if err != nil {
				return nil, err
			}
			if _, err := time.LoadLocation(value); err != nil {
				return nil, fmt.Errorf("пояс системы %q: %w", value, err)
			}
			zones.put(state.generation, value)
			zone = value
		}
		return time.LoadLocation(zone)
	}
}
