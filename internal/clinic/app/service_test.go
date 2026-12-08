package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/treatment-plus/treatment-plus-be/internal/clinic/app"
	"github.com/treatment-plus/treatment-plus-be/internal/clinic/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/clinicname"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/money"
)

type fakeSettingsStore struct {
	data map[id.ID]domain.Settings
}

func newFakeStore() *fakeSettingsStore {
	return &fakeSettingsStore{data: make(map[id.ID]domain.Settings)}
}

func (f *fakeSettingsStore) GetSettings(_ context.Context, wsID id.ID) (domain.Settings, error) {
	s, ok := f.data[wsID]
	if !ok {
		return domain.Settings{}, errx.ErrNotFound
	}
	return s, nil
}

func (f *fakeSettingsStore) SaveSettings(_ context.Context, s domain.Settings) error {
	f.data[s.WorkspaceID] = s
	return nil
}

func (f *fakeSettingsStore) IsClinicNameTaken(_ context.Context, excludeWorkspaceID id.ID, name string) (bool, error) {
	for wsID, st := range f.data {
		if !excludeWorkspaceID.IsZero() && wsID == excludeWorkspaceID {
			continue
		}
		if clinicname.Matches(name, st.Name) {
			return true, nil
		}
	}
	return false, nil
}

func ptr[T any](v T) *T { return &v }

func TestService_GetSettingsDefault(t *testing.T) {
	svc := app.NewService(newFakeStore())
	wsID := id.New()
	s, err := svc.GetSettings(context.Background(), wsID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.WorkspaceID != wsID {
		t.Fatalf("expected workspaceID %v, got %v", wsID, s.WorkspaceID)
	}
	if s.Locale != domain.LocaleTR || s.Currency != money.TRY || s.Palette != domain.PaletteNavy {
		t.Fatalf("defaults mismatch: %+v", s)
	}
}

func TestService_UpdateSettingsValidation(t *testing.T) {
	svc := app.NewService(newFakeStore())
	wsID := id.New()

	// Invalid palette
	_, err := svc.UpdateSettings(context.Background(), wsID, app.UpdateSettingsInput{
		Palette: ptr("invalid-color"),
	})
	if err == nil || !errors.Is(err, errx.ErrInvalid) {
		t.Fatalf("expected ErrInvalid for palette, got %v", err)
	}

	// Invalid locale
	_, err = svc.UpdateSettings(context.Background(), wsID, app.UpdateSettingsInput{
		Locale: ptr("fr"),
	})
	if err == nil || !errors.Is(err, errx.ErrInvalid) {
		t.Fatalf("expected ErrInvalid for locale, got %v", err)
	}

	// Invalid currency
	_, err = svc.UpdateSettings(context.Background(), wsID, app.UpdateSettingsInput{
		Currency: ptr("BTC"),
	})
	if err == nil || !errors.Is(err, errx.ErrInvalid) {
		t.Fatalf("expected ErrInvalid for currency, got %v", err)
	}
}

func TestService_UpdateAndGetRoundtrip(t *testing.T) {
	svc := app.NewService(newFakeStore())
	wsID := id.New()

	updated, err := svc.UpdateSettings(context.Background(), wsID, app.UpdateSettingsInput{
		Name:     ptr("Dentist Deluxe"),
		Locale:   ptr("en"),
		Currency: ptr("EUR"),
		Palette:  ptr("forest"),
		Phone:    ptr("+90 555 111 2233"),
		MapURL:   ptr("https://maps.example.com"),
		Intro:    ptr("Welcome to our clinic"),
		Legal:    ptr("Legal notice text"),
		LogoKey:  ptr("logo_123.png"),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if updated.Name != "Dentist Deluxe" || updated.Locale != domain.LocaleEN || updated.Currency != money.EUR || updated.Palette != domain.PaletteForest {
		t.Fatalf("updated fields mismatch: %+v", updated)
	}

	got, err := svc.GetSettings(context.Background(), wsID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got.Name != updated.Name || got.Phone != updated.Phone || got.Palette != updated.Palette || got.Email != updated.Email {
		t.Fatalf("GET mismatch after PATCH: got %+v, want %+v", got, updated)
	}
}

func TestService_OnboardPersistsBrandOnce(t *testing.T) {
	store := newFakeStore()
	svc := app.NewService(store)
	wsID := id.New()
	got, err := svc.Onboard(context.Background(), wsID, app.OnboardInput{
		Name: "Klinik A", Slogan: "Every Smile Matters", Phone: "+90 555 111 2233",
		Email: "info@klinik.test", Address: "Bağdat Cad. No:1", Hours: "09:00-18:00",
		SignerName: "Dr. Ada", Palette: "forest", RequireBrand: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Phone != "+90 555 111 2233" || got.Palette != domain.PaletteForest {
		t.Fatalf("%+v", got)
	}
	stored, err := svc.GetSettings(context.Background(), wsID)
	if err != nil || stored.Phone != got.Phone {
		t.Fatalf("get after onboard: %+v %v", stored, err)
	}
}

func TestService_GetProducts(t *testing.T) {
	svc := app.NewService(newFakeStore())
	prods := svc.GetProducts(context.Background())
	if len(prods) != 2 {
		t.Fatalf("expected 2 products, got %d", len(prods))
	}
	if prods[0].ID != "classic" || !prods[0].Open {
		t.Fatalf("classic must be open")
	}
	if prods[1].ID != "ultimate" || !prods[1].Open {
		t.Fatalf("ultimate must be open")
	}
}

func TestService_UpdateSettingsRejectsDuplicateClinicName(t *testing.T) {
	store := newFakeStore()
	svc := app.NewService(store)
	ctx := context.Background()

	wsA := id.New()
	wsB := id.New()

	if _, err := svc.UpdateSettings(ctx, wsA, app.UpdateSettingsInput{
		Name: ptr("Ali Klinik"),
	}); err != nil {
		t.Fatalf("wsA initial update failed: %v", err)
	}

	// Another workspace attempting any matching variation must be rejected with ErrConflict.
	for _, attempt := range []string{"Ali", "ALİ", "Ali Klinik", "AliKlinik", "A.L.İ.", "Ali Diş Kliniği", "Ali Smile"} {
		_, err := svc.UpdateSettings(ctx, wsB, app.UpdateSettingsInput{
			Name: ptr(attempt),
		})
		if err == nil || !errors.Is(err, errx.ErrConflict) {
			t.Fatalf("expected ErrConflict for %q, got %v", attempt, err)
		}
	}

	// Distinct clinic name succeeds.
	if _, err := svc.UpdateSettings(ctx, wsB, app.UpdateSettingsInput{
		Name: ptr("Veli Klinik"),
	}); err != nil {
		t.Fatalf("distinct name should succeed, got %v", err)
	}

	// Same workspace updating its own settings (even re-sending its own name) succeeds.
	if _, err := svc.UpdateSettings(ctx, wsA, app.UpdateSettingsInput{
		Name:  ptr("Ali Klinik"),
		Phone: ptr("+90 555 000 1122"),
	}); err != nil {
		t.Fatalf("same workspace keeping own name should succeed, got %v", err)
	}
}
