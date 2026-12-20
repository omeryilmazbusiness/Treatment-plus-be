package bootstrap_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/treatment-plus/treatment-plus-be/internal/bootstrap"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/postgres/pgtest"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

// TestMCPCannotExceedClinicCredits proves the connector cannot create unlimited finished plans:
// once the clinic's own credits are gone, finalize is refused no matter how often Claude retries,
// and nothing the connector exposes can add credits back.
func TestMCPCannotExceedClinicCredits(t *testing.T) {
	pgtest.Open(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.App.URL = "https://api.test"
	cfg.Database.AutoMigrate = true
	cfg.MCP.Enabled = true
	cfg.MCP.ToolCallsPerMin = 100000
	cfg.MCP.DailyDraftCap = 1000 // caps deliberately high: the CREDIT limit must be what stops it
	cfg.MCP.DailyFinalizeCap = 1000
	api, err := bootstrap.NewAPI(context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Pool.Close)
	c := tc{t: t, h: api.Server.Router}

	email := "lim-" + strings.ToLower(id.New().String()) + "@test.com"
	regBody, _ := json.Marshal(map[string]any{
		"name": lettersOnly(email), "email": email, "password": "secret-pass-1", "role": "clinic",
		"terms_accepted": true, "terms_version": "1.0.0", "terms_locale": "tr",
		"clinic": map[string]string{"phone": "+90 555 111 2233", "email": "info@lim-clinic.com", "address": "Test Cad. 1",
			"hours": "09:00-18:00", "slogan": "Smiles", "signer_name": "Dr. Ada", "locale": "tr", "currency": "TRY", "palette": "navy"},
	})
	rec := c.do("POST", "/v1/auth/register", "application/json", "", regBody, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register %d %s", rec.Code, rec.Body.String())
	}
	redirect := "https://claude.ai/api/mcp/auth_callback"
	rec = c.do("POST", "/oauth/register", "application/json", "", []byte(`{"client_name":"Claude","redirect_uris":["`+redirect+`"]}`), nil)
	var cl struct {
		ClientID string `json:"client_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &cl)
	verifier := strings.Repeat("q", 64)
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"client_id": {cl.ClientID}, "redirect_uri": {redirect}, "response_type": {"code"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}, "state": {"s"}}
	rec = c.do("GET", "/oauth/authorize?"+q.Encode(), "", "", nil, nil)
	csrf := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(rec.Body.String())[1]
	var ck *http.Cookie
	for _, x := range rec.Result().Cookies() {
		ck = x
	}
	f := url.Values{}
	for k := range q {
		f.Set(k, q.Get(k))
	}
	f.Set("csrf", csrf)
	f.Set("email", email)
	f.Set("password", "secret-pass-1")
	f.Set("decision", "approve")
	rec = c.do("POST", "/oauth/authorize", "application/x-www-form-urlencoded", "", []byte(f.Encode()), nil, ck)
	code := mustCode(t, rec)
	rec = c.do("POST", "/oauth/token", "application/x-www-form-urlencoded", "", []byte(url.Values{"grant_type": {"authorization_code"},
		"client_id": {cl.ClientID}, "code": {code}, "redirect_uri": {redirect}, "code_verifier": {verifier}}.Encode()), nil)
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tok)
	if tok.AccessToken == "" {
		t.Fatalf("no token: %s", rec.Body.String())
	}

	credits := func() int {
		txt, _ := c.tool(tok.AccessToken, "get_account_status", map[string]any{})
		var st struct {
			Sub struct {
				Left int `json:"credits_remaining"`
			} `json:"subscription"`
		}
		_ = json.Unmarshal([]byte(txt), &st)
		return st.Sub.Left
	}
	start := credits()
	if start <= 0 || start > 50 {
		t.Fatalf("unexpected starting credits %d", start)
	}
	done, refused := 0, 0
	for i := 0; i < start+4; i++ {
		txt, isErr := c.tool(tok.AccessToken, "create_treatment_plan_draft", map[string]any{"patient_name": "Hasta Bir", "title": "Plan",
			"items": []any{map[string]any{"treatment_name": "Dolgu", "quantity": 1, "unit_price_minor": 100000}}})
		if isErr {
			t.Logf("draft %d refused: %s", i, txt)
			refused++
			continue
		}
		var d struct{ Plan struct{ ID string } }
		_ = json.Unmarshal([]byte(txt), &d)
		if txt, isErr = c.tool(tok.AccessToken, "finalize_treatment_plan", map[string]any{"plan_id": d.Plan.ID, "confirm": true}); isErr {
			t.Logf("finalize %d refused: %s", i, txt)
			refused++
			continue
		}
		done++
	}
	if done != start {
		t.Fatalf("finalized %d plans with %d credits (refused %d)", done, start, refused)
	}
	if got := credits(); got != 0 {
		t.Fatalf("credits left %d, want 0", got)
	}
	// still zero after more attempts, and nothing can top it up
	for i := 0; i < 3; i++ {
		txt, isErr := c.tool(tok.AccessToken, "create_treatment_plan_draft", map[string]any{"patient_name": "Hasta", "title": "Plan",
			"items": []any{map[string]any{"treatment_name": "Dolgu"}}})
		if !isErr {
			var d struct{ Plan struct{ ID string } }
			_ = json.Unmarshal([]byte(txt), &d)
			if _, e2 := c.tool(tok.AccessToken, "finalize_treatment_plan", map[string]any{"plan_id": d.Plan.ID, "confirm": true}); !e2 {
				t.Fatal("finalize succeeded with zero credits")
			}
		}
	}
	if got := credits(); got != 0 {
		t.Fatalf("credits changed to %d", got)
	}
}
