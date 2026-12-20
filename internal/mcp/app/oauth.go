package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/treatment-plus/treatment-plus-be/internal/mcp/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/clock"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

// Config holds connector policy. Zero values are replaced by safe defaults.
type Config struct {
	Resource         string // canonical MCP resource URL, e.g. https://api.example.com/mcp
	Redirects        domain.RedirectPolicy
	DailyDraftCap    int
	DailyFinalizeCap int
	DailyShareCap    int
	ToolCallsPerMin  int
}

func (c *Config) defaults() {
	if c.DailyDraftCap <= 0 {
		c.DailyDraftCap = 25
	}
	if c.DailyFinalizeCap <= 0 {
		c.DailyFinalizeCap = 15
	}
	if c.DailyShareCap <= 0 {
		c.DailyShareCap = 50
	}
	if c.ToolCallsPerMin <= 0 {
		c.ToolCallsPerMin = 60
	}
}

// OAuth is the authorization server + token verifier.
type OAuth struct {
	store Store
	auth  Authenticator
	cfg   Config
	clk   clock.Clock
	lim   *Limiter
}

func NewOAuth(store Store, auth Authenticator, cfg Config, clk clock.Clock) *OAuth {
	cfg.defaults()
	if clk == nil {
		clk = clock.System{}
	}
	return &OAuth{store: store, auth: auth, cfg: cfg, clk: clk, lim: NewLimiter(clk.Now)}
}

func (o *OAuth) Config() Config { return o.cfg }

func oauthErr(code, msg string, kind error) error { return errx.New(code, msg, kind) }

// RegisterClient implements RFC 7591 dynamic registration for public PKCE clients.
func (o *OAuth) RegisterClient(ctx context.Context, name string, redirectURIs []string, ip string) (domain.Client, error) {
	if !o.lim.Allow("reg:"+ip, 10, time.Hour) {
		return domain.Client{}, oauthErr("rate_limited", "too many registrations", errx.ErrUnavailable)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "MCP client"
	}
	if utf8.RuneCountInString(name) > 100 {
		name = string([]rune(name)[:100])
	}
	if len(redirectURIs) == 0 || len(redirectURIs) > 5 {
		return domain.Client{}, oauthErr("invalid_redirect_uri", "1 to 5 redirect URIs are required", errx.ErrInvalid)
	}
	for _, r := range redirectURIs {
		if err := o.cfg.Redirects.Validate(r); err != nil {
			return domain.Client{}, err
		}
	}
	now := o.clk.Now()
	if n, err := o.store.CountClientsSince(ctx, now.Add(-24*time.Hour)); err == nil && n > 2000 {
		return domain.Client{}, oauthErr("rate_limited", "registration temporarily unavailable", errx.ErrUnavailable)
	}
	raw, _, err := domain.NewSecret()
	if err != nil {
		return domain.Client{}, err
	}
	c := domain.Client{ID: "mcp_" + raw[:24], Name: name, RedirectURIs: redirectURIs, CreatedAt: now}
	if err := o.store.CreateClient(ctx, c); err != nil {
		return domain.Client{}, err
	}
	_ = o.store.Cleanup(ctx, now)
	return c, nil
}

// AuthRequest is the validated authorization request.
type AuthRequest struct {
	ClientID    string
	RedirectURI string
	Challenge   string
	Resource    string
	Scopes      []string
	Client      domain.Client
}

// ValidateAuthRequest checks every parameter. Errors here must NOT redirect (client/redirect untrusted).
func (o *OAuth) ValidateAuthRequest(ctx context.Context, clientID, redirectURI, responseType, challenge, method, resource, scope string) (AuthRequest, error) {
	c, err := o.store.GetClient(ctx, clientID)
	if err != nil {
		return AuthRequest{}, oauthErr("invalid_client", "unknown client", errx.ErrInvalid)
	}
	if !c.AllowsRedirect(redirectURI) {
		return AuthRequest{}, oauthErr("invalid_redirect_uri", "redirect_uri does not match registration", errx.ErrInvalid)
	}
	if responseType != "code" {
		return AuthRequest{}, oauthErr("unsupported_response_type", "response_type must be code", errx.ErrInvalid)
	}
	if method != "S256" || !domain.ValidChallenge(challenge) {
		return AuthRequest{}, oauthErr("invalid_request", "PKCE with S256 is required", errx.ErrInvalid)
	}
	if resource == "" {
		resource = o.cfg.Resource
	}
	if resource != o.cfg.Resource {
		return AuthRequest{}, oauthErr("invalid_target", "unknown resource", errx.ErrInvalid)
	}
	scopes, err := domain.NormalizeScopes(scope)
	if err != nil {
		return AuthRequest{}, err
	}
	return AuthRequest{ClientID: clientID, RedirectURI: redirectURI, Challenge: challenge, Resource: resource, Scopes: scopes, Client: c}, nil
}

// Authorize verifies the clinic owner's password and issues a single-use code.
// Brute force is limited per email and per IP; only failures count.
func (o *OAuth) Authorize(ctx context.Context, req AuthRequest, email, password, ip string) (code string, p Principal, err error) {
	email = strings.ToLower(strings.TrimSpace(email))
	ek, ik := "loginfail:e:"+email, "loginfail:ip:"+ip
	if o.lim.Count(ek, 15*time.Minute) >= 8 || o.lim.Count(ik, 15*time.Minute) >= 30 {
		return "", Principal{}, oauthErr("rate_limited", "too many attempts, try again later", errx.ErrUnavailable)
	}
	if len(password) == 0 || len(password) > 256 || len(email) > 320 {
		return "", Principal{}, errx.ErrUnauthenticated
	}
	p, err = o.auth.Authenticate(ctx, email, password)
	if err != nil {
		if errors.Is(err, errx.ErrUnauthenticated) || errors.Is(err, errx.ErrForbidden) {
			o.lim.Allow(ek, 1<<30, 15*time.Minute)
			o.lim.Allow(ik, 1<<30, 15*time.Minute)
		}
		return "", Principal{}, err
	}
	o.lim.Reset(ek)
	raw, hash, err := domain.NewSecret()
	if err != nil {
		return "", Principal{}, err
	}
	err = o.store.SaveAuthCode(ctx, domain.AuthCode{
		Hash: hash, ClientID: req.ClientID, UserID: p.UserID, ClinicID: p.ClinicID,
		RedirectURI: req.RedirectURI, Challenge: req.Challenge, Resource: req.Resource,
		Scopes: req.Scopes, ExpiresAt: o.clk.Now().Add(domain.AuthCodeTTL),
	})
	if err != nil {
		return "", Principal{}, err
	}
	return raw, p, nil
}

// TokenResponse is the OAuth token endpoint result.
type TokenResponse struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int
	Scope        string
}

func (o *OAuth) issue(ctx context.Context, familyID id.ID, clientID string, userID, clinicID id.ID, resource string, scopes []string) (TokenResponse, error) {
	now := o.clk.Now()
	access, ah, err := domain.NewSecret()
	if err != nil {
		return TokenResponse{}, err
	}
	refresh, rh, err := domain.NewSecret()
	if err != nil {
		return TokenResponse{}, err
	}
	t := domain.Token{
		ID: id.New(), FamilyID: familyID, ClientID: clientID, UserID: userID, ClinicID: clinicID,
		Resource: resource, Scopes: scopes, AccessHash: ah, RefreshHash: rh,
		AccessExpires: now.Add(domain.AccessTTL), RefreshExpires: now.Add(domain.RefreshTTL), CreatedAt: now,
	}
	if err := o.store.SaveToken(ctx, t); err != nil {
		return TokenResponse{}, err
	}
	return TokenResponse{AccessToken: access, RefreshToken: refresh, ExpiresIn: int(domain.AccessTTL.Seconds()), Scope: strings.Join(scopes, " ")}, nil
}

// ExchangeCode implements grant_type=authorization_code.
func (o *OAuth) ExchangeCode(ctx context.Context, clientID, code, redirectURI, verifier, resource, ip string) (TokenResponse, error) {
	if !o.lim.Allow("tok:"+ip, 60, time.Minute) {
		return TokenResponse{}, oauthErr("rate_limited", "too many requests", errx.ErrUnavailable)
	}
	bad := oauthErr("invalid_grant", "invalid authorization code", errx.ErrInvalid)
	if code == "" {
		return TokenResponse{}, bad
	}
	ac, err := o.store.ConsumeAuthCode(ctx, domain.HashSecret(code), o.clk.Now())
	if err != nil {
		return TokenResponse{}, bad
	}
	if ac.ClientID != clientID || ac.RedirectURI != redirectURI || !o.clk.Now().Before(ac.ExpiresAt) {
		return TokenResponse{}, bad
	}
	if !domain.VerifyPKCE(ac.Challenge, verifier) {
		return TokenResponse{}, bad
	}
	if resource != "" && resource != ac.Resource {
		return TokenResponse{}, oauthErr("invalid_target", "resource mismatch", errx.ErrInvalid)
	}
	// Account must still be an enabled clinic owner.
	if _, err := o.auth.Resolve(ctx, ac.UserID, ac.ClinicID); err != nil {
		return TokenResponse{}, bad
	}
	return o.issue(ctx, id.New(), ac.ClientID, ac.UserID, ac.ClinicID, ac.Resource, ac.Scopes)
}

// Refresh implements grant_type=refresh_token with rotation and reuse detection.
func (o *OAuth) Refresh(ctx context.Context, clientID, refreshToken, ip string) (TokenResponse, error) {
	if !o.lim.Allow("tok:"+ip, 60, time.Minute) {
		return TokenResponse{}, oauthErr("rate_limited", "too many requests", errx.ErrUnavailable)
	}
	bad := oauthErr("invalid_grant", "invalid refresh token", errx.ErrInvalid)
	t, err := o.store.TokenByRefreshHash(ctx, domain.HashSecret(refreshToken))
	if err != nil || t.ClientID != clientID {
		return TokenResponse{}, bad
	}
	now := o.clk.Now()
	if t.RevokedAt != nil || !now.Before(t.RefreshExpires) {
		return TokenResponse{}, bad
	}
	first, err := o.store.MarkRefreshUsed(ctx, t.ID, now)
	if err != nil {
		return TokenResponse{}, err
	}
	if !first || t.RefreshUsedAt != nil {
		// Replay of a rotated refresh token: assume theft and kill the whole family.
		_ = o.store.RevokeFamily(ctx, t.FamilyID, now)
		return TokenResponse{}, bad
	}
	if _, err := o.auth.Resolve(ctx, t.UserID, t.ClinicID); err != nil {
		_ = o.store.RevokeFamily(ctx, t.FamilyID, now)
		return TokenResponse{}, bad
	}
	return o.issue(ctx, t.FamilyID, t.ClientID, t.UserID, t.ClinicID, t.Resource, t.Scopes)
}

// Revoke implements RFC 7009 for either token kind. Unknown tokens succeed silently.
func (o *OAuth) Revoke(ctx context.Context, raw string) error {
	h := domain.HashSecret(raw)
	t, err := o.store.TokenByAccessHash(ctx, h)
	if err != nil {
		t, err = o.store.TokenByRefreshHash(ctx, h)
	}
	if err != nil {
		return nil
	}
	return o.store.RevokeFamily(ctx, t.FamilyID, o.clk.Now())
}

// Verified is the result of validating a bearer token.
type Verified struct {
	Token     domain.Token
	Principal Principal
}

// VerifyAccess validates an MCP access token. Normal JWTs never match (different format and store).
func (o *OAuth) VerifyAccess(ctx context.Context, raw string) (Verified, error) {
	if raw == "" || len(raw) > 128 {
		return Verified{}, errx.ErrUnauthenticated
	}
	t, err := o.store.TokenByAccessHash(ctx, domain.HashSecret(raw))
	if err != nil {
		return Verified{}, errx.ErrUnauthenticated
	}
	now := o.clk.Now()
	if t.RevokedAt != nil || !now.Before(t.AccessExpires) || t.Resource != o.cfg.Resource {
		return Verified{}, errx.ErrUnauthenticated
	}
	p, err := o.auth.Resolve(ctx, t.UserID, t.ClinicID)
	if err != nil {
		return Verified{}, errx.ErrUnauthenticated
	}
	return Verified{Token: t, Principal: p}, nil
}

// ListConnections / RevokeAll back the clinic owner's own "disconnect" controls.
func (o *OAuth) ListConnections(ctx context.Context, userID id.ID) ([]domain.Token, error) {
	return o.store.ListActiveForUser(ctx, userID, o.clk.Now())
}

func (o *OAuth) RevokeAll(ctx context.Context, userID id.ID) (int, error) {
	return o.store.RevokeAllForUser(ctx, userID, o.clk.Now())
}

var _ = fmt.Sprintf
