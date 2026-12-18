package access

import (
	"encoding/json"

	"configurator-backend/internal/ngp"
)

// Change — одна строка AccessChange. Value остаётся сырым JSON до проверки kind.
type Change struct {
	Kind  string          `json:"kind"`
	ID    string          `json:"id"`
	Op    string          `json:"op"`
	Value json.RawMessage `json:"value"`
}

// ApplyRequest — AccessApplyRequest. История передаётся сырым JSON и очищается от неизвестных полей
// перед SharedKV, поэтому парольные поля клиента в неё не попадают.
type ApplyRequest struct {
	DryRun        bool              `json:"dryRun"`
	Version       string            `json:"version"`
	Changes       []Change          `json:"changes"`
	History       []json.RawMessage `json:"history"`
	CellHistory   []json.RawMessage `json:"cellHistory"`
	RetryClusters []string          `json:"retryClusters"`
	// RetryObjects — пары из Access.failedObjects (с 0.94.0). failedObjects бакенд не отдаёт, поэтому
	// любая пара для него незнакомая: повтора нет, только проверка формы и прав (К-67).
	RetryObjects []RetryObject `json:"retryObjects"`
}

// RetryObject — элемент AccessApplyRequest.retryObjects (C/api/openapi.json:14703-14722).
type RetryObject struct {
	RoleID   string `json:"roleId"`
	ObjectID string `json:"objectId"`
}

// NotApplied — права роли, которые не записаны на сервер кластера.
type NotApplied struct {
	Cluster  string `json:"cluster"`
	ServerID string `json:"serverId,omitempty"`
	RoleID   string `json:"roleId,omitempty"`
	Code     string `json:"code"`
}

// RoleSpread — расхождение прав роли на кластере (В-133).
type RoleSpread struct {
	Cluster string `json:"cluster"`
	State   string `json:"state"`
	At      string `json:"at,omitempty"`
}

// ApplyResult — AccessApplyResult. Version не сериализуется: HTTP ставит её в ETag.
type ApplyResult struct {
	Applied    bool         `json:"applied"`
	Access     *Snapshot    `json:"access"`
	NotApplied []NotApplied `json:"notApplied,omitempty"`
	Clusters   int          `json:"clusters,omitempty"`
	Version    string       `json:"-"`
}

type applyUser struct {
	ContractUser
	RoleIDs         []string `json:"roleIds"`
	CatalogID       *string  `json:"catalogId"`
	CreatedDate     string   `json:"createdDate"`
	LastLoginDate   *string  `json:"lastLoginDate"`
	Password        *string  `json:"password"`
	HasPassword     bool     `json:"hasPassword"`
	PasswordByAdmin bool     `json:"passwordByAdmin"`
	LockedUntil     *string  `json:"lockedUntil"`
	SyncedGroupID   *string  `json:"syncedGroupId"`
	// Поля возможностей accessPasswordChange и accessCatalogUsers (0.93.0, 0.96.0): бакенд их не
	// объявляет, поэтому только отклоняет (validateUnsupportedUser).
	MustChangePassword *bool           `json:"mustChangePassword"`
	OldPassword        *string         `json:"oldPassword"`
	LdapLink           json.RawMessage `json:"ldapLink"`
}

type applyObjectKey struct {
	role   string
	object string
}

type applyDraft struct {
	roles          map[string]ContractRole
	users          map[string]applyUser
	objects        map[string]map[string]map[string]string
	changedRoles   map[string]bool
	changedUsers   map[string]bool
	changedObjects map[applyObjectKey]bool
	passwords      map[string]string
}

type applyPlan struct {
	first       ngp.SecurityChange
	assignments ngp.SecurityChange
	passwords   []ngp.PasswordAssignment
	globalDown  map[string]ngp.GlobalPermissions
	globalUp    map[string]ngp.GlobalPermissions
	groupsDown  map[string]map[string]ngp.GroupPermissions
	groupsUp    map[string]map[string]ngp.GroupPermissions
	macrosDown  map[string]map[string]ngp.MacrosAccess
	macrosUp    map[string]map[string]ngp.MacrosAccess
	objectsDown map[string]map[string]ngp.ObjectsPermissions
	objectsUp   map[string]map[string]ngp.ObjectsPermissions
}

func newApplyPlan() applyPlan {
	return applyPlan{
		globalDown: map[string]ngp.GlobalPermissions{}, globalUp: map[string]ngp.GlobalPermissions{},
		groupsDown: map[string]map[string]ngp.GroupPermissions{}, groupsUp: map[string]map[string]ngp.GroupPermissions{},
		macrosDown: map[string]map[string]ngp.MacrosAccess{}, macrosUp: map[string]map[string]ngp.MacrosAccess{},
		objectsDown: map[string]map[string]ngp.ObjectsPermissions{}, objectsUp: map[string]map[string]ngp.ObjectsPermissions{},
	}
}

// SpreadRetry — желаемые объектные права одной роли на узле, сохранённые для retryClusters.
type SpreadRetry struct {
	RoleID     string                 `json:"roleId"`
	NativeRole string                 `json:"nativeRole"`
	Node       string                 `json:"node"`
	ServerID   string                 `json:"serverId"`
	Down       ngp.ObjectsPermissions `json:"down"`
	Up         ngp.ObjectsPermissions `json:"up"`
}

// SpreadRecord — значение SpreadKey. Паролей и данных пользователей здесь нет.
type SpreadRecord struct {
	V        int           `json:"v"`
	Cluster  string        `json:"cluster"`
	Failures []NotApplied  `json:"failures"`
	Retries  []SpreadRetry `json:"retries"`
	At       string        `json:"at,omitempty"`
}
