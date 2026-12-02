package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/share/app"
	"github.com/treatment-plus/treatment-plus-be/internal/share/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/share/mem"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type fakePlanReader struct {
	plan app.SharedPlanData
}

func (f *fakePlanReader) GetPlanForShare(ctx context.Context, clinicID, planID id.ID) (app.SharedPlanData, error) {
	return f.plan, nil
}

type fakeClinicReader struct {
	clinic app.SharedClinicData
}

func (f *fakeClinicReader) GetClinicBrand(ctx context.Context, clinicID id.ID) (app.SharedClinicData, error) {
	return f.clinic, nil
}

type fakeVizReader struct{}

func (f *fakeVizReader) GetVizPlaylist(ctx context.Context, clinicID, planID id.ID) (app.SharedVizPlaylist, error) {
	return app.SharedVizPlaylist{
		PlanID: planID.String(),
		Locale: "tr",
		Clips: []app.SharedVizClip{
			{Code: "implant", Title: "Dental Implant", Teeth: []string{"16"}},
		},
	}, nil
}

type fakePDFReader struct{}

func (f *fakePDFReader) GetPlanPDF(ctx context.Context, clinicID, planID id.ID) ([]byte, error) {
	return []byte("%PDF-1.4 test"), nil
}

func TestService_ShareFlow(t *testing.T) {
	ctx := context.Background()
	store := mem.New()
	clinicID := id.New()
	planID := id.New()

	plans := &fakePlanReader{
		plan: app.SharedPlanData{
			ID:          planID,
			ClinicID:    clinicID,
			PatientName: "Jane Doe",
			Title:       "Gülüş Tasarımı",
			Kind:        "ultimate",
			Status:      "ready",
			Currency:    "TRY",
			TotalsGrand: 1500000,
		},
	}
	clinics := &fakeClinicReader{
		clinic: app.SharedClinicData{
			Name:   "Bright Dental",
			Slogan: "The modern treatment plan",
			Phone:  "+90 555 123 4567",
			Doctor: app.SharedDoctor{Name: "Dr. Sarah", Title: "Chief Dentist"},
			CTA:    app.SharedCTAConfig{WhatsAppNumber: "+905551234567", EnableAcceptance: true},
		},
	}
	viz := &fakeVizReader{}
	pdf := &fakePDFReader{}

	svc := app.NewService(store, plans, clinics, viz, pdf, "http://localhost:8080")

	// 1. Create Share Link
	res, err := svc.CreateShareLink(ctx, clinicID, planID, 24*time.Hour)
	if err != nil {
		t.Fatalf("create share link: %v", err)
	}
	if res.Token == "" {
		t.Fatal("token cannot be empty")
	}
	if res.PublicURL != "http://localhost:8080/p/"+res.Token {
		t.Fatalf("unexpected public url: %s", res.PublicURL)
	}

	// 2. List Share Links
	links, err := svc.ListShareLinks(ctx, clinicID, planID)
	if err != nil {
		t.Fatalf("list share links: %v", err)
	}
	if len(links) != 1 {
		t.Fatalf("expected 1 link, got %d", len(links))
	}

	// 3. Get Ultimate Plan as public patient
	ultimate, err := svc.GetUltimatePlan(ctx, res.Token)
	if err != nil {
		t.Fatalf("get ultimate plan: %v", err)
	}
	if ultimate.Plan.PatientName != "Jane Doe" {
		t.Fatalf("expected patient Jane Doe, got %s", ultimate.Plan.PatientName)
	}
	if ultimate.Clinic.Name != "Bright Dental" {
		t.Fatalf("expected clinic Bright Dental, got %s", ultimate.Clinic.Name)
	}
	if ultimate.Viz == nil || len(ultimate.Viz.Clips) != 1 {
		t.Fatalf("expected viz playlist with 1 clip")
	}

	// 4. Record telemetry event
	err = svc.RecordEvent(ctx, res.Token, domain.EventOpened, map[string]any{"source": "sms"})
	if err != nil {
		t.Fatalf("record event: %v", err)
	}

	// 5. Patient accepts plan
	err = svc.AcceptPlan(ctx, res.Token, "Jane Doe", "127.0.0.1")
	if err != nil {
		t.Fatalf("accept plan: %v", err)
	}

	// 6. Check analytics
	analytics, err := svc.GetAnalytics(ctx, clinicID, planID)
	if err != nil {
		t.Fatalf("get analytics: %v", err)
	}
	if !analytics.IsAccepted {
		t.Fatal("plan should be marked as accepted")
	}
	if analytics.Signature != "Jane Doe" {
		t.Fatalf("expected signature Jane Doe, got %s", analytics.Signature)
	}
	if analytics.EventsCount < 2 {
		t.Fatalf("expected at least 2 events (opened + accepted), got %d", analytics.EventsCount)
	}

	// 7. Revoke Link
	err = svc.RevokeShareLink(ctx, clinicID, res.Link.ID)
	if err != nil {
		t.Fatalf("revoke link: %v", err)
	}

	// Now getting ultimate plan with revoked token should fail
	_, err = svc.GetUltimatePlan(ctx, res.Token)
	if err == nil {
		t.Fatal("expected error for revoked token, got nil")
	}
}

func TestService_VizOnlyScopeRestriction(t *testing.T) {
	ctx := context.Background()
	store := mem.New()
	clinicID := id.New()
	planID := id.New()

	plans := &fakePlanReader{plan: app.SharedPlanData{ID: planID, ClinicID: clinicID, PatientName: "Ali"}}
	clinics := &fakeClinicReader{clinic: app.SharedClinicData{Name: "Test Clinic"}}
	svc := app.NewService(store, plans, clinics, &fakeVizReader{}, &fakePDFReader{}, "https://app.example.com")

	res, err := svc.CreateShareLinkWithScope(ctx, clinicID, planID, 24*time.Hour, domain.ScopeVizOnly)
	if err != nil {
		t.Fatalf("create viz_only share link: %v", err)
	}
	if res.Link.Scope != domain.ScopeVizOnly {
		t.Fatalf("expected scope viz_only, got %s", res.Link.Scope)
	}
	if res.PublicURL != "https://app.example.com/viz/"+res.Token {
		t.Fatalf("expected /viz/ public url, got %s", res.PublicURL)
	}

	// 3D viz playlist MUST succeed
	pl, err := svc.GetVizForToken(ctx, res.Token)
	if err != nil {
		t.Fatalf("expected GetVizForToken to succeed for viz_only token: %v", err)
	}
	if len(pl.Clips) != 1 {
		t.Fatalf("expected 1 viz clip, got %d", len(pl.Clips))
	}

	// viz_played telemetry MUST succeed
	if err := svc.RecordEvent(ctx, res.Token, domain.EventVizPlayed, nil); err != nil {
		t.Fatalf("expected viz_played event to succeed for viz_only token: %v", err)
	}

	// Full web presentation MUST be forbidden
	if _, err := svc.GetUltimatePlan(ctx, res.Token); err == nil {
		t.Fatalf("expected GetUltimatePlan to be forbidden for viz_only token")
	}

	// Public PDF download MUST be forbidden
	if _, err := svc.GetPDFForToken(ctx, res.Token); err == nil {
		t.Fatalf("expected GetPDFForToken to be forbidden for viz_only token")
	}

	// Plan acceptance MUST be forbidden
	if err := svc.AcceptPlan(ctx, res.Token, "Ali", "127.0.0.1"); err == nil {
		t.Fatalf("expected AcceptPlan to be forbidden for viz_only token")
	}

	// Non-viz telemetry MUST be forbidden
	if err := svc.RecordEvent(ctx, res.Token, domain.EventOpened, nil); err == nil {
		t.Fatalf("expected EventOpened to be forbidden for viz_only token")
	}
}

type fakeWebQuota struct {
	limit int
	used  int
}

func (f *fakeWebQuota) CanCreateWebPresentation(_ context.Context, _ id.ID) error {
	if f.used >= f.limit {
		return errx.New("web_quota_exceeded", "web quota exceeded", errx.ErrForbidden)
	}
	return nil
}

func (f *fakeWebQuota) RecordWebPresentationUsage(_ context.Context, _ id.ID) error {
	f.used++
	return nil
}

type fakeWebTracker struct {
	charged map[id.ID]bool
}

func (f *fakeWebTracker) IsWebQuotaCharged(_ context.Context, _, planID id.ID) (bool, error) {
	return f.charged[planID], nil
}

func (f *fakeWebTracker) MarkWebQuotaCharged(_ context.Context, _, planID id.ID) (bool, error) {
	if f.charged[planID] {
		return false, nil
	}
	f.charged[planID] = true
	return true, nil
}

func TestService_WebPresentationQuotaPerPlan(t *testing.T) {
	ctx := context.Background()
	store := mem.New()
	clinicID := id.New()
	plan1 := id.New()
	plan2 := id.New()

	quota := &fakeWebQuota{limit: 1}
	tracker := &fakeWebTracker{charged: map[id.ID]bool{}}

	svc := app.NewService(store, &fakePlanReader{}, &fakeClinicReader{}, &fakeVizReader{}, &fakePDFReader{}, "http://localhost:8080")
	svc.WithWebQuota(quota, tracker)

	// viz_only link (used for PDF 3D QR) must NOT consume web presentation quota
	if _, err := svc.CreateShareLinkWithScope(ctx, clinicID, plan1, 24*time.Hour, domain.ScopeVizOnly); err != nil {
		t.Fatalf("viz_only link failed: %v", err)
	}
	if quota.used != 0 {
		t.Fatalf("expected 0 web usage after viz_only link, got %d", quota.used)
	}

	// First full web presentation link for plan1 consumes 1
	res1, err := svc.CreateShareLinkWithScope(ctx, clinicID, plan1, 24*time.Hour, domain.ScopeFull)
	if err != nil {
		t.Fatalf("first full link failed: %v", err)
	}
	if quota.used != 1 {
		t.Fatalf("expected 1 web usage after first full link, got %d", quota.used)
	}

	// Revoke and re-create full link for the same plan1 must NOT consume again
	if err := svc.RevokeShareLink(ctx, clinicID, res1.Link.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateShareLinkWithScope(ctx, clinicID, plan1, 24*time.Hour, domain.ScopeFull); err != nil {
		t.Fatalf("re-creating full link for same plan should succeed without charging again: %v", err)
	}
	if quota.used != 1 {
		t.Fatalf("expected web usage to remain 1, got %d", quota.used)
	}

	// Creating full link for a different plan2 fails when quota is exhausted
	if _, err := svc.CreateShareLinkWithScope(ctx, clinicID, plan2, 24*time.Hour, domain.ScopeFull); !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for plan2 when web quota exhausted, got %v", err)
	}
}
