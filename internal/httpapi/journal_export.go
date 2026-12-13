package httpapi

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"configurator-backend/internal/journal"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

// journalExportAudit пишет запись jexport в аудит NGP (ngp.Conn.InjectJournalExport).
type journalExportAudit interface {
	InjectJournalExport(ctx context.Context, start, end string) error
}

const csvTimeLayout = "2006-01-02T15:04:05-07:00"

// Столбцы и подписи групп — по описанию exportJournal и образцу
// (C/api/openapi.json:3330, C/api/server.js:953-966).
var (
	csvHeads = map[string][]string{
		"ru": {"ID", "Случилось", "Записано", "Группа", "Код события", "Событие", "Объект", "ID объекта", "Кто", "IP-адрес", "Было → стало", "Описание"},
		"en": {"ID", "Occurred", "Recorded", "Group", "Event code", "Event", "Object", "Object ID", "Who", "IP address", "Change", "Description"},
	}
	csvLevels = map[string]map[string]string{
		"ru": {"alarm": "Тревога", "error": "Ошибка", "audit": "Аудит", "info": "Информация", "service": "Служебное"},
		"en": {"alarm": "Alarm", "error": "Error", "audit": "Audit", "info": "Information", "service": "Service"},
	}
)

type exportOptions struct {
	zone      *time.Location
	lang      string
	delimiter string
}

// errExportBroken заменяет ошибку после начала ответа: Sessions.Do не
// должен повторять уже начатую выгрузку при UNAUTHENTICATED.
type errExportBroken struct{ msg string }

func (e errExportBroken) Error() string { return e.msg }

// exportJournal отдаёт CSV журнала потоком (exportJournal, В-162, В-164).
// Верхняя граница отбора — момент запроса, поэтому запись jexport этой
// выгрузки в файл не попадает. Отказ до первого байта — Problem; после
// начала ответа — обрыв без завершающего фрагмента и запись в лог.
func exportJournal(reader journal.Reader, rights journalPermissions, audit journalExportAudit, sessions Sessions,
	catalog *kinds.Catalog, location func(context.Context) (*time.Location, error), now func() time.Time) http.Handler {
	labels := map[string]string{}
	for _, kind := range journal.Kinds(*catalog) {
		labels[kind.ID] = kind.Label.Text
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		options, p := parseExportOptions(query)
		if p != nil {
			problem.Write(w, p)
			return
		}
		filter, p := parseJournalFilter(query)
		if p != nil {
			problem.Write(w, p)
			return
		}
		requested := now()
		if filter.To.IsZero() || filter.To.After(requested) {
			filter.To = requested.UTC()
		}
		filter.Language = options.lang

		started := false
		err := sessions.Do(r.Context(), func(ctx context.Context, sess ngp.Session) error {
			if err := requireJournalRight(ctx, rights); err != nil {
				return err
			}
			zone := options.zone
			if zone == nil {
				var err error
				if zone, err = location(ctx); err != nil {
					return err
				}
			}
			out := bufio.NewWriterSize(w, 32<<10)
			flush := func() error {
				if err := out.Flush(); err != nil {
					return err
				}
				return http.NewResponseController(w).Flush()
			}
			var unavailable []journal.SourceUnavailable
			start := func() error {
				started = true
				w.Header().Set("Content-Type", "text/csv; charset=utf-8")
				w.Header().Set("Content-Disposition",
					`attachment; filename="journal-`+requested.In(zone).Format("20060102-1504")+`.csv"`)
				if len(unavailable) != 0 {
					pairs := make([]string, 0, len(unavailable))
					for _, source := range unavailable {
						pairs = append(pairs, source.What+":"+source.ID)
					}
					w.Header().Set("X-Unavailable", strings.Join(pairs, ", "))
				}
				w.WriteHeader(http.StatusOK)
				out.WriteString("\ufeff")
				writeCSVRow(out, options.delimiter, csvHeads[options.lang])
				if err := flush(); err != nil {
					return err
				}
				// Запись аудита — после заголовков: попытка видна и при обрыве (В-164).
				var from string
				if !filter.From.IsZero() {
					from = filter.From.In(zone).Format(csvTimeLayout)
				}
				// Отмена запроса её не снимает, поэтому срок у вызова свой.
				auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ngp.DefaultCallTimeout)
				defer cancel()
				if err := audit.InjectJournalExport(auditCtx, from, filter.To.In(zone).Format(csvTimeLayout)); err != nil {
					slog.Default().Warn("запись выгрузки журнала в аудит NGP не удалась", "error", err)
				}
				return nil
			}
			rows := 0
			err := reader.Stream(ctx, sess, filter, func(sources []journal.SourceUnavailable) {
				unavailable = journalUnavailable(r.Context(), sources)
			}, func(entry journal.Entry) error {
				if !started {
					if err := start(); err != nil {
						return err
					}
				}
				writeCSVRow(out, options.delimiter, csvEntry(entry, zone, options.lang, labels))
				if rows++; rows == 1 {
					return flush()
				}
				return nil
			})
			if err == nil && !started {
				err = start()
			}
			if err == nil {
				err = flush()
			}
			if err != nil && started {
				return errExportBroken{err.Error()}
			}
			return err
		})
		if started {
			if err != nil {
				slog.Default().Error("выгрузка журнала оборвана", "error", err)
				panic(http.ErrAbortHandler)
			}
			return
		}
		switch {
		case errors.Is(err, journal.ErrIncomplete):
			w.Header().Set("Retry-After", "5")
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable,
				"Журнал NGP прочитан не полностью, повторите запрос"))
		case err != nil:
			problem.Write(w, ngp.ToProblem(err))
		}
	})
}

// parseExportOptions разбирает tz, lang и delimiter и убирает их из query,
// чтобы остаток прошёл общий разбор отбора журнала.
func parseExportOptions(query url.Values) (exportOptions, *problem.Problem) {
	options := exportOptions{lang: "ru", delimiter: ","}
	for _, field := range []string{"limit", "cursor"} {
		if query.Has(field) {
			p := problem.New(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Выгрузка журнала не принимает "+field)
			p.Field = field
			return options, p
		}
	}
	for _, field := range []string{"tz", "lang", "delimiter"} {
		values, ok := query[field]
		if !ok {
			continue
		}
		delete(query, field)
		value := values[0]
		switch {
		case len(values) != 1:
			return options, invalid(field, field+" — одно значение")
		case field == "tz":
			// Local и пустое имя LoadLocation принимает, но это не имена IANA.
			zone, err := time.LoadLocation(value)
			if err != nil || value == "" || value == "Local" {
				return options, invalid("tz", "tz — имя часового пояса IANA, например Europe/Moscow")
			}
			options.zone = zone
		case field == "lang":
			if csvHeads[value] == nil {
				return options, invalid("lang", "lang — ru или en")
			}
			options.lang = value
		default:
			if value != "," && value != ";" {
				return options, invalid("delimiter", "delimiter — «,» или «;»")
			}
			options.delimiter = value
		}
	}
	return options, nil
}

func csvEntry(entry journal.Entry, zone *time.Location, lang string, labels map[string]string) []string {
	occurred := entry.OccurredAt
	if occurred.IsZero() {
		occurred = entry.At
	}
	var ip string
	if entry.Fields != nil {
		ip = entry.Fields.IP
	}
	// Столбец «Было → стало» пуст: аудит изменений через API (journalAudit) не объявлен.
	return []string{
		entry.ID, occurred.In(zone).Format(csvTimeLayout), entry.At.In(zone).Format(csvTimeLayout),
		csvLevels[lang][entry.Level], entry.Kind, labels[entry.Kind], entry.DeviceName, entry.DeviceID,
		cmp.Or(entry.Actor, "система"), ip, "", entry.Text,
	}
}

func writeCSVRow(out *bufio.Writer, delimiter string, cells []string) {
	for i, cell := range cells {
		if i > 0 {
			out.WriteString(delimiter)
		}
		out.WriteString(csvCell(cell))
	}
	out.WriteString("\r\n")
}

// csvCell защищает от формул апострофом и берёт в кавычки значение с
// разделителем любого вида, кавычкой или переводом строки (C/api/server.js:960).
func csvCell(value string) string {
	if value != "" && strings.ContainsRune("=+-@\t\r", rune(value[0])) {
		value = "'" + value
	}
	if strings.ContainsAny(value, "\"\n\r,;") {
		value = `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
	}
	return value
}
