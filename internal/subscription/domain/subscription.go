// Package domain implements subscription tiers, clinic licenses, and usage quotas.
package domain

import (
	"strings"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type PlanTier string

const (
	TierClassic    PlanTier = "classic"
	TierUltimate   PlanTier = "ultimate"
	TierEnterprise PlanTier = "enterprise"
)

const (
	PlanIDFreeZero  = "free_zero"
	PlanIDFreeTrial = "free_trial"

	SettingKeySalesWhatsApp = "sales_whatsapp_number"
)

// NormalizeWhatsAppNumber trims and validates a WhatsApp phone number in E.164 format.
// An empty input is allowed (clears the configured number).
func NormalizeWhatsAppNumber(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	var digits strings.Builder
	for i, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case r == '+' && i == 0:
			// allowed leading plus
		case r == ' ' || r == '-' || r == '(' || r == ')' || r == '.':
			// formatting separators ignored
		default:
			return "", errx.New("invalid_whatsapp_number", "Geçerli bir telefon numarası girin (ör. +90 555 123 45 67).", errx.ErrInvalid)
		}
	}
	d := digits.String()
	if len(d) < 7 || len(d) > 15 {
		return "", errx.New("invalid_whatsapp_number", "Telefon numarası ülke kodu ile birlikte 7 ile 15 rakam arasında olmalıdır.", errx.ErrInvalid)
	}
	return "+" + d, nil
}

func ParsePlanTier(raw string) (PlanTier, error) {
	switch PlanTier(strings.ToLower(strings.TrimSpace(raw))) {
	case TierClassic:
		return TierClassic, nil
	case TierUltimate:
		return TierUltimate, nil
	case TierEnterprise:
		return TierEnterprise, nil
	default:
		return "", errx.New("invalid_tier", "tier must be classic, ultimate, or enterprise", errx.ErrInvalid)
	}
}

func (t PlanTier) AllowsUltimate() bool {
	return t == TierUltimate || t == TierEnterprise
}

func (t PlanTier) AllowsClassic() bool {
	return true
}

type BillingInterval string

const (
	IntervalMonth BillingInterval = "month"
	IntervalYear  BillingInterval = "year"
)

func ParseBillingInterval(raw string) (BillingInterval, error) {
	switch BillingInterval(strings.ToLower(strings.TrimSpace(raw))) {
	case IntervalMonth:
		return IntervalMonth, nil
	case IntervalYear:
		return IntervalYear, nil
	default:
		return "", errx.New("invalid_interval", "interval must be month or year", errx.ErrInvalid)
	}
}

type SubscriptionStatus string

const (
	StatusTrialing SubscriptionStatus = "trialing"
	StatusActive   SubscriptionStatus = "active"
	StatusPastDue  SubscriptionStatus = "past_due"
	StatusCanceled SubscriptionStatus = "canceled"
	StatusPaused   SubscriptionStatus = "paused"
)

func ParseSubscriptionStatus(raw string) (SubscriptionStatus, error) {
	switch SubscriptionStatus(strings.ToLower(strings.TrimSpace(raw))) {
	case StatusTrialing:
		return StatusTrialing, nil
	case StatusActive:
		return StatusActive, nil
	case StatusPastDue:
		return StatusPastDue, nil
	case StatusCanceled:
		return StatusCanceled, nil
	case StatusPaused:
		return StatusPaused, nil
	default:
		return "", errx.New("invalid_status", "unknown subscription status", errx.ErrInvalid)
	}
}

// SubscriptionPlan represents a tier in the catalog (e.g. ultimate_monthly, classic_yearly).
type SubscriptionPlan struct {
	ID                   string          `json:"id"`
	Tier                 PlanTier        `json:"tier"`
	Name                 string          `json:"name"`
	Description          string          `json:"description"`
	BillingInterval      BillingInterval `json:"billing_interval"`
	PriceCents           int64           `json:"price_cents"`
	Currency             string          `json:"currency"`
	PlanQuota            int             `json:"plan_quota"`             // -1 = unlimited
	WebPresentationQuota int             `json:"web_presentation_quota"` // -1 = unlimited, 0 = not included
	Has3DViz             bool            `json:"has_3d_viz"`
	HasPatientPortal     bool            `json:"has_patient_portal"`
	HasTelemetry         bool            `json:"has_telemetry"`
	HasDigitalSignature  bool            `json:"has_digital_signature"`
	HasOnboardingSession bool            `json:"has_onboarding_session"`
	Features             []string        `json:"features"`
	IsActive             bool            `json:"is_active"`
	CreatedAt            time.Time       `json:"created_at"`
}

// ClinicSubscription represents the active subscription state for a tenant workspace.
type ClinicSubscription struct {
	ID                 id.ID              `json:"id"`
	WorkspaceID        id.ID              `json:"workspace_id"`
	PlanID             string             `json:"plan_id"`
	Plan               SubscriptionPlan   `json:"plan"`
	Status             SubscriptionStatus `json:"status"`
	CurrentPeriodStart time.Time          `json:"current_period_start"`
	CurrentPeriodEnd   time.Time          `json:"current_period_end"`
	CancelAtPeriodEnd  bool               `json:"cancel_at_period_end"`
	CanceledAt                   *time.Time         `json:"canceled_at,omitempty"`
	PlansCreatedCount            int                `json:"plans_created_count"`
	WebPresentationsCreatedCount int                `json:"web_presentations_created_count"`
	BonusPlanQuota               int                `json:"bonus_plan_quota"`
	UsagePeriodStart             time.Time          `json:"usage_period_start"`
	CreatedAt          time.Time          `json:"created_at"`
	UpdatedAt          time.Time          `json:"updated_at"`
}

func (s ClinicSubscription) IsActive(now time.Time) bool {
	if s.Status != StatusActive && s.Status != StatusTrialing {
		return false
	}
	return now.Before(s.CurrentPeriodEnd)
}

func (s ClinicSubscription) AllowsKind(kind string) bool {
	k := strings.ToLower(strings.TrimSpace(kind))
	if k == "ultimate" || k == "both" {
		return s.Plan.Tier.AllowsUltimate()
	}
	return true
}

// UsagePeriodEnd is when the current monthly PDF allowance window resets,
// capped at CurrentPeriodEnd when the subscription period ends sooner.
func (s ClinicSubscription) UsagePeriodEnd() time.Time {
	end := s.UsagePeriodStart.AddDate(0, 1, 0)
	if !s.CurrentPeriodEnd.IsZero() && s.CurrentPeriodEnd.After(s.UsagePeriodStart) && s.CurrentPeriodEnd.Before(end) {
		return s.CurrentPeriodEnd
	}
	return end
}

// IsOneTimeCreditPlan reports whether the subscription is a one-time free/trial plan
// whose credit counter must not reset monthly.
func (s ClinicSubscription) IsOneTimeCreditPlan() bool {
	return s.PlanID == PlanIDFreeTrial || s.PlanID == PlanIDFreeZero
}

// RollUsage returns the subscription with its monthly usage window advanced to
// the one containing now, resetting the counter if a window boundary was crossed.
// The bool reports whether anything changed (and must be persisted).
func (s ClinicSubscription) RollUsage(now time.Time) (ClinicSubscription, bool) {
	if s.IsOneTimeCreditPlan() || s.Status == StatusCanceled || s.Status == StatusPaused {
		return s, false
	}
	if s.UsagePeriodStart.IsZero() {
		s.UsagePeriodStart = s.CurrentPeriodStart
		if s.UsagePeriodStart.IsZero() {
			s.UsagePeriodStart = now
		}
	}
	if now.Before(s.UsagePeriodEnd()) {
		return s, false
	}
	start := s.UsagePeriodStart
	for !now.Before(start.AddDate(0, 1, 0)) {
		start = start.AddDate(0, 1, 0)
	}
	if !start.After(s.UsagePeriodStart) {
		return s, false
	}
	s.UsagePeriodStart = start
	s.PlansCreatedCount = 0
	s.WebPresentationsCreatedCount = 0
	s.BonusPlanQuota = 0
	return s, true
}

// EffectivePlanQuota returns the total monthly plan quota including one-time
// add-on credits loaded for the current usage month (-1 = unlimited).
func (s ClinicSubscription) EffectivePlanQuota() int {
	if s.Plan.PlanQuota < 0 {
		return -1 // unlimited
	}
	return s.Plan.PlanQuota + s.BonusPlanQuota
}

func (s ClinicSubscription) IsQuotaExceeded() bool {
	quota := s.EffectivePlanQuota()
	if quota < 0 {
		return false // unlimited
	}
	return s.PlansCreatedCount >= quota
}

func (s ClinicSubscription) QuotaRemaining() int {
	quota := s.EffectivePlanQuota()
	if quota < 0 {
		return -1 // unlimited
	}
	rem := quota - s.PlansCreatedCount
	if rem < 0 {
		return 0
	}
	return rem
}

// CreditAddonPack represents a one-time monthly credit top-up pack with fixed pricing.
type CreditAddonPack struct {
	ID          string    `json:"id"`
	Label       string    `json:"label"`
	Description string    `json:"description"`
	Credits     int       `json:"credits"`
	PriceCents  int64     `json:"price_cents"`
	Currency    string    `json:"currency"`
	Popular       bool      `json:"popular"`
	SortOrder     int       `json:"sort_order"`
	IsActive      bool      `json:"is_active"`
	PurchaseCount int       `json:"purchase_count"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

var CreditAddonPacks = []CreditAddonPack{
	{
		ID:          "addon_10",
		Label:       "+10 Ek Kredi",
		Description: "Yoğun haftalar için hızlı tek seferlik kredi takviyesi.",
		Credits:     10,
		PriceCents:  3000,
		Currency:    "USD",
		Popular:     false,
		SortOrder:   10,
		IsActive:    true,
	},
	{
		ID:          "addon_30",
		Label:       "+30 Ek Kredi",
		Description: "Aylık artışlar için en çok tercih edilen ek kredi paketi.",
		Credits:     30,
		PriceCents:  6000,
		Currency:    "USD",
		Popular:     true,
		SortOrder:   20,
		IsActive:    true,
	},
	{
		ID:          "addon_60",
		Label:       "+60 Ek Kredi",
		Description: "Yüksek hacimli dönemler için en avantajlı birim maliyet.",
		Credits:     60,
		PriceCents:  9000,
		Currency:    "USD",
		Popular:     false,
		SortOrder:   30,
		IsActive:    true,
	},
}

func FindCreditAddonPack(packID string) (CreditAddonPack, bool) {
	key := strings.ToLower(strings.TrimSpace(packID))
	for _, p := range CreditAddonPacks {
		if p.ID == key {
			return p, true
		}
	}
	return CreditAddonPack{}, false
}

func (s ClinicSubscription) IsWebQuotaExceeded() bool {
	if s.Plan.WebPresentationQuota < 0 {
		return false // unlimited
	}
	if s.Plan.WebPresentationQuota == 0 {
		return true // not included in tier
	}
	return s.WebPresentationsCreatedCount >= s.Plan.WebPresentationQuota
}

func (s ClinicSubscription) WebQuotaRemaining() int {
	if s.Plan.WebPresentationQuota < 0 {
		return -1 // unlimited
	}
	rem := s.Plan.WebPresentationQuota - s.WebPresentationsCreatedCount
	if rem < 0 {
		return 0
	}
	return rem
}

