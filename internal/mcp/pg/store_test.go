package pg_test

import (
	"context"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	identityapp "github.com/treatment-plus/treatment-plus-be/internal/identity/app"
	identitypg "github.com/treatment-plus/treatment-plus-be/internal/identity/pg"
	"github.com/treatment-plus/treatment-plus-be/internal/mcp/app"
	"github.com/treatment-plus/treatment-plus-be/internal/mcp/domain"
	mcppg "github.com/treatment-plus/treatment-plus-be/internal/mcp/pg"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/authn"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/postgres/pgtest"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/clock"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

func TestStoreLifecycle(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Open(t)
	clk := clock.System{}
	tokens, _ := authn.NewJWT(config.Auth{JWTAccessSecret: "test-jwt-access-secret-32bytes-ok!", AccessTTL: time.Minute}, clk)
	idStore := identitypg.New(pool)
	idSvc, err := identityapp.NewService(idStore, idStore, idStore, idStore, authn.FastArgon2id(), tokens, clk, time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	suffix := id.New().String()
	reg, err := idSvc.Register(ctx, identityapp.RegisterInput{
		Name: "Zxqv Mcp " + suffix[len(suffix)-6:], Email: "mcppg-" + suffix + "@test.com", Password: "password123", Role: "clinic",
		Clinic: identityapp.RequiredClinic("+90 555 111 2233"), TermsAccepted: true, TermsVersion: "1.0.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	user, clinic := reg.Account.User.ID, reg.Account.Workspace.ID
	s := mcppg.New(pool)
	now := time.Now().UTC().Truncate(time.Microsecond)

	cid := "mcp_test_" + suffix
	if err := s.CreateClient(ctx, domain.Client{ID: cid, Name: "Claude", RedirectURIs: []string{"https://claude.ai/cb"}, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	c, err := s.GetClient(ctx, cid)
	if err != nil || !c.AllowsRedirect("https://claude.ai/cb") || c.AllowsRedirect("https://claude.ai/cb2") {
		t.Fatalf("client roundtrip: %+v %v", c, err)
	}
	if _, err := s.GetClient(ctx, "missing"); !errors.Is(err, errx.ErrNotFound) {
		t.Fatalf("missing client: %v", err)
	}

	// auth code is single use and expires
	_, h, _ := domain.NewSecret()
	code := domain.AuthCode{Hash: h, ClientID: cid, UserID: user, ClinicID: clinic, RedirectURI: "https://claude.ai/cb",
		Challenge: "c", Resource: "r", Scopes: []string{"plans:read"}, ExpiresAt: now.Add(time.Minute)}
	if err := s.SaveAuthCode(ctx, code); err != nil {
		t.Fatal(err)
	}
	got, err := s.ConsumeAuthCode(ctx, h, now)
	if err != nil || got.UserID != user || got.ClinicID != clinic || len(got.Scopes) != 1 {
		t.Fatalf("consume: %+v %v", got, err)
	}
	if _, err := s.ConsumeAuthCode(ctx, h, now); !errors.Is(err, errx.ErrNotFound) {
		t.Fatalf("second consume must fail: %v", err)
	}
	_, h2, _ := domain.NewSecret()
	code.Hash = h2
	code.ExpiresAt = now.Add(-time.Second)
	_ = s.SaveAuthCode(ctx, code)
	if _, err := s.ConsumeAuthCode(ctx, h2, now); err == nil {
		t.Fatal("expired code consumed")
	}

	// tokens: hashed lookup, atomic refresh mark, family revoke
	_, ah, _ := domain.NewSecret()
	_, rh, _ := domain.NewSecret()
	tk := domain.Token{ID: id.New(), FamilyID: id.New(), ClientID: cid, UserID: user, ClinicID: clinic, Resource: "r",
		Scopes: []string{"plans:read", "plans:write"}, AccessHash: ah, RefreshHash: rh,
		AccessExpires: now.Add(time.Hour), RefreshExpires: now.Add(24 * time.Hour), CreatedAt: now}
	if err := s.SaveToken(ctx, tk); err != nil {
		t.Fatal(err)
	}
	byA, err := s.TokenByAccessHash(ctx, ah)
	if err != nil || byA.ID != tk.ID || byA.ClinicID != clinic || !byA.HasScope("plans:write") {
		t.Fatalf("by access: %+v %v", byA, err)
	}
	if _, err := s.TokenByRefreshHash(ctx, ah); !errors.Is(err, errx.ErrNotFound) {
		t.Fatal("access hash must not match refresh lookup")
	}
	first, _ := s.MarkRefreshUsed(ctx, tk.ID, now)
	second, _ := s.MarkRefreshUsed(ctx, tk.ID, now)
	if !first || second {
		t.Fatalf("refresh mark atomicity: %v %v", first, second)
	}
	if err := s.RevokeFamily(ctx, tk.FamilyID, now); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.TokenByAccessHash(ctx, ah); r.RevokedAt == nil {
		t.Fatal("family not revoked")
	}
	// an unrelated random 32-byte value finds nothing
	junk := make([]byte, 32)
	_, _ = rand.Read(junk)
	if _, err := s.TokenByAccessHash(ctx, junk); !errors.Is(err, errx.ErrNotFound) {
		t.Fatal("junk hash matched")
	}

	// audit + cap counting ignores pre-action rejections
	add := func(code string, ok bool) {
		if err := s.AddAudit(ctx, app.AuditEntry{ID: id.New(), ClinicID: clinic, UserID: user, ClientID: cid, TokenID: tk.ID,
			Tool: "finalize_treatment_plan", OK: ok, ErrorCode: code, At: now}); err != nil {
			t.Fatal(err)
		}
	}
	add("", true)
	add("forbidden", false)
	add("daily_limit", false)
	add("confirmation_required", false)
	if n, err := s.CountToolCalls(ctx, clinic, "finalize_treatment_plan", now.Add(-time.Hour)); err != nil || n != 2 {
		t.Fatalf("count = %d %v, want 2", n, err)
	}
	if n, _ := s.RevokeAllForUser(ctx, user, now); n != 0 {
		t.Logf("already revoked family; revoked %d more", n)
	}
	if err := s.Cleanup(ctx, now); err != nil {
		t.Fatal(err)
	}
}
