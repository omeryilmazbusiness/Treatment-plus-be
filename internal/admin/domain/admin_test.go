package domain

import (
	"testing"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	subdomain "github.com/treatment-plus/treatment-plus-be/internal/subscription/domain"
)

func sp(s string) *string { return &s }
func ip(i int) *int       { return &i }

func trialSub(now time.Time) subdomain.ClinicSubscription {
	return subdomain.ClinicSubscription{
		PlanID:             subdomain.PlanIDFreeTrial,
		Plan:               subdomain.SubscriptionPlan{ID: subdomain.PlanIDFreeTrial, PlanQuota: 3, Tier: subdomain.TierClassic},
		Status:             subdomain.StatusTrialing,
		CurrentPeriodStart: now,
		CurrentPeriodEnd:   now.AddDate(10, 0, 0),
		UsagePeriodStart:   now,
		PlansCreatedCount:  2,
	}
}

func TestPatchChangePlanResetsUsage(t *testing.T) {
	now := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	plan := subdomain.SubscriptionPlan{ID: "classic_monthly", PlanQuota: 30, BillingInterval: subdomain.IntervalMonth, Tier: subdomain.TierClassic}
	got, err := SubscriptionPatch{PlanID: sp("classic_monthly")}.Apply(trialSub(now), &plan, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.PlanID != "classic_monthly" || got.Status != subdomain.StatusActive || got.PlansCreatedCount != 0 {
		t.Fatalf("unexpected: %+v", got)
	}
	if !got.CurrentPeriodEnd.Equal(now.AddDate(0, 1, 0)) {
		t.Fatalf("period end %v", got.CurrentPeriodEnd)
	}
}

func TestPatchExplicitFieldsWinOverPlanDefaults(t *testing.T) {
	now := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	plan := subdomain.SubscriptionPlan{ID: "ultimate_yearly", PlanQuota: 60, BillingInterval: subdomain.IntervalYear, Tier: subdomain.TierUltimate}
	end := now.AddDate(0, 6, 0)
	got, err := SubscriptionPatch{PlanID: sp("ultimate_yearly"), PeriodEnd: &end, BonusPlanQuota: ip(5), PlansCreatedCount: ip(4)}.Apply(trialSub(now), &plan, now)
	if err != nil {
		t.Fatal(err)
	}
	if !got.CurrentPeriodEnd.Equal(end) || got.BonusPlanQuota != 5 || got.PlansCreatedCount != 4 {
		t.Fatalf("unexpected: %+v", got)
	}
	if got.EffectivePlanQuota() != 65 {
		t.Fatalf("quota %d", got.EffectivePlanQuota())
	}
}

func TestPatchAddCredits(t *testing.T) {
	now := time.Now().UTC()
	cur := trialSub(now)
	got, err := SubscriptionPatch{AddCredits: ip(10)}.Apply(cur, nil, now)
	if err != nil || got.BonusPlanQuota != 10 || got.PlansCreatedCount != 2 {
		t.Fatalf("got %+v %v", got, err)
	}
	if _, err := (SubscriptionPatch{AddCredits: ip(-1)}).Apply(cur, nil, now); !errx.Is(err, errx.ErrInvalid) {
		t.Fatalf("negative result must be invalid, got %v", err)
	}
}

func TestPatchRejectsBadValues(t *testing.T) {
	now := time.Now().UTC()
	cur := trialSub(now)
	cases := []SubscriptionPatch{
		{Status: sp("nonsense")},
		{PlansCreatedCount: ip(-1)},
		{BonusPlanQuota: ip(MaxCredits + 1)},
	}
	for i, c := range cases {
		if _, err := c.Apply(cur, nil, now); !errx.Is(err, errx.ErrInvalid) {
			t.Fatalf("case %d: want invalid, got %v", i, err)
		}
	}
}

func TestSubscriptionInfoShowsRolledUsage(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	sub := subdomain.ClinicSubscription{
		PlanID: "classic_monthly",
		Plan:   subdomain.SubscriptionPlan{ID: "classic_monthly", PlanQuota: 30, WebPresentationQuota: 0},
		Status: subdomain.StatusActive, CurrentPeriodStart: start, CurrentPeriodEnd: start.AddDate(1, 0, 0),
		UsagePeriodStart: start, PlansCreatedCount: 30, BonusPlanQuota: 10,
	}
	info := NewSubscriptionInfo(sub, start.AddDate(0, 0, 10))
	if info.PlanQuota != 40 || info.QuotaRemaining != 10 {
		t.Fatalf("in window: %+v", info)
	}
	info = NewSubscriptionInfo(sub, start.AddDate(0, 2, 0))
	if info.PlansCreatedCount != 0 || info.PlanQuota != 30 || info.QuotaRemaining != 30 {
		t.Fatalf("after rollover: %+v", info)
	}
}

func TestFilterNormalize(t *testing.T) {
	f, err := UserFilter{Role: " Clinic ", Limit: 9999}.Normalize()
	if err != nil || f.Role != "clinic" || f.Limit != MaxPageSize || f.Sort != "created_at" || !f.Desc {
		t.Fatalf("got %+v %v", f, err)
	}
	for _, bad := range []UserFilter{{Role: "root"}, {Sort: "password_hash"}, {Account: "x"}, {SubStatus: "x"}} {
		if _, err := bad.Normalize(); !errx.Is(err, errx.ErrInvalid) {
			t.Fatalf("%+v should be invalid, got %v", bad, err)
		}
	}
}
