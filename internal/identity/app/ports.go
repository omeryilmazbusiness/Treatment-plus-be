package app

import (
	"context"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type WorkspaceReader interface {
	GetVisible(ctx context.Context, id id.ID) (domain.Workspace, error)
}

type AccountLookup interface {
	FindByEmail(ctx context.Context, email string) (domain.Account, error)
	FindByWorkspaceID(ctx context.Context, workspaceID id.ID) (domain.Account, error)
	FindByUserAndWorkspace(ctx context.Context, userID, workspaceID id.ID) (domain.Account, error)
	GetLatestTermsAcceptance(ctx context.Context, userID id.ID) (domain.TermsAcceptance, error)
}

// StaffCreateParams is passed to StaffStore.CreateStaff inside a locked workspace transaction.
type StaffCreateParams struct {
	UserID       id.ID
	WorkspaceID  id.ID
	CreatedBy    id.ID
	Email        string
	FullName     string
	Title        string
	PasswordHash string
	MaxStaff     int
	CreatedAt    time.Time
}

// StaffUpdateParams applies partial updates to a clinic staff member.
type StaffUpdateParams struct {
	FullName     *string
	Title        *string
	PasswordHash *string
	Disabled     *bool
	UpdatedAt    time.Time
}

// StaffStore manages clinic staff accounts within a workspace.
type StaffStore interface {
	ListStaff(ctx context.Context, workspaceID id.ID) ([]domain.StaffMember, error)
	CreateStaff(ctx context.Context, params StaffCreateParams) (domain.StaffMember, error)
	UpdateStaff(ctx context.Context, workspaceID, staffUserID id.ID, params StaffUpdateParams) (domain.StaffMember, error)
	DeleteStaff(ctx context.Context, workspaceID, staffUserID id.ID, now time.Time) error
}

// TokenCacheInvalidator evicts cached suspension verdicts so staff disable/delete takes effect immediately.
type TokenCacheInvalidator interface {
	Forget(userID id.ID)
}

type SessionReader interface {
	GetByRefreshHash(ctx context.Context, hash []byte) (domain.Session, error)
}

type WriteTx interface {
	CreateAccount(ctx context.Context, account domain.Account) error
	SaveGoogleProfile(ctx context.Context, userID id.ID, googleSub, fullName, avatarURL string) error
	RecordTermsAcceptance(ctx context.Context, acc domain.TermsAcceptance) error
	SaveSession(ctx context.Context, session domain.Session) error
	MarkReused(ctx context.Context, sessionID id.ID, at time.Time) error
	RevokeFamily(ctx context.Context, familyID id.ID, at time.Time) error
}

type TxRunner interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context, tx WriteTx) error) error
}

// UserGate reports whether a user was suspended by an admin.
type UserGate interface {
	IsUserDisabled(ctx context.Context, userID id.ID) (bool, error)
}

// ClinicNameChecker reports whether a clinic name conflicts with an existing clinic.
type ClinicNameChecker interface {
	IsClinicNameTaken(ctx context.Context, excludeWorkspaceID id.ID, name string) (bool, error)
}

type PasswordHasher interface {
	Hash(password string) (string, error)
	Verify(hash, password string) error
}

// GoogleClaims holds verified identity fields from a Google ID token.
type GoogleClaims struct {
	Subject   string
	Email     string
	Name      string
	Picture   string
}

// GoogleTokenVerifier validates Google Identity Services JWT credentials.
type GoogleTokenVerifier interface {
	Verify(ctx context.Context, credential string) (GoogleClaims, error)
}

type AccessIssuer interface {
	Issue(userID, workspaceID id.ID, role domain.Role, now time.Time) (token string, ttl time.Duration, err error)
}

// ClinicProfile is the one-time PDF brand block. Identity does not own clinic tables.
type ClinicStat struct {
	Value string
	Label string
}

type ClinicDoctor struct {
	Name, Title, Subtitle, Bio, PhotoKey string
	Stats                                []ClinicStat
}

type ClinicLab struct {
	Title, Text, ImageKey string
	Stats                 []ClinicStat
}

type ClinicAwards struct {
	Text      string
	BadgeKeys []string
}

type ClinicHotel struct {
	Name, Text, ImageKey string
}

type ClinicProfile struct {
	Name         string
	Slogan       string
	Phone        string
	Email        string
	Website      string
	Address      string
	Hours        string
	Locale       string
	Currency     string
	Palette      string
	LogoKey      string
	CoverKey     string
	MapURL       string
	Intro        string
	Legal        string
	AboutText    string
	AboutKey     string
	WelcomeBody  string
	SignerName   string
	SignerTitle  string
	Highlights   []ClinicStat
	Doctor       ClinicDoctor
	Lab          ClinicLab
	Awards       ClinicAwards
	Hotel        ClinicHotel
	RequireBrand bool
}

// RequiredClinic is the minimum Wise contact + welcome block collected at clinic register.
func RequiredClinic(phone string) ClinicProfile {
	return ClinicProfile{
		Phone:       phone,
		Email:       "info@clinic.test",
		Address:     "Test Cad. No:1",
		Hours:       "09:00-18:00",
		Slogan:      "Every Smile Matters",
		SignerName:  "Dr. Test",
		SignerTitle: "Klinik Direktörü",
	}
}

type ProfileProvisioner interface {
	Provision(ctx context.Context, workspaceID id.ID, profile ClinicProfile) error
}

type ProfileFunc func(ctx context.Context, workspaceID id.ID, profile ClinicProfile) error

func (f ProfileFunc) Provision(ctx context.Context, workspaceID id.ID, profile ClinicProfile) error {
	return f(ctx, workspaceID, profile)
}
