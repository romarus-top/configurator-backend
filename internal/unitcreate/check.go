// Пакет unitcreate проверяет строки UnitCreate до записи и строит группу шагов.
package unitcreate

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/unitpatch"
)

// UnitCreate — строка создания объекта вместе с дочерними строками.
type UnitCreate struct {
	Kind        string         `json:"kind"`
	ParentID    *string        `json:"parentId,omitempty"`
	Name        *string        `json:"name,omitempty"`
	DomainID    string         `json:"domainId,omitempty"`
	Folders     []string       `json:"folders,omitempty"`
	Properties  map[string]any `json:"properties"`
	CandidateID *string        `json:"candidateId,omitempty"`
	Children    []UnitCreate   `json:"children,omitempty"`
	// CandidateServerID — сервер, нашедший устройство candidateId (заполняет проверка находки, не запрос).
	// Камера без archiveId встаёт на него без записи (В-124).
	CandidateServerID string `json:"-"`
}

// Index — чтение снимка домена. *index.Index реализует интерфейс.
type Index interface {
	Get(uid string) (index.Entry, error)
	List(filter index.Filter, cursor string, limit int) (index.ListPage, error)
}

// Failure — отказ одной строки, как элемент failed контракта.
type Failure struct {
	Code   string         `json:"code"`
	Field  string         `json:"field,omitempty"`
	Params map[string]any `json:"params,omitempty"`
}

// Step — один вызов NGP. Create и Folders взаимно исключают друг друга.
// ParentRef ссылается на шаг, создавший родителя или сам объект для шага папок.
type Step struct {
	Row       int         `json:"row"`
	ParentRef *int        `json:"parentRef,omitempty"`
	UID       string      `json:"uid,omitempty"`
	Create    *UnitCreate `json:"createUnit,omitempty"`
	Folders   []string    `json:"folders,omitempty"`
}

// RowResult — либо готовый план строки, либо её отказ.
type RowResult struct {
	Index  int      `json:"index"`
	Plan   []Step   `json:"plan,omitempty"`
	Failed *Failure `json:"failed,omitempty"`
}

type kindDocument struct {
	Kind          string     `json:"kind"`
	Parents       []*string  `json:"parents"`
	CreateParents []*string  `json:"createParents"`
	Children      []string   `json:"children"`
	Capabilities  []string   `json:"capabilities"`
	Implements    []string   `json:"implements"`
	Schema        schemaNode `json:"schema"`
}

type checker struct {
	idx      Index
	catalog  *kinds.Catalog
	docs     map[string]*kindDocument
	entries  []index.Entry
	accepted map[string]index.Entry
}

type parentContext struct {
	fresh    bool
	uid      string
	kind     string
	domainID string
	parentID string
	rows     []draft
	// properties — свойства родителя: у хранилища — storage (вид тома, Т1-2).
	properties map[string]any
}

type draft struct {
	kind       string
	properties map[string]any
}

// Check проверяет каждую строку целиком. Индекс и каталог только читаются, NGP не вызывается.
func Check(rows []UnitCreate, idx Index, catalog *kinds.Catalog) ([]RowResult, error) {
	c := &checker{idx: idx, catalog: catalog, docs: make(map[string]*kindDocument), accepted: make(map[string]index.Entry)}
	entries, err := allEntries(idx)
	if err != nil {
		return nil, err
	}
	c.entries = entries
	results := make([]RowResult, len(rows))
	for i, row := range rows {
		results[i].Index = i
		checked, failed := c.checkRow(row, nil, "")
		if failed != nil {
			results[i].Failed = failed
			continue
		}
		results[i].Plan = makePlan(checked, i, nil)
		c.registerRow(checked, i)
	}
	return results, nil
}

func allEntries(idx Index) ([]index.Entry, error) {
	var entries []index.Entry
	cursor := ""
	for {
		page, err := idx.List(index.Filter{}, cursor, 1000)
		if err != nil {
			return nil, err
		}
		for _, item := range page.Items {
			entries = append(entries, item.Entry)
		}
		if page.NextCursor == "" {
			return entries, nil
		}
		cursor = page.NextCursor
	}
}

func (c *checker) registerRow(spec UnitCreate, row int) {
	c.registerAccepted(spec, row, "0", "")
}

func (c *checker) registerAccepted(spec UnitCreate, row int, path, parentID string) {
	uid := "accepted/" + strconv.Itoa(row) + "/" + path
	if parentID == "" && spec.ParentID != nil {
		parentID = *spec.ParentID
	}
	entry := index.Entry{
		UID: uid, Kind: spec.Kind, ParentID: parentID, DomainID: spec.DomainID,
		Properties: maps.Clone(spec.Properties),
	}
	c.entries = append(c.entries, entry)
	c.accepted[uid] = entry
	for i, child := range spec.Children {
		c.registerAccepted(child, row, path+"/"+strconv.Itoa(i), uid)
	}
}

func (c *checker) get(uid string) (index.Entry, error) {
	if entry, ok := c.accepted[uid]; ok {
		return entry, nil
	}
	return c.idx.Get(uid)
}

type checkerSource struct{ c *checker }

func (s checkerSource) Unit(uid string) (index.Entry, bool) {
	entry, err := s.c.get(uid)
	return entry, err == nil
}

func (c *checker) checkRow(input UnitCreate, parent *parentContext, at string) (UnitCreate, *Failure) {
	spec := cloneRow(input)
	doc, ok := c.kind(spec.Kind)
	if !ok {
		return UnitCreate{}, failure("NOT_SUPPORTED", at+"/kind", map[string]any{"kind": spec.Kind})
	}

	par := parent
	if par != nil {
		if spec.ParentID != nil && (par.fresh || *spec.ParentID != par.uid) {
			return UnitCreate{}, failure("PARENT_MISMATCH", at+"/parentId", map[string]any{"kind": spec.Kind})
		}
	} else if spec.ParentID != nil {
		entry, err := c.idx.Get(*spec.ParentID)
		if err != nil {
			return UnitCreate{}, failure("VALIDATION_FAILED", at+"/parentId", map[string]any{"keyword": "x-ref"})
		}
		par = &parentContext{uid: entry.UID, kind: entry.Kind, domainID: entry.DomainID, parentID: entry.ParentID, properties: entry.Properties}
	}

	var parentKind *string
	if par != nil {
		parentKind = &par.kind
	}
	withParent := par != nil && par.fresh && len(doc.CreateParents) == 0
	if withParent {
		parentDoc, parentOK := c.kind(par.kind)
		withParent = parentOK && slices.Contains(parentDoc.Children, spec.Kind)
	}
	if !slices.Contains(doc.Capabilities, "create") && !(withParent && slices.Contains(doc.Implements, "vms.volume/1")) {
		return UnitCreate{}, failure("NOT_SUPPORTED", at+"/kind", map[string]any{"kind": spec.Kind, "capability": "create"})
	}
	if !withParent && !hasParent(doc.CreateParents, parentKind) {
		if hasParent(doc.Parents, parentKind) {
			return UnitCreate{}, failure("NOT_SUPPORTED", at+"/kind", map[string]any{"kind": spec.Kind, "parentKind": parentKindValue(parentKind)})
		}
		return UnitCreate{}, failure("PARENT_MISMATCH", at+"/parentId", map[string]any{"kind": spec.Kind, "parentKind": parentKindValue(parentKind)})
	}

	selfRoot := slices.Contains(doc.Implements, "core.domain/1")
	domainID := spec.DomainID
	if par != nil {
		domainID = par.domainID
	}
	if selfRoot {
		domainID = ""
		if spec.DomainID != "" {
			return UnitCreate{}, failure("VALIDATION_FAILED", at+"/domainId", map[string]any{"keyword": "const", "value": nil})
		}
	} else if par == nil {
		if domainID == "" {
			return UnitCreate{}, failure("VALIDATION_FAILED", at+"/domainId", map[string]any{"keyword": "required"})
		}
		entry, err := c.idx.Get(domainID)
		if err != nil || entry.Kind != "domain" {
			return UnitCreate{}, failure("VALIDATION_FAILED", at+"/domainId", map[string]any{"keyword": "x-ref"})
		}
	} else if spec.DomainID != "" && spec.DomainID != domainID {
		return UnitCreate{}, failure("VALIDATION_FAILED", at+"/domainId", map[string]any{"keyword": "const", "value": domainID})
	}

	if spec.Name != nil && strings.TrimSpace(*spec.Name) == "" || spec.Name == nil && nameRequired(doc.Implements) {
		return UnitCreate{}, failure("NAME_REQUIRED", at+"/name", nil)
	}
	if failed := c.checkFolders(spec, doc, domainID, at); failed != nil {
		return UnitCreate{}, failed
	}
	if failed := c.checkProperties(spec, doc, at); failed != nil {
		return UnitCreate{}, failed
	}
	if spec.Kind == "camera" && spec.ParentID == nil {
		if failed := c.checkCameraArchive(&spec, domainID, at); failed != nil {
			return UnitCreate{}, failed
		}
		entry := index.Entry{Kind: spec.Kind, DomainID: domainID, Properties: spec.Properties}
		if spec.Properties["recordMode"] == "motion" {
			// ПП-2: при создании NGP сам заводит детектор и макрос записи (opstep.recordingMode). У существующей
			// камеры такой операции нет, и правка остаётся NOT_SUPPORTED (К-43); остальное проверяется как always.
			entry.Properties = maps.Clone(spec.Properties)
			entry.Properties["recordMode"] = "always"
		}
		if validation := unitpatch.ValidateRecording(entry, checkerSource{c}); validation != nil {
			return UnitCreate{}, failure(validation.Code, at+validation.Field, validation.Params)
		}
	}
	if spec.Kind == "camera" {
		if failed := c.checkIdentifier(&spec, at); failed != nil {
			return UnitCreate{}, failed
		}
	}
	if spec.Kind == "volume" {
		// Шифрование — раньше адреса: блочному тому отказ по encrypted, а не по mode (api-storage.js:463).
		if failed := checkVolumeEncryption(spec, par, at); failed != nil {
			return UnitCreate{}, failed
		}
		if failed := c.checkDisk(spec, par, at); failed != nil {
			return UnitCreate{}, failed
		}
	}
	if par != nil && par.fresh {
		par.rows = append(par.rows, draft{kind: spec.Kind, properties: maps.Clone(spec.Properties)})
	}

	fresh := &parentContext{fresh: true, kind: spec.Kind, domainID: domainID, properties: spec.Properties}
	if par != nil && !par.fresh {
		fresh.parentID = par.uid
	}
	for i, child := range spec.Children {
		checked, failed := c.checkRow(child, fresh, at+"/children/"+strconv.Itoa(i))
		if failed != nil {
			return UnitCreate{}, failed
		}
		spec.Children[i] = checked
	}
	return spec, nil
}

func (c *checker) kind(code string) (*kindDocument, bool) {
	if doc, ok := c.docs[code]; ok {
		return doc, doc != nil
	}
	raw, ok := c.catalog.Kind(code)
	if !ok {
		c.docs[code] = nil
		return nil, false
	}
	var doc kindDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		c.docs[code] = nil
		return nil, false
	}
	c.docs[code] = &doc
	return &doc, true
}

func hasParent(parents []*string, kind *string) bool {
	for _, candidate := range parents {
		if candidate == nil && kind == nil || candidate != nil && kind != nil && *candidate == *kind {
			return true
		}
	}
	return false
}

func parentKindValue(kind *string) any {
	if kind == nil {
		return nil
	}
	return *kind
}

func (c *checker) checkFolders(spec UnitCreate, doc *kindDocument, domainID, at string) *Failure {
	if len(spec.Folders) == 0 {
		return nil
	}
	if !slices.Contains(doc.Capabilities, "folders") {
		return failure("NOT_SUPPORTED", at+"/folders", map[string]any{"capability": "folders"})
	}
	for i, uid := range spec.Folders {
		entry, err := c.idx.Get(uid)
		if err != nil || entry.Kind != "folder" || entry.DomainID != domainID {
			return failure("VALIDATION_FAILED", at+"/folders/"+strconv.Itoa(i), map[string]any{"keyword": "x-ref"})
		}
	}
	return nil
}

func (c *checker) checkProperties(spec UnitCreate, doc *kindDocument, at string) *Failure {
	for _, name := range slices.Sorted(maps.Keys(spec.Properties)) {
		field := at + "/properties/" + escape(name)
		if unsupportedProperty(name) && !(name == "mac" && spec.CandidateID != nil) || name == "configMode" && spec.Properties[name] == "template" {
			return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "additionalProperties"})
		}
	}
	return c.validateValue(spec.Properties, &doc.Schema, at+"/properties", false)
}

var unsupportedProperties = map[string]bool{
	"alarmKinds": true, "labels": true, "mac": true, "rtspUrl": true,
}

func unsupportedProperty(name string) bool { return unsupportedProperties[name] }

func (c *checker) checkCameraArchive(spec *UnitCreate, domainID, at string) *Failure {
	archiveID, _ := spec.Properties["archiveId"].(string)
	field := at + "/properties/archiveId"
	if archiveID == "" && spec.CandidateID != nil && spec.CandidateServerID != "" {
		// В-124 (расширение В-64): камера из находки без хранилища — на сервер находки, без записи.
		server, err := c.idx.Get(spec.CandidateServerID)
		if err != nil || server.Kind != "server" || server.DomainID != domainID {
			return failure("VALIDATION_FAILED", at+"/candidateId", map[string]any{"keyword": "x-ref", "candidateId": *spec.CandidateID})
		}
		spec.Properties["serverId"] = server.UID
		return nil
	}
	if archiveID == "" {
		return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "required"})
	}
	archive, err := c.idx.Get(archiveID)
	if err != nil || archive.Kind != "archive.local" || archive.DomainID != domainID {
		return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "x-ref"})
	}
	server, err := c.idx.Get(archive.ParentID)
	if err != nil || server.Kind != "server" || server.DomainID != domainID {
		return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "x-ref"})
	}
	spec.Properties["serverId"] = server.UID
	return nil
}

func (c *checker) checkIdentifier(spec *UnitCreate, at string) *Failure {
	identifier, _ := spec.Properties["identifier"].(string)
	if identifier == "" {
		return nil
	}
	for _, entry := range c.entries {
		if entry.Kind != "camera" {
			continue
		}
		existing, _ := entry.Properties["identifier"].(string)
		if existing == "" {
			short, _ := entry.Properties["short"].(string)
			if numericShort(short) {
				existing = short
			}
		}
		if existing == identifier {
			return failure("IDENTIFIER_TAKEN", at+"/properties/identifier", nil)
		}
	}
	return nil
}

func numericShort(value string) bool {
	if value == "" {
		return false
	}
	for _, digit := range value {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func (c *checker) checkDisk(spec UnitCreate, parent *parentContext, at string) *Failure {
	field := at + "/properties/disk"
	disk, _ := spec.Properties["disk"].(string)
	if strings.TrimSpace(disk) == "" {
		return failure("VALIDATION_FAILED", field, nil)
	}
	if parent == nil {
		return failure("NOT_FOUND", field, nil)
	}
	serverID := parent.parentID
	mode, _ := spec.Properties["mode"].(string)
	// Т1-2: disk — один из дисков сервера (../consolem/api/profiles/vms.server.json:350-373),
	// диски — корни узла NGP. Корни не прочитаны — диск не проверяется.
	var root *index.Disk
	if server, err := c.get(serverID); err == nil && server.Kind == "server" {
		disks := index.DisksOf(server)
		for i := range disks {
			if disks[i].Path == disk {
				root = &disks[i]
			}
		}
		if len(disks) > 0 && root == nil {
			return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "x-ref"})
		}
	}
	if failed := c.checkDiskTaken(spec, parent, serverID, disk, mode, field); failed != nil {
		return failed
	}
	if spec.Properties["attachExisting"] == true {
		// Тип хранения тома с записями сверяет бакенд по NGP: отказ — storageMismatch у attachExisting
		// (../consolem/api/BACKEND.md:223), а не enum у mode.
		return nil
	}
	return checkVolumeMode(parent, root, mode, at+"/properties/mode")
}

// checkVolumeMode сверяет mode тома локального хранилища с видом тома NGP (решение В-mode): у object-хранилища том — каталог
// (dir), у block — файл (file) или раздел целиком (part). Раздел целиком — только блочное
// устройство: смонтированный каталог NGP примет, но том уйдёт в FILE_ERROR_STATE, а удаление с
// remove_file упадёт (находка Т1-4, stand_t1_volumes.out.txt:33, :112-113).
func checkVolumeMode(parent *parentContext, root *index.Disk, mode, field string) *Failure {
	if parent.kind != "archive.local" {
		return nil
	}
	storage, _ := parent.properties["storage"].(string)
	if storage == "" {
		storage = "block"
	}
	switch {
	case mode == "":
		return nil
	case storage == "object" && mode != "dir":
		return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "enum", "storage": storage})
	case storage != "object" && mode == "dir":
		return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "enum", "storage": storage})
	case mode == "part" && root != nil && root.Type != index.DiskBlockDevice:
		return failure("VALIDATION_FAILED", field, map[string]any{"reason": "notBlockDevice"})
	}
	return nil
}

func (c *checker) checkDiskTaken(spec UnitCreate, parent *parentContext, serverID, disk, mode, field string) *Failure {
	for _, volume := range c.entries {
		if volume.Kind != "volume" || volume.Properties["disk"] != disk {
			continue
		}
		archive, err := c.get(volume.ParentID)
		if err != nil || archive.Kind != "archive.local" || archive.ParentID != serverID {
			continue
		}
		volumeMode, _ := volume.Properties["mode"].(string)
		if archive.UID == parent.uid || volumeMode == "part" || mode == "part" {
			return failure("DISK_TAKEN", field, nil)
		}
	}
	if parent.fresh {
		for _, sibling := range parent.rows {
			if sibling.kind == "volume" && sibling.properties["disk"] == disk {
				return failure("DISK_TAKEN", field, nil)
			}
		}
	}
	return nil
}

func makePlan(spec UnitCreate, row int, parentRef *int) []Step {
	var plan []Step
	appendRowPlan(&plan, spec, row, parentRef)
	return plan
}

func appendRowPlan(plan *[]Step, spec UnitCreate, row int, parentRef *int) {
	created := cloneRow(spec)
	created.Children = nil
	createIndex := len(*plan)
	*plan = append(*plan, Step{Row: row, ParentRef: cloneInt(parentRef), Create: &created})
	if len(spec.Folders) > 0 {
		*plan = append(*plan, Step{Row: row, ParentRef: intPointer(createIndex), Folders: slices.Clone(spec.Folders)})
	}
	for _, child := range spec.Children {
		appendRowPlan(plan, child, row, intPointer(createIndex))
	}
}

func cloneRow(row UnitCreate) UnitCreate {
	row.ParentID = cloneString(row.ParentID)
	row.Name = cloneString(row.Name)
	row.CandidateID = cloneString(row.CandidateID)
	row.Folders = slices.Clone(row.Folders)
	row.Properties = maps.Clone(row.Properties)
	row.Children = slices.Clone(row.Children)
	return row
}

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func intPointer(value int) *int { return &value }

func failure(code, field string, params map[string]any) *Failure {
	return &Failure{Code: code, Field: field, Params: params}
}

func escape(name string) string {
	name = strings.ReplaceAll(name, "~", "~0")
	return strings.ReplaceAll(name, "/", "~1")
}

// nameRequired — у профиля нет имени по шаблону: без name создание отказывает NAME_REQUIRED.
// Контракт разрешает не передавать name («нет — сервер даёт по шаблону вида», UnitCreate.name),
// но хуки beforeCreate мока этих профилей требуют имя: домен (../consolem/api/profiles.js:59, :150),
// папка (:314), хранилище (:361), поток (:1221-1223); привязка хуков к профилям — :2304-2305.
func nameRequired(implements []string) bool {
	return slices.ContainsFunc(implements, func(profile string) bool {
		switch profile {
		case "core.domain/1", "core.folder/1", "vms.archive/1", "vms.stream/1":
			return true
		}
		return false
	})
}

// checkVolumeEncryption — шифрование тома (vms.volume/1 1.6, ../consolem/api/BACKEND.md:166): только
// object-том (NGP читает aes_key_hex только у object-тома, ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1474-1476),
// иначе NOT_SUPPORTED у encrypted; ключ обязателен — keyRequired у encryptionKey. Том с записями
// подключают и без ключа: он ждёт ключа в status.observed.keyRequired.
func checkVolumeEncryption(spec UnitCreate, parent *parentContext, at string) *Failure {
	if encrypted, _ := spec.Properties["encrypted"].(bool); !encrypted || parent == nil {
		return nil
	}
	if storage, _ := parent.properties["storage"].(string); storage != "object" {
		return failure("NOT_SUPPORTED", at+"/properties/encrypted", nil)
	}
	if key, _ := spec.Properties["encryptionKey"].(string); key == "" && spec.Properties["attachExisting"] != true {
		return failure("VALIDATION_FAILED", at+"/properties/encryptionKey", map[string]any{"reason": "keyRequired"})
	}
	return nil
}
