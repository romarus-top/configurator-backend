package unitcreate_test

import (
	"errors"
	"reflect"
	"testing"

	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/unitcreate"
)

type fakeIndex struct {
	entries map[string]index.Entry
}

func (f fakeIndex) Get(uid string) (index.Entry, error) {
	entry, ok := f.entries[uid]
	if !ok {
		return index.Entry{}, index.ErrNotFound
	}
	return entry, nil
}

func (f fakeIndex) List(filter index.Filter, cursor string, limit int) (index.ListPage, error) {
	page := index.ListPage{Items: make([]index.ListItem, 0, len(f.entries))}
	for _, uid := range []string{"d1", "d2", "server1", "cam1", "folder1", "folder2", "50000001-0000-4000-8000-000000000000", "archive2", "volume1"} {
		entry, ok := f.entries[uid]
		if ok {
			page.Items = append(page.Items, index.ListItem{Entry: entry})
		}
	}
	return page, nil
}

func str(value string) *string { return &value }

func camera(domain string) unitcreate.UnitCreate {
	return unitcreate.UnitCreate{
		Kind: "camera", Name: str("Камера — тест"), DomainID: domain,
		Properties: map[string]any{
			"ip": "10.9.9.9", "port": float64(80), "vendor": "Hikvision",
			"archiveId": "50000001-0000-4000-8000-000000000000",
			"model":     "DS-2CD2143G2", "login": "admin", "password": "x",
		},
	}
}

func storage(server string, disks ...string) unitcreate.UnitCreate {
	row := unitcreate.UnitCreate{
		Kind: "archive.local", ParentID: str(server), Name: str("Хранилище — тест"),
		Properties: map[string]any{
			"storage": "object", "encrypted": false, "retentionDays": float64(14), "provider": nil,
		},
	}
	for _, disk := range disks {
		row.Children = append(row.Children, unitcreate.UnitCreate{
			Kind: "volume", Name: str(disk),
			Properties: map[string]any{"disk": disk, "sizeBytes": float64(1024), "mode": "dir"},
		})
	}
	return row
}

func baseIndex() fakeIndex {
	return fakeIndex{entries: map[string]index.Entry{
		"d1":      {UID: "d1", Kind: "domain"},
		"d2":      {UID: "d2", Kind: "domain"},
		"server1": {UID: "server1", Kind: "server", DomainID: "d1"},
		"cam1":    {UID: "cam1", Kind: "camera", DomainID: "d1", Properties: map[string]any{"identifier": "7"}},
		"folder1": {UID: "folder1", Kind: "folder", DomainID: "d1"},
		"folder2": {UID: "folder2", Kind: "folder", DomainID: "d2"},
		"50000001-0000-4000-8000-000000000000": {UID: "50000001-0000-4000-8000-000000000000", Kind: "archive.local", ParentID: "server1", DomainID: "d1",
			Properties: map[string]any{"storage": "block"}},
		"archive2": {UID: "archive2", Kind: "archive.local", ParentID: "server1", DomainID: "d1",
			Properties: map[string]any{"storage": "block"}},
		"volume1": {UID: "volume1", Kind: "volume", ParentID: "archive2", DomainID: "d1",
			Properties: map[string]any{"disk": "D", "mode": "part"}},
	}}
}

func checkRows(t *testing.T, rows []unitcreate.UnitCreate, idx unitcreate.Index) []unitcreate.RowResult {
	t.Helper()
	got, err := unitcreate.Check(rows, idx, kinds.Default())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestCheckPartialSuccessAndPlan(t *testing.T) {
	good := camera("d1")
	good.Folders = []string{"folder1"}
	good.Children = []unitcreate.UnitCreate{{
		Kind: "det", Name: str("Детектор движения"), Properties: map[string]any{"detectorKind": "motion"},
	}}
	taken := camera("d1")
	taken.Properties["identifier"] = "7"
	alienParent := unitcreate.UnitCreate{Kind: "det", Name: str("Детектор"), ParentID: str("cam1"), DomainID: "d2", Properties: map[string]any{}}
	alienFolder := camera("d1")
	alienFolder.Folders = []string{"folder2"}

	got := checkRows(t, []unitcreate.UnitCreate{good, taken, alienParent, alienFolder}, baseIndex())
	if len(got) != 4 {
		t.Fatalf("строк результата = %d, ожидали 4", len(got))
	}
	if got[0].Failed != nil {
		t.Fatalf("первая строка отклонена: %+v", got[0].Failed)
	}
	if len(got[0].Plan) != 3 || got[0].Plan[0].Create == nil || got[0].Plan[1].Create != nil || got[0].Plan[2].Create == nil {
		t.Fatalf("план камеры = %+v, ожидали create, folders, create", got[0].Plan)
	}
	if got[0].Plan[1].ParentRef == nil || *got[0].Plan[1].ParentRef != 0 || got[0].Plan[2].ParentRef == nil || *got[0].Plan[2].ParentRef != 0 {
		t.Fatalf("parentRef плана = %+v", got[0].Plan)
	}
	if identifier, exists := got[0].Plan[0].Create.Properties["identifier"]; exists {
		t.Fatalf("автоматический identifier = %#v, ожидали выбор номера исполнителем", identifier)
	}
	if _, exists := good.Properties["identifier"]; exists {
		t.Fatal("Check изменил исходную строку")
	}

	want := []unitcreate.Failure{
		{Code: "IDENTIFIER_TAKEN", Field: "/properties/identifier"},
		{Code: "VALIDATION_FAILED", Field: "/domainId", Params: map[string]any{"keyword": "const", "value": "d1"}},
		{Code: "VALIDATION_FAILED", Field: "/folders/0", Params: map[string]any{"keyword": "x-ref"}},
	}
	for i, expected := range want {
		result := got[i+1]
		if result.Failed == nil || !reflect.DeepEqual(*result.Failed, expected) || len(result.Plan) != 0 {
			t.Errorf("строка %d: failed = %+v, plan = %+v; ожидали %+v", i+1, result.Failed, result.Plan, expected)
		}
	}
}

func TestCheckStorageRows(t *testing.T) {
	standalone := unitcreate.UnitCreate{Kind: "volume", ParentID: str("50000001-0000-4000-8000-000000000000"), Properties: map[string]any{
		"disk": "E", "sizeBytes": float64(1024), "mode": "dir",
	}}
	missingParent := standalone
	missingParent.ParentID = str("missing")
	duplicate := storage("server1", "E", "E")
	occupied := storage("server1", "D")
	valid := storage("server1", "E", "F")

	got := checkRows(t, []unitcreate.UnitCreate{standalone, missingParent, duplicate, occupied, valid}, baseIndex())
	want := []unitcreate.Failure{
		{Code: "NOT_SUPPORTED", Field: "/kind", Params: map[string]any{"kind": "volume", "capability": "create"}},
		{Code: "VALIDATION_FAILED", Field: "/parentId", Params: map[string]any{"keyword": "x-ref"}},
		{Code: "DISK_TAKEN", Field: "/children/1/properties/disk"},
		{Code: "DISK_TAKEN", Field: "/children/0/properties/disk"},
	}
	for i, expected := range want {
		if got[i].Failed == nil || !reflect.DeepEqual(*got[i].Failed, expected) {
			t.Errorf("строка %d: failed = %+v, ожидали %+v", i, got[i].Failed, expected)
		}
	}
	if got[4].Failed != nil || len(got[4].Plan) != 3 {
		t.Fatalf("два свободных диска: %+v", got[4])
	}
	if got[4].Plan[1].ParentRef == nil || *got[4].Plan[1].ParentRef != 0 || got[4].Plan[2].ParentRef == nil || *got[4].Plan[2].ParentRef != 0 {
		t.Fatalf("parentRef томов = %+v", got[4].Plan)
	}
}

// Т1-2, Т1-4: disk — из дисков сервера, mode — по виду тома, part — только блочное устройство.
func TestCheckVolumeDiskAndMode(t *testing.T) {
	idx := baseIndex()
	idx.entries["server2"] = index.Entry{UID: "server2", Kind: "server", DomainID: "d1", Properties: map[string]any{
		"disks": []index.Disk{{Path: "/mnt/diskd", Type: index.DiskDirectory}, {Path: "/dev/sdb", Type: index.DiskBlockDevice}},
	}}
	row := func(storageType, disk, mode string) unitcreate.UnitCreate {
		r := storage("server2")
		r.Properties["storage"] = storageType
		r.Children = []unitcreate.UnitCreate{{Kind: "volume", Name: str(disk),
			Properties: map[string]any{"disk": disk, "sizeBytes": float64(1024), "mode": mode}}}
		return r
	}
	got := checkRows(t, []unitcreate.UnitCreate{
		row("object", "/mnt/nope", "dir"),
		row("object", "/mnt/diskd", "file"),
		row("block", "/mnt/diskd", "dir"),
		row("block", "/mnt/diskd", "part"),
		row("block", "/dev/sdb", "part"),
		row("block", "/mnt/diskd", "file"),
		row("object", "/mnt/diskd", "dir"),
	}, idx)
	want := []*unitcreate.Failure{
		{Code: "VALIDATION_FAILED", Field: "/children/0/properties/disk", Params: map[string]any{"keyword": "x-ref"}},
		{Code: "VALIDATION_FAILED", Field: "/children/0/properties/mode", Params: map[string]any{"keyword": "enum", "storage": "object"}},
		{Code: "VALIDATION_FAILED", Field: "/children/0/properties/mode", Params: map[string]any{"keyword": "enum", "storage": "block"}},
		{Code: "VALIDATION_FAILED", Field: "/children/0/properties/mode", Params: map[string]any{"reason": "notBlockDevice"}},
		nil, nil, nil,
	}
	for i, expected := range want {
		if !reflect.DeepEqual(got[i].Failed, expected) {
			t.Errorf("строка %d: failed = %+v, ожидали %+v", i, got[i].Failed, expected)
		}
	}
}

func TestCheckRejectsUnknownAndUnsupportedFields(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*unitcreate.UnitCreate)
		field  string
	}{
		{name: "unknown property", field: "/properties/unknown", mutate: func(row *unitcreate.UnitCreate) { row.Properties["unknown"] = true }},
		{name: "rtspUrl", field: "/properties/rtspUrl", mutate: func(row *unitcreate.UnitCreate) { row.Properties["rtspUrl"] = "rtsp://camera" }},
		{name: "labels", field: "/properties/labels", mutate: func(row *unitcreate.UnitCreate) { row.Properties["labels"] = []any{"edge"} }},
		{name: "configMode template", field: "/properties/configMode", mutate: func(row *unitcreate.UnitCreate) { row.Properties["configMode"] = "template" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			row := camera("d1")
			test.mutate(&row)
			got := checkRows(t, []unitcreate.UnitCreate{row}, baseIndex())
			want := unitcreate.Failure{Code: "VALIDATION_FAILED", Field: test.field, Params: map[string]any{"keyword": "additionalProperties"}}
			if got[0].Failed == nil || !reflect.DeepEqual(*got[0].Failed, want) {
				t.Fatalf("failed = %+v, ожидали %+v", got[0].Failed, want)
			}
		})
	}
}

func TestCheckChildErrorUsesChildPointer(t *testing.T) {
	row := camera("d1")
	row.Children = []unitcreate.UnitCreate{{Kind: "det", ParentID: str("cam1"), Properties: map[string]any{}}}
	got := checkRows(t, []unitcreate.UnitCreate{row}, baseIndex())
	want := unitcreate.Failure{Code: "PARENT_MISMATCH", Field: "/children/0/parentId", Params: map[string]any{"kind": "det"}}
	if got[0].Failed == nil || !reflect.DeepEqual(*got[0].Failed, want) {
		t.Fatalf("failed = %+v, ожидали %+v", got[0].Failed, want)
	}
}

func TestCheckSameIdentifierInTwoRowsTaken(t *testing.T) {
	first := camera("d1")
	first.Properties["identifier"] = "20"
	second := camera("d1")
	second.Properties["identifier"] = "20"
	got := checkRows(t, []unitcreate.UnitCreate{first, second}, baseIndex())
	if got[0].Failed != nil {
		t.Fatalf("первая строка: %+v", got[0].Failed)
	}
	want := unitcreate.Failure{Code: "IDENTIFIER_TAKEN", Field: "/properties/identifier"}
	if got[1].Failed == nil || !reflect.DeepEqual(*got[1].Failed, want) {
		t.Fatalf("повторный номер: %+v, ожидали %+v", got[1].Failed, want)
	}
}

func TestCheckSameDiskInTwoNewStoragesTaken(t *testing.T) {
	first := storage("server1", "Z")
	first.Properties["storage"] = "block"
	first.Children[0].Properties["mode"] = "part"
	second := storage("server1", "Z")
	got := checkRows(t, []unitcreate.UnitCreate{first, second}, baseIndex())
	if got[0].Failed != nil {
		t.Fatalf("первое хранилище: %+v", got[0].Failed)
	}
	want := unitcreate.Failure{Code: "DISK_TAKEN", Field: "/children/0/properties/disk"}
	if got[1].Failed == nil || !reflect.DeepEqual(*got[1].Failed, want) {
		t.Fatalf("повторный диск: %+v, ожидали %+v", got[1].Failed, want)
	}
}

func TestCheckLeavesAutomaticIdentifiersToExecutor(t *testing.T) {
	got := checkRows(t, []unitcreate.UnitCreate{camera("d1"), camera("d1")}, baseIndex())
	for i, result := range got {
		if result.Failed != nil || len(result.Plan) == 0 || result.Plan[0].Create == nil {
			t.Fatalf("строка %d: %+v", i, result)
		}
		if identifier, exists := result.Plan[0].Create.Properties["identifier"]; exists {
			t.Errorf("строка %d получила identifier %#v до резерва", i, identifier)
		}
	}
}

func TestCheckIdentifierFallsBackOnlyToNumericShort(t *testing.T) {
	tests := []struct {
		name  string
		short string
		taken bool
	}{
		{name: "numeric", short: "12", taken: true},
		{name: "not numeric", short: "канал", taken: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			idx := baseIndex()
			entry := idx.entries["cam1"]
			entry.Properties = map[string]any{"identifier": "", "short": test.short}
			idx.entries["cam1"] = entry
			row := camera("d1")
			row.Properties["identifier"] = test.short
			got := checkRows(t, []unitcreate.UnitCreate{row}, idx)
			if test.taken && (got[0].Failed == nil || got[0].Failed.Code != "IDENTIFIER_TAKEN") {
				t.Fatalf("числовой short не занят: %+v", got[0].Failed)
			}
			if !test.taken && got[0].Failed != nil {
				t.Fatalf("нечисловой short дал конфликт: %+v", got[0].Failed)
			}
		})
	}
}

// Папка и поток без name — NAME_REQUIRED, как хуки beforeCreate мока (../consolem/api/profiles.js:412, :1673-1675).
func TestCheckRequiresFolderAndStreamNames(t *testing.T) {
	folder := unitcreate.UnitCreate{Kind: "folder", DomainID: "d1", Properties: map[string]any{}}
	stream := unitcreate.UnitCreate{Kind: "stream", ParentID: str("cam1"), Properties: map[string]any{}}
	got := checkRows(t, []unitcreate.UnitCreate{folder, stream}, baseIndex())
	for i, result := range got {
		if result.Failed == nil || result.Failed.Code != "NAME_REQUIRED" || result.Failed.Field != "/name" {
			t.Errorf("строка %d без имени: %+v, ожидали NAME_REQUIRED /name", i, result.Failed)
		}
	}
}

type failingIndex struct{ fakeIndex }

func (f failingIndex) List(filter index.Filter, cursor string, limit int) (index.ListPage, error) {
	return index.ListPage{}, errors.New("индекс недоступен")
}

func TestCheckReturnsIndexError(t *testing.T) {
	_, err := unitcreate.Check([]unitcreate.UnitCreate{camera("d1")}, failingIndex{baseIndex()}, kinds.Default())
	if err == nil || err.Error() != "индекс недоступен" {
		t.Fatalf("Check error = %v, ожидали ошибку List", err)
	}
}

func TestCreateCameraRejectsBackupPrimary(t *testing.T) {
	row := camera("d1")
	row.Properties["recordMode"] = "backup"
	got := checkRows(t, []unitcreate.UnitCreate{row}, baseIndex())
	if got[0].Failed == nil || got[0].Failed.Code != "NOT_SUPPORTED" || got[0].Failed.Field != "/properties/recordMode" {
		t.Fatalf("создание backup основной записи: %+v", got[0].Failed)
	}
}

func TestCheckCandidateAllowsMAC(t *testing.T) {
	row := camera("d1")
	row.CandidateID = str("candidate")
	row.Properties["mac"] = "00:00:00:00:00:21"
	got := checkRows(t, []unitcreate.UnitCreate{row}, baseIndex())
	if got[0].Failed != nil {
		t.Fatalf("candidateId с MAC отклонён: %+v", got[0].Failed)
	}
}
