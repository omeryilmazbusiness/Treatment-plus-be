package authn

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/clock"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

func newTestJWT(t *testing.T) *JWT {
	t.Helper()
	j, err := NewJWT(config.Auth{JWTAccessSecret: "test-jwt-access-secret-32bytes-ok!", AccessTTL: time.Minute}, clock.System{})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func call(t *testing.T, h http.Handler, token string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func TestRequireAdminOnlyAllowsAdminRole(t *testing.T) {
	j := newTestJWT(t)
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := j.RequireAdmin(ok)

	issue := func(role domain.Role) string {
		tok, _, err := j.Issue(id.New(), id.New(), role, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	if got := call(t, h, issue(domain.RoleAdmin)); got != http.StatusNoContent {
		t.Fatalf("admin: %d", got)
	}
	for _, r := range []domain.Role{domain.RoleClinic, domain.RolePersonal} {
		if got := call(t, h, issue(r)); got != http.StatusForbidden {
			t.Fatalf("%s: want 403, got %d", r, got)
		}
	}
	if got := call(t, h, "garbage"); got != http.StatusUnauthorized {
		t.Fatalf("garbage: want 401, got %d", got)
	}
}

func TestBlockedUsersAreRejectedAndForgetApplies(t *testing.T) {
	j := newTestJWT(t)
	blocked := false
	j.WithBlockedChecker(func(context.Context, id.ID) (bool, error) { return blocked, nil })
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := j.Require(ok)

	uid := id.New()
	tok, _, err := j.Issue(uid, id.New(), domain.RoleClinic, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if got := call(t, h, tok); got != http.StatusNoContent {
		t.Fatalf("active user: %d", got)
	}
	blocked = true
	// Cached verdict still says "not blocked" until forgotten.
	if got := call(t, h, tok); got != http.StatusNoContent {
		t.Fatalf("cached: %d", got)
	}
	j.Forget(uid)
	if got := call(t, h, tok); got != http.StatusUnauthorized {
		t.Fatalf("suspended user: want 401, got %d", got)
	}
}
