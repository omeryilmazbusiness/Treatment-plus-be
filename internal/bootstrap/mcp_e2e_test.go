package bootstrap_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/treatment-plus/treatment-plus-be/internal/bootstrap"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/postgres/pgtest"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type tc struct {
	t *testing.T
	h http.Handler
}

func (c tc) do(method, path, ct, bearer string, body []byte, hdr map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	c.t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.RemoteAddr = "203.0.113.9:4000"
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	return rec
}

func (c tc) rpc(bearer, method string, params any) map[string]any {
	c.t.Helper()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	rec := c.do("POST", "/mcp", "application/json", bearer, b, nil)
	if rec.Code != 200 {
		c.t.Fatalf("mcp %s -> %d %s", method, rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		c.t.Fatal(err)
	}
	return out
}

func (c tc) tool(bearer, name string, args any) (text string, isErr bool) {
	c.t.Helper()
	out := c.rpc(bearer, "tools/call", map[string]any{"name": name, "arguments": args})
	res, ok := out["result"].(map[string]any)
	if !ok {
		c.t.Fatalf("no result: %v", out)
	}
	content := res["content"].([]any)[0].(map[string]any)["text"].(string)
	e, _ := res["isError"].(bool)
	return content, e
}

func TestMCPEndToEnd(t *testing.T) {
	pgtest.Open(t) // skips when no database; also migrates
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.App.URL = "https://api.test"
	cfg.Database.AutoMigrate = true
	cfg.MCP.Enabled = true
	cfg.MCP.ToolCallsPerMin = 1000
	cfg.MCP.DailyFinalizeCap = 2
	api, err := bootstrap.NewAPI(context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Pool.Close)
	c := tc{t: t, h: api.Server.Router}

	// --- a real clinic registers through the normal API ---
	email := "mcp-" + strings.ToLower(id.New().String()) + "@test.com"
	regBody, _ := json.Marshal(map[string]any{
		"name": lettersOnly(email), "email": email, "password": "secret-pass-1", "role": "clinic",
		"terms_accepted": true, "terms_version": "1.0.0", "terms_locale": "tr",
		"clinic": map[string]string{"phone": "+90 555 111 2233", "email": "info@mcp-clinic.com", "address": "Test Cad. 1",
			"hours": "09:00-18:00", "slogan": "Smiles", "signer_name": "Dr. Ada", "locale": "tr", "currency": "TRY", "palette": "navy"},
	})
	rec := c.do("POST", "/v1/auth/register", "application/json", "", regBody, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register %d %s", rec.Code, rec.Body.String())
	}
	var reg struct {
		Tokens struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &reg)
	jwt := reg.Tokens.AccessToken
	if jwt == "" {
		t.Fatalf("no jwt in %s", rec.Body.String())
	}

	// --- discovery ---
	rec = c.do("GET", "/.well-known/oauth-protected-resource", "", "", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "https://api.test/mcp") {
		t.Fatalf("resource metadata: %d %s", rec.Code, rec.Body.String())
	}
	rec = c.do("GET", "/.well-known/oauth-authorization-server", "", "", nil, nil)
	if !strings.Contains(rec.Body.String(), `"S256"`) || !strings.Contains(rec.Body.String(), "registration_endpoint") {
		t.Fatalf("AS metadata: %s", rec.Body.String())
	}

	// --- unauthenticated /mcp -> 401 with discovery hint ---
	rec = c.do("POST", "/mcp", "application/json", "", []byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`), nil)
	if rec.Code != 401 || !strings.Contains(rec.Header().Get("WWW-Authenticate"), "oauth-protected-resource") {
		t.Fatalf("expected 401 with resource_metadata, got %d %v", rec.Code, rec.Header())
	}
	// a normal login JWT must NOT open the MCP endpoint
	rec = c.do("POST", "/mcp", "application/json", jwt, []byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`), nil)
	if rec.Code != 401 {
		t.Fatalf("JWT accepted on /mcp: %d", rec.Code)
	}

	// --- dynamic client registration: foreign redirect refused ---
	rec = c.do("POST", "/oauth/register", "application/json", "", []byte(`{"client_name":"Evil","redirect_uris":["https://evil.example/cb"]}`), nil)
	if rec.Code != 400 {
		t.Fatalf("foreign redirect registered: %d %s", rec.Code, rec.Body.String())
	}
	redirect := "https://claude.ai/api/mcp/auth_callback"
	rec = c.do("POST", "/oauth/register", "application/json", "", []byte(`{"client_name":"Claude","redirect_uris":["`+redirect+`"]}`), nil)
	if rec.Code != 201 {
		t.Fatalf("register client: %d %s", rec.Code, rec.Body.String())
	}
	var cl struct {
		ClientID string `json:"client_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &cl)

	// --- authorize page + login/consent ---
	verifier := strings.Repeat("k", 64)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	q := url.Values{"client_id": {cl.ClientID}, "redirect_uri": {redirect}, "response_type": {"code"}, "code_challenge": {challenge},
		"code_challenge_method": {"S256"}, "state": {"st4te"}, "resource": {"https://api.test/mcp"}, "scope": {"plans:read plans:write plans:finalize"}}
	rec = c.do("GET", "/oauth/authorize?"+q.Encode(), "", "", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Yetkilendir") || !strings.Contains(rec.Body.String(), "Kredi ekleyemez") {
		t.Fatalf("consent page: %d", rec.Code)
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal("consent page must not be frameable")
	}
	var csrfCk *http.Cookie
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == "tp_mcp_csrf" {
			csrfCk = ck
		}
	}
	if csrfCk == nil || !csrfCk.HttpOnly || csrfCk.SameSite != http.SameSiteStrictMode {
		t.Fatalf("csrf cookie missing/weak: %+v", csrfCk)
	}
	csrf := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(rec.Body.String())[1]
	form := func(over map[string]string) []byte {
		v := url.Values{}
		for k := range q {
			v.Set(k, q.Get(k))
		}
		v.Set("csrf", csrf)
		v.Set("email", email)
		v.Set("password", "secret-pass-1")
		v.Set("decision", "approve")
		for k, val := range over {
			v.Set(k, val)
		}
		return []byte(v.Encode())
	}
	const ft = "application/x-www-form-urlencoded"
	// no CSRF cookie -> refused
	if rec = c.do("POST", "/oauth/authorize", ft, "", form(nil), nil); rec.Code != 403 {
		t.Fatalf("missing csrf cookie accepted: %d", rec.Code)
	}
	// tampered redirect_uri -> error page, never a redirect
	rec = c.do("POST", "/oauth/authorize", ft, "", form(map[string]string{"redirect_uri": "https://evil.example/cb"}), nil, csrfCk)
	if rec.Code != 400 || rec.Header().Get("Location") != "" {
		t.Fatalf("tampered redirect: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	// wrong password
	if rec = c.do("POST", "/oauth/authorize", ft, "", form(map[string]string{"password": "nope"}), nil, csrfCk); rec.Code != 401 {
		t.Fatalf("wrong password: %d", rec.Code)
	}
	// deny
	rec = c.do("POST", "/oauth/authorize", ft, "", form(map[string]string{"decision": "deny"}), nil, csrfCk)
	if rec.Code != 302 || !strings.Contains(rec.Header().Get("Location"), "error=access_denied") {
		t.Fatalf("deny: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	// approve
	rec = c.do("POST", "/oauth/authorize", ft, "", form(nil), nil, csrfCk)
	if rec.Code != 302 {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body.String())
	}
	loc, _ := url.Parse(rec.Header().Get("Location"))
	if loc.Host != "claude.ai" || loc.Query().Get("state") != "st4te" || loc.Query().Get("code") == "" {
		t.Fatalf("bad redirect %s", loc)
	}
	code := loc.Query().Get("code")

	tokForm := func(v url.Values) []byte { return []byte(v.Encode()) }
	// wrong verifier burns the code
	rec = c.do("POST", "/oauth/token", ft, "", tokForm(url.Values{"grant_type": {"authorization_code"}, "client_id": {cl.ClientID}, "code": {code},
		"redirect_uri": {redirect}, "code_verifier": {strings.Repeat("z", 64)}}), nil)
	if rec.Code != 400 {
		t.Fatalf("wrong verifier: %d", rec.Code)
	}
	rec = c.do("POST", "/oauth/authorize", ft, "", form(nil), nil, csrfCk)
	code = mustCode(t, rec)
	rec = c.do("POST", "/oauth/token", ft, "", tokForm(url.Values{"grant_type": {"authorization_code"}, "client_id": {cl.ClientID}, "code": {code},
		"redirect_uri": {redirect}, "code_verifier": {verifier}, "resource": {"https://api.test/mcp"}}), nil)
	if rec.Code != 200 {
		t.Fatalf("token: %d %s", rec.Code, rec.Body.String())
	}
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
		Scope        string `json:"scope"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tok)
	if tok.TokenType != "Bearer" || tok.AccessToken == "" || strings.Count(tok.AccessToken, ".") != 0 {
		t.Fatalf("token must be opaque: %+v", tok)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("token response must be no-store")
	}

	// --- the MCP token must NOT work on the normal API ---
	for _, p := range []string{"/v1/plans", "/v1/subscriptions/current", "/v1/patients", "/v1/auth/me"} {
		if rec = c.do("GET", p, "", tok.AccessToken, nil, nil); rec.Code != 401 {
			t.Errorf("MCP token accepted on %s: %d", p, rec.Code)
		}
	}

	// --- MCP protocol ---
	init := c.rpc(tok.AccessToken, "initialize", map[string]any{"protocolVersion": "2025-06-18"})
	if init["result"].(map[string]any)["serverInfo"].(map[string]any)["name"] != "treatment-plus" {
		t.Fatalf("initialize: %v", init)
	}
	rec = c.do("POST", "/mcp", "application/json", tok.AccessToken, []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`), nil)
	if rec.Code != 202 {
		t.Fatalf("notification: %d", rec.Code)
	}
	rec = c.do("POST", "/mcp", "application/json", tok.AccessToken, []byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`), map[string]string{"Origin": "https://evil.example"})
	if rec.Code != 403 {
		t.Fatalf("foreign Origin accepted: %d", rec.Code)
	}
	list := c.rpc(tok.AccessToken, "tools/list", nil)
	names := map[string]bool{}
	for _, x := range list["result"].(map[string]any)["tools"].([]any) {
		names[x.(map[string]any)["name"].(string)] = true
	}
	if len(names) != 7 || !names["create_treatment_plan_draft"] || !names["finalize_treatment_plan"] {
		t.Fatalf("tools: %v", names)
	}

	creditsLeft := func() float64 {
		txt, isErr := c.tool(tok.AccessToken, "get_account_status", map[string]any{})
		if isErr {
			t.Fatalf("status: %s", txt)
		}
		var st struct {
			Sub struct {
				Left float64 `json:"credits_remaining"`
			} `json:"subscription"`
		}
		_ = json.Unmarshal([]byte(txt), &st)
		return st.Sub.Left
	}
	before := creditsLeft()
	t.Logf("credits before: %v", before)

	// every credit-raising / billing tool name is simply unknown
	for _, n := range []string{"add_credits", "purchase_credit_addon", "change_tier", "subscribe", "reset_usage", "grant_bonus_quota"} {
		out := c.rpc(tok.AccessToken, "tools/call", map[string]any{"name": n, "arguments": map[string]any{"credits": 1000}})
		res := out["result"].(map[string]any)
		if res["isError"] != true {
			t.Errorf("tool %s should not exist", n)
		}
	}
	if got := creditsLeft(); got != before {
		t.Fatalf("credits changed from %v to %v by unknown tools", before, got)
	}
	// extra fields cannot smuggle credits into a real tool
	if _, isErr := c.tool(tok.AccessToken, "create_treatment_plan_draft", map[string]any{"patient_name": "X", "title": "T",
		"items": []any{map[string]any{"treatment_name": "Implant"}}, "credits": 99, "quota": 99}); !isErr {
		t.Fatal("unknown fields must be rejected")
	}

	// --- draft is free ---
	txt, isErr := c.tool(tok.AccessToken, "create_treatment_plan_draft", map[string]any{
		"patient_name": "Ali Veli", "patient_contact": "+90 555 000 0000", "patient_country": "Germany", "title": "Implant tedavisi",
		"diagnoses": []string{"Eksik diş"},
		"visits":    []any{map[string]any{"title": "Muayene", "phase_label": "1. seans"}},
		"items":     []any{map[string]any{"treatment_name": "Implant", "teeth": []string{"36"}, "quantity": 1, "unit_price_minor": 1500000}},
	})
	if isErr {
		t.Fatalf("draft: %s", txt)
	}
	var d struct {
		Plan struct {
			ID         string `json:"id"`
			Status     string `json:"status"`
			TotalMinor int64  `json:"total_minor"`
		} `json:"plan"`
	}
	_ = json.Unmarshal([]byte(txt), &d)
	if d.Plan.ID == "" || d.Plan.Status != "draft" || d.Plan.TotalMinor != 1500000 {
		t.Fatalf("draft result: %s", txt)
	}
	if got := creditsLeft(); got != before {
		t.Fatalf("a DRAFT used credits: %v -> %v", before, got)
	}
	// the plan is visible to the owner through the normal API (same data, same clinic)
	if rec = c.do("GET", "/v1/plans/"+d.Plan.ID, "", jwt, nil, nil); rec.Code != 200 {
		t.Fatalf("owner cannot see MCP-created plan: %d %s", rec.Code, rec.Body.String())
	}

	// --- finalize needs confirm; then costs exactly one credit ---
	if _, isErr = c.tool(tok.AccessToken, "finalize_treatment_plan", map[string]any{"plan_id": d.Plan.ID, "confirm": false}); !isErr {
		t.Fatal("finalize without confirm must fail")
	}
	if got := creditsLeft(); got != before {
		t.Fatalf("unconfirmed finalize used credits")
	}
	txt, isErr = c.tool(tok.AccessToken, "finalize_treatment_plan", map[string]any{"plan_id": d.Plan.ID, "confirm": true})
	if isErr {
		t.Fatalf("finalize: %s", txt)
	}
	if got := creditsLeft(); got != before-1 {
		t.Fatalf("finalize should cost exactly 1 credit: %v -> %v", before, got)
	}
	// finalizing the same plan again is idempotent: no second charge
	if txt, isErr = c.tool(tok.AccessToken, "finalize_treatment_plan", map[string]any{"plan_id": d.Plan.ID, "confirm": true}); isErr {
		t.Fatalf("idempotent finalize failed: %s", txt)
	}
	if got := creditsLeft(); got != before-1 {
		t.Fatalf("repeat finalize charged again: %v", got)
	}
	// daily finalize cap (configured 2 for this test) stops a runaway loop
	if txt, isErr = c.tool(tok.AccessToken, "finalize_treatment_plan", map[string]any{"plan_id": d.Plan.ID, "confirm": true}); !isErr || !strings.Contains(txt, "daily_limit") {
		t.Fatalf("daily cap not applied: %s", txt)
	}
	if txt, isErr = c.tool(tok.AccessToken, "create_share_link", map[string]any{"plan_id": d.Plan.ID}); isErr {
		t.Logf("share link: %s (depends on tier)", txt)
	}

	// another clinic's plan id is not reachable
	if txt, isErr = c.tool(tok.AccessToken, "get_plan", map[string]any{"plan_id": id.New().String()}); !isErr {
		t.Fatalf("random plan id returned data: %s", txt)
	}

	// --- owner can cut all connections; token dies immediately ---
	if rec = c.do("GET", "/v1/mcp/connections", "", jwt, nil, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), cl.ClientID) {
		t.Fatalf("list connections: %d %s", rec.Code, rec.Body.String())
	}
	if rec = c.do("DELETE", "/v1/mcp/connections", "", jwt, nil, nil); rec.Code != 200 {
		t.Fatalf("revoke: %d", rec.Code)
	}
	rec = c.do("POST", "/mcp", "application/json", tok.AccessToken, []byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`), nil)
	if rec.Code != 401 {
		t.Fatalf("revoked token still works: %d", rec.Code)
	}
	rec = c.do("POST", "/oauth/token", ft, "", tokForm(url.Values{"grant_type": {"refresh_token"}, "client_id": {cl.ClientID}, "refresh_token": {tok.RefreshToken}}), nil)
	if rec.Code != 400 {
		t.Fatalf("revoked refresh token works: %d", rec.Code)
	}
}

func mustCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if rec.Code != 302 {
		t.Fatalf("authorize: %d %s", rec.Code, rec.Body.String())
	}
	loc, _ := url.Parse(rec.Header().Get("Location"))
	return loc.Query().Get("code")
}

// lettersOnly maps the random part of an email to letters (clinic names may not keep digits).
func lettersOnly(email string) string {
	var b strings.Builder
	for _, r := range strings.TrimSuffix(email[4:], "@test.com") {
		b.WriteRune('a' + (r*7+3)%26)
	}
	return b.String()
}

func TestMCPPublicURLIgnoresMalformedAppURL(t *testing.T) {
	cfg := config.Config{}
	cfg.App.Env = "production"
	cfg.App.URL = "htts://tp-api.up.railway.app" // real-world typo: must never reach OAuth metadata
	if got := bootstrap.MCPPublicURLForTest(cfg); got != "https://www.treatment-plus.com" {
		t.Fatalf("got %q", got)
	}
	cfg.MCP.PublicURL = "https://api.example.com/"
	if got := bootstrap.MCPPublicURLForTest(cfg); got != "https://api.example.com" {
		t.Fatalf("got %q", got)
	}
	cfg.MCP.PublicURL = "http://insecure.example.com"
	cfg.App.URL = "https://ok.example.com"
	if got := bootstrap.MCPPublicURLForTest(cfg); got != "https://ok.example.com" {
		t.Fatalf("http must be rejected in production, got %q", got)
	}
}
