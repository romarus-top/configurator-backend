package ngp

import "fmt"

type UnrestrictedAccess int32

const (
	UnrestrictedUnspecified UnrestrictedAccess = 0
	UnrestrictedNo          UnrestrictedAccess = 10
	UnrestrictedYes         UnrestrictedAccess = 20
)

type FeatureAccess int32

const (
	FeatureForbidAll                FeatureAccess = 0
	FeatureDevicesSetup             FeatureAccess = 1
	FeatureArchivesSetup            FeatureAccess = 2
	FeatureDetectorsSetup           FeatureAccess = 3
	FeatureUsersRightsSetup         FeatureAccess = 4
	FeatureChangingLayouts          FeatureAccess = 5
	FeatureExport                   FeatureAccess = 6
	FeatureLayoutsTab               FeatureAccess = 7
	FeatureSettingsSetup            FeatureAccess = 8
	FeatureMinmaxButton             FeatureAccess = 9
	FeatureSystemJournal            FeatureAccess = 10
	FeatureDomainManagingOps        FeatureAccess = 11
	FeatureAddCameraToLayout        FeatureAccess = 12
	FeatureSearch                   FeatureAccess = 13
	FeatureEditPTZPresets           FeatureAccess = 14
	FeatureProgrammingSetup         FeatureAccess = 15
	FeatureWebUILogin               FeatureAccess = 16
	FeatureAllowButtonMenuCamera    FeatureAccess = 18
	FeatureAllowShowTitles          FeatureAccess = 19
	FeatureShowErrorMessages        FeatureAccess = 20
	FeatureGuardRole                FeatureAccess = 21
	FeatureAllowDeleteRecords       FeatureAccess = 22
	FeatureShowPrivacyVideo         FeatureAccess = 23
	FeatureShowFacesInLive          FeatureAccess = 24
	FeatureAllowUnprotectedExport   FeatureAccess = 25
	FeatureRealtimeRecognitionSetup FeatureAccess = 26
	FeatureConfidentialBookmarks    FeatureAccess = 27
	FeatureGroupPanel               FeatureAccess = 28
	FeatureObjectPanel              FeatureAccess = 29
)

type MapAccess int32
type AlertAccess int32
type BookmarkAccess int32
type UserRightsSetupAccess int32
type CameraAccess int32
type MicrophoneAccess int32
type TelemetryPriority int32
type ArchiveAccess int32
type AcfaAccess int32
type VideowallAccess int32
type PluginAccess int32
type MacrosAccess int32
type PasswordComplexity int32
type SystemIntegrityReactionMode int32

const (
	MapUnspecified MapAccess = 0
	MapForbid      MapAccess = 10
	MapView        MapAccess = 20
	MapScale       MapAccess = 30
	MapFull        MapAccess = 40
)

const (
	AlertUnspecified AlertAccess = 0
	AlertForbid      AlertAccess = 10
	AlertView        AlertAccess = 20
	AlertFull        AlertAccess = 30
)

const (
	BookmarkUnspecified BookmarkAccess = 0
	BookmarkNo          BookmarkAccess = 10
	BookmarkCreate      BookmarkAccess = 20
	BookmarkProtect     BookmarkAccess = 30
	BookmarkEdit        BookmarkAccess = 40
)

const (
	UserRightsUnspecified UserRightsSetupAccess = 0
	UserRightsNo          UserRightsSetupAccess = 10
	UserRightsDevicesOnly UserRightsSetupAccess = 20
	UserRightsAll         UserRightsSetupAccess = 30
)

const (
	CameraUnspecified       CameraAccess = 0
	CameraForbid            CameraAccess = 10
	CameraOnlyArchive       CameraAccess = 15
	CameraMonitorProtection CameraAccess = 20
	CameraMonitoring        CameraAccess = 30
	CameraArchive           CameraAccess = 40
	CameraArchiveManage     CameraAccess = 50
	CameraFull              CameraAccess = 60
)

const (
	MicrophoneUnspecified MicrophoneAccess = 0
	MicrophoneForbid      MicrophoneAccess = 10
	MicrophoneMonitoring  MicrophoneAccess = 20
	MicrophoneFull        MicrophoneAccess = 30
)

const (
	TelemetryUnspecified TelemetryPriority = 0
	TelemetryHighest     TelemetryPriority = 100
	TelemetryHigh        TelemetryPriority = 200
	TelemetryNormal      TelemetryPriority = 300
	TelemetryLow         TelemetryPriority = 400
	TelemetryLowest      TelemetryPriority = 500
	TelemetryNoAccess    TelemetryPriority = 1000
)

const (
	ArchiveUnspecified ArchiveAccess = 0
	ArchiveForbid      ArchiveAccess = 10
	ArchiveFull        ArchiveAccess = 20
)

const (
	AcfaUnspecified AcfaAccess = 0
	AcfaForbid      AcfaAccess = 10
	AcfaView        AcfaAccess = 20
	AcfaManage      AcfaAccess = 30
	AcfaConfigure   AcfaAccess = 40
)

const (
	VideowallUnspecified VideowallAccess = 0
	VideowallForbid      VideowallAccess = 10
	VideowallFull        VideowallAccess = 20
)

const (
	PluginUnspecified PluginAccess = 0
	PluginForbid      PluginAccess = 10
	PluginRead        PluginAccess = 20
	PluginWrite       PluginAccess = 30
)

const (
	MacrosUnspecified MacrosAccess = 0
	MacrosForbid      MacrosAccess = 10
	MacrosFull        MacrosAccess = 1000
)

const (
	PasswordComplexityUnspecified      PasswordComplexity = 0
	PasswordComplexityNone             PasswordComplexity = 1
	PasswordComplexityLoginAndPassword PasswordComplexity = 2
	PasswordComplexityPassword         PasswordComplexity = 3
)

type RoleLimit struct {
	Type  int32
	Value uint64
}

type Role struct {
	ID               string
	Name             string
	Comment          string
	TimezoneID       string
	CloudID          int64
	Supervisor       string
	ExportSupervisor string
	Limits           []RoleLimit
}

type User struct {
	ID             string
	Login          string
	Name           string
	Comment        string
	DateCreated    string
	DateExpires    string
	Enabled        bool
	LDAPServerID   string
	LDAPDomainName string
	WebSessions    int32
	MobileSessions int32
	Email          string
	CloudID        int64
	ExtraFields    map[string]string
	LockedTill     string
	LDAPLink       *UserLDAPLink
}

type UserLDAPLink struct {
	ServerID string
	Username string
	DN       string
}

type UserAssignment struct {
	UserID string
	RoleID string
}

type UserPage struct {
	RoleIDs   []string
	PageSize  int32
	PageToken string
}

type UsersPage struct {
	Users         []User
	Assignments   []UserAssignment
	NextPageToken string
}

type PasswordPolicy struct {
	PolicyName                    string
	GUID                          string
	MinimumPasswordLength         int64
	MaximumPasswordAgeDays        int64
	PasswordHistoryCount          int64
	MaximumFailedLogonAttempts    int64
	AccountLockoutDurationMinutes int64
	PasswordMustMeetComplexity    bool
	Complexity                    PasswordComplexity
	ForbidMultipleUserSessions    bool
	AllowRememberMe               *bool
}

type IPFilter struct {
	GUID      string
	IPAddress string
	Prefix    int64
}

type Policies struct {
	Password               *PasswordPolicy
	IPFilters              []IPFilter
	TrustedIPFilters       []IPFilter
	IntegrityReactionModes []SystemIntegrityReactionMode
}

type GlobalRestrictions struct {
	ForceUsernameWatermarking         *bool
	ProhibitFaceRecognition           *bool
	ProhibitLicensePlateRecognition   *bool
	ProhibitSimilaritySearch          *bool
	ProhibitVehicleRecognition        *bool
	ProhibitClientSpecialOptionsSetup *bool
	ProhibitPasswordChange            *bool
}

type GlobalPermissions struct {
	UnrestrictedAccess       UnrestrictedAccess
	MapsAccess               MapAccess
	FeatureAccess            []FeatureAccess
	Restrictions             *GlobalRestrictions
	AlertAccess              AlertAccess
	BookmarkAccess           BookmarkAccess
	UserRightsSetupAccess    UserRightsSetupAccess
	DefaultCameraAccess      CameraAccess
	DefaultMicrophoneAccess  MicrophoneAccess
	DefaultTelemetryPriority TelemetryPriority
	DefaultArchiveAccess     ArchiveAccess
	DefaultAcfaAccess        AcfaAccess
	DefaultVideowallAccess   VideowallAccess
	DefaultPluginAccess      PluginAccess
	ArchiveDepthHours        *uint64
	DefaultMacrosAccess      MacrosAccess
}

type GroupPermissions struct {
	CameraAccess      CameraAccess
	MicrophoneAccess  MicrophoneAccess
	TelemetryPriority TelemetryPriority
	AcfaAccess        AcfaAccess
}

type ObjectsPermissions struct {
	CameraAccess      map[string]CameraAccess
	MicrophoneAccess  map[string]MicrophoneAccess
	TelemetryPriority map[string]TelemetryPriority
	ArchiveAccess     map[string]ArchiveAccess
	AcfaAccess        map[string]AcfaAccess
	VideowallAccess   map[string]VideowallAccess
	PluginAccess      map[string]PluginAccess
}

type ObjectIDs struct {
	CameraIDs     []string
	MicrophoneIDs []string
	TelemetryIDs  []string
	ArchiveIDs    []string
	AcfaIDs       []string
	VideowallIDs  []string
	PluginIDs     []string
}

type MacroPermission struct {
	ID        string
	Access    MacrosAccess
	Inherited bool
}

type SecurityChange struct {
	RemovedUsers           []string
	RemovedRoles           []string
	RemovedAssignments     []UserAssignment
	ModifiedRoles          []Role
	ModifiedUsers          []User
	AddedRoles             []Role
	AddedUsers             []User
	AddedAssignments       []UserAssignment
	PasswordPolicy         *PasswordPolicy
	IPFilters              []IPFilter
	TrustedIPFilters       []IPFilter
	IntegrityReactionModes []SystemIntegrityReactionMode
}

type PasswordAssignment struct {
	UserID             string
	Password           string
	EncodedPassword    string
	MustChangePassword bool
}

func (assignment PasswordAssignment) String() string {
	return fmt.Sprintf("{UserID:%s MustChangePassword:%t}", assignment.UserID, assignment.MustChangePassword)
}
