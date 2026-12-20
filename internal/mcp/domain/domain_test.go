package domain_test

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/treatment-plus/treatment-plus-be/internal/mcp/domain"
)

func challengeFor(v string) string {
	s := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(s[:])
}

func TestPKCE(t *testing.T) {
	v := strings.Repeat("a", 64)
	if !domain.VerifyPKCE(challengeFor(v), v) {
		t.Fatal("valid verifier rejected")
	}
	if domain.VerifyPKCE(challengeFor(v), strings.Repeat("b", 64)) {
		t.Fatal("wrong verifier accepted")
	}
	if domain.VerifyPKCE(challengeFor("short"), "short") {
		t.Fatal("too-short verifier accepted")
	}
	if domain.VerifyPKCE("", v) {
		t.Fatal("empty challenge accepted")
	}
}

func TestRedirectPolicy(t *testing.T) {
	p := domain.RedirectPolicy{AllowedHosts: []string{"claude.ai", "claude.com"}}
	ok := []string{"https://claude.ai/api/mcp/auth_callback", "https://CLAUDE.com/cb"}
	bad := []string{"http://claude.ai/cb", "https://evil.com/cb", "https://claude.ai.evil.com/cb", "https://claude.ai@evil.com/cb",
		"https://evil.com/?x=https://claude.ai", "javascript:alert(1)", "", "https://claude.ai/cb#frag", "http://localhost:3000/cb", "//claude.ai/cb"}
	for _, u := range ok {
		if err := p.Validate(u); err != nil {
			t.Errorf("%s should be allowed: %v", u, err)
		}
	}
	for _, u := range bad {
		if err := p.Validate(u); err == nil {
			t.Errorf("%q should be rejected", u)
		}
	}
	dev := domain.RedirectPolicy{AllowLoopback: true}
	if err := dev.Validate("http://localhost:3000/cb"); err != nil {
		t.Errorf("loopback should be allowed in dev: %v", err)
	}
	if err := dev.Validate("http://evil.com/cb"); err == nil {
		t.Error("non-loopback http must be rejected")
	}
}

func TestScopesAllowlist(t *testing.T) {
	if _, err := domain.NormalizeScopes("plans:read billing:write"); err == nil {
		t.Fatal("unknown scope must be rejected")
	}
	if _, err := domain.NormalizeScopes("credits:add"); err == nil {
		t.Fatal("credit scope must not exist")
	}
	got, err := domain.NormalizeScopes("")
	if err != nil || len(got) != 3 {
		t.Fatalf("default scopes = %v %v", got, err)
	}
	for _, s := range domain.AllScopes {
		l := strings.ToLower(s)
		for _, bad := range []string{"credit", "billing", "subscription", "payment", "admin"} {
			if strings.Contains(l, bad) {
				t.Fatalf("scope %s looks like a money/admin scope", s)
			}
		}
	}
}
