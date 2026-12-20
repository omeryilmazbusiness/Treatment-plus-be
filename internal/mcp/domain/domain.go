// Package domain holds the MCP connector's OAuth and authorization rules.
//
// Security model: MCP access tokens are opaque random values (not JWTs). They are stored
// only as SHA-256 hashes, are bound to one client, one clinic and one resource, and carry a
// fixed scope list. They can never authenticate the normal REST API, and the MCP endpoint
// accepts nothing else. No scope exists that can raise or purchase credits.
package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/url"
	"strings"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

// Scopes. Deliberately only read and plan-drafting scopes; there is no billing scope.
const (
	ScopeRead     = "plans:read"
	ScopeWrite    = "plans:write"
	ScopeFinalize = "plans:finalize"
)

var AllScopes = []string{ScopeRead, ScopeWrite, ScopeFinalize}

const (
	AccessTTL      = time.Hour
	RefreshTTL     = 30 * 24 * time.Hour
	AuthCodeTTL    = 60 * time.Second
	MaxRedirectURI = 512
)

// Client is a dynamically registered OAuth client (public, PKCE only).
type Client struct {
	ID           string
	Name         string
	RedirectURIs []string
	CreatedAt    time.Time
}

func (c Client) AllowsRedirect(uri string) bool {
	for _, r := range c.RedirectURIs {
		if subtle.ConstantTimeCompare([]byte(r), []byte(uri)) == 1 {
			return true
		}
	}
	return false
}

// AuthCode is a single-use authorization code.
type AuthCode struct {
	Hash        []byte
	ClientID    string
	UserID      id.ID
	ClinicID    id.ID
	RedirectURI string
	Challenge   string
	Resource    string
	Scopes      []string
	ExpiresAt   time.Time
}

// Token is one issued access/refresh pair. Only hashes are persisted.
type Token struct {
	ID             id.ID
	FamilyID       id.ID
	ClientID       string
	UserID         id.ID
	ClinicID       id.ID
	Resource       string
	Scopes         []string
	AccessHash     []byte
	RefreshHash    []byte
	AccessExpires  time.Time
	RefreshExpires time.Time
	RefreshUsedAt  *time.Time
	RevokedAt      *time.Time
	CreatedAt      time.Time
}

func (t Token) HasScope(s string) bool {
	for _, x := range t.Scopes {
		if x == s {
			return true
		}
	}
	return false
}

// NewSecret returns a 256-bit URL-safe random secret and its hash.
func NewSecret() (raw string, hash []byte, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return "", nil, err
	}
	raw = base64.RawURLEncoding.EncodeToString(b)
	return raw, HashSecret(raw), nil
}

func HashSecret(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

// VerifyPKCE checks an S256 code_verifier against the stored challenge.
func VerifyPKCE(challenge, verifier string) bool {
	if len(verifier) < 43 || len(verifier) > 128 || challenge == "" {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	got := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(challenge)) == 1
}

// ValidChallenge reports whether s looks like a base64url SHA-256 (43 chars).
func ValidChallenge(s string) bool {
	if len(s) != 43 {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(s)
	return err == nil
}

// NormalizeScopes returns the requested scopes limited to the allowlist; empty means all three.
// Finalizing is still gated by confirm=true, the clinic's own credits and a daily cap.
// Unknown scopes are rejected rather than ignored.
func NormalizeScopes(raw string) ([]string, error) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return append([]string(nil), AllScopes...), nil
	}
	seen := map[string]bool{}
	var out []string
	for _, f := range fields {
		ok := false
		for _, a := range AllScopes {
			if a == f {
				ok = true
			}
		}
		if !ok {
			return nil, errx.New("invalid_scope", "unknown scope", errx.ErrInvalid)
		}
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out, nil
}

// RedirectPolicy decides which redirect URIs a dynamically registered client may use.
type RedirectPolicy struct {
	AllowedHosts  []string // exact hosts, https only (e.g. claude.ai)
	AllowLoopback bool     // http://localhost / 127.0.0.1 for local development
}

func (p RedirectPolicy) Validate(raw string) error {
	bad := func() error { return errx.New("invalid_redirect_uri", "redirect_uri is not allowed", errx.ErrInvalid) }
	if raw == "" || len(raw) > MaxRedirectURI {
		return bad()
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Fragment != "" || u.User != nil {
		return bad()
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme == "http" {
		if p.AllowLoopback && (host == "localhost" || host == "127.0.0.1" || host == "::1") {
			return nil
		}
		return bad()
	}
	if u.Scheme != "https" {
		return bad()
	}
	for _, h := range p.AllowedHosts {
		if strings.EqualFold(h, host) {
			return nil
		}
	}
	return bad()
}
