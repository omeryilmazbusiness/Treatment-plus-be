package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/admin/domain"
	identitydomain "github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/clock"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
	subdomain "github.com/treatment-plus/treatment-plus-be/internal/subscription/domain"
)

var planIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_]{2,63}$`)

type Service struct {
	store  Store
	hasher PasswordHasher
	guard  SessionGuard
	clock  clock.Clock
	log    *slog.Logger
}

func NewService(store Store, hasher PasswordHasher, clk clock.Clock, log *slog.Logger) *Service {
	if clk == nil {
		clk = clock.System{}
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{store: store, hasher: hasher, clock: clk, log: log}
}

// WithSessionGuard wires the token cache invalidation used on suspend/reactivate.
func (s *Service) WithSessionGuard(g SessionGuard) *Service {
	s.guard = g
	return s
}

// actor returns the acting admin from the request context. The HTTP layer has already
// required the admin role; this re-checks so the service is safe on its own.
func (s *Service) actor(ctx context.Context) (Target, error) {
	if ctxkey.Role(ctx) != string(identitydomain.RoleAdmin) {
		return Target{}, errx.ErrForbidden
	}
	uid, err := id.Parse(ctxkey.UserID(ctx))
	if err != nil {
		return Target{}, errx.ErrUnauthenticated
	}
	t, err := s.store.FindTarget(ctx, uid)
	if err != nil {
		if errors.Is(err, errx.ErrNotFound) {
			return Target{}, errx.ErrUnauthenticated
		}
		return Target{}, err
	}
	if t.Role != string(identitydomain.RoleAdmin) || t.Disabled {
		return Target{}, errx.ErrForbidden
	}
	return t, nil
}

func (s *Service) audit(ctx context.Context, actor Target, action string, target *id.ID, details map[string]any) {
	if details == nil {
		details = map[string]any{}
	}
	err := s.store.InsertAudit(ctx, domain.AuditEntry{
		ID:           id.New(),
		AdminUserID:  actor.UserID,
		Action:       action,
		TargetUserID: target,
		Details:      details,
		CreatedAt:    s.clock.Now(),
	})
	if err != nil {
		s.log.Warn("admin audit insert failed", "action", action, "err", err)
	}
}

// ---------------------------------------------------------------- overview & users

func (s *Service) Overview(ctx context.Context) (domain.Overview, error) {
	if _, err := s.actor(ctx); err != nil {
		return domain.Overview{}, err
	}
	return s.store.Overview(ctx, s.clock.Now())
}

func (s *Service) ListUsers(ctx context.Context, f domain.UserFilter) (domain.Page[domain.UserSummary], error) {
	if _, err := s.actor(ctx); err != nil {
		return domain.Page[domain.UserSummary]{}, err
	}
	f, err := f.Normalize()
	if err != nil {
		return domain.Page[domain.UserSummary]{}, err
	}
	items, total, err := s.store.ListUsers(ctx, f, s.clock.Now())
	if err != nil {
		return domain.Page[domain.UserSummary]{}, err
	}
	if items == nil {
		items = []domain.UserSummary{}
	}
	return domain.Page[domain.UserSummary]{Items: items, Total: total, Limit: f.Limit, Offset: f.Offset}, nil
}

func (s *Service) GetUser(ctx context.Context, userID id.ID) (domain.UserDetail, error) {
	if _, err := s.actor(ctx); err != nil {
		return domain.UserDetail{}, err
	}
	return s.store.GetUser(ctx, userID, s.clock.Now())
}

// SetUserDisabled suspends or reactivates an account. Suspension also revokes refresh sessions.
func (s *Service) SetUserDisabled(ctx context.Context, userID id.ID, disabled bool) error {
	actor, err := s.actor(ctx)
	if err != nil {
		return err
	}
	target, err := s.manageableTarget(ctx, actor, userID)
	if err != nil {
		return err
	}
	if target.UserID == actor.UserID {
		return errx.New("cannot_disable_self", "you cannot suspend your own account", errx.ErrInvalid)
	}
	now := s.clock.Now()
	if err := s.store.SetUserDisabled(ctx, userID, disabled, now); err != nil {
		return err
	}
	if disabled {
		if err := s.store.RevokeSessions(ctx, userID, now); err != nil {
			return err
		}
	}
	if s.guard != nil {
		s.guard.Forget(userID)
	}
	affectedStaff := 0
	if target.Role == string(identitydomain.RoleClinic) || target.Role == string(identitydomain.RolePersonal) {
		staffIDs, err := s.store.ListWorkspaceStaffIDs(ctx, target.WorkspaceID)
		if err != nil {
			return err
		}
		for _, staffID := range staffIDs {
			if staffID == userID {
				continue
			}
			if err := s.store.SetUserDisabled(ctx, staffID, disabled, now); err != nil {
				return err
			}
			if disabled {
				if err := s.store.RevokeSessions(ctx, staffID, now); err != nil {
					return err
				}
			}
			if s.guard != nil {
				s.guard.Forget(staffID)
			}
			affectedStaff++
		}
	}
	action := "user.reactivate"
	if disabled {
		action = "user.suspend"
	}
	meta := map[string]any{"email": target.Email}
	if affectedStaff > 0 {
		meta["affected_staff_count"] = affectedStaff
	}
	s.audit(ctx, actor, action, &userID, meta)
	return nil
}

// ResetPassword sets a new password for an account and signs it out everywhere.
func (s *Service) ResetPassword(ctx context.Context, userID id.ID, newPassword string) error {
	actor, err := s.actor(ctx)
	if err != nil {
		return err
	}
	target, err := s.manageableTarget(ctx, actor, userID)
	if err != nil {
		return err
	}
	if err := identitydomain.ValidatePassword(newPassword); err != nil {
		return err
	}
	hash, err := s.hasher.Hash(newPassword)
	if err != nil {
		return fmt.Errorf("admin reset password: hash: %w", err)
	}
	now := s.clock.Now()
	if err := s.store.SetPasswordHash(ctx, userID, hash, now); err != nil {
		return err
	}
	if err := s.store.RevokeSessions(ctx, userID, now); err != nil {
		return err
	}
	s.audit(ctx, actor, "user.reset_password", &userID, map[string]any{"email": target.Email})
	return nil
}

// manageableTarget loads the account and enforces that only the root admin manages other admins.
func (s *Service) manageableTarget(ctx context.Context, actor Target, userID id.ID) (Target, error) {
	if userID.IsZero() {
		return Target{}, errx.New("invalid_user_id", "user id is required", errx.ErrInvalid)
	}
	t, err := s.store.FindTarget(ctx, userID)
	if err != nil {
		return Target{}, err
	}
	if t.Role == string(identitydomain.RoleAdmin) && t.UserID != actor.UserID {
		if !actor.IsRootAdmin {
			return Target{}, errx.New("root_admin_required", "only the main admin can manage other admins", errx.ErrForbidden)
		}
		if t.IsRootAdmin {
			return Target{}, errx.New("root_admin_protected", "the main admin account cannot be modified", errx.ErrForbidden)
		}
	}
	return t, nil
}

// ---------------------------------------------------------------- subscriptions

type UpdateSubscriptionInput struct {
	PlanID                       *string
	Status                       *string
	PeriodEnd                    *time.Time
	CancelAtPeriodEnd            *bool
	BonusPlanQuota               *int
	AddCredits                   *int
	PlansCreatedCount            *int
	WebPresentationsCreatedCount *int
	ResetUsage                   bool
}

// UpdateSubscription changes an account's package and/or credits. Plan changes start a fresh
// period with zeroed usage (like a purchase); explicit fields always win over defaults.
func (s *Service) UpdateSubscription(ctx context.Context, userID id.ID, in UpdateSubscriptionInput) (domain.SubscriptionInfo, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return domain.SubscriptionInfo{}, err
	}
	target, err := s.store.FindTarget(ctx, userID)
	if err != nil {
		return domain.SubscriptionInfo{}, err
	}
	if target.Role == string(identitydomain.RoleAdmin) {
		return domain.SubscriptionInfo{}, errx.New("admin_has_no_subscription", "admin accounts have no subscription", errx.ErrInvalid)
	}

	patch := domain.SubscriptionPatch{
		PlanID: in.PlanID, Status: in.Status, PeriodEnd: in.PeriodEnd, CancelAtPeriodEnd: in.CancelAtPeriodEnd,
		BonusPlanQuota: in.BonusPlanQuota, AddCredits: in.AddCredits, PlansCreatedCount: in.PlansCreatedCount,
		WebPresentationsCreatedCount: in.WebPresentationsCreatedCount, ResetUsage: in.ResetUsage,
	}

	now := s.clock.Now()
	cur, err := s.store.GetSubscription(ctx, target.WorkspaceID)
	isNew := false
	if err != nil {
		if !errors.Is(err, errx.ErrNotFound) {
			return domain.SubscriptionInfo{}, err
		}
		if in.PlanID == nil || strings.TrimSpace(*in.PlanID) == "" {
			return domain.SubscriptionInfo{}, errx.New("plan_id_required", "this account has no subscription yet; plan_id is required", errx.ErrInvalid)
		}
		isNew = true
		cur = subdomain.ClinicSubscription{
			ID:          id.New(),
			WorkspaceID: target.WorkspaceID,
			CreatedAt:   now,
		}
	}

	var plan *subdomain.SubscriptionPlan
	if in.PlanID != nil && strings.TrimSpace(*in.PlanID) != "" {
		p, err := s.store.GetPlan(ctx, strings.TrimSpace(*in.PlanID))
		if err != nil {
			return domain.SubscriptionInfo{}, err
		}
		plan = &p
	} else if in.PlanID != nil {
		return domain.SubscriptionInfo{}, errx.New("invalid_plan_id", "plan_id must not be empty", errx.ErrInvalid)
	}

	var before any
	if !isNew {
		before = domain.NewSubscriptionInfo(cur, now)
		if plan == nil || (plan.ID == cur.PlanID && cur.IsActive(now)) {
			cur, _ = cur.RollUsage(now)
		}
	}
	next, err := patch.Apply(cur, plan, now)
	if err != nil {
		return domain.SubscriptionInfo{}, err
	}
	if err := s.store.SaveSubscription(ctx, next); err != nil {
		return domain.SubscriptionInfo{}, err
	}
	after := domain.NewSubscriptionInfo(next, now)
	s.audit(ctx, actor, "subscription.update", &userID, map[string]any{
		"email":  target.Email,
		"before": before,
		"after":  after,
	})
	return after, nil
}

// ---------------------------------------------------------------- plans (packages)

type PlanInput struct {
	ID                   string
	Tier                 string
	Name                 string
	Description          string
	BillingInterval      string
	PriceCents           int64
	Currency             string
	PlanQuota            int
	WebPresentationQuota int
	Has3DViz             bool
	HasPatientPortal     bool
	HasTelemetry         bool
	HasDigitalSignature  bool
	HasOnboardingSession bool
	Features             []string
	IsActive             bool
}

type PlanPatch struct {
	Tier                 *string
	Name                 *string
	Description          *string
	BillingInterval      *string
	PriceCents           *int64
	Currency             *string
	PlanQuota            *int
	WebPresentationQuota *int
	Has3DViz             *bool
	HasPatientPortal     *bool
	HasTelemetry         *bool
	HasDigitalSignature  *bool
	HasOnboardingSession *bool
	Features             *[]string
	IsActive             *bool
}

type PlanView struct {
	subdomain.SubscriptionPlan
	Subscribers int `json:"subscribers"`
}

func (s *Service) ListPlans(ctx context.Context) ([]PlanView, error) {
	if _, err := s.actor(ctx); err != nil {
		return nil, err
	}
	plans, err := s.store.ListPlans(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PlanView, 0, len(plans))
	for _, p := range plans {
		n, err := s.store.CountPlanSubscribers(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, PlanView{SubscriptionPlan: p, Subscribers: n})
	}
	return out, nil
}

func (s *Service) CreatePlan(ctx context.Context, in PlanInput) (subdomain.SubscriptionPlan, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return subdomain.SubscriptionPlan{}, err
	}
	in.ID = strings.ToLower(strings.TrimSpace(in.ID))
	if !planIDPattern.MatchString(in.ID) {
		return subdomain.SubscriptionPlan{}, errx.New("invalid_plan_id", "id must be 3-64 chars of a-z, 0-9 and _", errx.ErrInvalid)
	}
	if _, err := s.store.GetPlan(ctx, in.ID); err == nil {
		return subdomain.SubscriptionPlan{}, errx.New("plan_exists", "a plan with this id already exists", errx.ErrConflict)
	} else if !errors.Is(err, errx.ErrNotFound) {
		return subdomain.SubscriptionPlan{}, err
	}
	plan := subdomain.SubscriptionPlan{
		ID: in.ID, Description: in.Description, PriceCents: in.PriceCents, Currency: in.Currency,
		PlanQuota: in.PlanQuota, WebPresentationQuota: in.WebPresentationQuota, Has3DViz: in.Has3DViz,
		HasPatientPortal: in.HasPatientPortal, HasTelemetry: in.HasTelemetry,
		HasDigitalSignature: in.HasDigitalSignature, HasOnboardingSession: in.HasOnboardingSession,
		Features: in.Features, IsActive: in.IsActive, CreatedAt: s.clock.Now(), Name: in.Name,
	}
	tier, err := subdomain.ParsePlanTier(in.Tier)
	if err != nil {
		return plan, err
	}
	interval, err := subdomain.ParseBillingInterval(in.BillingInterval)
	if err != nil {
		return plan, err
	}
	plan.Tier, plan.BillingInterval = tier, interval
	if err := validatePlan(&plan); err != nil {
		return subdomain.SubscriptionPlan{}, err
	}
	if err := s.store.CreatePlan(ctx, plan); err != nil {
		return subdomain.SubscriptionPlan{}, err
	}
	s.audit(ctx, actor, "plan.create", nil, map[string]any{"plan_id": plan.ID, "plan": plan})
	return plan, nil
}

func (s *Service) UpdatePlan(ctx context.Context, planID string, p PlanPatch) (subdomain.SubscriptionPlan, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return subdomain.SubscriptionPlan{}, err
	}
	plan, err := s.store.GetPlan(ctx, strings.ToLower(strings.TrimSpace(planID)))
	if err != nil {
		return subdomain.SubscriptionPlan{}, err
	}
	before := plan
	if p.Tier != nil {
		t, err := subdomain.ParsePlanTier(*p.Tier)
		if err != nil {
			return plan, err
		}
		plan.Tier = t
	}
	if p.BillingInterval != nil {
		b, err := subdomain.ParseBillingInterval(*p.BillingInterval)
		if err != nil {
			return plan, err
		}
		plan.BillingInterval = b
	}
	if p.Name != nil {
		plan.Name = *p.Name
	}
	if p.Description != nil {
		plan.Description = *p.Description
	}
	if p.PriceCents != nil {
		plan.PriceCents = *p.PriceCents
	}
	if p.Currency != nil {
		plan.Currency = *p.Currency
	}
	if p.PlanQuota != nil {
		plan.PlanQuota = *p.PlanQuota
	}
	if p.WebPresentationQuota != nil {
		plan.WebPresentationQuota = *p.WebPresentationQuota
	}
	if p.Has3DViz != nil {
		plan.Has3DViz = *p.Has3DViz
	}
	if p.HasPatientPortal != nil {
		plan.HasPatientPortal = *p.HasPatientPortal
	}
	if p.HasTelemetry != nil {
		plan.HasTelemetry = *p.HasTelemetry
	}
	if p.HasDigitalSignature != nil {
		plan.HasDigitalSignature = *p.HasDigitalSignature
	}
	if p.HasOnboardingSession != nil {
		plan.HasOnboardingSession = *p.HasOnboardingSession
	}
	if p.Features != nil {
		plan.Features = *p.Features
	}
	if p.IsActive != nil {
		if *p.IsActive && (plan.ID == subdomain.PlanIDFreeTrial || plan.ID == subdomain.PlanIDFreeZero) {
			return subdomain.SubscriptionPlan{}, errx.New("system_plan_inactive", "system plans cannot be activated for public self-subscription", errx.ErrInvalid)
		}
		plan.IsActive = *p.IsActive
	}
	if err := validatePlan(&plan); err != nil {
		return subdomain.SubscriptionPlan{}, err
	}
	if err := s.store.UpdatePlan(ctx, plan); err != nil {
		return subdomain.SubscriptionPlan{}, err
	}
	s.audit(ctx, actor, "plan.update", nil, map[string]any{"plan_id": plan.ID, "before": before, "after": plan})
	return plan, nil
}

// ---------------------------------------------------------------- credit addon packs

type AddonInput struct {
	ID          string
	Label       string
	Description string
	Credits     int
	PriceCents  int64
	Currency    string
	Popular     bool
	SortOrder   int
	IsActive    bool
}

type AddonPatch struct {
	Label       *string
	Description *string
	Credits     *int
	PriceCents  *int64
	Currency    *string
	Popular     *bool
	SortOrder   *int
	IsActive    *bool
}

func (s *Service) ListAddonPacks(ctx context.Context) ([]subdomain.CreditAddonPack, error) {
	if _, err := s.actor(ctx); err != nil {
		return nil, err
	}
	return s.store.ListAddonPacks(ctx)
}

func (s *Service) CreateAddonPack(ctx context.Context, in AddonInput) (subdomain.CreditAddonPack, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return subdomain.CreditAddonPack{}, err
	}
	in.ID = strings.ToLower(strings.TrimSpace(in.ID))
	if !planIDPattern.MatchString(in.ID) {
		return subdomain.CreditAddonPack{}, errx.New("invalid_addon_id", "id must be 3-64 chars of a-z, 0-9 and _", errx.ErrInvalid)
	}
	if _, err := s.store.GetAddonPack(ctx, in.ID); err == nil {
		return subdomain.CreditAddonPack{}, errx.New("addon_exists", "an addon pack with this id already exists", errx.ErrConflict)
	} else if !errors.Is(err, errx.ErrNotFound) {
		return subdomain.CreditAddonPack{}, err
	}
	now := s.clock.Now()
	pack := subdomain.CreditAddonPack{
		ID:          in.ID,
		Label:       in.Label,
		Description: in.Description,
		Credits:     in.Credits,
		PriceCents:  in.PriceCents,
		Currency:    in.Currency,
		Popular:     in.Popular,
		SortOrder:   in.SortOrder,
		IsActive:    in.IsActive,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := validateAddonPack(&pack); err != nil {
		return subdomain.CreditAddonPack{}, err
	}
	if err := s.store.CreateAddonPack(ctx, pack); err != nil {
		return subdomain.CreditAddonPack{}, err
	}
	s.audit(ctx, actor, "addon.create", nil, map[string]any{"pack_id": pack.ID, "pack": pack})
	return pack, nil
}

func (s *Service) UpdateAddonPack(ctx context.Context, packID string, p AddonPatch) (subdomain.CreditAddonPack, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return subdomain.CreditAddonPack{}, err
	}
	pack, err := s.store.GetAddonPack(ctx, strings.ToLower(strings.TrimSpace(packID)))
	if err != nil {
		return subdomain.CreditAddonPack{}, err
	}
	before := pack
	if p.Label != nil {
		pack.Label = *p.Label
	}
	if p.Description != nil {
		pack.Description = *p.Description
	}
	if p.Credits != nil {
		pack.Credits = *p.Credits
	}
	if p.PriceCents != nil {
		pack.PriceCents = *p.PriceCents
	}
	if p.Currency != nil {
		pack.Currency = *p.Currency
	}
	if p.Popular != nil {
		pack.Popular = *p.Popular
	}
	if p.SortOrder != nil {
		pack.SortOrder = *p.SortOrder
	}
	if p.IsActive != nil {
		pack.IsActive = *p.IsActive
	}
	pack.UpdatedAt = s.clock.Now()
	if err := validateAddonPack(&pack); err != nil {
		return subdomain.CreditAddonPack{}, err
	}
	if err := s.store.UpdateAddonPack(ctx, pack); err != nil {
		return subdomain.CreditAddonPack{}, err
	}
	s.audit(ctx, actor, "addon.update", nil, map[string]any{"pack_id": pack.ID, "before": before, "after": pack})
	return pack, nil
}

func validateAddonPack(p *subdomain.CreditAddonPack) error {
	p.Label = strings.TrimSpace(p.Label)
	if p.Label == "" || len([]rune(p.Label)) > 120 {
		return errx.New("invalid_label", "label is required (max 120 characters)", errx.ErrInvalid)
	}
	p.Description = strings.TrimSpace(p.Description)
	p.Currency = strings.ToUpper(strings.TrimSpace(p.Currency))
	if p.Currency == "" {
		p.Currency = "USD"
	}
	if len(p.Currency) != 3 {
		return errx.New("invalid_currency", "currency must be a 3-letter ISO code", errx.ErrInvalid)
	}
	if p.Credits <= 0 || p.Credits > 100000 {
		return errx.New("invalid_credits", "credits must be between 1 and 100000", errx.ErrInvalid)
	}
	if p.PriceCents < 0 {
		return errx.New("invalid_price", "price cannot be negative", errx.ErrInvalid)
	}
	return nil
}

func validatePlan(p *subdomain.SubscriptionPlan) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || len([]rune(p.Name)) > 120 {
		return errx.New("invalid_name", "name is required (max 120 characters)", errx.ErrInvalid)
	}
	p.Description = strings.TrimSpace(p.Description)
	p.Currency = strings.ToUpper(strings.TrimSpace(p.Currency))
	if p.Currency == "" {
		p.Currency = "USD"
	}
	if len(p.Currency) != 3 {
		return errx.New("invalid_currency", "currency must be a 3-letter code", errx.ErrInvalid)
	}
	if p.PriceCents < 0 {
		return errx.New("invalid_price", "price_cents must not be negative", errx.ErrInvalid)
	}
	if err := domain.ValidateQuota("plan_quota", p.PlanQuota); err != nil {
		return err
	}
	if err := domain.ValidateQuota("web_presentation_quota", p.WebPresentationQuota); err != nil {
		return err
	}
	if p.Features == nil {
		p.Features = []string{}
	}
	return nil
}

// ---------------------------------------------------------------- free welcome credits

type FreeTrial struct {
	PlanID  string `json:"plan_id"`
	Credits int    `json:"credits"`
	Name    string `json:"name"`
}

func (s *Service) GetFreeTrial(ctx context.Context) (FreeTrial, error) {
	if _, err := s.actor(ctx); err != nil {
		return FreeTrial{}, err
	}
	p, err := s.store.GetPlan(ctx, subdomain.PlanIDFreeTrial)
	if err != nil {
		return FreeTrial{}, err
	}
	return FreeTrial{PlanID: p.ID, Credits: p.PlanQuota, Name: p.Name}, nil
}

// SetFreeTrialCredits changes the one-time free allowance given at sign-up. Because every
// trialing account shares the free_trial plan, the new value applies to current trial accounts too
// (their already used count is kept).
func (s *Service) SetFreeTrialCredits(ctx context.Context, credits int) (FreeTrial, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return FreeTrial{}, err
	}
	if err := domain.ValidateCredits("credits", credits); err != nil {
		return FreeTrial{}, err
	}
	p, err := s.store.GetPlan(ctx, subdomain.PlanIDFreeTrial)
	if err != nil {
		return FreeTrial{}, err
	}
	old := p.PlanQuota
	p.PlanQuota = credits
	p.Name = fmt.Sprintf("Ücretsiz Deneme (%d Hak)", credits)
	p.Description = fmt.Sprintf("Yeni üyelere özel %d ücretsiz tedavi planı hakkı. Herhangi bir paket seçili değildir.", credits)
	p.Features = []string{
		fmt.Sprintf("%d Ücretsiz Tedavi Planı Hakkı", credits),
		"Kurumsal PDF Kitapçığı",
		"İnteraktif Web Sunumu için Professional Pakete Yükseltin",
	}
	if err := s.store.UpdatePlan(ctx, p); err != nil {
		return FreeTrial{}, err
	}
	s.audit(ctx, actor, "settings.free_trial", nil, map[string]any{"before": old, "after": credits})
	return FreeTrial{PlanID: p.ID, Credits: p.PlanQuota, Name: p.Name}, nil
}

// ---------------------------------------------------------------- sales WhatsApp contact

type WhatsAppSettings struct {
	WhatsAppNumber string `json:"whatsapp_number"`
}

func (s *Service) GetSalesWhatsApp(ctx context.Context) (WhatsAppSettings, error) {
	if _, err := s.actor(ctx); err != nil {
		return WhatsAppSettings{}, err
	}
	val, err := s.store.GetPlatformSetting(ctx, subdomain.SettingKeySalesWhatsApp)
	if err != nil {
		return WhatsAppSettings{}, err
	}
	return WhatsAppSettings{WhatsAppNumber: val}, nil
}

func (s *Service) SetSalesWhatsApp(ctx context.Context, rawNumber string) (WhatsAppSettings, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return WhatsAppSettings{}, err
	}
	normalized, err := subdomain.NormalizeWhatsAppNumber(rawNumber)
	if err != nil {
		return WhatsAppSettings{}, err
	}
	before, err := s.store.GetPlatformSetting(ctx, subdomain.SettingKeySalesWhatsApp)
	if err != nil {
		return WhatsAppSettings{}, err
	}
	if err := s.store.SetPlatformSetting(ctx, subdomain.SettingKeySalesWhatsApp, normalized); err != nil {
		return WhatsAppSettings{}, err
	}
	s.audit(ctx, actor, "settings.whatsapp", nil, map[string]any{"before": before, "after": normalized})
	return WhatsAppSettings{WhatsAppNumber: normalized}, nil
}

// ---------------------------------------------------------------- audit

func (s *Service) ListAudit(ctx context.Context, limit, offset int) (domain.Page[domain.AuditEntry], error) {
	if _, err := s.actor(ctx); err != nil {
		return domain.Page[domain.AuditEntry]{}, err
	}
	limit, offset = domain.ClampPage(limit, offset)
	items, total, err := s.store.ListAudit(ctx, limit, offset)
	if err != nil {
		return domain.Page[domain.AuditEntry]{}, err
	}
	if items == nil {
		items = []domain.AuditEntry{}
	}
	return domain.Page[domain.AuditEntry]{Items: items, Total: total, Limit: limit, Offset: offset}, nil
}

// ---------------------------------------------------------------- admin accounts

type CreateAdminInput struct {
	Name     string
	Email    string
	Password string
}

// CreateAdmin adds another admin account. Only the main (root) admin may do this.
func (s *Service) CreateAdmin(ctx context.Context, in CreateAdminInput) (Target, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return Target{}, err
	}
	if !actor.IsRootAdmin {
		return Target{}, errx.New("root_admin_required", "only the main admin can create admins", errx.ErrForbidden)
	}
	t, err := s.provision(ctx, in, false)
	if err != nil {
		return Target{}, err
	}
	s.audit(ctx, actor, "admin.create", &t.UserID, map[string]any{"email": t.Email})
	return t, nil
}

// EnsureRootAdmin creates the main admin account when none exists yet. It never touches
// an existing root admin (passwords are not re-synced from the environment).
func (s *Service) EnsureRootAdmin(ctx context.Context, name, email, password string) (bool, error) {
	exists, err := s.store.RootAdminExists(ctx)
	if err != nil {
		return false, err
	}
	if exists {
		return false, nil
	}
	if _, err := s.provision(ctx, CreateAdminInput{Name: name, Email: email, Password: password}, true); err != nil {
		if errors.Is(err, errx.ErrConflict) {
			if nowExists, checkErr := s.store.RootAdminExists(ctx); checkErr == nil && nowExists {
				return false, nil
			}
		}
		return false, err
	}
	return true, nil
}

func (s *Service) provision(ctx context.Context, in CreateAdminInput, root bool) (Target, error) {
	name, err := identitydomain.NormalizeName(in.Name)
	if err != nil {
		return Target{}, err
	}
	email, err := identitydomain.NormalizeEmail(in.Email)
	if err != nil {
		return Target{}, err
	}
	if err := identitydomain.ValidatePassword(in.Password); err != nil {
		return Target{}, err
	}
	if _, err := s.store.FindTargetByEmail(ctx, email); err == nil {
		return Target{}, errx.New("email_taken", "email already registered", errx.ErrConflict)
	} else if !errors.Is(err, errx.ErrNotFound) {
		return Target{}, err
	}
	hash, err := s.hasher.Hash(in.Password)
	if err != nil {
		return Target{}, fmt.Errorf("admin provision: hash: %w", err)
	}
	terms := identitydomain.CurrentTerms("tr")
	t := Target{UserID: id.New(), WorkspaceID: id.New(), Email: email, Role: string(identitydomain.RoleAdmin), IsRootAdmin: root}
	err = s.store.CreateAdmin(ctx, NewAdmin{
		UserID: t.UserID, WorkspaceID: t.WorkspaceID, Name: name, Email: email, PasswordHash: hash, Root: root,
		TermsVersion: terms.Version, TermsLocale: terms.Locale, TermsSHA256: terms.SHA256, At: s.clock.Now(),
	})
	if err != nil {
		return Target{}, err
	}
	return t, nil
}

// ---------------------------------------------------------------- complaints & feedback

type CreateComplaintInput struct {
	Category string
	Subject  string
	Message  string
}

type UpdateComplaintInput struct {
	Status    *string
	AdminNote *string
}

// CreateComplaint submits a user complaint or feedback report. Any authenticated user may call this.
func (s *Service) CreateComplaint(ctx context.Context, in CreateComplaintInput) (domain.Complaint, error) {
	uid, err := id.Parse(ctxkey.UserID(ctx))
	if err != nil {
		return domain.Complaint{}, errx.ErrUnauthenticated
	}
	wsID, err := id.Parse(ctxkey.ClinicID(ctx))
	if err != nil {
		return domain.Complaint{}, errx.ErrUnauthenticated
	}
	cat, err := domain.ParseComplaintCategory(in.Category)
	if err != nil {
		return domain.Complaint{}, err
	}
	subject := strings.TrimSpace(in.Subject)
	if n := len([]rune(subject)); n < 2 || n > 200 {
		return domain.Complaint{}, errx.New("invalid_subject", "subject must be between 2 and 200 characters", errx.ErrInvalid)
	}
	message := strings.TrimSpace(in.Message)
	if n := len([]rune(message)); n < 5 || n > 5000 {
		return domain.Complaint{}, errx.New("invalid_message", "message must be between 5 and 5000 characters", errx.ErrInvalid)
	}
	now := s.clock.Now()
	c := domain.Complaint{
		ID:          id.New(),
		UserID:      uid,
		WorkspaceID: wsID,
		Category:    cat,
		Subject:     subject,
		Message:     message,
		Status:      "open",
		AdminNote:   "",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.store.CreateComplaint(ctx, c); err != nil {
		return domain.Complaint{}, err
	}
	return c, nil
}

// ListMyComplaints lists complaints submitted by the authenticated user.
func (s *Service) ListMyComplaints(ctx context.Context, limit, offset int) (domain.Page[domain.Complaint], error) {
	uid, err := id.Parse(ctxkey.UserID(ctx))
	if err != nil {
		return domain.Page[domain.Complaint]{}, errx.ErrUnauthenticated
	}
	limit, offset = domain.ClampPage(limit, offset)
	items, total, err := s.store.ListUserComplaints(ctx, uid, limit, offset)
	if err != nil {
		return domain.Page[domain.Complaint]{}, err
	}
	if items == nil {
		items = []domain.Complaint{}
	}
	for i := range items {
		items[i].AdminNote = ""
	}
	return domain.Page[domain.Complaint]{Items: items, Total: total, Limit: limit, Offset: offset}, nil
}

// ListComplaints returns all user complaints for the admin panel along with status counts.
func (s *Service) ListComplaints(ctx context.Context, f domain.ComplaintFilter) (domain.ComplaintPage, error) {
	if _, err := s.actor(ctx); err != nil {
		return domain.ComplaintPage{}, err
	}
	f, err := f.Normalize()
	if err != nil {
		return domain.ComplaintPage{}, err
	}
	items, total, err := s.store.ListComplaints(ctx, f)
	if err != nil {
		return domain.ComplaintPage{}, err
	}
	counts, err := s.store.CountComplaintsByStatus(ctx)
	if err != nil {
		return domain.ComplaintPage{}, err
	}
	if items == nil {
		items = []domain.Complaint{}
	}
	return domain.ComplaintPage{
		Items:  items,
		Total:  total,
		Limit:  f.Limit,
		Offset: f.Offset,
		Counts: counts,
	}, nil
}

// UpdateComplaint lets an admin update the status and/or internal note of a complaint.
func (s *Service) UpdateComplaint(ctx context.Context, complaintID id.ID, in UpdateComplaintInput) (domain.Complaint, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return domain.Complaint{}, err
	}
	if complaintID.IsZero() {
		return domain.Complaint{}, errx.New("invalid_complaint_id", "complaint id is required", errx.ErrInvalid)
	}
	cur, err := s.store.GetComplaint(ctx, complaintID)
	if err != nil {
		return domain.Complaint{}, err
	}
	prevStatus := cur.Status
	now := s.clock.Now()
	if in.Status != nil {
		st, err := domain.ParseComplaintStatus(*in.Status)
		if err != nil {
			return domain.Complaint{}, err
		}
		cur.Status = st
		if st == "resolved" && cur.ResolvedAt == nil {
			t := now
			cur.ResolvedAt = &t
		} else if st != "resolved" {
			cur.ResolvedAt = nil
		}
	}
	if in.AdminNote != nil {
		note := strings.TrimSpace(*in.AdminNote)
		if len([]rune(note)) > 3000 {
			return domain.Complaint{}, errx.New("invalid_admin_note", "admin note must be at most 3000 characters", errx.ErrInvalid)
		}
		cur.AdminNote = note
	}
	cur.UpdatedAt = now
	if err := s.store.UpdateComplaint(ctx, cur); err != nil {
		return domain.Complaint{}, err
	}
	targetUID := cur.UserID
	s.audit(ctx, actor, "complaint.update", &targetUID, map[string]any{
		"complaint_id": cur.ID.String(),
		"subject":      cur.Subject,
		"before":       prevStatus,
		"after":        cur.Status,
	})
	return cur, nil
}
