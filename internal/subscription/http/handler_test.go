package http_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	identitydomain "github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/authn"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/clock"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
	"github.com/treatment-plus/treatment-plus-be/internal/subscription/app"
	subhttp "github.com/treatment-plus/treatment-plus-be/internal/subscription/http"
	"github.com/treatment-plus/treatment-plus-be/internal/subscription/mem"
)

func setupSubscriptionServer(t *testing.T) (*chi.Mux, *authn.JWT, *app.Service, id.ID, id.ID) {
	t.Helper()
	clk := clock.System{}
	jwtAuth, err := authn.NewJWT(config.Auth{
		JWTAccessSecret: "test-jwt-secret-min-32-bytes-long!",
		AccessTTL:       15 * time.Minute,
	}, clk)
	if err != nil {
		t.Fatal(err)
	}

	clinicID := id.New()
	userID := id.New()

	store := mem.New()
	svc := app.NewService(store, clk)
	handler := subhttp.NewHandler(svc, jwtAuth)

	r := chi.NewRouter()
	r.Route("/v1", func(v1 chi.Router) {
		handler.Register(v1)
	})

	return r, jwtAuth, svc, clinicID, userID
}

func TestSubscriptionHTTP_EndToEnd(t *testing.T) {
	r, jwtAuth, svc, clinicID, userID := setupSubscriptionServer(t)

	token, _, err := jwtAuth.Issue(userID, clinicID, identitydomain.RoleClinic, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	// 1. Public GET /v1/public/subscriptions/plans
	req := httptest.NewRequest(http.MethodGet, "/v1/public/subscriptions/plans", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	// 2. Public & authenticated GET WhatsApp contact
	for _, path := range []string{"/v1/public/subscriptions/whatsapp", "/v1/subscriptions/whatsapp"} {
		wReq := httptest.NewRequest(http.MethodGet, path, nil)
		if path == "/v1/subscriptions/whatsapp" {
			wReq.Header.Set("Authorization", "Bearer "+token)
		}
		wRec := httptest.NewRecorder()
		r.ServeHTTP(wRec, wReq)
		if wRec.Code != http.StatusOK {
			t.Fatalf("expected 200 for %s, got %d body: %s", path, wRec.Code, wRec.Body.String())
		}
	}

	// 3. Self-service subscribe, change-tier, and addon purchase must be forbidden.
	for _, tc := range []struct {
		path string
		body string
	}{
		{"/v1/subscriptions/subscribe", `{"plan_id": "classic_monthly"}`},
		{"/v1/subscriptions/change-tier", `{"plan_id": "ultimate_yearly"}`},
		{"/v1/subscriptions/addons", `{"pack_id": "addon_10"}`},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for %s, got %d body: %s", tc.path, rec.Code, rec.Body.String())
		}
	}

	// 4. Provision via service (simulating admin assignment), then verify GET /current and POST /cancel.
	if _, err := svc.Subscribe(req.Context(), clinicID, "classic_monthly"); err != nil {
		t.Fatal(err)
	}

	curReq := httptest.NewRequest(http.MethodGet, "/v1/subscriptions/current", nil)
	curReq.Header.Set("Authorization", "Bearer "+token)
	curRec := httptest.NewRecorder()
	r.ServeHTTP(curRec, curReq)
	if curRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for current subscription, got %d", curRec.Code)
	}
	var curRes app.SubscriptionSummaryDTO
	if err := json.Unmarshal(curRec.Body.Bytes(), &curRes); err != nil {
		t.Fatal(err)
	}
	if curRes.Tier != "classic" {
		t.Fatalf("expected tier classic, got %s", curRes.Tier)
	}
	if curRes.AllowsUltimate {
		t.Fatal("classic subscription should not allow ultimate")
	}

	// 5. Cancel subscription: POST /v1/subscriptions/cancel
	cancelReq := httptest.NewRequest(http.MethodPost, "/v1/subscriptions/cancel", nil)
	cancelReq.Header.Set("Authorization", "Bearer "+token)
	cancelRec := httptest.NewRecorder()
	r.ServeHTTP(cancelRec, cancelReq)
	if cancelRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for cancel, got %d", cancelRec.Code)
	}
	var cancelRes app.SubscriptionSummaryDTO
	if err := json.Unmarshal(cancelRec.Body.Bytes(), &cancelRes); err != nil {
		t.Fatal(err)
	}
	if !cancelRes.CancelAtPeriodEnd {
		t.Fatal("expected CancelAtPeriodEnd to be true")
	}
}

