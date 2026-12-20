package app

import (
	"context"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/mcp/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

// Store persists OAuth artifacts and the audit trail.
type Store interface {
	CreateClient(ctx context.Context, c domain.Client) error
	GetClient(ctx context.Context, clientID string) (domain.Client, error)
	CountClientsSince(ctx context.Context, since time.Time) (int, error)

	SaveAuthCode(ctx context.Context, c domain.AuthCode) error
	// ConsumeAuthCode atomically deletes and returns the code; a second call returns ErrNotFound.
	ConsumeAuthCode(ctx context.Context, hash []byte, now time.Time) (domain.AuthCode, error)

	SaveToken(ctx context.Context, t domain.Token) error
	TokenByAccessHash(ctx context.Context, hash []byte) (domain.Token, error)
	TokenByRefreshHash(ctx context.Context, hash []byte) (domain.Token, error)
	// MarkRefreshUsed returns false when the refresh token was already used (replay).
	MarkRefreshUsed(ctx context.Context, tokenID id.ID, now time.Time) (bool, error)
	RevokeFamily(ctx context.Context, familyID id.ID, now time.Time) error
	RevokeAllForUser(ctx context.Context, userID id.ID, now time.Time) (int, error)
	ListActiveForUser(ctx context.Context, userID id.ID, now time.Time) ([]domain.Token, error)

	AddAudit(ctx context.Context, e AuditEntry) error
	CountToolCalls(ctx context.Context, clinicID id.ID, tool string, since time.Time) (int, error)
	Cleanup(ctx context.Context, now time.Time) error
}

type AuditEntry struct {
	ID        id.ID
	ClinicID  id.ID
	UserID    id.ID
	ClientID  string
	TokenID   id.ID
	Tool      string
	OK        bool
	ErrorCode string
	At        time.Time
}

// Principal is a verified clinic owner.
type Principal struct {
	UserID     id.ID
	ClinicID   id.ID
	Email      string
	ClinicName string
}

// Authenticator verifies owner credentials and re-checks an account on every MCP call.
type Authenticator interface {
	// Authenticate checks email+password. Only clinic owners (not staff or admin) succeed.
	Authenticate(ctx context.Context, email, password string) (Principal, error)
	// Resolve re-validates that the account is still an enabled clinic owner.
	Resolve(ctx context.Context, userID, clinicID id.ID) (Principal, error)
}

// ---- Tool ports: the ONLY capabilities the connector has. None of them can change credits. ----

type TreatmentView struct {
	ID             string `json:"id"`
	Code           string `json:"code"`
	Name           string `json:"name"`
	UnitPriceMinor int64  `json:"unit_price_minor"`
}

type ItemView struct {
	TreatmentID    string   `json:"treatment_id,omitempty"`
	Name           string   `json:"name"`
	Teeth          []string `json:"teeth,omitempty"`
	Quantity       int      `json:"quantity"`
	UnitPriceMinor int64    `json:"unit_price_minor"`
	Description    string   `json:"description,omitempty"`
}

type VisitView struct {
	Title      string `json:"title"`
	PhaseLabel string `json:"phase_label,omitempty"`
}

type PlanView struct {
	ID          string      `json:"id"`
	Title       string      `json:"title"`
	Status      string      `json:"status"`
	PatientName string      `json:"patient_name,omitempty"`
	Currency    string      `json:"currency"`
	TotalMinor  int64       `json:"total_minor"`
	Items       []ItemView  `json:"items,omitempty"`
	Visits      []VisitView `json:"visits,omitempty"`
	CreatedAt   time.Time   `json:"created_at"`
}

type DraftItem struct {
	TreatmentID    string
	TreatmentName  string
	Teeth          []string
	Quantity       int
	UnitPriceMinor *int64
	Description    string
}

type DraftVisit struct {
	Title      string
	PhaseLabel string
	Note       string
}

type DraftInput struct {
	PatientName    string
	PatientContact string
	PatientCountry string
	Title          string
	Diagnoses      []string
	Visits         []DraftVisit
	Items          []DraftItem
}

type PlanPort interface {
	CreateDraft(ctx context.Context, clinicID id.ID, in DraftInput) (PlanView, error)
	Get(ctx context.Context, clinicID, planID id.ID) (PlanView, error)
	List(ctx context.Context, clinicID id.ID, limit int) ([]PlanView, error)
	// Finalize locks the plan. The existing plan service charges the clinic's own monthly
	// credit and refuses when none is left; the connector cannot add credits.
	Finalize(ctx context.Context, clinicID, planID id.ID) (PlanView, error)
}

type CatalogPort interface {
	ListTreatments(ctx context.Context, clinicID id.ID, limit int) ([]TreatmentView, error)
}

// AccountStatus is read-only quota information.
type AccountStatus struct {
	Tier           string    `json:"tier"`
	Status         string    `json:"status"`
	QuotaRemaining int       `json:"credits_remaining"`
	PlanQuota      int       `json:"credits_in_plan"`
	PeriodEnd      time.Time `json:"period_end"`
}

// StatusPort is intentionally read-only.
type StatusPort interface {
	Status(ctx context.Context, clinicID id.ID) (AccountStatus, error)
}

type ShareResult struct {
	PublicURL string    `json:"public_url"`
	ExpiresAt time.Time `json:"expires_at"`
}

type SharePort interface {
	CreateShareLink(ctx context.Context, clinicID, planID id.ID) (ShareResult, error)
}

// PreActionRejection reports audit error codes for calls refused before any action ran.
// They do not count toward daily caps (otherwise rejected calls would extend a lockout).
func PreActionRejection(code string) bool {
	switch code {
	case "daily_limit", "confirmation_required", "insufficient_scope", "rate_limited", "invalid", "unknown_tool":
		return true
	}
	return false
}
