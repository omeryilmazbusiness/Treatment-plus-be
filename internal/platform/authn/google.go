package authn

import (
	"context"
	"strings"

	"google.golang.org/api/idtoken"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
)

// GoogleClaims holds verified identity claims extracted from a Google ID token.
type GoogleClaims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	Picture       string
}

// GoogleVerifier validates Google Identity Services (GIS) JWT ID tokens using
// Google's official idtoken package against a configured OAuth 2.0 Client ID.
type GoogleVerifier struct {
	clientID string
}

// NewGoogleVerifier constructs a verifier bound to the given Google OAuth Client ID.
func NewGoogleVerifier(clientID string) *GoogleVerifier {
	return &GoogleVerifier{clientID: strings.TrimSpace(clientID)}
}

// Enabled reports whether a Google Client ID is configured.
func (v *GoogleVerifier) Enabled() bool {
	return v != nil && v.clientID != ""
}

// Verify validates the Google ID token signature, issuer, expiration, and audience.
func (v *GoogleVerifier) Verify(ctx context.Context, credential string) (GoogleClaims, error) {
	if !v.Enabled() {
		return GoogleClaims{}, errx.New("google_auth_disabled", "Google sign-in is not configured", errx.ErrInvalid)
	}
	credential = strings.TrimSpace(credential)
	if credential == "" {
		return GoogleClaims{}, errx.New("invalid_google_token", "google credential is required", errx.ErrInvalid)
	}

	payload, err := idtoken.Validate(ctx, credential, v.clientID)
	if err != nil {
		return GoogleClaims{}, errx.New("invalid_google_token", "invalid or expired Google ID token", errx.ErrUnauthenticated)
	}

	email, _ := payload.Claims["email"].(string)
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return GoogleClaims{}, errx.New("invalid_google_token", "Google account email is missing", errx.ErrUnauthenticated)
	}

	emailVerified := false
	switch ev := payload.Claims["email_verified"].(type) {
	case bool:
		emailVerified = ev
	case string:
		emailVerified = strings.EqualFold(ev, "true")
	}
	if !emailVerified {
		return GoogleClaims{}, errx.New("google_email_unverified", "Google account email is not verified", errx.ErrUnauthenticated)
	}

	subject := strings.TrimSpace(payload.Subject)
	if subject == "" {
		return GoogleClaims{}, errx.New("invalid_google_token", "Google account subject is missing", errx.ErrUnauthenticated)
	}

	name, _ := payload.Claims["name"].(string)
	picture, _ := payload.Claims["picture"].(string)

	return GoogleClaims{
		Subject:       subject,
		Email:         email,
		EmailVerified: emailVerified,
		Name:          strings.TrimSpace(name),
		Picture:       strings.TrimSpace(picture),
	}, nil
}
