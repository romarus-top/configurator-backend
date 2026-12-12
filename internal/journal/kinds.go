package journal

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"maps"
	"slices"

	"configurator-backend/internal/kinds"
)

// Kind — код, подпись и группа для каталога журнала.
type Kind struct {
	ID    string `json:"id"`
	Label Text   `json:"label"`
	Level string `json:"level"`
}

type Text struct {
	Text string `json:"text"`
	Key  string `json:"key,omitempty"`
	Lang string `json:"lang,omitempty"`
}

type kindSpec struct {
	category string
	source   string
	level    string
	label    string
}

// projectedKinds задаёт группы проекции и подписи видов без дескриптора объекта.
// Пустой level означает info либо группу из дескриптора каталога.
var projectedKinds = map[string]kindSpec{
	"acfa.event":            {"info", "acfa", "", "Событие контроля доступа"},
	"alarm.raised":          {"alarm", "cam", "alarm", "Тревога: начата"},
	"alarm.taken":           {"alarm", "cam", "", "Тревога: оператор взял в работу"},
	"alarm.closed":          {"alarm", "cam", "", "Тревога: обработана"},
	"alarm.confirmed":       {"alarm", "cam", "alarm", "Тревога: подтверждена"},
	"alarm.suspicious":      {"alarm", "cam", "error", "Тревога: подозрительная ситуация"},
	"alarm.false":           {"alarm", "cam", "", "Тревога: ложная"},
	"alarm.state":           {"alarm", "cam", "", "Состояние тревоги"},
	"replication.done":      {"info", "storage", "", "Репликация завершена"},
	"replication.failed":    {"alarm", "storage", "error", "Ошибка репликации"},
	"replication.progress":  {"info", "storage", "", "Ход репликации"},
	"audit":                 {"audit", "backend", "audit", "Аудит"},
	"login":                 {"audit", "backend", "audit", "Вход в систему"},
	"logout":                {"audit", "backend", "audit", "Выход из системы"},
	"login.fail":            {"audit", "backend", "audit", "Неудачный вход"},
	"jexport":               {"audit", "backend", "audit", "Экспорт журнала"},
	"arm.on":                {"info", "cam", "", "Охрана: камера поставлена"},
	"arm.private":           {"info", "cam", "", "Охрана: камера поставлена в приватном режиме"},
	"arm.off":               {"info", "cam", "", "Охрана: камера снята"},
	"arm.state":             {"info", "cam", "", "Состояние охраны камеры"},
	"counter.state":         {"info", "backend", "", "Состояние счётчика"},
	"load.high":             {"info", "rec", "", "Сервер: нагрузка выше порога"},
	"motion":                {"info", "cam", "", "Движение"},
	"linecross":             {"info", "cam", "", "Пересечение линии"},
	"abandoned":             {"info", "cam", "", "Оставленный предмет"},
	"crowd":                 {"info", "cam", "", "Скопление людей"},
	"tamper":                {"info", "cam", "", "Детектор: закрыли или сдвинули камеру"},
	"face.detected":         {"info", "cam", "", "Лицо обнаружено"},
	"plate.recognized":      {"info", "cam", "", "Номер распознан"},
	"other":                 {"info", "cam", "", "Другой детектор"},
	"det.triggered":         {"info", "cam", "", "Детектор сработал"},
	"export":                {"info", "backend", "", "Экспорт видео"},
	"export.failed":         {"alarm", "backend", "error", "Ошибка экспорта видео"},
	"hid.state":             {"info", "rec", "", "Состояние устройства ввода"},
	"integrity.state":       {"info", "rec", "", "Состояние целостности"},
	"device.lost":           {"alarm", "cam", "error", "Камера: нет связи"},
	"device.restored":       {"info", "cam", "", "Камера: связь восстановлена"},
	"device.auth":           {"alarm", "cam", "error", "Камера: ошибка авторизации"},
	"device.state":          {"info", "cam", "", "Состояние устройства"},
	"ldap.sync":             {"info", "backend", "", "Синхронизация LDAP"},
	"vmda.lost":             {"alarm", "rec", "error", "Потеря данных видеоаналитики"},
	"rule.fire":             {"info", "backend", "service", "Срабатывание правила"},
	"rule.finished":         {"info", "backend", "", "Правило завершено"},
	"rule.failed":           {"alarm", "backend", "error", "Ошибка выполнения правила"},
	"rule.state":            {"info", "backend", "", "Состояние правила"},
	"notification.external": {"info", "backend", "", "Внешнее уведомление"},
	"ptz.moved":             {"info", "cam", "", "Поворотная камера: пришла в пресет"},
	"ptz.manual":            {"info", "cam", "", "Поворотная камера: сдвинули вручную"},
	"ptz.failed":            {"alarm", "cam", "error", "Поворотная камера: не пришла в пресет"},
	"ptz.state":             {"info", "cam", "", "Состояние PTZ"},
	"replication.state":     {"info", "rec", "", "Состояние репликации"},
	"rec.started":           {"info", "rec", "", "Запись: началась"},
	"rec.stopped":           {"info", "rec", "", "Запись: остановилась"},
	"rec.state":             {"info", "rec", "", "Состояние записи"},
	"relay.state":           {"info", "backend", "", "Состояние реле"},
	"notifier.state":        {"info", "backend", "", "Состояние оповещателя"},
	"media.state":           {"info", "backend", "", "Состояние компонента"},
	"volume.error":          {"alarm", "rec", "error", "Архив: ошибка тома"},
	"volume.ok":             {"info", "rec", "", "Архив: том восстановлен"},
	"volume.state":          {"info", "rec", "", "Состояние тома"},
	"text":                  {"info", "eventsrc", "", "Текст источника"},
	"ntp":                   {"info", "rec", "", "Синхронизация времени"},
	"user.locked":           {"info", "backend", "", "Пользователь заблокирован"},
}

type eventDescriptor struct {
	ID       string `json:"id"`
	Label    Text   `json:"label"`
	Severity string `json:"severity"`
}

//go:embed data/fixture-kinds.json
var fixtureKindsJSON []byte

var fixtureKinds = decodeDescriptors[[]eventDescriptor](fixtureKindsJSON)

// Kinds строит каталог журнала по В-169. Дескрипторы каталога имеют приоритет
// для подписей. Список из набора дополняет их кодами закреплённого контракта.
func Kinds(catalog kinds.Catalog) []Kind {
	type catalogDocument struct {
		Items []struct {
			Events []eventDescriptor `json:"events"`
		} `json:"items"`
	}
	document := decodeDescriptors[catalogDocument](catalog.List())
	byID := make(map[string]Kind)
	add := func(descriptor eventDescriptor) {
		if _, found := byID[descriptor.ID]; found || descriptor.ID == "" {
			return
		}
		spec := projectedKinds[descriptor.ID]
		label := descriptor.Label
		label.Text = cmp.Or(label.Text, spec.label, descriptor.ID)
		byID[descriptor.ID] = Kind{ID: descriptor.ID, Label: label, Level: cmp.Or(spec.level, levelBySeverity(descriptor.Severity))}
	}
	for _, item := range document.Items {
		for _, descriptor := range item.Events {
			add(descriptor)
		}
	}
	for _, descriptor := range fixtureKinds {
		add(descriptor)
	}
	for id, spec := range projectedKinds {
		add(eventDescriptor{ID: id, Label: Text{Text: spec.label, Key: "journal.kind." + id, Lang: "ru"}})
	}

	result := make([]Kind, 0, len(byID))
	for _, id := range slices.Sorted(maps.Keys(byID)) {
		result = append(result, byID[id])
	}
	return result
}

func decodeDescriptors[T any](raw []byte) T {
	var decoded T
	if len(raw) != 0 {
		// Оба источника уже проверены: каталог при Load, файл при генерации.
		if err := json.Unmarshal(raw, &decoded); err != nil {
			panic(err)
		}
	}
	return decoded
}

func levelBySeverity(severity string) string {
	switch severity {
	case "alarm", "critical":
		return "alarm"
	case "error", "warning":
		return "error"
	default:
		return "info"
	}
}
