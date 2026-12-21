package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/share/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type Service struct {
	store      ShareStore
	plans      PlanReader
	clinics    ClinicReader
	viz        VizReader
	pdf        PDFReader
	webQuota   WebQuotaEnforcer
	webTracker WebQuotaChargeTracker
	baseURL    string
}

func NewService(
	store ShareStore,
	plans PlanReader,
	clinics ClinicReader,
	viz VizReader,
	pdf PDFReader,
	baseURL string,
) *Service {
	if baseURL == "" {
		baseURL = "http://localhost:8080"
	}
	baseURL = strings.TrimRight(baseURL, "/")
	return &Service{
		store:   store,
		plans:   plans,
		clinics: clinics,
		viz:     viz,
		pdf:     pdf,
		baseURL: baseURL,
	}
}

// WithWebQuota configures web presentation quota enforcement and per-plan charge tracking.
func (s *Service) WithWebQuota(enforcer WebQuotaEnforcer, tracker WebQuotaChargeTracker) *Service {
	s.webQuota = enforcer
	s.webTracker = tracker
	return s
}

type ShareResult struct {
	Link      domain.Link `json:"link"`
	Token     string      `json:"token"`
	PublicURL string      `json:"public_url"`
}

func (s *Service) CreateShareLink(ctx context.Context, clinicID, planID id.ID, ttl time.Duration) (ShareResult, error) {
	return s.CreateShareLinkWithScope(ctx, clinicID, planID, ttl, domain.ScopeFull)
}

func (s *Service) CreateShareLinkWithScope(ctx context.Context, clinicID, planID id.ID, ttl time.Duration, scope domain.LinkScope) (ShareResult, error) {
	if clinicID.IsZero() || planID.IsZero() {
		return ShareResult{}, errx.New("invalid_id", "clinic and plan id are required", errx.ErrInvalid)
	}
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour // Default 30 days
	}
	if scope != domain.ScopeVizOnly {
		scope = domain.ScopeFull
	}

	// Verify plan exists and belongs to this clinic before issuing a share link.
	if s.plans != nil {
		plan, err := s.plans.GetPlanForShare(ctx, clinicID, planID)
		if err != nil {
			return ShareResult{}, err
		}
		if scope == domain.ScopeFull && plan.Status == "draft" {
			return ShareResult{}, errx.New("plan_not_ready", "plan must be ready before creating a share link", errx.ErrInvalid)
		}
	}

	// Web presentation shares the unified per-document credit (charged when locking the plan);
	// here we only verify active subscription and tier access for full web links.
	if scope == domain.ScopeFull && s.webQuota != nil {
		if err := s.webQuota.CanCreateWebPresentation(ctx, clinicID); err != nil {
			return ShareResult{}, err
		}
	}

	rawBytes := make([]byte, 24)
	if _, err := rand.Read(rawBytes); err != nil {
		return ShareResult{}, fmt.Errorf("share: generate token: %w", err)
	}
	rawToken := base64.RawURLEncoding.EncodeToString(rawBytes)
	tokenHash := domain.HashToken(rawToken)
	prefix := rawToken
	if len(prefix) > 8 {
		prefix = prefix[:8]
	}

	now := time.Now().UTC()
	link := domain.Link{
		ID:          id.New(),
		ClinicID:    clinicID,
		PlanID:      planID,
		TokenHash:   tokenHash,
		TokenPrefix: prefix,
		Scope:       scope,
		ExpiresAt:   now.Add(ttl),
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := s.store.CreateLink(ctx, link); err != nil {
		return ShareResult{}, err
	}

	publicURL := fmt.Sprintf("%s/p/%s", s.baseURL, rawToken)
	if scope == domain.ScopeVizOnly {
		publicURL = fmt.Sprintf("%s/viz/%s", s.baseURL, rawToken)
	}
	return ShareResult{
		Link:      link,
		Token:     rawToken,
		PublicURL: publicURL,
	}, nil
}

func (s *Service) ListShareLinks(ctx context.Context, clinicID, planID id.ID) ([]domain.Link, error) {
	if clinicID.IsZero() || planID.IsZero() {
		return nil, errx.New("invalid_id", "clinic and plan id are required", errx.ErrInvalid)
	}
	return s.store.ListLinks(ctx, clinicID, planID)
}

func (s *Service) RevokeShareLink(ctx context.Context, clinicID, linkID id.ID) error {
	if clinicID.IsZero() || linkID.IsZero() {
		return errx.New("invalid_id", "clinic and link id are required", errx.ErrInvalid)
	}
	return s.store.RevokeLink(ctx, clinicID, linkID)
}

func (s *Service) RevokePlanShareLink(ctx context.Context, clinicID, planID, linkID id.ID) error {
	if clinicID.IsZero() || planID.IsZero() || linkID.IsZero() {
		return errx.New("invalid_id", "clinic, plan, and link id are required", errx.ErrInvalid)
	}
	link, err := s.store.GetLink(ctx, clinicID, linkID)
	if err != nil {
		return err
	}
	if link.PlanID != planID {
		return errx.New("link_not_found", "share link not found for plan", errx.ErrNotFound)
	}
	return s.store.RevokeLink(ctx, clinicID, linkID)
}

type UltimatePlanDTO struct {
	Token       string                  `json:"token"`
	PublicURL   string                  `json:"public_url"`
	Plan        SharedPlanData          `json:"plan"`
	Clinic      SharedClinicData        `json:"clinic"`
	Viz         *SharedVizPlaylist      `json:"viz,omitempty"`
	BeforeAfter []SharedBeforeAfterCase `json:"before_after"`
	Accepted    bool                    `json:"accepted"`
	AcceptedAt  *time.Time              `json:"accepted_at,omitempty"`
	Signature   string                  `json:"signature,omitempty"`
	ExpiresAt   time.Time               `json:"expires_at"`
}

func (s *Service) GetUltimatePlan(ctx context.Context, rawToken string) (UltimatePlanDTO, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return UltimatePlanDTO{}, errx.New("invalid_token", "token is required", errx.ErrInvalid)
	}
	hash := domain.HashToken(rawToken)

	link, err := s.store.ResolveToken(ctx, hash)
	if err != nil {
		return UltimatePlanDTO{}, err
	}
	if !link.AllowsFullPlan() {
		return UltimatePlanDTO{}, errx.New("scope_forbidden", "this link only grants access to the 3D simulation", errx.ErrForbidden)
	}

	// Downstream readers (plans, clinics, viz, pdf) query tenant-isolated tables
	// governed by RLS. Populate the resolved tenant ID onto context.
	ctx = ctxkey.WithClinicID(ctx, link.ClinicID.String())

	planData, err := s.plans.GetPlanForShare(ctx, link.ClinicID, link.PlanID)
	if err != nil {
		return UltimatePlanDTO{}, err
	}

	clinicData, err := s.clinics.GetClinicBrand(ctx, link.ClinicID)
	if err != nil {
		return UltimatePlanDTO{}, err
	}
	if len(planData.Situation.Doctors) > 0 {
		first := planData.Situation.Doctors[0]
		clinicData.Doctor = first
		names := make([]string, 0, len(planData.Situation.Doctors))
		for _, d := range planData.Situation.Doctors {
			if d.Name != "" {
				names = append(names, d.Name)
			}
		}
		if len(names) > 0 {
			clinicData.SignerName = strings.Join(names, ", ")
		}
		if first.Title != "" {
			clinicData.SignerTitle = first.Title
		}
	} else if planData.Situation.Doctor != nil && planData.Situation.Doctor.Name != "" {
		clinicData.Doctor = *planData.Situation.Doctor
		clinicData.SignerName = planData.Situation.Doctor.Name
		if planData.Situation.Doctor.Title != "" {
			clinicData.SignerTitle = planData.Situation.Doctor.Title
		}
	}
	if planData.Situation.TemplateID != "" {
		clinicData.TemplateID = planData.Situation.TemplateID
	}

	// Filter before/after cases: if plan specified case IDs, filter; else use clinic's cases
	selectedCases := clinicData.BeforeAfter
	if len(planData.BeforeAfterCaseIDs) > 0 {
		lookup := make(map[string]struct{}, len(planData.BeforeAfterCaseIDs))
		for _, id := range planData.BeforeAfterCaseIDs {
			lookup[id] = struct{}{}
		}
		filtered := make([]SharedBeforeAfterCase, 0, len(planData.BeforeAfterCaseIDs))
		for _, c := range clinicData.BeforeAfter {
			if _, ok := lookup[c.ID]; ok {
				filtered = append(filtered, c)
			}
		}
		selectedCases = filtered
	}

	var vizPlaylist *SharedVizPlaylist
	if s.viz != nil {
		if vp, err := s.viz.GetVizPlaylist(ctx, link.ClinicID, link.PlanID); err == nil && len(vp.Clips) > 0 {
			vizPlaylist = &vp
		}
	}

	publicURL := fmt.Sprintf("%s/p/%s", s.baseURL, rawToken)
	return UltimatePlanDTO{
		Token:       rawToken,
		PublicURL:   publicURL,
		Plan:        planData,
		Clinic:      clinicData,
		Viz:         vizPlaylist,
		BeforeAfter: selectedCases,
		Accepted:    link.IsAccepted(),
		AcceptedAt:  link.AcceptedAt,
		Signature:   link.AcceptedSignature,
		ExpiresAt:   link.ExpiresAt,
	}, nil
}

func (s *Service) RecordEvent(ctx context.Context, rawToken string, kind domain.EventKind, metadata map[string]any) error {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return errx.New("invalid_token", "token is required", errx.ErrInvalid)
	}
	if metadata == nil {
		metadata = map[string]any{}
	}
	hash := domain.HashToken(rawToken)
	return s.store.RecordEvent(ctx, hash, id.New(), kind, metadata)
}

func (s *Service) AcceptPlan(ctx context.Context, rawToken, signature, ip string) error {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return errx.New("invalid_token", "token is required", errx.ErrInvalid)
	}
	signature = strings.TrimSpace(signature)
	if signature == "" {
		return errx.New("signature_required", "patient signature or name is required", errx.ErrInvalid)
	}
	if len(signature) > 200 {
		return errx.New("signature_too_long", "patient signature must be at most 200 characters", errx.ErrInvalid)
	}
	hash := domain.HashToken(rawToken)
	if s.clinics != nil || s.plans != nil {
		link, err := s.store.ResolveToken(ctx, hash)
		if err != nil {
			return err
		}
		clinicCtx := ctxkey.WithClinicID(ctx, link.ClinicID.String())
		if s.clinics != nil {
			if clinic, err := s.clinics.GetClinicBrand(clinicCtx, link.ClinicID); err == nil && !clinic.CTA.EnableAcceptance {
				return errx.New("acceptance_disabled", "digital plan acceptance is disabled by this clinic", errx.ErrForbidden)
			}
		}
		// The clinic reopened the plan to edit it: its content is not final, so it
		// cannot be accepted until it is locked again. The DB function enforces
		// the same rule; this gives the patient a clear message.
		if s.plans != nil {
			if plan, err := s.plans.GetPlanForShare(clinicCtx, link.ClinicID, link.PlanID); err == nil && plan.Status == "draft" {
				return errx.New("plan_being_updated", "the clinic is updating this plan; please try again later", errx.ErrConflict)
			}
		}
	}
	return s.store.AcceptPlan(ctx, hash, signature, ip)
}

// VerifyTokenForClinic checks whether rawToken is a valid, active share link belonging to clinicID.
func (s *Service) VerifyTokenForClinic(ctx context.Context, rawToken string, clinicID id.ID) error {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" || clinicID.IsZero() {
		return errx.ErrForbidden
	}
	link, err := s.store.ResolveToken(ctx, domain.HashToken(rawToken))
	if err != nil {
		return errx.ErrForbidden
	}
	if link.ClinicID != clinicID {
		return errx.ErrForbidden
	}
	return nil
}

func (s *Service) GetVizForToken(ctx context.Context, rawToken string) (SharedVizPlaylist, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return SharedVizPlaylist{}, errx.New("invalid_token", "token is required", errx.ErrInvalid)
	}
	hash := domain.HashToken(rawToken)
	link, err := s.store.ResolveToken(ctx, hash)
	if err != nil {
		return SharedVizPlaylist{}, err
	}
	ctx = ctxkey.WithClinicID(ctx, link.ClinicID.String())
	if s.viz == nil {
		return SharedVizPlaylist{}, errx.New("viz_unavailable", "visualization service unavailable", errx.ErrNotFound)
	}
	return s.viz.GetVizPlaylist(ctx, link.ClinicID, link.PlanID)
}

func (s *Service) GetPDFForToken(ctx context.Context, rawToken string) ([]byte, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return nil, errx.New("invalid_token", "token is required", errx.ErrInvalid)
	}
	hash := domain.HashToken(rawToken)
	link, err := s.store.ResolveToken(ctx, hash)
	if err != nil {
		return nil, err
	}
	if !link.AllowsFullPlan() {
		return nil, errx.New("scope_forbidden", "this link only grants access to the 3D simulation", errx.ErrForbidden)
	}
	ctx = ctxkey.WithClinicID(ctx, link.ClinicID.String())
	if s.pdf == nil {
		return nil, errx.New("pdf_unavailable", "pdf service unavailable", errx.ErrNotFound)
	}
	return s.pdf.GetPlanPDF(ctx, link.ClinicID, link.PlanID)
}

type AnalyticsSummaryDTO struct {
	TotalViews   int            `json:"total_views"`
	UniqueLinks  int            `json:"unique_links"`
	IsAccepted   bool           `json:"is_accepted"`
	AcceptedAt   *time.Time     `json:"accepted_at,omitempty"`
	Signature    string         `json:"signature,omitempty"`
	LastViewedAt *time.Time     `json:"last_viewed_at,omitempty"`
	EventsCount  int            `json:"events_count"`
	EventsByKind map[string]int `json:"events_by_kind"`
	RecentEvents []domain.Event `json:"recent_events"`
	Links        []domain.Link  `json:"links"`
}

func (s *Service) GetAnalytics(ctx context.Context, clinicID, planID id.ID) (AnalyticsSummaryDTO, error) {
	if clinicID.IsZero() || planID.IsZero() {
		return AnalyticsSummaryDTO{}, errx.New("invalid_id", "clinic and plan id are required", errx.ErrInvalid)
	}
	links, err := s.store.ListLinks(ctx, clinicID, planID)
	if err != nil {
		return AnalyticsSummaryDTO{}, err
	}
	events, err := s.store.ListEvents(ctx, clinicID, planID)
	if err != nil {
		return AnalyticsSummaryDTO{}, err
	}

	summary := AnalyticsSummaryDTO{
		UniqueLinks:  len(links),
		EventsCount:  len(events),
		EventsByKind: make(map[string]int),
		RecentEvents: events,
		Links:        links,
	}

	for _, l := range links {
		summary.TotalViews += l.ViewsCount
		if l.AcceptedAt != nil {
			summary.IsAccepted = true
			summary.AcceptedAt = l.AcceptedAt
			summary.Signature = l.AcceptedSignature
		}
		if l.LastViewedAt != nil {
			if summary.LastViewedAt == nil || l.LastViewedAt.After(*summary.LastViewedAt) {
				summary.LastViewedAt = l.LastViewedAt
			}
		}
	}

	for _, e := range events {
		summary.EventsByKind[string(e.Kind)]++
	}

	return summary, nil
}
