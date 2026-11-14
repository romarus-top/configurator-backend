package kinds

var ngpTypes = map[string]string{
	"Domain":            "domain",
	"Node":              "server",
	"Group":             "folder",
	"domain.Camera":     "camera",
	"AVDetector":        "det",
	"MultimediaStorage": "archive.local",
	"ArchiveVolume":     "volume",
}

var implements = map[string][]string{
	"domain":        {"vms.domain/1"},
	"server":        {"vms.server/1"},
	"folder":        {"vms.folder/1"},
	"camera":        {"vms.camera/1", "vms.live/1", "vms.ptz/1", "vms.timeline/1"},
	"det":           {"vms.detector/1"},
	"archive.local": {"vms.archive/1"},
	"volume":        {"vms.volume/1"},
}

var allowedProperties = map[string]map[string]struct{}{
	"camera": {
		"identifier":    {},
		"ip":            {},
		"port":          {},
		"vendor":        {},
		"model":         {},
		"enabled":       {},
		"serverId":      {},
		"archiveId":     {},
		"extraArchives": {},
	},
	"server": {
		"allocated": {},
	},
	"archive.local": {
		"retentionDays": {},
		"storage":       {},
	},
	"det": {
		"enabled": {},
	},
}

var searchableProperties = map[string][]string{
	"camera": {"identifier", "ip", "vendor", "model"},
}

func Of(ngpType string) (string, bool) {
	kind, ok := ngpTypes[ngpType]
	return kind, ok
}

func Implements(kind string) []string {
	// Пустой срез, а не nil: схема TreeNode.implements — массив, null в JSON её нарушает (узел unalloc).
	return append([]string{}, implements[kind]...)
}

func Searchable(kind string) []string {
	return append([]string(nil), searchableProperties[kind]...)
}

func Allowed(kind, prop string) bool {
	_, ok := allowedProperties[kind][prop]
	return ok
}
