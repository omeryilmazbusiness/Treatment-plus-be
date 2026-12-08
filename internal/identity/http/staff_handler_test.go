package http_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/treatment-plus/treatment-plus-be/internal/identity/app"
	"github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	identityhttp "github.com/treatment-plus/treatment-plus-be/internal/identity/http"
	"github.com/treatment-plus/treatment-plus-be/internal/identity/mem"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/authn"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/clock"
)

func TestStaffHTTPEndpoints(t *testing.T) {
	store := mem.New()
	clk := clock.Fixed{T: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}
	jwtAuth, err := authn.NewJWT(config.Auth{
		JWTAccessSecret: "test-secret-key-at-least-32-bytes-long",
		AccessTTL:       15 * time.Minute,
	}, clk)
	if err != nil {
		t.Fatal(err)
	}
	jwtAuth.WithBlockedChecker(store.IsUserDisabled)

	svc, err := app.NewService(store, store, store, store, authn.DefaultArgon2id(), jwtAuth, clk, 7*24*time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	svc.WithUserGate(store).WithTokenInvalidator(jwtAuth)

	r := chi.NewRouter()
	identityhttp.NewHandler(svc, jwtAuth).Register(r)

	doJSON := func(method, path, token string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	// Register clinic owner
	regRec := doJSON(http.MethodPost, "/auth/register", "", map[string]any{
		"name":           "Dental Plus",
		"email":          "owner@dentalplus.test",
		"password":       "OwnerPass123!",
		"role":           "clinic",
		"terms_accepted": true,
		"terms_version":  domain.CurrentTermsVersion,
		"terms_locale":   "tr",
		"clinic": map[string]any{
			"slogan":      "Healthy Smiles",
			"phone":       "+90 555 111 2233",
			"email":       "info@dentalplus.test",
			"address":     "Istanbul",
			"hours":       "09:00-18:00",
			"signer_name": "Dr. Owner",
		},
	})
	if regRec.Code != http.StatusCreated {
		t.Fatalf("register failed: %d %s", regRec.Code, regRec.Body.String())
	}
	var regOut struct {
		Tokens struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
	}
	_ = json.Unmarshal(regRec.Body.Bytes(), &regOut)
	ownerTok := regOut.Tokens.AccessToken

	// Create 2 staff members
	c1 := doJSON(http.MethodPost, "/clinic/staff", ownerTok, map[string]any{
		"name": "Staff One", "email": "s1@dentalplus.test", "password": "StaffPass123!", "title": "Koordinator",
	})
	if c1.Code != http.StatusCreated {
		t.Fatalf("create staff 1: %d %s", c1.Code, c1.Body.String())
	}
	var staff1 struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(c1.Body.Bytes(), &staff1)

	c2 := doJSON(http.MethodPost, "/clinic/staff", ownerTok, map[string]any{
		"name": "Staff Two", "email": "s2@dentalplus.test", "password": "StaffPass123!", "title": "Hekim",
	})
	if c2.Code != http.StatusCreated {
		t.Fatalf("create staff 2: %d %s", c2.Code, c2.Body.String())
	}

	// 3rd staff must return 409 Conflict
	c3 := doJSON(http.MethodPost, "/clinic/staff", ownerTok, map[string]any{
		"name": "Staff Three", "email": "s3@dentalplus.test", "password": "StaffPass123!",
	})
	if c3.Code != http.StatusConflict {
		t.Fatalf("expected 409 for 3rd staff, got %d %s", c3.Code, c3.Body.String())
	}

	// Login as staff 1
	loginRec := doJSON(http.MethodPost, "/auth/login", "", map[string]any{
		"email": "s1@dentalplus.test", "password": "StaffPass123!",
	})
	if loginRec.Code != http.StatusOK {
		t.Fatalf("staff login: %d %s", loginRec.Code, loginRec.Body.String())
	}
	var staffAuth struct {
		User struct {
			ID   string `json:"id"`
			Role string `json:"role"`
		} `json:"user"`
		Tokens struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
		} `json:"tokens"`
	}
	_ = json.Unmarshal(loginRec.Body.Bytes(), &staffAuth)
	if staffAuth.User.Role != "staff" || staffAuth.User.ID != staff1.ID {
		t.Fatalf("unexpected staff auth user: %+v", staffAuth.User)
	}

	// Staff cannot list or create staff (403)
	if rec := doJSON(http.MethodGet, "/clinic/staff", staffAuth.Tokens.AccessToken, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for staff GET /clinic/staff, got %d", rec.Code)
	}

	// Owner resets staff 1 password -> old refresh token must be revoked (401)
	patchRec := doJSON(http.MethodPatch, "/clinic/staff/"+staff1.ID, ownerTok, map[string]any{
		"password": "NewStaffPass456!",
	})
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch password: %d %s", patchRec.Code, patchRec.Body.String())
	}
	refRec := doJSON(http.MethodPost, "/auth/refresh", "", map[string]any{
		"refresh_token": staffAuth.Tokens.RefreshToken,
	})
	if refRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for old refresh token after password reset, got %d", refRec.Code)
	}

	// Owner deletes staff 1 -> 204
	delRec := doJSON(http.MethodDelete, "/clinic/staff/"+staff1.ID, ownerTok, nil)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("delete staff 1: %d %s", delRec.Code, delRec.Body.String())
	}

	// Staff 1 existing access token is immediately rejected (401)
	if meRec := doJSON(http.MethodGet, "/auth/me", staffAuth.Tokens.AccessToken, nil); meRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for deleted staff token, got %d", meRec.Code)
	}
}
