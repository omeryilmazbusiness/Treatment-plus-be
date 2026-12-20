package app_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/mcp/app"
	"github.com/treatment-plus/treatment-plus-be/internal/mcp/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/mcp/mem"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/clock"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

const resource = "https://api.example.com/mcp"

type fakeAuth struct {
	mu       sync.Mutex
	owner    app.Principal
	disabled bool
	staff    bool
}

func (f *fakeAuth) Authenticate(_ context.Context, email, password string) (app.Principal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if email == "staff@x.com" && password == "pw" {
		return app.Principal{}, errx.ErrForbidden
	}
	if email != "owner@x.com" || password != "pw" {
		return app.Principal{}, errx.ErrUnauthenticated
	}
	return f.owner, nil
}

func (f *fakeAuth) Resolve(_ context.Context, u, c id.ID) (app.Principal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.disabled || u != f.owner.UserID || c != f.owner.ClinicID {
		return app.Principal{}, errx.ErrUnauthenticated
	}
	return f.owner, nil
}

type env struct {
	oauth *app.OAuth
	store *mem.Store
	auth  *fakeAuth
	clk   *testClock
	req   app.AuthRequest
	ver   string
}

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) Now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *testClock) Add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

var _ clock.Clock = (*testClock)(nil)

func newEnv(t *testing.T) *env {
	t.Helper()
	clk := &testClock{t: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)}
	st := mem.New()
	au := &fakeAuth{owner: app.Principal{UserID: id.New(), ClinicID: id.New(), Email: "owner@x.com", ClinicName: "Klinik"}}
	o := app.NewOAuth(st, au, app.Config{
		Resource:  resource,
		Redirects: domain.RedirectPolicy{AllowedHosts: []string{"claude.ai"}},
	}, clk)
	c, err := o.RegisterClient(context.Background(), "Claude", []string{"https://claude.ai/api/mcp/auth_callback"}, "1.1.1.1")
	if err != nil {
		t.Fatal(err)
	}
	ver := strings.Repeat("v", 64)
	sum := sha256.Sum256([]byte(ver))
	chal := base64.RawURLEncoding.EncodeToString(sum[:])
	req, err := o.ValidateAuthRequest(context.Background(), c.ID, "https://claude.ai/api/mcp/auth_callback", "code", chal, "S256", resource, "plans:read plans:write plans:finalize")
	if err != nil {
		t.Fatal(err)
	}
	return &env{oauth: o, store: st, auth: au, clk: clk, req: req, ver: ver}
}

func (e *env) tokens(t *testing.T) app.TokenResponse {
	t.Helper()
	code, _, err := e.oauth.Authorize(context.Background(), e.req, "owner@x.com", "pw", "2.2.2.2")
	if err != nil {
		t.Fatal(err)
	}
	tok, err := e.oauth.ExchangeCode(context.Background(), e.req.ClientID, code, e.req.RedirectURI, e.ver, resource, "2.2.2.2")
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestAuthValidation(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cid, ru := e.req.ClientID, e.req.RedirectURI
	chal := e.req.Challenge
	cases := map[string]func() error{
		"unknown client": func() error {
			_, err := e.oauth.ValidateAuthRequest(ctx, "nope", ru, "code", chal, "S256", resource, "")
			return err
		},
		"foreign redirect": func() error {
			_, err := e.oauth.ValidateAuthRequest(ctx, cid, "https://claude.ai/other", "code", chal, "S256", resource, "")
			return err
		},
		"plain pkce": func() error {
			_, err := e.oauth.ValidateAuthRequest(ctx, cid, ru, "code", chal, "plain", resource, "")
			return err
		},
		"no pkce": func() error {
			_, err := e.oauth.ValidateAuthRequest(ctx, cid, ru, "code", "", "S256", resource, "")
			return err
		},
		"token response": func() error {
			_, err := e.oauth.ValidateAuthRequest(ctx, cid, ru, "token", chal, "S256", resource, "")
			return err
		},
		"other resource": func() error {
			_, err := e.oauth.ValidateAuthRequest(ctx, cid, ru, "code", chal, "S256", "https://evil/mcp", "")
			return err
		},
		"bad scope": func() error {
			_, err := e.oauth.ValidateAuthRequest(ctx, cid, ru, "code", chal, "S256", resource, "credits:add")
			return err
		},
	}
	for name, fn := range cases {
		if fn() == nil {
			t.Errorf("%s: expected rejection", name)
		}
	}
	if _, err := e.oauth.RegisterClient(ctx, "x", []string{"https://evil.com/cb"}, "9.9.9.9"); err == nil {
		t.Error("registering a foreign redirect must fail")
	}
}

func TestCodeIsSingleUseAndBound(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	code, _, err := e.oauth.Authorize(ctx, e.req, "owner@x.com", "pw", "2.2.2.2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.oauth.ExchangeCode(ctx, e.req.ClientID, code, e.req.RedirectURI, strings.Repeat("x", 64), resource, "ip"); err == nil {
		t.Fatal("wrong PKCE verifier accepted")
	}
	// the failed attempt consumed the code: even the right verifier must now fail
	if _, err := e.oauth.ExchangeCode(ctx, e.req.ClientID, code, e.req.RedirectURI, e.ver, resource, "ip"); err == nil {
		t.Fatal("code must not survive a failed attempt")
	}
	code, _, _ = e.oauth.Authorize(ctx, e.req, "owner@x.com", "pw", "2.2.2.2")
	if _, err := e.oauth.ExchangeCode(ctx, "other-client", code, e.req.RedirectURI, e.ver, resource, "ip"); err == nil {
		t.Fatal("code bound to another client accepted")
	}
	code, _, _ = e.oauth.Authorize(ctx, e.req, "owner@x.com", "pw", "2.2.2.2")
	if _, err := e.oauth.ExchangeCode(ctx, e.req.ClientID, code, "https://claude.ai/different", e.ver, resource, "ip"); err == nil {
		t.Fatal("redirect_uri mismatch accepted")
	}
	code, _, _ = e.oauth.Authorize(ctx, e.req, "owner@x.com", "pw", "2.2.2.2")
	e.clk.Add(2 * time.Minute)
	if _, err := e.oauth.ExchangeCode(ctx, e.req.ClientID, code, e.req.RedirectURI, e.ver, resource, "ip"); err == nil {
		t.Fatal("expired code accepted")
	}
	code, _, _ = e.oauth.Authorize(ctx, e.req, "owner@x.com", "pw", "2.2.2.2")
	if _, err := e.oauth.ExchangeCode(ctx, e.req.ClientID, code, e.req.RedirectURI, e.ver, resource, "ip"); err != nil {
		t.Fatalf("valid exchange failed: %v", err)
	}
	if _, err := e.oauth.ExchangeCode(ctx, e.req.ClientID, code, e.req.RedirectURI, e.ver, resource, "ip"); err == nil {
		t.Fatal("code replay accepted")
	}
}

func TestOnlyOwnersAndLoginThrottle(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if _, _, err := e.oauth.Authorize(ctx, e.req, "staff@x.com", "pw", "3.3.3.3"); !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("staff must be refused, got %v", err)
	}
	for i := 0; i < 8; i++ {
		_, _, err := e.oauth.Authorize(ctx, e.req, "owner@x.com", "wrong", "4.4.4.4")
		if !errors.Is(err, errx.ErrUnauthenticated) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	// the 9th attempt is locked out even with the right password
	if _, _, err := e.oauth.Authorize(ctx, e.req, "owner@x.com", "pw", "5.5.5.5"); !errors.Is(err, errx.ErrUnavailable) {
		t.Fatalf("expected lockout, got %v", err)
	}
	e.clk.Add(16 * time.Minute)
	if _, _, err := e.oauth.Authorize(ctx, e.req, "owner@x.com", "pw", "5.5.5.5"); err != nil {
		t.Fatalf("lockout should expire: %v", err)
	}
}

func TestRefreshRotationAndReuseDetection(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	t1 := e.tokens(t)
	t2, err := e.oauth.Refresh(ctx, e.req.ClientID, t1.RefreshToken, "ip")
	if err != nil {
		t.Fatal(err)
	}
	if t2.AccessToken == t1.AccessToken || t2.RefreshToken == t1.RefreshToken {
		t.Fatal("tokens must rotate")
	}
	if _, err := e.oauth.VerifyAccess(ctx, t2.AccessToken); err != nil {
		t.Fatal(err)
	}
	// replaying the old refresh token kills the whole family, including the new tokens
	if _, err := e.oauth.Refresh(ctx, e.req.ClientID, t1.RefreshToken, "ip"); err == nil {
		t.Fatal("refresh replay accepted")
	}
	if _, err := e.oauth.VerifyAccess(ctx, t2.AccessToken); err == nil {
		t.Fatal("family must be revoked after reuse")
	}
	if _, err := e.oauth.Refresh(ctx, e.req.ClientID, t2.RefreshToken, "ip"); err == nil {
		t.Fatal("revoked family refreshed")
	}
}

func TestTokenLifecycle(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	tok := e.tokens(t)
	if _, err := e.oauth.VerifyAccess(ctx, tok.AccessToken); err != nil {
		t.Fatal(err)
	}
	if _, err := e.oauth.VerifyAccess(ctx, tok.RefreshToken); err == nil {
		t.Fatal("refresh token must not work as access token")
	}
	if _, err := e.oauth.VerifyAccess(ctx, "eyJhbGciOiJIUzI1NiJ9.e30.sig"); err == nil {
		t.Fatal("a JWT must not be accepted")
	}
	// disabled account stops working immediately
	e.auth.disabled = true
	if _, err := e.oauth.VerifyAccess(ctx, tok.AccessToken); err == nil {
		t.Fatal("disabled account still accepted")
	}
	e.auth.disabled = false
	e.clk.Add(domain.AccessTTL + time.Second)
	if _, err := e.oauth.VerifyAccess(ctx, tok.AccessToken); err == nil {
		t.Fatal("expired access token accepted")
	}
	tok2, err := e.oauth.Refresh(ctx, e.req.ClientID, tok.RefreshToken, "ip")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.oauth.Revoke(ctx, tok2.AccessToken); err != nil {
		t.Fatal(err)
	}
	if _, err := e.oauth.VerifyAccess(ctx, tok2.AccessToken); err == nil {
		t.Fatal("revoked token accepted")
	}
	// secrets are stored hashed only
	for _, tk := range []string{tok.AccessToken, tok.RefreshToken} {
		if _, err := e.store.TokenByAccessHash(ctx, []byte(tk)); err == nil {
			t.Fatal("raw token must not be a lookup key")
		}
	}
}

// ---- tools ----

type fakePlans struct {
	creates, finalizes int
	finalizeErr        error
}

func (f *fakePlans) CreateDraft(_ context.Context, _ id.ID, in app.DraftInput) (app.PlanView, error) {
	f.creates++
	return app.PlanView{ID: id.New().String(), Title: in.Title, Status: "draft"}, nil
}
func (f *fakePlans) Get(context.Context, id.ID, id.ID) (app.PlanView, error) {
	return app.PlanView{}, nil
}
func (f *fakePlans) List(context.Context, id.ID, int) ([]app.PlanView, error) { return nil, nil }
func (f *fakePlans) Finalize(_ context.Context, _, p id.ID) (app.PlanView, error) {
	f.finalizes++
	if f.finalizeErr != nil {
		return app.PlanView{}, f.finalizeErr
	}
	return app.PlanView{ID: p.String(), Status: "ready"}, nil
}

type fakeCatalog struct{}

func (fakeCatalog) ListTreatments(context.Context, id.ID, int) ([]app.TreatmentView, error) {
	return []app.TreatmentView{{ID: id.New().String(), Name: "Implant", UnitPriceMinor: 100}}, nil
}

type fakeStatus struct{}

func (fakeStatus) Status(context.Context, id.ID) (app.AccountStatus, error) {
	return app.AccountStatus{Tier: "classic", QuotaRemaining: 3, PlanQuota: 30}, nil
}

type fakeShare struct{}

func (fakeShare) CreateShareLink(context.Context, id.ID, id.ID) (app.ShareResult, error) {
	return app.ShareResult{PublicURL: "https://x/p/abc"}, nil
}

func toolsEnv(t *testing.T, cfg app.Config) (*env, *app.Tools, *fakePlans, app.Verified) {
	t.Helper()
	e := newEnv(t)
	cfg.Resource, cfg.Redirects = resource, domain.RedirectPolicy{AllowedHosts: []string{"claude.ai"}}
	o := app.NewOAuth(e.store, e.auth, cfg, e.clk)
	fp := &fakePlans{}
	tl := app.NewTools(o, fp, fakeCatalog{}, fakeStatus{}, fakeShare{}, e.clk)
	tok := e.tokens(t)
	v, err := e.oauth.VerifyAccess(context.Background(), tok.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	return e, tl, fp, v
}

const draftJSON = `{"patient_name":"Ali Veli","title":"Implant plan","items":[{"treatment_name":"Implant","teeth":["36"],"quantity":1}]}`

func TestNoMoneyToolsExist(t *testing.T) {
	_, tl, _, _ := toolsEnv(t, app.Config{})
	want := map[string]bool{"get_account_status": true, "list_treatments": true, "list_plans": true, "get_plan": true,
		"create_treatment_plan_draft": true, "finalize_treatment_plan": true, "create_share_link": true}
	for _, d := range tl.Definitions() {
		if !want[d.Name] {
			t.Errorf("unexpected tool %s", d.Name)
		}
		delete(want, d.Name)
		blob, _ := json.Marshal(d.InputSchema)
		for _, bad := range []string{"credit_amount", "add_credits", "subscribe", "tier", "addon", "bonus", "quota\":"} {
			if strings.Contains(strings.ToLower(string(blob)), bad) {
				t.Errorf("tool %s schema mentions %s", d.Name, bad)
			}
		}
	}
	if len(want) != 0 {
		t.Errorf("missing tools %v", want)
	}
}

func TestFinalizeRequiresConfirmAndScope(t *testing.T) {
	e, tl, fp, v := toolsEnv(t, app.Config{})
	ctx := context.Background()
	pid := id.New().String()
	if _, err := tl.Call(ctx, v, "finalize_treatment_plan", json.RawMessage(`{"plan_id":"`+pid+`"}`)); err == nil || fp.finalizes != 0 {
		t.Fatal("finalize without confirm must be refused")
	}
	if _, err := tl.Call(ctx, v, "finalize_treatment_plan", json.RawMessage(`{"plan_id":"`+pid+`","confirm":false}`)); err == nil || fp.finalizes != 0 {
		t.Fatal("finalize with confirm=false must be refused")
	}
	if _, err := tl.Call(ctx, v, "finalize_treatment_plan", json.RawMessage(`{"plan_id":"`+pid+`","confirm":true}`)); err != nil || fp.finalizes != 1 {
		t.Fatalf("confirmed finalize failed: %v", err)
	}
	// a connection granted only read/write cannot finalize
	chal := e.req.Challenge
	req, _ := e.oauth.ValidateAuthRequest(ctx, e.req.ClientID, e.req.RedirectURI, "code", chal, "S256", resource, "plans:read plans:write")
	code, _, _ := e.oauth.Authorize(ctx, req, "owner@x.com", "pw", "7.7.7.7")
	tok, _ := e.oauth.ExchangeCode(ctx, req.ClientID, code, req.RedirectURI, e.ver, resource, "7.7.7.7")
	v2, _ := e.oauth.VerifyAccess(ctx, tok.AccessToken)
	_, err := tl.Call(ctx, v2, "finalize_treatment_plan", json.RawMessage(`{"plan_id":"`+pid+`","confirm":true}`))
	var te *app.ToolError
	if !errors.As(err, &te) || te.Code != "insufficient_scope" || fp.finalizes != 1 {
		t.Fatalf("scope not enforced: %v", err)
	}
}

func TestDailyCaps(t *testing.T) {
	_, tl, fp, v := toolsEnv(t, app.Config{DailyDraftCap: 3, DailyFinalizeCap: 2, ToolCallsPerMin: 1000})
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if _, err := tl.Call(ctx, v, "create_treatment_plan_draft", json.RawMessage(draftJSON)); err != nil {
			t.Fatalf("draft %d: %v", i, err)
		}
	}
	_, err := tl.Call(ctx, v, "create_treatment_plan_draft", json.RawMessage(draftJSON))
	var te *app.ToolError
	if !errors.As(err, &te) || te.Code != "daily_limit" || fp.creates != 3 {
		t.Fatalf("draft cap not enforced: %v creates=%d", err, fp.creates)
	}
	pid := id.New().String()
	for i := 0; i < 2; i++ {
		if _, err := tl.Call(ctx, v, "finalize_treatment_plan", json.RawMessage(`{"plan_id":"`+pid+`","confirm":true}`)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tl.Call(ctx, v, "finalize_treatment_plan", json.RawMessage(`{"plan_id":"`+pid+`","confirm":true}`)); err == nil || fp.finalizes != 2 {
		t.Fatalf("finalize cap not enforced (finalizes=%d)", fp.finalizes)
	}
}

func TestDailyCapHoldsUnderConcurrency(t *testing.T) {
	_, tl, fp, v := toolsEnv(t, app.Config{DailyDraftCap: 5, ToolCallsPerMin: 10000})
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = tl.Call(context.Background(), v, "create_treatment_plan_draft", json.RawMessage(draftJSON))
		}()
	}
	wg.Wait()
	if fp.creates != 5 {
		t.Fatalf("concurrent calls bypassed the cap: %d drafts created", fp.creates)
	}
}

func TestRateLimitAndInputLimits(t *testing.T) {
	_, tl, _, v := toolsEnv(t, app.Config{ToolCallsPerMin: 5})
	ctx := context.Background()
	var limited bool
	for i := 0; i < 10; i++ {
		if _, err := tl.Call(ctx, v, "list_treatments", nil); err != nil {
			var te *app.ToolError
			if errors.As(err, &te) && te.Code == "rate_limited" {
				limited = true
			}
		}
	}
	if !limited {
		t.Fatal("rate limit not applied")
	}
	_, tl2, fp, v2 := toolsEnv(t, app.Config{ToolCallsPerMin: 1000})
	bad := []string{
		`{"patient_name":"","title":"t","items":[{"treatment_name":"x"}]}`,
		`{"patient_name":"a","title":"t","items":[]}`,
		`{"patient_name":"a","title":"t","items":[{"treatment_name":"x","quantity":1000}]}`,
		`{"patient_name":"a","title":"t","items":[{"treatment_name":"x","unit_price_minor":-1}]}`,
		`{"patient_name":"a","title":"t","items":[{"treatment_name":"x","unit_price_minor":99999999999999}]}`,
		`{"patient_name":"a","title":"t","items":[{"treatment_name":"x","teeth":["abc"]}]}`,
		`{"patient_name":"a","title":"t","items":[{"treatment_name":"x"}],"credits":100}`,
		`{"patient_name":"a\u0000b","title":"t","items":[{"treatment_name":"x"}]}`,
		`{"patient_name":"a","title":"` + strings.Repeat("x", 500) + `","items":[{"treatment_name":"x"}]}`,
	}
	for i, b := range bad {
		if _, err := tl2.Call(ctx, v2, "create_treatment_plan_draft", json.RawMessage(b)); err == nil {
			t.Errorf("bad input %d accepted", i)
		}
	}
	if fp.creates != 0 {
		t.Fatalf("invalid input reached the plan service (%d)", fp.creates)
	}
	many := `{"patient_name":"a","title":"t","items":[` + strings.TrimSuffix(strings.Repeat(`{"treatment_name":"x"},`, 31), ",") + `]}`
	if _, err := tl2.Call(ctx, v2, "create_treatment_plan_draft", json.RawMessage(many)); err == nil {
		t.Error("31 items accepted")
	}
}

func TestAuditAndErrorMasking(t *testing.T) {
	e, tl, fp, v := toolsEnv(t, app.Config{})
	fp.finalizeErr = errors.New("pq: connection string postgres://secret")
	ctx := context.Background()
	_, err := tl.Call(ctx, v, "finalize_treatment_plan", json.RawMessage(`{"plan_id":"`+id.New().String()+`","confirm":true}`))
	if err == nil {
		t.Fatal("expected error")
	}
	var te *app.ToolError
	if errors.As(err, &te) {
		t.Fatalf("internal error must not be exposed as a tool error: %v", te)
	}
	_, _ = tl.Call(ctx, v, "list_treatments", nil)
	a := e.store.Audit()
	if len(a) < 2 {
		t.Fatalf("audit entries missing: %d", len(a))
	}
	if a[len(a)-2].OK || a[len(a)-2].ErrorCode != "internal" || !a[len(a)-1].OK {
		t.Fatalf("audit outcome wrong: %+v", a)
	}
	// a plan-credit refusal is surfaced clearly, not masked
	fp.finalizeErr = errx.New("plan_quota_exceeded", "monthly plan quota is used up", errx.ErrForbidden)
	_, err = tl.Call(ctx, v, "finalize_treatment_plan", json.RawMessage(`{"plan_id":"`+id.New().String()+`","confirm":true}`))
	if !errors.As(err, &te) || !strings.Contains(te.Message, "quota") {
		t.Fatalf("quota refusal should be visible: %v", err)
	}
}
