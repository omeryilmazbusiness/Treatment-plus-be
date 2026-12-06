package pg_test

import (
	"context"
	"errors"
	"testing"
	"time"

	adminapp "github.com/treatment-plus/treatment-plus-be/internal/admin/app"
	admindomain "github.com/treatment-plus/treatment-plus-be/internal/admin/domain"
	adminpg "github.com/treatment-plus/treatment-plus-be/internal/admin/pg"
	identityapp "github.com/treatment-plus/treatment-plus-be/internal/identity/app"
	identitydomain "github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	identitypg "github.com/treatment-plus/treatment-plus-be/internal/identity/pg"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/authn"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/postgres/pgtest"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/clock"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

func ptr[T any](v T) *T { return &v }

// TestAdminPG_EndToEnd needs a reachable Postgres (see .env.example); it skips otherwise.
func TestAdminPG_EndToEnd(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Open(t)
	clk := clock.System{}

	tokens, err := authn.NewJWT(config.Auth{JWTAccessSecret: "test-jwt-access-secret-32bytes-ok!", AccessTTL: time.Minute}, clk)
	if err != nil {
		t.Fatal(err)
	}
	idStore := identitypg.New(pool)
	idSvc, err := identityapp.NewService(idStore, idStore, idStore, idStore, authn.FastArgon2id(), tokens, clk, time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	idSvc.WithUserGate(idStore)

	store := adminpg.New(pool)
	svc := adminapp.NewService(store, authn.FastArgon2id(), clk, nil).WithSessionGuard(tokens)

	suffix := id.New().String()
	rootEmail := "root-" + suffix + "@test.com"
	createdRoot := false
	if exists, _ := store.RootAdminExists(ctx); !exists {
		created, err := svc.EnsureRootAdmin(ctx, "Main Admin", rootEmail, "password123")
		if err != nil || !created {
			t.Fatalf("ensure root: %v %v", created, err)
		}
		createdRoot = true
	}
	// Idempotent: a second call must not create or fail.
	if created, err := svc.EnsureRootAdmin(ctx, "Main Admin", "other-"+suffix+"@test.com", "password123"); err != nil || created {
		t.Fatalf("second ensure: %v %v", created, err)
	}

	// A regular account.
	reg, err := idSvc.Register(ctx, identityapp.RegisterInput{
		Name: "Clinic Adm " + suffix[:6], Email: "adm-" + suffix + "@test.com", Password: "password123", Role: "clinic",
		Clinic:        identityapp.RequiredClinic("+90 555 111 2233"),
		TermsAccepted: true,
		TermsVersion:  identitydomain.CurrentTermsVersion,
		TermsLocale:   "tr",
	})
	if err != nil {
		t.Fatal(err)
	}
	userID := reg.Account.User.ID
	planID := "test_" + suffix[len(suffix)-8:]
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM tp_subscription_plans WHERE id = lower($1)`, planID)
		_, _ = pool.Exec(bg, `DELETE FROM tp_clinics WHERE owner_user_id = $1`, userID.UUIDString())
		_, _ = pool.Exec(bg, `DELETE FROM tp_users WHERE id = $1`, userID.UUIDString())
		if createdRoot {
			_, _ = pool.Exec(bg, `DELETE FROM tp_clinics WHERE owner_user_id IN (SELECT id FROM tp_users WHERE email = $1)`, rootEmail)
			_, _ = pool.Exec(bg, `DELETE FROM tp_users WHERE email = $1`, rootEmail)
		}
	})

	// Acting admin = the root admin (look it up by role, not by the email we may not own).
	adminPage, _, err := store.ListUsers(ctx, admindomain.UserFilter{Role: "admin", Limit: 50, Sort: "created_at"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var root admindomain.UserSummary
	for _, u := range adminPage {
		if u.IsRootAdmin {
			root = u
		}
	}
	if root.UserID.IsZero() {
		t.Fatal("root admin not found in list")
	}
	actx := ctxkey.WithUserID(ctxkey.WithRole(ctx, "admin"), root.UserID.String())

	// Non-admin callers are rejected by the service itself.
	uctx := ctxkey.WithUserID(ctxkey.WithRole(ctx, "clinic"), userID.String())
	if _, err := svc.Overview(uctx); !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("non-admin overview: want forbidden, got %v", err)
	}

	ov, err := svc.Overview(actx)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if len(ov.DailyActivity) != 30 {
		t.Fatalf("overview daily_activity: want 30 days, got %d", len(ov.DailyActivity))
	}
	lastDay := ov.DailyActivity[len(ov.DailyActivity)-1]
	if lastDay.NewUsers < 1 {
		t.Fatalf("overview daily_activity last day (%s): expected >= 1 new user, got %+v", lastDay.Date, lastDay)
	}

	// Give the account a package, then extra credits.
	info, err := svc.UpdateSubscription(actx, userID, adminapp.UpdateSubscriptionInput{PlanID: ptr("classic_monthly")})
	if err != nil {
		t.Fatalf("assign plan: %v", err)
	}
	if info.PlanID != "classic_monthly" || info.PlansCreatedCount != 0 {
		t.Fatalf("assign: %+v", info)
	}
	info, err = svc.UpdateSubscription(actx, userID, adminapp.UpdateSubscriptionInput{AddCredits: ptr(7), PlansCreatedCount: ptr(2)})
	if err != nil {
		t.Fatal(err)
	}
	if info.BonusPlanQuota != 7 || info.PlansCreatedCount != 2 || info.PlanQuota != info.BasePlanQuota+7 {
		t.Fatalf("credits: %+v", info)
	}

	detail, err := svc.GetUser(actx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Subscription == nil || detail.Subscription.PlanID != "classic_monthly" || detail.Role != "clinic" {
		t.Fatalf("detail: %+v", detail)
	}

	page, err := svc.ListUsers(actx, admindomain.UserFilter{Query: "adm-" + suffix, PlanID: "classic_monthly"})
	if err != nil || page.Total != 1 || page.Items[0].UserID != userID {
		t.Fatalf("list: %+v %v", page, err)
	}

	// Free welcome credits.
	origFT, err := svc.GetFreeTrial(actx)
	if err != nil {
		t.Fatalf("get free trial: %v", err)
	}
	ft, err := svc.SetFreeTrialCredits(actx, 5)
	if err != nil || ft.Credits != 5 {
		t.Fatalf("free trial: %+v %v", ft, err)
	}
	defer func() { _, _ = svc.SetFreeTrialCredits(actx, origFT.Credits) }()

	// Package catalog.
	if _, err := svc.CreatePlan(actx, adminapp.PlanInput{
		ID: planID, Tier: "classic", Name: "Test Plan", BillingInterval: "month", PriceCents: 100, PlanQuota: 5, IsActive: true,
	}); err != nil {
		t.Fatalf("create plan: %v", err)
	}
	updated, err := svc.UpdatePlan(actx, planID, adminapp.PlanPatch{PlanQuota: ptr(9), IsActive: ptr(false)})
	if err != nil || updated.PlanQuota != 9 || updated.IsActive {
		t.Fatalf("update plan: %+v %v", updated, err)
	}

	// Suspension blocks login; reactivation restores it.
	if err := svc.SetUserDisabled(actx, userID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := idSvc.Login(ctx, identityapp.LoginInput{Email: reg.Account.User.Email, Password: "password123"}); !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("login while suspended: want forbidden, got %v", err)
	}
	if err := svc.SetUserDisabled(actx, userID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := idSvc.Login(ctx, identityapp.LoginInput{Email: reg.Account.User.Email, Password: "password123"}); err != nil {
		t.Fatalf("login after reactivation: %v", err)
	}

	// Admins cannot suspend themselves.
	if err := svc.SetUserDisabled(actx, root.UserID, true); err == nil {
		t.Fatal("self-suspend must fail")
	}

	// Audit trail recorded the mutations.
	audit, err := svc.ListAudit(actx, 50, 0)
	if err != nil || audit.Total == 0 {
		t.Fatalf("audit: %+v %v", audit, err)
	}
}
