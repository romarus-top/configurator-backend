package kinds

func Of(ngpType string) (string, bool) {
	kind, ok := ngpTypes[ngpType]
	return kind, ok
}

func Implements(kind string) []string {
	// Пустой срез, а не nil: схема TreeNode.implements — массив, null в JSON её нарушает (узел unalloc).
	entry, ok := embeddedCatalog.kinds[kind]
	if !ok {
		return []string{}
	}
	return append([]string{}, entry.implements...)
}

func Searchable(kind string) []string {
	marked := embeddedCatalog.searchable[kind]
	result := make([]string, 0, len(marked))
	for _, entry := range sourceEntries {
		if entry.kind != kind || entry.source.SecretPresence {
			continue
		}
		if _, ok := marked[entry.prop]; ok {
			result = append(result, entry.prop)
		}
	}
	return result
}

func Allowed(kind, prop string) bool {
	source, ok := Source(kind, prop)
	return ok && !source.SecretPresence
}
