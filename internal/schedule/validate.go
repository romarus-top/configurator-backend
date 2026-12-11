package schedule

import (
	"fmt"
	"net/http"
	"time"

	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	"configurator-backend/internal/problem"
)

// ValidateSchedule проверяет ограничения записи прототипа 3.4.
func ValidateSchedule(s Schedule) *problem.Problem {
	switch {
	case s.Kind == "astro":
		return unsupported("kind", "Расписание по восходу и закату пока не поддерживается")
	case len(s.Overrides) > 0:
		return unsupported("overrides", "Особые дни в расписании пока не поддерживаются")
	case s.Valid != nil && (s.Valid.From != "" || s.Valid.To != ""):
		return unsupported("valid", "Срок действия расписания пока не поддерживается")
	}

	switch s.Kind {
	case "always", "never", "week", "cycle", "dates":
		return nil
	default:
		p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Неизвестный вид расписания")
		p.Field = "kind"
		return p
	}
}

func unsupported(field, message string) *problem.Problem {
	p := problem.New(http.StatusUnprocessableEntity, problem.CodeNotSupported, message)
	p.Field = field
	return p
}

// ValidateLeaf проверяет поля листа и календарную дату до передачи в NGP.
// Значение -1 означает незаданное поле.
func ValidateLeaf(leaf *tzpb.TZInterval) error {
	if leaf == nil || leaf.Start == nil {
		return fmt.Errorf("у листа отсутствует начало")
	}
	if leaf.LengthSeconds == 0 {
		return fmt.Errorf("длина листа должна быть больше нуля")
	}
	p := leaf.Start
	fields := [...]struct {
		name            string
		value, min, max int32
	}{
		{"year", p.Year, 2000, 2100},
		{"month", p.Month, 1, 12},
		{"day_of_month", p.DayOfMonth, 1, 31},
		{"day_of_week", p.DayOfWeek, 1, 7},
		{"hour", p.Hour, 0, 23},
		{"minute", p.Minute, 0, 59},
		{"second", p.Second, 0, 59},
		{"millisecond", p.Millisecond, 0, 999},
	}
	for _, f := range fields {
		if f.value != -1 && (f.value < f.min || f.value > f.max) {
			return fmt.Errorf("поле %s вне диапазона: %d", f.name, f.value)
		}
	}
	if p.DayOfMonth != -1 && p.DayOfWeek != -1 {
		return fmt.Errorf("day_of_month и day_of_week нельзя задавать вместе")
	}
	if p.Year == -1 && p.Month == -1 && p.DayOfMonth == -1 && p.DayOfWeek == -1 && p.Hour == -1 && p.Minute == -1 {
		return fmt.Errorf("у листа отсутствует опорное поле начала")
	}
	if p.Month != -1 && p.DayOfMonth != -1 {
		year := int(p.Year)
		if p.Year == -1 {
			// Ежегодная дата должна существовать и в невисокосный год.
			year = 2001
		}
		date := time.Date(year, time.Month(p.Month), int(p.DayOfMonth), 0, 0, 0, 0, time.UTC)
		if int32(date.Day()) != p.DayOfMonth {
			return fmt.Errorf("у листа несуществующая дата")
		}
	}
	return nil
}
