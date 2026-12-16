package access

import (
	"fmt"
	"slices"
	"time"

	"configurator-backend/internal/ngp"
)

// Перевод роли и пользователя контракта в модель NGP по таблицам Н-144
// (docs/dev-notes/ngp-ответы-3.2.md:396-456). Нужен сбросу стенда (X17) и записи applyAccess (X15).

// ContractRole — роль контракта (схема Role, поля, которые переводятся в NGP).
type ContractRole struct {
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
		Unr   bool            `json:"unr"`
		Feat  []string        `json:"feat"`
		UR    string          `json:"ur"`
		Map   string          `json:"map"`
		Alert string          `json:"alert"`
		BM    string          `json:"bm"`
		Depth uint64          `json:"depth"`
		Restr map[string]bool `json:"restr"`
	} `json:"global"`
	KindAccess   map[string]string            `json:"kindAccess"`
	FolderAccess map[string]map[string]string `json:"folderAccess"`
	ObjectAccess map[string]map[string]string `json:"objectAccess"`
	// ScheduleID — Role.scheduleId контракта: расписание входа роли. Бакенд его не исполняет и
	// accessRoleSchedule не объявляет: непустое значение отклоняет validateCapabilities (Т10, РВ-7).
	// Поле нужно, чтобы json.Unmarshal его не терял; nil — null или поля нет.
	ScheduleID *string `json:"scheduleId,omitempty"`
}

// ContractUser — пользователь контракта (схема User, поля, которые переводятся в NGP).
type ContractUser struct {
	ID             string            `json:"id"`
	Login          string            `json:"login"`
	Name           string            `json:"name"`
	Email          string            `json:"email"`
	Enabled        bool              `json:"enabled"`
	ExpiresDate    *string           `json:"expiresDate"`
	RoleUntil      map[string]string `json:"roleUntil"`
	WebSessions    int32             `json:"webSessions"`
	MobileSessions int32             `json:"mobileSessions"`
}

// RoleNGP — роль контракта в модели NGP: дескриптор для ChangeConfig и глобальные права для
// SetGlobalPermissions. Пропуски — функции контракта без источника в NGP: их не записать.
type RoleNGP struct {
	Role    ngp.Role
	Global  ngp.GlobalPermissions
	Skipped []string
}

// featureCodes — код функции контракта → EFeatureAccess (имя enum без FEATURE_ACCESS_,
// ../ngp.axxon/BL/bl.grpc.proto/axxonsoft/bl/security/GlobalPermissions.proto:53-94).
// COMMENT в NGP не найден (Н-144): такая функция попадает в RoleNGP.Skipped.
var featureCodes = map[string]ngp.FeatureAccess{
	"DEVICES_SETUP": ngp.FeatureDevicesSetup, "ARCHIVES_SETUP": ngp.FeatureArchivesSetup,
	"DETECTORS_SETUP": ngp.FeatureDetectorsSetup, "USERS_RIGHTS_SETUP": ngp.FeatureUsersRightsSetup,
	"CHANGING_LAYOUTS": ngp.FeatureChangingLayouts, "EXPORT": ngp.FeatureExport,
	"LAYOUTS_TAB": ngp.FeatureLayoutsTab, "SETTINGS_SETUP": ngp.FeatureSettingsSetup,
	"MINMAX_BUTTON_ALLOWED": ngp.FeatureMinmaxButton, "SYSTEM_JOURNAL": ngp.FeatureSystemJournal,
	"DOMAIN_MANAGING_OPS": ngp.FeatureDomainManagingOps, "ADD_CAMERA_TO_LAYOUT_IN_MONITORING": ngp.FeatureAddCameraToLayout,
	"SEARCH": ngp.FeatureSearch, "EDIT_PTZ_PRESETS": ngp.FeatureEditPTZPresets,
	"PROGRAMMING_SETUP": ngp.FeatureProgrammingSetup, "WEB_UI_LOGIN": ngp.FeatureWebUILogin,
	"ALLOW_BUTTON_MENU_CAMERA": ngp.FeatureAllowButtonMenuCamera, "ALLOW_SHOW_TITLES": ngp.FeatureAllowShowTitles,
	"SHOW_ERROR_MESSAGES": ngp.FeatureShowErrorMessages, "IS_GUARD_ROLE": ngp.FeatureGuardRole,
	"ALLOW_DELETE_RECORDS": ngp.FeatureAllowDeleteRecords, "ALLOW_SHOW_PRIVACY_VIDEO_IN_ARCHIVE": ngp.FeatureShowPrivacyVideo,
	"ALLOW_SHOW_FACES_IN_LIVE": ngp.FeatureShowFacesInLive, "ALLOW_UNPROTECTED_EXPORT": ngp.FeatureAllowUnprotectedExport,
	"REALTIME_RECOGNITION_SETUP": ngp.FeatureRealtimeRecognitionSetup, "CONFIDENTIAL_BOOKMARKS": ngp.FeatureConfidentialBookmarks,
	"GROUP_PANEL": ngp.FeatureGroupPanel, "OBJECT_PANEL_AND_CAMERA_SEARCH_PANEL": ngp.FeatureObjectPanel,
}

var (
	mapLevels      = map[string]ngp.MapAccess{"FORBID": ngp.MapForbid, "VIEW": ngp.MapView, "SCALE": ngp.MapScale, "FULL": ngp.MapFull}
	alertLevels    = map[string]ngp.AlertAccess{"FORBID": ngp.AlertForbid, "VIEW": ngp.AlertView, "FULL": ngp.AlertFull}
	bookmarkLevels = map[string]ngp.BookmarkAccess{"NO": ngp.BookmarkNo, "CREATE": ngp.BookmarkCreate, "PROTECT": ngp.BookmarkProtect, "EDIT": ngp.BookmarkEdit}
	urLevels       = map[string]ngp.UserRightsSetupAccess{"NO": ngp.UserRightsNo, "DEV": ngp.UserRightsDevicesOnly, "ALL": ngp.UserRightsAll}
	cameraLevels   = map[string]ngp.CameraAccess{
		"FORBID": ngp.CameraForbid, "ONLY_ARCHIVE": ngp.CameraOnlyArchive, "MON_PROT": ngp.CameraMonitorProtection,
		"MON": ngp.CameraMonitoring, "ARCHIVE": ngp.CameraArchive, "ARCH_MANAGE": ngp.CameraArchiveManage, "FULL": ngp.CameraFull,
	}
	micLevels     = map[string]ngp.MicrophoneAccess{"FORBID": ngp.MicrophoneForbid, "MON": ngp.MicrophoneMonitoring, "FULL": ngp.MicrophoneFull}
	archiveLevels = map[string]ngp.ArchiveAccess{"FORBID": ngp.ArchiveForbid, "FULL": ngp.ArchiveFull}
	acfaLevels    = map[string]ngp.AcfaAccess{"FORBID": ngp.AcfaForbid, "VIEW": ngp.AcfaView, "MANAGE": ngp.AcfaManage, "CONF": ngp.AcfaConfigure}
	vwLevels      = map[string]ngp.VideowallAccess{"FORBID": ngp.VideowallForbid, "FULL": ngp.VideowallFull}
	pluginLevels  = map[string]ngp.PluginAccess{"FORBID": ngp.PluginForbid, "READ": ngp.PluginRead, "WRITE": ngp.PluginWrite}
	macroLevels   = map[string]ngp.MacrosAccess{"FORBID": ngp.MacrosForbid, "FULL": ngp.MacrosFull}
)

// level переводит уровень справочника; пустое значение — «не задано» (UNSPECIFIED).
func level[T ~int32](field, value string, levels map[string]T) (T, error) {
	if value == "" {
		return 0, nil
	}
	v, ok := levels[value]
	if !ok {
		return 0, fmt.Errorf("%s: уровень %q не переводится в NGP", field, value)
	}
	return v, nil
}

// RoleToNGP переводит роль контракта. uid — uid роли в NGP (встроенная роль — BuiltinAdminRoleID).
// Права на папки и объекты сюда не входят: их запись зависит от узла объекта и делается отдельно.
func RoleToNGP(role ContractRole, uid string) (RoleNGP, error) {
	if role.LoginSchedule != 0 {
		// Таблицы «код ↔ UUID расписания» нет (Н-144, П-С-111).
		return RoleNGP{}, fmt.Errorf("роль %s: loginSchedule=%d не переводится в NGP без таблицы расписаний", role.Name, role.LoginSchedule)
	}
	out := RoleNGP{Role: ngp.Role{ID: uid, Name: role.Name, Comment: role.Comment}}
	if s := role.Supervision; s.RoleID != nil && *s.RoleID != "" {
		if s.Login {
			out.Role.Supervisor = *s.RoleID
		}
		if s.Export {
			out.Role.ExportSupervisor = *s.RoleID
		}
	}
	if len(role.Global.Restr) > 0 {
		return RoleNGP{}, fmt.Errorf("роль %s: global.restr пока не переводится в NGP (X14)", role.Name)
	}
	g := &out.Global
	g.UnrestrictedAccess = ngp.UnrestrictedNo
	if role.Global.Unr {
		g.UnrestrictedAccess = ngp.UnrestrictedYes
	}
	var err error
	errs := []error{}
	set := func(e error) {
		if e != nil {
			errs = append(errs, e)
		}
	}
	g.MapsAccess, err = level("global.map", role.Global.Map, mapLevels)
	set(err)
	g.AlertAccess, err = level("global.alert", role.Global.Alert, alertLevels)
	set(err)
	g.BookmarkAccess, err = level("global.bm", role.Global.BM, bookmarkLevels)
	set(err)
	g.UserRightsSetupAccess, err = level("global.ur", role.Global.UR, urLevels)
	set(err)
	depth := role.Global.Depth
	g.ArchiveDepthHours = &depth
	k := role.KindAccess
	g.DefaultCameraAccess, err = level("kindAccess.cam", k["cam"], cameraLevels)
	set(err)
	g.DefaultMicrophoneAccess, err = level("kindAccess.mic", k["mic"], micLevels)
	set(err)
	g.DefaultArchiveAccess, err = level("kindAccess.arch", k["arch"], archiveLevels)
	set(err)
	g.DefaultAcfaAccess, err = level("kindAccess.acfa", k["acfa"], acfaLevels)
	set(err)
	g.DefaultVideowallAccess, err = level("kindAccess.vw", k["vw"], vwLevels)
	set(err)
	g.DefaultPluginAccess, err = level("kindAccess.plug", k["plug"], pluginLevels)
	set(err)
	g.DefaultMacrosAccess, err = level("kindAccess.macro", k["macro"], macroLevels)
	set(err)
	// spk, sens, relay, pos своих полей в NGP не имеют и наследуют права камеры (Н-144).
	for _, code := range role.Global.Feat {
		f, ok := featureCodes[code]
		if !ok {
			out.Skipped = append(out.Skipped, code)
			continue
		}
		if !slices.Contains(g.FeatureAccess, f) {
			g.FeatureAccess = append(g.FeatureAccess, f)
		}
	}
	if len(g.FeatureAccess) == 0 {
		// Пустой список при записи сохраняет прежний; очистка — FORBID_ALL
		// (../ngp.axxon/BL/NativeBL/PermissionsIO.cpp:819-850).
		g.FeatureAccess = []ngp.FeatureAccess{ngp.FeatureForbidAll}
	}
	if len(errs) > 0 {
		return RoleNGP{}, fmt.Errorf("роль %s: %w", role.Name, errs[0])
	}
	return out, nil
}

// ngpDateLayout — формат дат User в NGP (boost ISO, docs/dev-notes/стенд-3.2-пробы.md, locked_till).
const ngpDateLayout = "20060102T150405"

// UserToNGP переводит пользователя контракта. uid — uid пользователя в NGP.
// roleUntil и лимиты сессий NGP хранит иначе (запрос владельцу контракта, П-32-8): здесь они не
// переводятся, лимиты остаются по умолчанию NGP.
func UserToNGP(user ContractUser, uid string) (ngp.User, error) {
	out := ngp.User{ID: uid, Login: user.Login, Name: user.Name, Email: user.Email, Enabled: user.Enabled}
	if user.ExpiresDate != nil && *user.ExpiresDate != "" {
		at, err := time.Parse(time.DateOnly, *user.ExpiresDate)
		if err != nil {
			return ngp.User{}, fmt.Errorf("пользователь %s: expiresDate %q: %w", user.Login, *user.ExpiresDate, err)
		}
		out.DateExpires = at.Format(ngpDateLayout)
	}
	return out, nil
}
