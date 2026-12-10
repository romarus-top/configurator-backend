// Пакет access — модель прав и пользователей поверх SecurityService NGP (план 3.2, раздел 3).
// Здесь — ключи и форма записей SharedKV, общие для сброса стенда (X17), снимка (X14) и
// протокола записи applyAccess (X15, ADR-030).
package access

import (
	"strings"

	"configurator-backend/internal/ngp"
)

// Ключи SharedKV под префиксом configurator/ (ADR-007).
const (
	// VersionKey — версия прав, хэши групп источников и захват (ADR-030, «Модель версии прав»).
	VersionKey = "access/version"
	// RolesMapKey — соответствие «uid набора → uid NGP» ролей, которые NGP хранит под своим uid:
	// встроенная роль «Администратор» с фиксированным UUID (В-136).
	RolesMapKey = "access/roles-map"
	// PasswordsKey — признаки hasPassword и passwordByAdmin пользователей: в NGP их нет (В-130).
	PasswordsKey = "access/passwords"
	// HistoryPrefix — записи history: HistoryPrefix + <время RFC 3339> + "-" + <id> (план 3.2, раздел 3.3).
	HistoryPrefix = "access/history/"
	// CellHistoryPrefix — записи cellHistory: CellHistoryPrefix + <время RFC 3339> + "-" + <id>.
	// Отдельный префикс не смешивает курсоры двух перечней и сохраняет сортировку новыми первыми.
	CellHistoryPrefix = "access/cell-history/"
	// SpreadKey — расхождение объектных прав и желаемые значения для retryClusters (В-133).
	// Cluster один на систему NGP: внешний uid домена. Retry хранит uid роли контракта, имя узла NGP,
	// внешний uid сервера и права только этого узла, поэтому повтор не перезаписывает остальные узлы.
	SpreadKey = "access/spread"
	// ReferenceKey — справочник access и capabilities.features текущего набора стенда. Без записи
	// проверка использует встроенный reference; сброс стенда пишет её, чтобы fixturePatch действовал
	// и на проверку applyAccess, а не только на набор поддельного NGP.
	ReferenceKey = "access/reference"
	// PolicyExtraKey — поля политики доступа без источника в NGP, которые хранит бакенд: twoFactor
	// (решение Р-2). Сброс стенда запись удаляет: политика возвращается к умолчанию «off».
	PolicyExtraKey = "access/policy-extra"
)

// BuiltinAdminRoleID — фиксированный UUID встроенной роли администратора NGP
// (docs/dev-notes/ngp-ответы-3.2.md:404, ../ngp.axxon/CIS/SecurityManagerCommon/include/SecurityManagerCommon/BasicTypes.h:422-430).
const BuiltinAdminRoleID = ngp.BuiltinAdminRoleID

// recordVersion — версия схемы записей RolesMapKey и PasswordsKey.
const recordVersion = 1

// RolesMap — значение RolesMapKey.
type RolesMap struct {
	V int `json:"v"`
	// Roles — uid набора → uid NGP.
	Roles map[string]string `json:"roles"`
}

// NewRolesMap возвращает запись текущей версии схемы.
func NewRolesMap(roles map[string]string) RolesMap { return RolesMap{V: recordVersion, Roles: roles} }

// PasswordFlags — признаки пароля одного пользователя (контракт: User.hasPassword, User.passwordByAdmin).
type PasswordFlags struct {
	HasPassword     bool `json:"hasPassword"`
	PasswordByAdmin bool `json:"passwordByAdmin"`
}

// Passwords — значение PasswordsKey.
type Passwords struct {
	V int `json:"v"`
	// Users — uid пользователя NGP → признаки.
	Users map[string]PasswordFlags `json:"users"`
}

// NewPasswords возвращает запись текущей версии схемы.
func NewPasswords(users map[string]PasswordFlags) Passwords {
	return Passwords{V: recordVersion, Users: users}
}

// HistoryKey — ключ записи истории. Время в RFC 3339 UTC сортируется как строка, поэтому
// перечень ключей по возрастанию — история по времени.
func HistoryKey(at, id string) string {
	return HistoryPrefix + strings.TrimSpace(at) + "-" + id
}
