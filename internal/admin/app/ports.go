package app

import (
	"context"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/admin/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
	subdomain "github.com/treatment-plus/treatment-plus-be/internal/subscription/domain"
)

// Target identifies the account an admin acts on.
type Target struct {
	UserID      id.ID
	WorkspaceID id.ID
	Email       string
	Role        string
	IsRootAdmin bool
	Disabled    bool
}

type NewAdmin struct {
	UserID       id.ID
	WorkspaceID  id.ID
	Name         string
	Email        string
	PasswordHash string
	Root         bool
	TermsVersion string
	TermsLocale  string
	TermsSHA256  string
	At           time.Time
}

// Store is the persistence port of the admin context. Implementations are cross-tenant by design;
// callers (the Service) are responsible for authorizing the acting admin.
type Store interface {
	Overview(ctx context.Context, now time.Time) (domain.Overview, error)

	ListUsers(ctx context.Context, f domain.UserFilter, now time.Time) ([]domain.UserSummary, int, error)
	GetUser(ctx context.Context, userID id.ID, now time.Time) (domain.UserDetail, error)
	FindTarget(ctx context.Context, userID id.ID) (Target, error)
	FindTargetByEmail(ctx context.Context, email string) (Target, error)
	SetUserDisabled(ctx context.Context, userID id.ID, disabled bool, at time.Time) error
	ListWorkspaceStaffIDs(ctx context.Context, workspaceID id.ID) ([]id.ID, error)
	SetPasswordHash(ctx context.Context, userID id.ID, hash string, at time.Time) error
	RevokeSessions(ctx context.Context, userID id.ID, at time.Time) error

	GetSubscription(ctx context.Context, workspaceID id.ID) (subdomain.ClinicSubscription, error)
	SaveSubscription(ctx context.Context, sub subdomain.ClinicSubscription) error

	ListPlans(ctx context.Context) ([]subdomain.SubscriptionPlan, error)
	GetPlan(ctx context.Context, planID string) (subdomain.SubscriptionPlan, error)
	CreatePlan(ctx context.Context, plan subdomain.SubscriptionPlan) error
	UpdatePlan(ctx context.Context, plan subdomain.SubscriptionPlan) error
	CountPlanSubscribers(ctx context.Context, planID string) (int, error)

	ListAddonPacks(ctx context.Context) ([]subdomain.CreditAddonPack, error)
	GetAddonPack(ctx context.Context, packID string) (subdomain.CreditAddonPack, error)
	CreateAddonPack(ctx context.Context, pack subdomain.CreditAddonPack) error
	UpdateAddonPack(ctx context.Context, pack subdomain.CreditAddonPack) error

	CreateAdmin(ctx context.Context, a NewAdmin) error
	RootAdminExists(ctx context.Context) (bool, error)

	InsertAudit(ctx context.Context, e domain.AuditEntry) error
	ListAudit(ctx context.Context, limit, offset int) ([]domain.AuditEntry, int, error)

	CreateComplaint(ctx context.Context, c domain.Complaint) error
	ListUserComplaints(ctx context.Context, userID id.ID, limit, offset int) ([]domain.Complaint, int, error)
	ListComplaints(ctx context.Context, f domain.ComplaintFilter) ([]domain.Complaint, int, error)
	CountComplaintsByStatus(ctx context.Context) (domain.ComplaintStatusCounts, error)
	GetComplaint(ctx context.Context, complaintID id.ID) (domain.Complaint, error)
	UpdateComplaint(ctx context.Context, c domain.Complaint) error

	GetPlatformSetting(ctx context.Context, key string) (string, error)
	SetPlatformSetting(ctx context.Context, key, value string) error
}

type PasswordHasher interface {
	Hash(password string) (string, error)
}

// SessionGuard lets the service make suspensions effective immediately for already issued tokens.
type SessionGuard interface {
	Forget(userID id.ID)
}
