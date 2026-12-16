package fakengp

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Unit — объект набора. uid хранится как есть (ADR-015).
type Unit struct {
	UID, Kind, Name string
	ParentID        string
	Folders         []string
	Props           map[string]any
	Link            string
}

// Folder — папка набора в форме группы NGP.
type Folder struct {
	Unit
	Parent      string
	Description string
}

// Membership — членство точки доступа видеоканала в группе.
type Membership struct {
	GroupID string
	VideoAP string
}

// Stream — поток видеоканала.
type Stream struct {
	Unit
	Number  int
	FPS     int32
	Res     string
	Codec   string
	Enabled bool
}

// PrivacyMask — область приватности видеоканала.
type PrivacyMask struct {
	UID    string
	Points [][2]float64
	Type   int32
}

// Camera — камера набора и связанные с ней идентификаторы NGP.
type Camera struct {
	Unit
	DeviceUID      string
	VideoAP        string
	NodeUID        string
	GroupIDs       []string
	Streams        []Stream
	PrivacyMasks   []PrivacyMask
	DeviceProps    map[string]any
	ChannelProps   map[string]any
	MicrophoneName string
	ConfigETag     string
	ChannelNumber  int
	Telemetry      bool
	// MultiChannel — у устройства больше одного видеоканала: от этого зависят display_id камеры
	// и сырое display_id канала (З2-1).
	MultiChannel bool
	// DeviceDisplayID — номер устройства для второго и следующих каналов; пусто — Props["identifier"].
	DeviceDisplayID string
	// DriverValues — сохранённые параметры драйвера (driver_params.go): «<объект>/<id>»; нет ключа — умолчание модели.
	DriverValues map[string]any
}

// Storage — хранилище на узле.
type Storage struct {
	Unit
	NodeUID    string
	ConfigETag string
}

// EmbeddedStorage — встроенное хранилище пакета устройства.
type EmbeddedStorage struct {
	Unit
	DeviceUID   string
	AccessPoint string
	NodeUID     string
}

// Volume — том хранилища.
type Volume struct {
	Unit
	StorageUID string
}

// Binding — привязка камеры к хранилищу.
type Binding struct {
	StorageUID string
	CameraRef  string
	Props      map[string]any
}

// Replication — репликация одной камеры в хранилище-приёмник.
type Replication struct {
	UID          string
	StorageUID   string
	CameraRef    string
	Origin       string
	BackupSource string
	Props        map[string]any
}

// Detector — серверный детектор камеры на узле.
type Detector struct {
	Unit
	NodeUID    string
	CameraRef  string
	Groups     []string
	ConfigETag string
	// UnitType — тип пакета NGP; пусто — AVDetector. AppDataDetector — поддетектор трекера (П-С-137).
	UnitType string `json:",omitempty"`
}

// ExportGrantState — права выгрузки из fixturePatch.stand.exportGrant.
type ExportGrantState struct {
	Allowed          *bool   `json:"allowed,omitempty"`
	PasswordRequired *bool   `json:"passwordRequired,omitempty"`
	PrivacyForced    *bool   `json:"privacyForced,omitempty"`
	Refusal          *string `json:"refusal,omitempty"`
}

// StandState — служебные счётчики стенда из набора.
type StandState struct {
	Unread       int               `json:"unread"`
	SummaryOff   bool              `json:"summaryOff"`
	KeepDenied   bool              `json:"keepDenied"`
	ExportGrant  *ExportGrantState `json:"exportGrant,omitempty"`
	ExportDenied []string          `json:"exportDenied,omitempty"`
	OtherCluster map[string]string `json:"otherCluster,omitempty"`
	ExportFail   map[string]string `json:"exportFail,omitempty"`
	// SharedKV — записи, которые подделка кладёт в SharedKV при загрузке набора и после сброса
	// (свой набор A10: прошлый итог поиска). Ключ и префикс — как в запросе Commit.
	SharedKV []SharedKVSeed `json:"sharedKV,omitempty"`
}

// SharedKVSeed — запись SharedKV набора: префикс и ключ Commit, значение — JSON как есть.
type SharedKVSeed struct {
	Prefix string          `json:"prefix"`
	Key    string          `json:"key"`
	Value  json.RawMessage `json:"value"`
}

// NetworkDevice — строка network набора, видимая поиском выбранных узлов.
type NetworkDevice struct {
	DomainIDs []string
	ServerIDs []string
	Category  string
	Type      string
	IP        string
	Port      uint32
	MAC       string
	Vendor    string
	Model     string
	Firmware  string
	Driver    string
	Support   string
}

// FixturePasswordPolicy — reference.access.passwordPolicy набора.
type FixturePasswordPolicy struct {
	MinLength int64 `json:"minLength"`
	Letter    bool  `json:"letter"`
	Digit     bool  `json:"digit"`
	NotLogin  bool  `json:"notLogin"`
}

// Store — данные поддельного NGP, разобранные из набора.
type Store struct {
	Users              []User
	Roles              []Role
	AdminFixtureRoleID string
	// PasswordPolicy — reference.access.passwordPolicy набора: из неё политика паролей подделки (В-142).
	PasswordPolicy    *FixturePasswordPolicy
	Timezone          string
	MeUserID          string
	Domain            string // имя домена из набора
	DomainDisplayName string // изменяемое display_name домена; при загрузке равно Domain

	Units    []Unit
	byUID    map[string]Unit
	byServer map[string][]Unit // камеры по uid сервера

	Folders          []Folder
	Memberships      []Membership
	Cameras          []Camera
	Storages         []Storage
	EmbeddedStorages []EmbeddedStorage
	Volumes          []Volume
	Bindings         []Binding
	Replications     []Replication
	Detectors        []Detector
	FreeNodes        []Unit
	Hidden           map[string]bool
	Stand            StandState
	DeviceModels     map[string][]string
	Network          []NetworkDevice
	Licenses         []License
	Files            []FoundFile // файлы и папки томов вне конфигурации (findVolumes)
	PosDevices       []PosDevice // кассы: DeviceIpint с TextEventSource (X9)
	journal          []journalRecord
	// HistoryBegin — начало записи StorageSource привязки по depthDays набора, мс NGP.
	HistoryBegin map[string]int64
	depthDays    map[string]float64 // status.observed.depthDays камер набора
	// channels — сколько первых камер набора стоят на одном устройстве; 0 и 1 — у каждой своё.
	channels    int
	revision    uint64
	detectorSeq uint64
	sharedETags map[string]string
}

type fixtureRole struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Comment       string `json:"comment"`
	LoginSchedule int    `json:"loginSchedule"`
	Supervision   struct {
		RoleID *string `json:"roleId"`
		Login  bool    `json:"login"`
		Export bool    `json:"export"`
	} `json:"supervision"`
	Global struct {
		Unrestricted bool            `json:"unr"`
		Features     []string        `json:"feat"`
		UR           string          `json:"ur"`
		Map          string          `json:"map"`
		Alert        string          `json:"alert"`
		Bookmark     string          `json:"bm"`
		Depth        uint64          `json:"depth"`
		Restrictions map[string]bool `json:"restr"`
	} `json:"global"`
	KindAccess   map[string]string            `json:"kindAccess"`
	FolderAccess map[string]map[string]string `json:"folderAccess"`
	ObjectAccess map[string]map[string]string `json:"objectAccess"`
}

type fixtureFile struct {
	Timezone   string                `json:"timezone"`
	CapturedAt string                `json:"capturedAt"`
	Journal    []fixtureJournalEntry `json:"journal"`
	Reference  struct {
		Capabilities struct {
			Features []string `json:"features"`
		} `json:"capabilities"`
		Access struct {
			Features       []string               `json:"features"`
			Levels         map[string][]string    `json:"levels"`
			Restrictions   []string               `json:"restrictions"`
			Plugins        []string               `json:"plugins"`
			LoginSchedules []int                  `json:"loginSchedules"`
			PasswordPolicy *FixturePasswordPolicy `json:"passwordPolicy"`
			// PolicyFields — reference.access.policyFields набора (контракт 0.90.0); nil — поля нет.
			PolicyFields *[]string `json:"policyFields,omitempty"`
		} `json:"access"`
	} `json:"reference"`
	Units []struct {
		UID        string         `json:"uid"`
		Kind       string         `json:"kind"`
		Name       string         `json:"name"`
		ParentID   string         `json:"parentId"`
		Folders    []string       `json:"folders"`
		Properties map[string]any `json:"properties"`
		Status     struct {
			Link     string `json:"link"`
			Observed struct {
				Disks     []any    `json:"disks"`
				DepthDays *float64 `json:"depthDays"`
			} `json:"observed"`
		} `json:"status"`
	} `json:"units"`
	Access struct {
		Roles []fixtureRole `json:"roles"`
		Users []struct {
			ID             string   `json:"id"`
			Login          string   `json:"login"`
			Name           string   `json:"name"`
			Email          string   `json:"email"`
			Enabled        bool     `json:"enabled"`
			RoleIDs        []string `json:"roleIds"`
			ExpiresDate    string   `json:"expiresDate"`
			WebSessions    int32    `json:"webSessions"`
			MobileSessions int32    `json:"mobileSessions"`
			// HasPassword, PasswordByAdmin — признаки паролей для засева SharedKV (access_seed.go).
			HasPassword     bool `json:"hasPassword"`
			PasswordByAdmin bool `json:"passwordByAdmin"`
			// LockedUntil — срок блокировки RFC 3339 (тесты разблокировки задают его fixturePatch).
			LockedUntil string `json:"lockedUntil"`
		} `json:"users"`
		History []json.RawMessage `json:"history"`
	} `json:"access"`
	Me struct {
		UserID string `json:"userId"`
	} `json:"me"`
	Network []struct {
		DomainIDs []string `json:"domainIds"`
		ServerIDs []string `json:"serverIds"`
		Category  string   `json:"category"`
		Type      string   `json:"type"`
		IP        string   `json:"ip"`
		Port      uint32   `json:"port"`
		MAC       string   `json:"mac"`
		Vendor    string   `json:"vendor"`
		Model     string   `json:"model"`
		Firmware  string   `json:"firmware"`
		Driver    string   `json:"driver"`
		Support   string   `json:"support"`
	} `json:"network"`
	Licenses []struct {
		Kind  string `json:"kind"`
		Used  int32  `json:"used"`
		Total int32  `json:"total"`
	} `json:"licenses"`
	Stand struct {
		HiddenIDs    []string          `json:"hiddenIds"`
		Unread       int               `json:"unread"`
		SummaryOff   bool              `json:"summaryOff"`
		MultiChannel bool              `json:"multiChannel"`
		Channels     int               `json:"channels"`
		KeepDenied   bool              `json:"keepDenied"`
		ExportGrant  *ExportGrantState `json:"exportGrant"`
		ExportDenied []string          `json:"exportDenied"`
		OtherCluster map[string]string `json:"otherCluster"`
		ExportFail   map[string]string `json:"exportFail"`
		SharedKV     []SharedKVSeed    `json:"sharedKV"`
	} `json:"stand"`
	// Kinds — описания видов набора. Модели производителя с 0.30.0 лежат в схеме вида камеры:
	// allOf [{if: {properties: {vendor: {const}}}, then: {properties: {model: {examples}}}}].
	Kinds []struct {
		Kind   string `json:"kind"`
		Schema struct {
			AllOf []struct {
				If struct {
					Properties struct {
						Vendor struct {
							Const string `json:"const"`
						} `json:"vendor"`
					} `json:"properties"`
				} `json:"if"`
				Then struct {
					Properties struct {
						Model struct {
							Examples []string `json:"examples"`
						} `json:"model"`
					} `json:"properties"`
				} `json:"then"`
			} `json:"allOf"`
		} `json:"schema"`
	} `json:"kinds"`
}

// LoadFixture применяет JSON Merge Patch (RFC 7396) к набору и разбирает результат.
// Пустой patch — без наложения.
func LoadFixture(fixture, patch []byte) (*Store, error) {
	return LoadFixtureLayers(fixture, patch)
}

// LoadFixtureLayers применяет JSON Merge Patch последовательно: каждый следующий слой идёт поверх прежнего.
func LoadFixtureLayers(fixture []byte, patches ...[]byte) (*Store, error) {
	return loadFixtureAt(time.Now(), fixture, patches...)
}

// loadFixtureAt — LoadFixtureLayers с явным моментом загрузки: от него сдвигаются даты набора.
func loadFixtureAt(now time.Time, fixture []byte, patches ...[]byte) (*Store, error) {
	var doc any
	if err := json.Unmarshal(fixture, &doc); err != nil {
		return nil, fmt.Errorf("набор: %w", err)
	}
	for _, patch := range patches {
		if len(bytes.TrimSpace(patch)) == 0 {
			continue
		}
		var p any
		if err := json.Unmarshal(patch, &p); err != nil {
			return nil, fmt.Errorf("патч: %w", err)
		}
		doc = mergePatch(doc, p)
	}
	if err := checkFixtureRoles(doc); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	var f fixtureFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("набор после патча: %w", err)
	}
	st := &Store{
		depthDays: map[string]float64{},
		Timezone:  f.Timezone,
		MeUserID:  f.Me.UserID,
		byUID:     map[string]Unit{},
		byServer:  map[string][]Unit{},
		Stand: StandState{
			Unread: f.Stand.Unread, SummaryOff: f.Stand.SummaryOff, KeepDenied: f.Stand.KeepDenied,
			ExportGrant: f.Stand.ExportGrant, ExportDenied: f.Stand.ExportDenied,
			OtherCluster: f.Stand.OtherCluster, ExportFail: f.Stand.ExportFail,
			SharedKV: f.Stand.SharedKV,
		},
		DeviceModels: map[string][]string{},
		channels:     f.Stand.Channels,
	}
	if f.Stand.MultiChannel && st.channels < 2 {
		st.channels = 2
	}
	for _, kind := range f.Kinds {
		if kind.Kind != "camera" {
			continue
		}
		for _, branch := range kind.Schema.AllOf {
			vendor, models := branch.If.Properties.Vendor.Const, branch.Then.Properties.Model.Examples
			if vendor != "" && len(models) > 0 {
				st.DeviceModels[vendor] = append([]string(nil), models...)
			}
		}
	}
	for _, role := range f.Access.Roles {
		if role.Global.Unrestricted {
			st.AdminFixtureRoleID = role.ID
			break
		}
	}
	// Записи прав идут первыми: stand.sharedKV набора или патча может их заменить.
	seeds, err := accessSeeds(&f, st.AdminFixtureRoleID)
	if err != nil {
		return nil, err
	}
	st.Stand.SharedKV = append(seeds, st.Stand.SharedKV...)
	st.PasswordPolicy = f.Reference.Access.PasswordPolicy
	// Даты набора сдвигаются на «сейчас − capturedAt» (../consolem/api/BACKEND.md:546). «Сейчас» — момент
	// загрузки набора (сброса), а не старт процесса: иначе сдвиг отстаёт на возраст стенда. Начало записи
	// архивов считается от historyBase.
	shift := time.Duration(0)
	if captured, err := time.Parse(time.RFC3339, f.CapturedAt); err == nil {
		shift = now.Sub(captured)
	}
	for _, u := range f.Access.Users {
		roleIDs := append([]string(nil), u.RoleIDs...)
		for i, id := range roleIDs {
			if id == st.AdminFixtureRoleID {
				roleIDs[i] = builtinAdminRole
			}
		}
		st.Users = append(st.Users, User{
			ID: u.ID, Login: u.Login, Name: u.Name, Email: u.Email, Enabled: u.Enabled,
			RoleIDs: roleIDs, DateExpires: dateExpires(u.ExpiresDate), LockedTill: lockedTill(u.LockedUntil, shift), WebSessions: u.WebSessions, MobileSessions: u.MobileSessions,
		})
	}
	for _, found := range f.Network {
		st.Network = append(st.Network, NetworkDevice{
			DomainIDs: found.DomainIDs, ServerIDs: found.ServerIDs, Category: found.Category, Type: found.Type,
			IP: found.IP, Port: found.Port, MAC: found.MAC, Vendor: found.Vendor, Model: found.Model,
			Firmware: found.Firmware, Driver: found.Driver, Support: found.Support,
		})
	}
	for _, license := range f.Licenses {
		st.Licenses = append(st.Licenses, License{Kind: license.Kind, Used: license.Used, Total: license.Total})
	}
	for _, u := range f.Units {
		unit := Unit{UID: u.UID, Kind: u.Kind, Name: u.Name, ParentID: u.ParentID, Folders: u.Folders, Props: u.Properties, Link: u.Status.Link}
		if u.Kind == "camera" && u.Status.Observed.DepthDays != nil {
			st.depthDays[u.UID] = *u.Status.Observed.DepthDays
		}
		if u.Kind == "server" && len(u.Status.Observed.Disks) > 0 {
			// Диски сервера из набора — корни ListDirectory этого узла (fakeRoots).
			if unit.Props == nil {
				unit.Props = map[string]any{}
			}
			unit.Props[serverDisksProp] = u.Status.Observed.Disks
		}
		st.Units = append(st.Units, unit)
		st.byUID[u.UID] = unit
		if u.Kind == "domain" && st.Domain == "" {
			st.Domain = u.Name
		}
	}
	st.DomainDisplayName = st.Domain
	for _, u := range st.Units {
		if u.Kind == "camera" {
			if sid, _ := u.Props["serverId"].(string); sid != "" {
				st.byServer[sid] = append(st.byServer[sid], u)
			}
		}
	}
	if err := st.buildTree(f.Stand.HiddenIDs); err != nil {
		return nil, err
	}
	if err := st.seedJournal(f.Journal, shift); err != nil {
		return nil, err
	}
	st.seedFoundFiles()
	st.seedPosDevices()
	st.loadAccessRoles(f.Access.Roles)
	return st, nil
}

const defaultGroupID = "e2f20843-7ce5-d04c-8a4f-826e8b16d39c"

func deviceProperties(cameraProps map[string]any) map[string]any {
	props := map[string]any{}
	for _, key := range []string{"firmware", "user", "password"} {
		if value, ok := cameraProps[key]; ok {
			props[key] = value
		}
	}
	// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator_DeviceProperties.cpp:112-113, :117-118, :135.
	for _, names := range [][2]string{
		{"mac", "mac_address"},
		{"lat", "geoLocationLatitude"},
		{"lon", "geoLocationLongitude"},
		{"azimuth", "geoLocationAzimuth"},
	} {
		if value, ok := cameraProps[names[0]]; ok {
			props[names[1]] = value
		}
	}
	return props
}

// fixtureBindingProperties — привязка набора. NGP отдаёт stream_index всегда, без выбора — основной поток:
// ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:650-660.
func fixtureBindingProperties(camera Camera, record map[string]any) map[string]any {
	props := bindingProperties(record)
	stream, _ := record["stream"].(string)
	if stream == "" && len(camera.Streams) > 0 {
		stream, _ = camera.Streams[0].Props["streamId"].(string)
	}
	if stream != "" {
		props["stream_index"] = stream
	}
	return props
}

func bindingProperties(cameraProps map[string]any) map[string]any {
	props := map[string]any{}
	// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:586-621 — свойства ArchiveContext.
	for _, names := range [][2]string{
		{"retentionDays", "day_depth"},
		{"preRecordSec", "prerecord_sec"},
		{"stream", "streaming_id"},
	} {
		if value, ok := cameraProps[names[0]]; ok {
			props[names[1]] = value
		}
	}
	// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:582-586 — привязка всегда содержит constant_recording.
	props["constant_recording"] = cameraProps["recordMode"] == "always"
	return props
}

func fixturePrivacyMasks(channelUID string, value any) []PrivacyMask {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	var masks []PrivacyMask
	for itemIndex, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		points, ok := object["points"].([]any)
		if !ok {
			continue
		}
		seed := sha256.Sum256([]byte(fmt.Sprintf("%s/%d", channelUID, itemIndex)))
		mask := PrivacyMask{UID: channelUID + "/PrivacyMask." + formatPrivacyMaskUUID([16]byte(seed[:16]))}
		for _, value := range points {
			point, ok := value.([]any)
			if !ok || len(point) != 2 {
				continue
			}
			x, xOK := point[0].(float64)
			y, yOK := point[1].(float64)
			if xOK && yOK {
				mask.Points = append(mask.Points, [2]float64{x, y})
			}
		}
		masks = append(masks, mask)
	}
	return masks
}

func newPrivacyMaskUUID() string {
	// NGP: ../ngp.axxon/BL/NativeBL/VisualElementHelper.cpp:1445-1456 — UUID маски выдаёт сервер.
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		panic(err)
	}
	return formatPrivacyMaskUUID(value)
}

func formatPrivacyMaskUUID(value [16]byte) string {
	value[6] = value[6]&0x0f | 0x40
	value[8] = value[8]&0x3f | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		value[0:4], value[4:6], value[6:8], value[8:10], value[10:16])
}

func (st *Store) buildTree(hiddenIDs []string) error {
	st.Hidden = map[string]bool{}
	folders := map[string]bool{}
	parents := map[string]string{}
	for _, u := range st.Units {
		if u.Kind == "folder" {
			folders[u.UID] = true
			parents[u.UID] = u.ParentID
		}
	}
	for _, u := range st.Units {
		if u.Kind != "folder" {
			continue
		}
		seen := map[string]bool{}
		for current := u.UID; folders[current]; current = parents[current] {
			if seen[current] {
				return fmt.Errorf("набор: цикл родителей папок у %s", u.UID)
			}
			seen[current] = true
		}
	}
	for _, u := range st.Units {
		if u.Kind != "folder" {
			continue
		}
		parent := u.ParentID
		if parent == "" || !folders[parent] {
			// NGP: ../ngp.axxon/BL/NativeBL/ConfiguratorUtils.cpp:22 — корневая группа Default.
			parent = defaultGroupID
		}
		st.Folders = append(st.Folders, Folder{Unit: u, Parent: parent})
	}

	allocated := map[string]bool{}
	firstAllocated := ""
	for _, u := range st.Units {
		if u.Kind != "server" {
			continue
		}
		isAllocated, _ := u.Props["allocated"].(bool)
		if isAllocated {
			allocated[u.UID] = true
			if firstAllocated == "" {
				firstAllocated = u.UID
			}
		} else {
			// UNVERIFIED: allocated=false означает нераспределённый узел; источник — Н-12.
			st.FreeNodes = append(st.FreeNodes, u)
		}
	}

	streamsByCamera := map[string][]Stream{}
	streamNumbers := map[string]int{}
	for _, u := range st.Units {
		if u.Kind != "stream" {
			continue
		}
		streamNumbers[u.ParentID]++
		number := streamNumbers[u.ParentID]
		if explicit, ok := u.Props["stream_index"].(float64); ok {
			number = int(explicit)
		}
		fps, _ := u.Props["fps"].(float64)
		res, _ := u.Props["res"].(string)
		codec, _ := u.Props["codec"].(string)
		// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:199-212, :228-262 — номер и параметры потока.
		streamsByCamera[u.ParentID] = append(streamsByCamera[u.ParentID], Stream{
			Unit: u, Number: number, FPS: int32(fps), Res: res, Codec: codec, Enabled: true,
		})
	}

	cameraByAP := map[string]Camera{}
	deviceNumbers := map[string]int{}
	for _, u := range st.Units {
		if u.Kind != "camera" {
			continue
		}
		nodeUID, _ := u.Props["serverId"].(string)
		deviceNumbers[nodeUID]++
		// UNVERIFIED: номер DeviceIpint — порядковый номер камеры на сервере в порядке набора (ADR-017).
		deviceUID := fmt.Sprintf("hosts/%s/DeviceIpint.%d", nodeUID, deviceNumbers[nodeUID])
		sharedDevice := len(st.Cameras) >= 1 && len(st.Cameras) < st.channels
		if sharedDevice {
			// UNVERIFIED: fixturePatch stand.multiChannel связывает первые две камеры для T-01б,
			// stand.channels — первые N камер для замера edge (план 2.1, раздел 5).
			deviceUID = st.Cameras[0].DeviceUID
		}
		// UNVERIFIED: VideoAP камеры — uid набора (ADR-017).
		ptz, _ := u.Props["ptz"].(bool)
		camera := Camera{
			Unit: u, DeviceUID: deviceUID, VideoAP: u.UID, NodeUID: nodeUID,
			Streams: streamsByCamera[u.UID], DeviceProps: deviceProperties(u.Props), Telemetry: ptz,
			// Б1-2: номер одноканальной камеры — display_id устройства; сырое display_id канала после
			// сброса стенда пустое (docs/dev-notes/работа/b12_rp03_expand_stand.out.txt:2-9).
			ChannelProps: map[string]any{"display_name": u.Name},
		}
		camera.PrivacyMasks = fixturePrivacyMasks(videoChannelUID(camera), u.Props["privacyMasks"])
		if sharedDevice {
			camera.ChannelNumber = len(st.Cameras)
			camera.DeviceProps = st.Cameras[0].DeviceProps
			// З2-1: на стенде сохранённое display_id каналов регистратора пустое, NGP подставляет номер канала
			// (docs/dev-notes/работа/stand_z2_multi.out.txt:14-17).
			camera.MultiChannel = true
			delete(camera.ChannelProps, "display_id")
			first := &st.Cameras[0]
			first.MultiChannel = true
			delete(first.ChannelProps, "display_id")
			cameraByAP[first.VideoAP] = *first
			camera.DeviceDisplayID, _ = first.Props["identifier"].(string)
		}
		if len(st.Cameras) == 0 {
			// UNVERIFIED: первый микрофон — тестовый сосед камеры по пакету DeviceIpint для сценария T-03.
			camera.MicrophoneName = "Микрофон"
		}
		seenGroups := map[string]bool{}
		for _, groupID := range u.Folders {
			// NGP: ../ngp.axxon/BL/NativeBL/ComponentConverter.cpp:254-260 — несуществующие группы отбрасываются.
			if folders[groupID] && !seenGroups[groupID] {
				seenGroups[groupID] = true
				camera.GroupIDs = append(camera.GroupIDs, groupID)
			}
		}
		// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:88-89 — камера всегда входит в Default.
		camera.GroupIDs = append(camera.GroupIDs, defaultGroupID)
		for _, groupID := range camera.GroupIDs {
			st.Memberships = append(st.Memberships, Membership{GroupID: groupID, VideoAP: camera.VideoAP})
		}
		st.Cameras = append(st.Cameras, camera)
		cameraByAP[camera.VideoAP] = camera
	}

	embeddedDevices := map[string]bool{}
	for _, camera := range st.Cameras {
		if embeddedDevices[camera.DeviceUID] || !hasEmbeddedStorageModel(camera) {
			continue
		}
		// Стенд: docs/dev-notes/работа/stand_edge.out.txt:24-30 — модель создаёт хранилище в исходном пакете устройства.
		st.EmbeddedStorages = append(st.EmbeddedStorages, newEmbeddedStorage(camera))
		embeddedDevices[camera.DeviceUID] = true
	}

	storageByUID := map[string]Storage{}
	for _, u := range st.Units {
		if !strings.HasPrefix(u.Kind, "archive.") {
			continue
		}
		nodeUID := u.ParentID
		if !allocated[nodeUID] {
			// UNVERIFIED: хранилище без узла кладём на первый распределённый сервер; у NGP оно всегда под узлом.
			// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:799-808.
			nodeUID = firstAllocated
		}
		storage := Storage{Unit: u, NodeUID: nodeUID}
		props := make(map[string]any, len(u.Props)+2)
		for k, v := range u.Props {
			props[k] = v
		}
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:919-929 — имена свойств storage_type и day_depth.
		props["storage_type"] = u.Props["storage"]
		props["day_depth"] = u.Props["retentionDays"]
		storage.Props = props
		st.Storages = append(st.Storages, storage)
		storageByUID[u.UID] = storage
	}
	for _, u := range st.Units {
		if u.Kind != "volume" {
			continue
		}
		storage, ok := storageByUID[u.ParentID]
		if !ok {
			continue
		}
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:799-808 — ArchiveVolume находится под хранилищем.
		volume := Volume{Unit: u, StorageUID: storage.UID}
		volume.Props = fixtureVolumeProps(u.Props, storage.Props)
		if storage.Kind == "archive.network" {
			props := volume.Props
			// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1923-1927 — учётная запись в свойствах тома.
			// UNVERIFIED: fake-user и fake-volume-secret — фиксированные значения для теста ADR-018.
			props["user"] = "fake-user"
			props["password"] = "fake-volume-secret"
			volume.Props = props
		}
		st.Volumes = append(st.Volumes, volume)
	}

	for _, camera := range st.Cameras {
		// UNVERIFIED: archiveId — основная привязка, затем идут extraArchives; порядок основной — Н-16.
		if storageUID, _ := camera.Props["archiveId"].(string); storageUID != "" {
			if _, ok := storageByUID[storageUID]; ok {
				// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:694-723 — camera_ref хранит точку доступа камеры.
				st.Bindings = append(st.Bindings, Binding{
					StorageUID: storageUID, CameraRef: camera.VideoAP, Props: fixtureBindingProperties(camera, camera.Props),
				})
				if days, ok := st.depthDays[camera.UID]; ok {
					st.seedHistoryBegin(st.Bindings[len(st.Bindings)-1], days)
				}
			}
		}
		extra, _ := camera.Props["extraArchives"].([]any)
		for _, item := range extra {
			entry, _ := item.(map[string]any)
			storageUID, _ := entry["archiveId"].(string)
			if _, ok := storageByUID[storageUID]; ok && storageUID != "" {
				st.Bindings = append(st.Bindings, Binding{
					StorageUID: storageUID, CameraRef: camera.VideoAP, Props: fixtureBindingProperties(camera, entry),
				})
				if days, ok := entry["depthDays"].(float64); ok {
					st.seedHistoryBegin(st.Bindings[len(st.Bindings)-1], days)
				}
			}
		}
	}

	for _, u := range st.Units {
		if u.Kind != "det" {
			continue
		}
		camera, ok := cameraByAP[u.ParentID]
		if !ok {
			continue
		}
		groups := []string(nil)
		// NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:153-178 — имена групп детекторов.
		switch u.Props["detectorKind"] {
		case "motion":
			groups = []string{"DG_MOTION_DETECTOR"}
		case "lpr":
			groups = []string{"DG_LPR_DETECTOR"}
		}
		// NGP: ../ngp.axxon/BL/NativeBL/NodesConfigurator.cpp:173-182 — AVDetector является ребёнком узла.
		// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:3138-3139 — traits.camera_ref ссылается на камеру.
		st.Detectors = append(st.Detectors, Detector{Unit: u, NodeUID: camera.NodeUID, CameraRef: camera.VideoAP, Groups: groups})
	}

	// UNVERIFIED: stand.hiddenIds — служебное поле набора, аналога в NGP нет.
	for _, uid := range hiddenIDs {
		if _, ok := cameraByAP[uid]; ok {
			st.Hidden[uid] = true
		}
	}
	return nil
}

// CountByKind — число объектов набора по видам.
func (st *Store) CountByKind() map[string]int {
	c := map[string]int{}
	for _, u := range st.Units {
		c[u.Kind]++
	}
	return c
}

// mergePatch — JSON Merge Patch, RFC 7396: null удаляет поле, объекты сливаются,
// всё остальное (в том числе массивы) заменяется целиком.
func mergePatch(target, patch any) any {
	p, ok := patch.(map[string]any)
	if !ok {
		return patch
	}
	t, ok := target.(map[string]any)
	if !ok {
		t = map[string]any{}
	}
	for k, v := range p {
		if v == nil {
			delete(t, k)
			continue
		}
		t[k] = mergePatch(t[k], v)
	}
	return t
}

// historyBase — начало записи архивов: одна база на процесс, между сбросами набора глубина не сдвигается.
var historyBase = time.Now()

// seedHistoryBegin запоминает начало записи источника привязки: «depthDays суток назад» от historyBase.
func (st *Store) seedHistoryBegin(binding Binding, days float64) {
	if st.HistoryBegin == nil {
		st.HistoryBegin = map[string]int64{}
	}
	begin := historyBase.Add(-time.Duration(days * float64(24*time.Hour)))
	st.HistoryBegin[bindingSourceAccessPoint(binding)] = historyMilliseconds(begin)
}
