// Пакет schedule вычисляет расписания, режимы и затворы правил.
package schedule

import "time"

// Day хранит пары [начало, конец] в местном времени ЧЧ:ММ.
type Day [][]string

type Cycle struct {
	Length int    `json:"length"`
	Start  string `json:"start"`
	Days   []Day  `json:"days"`
}

type Date struct {
	Date      string `json:"date"`
	Intervals Day    `json:"intervals"`
}

type Override struct {
	DayGroupID string `json:"dayGroupId"`
	Mode       string `json:"mode"`
	DOW        int    `json:"dow,omitempty"`
	Intervals  Day    `json:"intervals,omitempty"`
}

type Validity struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type Astro struct {
	Window         string  `json:"window"`
	OffsetStartMin int     `json:"offsetStartMin"`
	OffsetEndMin   int     `json:"offsetEndMin"`
	Lat            float64 `json:"lat"`
	Lon            float64 `json:"lon"`
	UTCOffsetHours float64 `json:"utcOffsetHours"`
}

type Owner struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

type Schedule struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Kind      string     `json:"kind"`
	Week      []Day      `json:"week"`
	Overrides []Override `json:"overrides"`
	Valid     *Validity  `json:"valid"`
	Cycle     *Cycle     `json:"cycle"`
	Dates     []Date     `json:"dates"`
	Astro     *Astro     `json:"astro"`
	Owner     *Owner     `json:"owner,omitempty"`
	Builtin   bool       `json:"builtin"`
	Version   string     `json:"version,omitempty"`
}

type ModeOff struct {
	All     bool     `json:"all"`
	RuleIDs []string `json:"ruleIds"`
}

type ObjectMode struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	ScheduleID *string `json:"scheduleId"`
	System     string  `json:"system,omitempty"`
	Color      *string `json:"color"`
	Off        ModeOff `json:"off"`
	Builtin    bool    `json:"builtin"`
}

type Modes struct {
	Items     []ObjectMode `json:"items"`
	Otherwise *string      `json:"otherwise"`
	Version   string       `json:"version,omitempty"`
}

// ManualMode — сохранённое ручное включение. Пустой ModeID означает обычную работу.
type ManualMode struct {
	ModeID *string   `json:"modeId"`
	Until  time.Time `json:"until"`
	By     string    `json:"by"`
}

const (
	SourceManual   = "manual"
	SourceSchedule = "schedule"
)

// ModeState описывает действующий режим. ModeID пуст для обычной работы.
// Until и By заполнены для ручного включения.
type ModeState struct {
	ModeID string
	Source string
	Until  time.Time
	By     string
}

// Rule содержит условия, которые проверяет затвор.
type Rule struct {
	Conditions []Condition
}

type Condition struct {
	Kind       string
	ScheduleID string
	ModeIDs    []string
}

type RunAt struct {
	Days        []int  `json:"days"`
	Time        string `json:"time"`
	EveryMin    *int   `json:"everyMin,omitempty"`
	RandomShift bool   `json:"randomShift,omitempty"`
}

// RuleFromContent извлекает условия затвора из rulecomp.Content.
// Форма параметра позволяет компилятору импортировать этот пакет для идентификаторов зон.
func RuleFromContent(content map[string]any) Rule {
	var rule Rule
	rows, _ := content["conditions"].([]any)
	for _, row := range rows {
		item, _ := row.(map[string]any)
		kind, _ := item["kind"].(string)
		switch kind {
		case "time":
			id, _ := item["scheduleId"].(string)
			rule.Conditions = append(rule.Conditions, Condition{Kind: kind, ScheduleID: id})
		case "mode":
			condition := Condition{Kind: kind}
			values, _ := item["modeIds"].([]any)
			for _, value := range values {
				if id, ok := value.(string); ok {
					condition.ModeIDs = append(condition.ModeIDs, id)
				}
			}
			rule.Conditions = append(rule.Conditions, condition)
		}
	}
	return rule
}

// Inputs — снимок для расчёта. Пояс системы задаёт Location аргументов времени.
type Inputs struct {
	Schedules map[string]Schedule
	Modes     Modes
	Current   *ManualMode
	Rules     map[string]Rule
}

// Interval — полуоткрытый интервал [From, To).
type Interval struct {
	From time.Time
	To   time.Time
}

type Conflict struct {
	ModeID      string
	OtherModeID string
	From        time.Time
	To          time.Time
}

type TailMode uint8

const (
	TailClosed TailMode = iota // Г1
	TailOpen                   // Г2
)
