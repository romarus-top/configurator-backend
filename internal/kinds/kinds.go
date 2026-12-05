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

// writable — поля UnitPatch, которые бакенд правит (план 1.1, раздел 2.2). Вид без строки
// не правится ничем: Unit.writable = [] (../consolem/api/openapi.json:19424-19429).
var writable = map[string][]string{
	"camera":  {"name", "short", "identifier", "login", "password", "recordDetectorIds", "res", "fps", "stream", "privacyMasks", "archiveId", "recordMode", "replicaFrom", "extraArchives", "preRecordSec", "retentionDays", "decimation"},
	"det":     {"name"},
	"stream":  {"name", "res", "fps"},
	"volume":  {"writeStopped", "encrypted", "encryptionKey"},
	"storage": {"replication"},
	"domain":  {"name"},
}

// Writable возвращает копию списка полей UnitPatch, которые бакенд правит у вида.
func Writable(kind string) []string {
	return append([]string{}, writable[kind]...)
}

func Allowed(kind, prop string) bool {
	source, ok := Source(kind, prop)
	return ok && !source.SecretPresence
}
