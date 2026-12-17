package app

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/clock"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
	"github.com/treatment-plus/treatment-plus-be/internal/subscription/domain"
)

type Service struct {
	store          SubscriptionStore
	clock          clock.Clock
	localeResolver LocaleResolver
}

func NewService(store SubscriptionStore, clk clock.Clock) *Service {
	if clk == nil {
		clk = clock.System{}
	}
	return &Service{
		store: store,
		clock: clk,
	}
}

func (s *Service) WithLocaleResolver(r LocaleResolver) *Service {
	s.localeResolver = r
	return s
}

func (s *Service) ResolveClinicLocale(ctx context.Context, clinicID id.ID) string {
	if s.localeResolver == nil || clinicID.IsZero() {
		return ""
	}
	loc, err := s.localeResolver.GetClinicLocale(ctx, clinicID)
	if err != nil {
		return ""
	}
	return domain.NormalizeLocale(loc)
}

func (s *Service) ListPlans(ctx context.Context) ([]domain.SubscriptionPlan, error) {
	return s.store.ListPlans(ctx)
}

func (s *Service) FreeTrialCredits(ctx context.Context) (int, error) {
	plan, err := s.store.GetPlan(ctx, domain.PlanIDFreeTrial)
	if err != nil {
		return 0, err
	}
	if plan.PlanQuota < 0 {
		return 0, nil
	}
	return plan.PlanQuota, nil
}

func (s *Service) SalesWhatsAppNumber(ctx context.Context) (string, error) {
	return s.store.GetPlatformSetting(ctx, domain.SettingKeySalesWhatsApp)
}

type SubscriptionSummaryDTO struct {
	ID                 string                  `json:"id"`
	PlanID             string                  `json:"plan_id"`
	Tier               string                  `json:"tier"`
	Status             string                  `json:"status"`
	BillingInterval    string                  `json:"billing_interval"`
	CurrentPeriodStart time.Time               `json:"current_period_start"`
	CurrentPeriodEnd   time.Time               `json:"current_period_end"`
	DaysRemaining      int                     `json:"days_remaining"`
	CancelAtPeriodEnd            bool                    `json:"cancel_at_period_end"`
	PlansCreatedCount            int                     `json:"plans_created_count"`
	WebPresentationsCreatedCount int                     `json:"web_presentations_created_count"`
	UsagePeriodStart             time.Time               `json:"usage_period_start"`
	UsagePeriodEnd               time.Time               `json:"usage_period_end"`
	UsageDaysRemaining           int                     `json:"usage_days_remaining"`
	PlanQuota                    int                     `json:"plan_quota"`
	BasePlanQuota                int                     `json:"base_plan_quota"`
	BonusPlanQuota               int                     `json:"bonus_plan_quota"`
	QuotaRemaining               int                     `json:"quota_remaining"`
	WebPresentationQuota         int                     `json:"web_presentation_quota"`
	WebQuotaRemaining            int                     `json:"web_quota_remaining"`
	AllowsClassic                bool                    `json:"allows_classic"`
	AllowsUltimate               bool                    `json:"allows_ultimate"`
	Plan                         domain.SubscriptionPlan `json:"plan"`
}

func (s *Service) GetCurrentSubscription(ctx context.Context, clinicID id.ID) (SubscriptionSummaryDTO, error) {
	if clinicID.IsZero() {
		return SubscriptionSummaryDTO{}, errx.New("invalid_clinic_id", "clinic id is required", errx.ErrInvalid)
	}
	sub, err := s.loadRolled(ctx, clinicID)
	if err != nil {
		return SubscriptionSummaryDTO{}, err
	}

	now := s.clock.Now()
	daysRem := daysUntil(now, sub.CurrentPeriodEnd)

	return SubscriptionSummaryDTO{
		ID:                 sub.ID.String(),
		PlanID:             sub.PlanID,
		Tier:               string(sub.Plan.Tier),
		Status:             string(sub.Status),
		BillingInterval:    string(sub.Plan.BillingInterval),
		CurrentPeriodStart: sub.CurrentPeriodStart,
		CurrentPeriodEnd:   sub.CurrentPeriodEnd,
		DaysRemaining:      daysRem,
		CancelAtPeriodEnd:            sub.CancelAtPeriodEnd,
		PlansCreatedCount:            sub.PlansCreatedCount,
		WebPresentationsCreatedCount: sub.WebPresentationsCreatedCount,
		UsagePeriodStart:             sub.UsagePeriodStart,
		UsagePeriodEnd:               sub.UsagePeriodEnd(),
		UsageDaysRemaining:           daysUntil(now, sub.UsagePeriodEnd()),
		PlanQuota:                    sub.EffectivePlanQuota(),
		BasePlanQuota:                sub.Plan.PlanQuota,
		BonusPlanQuota:               sub.BonusPlanQuota,
		QuotaRemaining:               sub.QuotaRemaining(),
		WebPresentationQuota:         sub.Plan.WebPresentationQuota,
		WebQuotaRemaining:            sub.WebQuotaRemaining(),
		AllowsClassic:                sub.Plan.Tier.AllowsClassic(),
		AllowsUltimate:               sub.Plan.Tier.AllowsUltimate(),
		Plan:                         sub.Plan,
	}, nil
}

func daysUntil(now, end time.Time) int {
	d := int(math.Ceil(end.Sub(now).Hours() / 24.0))
	if d < 0 {
		return 0
	}
	return d
}

// loadRolled reads the clinic subscription and lazily advances its monthly
// usage window (resetting the PDF counter when a month boundary has passed).
func (s *Service) loadRolled(ctx context.Context, clinicID id.ID) (domain.ClinicSubscription, error) {
	sub, err := s.store.GetClinicSubscription(ctx, clinicID)
	if err != nil {
		return domain.ClinicSubscription{}, err
	}
	rolled, changed := sub.RollUsage(s.clock.Now())
	if changed {
		if err := s.store.ResetUsage(ctx, clinicID, rolled.UsagePeriodStart); err != nil {
			return domain.ClinicSubscription{}, err
		}
		if refreshed, err := s.store.GetClinicSubscription(ctx, clinicID); err == nil {
			return refreshed, nil
		}
	}
	return rolled, nil
}

func (s *Service) Subscribe(ctx context.Context, clinicID id.ID, planID string) (SubscriptionSummaryDTO, error) {
	if clinicID.IsZero() {
		return SubscriptionSummaryDTO{}, errx.New("invalid_clinic_id", "clinic id is required", errx.ErrInvalid)
	}
	planID = strings.TrimSpace(planID)
	if planID == "" {
		return SubscriptionSummaryDTO{}, errx.New("invalid_plan_id", "plan_id is required", errx.ErrInvalid)
	}

	plan, err := s.store.GetPlan(ctx, planID)
	if err != nil {
		return SubscriptionSummaryDTO{}, err
	}
	if !plan.IsActive {
		return SubscriptionSummaryDTO{}, errx.New("plan_inactive", "selected plan is not active", errx.ErrInvalid)
	}

	now := s.clock.Now()
	periodEnd := now.AddDate(0, 1, 0)
	if plan.BillingInterval == domain.IntervalYear {
		periodEnd = now.AddDate(1, 0, 0)
	}

	sub := domain.ClinicSubscription{
		ID:                 id.New(),
		WorkspaceID:        clinicID,
		PlanID:             plan.ID,
		Plan:               plan,
		Status:             domain.StatusActive,
		CurrentPeriodStart: now,
		CurrentPeriodEnd:   periodEnd,
		CancelAtPeriodEnd:  false,
		PlansCreatedCount:  0,
		UsagePeriodStart:   now,
		CreatedAt:          now,
		UpdatedAt:          now,
	}

	if err := s.store.UpsertClinicSubscription(ctx, sub); err != nil {
		return SubscriptionSummaryDTO{}, err
	}

	return s.GetCurrentSubscription(ctx, clinicID)
}

// ProvisionNewClinic gives newly registered clinics 7 free welcome credits without
// selecting a paid package (one-time allowance, does not renew monthly).
func (s *Service) ProvisionNewClinic(ctx context.Context, clinicID id.ID) (SubscriptionSummaryDTO, error) {
	if clinicID.IsZero() {
		return SubscriptionSummaryDTO{}, errx.New("invalid_clinic_id", "clinic id is required", errx.ErrInvalid)
	}

	plan, err := s.store.GetPlan(ctx, domain.PlanIDFreeTrial)
	if err != nil {
		return SubscriptionSummaryDTO{}, err
	}

	now := s.clock.Now()
	sub := domain.ClinicSubscription{
		ID:                 id.New(),
		WorkspaceID:        clinicID,
		PlanID:             plan.ID,
		Plan:               plan,
		Status:             domain.StatusTrialing,
		CurrentPeriodStart: now,
		CurrentPeriodEnd:   now.AddDate(10, 0, 0),
		CancelAtPeriodEnd:  false,
		PlansCreatedCount:  0,
		UsagePeriodStart:   now,
		CreatedAt:          now,
		UpdatedAt:          now,
	}

	if err := s.store.UpsertClinicSubscription(ctx, sub); err != nil {
		return SubscriptionSummaryDTO{}, err
	}

	return s.GetCurrentSubscription(ctx, clinicID)
}

func (s *Service) ChangeTier(ctx context.Context, clinicID id.ID, newPlanID string) (SubscriptionSummaryDTO, error) {
	if clinicID.IsZero() {
		return SubscriptionSummaryDTO{}, errx.New("invalid_clinic_id", "clinic id is required", errx.ErrInvalid)
	}
	newPlanID = strings.TrimSpace(newPlanID)
	if newPlanID == "" {
		return SubscriptionSummaryDTO{}, errx.New("invalid_plan_id", "new plan_id is required", errx.ErrInvalid)
	}

	current, err := s.store.GetClinicSubscription(ctx, clinicID)
	if err != nil {
		if errors.Is(err, errx.ErrNotFound) {
			return s.Subscribe(ctx, clinicID, newPlanID)
		}
		return SubscriptionSummaryDTO{}, err
	}

	targetPlan, err := s.store.GetPlan(ctx, newPlanID)
	if err != nil {
		return SubscriptionSummaryDTO{}, err
	}
	if !targetPlan.IsActive {
		return SubscriptionSummaryDTO{}, errx.New("plan_inactive", "target plan is not active", errx.ErrInvalid)
	}

	now := s.clock.Now()
	periodEnd := now.AddDate(0, 1, 0)
	if targetPlan.BillingInterval == domain.IntervalYear {
		periodEnd = now.AddDate(1, 0, 0)
	}

	current.PlanID = targetPlan.ID
	current.Plan = targetPlan
	current.Status = domain.StatusActive
	current.CurrentPeriodStart = now
	current.CurrentPeriodEnd = periodEnd
	current.CancelAtPeriodEnd = false
	current.CanceledAt = nil
	current.PlansCreatedCount = 0
	current.WebPresentationsCreatedCount = 0
	current.BonusPlanQuota = 0
	current.UsagePeriodStart = now
	current.UpdatedAt = now

	if err := s.store.UpsertClinicSubscription(ctx, current); err != nil {
		return SubscriptionSummaryDTO{}, err
	}

	return s.GetCurrentSubscription(ctx, clinicID)
}

// ListAddonPacks returns all active one-time credit addon packs.
func (s *Service) ListAddonPacks(ctx context.Context) ([]domain.CreditAddonPack, error) {
	return s.store.ListAddonPacks(ctx)
}

// PurchaseCreditAddon loads a one-time extra credit pack onto the clinic's
// current subscription for the active monthly usage window.
func (s *Service) PurchaseCreditAddon(ctx context.Context, clinicID id.ID, packID string) (SubscriptionSummaryDTO, error) {
	if clinicID.IsZero() {
		return SubscriptionSummaryDTO{}, errx.New("invalid_clinic_id", "clinic id is required", errx.ErrInvalid)
	}

	pack, err := s.store.GetAddonPack(ctx, strings.ToLower(strings.TrimSpace(packID)))
	if err != nil {
		if errors.Is(err, errx.ErrNotFound) {
			return SubscriptionSummaryDTO{}, errx.New("invalid_addon_pack", "Geçersiz ek kredi paketi.", errx.ErrInvalid)
		}
		return SubscriptionSummaryDTO{}, err
	}
	if !pack.IsActive {
		return SubscriptionSummaryDTO{}, errx.New("invalid_addon_pack", "Bu ek kredi paketi şu anda satışta değil.", errx.ErrInvalid)
	}

	sub, err := s.loadRolled(ctx, clinicID)
	if err != nil {
		return SubscriptionSummaryDTO{}, err
	}

	if sub.IsOneTimeCreditPlan() {
		return SubscriptionSummaryDTO{}, errx.New("paid_plan_required", "Ek paket yükleyebilmek için önce aktif bir paket seçmelisiniz.", errx.ErrForbidden)
	}

	if !sub.IsActive(s.clock.Now()) {
		return SubscriptionSummaryDTO{}, errx.New("subscription_inactive", "Ek paket yükleyebilmek için aktif bir aboneliğiniz olmalıdır.", errx.ErrForbidden)
	}

	if sub.Plan.PlanQuota < 0 {
		return SubscriptionSummaryDTO{}, errx.New("already_unlimited", "Mevcut paketiniz sınırsız kredi içerdiği için ek pakete gerek yoktur.", errx.ErrInvalid)
	}

	const maxBonusPlanQuota = 100000
	if sub.BonusPlanQuota+pack.Credits > maxBonusPlanQuota {
		return SubscriptionSummaryDTO{}, errx.New("bonus_quota_limit_exceeded", "Maksimum ek kredi limitine ulaşıldı.", errx.ErrInvalid)
	}

	if err := s.store.AddBonusPlanQuota(ctx, clinicID, pack.Credits); err != nil {
		return SubscriptionSummaryDTO{}, err
	}
	_ = s.store.IncrementAddonPurchaseCount(ctx, pack.ID)

	return s.GetCurrentSubscription(ctx, clinicID)
}

func (s *Service) CancelSubscription(ctx context.Context, clinicID id.ID) (SubscriptionSummaryDTO, error) {
	if clinicID.IsZero() {
		return SubscriptionSummaryDTO{}, errx.New("invalid_clinic_id", "clinic id is required", errx.ErrInvalid)
	}

	current, err := s.loadRolled(ctx, clinicID)
	if err != nil {
		return SubscriptionSummaryDTO{}, err
	}

	now := s.clock.Now()
	current.CancelAtPeriodEnd = true
	if current.CanceledAt == nil {
		current.CanceledAt = &now
	}
	current.UpdatedAt = now

	if err := s.store.UpsertClinicSubscription(ctx, current); err != nil {
		return SubscriptionSummaryDTO{}, err
	}

	return s.GetCurrentSubscription(ctx, clinicID)
}

func inactiveSubscriptionErr(sub domain.ClinicSubscription, action string) error {
	if sub.Status == domain.StatusPaused {
		return errx.New(
			"subscription_inactive",
			"Aboneliğiniz duraklatılmış durumda. "+action+" için lütfen aboneliğinizi aktifleştirin.",
			errx.ErrForbidden,
		)
	}
	return errx.New(
		"subscription_inactive",
		"Aboneliğinizin süresi dolmuş veya aktif değil. "+action+" için lütfen paketinizi yenileyin.",
		errx.ErrForbidden,
	)
}

// CanCreatePlan verifies that the clinic has an active subscription, allows the requested plan kind,
// and has not exhausted their period quota.
func (s *Service) CanCreatePlan(ctx context.Context, clinicID id.ID, kind string) error {
	if clinicID.IsZero() {
		return errx.New("invalid_clinic_id", "clinic id is required", errx.ErrInvalid)
	}
	sub, err := s.loadRolled(ctx, clinicID)
	if err != nil {
		if errors.Is(err, errx.ErrNotFound) {
			return errx.New("subscription_required", "Tedavi planı oluşturabilmek için aktif bir aboneliğiniz olmalıdır.", errx.ErrForbidden)
		}
		return err
	}

	now := s.clock.Now()
	if !sub.IsActive(now) {
		return inactiveSubscriptionErr(sub, "Yeni tedavi planı oluşturmak")
	}

	if !sub.AllowsKind(kind) {
		return errx.New("upgrade_required", "İnteraktif 3D sunumu oluşturmak için Professional paketine yükseltmeniz gerekir.", errx.ErrForbidden)
	}

	if sub.IsQuotaExceeded() {
		return errx.New("quota_exceeded", "Aylık belge krediniz doldu. Ek kredi paketi satın alabilir veya yeni dönem başlangıcını bekleyebilirsiniz.", errx.ErrForbidden)
	}

	return nil
}

func (s *Service) RecordPlanUsage(ctx context.Context, clinicID id.ID) error {
	if clinicID.IsZero() {
		return errx.New("invalid_clinic_id", "clinic id is required", errx.ErrInvalid)
	}
	if _, err := s.loadRolled(ctx, clinicID); err != nil {
		return err
	}
	return s.store.IncrementPlanCount(ctx, clinicID)
}

// CanCreateDraft verifies that the clinic has an active subscription and allows the requested plan kind
// without consuming PDF quota (PDF quota is enforced and deducted when the plan is locked/ready).
func (s *Service) CanCreateDraft(ctx context.Context, clinicID id.ID, kind string) error {
	if clinicID.IsZero() {
		return errx.New("invalid_clinic_id", "clinic id is required", errx.ErrInvalid)
	}
	sub, err := s.loadRolled(ctx, clinicID)
	if err != nil {
		if errors.Is(err, errx.ErrNotFound) {
			return errx.New("subscription_required", "Tedavi planı oluşturabilmek için aktif bir aboneliğiniz olmalıdır.", errx.ErrForbidden)
		}
		return err
	}
	if !sub.IsActive(s.clock.Now()) {
		return inactiveSubscriptionErr(sub, "Yeni tedavi planı oluşturmak")
	}
	if !sub.AllowsKind(kind) {
		return errx.New("upgrade_required", "İnteraktif 3D sunumu oluşturmak için Professional paketine yükseltmeniz gerekir.", errx.ErrForbidden)
	}
	return nil
}

// CanUsePDFQuota verifies that the clinic has an active subscription and remaining monthly PDF quota.
func (s *Service) CanUsePDFQuota(ctx context.Context, clinicID id.ID) error {
	if clinicID.IsZero() {
		return errx.New("invalid_clinic_id", "clinic id is required", errx.ErrInvalid)
	}
	sub, err := s.loadRolled(ctx, clinicID)
	if err != nil {
		if errors.Is(err, errx.ErrNotFound) {
			return errx.New("subscription_required", "PDF sunumu oluşturabilmek için aktif bir aboneliğiniz olmalıdır.", errx.ErrForbidden)
		}
		return err
	}
	if !sub.IsActive(s.clock.Now()) {
		return inactiveSubscriptionErr(sub, "PDF sunumu oluşturmak")
	}
	if sub.IsQuotaExceeded() {
		return errx.New("quota_exceeded", "Aylık belge krediniz doldu. Ek kredi paketi satın alabilir veya yeni dönem başlangıcını bekleyebilirsiniz.", errx.ErrForbidden)
	}
	return nil
}

// RecordPDFUsage increments the monthly PDF usage counter.
func (s *Service) RecordPDFUsage(ctx context.Context, clinicID id.ID) error {
	return s.RecordPlanUsage(ctx, clinicID)
}

// CanCreateWebPresentation verifies that the clinic has an active subscription and tier access
// for interactive web presentations (per-document credit is enforced when locking the plan).
func (s *Service) CanCreateWebPresentation(ctx context.Context, clinicID id.ID) error {
	if clinicID.IsZero() {
		return errx.New("invalid_clinic_id", "clinic id is required", errx.ErrInvalid)
	}
	sub, err := s.loadRolled(ctx, clinicID)
	if err != nil {
		if errors.Is(err, errx.ErrNotFound) {
			return errx.New("subscription_required", "Web sunumu oluşturabilmek için aktif bir aboneliğiniz olmalıdır.", errx.ErrForbidden)
		}
		return err
	}
	if !sub.IsActive(s.clock.Now()) {
		return inactiveSubscriptionErr(sub, "Web sunumu oluşturmak")
	}
	if !sub.Plan.HasPatientPortal && !sub.Plan.Tier.AllowsUltimate() {
		return errx.New("upgrade_required", "İnteraktif web sunumu oluşturmak için Professional paketine yükseltmeniz gerekir.", errx.ErrForbidden)
	}
	return nil
}

// RecordWebPresentationUsage increments the monthly web presentation usage counter.
func (s *Service) RecordWebPresentationUsage(ctx context.Context, clinicID id.ID) error {
	if clinicID.IsZero() {
		return errx.New("invalid_clinic_id", "clinic id is required", errx.ErrInvalid)
	}
	if _, err := s.loadRolled(ctx, clinicID); err != nil {
		return err
	}
	return s.store.IncrementWebPresentationCount(ctx, clinicID)
}

