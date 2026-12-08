package app

import (
	"context"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
	"github.com/treatment-plus/treatment-plus-be/internal/subscription/domain"
)

type SubscriptionStore interface {
	ListPlans(ctx context.Context) ([]domain.SubscriptionPlan, error)
	GetPlan(ctx context.Context, planID string) (domain.SubscriptionPlan, error)
	ListAddonPacks(ctx context.Context) ([]domain.CreditAddonPack, error)
	GetAddonPack(ctx context.Context, packID string) (domain.CreditAddonPack, error)
	IncrementAddonPurchaseCount(ctx context.Context, packID string) error
	GetClinicSubscription(ctx context.Context, clinicID id.ID) (domain.ClinicSubscription, error)
	UpsertClinicSubscription(ctx context.Context, sub domain.ClinicSubscription) error
	IncrementPlanCount(ctx context.Context, clinicID id.ID) error
	IncrementWebPresentationCount(ctx context.Context, clinicID id.ID) error
	// AddBonusPlanQuota adds one-time extra credits for the current monthly usage window.
	AddBonusPlanQuota(ctx context.Context, clinicID id.ID, credits int) error
	// ResetUsage starts a new monthly usage window with zero counters.
	ResetUsage(ctx context.Context, clinicID id.ID, periodStart time.Time) error
	GetPlatformSetting(ctx context.Context, key string) (string, error)
}

// LocaleResolver optionally resolves a clinic's configured UI locale ("tr", "en", "ar", "ru").
type LocaleResolver interface {
	GetClinicLocale(ctx context.Context, clinicID id.ID) (string, error)
}

