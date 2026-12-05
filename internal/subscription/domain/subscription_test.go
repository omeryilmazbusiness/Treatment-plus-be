package domain_test

import (
	"testing"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
	"github.com/treatment-plus/treatment-plus-be/internal/subscription/domain"
)

func TestPlanTier_Permissions(t *testing.T) {
	classic, err := domain.ParsePlanTier("classic")
	if err != nil {
		t.Fatal(err)
	}
	if classic.AllowsUltimate() {
		t.Error("classic tier should not allow ultimate")
	}
	if !classic.AllowsClassic() {
		t.Error("classic tier should allow classic")
	}

	ultimate, err := domain.ParsePlanTier("ultimate")
	if err != nil {
		t.Fatal(err)
	}
	if !ultimate.AllowsUltimate() {
		t.Error("ultimate tier should allow ultimate")
	}
	if !ultimate.AllowsClassic() {
		t.Error("ultimate tier should allow classic")
	}

	ent, err := domain.ParsePlanTier("enterprise")
	if err != nil {
		t.Fatal(err)
	}
	if !ent.AllowsUltimate() {
		t.Error("enterprise tier should allow ultimate")
	}
}

func TestClinicSubscription_QuotaAndState(t *testing.T) {
	now := time.Now().UTC()
	sub := domain.ClinicSubscription{
		ID:          id.New(),
		WorkspaceID: id.New(),
		PlanID:      "classic_monthly",
		Plan: domain.SubscriptionPlan{
			ID:        "classic_monthly",
			Tier:      domain.TierClassic,
			PlanQuota: 30,
		},
		Status:             domain.StatusActive,
		CurrentPeriodStart: now.Add(-24 * time.Hour),
		CurrentPeriodEnd:   now.Add(29 * 24 * time.Hour),
		PlansCreatedCount:  10,
	}

	if !sub.IsActive(now) {
		t.Error("expected subscription to be active")
	}
	if sub.IsQuotaExceeded() {
		t.Error("expected quota not to be exceeded")
	}
	if sub.QuotaRemaining() != 20 {
		t.Errorf("expected 20 remaining quota, got %d", sub.QuotaRemaining())
	}
	if sub.AllowsKind("ultimate") {
		t.Error("classic subscription should not allow ultimate plan")
	}
	if !sub.AllowsKind("classic") {
		t.Error("classic subscription should allow classic plan")
	}

	// Test quota exceeded
	sub.PlansCreatedCount = 30
	if !sub.IsQuotaExceeded() {
		t.Error("expected quota to be exceeded at 30/30")
	}
	if sub.QuotaRemaining() != 0 {
		t.Errorf("expected 0 remaining quota, got %d", sub.QuotaRemaining())
	}

	// Test unlimited quota
	sub.Plan.PlanQuota = -1
	sub.Plan.Tier = domain.TierUltimate
	if sub.IsQuotaExceeded() {
		t.Error("unlimited plan should never exceed quota")
	}
	if sub.QuotaRemaining() != -1 {
		t.Errorf("expected -1 unlimited quota, got %d", sub.QuotaRemaining())
	}
	if !sub.AllowsKind("ultimate") {
		t.Error("ultimate subscription should allow ultimate plan")
	}
}


func TestClinicSubscription_RollUsage(t *testing.T) {
	start := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	sub := domain.ClinicSubscription{UsagePeriodStart: start, PlansCreatedCount: 12}

	same, changed := sub.RollUsage(start.AddDate(0, 0, 10))
	if changed || same.PlansCreatedCount != 12 {
		t.Fatalf("inside the window nothing should change: %+v changed=%v", same, changed)
	}

	later, changed := sub.RollUsage(start.AddDate(0, 3, 5))
	if !changed || later.PlansCreatedCount != 0 {
		t.Fatalf("crossing windows must reset: %+v changed=%v", later, changed)
	}
	if !later.UsagePeriodStart.After(start) || later.UsagePeriodEnd().Before(start.AddDate(0, 3, 5)) {
		t.Fatalf("window must contain now, got start=%s", later.UsagePeriodStart)
	}

	legacy := domain.ClinicSubscription{CurrentPeriodStart: start, PlansCreatedCount: 3}
	got, _ := legacy.RollUsage(start.AddDate(0, 0, 1))
	if got.UsagePeriodStart.IsZero() || got.PlansCreatedCount != 3 {
		t.Fatalf("zero usage start must fall back to period start: %+v", got)
	}

	paused := domain.ClinicSubscription{
		Status:            domain.StatusPaused,
		UsagePeriodStart:  start,
		PlansCreatedCount: 5,
		BonusPlanQuota:    10,
	}
	stillPaused, changed := paused.RollUsage(start.AddDate(0, 2, 0))
	if changed || stillPaused.PlansCreatedCount != 5 || stillPaused.BonusPlanQuota != 10 {
		t.Fatalf("paused subscription must not roll over usage: %+v changed=%v", stillPaused, changed)
	}
}

func TestClinicSubscription_UsagePeriodEndCappedByCurrentPeriodEnd(t *testing.T) {
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	shortEnd := start.AddDate(0, 0, 5)
	sub := domain.ClinicSubscription{
		UsagePeriodStart: start,
		CurrentPeriodEnd: shortEnd,
	}
	if !sub.UsagePeriodEnd().Equal(shortEnd) {
		t.Fatalf("expected UsagePeriodEnd to be capped at %s, got %s", shortEnd, sub.UsagePeriodEnd())
	}

	longEnd := start.AddDate(0, 3, 0)
	sub.CurrentPeriodEnd = longEnd
	expectedMonthly := start.AddDate(0, 1, 0)
	if !sub.UsagePeriodEnd().Equal(expectedMonthly) {
		t.Fatalf("expected monthly UsagePeriodEnd %s, got %s", expectedMonthly, sub.UsagePeriodEnd())
	}
}
