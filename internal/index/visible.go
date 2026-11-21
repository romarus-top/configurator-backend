package index

// Visible отвечает, видна ли запись uid пользователю. nil — видно всё (заглушка К-32).
//
// Индекс один на поколение стенда: его строит системный аккаунт NGP, а видимость пользователя
// накладывается при чтении (план «Большой домен», раздел 3.5). Фильтр проверяют все публичные
// чтения: List, Get, Children, Paths, HasVisibleChild и DomainSummary.
type Visible func(uid string) bool

// For возвращает индекс, чтения которого видят только записи, разрешённые visible.
// Копия делит все корзины с исходным индексом; при visible == nil возвращается сам индекс.
// Сводку домена копия считает без общего кэша: итог зависит от фильтра.
func (i *Index) For(visible Visible) *Index {
	if visible == nil || i == nil {
		return i
	}
	scoped := *i
	scoped.visible = visible
	scoped.visibleSummary = newSummaryCache()
	return &scoped
}

// Shared возвращает индекс без фильтра видимости. Кэш хранит только такие индексы:
// правка, построенная из копии For, не должна сузить общий индекс.
func (i *Index) Shared() *Index {
	if i == nil || i.visible == nil {
		return i
	}
	shared := *i
	shared.visible = nil
	shared.visibleSummary = nil
	return &shared
}

// sees — видна ли запись через фильтр индекса.
func (i *Index) sees(uid string) bool {
	return i.visible == nil || i.visible(uid)
}
