package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/clock"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
	"github.com/treatment-plus/treatment-plus-be/internal/subscription/app"
	"github.com/treatment-plus/treatment-plus-be/internal/subscription/mem"
)

func TestSubscriptionService_FullLifecycle(t *testing.T) {
	ctx := context.Background()
	store := mem.New()
	clk := clock.System{}
	svc := app.NewService(store, clk)

	clinicID := id.New()

	// 1. List Plans
	plans, err := svc.ListPlans(ctx)
	if err != nil {
		t.Fatalf("ListPlans failed: %v", err)
	}
	if len(plans) < 4 {
		t.Fatalf("expected at least 4 plans, got %d", len(plans))
	}

	// 2. Unsubscribed clinic cannot create plans
	err = svc.CanCreatePlan(ctx, clinicID, "classic")
	if err == nil || !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for unsubscribed clinic, got: %v", err)
	}

	// 3. Subscribe to Classic Monthly
	sub, err := svc.Subscribe(ctx, clinicID, "classic_monthly")
	if err != nil {
		t.Fatalf("Subscribe failed: %v", err)
	}
	if sub.Tier != "classic" {
		t.Fatalf("expected tier classic, got %s", sub.Tier)
	}
	if sub.PlanQuota != 30 {
		t.Fatalf("expected plan quota 30, got %d", sub.PlanQuota)
	}

	// 4. Classic tier can create classic plan, but CANNOT create ultimate plan
	if err := svc.CanCreatePlan(ctx, clinicID, "classic"); err != nil {
		t.Fatalf("expected classic plan to be permitted, got: %v", err)
	}
	err = svc.CanCreatePlan(ctx, clinicID, "ultimate")
	if err == nil || !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for ultimate on classic tier, got: %v", err)
	}

	// 5. Upgrade to Ultimate Yearly (change tier)
	upgraded, err := svc.ChangeTier(ctx, clinicID, "ultimate_yearly")
	if err != nil {
		t.Fatalf("ChangeTier failed: %v", err)
	}
	if upgraded.Tier != "ultimate" {
		t.Fatalf("expected tier ultimate, got %s", upgraded.Tier)
	}
	if upgraded.BillingInterval != "year" {
		t.Fatalf("expected interval year, got %s", upgraded.BillingInterval)
	}
	if upgraded.PlanQuota != 60 {
		t.Fatalf("expected professional monthly allowance 60, got %d", upgraded.PlanQuota)
	}

	// 6. Now Ultimate plan is permitted
	if err := svc.CanCreatePlan(ctx, clinicID, "ultimate"); err != nil {
		t.Fatalf("expected ultimate plan to be permitted on ultimate tier, got: %v", err)
	}

	// 7. Record plan usage
	if err := svc.RecordPlanUsage(ctx, clinicID); err != nil {
		t.Fatalf("RecordPlanUsage failed: %v", err)
	}

	cur, err := svc.GetCurrentSubscription(ctx, clinicID)
	if err != nil {
		t.Fatalf("GetCurrentSubscription failed: %v", err)
	}
	if cur.PlansCreatedCount != 1 {
		t.Fatalf("expected plans created count 1, got %d", cur.PlansCreatedCount)
	}

	// 8. Submit Demo Request
	demo, err := svc.SubmitDemoRequest(ctx, app.SubmitDemoInput{
		WebsiteURL:  "https://dentsmile.com",
		ClinicName:  "DentSmile",
		ContactName: "Dr. Alex",
		Email:       "alex@dentsmile.com",
		Phone:       "+447700900123",
	})
	if err != nil {
		t.Fatalf("SubmitDemoRequest failed: %v", err)
	}
	if demo.WebsiteURL != "https://dentsmile.com" {
		t.Fatalf("expected website url https://dentsmile.com, got %s", demo.WebsiteURL)
	}

	// 9. Cancel subscription (sets cancel_at_period_end)
	canceled, err := svc.CancelSubscription(ctx, clinicID)
	if err != nil {
		t.Fatalf("CancelSubscription failed: %v", err)
	}
	if !canceled.CancelAtPeriodEnd {
		t.Fatal("expected cancel_at_period_end to be true")
	}
}

func TestSubscriptionService_MonthlyAllowanceResets(t *testing.T) {
	ctx := context.Background()
	store := mem.New()
	start := time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)
	clinicID := id.New()

	svc := app.NewService(store, clock.Fixed{T: start})
	if _, err := svc.Subscribe(ctx, clinicID, "classic_yearly"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		if err := svc.RecordPlanUsage(ctx, clinicID); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.CanCreatePlan(ctx, clinicID, "classic"); !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("expected quota exhausted, got %v", err)
	}

	// Same window, 20 days later: still exhausted.
	svc = app.NewService(store, clock.Fixed{T: start.AddDate(0, 0, 20)})
	cur, err := svc.GetCurrentSubscription(ctx, clinicID)
	if err != nil {
		t.Fatal(err)
	}
	if cur.QuotaRemaining != 0 || cur.UsageDaysRemaining != 11 {
		t.Fatalf("want remaining 0 / 11 days, got %d / %d", cur.QuotaRemaining, cur.UsageDaysRemaining)
	}

	// Next monthly window: counter resets.
	svc = app.NewService(store, clock.Fixed{T: start.AddDate(0, 1, 1)})
	cur, err = svc.GetCurrentSubscription(ctx, clinicID)
	if err != nil {
		t.Fatal(err)
	}
	if cur.PlansCreatedCount != 0 || cur.QuotaRemaining != 30 {
		t.Fatalf("want reset counter, got used=%d remaining=%d", cur.PlansCreatedCount, cur.QuotaRemaining)
	}
	if err := svc.CanCreatePlan(ctx, clinicID, "classic"); err != nil {
		t.Fatalf("expected plan creation after reset, got %v", err)
	}
}

func TestSubscriptionService_WebPresentationQuota(t *testing.T) {
	ctx := context.Background()
	store := mem.New()
	start := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	clinicID := id.New()

	svc := app.NewService(store, clock.Fixed{T: start})

	// Classic tier does not include web presentations
	sub, err := svc.Subscribe(ctx, clinicID, "classic_monthly")
	if err != nil {
		t.Fatal(err)
	}
	if sub.WebPresentationQuota != 0 || sub.WebQuotaRemaining != 0 {
		t.Fatalf("expected 0 web quota on classic, got quota=%d rem=%d", sub.WebPresentationQuota, sub.WebQuotaRemaining)
	}
	if err := svc.CanCreateWebPresentation(ctx, clinicID); !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for classic web presentation, got %v", err)
	}

	// Upgrade to Professional (ultimate): 20 web presentations / month
	sub, err = svc.ChangeTier(ctx, clinicID, "ultimate_monthly")
	if err != nil {
		t.Fatal(err)
	}
	if sub.WebPresentationQuota != 20 || sub.WebQuotaRemaining != 20 {
		t.Fatalf("expected 20 web quota on ultimate, got quota=%d rem=%d", sub.WebPresentationQuota, sub.WebQuotaRemaining)
	}
	for i := 0; i < 20; i++ {
		if err := svc.CanCreateWebPresentation(ctx, clinicID); err != nil {
			t.Fatalf("expected web presentation %d to be allowed, got %v", i+1, err)
		}
		if err := svc.RecordWebPresentationUsage(ctx, clinicID); err != nil {
			t.Fatal(err)
		}
	}
	cur, err := svc.GetCurrentSubscription(ctx, clinicID)
	if err != nil {
		t.Fatal(err)
	}
	if cur.WebPresentationsCreatedCount != 20 || cur.WebQuotaRemaining != 0 {
		t.Fatalf("expected 20 used / 0 remaining, got %d / %d", cur.WebPresentationsCreatedCount, cur.WebQuotaRemaining)
	}
	// Unified per-document credit policy: web presentation does not enforce a separate web quota limit
	if err := svc.CanCreateWebPresentation(ctx, clinicID); err != nil {
		t.Fatalf("expected web presentation to remain allowed under unified credit policy, got %v", err)
	}

	// Next monthly window resets both PDF and web presentation counters
	svc = app.NewService(store, clock.Fixed{T: start.AddDate(0, 1, 1)})
	cur, err = svc.GetCurrentSubscription(ctx, clinicID)
	if err != nil {
		t.Fatal(err)
	}
	if cur.WebPresentationsCreatedCount != 0 || cur.WebQuotaRemaining != 20 {
		t.Fatalf("expected web quota reset to 0/20, got %d/%d", cur.WebPresentationsCreatedCount, cur.WebQuotaRemaining)
	}
}

func TestSubscriptionService_NewClinicGetsThreeFreeCredits(t *testing.T) {
	ctx := context.Background()
	store := mem.New()
	start := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	clinicID := id.New()

	svc := app.NewService(store, clock.Fixed{T: start})

	sub, err := svc.ProvisionNewClinic(ctx, clinicID)
	if err != nil {
		t.Fatalf("ProvisionNewClinic failed: %v", err)
	}
	if sub.PlanQuota != 3 || sub.QuotaRemaining != 3 {
		t.Fatalf("expected 3 free credits, got quota=%d rem=%d", sub.PlanQuota, sub.QuotaRemaining)
	}
	if sub.AllowsUltimate {
		t.Fatalf("expected new clinic trial to be PDF-only (classic), got allows_ultimate=true")
	}
	if err := svc.CanCreateWebPresentation(ctx, clinicID); !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("expected web presentation to be forbidden on trial, got %v", err)
	}

	// Use all 3 free credits
	for i := 0; i < 3; i++ {
		if err := svc.CanUsePDFQuota(ctx, clinicID); err != nil {
			t.Fatalf("expected credit %d to succeed, got %v", i+1, err)
		}
		if err := svc.RecordPDFUsage(ctx, clinicID); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.CanUsePDFQuota(ctx, clinicID); !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("expected quota exhausted after 3 free credits, got %v", err)
	}

	// Next month: one-time welcome credits must NOT reset
	svc = app.NewService(store, clock.Fixed{T: start.AddDate(0, 2, 0)})
	cur, err := svc.GetCurrentSubscription(ctx, clinicID)
	if err != nil {
		t.Fatal(err)
	}
	if cur.QuotaRemaining != 0 {
		t.Fatalf("expected trial credits not to reset monthly, got remaining=%d", cur.QuotaRemaining)
	}

	// Upgrading to Professional unlocks web presentation and resets quota to 60
	upgraded, err := svc.ChangeTier(ctx, clinicID, "ultimate_monthly")
	if err != nil {
		t.Fatalf("ChangeTier failed: %v", err)
	}
	if upgraded.PlanQuota != 60 || upgraded.QuotaRemaining != 60 || !upgraded.AllowsUltimate {
		t.Fatalf("expected 60 credits & ultimate access, got quota=%d rem=%d ultimate=%v", upgraded.PlanQuota, upgraded.QuotaRemaining, upgraded.AllowsUltimate)
	}
	if err := svc.CanCreateWebPresentation(ctx, clinicID); err != nil {
		t.Fatalf("expected web presentation allowed on Professional, got %v", err)
	}
}
