// Пакет index строит неизменяемый индекс объектов домена.
package index

// Snapshot — данные домена, полученные из NGP, без типов protobuf.
type Snapshot struct {
	Domain       Domain
	Nodes        []Node
	Devices      []Device
	Cameras      []Camera
	Groups       []Group
	Storages     []Storage
	Volumes      []Volume
	Bindings     []Binding
	Detectors    []Detector
	MissingNodes []string
}

type Domain struct {
	UID  string
	Name string
}

type Node struct {
	UID       string
	Name      string
	Allocated bool
}

type Device struct {
	UID     string
	NodeUID string
}

type Camera struct {
	AccessPoint string
	DeviceID    string
	Name        string
	DisplayID   string
	IPAddress   string
	Port        int32
	Vendor      string
	Model       string
	GroupIDs    []string
	Enabled     bool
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
}

type Volume struct {
	UID        string
	StorageUID string
	Name       string
}

type Binding struct {
	StorageUID string
	CameraRef  string
}

type Detector struct {
	UID      string
	Name     string
	CameraAP string
	Enabled  bool
	// B6: вид серверного детектора из свойства NGP detector_type.
	Kind string
}

// Entry — объект консоли и его связи внутри домена. Пустой ParentID означает null.
// Version считается от JSON записи индекса, а не от Unit контракта; это допустимо в 0.1 и подлежит пересмотру в 0.2.
type Entry struct {
	UID         string         `json:"uid"`
	NGPUID      string         `json:"ngpUid"`
	Kind        string         `json:"kind"`
	Name        string         `json:"name"`
	ParentID    string         `json:"parentId"`
	DomainID    string         `json:"domainId"`
	Folders     []string       `json:"folders,omitempty"`
	Archives    []string       `json:"archives,omitempty"`
	Properties  map[string]any `json:"properties"`
	Unreachable bool           `json:"unreachable,omitempty"`
	Version     string         `json:"-"`
}
