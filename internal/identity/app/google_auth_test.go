package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/treatment-plus/treatment-plus-be/internal/identity/app"
	"github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type fakeGoogleVerifier struct {
	claims app.GoogleClaims
	err    error
}

func (f fakeGoogleVerifier) Verify(_ context.Context, credential string) (app.GoogleClaims, error) {
	if f.err != nil {
		return app.GoogleClaims{}, f.err
	}
	if credential == "" {
		return app.GoogleClaims{}, errx.New("invalid_google_token", "missing", errx.ErrUnauthenticated)
	}
	return f.claims, nil
}

func TestGoogleAuthNewAndReturningUser(t *testing.T) {
	svc, store := newService(t)
	svc.WithGoogleVerifier(fakeGoogleVerifier{
		claims: app.GoogleClaims{
			Subject: "google-sub-123",
			Email:   "dr.ayse@clinic.com",
			Name:    "Dr. Ayse Yilmaz",
			Picture: "https://lh3.googleusercontent.com/a/avatar",
		},
	})

	ctx := context.Background()

	first, err := svc.GoogleAuth(ctx, app.GoogleAuthInput{
		Credential: "valid-google-jwt",
		Locale:     "tr",
	})
	if err != nil {
		t.Fatalf("first google auth failed: %v", err)
	}
	if first.Account.User.Email != "dr.ayse@clinic.com" {
		t.Fatalf("unexpected email: %s", first.Account.User.Email)
	}
	if first.Account.User.Name != "Dr. Ayse Yilmaz" {
		t.Fatalf("unexpected name: %s", first.Account.User.Name)
	}
	if first.Account.User.AvatarURL != "https://lh3.googleusercontent.com/a/avatar" {
		t.Fatalf("unexpected avatar: %s", first.Account.User.AvatarURL)
	}
	if first.Account.User.Role != domain.RoleClinic {
		t.Fatalf("unexpected role: %s", first.Account.User.Role)
	}
	if !first.Account.Terms.NeedsReacceptance {
		t.Fatalf("expected terms gate for new google user without explicit terms")
	}
	if first.Tokens.Access == "" || first.Tokens.Refresh == "" {
		t.Fatalf("expected tokens to be issued")
	}

	// Returning login with updated avatar should reuse the exact same user & workspace.
	svc.WithGoogleVerifier(fakeGoogleVerifier{
		claims: app.GoogleClaims{
			Subject: "google-sub-123",
			Email:   "dr.ayse@clinic.com",
			Name:    "Dr. Ayse Yilmaz",
			Picture: "https://lh3.googleusercontent.com/a/avatar-v2",
		},
	})
	second, err := svc.GoogleAuth(ctx, app.GoogleAuthInput{
		Credential: "valid-google-jwt-2",
	})
	if err != nil {
		t.Fatalf("second google auth failed: %v", err)
	}
	if second.Account.User.ID != first.Account.User.ID || second.Account.Workspace.ID != first.Account.Workspace.ID {
		t.Fatalf("expected same account on returning login")
	}
	if second.Account.User.AvatarURL != "https://lh3.googleusercontent.com/a/avatar-v2" {
		t.Fatalf("expected updated avatar, got %s", second.Account.User.AvatarURL)
	}

	stored, err := store.FindByEmail(ctx, "dr.ayse@clinic.com")
	if err != nil {
		t.Fatalf("stored account lookup failed: %v", err)
	}
	if stored.User.GoogleSub != "google-sub-123" || stored.User.AvatarURL != "https://lh3.googleusercontent.com/a/avatar-v2" {
		t.Fatalf("unexpected stored google profile: %+v", stored.User)
	}
}

func TestGoogleAuthRejectsInvalidAndDisabled(t *testing.T) {
	svc, _ := newService(t)
	ctx := context.Background()

	if _, err := svc.GoogleAuth(ctx, app.GoogleAuthInput{Credential: "tok"}); err == nil {
		t.Fatalf("expected error when google verifier is not configured")
	}

	svc.WithGoogleVerifier(fakeGoogleVerifier{err: errx.ErrUnauthenticated})
	_, err := svc.GoogleAuth(ctx, app.GoogleAuthInput{Credential: "bad"})
	if !errors.Is(err, errx.ErrUnauthenticated) {
		t.Fatalf("expected unauthenticated, got %v", err)
	}
	_ = id.ID{}
}

func TestGoogleAuthClinicNameUniqueness(t *testing.T) {
	svc, _ := newService(t)
	ctx := context.Background()

	// First clinic registers as "Ali Klinik".
	if _, err := svc.Register(ctx, app.RegisterInput{
		Name: "Ali Klinik", Email: "ali@clinic.com", Password: "secret-1a", Role: "clinic",
		Clinic:        app.RequiredClinic("+90 555 111 2233"),
		TermsAccepted: true, TermsVersion: domain.CurrentTermsVersion,
	}); err != nil {
		t.Fatalf("register failed: %v", err)
	}

	// Another Google user passes clinic_name matching "Ali Klinik" -> must fail with 409 Conflict.
	svc.WithGoogleVerifier(fakeGoogleVerifier{
		claims: app.GoogleClaims{
			Subject: "google-sub-2",
			Email:   "other@gmail.com",
			Name:    "Other User",
		},
	})
	for _, attempt := range []string{"Ali", "ALİ KLİNİK", "Ali Dental", "A.L.İ."} {
		_, err := svc.GoogleAuth(ctx, app.GoogleAuthInput{
			Credential: "valid-token",
			ClinicName: attempt,
		})
		if err == nil || !errors.Is(err, errx.ErrConflict) {
			t.Fatalf("expected ErrConflict for clinic_name=%q, got %v", attempt, err)
		}
	}

	// Passing a unique clinic_name succeeds and sets workspace name.
	res, err := svc.GoogleAuth(ctx, app.GoogleAuthInput{
		Credential: "valid-token",
		ClinicName: "Veli Klinik",
	})
	if err != nil {
		t.Fatalf("expected unique clinic_name to succeed, got %v", err)
	}
	if res.Account.Workspace.Name != "Veli Klinik" {
		t.Fatalf("expected workspace name Veli Klinik, got %q", res.Account.Workspace.Name)
	}

	// Google user without clinic_name whose Google display name matches an existing clinic
	// must NOT inherit the conflicting clinic name onto their workspace/PDF.
	svc.WithGoogleVerifier(fakeGoogleVerifier{
		claims: app.GoogleClaims{
			Subject: "google-sub-3",
			Email:   "ali2@gmail.com",
			Name:    "Ali",
		},
	})
	res2, err := svc.GoogleAuth(ctx, app.GoogleAuthInput{
		Credential: "valid-token-3",
	})
	if err != nil {
		t.Fatalf("expected google login without explicit clinic_name to succeed with fallback, got %v", err)
	}
	if res2.Account.Workspace.Name != "Clinic Workspace" {
		t.Fatalf("expected fallback workspace name 'Clinic Workspace', got %q", res2.Account.Workspace.Name)
	}
}
