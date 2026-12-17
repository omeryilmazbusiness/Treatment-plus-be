package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/treatment-plus/treatment-plus-be/internal/admin/app"
	"github.com/treatment-plus/treatment-plus-be/internal/admin/domain"
	adminhttp "github.com/treatment-plus/treatment-plus-be/internal/admin/http"
	identitydomain "github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/authn"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/clock"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
	subdomain "github.com/treatment-plus/treatment-plus-be/internal/subscription/domain"
)

type fakeStore struct {
	targets  map[id.ID]app.Target
	plans    map[string]subdomain.SubscriptionPlan
	addons   map[string]subdomain.CreditAddonPack
	subs       map[id.ID]subdomain.ClinicSubscription
	audits     []domain.AuditEntry
	disabled   map[id.ID]bool
	complaints map[id.ID]domain.Complaint
	settings   map[string]string
}

func newFakeStore(rootID, rootWS, userID, userWS id.ID) *fakeStore {
	return &fakeStore{
		targets: map[id.ID]app.Target{
			rootID: {UserID: rootID, WorkspaceID: rootWS, Email: "root@test.com", Role: "admin", IsRootAdmin: true},
			userID: {UserID: userID, WorkspaceID: userWS, Email: "clinic@test.com", Role: "clinic"},
		},
		plans: map[string]subdomain.SubscriptionPlan{
			subdomain.PlanIDFreeTrial: {ID: subdomain.PlanIDFreeTrial, Tier: subdomain.TierClassic, Name: "Ücretsiz Deneme (7 Hak)", BillingInterval: subdomain.IntervalYear, PlanQuota: 7},
			"classic_monthly":         {ID: "classic_monthly", Tier: subdomain.TierClassic, Name: "Communication", BillingInterval: subdomain.IntervalMonth, PriceCents: 6000, Currency: "USD", PlanQuota: 30, IsActive: true},
		},
		addons: map[string]subdomain.CreditAddonPack{
			"addon_10": {ID: "addon_10", Label: "+10 Ek Kredi", Credits: 10, PriceCents: 3000, Currency: "USD", SortOrder: 10, IsActive: true},
		},
		subs:       map[id.ID]subdomain.ClinicSubscription{},
		disabled:   map[id.ID]bool{},
		complaints: map[id.ID]domain.Complaint{},
		settings:   map[string]string{},
	}
}

func (f *fakeStore) Overview(context.Context, time.Time) (domain.Overview, error) {
	return domain.Overview{TotalUsers: len(f.targets), AdminUsers: 1, ClinicUsers: 1}, nil
}
func (f *fakeStore) ListUsers(context.Context, domain.UserFilter, time.Time) ([]domain.UserSummary, int, error) {
	return []domain.UserSummary{}, 0, nil
}
func (f *fakeStore) GetUser(_ context.Context, uid id.ID, _ time.Time) (domain.UserDetail, error) {
	t, ok := f.targets[uid]
	if !ok {
		return domain.UserDetail{}, errx.ErrNotFound
	}
	return domain.UserDetail{UserSummary: domain.UserSummary{UserID: t.UserID, WorkspaceID: t.WorkspaceID, Email: t.Email, Role: t.Role}}, nil
}
func (f *fakeStore) FindTarget(_ context.Context, uid id.ID) (app.Target, error) {
	t, ok := f.targets[uid]
	if !ok {
		return app.Target{}, errx.ErrNotFound
	}
	return t, nil
}
func (f *fakeStore) FindTargetByEmail(_ context.Context, email string) (app.Target, error) {
	for _, t := range f.targets {
		if t.Email == email {
			return t, nil
		}
	}
	return app.Target{}, errx.ErrNotFound
}
func (f *fakeStore) ListWorkspaceStaffIDs(_ context.Context, wsID id.ID) ([]id.ID, error) {
	var out []id.ID
	for _, t := range f.targets {
		if t.WorkspaceID == wsID && t.Role == "staff" {
			out = append(out, t.UserID)
		}
	}
	return out, nil
}
func (f *fakeStore) SetUserDisabled(_ context.Context, uid id.ID, d bool, _ time.Time) error {
	f.disabled[uid] = d
	return nil
}
func (f *fakeStore) SetPasswordHash(context.Context, id.ID, string, time.Time) error { return nil }
func (f *fakeStore) RevokeSessions(context.Context, id.ID, time.Time) error          { return nil }
func (f *fakeStore) GetSubscription(_ context.Context, ws id.ID) (subdomain.ClinicSubscription, error) {
	s, ok := f.subs[ws]
	if !ok {
		return subdomain.ClinicSubscription{}, errx.ErrNotFound
	}
	return s, nil
}
func (f *fakeStore) SaveSubscription(_ context.Context, s subdomain.ClinicSubscription) error {
	f.subs[s.WorkspaceID] = s
	return nil
}
func (f *fakeStore) ListPlans(context.Context) ([]subdomain.SubscriptionPlan, error) {
	var out []subdomain.SubscriptionPlan
	for _, p := range f.plans {
		out = append(out, p)
	}
	return out, nil
}
func (f *fakeStore) GetPlan(_ context.Context, pid string) (subdomain.SubscriptionPlan, error) {
	p, ok := f.plans[pid]
	if !ok {
		return subdomain.SubscriptionPlan{}, errx.ErrNotFound
	}
	return p, nil
}
func (f *fakeStore) CreatePlan(_ context.Context, p subdomain.SubscriptionPlan) error {
	f.plans[p.ID] = p
	return nil
}
func (f *fakeStore) UpdatePlan(_ context.Context, p subdomain.SubscriptionPlan) error {
	f.plans[p.ID] = p
	return nil
}
func (f *fakeStore) CountPlanSubscribers(context.Context, string) (int, error) { return 0, nil }
func (f *fakeStore) ListAddonPacks(context.Context) ([]subdomain.CreditAddonPack, error) {
	var out []subdomain.CreditAddonPack
	for _, p := range f.addons {
		out = append(out, p)
	}
	return out, nil
}
func (f *fakeStore) GetAddonPack(_ context.Context, pid string) (subdomain.CreditAddonPack, error) {
	p, ok := f.addons[pid]
	if !ok {
		return subdomain.CreditAddonPack{}, errx.ErrNotFound
	}
	return p, nil
}
func (f *fakeStore) CreateAddonPack(_ context.Context, p subdomain.CreditAddonPack) error {
	f.addons[p.ID] = p
	return nil
}
func (f *fakeStore) UpdateAddonPack(_ context.Context, p subdomain.CreditAddonPack) error {
	f.addons[p.ID] = p
	return nil
}
func (f *fakeStore) CreateAdmin(_ context.Context, a app.NewAdmin) error {
	f.targets[a.UserID] = app.Target{UserID: a.UserID, WorkspaceID: a.WorkspaceID, Email: a.Email, Role: "admin", IsRootAdmin: a.Root}
	return nil
}
func (f *fakeStore) RootAdminExists(context.Context) (bool, error) { return true, nil }
func (f *fakeStore) InsertAudit(_ context.Context, e domain.AuditEntry) error {
	f.audits = append(f.audits, e)
	return nil
}
func (f *fakeStore) ListAudit(context.Context, int, int) ([]domain.AuditEntry, int, error) {
	return f.audits, len(f.audits), nil
}
func (f *fakeStore) CreateComplaint(_ context.Context, c domain.Complaint) error {
	f.complaints[c.ID] = c
	return nil
}
func (f *fakeStore) ListUserComplaints(_ context.Context, uid id.ID, _, _ int) ([]domain.Complaint, int, error) {
	var out []domain.Complaint
	for _, c := range f.complaints {
		if c.UserID == uid {
			out = append(out, c)
		}
	}
	return out, len(out), nil
}
func (f *fakeStore) ListComplaints(_ context.Context, filter domain.ComplaintFilter) ([]domain.Complaint, int, error) {
	var out []domain.Complaint
	for _, c := range f.complaints {
		if filter.Status != "" && c.Status != filter.Status {
			continue
		}
		if filter.Category != "" && c.Category != filter.Category {
			continue
		}
		out = append(out, c)
	}
	return out, len(out), nil
}
func (f *fakeStore) CountComplaintsByStatus(context.Context) (domain.ComplaintStatusCounts, error) {
	var out domain.ComplaintStatusCounts
	for _, c := range f.complaints {
		out.All++
		switch c.Status {
		case "open":
			out.Open++
		case "in_progress":
			out.InProgress++
		case "resolved":
			out.Resolved++
		}
	}
	return out, nil
}
func (f *fakeStore) GetComplaint(_ context.Context, cid id.ID) (domain.Complaint, error) {
	c, ok := f.complaints[cid]
	if !ok {
		return domain.Complaint{}, errx.ErrNotFound
	}
	return c, nil
}
func (f *fakeStore) UpdateComplaint(_ context.Context, c domain.Complaint) error {
	f.complaints[c.ID] = c
	return nil
}
func (f *fakeStore) GetPlatformSetting(_ context.Context, key string) (string, error) {
	return f.settings[key], nil
}
func (f *fakeStore) SetPlatformSetting(_ context.Context, key, value string) error {
	f.settings[key] = value
	return nil
}

func TestAdminHTTP_RBACAndMutations(t *testing.T) {
	rootID, rootWS := id.New(), id.New()
	userID, userWS := id.New(), id.New()
	store := newFakeStore(rootID, rootWS, userID, userWS)

	jwt, err := authn.NewJWT(config.Auth{JWTAccessSecret: "test-jwt-access-secret-32bytes-ok!", AccessTTL: time.Minute}, clock.System{})
	if err != nil {
		t.Fatal(err)
	}
	svc := app.NewService(store, authn.FastArgon2id(), clock.System{}, nil)
	r := chi.NewRouter()
	adminhttp.NewHandler(svc, jwt).Register(r)

	adminTok, _, _ := jwt.Issue(rootID, rootWS, identitydomain.RoleAdmin, time.Time{})
	clinicTok, _, _ := jwt.Issue(userID, userWS, identitydomain.RoleClinic, time.Time{})

	do := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	// Non-admin gets 403, unauthenticated gets 401.
	if rec := do(http.MethodGet, "/admin/overview", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: want 401, got %d", rec.Code)
	}
	if rec := do(http.MethodGet, "/admin/overview", clinicTok, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("clinic token: want 403, got %d", rec.Code)
	}

	// Admin can read overview.
	if rec := do(http.MethodGet, "/admin/overview", adminTok, nil); rec.Code != http.StatusOK {
		t.Fatalf("admin overview: want 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Update free trial credits.
	rec := do(http.MethodPut, "/admin/settings/free-trial", adminTok, map[string]any{"credits": 10})
	if rec.Code != http.StatusOK {
		t.Fatalf("set free trial: want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if store.plans[subdomain.PlanIDFreeTrial].PlanQuota != 10 {
		t.Fatalf("free trial quota not updated: %d", store.plans[subdomain.PlanIDFreeTrial].PlanQuota)
	}

	// Update sales WhatsApp number.
	rec = do(http.MethodPut, "/admin/settings/whatsapp", adminTok, map[string]any{"whatsapp_number": "+90 555 123 45 67"})
	if rec.Code != http.StatusOK {
		t.Fatalf("set whatsapp: want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if store.settings[subdomain.SettingKeySalesWhatsApp] != "+905551234567" {
		t.Fatalf("whatsapp not normalized/saved: %q", store.settings[subdomain.SettingKeySalesWhatsApp])
	}
	if rec := do(http.MethodGet, "/admin/settings/whatsapp", adminTok, nil); rec.Code != http.StatusOK {
		t.Fatalf("get whatsapp: want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPut, "/admin/settings/whatsapp", adminTok, map[string]any{"whatsapp_number": "abc"}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid whatsapp: want 422, got %d: %s", rec.Code, rec.Body.String())
	}

	// Assign subscription + bonus credits to user.
	rec = do(http.MethodPut, "/admin/users/"+userID.String()+"/subscription", adminTok, map[string]any{
		"plan_id":     "classic_monthly",
		"add_credits": 5,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("update sub: want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if store.subs[userWS].PlanID != "classic_monthly" || store.subs[userWS].BonusPlanQuota != 5 {
		t.Fatalf("sub state: %+v", store.subs[userWS])
	}

	// Suspend user.
	rec = do(http.MethodPatch, "/admin/users/"+userID.String()+"/status", adminTok, map[string]any{"disabled": true})
	if rec.Code != http.StatusOK || !store.disabled[userID] {
		t.Fatalf("suspend: code=%d disabled=%v", rec.Code, store.disabled[userID])
	}

	// Create secondary admin (allowed for root admin).
	rec = do(http.MethodPost, "/admin/admins", adminTok, map[string]any{
		"name": "Second Admin", "email": "admin2@test.com", "password": "password123",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create admin: want 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// User submits a complaint; admin lists and resolves it.
	rec = do(http.MethodPost, "/complaints", clinicTok, map[string]any{
		"category": "bug",
		"subject":  "PDF export issue",
		"message":  "When exporting a plan, the header logo looks blurry.",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create complaint: want 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created domain.Complaint
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode complaint: %v", err)
	}
	if created.Status != "open" || created.Category != "bug" {
		t.Fatalf("unexpected complaint: %+v", created)
	}

	// Clinic user can list own complaints, cannot list admin complaints.
	if rec := do(http.MethodGet, "/complaints", clinicTok, nil); rec.Code != http.StatusOK {
		t.Fatalf("list my complaints: want 200, got %d", rec.Code)
	}
	if rec := do(http.MethodGet, "/admin/complaints", clinicTok, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("clinic accessing admin complaints: want 403, got %d", rec.Code)
	}

	// Admin can list and update complaint status.
	if rec := do(http.MethodGet, "/admin/complaints", adminTok, nil); rec.Code != http.StatusOK {
		t.Fatalf("admin list complaints: want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodPatch, "/admin/complaints/"+created.ID.String(), adminTok, map[string]any{
		"status":     "resolved",
		"admin_note": "Fixed in latest release.",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("admin update complaint: want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if store.complaints[created.ID].Status != "resolved" || store.complaints[created.ID].AdminNote != "Fixed in latest release." {
		t.Fatalf("complaint not updated: %+v", store.complaints[created.ID])
	}
}
