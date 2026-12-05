// Пакет index строит неизменяемый индекс объектов домена.
package index

// Snapshot — данные домена, полученные из NGP, без типов protobuf.
type Snapshot struct {
	Domain    Domain
	Nodes     []Node
	Devices   []Device
	Cameras   []Camera
	Groups    []Group
	Storages  []Storage
	Volumes   []Volume
	Bindings  []Binding
	Replicas  []Replica
	Detectors []Detector
	// TextSources — источники кассы: TextEventSource устройств без камер (план 2.1, X9).
	TextSources  []TextSource
	MissingNodes []string
	// ArchivesComplete — хранилища прочитаны полностью: видно хотя бы одно, ни одно не выпало,
	// выпавших узлов нет. Иначе группа archive хэша версии камеры — «неизвестно» (ADR-008, «Модель»).
	// Без FEATURE_ACCESS_ARCHIVES_SETUP NGP хранилищ не отдаёт (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:817).
	ArchivesComplete bool
	// KnownArchives — uid архивов, которых снимок не читал, но которые есть в индексе: чтение пачки событий
	// видит хранилища только своих серверов (П1-2).
	KnownArchives []string
}

type Domain struct {
	UID  string
	Name string
}

type Node struct {
	UID       string
	ID        string
	Name      string
	Allocated bool
	State     string
	// Properties — свойства платформы и журнала, прочитанные на сборке снимка (X12).
	Properties map[string]any
	// Disks — корни узла для томов (Т1-2); nil — корни не прочитаны.
	Disks []Disk
}

type Device struct {
	UID        string
	NodeUID    string
	Properties map[string]any
	SecretsSet map[string]bool
	// Full — устройство дочитано по uid: среди детей узла NGP отдаёт его укороченным, без user и
	// password (../ngp.axxon/BL/NativeBL/NodesConfigurator.cpp:162-170). Без Full группа device
	// хэша версии — «неизвестно», login и secrets.password не видны.
	Full bool
	// ETag — ревизия пакета DeviceIpint (ngp.Unit.ConfigETag): совпавший etag события пакета
	// пропускает точечное перечитывание (план «Большой домен», 3.3, п. 1 образца AxxonNext).
	ETag string
	// Embedded — встроенные хранилища из детей полного устройства (вид storage, X6).
	Embedded []EmbeddedStorage
	// TextSources — TextEventSource из детей полного устройства (вид eventsrc, X9).
	TextSources []TextSource
}

// EmbeddedStorage — хранилище устройства, которое не является серверным MultimediaStorage.
type EmbeddedStorage struct {
	UID         string
	AccessPoint string
	Name        string
	Properties  map[string]any
}

type Camera struct {
	AccessPoint       string
	DeviceID          string
	Name              string
	DisplayID         string
	IPAddress         string
	Port              int32
	Vendor            string
	Model             string
	GroupIDs          []string
	Enabled           bool
	Activated         bool
	Streams           []Stream
	PrivacyMasks      []PrivacyMask
	ChannelProperties map[string]any
	// ChannelLoaded — пакет видеоканалов прочитан и канал камеры в нём есть: группа channel полная.
	ChannelLoaded bool
	// ChannelUID — uid видеоканала NGP из пакета каналов; по нему пишутся name и identifier (план 1.1, раздел 3.2).
	ChannelUID           string
	Telemetry            bool
	TelemetryAccessPoint string
	TelemetryEnabled     bool
	PresetMax            int32
	// DefaultArchive — хранилище привязки с is_default из ListCameras/BatchGetCameras.
	DefaultArchive  string
	ArchiveBindings []ArchiveBindingState
}

// ArchiveBindingState — признак и точка источника реплики из доменной топологии (edgeProjection).
type ArchiveBindingState struct {
	StorageUID string
	Replica    bool
	Origin     string
}

// PrivacyMask — дочерний объект видеоканала; порядок сохраняется для сопоставления по позиции (В-72).
type PrivacyMask struct {
	UID    string
	Type   int32
	Points [][2]float64
}

type Stream struct {
	UID         string
	AccessPoint string
	DisplayName string
	DisplayID   string
	FPS         int32
	Number      int
	Properties  map[string]any
}

type Group struct {
	UID      string
	Name     string
	ParentID string
}

type Storage struct {
	UID           string
	NodeUID       string
	Name          string
	RetentionDays int
	Storage       string
	Encrypted     bool
	AccessPoint   string
	ETag          string
}

type Volume struct {
	UID        string
	StorageUID string
	Name       string
	Properties map[string]any
	SecretsSet map[string]bool
}

// Replica — Replication хранилища: камера и точка архива, из которого забирается запись.
type Replica struct {
	StorageUID string
	CameraRef  string
	Origin     string
}

// mergeReplicas переносит реплики в свойства привязок той же камеры и того же хранилища: так режим replica
// виден и полной сборке, и точечному перечитыванию хранилища.
func (s *Snapshot) mergeReplicas() {
	for _, replica := range s.Replicas {
		for i := range s.Bindings {
			binding := &s.Bindings[i]
			if binding.StorageUID != replica.StorageUID || binding.CameraRef != replica.CameraRef {
				continue
			}
			binding.Properties = cloneProperties(binding.Properties)
			if binding.Properties == nil {
				binding.Properties = map[string]any{}
			}
			binding.Properties["replicaSrc"] = true
			binding.Properties["origin"] = replica.Origin
			break
		}
	}
}

type Binding struct {
	// UID — uid привязки ArchiveContext в NGP; по нему loadFullBindings дочитывает свойства (СП-1).
	UID        string
	StorageUID string
	CameraRef  string
	Properties map[string]any
}

type Detector struct {
	UID         string
	Name        string
	CameraAP    string
	AccessPoint string
	Enabled     bool
	// Kind выводится из групп детектора ListCameras.
	Kind string
}

// Status — наблюдаемое состояние объекта; оно не входит в Version записи.
type Status struct {
	Link  string
	Fault string
}

// Entry — объект консоли и его связи внутри домена. Пустой ParentID означает null.
// Version считается от JSON записи индекса, а не от Unit контракта; это допустимо в 0.1 и подлежит пересмотру в 0.2.
// ExtraArchive — компактная строка дополнительного архива. Server хранит поля состояния,
// которые при PATCH сохраняются от прежней строки; обычная запись не выделяет эту карту.
type ExtraArchive struct {
	ArchiveID     string
	RecordMode    string
	Stream        string
	RetentionDays any
	PreRecordSec  any
	Decimation    string
	ReplicaFrom   any
	Server        map[string]any
}

type Entry struct {
	UID         string          `json:"uid"`
	NGPUID      string          `json:"ngpUid"`
	WriteUID    string          `json:"-"`
	Kind        string          `json:"kind"`
	Name        string          `json:"name"`
	ParentID    string          `json:"parentId"`
	DomainID    string          `json:"domainId"`
	Folders     []string        `json:"folders,omitempty"`
	Archives    []string        `json:"archives,omitempty"`
	Properties  map[string]any  `json:"properties"`
	Secrets     map[string]bool `json:"secrets,omitempty"`
	Unreachable bool            `json:"unreachable,omitempty"`
	Status      Status          `json:"-"`
	Version     string          `json:"-"`
	Order       int             `json:"-"`
	// TelemetryAccessPoint — точка TelemetryControl камеры из ListCameras; внешний uid из неё не строится.
	TelemetryAccessPoint string `json:"-"`
	// ArchiveAccessPoint — точка MultimediaStorage.N встроенного хранилища; у остальных объектов пусто.
	ArchiveAccessPoint string `json:"-"`
}

// TextSource — TextEventSource устройства NGP: источник строк кассы, вид eventsrc.
// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:1662-1686, :1797-1812.
type TextSource struct {
	UID       string
	DeviceUID string
	NodeUID   string
	Name      string
	Enabled   bool
}

// ExtraArchivesOf читает компактные строки из записи индекса.
func ExtraArchivesOf(entry Entry) []ExtraArchive {
	rows, _ := entry.Properties["extraArchives"].([]ExtraArchive)
	return rows
}

// ExtraArchivesProperty превращает компактные строки в объекты контракта на границе HTTP.
func ExtraArchivesProperty(rows []ExtraArchive) []any {
	if len(rows) == 0 {
		return nil
	}
	result := make([]any, len(rows))
	for i, row := range rows {
		values := map[string]any{"archiveId": row.ArchiveID}
		if row.RecordMode != "" {
			values["recordMode"] = row.RecordMode
		}
		if row.Stream != "" {
			values["stream"] = row.Stream
		}
		if row.RetentionDays != nil {
			values["retentionDays"] = row.RetentionDays
		}
		if row.PreRecordSec != nil {
			values["preRecordSec"] = row.PreRecordSec
		}
		if row.Decimation != "" {
			values["decimation"] = row.Decimation
		}
		if row.ReplicaFrom != nil || row.RecordMode == "replica" {
			values["replicaFrom"] = row.ReplicaFrom
		}
		for name, value := range row.Server {
			values[name] = value
		}
		result[i] = values
	}
	return result
}
