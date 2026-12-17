// Package domain is the admin (back-office) bounded context.
// It describes what an admin sees about accounts, their documents and subscription usage.
package domain

import (
	"strings"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
	subdomain "github.com/treatment-plus/treatment-plus-be/internal/subscription/domain"
)

const (
	DefaultPageSize = 25
	MaxPageSize     = 200
	MaxCredits      = 100000
)

// SubscriptionInfo is the usage/package view of one account. -1 means unlimited.
type SubscriptionInfo struct {
	PlanID                       string    `json:"plan_id"`
	PlanName                     string    `json:"plan_name"`
	Tier                         string    `json:"tier"`
	BillingInterval              string    `json:"billing_interval"`
	Status                       string    `json:"status"`
	IsTrial                      bool      `json:"is_trial"`
	IsExpired                    bool      `json:"is_expired"`
	CurrentPeriodStart           time.Time `json:"current_period_start"`
	CurrentPeriodEnd             time.Time `json:"current_period_end"`
	CancelAtPeriodEnd            bool      `json:"cancel_at_period_end"`
	UsagePeriodStart             time.Time `json:"usage_period_start"`
	UsagePeriodEnd               time.Time `json:"usage_period_end"`
	BasePlanQuota                int       `json:"base_plan_quota"`
	BonusPlanQuota               int       `json:"bonus_plan_quota"`
	PlanQuota                    int       `json:"plan_quota"`
	PlansCreatedCount            int       `json:"plans_created_count"`
	QuotaRemaining               int       `json:"quota_remaining"`
	WebPresentationQuota         int       `json:"web_presentation_quota"`
	WebPresentationsCreatedCount int       `json:"web_presentations_created_count"`
	WebQuotaRemaining            int       `json:"web_quota_remaining"`
}

// NewSubscriptionInfo converts a stored subscription into the admin view as of now.
// Monthly allowances that already rolled over are shown as reset, mirroring the runtime
// lazy reset in the subscription context.
func NewSubscriptionInfo(s subdomain.ClinicSubscription, now time.Time) SubscriptionInfo {
	rolled, _ := s.RollUsage(now)
	return SubscriptionInfo{
		PlanID:                       rolled.PlanID,
		PlanName:                     rolled.Plan.Name,
		Tier:                         string(rolled.Plan.Tier),
		BillingInterval:              string(rolled.Plan.BillingInterval),
		Status:                       string(rolled.Status),
		IsTrial:                      rolled.PlanID == subdomain.PlanIDFreeTrial,
		IsExpired:                    !rolled.IsActive(now),
		CurrentPeriodStart:           rolled.CurrentPeriodStart,
		CurrentPeriodEnd:             rolled.CurrentPeriodEnd,
		CancelAtPeriodEnd:            rolled.CancelAtPeriodEnd,
		UsagePeriodStart:             rolled.UsagePeriodStart,
		UsagePeriodEnd:               rolled.UsagePeriodEnd(),
		BasePlanQuota:                rolled.Plan.PlanQuota,
		BonusPlanQuota:               rolled.BonusPlanQuota,
		PlanQuota:                    rolled.EffectivePlanQuota(),
		PlansCreatedCount:            rolled.PlansCreatedCount,
		QuotaRemaining:               rolled.QuotaRemaining(),
		WebPresentationQuota:         rolled.Plan.WebPresentationQuota,
		WebPresentationsCreatedCount: rolled.WebPresentationsCreatedCount,
		WebQuotaRemaining:            rolled.WebQuotaRemaining(),
	}
}

// UserSummary is one row of the admin user list.
type UserSummary struct {
	UserID          id.ID             `json:"user_id"`
	WorkspaceID     id.ID             `json:"workspace_id"`
	Email           string            `json:"email"`
	Name            string            `json:"name"`
	Role            string            `json:"role"`
	IsRootAdmin     bool              `json:"is_root_admin"`
	Disabled        bool              `json:"disabled"`
	DisabledAt      *time.Time        `json:"disabled_at,omitempty"`
	CreatedAt       time.Time         `json:"created_at"`
	LastActiveAt    *time.Time        `json:"last_active_at,omitempty"`
	DocumentsTotal  int               `json:"documents_total"`
	DocumentsReady  int               `json:"documents_ready"`
	LastDocumentAt  *time.Time        `json:"last_document_at,omitempty"`
	PatientsCount   int               `json:"patients_count"`
	Subscription    *SubscriptionInfo `json:"subscription,omitempty"`
	TermsVersion    string            `json:"terms_version,omitempty"`
	TermsAcceptedAt *time.Time        `json:"terms_accepted_at,omitempty"`
}

type ClinicContact struct {
	Phone   string `json:"phone"`
	Email   string `json:"email"`
	Website string `json:"website"`
	Address string `json:"address"`
}

type UserDetail struct {
	UserSummary
	Contact         ClinicContact `json:"contact"`
	RecentDocuments []Document    `json:"recent_documents"`
}

// Document is a treatment plan document (PDF / web presentation source) across all accounts.
type Document struct {
	ID            id.ID     `json:"id"`
	WorkspaceID   id.ID     `json:"workspace_id"`
	OwnerEmail    string    `json:"owner_email"`
	WorkspaceName string    `json:"workspace_name"`
	Title         string    `json:"title"`
	Kind          string    `json:"kind"`
	Status        string    `json:"status"`
	Currency      string    `json:"currency"`
	TotalsGrand   int64     `json:"totals_grand"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type PlanCount struct {
	PlanID   string `json:"plan_id"`
	PlanName string `json:"plan_name"`
	Users    int    `json:"users"`
}

type DailyMetric struct {
	Date      string `json:"date"`
	NewUsers  int    `json:"new_users"`
	Documents int    `json:"documents"`
}

type Overview struct {
	TotalUsers          int           `json:"total_users"`
	ClinicUsers         int           `json:"clinic_users"`
	PersonalUsers       int           `json:"personal_users"`
	AdminUsers          int           `json:"admin_users"`
	DisabledUsers       int           `json:"disabled_users"`
	NewUsers7d          int           `json:"new_users_7d"`
	NewUsers30d         int           `json:"new_users_30d"`
	DocumentsTotal      int           `json:"documents_total"`
	DocumentsReady      int           `json:"documents_ready"`
	Documents7d         int           `json:"documents_7d"`
	Documents30d        int           `json:"documents_30d"`
	PatientsTotal       int           `json:"patients_total"`
	FreeUsers           int           `json:"free_users"`
	PaidUsers           int           `json:"paid_users"`
	ExpiredSubscription int           `json:"expired_subscriptions"`
	OpenComplaints      int           `json:"open_complaints"`
	PlanBreakdown       []PlanCount   `json:"plan_breakdown"`
	DailyActivity       []DailyMetric `json:"daily_activity"`
}

// Complaint is a user-submitted complaint, bug report, or feedback visible in the admin panel.
type Complaint struct {
	ID          id.ID      `json:"id"`
	UserID      id.ID      `json:"user_id"`
	WorkspaceID id.ID      `json:"workspace_id"`
	UserEmail   string     `json:"user_email,omitempty"`
	UserName    string     `json:"user_name,omitempty"`
	ClinicName  string     `json:"clinic_name,omitempty"`
	Category    string     `json:"category"`
	Subject     string     `json:"subject"`
	Message     string     `json:"message"`
	Status      string     `json:"status"`
	AdminNote   string     `json:"admin_note"`
	ResolvedAt  *time.Time `json:"resolved_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// ComplaintFilter narrows the admin complaints list. Zero values mean "no filter".
type ComplaintFilter struct {
	Query    string
	Status   string
	Category string
	Limit    int
	Offset   int
}

type ComplaintStatusCounts struct {
	All        int `json:"all"`
	Open       int `json:"open"`
	InProgress int `json:"in_progress"`
	Resolved   int `json:"resolved"`
}

type ComplaintPage struct {
	Items  []Complaint           `json:"items"`
	Total  int                   `json:"total"`
	Limit  int                   `json:"limit"`
	Offset int                   `json:"offset"`
	Counts ComplaintStatusCounts `json:"counts"`
}

type AuditEntry struct {
	ID           id.ID          `json:"id"`
	AdminUserID  id.ID          `json:"admin_user_id"`
	AdminEmail   string         `json:"admin_email,omitempty"`
	Action       string         `json:"action"`
	TargetUserID *id.ID         `json:"target_user_id,omitempty"`
	TargetEmail  string         `json:"target_email,omitempty"`
	Details      map[string]any `json:"details"`
	CreatedAt    time.Time      `json:"created_at"`
}

type Page[T any] struct {
	Items  []T `json:"items"`
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

// UserFilter narrows the admin user list. Zero values mean "no filter".
type UserFilter struct {
	Query     string
	Role      string // clinic | personal | admin
	PlanID    string // plan id, or "none" for accounts without a subscription
	SubStatus string // trialing | active | past_due | canceled | paused
	Account   string // active | disabled
	Sort      string // created_at | email | name | documents | used
	Desc      bool
	Limit     int
	Offset    int
}

var (
	userRoles           = map[string]bool{"clinic": true, "personal": true, "staff": true, "admin": true}
	userSorts           = map[string]bool{"created_at": true, "email": true, "name": true, "documents": true, "used": true}
	accountSet          = map[string]bool{"active": true, "disabled": true}
	complaintCategories = map[string]bool{"complaint": true, "bug": true, "suggestion": true, "billing": true, "general": true}
	complaintStatuses   = map[string]bool{"open": true, "in_progress": true, "resolved": true, "closed": true}
)

func ClampPage(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = DefaultPageSize
	}
	if limit > MaxPageSize {
		limit = MaxPageSize
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func (f UserFilter) Normalize() (UserFilter, error) {
	f.Query = strings.TrimSpace(f.Query)
	f.Role = strings.ToLower(strings.TrimSpace(f.Role))
	f.PlanID = strings.TrimSpace(f.PlanID)
	f.SubStatus = strings.ToLower(strings.TrimSpace(f.SubStatus))
	f.Account = strings.ToLower(strings.TrimSpace(f.Account))
	f.Sort = strings.ToLower(strings.TrimSpace(f.Sort))
	if f.Role != "" && !userRoles[f.Role] {
		return f, errx.New("invalid_role", "role must be clinic, personal, staff or admin", errx.ErrInvalid)
	}
	if f.SubStatus != "" {
		if _, err := subdomain.ParseSubscriptionStatus(f.SubStatus); err != nil {
			return f, err
		}
	}
	if f.Account != "" && !accountSet[f.Account] {
		return f, errx.New("invalid_account_filter", "account must be active or disabled", errx.ErrInvalid)
	}
	if f.Sort == "" {
		f.Sort = "created_at"
		f.Desc = true
	}
	if !userSorts[f.Sort] {
		return f, errx.New("invalid_sort", "unknown sort column", errx.ErrInvalid)
	}
	f.Limit, f.Offset = ClampPage(f.Limit, f.Offset)
	return f, nil
}

func ParseComplaintCategory(v string) (string, error) {
	c := strings.ToLower(strings.TrimSpace(v))
	if c == "" {
		return "general", nil
	}
	if !complaintCategories[c] {
		return "", errx.New("invalid_category", "category must be complaint, bug, suggestion, billing or general", errx.ErrInvalid)
	}
	return c, nil
}

func ParseComplaintStatus(v string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(v))
	if !complaintStatuses[s] {
		return "", errx.New("invalid_status", "status must be open, in_progress, resolved or closed", errx.ErrInvalid)
	}
	return s, nil
}

func (f ComplaintFilter) Normalize() (ComplaintFilter, error) {
	f.Query = strings.TrimSpace(f.Query)
	f.Status = strings.ToLower(strings.TrimSpace(f.Status))
	f.Category = strings.ToLower(strings.TrimSpace(f.Category))
	if f.Status != "" && !complaintStatuses[f.Status] {
		return f, errx.New("invalid_status", "unknown complaint status", errx.ErrInvalid)
	}
	if f.Category != "" && !complaintCategories[f.Category] {
		return f, errx.New("invalid_category", "unknown complaint category", errx.ErrInvalid)
	}
	f.Limit, f.Offset = ClampPage(f.Limit, f.Offset)
	return f, nil
}

// ValidateCredits checks a non-negative credit/counter value.
func ValidateCredits(field string, v int) error {
	if v < 0 || v > MaxCredits {
		return errx.New("invalid_"+field, field+" must be between 0 and 100000", errx.ErrInvalid)
	}
	return nil
}

// ValidateQuota checks a quota where -1 means unlimited.
func ValidateQuota(field string, v int) error {
	if v < -1 || v > MaxCredits {
		return errx.New("invalid_"+field, field+" must be -1 (unlimited) or between 0 and 100000", errx.ErrInvalid)
	}
	return nil
}

// SubscriptionPatch is a partial admin override of a subscription. Nil fields stay untouched.
type SubscriptionPatch struct {
	PlanID                       *string
	Status                       *string
	PeriodEnd                    *time.Time
	CancelAtPeriodEnd            *bool
	BonusPlanQuota               *int // absolute value
	AddCredits                   *int // relative change applied to the bonus quota
	PlansCreatedCount            *int
	WebPresentationsCreatedCount *int
	ResetUsage                   bool
}

// Apply returns the subscription after applying the patch. plan is the target plan when
// the patch changes plans (nil otherwise).
func (p SubscriptionPatch) Apply(cur subdomain.ClinicSubscription, plan *subdomain.SubscriptionPlan, now time.Time) (subdomain.ClinicSubscription, error) {
	if plan != nil && (plan.ID != cur.PlanID || !cur.IsActive(now)) {
		cur.PlanID = plan.ID
		cur.Plan = *plan
		cur.Status = subdomain.StatusActive
		cur.CurrentPeriodStart = now
		switch {
		case plan.ID == subdomain.PlanIDFreeTrial:
			cur.Status = subdomain.StatusTrialing
			cur.CurrentPeriodEnd = now.AddDate(10, 0, 0)
		case plan.ID == subdomain.PlanIDFreeZero:
			cur.CurrentPeriodEnd = now.AddDate(10, 0, 0)
		case plan.BillingInterval == subdomain.IntervalYear:
			cur.CurrentPeriodEnd = now.AddDate(1, 0, 0)
		default:
			cur.CurrentPeriodEnd = now.AddDate(0, 1, 0)
		}
		cur.CancelAtPeriodEnd = false
		cur.CanceledAt = nil
		p.ResetUsage = true
	}
	if p.ResetUsage {
		cur.PlansCreatedCount = 0
		cur.WebPresentationsCreatedCount = 0
		cur.BonusPlanQuota = 0
		cur.UsagePeriodStart = now
	}
	if p.Status != nil {
		st, err := subdomain.ParseSubscriptionStatus(*p.Status)
		if err != nil {
			return cur, err
		}
		cur.Status = st
		if st == subdomain.StatusCanceled && cur.CanceledAt == nil {
			t := now
			cur.CanceledAt = &t
		}
		if st != subdomain.StatusCanceled {
			cur.CanceledAt = nil
		}
	}
	if p.PeriodEnd != nil {
		if p.PeriodEnd.IsZero() {
			return cur, errx.New("invalid_period_end", "period_end is invalid", errx.ErrInvalid)
		}
		cur.CurrentPeriodEnd = *p.PeriodEnd
	}
	if p.CancelAtPeriodEnd != nil {
		cur.CancelAtPeriodEnd = *p.CancelAtPeriodEnd
	}
	if p.BonusPlanQuota != nil {
		if err := ValidateCredits("bonus_plan_quota", *p.BonusPlanQuota); err != nil {
			return cur, err
		}
		cur.BonusPlanQuota = *p.BonusPlanQuota
	}
	if p.AddCredits != nil {
		next := cur.BonusPlanQuota + *p.AddCredits
		if err := ValidateCredits("add_credits", next); err != nil {
			return cur, errx.New("invalid_add_credits", "resulting bonus credits must stay between 0 and 100000", errx.ErrInvalid)
		}
		cur.BonusPlanQuota = next
	}
	if p.PlansCreatedCount != nil {
		if err := ValidateCredits("plans_created_count", *p.PlansCreatedCount); err != nil {
			return cur, err
		}
		cur.PlansCreatedCount = *p.PlansCreatedCount
	}
	if p.WebPresentationsCreatedCount != nil {
		if err := ValidateCredits("web_presentations_created_count", *p.WebPresentationsCreatedCount); err != nil {
			return cur, err
		}
		cur.WebPresentationsCreatedCount = *p.WebPresentationsCreatedCount
	}
	cur.UpdatedAt = now
	return cur, nil
}
