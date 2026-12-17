package index

// Visible отвечает, видна ли запись uid пользователю. nil — видно всё (заглушка К-32).
//
// Индекс один на поколение стенда: его строит системный аккаунт NGP, а видимость пользователя
// накладывается при чтении (план «Большой домен», раздел 3.5). Фильтр проверяют все публичные
// чтения: List, Get, Children, Paths, HasVisibleChild и DomainSummary.
type Visible func(uid string) bool

// Scope — что пользователь видит и что может править в общем индексе (план ФВ-1, раздел 6.2).
type Scope struct {
	// Visible — фильтр видимости; nil — видно всё.
	Visible Visible
	// ReadOnly — запись видна, но правка запрещена (форма NGP «неизменяемый», Н-77): Unit.writable пуст.
	// nil — правка по виду.
	ReadOnly func(uid string) bool
}

// For возвращает индекс, чтения которого видят только записи, разрешённые visible: ForScope(Scope{Visible: visible}).
func (i *Index) For(visible Visible) *Index {
	return i.ForScope(Scope{Visible: visible})
}

// ForScope возвращает индекс, суженный областью s.
// Копия делит все корзины с исходным индексом; при пустой области возвращается сам индекс.
// Сводку домена копия с фильтром считает без общего кэша: итог зависит от фильтра.
func (i *Index) ForScope(s Scope) *Index {
	if i == nil || (s.Visible == nil && s.ReadOnly == nil) {
		return i
	}
	scoped := *i
	scoped.visible = s.Visible
	scoped.readOnly = s.ReadOnly
	scoped.visibleSummary = nil
	if s.Visible != nil {
		scoped.visibleSummary = newSummaryCache()
	}
	return &scoped
}

// Scope возвращает область, которой сужен индекс; у общего индекса она пуста.
// По ней итог пересборки сужают так же, как индекс запроса (ФВ-7).
func (i *Index) Scope() Scope {
	if i == nil {
		return Scope{}
	}
	return Scope{Visible: i.visible, ReadOnly: i.readOnly}
}

// ReadOnly — запись uid видна пользователю только для чтения.
func (i *Index) ReadOnly(uid string) bool {
	return i != nil && i.readOnly != nil && i.readOnly(uid)
}

// Shared возвращает индекс без фильтра видимости. Кэш хранит только такие индексы:
// правка, построенная из копии For, не должна сузить общий индекс.
func (i *Index) Shared() *Index {
	if i == nil || (i.visible == nil && i.readOnly == nil) {
		return i
	}
	shared := *i
	shared.visible = nil
	shared.readOnly = nil
	shared.visibleSummary = nil
	return &shared
}

// sees — видна ли запись через фильтр индекса.
func (i *Index) sees(uid string) bool {
	return i.visible == nil || i.visible(uid)
}
