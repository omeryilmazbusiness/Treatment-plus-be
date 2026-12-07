package mem

import (
	"context"
	"sync"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
	"github.com/treatment-plus/treatment-plus-be/internal/subscription/domain"
)

type Store struct {
	mu       sync.RWMutex
	plans    map[string]domain.SubscriptionPlan
	subs     map[id.ID]domain.ClinicSubscription
	settings map[string]string
}

func New() *Store {
	s := &Store{
		plans:    make(map[string]domain.SubscriptionPlan),
		subs:     make(map[id.ID]domain.ClinicSubscription),
		settings: make(map[string]string),
	}
	// Seed default plans
	now := time.Now().UTC()
	s.plans["classic_monthly"] = domain.SubscriptionPlan{
		ID:              "classic_monthly",
		Tier:            domain.TierClassic,
		Name:            "Communication (Monthly)",
		BillingInterval: domain.IntervalMonth,
		PriceCents:      6000,
		Currency:        "USD",
		PlanQuota:       30,
		Has3DViz:        true,
		IsActive:        true,
		CreatedAt:       now,
	}
	s.plans["classic_yearly"] = domain.SubscriptionPlan{
		ID:              "classic_yearly",
		Tier:            domain.TierClassic,
		Name:            "Communication (Yearly)",
		BillingInterval: domain.IntervalYear,
		PriceCents:      60000,
		Currency:        "USD",
		PlanQuota:       30,
		Has3DViz:        true,
		IsActive:        true,
		CreatedAt:       now,
	}
	s.plans["ultimate_monthly"] = domain.SubscriptionPlan{
		ID:                   "ultimate_monthly",
		Tier:                 domain.TierUltimate,
		Name:                 "Professional (Monthly)",
		BillingInterval:      domain.IntervalMonth,
		PriceCents:           10000,
		Currency:             "USD",
		PlanQuota:            60,
		WebPresentationQuota: 20,
		Has3DViz:             true,
		HasPatientPortal:     true,
		HasTelemetry:         true,
		HasDigitalSignature:  true,
		IsActive:             true,
		CreatedAt:            now,
	}
	s.plans["ultimate_yearly"] = domain.SubscriptionPlan{
		ID:                   "ultimate_yearly",
		Tier:                 domain.TierUltimate,
		Name:                 "Professional (Yearly)",
		BillingInterval:      domain.IntervalYear,
		PriceCents:           100000,
		Currency:             "USD",
		PlanQuota:            60,
		WebPresentationQuota: 20,
		Has3DViz:             true,
		HasPatientPortal:     true,
		HasTelemetry:         true,
		HasDigitalSignature:  true,
		HasOnboardingSession: true,
		IsActive:             true,
		CreatedAt:            now,
	}
	s.plans[domain.PlanIDFreeZero] = domain.SubscriptionPlan{
		ID:              domain.PlanIDFreeZero,
		Tier:            domain.TierClassic,
		Name:            "Ücretsiz",
		BillingInterval: domain.IntervalYear,
		PriceCents:      0,
		Currency:        "USD",
		PlanQuota:       0,
		IsActive:        false,
		CreatedAt:       now,
	}
	s.plans[domain.PlanIDFreeTrial] = domain.SubscriptionPlan{
		ID:              domain.PlanIDFreeTrial,
		Tier:            domain.TierClassic,
		Name:            "Ücretsiz Deneme (7 Hak)",
		BillingInterval: domain.IntervalYear,
		PriceCents:      0,
		Currency:        "USD",
		PlanQuota:       7,
		IsActive:        false,
		CreatedAt:       now,
	}
	return s
}

func (s *Store) ListPlans(ctx context.Context) ([]domain.SubscriptionPlan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]domain.SubscriptionPlan, 0, len(s.plans))
	for _, p := range s.plans {
		if !p.IsActive {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *Store) GetPlan(ctx context.Context, planID string) (domain.SubscriptionPlan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, ok := s.plans[planID]
	if !ok {
		return domain.SubscriptionPlan{}, errx.New("plan_not_found", "subscription plan not found", errx.ErrNotFound)
	}
	return p, nil
}

func (s *Store) ListAddonPacks(ctx context.Context) ([]domain.CreditAddonPack, error) {
	out := make([]domain.CreditAddonPack, 0, len(domain.CreditAddonPacks))
	for _, p := range domain.CreditAddonPacks {
		if !p.IsActive {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *Store) GetAddonPack(ctx context.Context, packID string) (domain.CreditAddonPack, error) {
	p, ok := domain.FindCreditAddonPack(packID)
	if !ok {
		return domain.CreditAddonPack{}, errx.New("addon_not_found", "credit addon pack not found", errx.ErrNotFound)
	}
	return p, nil
}

func (s *Store) IncrementAddonPurchaseCount(_ context.Context, _ string) error {
	return nil
}

func (s *Store) GetClinicSubscription(ctx context.Context, clinicID id.ID) (domain.ClinicSubscription, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sub, ok := s.subs[clinicID]
	if !ok {
		return domain.ClinicSubscription{}, errx.New("subscription_not_found", "clinic has no active subscription", errx.ErrNotFound)
	}
	return sub, nil
}

func (s *Store) UpsertClinicSubscription(ctx context.Context, sub domain.ClinicSubscription) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.subs[sub.WorkspaceID] = sub
	return nil
}

func (s *Store) IncrementPlanCount(ctx context.Context, clinicID id.ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	sub, ok := s.subs[clinicID]
	if !ok {
		return errx.New("subscription_not_found", "clinic has no active subscription", errx.ErrNotFound)
	}
	sub.PlansCreatedCount++
	s.subs[clinicID] = sub
	return nil
}

func (s *Store) IncrementWebPresentationCount(ctx context.Context, clinicID id.ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	sub, ok := s.subs[clinicID]
	if !ok {
		return errx.New("subscription_not_found", "clinic has no active subscription", errx.ErrNotFound)
	}
	sub.WebPresentationsCreatedCount++
	s.subs[clinicID] = sub
	return nil
}

func (s *Store) AddBonusPlanQuota(ctx context.Context, clinicID id.ID, credits int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	sub, ok := s.subs[clinicID]
	if !ok {
		return errx.New("subscription_not_found", "clinic has no active subscription", errx.ErrNotFound)
	}
	sub.BonusPlanQuota += credits
	s.subs[clinicID] = sub
	return nil
}

func (s *Store) ResetUsage(ctx context.Context, clinicID id.ID, periodStart time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	sub, ok := s.subs[clinicID]
	if !ok {
		return errx.New("subscription_not_found", "clinic has no active subscription", errx.ErrNotFound)
	}
	if !sub.UsagePeriodStart.Before(periodStart) {
		return nil
	}
	sub.PlansCreatedCount = 0
	sub.WebPresentationsCreatedCount = 0
	sub.BonusPlanQuota = 0
	sub.UsagePeriodStart = periodStart
	s.subs[clinicID] = sub
	return nil
}

func (s *Store) GetPlatformSetting(ctx context.Context, key string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings[key], nil
}

func (s *Store) SetPlatformSetting(key, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings[key] = value
}
